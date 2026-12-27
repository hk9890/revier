package tui

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// projectItem is one project in the list. The view is carried whole, so the
// delegate renders from the survey and never looks anything up. Before the
// first survey answers the view is the files' alone, and the row says so by
// carrying no mark: a stopped mark on ninety rows for half a second would be
// a claim, and a wrong one for every project that is open. A project whose
// host did not answer the last survey carries none either.
type projectItem struct {
	view       revier.ProjectView
	unsurveyed bool
	// open is a project that is open, or was at the last answer of a host that
	// does not answer now (Model.recall).
	open bool
	// unknown is a project that can be open: no survey has looked for it, or one
	// could not say (Model.unknown).
	unknown bool
	// unloaded is why the project's file does not load, as one line (reasonOf).
	unloaded string
	// builtin is the project revier builds in, which no file declares.
	builtin bool
	// outside is a project the tag filter hides, listed because an agent
	// there waits for the user, or because the surface wrote it or starts
	// on it.
	outside bool
}

// FilterValue is what the fuzzy filter matches. Only the name: a path or an
// activity string would make a keystroke select something the user cannot see
// a reason for.
func (i projectItem) FilterValue() string { return string(i.view.Project.Name) }

// newProjectList is the picker. Filtering is on but its own filter bar is
// hidden, because the surface renders the filter in the header and feeds the
// text in itself (setFilter) - the list never sees a rune key.
func newProjectList(th theme.Theme) list.Model {
	l := list.New(nil, projectDelegate{theme: th, hover: -1}, 0, 0)
	l.SetShowTitle(false)
	l.SetShowStatusBar(false)
	l.SetShowHelp(false)
	l.SetShowFilter(false)
	l.SetShowPagination(false)
	l.SetFilteringEnabled(true)
	l.Filter = ranked(ungrouped)
	l.DisableQuitKeybindings()
	return l
}

// projectDelegate renders one row: a state mark, the name, and the
// project's agents counted by state.
//
// hover is the row the pointer is on, or -1. It is set on the delegate
// rather than read from the model because the list component renders through
// the delegate and hands it nothing but the row. rest is a list the focus has
// left for the pane: its selected row keeps a faint bar, to say which project
// the pane shows, and no band, because one band on the screen says where
// Enter acts. column is the width of the project column, measured over every
// row once for the draw (measured); zero measures it on each ask.
//
// busy is the projects revier is at work on (Model.busy). It is no field of the
// row, as it changes between two reloads of the list.
type projectDelegate struct {
	theme  theme.Theme
	hover  int
	rest   bool
	column int
	busy   map[revier.ProjectName]bool
}

// measured is the delegate with the project column of the list measured
// once: every row asks for it, and measuring it reads every row.
func (d projectDelegate) measured(m list.Model) projectDelegate {
	d.column = d.projectColumn(m)
	return d
}

// Height is two: the name line and the path under it. The path is what tells
// two checkouts of the same name apart (os_list_json.py:476 renders the same
// two lines). One line, with the path beside the name, fitted twice the rows
// and read as a busy table where two lines read as one block a project.
func (d projectDelegate) Height() int { return 2 }

func (d projectDelegate) Spacing() int                        { return 0 }
func (d projectDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }

