package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	"github.com/hk9890/revier/pkg/revier"
)

// A pause types one stop message into each working agent of its scope whose
// harness reads a prompt while it works, and forgets it: revier keeps no
// pause, types no continue message, and the person restarts an agent by hand
// (decisions/0215). The message is a prompt typed into the panel: nothing is
// interrupted and nothing is killed. Which agent is asked is decided here.

// StopPrompt is what a pause types into a working agent. It is one line: a
// newline would submit it early.
const StopPrompt = "revier: finish the step you are on, then stop and wait. Leave your work so that you can continue it later. Do not start new work."

// PauseScope is what a pause covers: one agent, one project, or every agent
// of this machine.
type PauseScope struct {
	Project revier.ProjectName // empty: every project of this machine
	Target  revier.TargetName  // set: only the agents of this target of Project
	Address string             // set: only the agent with this address (project:target:panel); Project is its project

	// Ref and Panel, set together, are only the agent in that panel: one no
	// target holds, as in a terminal attached by hand, has no address.
	Ref   revier.TargetRef
	Panel revier.PanelID
}

// PauseScopeOf is the scope of the one agent a of p.
func PauseScopeOf(p revier.ProjectName, a revier.AgentView) PauseScope {
	if a.Target == "" {
		return PauseScope{Project: p, Ref: a.Ref, Panel: a.Panel}
	}
	return PauseScope{Project: p, Address: Address(p, a.Target, a.Panel)}
}

// OneAgent reports whether the scope is one agent.
func (s PauseScope) OneAgent() bool { return s.Address != "" || s.Panel != "" }

// PauseScopeIn is the scope an address within p names: <target> is the agents
// of that target, <target>:<panel> the one agent. It refuses a target p does
// not declare, as the address of `revier agent` does.
func PauseScopeIn(p Project, addr string) (PauseScope, error) {
	if addr == "" {
		return PauseScope{}, fmt.Errorf("%s: name a target after the colon: an agent's address is <project>, <project>:<target> or <project>:<target>:<panel>", p.Name)
	}
	a, err := parseAddress(p, addr)
	if err != nil {
		return PauseScope{}, err
	}
	if a.byPanel {
		return PauseScope{Project: p.Name, Address: Address(p.Name, a.target, a.panel)}, nil
	}
	return PauseScope{Project: p.Name, Target: a.target}, nil
}

// PauseVerb is what a pause does to one agent.
type PauseVerb uint8

const (
	PauseAsk   PauseVerb = iota // types the stop message
	PauseSkip                   // does not type it; Reason says why
	PauseLeave                  // at rest: nothing to ask
)

var pauseVerbs = [...]string{"running", "skip", "paused"}

func (v PauseVerb) String() string { return pauseVerbs[v] }

// MarshalText writes the verb's word, which `revier pause --json` prints.
func (v PauseVerb) MarshalText() ([]byte, error) { return []byte(v.String()), nil }

// PauseRow is one agent of a pause's scope, and what the pause does to it.
// Address is empty for an agent no target holds.
type PauseRow struct {
	Project revier.ProjectName `json:"project"`
	Address string             `json:"address,omitempty"`
	Harness string             `json:"harness"`
	Session revier.SessionID   `json:"session,omitempty"`
	Status  revier.Status      `json:"status"`
	Verb    PauseVerb          `json:"verb"`
	Reason  string             `json:"reason,omitempty"` // why skip or leave
	Err     string             `json:"error,omitempty"`  // the message did not reach the agent (Pause only)
}

// pauseAgent is one agent of this machine the pause sees in a survey.
type pauseAgent struct {
	project revier.ProjectName
	agent   Agent
	address string
	steer   bool // its probe reads a prompt typed while it works
}

// pauseAgents are the agents of this machine in a survey that the scope
// covers: the ones a panel of its runtime shows, of projects that are no
// link's. A link's agent works on its host, so a pause here leaves it alone.
func (c *Core) pauseAgents(r Report, s PauseScope) []pauseAgent {
	instances := make(map[string]revier.Instance, len(r.Instances))
	for _, inst := range r.Instances {
		instances[key(inst.Ref)] = inst
	}
	var out []pauseAgent
	for _, v := range r.Views {
		if v.Project.Remote != nil || s.Project != "" && v.Project.Name != s.Project {
			continue
		}
		for _, a := range c.agentsHere(v) {
			panel, ok := panelIn(instances[key(a.Ref)], a.Panel)
			if !ok {
				continue
			}
			probe, ok := c.agentProbe(panel)
			if !ok {
				continue
			}
			st, steer := probe.(revier.Steerable)
			pa := pauseAgent{
				project: v.Project.Name,
				agent:   Agent{Ref: a.Ref, Panel: panel, State: a.State, target: a.Target},
				steer:   steer && st.ReadsPromptWhileWorking(),
			}
			if a.Target != "" {
				pa.address = Address(v.Project.Name, a.Target, a.Panel)
			}
			if s.Address != "" && pa.address != s.Address || s.Target != "" && a.Target != s.Target ||
				s.Panel != "" && panelKey(a.Ref, a.Panel) != panelKey(s.Ref, s.Panel) {
				continue
			}
			out = append(out, pa)
		}
	}
	return out
}

