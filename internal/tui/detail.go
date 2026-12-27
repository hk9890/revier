package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/viewport"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The list's width bounds, the least the pane needs beside it, the widest
// the pane sets its facts when it lays the mirror beside them, and the least
// the mirror has there.
//
// The list is a table of two columns - the project, and its agent's state -
// and stops at the width that holds both whole. Past that every column goes
// to the pane. Below the least the two need together, there is no pane.
const (
	minListWidth   = 56
	maxListWidth   = 80
	minPaneWidth   = 44
	maxFactsWidth  = 80
	minMirrorWidth = 100
)

// minMirrorRows is the least of an agent's screen the project pane shows: its
// last rows are the agent's input box, and fewer show nothing but that.
const minMirrorRows = 8

// widePaneWidth is the pane width at which the pane lays the mirror beside
// the facts: the least that holds the facts and a mirror minMirrorWidth wide.
const widePaneWidth = paneChrome + maxFactsWidth + gridGap + minMirrorWidth

// paneWidth is what the detail pane gets, or zero when the terminal is too
// narrow to give both the list and the pane their least, or the screen in view
// has no pane. The list takes half up to its cap, and the pane takes the rest.
func (m Model) paneWidth() int {
	inner, _ := m.inner()
	if m.screen != nil && m.shape().pane == nil || inner < minListWidth+minPaneWidth {
		return 0
	}
	list := min(max(inner/2, minListWidth), maxListWidth)
	return inner - list
}

// paneCols is the columns the pane renders in: its share beside the list,
// or, on a terminal too narrow to split, the whole width while the cursor is
// on it, where it stands in the list's place. Zero is a pane not on screen:
// a screen with no pane has none, also over a cursor the pane keeps. A dialog
// over the surface keeps the list's place on a narrow terminal, whatever the
// cursor was on when it opened: its rows are what Enter acts on, and a
// close's question in the pane's place hid the choices it asks between.
func (m Model) paneCols() int {
	if pane := m.paneWidth(); pane > 0 {
		return pane
	}
	if m.focus != focusList && m.screen == nil {
		w, _ := m.inner()
		return w
	}
	return 0
}

// paneChrome is the border column and the padding column the pane's frame
// takes from what it holds. In the list's place the pane has no border, since
// nothing stands left of it to set it off from, and the border's column is
// blank: the pane's content starts in the same column as beside the list.
const paneChrome = 2

// paneRise is the rows the pane beside the list starts above the list's rows:
// the query line and the rule, which stand in the list's column.
const paneRise = 2

func newDetail(th theme.Theme) viewport.Model {
	v := viewport.New()
	// A border takes its own colour: without one it is drawn in the
	// terminal's text colour, brighter than the rules it meets. The style
	// sets no foreground, because every cell of the pane with no colour of
	// its own takes it, the mirror's text among them.
	v.Style = lipgloss.NewStyle().
		Border(lipgloss.NormalBorder(), false, false, false, true).
		BorderForeground(th.Border.GetForeground()).
		PaddingLeft(1)
	return v
}