func (d projectDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	it, ok := item.(projectItem)
	if !ok {
		return
	}
	th := d.theme
	cur := index == m.Index()
	sel := cur && !d.rest
	over := index == d.hover && !sel

	style := rowStyle(th, sel, over)

	v := it.view
	width := m.Width()
	// The mark says whether the project is open, or that revier is at work on
	// it, and nothing else: what its agents are doing is the right-hand side's,
	// as counts by state.
	mark, markStyle, name := th.Glyphs.Stopped, th.Path, th.NameDim
	switch {
	case it.unsurveyed, it.unknown:
		mark = strings.Repeat(" ", lipgloss.Width(mark))
	case v.Held():
		mark, markStyle, name = th.Glyphs.Running, th.Open, th.ProjectName
	}
	if d.busy[v.Project.Name] {
		mark, markStyle = th.Glyphs.Working, th.Path
	}
	if it.outside {
		name = th.Outside
	}
	if cur {
		name = name.Bold(true)
	}
	// The bar runs down both lines, so the selection is one block and not a
	// name with a path that happens to sit under it.
	bar := cursorBar(th, cur, sel, style)
	gap := style(th.Path).Render(" ")
	prefix := bar + gap + style(markStyle).Render(mark) + gap
	if th.Glyphs.Folder != "" {
		// The column says where the checkout is: here or not here; or that
		// there is none, revier's own project. Every row draws it: a blank on
		// the rows here and a mark on the others read as a column with gaps,
		// not as the others standing out.
		folder, folderStyle := th.Glyphs.Folder, th.Count
		switch {
		case it.builtin:
			folder, folderStyle = th.Glyphs.Builtin, th.Accent
		case !v.PathExists:
			folder, folderStyle = th.Glyphs.NoFolder, th.PathMissing
		}
		prefix += style(folderStyle).Render(folder) + gap
	}
	indent := lipgloss.Width(prefix)

	// The row is a table of two columns: the project - its name, and its
	// path under it - and the agents, counted by state on the first line.
	// The agent column says agent state and nothing else: what is open, and a
	// checkout that is missing, are the pane's to say. The agent column has a
	// fixed width and sits at the right edge, with its text left-aligned
	// inside it, so the counts line up in one column whatever the names and
	// paths beside them do. Nothing from the project column crosses a count:
	// a name runs into the slots its row leaves empty and stops before the
	// first count. The path under the name has the line to itself, and is
	// cut in the middle to the row's edge.
	//
	// The agent column keeps the room for every state's count before a path
	// gets more (projectColumn): a column sized to the worst state alone would
	// hide the other agents, and the totals over it would count one state of
	// six.
	// Below that the agent column shrinks, to the worst state's count, and
	// keeps that at every width: it is how a row says it needs you. Where
	// it starts is agentGeometry's to say, so the rule's totals stand in the
	// same columns as these counts.
	agentAt, agentCol := d.agentGeometry(m)
	projectCol := width - indent
	if agentCol > 0 {
		projectCol = agentAt - gridGap - indent
	}
	cell := func(s string, w int) string {
		return s + style(th.Path).Render(strings.Repeat(" ", max(w-lipgloss.Width(s), 0)))
	}

	// A name cut to its column ends in a mark: a cut with none reads as the
	// whole name, and a wrong name is how the wrong editor opens.
	nameIn := func(w int) string {
		label := string(v.Project.Name)
		text, matches := ellipsis(label, w), m.MatchesForItem(index)
		if text != label {
			matches = within(matches, 0, len(text)-len("…"))
		}
		return highlight(text, matches, style(name), style(th.Match))
	}

	// The name has the room up to the row's first count, so the slots of
	// the states the row has no agent in are the name's, and a row with no
	// agent has the line to the edge's margin.
	pieces := agentPieces(th, statusCounts(v), agentCol)
	first := prefix + nameIn(width-indent-rowMargin)
	if len(pieces) > 0 {
		room := projectCol + pieces[0].at
		first = prefix + cell(nameIn(room), room+gridGap) + agentColumn(th, pieces, pieces[0].at, style)
	}
	// The path line holds nothing else, so the path has the row's
	// room to the edge's margin: cut to the name column, it lost its middle
	// as the agent column came and got it back as the column went.
	// A file that did not load has no path, and the pane that says why is
	// off the screen on a narrow terminal: the line says it, and starts the
	// reason. A missing path stays grey: a third of the rows in PathMissing's
	// colour from end to end read as a list of errors.
	pathCol := width - indent - rowMargin
	under := style(th.Path).Render(elide(config.ContractHome(v.Project.Path), pathCol))
	if v.Project.Path == "" && it.unloaded != "" {
		under = style(th.PathMissing).Render(ellipsis("does not load: "+it.unloaded, pathCol))
	}
	second := bar + style(th.Path).Render(strings.Repeat(" ", indent-1)) + under

	// The list renders into a strings.Builder, which cannot fail.
	_, _ = fmt.Fprint(w, fill(first, width, style)+"\n"+fill(second, width, style))
}

// cursorBar is the column a row's cursor bar stands in: the bar where the
// row is selected in the section with the focus, the kept mark, faint, where
// it is the row a section without the focus keeps, and a blank otherwise.
// style is the row's own, so the blank carries its background.
func cursorBar(th theme.Theme, cur, sel bool, style func(lipgloss.Style) lipgloss.Style) string {
	switch {
	case sel:
		return th.Cursor.Render(th.Glyphs.Cursor)
	case cur:
		return style(th.Label).Render(th.Glyphs.Kept)
	}
	return style(th.Path).Render(" ")
}

