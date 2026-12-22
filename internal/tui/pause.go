package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
)

// The pause confirm shows what a pause would do to each agent of its scope,
// and types the stop message on Enter alone (core.Pause). The scope is where
// alt+p was pressed: an agent row pauses that agent, a project row that
// project, and the sessions screen every agent; the screen offers no wider
// one. revier keeps no pause: the person restarts an agent by hand
// (decisions/0215).

// pauseKey opens the confirm from an agent row, a project row and the
// sessions screen.
const pauseKey = "alt+p"

// pauseWait bounds one pause: one prompt to each agent, which watches an
// agent at rest for a moment (core.Prompt).
const pauseWait = 30 * time.Second

// pauseScreen is the confirm while it is up: its scope, the plan the last
// survey makes of it, the cursor, whether the pause runs, and the screen it
// was opened from, which it returns to.
type pauseScreen struct {
	scope  core.PauseScope
	rows   []core.PauseRow
	row    int
	asking bool
	quits  bool // the user quit, or the popup could not hide, while it asks: the surface goes once it has ended
	back   screen
}

// pausedMsg is a pause's answer.
type pausedMsg struct{ rows []core.PauseRow }

// pauseCancelRow is the confirm's second row, Cancel.
const pauseCancelRow = 1

// pauseHere is alt+p on the surface: the agent of the agent row under the
// cursor, in the agent list or in the pane's Agents section, else the
// project under the cursor.
func (m Model) pauseHere() (tea.Model, tea.Cmd) {
	if m.agents.shown {
		it, ok := m.agents.selected()
		if !ok {
			return m, nil
		}
		return m.openPause(agentPause(it))
	}
	v, ok := m.selected()
	if !ok {
		return m, nil
	}
	if m.focus == focusAgents {
		rows := m.agentRows()
		if m.acursor >= len(rows) {
			return m, nil
		}
		return m.openPause(agentPause(rows[m.acursor].agentItem))
	}
	return m.openPause(core.PauseScope{Project: v.Project.Name})
}

// agentPause is the scope of one agent row.
func agentPause(it agentItem) core.PauseScope {
	return core.PauseScopeOf(it.project.Name, it.agent)
}

// openPause is the confirm for a scope, over the screen it is opened from. It
// types nothing.
func (m Model) openPause(s core.PauseScope) (tea.Model, tea.Cmd) {
	m.err = nil
	*m.pause = pauseScreen{scope: s, back: m.screen}
	m.pause.plan(m.surface())
	m.screen = m.pause
	m.body.SetYOffset(0)
	return m, nil
}

// plan draws the plan again from the last survey of this machine. Before
// the first one there is no plan to draw. A plan that asks no agent moves the
// cursor to Cancel, so a quick Enter offers no pause that does nothing.
func (p *pauseScreen) plan(sf surface) {
	if sf.settled.Surveyed && !p.asking {
		p.rows = sf.core.PausePlan(sf.local, p.scope)
		if !p.offered(sf) {
			p.row = pauseCancelRow
		}
	}
}

// offered reports whether the confirm offers its pause: before the first
// survey nothing is known, and after it only a plan that asks an agent offers
// one.
func (p *pauseScreen) offered(sf surface) bool {
	return !sf.settled.Surveyed || pauseAsks(p.rows) > 0
}

// quitPause is a quit while the pause runs. It waits for the pause: the surface's
// end would leave the message typed and unsent in an agent that has not shown it
// yet. A second one does not wait.
func (m Model) quitPause() (tea.Model, tea.Cmd) {
	if m.pause.quits {
		return m, tea.Quit
	}
	m.pause.quits = true
	return m, nil
}

// key is every press on the confirm. While the pause runs none is taken but a
// quit, which the root holds back (quitPause). The page keys scroll a body
// longer than the screen, as the plan under the choices is on a terminal with
// no pane.
func (p *pauseScreen) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	res := outcome{err: sf.err}
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case p.asking:
	case key.Matches(msg, sf.keys.Back):
		res.then = goes{to: p.back}
	case key.Matches(msg, sf.keys.Up) && p.offered(sf):
		p.row = max(p.row-1, 0)
	case key.Matches(msg, sf.keys.Down):
		p.row = min(p.row+1, pauseCancelRow)
	case key.Matches(msg, sf.keys.Enter):
		return p.enter(sf)
	default:
		res.scroll, _ = sf.keys.move(msg, func(int) int { return sf.page })
	}
	return res, nil
}

