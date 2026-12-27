package tui

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The agent list is the surface's second list: every agent of every project,
// one row each, in listedOrder. The project list answers
// "which project", and this one "which agent", which is the question when
// thirty of them run across ten projects. The key that opens the surface
// switches between the two, and the surface opens on the projects, unless
// `revier popup` picked an agent (popuppick.go).
//
// A row is the agent's state, what it is on, and how long ago it spoke, over
// its project and the directory it works in, and the tokens and the cache of
// its conversation. Beside the list the pane names the agent, with the name
// its harness gives it, and mirrors its terminal (mirror.go).

// switchChord is the key that switches between the two lists: alt+space, the
// default of the desktop key that opens the surface. On a desktop that takes
// that key before the terminal sees it, `revier popup` sends the press to the
// popup over its socket instead (switchMsg), and in any other terminal the
// key opens the popup.
const switchChord core.Chord = "alt+space"

// switches reports the press that switches between the lists.
func switches(msg keyPress) bool {
	c, ok := pressed(msg)
	return ok && c == switchChord
}

// agentItem is one row of the agent list, and of the project pane's Agents: an
// agent, the project a panel of which shows it, and what it said last. It is
// carried whole, so the delegate renders from the item and looks nothing up: a
// row is drawn on every frame, and the summary of an agent with no title is
// read out of its whole message.
type agentItem struct {
	agent   revier.AgentView
	project revier.Project
	detail  revier.AgentDetail
	text    string       // what it is on (summary)
	says    bool         // whether the text says what it is on: a harness name does not
	age     string       // how long ago it spoke, as the row says it
	tokens  string       // how many tokens its conversation holds, as the row says it
	cache   string       // how long until its prompt cache goes cold, as the row says it
	urgency cacheUrgency // how near the cache is to going cold: the colour of its minutes
	outside bool         // its project is one the tag filter hides, listed because the agent waits for the user
}

// cacheUrgency is how near a warm cache is to going cold. A cold cache, and
// one nothing says, is cacheCalm: its "--" or its absence says it.
type cacheUrgency int

const (
	cacheCalm     cacheUrgency = iota
	cacheCooling               // yellow: at most coolingFrom left
	cacheExpiring              // red: at most expiringFrom left
)

// coldMinutes is what the row says for the minutes of a cache that is cold.
const coldMinutes = "--"

// coolingFrom and expiringFrom are how long before the cache goes cold the row
// warns of it, in yellow and then in red.
const (
	coolingFrom  = 20 * time.Minute
	expiringFrom = 5 * time.Minute
)

// listedKey names one row of the agent list across refreshes. An agent in a
// workspace that two projects match is a row under each, so its panel alone
// does not name the row.
type listedKey struct {
	project revier.ProjectName
	agent   agentKey
}

func (i agentItem) key() listedKey {
	return listedKey{project: i.project.Name, agent: keyOf(i.agent)}
}

// summary is what an agent is on, and whether the text says it: the activity
// line its probe reports. An agent with none shows the first line of what it
// said last, and one no message is read of its harness, so no row is blank.
func summary(a revier.AgentView, said revier.AgentDetail) (text string, says bool) {
	if a.State.Activity != "" {
		return a.State.Activity, true
	}
	if line := openingLine(plainText(said.Message)); line != "" {
		return line, true
	}
	return harnessOf(a), false
}

// newAgentItem is the row of an agent of project p that said d, at now.
func newAgentItem(a revier.AgentView, p revier.Project, d revier.AgentDetail, now time.Time) agentItem {
	text, says := summary(a, d)
	it := agentItem{agent: a, project: p, detail: d, text: text, says: says, age: shortAgo(now, d.At), tokens: shortTokens(d.Context)}
	it.cache, it.urgency = cacheLeft(now, d.CacheUntil)
	return it
}

// shortTokens is a token count as the row says it, in at most tokensWidth
// cells: "840", "62k", "1.2M", "12M", and "999M" at most. Every unit cuts its
// count down, so no count is rounded up into a wider one.
func shortTokens(n int) string {
	switch {
	case n <= 0:
		return ""
	case n < 1000:
		return fmt.Sprint(n)
	case n < 1_000_000:
		return fmt.Sprintf("%dk", n/1000)
	case n < 10_000_000:
		return fmt.Sprintf("%d.%dM", n/1_000_000, n/100_000%10)
	default:
		return fmt.Sprintf("%dM", min(n/1_000_000, 999))
	}
}

// cacheLeft is how long after now a prompt cache goes cold, in whole minutes
// rounded up to "99m" at most, or "--" once it is, and how urgent that is. A
// time nothing says is no text. A cache lives an hour at
// most; the cap holds the column where a clock ahead of this one says more.
func cacheLeft(now, until time.Time) (text string, urgency cacheUrgency) {
	if until.IsZero() {
		return "", cacheCalm
	}
	left := until.Sub(now)
	switch {
	case left <= 0:
		return coldMinutes, cacheCalm
	case left <= expiringFrom:
		urgency = cacheExpiring
	case left <= coolingFrom:
		urgency = cacheCooling
	}
	return fmt.Sprintf("%dm", min(int((left+time.Minute-1)/time.Minute), 99)), urgency
}