// syncDetail rebuilds the pane for whatever the cursor is on. It runs after
// every message, because the cursor moves on a keypress and the content
// changes on a survey. The wheel scrolls the pane; a survey keeps that
// scroll, and a different project starts at its top. The pane's own cursor
// is kept on a row that exists, and on the screen (followCursor), and in a
// section that exists: an agent that exits takes its section with it, and the cursor goes
// back to the list, where Tab would have taken it.
func (m *Model) syncDetail() {
	if !slices.Contains(m.sections(), m.focus) {
		*m = m.focusOn(focusList)
	}
	cols := m.paneCols()
	if cols == 0 {
		return
	}
	// A viewport's width is its outside, border and padding included. Beside
	// the list the pane also takes the query line and the rule.
	_, h := m.inner()
	if m.paneWidth() > 0 {
		h += paneRise
	}
	m.detail.SetWidth(cols)
	m.detail.SetHeight(h)
	m.detailMore = false
	if s := m.screen; s != nil {
		m.detail.SetContent(s.shape().pane(m.surface()))
		return
	}
	// The agent list's pane scrolls its mirror itself, under a head that
	// stays (mirror.go).
	if m.agents.shown {
		lit := -1
		if m.over.kind == hoverCopy {
			lit = m.over.index
		}
		content, at, copies := m.agents.pane(m.surface(), &m.mirror, m.now(), m.detail.Height(), lit, m.agentActions)
		m.detail.SetContent(content)
		m.actionsAt, m.copyAt = at, copies
		m.detail.GotoTop()
		return
	}
	v, ok := m.selected()
	if !ok {
		m.detail.SetContent("")
		return
	}
	fresh := v.Project.Name != m.shown
	if fresh {
		m.shown = v.Project.Name
		m.forgetPane()
	}
	m.tcursor = clampRow(m.tcursor, len(m.targetRows()))
	m.aorderAt = m.now()
	m.chooseAgent()
	content := m.detailContent(v)
	m.detail.SetContent(content)
	// A viewport keeps its offset over a content that got shorter, and the
	// wheel over a mirror scrolls the mirror: a pane that fits again would
	// stand scrolled with nothing to bring its top back.
	m.detail.SetYOffset(m.detail.YOffset())
	if fresh {
		m.detail.GotoTop()
	}
	// A short terminal can end the pane above a section, and a pane that
	// ends on a blank line reads as a pane with nothing more: its last line
	// says there is, until the pane is scrolled to where no text is below.
	// Where the cursor's row is decides where the pane ends, so it is asked
	// after the pane follows the row, and again after the line it takes.
	lines := strings.Split(content, "\n")
	m.followCursor()
	if m.textBelow(lines) {
		m.detailMore = true
		m.detail.SetHeight(h - 1)
		m.followCursor()
	}
	if m.detailMore && !m.textBelow(lines) {
		m.detailMore = false
		m.detail.SetHeight(h)
		m.detail.SetYOffset(m.detail.YOffset())
	}
}

// textBelow reports a line of lines, the pane's content, with text under
// the last line the pane shows. The blank lines a content ends on are no
// more to scroll to.
func (m *Model) textBelow(lines []string) bool {
	end := m.detail.YOffset() + m.detail.Height() - m.detail.Style.GetVerticalFrameSize()
	for _, l := range lines[min(max(end, 0), len(lines)):] {
		if strings.TrimSpace(ansi.Strip(l)) != "" {
			return true
		}
	}
	return false
}

// followCursor keeps the row of the pane's cursor on the screen, until the
// wheel scrolls the pane past it to what stands under the last row.
func (m *Model) followCursor() {
	switch {
	case m.detailRead:
	case m.focus == focusTargets && m.tcursor < len(m.tlines):
		m.followPane(m.tlines[m.tcursor])
	case m.focus == focusAgents && m.acursor < len(m.alines):
		// The last line first, so a row taller than the pane shows its start.
		m.followPane(m.alines[m.acursor].end - 1)
		m.followPane(m.alines[m.acursor].start)
	}
}

// rowAway reports the row of the pane's cursor out of view, where the wheel left
// it. Enter and del run nothing there: a press on one shows it.
func (m Model) rowAway() bool {
	if !m.detailRead || m.screen != nil || m.agents.shown {
		return false
	}
	at := m.detail.YOffset()
	m.detailRead = false
	m.followCursor()
	return m.detail.YOffset() != at
}

// paneView is the pane as drawn, with the line that says more is below it
// when syncDetail left that line free.
func (m Model) paneView(pane viewport.Model) string {
	if !m.detailMore {
		return pane.View()
	}
	return pane.View() + "\n" + pane.Style.Render(m.theme.Meta.Render(m.theme.Glyphs.More+" more"))
}

// followPane keeps a line of the pane on the screen, scrolling by the least
// that does it, as the list does for its cursor.
func (m *Model) followPane(line int) {
	switch {
	case line < m.detail.YOffset():
		m.detail.SetYOffset(line)
	case line >= m.detail.YOffset()+m.detail.Height():
		m.detail.SetYOffset(line - m.detail.Height() + 1)
	}
}