// The table's measures: the gap between its columns, the gap between two
// slots of the agent column, the digits an agent count is padded to, the
// most the agent column takes, the most the project column asks for, and the
// most of it a name takes. The agent column has what the counts of all six
// states need, and its slots stand closer than the columns, so the six fit
// beside the least project column on the narrowest list a pane leaves. The project column asks for its widest
// name or path up to a width that holds most paths, and a name longer than its
// cap is cut so its row alone pays for it. A row leaves the last column free
// before the pane's border, as the rule over it does.
const (
	rowMargin       = 1
	gridGap         = 2
	slotGap         = 1
	countWidth      = 2
	maxAgentWidth   = 30
	maxProjectWidth = 48
	maxNameWidth    = 32
)

// agentGeometry is where a row's agent column starts and how wide it is. It
// is read off the list rather than off one row, so Render and the rule that
// draws its totals over the same column both ask it: the column sits at the
// right edge, so its width decides its start. A start of zero is a list with
// no room for the column at all.
func (d projectDelegate) agentGeometry(m list.Model) (start, room int) {
	indent := rowIndent(d.theme)
	if d.column == 0 {
		d = d.measured(m)
	}
	room = min(maxAgentWidth, m.Width()-indent-gridGap-d.column)
	if room < 1 {
		return 0, 0
	}
	return m.Width() - room, room
}

// rowIndent is the width of a row's prefix: the selection bar, the state mark
// and the folder glyph, each followed by a gap. Every glyph that shares a
// column is one width, so the prefix is as wide for one row as for the next.
func rowIndent(th theme.Theme) int {
	indent := 1 + 1 + lipgloss.Width(th.Glyphs.Stopped) + 1
	if th.Glyphs.Folder != "" {
		indent += lipgloss.Width(th.Glyphs.Folder) + 1
	}
	return indent
}

// projectColumn is the width the project column asks for: the widest name
// or path on the list, within its cap. Where any row has an agent it leaves
// the agent column the room of all six states' slots, whichever states the
// agents are in now: a column sized to the states of the moment moved the
// counts and cut the paths anew each time one agent changed state. A path
// wider than what is left is cut in the middle, which keeps the directory
// that tells two checkouts apart. A name runs on into the slots its row
// leaves empty. The column keeps minProjectWidth: below that the counts give
// way first, down to one slot, which they keep at every width.
func (d projectDelegate) projectColumn(m list.Model) int {
	col, agents := 0, false
	for _, item := range m.VisibleItems() {
		it, ok := item.(projectItem)
		if !ok {
			continue
		}
		col = max(col, min(lipgloss.Width(string(it.view.Project.Name)), maxNameWidth), lipgloss.Width(config.ContractHome(it.view.Project.Path)))
		agents = agents || !it.unsurveyed && len(it.view.Agents) > 0
	}
	col = min(col, maxProjectWidth)
	if !agents {
		return col
	}
	rest := m.Width() - rowIndent(d.theme) - gridGap - rowMargin
	slot := statusGlyphWidth(d.theme) + 1 + countWidth
	return min(col, max(rest-countsWidth(d.theme), minProjectWidth), rest-slot)
}

// minProjectWidth is the least a path gives way to the agents' counts: an
// elided path narrower than that says little of where the checkout is.
const minProjectWidth = 16

// countsWidth is the columns the agent counts take with every state in its
// slot, up to the end of the last slot: the rule's total over a one-digit
// count can have two digits.
func countsWidth(th theme.Theme) int {
	slot := statusGlyphWidth(th) + 1 + countWidth
	return len(statusOrder)*(slot+slotGap) - slotGap
}

// statusGlyphWidth is the widest of the states' glyphs: a slot holds any.
func statusGlyphWidth(th theme.Theme) int {
	w := 0
	for _, s := range statusOrder {
		w = max(w, lipgloss.Width(statusGlyph(th, s)))
	}
	return w
}

// highlight renders the letters the filter matched in their own style, as fzf
// does: with a fuzzy filter the letters are the only way to see why a row is
// on the list. matches are byte positions: the fuzzy filter under the list
// component counts in bytes, so a rune count lights the wrong letters after
// the first one wider than a byte.
func highlight(text string, matches []int, plain, match lipgloss.Style) string {
	if len(matches) == 0 {
		return plain.Render(text)
	}
	hit := make(map[int]bool, len(matches))
	for _, i := range matches {
		hit[i] = true
	}
	var b strings.Builder
	at := 0
	for _, c := range screenCells(text, nil) {
		st := plain
		for i := range len(c.s) {
			if hit[at+i] {
				st = match
			}
		}
		b.WriteString(st.Render(c.s))
		at += len(c.s)
	}
	return b.String()
}

