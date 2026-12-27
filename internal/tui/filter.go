package tui

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The tag filter narrows both lists to the projects whose tags it holds for,
// and the agent list to their agents. The query line stays a search on the
// name (decisions/0204); the filter is set on a screen of its own, alt+f or
// the button at the end of the query line. The surface starts with
// [filter] default (decisions/0203), and a filter set on the screen lasts
// until the surface quits unless it is saved as the default.
//
// The screen shows the filter as one choice per tag key (core.Facets): the
// keys on the left, each with what it asks, and the values of the open key
// on the right, each with how many projects have it under the choices of
// the other keys. A project has one value of a key, so the values chosen
// of one key are joined by or and the keys by and, and a key is "is" or
// "is not" as a whole: the screen writes the expression, and never one
// that selects nothing because two values of one key were joined by and.
// Typing finds a tag over every key; the expression itself is typed after
// alt+e, for what no choice of one key can say.
//
// A project with an agent that waits for the user shows whatever the filter
// says, and so does that agent on the agent list: the filter sorts the work,
// and an agent that asks for the user is never sorted out of sight. Its row
// says it stands outside the filter. So does the row of a project the
// surface just wrote, on the new-project or the project screen, of the one it
// starts on, and of the one a restore ends on, until the filter changes: the
// cursor goes to that row.

// filterKey is the key that opens the filter screen, and closes it.
const filterKey = "alt+f"

// saveFilterKey saves the filter on the filter screen as the default.
const saveFilterKey = "alt+s"

// flipKey turns the open key between "is" and "is not".
const flipKey = "alt+x"

// clearFilterKey clears the search, and with no search every choice.
const clearFilterKey = "ctrl+u"

// unsetLabel is the row of the projects without the key. It is in
// brackets: a value "none" is a value a user can give.
const unsetLabel = "(not set)"

// shows reports whether a project's row stands on the project list under
// the filter, and whether it stands outside the filter.
func (m Model) shows(v revier.ProjectView) (show, outside bool) {
	return showsUnder(m.tagFilter, m.listedAnyway(), m.recall(v))
}

// listedAnyway is the projects the project list shows whatever the filter
// in use says: the kept ones, and the one the last raise opened on.
func (m Model) listedAnyway() []revier.ProjectName {
	if m.raisedOn == "" {
		return m.kept
	}
	return append(slices.Clone(m.kept), m.raisedOn)
}

// showsUnder is shows under the filter f, with kept the projects listed
// whatever f says. The row shows when f holds for the project, an agent
// there waits for the user, or kept names it.
func showsUnder(f core.Filter, kept []revier.ProjectName, v revier.ProjectView) (show, outside bool) {
	if f.Holds(v.Project.Tags) {
		return true, false
	}
	return v.WaitsForYou() || slices.Contains(kept, v.Project.Name), true
}

// keepListed lists the project called name whatever the filter says, until
// the filter changes.
func (m *Model) keepListed(name revier.ProjectName) {
	if !slices.Contains(m.kept, name) {
		m.kept = append(m.kept, name)
	}
}

// readTagDoc is tags.md under the configuration root. A file that is not
// there is the empty doc.
func readTagDoc(root string) (core.TagDoc, error) {
	doc, _, err := config.ReadTagDoc(root)
	return doc, err
}

// catalog is every tag the projects carry or tags.md describes, the keys in the
// order of compareTagKeys.
func (sf surface) catalog() []catalogRow {
	catalog := core.TagCatalog(sf.projects, sf.tagDoc)
	slices.SortFunc(catalog, func(a, b core.TagKeyInfo) int { return sf.compareTagKeys(a.Key, b.Key) })
	return catalogRows(catalog)
}

// compareTagKeys orders tag keys as tags.md writes them, and then by name.
func (sf surface) compareTagKeys(a, b string) int {
	place := func(key string) int {
		if i := slices.IndexFunc(sf.tagDoc.Keys, func(d core.TagKeyDoc) bool { return d.Key == key }); i >= 0 {
			return i
		}
		return len(sf.tagDoc.Keys)
	}
	return cmp.Or(cmp.Compare(place(a), place(b)), cmp.Compare(a, b))
}

// filterScreen is the filter screen while it is up.
type filterScreen struct {
	search  textinput.Model // what typing finds among the tags
	text    textinput.Model // the expression, while it is typed (alt+e)
	editing bool            // the expression is typed, not chosen
	opened  string          // the filter in use when the screen opened
	facets  core.Facets     // the choices
	before  core.Facets     // the choices when the typing of the expression began, which esc goes back to
	entry   int             // the open entry of the key column: a key, then each clause no key holds
	row     int             // the row the cursor is on: of the open key, or of what the search found
	top     int             // the first row in view
	view    int             // how many rows the last draw showed
	keyTop  int             // the first entry of the key column in view
	listed  []core.Tag      // every value a choice named while the screen is up, which keeps its row until the screen closes; a value named only while the expression was typed is none

	// Where the last draw put each thing a click reaches.
	keyLines []int    // the body line of each entry of the key column
	rowLines []int    // the body line of each row, -1 for a row not in view
	split    int      // the column the rows start in; 0 with no key column
	buttons  [][2]int // the columns of the edit and the clear button
	exprLine int      // the body line of the expression and its buttons, -1 while it is typed
}

func newFilterScreen(th theme.Theme) filterScreen {
	search := newPrompt(th, "find a tag")
	text := newPrompt(th, "a tag expression, such as type=work and not lang=go")
	text.CharLimit = 0
	return filterScreen{search: search, text: text, view: 1}
}

// tagEntry is one key of the key column, with its values.
type tagEntry struct {
	key         string
	description string
	values      []tagValueRow // the most used first, the projects without the key last
}

// tagValueRow is one value row: a value of a key, or the projects without
// the key, with what tags.md says it means and how many projects have it.
type tagValueRow struct {
	key         string
	value       string
	unset       bool
	description string
	total       int
}