// detailContent is what this project is, then what is up, then what its agents
// are doing, then the screen of the agent under the pane's cursor, mirrored
// as the agent list's pane mirrors it.
//
// A narrow pane stacks them, and the mirror takes the rows the others leave,
// where they are enough for it (agentScreen).
// A wide pane puts the mirror beside the rest, so it has the whole height;
// widePaneWidth is the least pane that gives it minMirrorWidth there.
func (m *Model) detailContent(v revier.ProjectView) string {
	w := m.paneCols() - paneChrome
	key, _, mirrored := m.mirrored()
	// An agent the pane has not settled on has no screen to show yet.
	if !m.pane.settled() {
		key = listedKey{}
	}
	facts := m.facts(v, m.factsWidth())
	if !m.besideFacts() {
		if !mirrored {
			return facts
		}
		return facts + m.agentScreen(key, w, m.detail.Height()-strings.Count(facts, "\n"))
	}
	if !mirrored {
		return facts
	}
	// The mirror starts level with the name: its heading's blank line is a
	// separator from a section above it, and there is none here. Beside facts
	// taller than the pane it ends over the line that says so.
	rows := m.detail.Height() + 1
	if strings.Count(facts, "\n") > m.detail.Height() {
		rows--
	}
	return lipgloss.JoinHorizontal(lipgloss.Top,
		lipgloss.NewStyle().Width(maxFactsWidth).Render(facts),
		strings.Repeat(" ", gridGap),
		strings.TrimPrefix(m.agentScreen(key, w-gridGap-maxFactsWidth, rows), "\n"))
}

// besideFacts reports the wide layout of the project pane: the mirror beside
// the facts, and not under them.
func (m Model) besideFacts() bool {
	return !m.agents.shown && m.paneCols() >= widePaneWidth
}

// factsWidth is the width of the project pane's facts: the pane's, or beside
// the mirror the facts' own.
func (m Model) factsWidth() int {
	if m.besideFacts() {
		return maxFactsWidth
	}
	return m.paneCols() - paneChrome
}

// agentScreen is the project pane's part below the facts: the mirror of the
// agent under the pane's cursor, under its heading. The agent's name and
// state are on its row above and are not repeated. rows counts the heading,
// and a pane with fewer than minMirrorRows under it shows neither.
func (m *Model) agentScreen(key listedKey, w, rows int) string {
	room := rows - 2 // the heading and the blank line before it
	if room < minMirrorRows {
		room = 0
	}
	body := m.mirror.view(*m.theme, key, w, room)
	if room == 0 {
		return ""
	}
	return heading(*m.theme, "Screen", w) + body
}

