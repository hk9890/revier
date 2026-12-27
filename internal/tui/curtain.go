package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/curtain"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/theme"
)

// The curtain covers one monitor while a full shutdown or a restore from the
// popup runs, and shows the walk's progress alone. The
// surface that runs the walk sends its state over the curtain's socket; the
// curtain draws the latest one and sends back what the user pressed. The
// main monitor's curtain lists every step while the walk runs, and at an end
// that did not go well the steps that failed, were skipped or left an agent
// out; another monitor's shows the title and the bar. A curtain ends when its
// socket does.

// The bars' widths, and the columns right of a bar that its count takes.
const (
	curtainBar          = 62
	curtainSecondaryBar = 40
	curtainCount        = 11
)

// curtainButtonLines is how many lines the button adds under the block: two
// blank, the button, one blank and the hint.
const curtainButtonLines = 5

// The columns and the rows a curtain leaves free at each edge of its monitor.
const (
	curtainMarginCols = 2
	curtainMarginRows = 1
)

// A curtain's window opens with CurtainCols by CurtainRows cells, and only then
// is made to cover its monitor. The window host says that it does before the
// terminal says how large it is, so a state can come first.
const (
	CurtainCols = 10
	CurtainRows = 3
)

// covers reports a window that covers its monitor. A desktop can open one a
// little larger than asked.
func (m curtainModel) covers() bool { return m.width >= 2*CurtainCols || m.height >= 2*CurtainRows }

// curtainFrame is how often the spinner of the step that runs turns.
const curtainFrame = 100 * time.Millisecond

// curtainModel is one curtain.
type curtainModel struct {
	client     *curtain.Client
	gone       func() // says that the socket ended
	main       bool
	th         theme.Theme
	state      curtain.State
	width      int
	height     int
	frame      int
	compact    bool
	cancelling bool // the user cancelled here; the state says so once the surface took it
}

// curtainStateMsg is a state the surface sent; ok is false once the socket
// ended.
type curtainStateMsg struct {
	state curtain.State
	ok    bool
}

// curtainTickMsg turns the spinner.
type curtainTickMsg struct{}

// NewCurtain is the curtain of one monitor, on the socket client reached.
// main is the primary monitor's curtain, which lists the steps. gone runs once
// the socket ended. The curtain does not quit then: it keeps its last picture
// until its process ends.
func NewCurtain(client *curtain.Client, main bool, th theme.Theme, gone func()) tea.Model {
	return curtainModel{client: client, main: main, th: th, gone: gone}
}

func (m curtainModel) Init() tea.Cmd {
	return tea.Batch(m.waitState(), curtainTick())
}

// waitState delivers the next state of the socket to the update loop.
func (m curtainModel) waitState() tea.Cmd {
	states := m.client.States()
	return func() tea.Msg {
		st, ok := <-states
		return curtainStateMsg{state: st, ok: ok}
	}
}

func curtainTick() tea.Cmd {
	return tea.Tick(curtainFrame, func(time.Time) tea.Msg { return curtainTickMsg{} })
}

// send tells the surface what the user pressed. A send that fails means the
// socket ended, and its end is the curtain's.
func (m curtainModel) send(cmd curtain.Command) tea.Cmd {
	client := m.client
	return func() tea.Msg {
		_ = client.Send(cmd)
		return nil
	}
}

func (m curtainModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.ColorProfileMsg:
		m.th = m.th.In(msg.Profile)
	case curtainStateMsg:
		if !msg.ok {
			m.gone()
			return m, nil
		}
		before := m.shape()
		m.state = plainState(msg.state)
		if m.shape() != before {
			return m, tea.Batch(tea.ClearScreen, m.waitState())
		}
		return m, m.waitState()
	case curtainTickMsg:
		m.frame++
		return m, curtainTick()
	case tea.FocusMsg:
		if m.main {
			return m, m.send(curtain.Shown)
		}
	case tea.KeyPressMsg:
		return m.key(msg.String())
	case tea.MouseClickMsg:
		mouse := msg.Mouse()
		if mouse.Button != tea.MouseLeft {
			return m, nil
		}
		if b := m.layout().button; b.row >= 0 && mouse.Y == b.row && mouse.X >= b.from && mouse.X < b.to {
			return m.press()
		}
	}
	return m, nil
}