// label is the row as the value column draws it: the value, or under a
// search, which finds rows of every key, the tag.
func (r tagValueRow) label(search bool) string {
	switch key := plain.Line(r.key); {
	case search && r.unset:
		return key + " " + unsetLabel
	case search:
		return key + "=" + valueText(r.value)
	case r.unset:
		return unsetLabel
	}
	return valueText(r.value)
}

// tagEntries is every key a project carries, tags.md describes or a choice
// names, in the order of compareTagKeys. Each holds the values of the same
// three, the most used first, then the projects without the key. The projects
// are those of the survey, as the count on the rule counts them.
func (fs *filterScreen) tagEntries(sf surface) []tagEntry {
	totals := map[string]map[string]int{}
	list := func(key string) {
		if totals[key] == nil {
			totals[key] = map[string]int{}
		}
	}
	add := func(key, value string, n int) {
		list(key)
		totals[key][value] += n
	}
	for _, v := range sf.views {
		for k, val := range v.Project.Tags {
			add(k, val, 1)
		}
	}
	for _, kd := range sf.tagDoc.Keys {
		list(kd.Key)
		for _, vd := range kd.Values {
			add(kd.Key, vd.Value, 0)
		}
	}
	for _, c := range fs.facets.Keys {
		list(c.Key)
		for _, v := range c.Values {
			add(c.Key, v, 0)
			// Each press of an expression that parses names a value, so a
			// half-typed one shows only while it is what the text says.
			if t := (core.Tag{Key: c.Key, Value: v}); !fs.editing && !slices.Contains(fs.listed, t) {
				fs.listed = append(fs.listed, t)
			}
		}
	}
	for _, t := range fs.listed {
		add(t.Key, t.Value, 0)
	}
	out := make([]tagEntry, 0, len(totals))
	for _, k := range slices.SortedFunc(maps.Keys(totals), sf.compareTagKeys) {
		doc, _ := sf.tagDoc.Key(k)
		e := tagEntry{key: k, description: doc.Description}
		with := 0
		for val, n := range totals[k] {
			e.values = append(e.values, tagValueRow{key: k, value: val, description: doc.Value(val), total: n})
			with += n
		}
		slices.SortFunc(e.values, func(a, b tagValueRow) int {
			return cmp.Or(cmp.Compare(b.total, a.total), cmp.Compare(a.value, b.value))
		})
		e.values = append(e.values, tagValueRow{key: k, unset: true, description: "has no " + k, total: len(sf.views) - with})
		out = append(out, e)
	}
	return out
}

// settle keeps the open entry on the key column: clearing the choices, a
// typed expression or a survey can take away the entry it was on.
func (fs *filterScreen) settle(entries []tagEntry) {
	if n := fs.entries(entries); fs.entry >= n {
		fs.entry, fs.row, fs.top = max(n-1, 0), 0, 0
	}
}

// filterPlace is what the open entry and the cursor are on: a survey or the
// files read again put other tags at their indices.
type filterPlace struct {
	key    *string      // the open key, nil for a clause no key holds
	clause int          // its place among those clauses, with key nil
	row    *tagValueRow // the row under the cursor, nil for none
}

func (fs *filterScreen) place(sf surface) filterPlace {
	entries := fs.tagEntries(sf)
	p := filterPlace{clause: fs.entry - len(entries)}
	if p.clause < 0 {
		p.key = &entries[fs.entry].key
	}
	if rows := fs.rows(entries); fs.row < len(rows) {
		p.row = &rows[fs.row]
	}
	return p
}

// stay puts the open entry and the cursor back on what they were on. A key that
// is gone leaves the one now in its place open, and a row that is gone leaves
// the cursor on the row now in its place.
func (fs *filterScreen) stay(sf surface, was filterPlace) {
	entries := fs.tagEntries(sf)
	if was.key == nil {
		if was.clause < len(fs.facets.Other) {
			fs.entry = len(entries) + was.clause
		}
	} else if i := slices.IndexFunc(entries, func(e tagEntry) bool { return e.key == *was.key }); i >= 0 {
		fs.entry = i
	} else if !fs.searching() {
		fs.row, fs.top = 0, 0
	}
	fs.settle(entries)
	rows := fs.rows(entries)
	row := fs.row
	if was.row != nil {
		if i := slices.IndexFunc(rows, func(r tagValueRow) bool { return r.names(*was.row) }); i >= 0 {
			row = i
		}
	}
	// The wheel can have scrolled the rows off the cursor, where they stay.
	inView := fs.row >= fs.top && fs.row < fs.top+fs.view
	fs.row = clampRow(row, len(rows))
	if inView {
		fs.follow()
	}
}

// names reports whether two rows are of one tag.
func (r tagValueRow) names(other tagValueRow) bool {
	return r.key == other.key && r.value == other.value && r.unset == other.unset
}

// searching reports whether a search is typed.
func (fs *filterScreen) searching() bool { return strings.TrimSpace(fs.search.Value()) != "" }

// rows is the value column's rows: what the search finds, or the values of
// the open key. A clause no key holds has none.
func (fs *filterScreen) rows(entries []tagEntry) []tagValueRow {
	if fs.searching() {
		return found(entries, strings.TrimSpace(fs.search.Value()))
	}
	if fs.entry < len(entries) {
		return entries[fs.entry].values
	}
	return nil
}

// found is every tag whose key=value, as its row shows it, holds the text, in
// any case. A value
// that is the text comes first, then a value that starts with it, then a
// key that does, then the rest, each the most used first: "work" finds
// type=work before owner=earendil-works. The search finds rows only; what
// the filter selects is always a whole tag (decisions/0204).
func found(entries []tagEntry, text string) []tagValueRow {
	q := strings.ToLower(text)
	rank := func(r tagValueRow) int {
		value, key := strings.ToLower(r.value), strings.ToLower(r.key)
		switch {
		case value == q:
			return 0
		case strings.HasPrefix(value, q):
			return 1
		case strings.HasPrefix(key, q):
			return 2
		}
		return 3
	}
	var out []tagValueRow
	for _, e := range entries {
		for _, r := range e.values {
			if !r.unset && strings.Contains(strings.ToLower(r.label(true)), q) {
				out = append(out, r)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b tagValueRow) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(b.total, a.total))
	})
	return out
}

