package tui

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/build"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The chrome above and below the list: the action bar, a line under it, the
// query line, the rule, and the footer. The margin around all of
// it costs two more rows and four more columns.
//
// There is no border. It drew a box around a surface that already fills the
// terminal, which has its own edges, and charged two rows and four columns
// for saying again where they are. The two rules inside do the separating a
// box was doing.
const (
	chromeHeight = 5
	queryRow     = 2 // the terminal row of the query line, below the margin
	marginRows   = 1
	marginCols   = 2
)

// margins are what surrounds the surface: nothing on a small terminal, where
// two rows and four columns of empty space cost a project row, and one row
// and two columns otherwise. The rows go first, because rows are what a
// list is short of: a wide and short terminal keeps the columns.
func (m Model) margins() (rows, cols int) { return marginsOf(m.width, m.height) }

func marginsOf(width, height int) (rows, cols int) {
	if width < 100 {
		return 0, 0
	}
	if height < 24 {
		return 0, marginCols
	}
	return marginRows, marginCols
}

// inner is the size available inside the margin. The surface takes the whole
// terminal: the rows are a grid, and the pane takes the
// width the list does not. The width is the terminal's, however narrow:
// text wrapped for a wider one was cut at the terminal's edge, words lost.
func (m Model) inner() (w, h int) {
	mr, mc := m.margins()
	w = m.width - 2*mc
	h = m.height - 2*mr - chromeHeight
	if w < 1 {
		w = 1
	}
	if h < 2 {
		h = 2
	}
	return w, h
}

// layout gives the lists whatever the header and footer leave. It runs on
// every size change and once at construction, so a model that never receives
// a WindowSizeMsg still renders.
func (m *Model) layout() {
	w, h := m.inner()
	// The query stands in the list's column beside a pane, and scrolls
	// within it rather than running past the pane's border to be cut.
	query := w
	if m.paneWidth() > 0 {
		query = m.listWidth()
	}
	refit(&m.sessions.name, query-lipgloss.Width(promptMark)-2)
	// The two lists' queries end where the filter button starts, in the
	// line withFilterButton draws them in: typed into, the field must leave
	// the button its place, or the button moves a column with the focus.
	button := lipgloss.Width(m.filterButton(m.filterButtonRoom())) + 1
	refit(&m.input, max(m.headWidth()-lipgloss.Width(promptMark)-2-button, 1))
	refit(&m.agents.query, m.input.Width())
	refit(&m.fscreen.search, w-lipgloss.Width(promptMark)-2)
	refit(&m.fscreen.text, m.fscreen.search.Width())
	refit(&m.create.path, m.fscreen.search.Width())
	// The lists are sized by syncBody, which gives them room for every row
	// they hold; this viewport is the part of that the screen shows.
	m.body.SetWidth(m.listWidth())
	m.body.SetHeight(h)
	// One column less than the content: the footer is rendered with a
	// leading space. help truncates on its own width and marks the cut with an
	// ellipsis; sized to the terminal instead, it never cut, and View's own
	// clip took the end of a word with no mark.
	m.help.SetWidth(w - 1)
}

// View is the surface and the terminal modes it runs in: the alternate
// screen, the pointer reports of mouseMode, the colours of a light theme, and
// focus reports, which are how the surface learns that nobody is at it, and how
// the hidden popup learns it was raised.
func (m Model) View() tea.View {
	v := tea.NewView(m.draw())
	v.AltScreen = true
	v.MouseMode = m.mouseMode()
	v.ReportFocus = true
	v.BackgroundColor, v.ForegroundColor = m.theme.Ground, m.theme.Text
	return v
}

// draw is the surface as text. It is empty while a walk runs under curtains, and
// after a restore until the rows show what it opened: the curtains hide the
// popup, and its window shows the picture it hid with for a moment when it is
// raised, which would say that the walk still runs or that the projects are
// stopped.
func (m Model) draw() string {
	restore := m.sessions.walk.curtain
	if w := m.runningWalk(); w != nil && w.curtain.coming() || restore.awaits() && restore.coming() {
		return ""
	}
	if m.sel.active {
		return m.sel.view()
	}
	w, _ := m.inner()
	var b strings.Builder
	// A line under the top one: what can be done to the installation is not
	// what is being looked for, and the two should not read as one block.
	b.WriteString(m.topLine(w))
	b.WriteString("\n")
	b.WriteString(m.thinRule(w))
	b.WriteString("\n")

	// The query sits on the rule over the rows it filters, as each of the
	// pane's sections has its own over its rows. Beside the list the pane
	// starts level with the query, so the query and the rule stand in the
	// list's column and read as the list's, not the whole screen's. A
	// terminal too narrow for both shows the pane in the list's place, under
	// a query as wide as the screen.
	// Beside the pane the rule stops a column short of its border rather
	// than running into it. A row's own columns run to the border, so the
	// rule can be a column short of a total the rows have the room for; it
	// leaves that total off and keeps the rest. The line over the rule stops
	// where the rule does, so its text does not run into the border either.
	list, rule := m.listWidth(), m.headWidth()
	if m.paneWidth() == 0 {
		list = w
	}
	// A screen of sections under headings with rules of their own has no
	// rule under its subtitle: two rules a line apart read as a box with
	// nothing in it. The line stays, blank, as the air over the first one.
	under := m.rule(rule)
	if m.header().unruled {
		under = ""
	}
	head := cutLine(m.subtitle(), rule) + "\n" + under
	switch {
	case m.paneWidth() > 0:
		left := lipgloss.NewStyle().Width(list).Render(head) + "\n" + m.bodyView()
		b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, left, m.paneView(m.detail)))
	case m.paneCols() > 0:
		pane := m.detail
		pane.Style = lipgloss.NewStyle().PaddingLeft(paneChrome)
		b.WriteString(head + "\n" + m.paneView(pane))
	default:
		b.WriteString(head + "\n" + m.bodyView())
	}
	b.WriteString("\n")
	b.WriteString(clipTo(m.footer(), w))

	mr, mc := m.margins()
	return framed(*m.theme, b.String(), w, mr, mc)
}

