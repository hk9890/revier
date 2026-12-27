package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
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
	scope   core.PauseScope
	label   string           // the agent of a scope of one agent, as agentLabel names it
	session revier.SessionID // the conversation that agent held as the confirm opened
	rows    []core.PauseRow
	row     int
	list    choiceList
	asking  bool
	choiceView
	back screen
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
	m.planPause()
	m.screen = m.pause
	m.body.SetYOffset(0)
	return m, nil
}

// planPause draws the plan again from the last survey, and names the agent of a
// scope of one as that survey sees it: another one can run in the panel by now.
// What the agent said last is read only until the confirm opens, so it names no
// other conversation. With no such agent in the survey the name stands, and
// while the pause runs so do the plan and the name.
func (m Model) planPause() {
	p := m.pause
	if p.asking {
		return
	}
	p.plan(m.surface())
	for _, v := range m.views {
		for _, a := range v.Agents {
			if core.PauseScopeOf(v.Project.Name, a) != p.scope {
				continue
			}
			said := m.pane.detail(keyOf(a))
			if p.label == "" {
				p.session = a.State.Session
			} else if a.State.Session != p.session {
				said = revier.AgentDetail{}
			}
			p.label = agentLabel(newAgentItem(a, v.Project, said, m.now()))
		}
	}
}

// plan draws the plan again from the last survey of this machine. Before
// the first one there is no plan to draw. A plan that asks no agent moves the
// cursor to Cancel, so a quick Enter offers no pause that does nothing.
func (p *pauseScreen) plan(sf surface) {
	if sf.settled.Surveyed {
		p.rows = sf.core.PausePlan(sf.report, p.scope)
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

// key is every press on the confirm. While the pause runs none is taken but a
// quit, which the root holds back (quitOnceDone), and the ones that scroll. The
// page keys scroll a body longer than the screen, as the plan under the choices
// is on a terminal with no pane.
func (p *pauseScreen) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	var res outcome
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case !p.asking && key.Matches(msg, sf.keys.Back):
		res.then = goes{to: p.back}
	case !p.asking && key.Matches(msg, sf.keys.Up) && p.offered(sf):
		p.row, p.choiceView = max(p.row-1, 0), choiceView{}
	case !p.asking && key.Matches(msg, sf.keys.Down) && p.offered(sf):
		p.row, p.choiceView = min(p.row+1, pauseCancelRow), choiceView{}
	case !p.asking && key.Matches(msg, sf.keys.Enter):
		if text := p.choices(sf); !choiceShown(text, sf.offset, p.list.first+p.row, sf.room) {
			p.choiceView = choiceView{}
			return res, nil
		}
		return p.enter(sf)
	default:
		p.reading = true
		res.scroll, _ = sf.keys.move(msg, func(int) int { return sf.page })
	}
	return res, nil
}