// facts is the pane's first part: what this project is, then what is up,
// then what the agents are doing.
//
// A path, an activity line and a program's message wrap: they are the fields
// worth reading whole, and a cut takes exactly the end that says which checkout,
// which step or what is asked.
func (m *Model) facts(v revier.ProjectView, w int) string {
	th := *m.theme
	var b strings.Builder

	line := func(label, value string, style lipgloss.Style) {
		b.WriteString(hang(th.Label.Render(pad(label, detailLabelWidth)), value, w, style))
		b.WriteString("\n")
	}

	// The name stands level with the list's query, and the rule under it
	// level with the list's rule, so the two columns read as one head.
	b.WriteString(m.nameLine(v.Project.Name, w))
	b.WriteString("\n")
	b.WriteString(th.Border.Render(strings.Repeat("─", max(w, 0))))
	b.WriteString("\n")

	// Before a survey looked for the project, the view is the file's alone, and
	// says nothing about what runs: the pane says so, as the row does by carrying
	// no mark.
	status, style := th.Glyphs.Stopped+" stopped", th.NameDim
	if !m.looked(v.Project.Name) {
		status, style = "surveying", th.NameDim
	}
	switch {
	case v.Invalid != "":
		status, style = "invalid", th.PathMissing
	case v.Held():
		status, style = th.Glyphs.Running+" running", th.Open
	// git makes the directory as it starts, so the word is the same before
	// and after a survey finds it: nothing opens there yet.
	case m.cloning == v.Project.Name:
		status, style = "cloning", th.NameDim
	case m.openingHome(v.Project.Name):
		status, style = "opening", th.NameDim
	case m.unknown(v):
		status, style = "unknown", th.NameDim
	case !v.PathExists:
		status, style = "not available", th.PathMissing
	}
	line("Status", status, style)
	pathStyle := th.Path
	if !v.PathExists {
		pathStyle = th.PathMissing
	}
	// A file that did not parse has no path, and an empty Path row would
	// read as if the reason under it were the path.
	if v.Project.Path != "" {
		b.WriteString(pathLine(th, "Path", config.ContractHome(v.Project.Path), w, pathStyle))
	}
	// A URL is a path to the reader: it wraps after its slashes too.
	if v.Project.GitURL != "" {
		b.WriteString(pathLine(th, "Git URL", v.Project.GitURL, w, th.Path))
	}
	// The tags row is one line until a click opens it: a project can carry
	// many, and the rows under it are what the pane is read for.
	m.tagspan = lineSpan{}
	if tags := core.SortedTags(v.Project.Tags); len(tags) > 0 {
		start := strings.Count(b.String(), "\n")
		row, toggles := tagsRow(th, tags, m.tagDoc, w, m.tagsOpen, m.over.kind == hoverTags)
		b.WriteString(row)
		if toggles {
			m.tagspan = lineSpan{start: start, end: strings.Count(b.String(), "\n")}
		}
	}
	// A file that did not load is said here, in full. The pane is the only
	// place with room for it, and the project is listed precisely so that there
	// is somewhere to read it. The reason stands in the value column, under the
	// values of the rows over it.
	if v.Invalid != "" {
		b.WriteString(hang(strings.Repeat(" ", detailLabelWidth), config.ContractHomes(v.Invalid), w, th.PathMissing))
		b.WriteString("\n")
	}
	// Only worth saying when it is the reason nothing can start. A running
	// project whose directory has since gone is a different problem, and the
	// red path already says it.
	// A file that did not load has no path to be missing and nothing to
	// clone into: what is wrong with it is the reason printed above.
	// git makes the directory as it starts, so a clone that runs is said
	// also once a survey finds the directory there. All of it explains the path,
	// and stands in the value column under it.
	// A home that opens has its directory, though the last survey was before
	// the clone that made it.
	if m.cloning == v.Project.Name || !v.PathExists && !v.Held() && v.Invalid == "" && !m.openingHome(v.Project.Name) {
		if !v.PathExists {
			line("", "Directory is not on "+m.here(), th.PathMissing)
		}
		// What Enter does about it. After a clone that failed, why it failed
		// is said in full, for the same reason as a file that did not load. A
		// git_url that cannot be cloned is said before Enter is pressed.
		last, cloneFailed := m.lastClone(v.Project)
		enter := m.enterClones(v)
		does := "Enter: " + enter
		if enter != "" && m.cloning != "" {
			does = "Enter clones it once the clone of " + string(m.cloning) + " is done"
		}
		var unclonable error
		if v.Project.GitURL != "" {
			unclonable = config.ValidateCloneURL(v.Project.GitURL)
		}
		switch {
		// Enter is refused while the clone runs, so the pane offers none.
		case m.cloning == v.Project.Name:
			line("", "Cloning; it opens once the clone is done", th.Meta)
		case cloneFailed:
			line("", "Clone failed: "+last.why, th.PathMissing)
			if enter != "" {
				line("", does, th.Meta)
			}
		case unclonable != nil:
			line("", "git_url: "+unclonable.Error(), th.PathMissing)
		case enter != "":
			line("", does, th.Meta)
		default:
			line("", "No git_url recorded to clone it from", th.PathMissing)
		}
	}

	// The rows the pane's cursor stands on: the targets, and the agents under
	// their query. Where each lands is recorded, so the cursor can be kept on
	// screen and a click can find its row.
	b.WriteString(m.statusSection(v.Project.Name, w))

	lineNow := func() int { return strings.Count(b.String(), "\n") }
	m.ainput.SetWidth(w - lipgloss.Width(promptMark) - 1)
	b.WriteString(heading(*m.theme, "Targets", w))
	m.tlines = m.tlines[:0]
	// A heading over nothing reads as a section that failed to draw.
	if len(m.targetRows()) == 0 {
		none := "No targets."
		if v.Invalid != "" {
			none = "No targets: the file did not load."
		}
		b.WriteString(hang("", none, w, th.NameDim) + "\n")
	}
	rows := m.targetRows()
	names, keys := make([]string, len(rows)), 0
	for i, row := range rows {
		names[i] = string(row.target.Name)
		keys = max(keys, lipgloss.Width(keyLabel(row.target.Key)))
	}
	column := columnOf(names, gridRest(0, w)-keys)
	for i, row := range rows {
		m.tlines = append(m.tlines, lineNow())
		b.WriteString(m.detailRow(row, column, w, m.focus == focusTargets && i == m.tcursor, m.over.is(hoverTarget, i)))
		b.WriteString("\n")
	}

	// Every agent, and what it is doing: the row only counts them by state.
	m.afield, m.alines = -1, m.alines[:0]
	if len(v.Agents) > 0 {
		b.WriteString(heading(*m.theme, "Agents", w))
		m.afield = lineNow()
		b.WriteString(m.fieldView(m.ainput, focusAgents) + "\n")
		rows := m.agentRows()
		if len(rows) == 0 {
			b.WriteString(hang("", fmt.Sprintf("No agent matches %q.", m.afilter), w, th.NameDim) + "\n")
		}
		for i, row := range rows {
			start := lineNow()
			b.WriteString(agentLines(m.spun(), row.agentItem, row.matches, w, i == m.acursor, m.over.is(hoverAgent, i), m.focus == focusAgents, true))
			b.WriteString("\n")
			m.alines = append(m.alines, lineSpan{start, lineNow()})
		}
	}

	// A program that is no agent and reports its state, such as terraform
	// waiting for a yes: it is listed for what it says, and counts nowhere.
	if len(v.Programs) > 0 {
		b.WriteString(heading(th, "Programs", w))
		names, messages := make([]string, len(v.Programs)), 0
		for i, p := range v.Programs {
			names[i] = programName(p)
			messages = max(messages, lipgloss.Width(programMessage(p)))
		}
		// A message can be longer than any row and wraps: the names leave it
		// half.
		free := gridRest(0, w)
		column := columnOf(names, free-min(messages, free/2))
		for _, p := range v.Programs {
			b.WriteString(programRow(m.spun(), p, column, w) + "\n")
		}
	}
	return b.String()
}