// openFilter is alt+f and the filter button. The screen opens on the
// filter in use, at the first key it chooses.
func (m Model) openFilter() (tea.Model, tea.Cmd) {
	m.err = nil
	m.toList()
	fs := m.fscreen
	fs.opened = m.tagFilter.String()
	fs.facets = core.ReadFacets(m.tagFilter)
	fs.listed, fs.keyTop = nil, 0
	fs.editing = false
	fs.search.SetValue("")
	fs.text.Blur()
	fs.entry, fs.row, fs.top = 0, 0, 0
	entries := fs.tagEntries(m.surface())
	if len(fs.facets.Keys) > 0 {
		if i := slices.IndexFunc(entries, func(e tagEntry) bool { return e.key == fs.facets.Keys[0].Key }); i >= 0 {
			fs.openEntry(entries, i)
		}
	}
	m.body.SetYOffset(0)
	m.screen = m.fscreen
	return m, fs.search.Focus()
}

// openEntry opens an entry of the key column, with the cursor on its first
// chosen value, else its first.
func (fs *filterScreen) openEntry(entries []tagEntry, i int) {
	fs.search.SetValue("")
	fs.entry, fs.row, fs.top = i, 0, 0
	if i >= len(entries) {
		return
	}
	c, _ := fs.facets.Choice(entries[i].key)
	if at := slices.IndexFunc(entries[i].values, func(r tagValueRow) bool { return c.Has(r.value, r.unset) }); at >= 0 {
		fs.row = at
	}
	fs.follow()
}

// follow scrolls the rows by the least that keeps the cursor in view.
func (fs *filterScreen) follow() {
	switch {
	case fs.row < fs.top:
		fs.top = fs.row
	case fs.row >= fs.top+fs.view:
		fs.top = fs.row - fs.view + 1
	}
}

// scroll moves the rows in view by lines, as the wheel does; the cursor
// stays where it is.
func (fs *filterScreen) scroll(lines, rows int) {
	fs.top = min(max(fs.top+lines, 0), max(rows-fs.view, 0))
}

// toggle takes the row's value in or out of its key's choice.
func (fs *filterScreen) toggle(r tagValueRow) {
	c, _ := fs.facets.Choice(r.key)
	fs.facets = fs.facets.With(c.Toggle(r.value, r.unset))
}

// flip turns a key between "is" and "is not". A key that asks "is" with
// no value chosen takes the row as the value it is not, the one step to
// leave a value out.
func (fs *filterScreen) flip(key string, r *tagValueRow) {
	c, _ := fs.facets.Choice(key)
	if c.Empty() && !c.Not && r != nil {
		c = c.Toggle(r.value, r.unset)
	}
	c.Not = !c.Not
	fs.facets = fs.facets.With(c)
}

// expression is the filter the screen applies: the text typed, or the
// choices written as an expression. Choices the same as the ones it opened
// on are the filter in use, as the user wrote it: a rewrite of the same
// filter would drop the projects listed anyway, and rewrite a saved one.
func (fs *filterScreen) expression() string {
	if fs.editing {
		return strings.TrimSpace(fs.text.Value())
	}
	opened, err := core.ParseFilter(fs.opened)
	if err == nil && core.ReadFacets(opened).String() == fs.facets.String() {
		return fs.opened
	}
	return fs.facets.String()
}

// key is every press on the filter screen.
func (fs *filterScreen) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	if fs.editing {
		return fs.textKey(sf, msg)
	}
	entries := fs.tagEntries(sf)
	fs.settle(entries)
	rows := fs.rows(entries)
	var at *tagValueRow
	if fs.row < len(rows) {
		at = &rows[fs.row]
	}
	var cmd tea.Cmd
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return outcome{}, tea.Quit
	case key.Matches(msg, sf.keys.Filter):
		return outcome{then: fs.closes()}, nil
	case key.Matches(msg, sf.keys.Back) && fs.searching():
		fs.search.SetValue("")
		fs.row, fs.top = 0, 0
	case key.Matches(msg, sf.keys.Back):
		return outcome{then: fs.closes()}, nil
	case key.Matches(msg, sf.keys.Edit):
		return outcome{}, fs.edit()
	case msg.String() == saveFilterKey:
		return fs.apply(true), nil
	case msg.String() == clearFilterKey && fs.searching():
		fs.search.SetValue("")
		fs.row, fs.top = 0, 0
	case msg.String() == clearFilterKey:
		fs.facets = core.Facets{}
	case msg.String() == flipKey:
		fs.flipAt(entries, at)
	// Under a search a space is text, as a value can hold one: enter
	// chooses what it finds.
	case msg.space() && !msg.Mod.Contains(tea.ModAlt) && !fs.searching():
		fs.choose(entries, at)
	case key.Matches(msg, sf.keys.Enter) && fs.searching():
		fs.pick(entries, at)
	case key.Matches(msg, sf.keys.Enter):
		return fs.apply(false), nil
	case key.Matches(msg, sf.keys.Next):
		fs.openEntry(entries, (fs.entry+1)%max(fs.entries(entries), 1))
	case key.Matches(msg, sf.keys.Prev):
		n := max(fs.entries(entries), 1)
		fs.openEntry(entries, (fs.entry+n-1)%n)
	default:
		if by, ok := sf.keys.move(msg, func(int) int { return max(fs.view-1, 1) }); ok {
			fs.row = clampRow(fs.row+by, len(rows))
			fs.follow()
			break
		}
		if promptKey(msg) || key.Matches(msg, fs.search.KeyMap.Paste) {
			before := fs.search.Value()
			fs.search, cmd = typeIn(fs.search, msg, sf)
			if fs.search.Value() != before {
				fs.row, fs.top = 0, 0
			}
		}
	}
	return outcome{}, cmd
}

// entries is how many entries the key column has: the keys, then each
// clause no key holds.
func (fs *filterScreen) entries(entries []tagEntry) int {
	return len(entries) + len(fs.facets.Other)
}