// The usage columns at the right end of a row's second line: the tokens, and
// the cache's glyph and its minutes, each right-aligned, so they read down the
// list.
const (
	tokensWidth  = 4 // "1.2M"
	minutesWidth = 3 // "60m"
	usageWidth   = tokensWidth + gridGap + 2 + minutesWidth
)

// usage is the row's usage columns, usageWidth wide: the tokens, and the
// cache's minutes left: gray, yellow in its last 20 minutes, red in its last 5. No count
// and no cache is no columns.
func (i agentItem) usage(th theme.Theme, style func(lipgloss.Style) lipgloss.Style) string {
	if i.tokens == "" && i.cache == "" {
		return ""
	}
	column := func(s lipgloss.Style, text string, w int) string {
		return style(s).Width(w).Align(lipgloss.Right).Render(text)
	}
	glyph := ""
	if i.cache != "" {
		glyph = th.Glyphs.Cache + " "
	}
	return column(th.Path, i.tokens, tokensWidth) + column(th.Path, glyph, gridGap+2) + column(i.cacheStyle(th), i.cache, minutesWidth)
}

// cacheStyle is the colour of the cache's minutes, on the row and in the pane.
func (i agentItem) cacheStyle(th theme.Theme) lipgloss.Style {
	switch i.urgency {
	case cacheCooling:
		return th.Warning
	case cacheExpiring:
		return th.Expiring
	}
	return th.Path
}

// cacheFact is what the pane says of the cache in words, in the characters of
// the row, which has no room for them. No cache is no text.
func (i agentItem) cacheFact() string {
	if i.cache == "" {
		return ""
	}
	out := "cold"
	if i.cache != coldMinutes {
		out = "cold in " + i.cache
	}
	if i.tokens != "" {
		out += " · " + i.tokens + " tokens"
	}
	return out
}

// worktree is the directory the agent works in when it is not the project's
// own, which is how a worktree shows. Whether it is the project's own is the
// core's to say, on the machine that read the agent: a view carries the
// directory only when it is not.
func (i agentItem) worktree() string {
	if dir := i.agent.State.Dir; dir != "" {
		return plain.Line(filepath.Base(dir))
	}
	return ""
}

// where leads the row's second line: the project, and the worktree. The
// project pane leaves the project out, as every row there shares it.
func (i agentItem) where(inPane bool) string {
	wt := i.worktree()
	if inPane {
		return wt
	}
	out := plain.Line(string(i.project.Name))
	if wt != "" {
		out += " · " + wt
	}
	return out
}

// name is the name the harness gives the agent, which Claude Code's peer
// messages address, or nothing. The pane shows it; the row leaves it out, as
// it repeats the project.
func (i agentItem) name() string {
	return plain.Line(i.agent.State.Name)
}

// filterValue is what a query over the rows matches: what the agent is on,
// then the second line as it reads, left to right. It holds only what the row
// draws, so every letter a query matches is lit.
func (i agentItem) filterValue(inPane bool) string {
	return i.text + " " + i.where(inPane)
}

// FilterValue is what the agent list's query matches.
func (i agentItem) FilterValue() string {
	return i.filterValue(false)
}

// agentList is the surface's second list.
type agentList struct {
	shown  bool            // the surface shows it in the project list's place
	list   list.Model      // its rows
	query  textinput.Model // its query, with its own cursor
	filter string          // that query, held here so a refresh can re-apply it
	top    bool            // it opened and the user has not acted on it: every reload puts the cursor on the row it opens on
	keep   []listedKey     // the rows a pick of `revier popup` named, listed whatever the filter says until the list closes
	place  bool            // the list chose the cursor's row; the next body sync places the list around it
	held   *heldRow        // the cursor's row before the runtime stopped answering, until it answers
	began  *heldRow        // the cursor's row as the query began, for the end of one that led to no agent
	back   *heldRow        // that row once it answered; the next body sync scrolls the list to where it was
}

// heldRow is the agent a row shows, the row's place in the list, and how far
// the list was scrolled.
type heldRow struct {
	key    listedKey
	at     int
	offset int
}

func newAgentScreen(th theme.Theme) agentList {
	return agentList{list: newAgentList(th), query: newPrompt(th, agentPlaceholder)}
}

// agentsResult is what a press on the agent list leaves for the surface.
type agentsResult struct {
	leave bool       // Esc with no query: the surface's own leave
	close *agentItem // del on a row: the agent whose tab is to close
	rest  bool       // the press is not the list's own: a key of the bar, or text for the query
}

func newAgentList(th theme.Theme) list.Model {
	l := newProjectList(th)
	l.SetDelegate(agentDelegate{theme: th, hover: -1})
	return l
}

// agentDelegate renders one row of the agent list. hover is the row the
// pointer is on, or -1, as on the project list's delegate.
type agentDelegate struct {
	theme theme.Theme
	hover int
}