// framed is text in the surface's colour, each line filled to width, with a
// margin of rows and cols around it. A line wider than width wraps. A style
// ends on the line it starts on, and text holds no tab.
//
// Style.Render with a margin and a width draws the same, but measures every
// line of the frame four times, and the frame is drawn on every message.
func framed(th theme.Theme, text string, width, rows, cols int) string {
	before, after, _ := strings.Cut(th.Frame.Render("x"), "x")
	side := strings.Repeat(" ", cols)
	blank := strings.Repeat(" ", width+2*cols)
	out := slices.Repeat([]string{blank}, rows)
	add := func(line string, filled int) {
		out = append(out, side+before+line+after+strings.Repeat(" ", max(width-filled, 0))+side)
	}
	for line := range strings.SplitSeq(text, "\n") {
		filled := lipgloss.Width(line)
		if filled <= width {
			add(line, filled)
			continue
		}
		for part := range strings.SplitSeq(lipgloss.Wrap(line, width, ""), "\n") {
			add(part, lipgloss.Width(part))
		}
	}
	return strings.Join(append(out, slices.Repeat([]string{blank}, rows)...), "\n")
}

// bodyView is the body as tall as the room it has: a list shown in whole
// rows leaves the lines under its last row blank, and text the reader
// scrolls says on its last line that more is below.
func (m Model) bodyView() string {
	_, h := m.inner()
	if m.bodyMore {
		return m.body.View() + "\n" + sayIn(m.theme.Meta, m.theme.Glyphs.More+" more", m.listWidth())
	}
	return m.body.View() + m.bodyUnder + strings.Repeat("\n", h-m.body.Height()-strings.Count(m.bodyUnder, "\n"))
}

// top is the surface's first line: the action bar on the surface, and the name
// of a dialog standing over it. A dialog takes the bar's place rather than a
// line of its own, because none of the bar's buttons acts while one is up.
func (m Model) top() string {
	if m.screen != nil {
		if len(m.header().buttons) > 0 {
			return m.bar()
		}
		return m.titled()
	}
	return m.bar()
}

// headWidth is the columns of the query line and the rule under it: the
// list's, a column short of the pane's border, or the whole width where no
// pane stands beside the list.
func (m Model) headWidth() int {
	if m.paneWidth() == 0 {
		w, _ := m.inner()
		return w
	}
	return m.listWidth() - 1
}

// topLine is the whole first line: what the surface or the dialog puts there,
// and the version at the right edge. The version is the only thing on the
// screen about the installation rather than about what is on it, so it stands
// where nothing else claims columns and takes the dim of a key hint. Where
// the left side leaves it no room it is left off; nothing else moves for it.
func (m Model) topLine(width int) string {
	return withVersion(*m.theme, m.top(), width)
}

func withVersion(th theme.Theme, left string, width int) string {
	left = cutLine(left, width)
	version := th.Help.Render(build.Version)
	gap := width - lipgloss.Width(left) - lipgloss.Width(version)
	if gap < 2 {
		return left
	}
	return left + strings.Repeat(" ", gap) + version
}

// thinRule closes the top line off. It starts where every other line starts,
// so it and the rule under the query are one pair rather than two edges.
// Beside a pane it meets the pane's border, which starts under it.
func (m Model) thinRule(width int) string {
	if width < 2 {
		return ""
	}
	n := width - 1
	left, right := m.statusAt(core.StatusRuleLeft, ""), m.statusAt(core.StatusRuleRight, "")
	if at := m.listWidth() - 1; m.paneWidth() > 0 && at >= 0 && at < n {
		return " " + m.ruleRun(at, left, statusResult{}) + m.theme.Border.Render("\u252c") + m.ruleRun(n-at-1, statusResult{}, right)
	}
	return " " + m.ruleRun(n, left, right)
}

// ruleRun is n columns of the thin rule, with a status standing in it at
// either end, two columns in from the edge. Beside the
// pane the left one stands over the list and the right one over the pane.
// A status with no room is left off and the rule runs through.
func (m Model) ruleRun(n int, left, right statusResult) string {
	const edge = 2
	th := *m.theme
	rule := func(k int) string { return th.Border.Render(strings.Repeat("\u2500", max(k, 0))) }
	room := n - 2*edge
	l := left.fit(th, room-2)
	if l != "" {
		l = " " + l + " "
	}
	r := right.fit(th, room-lipgloss.Width(l)-2)
	if r != "" {
		r = " " + r + " "
	}
	if l == "" && r == "" {
		return rule(n)
	}
	return rule(edge) + l + rule(n-2*edge-lipgloss.Width(l)-lipgloss.Width(r)) + r + rule(edge)
}

// subtitle is the line over the rule: the query, where typing filters, or
// what the dialog's rows are.
func (m Model) subtitle() string {
	if m.screen != nil {
		return m.header().subtitle
	}
	return " " + m.withFilterButton()
}