// choose is space: the row under the cursor in or out of its key's choice,
// or on a clause no key holds, the clause out of the filter.
func (fs *filterScreen) choose(entries []tagEntry, at *tagValueRow) {
	if other := fs.entry - len(entries); !fs.searching() && other >= 0 && other < len(fs.facets.Other) {
		fs.facets.Other = slices.Delete(slices.Clone(fs.facets.Other), other, other+1)
		fs.entry = min(fs.entry, max(fs.entries(entries)-1, 0))
		return
	}
	if at != nil {
		fs.toggle(*at)
	}
}

// flipAt is alt+x: the key under the cursor turned between "is" and "is
// not". Under a search it is the key of the row found, which it opens.
func (fs *filterScreen) flipAt(entries []tagEntry, at *tagValueRow) {
	switch {
	case at != nil:
		fs.flip(at.key, at)
		if fs.searching() {
			fs.openOn(entries, *at)
		}
	case !fs.searching() && fs.entry < len(entries):
		fs.flip(entries[fs.entry].key, nil)
	}
}

// pick is enter on a row the search found: its value chosen, never taken
// out, and its key open with the cursor on it. A second enter applies.
func (fs *filterScreen) pick(entries []tagEntry, at *tagValueRow) {
	if at == nil {
		return
	}
	if c, _ := fs.facets.Choice(at.key); !c.Has(at.value, at.unset) {
		fs.toggle(*at)
	}
	fs.openOn(entries, *at)
}

// openOn ends the search and opens the key of r, with the cursor on r.
func (fs *filterScreen) openOn(entries []tagEntry, r tagValueRow) {
	i := slices.IndexFunc(entries, func(e tagEntry) bool { return e.key == r.key })
	if i < 0 {
		return
	}
	fs.search.SetValue("")
	fs.entry, fs.top = i, 0
	fs.row = max(slices.IndexFunc(entries[i].values, r.names), 0)
	fs.follow()
}

// edit is alt+e: the expression typed in place of the choices, for what no
// choice of one key can say.
func (fs *filterScreen) edit() tea.Cmd {
	fs.text.SetValue(fs.expression())
	fs.editing = true
	fs.before = fs.facets
	fs.text.CursorEnd()
	fs.search.Blur()
	return fs.text.Focus()
}

// textKey is a press while the expression is typed. The choices follow it as
// far as it parses (parsedStart); alt+e goes back to them, and esc goes
// back to the ones before the typing.
func (fs *filterScreen) textKey(sf surface, msg keyPress) (outcome, tea.Cmd) {
	var cmd tea.Cmd
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return outcome{}, tea.Quit
	case key.Matches(msg, sf.keys.Filter):
		return outcome{then: fs.closes()}, nil
	case key.Matches(msg, sf.keys.Back):
		fs.facets = fs.before
		return outcome{}, fs.choosing()
	case key.Matches(msg, sf.keys.Edit):
		f, err := core.ParseFilter(fs.text.Value())
		if err != nil {
			return outcome{err: err}, nil
		}
		fs.facets = core.ReadFacets(f)
		return outcome{}, fs.choosing()
	case key.Matches(msg, sf.keys.Enter):
		return fs.apply(false), nil
	case msg.String() == saveFilterKey:
		return fs.apply(true), nil
	case altRune(msg):
	default:
		fs.text, cmd = typeIn(fs.text, msg, sf)
		fs.facets = core.ReadFacets(parsedStart(fs.text.Value()))
	}
	return outcome{}, cmd
}

// parsedStart is the filter text says, or while that does not parse, the one of
// the longest part before the error that ends at a word and parses. It is empty
// where no part does.
func parsedStart(text string) core.Filter {
	text = strings.TrimSpace(text)
	f, err := core.ParseFilter(text)
	if fe, ok := errors.AsType[*core.FilterError](err); ok {
		text = text[:fe.Pos]
		f, err = core.ParseFilter(text)
	}
	for err != nil {
		text = text[:max(strings.LastIndexFunc(text, unicode.IsSpace), 0)]
		f, err = core.ParseFilter(text)
	}
	return f
}

// choosing ends the typing of the expression, back at the choices.
func (fs *filterScreen) choosing() tea.Cmd {
	fs.editing = false
	fs.text.Blur()
	fs.entry, fs.row, fs.top = 0, 0, 0
	return fs.search.Focus()
}

// apply narrows the lists by the filter and closes the screen, once it
// parses; save writes it as [filter] default first. An empty filter is none.
func (fs *filterScreen) apply(save bool) outcome {
	text := fs.expression()
	f, err := core.ParseFilter(text)
	if err != nil {
		return outcome{err: err}
	}
	return outcome{then: filterChosen{filter: f, text: text, save: save}}
}

// filterChosen is the filter the lists are narrowed by from now on. With save,
// text, its expression as the screen shows it, is written as [filter] default
// first, and a write that fails leaves the screen up.
type filterChosen struct {
	filter core.Filter
	text   string
	save   bool
}

func (c filterChosen) apply(m *Model) tea.Cmd {
	if c.save {
		if m.err = m.config.set("filter", "default", c.text); m.err != nil {
			return nil
		}
		m.said = "saved as the default filter"
		if c.filter.Empty() {
			m.said = "saved: no default filter"
		}
	}
	if c.filter.String() != m.tagFilter.String() {
		m.kept, m.raisedOn = nil, ""
	}
	m.tagFilter = c.filter
	m.fscreen.closes().apply(m)
	m.reload()
	return nil
}

// closes ends the typing on the screen, and leaves it for the list it was
// opened over.
func (fs *filterScreen) closes() goes {
	fs.search.Blur()
	fs.text.Blur()
	fs.editing = false
	return goes{layout: true}
}

// shape is a text as wide as the screen: the filter is about no project.
func (fs *filterScreen) shape() shape {
	return shape{at: fs.filterAt}
}

func (fs *filterScreen) header(sf surface) header {
	return header{title: "Filter the projects by their tags", subtitle: " " + inputView(fs.input()), count: fs.count(sf)}
}