// panelIn is the panel of the instance with the id.
func panelIn(inst revier.Instance, id revier.PanelID) (revier.Panel, bool) {
	for _, p := range inst.Panels {
		if p.ID == id {
			return p, true
		}
	}
	return revier.Panel{}, false
}

// verb is what a pause does to the agent, and why when it does not ask: a
// harness not known to read a prompt while it works might drop it or take its
// Enter for the answer to a dialog, and so would an agent that shows one.
func (a pauseAgent) verb() (PauseVerb, string) {
	switch s := a.agent.State.Status; s {
	case revier.StatusWorking:
		if !a.steer {
			return PauseSkip, "its harness is not known to read a prompt while it works"
		}
		return PauseAsk, ""
	case revier.StatusBlocked:
		return PauseSkip, "it waits for you: answer it first"
	case revier.StatusUnknown:
		return PauseSkip, "its state cannot be read"
	default:
		return PauseLeave, s.String()
	}
}

func (a pauseAgent) row() PauseRow {
	verb, reason := a.verb()
	return PauseRow{
		Project: a.project, Address: a.address, Harness: a.agent.State.Harness, Session: a.agent.State.Session,
		Status: a.agent.State.Status, Verb: verb, Reason: reason,
	}
}

// PausePlan is what Pause would do to each agent in the scope, by project and
// address; it types nothing. An address no agent of the survey has gets no
// row. An agent that two projects list gets one row, the first project's, so
// it is asked once.
func (c *Core) PausePlan(r Report, s PauseScope) []PauseRow {
	rows, _ := c.pausePlan(r, s)
	return rows
}

// pausePlan is PausePlan, with the agent of each row at the same index.
func (c *Core) pausePlan(r Report, s PauseScope) ([]PauseRow, []pauseAgent) {
	agents := c.pauseAgents(r, s)
	slices.SortStableFunc(agents, func(x, y pauseAgent) int {
		return cmp.Or(cmp.Compare(x.project, y.project), cmp.Compare(x.address, y.address))
	})
	type panelKey struct {
		instance string
		panel    revier.PanelID
	}
	seen := map[panelKey]bool{}
	agents = slices.DeleteFunc(agents, func(a pauseAgent) bool {
		k := panelKey{key(a.agent.Ref), a.agent.Panel.ID}
		if seen[k] {
			return true
		}
		seen[k] = true
		return false
	})
	rows := make([]PauseRow, len(agents))
	for i, a := range agents {
		rows[i] = a.row()
	}
	return rows, agents
}

// errMovedOn is a prompt not typed because the agent left the state it was
// chosen in: a normal outcome, not a failure.
var errMovedOn = errors.New("its state changed since the survey")

// Pause types the stop message into each agent PausePlan marks ask, all at
// once: a prompt watches its agent for a moment (Prompt), and twenty of them
// one after another would take a minute. Each agent is read again first, and
// is typed into only while it still works: the survey that chose it can be
// seconds old, and an agent that shows a dialog since would take the prompt's
// Enter as its answer. It keeps nothing, and returns the plan with Err set on
// each row whose message did not reach its agent. An agent that moved on is
// no failure: its row turns to skip, with the change as its Reason. An agent
// seen still at rest after the text arrived (ErrStillIdle) is asked: the text
// is in its panel.
func (c *Core) Pause(ctx context.Context, r Report, s PauseScope) []PauseRow {
	rows, agents := c.pausePlan(r, s)
	var wg sync.WaitGroup
	for i := range rows {
		if rows[i].Verb != PauseAsk {
			continue
		}
		a := agents[i]
		wg.Go(func() {
			err := c.askOne(ctx, a.agent)
			still := errors.Is(err, ErrStillIdle)
			if still {
				err = nil
			}
			// One "pause prompt" per agent a pause asks, with project,
			// panel, session, err, empty when the text and its Enter went
			// out, and still_idle, an agent still at rest after that. INFO
			// for a prompt that went out, or that was not typed because the
			// agent moved on, or that a cancel ended: where it ended after
			// the text was typed, err says that the text sits unsent. ERROR
			// for one that failed.
			level := slog.LevelInfo
			if err != nil && !errors.Is(err, errMovedOn) && !errors.Is(err, context.Canceled) {
				level = slog.LevelError
			}
			slog.Log(ctx, level, "pause prompt", "project", a.project, "panel", a.agent.Panel.ID, "session", a.agent.State.Session, "err", errText(err), "still_idle", still)
			if errors.Is(err, errMovedOn) {
				rows[i].Verb, rows[i].Reason = PauseSkip, err.Error()
				return
			}
			rows[i].Err = errText(err)
		})
	}
	wg.Wait()
	return rows
}

// askOne reads the agent again and types the stop message while it still
// works.
func (c *Core) askOne(ctx context.Context, a Agent) error {
	now, err := c.reread(ctx, a)
	if err != nil {
		return err
	}
	if now.Status != revier.StatusWorking {
		return fmt.Errorf("%w: it is %s now, so nothing was typed", errMovedOn, now.Status)
	}
	a.State = now
	_, err = c.Prompt(ctx, a, StopPrompt, c.PollOf(a))
	return err
}

// errText is an error's text, empty for none.
func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