// rule separates the query from the rows it filters, and says how many of
// them survive it out of how many there are, the way the picker says it. To
// the right it carries the totals, standing in the column the rows count
// their agents in: a state's total sits over that state's counts, so the
// column reads as one sum and its parts rather than as two tallies that
// happen to use the same glyphs.
func (m Model) rule(width int) string {
	head := clipTo(pad0(m.ruleCount()), width)
	col, after := lipgloss.Width(head), false
	// line runs from where the last thing written ended to where the next one
	// starts, keeping a space of air on each side of what it meets. The head
	// brings its own air (pad0), and the right edge wants none. Between two
	// totals in slots side by side, and between the last slot and the edge, there
	// is no line: a dash there read as a range, or as a part of the count.
	line := func(to int) string {
		air := 0
		if after {
			air++
		}
		if to < width {
			air++
		}
		n := max(to-col, 0)
		if n <= air || after && n <= gridGap+1 {
			return strings.Repeat(" ", n)
		}
		out := m.theme.Border.Render(strings.Repeat("─", n-air))
		if after {
			out = " " + out
		}
		if to < width {
			out += " "
		}
		return out
	}

	at, pieces := m.ruleTotals()
	out := head
	for _, p := range pieces {
		// A state with no agent leaves its slot empty and the rule runs
		// through it: a gap there would read as something missing, rather
		// than as a state with nothing in it. A total with no room for its
		// own slot - the rule stops a column short of the pane's border and
		// a row's counts do not - is left off and the line runs on in its
		// place, because a total moved out of its slot stands over a state
		// it does not mean. The totals left of it keep theirs; where the
		// first one is already short of room the rule is the count alone,
		// which is what line(width) then draws.
		start, text := at+p.at, p.render(m.spun(), func(s lipgloss.Style) lipgloss.Style { return s })
		if start <= col || start+lipgloss.Width(text) > width {
			break
		}
		out += line(start) + text
		col, after = start+lipgloss.Width(text), true
	}
	return out + line(width)
}

// pathNote is a subtitle that names a path: the path is cut to leave the
// words around it whole in width, since a cut at the end took what the line
// says about the path. The file's name is what a subtitle names, so it is
// kept whole where the directories before it have no room beside it.
func pathNote(th theme.Theme, before, path, after string, width int) string {
	room := width - 1 - lipgloss.Width(before) - lipgloss.Width(after)
	if room < 4 {
		// Too narrow to keep the words and a path whole: the line is cut at
		// its end, which keeps the start of the path, and marked.
		return ellipsis(" "+th.Meta.Render(before+path+after), width)
	}
	cut := elide(path, room)
	if base := "/" + filepath.Base(path); cut != path && !strings.HasSuffix(cut, base) && lipgloss.Width(base) < room {
		cut = "…" + base
	}
	return " " + th.Meta.Render(before+cut+after)
}

// pad0 puts a space on each side of a rule's head, so its text does not touch
// the margin or the line. An empty head is the gutter alone, so the rule
// starts in the column every other line starts in.
func pad0(head string) string {
	if head == "" {
		return " "
	}
	return " " + head + " "
}

// ruleCount is how many rows are under the rule: how many there are, and
// while a query filters them, how many it left out of how many, the way the
// picker says it; or what the step of a dialog is listing. A fraction with
// no query was always all of them, and read as a ratio to work out.
func (m Model) ruleCount() string {
	th := *m.theme
	if m.screen != nil {
		if count := m.header().count; count != "" {
			return th.NameDim.Render(count)
		}
		return ""
	}
	switch {
	case !m.ready():
		return th.NameDim.Render("surveying")
	case m.agents.shown && runtimeSilent(m.core, m.report) != "":
		return th.NameDim.Render("unknown")
	case m.agents.shown:
		all := 0
		for _, v := range m.views {
			all += len(v.Agents)
		}
		return th.NameDim.Render(rowCount(m.agents.filter != "" || !m.tagFilter.Empty(), len(m.agents.list.VisibleItems()), all))
	}
	return th.NameDim.Render(rowCount(m.filter != "" || !m.tagFilter.Empty(), len(m.plist.VisibleItems()), len(m.views)))
}

// rowCount is the rule's count: all the rows, or where a query or the tag
// filter narrows them, the rows left out of all of them.
func rowCount(narrowed bool, shown, all int) string {
	if !narrowed {
		return fmt.Sprint(all)
	}
	return fmt.Sprintf("%d/%d", shown, all)
}

// ruleTotals is every agent on the rows under the rule, counted by state, and
// the column it stands in. It is drawn as a row's agent column is - the same
// slots, in the same order, giving way in the same steps - so a state's total
// sits over that state's counts. It counts what the rule counts: the rows the
// filter left, not the ones it hid. Before the first survey there is nothing
// to total. The working total spins as the rows' counts do: the rule is
// drawn on every frame, so the spinner's tick turns it with them.
func (m Model) ruleTotals() (int, []agentPiece) {
	if m.screen != nil || !m.ready() {
		return 0, nil
	}
	th := m.spun()
	// The agent list has no column of counts for the totals to stand over,
	// so they stand at the rule's right end, where its rows' ages are, side
	// by side: an empty slot there stands over nothing. The rule stops a
	// column short of the pane's border.
	if m.agents.shown {
		pieces, at := agentPieces(th, m.agents.totals(), maxAgentWidth), 0
		for i := range pieces {
			if i > 0 {
				at += gridGap
			}
			pieces[i].at = at
			at += lipgloss.Width(pieces[i].text)
		}
		return m.listWidth() - 1 - at, pieces
	}
	counts := map[revier.Status]int{}
	for _, item := range m.plist.VisibleItems() {
		row, ok := item.(projectItem)
		if !ok || row.unsurveyed {
			continue
		}
		for _, a := range row.view.Agents {
			counts[a.State.Status]++
		}
	}
	start, room := projectDelegate{theme: th}.agentGeometry(m.plist)
	return start, agentPieces(th, counts, room)
}