// input is the field on the query line: the search, or the
// expression while it is typed.
func (fs *filterScreen) input() textinput.Model {
	if fs.editing {
		return fs.text
	}
	return fs.search
}

// help is the footer on the filter screen: the keys of what the cursor is
// on, the ones that change the filter first.
func (fs *filterScreen) help(sf surface) []key.Binding {
	k := sf.keys
	if fs.editing {
		return []key.Binding{
			helpKey("enter", "apply"), helpKey(saveFilterKey, "save as default"),
			helpKey(k.Edit.Help().Key, "back to the tags"), helpKey("esc", "drop the edit"), k.Quit,
		}
	}
	entries := fs.tagEntries(sf)
	rows := fs.rows(entries)
	space, flip := helpKey("space", "choose"), helpKey(flipKey, "is not")
	onRow := fs.row < len(rows)
	if onRow {
		r := rows[fs.row]
		c, _ := fs.facets.Choice(r.key)
		if c.Has(r.value, r.unset) {
			space = helpKey("space", "remove")
		}
		if c.Not {
			flip = helpKey(flipKey, "is")
		}
	}
	if fs.searching() {
		out := []key.Binding{helpKey("esc", "end the search"), k.Quit}
		if onRow {
			out = append([]key.Binding{helpKey("enter", "choose"), helpKey("↑↓", "tags"), flip}, out...)
		}
		return out
	}
	// tab stands over the key column, and alt+e and the clear key on the
	// expression's line, so the footer keeps its room for the rest.
	out := []key.Binding{helpKey("enter", "apply"), helpKey(saveFilterKey, "save as default"), helpKey("esc", "cancel"), k.Quit}
	switch other := fs.entry - len(entries); {
	case onRow:
		out = append([]key.Binding{space}, slices.Insert(out, 2, flip)...)
	case other >= 0 && other < len(fs.facets.Other):
		out = append([]key.Binding{helpKey("space", "remove")}, out...)
	}
	return out
}

// now is the filter the screen shows: the choices, or the expression typed,
// and false while that does not parse.
func (fs *filterScreen) now() (core.Filter, bool) {
	f, err := core.ParseFilter(fs.expression())
	return f, err == nil
}

// count is the rule's line on the filter screen: how many projects
// the filter selects, then how many more the list shows anyway, apart,
// since a command selects only the first. The kept projects count only
// while the filter is the one in use: applying another one drops them.
func (fs *filterScreen) count(sf surface) string {
	all := core.Count(len(sf.views), "project")
	f, ok := fs.now()
	if !ok {
		return all
	}
	kept := sf.kept
	if f.String() != sf.tagFilter.String() {
		kept = nil
	}
	n, anyway := 0, 0
	for _, v := range sf.views {
		show, outside := showsUnder(f, kept, v)
		switch {
		case show && outside:
			anyway++
		case show:
			n++
		}
	}
	count := fmt.Sprintf("%d of %s", n, all)
	if anyway > 0 {
		count += fmt.Sprintf(" · %d more shown anyway", anyway)
	}
	return count
}

// counts is how many projects have each value of key, and how many have
// no value of it, under the choices of every other key and the clauses no
// key holds: what choosing the value would leave.
func (fs *filterScreen) counts(sf surface, key string) (map[string]int, int) {
	rest := fs.facets.With(core.KeyChoice{Key: key}).Filter()
	by, unset := map[string]int{}, 0
	for _, v := range sf.views {
		if !rest.Holds(v.Project.Tags) {
			continue
		}
		if val, ok := v.Project.Tags[key]; ok {
			by[val]++
		} else {
			unset++
		}
	}
	return by, unset
}

// filterNarrow is the width under which the screen draws no key column,
// and the open key stands over its values instead.
const filterNarrow = 60

// rowNarrow is the width of the value column under which a row says no
// meaning: the value and the count leave a meaning too few columns to be
// read.
const rowNarrow = 44

// body is the screen under the rule: the filter as an expression, with its
// edit and clear buttons, or while it is typed where it stops parsing; then
// the key column and the value column. It fits the room it has: the value
// column scrolls inside it, so the keys beside it stay.
func (fs *filterScreen) body(sf surface) bodyText {
	th, w, h := sf.theme, sf.list, sf.room
	entries := fs.tagEntries(sf)
	fs.settle(entries)
	rows := fs.rows(entries)
	var top []string
	if sf.tagDocErr != nil {
		top = append(top, strings.Split(hang("  ", sf.tagDocErr.Error(), w, th.Attention), "\n")...)
	}
	fs.buttons, fs.exprLine = nil, -1
	if fs.editing {
		// The problem takes lines kept for it, so the columns under it do
		// not move while an expression is typed that parses and then not.
		problem := []string{" " + th.Meta.Render("The tags show what the expression chooses.")}
		if _, err := core.ParseFilter(fs.text.Value()); err != nil {
			problem = filterProblem(th, fs.text.Value(), err, w)
		}
		for len(problem) < filterProblemLines {
			problem = append(problem, "")
		}
		top = append(top, problem...)
	} else {
		fs.exprLine = len(top)
		top = append(top, fs.expressionLine(sf, w))
	}
	top = append(top, "")
	left, right := 0, w
	if w >= filterNarrow && len(entries) > 0 {
		left = min(max(w/3, 24), 40)
		right = w - left - 2
	}
	fs.split = 0
	if left > 0 {
		fs.split = left + 2
	}
	room := max(h-len(top)-1, 1)
	values := fs.valueColumn(sf, entries, rows, right, room)
	keys := fs.keyColumn(sf, entries, max(left-1, 0), len(top), room)
	lines := slices.Clone(top)
	for i := range max(len(values), len(keys)) {
		line := ""
		if left > 0 {
			k := ""
			if i < len(keys) {
				k = keys[i]
			}
			line = pad(k, left) + th.Border.Render("│") + " "
		}
		if i < len(values) {
			line += values[i]
		}
		lines = append(lines, line)
	}
	fs.rowLines = fs.rowLines[:0]
	for i := range rows {
		at := -1
		if i >= fs.top && i < fs.top+fs.view {
			at = len(top) + 1 + i - fs.top
		}
		fs.rowLines = append(fs.rowLines, at)
	}
	return bodyText{text: strings.Join(lines, "\n")}
}