// programRow is one row of the pane's Programs, on the pane's grid: the
// program, its state in the record's own word, and the record's message. The
// message wraps under its own column: that of a blocked program is a question,
// and a cut takes its end.
func programRow(th theme.Theme, p revier.ProgramView, column nameColumn, w int) string {
	status, _ := p.Status.Status()
	lead := strings.Repeat(" ", detailLeadWidth)
	head := gridHead(lead, programName(p), th.ProjectName, column, statusStyle(th, status).Render(statusGlyph(th, status)+" "+p.Status.State), lipgloss.NewStyle())
	return hang(clipTo(head, w), programMessage(p), w, th.Path)
}

// programName is the record's app, else what the panel runs, and "program"
// only when neither is known.
func programName(p revier.ProgramView) string {
	return cmp.Or(plain.Line(p.Status.App), plain.Line(p.Program), "program")
}

func programMessage(p revier.ProgramView) string {
	return strings.Join(strings.Fields(plainText(p.Status.Msg)), " ")
}

// heading opens a section of the pane: a blank line, then the title with a
// rule to the pane's edge, so the sections read as blocks rather than as a
// list of lines that happens to change colour.
func heading(th theme.Theme, title string, w int) string {
	rule := max(w-lipgloss.Width(title)-1, 0)
	return "\n" + th.Heading.Render(title) + " " + th.Border.Render(strings.Repeat("─", rule)) + "\n"
}

// paneHeading is heading at the top of a pane, where no section stands above
// it to be set off by a blank line.
func paneHeading(th theme.Theme, title string, w int) string {
	return strings.TrimPrefix(heading(th, title, w), "\n")
}

// screenHeading is heading on a screen in the list's place, which has no
// pane's padding: it stands a column in, where the title and the subtitle
// over it start, and the rows' cursor bar is the one thing left of it.
func screenHeading(th theme.Theme, title string, w int) string {
	return "\n " + strings.TrimPrefix(heading(th, title, w-1), "\n")
}

