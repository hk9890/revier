package core

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// A pause asks each working agent of this machine to finish the step it is
// in and stop, so a shutdown that follows ends no agent mid-turn; once a
// restart brings its conversation back, the agent is asked to continue
// (decisions/0211). Both asks are prompts typed into the panel: nothing is
// interrupted and nothing is killed. Which agent is asked, and when, is
// decided here; the state keeps who was asked.

// StopPrompt is what a pause types into a working agent, and ContinuePrompt
// what a restart types into an agent the pause stopped. Each is one line: a
// newline would submit it early.
const (
	StopPrompt     = "revier: this machine shuts down soon. Finish the step you are on, leave your work so that you can continue it after a restart, then stop and wait. Do not start new work."
	ContinuePrompt = "revier: the machine started again after the shutdown. Continue the work you stopped for it."
)

// PausePhase is where one agent of a pause stands.
type PausePhase uint8

const (
	// PauseStopping is an agent that still works: asked to stop, or about to
	// be.
	PauseStopping PausePhase = iota
	// PauseBlocked is an agent that waits for the human. It is asked to stop
	// once it works again, and it holds a shutdown back until then.
	PauseBlocked
	// PauseStopped is an agent at rest, idle or done: a shutdown ends no turn
	// of it.
	PauseStopped
	// PauseFailed is an agent whose turn ended in error. It is not asked to
	// continue after a restart: the human looks at it first.
	PauseFailed
	// PauseUnknown is an agent whose state its probe cannot read.
	PauseUnknown
	// PauseGone is an agent whose conversation no panel here holds: it was
	// closed, or the restart has not brought it back yet.
	PauseGone
	// PauseRestarted is an agent whose conversation another process holds
	// now: the restart brought it back, and it is asked to continue once it
	// is at rest.
	PauseRestarted
	// PauseSkipped is a working agent the pause cannot ask, with the reason:
	// it holds a shutdown back as any working agent does.
	PauseSkipped
)

var pausePhases = [...]string{"stopping", "blocked", "stopped", "failed", "unknown", "gone", "restarted", "skipped"}

func (p PausePhase) String() string { return pausePhases[p] }

// MarshalText writes the phase's word, which `revier pause --json` prints.
func (p PausePhase) MarshalText() ([]byte, error) { return []byte(p.String()), nil }

// PauseRow is one agent of a pause, as a surface shows it. Address is empty
// for an agent no target holds, and for one that is gone. Err is a stop or
// continue message that did not reach the agent, or why a skipped agent is
// not asked.
type PauseRow struct {
	Project revier.ProjectName `json:"project"`
	Address string             `json:"address,omitempty"`
	Harness string             `json:"harness"`
	Session revier.SessionID   `json:"session,omitempty"`
	Status  revier.Status      `json:"status"`
	Phase   PausePhase         `json:"phase"`
	Err     string             `json:"error,omitempty"`
}

// Holds reports whether the row holds a shutdown back: its agent works or
// waits for the human, so a shutdown would end its turn.
func (r PauseRow) Holds() bool {
	return r.Phase == PauseStopping || r.Phase == PauseBlocked || r.Phase == PauseSkipped
}

// Ready reports whether no agent of the rows holds a shutdown back.
func Ready(rows []PauseRow) bool { return !slices.ContainsFunc(rows, PauseRow.Holds) }

// pauseAgent is one agent of this machine the pause sees in a survey.
type pauseAgent struct {
	project revier.ProjectName
	agent   Agent
	address string
	steer   bool // its probe reads a prompt typed while it works
}