// ready reports whether the survey's numbers can be shown. bubbletea paints
// before the first survey answers, and on those frames the rows are the
// files' alone: the rule says the survey is pending rather than counting
// what is not yet known. With no project configured there is nothing to
// wait for.
func (m Model) ready() bool {
	return m.surveyed || len(m.projects) == 0
}

// empty is what the list shows in place of rows, in revier's words
// rather than the list component's "No items.": where to add a project when
// none is configured, that the filter is why the list is empty when it is, and
// that the runtime does not answer when that is why no agent shows. The rows before the first survey are the files' alone, so a query that
// matches none of them is why the list is empty then too.
//
// It wraps rather than clips: the directory is the part worth reading, and a
// scratch configuration root is longer than the list is wide.
func (m Model) empty() string {
	th := *m.theme
	say := func(s lipgloss.Style, text string) string { return sayIn(s, text, m.listWidth()) }
	if silent := runtimeSilent(m.core, m.report); m.agents.shown && silent != "" {
		return say(th.NameDim, silent+", so which agents run is unknown.")
	}
	under := "under the filter " + plain.Line(m.tagFilter.String())
	filtered := func(text string) string {
		return say(th.NameDim, text) + "\n" + say(th.NameDim, filterChanges)
	}
	switch {
	case m.agents.shown && m.agents.filter != "" && !m.tagFilter.Empty():
		return filtered(fmt.Sprintf("No agent %s matches %q.", under, m.agents.filter))
	case m.agents.shown && m.agents.filter != "":
		return say(th.NameDim, fmt.Sprintf("No agent matches %q.", m.agents.filter))
	case m.agents.shown && !m.tagFilter.Empty():
		return filtered(fmt.Sprintf("No agent runs %s.", under))
	case m.agents.shown:
		return say(th.NameDim, "No agent runs in an open project.")
	case len(m.projects) == 0:
		return m.noProjects()
	case m.filter == "" && !m.tagFilter.Empty():
		return filtered(fmt.Sprintf("No project holds the filter %s.", plain.Line(m.tagFilter.String())))
	case !m.tagFilter.Empty():
		return filtered(fmt.Sprintf("No project %s matches %q.", under, m.filter))
	default:
		return say(th.NameDim, fmt.Sprintf("No project matches %q.", m.filter))
	}
}

// filterChanges names the key that changes the tag filter, on a line of its
// own under the sentence that says the filter emptied the list: at the end
// of that sentence its last word was left alone on a line.
const filterChanges = filterKey + " changes it."

// sayIn is a sentence of a screen in the list's place, w wide: it starts in
// the gutter column every line starts in, leaves the last column blank before
// the pane's divider, and wraps, since a sentence cut at the edge reads as a
// different one. It wraps as wrap does, so a path in the
// sentence breaks after a slash and not at a hyphen in a directory's name.
func sayIn(st lipgloss.Style, text string, w int) string {
	lines := wrap(text, w-2)
	for i, line := range lines {
		lines[i] = st.PaddingLeft(1).Width(w).Render(line)
	}
	return strings.Join(lines, "\n")
}

// noProjects says where to add a project. It stands in place of the rows
// when there are none, and under the built-in's when that is the only one:
// the assistant is no project of the user's.
func (m Model) noProjects() string {
	th := *m.theme
	say := func(s lipgloss.Style, text string) string { return sayIn(s, text, m.listWidth()) }
	where := config.ContractHome(config.ProjectsDir(m.configRoot)) + "/<name>.toml"
	// The directory wraps after its slashes, as a path in the pane does: a
	// break at a hyphen in a directory's name read as two names.
	lines := []string{say(th.NameDim, "No projects configured. "+newBarKey+" adds one, or write")}
	for _, part := range wrapPath(where, m.listWidth()-2) {
		lines = append(lines, say(th.Path, part))
	}
	return strings.Join(lines, "\n")
}

// hint reports the list saying where to add a project: there is none, or the
// built-in alone. The hint is text with no row to move to, and a path in it
// runs past a short terminal's body, so the keys that move the list's cursor
// and the wheel scroll it.
func (m Model) hint() bool {
	return m.screen == nil && !m.agents.shown && (len(m.projects) == 0 || m.onlyAssistant())
}

// onlyAssistant reports the built-in the one project there is.
func (m Model) onlyAssistant() bool {
	return len(m.projects) == 1 && m.isAssistant(m.projects[0].Name)
}

// quitLine is the footer while a quit waits for a save or a pause to end.
func (m Model) quitLine() string {
	what := m.spun().Glyphs.Working + " saving"
	if m.pause.asking {
		what = "asking the agents to stop"
	}
	then := "quitting"
	if m.keys.returns != "" {
		then = "back"
	}
	return m.theme.Meta.Render(" " + ellipsis(what+", then "+then+"; ctrl+c "+m.keys.quits()+" now", m.help.Width()-1))
}

// footerPrompt is the footer's line while a walk runs, a quit waits or is held
// back, a question waits for its answer, or a close waits for its survey: the
// first two say how to stop, so no error hides them. A quit held back and a
// close that waits give way to an error that came since their press.
func (m Model) footerPrompt() (string, bool) {
	switch {
	case m.sessions.restoring != "":
		return m.sessions.progressLine(*m.theme, m.keys.quits(), m.help.Width()), true
	case m.shut.running:
		return m.theme.Meta.Render(" " + m.shut.walk.line("", m.keys.quits(), m.help.Width()-1)), true
	case m.quits:
		return m.quitLine(), true
	case m.quitWarningLine() != "":
		return m.theme.Attention.Render(" " + ellipsis(m.quitWarningLine(), m.help.Width()-1)), true
	case m.confirm != "":
		return m.deletePrompt(), true
	}
	if m.waitShown() {
		return m.closeWaits(false), true
	}
	if asks := m.header().asks; asks != "" {
		return asks, true
	}
	return "", false
}