// detailRow is one row of the Targets section: the target's name, whether it is
// up, and its key in the spelling the footer uses. A stopped target says
// "stopped" rather than "-", which would read as a value that failed to load.
// The row under the pane's cursor carries the list's bar and the selection's
// band across its width, so the two cursors read as one; the row under the
// pointer carries the hover's mark, because a click reaches it.
func (m Model) detailRow(row targetRow, column nameColumn, w int, sel, over bool) string {
	th := *m.theme
	style := rowStyle(th, sel, over)
	bar := style(th.Path).Render(" ")
	if sel {
		bar = th.Cursor.Render(th.Glyphs.Cursor)
	}
	lead := bar + style(th.Path).Render(" ") + kindMark(th, row, style)
	space := style(lipgloss.NewStyle())
	t := row.target
	mark, state, stateStyle, name := th.Glyphs.Stopped, "stopped", th.Count, th.NameDim
	switch {
	// A target its own config refused is a mistake to go and fix; one no host
	// here can realize is the expected result on a machine without that host.
	// The two must not read alike.
	case !t.Available && t.Reason != "":
		state, stateStyle = "invalid", th.PathMissing
	case t.Command:
		// A command target runs its command on each press and holds no
		// instance: it is never up or down, and needs no host.
		mark, state, stateStyle = strings.Repeat(" ", lipgloss.Width(mark)), "command", th.NameDim
	case !t.Available:
		state = "no host here"
	case t.Unknown != "":
		// The host could not list this survey: up or not is not known, and
		// the footer says why.
		mark, state, stateStyle = strings.Repeat(" ", lipgloss.Width(mark)), "unknown", th.NameDim
	case row.unsurveyed:
		// Whether the target is up is not known yet, and the row says so rather
		// than "stopped".
		mark, state, stateStyle = strings.Repeat(" ", lipgloss.Width(mark)), "surveying", th.NameDim
	case !t.Ref.IsZero():
		mark, state, stateStyle, name = th.Glyphs.Running, "running", th.Open, th.ProjectName
	}
	if row.opening {
		mark, state, stateStyle = m.spun().Glyphs.Working, "opening", th.NameDim
	}
	head := gridHead(lead, string(t.Name), style(name), column, style(stateStyle).Render(mark+" "+state), space)
	return fill(clipTo(head+style(th.Help).Render(ellipsis(keyLabel(t.Key), gridRest(column.width, w))), w), w, style)
}

// kindMark is the end of a target row's lead, in front of its name: the window
// or container glyph, or for a tab the branch that hangs it under its
// container, then a space. A set without the kind glyphs leaves the column
// blank in front of a window or container, so their names stay in line with
// the tabs'.
func kindMark(th theme.Theme, row targetRow, style func(lipgloss.Style) lipgloss.Style) string {
	glyph := th.Glyphs.Window
	switch {
	case row.kind == kindContainer:
		glyph = th.Glyphs.Container
	case row.kind == kindTab && row.last:
		glyph = th.Glyphs.LastBranch
	case row.kind == kindTab:
		glyph = th.Glyphs.Branch
	}
	if glyph == "" {
		glyph = " "
	}
	return style(th.Count).Render(glyph) + style(lipgloss.NewStyle()).Render(" ")
}

// within is the matches that fall in n bytes from start, counted from start.
func within(matches []int, start, n int) []int {
	var out []int
	for _, i := range matches {
		if i >= start && i < start+n {
			out = append(out, i-start)
		}
	}
	return out
}

// gridHead is the start of a row of the pane's grid, the part both sections
// share: the lead, then the name and the state, each cut to leave a gap before
// the next column, so no name or state can push the columns after it. space
// styles the padding, so a selected row's background runs unbroken.
func gridHead(lead, name string, style lipgloss.Style, column nameColumn, state string, space lipgloss.Style) string {
	return lead + column.cell(name, style, space) + gridCell(state, detailStateWidth, space)
}

// nameColumn is the name column of a table's rows: its width, and which part a
// name too long for it keeps.
type nameColumn struct {
	width int
	names []string          // the names in it, which a cut keeps apart (cutApart)
	cells map[string]string // each name as its cell shows it, cut once for all rows
}

// columnOf is the column of names: as wide as the widest of them and its gap,
// at most room, which is what the other columns leave, and at least
// detailNameWidth. Names that share their start were cut to the same letters
// beside an empty half row, and a wrong name is how the wrong target closes.
//
// A name too long for it is cut as cutApart says.
func columnOf(names []string, room int) nameColumn {
	widest := 0
	for _, name := range names {
		widest = max(widest, lipgloss.Width(name)+1)
	}
	width := max(min(widest, room), detailNameWidth)
	return nameColumn{width: width, names: slices.Clone(names), cells: cutApart(names, width-1)}
}