// rowStyle is how a row draws a style: on the selection's background when
// the row is selected, else with the hover's mark when the pointer is on it.
func rowStyle(th theme.Theme, sel, over bool) func(lipgloss.Style) lipgloss.Style {
	return func(s lipgloss.Style) lipgloss.Style {
		switch {
		case sel:
			return th.OnSelection(s)
		case over:
			return th.OnHover(s)
		}
		return s
	}
}

// statusCounts is the project's agents counted by state.
func statusCounts(v revier.ProjectView) map[revier.Status]int {
	counts := map[revier.Status]int{}
	for _, a := range v.Agents {
		counts[a.State.Status]++
	}
	return counts
}

// agentPiece is one state's count and the column it sits in, measured from
// the agent column's own left edge.
type agentPiece struct {
	at     int
	text   string
	status revier.Status
}

// render draws a piece: the glyph in its state's colour, and the digits grey,
// but for agents that wait for you (revier.Status.WaitsForYou), whose count
// is as loud as its glyph. With
// seventeen agents at rest the digits in sky were half the colour on the
// screen, and the one red count had to be found among them. style is the
// row's own.
func (p agentPiece) render(th theme.Theme, style func(lipgloss.Style) lipgloss.Style) string {
	glyph := statusGlyph(th, p.status)
	digits := th.Count
	if p.status.WaitsForYou() {
		digits = statusStyle(th, p.status)
	}
	if !strings.HasPrefix(p.text, glyph) {
		return style(statusStyle(th, p.status)).Render(p.text)
	}
	return style(statusStyle(th, p.status)).Render(glyph) + style(digits).Render(strings.TrimPrefix(p.text, glyph))
}

// agentPieces lays the agent column out: each state with agents as its glyph
// and count, in the slot its state owns, so a state reads in the same column
// on every row and in the rule above them. A state with no agent leaves its
// slot empty rather than moving the ones after it. The slots run from the
// right edge in statusOrder, so the state closest to needing you stands
// nearest the edge, and a row whose agents all wait leaves its name the room
// of the slots before them.
//
// The column gives way in steps as room goes: the slots, then the worst
// state's count alone in the last slot, then its glyph alone, then nothing.
// The step is the column's, not a row's, so every row and the rule over them
// take the same one. Whoever draws the pieces fills what is between them - a
// row with blanks, the rule with its line.
func agentPieces(th theme.Theme, counts map[revier.Status]int, room int) []agentPiece {
	slot := statusGlyphWidth(th) + 1 + countWidth
	worst := slices.IndexFunc(statusOrder, func(s revier.Status) bool { return counts[s] > 0 })
	if worst < 0 {
		return nil
	}
	if countsWidth(th)+rowMargin <= room {
		var full []agentPiece
		for i := len(statusOrder) - 1; i >= 0; i-- {
			if s := statusOrder[i]; counts[s] > 0 {
				full = append(full, agentPiece{
					at:     (len(statusOrder) - 1 - i) * (slot + slotGap),
					text:   fmt.Sprintf("%s %d", statusGlyph(th, s), counts[s]),
					status: s,
				})
			}
		}
		return full
	}
	s := statusOrder[worst]
	for _, text := range []string{
		fmt.Sprintf("%s %d", statusGlyph(th, s), counts[s]),
		statusGlyph(th, s),
	} {
		if lipgloss.Width(text) <= room {
			return []agentPiece{{at: max(room-rowMargin-slot, 0), text: text, status: s}}
		}
	}
	return nil
}

// agentColumn is the table's second column, and the part that answers "which
// of these needs me". What each agent is doing is the pane's. How the counts
// are laid out is agentPieces'. It is drawn from the column's offset from on:
// the name before it has the room up to there.
//
// It draws the pieces as a row draws them: the space between two
// counts is the row's background, as every other gap in a row is. A count
// with more digits than its slot holds takes the space before the next one
// rather than pushing it out of its column.
func agentColumn(th theme.Theme, pieces []agentPiece, from int, style func(lipgloss.Style) lipgloss.Style) string {
	out, at := "", from
	for _, p := range pieces {
		out += style(th.Path).Render(strings.Repeat(" ", max(p.at-at, 0))) + p.render(th, style)
		at = p.at + lipgloss.Width(p.text)
	}
	return out
}