// expressionLine is the filter as an expression, cut to leave its buttons
// room, and at the right end the edit and the clear button.
func (fs *filterScreen) expressionLine(sf surface, w int) string {
	th := sf.theme
	button := func(i int, key, does string) string {
		hint := keyHints(th, keyHint{key, does})
		if sf.over.is(hoverFilterButton, i) {
			hint = th.OnHover(th.Help).Render(key) + th.OnHover(th.ProjectName).Render(" "+does)
		}
		return hint
	}
	edit, clear := button(0, sf.keys.Edit.Help().Key, "edit"), button(1, clearFilterKey, "clear")
	sep := th.Path.Render(" " + barSeparator + " ")
	buttons := edit + sep + clear
	room := w - 1 - lipgloss.Width(buttons) - 2
	text := fs.expression()
	expr := th.Meta.Render(ellipsis("no filter: every project", max(room, 1)))
	if text != "" {
		expr = th.Accent.Render(cutExpression(plain.Line(text), max(room, 1)))
	}
	start := w - lipgloss.Width(buttons)
	fs.buttons = [][2]int{{start, start + lipgloss.Width(edit)}, {start + lipgloss.Width(edit+sep), w}}
	return " " + expr + strings.Repeat(" ", max(start-1-lipgloss.Width(expr), 1)) + buttons
}

// keyColumn is the key column, width wide and under its hint room lines
// high: each key with what its choice asks, then each clause no key holds.
// It scrolls by the least that keeps the open entry in view, and its last
// line says how many more are below. The open entry has the mark of the
// row a section keeps, since the cursor is in the value column. at is the
// body line it starts on.
func (fs *filterScreen) keyColumn(sf surface, entries []tagEntry, width, at, room int) []string {
	n := fs.entries(entries)
	fs.keyLines = slices.Repeat([]int{-1}, n)
	if width == 0 {
		return nil
	}
	view := max(room, 1)
	if n > view {
		view = max(view-1, 1)
	}
	switch {
	case fs.entry < fs.keyTop:
		fs.keyTop = fs.entry
	case fs.entry >= fs.keyTop+view:
		fs.keyTop = fs.entry - view + 1
	}
	fs.keyTop = min(max(fs.keyTop, 0), max(n-view, 0))
	th := sf.theme
	keyW := 0
	for _, e := range entries {
		keyW = max(keyW, lipgloss.Width(plain.Line(e.key)))
	}
	keyW = min(keyW+2, width/2)
	var out []string
	for i := fs.keyTop; i < min(fs.keyTop+view, n); i++ {
		over := sf.over.is(hoverTagKey, i)
		style := rowStyle(th, false, over)
		lead := style(th.Path).Render("  ")
		if i == fs.entry && !fs.searching() && !fs.editing {
			lead = style(th.Label).Render(th.Glyphs.Kept) + style(th.Path).Render(" ")
		}
		var line string
		if i < len(entries) {
			c, _ := fs.facets.Choice(entries[i].key)
			line = lead + style(th.Label).Render(pad(ellipsis(plain.Line(entries[i].key), keyW-1), keyW)) + style(th.Accent).Render(choiceText(c))
		} else {
			line = lead + style(th.Label).Render(pad("also", keyW)) + style(th.Accent).Render(plain.Line(fs.facets.Other[i-len(entries)]))
		}
		fs.keyLines[i] = at + 1 + i - fs.keyTop
		out = append(out, fill(ellipsis(line, width), width, style))
	}
	if below := n - fs.keyTop - view; below > 0 {
		out = append(out, " "+th.Meta.Render(fmt.Sprintf("↓ %d more", below)))
	}
	hint := ""
	if !fs.editing {
		hint = " " + keyHints(th, keyHint{"tab", "next key"})
	}
	return append([]string{hint}, out...)
}

// choiceText is what a choice asks, as the key column says it: "is go,
// java", "is not poc", or nothing for no choice.
func choiceText(c core.KeyChoice) string {
	if c.Empty() {
		return ""
	}
	var parts []string
	for _, v := range c.Values {
		parts = append(parts, valueText(v))
	}
	if c.Unset {
		parts = append(parts, unsetLabel)
	}
	if c.Not {
		return "is not " + strings.Join(parts, ", ")
	}
	return "is " + strings.Join(parts, ", ")
}

