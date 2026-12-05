package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The tag filter narrows both lists to the projects whose tags it holds for,
// and the agent list to their agents. The query line stays a search on the
// name (decisions/0204); the filter is set on a screen of its own, alt+f or
// the button at the end of the query line, in the language of core.Filter.
// The surface starts with [filter] default (decisions/0203), and a filter set
// on the screen lasts until the surface quits unless it is saved as the
// default.
//
// A project with an agent that waits for the user shows whatever the filter
// says, and so does that agent on the agent list: the filter sorts the work,
// and an agent that asks for the user is never sorted out of sight. Its row
// says it stands outside the filter. So does the row of a project the
// surface just wrote, on the new-project or the project screen, and of the
// one it starts on, until the filter changes: the cursor goes to that row.

// filterKey is the key that opens the filter screen, and closes it.
const filterKey = "alt+f"

// saveFilterKey saves the expression on the filter screen as the default.
const saveFilterKey = "alt+s"

// shows reports whether a project's row stands on the project list under
// the filter, and whether it stands outside the filter.
func (m Model) shows(v revier.ProjectView) (show, outside bool) {
	return showsUnder(m.tagFilter, m.kept, v)
}

// showsUnder is shows under the filter f, with kept the projects listed
// whatever f says. The row shows when f holds for the project, an agent
// there waits for the user, or kept names it.
func showsUnder(f core.Filter, kept []revier.ProjectName, v revier.ProjectView) (show, outside bool) {
	if f.Holds(v.Project.Tags) {
		return true, false
	}
	return v.Attention() || slices.Contains(kept, v.Project.Name), true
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
func readTagDoc() (doc core.TagDoc, err error) {
	err = withConfigRoot(func(root string) (err error) {
		doc, _, err = config.ReadTagDoc(root)
		return err
	})
	return doc, err
}

// catalog is every tag the projects carry or tags.md describes.
func (sf surface) catalog() []catalogRow {
	return catalogRows(core.TagCatalog(sf.projects, sf.tagDoc))
}

// filterScreen is the filter screen while it is up: the expression typed,
// and the catalog row the cursor is on.
type filterScreen struct {
	input textinput.Model
	row   int   // the catalog row the cursor is on, -1 for the input
	lines []int // the body line each catalog row was last drawn on, for a click
}

func newFilterScreen(th theme.Theme) filterScreen {
	in := newPrompt(th, "a tag expression, such as type=work and not lang=go")
	in.CharLimit = 0
	return filterScreen{input: in, row: -1}
}

// openFilter is alt+f and the filter button. The input holds the filter in
// use.
func (m Model) openFilter() (tea.Model, tea.Cmd) {
	m.err = nil
	m.toList()
	m.fscreen.input.SetValue(m.tagFilter.String())
	m.fscreen.input.CursorEnd()
	m.fscreen.row = -1
	m.body.SetYOffset(0)
	m.dialog = dialogFilter
	return m, m.fscreen.input.Focus()
}

// filterKey is every press on the filter screen. Typing edits the
// expression; up and down move through the catalog under it, where Enter
// adds the row to the expression. Enter in the input applies the expression,
// and the save key saves it as the default too; neither takes one that does
// not parse.
func (m Model) filterKey(msg keyPress) (tea.Model, tea.Cmd) {
	fs := m.fscreen
	rows := m.surface().catalog()
	m.err = nil
	var cmd tea.Cmd
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Back, m.keys.Filter):
		m.closeFilter()
		return m, nil
	case key.Matches(msg, m.keys.Up):
		fs.row = max(fs.row-1, -1)
	case key.Matches(msg, m.keys.Down):
		fs.row = min(fs.row+1, len(rows)-1)
	case key.Matches(msg, m.keys.Enter) && fs.row >= 0 && fs.row < len(rows):
		fs.add(rows[fs.row])
	case key.Matches(msg, m.keys.Enter):
		return m.applyFilter(false)
	case msg.String() == saveFilterKey:
		return m.applyFilter(true)
	case altRune(msg):
	default:
		fs.row = -1
		fs.input, cmd = fs.input.Update(msg.input())
	}
	// A key that leaves the cursor in the input shows the body from its top,
	// where an expression that does not parse is said. The wheel scrolls the
	// body without a key, and the body stays where the wheel left it.
	if fs.row < 0 {
		m.body.SetYOffset(0)
	}
	return m, cmd
}

// add joins a catalog row to the expression with and, and puts the cursor
// back in the input.
func (fs *filterScreen) add(r catalogRow) {
	text := strings.TrimRightFunc(fs.input.Value(), unicode.IsSpace)
	if strings.TrimSpace(text) != "" {
		text += " and "
	}
	fs.input.SetValue(text + r.word())
	fs.input.CursorEnd()
	fs.row = -1
}

// applyFilter narrows the lists by the expression and closes the screen,
// once it parses; saved, it is written as [filter] default first. An empty
// expression is no filter.
func (m Model) applyFilter(save bool) (tea.Model, tea.Cmd) {
	text := strings.TrimSpace(m.fscreen.input.Value())
	f, err := core.ParseFilter(text)
	if err != nil {
		m.err = err
		return m, nil
	}
	if save {
		if m.err = m.config.set("filter", "default", text); m.err != nil {
			return m, nil
		}
	}
	if f.String() != m.tagFilter.String() {
		m.kept = nil
	}
	m.tagFilter = f
	m.closeFilter()
	m.reload()
	return m, nil
}

// closeFilter leaves the screen for the list it was opened over.
func (m *Model) closeFilter() {
	m.fscreen.input.Blur()
	m.dialog = dialogNone
	m.layout()
}