// footerErr is the error the footer shows, and when it was set: a key's or
// an activation's, else on the two lists the last survey's, set when the outage
// began, as its host's line was logged then. A screen shows no
// failed survey: it says itself what it cannot know, and its keys say how to
// leave it. None while a prompt stands in the footer.
func (m Model) footerErr() (time.Time, error) {
	if _, ok := m.footerPrompt(); ok {
		return time.Time{}, nil
	}
	if m.err != nil {
		return m.errAt, m.err
	}
	if m.screen != nil {
		return time.Time{}, nil
	}
	return m.surveyErrAt, m.surveyErr
}

// bodyScrolls reports a text in the body longer than the body shows: only
// then do the scroll keys move it.
func (m Model) bodyScrolls() bool {
	return m.body.TotalLineCount() > m.body.Height()
}

// logsHint is what the footer puts behind an error the logs screen has more of. The
// key alone stands there where that leaves the error whole and hintWords do not.
const (
	logsHint  = " (" + logsKey + hintWords + ")"
	hintWords = " for details"
)

// footer is the key legend, or the last failure. An error replaces the legend
// rather than being added to it, until the next key press: the line has no
// room for both. A prompt is the exception: no error hides it. A click
// on the error opens the logs screen on its line, so the pointer lights it.
func (m Model) footer() string {
	if line, ok := m.footerPrompt(); ok {
		return line
	}
	if _, err := m.footerErr(); err != nil {
		style := m.theme.Attention
		if m.over.kind == hoverFooter {
			style = m.theme.OnHover(style)
		}
		// On the logs screen the key closes it, and the screen read the log
		// before this error was logged: the footer names no key.
		text, key := short(err, m.screen != m.logs)
		// A space on each side, in the error's style, so the band under
		// the pointer has the air a button on the top bar has. The one
		// after is drawn always, so the line does not change width on
		// hover.
		room := m.help.Width() - 1
		// A refusal too long for the line loses its end, where the reason can
		// stand: the logs screen shows it whole, where the log has it. The line
		// keeps the text alone where it has no room for both.
		logged := m.screen != m.logs && (m.err == nil || !m.errUnlogged)
		hinted := lipgloss.Width(logsHint) + minTitleName
		if logged && lipgloss.Width(text) > room && room >= hinted {
			key = logsKey
		}
		words := hintWords
		if key != "" {
			room -= lipgloss.Width(logsHint)
			if over := lipgloss.Width(text) - room; over > 0 && over <= len(hintWords) {
				words, room = "", room+len(hintWords)
			}
		}
		line := style.Render(" " + ellipsis(text, room))
		if key != "" {
			// The key is drawn as every key is; the words stay the error's.
			help := m.theme.Help
			if m.over.kind == hoverFooter {
				help = m.theme.OnHover(help)
			}
			line += style.Render(" (") + help.Render(key) + style.Render(words+")")
		}
		return line + style.Render(" ")
	}
	if m.sessions.saving {
		return m.sessions.progressLine(m.spun(), m.keys.quits(), m.help.Width())
	}
	if m.said != "" {
		// A name at its floor can leave the sentence wider than the line:
		// its end is cut with the mark, not at the terminal's edge.
		return m.theme.NameDim.Render(" " + ellipsis(m.said, m.help.Width()-1))
	}
	if m.copied > 0 {
		unit := "characters"
		if m.copied == 1 {
			unit = "character"
		}
		return m.theme.NameDim.Render(fmt.Sprintf(" Copied %d %s.", m.copied, unit))
	}
	if waits := m.closeWaits(true); waits != "" && m.screen == nil {
		return waits
	}
	if s := m.screen; s != nil {
		return " " + m.keyLine(s.help(m.surface()))
	}
	if m.agents.shown {
		return m.listKeys(m.agents.help(m.keys, !m.tagFilter.Empty(), m.agentsEsc()))
	}
	v, ok := m.selected()
	if !ok {
		// A filter that matches no project leaves no row for enter, the
		// target keys or the file keys to act on, and no section for tab to
		// step to.
		keys := m.keys.helpFor(m.focus, "", false, m.escLeaves())
		if !m.tagFilter.Empty() {
			keys = append(keys, m.keys.Filter)
		}
		return m.listKeys(append(keys, m.keys.Quit))
	}
	// An agents query that matches nothing leaves no agent for enter or del
	// to act on, and a project with no agents has no section for tab to step
	// to: its targets are reached by alt+t.
	row := m.focus != focusAgents || len(m.agentRows()) > 0
	step := m.focus == focusTargets || len(v.Agents) > 0
	// Nothing of a project opens, and its file stays, while its clone runs
	// (stillCloning), and no second clone starts beside it.
	cloning := m.cloning == v.Project.Name
	waits := m.cloning != "" && m.focus == focusList && m.enterClones(v) != ""
	enter := ""
	if row && !cloning && !waits {
		enter = m.enterDoes(v)
	}
	var keys []key.Binding
	if m.onClone() {
		keys = append(keys, helpKey(m.keys.Close.Help().Key, "cancel clone"))
	}
	keys = append(keys, m.keys.helpFor(m.focus, enter, step, m.escLeaves())...)
	// The pane names each target's key on its row, so the footer names
	// them only where no pane is on the screen: beside it they took the
	// room the keys after them need.
	if m.paneCols() == 0 && !cloning {
		keys = append(keys, m.keys.targetHelp(m.targetKeysOf(v))...)
	}
	// alt+t is offered only where it does something: a project with no target
	// row has no Targets section to reach, and in the Targets section the key
	// stays where it is.
	if m.focus != focusTargets && len(m.targetRows()) > 0 {
		keys = append(keys, m.keys.Targets)
	}
	// Last, so a narrow footer cuts the file keys and not the row's own
	// target keys: those change from row to row, and these never do.
	// del, the pause and the shutdown on a project with nothing open here
	// only say so: they are offered where they act, on the project and on its
	// targets, and alt+del, which acts there, stays. On a target del acts on
	// that target alone, and the other two on its project. The project screen opens
	// no file that does not parse, a project in no file has none to edit
	// or delete, and an agent is in no file. Before the first survey what is open is not known. The
	// top bar has no pause or shutdown button, so the footer shows their keys
	// before the file keys, which a narrow footer cuts first.
	if row && !m.onClone() && (m.focus == focusAgents || !m.surveyed || m.openHere(v)) {
		if m.focus != focusTargets || !m.surveyed || m.closesTarget(v.Project.Name) {
			keys = append(keys, m.keys.Close)
		}
		keys = append(keys, m.pauseShutdownHelp(row)...)
	}
	if p, _ := m.project(v.Project.Name); p.File != "" {
		if !p.Unparsed {
			keys = append(keys, m.keys.Edit)
		}
		if !cloning && m.focus != focusAgents {
			keys = append(keys, m.keys.Delete)
		}
	}
	// The button names its key where it has room. A query typed takes that room
	// and must not change the footer, so the one with none decides.
	if !m.filterKeyFits("") {
		keys = append(keys, m.keys.Filter)
	}
	return m.listKeys(append(keys, m.keys.Quit))
}

