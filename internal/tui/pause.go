package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/core"
)

// The pause screen asks every working agent of this machine to finish its
// step and stop, and shows each agent of the pause as the surveys find it,
// until none holds a shutdown back (core.Pause). It is a screen of the
// surface's own window, not a curtain: the person goes on with other work
// while the agents finish, and comes back to shut down. The surface carries
// the pause on with each survey, on this screen or not (core.Tend).

// pauseKey opens the screen from the surface and the sessions screen, and on
// the screen asks again: an agent that started working since is asked too.
const pauseKey = "alt+p"

// endPauseKey ends the pause with no message to any agent.
const endPauseKey = "alt+x"

// pauseWait bounds one pause or one tend: one prompt to each agent, which
// watches an agent at rest for a moment (core.Prompt).
const pauseWait = 30 * time.Second

// pauseActions are the screen's own buttons.
var pauseActions = []barAction{
	{label: "ask again", key: pauseKey, run: Model.askPause},
	{label: "end pause", key: endPauseKey, run: Model.endPause},
	{label: "shutdown", key: shutdownBarKey, run: Model.openShutdown},
}

// pauseScreen is the screen's rows, as the last pause, tend or survey left
// them, whether a pause is out, and whether one waits for the first survey.
// gen counts the pauses ended: a pause or a tend out when its end came
// answers for one that ended, and stop and stopTend cancel them.
type pauseScreen struct {
	rows     []core.PauseRow
	asking   bool
	wanted   bool
	gen      int
	stop     context.CancelFunc
	stopTend context.CancelFunc
}

// pausedMsg is a pause's answer, tendedMsg a tend's, each of the pause gen.
type pausedMsg struct {
	rows []core.PauseRow
	gen  int
}

type tendedMsg struct {
	rows, continued []core.PauseRow
	gen             int
}

// openPause is alt+p: the screen, and the pause it starts.
func (m Model) openPause() (tea.Model, tea.Cmd) {
	m.toList()
	m.dialog = dialogPause
	m.body.SetYOffset(0)
	return m.askPause()
}

// askPause asks each working agent of the last survey that is not asked yet.
// Before the first survey it waits for it: the survey runs it then.
func (m Model) askPause() (tea.Model, tea.Cmd) {
	if m.pause.asking {
		return m, nil
	}
	if !m.surveyed {
		m.pause.wanted = true
		return m, nil
	}
	m.pause.asking, m.pause.wanted = true, false
	ctx, cancel := context.WithTimeout(m.life, pauseWait)
	m.pause.stop = cancel
	c, r, gen := m.core, m.local, m.pause.gen
	return m, func() tea.Msg {
		defer cancel()
		return pausedMsg{rows: c.Pause(ctx, r), gen: gen}
	}
}

// endPause forgets the pause and tells no agent: one waiting for the first
// survey is not asked, and a pause or tend out is cancelled, so it records
// nothing more and types no prompt it has not started. Its answer is dropped,
// and alt+p starts a new pause at once.
func (m Model) endPause() (tea.Model, tea.Cmd) {
	for _, stop := range []context.CancelFunc{m.pause.stop, m.pause.stopTend} {
		if stop != nil {
			stop()
		}
	}
	m.pause.gen++
	m.pause.asking, m.pause.wanted, m.pause.stop = false, false, nil
	n := m.core.CancelPause()
	m.paused, m.pause.rows = false, nil
	m.said = fmt.Sprintf("pause ended: %s forgotten, none told", core.Count(n, "agent"))
	return m, nil
}

// pauseKeyPress is every press on the screen.
func (m Model) pauseKeyPress(msg keyPress) (tea.Model, tea.Cmd) {
	for _, a := range pauseActions {
		if msg.String() == a.key {
			return a.run(m)
		}
	}
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case msg.String() == "esc":
		m.dialog = dialogNone
	default:
		m.scrollBody(msg)
	}
	return m, nil
}

// pausedAnswer takes a pause's answer, and drops one of a pause that ended.
func (m Model) pausedAnswer(msg pausedMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.pause.gen {
		return m, nil
	}
	m.pause.asking, m.pause.stop = false, nil
	m.pause.rows = msg.rows
	m.paused = m.paused || len(msg.rows) > 0
	return m, nil
}