// key is a key press on the curtain.
func (m curtainModel) key(k string) (tea.Model, tea.Cmd) {
	if k == "tab" && m.main && m.state.End == nil {
		m.compact = !m.compact
		return m, tea.ClearScreen
	}
	if end := m.state.End; end != nil {
		if !end.OK && (k == "enter" || k == "esc" || k == "ctrl+c") {
			return m, m.send(curtain.Close)
		}
		return m, nil
	}
	switch k {
	case "ctrl+c":
		if m.isCancelling() {
			return m, m.send(curtain.Quit)
		}
		m.cancelling = true
		return m, m.send(curtain.Cancel)
	case "esc":
		return m, m.send(curtain.Hide)
	}
	return m, nil
}

// press is a click on the button: Cancel while the walk runs, Close on a
// summary.
func (m curtainModel) press() (tea.Model, tea.Cmd) {
	switch {
	case m.state.End != nil:
		return m, m.send(curtain.Close)
	case m.isCancelling():
		return m, nil
	}
	m.cancelling = true
	return m, m.send(curtain.Cancel)
}

func (m curtainModel) isCancelling() bool { return m.cancelling || m.state.Cancelling }

func (m curtainModel) View() tea.View {
	v := tea.NewView(m.layout().text)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.ReportFocus = true
	v.BackgroundColor, v.ForegroundColor = m.th.Ground, m.th.Text
	return v
}

// curtainButton is where the button is on the screen; row is -1 when the
// screen has none.
type curtainButton struct{ row, from, to int }

// curtainScreen is the screen as text, and where its button is.
type curtainScreen struct {
	text   string
	button curtainButton
}

// layout draws the screen: a block of lines in the middle of the monitor. It
// is empty until the window covers the monitor and the first state is there.
func (m curtainModel) layout() curtainScreen {
	if !m.covers() || m.state.Mode == "" {
		return curtainScreen{button: curtainButton{row: -1}}
	}
	lines, label, hints := m.lines()
	buttonAt := -1
	var button string
	if label != "" {
		lines = append(lines, "", "")
		buttonAt = len(lines)
		button = m.buttonStyle().Render("  " + label + "  ")
		lines = append(lines, button, "", keyHints(m.th, hints...))
	}
	blockWidth := m.walkWidth()
	if m.state.End != nil {
		for _, l := range lines {
			blockWidth = max(blockWidth, lipgloss.Width(l))
		}
	}
	blockWidth = min(blockWidth, m.columns())
	top, left := max(0, (m.height-len(lines))/2), max(0, (m.width-blockWidth)/2)
	pad := strings.Repeat(" ", left)
	var b strings.Builder
	b.WriteString(strings.Repeat("\n", top))
	for _, l := range lines {
		b.WriteString(pad + m.clip(l, m.width-curtainMarginCols-left) + "\n")
	}
	screen := curtainScreen{text: b.String(), button: curtainButton{row: -1}}
	if buttonAt >= 0 {
		screen.button = curtainButton{row: top + buttonAt, from: left, to: left + lipgloss.Width(button)}
	}
	return screen
}

// columns is the most columns a line can take between the margins.
func (m curtainModel) columns() int { return m.width - 2*curtainMarginCols }

// walkWidth is the width the block is centred on while the walk runs, and at
// its end unless the summary is wider. The line that says what runs does not
// count: it changes with the steps, and the block would move with it.
func (m curtainModel) walkWidth() int {
	width := m.barWidth() + curtainCount
	if m.main && !m.compact {
		rows, _ := m.projectRows()
		for _, r := range rows {
			width = max(width, lipgloss.Width(r))
		}
	}
	return width
}

// curtainShape is how many lines the block has, and its button.
type curtainShape struct {
	lines int
	label string
}

// shape is the block's form. A state that changes it is drawn on a cleared
// screen: in one restore on GNOME, kitty kept the old button and hint beside
// the new ones where the renderer moved lines to draw the summary.
func (m curtainModel) shape() curtainShape {
	lines, label, _ := m.lines()
	return curtainShape{lines: len(lines), label: label}
}