// Height is two, as a project row's: the agent, and where it works under it.
func (d agentDelegate) Height() int                         { return 2 }
func (d agentDelegate) Spacing() int                        { return 0 }
func (d agentDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }

// listedStateWidth is the state column of an agent row: the state's glyph and
// a gap. The agent list's pane says the state in words.
const listedStateWidth = 2

func (d agentDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	it, ok := item.(agentItem)
	if !ok {
		return
	}
	sel := index == m.Index()
	// The list renders into a strings.Builder, which cannot fail.
	_, _ = fmt.Fprint(w, agentLines(d.theme, it, m.MatchesForItem(index), m.Width(), sel, index == d.hover && !sel, true, false))
}

// agentLines is an agent's row, in the agent list and in the project pane's
// Agents alike: its state, what it is on and how long ago it spoke, over
// where it works and the tokens and the cache, under the age. matches
// are the byte positions of filterValue the query matched. A selected or
// pointed-at row is lit on every line; cursor is whether the row's section has
// the focus. A selected row in a section without it keeps a faint bar and no
// band, as the project list does (cursorBar).
//
// inPane draws the row for the project pane: what the agent is on wraps
// under itself rather than being cut, and the second line leaves out the
// project, which every row there shares, and is left out where it would be
// blank. The list's rows are two lines high.
func agentLines(th theme.Theme, it agentItem, matches []int, width int, cur, over, cursor, inPane bool) string {
	sel := cur && cursor
	over = over && !sel
	style := rowStyle(th, sel, over)
	space := func(n int) string { return style(th.Path).Render(strings.Repeat(" ", max(n, 0))) }
	cell := func(s string, w int) string { return s + space(w-lipgloss.Width(s)) }

	bar := cursorBar(th, cur, sel, style)
	prefix := bar + space(1)
	indent := lipgloss.Width(prefix) + listedStateWidth

	// The state leads, as its glyph alone: the agent list is sorted by it,
	// and its pane says it in words. A word for the ascii glyphs alone would
	// be a second rule for one row. The age stands at the right edge, in a
	// column of its own, so the order within a state reads down it. A blank cell
	// after it keeps the row off the pane's divider, with an age or without one.
	status := it.agent.State.Status
	state := cell(style(statusStyle(th, status)).Render(statusGlyph(th, status)), listedStateWidth)
	age := space(rowMargin)
	if it.age != "" {
		age = space(gridGap) + style(th.Count).Render(it.age) + space(rowMargin)
	}
	room := width - indent - lipgloss.Width(age)

	name := th.ProjectName
	if !it.says {
		name = th.NameDim
	}
	if cur {
		name = name.Bold(true)
	}
	parts := []string{ellipsis(it.text, room)}
	if inPane {
		if wrapped := wrap(it.text, room); len(wrapped) > 0 {
			parts = wrapped
		}
	}
	lines := make([]string, 0, len(parts)+1)
	for i, from := range partOffsets(it.text, parts) {
		text := cell(highlight(parts[i], within(matches, from, len(parts[i])), style(name), style(th.Match)), room)
		if i == 0 {
			// Narrower than the state and the age, the line is cut, so a
			// click lands on the row drawn under the pointer.
			lines = append(lines, fill(clipTo(prefix+state+text+age, width), width, style))
		} else {
			lines = append(lines, fill(bar+space(indent-1)+text, width, style))
		}
	}

	// The usage stands under the age, the two ending at the same cell, and
	// where gives way to it when the line is short of room.
	where, from := it.where(inPane), len(it.text)+1
	usage := it.usage(th, style)
	// The name is not drawn, but an agent its harness names is one whose
	// usage comes once its detail is read: keeping its second line keeps the
	// row from growing a line when the detail comes.
	if inPane && where == "" && usage == "" && it.name() == "" {
		return strings.Join(lines, "\n")
	}
	lit := func(s string, from int) string {
		return highlight(s, within(matches, from, len(s)), style(th.Path), style(th.Match))
	}
	right := ""
	if usage != "" && usageWidth <= width-indent-1 {
		right = usage + space(1)
	}
	room = width - indent - lipgloss.Width(right)
	if right != "" {
		room -= gridGap
	}
	// The project is a step brighter than the worktree after it: it is what
	// the list's second lines are read down for.
	text := ellipsis(where, room)
	cut := 0
	if project := plain.Line(string(it.project.Name)); !inPane {
		cut = len(text)
		if strings.HasPrefix(text, project) {
			cut = len(project)
		}
	}
	project := th.NameDim
	if it.outside {
		project = th.Outside
	}
	second := bar + space(indent-1) +
		highlight(text[:cut], within(matches, from, cut), style(project), style(th.Match)) +
		lit(text[cut:], from+cut)
	second += space(width-lipgloss.Width(second)-lipgloss.Width(right)) + right

	return strings.Join(append(lines, fill(second, width, style)), "\n")
}