// valueColumn is the value column, width wide and h high: a heading, then
// the rows in view, then a line that says how many more are below. No row has
// the cursor while the expression is typed, as the keys go to the text.
func (fs *filterScreen) valueColumn(sf surface, entries []tagEntry, rows []tagValueRow, width, h int) []string {
	th := sf.theme
	var out []string
	switch other := fs.entry - len(entries); {
	case fs.searching() && len(rows) == 0:
		return []string{" " + th.NameDim.Render(ellipsis(fmt.Sprintf("No tag holds %q.", plain.Line(fs.search.Value())), width-1))}
	case fs.searching():
		out = append(out, " "+th.Meta.Render(ellipsis(fmt.Sprintf("%s found", core.Count(len(rows), "tag")), width-1)))
	case len(entries) == 0 && len(fs.facets.Other) == 0:
		return strings.Split(sayIn(th.NameDim, "No project has a tag. Add one on the project screen, "+sf.keys.Edit.Help().Key+" on a project.", width), "\n")
	case other >= 0:
		out = append(out, fs.heading(sf, th.Label.Render("also"), fs.entries(entries), width))
		for _, l := range wrap(plain.Line(fs.facets.Other[other]), width-2) {
			out = append(out, " "+th.Accent.Render(l))
		}
		out = append(out, "")
		out = append(out, strings.Split(sayIn(th.Meta, "This part names more than one key, so no key shows it. Space takes it out of the filter, and "+sf.keys.Edit.Help().Key+" edits it.", width), "\n")...)
		fs.view = 1
		return out
	default:
		e := entries[fs.entry]
		c, _ := fs.facets.Choice(e.key)
		is := "is"
		if c.Not {
			is = "is not"
		}
		head := th.Label.Render(plain.Line(e.key) + " " + is)
		if e.description != "" {
			head += th.Meta.Render("  " + plain.Line(e.description))
		}
		out = append(out, fs.heading(sf, head, fs.entries(entries), width))
	}
	view := max(h-1, 1)
	if len(rows) > view {
		view = max(view-1, 1)
	}
	fs.view = view
	fs.top = min(max(fs.top, 0), max(len(rows)-view, 0))
	counts := map[string]map[string]int{}
	unset := map[string]int{}
	countOf := func(r tagValueRow) int {
		if counts[r.key] == nil {
			counts[r.key], unset[r.key] = fs.counts(sf, r.key)
		}
		if r.unset {
			return unset[r.key]
		}
		return counts[r.key][r.value]
	}
	labelW := 0
	for _, r := range rows {
		labelW = max(labelW, lipgloss.Width(r.label(fs.searching())))
	}
	labelW = min(labelW+2, max(width/2, 8))
	for i := fs.top; i < min(fs.top+view, len(rows)); i++ {
		out = append(out, fs.valueLine(sf, rows[i], countOf(rows[i]), i == fs.row && !fs.editing, sf.over.is(hoverTagRow, i) && i != fs.row, labelW, width))
	}
	if below := len(rows) - fs.top - view; below > 0 {
		out = append(out, " "+th.Meta.Render(fmt.Sprintf("↓ %d more", below)))
	}
	return out
}

// heading is the line over the open key's rows, width wide. Where no key column
// shows the other keys, its end says which of the n keys this is, and the key
// that opens the next.
func (fs *filterScreen) heading(sf surface, head string, n, width int) string {
	th := sf.theme
	next := keyHints(th, keyHint{"tab", "next key"}) + th.Path.Render(" "+barSeparator+" ") + th.Meta.Render(fmt.Sprintf("%d of %d", fs.entry+1, n))
	room := width - 1 - lipgloss.Width(next) - 2
	if fs.split > 0 || fs.editing || n < 2 || room < minNote {
		return " " + ellipsis(head, width-1)
	}
	return " " + pad(ellipsis(head, room), room) + "  " + next
}

// valueLine is one row of the value column: the mark of its key's choice,
// the value label columns wide, how many projects have it under the other
// choices, and what tags.md says it means. The name of a value no project has
// under them is dim, and stays where it is.
func (fs *filterScreen) valueLine(sf surface, r tagValueRow, n int, sel, over bool, label, w int) string {
	th := sf.theme
	style := rowStyle(th, sel, over)
	c, _ := fs.facets.Choice(r.key)
	mark := style(th.Count).Render("[ ] ")
	if c.Has(r.value, r.unset) {
		box := "[x] "
		if c.Not {
			box = "[-] "
		}
		mark = style(th.Accent).Render(box)
	}
	name := th.ProjectName
	if n == 0 {
		name = th.NameDim
	}
	lead := style(th.Path).Render("  ")
	if sel {
		lead = cursor(th, true)
	}
	line := lead + mark + style(name).Render(pad(ellipsis(r.label(fs.searching()), label-1), label)) +
		style(th.Count).Render(fmt.Sprintf("%4d", n))
	if w >= rowNarrow && r.description != "" {
		line += style(th.Meta).Render("  " + plain.Line(r.description))
	}
	return fill(ellipsis(line, w), w, style)
}

// filterAt is what of the filter screen is on a body line and the column
// of the body x: a button, an entry of the key column, or a row.
func (fs *filterScreen) filterAt(x, line int) hovered {
	for i, b := range fs.buttons {
		if line == fs.exprLine && x >= b[0] && x < b[1] {
			return hovered{kind: hoverFilterButton, index: i}
		}
	}
	// While the expression is typed, the text is the filter: a choice
	// clicked would show on the tags and not in what Enter applies.
	if fs.editing {
		return hovered{}
	}
	if fs.split > 0 && x < fs.split-2 {
		if i := slices.Index(fs.keyLines, line); i >= 0 {
			return hovered{kind: hoverTagKey, index: i}
		}
		return hovered{}
	}
	if i := slices.Index(fs.rowLines, line); i >= 0 && x >= fs.split {
		return hovered{kind: hoverTagRow, index: i}
	}
	return hovered{}
}

// mouse is the wheel, which scrolls the values, and a click: a row is chosen
// or taken out, as space does, an entry of the key column opens, and a button
// does what its key does.
func (fs *filterScreen) mouse(sf surface, p pointing) (outcome, tea.Cmd) {
	entries := fs.tagEntries(sf)
	if p.wheel != 0 {
		fs.scroll(p.wheel, len(fs.rows(entries)))
		return outcome{err: sf.err}, nil
	}
	fs.settle(entries)
	switch p.over.kind {
	case hoverTagRow:
		if rows := fs.rows(entries); p.over.index < len(rows) {
			fs.row = p.over.index
			fs.toggle(rows[p.over.index])
		}
	case hoverTagKey:
		fs.openEntry(entries, p.over.index)
	case hoverFilterButton:
		if p.over.index == 0 {
			return outcome{}, fs.edit()
		}
		fs.search.SetValue("")
		fs.facets = core.Facets{}
	}
	return outcome{err: sf.err}, nil
}

// filterProblemLines is the most lines the filter screen says an expression
// that does not parse in, over the values: the expression, and the mark
// with what is wrong, wrapped once.
const filterProblemLines = 3