// statusOrder is every agent state, the one closest to needing you first. A
// row's counts and the rule's totals read in the same order, so a glyph means
// the same thing wherever it is.
var statusOrder = []revier.Status{
	revier.StatusBlocked, revier.StatusError, revier.StatusDone,
	revier.StatusWorking, revier.StatusIdle, revier.StatusUnknown,
}

// statusGlyph is the state's glyph alone, for a row's counts, which have no
// room for its words, and for an agent's row.
func statusGlyph(th theme.Theme, s revier.Status) string {
	switch s {
	case revier.StatusBlocked:
		return th.Glyphs.NeedsYou
	case revier.StatusError:
		return th.Glyphs.Error
	case revier.StatusDone:
		return th.Glyphs.Done
	case revier.StatusWorking:
		return th.Glyphs.Working
	case revier.StatusIdle:
		return th.Glyphs.Idle
	default:
		return th.Glyphs.Unknown
	}
}

// statusLabel is an agent state as the surface says it: its glyph and its
// word, the one the top bar says too (core.StatusWord).
func statusLabel(th theme.Theme, s revier.Status) string {
	return statusGlyph(th, s) + " " + core.StatusWord(s)
}

// statusStyle is the colour of an agent state's glyph and words, the same on
// the row and in the pane. A count's digits are grey (agentPiece.render).
func statusStyle(th theme.Theme, s revier.Status) lipgloss.Style {
	switch s {
	case revier.StatusBlocked, revier.StatusError:
		return th.Attention
	case revier.StatusDone:
		return th.Done
	case revier.StatusWorking:
		return th.Working
	case revier.StatusIdle:
		return th.Idle
	default:
		return th.NameDim
	}
}

// reload puts the current survey into the project list, as the tag filter
// shows it, keeping the query and the selected project across the refresh.
// Selection is restored by name: attention sorting moves rows, so holding the
// index would move the cursor to a different project while the user was
// reading it. A project that closed is the exception: its row goes down among
// the stopped ones, and the cursor keeps its place.
func (m *Model) reload() {
	was, hadSelection := m.plist.SelectedItem().(projectItem)
	at := m.plist.Index()

	items := make([]list.Item, 0, len(m.views))
	groups := make([]int, 0, len(m.views))
	builtin := m.isAssistant(m.assistant.Name)
	for _, v := range m.views {
		show, outside := m.shows(v)
		if !show {
			continue
		}
		recalled := m.recall(v)
		unloaded := ""
		if p, _ := m.project(v.Project.Name); p.Invalid != nil {
			unloaded = reasonOf(p.Invalid, p.Name, p.File)
		}
		items = append(items, projectItem{
			view: v, unsurveyed: !m.surveyed, open: recalled.Held(), unknown: m.unknown(v) || !m.looked(v.Project.Name),
			unloaded: unloaded,
			builtin:  builtin && v.Project.Name == m.assistant.Name, outside: outside,
		})
		groups = append(groups, need(recalled))
	}
	m.plist.Filter = ranked(func(i int) int { return groups[i] })
	// The command SetItems returns re-runs the filter asynchronously. The
	// filter is re-applied synchronously below instead, so the list is correct
	// before this function returns - which is what makes it testable.
	_ = m.plist.SetItems(items)
	if m.filter != "" {
		m.plist.SetFilterText(m.filter)
	}

	// The rows before the first survey are the files' alone, in file order,
	// and the cursor's place on them is nobody's choice unless the user
	// moved it. SetItems keeps the cursor's index, not its project, so the
	// first survey places the cursor itself: on the project the user moved
	// to, else on the one a query typed meanwhile is for, else on the project
	// of the working directory, the way the shell picker preselects it
	// (os_list_json.py:570), else on the top row, which is the project that
	// needs the user most. After that the user's own selection wins.
	moved := hadSelection && was.unsurveyed && m.plist.Index() != 0 && was.view.Project.Name != m.start
	switch {
	case hadSelection && (!was.unsurveyed || moved):
		// A project that closed, or that left the list - deleted here, or
		// its file gone while the popup was hidden - hands the cursor to the
		// row that took its place, and the last row when it was the last.
		// The pane's cursor was on a row of that project, so it goes back to
		// the list.
		closed := m.closedSince(was)
		if closed {
			m.toList()
		}
		if closed || !m.selectName(was.view.Project.Name) {
			m.plist.Select(clampRow(at, len(m.plist.VisibleItems())))
		}
		m.shifted = m.shifted || m.plist.Index() != at
	case m.filter != "":
		m.selectMatch()
	case m.start != "":
		// Only a cursor that landed on the starting project is placed
		// around it. An empty list has no row for it, and placing the first
		// one would scroll the list under the user later, on the frame that
		// finally has rows.
		m.placing = m.selectName(m.start)
	default:
		m.plist.Select(0)
	}
	m.reloadAgents()
}