// partOffsets is where each of the parts wrap cut text into starts in it, in
// bytes, as the filter counts its matches. wrap drops the spaces it breaks
// at, so each part is looked for from where the one before it ended.
func partOffsets(text string, parts []string) []int {
	out := make([]int, len(parts))
	from := 0
	for i, part := range parts {
		if at := strings.Index(text[from:], part); at >= 0 {
			from += at
		}
		out[i] = from
		from = min(from+len(part), len(text))
	}
	return out
}

// listedRank is the order of the states on the agent list: the agents
// working, then the ones at rest, blocked, failed, done or idle, as one
// group, and the ones whose state nothing says.
var listedRank = map[revier.Status]int{
	revier.StatusWorking: 0,
	revier.StatusBlocked: 1,
	revier.StatusError:   1,
	revier.StatusDone:    1,
	revier.StatusIdle:    1,
	revier.StatusUnknown: 2,
}

// cacheTier is how the prompt cache of an agent at rest stands at now: warm,
// cold, or not said, which a harness with no cache gives.
type cacheTier int

const (
	cacheWarm cacheTier = iota
	cacheCold
	cacheUnsaid
)

// atRest reports whether the agent is out of a turn: it is blocked, failed,
// done or idle. It waits for the user (Status.WaitsForYou) in all but idle.
func (i agentItem) atRest() bool {
	s := i.agent.State.Status
	return s.WaitsForYou() || s == revier.StatusIdle
}

func (i agentItem) cacheTier(now time.Time) cacheTier {
	switch until := i.detail.CacheUntil; {
	case until.IsZero():
		return cacheUnsaid
	case until.After(now):
		return cacheWarm
	}
	return cacheCold
}

// listedOrder is the order of the agent list, and of the project pane's
// Agents, at now. An agent at rest whose cache is warm stands by when the
// cache goes cold, the soonest first: a prompt to it before then costs the
// least. One whose cache is cold, and after them one whose harness says no
// cache, stand by when it spoke, the latest first. A working agent speaks
// all the time, and a row that moved on every line would not be readable, so
// those stand by project and panel, and so does an agent whose state nothing
// says.
func listedOrder(now time.Time) func(a, b agentItem) int {
	return func(a, b agentItem) int {
		byProject := cmp.Compare(a.project.Name, b.project.Name)
		if by := cmp.Compare(listedRank[a.agent.State.Status], listedRank[b.agent.State.Status]); by != 0 {
			return by
		}
		if !a.atRest() {
			return byProject
		}
		ta, tb := a.cacheTier(now), b.cacheTier(now)
		switch {
		case ta != tb:
			return cmp.Compare(ta, tb)
		case ta == cacheWarm:
			return cmp.Or(a.detail.CacheUntil.Compare(b.detail.CacheUntil), byProject)
		}
		return cmp.Or(latestFirst(a.detail.At, b.detail.At), byProject)
	}
}

// latestFirst orders two moments the latest first, and a moment nothing
// says after every other.
func latestFirst(a, b time.Time) int {
	switch {
	case a.Equal(b):
		return 0
	case a.IsZero():
		return 1
	case b.IsZero():
		return -1
	}
	return b.Compare(a)
}

// agentItems is every agent of the projects the filter selects, every agent
// that waits for the user in the others, and every row keep names, as the
// agent list orders them (listedOrder).
func agentItems(views []revier.ProjectView, filter core.Filter, keep []listedKey, details map[agentKey]revier.AgentDetail, now time.Time) []list.Item {
	var items []agentItem
	for _, v := range views {
		outside := !filter.Holds(v.Project.Tags)
		for _, a := range v.Agents {
			kept := slices.Contains(keep, listedKey{project: v.Project.Name, agent: keyOf(a)})
			if outside && !a.State.Status.WaitsForYou() && !kept {
				continue
			}
			it := newAgentItem(a, v.Project, details[keyOf(a)], now)
			it.outside = outside
			items = append(items, it)
		}
	}
	slices.SortStableFunc(items, listedOrder(now))
	out := make([]list.Item, len(items))
	for i, it := range items {
		out[i] = it
	}
	return out
}

// shortAgo is how long before now a moment was, as a row's age column says
// it: one number and one letter. A moment nothing says is no age at all.
func shortAgo(now, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	switch d := now.Sub(t); {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	default:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	}
}

// reloadAgents puts the current survey and what the agents said into the
// agent list, keeping the query. The cursor stays on its agent through every
// reordering, so the mirror beside it does not change under the reader; an
// agent that left hands the cursor to the row that took its place, as a
// project that closed does.
func (m *Model) reloadAgents() {
	if m.agents.shown {
		m.agents.reload(agentItems(m.views, m.tagFilter, m.agents.keep, m.pane.said(), m.now()), runtimeSilent(m.core, m.report) != "", m.body.YOffset())
	}
}