// filterProblem is where an expression stops parsing, in filterProblemLines
// lines at most: the expression, and under it a mark at that place and what
// is wrong there, wrapped under itself. A mark too far right for the words to
// be read after it stands on its own line, and they go under it from the
// margin.
func filterProblem(th theme.Theme, text string, err error, w int) []string {
	var fe *core.FilterError
	if !errors.As(err, &fe) {
		return capLines(strings.Split(hang("  ", err.Error(), w, th.Attention), "\n"), filterProblemLines, w)
	}
	body := strings.TrimLeftFunc(text, unicode.IsSpace)
	col := lipgloss.Width(plain.Line(text[:len(text)-len(body)+min(fe.Pos, len(body))]))
	line, col := partAt(plain.Line(text), col, w-1)
	echo := ellipsis(" "+th.ProjectName.Render(line), w)
	mark := " " + strings.Repeat(" ", col)
	if w-lipgloss.Width(mark)-2 < minTyped {
		lines := []string{echo, clipTo(mark+th.Attention.Render("^"), w)}
		return capLines(append(lines, strings.Split(hang("  ", fe.Msg, w, th.Attention), "\n")...), filterProblemLines, w)
	}
	lines := strings.Split(hang(mark+th.Attention.Render("^ "), fe.Msg, w, th.Attention), "\n")
	return capLines(append([]string{echo}, lines...), filterProblemLines, w)
}

// partAt is the part of a line that shows its column col in width columns, and
// where that column is in it. The line is whole, or cut at its end alone, while
// col is in view so. Else it is cut at its start too, with a mark, and shows
// what it has on both sides of col.
func partAt(line string, col, width int) (string, int) {
	end := max(lipgloss.Width(line), col+1)
	if end <= width || col < width-1 {
		return line, col
	}
	whole := lipgloss.Width(line)
	rest := tailAtWidth(line, whole-min(col-width/2, end-width)-1)
	return "…" + rest, col + 1 - (whole - lipgloss.Width(rest))
}

// capLines is the first n of lines, the last of them marked when more were
// cut.
func capLines(lines []string, n, w int) []string {
	if len(lines) <= n {
		return lines
	}
	lines = lines[:n]
	lines[n-1] = ellipsis(lines[n-1]+"…", w)
	return lines
}

// filterButton is the button at the end of the query line that opens the
// filter screen, room columns at most: "filter", or "filter:" and the
// expression in use, cut to fit at a word or an operator.
func (m Model) filterButton(room int) string {
	th := *m.theme
	label, expr := th.ProjectName, th.Accent
	if m.over.is(hoverFilter, 0) {
		label, expr = th.OnHover(label).Bold(true), th.OnHover(expr)
	}
	if m.tagFilter.Empty() {
		return label.Render(" filter ")
	}
	head := " filter: "
	return label.Render(head) + expr.Render(cutExpression(plain.Line(m.tagFilter.String()), max(room-len(head)-1, 1))) + label.Render(" ")
}

// cutExpression is a filter expression cut to width columns, marked with an
// ellipsis. The cut falls between two words, or beside a parenthesis or an
// equals sign, so what is left reads as the start of the expression and not
// as another tag: "type=not…" names a value nobody wrote. An expression with
// no such place inside width is cut where width ends.
func cutExpression(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	runes := []rune(s)
	for i := len(runes) - 1; i > 0; i-- {
		head := strings.TrimRight(string(runes[:i]), " ")
		if head == "" || lipgloss.Width(head)+1 > width {
			continue
		}
		if strings.ContainsRune(" (=", runes[i-1]) || strings.ContainsRune(" )=", runes[i]) {
			return head + "…"
		}
	}
	return ellipsis(s, width)
}

// filterButtonRoom is the least of the query line the filter button may take:
// a third of it. The field is sized to leave it that, so a query typed long
// keeps the rest.
func (m Model) filterButtonRoom() int {
	return m.headWidth() / 3
}

// queryButton is the filter button beside the query field: every column the
// field's text leaves, and a third of the line while the text takes more. Its
// key stands on it only in columns that nothing else needs, so the field is not
// sized for it (layout).
func (m Model) queryButton() string {
	if m.filterKeyFits(m.queryInput().Value()) {
		label, key := m.theme.ProjectName, m.theme.Help
		if m.over.is(hoverFilter, 0) {
			label, key = m.theme.OnHover(label), m.theme.OnHover(key)
		}
		return m.filterButton(math.MaxInt) + key.Render(filterKey) + label.Render(" ")
	}
	free := m.headWidth() - 1 - lipgloss.Width(m.queryField()) - 1
	return m.filterButton(max(free, m.filterButtonRoom()))
}

// filterKeyFits reports that the query line has room for the filter button with
// the whole filter and its key while query is typed.
func (m Model) filterKeyFits(query string) bool {
	in := m.queryInput()
	field := lipgloss.Width(in.Prompt+cmp.Or(query, in.Placeholder)) + 1 // the cursor's cell
	button := lipgloss.Width(m.filterButton(math.MaxInt) + filterKey + " ")
	return field+1+button <= m.headWidth()-1
}

// queryInput is the query of the list on screen.
func (m Model) queryInput() textinput.Model {
	if m.agents.shown {
		return m.agents.query
	}
	return m.input
}

// queryField is the query line's field, of the list on screen, without the
// blank columns its input pads it to: its prompt and text, the blanks typed
// at its end too, and the column after them the cursor stands in. The text
// is measured from the input, as a blank typed and the cursor's cell read
// as the padding on the screen.
func (m Model) queryField() string {
	in := m.queryInput()
	field := m.fieldView(in, focusList)
	used := max(lipgloss.Width(strings.TrimRight(ansi.Strip(field), " ")), lipgloss.Width(in.Prompt+in.Value()))
	return truncate(field, used+1, "")
}

// withFilterButton is the query field with the filter button at the right
// end of the line.
func (m Model) withFilterButton() string {
	field, button := m.queryField(), m.queryButton()
	gap := m.headWidth() - 1 - lipgloss.Width(field) - lipgloss.Width(button)
	return field + strings.Repeat(" ", max(gap, 1)) + button
}

// overFilterButton reports a terminal cell on the filter button.
func (m Model) overFilterButton(x, y int) bool {
	mr, mc := m.margins()
	if m.screen != nil || y != mr+queryRow {
		return false
	}
	end := mc + m.headWidth()
	return x < end && x >= end-lipgloss.Width(m.queryButton())
}
