package tui

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// detailWait bounds one read of what a project's agents said, and one read of
// the mirror's screen. A detail read asks no host and runs no listing: it is
// the end of a file per agent, which answers in milliseconds, through the
// listing the survey keeps. A longer bound on a listing of its own is no fix:
// it still holds the survey back.
const detailWait = 2 * time.Second

// partialAnswers is how many answers in a row that left an agent unread the
// pane waits through before it chooses among equals anyway. Without a bound, a
// machine where no answer is complete never shows the mirror.
const partialAnswers = 3

// agentKey names one agent across surveys: the instance that holds it, by
// host and id as the core names one, and its panel, whose id is unique only
// within that instance. A ref's title is not part of it: a window host can
// retitle an instance every survey.
type agentKey struct {
	host, id string
	panel    revier.PanelID
}

func keyOf(a revier.AgentView) agentKey {
	return agentKey{host: a.Ref.Host, id: a.Ref.ID, panel: a.Panel}
}

// detailsMsg is the answer to askDetails: what each agent of one project said
// last, and which ask it answers.
type detailsMsg struct {
	project revier.ProjectName
	seq     int
	said    map[agentKey]revier.AgentDetail
	partial bool // an agent was left unread, so when each spoke is not known
}

// askDetails sends for what every agent of the project under the list's
// cursor said last, and when: when another project comes under it, and again
// on every survey. The pane's agent rows draw it as the agent list's do, and
// which agent the pane mirrors first depends on when each agent's cache goes
// cold and when each spoke. The read runs off the update loop, so the screen
// never waits on it.
//
// The agent list asks for every agent on the surface instead: its order
// depends on the same two (listedOrder).
func (m *Model) askDetails(msg tea.Msg) tea.Cmd {
	name, agents := m.detailsWanted()
	if len(agents) == 0 {
		name = ""
	}
	_, survey := msg.(surveyMsg)
	seq, send := m.pane.ask(name, survey)
	if !send {
		return nil
	}
	c := m.core
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), detailWait)
		defer cancel()
		said := map[agentKey]revier.AgentDetail{}
		details, complete := c.Details(ctx, agents)
		for i, d := range details {
			said[keyOf(agents[i])] = d
		}
		return detailsMsg{project: name, seq: seq, said: said, partial: !complete}
	}
}

// everyAgent stands for the agent list where an ask for details names a
// project. No project has the name: a project's name is a file's.
const everyAgent revier.ProjectName = "\x00agents"

// detailsWanted is the agents whose last word the surface reads now, and the
// project they are asked for under: one project's beside the project list,
// every project's on the agent list. None is nothing to ask.
func (m Model) detailsWanted() (revier.ProjectName, []revier.AgentView) {
	// Nobody reads an answer the surface does not show: the popup hidden, or
	// a screen over the list.
	if m.hidden || m.dialog != dialogNone {
		return "", nil
	}
	if m.agents.shown {
		var all []revier.AgentView
		for _, v := range m.views {
			all = append(all, v.Agents...)
		}
		return everyAgent, all
	}
	// Beside the project list the pane alone reads it: not on a terminal too
	// narrow for the pane, and not for a remote project, whose agents speak
	// on the other machine.
	v, ok := m.selected()
	if !ok || m.paneCols() == 0 || v.Project.Remote != nil {
		return "", nil
	}
	return v.Project.Name, slices.Clone(v.Agents)
}

// took takes in an answer to askDetails (agentPane.take). The agent list
// opened before this answer, on an order that did not know when each agent
// spoke, so the reload after it chooses its row in the order that does. It is
// the last to choose it (switchList) unless the answer is partial and under
// the bound.
func (m *Model) took(msg detailsMsg) {
	if !m.pane.take(msg) {
		return
	}
	m.reloadAgents()
	if m.pane.answers(msg.project) {
		m.agents.top = false
	}
}

// pickAgent puts the pane's cursor on an agent row the user moved it to, and
// keeps it there: the pane stops choosing for this project. Moving into the
// Agents is not a choice, so Tab leaves the pane's own choice standing.
func (m *Model) pickAgent(i int) {
	rows := m.agentRows()
	m.acursor = clampRow(i, len(rows))
	if m.acursor < len(rows) {
		m.pane.pick(keyOf(rows[m.acursor].agent))
	}
}

// chooseAgent puts the pane's cursor on the agent to mirror, as the pane
// chooses it (agentPane.choose) for the project the surface reads now.
func (m *Model) chooseAgent() {
	wanted, _ := m.detailsWanted()
	m.acursor = m.pane.choose(m.agentRows(), wanted)
}

// agentRank orders the agents by how much each is worth a look: one at rest,
// blocked, failed, done or idle, then one still working, then one whose state
// is unknown.
var agentRank = map[revier.Status]int{
	revier.StatusBlocked: 0,
	revier.StatusError:   0,
	revier.StatusDone:    0,
	revier.StatusIdle:    0,
	revier.StatusWorking: 1,
	revier.StatusUnknown: 2,
}

// firstAgent is the row most worth a look, by agentRank. Among agents at
// rest, the first in the rows' order (listedOrder): the one whose cache goes
// cold soonest. Among the others, which that order keeps by panel, the one
// that spoke last.
func firstAgent(rows []agentRow) int {
	best := 0
	for i := range rows {
		a, b := rows[i], rows[best]
		by := agentRank[a.agent.State.Status] - agentRank[b.agent.State.Status]
		if by < 0 || by == 0 && !a.atRest() && a.detail.At.After(b.detail.At) {
			best = i
		}
	}
	return best
}

// ago is how long before now a moment was, in the largest whole unit.
func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return core.Count(int(d/time.Minute), "minute") + " ago"
	case d < 24*time.Hour:
		return core.Count(int(d/time.Hour), "hour") + " ago"
	}
	return core.Count(int(d/(24*time.Hour)), "day") + " ago"
}