// reload puts items into the list, keeping the query and the cursor's agent.
// While the user has not acted on a list that just opened, or with no agent to
// stay on, the cursor goes to the row the list opens on instead, or with a query
// to the one the query chooses: a survey can start the agent it was on working.
//
// silent is a runtime that did not answer: which agents run is unknown, not
// none (decisions/0206). Its empty list leaves the cursor's agent held until it
// answers. offset is how far the body is scrolled.
func (al *agentList) reload(items []list.Item, silent bool, offset int) {
	it, had := al.selected()
	if had && !al.top {
		al.held = &heldRow{key: it.key(), at: al.list.Index(), offset: offset}
	}
	al.list.Filter = ranked(func(i int) int { return listedRank[items[i].(agentItem).agent.State.Status] })
	_ = al.list.SetItems(items)
	if al.filter != "" {
		al.list.SetFilterText(al.filter)
	}
	if silent {
		return
	}
	switch {
	case al.top || al.held == nil && al.filter == "":
		al.selectOpenRow()
	case al.held == nil:
		al.selectWorthALook()
	default:
		al.selectHeld()
	}
	if !had {
		al.back = al.held
	}
	al.held = nil
}

// selectOpenRow puts the cursor on the row the list opens on: the first done
// agent in the list's order (listedOrder), the one whose cache goes cold
// soonest while a cache is warm, since done is a result the user has not seen
// yet. With no done agent it is the first of the agents most worth a look, by
// the agentRank the project pane chooses by: the cursor passes over the
// working agents to the first agent at rest, since a working agent needs
// nothing from the user yet.
func (al *agentList) selectOpenRow() {
	if !al.selectFirst(revier.StatusDone) {
		al.selectWorthALook()
	}
	al.place = true
}

// selectFirst puts the cursor on the first row in view whose agent is in
// state s, and reports whether there is one.
func (al *agentList) selectFirst(s revier.Status) bool {
	for i, item := range al.list.VisibleItems() {
		if it, ok := item.(agentItem); ok && it.agent.State.Status == s {
			al.list.Select(i)
			return true
		}
	}
	return false
}

// selectWorthALook puts the cursor on the first of the rows in view most
// worth a look, by agentRank. The rows of the project the query names come
// before every other row, and the rows that hold the query whole before those
// that hold its letters apart, as in ranked.
func (al *agentList) selectWorthALook() {
	const (
		named = iota
		whole
		apart
	)
	best, bestMatch, bestRank := 0, apart, len(agentRank)
	for i, item := range al.list.VisibleItems() {
		it, ok := item.(agentItem)
		if !ok {
			continue
		}
		match := apart
		switch {
		case strings.EqualFold(al.filter, string(it.project.Name)):
			match = named
		case al.filter == "" || wholeMatch(al.filter, it.FilterValue()) != nil:
			match = whole
		}
		rank := agentRank[it.agent.State.Status]
		if match < bestMatch || match == bestMatch && rank < bestRank {
			best, bestMatch, bestRank = i, match, rank
		}
	}
	al.list.Select(best)
}

// selected is the row under the cursor.
func (al *agentList) selected() (agentItem, bool) {
	it, ok := al.list.SelectedItem().(agentItem)
	return it, ok
}

// selectHeld puts the cursor on the held row's agent, or where that agent left on
// the row that took its place.
func (al *agentList) selectHeld() {
	if !al.selectKey(al.held.key) {
		al.list.Select(clampRow(al.held.at, len(al.list.VisibleItems())))
	}
}

// onRow is the row the cursor is on, or was on before the runtime stopped
// answering, and nil with neither.
func (al *agentList) onRow() *heldRow {
	if it, ok := al.selected(); ok {
		return &heldRow{key: it.key(), at: al.list.Index()}
	}
	return al.held
}

// selectKey puts the cursor on a row, and reports whether the list holds it.
func (al *agentList) selectKey(key listedKey) bool {
	for i, item := range al.list.VisibleItems() {
		if it, ok := item.(agentItem); ok && it.key() == key {
			al.list.Select(i)
			return true
		}
	}
	return false
}

// switchList is the switch key and its button: the other list takes the
// surface. The agent list opens with no query, on the row selectOpenRow
// chooses; the project list is as it was left.
//
// Which row that is is known once every agent's last word is read, and that
// answer comes after the list is drawn. Until a complete answer, or the bound
// of partial ones, has come, every reload chooses the row again, unless the
// user acts on the list first (took). An answer from when the list was last
// open does not count for this opening.
func (m Model) switchList() (tea.Model, tea.Cmd) {
	m.err = nil
	m.pane.restartBound()
	m.toList()
	m.agents.shown, m.agents.keep = !m.agents.shown, nil
	if !m.agents.shown {
		return m, nil
	}
	m.agents.setFilter("")
	m.agents.top, m.agents.held = true, nil
	m.pane.reopen()
	m.reloadAgents()
	return m, m.agents.query.Focus()
}

// switchButton is the bar's first button: the list the switch key goes to,
// and the key. In the popup the key is the desktop's, which a configuration
// can change.
func (m Model) switchButton() barAction {
	label := "agents"
	if m.agents.shown {
		label = "projects"
	}
	return barAction{label: label, key: switchKey(m.popup, m.here(), m.config.ui), run: Model.switchList}
}