// closedSince reports a project its row held open that nothing on this
// machine holds now, or that left the list. A row no survey had answered for
// held nothing open, and a host that could not list has not said its targets
// closed (recall).
func (m Model) closedSince(was projectItem) bool {
	if !was.open {
		return false
	}
	for _, v := range m.views {
		if v.Project.Name == was.view.Project.Name {
			return !m.recall(v).Held()
		}
	}
	return true
}

// recall is v with what each host that does not answer now said at its last
// answer: its targets as they were then, up with their agents or not. What such
// a host holds is unknown, not closed (decisions/0206). So that no row moves for
// it, the place of a row, the tag filter's exception and the cursor go by the
// last answer. What is drawn of a project comes from v.
func (m Model) recall(v revier.ProjectView) revier.ProjectView {
	heard := m.heard[v.Project.Name]
	v.Targets, v.Agents = slices.Clone(v.Targets), slices.Clone(v.Agents)
	for i, t := range v.Targets {
		if t.Unknown == "" {
			continue
		}
		for _, was := range heard.Targets {
			if was.Name == t.Name {
				v.Targets[i].Ref = was.Ref
			}
		}
		for _, a := range heard.Agents {
			if a.Target == t.Name {
				v.Agents = append(v.Agents, a)
			}
		}
	}
	return v
}

// unknown reports a project that nothing is seen to hold and that can be open:
// the runtime does not answer, or the host that held it open does not.
func (m Model) unknown(v revier.ProjectView) bool {
	return m.core.RuntimeUnknown(v) || !v.Held() && m.recall(v).Held()
}

// selectedName is the highlighted project, for restoring it after a reload.
func (m Model) selectedName() (revier.ProjectName, bool) {
	it, ok := m.plist.SelectedItem().(projectItem)
	if !ok {
		return "", false
	}
	return it.view.Project.Name, true
}

// selectName puts the cursor on the project, and reports whether the list
// held it: a name it no longer shows falls back to the first row.
func (m *Model) selectName(name revier.ProjectName) bool {
	for i, item := range m.plist.VisibleItems() {
		if it, ok := item.(projectItem); ok && it.view.Project.Name == name {
			m.plist.Select(i)
			return true
		}
	}
	m.plist.Select(0)
	return false
}

// endSearch drops every query once a press has opened what it found, so the
// surface opens again with empty fields. Unlike Esc it is not an undo: each
// cursor stays on the row the search led to.
func (m *Model) endSearch() {
	m.before, _ = m.selectedName()
	m.setFilter("")
	m.endPaneSearch()
}

// setFilter is every change to the filter text. The list filters
// synchronously through SetFilterText, so the count in the header and the
// selection are right on the same pass as the keystroke.
//
// A query is a view over the list, and clearing it, by Esc or by deleting
// the last letter, is its undo: the cursor goes back to the project it was
// on when the query began.
func (m *Model) setFilter(f string) {
	if m.filter == "" && f != "" {
		m.before, _ = m.selectedName()
	}
	m.filter = f
	if m.input.Value() != f {
		m.input.SetValue(f)
	}
	if f != "" {
		m.plist.SetFilterText(f)
		m.selectMatch()
		return
	}
	m.plist.ResetFilter()
	m.selectName(m.before)
}

// selectMatch puts the cursor on the row whose name is the query, else is it but
// for the case, else on the first whose name holds it whole, else on the first row: the matches keep the
// list's groups, so an open project can stand above the project typed for. The
// list shows its top, with the best matches, as far as the cursor lets it.
func (m *Model) selectMatch() {
	if m.screen == nil && !m.agents.shown {
		m.body.SetYOffset(0)
	}
	whole, folded := -1, -1
	for i, item := range m.plist.VisibleItems() {
		it, ok := item.(projectItem)
		if !ok {
			continue
		}
		if it.FilterValue() == m.filter {
			m.plist.Select(i)
			return
		}
		if folded < 0 && strings.EqualFold(it.FilterValue(), m.filter) {
			folded = i
		}
		if whole < 0 && wholeMatch(m.filter, it.FilterValue()) != nil {
			whole = i
		}
	}
	if folded >= 0 {
		whole = folded
	}
	m.plist.Select(max(whole, 0))
}