// enterDoes is what Enter does on the project's row or on a row of its pane,
// as the footer says it, "" where the directory is missing and there is nothing
// to clone it from: Enter only says so. On a file that does not load Enter
// stays, as it leads to the reason.
func (m Model) enterDoes(v revier.ProjectView) string {
	if m.focus != focusList {
		return "go"
	}
	clones := m.enterClones(v)
	if clones == "" && !v.PathExists && !v.Running && v.Invalid == "" {
		return ""
	}
	return cmp.Or(clones, "open")
}

// enterClones is what the footer and the pane say of an Enter that clones the
// project, "" for one that does not: the directory is here, or no clone can
// be made from what the file says. After a clone that failed, Enter is offered
// again only when git ran, since a refusal before it repeats until the file
// changes.
func (m Model) enterClones(v revier.ProjectView) string {
	last, failed := m.lastClone(v.Project)
	switch {
	case v.PathExists, v.Invalid != "", v.Project.GitURL == "", config.ValidateCloneURL(v.Project.GitURL) != nil, failed && !last.ran:
		return ""
	case failed:
		return "clone again"
	}
	return "clone and open"
}

// listKeys is the key line of the two lists, behind the note of a clone that
// runs. A screen over them has its keys alone, as the clone takes nothing of
// them.
func (m Model) listKeys(keys []key.Binding) string {
	note := ""
	switch {
	case m.cloning == "":
		return " " + m.keyLine(keys)
	case m.stopClone == nil:
		note = "cancelling the clone of " + string(m.cloning) + "…"
	default:
		note = "cloning " + string(m.cloning) + "…"
	}
	whole := m.help
	whole.SetWidth(0)
	sep := " " + barSeparator + " "
	beside := m
	beside.help.SetWidth(m.help.Width() - minCloneNote - lipgloss.Width(sep))
	keys = beside.shortReturn(keys)
	quit := whole.ShortHelpView(keys[len(keys)-1:])
	// The name gives way to the keys that stay: quit, and on the clone's row
	// the key that cancels it. Where that key does not fit beside the note, it
	// stands without one, and the note alone where the key does not fit at all.
	room := m.help.Width() - lipgloss.Width(sep+quit)
	if m.onClone() {
		stay := whole.ShortHelpView(keys[:1]) + " …" + sep + quit
		switch left := m.help.Width() - lipgloss.Width(sep+stay); {
		case left >= minCloneNote:
			room = left
		case lipgloss.Width(stay) <= m.help.Width():
			return " " + m.keyLine(keys)
		}
	}
	if room < minCloneNote {
		return " " + m.keyLine(keys)
	}
	note = ellipsis(note, room)
	m.help.SetWidth(m.help.Width() - lipgloss.Width(note+sep))
	line := m.keyLine(keys)
	if strings.HasPrefix(ansi.Strip(line), "…") {
		// The note's own ellipsis stands before quit already.
		line = quit
	}
	return m.theme.NameDim.Render(" "+note) + m.theme.Path.Render(sep) + line
}

// minCloneNote is the least columns of a clone's note, which still say that one
// runs.
const minCloneNote = 10

// keyLine is the footer's keys in the room the footer has. Where they do not
// fit, they give way from the end, and an ellipsis stands where the first one
// is missing. Quit, the last, stays, and on a screen so does esc, the way out
// of it. Where the two do not fit, esc stays alone.
func (m Model) keyLine(keys []key.Binding) string {
	keys = m.shortReturn(keys)
	whole := m.help
	whole.SetWidth(0)
	last, cut := len(keys)-1, m.theme.Help.Render(" …")
	line := whole.ShortHelpView(keys)
	if last < 1 || lipgloss.Width(line) <= m.help.Width() {
		return line
	}
	esc := -1
	if m.screen != nil {
		esc = slices.IndexFunc(keys, func(b key.Binding) bool { return b.Help().Key == m.keys.Back.Help().Key })
	}
	for i := last - 1; i >= 0; i-- {
		if i == esc {
			continue
		}
		after := keys[last:]
		if esc > i {
			after = []key.Binding{keys[esc], keys[last]}
		}
		line = m.theme.Help.Render("…")
		if i > 0 {
			line = whole.ShortHelpView(keys[:i]) + cut
		}
		line += m.theme.Path.Render(" "+barSeparator+" ") + whole.ShortHelpView(after)
		if lipgloss.Width(line) <= m.help.Width() {
			return line
		}
	}
	if esc >= 0 {
		return ellipsis(whole.ShortHelpView(keys[esc:esc+1])+cut, m.help.Width())
	}
	return line
}