// switchKey is the key that switches lists, as the user presses it: the
// desktop's trigger key in the popup, and alt+space in any other terminal. It is
// empty in the popup that shows another machine: ui is that machine's, and which
// key opens revier on the desktop the person sits at is not known there.
func switchKey(popup bool, here string, ui config.UI) string {
	if popup && here != thisMachine {
		return ""
	}
	if popup {
		if trigger, err := (&config.Config{UI: ui}).TriggerKey(); err == nil {
			return string(trigger)
		}
	}
	return string(switchChord)
}

// agentsKey is every press on the agent list, and what it left for the
// surface. The rows are agents, so Enter goes to one and del closes one; the
// keys that act on a project - its screen, its targets - have no row to act on
// here.
func (m Model) agentsKey(msg keyPress) (tea.Model, tea.Cmd) {
	m.err = nil
	// Esc turns a later page of the top line back first, as on the project
	// list: with no query it would hide or quit the surface at once.
	if key.Matches(msg, m.keys.Back) && m.barTurned() {
		m.barTurn = 0
		return m, nil
	}
	res, cmd := m.agents.key(m.surface(), msg)
	switch {
	case res.leave:
		cmd := m.leave()
		return m, cmd
	case res.close != nil:
		return m.planClose(agentClose(*res.close, false))
	case !res.rest:
		return m, cmd
	}
	if switches(msg) {
		return m.switchList()
	}
	if next, cmd, ok := m.barKey(msg); ok {
		return next, cmd
	}
	cmd = m.agents.edit(msg)
	return m, cmd
}

// key is every press the list itself takes: the movement keys, Enter, del
// and Esc.
func (al *agentList) key(sf surface, msg keyPress) (agentsResult, tea.Cmd) {
	al.top = false
	if by, ok := sf.keys.move(msg, func(int) int { return sf.page }); ok {
		moveRow(&al.list, by)
		return agentsResult{}, nil
	}
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return agentsResult{}, tea.Quit
	case key.Matches(msg, sf.keys.Back):
		if al.filter != "" {
			al.setFilter("")
			return agentsResult{}, nil
		}
		return agentsResult{leave: true}, nil
	case key.Matches(msg, sf.keys.Enter):
		return agentsResult{}, al.goSelected(sf)
	case key.Matches(msg, sf.keys.Close) && atEnd(&al.query):
		if it, ok := al.selected(); ok {
			return agentsResult{close: &it}, nil
		}
		return agentsResult{}, nil
	}
	return agentsResult{rest: true}, nil
}

// edit feeds a key to the query, and filters again if it changed.
func (al *agentList) edit(msg keyPress) tea.Cmd {
	if !promptKey(msg) {
		return nil
	}
	next, cmd := al.query.Update(msg.input())
	al.query = next
	if next.Value() != al.filter {
		al.setFilter(next.Value())
	}
	return cmd
}

// setFilter is every change to the query, and selects the match most worth a
// look: the matches keep the order's groups, so a working agent can stand
// above the agent typed for. A query that loses its last letters, one or all of
// them, leaves the cursor on the agent it led to. The end of one that led to none
// goes back to the agent it began on.
func (al *agentList) setFilter(q string) {
	on := al.onRow()
	if al.filter == "" {
		al.began = on
	}
	shorter := strings.HasPrefix(al.filter, q)
	al.filter = q
	if al.query.Value() != q {
		al.query.SetValue(q)
	}
	if q != "" {
		al.held = nil
		al.list.SetFilterText(q)
		if shorter && on != nil {
			al.held = on
			if al.selectKey(on.key) {
				return
			}
		}
		al.selectWorthALook()
		return
	}
	al.list.ResetFilter()
	if al.held = cmp.Or(on, al.began); al.held != nil {
		al.selectHeld()
	}
}

// goSelected is Enter, or a double click, on a row: the agent's tab comes to
// the front, as from the pane's Agents, and the query that found it ends.
func (al *agentList) goSelected(sf surface) tea.Cmd {
	it, ok := al.selected()
	if !ok {
		return nil
	}
	p, ok := core.ProjectNamed(sf.projects, it.project.Name)
	if !ok {
		return nil
	}
	al.setFilter("")
	return goAgent(sf.core, p, it.agent, sf.errands)
}

// goAgent brings an agent to the front. errands is Model.errands at the press.
func goAgent(c *core.Core, p core.Project, agent revier.AgentView, errands int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), core.BindWait)
		defer cancel()
		err := c.GoAgent(ctx, p.Name, agent)
		if !refused(p, err) {
			err = failOn("go to agent", p, err)
		}
		return actedMsg{err: err, errands: errands}
	}
}