// filterHelp is the footer on the filter screen.
func (fs *filterScreen) help(k keyMap) []key.Binding {
	enter := "apply"
	if fs.row >= 0 {
		enter = "add to the filter"
	}
	return []key.Binding{
		helpKey("enter", enter), helpKey("↑↓", "tags"), helpKey(saveFilterKey, "apply and save as default"),
		helpKey("esc", "cancel"), k.Quit,
	}
}

// filterCount is the rule's line on the filter screen: how many projects the
// list would show under the expression, while it parses. The kept projects
// count only while the expression is the filter in use: applying another
// one drops them.
func (m Model) filterCount() string {
	all := core.Count(len(m.views), "project")
	f, err := core.ParseFilter(m.fscreen.input.Value())
	if err != nil {
		return all
	}
	kept := m.kept
	if f.String() != m.tagFilter.String() {
		kept = nil
	}
	n := 0
	for _, v := range m.views {
		if show, _ := showsUnder(f, kept, v); show {
			n++
		}
	}
	return fmt.Sprintf("%d of %s", n, all)
}

// screen stands in the list's place while the screen is up, and the line the
// cursor is on, -1 while it is in the input. hover is the catalog row under
// the pointer, or -1.
func (fs *filterScreen) screen(sf surface, hover int) (string, int) {
	th, w := sf.theme, sf.list
	var b strings.Builder
	if _, err := core.ParseFilter(fs.input.Value()); err != nil {
		b.WriteString(filterProblem(th, fs.input.Value(), err, w))
	}
	if sf.tagDocErr != nil {
		b.WriteString(hang("  ", sf.tagDocErr.Error(), w, th.Attention) + "\n")
	}
	heading := screenHeading(th, "Tags", w)
	if b.Len() == 0 {
		heading = strings.TrimPrefix(heading, "\n")
	}
	b.WriteString(heading)
	rows := sf.catalog()
	if len(rows) == 0 {
		b.WriteString(sayIn(th.NameDim, "No project has a tag. Add one on the project screen, "+sf.keys.Edit.Help().Key+".", w) + "\n")
	}
	at := -1
	fs.lines = fs.lines[:0]
	for i, r := range rows {
		line := strings.Count(b.String(), "\n")
		fs.lines = append(fs.lines, line)
		if i == fs.row {
			at = line
		}
		b.WriteString(catalogLine(th, r, i == fs.row, i == hover && i != fs.row, w) + "\n")
	}
	return b.String(), at
}

// rowAt is the catalog row drawn on a body line, if one is.
func (fs *filterScreen) rowAt(line int) (int, bool) {
	for i, at := range fs.lines {
		if at == line {
			return i, true
		}
	}
	return 0, false
}

// The columns of a catalog row: the key, or a value under it, then how many
// projects carry it, then what tags.md says it means.
const (
	catalogTagWidth   = 24
	catalogCountWidth = 13
)

// catalogLine is one row of the catalog on the filter screen.
func catalogLine(th theme.Theme, r catalogRow, sel, over bool, w int) string {
	style := rowStyle(th, sel, over)
	lead := style(th.Path).Render("  ")
	if sel {
		lead = cursor(th, true)
	}
	label := plain.Line(r.key)
	if r.isValue {
		label = "  " + plain.Line(r.value)
	}
	line := lead + style(th.ProjectName).Render(pad(ellipsis(label, catalogTagWidth-1), catalogTagWidth)) +
		style(th.Count).Render(pad(core.Count(r.count, "project"), catalogCountWidth)) +
		style(th.Meta).Render(plain.Line(r.description))
	return fill(clipTo(line, w), w, style)
}

// filterProblem is where an expression stops parsing: the expression, and
// under it a mark at that place and what is wrong there.
func filterProblem(th theme.Theme, text string, err error, w int) string {
	var fe *core.FilterError
	if !errors.As(err, &fe) {
		return hang("  ", err.Error(), w, th.Attention) + "\n"
	}
	body := strings.TrimLeftFunc(text, unicode.IsSpace)
	col := lipgloss.Width(plain.Line(text[:len(text)-len(body)+min(fe.Pos, len(body))]))
	return clipTo(" "+th.ProjectName.Render(plain.Line(text)), w) + "\n" +
		clipTo(" "+strings.Repeat(" ", col)+th.Attention.Render("^ "+fe.Msg), w) + "\n"
}

// filterButton is the button at the end of the query line that opens the
// filter screen, room columns at most: "filter", or "filter:" and the
// expression in use, cut to fit.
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
	return label.Render(head) + expr.Render(ellipsis(plain.Line(m.tagFilter.String()), max(room-len(head)-1, 1))) + label.Render(" ")
}

// filterButtonRoom is the most of the query line the filter button takes: a
// third of it, so the query keeps the rest.
func (m Model) filterButtonRoom() int {
	return m.headWidth() / 3
}

// withFilterButton is a query field with the filter button at the right end
// of the line.
func (m Model) withFilterButton(field string) string {
	button := m.filterButton(m.filterButtonRoom())
	gap := m.headWidth() - 1 - lipgloss.Width(field) - lipgloss.Width(button)
	return field + strings.Repeat(" ", max(gap, 1)) + button
}

// overFilterButton reports a terminal cell on the filter button.
func (m Model) overFilterButton(x, y int) bool {
	mr, mc := m.margins()
	if m.dialog != dialogNone || y != mr+queryRow {
		return false
	}
	end := mc + m.headWidth()
	return x < end && x >= end-lipgloss.Width(m.filterButton(m.filterButtonRoom()))
}