// enter takes the row under the cursor: Cancel goes back, and the pause types
// the stop message into each agent the plan asks. A plan that asks none types
// nothing and says so.
func (p *pauseScreen) enter(sf surface) (outcome, tea.Cmd) {
	res := outcome{err: sf.err}
	switch {
	case p.row == pauseCancelRow:
		res.then = goes{to: p.back}
		return res, nil
	case !sf.settled.Surveyed:
		return res, nil
	case pauseAsks(p.rows) == 0:
		res.then = goes{to: p.back, said: "no agent to ask"}
		return res, nil
	}
	p.asking = true
	ctx, cancel := context.WithTimeout(sf.life, pauseWait)
	c, r, s := sf.core, sf.local, p.scope
	return res, func() tea.Msg {
		defer cancel()
		return pausedMsg{rows: c.Pause(ctx, r, s)}
	}
}

// pausedAnswer takes a pause's answer: it says how many agents it asked, and
// to which the message did not get through, and goes back to the screen the
// confirm was opened from.
func (m Model) pausedAnswer(msg pausedMsg) (tea.Model, tea.Cmd) {
	m.pause.asking = false
	if m.pause.quits {
		return m, tea.Quit
	}
	if m.under() == m.pause {
		m.setUnder(m.pause.back)
	}
	asked := 0
	var failed []string
	for _, r := range msg.rows {
		switch {
		case r.Verb != core.PauseAsk:
		case r.Err != "":
			failed = append(failed, agentWhere(r)+": "+r.Err)
		default:
			asked++
		}
	}
	said := []string{fmt.Sprintf("asked %s to stop", core.Count(asked, "agent"))}
	if asked == 0 && len(failed) == 0 {
		said = []string{"no agent to ask"}
	}
	if len(failed) > 0 {
		said = append(said, "could not ask "+strings.Join(failed, ", "))
	}
	m.said = strings.Join(said, "; ")
	return m, nil
}

// pauseAsks counts the agents a plan types the stop message into.
func pauseAsks(rows []core.PauseRow) int {
	n := 0
	for _, r := range rows {
		if r.Verb == core.PauseAsk {
			n++
		}
	}
	return n
}

// pauseWhat is what the scope pauses, as the question and the first row say
// it: this agent, the project, or every agent.
func pauseWhat(s core.PauseScope) string {
	switch {
	case s.OneAgent():
		return "this agent"
	case s.Project != "":
		return string(s.Project)
	}
	return "every agent"
}

// shape is a text with the plan in the pane.
func (p *pauseScreen) shape() shape {
	return shape{pane: p.detail}
}

func (p *pauseScreen) header(sf surface) header {
	return header{title: "Pause", subtitle: " " + sf.theme.Meta.Render("Pause "+pauseWhat(p.scope)+"?")}
}

// body is the choices. With no pane, the plan under them can be longer than
// the body, and scrolls as the help does: a survey arriving under the reader
// must not move it.
func (p *pauseScreen) body(sf surface) bodyText {
	return bodyText{text: p.choices(sf), offset: sf.offset}
}

// mouse is the wheel, which scrolls the body.
func (p *pauseScreen) mouse(sf surface, at pointing) (outcome, tea.Cmd) {
	return outcome{err: sf.err, scroll: at.wheel}, nil
}

// summary is the line over the choices: how many agents the pause asks,
// and how many the person stops.
func (p *pauseScreen) summary(sf surface) string {
	switch {
	case p.asking:
		text := fmt.Sprintf("asking %s to stop", core.Count(pauseAsks(p.rows), "agent"))
		if p.quits {
			text += ", then quitting; ctrl+c quits now"
		}
		return text
	case !sf.settled.Surveyed:
		return "surveying"
	}
	skips := 0
	for _, r := range p.rows {
		if r.Verb == core.PauseSkip {
			skips++
		}
	}
	text := "nothing to ask"
	if n := pauseAsks(p.rows); n > 0 {
		text = fmt.Sprintf("asks %d", n)
	}
	if skips > 0 {
		text += fmt.Sprintf(" · %d you stop yourself", skips)
	}
	return text
}

// choices is the body: the summary, and the choices under it. A pause that
// asks no agent is drawn dim, and the cursor cannot reach it. With no pane
// beside the list, the plan and the message the pane would show go under
// them.
func (p *pauseScreen) choices(sf surface) string {
	th, w := sf.theme, sf.list
	out := sayIn(th.Meta, p.summary(sf), w)
	if p.asking {
		return out
	}
	off := -1
	if !p.offered(sf) {
		off = 0
	}
	out += "\n" + offChoiceRows(th, []string{"Pause " + pauseWhat(p.scope), "Cancel"}, p.row, off, w)
	if sf.pane <= 0 {
		out += "\n\n" + p.planRows(sf) + "\n" + sayIn(th.Meta, core.StopPrompt, w)
	}
	return out
}