// pane is the pane beside the list, rows lines high: the agent under the
// cursor, the actions line under its facts, then its terminal as the mirror
// holds it, under the heading the project pane gives it. at is the line the
// actions stand on, -1 with no agent; copies are the copy buttons among the
// facts, and lit is the one the pointer is over, -1 for none.
func (al *agentList) pane(sf surface, mi *mirror, now time.Time, rows, lit int, actions func(agentItem) string) (text string, at int, copies []copySpot) {
	it, ok := al.selected()
	if silent := runtimeSilent(sf.core, sf.report); !ok && silent != "" {
		return hang("", "The agents show here once "+sf.core.Runtime.Name()+" can list them.", sf.pane, sf.theme.NameDim), -1, nil
	}
	if !ok && len(al.list.Items()) == 0 {
		return hang("", "Enter on a project in the project list opens it, and its agents show here.", sf.pane, sf.theme.NameDim), -1, nil
	}
	if !ok {
		return "", -1, nil
	}
	facts, copies := agentFacts(sf.spun, it, now, sf.pane, lit)
	at = lineCount(facts)
	facts += actions(it)
	// The heading comes with a row for the screen under it. One is enough here,
	// where the screen is what the pane is for; the project pane asks for more
	// (minMirrorRows).
	room := max(rows-strings.Count(facts, "\n")-2, 0)
	screen := mi.view(sf.theme, it.key(), sf.pane, room)
	if room == 0 {
		return facts, at, copies
	}
	return facts + heading(sf.theme, "Screen", sf.pane) + screen, at, copies
}

// copySpot is a copy button of the agent list's pane: the pane line it is
// on, the columns of the pane's content it covers, and the text a click on
// it puts on the clipboard.
type copySpot struct {
	line, start, end int
	text             string
}

// agentFacts is the head of the agent list's pane, laid out as a project's
// is: the agent in the title's place, and its project among the lines under
// it. The values a user takes elsewhere, the address, the mention and the
// session, carry a copy button after them, the lit one drawn as the pointer
// is over it.
func agentFacts(th theme.Theme, it agentItem, now time.Time, w, lit int) (string, []copySpot) {
	var b strings.Builder
	var copies []copySpot
	line := func(label, value string, style lipgloss.Style) {
		b.WriteString(hang(th.Label.Render(pad(label, detailLabelWidth)), value, w, style))
		b.WriteString("\n")
	}
	// The button follows the value's last line, or stands on a line of its
	// own under it where that line has no room for it.
	copyLine := func(label, value string, lines []string, style lipgloss.Style) {
		button := th.ProjectName
		if lit == len(copies) {
			button = th.OnHover(button).Bold(true)
		}
		glyph := th.Glyphs.Copy
		start := detailLabelWidth + lipgloss.Width(lines[len(lines)-1]) + 1
		text := hangLines(th.Label.Render(pad(label, detailLabelWidth)), lines, style)
		if start+lipgloss.Width(glyph) > w {
			start = detailLabelWidth
			text += "\n" + strings.Repeat(" ", start)
		} else {
			text += " "
		}
		copies = append(copies, copySpot{
			line: lineCount(b.String()) + strings.Count(text, "\n"), start: start, end: start + lipgloss.Width(glyph), text: value,
		})
		b.WriteString(text + button.Render(glyph) + "\n")
	}

	// What the agent is on is said whole, wrapped under itself: the row cuts
	// it, and this is where it is read. A harness's name says nothing it is
	// on, and is as dim here as on the row.
	what := th.Header
	if !it.says {
		what = th.NameDim
	}
	line("Agent", it.text, what)
	b.WriteString(th.Border.Render(strings.Repeat("─", w)))
	b.WriteString("\n")

	status := it.agent.State.Status
	line("Status", statusLabel(th, status), statusStyle(th, status))
	if status == revier.StatusUnknown {
		line("", "if a probe failed, "+logsKey+" shows why in the log", th.Meta)
	}
	line("Project", string(it.project.Name), th.ProjectName)
	address := plain.Line(core.Address(it.project.Name, it.agent.Target, it.agent.Panel))
	copyLine("Address", address, wrapAfter(address, ":", w-detailLabelWidth), th.Path)
	path := it.project.Path
	if it.agent.State.Dir != "" {
		path = it.agent.State.Dir
	}
	b.WriteString(pathLine(th, "Path", config.ContractHome(path), w, th.Path))
	if it.project.GitURL != "" {
		b.WriteString(pathLine(th, "Git URL", it.project.GitURL, w, th.Path))
	}
	// The row stays closed, as the project pane's does, so many tags cannot
	// push the mirror off a pane that does not scroll; the project pane opens
	// it.
	if tags := core.SortedTags(it.project.Tags); len(tags) > 0 {
		row, _ := tagsRow(th, tags, core.TagDoc{}, w, false, false)
		b.WriteString(row)
	}
	line("Harness", harnessOf(it.agent), th.Path)
	if model := plain.Line(it.detail.Model); model != "" {
		line("Model", model, th.Path)
	}
	// A harness with a form to message the agent by gives its name in that
	// form, the one to copy into a prompt; any other shows the name as it is.
	if mention := plain.Line(it.agent.State.Mention); mention != "" {
		copyLine("Message", mention, wrap(mention, w-detailLabelWidth), th.Path)
	} else if name := it.name(); name != "" {
		line("Name", name, th.Path)
	}
	if session := plain.Line(string(it.agent.State.Session)); session != "" {
		copyLine("Session", session, wrap(session, w-detailLabelWidth), th.Path)
	}
	if at := it.detail.At; !at.IsZero() {
		line("Last", spokeAt(now, at), th.Path)
	}
	if cache := it.cacheFact(); cache != "" {
		line("Cache", cache, it.cacheStyle(th))
	}
	return b.String(), copies
}