// shortReturn cuts the machine's name in the last key of a visit (returning)
// where the whole name would take esc off a narrow footer, and leaves the name
// out where no part of it has room. On a screen, esc needs the room beside the
// first key alone, and on a list beside every key before it.
func (m Model) shortReturn(keys []key.Binding) []key.Binding {
	last := len(keys) - 1
	if m.keys.returns == "" || !strings.HasPrefix(keys[last].Help().Desc, "back to ") {
		return keys
	}
	esc := slices.IndexFunc(keys, func(b key.Binding) bool { return b.Help().Key == m.keys.Back.Help().Key })
	whole := m.help
	whole.SetWidth(0)
	beside := keys[:esc+1]
	if m.screen != nil && esc > 0 {
		beside = []key.Binding{keys[0], keys[esc]}
	}
	quit := keys[last].Help().Key
	for n := minLeadName; n >= minReturnName; n-- {
		short := append(slices.Clone(keys[:last]), helpKey(quit, "back to "+ellipsis(m.keys.returns, n)))
		least := whole.ShortHelpView(append(slices.Clone(beside), short[last]))
		if lipgloss.Width(least+" …") <= m.help.Width() || lipgloss.Width(whole.ShortHelpView(short)) <= m.help.Width() {
			return short
		}
	}
	return append(slices.Clone(keys[:last]), helpKey(quit, "back"))
}

// minReturnName is the least columns of a machine's name that still say which
// one it is.
const minReturnName = 4

// fill pads a rendered row to the width of the list, so the highlight on a
// selected or hovered row spans the row instead of ending at the last
// character. style is the row's own: whatever background its segments carry,
// the padding carries too.
func fill(row string, width int, style func(lipgloss.Style) lipgloss.Style) string {
	gap := width - lipgloss.Width(row)
	if gap <= 0 {
		return row
	}
	return row + style(lipgloss.NewStyle()).Render(strings.Repeat(" ", gap))
}

// pad widens a cell to a column. It measures rendered width, so a glyph that
// counts as two cells does not push the columns after it out of line.
func pad(s string, width int) string {
	if n := lipgloss.Width(s); n < width {
		return s + strings.Repeat(" ", width-n)
	}
	return s
}

// cutLine cuts a line to a width, and marks the cut where it takes text: a
// sentence cut with no mark reads as the whole sentence. A line wider than
// the width by its trailing blanks alone loses them unmarked.
func cutLine(s string, width int) string {
	if lipgloss.Width(strings.TrimRight(ansi.Strip(s), " ")) <= width {
		return clipTo(s, width)
	}
	return ellipsis(s, width)
}

// clipTo cuts text to a width, keeping the start: for a name, an activity
// line or a tree row the beginning is what identifies it. It is ANSI-aware,
// so it can be given text that already carries styling.
func clipTo(s string, width int) string {
	if width < 1 {
		return ""
	}
	return truncate(s, width, "")
}

// truncate cuts a line to a width, and ends a cut one in tail. ansi.Truncate
// alone gives a line that is too wide: it counts a keycap emoji (a digit,
// U+FE0F, U+20E3) as one cell, where the terminal draws two.
func truncate(s string, width int, tail string) string {
	cut := ansi.Truncate(s, width, tail)
	for n := width - 1; n >= 0 && lipgloss.Width(cut) > width; n-- {
		cut = ansi.Truncate(s, n, tail)
	}
	return cut
}

// truncateLeft cuts the first cells of a line, counted as truncate counts
// them.
func truncateLeft(s string, cells int) string {
	rest, room := ansi.TruncateLeft(s, cells, ""), lipgloss.Width(s)-cells
	for n := cells - 1; n >= 0 && lipgloss.Width(rest) < room; n-- {
		rest = ansi.TruncateLeft(s, n, "")
	}
	return rest
}

// wrap breaks text into lines no wider than width, at its spaces and at its
// line breaks. A word with a slash in it is a path, and breaks after a slash,
// as wrapPath breaks one: a path broken at a hyphen inside a directory's name
// reads as two names. Any other word wider than the line is cut where the
// line ends, as a time or a hash is. A line is only as wide as its text, and
// each is a run of the text, so a match found in the text is found in it.
func wrap(s string, width int) []string {
	if width < 1 {
		return nil
	}
	var out []string
	for _, line := range strings.Split(s, "\n") {
		out = append(out, wrapLine(line, width)...)
	}
	return out
}

// wrapLine is wrap on text with no line break.
func wrapLine(s string, width int) []string {
	var lines []string
	line := ""
	for s != "" {
		rest := strings.TrimLeft(s, " ")
		gap := s[:len(s)-len(rest)]
		end := strings.IndexByte(rest, ' ')
		if end < 0 {
			end = len(rest)
		}
		word := rest[:end]
		s = rest[end:]
		if word == "" {
			break
		}
		if lipgloss.Width(line+gap+word) <= width {
			line += gap + word
			continue
		}
		if line == "" {
			gap = ""
		}
		for _, part := range wordBreaks(word) {
			if line != "" && lipgloss.Width(line+gap+part) > width {
				lines, line, gap = append(lines, line), "", ""
			}
			for lipgloss.Width(part) > width {
				head, tail := cutAtWidth(part, width)
				lines, part = append(lines, head), tail
			}
			line, gap = line+gap+part, ""
		}
	}
	return append(lines, line)
}