// detail is the pane: the plan, a block per project, then the message
// the pause types.
func (p *pauseScreen) detail(sf surface) string {
	th, w := sf.theme, sf.pane
	var b strings.Builder
	b.WriteString(paneHeading(th, "Pause plan", w))
	tail := heading(th, "Message", w) + hang("", core.StopPrompt, w, th.Meta) + "\n"
	if len(p.rows) == 0 {
		b.WriteString(hang("", p.none(sf), w, th.Meta) + "\n")
		return b.String() + tail
	}
	room := sf.rows - lineCount(b.String()) - lineCount(tail)
	b.WriteString(fitPlan(th, p.blocks(th, w), room, w, false))
	return b.String() + tail
}

// planRows is the plan with no room to fold it in: every block whole.
func (p *pauseScreen) planRows(sf surface) string {
	if len(p.rows) == 0 {
		return sayIn(sf.theme.Meta, p.none(sf), sf.list)
	}
	return fitPlan(sf.theme, p.blocks(sf.theme, sf.list), 0, sf.list, false)
}

// none says why a plan holds no agent.
func (p *pauseScreen) none(sf surface) string {
	s := p.scope
	switch {
	case !sf.settled.Surveyed:
		return "surveying"
	case s.OneAgent():
		return "the last survey of this machine found no such agent: an agent of a linked machine is paused where it runs, or by hand"
	case s.Project != "":
		return "no agent of " + string(s.Project) + " runs on this machine"
	}
	return "no agent runs on this machine"
}

// blocks is the plan a block per project: ask, skip with its reason on
// the line under it, or leave, each with the agent's state.
func (p *pauseScreen) blocks(th theme.Theme, w int) []planBlock {
	blocks := newStepBlocks(th, w)
	for _, r := range p.rows {
		name := agentName(r)
		state := statusStyle(th, r.Status).Render(statusLabel(th, r.Status))
		var op, rows string
		switch r.Verb {
		case core.PauseAsk:
			op = startOp(th, "running")
			rows = planRow(op, th.ProjectName.Render(name), state, r.Harness, th.Path, w)
		case core.PauseSkip:
			op = skipOp(th, "skip")
			rows = planRow(op, th.ProjectName.Render(name), state, r.Harness, th.Path, w) + "\n" +
				hang(strings.Repeat(" ", planRestIndent), r.Reason, w, th.NameDim)
		default:
			op = keepOp(th, "paused")
			rows = planRow(op, th.ProjectName.Render(name), state, r.Harness, th.Path, w)
		}
		blocks.add(r.Project, name, op, rows, r.Verb != core.PauseSkip)
	}
	return blocks.done()
}

// agentName is a row's agent within its project: its target and panel, or
// its harness where no target holds it.
func agentName(r core.PauseRow) string {
	if r.Address == "" {
		return r.Harness
	}
	return strings.TrimPrefix(r.Address, string(r.Project)+":")
}

// agentWhere is a row's address, else its project.
func agentWhere(r core.PauseRow) string {
	if r.Address != "" {
		return r.Address
	}
	return string(r.Project)
}

// help is the confirm's footer. While the pause runs only a quit is
// taken. The page keys are offered only while the body is longer than the
// screen.
func (p *pauseScreen) help(sf surface) []key.Binding {
	if p.asking {
		return []key.Binding{sf.keys.Quit}
	}
	enter := "pause"
	if p.row == pauseCancelRow {
		enter = "back"
	}
	// A plan that asks no agent locks the cursor on Cancel: there is
	// nothing to choose.
	var keys []key.Binding
	if p.offered(sf) {
		keys = append(keys, helpKey("↑↓", "choose"))
	}
	keys = append(keys, helpKey("enter", enter))
	if sf.scrolls {
		keys = append(keys, helpKey("pgup/pgdown", "scroll"))
	}
	return append(keys, helpKey("esc", "back"), sf.keys.Quit)
}

// agentPauseAsksNothing reports whether the agent row's pause would ask the
// agent nothing, which dims the pause button of the agent pane. The confirm
// the button opens says why. Before the first survey nothing is known, and
// the button stays lit.
func (m Model) agentPauseAsksNothing(it agentItem) bool {
	switch {
	case it.project.Remote != nil:
		return true
	case !m.surveyed:
		return false
	}
	rows := m.core.PausePlan(m.local, agentPause(it))
	return len(rows) == 0 || rows[0].Verb != core.PauseAsk
}