// enter takes the row under the cursor: Cancel goes back, and the pause types
// the stop message into each agent the plan asks. A plan that asks none types
// nothing and says so.
func (p *pauseScreen) enter(sf surface) (outcome, tea.Cmd) {
	var res outcome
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
	// The line that says the pause asks is the body's first.
	p.asking, res.spins, res.scroll = true, true, -allRows
	ctx, cancel := context.WithTimeout(sf.life, pauseWait)
	c, r, s := sf.core, sf.report, p.scope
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
	if cmd := m.ended(); cmd != nil {
		return m, cmd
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
			failed = append(failed, r.Address+": "+r.Err)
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

// verb is what the confirm's first row does, with what it pauses: the project,
// or every agent. One agent is too long for the row, and the question names it.
func (p *pauseScreen) verb() string {
	switch {
	case p.scope.OneAgent():
		return "Pause"
	case p.scope.Project != "":
		return "Pause " + string(p.scope.Project)
	}
	return "Pause every agent"
}

// question is what the confirm asks, in width cells, with the names cut as the
// close confirm cuts them.
func (p *pauseScreen) question(width int) string {
	room := width - lipgloss.Width("Pause ?")
	switch {
	case p.scope.OneAgent():
		return "Pause " + rowOfProject(p.label, p.scope.Project, room) + "?"
	case p.scope.Project != "":
		return "Pause " + elide(string(p.scope.Project), max(room, minTitleName)) + "?"
	}
	return "Pause every agent?"
}

// shape is a text with the plan in the pane.
func (p *pauseScreen) shape() shape {
	return shape{pane: p.detail, at: p.list.at}
}

func (p *pauseScreen) header(sf surface) header {
	return header{title: "Pause", subtitle: " " + sf.theme.Meta.Render(p.question(sf.list-2))}
}

// body is the choices. With no pane, the plan under them can be longer than
// the body, and scrolls as the help does: a survey arriving under the reader
// must not move it. Until the reader scrolls, the cursor's row is in view.
func (p *pauseScreen) body(sf surface) bodyText {
	text, offset := p.choices(sf), sf.offset
	if !p.asking {
		offset = p.offset(sf, text, p.list.first+p.row)
	}
	return bodyText{text: text, offset: offset, more: true}
}

// mouse is the wheel, which scrolls the body, and a click on a choice, which
// puts the cursor on it. The second one of a double click is Enter, unless a
// survey took the cursor off the choice since the first.
func (p *pauseScreen) mouse(sf surface, at pointing) (outcome, tea.Cmd) {
	if at.over.kind != hoverChoice {
		p.reading = true
		return outcome{err: sf.err, scroll: at.wheel}, nil
	}
	p.choiceView = heldChoice
	enter := at.twice && p.row == at.over.index
	p.row = at.over.index
	if enter {
		return p.enter(sf)
	}
	return outcome{err: sf.err}, nil
}

// summary is the line over the choices: how many agents the pause asks,
// and how many the person stops.
func (p *pauseScreen) summary(sf surface) string {
	switch {
	case p.asking:
		return fmt.Sprintf("asking %s to stop", core.Count(pauseAsks(p.rows), "agent"))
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
// them, and the plan stays while the pause runs.
func (p *pauseScreen) choices(sf surface) string {
	th, w := sf.theme, sf.list
	out := sayIn(th.Meta, p.summary(sf), w)
	if p.asking {
		p.list = choiceList{}
		if sf.pane <= 0 {
			out += "\n\n" + p.planRows(sf)
		}
		return out
	}
	off := -1
	if !p.offered(sf) {
		off = 0
	}
	out = p.list.draw(sf, out+"\n", []string{p.verb(), "Cancel"}, p.row, off)
	if sf.pane <= 0 {
		out += "\n\n" + p.planRows(sf) + "\n" + screenHeading(th, "Message", w) + sayIn(th.Meta, core.StopPrompt, w)
	}
	return out
}

// detail is the pane: the plan, a block per project, then the message
// the pause types.
func (p *pauseScreen) detail(sf surface) string {
	th, w := sf.spun, sf.pane
	var b strings.Builder
	b.WriteString(paneHeading(th, "Pause plan", w))
	tail := heading(th, "Message", w) + hang("", core.StopPrompt, w, th.Meta) + "\n"
	if len(p.rows) == 0 {
		b.WriteString(hang("", p.none(sf), w, th.Meta) + "\n")
		return b.String() + tail
	}
	b.WriteString(fitPlan(th, p.blocks(th, w), planRoom(sf, b.String(), tail), w, false))
	return b.String() + tail
}

// planRows is the plan with no room to fold it in: every block whole, a column
// in as the lines around it.
func (p *pauseScreen) planRows(sf surface) string {
	if len(p.rows) == 0 {
		return sayIn(sf.theme.Meta, p.none(sf), sf.list)
	}
	w := sf.list - 1
	rows := strings.Split(strings.TrimSuffix(fitPlan(sf.spun, p.blocks(sf.spun, w), 0, w, false), "\n"), "\n")
	for i, row := range rows {
		if row != "" {
			rows[i] = " " + row
		}
	}
	return strings.Join(rows, "\n")
}

// works reports a plan with an agent in a turn.
func (p *pauseScreen) works() bool {
	return slices.ContainsFunc(p.rows, func(r core.PauseRow) bool { return r.Status == revier.StatusWorking })
}

// none says why a plan holds no agent.
func (p *pauseScreen) none(sf surface) string {
	s := p.scope
	silent := runtimeSilent(sf.core, sf.report)
	switch {
	case !sf.settled.Surveyed:
		return "surveying"
	case silent != "":
		return silent + ", so which agents run is unknown"
	case s.OneAgent():
		return "the last survey of " + sf.here + " found no such agent"
	case s.Project != "":
		return "no agent of " + string(s.Project) + " runs on " + sf.here
	}
	return "no agent runs on " + sf.here
}

// blocks is the plan a block per project: ask, skip with its reason on
// the line under it, or keep, each with the agent's state.
func (p *pauseScreen) blocks(th theme.Theme, w int) []planBlock {
	names, projects := make([]string, len(p.rows)), make([]string, len(p.rows))
	for i, r := range p.rows {
		names[i], projects[i] = agentName(r), string(r.Project)
	}
	column := planColumn(names, w)
	blocks := newStepBlocks(th, projects, names, w)
	for i, r := range p.rows {
		name := names[i]
		state := statusStyle(th, r.Status).Render(statusLabel(th, r.Status))
		var op, rows string
		var must []string
		switch r.Verb {
		case core.PauseAsk:
			op = startOp(th, "ask")
			rows = planRow(th, op, name, state, r.Harness, th.Path, column, w)
		case core.PauseSkip:
			op, must = skipOp(th, "skip"), []string{mustSkip}
			rows = planRow(th, op, name, state, r.Harness, th.Path, column, w) + "\n" +
				hang(strings.Repeat(" ", planRestIndent), r.Reason, w, th.NameDim)
		default:
			op = keepOp(th, "keep")
			rows = planRow(th, op, name, state, r.Harness, th.Path, column, w)
		}
		blocks.add(r.Project, name, op, rows, r.Verb != core.PauseSkip, must...)
	}
	return blocks.done()
}

// agentName is a row's agent within its project: its target and panel.
func agentName(r core.PauseRow) string {
	return strings.TrimPrefix(r.Address, string(r.Project)+":")
}

// help is the confirm's footer. While the pause runs only a quit and the page
// keys are taken. The page keys are offered only while the body is longer than
// the screen.
func (p *pauseScreen) help(sf surface) []key.Binding {
	if p.asking {
		if sf.scrolls {
			return []key.Binding{helpKey("pgup/pgdown", "scroll"), sf.keys.Quit}
		}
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
	if !m.surveyed {
		return false
	}
	rows := m.core.PausePlan(m.report, agentPause(it))
	return len(rows) == 0 || rows[0].Verb != core.PauseAsk
}