// spokeAt is when an agent spoke last, for the pane: the time of day, the
// day too when it was not today, and how long ago.
func spokeAt(now, t time.Time) string {
	t = t.In(now.Location())
	layout := "15:04"
	if y, mo, d := t.Date(); y != now.Year() || mo != now.Month() || d != now.Day() {
		layout = "2 Jan 15:04"
	}
	return t.Format(layout) + ", " + ago(now, t)
}

// totals is the agents under the rule counted by state, for the totals the
// rule carries: the rows the query left.
func (al *agentList) totals() map[revier.Status]int {
	counts := map[revier.Status]int{}
	for _, item := range al.list.VisibleItems() {
		if it, ok := item.(agentItem); ok {
			counts[it.agent.State.Status]++
		}
	}
	return counts
}

// help is the footer on the agent list. An empty list has no agent for
// enter, del, the pause or the close to act on; where the tag filter is why
// it is empty, the key that changes it stays. esc is what Esc does now, in
// one word (Model.agentsEsc).
func (al *agentList) help(k keyMap, filtered bool, esc string) []key.Binding {
	if len(al.list.VisibleItems()) == 0 {
		keys := []key.Binding{helpKey("esc", esc)}
		if filtered {
			keys = append(keys, k.Filter)
		}
		return append(keys, k.Quit)
	}
	return []key.Binding{
		helpKey("enter", "go to agent"),
		helpKey("esc", esc),
		k.Close,
		helpKey(pauseKey, "pause agent"),
		helpKey(shutdownBarKey, "close agent"),
		k.Quit,
	}
}

// paneButton is a button of the agent list's pane, or of a screen's own bar:
// what it says, and the press a click on it is, so a click does what its key
// does.
type paneButton struct {
	label string
	press tea.KeyPressMsg
}

// agentButtons are the agent list's pane's buttons: the pause and the close
// of the agent under the cursor.
var agentButtons = []paneButton{
	{label: "pause", press: pressOf('p', tea.ModAlt)},
	{label: "close", press: pressOf('q', tea.ModAlt)},
}

// actionCells are the columns of the pane's content each button covers, in
// the order of agentButtons. The first starts where the name button of the
// project pane does.
func actionCells() [][2]int {
	cells := make([][2]int, len(agentButtons))
	x := nameButtonStart
	for i, a := range agentButtons {
		label, hint := barText(barAction{label: a.label, key: a.press.String()}, "")
		w := lipgloss.Width(label + hint)
		cells[i] = [2]int{x, x + w}
		x += w + lipgloss.Width(barSeparator)
	}
	return cells
}

// agentActions is the pane's Actions line under the agent's facts. The pause
// button's word is dim where a pause would ask the agent nothing.
func (m Model) agentActions(it agentItem) string {
	th, w := *m.theme, m.paneCols()-paneChrome
	dim := m.agentPauseAsksNothing(it)
	var b strings.Builder
	b.WriteString(th.Label.Render(pad("Actions", nameButtonStart)))
	for i, a := range agentButtons {
		if i > 0 {
			b.WriteString(th.Path.Render(barSeparator))
		}
		label, hint := th.ProjectName, th.Help
		if i == 0 && dim {
			label = th.NameDim
		}
		if m.over.is(hoverAction, i) {
			label, hint = th.OnHover(label).Bold(true), th.OnHover(hint)
		}
		text, k := barText(barAction{label: a.label, key: a.press.String()}, "")
		b.WriteString(label.Render(text) + hint.Render(k))
	}
	return clipTo(b.String(), w) + "\n"
}

// copyButtonAt is the copy button of the agent list's pane under a terminal
// column on a pane line, if one is there.
func (m Model) copyButtonAt(x, line int) hovered {
	_, mc := m.margins()
	cx := x - mc - m.listWidth() - paneChrome
	for i, c := range m.copyAt {
		if line == c.line && cx >= c.start && cx < c.end {
			return hovered{kind: hoverCopy, index: i}
		}
	}
	return hovered{}
}

// actionAt is the button of the agent list's pane under a terminal column,
// if one is there.
func (m Model) actionAt(x int) hovered {
	_, mc := m.margins()
	cx := x - mc - m.listWidth() - paneChrome
	for i, c := range actionCells() {
		if cx >= c[0] && cx < c[1] {
			return hovered{kind: hoverAction, index: i}
		}
	}
	return hovered{}
}
