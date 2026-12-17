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
	return showsUnder(m.tagFilter, m.listedAnyway(), v)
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
	// A key that leaves the cursor in the input shows the body from its top.
	// The body is not scrolled to a problem under the catalog: on a short
	// screen that moved the catalog away on each key, and Enter says the
	// problem in the footer. The wheel scrolls the body without a key, and
	// the body stays where the wheel left it.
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
		m.kept, m.raisedOn = nil, ""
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
	kept := m.listedAnyway()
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
//
// The problem of an expression that does not parse is said under the
// catalog, so the catalog stays where it is while one is typed, and stands
// right under the count: lines kept over it for a problem were an empty gap
// that hid the catalog on a short screen.
func (fs *filterScreen) screen(sf surface, hover int) (string, int) {
	th, w := sf.theme, sf.list
	var b strings.Builder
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
	label := catalogLabelWidth(rows, w)
	for i, r := range rows {
		line := strings.Count(b.String(), "\n")
		fs.lines = append(fs.lines, line)
		if i == fs.row {
			at = line
		}
		b.WriteString(catalogLine(th, r, i == fs.row, i == hover && i != fs.row, label, w) + "\n")
	}
	if _, err := core.ParseFilter(fs.input.Value()); err != nil {
		b.WriteString("\n" + strings.Join(filterProblem(th, fs.input.Value(), err, w), "\n") + "\n")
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

// catalogCountWidth is the column a catalog row's count takes: the widest,
// "999 projects", and the air after it.
const catalogCountWidth = 14

// catalogLabelWidth is the column a catalog row's key or value takes in a
// line w wide: the widest of them, with the air after it, and a third of the
// line at most, so the counts and what the tags mean keep the rest.
func catalogLabelWidth(rows []catalogRow, w int) int {
	widest := 0
	for _, r := range rows {
		widest = max(widest, lipgloss.Width(catalogLabel(r)))
	}
	return min(widest+2, max(w/3, 8))
}

// catalogLabel is a catalog row's key, or its value under the key.
func catalogLabel(r catalogRow) string {
	if r.isValue {
		return "  " + plain.Line(r.value)
	}
	return plain.Line(r.key)
}

// catalogNarrow is the width under which a catalog row says no meaning: the
// key and the count leave a meaning too few columns to be read.
const catalogNarrow = 50

// catalogLine is one row of the catalog on the filter screen: the key, or a
// value under it, label columns wide, then how many projects carry it, then
// what tags.md says it means.
func catalogLine(th theme.Theme, r catalogRow, sel, over bool, label, w int) string {
	style := rowStyle(th, sel, over)
	lead := style(th.Path).Render("  ")
	if sel {
		lead = cursor(th, true)
	}
	line := lead + style(th.ProjectName).Render(pad(ellipsis(catalogLabel(r), label-2), label))
	if w < catalogNarrow {
		line += style(th.Count).Render(core.Count(r.count, "project"))
	} else {
		line += style(th.Count).Render(pad(core.Count(r.count, "project"), catalogCountWidth)) +
			style(th.Meta).Render(plain.Line(r.description))
	}
	return fill(ellipsis(line, w), w, style)
}

// filterProblemLines is the most lines the filter screen says an expression
// that does not parse in, under its catalog: the expression, and the mark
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
	echo := ellipsis(" "+th.ProjectName.Render(plain.Line(text)), w)
	mark := " " + strings.Repeat(" ", col)
	if w-lipgloss.Width(mark)-2 < minTyped {
		lines := []string{echo, clipTo(mark+th.Attention.Render("^"), w)}
		return capLines(append(lines, strings.Split(hang("  ", fe.Msg, w, th.Attention), "\n")...), filterProblemLines, w)
	}
	lines := strings.Split(hang(mark+th.Attention.Render("^ "), fe.Msg, w, th.Attention), "\n")
	return capLines(append([]string{echo}, lines...), filterProblemLines, w)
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
// field's text leaves, and a third of the line while the text takes more.
func (m Model) queryButton() string {
	free := m.headWidth() - 1 - lipgloss.Width(m.queryField()) - 1
	return m.filterButton(max(free, m.filterButtonRoom()))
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
	return ansi.Truncate(field, used+1, "")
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
	if m.dialog != dialogNone || y != mr+queryRow {
		return false
	}
	end := mc + m.headWidth()
	return x < end && x >= end-lipgloss.Width(m.queryButton())
}
