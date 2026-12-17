package tui

import (
	"fmt"
	"log/slog"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/popupswitch"
	"github.com/hk9890/revier/pkg/revier"
)

// popupPick is what `revier popup` asked the popup to open on (core.PopupPick),
// held until the surface shows it. An agent waits for a survey that holds it:
// a launch has none yet, and a raise holds the one from before the hide. A
// project waits for the files that name it, which a raise reads again.
type popupPick struct {
	core.PopupPick
	at       time.Time // when it came, for a survey that started after it
	surveyed bool      // a survey that started after it has answered
	read     bool      // the files were read since it came
}

// pickMsg is a press of `revier popup` that picks, come over the popup's
// socket.
type pickMsg struct{ pick core.PopupPick }

// WithPick has the surface open on what pick names once it can show it: the
// agent a launch of the popup was asked for.
func (m Model) WithPick(pick core.PopupPick) Model {
	m.pick = popupPick{PopupPick: pick, at: m.now()}
	// The linked hosts are asked again at the next survey, as after a press:
	// an agent picked there may have started since their last answer.
	m.askAgain()
	return m
}

// focusedMsg is the project of the window the key that raises the hidden
// popup was pressed over, come over the popup's socket before the raise.
type focusedMsg struct{ project revier.ProjectName }

// goMsg is a target key the desktop took while the popup had the focus,
// come over the popup's socket (core.Core.GoInPopup).
type goMsg struct{ target revier.TargetName }

// socketMsg is the message a press on the popup's socket becomes.
func socketMsg(press popupswitch.Press) tea.Msg {
	switch {
	case press == (popupswitch.Press{}):
		return switchMsg{}
	case press.Focused != "":
		return focusedMsg{project: revier.ProjectName(press.Focused)}
	case press.Go != "":
		return goMsg{target: revier.TargetName(press.Go)}
	}
	return pickMsg{pick: core.PopupPick{Agent: press.Agent, Project: revier.ProjectName(press.Project)}}
}

// takePick shows what the pending pick names, once the surface is on the
// screen with the focus and holds it, and drops the pick then. An agent no
// survey since the pick holds, once every linked host has answered a round
// asked since, and a project the files read since do not name, end it with
// an error the footer says. A popup still hidden waits for its raise, which
// clears what Esc clears first; so does one without the focus, which the
// desktop may have hidden while it says nothing yet, and which the press
// focuses next.
func (m *Model) takePick() tea.Cmd {
	if m.pick.IsZero() || m.hidden || m.blurred {
		return nil
	}
	if m.pick.Project != "" {
		return m.takeProjectPick()
	}
	return m.takeAgentPick()
}

// takeProjectPick puts the project list's cursor on the project picked,
// listed whatever the filter says, as the project the surface starts on is.
func (m *Model) takeProjectPick() tea.Cmd {
	name := m.pick.Project
	if _, ok := core.ProjectNamed(m.projects, name); !ok {
		if !m.pick.read {
			// The press read the files, and this surface may hold an older
			// read of them: it reads them again, and tries once more.
			return m.reloadFiles()
		}
		return m.endPick(fmt.Errorf("no project named %q", plain.Line(string(name))))
	}
	m.clearForRaise()
	m.agents.shown, m.agents.keep = false, nil
	m.keepListed(name)
	m.openOn(name)
	return m.endPick(nil)
}

// openOn puts the project list's cursor on the project and places the list
// around it, as on the project the surface starts on. The caller lists it
// whatever the filter says.
func (m *Model) openOn(name revier.ProjectName) {
	// The start too: the first survey after a launch puts the cursor on it.
	m.start, m.onTop = name, false
	m.reload()
	m.placing = m.selectName(name)
}

// takeAgentPick opens the agent list on the agent picked: the first of its
// rows in the list's order, as an agent a user attached to two projects has
// one under each. The rows are listed whatever the filter says.
func (m *Model) takeAgentPick() tea.Cmd {
	var keys []listedKey
	for _, v := range m.views {
		for _, a := range v.Agents {
			if m.pick.Picks(v.Project.Name, a) {
				keys = append(keys, listedKey{project: v.Project.Name, agent: keyOf(a)})
			}
		}
	}
	if len(keys) == 0 {
		if m.pick.surveyed && m.hostsAnsweredSince(m.pick.at) {
			return m.endPick(fmt.Errorf("no agent holds %s", plain.Line(m.pick.Agent)))
		}
		return nil
	}
	m.clearForRaise()
	m.err = nil
	if !m.agents.shown {
		m.pane.restartBound()
		m.agents.shown = true
		m.pane.reopen()
	}
	m.agents.setFilter("")
	m.agents.top, m.agents.keep = false, keys
	m.reloadAgents()
	for _, item := range m.agents.list.VisibleItems() {
		if it, ok := item.(agentItem); ok && slices.Contains(keys, it.key()) {
			m.agents.selectKey(it.key())
			break
		}
	}
	m.agents.place = true
	focus := m.agents.query.Focus()
	return tea.Batch(focus, m.endPick(nil))
}

// hostsAnsweredSince reports every linked host asked a round at or after t
// that has answered, or failed: an answer from before a pick cannot hold an
// agent that started since.
func (m Model) hostsAnsweredSince(t time.Time) bool {
	for _, host := range m.linkedHosts() {
		at, asked := m.rounds[host]
		if !asked || at.Before(t) || slices.Contains(m.polling, host) {
			return false
		}
	}
	return true
}

// endPick drops the pending pick, with err in the footer when it named
// nothing the surface holds.
func (m *Model) endPick(err error) tea.Cmd {
	// Logs "popup pick shown" with agent and project, what the press
	// picked, once the surface shows it; at Error with err once it ends the
	// pick for holding nothing it names. A pick a press of the user's
	// dropped writes no line.
	if err != nil {
		slog.Error("popup pick shown", "agent", m.pick.Agent, "project", m.pick.Project, "err", err)
		m.err = failSaid(err)
	} else {
		slog.Info("popup pick shown", "agent", m.pick.Agent, "project", m.pick.Project)
	}
	m.pick = popupPick{}
	return nil
}