// pauseAgents are the agents of this machine in a survey: the ones a panel of
// its runtime shows, of projects that are no link's. A link's agent works on
// its host, which a shutdown here does not end, so a pause leaves it alone.
func (c *Core) pauseAgents(r Report) []pauseAgent {
	instances := make(map[string]revier.Instance, len(r.Instances))
	for _, inst := range r.Instances {
		instances[key(inst.Ref)] = inst
	}
	var out []pauseAgent
	for _, v := range r.Views {
		if v.Project.Remote != nil {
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
			s, steer := probe.(revier.Steerable)
			pa := pauseAgent{
				project: v.Project.Name,
				agent:   Agent{Ref: a.Ref, Panel: panel, State: a.State, target: a.Target},
				steer:   steer && s.ReadsPromptWhileWorking(),
			}
			if a.Target != "" {
				pa.address = Address(v.Project.Name, a.Target, a.Panel)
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

// skipReason is why a pause cannot ask a working agent to stop, empty when it
// can: a harness that names no conversation could not be found again after
// the restart, and one not known to read a prompt while it works might drop
// it or take its Enter for the answer to a dialog.
func (a pauseAgent) skipReason() string {
	switch {
	case a.agent.State.Session == "":
		return "its harness names no conversation, so the restart could not find it to continue"
	case !a.steer:
		return "its harness is not known to read a prompt while it works"
	}
	return ""
}

// of reports whether the agent holds the paused conversation.
func (a pauseAgent) of(p state.Paused) bool {
	return a.agent.State.Session == p.Session && a.agent.State.Harness == p.Harness
}

// same reports whether the agent is the process the pause found the
// conversation in: the same panel, and the same pid where the runtime names
// one. Any other holds it after a restart, or after it was resumed by hand.
func (a pauseAgent) same(p state.Paused) bool {
	return key(a.agent.Ref) == key(p.Ref) && a.agent.Panel.ID == p.Panel && a.agent.Panel.PID == p.PID
}

// holding is the agent of agents that holds the paused conversation.
func holding(agents []pauseAgent, p state.Paused) (pauseAgent, bool) {
	i := slices.IndexFunc(agents, func(a pauseAgent) bool { return a.of(p) })
	if i < 0 {
		return pauseAgent{}, false
	}
	return agents[i], true
}

// atRest reports a status a continue can start a turn from: idle, or done.
// An agent in error is left for the human.
func atRest(s revier.Status) bool { return s == revier.StatusIdle || s == revier.StatusDone }

// Pause starts or extends the pause of this machine's agents in the survey:
// each working or blocked agent it can ask is recorded, and each working one
// not asked yet is asked to stop. A blocked agent is asked once it works
// again, by Tend. A second Pause asks no agent twice, and adds an agent that
// started working since. It returns the rows of the pause.
func (c *Core) Pause(ctx context.Context, r Report) []PauseRow {
	agents := c.pauseAgents(r)
	now := time.Now().Round(0)
	var ask []state.Paused
	st := c.updatePause(func(st *state.State) bool {
		changed := false
		for _, a := range agents {
			s := a.agent.State.Status
			if (s != revier.StatusWorking && s != revier.StatusBlocked) || a.skipReason() != "" {
				continue
			}
			if slices.ContainsFunc(st.Paused, func(p state.Paused) bool { return a.of(p) }) {
				continue
			}
			st.Paused = append(st.Paused, state.Paused{
				Project: a.project, Harness: a.agent.State.Harness, Session: a.agent.State.Session,
				Ref: a.agent.Ref, Panel: a.agent.Panel.ID, PID: a.agent.Panel.PID, At: now,
			})
			changed = true
		}
		var claimed bool
		ask, claimed = claimStops(st, agents)
		return changed || claimed
	})
	failed := c.ask(ctx, agents, ask, StopPrompt)
	return c.pauseRows(st, agents, failed)
}

// claimStops marks asked each paused agent not asked yet that works now, in
// the process the pause found it in, and returns them: the claim is made
// under the state's lock, so two processes never type the message twice.
func claimStops(st *state.State, agents []pauseAgent) ([]state.Paused, bool) {
	var ask []state.Paused
	for i, p := range st.Paused {
		a, ok := holding(agents, p)
		if p.Asked || !ok || !a.same(p) || a.agent.State.Status != revier.StatusWorking {
			continue
		}
		st.Paused[i].Asked = true
		ask = append(ask, st.Paused[i])
	}
	return ask, len(ask) > 0
}

// Tend carries a pause on, on each survey of a surface: a paused agent that
// waited for the human and works again is asked to stop; an asked agent that
// a restart brought back in another process is asked to continue once it is
// at rest, and leaves the pause. An agent back that works already, or failed,
// leaves it with no message, as does one never asked that a restart brought
// back. It returns the rows, and the agents it asked to continue.
func (c *Core) Tend(ctx context.Context, r Report) (rows []PauseRow, continued []PauseRow) {
	return c.carryOn(ctx, r, true)
}

// Resume ends the pause of every asked agent this survey holds at rest, in
// any process: each is asked to continue and leaves the pause. What `revier
// resume` does, on a machine with no surface to Tend. An agent that works or
// failed leaves the pause with no message; one not here, blocked or unknown
// stays in it.
func (c *Core) Resume(ctx context.Context, r Report) (rows []PauseRow, continued []PauseRow) {
	return c.carryOn(ctx, r, false)
}

func (c *Core) carryOn(ctx context.Context, r Report, restartedOnly bool) (rows []PauseRow, continued []PauseRow) {
	agents := c.pauseAgents(r)
	var stop, cont []state.Paused
	st := c.updatePause(func(st *state.State) bool {
		// Resume ends the pause, so it asks no agent to stop.
		var claimed bool
		if restartedOnly {
			stop, claimed = claimStops(st, agents)
		}
		kept := st.Paused[:0]
		for _, p := range st.Paused {
			a, ok := holding(agents, p)
			back := ok && (!restartedOnly || !a.same(p))
			switch s := a.agent.State.Status; {
			case !back:
				kept = append(kept, p)
			case !p.Asked && restartedOnly:
				// Back in another process before it was asked: nothing of it
				// stopped for the pause.
			case !p.Asked:
				kept = append(kept, p)
			case atRest(s):
				cont = append(cont, p)
			case s == revier.StatusWorking, s == revier.StatusError:
			default:
				kept = append(kept, p)
			}
		}
		changed := claimed || len(kept) != len(st.Paused)
		st.Paused = kept
		return changed
	})
	failed := c.ask(ctx, agents, stop, StopPrompt)
	unsent := c.ask(ctx, agents, cont, ContinuePrompt)
	for _, p := range cont {
		if a, ok := holding(agents, p); ok {
			continued = append(continued, a.row(PauseStopped, unsent[p.Session]))
		}
	}
	return c.pauseRows(st, agents, failed), continued
}

// CancelPause ends the pause with no message to any agent, and reports how
// many agents it held.
func (c *Core) CancelPause() int {
	n := 0
	c.updatePause(func(st *state.State) bool {
		n = len(st.Paused)
		st.Paused = nil
		return n > 0
	})
	return n
}

// ask types text into the agent holding each paused conversation, all at
// once: a prompt to an agent at rest watches it for a moment (Prompt), and
// twenty of them one after another would take a minute. It returns why each
// conversation's prompt failed. An agent seen still at rest after the text
// arrived (ErrStillIdle) is asked: the text is in its panel, and asking again
// would type it twice.
func (c *Core) ask(ctx context.Context, agents []pauseAgent, paused []state.Paused, text string) map[revier.SessionID]string {
	kind := "stop"
	if text == ContinuePrompt {
		kind = "continue"
	}
	var mu sync.Mutex
	failed := map[revier.SessionID]string{}
	var wg sync.WaitGroup
	for _, p := range paused {
		a, ok := holding(agents, p)
		if !ok {
			continue
		}
		wg.Go(func() {
			_, err := c.Prompt(ctx, a.agent, text, c.PollOf(a.agent))
			still := errors.Is(err, ErrStillIdle)
			if still {
				err = nil
			}
			// One INFO "pause prompt" per prompt typed, with project, panel,
			// session, kind (stop or continue), err, empty when the text
			// reached the agent, and still_idle, an agent still at rest after
			// it arrived.
			slog.Info("pause prompt", "project", p.Project, "panel", a.agent.Panel.ID, "session", p.Session, "kind", kind, "err", errText(err), "still_idle", still)
			if err != nil {
				mu.Lock()
				failed[p.Session] = err.Error()
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return failed
}

// errText is an error's text, empty for none.
func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// PauseRows are the rows of the pause the state holds, as the survey shows
// its agents, without asking any agent anything: what a surface draws
// between two Tends.
func (c *Core) PauseRows(r Report) []PauseRow {
	return c.pauseRows(c.state(), c.pauseAgents(r), nil)
}

// updatePause applies a change of the pause to the state, as Ledger.Update
// does; a core with no ledger keeps no pause, so each call starts from none.
func (c *Core) updatePause(apply func(*state.State) bool) *state.State {
	if c.Ledger == nil {
		st := &state.State{}
		apply(st)
		return st
	}
	return c.Ledger.Update(apply)
}

// pauseRows are a row for each paused agent, and one for each working agent
// the pause cannot ask, by project and address.
func (c *Core) pauseRows(st *state.State, agents []pauseAgent, failed map[revier.SessionID]string) []PauseRow {
	var rows []PauseRow
	for _, p := range st.Paused {
		a, ok := holding(agents, p)
		if !ok {
			rows = append(rows, PauseRow{Project: p.Project, Harness: p.Harness, Session: p.Session, Phase: PauseGone, Err: failed[p.Session]})
			continue
		}
		rows = append(rows, a.row(phaseOf(a, p), failed[p.Session]))
	}
	for _, a := range agents {
		if a.agent.State.Status != revier.StatusWorking || slices.ContainsFunc(st.Paused, func(p state.Paused) bool { return a.of(p) }) {
			continue
		}
		if why := a.skipReason(); why != "" {
			rows = append(rows, a.row(PauseSkipped, why))
		}
	}
	slices.SortStableFunc(rows, func(x, y PauseRow) int {
		return cmp.Or(cmp.Compare(x.Project, y.Project), cmp.Compare(x.Address, y.Address))
	})
	return rows
}

// phaseOf is where the agent holding a paused conversation stands.
func phaseOf(a pauseAgent, p state.Paused) PausePhase {
	if !a.same(p) {
		return PauseRestarted
	}
	switch a.agent.State.Status {
	case revier.StatusWorking:
		return PauseStopping
	case revier.StatusBlocked:
		return PauseBlocked
	case revier.StatusError:
		return PauseFailed
	case revier.StatusUnknown:
		return PauseUnknown
	}
	return PauseStopped
}

func (a pauseAgent) row(phase PausePhase, err string) PauseRow {
	return PauseRow{
		Project: a.project, Address: a.address, Harness: a.agent.State.Harness, Session: a.agent.State.Session,
		Status: a.agent.State.Status, Phase: phase, Err: err,
	}
}