// lines is the block above the button, the button's label, and the hints
// under it. A screen with no button has no label.
func (m curtainModel) lines() (lines []string, label string, hints []keyHint) {
	end, th := m.state.End, m.th
	lines = append(lines, th.Header.Render(m.title()), "", m.bar(), "")
	switch {
	case end != nil && (end.OK || !m.main):
		return append(lines, m.summary(m.room(len(lines)))...), "", nil
	case end != nil:
		summary := m.summary(m.room(len(lines) + 2))
		if problems := m.problems(m.room(len(lines) + 1 + len(summary))); len(problems) > 0 {
			lines = append(append(lines, problems...), "")
		}
		return append(lines, summary...), "Close", []keyHint{{"enter or esc", "close"}}
	case !m.main:
		return append(lines, th.Meta.Render("details on the main monitor")), "", nil
	case m.compact:
		lines = append(lines, m.runs())
	default:
		tail := []string{"", m.runs()}
		rows, first := m.projectRows()
		lines = append(lines, m.fit(rows, first, m.room(len(lines)+len(tail)))...)
		lines = append(lines, tail...)
	}
	if m.isCancelling() {
		return lines, "Cancelling…", []keyHint{{"", "stops after the step that runs"}, {"ctrl+c again", "quits now"}}
	}
	return lines, "Cancel", []keyHint{{"ctrl+c", "cancel"}, {"esc", "hide"}, {"tab", "layout"}}
}

// summary is the walk's summary: whole where room holds it, else one line that
// the margin cuts.
func (m curtainModel) summary(room int) []string {
	style := m.th.Meta
	if m.state.End.OK {
		style = m.th.Running
	}
	whole := strings.Split(hang("", m.state.End.Summary, m.columns(), style), "\n")
	if len(whole) <= room {
		return whole
	}
	return []string{style.Render(inline(m.state.End.Summary))}
}

// problems is each step that did not come to what the walk planned, with why,
// the failed steps first and the steps that only left something out last: whole
// where room holds them all, else one line each, as many as fit.
func (m curtainModel) problems(room int) []string {
	var whole, heads []string
	for _, state := range []curtain.RowState{curtain.RowFailed, curtain.RowSkipped, curtain.RowDone} {
		style, mark := m.th.NameDim, curtain.RowSkipped
		if state == curtain.RowFailed {
			style, mark = m.th.Attention, state
		}
		for _, r := range m.state.Rows {
			if r.State == state && (state != curtain.RowDone || r.Note != "") {
				icon, step := m.icon(mark)+" ", r.Project+" "+r.Label+": "+r.Note
				whole = append(whole, strings.Split(hang(icon, step, m.columns(), style), "\n")...)
				heads = append(heads, icon+style.Render(inline(step)))
			}
		}
	}
	if len(whole) <= room {
		return whole
	}
	return m.fit(heads, nil, room)
}

// inline is text on one line, each run of spaces and newlines one space.
func inline(text string) string { return strings.Join(strings.Fields(text), " ") }

// runs is the line that says what runs now. It is blank before the first report
// of a shutdown, so that the block keeps its height.
func (m curtainModel) runs() string {
	if m.state.Line == "" {
		return ""
	}
	return m.spinner() + " " + m.th.Meta.Render(m.state.Line+" …")
}

// room is how many rows fit between the fixed lines above them and the
// button under them, between the margins; on a monitor not yet sized, any
// number.
func (m curtainModel) room(fixed int) int {
	if m.height <= 0 {
		return math.MaxInt
	}
	return max(0, m.height-fixed-curtainButtonLines-2*curtainMarginRows)
}

// fit is as many rows as room holds, in their order, and a last line that
// counts the rest. A row that first marks goes in before any other, so a
// step that runs or failed stays in sight.
func (m curtainModel) fit(rows []string, first []bool, room int) []string {
	if len(rows) <= room {
		return rows
	}
	if room == 0 {
		return nil
	}
	shown := make([]bool, len(rows))
	n := 0
	for _, firstOnly := range []bool{true, false} {
		for i := range rows {
			if n < room-1 && !shown[i] && (!firstOnly || first != nil && first[i]) {
				shown[i] = true
				n++
			}
		}
	}
	var out []string
	for i, r := range rows {
		if shown[i] {
			out = append(out, r)
		}
	}
	return append(out, m.th.Meta.Render(fmt.Sprintf("+%d more", len(rows)-n)))
}

// clip cuts a line to width, so that it stays one line. A monitor not yet
// sized cuts none.
func (m curtainModel) clip(line string, width int) string {
	if m.width <= 0 {
		return line
	}
	return ellipsis(line, width)
}

