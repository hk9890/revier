package tui

import (
	"fmt"
	"log/slog"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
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
	return m
}

// socketMsg is the message a press on the popup's socket becomes.
func socketMsg(press popupswitch.Press) tea.Msg {
	if press == (popupswitch.Press{}) {
		return switchMsg{}
	}
	return pickMsg{pick: core.PopupPick{Agent: press.Agent, Project: revier.ProjectName(press.Project)}}
}

// takePick shows what the pending pick names, once the surface is on the
// screen and holds it, and drops the pick then. An agent no survey since the
// pick holds, once every linked host has answered, and a project the files
// read since do not name, end it with an error the footer says. A popup
// still hidden waits for its raise, which clears what Esc clears first.
func (m *Model) takePick() tea.Cmd {
	if m.pick.IsZero() || m.hidden {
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
		return m.endPick(fmt.Errorf("no project named %q", name))
	}
	m.clearForRaise()
	m.agents.shown, m.agents.keep = false, nil
	m.keepListed(name)
	m.onTop = false
	m.reload()
	m.placing = m.selectName(name)
	return m.endPick(nil)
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
		waiting := slices.ContainsFunc(m.views, func(v revier.ProjectView) bool { return !m.answered(v) })
		if m.pick.surveyed && !waiting {
			return m.endPick(fmt.Errorf("no agent holds %s", m.pick.Agent))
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