// tend carries the pause on after a survey, while the state holds one: an
// agent that waited for an answer is asked once it works, and one a restart
// brought back is asked to continue.
func (m *Model) tend(r core.Report) tea.Cmd {
	if !m.paused || m.tending {
		return nil
	}
	m.tending = true
	ctx, cancel := context.WithTimeout(m.life, pauseWait)
	m.pause.stopTend = cancel
	c, gen := m.core, m.pause.gen
	return func() tea.Msg {
		defer cancel()
		rows, continued := c.Tend(ctx, r)
		return tendedMsg{rows: rows, continued: continued, gen: gen}
	}
}

// tended takes a tend's answer, and says which agents it asked to continue,
// and to which the message did not get through. One of a pause that ended
// shows nothing.
func (m Model) tended(msg tendedMsg) (tea.Model, tea.Cmd) {
	m.tending, m.pause.stopTend = false, nil
	if msg.gen != m.pause.gen {
		return m, nil
	}
	m.pause.rows = msg.rows
	var asked, failed []string
	for _, r := range msg.continued {
		if r.Err != "" {
			failed = append(failed, agentWhere(r)+": "+r.Err)
		} else {
			asked = append(asked, agentWhere(r))
		}
	}
	var said []string
	if len(asked) > 0 {
		said = append(said, fmt.Sprintf("asked %s to continue after the restart", core.Count(len(asked), "agent")))
	}
	if len(failed) > 0 {
		said = append(said, "could not ask "+strings.Join(failed, ", "))
	}
	if len(said) > 0 {
		m.said = strings.Join(said, "; ")
	}
	return m, nil
}

// pauseCounts is the subtitle: how many agents stand where.
func (m Model) pauseCounts() string {
	switch {
	case m.pause.asking:
		return "asking the working agents to stop"
	case m.pause.wanted:
		return "waiting for the first survey"
	}
	counts := map[core.PausePhase]int{}
	for _, r := range m.pause.rows {
		counts[r.Phase]++
	}
	var parts []string
	for _, p := range []core.PausePhase{core.PauseStopping, core.PauseBlocked, core.PauseNotAsked, core.PauseSkipped, core.PauseStopped, core.PauseFailed, core.PauseGone, core.PauseRestarted, core.PauseUnknown} {
		if counts[p] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[p], p))
		}
	}
	if len(parts) == 0 {
		return "no agent works or waits for an answer"
	}
	return strings.Join(parts, " · ")
}

// pauseScreenRows is the body: one line per agent, its state in the words
// and colour of the agent's status, and where it is.
func (m Model) pauseScreenRows() string {
	th, w := m.spun(), m.listWidth()
	if len(m.pause.rows) == 0 {
		return " " + th.Meta.Render(m.pauseCounts())
	}
	var b strings.Builder
	for _, r := range m.pause.rows {
		style := statusStyle(th, r.Status)
		line := " " + style.Render(statusGlyph(th, r.Status)+" "+r.Phase.String()) + "  " + th.ProjectName.Render(agentWhere(r)) + "  " + th.ProjectName.Render(r.Harness)
		b.WriteString(ansi.Truncate(line, w, "…") + "\n")
	}
	return b.String()
}

// pauseDetail is the pane: whether a shutdown is safe now, and what each
// state means.
func (m Model) pauseDetail() string {
	th := *m.theme
	w := m.paneCols() - paneChrome
	var b strings.Builder
	say := func(text string) { b.WriteString(hang("", text, w, th.Meta) + "\n") }
	if core.Ready(m.pause.rows) && !m.pause.asking && !m.pause.wanted {
		b.WriteString(paneHeading(th, "Ready", w))
		say("No agent works or waits for an answer: a shutdown ends no turn. Press " + shutdownBarKey + " to shut down.")
	} else {
		b.WriteString(paneHeading(th, "Waiting", w))
		say("Each working agent was asked to finish the step it is on and stop. Do other work meanwhile; this screen follows them.")
	}
	b.WriteString("\n")
	say("stopping: still on its step. blocked: answer it, and it is asked once it works again. not asked: it started working since, or works in another panel than the one asked, and " + pauseKey + " asks it. skipped: revier cannot ask it, so stop it yourself. unknown: its state cannot be read. stopped: safe to shut down.")
	say("After the shutdown and the restart, each agent the pause stopped is asked to continue.")
	for _, r := range m.pause.rows {
		if r.Err != "" {
			b.WriteString("\n")
			b.WriteString(hang("", agentWhere(r)+": "+r.Err, w, th.Attention) + "\n")
		}
	}
	return b.String()
}

// agentWhere is a row's address, else its project.
func agentWhere(r core.PauseRow) string {
	if r.Address != "" {
		return r.Address
	}
	return string(r.Project)
}
