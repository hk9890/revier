package tui

import (
	"cmp"
	"slices"

	"github.com/hk9890/revier/pkg/revier"
)

// agentPane is the project pane's Agents section as the asks for details and
// their answers leave it, and the agent it chooses to mirror. Model holds it by
// value: a copy of the model changes its own pane.
type agentPane struct {
	asked    revier.ProjectName              // the project whose agents' details are out, empty with none
	seq      int                             // the number of the last ask for details
	took     int                             // the number of the ask whose answer the pane holds
	details  map[agentKey]revier.AgentDetail // what each agent of the project shown said last
	chosen   agentKey                        // the agent the user last put the cursor on, zero to let the pane choose
	kept     agentKey                        // the agent the pane chose itself, kept while no other is more worth a look
	pending  bool                            // the pane waits for when each agent spoke before it chooses among equals
	answered revier.ProjectName              // the project the details the pane holds are for
	forced   bool                            // answered came from partialAnswers partial answers, so the pane's choice among equals is not kept
	partial  int                             // the partial answers in a row for the project under the cursor
}

// ask records an ask for what the agents of the project named said last, and
// is the number the answer carries and whether to send it. An empty name asks
// for nothing. An ask for the project already asked for is sent again only on
// a survey.
func (p *agentPane) ask(name revier.ProjectName, survey bool) (seq int, send bool) {
	if name == "" {
		p.asked = ""
		return 0, false
	}
	if name == p.asked && !survey {
		return 0, false
	}
	p.asked = name
	p.seq++
	return p.seq, true
}

// take takes in an answer to an ask, and reports whether it was taken. One for
// a project other than the last asked for is dropped, and so is one older than
// the answer already taken: the asks are not answered in order. An agent the
// answer has nothing for keeps what it said before, so one read that failed
// does not blank the row that shows it. A partial answer does not count as the
// project answered until partialAnswers of them came in a row, so the pane
// does not settle on an agent before it knows when each spoke. One for another
// project ends the answer the pane held, whose details it replaces. A project
// answered by the bound alone is forced: the first complete answer chooses
// again.
func (p *agentPane) take(msg detailsMsg) bool {
	if msg.project != p.asked || msg.seq <= p.took {
		return false
	}
	p.took = msg.seq
	switch {
	case !msg.partial:
		p.answered, p.partial, p.forced = msg.project, 0, false
	case msg.project != p.answered:
		p.partial++
		if p.partial >= partialAnswers {
			p.answered, p.partial, p.forced = msg.project, 0, true
		} else {
			p.answered, p.forced = "", false
		}
	}
	said := make(map[agentKey]revier.AgentDetail, len(msg.said))
	for k, d := range msg.said {
		// A turn with no message is one whose last message is further back
		// than the probe reads, and the one shown is still the last.
		switch before := p.details[k]; {
		case d.IsZero():
			d = before
		case d.Message == "" && before.Message != "":
			d.Message, d.At = before.Message, before.At
		}
		// A conversation started afresh in the panel has no answer yet to
		// name its model, and the agent keeps the one it was set to.
		d.Model = cmp.Or(d.Model, p.details[k].Model)
		said[k] = d
	}
	p.details = said
	return true
}

// answers reports whether the details the pane holds count as the answer for
// the project named.
func (p agentPane) answers(name revier.ProjectName) bool {
	return p.answered == name
}

// detail is what the agent said last, as the pane holds it.
func (p agentPane) detail(k agentKey) revier.AgentDetail {
	return p.details[k]
}

// said is what each agent said last, as the pane holds it.
func (p agentPane) said() map[agentKey]revier.AgentDetail {
	return p.details
}

// pick makes an agent the user's choice: the pane stops choosing.
func (p *agentPane) pick(k agentKey) {
	p.chosen = k
}

// unpick hands the choice back to the pane, which chooses afresh.
func (p *agentPane) unpick() {
	p.chosen, p.kept = agentKey{}, agentKey{}
}

// restartBound starts the count of partial answers in a row again.
func (p *agentPane) restartBound() {
	p.partial = 0
}

// reopen makes an answer from when the agent list was last open no answer for
// its next opening.
func (p *agentPane) reopen() {
	if p.answered == everyAgent {
		p.answered, p.forced = "", false
	}
}

// settled reports whether the pane has chosen its agent, rather than waiting
// for when each agent spoke.
func (p agentPane) settled() bool {
	return !p.pending
}

// choose is the row of the agent to mirror: the one the user last chose while
// it is still there, and otherwise the one most worth a look (firstAgent).
// wanted is the project whose details the surface reads now (detailsWanted).
//
// The pane keeps the agent it chose while no other is more worth a look: an
// agent that speaks does not take the mirror, and the scroll in it, from its
// equal. And it does not choose among equals before it knows when each spoke,
// so the mirror is not read for one agent and then for another: until the
// details for wanted are in, it is pending.
func (p *agentPane) choose(rows []agentRow, wanted revier.ProjectName) int {
	at := func(k agentKey) int {
		return slices.IndexFunc(rows, func(r agentRow) bool { return keyOf(r.agent) == k })
	}
	p.pending = false
	if i := at(p.chosen); i >= 0 {
		return i
	}
	first := firstAgent(rows)
	if len(rows) == 0 {
		return first
	}
	rank := agentRank[rows[first].agent.State.Status]
	if i := at(p.kept); i >= 0 && agentRank[rows[i].agent.State.Status] == rank {
		return i
	}
	equals := 0
	for _, r := range rows {
		if agentRank[r.agent.State.Status] == rank {
			equals++
		}
	}
	if equals > 1 && wanted != "" && wanted != p.answered {
		p.pending = true
		return first
	}
	if equals == 1 || !p.forced {
		p.kept = keyOf(rows[first].agent)
	}
	return first
}