// wordBreaks is a word in the pieces a line may end between: after each
// slash of a path, or the word whole.
func wordBreaks(word string) []string {
	if !strings.Contains(word, "/") {
		return []string{word}
	}
	parts := strings.SplitAfter(word, "/")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

// hang puts a value right of an already rendered head and wraps it within
// width, continuing under the value rather than under the head, so a label
// column stays a column.
func hang(head, value string, width int, style lipgloss.Style) string {
	return hangLines(head, wrap(value, width-lipgloss.Width(head)), style)
}

// hangLines puts lines already cut to their width right of a head, each under
// the one before it.
func hangLines(head string, parts []string, style lipgloss.Style) string {
	indent := lipgloss.Width(head)
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = style.Render(p)
	}
	return head + strings.Join(out, "\n"+strings.Repeat(" ", indent))
}

// pathLine is a pane's line for a path: the label, and the path wrapped
// after its slashes in the value's column.
func pathLine(th theme.Theme, label, path string, width int, style lipgloss.Style) string {
	return hangLines(th.Label.Render(pad(label, detailLabelWidth)), wrapPath(path, width-detailLabelWidth), style) + "\n"
}

// wrapPath breaks a path into lines no wider than width, after a slash: a
// path broken at a hyphen inside a directory's name reads as two names.
func wrapPath(path string, width int) []string { return wrapAfter(path, "/", width) }

// wrapAfter breaks text into lines no wider than width, after sep. A part
// between two of them that is wider than the line is cut where the line ends.
func wrapAfter(s, sep string, width int) []string {
	if width < 1 {
		return nil
	}
	var lines []string
	line := ""
	for _, seg := range strings.SplitAfter(s, sep) {
		for lipgloss.Width(seg) > width {
			if line != "" {
				lines, line = append(lines, line), ""
			}
			head, rest := cutAtWidth(seg, width)
			lines, seg = append(lines, head), rest
		}
		if lipgloss.Width(line+seg) > width {
			lines, line = append(lines, line), ""
		}
		line += seg
	}
	if line != "" || len(lines) == 0 {
		lines = append(lines, line)
	}
	return lines
}

// cutAtWidth splits text where it is width columns wide, between two
// characters: a wide character that would cross the line goes to the rest.
// The first character stays in the head whatever its width, so a loop that
// cuts the rest again ends.
func cutAtWidth(s string, width int) (head, rest string) {
	for cols, at := 0, 0; at < len(s); {
		c := firstCell(s[at:])
		if cols+c.width > width && at > 0 {
			return s[:at], s[at:]
		}
		cols += c.width
		at += len(c.s)
	}
	return s, ""
}

// ellipsis cuts text to a width, keeping the start and marking the cut: an
// activity line reads from its first word, and a cut with no mark reads as
// the whole sentence. It is ANSI-aware, as clipTo is, and the mark takes the
// style of the text it ends, so a name cut on a selected row keeps the row's
// background and the name's colour up to its last cell.
func ellipsis(s string, width int) string {
	if width < 1 {
		return ""
	}
	return truncate(s, width, "…")
}

// elide cuts a path in the middle: the start says where checkouts live, the
// end says which checkout this is, and a row has room to say both. It cuts
// between directories: the first one stays, and as many of the last ones as
// fit, because the end is the part that differs. A cut inside a name read as
// a different name. A last directory too long for that is cut inside it, a
// third of the width going to the start.
func elide(s string, width int) string {
	if width < 4 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	if first, last, ok := elideDirs(s, width); ok {
		return first + "…" + last
	}
	// Cells, not runes: a name of wide characters takes two a character.
	head, _ := cutAtWidth(s, width/3)
	return head + "…" + tailAtWidth(s, width-lipgloss.Width(head)-1)
}

// tailAtWidth is the end of text no wider than width, cut between two
// characters.
func tailAtWidth(s string, width int) string {
	cols, at := 0, len(s)
	for _, c := range slices.Backward(screenCells(s, nil)) {
		if cols+c.width > width {
			break
		}
		cols += c.width
		at -= len(c.s)
	}
	return s[at:]
}

// elideDirs is a path's first directory, with the slash after it, and the
// most of its last directories that fit beside it and the mark, with the
// slash before them.
func elideDirs(s string, width int) (first, last string, ok bool) {
	// A trailing slash would make the empty name after it the tail kept.
	parts := strings.Split(strings.TrimSuffix(s, "/"), "/")
	n := 1
	if parts[0] == "" && len(parts) > 2 {
		n = 2
	}
	first = strings.Join(parts[:n], "/") + "/"
	room := width - lipgloss.Width(first) - 1
	for i := len(parts) - 1; i >= n; i-- {
		next := "/" + parts[i] + last
		if lipgloss.Width(next) > room {
			break
		}
		last = next
	}
	return first, last, last != ""
}

// pauseShutdownHelp is the footer's pause and shutdown keys, named by what
// they act on: the agent of an agent row, else the project under the cursor.
// The project is named by the word alone, as the agent is: the cursor shows
// which, and a long name cut the keys after it off the footer.
func (m Model) pauseShutdownHelp(row bool) []key.Binding {
	if m.focus == focusAgents {
		if !row {
			return nil
		}
		return []key.Binding{helpKey(pauseKey, "pause agent"), helpKey(shutdownBarKey, "close agent")}
	}
	return []key.Binding{helpKey(pauseKey, "pause project"), helpKey(shutdownBarKey, "shut down project")}
}