func (c nameColumn) cut(name string, width int) string {
	return cmp.Or(cutApart(c.names, width)[name], elide(name, width))
}

// cutApart is each name cut to width. A cut is in the middle, as a folded
// project's is: names that share their start differ at the end. Names that read
// the same by that cut differ in the middle, and are cut at the end, which
// shows more of it. Those that still read the same show the part where they
// differ, after a few characters that they share: a name that is the start of
// another has no more to show. The others keep their cut.
func cutApart(names []string, width int) map[string]string {
	cuts := make(map[string]string, len(names))
	for _, name := range names {
		cuts[name] = elide(name, width)
	}
	cut := func(name string, _ int) string { return ellipsis(name, width) }
	// Each round parts at least one name from those it reads like, where the
	// width lets it.
	for range names {
		alike := map[string][]string{}
		for name, drawn := range cuts {
			alike[drawn] = append(alike[drawn], name)
		}
		if len(alike) == len(cuts) {
			break
		}
		for _, group := range alike {
			if len(group) > 1 {
				shared := sharedStart(group)
				for _, name := range group {
					cuts[name] = cut(name, shared)
				}
			}
		}
		cut = func(name string, shared int) string {
			context := tailAtWidth(name[:shared], 3)
			return "…" + ellipsis(context+name[shared:], width-1)
		}
	}
	return cuts
}

// sharedStart is how many bytes the names share from their start, in whole
// characters.
func sharedStart(names []string) int {
	at := 0
	for _, c := range screenCells(names[0], nil) {
		for _, name := range names {
			if !strings.HasPrefix(name[min(at, len(name)):], c.s) {
				return at
			}
		}
		at += len(c.s)
	}
	return at
}

// shown is a name as its cell in the column shows it.
func (c nameColumn) shown(name string) string {
	return cmp.Or(c.cells[name], elide(name, c.width-1))
}

// cell is a name in the column.
func (c nameColumn) cell(name string, style, space lipgloss.Style) string {
	return gridCell(style.Render(c.shown(name)), c.width, space)
}

func gridCell(s string, width int, space lipgloss.Style) string {
	s = ellipsis(s, width-1)
	return s + space.Render(strings.Repeat(" ", width-lipgloss.Width(s)))
}

// gridRest is the width left after gridHead: a target's key, or a program's
// message.
func gridRest(nameWidth, w int) int {
	return w - detailLeadWidth - nameWidth - detailStateWidth
}

// The pane's columns. Narrower than the list's, because the pane is. The lead
// is the cursor bar, a space, and a target's kind mark and a space, which the
// machines screen's agent row leaves blank. The state column fits the widest state, a
// glyph and "no host here", and a gap, so the key or activity after it has the
// room. detailNameWidth is the least of the name column (columnOf).
const (
	detailLabelWidth = 9
	detailLeadWidth  = 4
	detailNameWidth  = 10
	detailStateWidth = 15
)

// nameLine is the pane's first line: the name button, and the project's
// project-line status at the right edge where the button leaves room for it
// (nameButtonText).
func (m Model) nameLine(name revier.ProjectName, w int) string {
	button := m.nameButton(name, w)
	room := w - lipgloss.Width(button) - gridGap
	status := m.statusAt(core.StatusProjectLine, name).fit(*m.theme, room)
	if status == "" {
		return button
	}
	return button + strings.Repeat(" ", w-lipgloss.Width(button)-lipgloss.Width(status)) + status
}

// statusSection is the project's project status: a section of the pane under
// the status's title, one segment to a line. Nothing
// shown yet is no section at all. An answer is shown only while its place
// has the status that gave it, so that status's title is the place's own.
func (m Model) statusSection(name revier.ProjectName, w int) string {
	result := m.statusAt(core.StatusProject, name)
	if len(result.segments) == 0 {
		return ""
	}
	title := result.from.Title
	if title == "" {
		title = statusTitle
	}
	th := *m.theme
	var b strings.Builder
	b.WriteString(heading(th, title, w))
	for _, s := range result.segments {
		b.WriteString(result.style(th, s.Level).Render(ellipsis(s.Text, w)))
		b.WriteString("\n")
	}
	return b.String()
}