// plainState is st with the text that comes from outside revier as plain text:
// a name, a label and what runs are one line, a note and the summary can be
// several.
func plainState(st curtain.State) curtain.State {
	st.Line = plain.Line(st.Line)
	for i, r := range st.Rows {
		st.Rows[i].Project, st.Rows[i].Label, st.Rows[i].Note = plain.Line(r.Project), plain.Line(r.Label), plain.Text(r.Note)
	}
	if st.End != nil {
		st.End.Summary = plain.Text(st.End.Summary)
	}
	return st
}

// title names the walk, or how it ended.
func (m curtainModel) title() string {
	if m.state.End != nil {
		return m.state.End.Title
	}
	title := "Restoring your session"
	if m.state.Mode == "shutdown" {
		title = "Shutting down"
	}
	if m.isCancelling() {
		title += " · cancelling"
	}
	return title
}

// bar is the progress bar and the count of steps done, which waits for the plan:
// a count of none reads as a walk with nothing to do.
func (m curtainModel) bar() string {
	width := m.barWidth()
	n, of := m.state.N, m.state.Of
	fill := 0
	if of > 0 {
		fill = width * min(n, of) / of
	}
	bar := m.th.Accent.Render(strings.Repeat("━", fill)) + m.th.Border.Render(strings.Repeat("━", width-fill))
	if of == 0 {
		return bar
	}
	return bar + "  " + m.th.Meta.Render(fmt.Sprintf("%d / %d", n, of))
}

func (m curtainModel) barWidth() int {
	if m.main {
		return curtainBar
	}
	return curtainSecondaryBar
}

func (m curtainModel) buttonStyle() lipgloss.Style {
	if m.state.End == nil && m.isCancelling() {
		return m.th.OnHover(m.th.Help)
	}
	return m.th.Cursor
}

func (m curtainModel) spinner() string {
	frames := m.th.Spinner
	if len(frames) == 0 {
		return m.th.NameDim.Render(m.th.Glyphs.Working)
	}
	return m.th.NameDim.Render(frames[m.frame%len(frames)])
}

// icon is the glyph of a step in a state.
func (m curtainModel) icon(s curtain.RowState) string {
	switch s {
	case curtain.RowDone:
		return m.th.Running.Render(m.th.Glyphs.Keep)
	case curtain.RowFailed:
		return m.th.Attention.Render(m.th.Glyphs.Skip)
	case curtain.RowRunning:
		return m.spinner()
	case curtain.RowSkipped:
		return m.th.NameDim.Render("-")
	}
	return m.th.NameDim.Render(m.th.Glyphs.Stopped)
}

// projectRows is one row per project, in the order of the walk: its state, its
// name and each step's state and label. A name wider than maxNameWidth is cut,
// so that one long name does not move the steps of the others away from their
// names. first marks a project whose step runs or failed.
func (m curtainModel) projectRows() (rows []string, first []bool) {
	var order []string
	steps := map[string][]curtain.Row{}
	nameWidth := 0
	for _, r := range m.state.Rows {
		if _, seen := steps[r.Project]; !seen {
			order = append(order, r.Project)
			nameWidth = max(nameWidth, lipgloss.Width(r.Project))
		}
		steps[r.Project] = append(steps[r.Project], r)
	}
	th := m.th
	nameWidth = min(nameWidth, maxNameWidth)
	names := cutApart(order, maxNameWidth)
	for _, project := range order {
		var parts []string
		for _, r := range steps[project] {
			parts = append(parts, m.icon(r.State)+" "+th.Meta.Render(r.Label))
		}
		state := projectState(steps[project])
		name := th.ProjectName
		if state == curtain.RowWaiting || state == curtain.RowSkipped {
			name = th.NameDim
		}
		rows = append(rows, m.icon(state)+"  "+name.Render(pad(names[project], nameWidth))+
			"   "+strings.Join(parts, "  "))
		first = append(first, state == curtain.RowRunning || state == curtain.RowFailed)
	}
	return rows, first
}

// projectState is the state a project's line shows: the step that runs,
// else one that failed, was skipped or waits, else done.
func projectState(rows []curtain.Row) curtain.RowState {
	for _, s := range []curtain.RowState{curtain.RowRunning, curtain.RowFailed, curtain.RowSkipped, curtain.RowWaiting} {
		for _, r := range rows {
			if r.State == s {
				return s
			}
		}
	}
	return curtain.RowDone
}
