package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// A pause asks each working agent of this machine to finish the step it is
// in and stop, so a shutdown that follows ends no agent mid-turn; once a
// shutdown of every project has ended it and a restart brings its
// conversation back, the agent is asked to continue (decisions/0211). Both asks are prompts typed into the
// panel: nothing is interrupted and nothing is killed. Which agent is asked,
// and when, is decided here; the state keeps who was asked.

// PauseKept is how long an agent stays in a pause: a restart rarely comes a
// week after the pause, and an entry older than that would keep the
// surface tending a pause nobody remembers.
const PauseKept = 7 * 24 * time.Hour

// expire drops each paused agent older than PauseKept at now.
func expire(st *state.State, now time.Time) bool {
	n := len(st.Paused)
	st.Paused = slices.DeleteFunc(st.Paused, func(p state.Paused) bool { return now.Sub(p.At) > PauseKept })
	return len(st.Paused) != n
}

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
	// PauseUnknown is an agent whose state cannot be read: its probe reads
	// unknown, or its host or probe did not answer, so it may still work.
	PauseUnknown
	// PauseGone is an agent whose conversation no panel here holds: it was
	// closed, or the restart has not brought it back yet.
	PauseGone
	// PauseRestarted is an agent whose conversation another process holds
	// now, at rest. After a close ended it, it is asked to continue. One that
	// works or waits for the human there is PauseNotAsked: the pause asked
	// another process.
	PauseRestarted
	// PauseSkipped is a working or blocked agent the pause cannot ask, with
	// the reason: it holds a shutdown back as any such agent does.
	PauseSkipped
	// PauseNotAsked is a working or blocked agent the pause can ask and has
	// not: it started working after the pause, or works in another process
	// than the one the pause asked. Asking again asks it.
	PauseNotAsked
)

var pausePhases = [...]string{"stopping", "blocked", "stopped", "failed", "unknown", "gone", "restarted", "skipped", "not asked"}

func (p PausePhase) String() string { return pausePhases[p] }

// MarshalText writes the phase's word, which `revier pause --json` prints.
func (p PausePhase) MarshalText() ([]byte, error) { return []byte(p.String()), nil }

// PauseRow is one agent of a pause, as a surface shows it. Address is empty
// for an agent no target holds, and for one that is gone. Err is a stop or
// continue message that did not reach the agent, why a skipped agent is not
// asked, or why an agent's state is unknown.
type PauseRow struct {
	Project revier.ProjectName `json:"project"`
	Address string             `json:"address,omitempty"`
	Harness string             `json:"harness"`
	Session revier.SessionID   `json:"session,omitempty"`
	Status  revier.Status      `json:"status"`
	Phase   PausePhase         `json:"phase"`
	Err     string             `json:"error,omitempty"`
}

// Holds reports whether the row holds a shutdown back: its agent works, waits
// for the human, or cannot be read, so a shutdown may end its turn.
func (r PauseRow) Holds() bool {
	switch r.Phase {
	case PauseStopping, PauseBlocked, PauseSkipped, PauseNotAsked, PauseUnknown:
		return true
	}
	return false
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

// unsure reports a survey that may have missed a paused agent: a host that
// did not list, or an agent whose state, and so its conversation, its probe
// could not read. A paused agent it does not find is then not known gone. An
// agent of unknown status that names its conversation is not a missed one: no
// paused agent hides behind it.
func unsure(r Report, agents []pauseAgent) bool {
	return len(r.Failed) > 0 || slices.ContainsFunc(agents, func(a pauseAgent) bool {
		return a.agent.State.Status == revier.StatusUnknown && a.agent.State.Session == ""
	})
}

// skipReason is why a pause cannot ask an agent to stop, empty when it can: a
// harness that names no conversation could not be found again after the
// restart, and one not known to read a prompt while it works might drop it or
// take its Enter for the answer to a dialog.
func (a pauseAgent) skipReason() string {
	switch {
	case a.agent.State.Session == "":
		return "its harness names no conversation, so the restart could not find it to continue"
	case !a.steer:
		return "its harness is not known to read a prompt while it works"
	}
	return ""
}

// busy reports an agent a shutdown would end mid-turn.
func (a pauseAgent) busy() bool {
	s := a.agent.State.Status
	return s == revier.StatusWorking || s == revier.StatusBlocked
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

// is reports whether a and b are one panel's agent, in one process.
func (a pauseAgent) is(b pauseAgent) bool {
	return key(a.agent.Ref) == key(b.agent.Ref) && a.agent.Panel.ID == b.agent.Panel.ID && a.agent.Panel.PID == b.agent.Panel.PID
}

// holding is the agent of agents that holds the paused conversation: the
// process the pause found it in, where it still runs, else the first other
// one. A conversation open in two panels is the pause's in its own.
func holding(agents []pauseAgent, p state.Paused) (pauseAgent, bool) {
	i := slices.IndexFunc(agents, func(a pauseAgent) bool { return a.of(p) && a.same(p) })
	if i < 0 {
		i = slices.IndexFunc(agents, func(a pauseAgent) bool { return a.of(p) })
	}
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
// not asked yet is asked to stop, as is one asked before that stopped and
// works again in the same process. A blocked agent is asked once it works
// again, by Tend or by the next Pause. A paused conversation that works or
// waits in another process than the one the pause recorded is recorded
// again in that process: the old entry is of a process a shutdown no longer
// ends. It returns the rows of the pause.
func (c *Core) Pause(ctx context.Context, r Report) []PauseRow {
	agents := c.pauseAgents(r)
	now := time.Now().Round(0)
	var ask []state.Paused
	c.updatePause(func(st *state.State) bool {
		// A pause cancelled before it took the lock, as an end of the pause
		// does, records and claims nothing.
		if ctx.Err() != nil {
			return false
		}
		changed := expire(st, now)
		for _, a := range agents {
			if !a.busy() || a.skipReason() != "" {
				continue
			}
			entry := state.Paused{
				Project: a.project, Harness: a.agent.State.Harness, Session: a.agent.State.Session,
				Ref: a.agent.Ref, Panel: a.agent.Panel.ID, PID: a.agent.Panel.PID, At: now,
			}
			i := slices.IndexFunc(st.Paused, a.of)
			if i < 0 {
				st.Paused = append(st.Paused, entry)
			} else if h, _ := holding(agents, st.Paused[i]); !h.same(st.Paused[i]) {
				st.Paused[i] = entry
			} else {
				continue
			}
			changed = true
		}
		var claimed bool
		ask, claimed = claimStops(st, agents, true)
		return changed || claimed
	})
	c.settleStops(ctx, c.ask(ctx, agents, c.saved(ask, claimedStop), StopPrompt))
	return c.pauseRows(c.state(), agents, unsure(r, agents), true)
}

// saved is the claims the store kept, read from it again: a claim a failed
// save lost is not typed, so the next Pause or Tend, which reads it
// unclaimed, does not type it a second time. kept is told each claim and the
// store's entry of its conversation, nil for none.
func (c *Core) saved(claims []state.Paused, kept func(claim state.Paused, stored *state.Paused) bool) []state.Paused {
	if len(claims) == 0 || c.Ledger == nil {
		return claims
	}
	st := c.state()
	return slices.DeleteFunc(claims, func(p state.Paused) bool {
		i := slices.IndexFunc(st.Paused, func(q state.Paused) bool { return q.Session == p.Session && q.Harness == p.Harness })
		if i < 0 {
			return !kept(p, nil)
		}
		return !kept(p, &st.Paused[i])
	})
}

// claimedStop is a stop claim the store kept: its entry, of the claim's
// process, is asked and not stopped since, as the claim left it. An entry
// asked and stopped before, or of the process an entry the claim replaced
// named, is one a lost save left as it was.
func claimedStop(claim state.Paused, stored *state.Paused) bool {
	return stored != nil && sameEntry(claim, *stored) && stored.Asked && !stored.Stopped
}

// claimedContinue is a continue claim the store kept: the entry it took out
// of the pause is gone, or a new one of the conversation stands in its place.
func claimedContinue(claim state.Paused, stored *state.Paused) bool {
	return stored == nil || !sameEntry(claim, *stored)
}

// sameEntry reports whether two entries of one conversation are one record
// of the pause: made at the same time, of the same process.
func sameEntry(a, b state.Paused) bool {
	return a.At.Equal(b.At) && key(a.Ref) == key(b.Ref) && a.Panel == b.Panel && a.PID == b.PID
}

// claimStops marks each paused agent that works in the process the pause
// found it in, and was not asked or was asked and stopped since, as asked,
// and returns them: the claim is made under the state's lock, so two
// processes never type the message twice. An asked agent seen at rest there
// is marked stopped. Only again, an explicit Pause, asks a stopped agent a
// second time: a person who gave it new work while no pause was asked for
// meant it.
func claimStops(st *state.State, agents []pauseAgent, again bool) ([]state.Paused, bool) {
	var ask []state.Paused
	changed := false
	for i := range st.Paused {
		p := &st.Paused[i]
		a, ok := holding(agents, *p)
		if !ok || !a.same(*p) {
			continue
		}
		s := a.agent.State.Status
		switch {
		case p.Asked && !p.Stopped && atRest(s):
			p.Stopped, changed = true, true
		case s != revier.StatusWorking:
		case !p.Asked, again && p.Stopped:
			p.Asked, p.Stopped, p.Err = true, false, ""
			ask = append(ask, *p)
		}
	}
	return ask, changed || len(ask) > 0
}

// errMovedOn is a prompt not typed because the agent left the state it was
// chosen in: a normal outcome, not a failure.
var errMovedOn = errors.New("its state changed since the survey")

// askResult is what came of one prompt of a pause: why it failed, empty when
// it reached the agent, and whether its text is in the panel all the same,
// where typing it again would type it twice.
type askResult struct {
	err   string
	typed bool
}

// settleStops takes back the claim of each stop prompt that typed nothing, so
// the next Pause or Tend asks that agent again, and keeps each failure on the
// paused agent, for every surface to show. A pause cancelled, as its end
// cancels it, settles nothing: the end forgot its agents, and a new pause may
// hold them now.
func (c *Core) settleStops(ctx context.Context, results map[revier.SessionID]askResult) {
	if len(results) == 0 || errors.Is(ctx.Err(), context.Canceled) {
		return
	}
	c.updatePause(func(st *state.State) bool {
		changed := false
		for i := range st.Paused {
			res, ok := results[st.Paused[i].Session]
			if !ok || res.err == "" {
				continue
			}
			st.Paused[i].Err = res.err
			if !res.typed {
				st.Paused[i].Asked = false
			}
			changed = true
		}
		return changed
	})
}

// Tend carries a pause on, on each survey of a surface, and drops each paused
// agent older than PauseKept. A paused agent that
// waited for the human and works again is asked to stop. An asked agent that
// a shutdown of every project ended, and that a restart brought back in
// another process, is asked to continue once it is at rest, and leaves the
// pause; one back that works already, or failed, leaves it with no message,
// as does one never asked. An agent reopened in another process before such
// a shutdown ended it is not asked: no restart came between. It returns the rows, and the agents it asked to
// continue.
func (c *Core) Tend(ctx context.Context, r Report) (rows []PauseRow, continued []PauseRow) {
	return c.carryOn(ctx, r, false)
}

// Resume ends the pause: every asked agent this survey holds at rest, in any
// process, is asked to continue and leaves the pause. What `revier resume`
// does, on a machine with no surface to Tend. An agent never asked leaves the
// pause with no message, as does an asked one that works or failed; an asked
// one not here, blocked or unknown stays in it.
func (c *Core) Resume(ctx context.Context, r Report) (rows []PauseRow, continued []PauseRow) {
	return c.carryOn(ctx, r, true)
}

func (c *Core) carryOn(ctx context.Context, r Report, resume bool) (rows []PauseRow, continued []PauseRow) {
	agents := c.pauseAgents(r)
	var stop, cont []state.Paused
	c.updatePause(func(st *state.State) bool {
		if ctx.Err() != nil {
			return false
		}
		expired := expire(st, time.Now())
		// Resume ends the pause, so it asks no agent to stop.
		var claimed bool
		if !resume {
			stop, claimed = claimStops(st, agents, false)
		}
		kept := st.Paused[:0]
		for _, p := range st.Paused {
			a, ok := holding(agents, p)
			switch s := a.agent.State.Status; {
			case !p.Asked && (resume || ok && !a.same(p)):
				// Never asked, and the pause is over or the agent is back in
				// another process: nothing of it stopped for the pause.
			case !ok, !resume && (a.same(p) || !p.Closed):
				kept = append(kept, p)
			case atRest(s):
				cont = append(cont, p)
			case s == revier.StatusWorking, s == revier.StatusError:
			default:
				kept = append(kept, p)
			}
		}
		changed := expired || claimed || len(kept) != len(st.Paused)
		st.Paused = kept
		return changed
	})
	c.settleStops(ctx, c.ask(ctx, agents, c.saved(stop, claimedStop), StopPrompt))
	cont = c.saved(cont, claimedContinue)
	unsent := c.ask(ctx, agents, cont, ContinuePrompt)
	// A continue that typed nothing puts its agent back in the pause, to be
	// asked at the next Tend or Resume, unless the pause ended meanwhile.
	c.updatePause(func(st *state.State) bool {
		if errors.Is(ctx.Err(), context.Canceled) {
			return false
		}
		changed := false
		for _, p := range cont {
			if res, ok := unsent[p.Session]; ok && !res.typed {
				p.Err = res.err
				st.Paused = append(st.Paused, p)
				changed = true
			}
		}
		return changed
	})
	for _, p := range cont {
		if a, ok := holding(agents, p); ok {
			continued = append(continued, a.row(PauseStopped, unsent[p.Session].err))
		}
	}
	return c.pauseRows(c.state(), agents, unsure(r, agents), !resume), continued
}

// ClosedPaused marks each paused agent a shutdown of every project ended, so
// that the restart after it asks the agent to continue: a step that closed,
// with the agent's conversation among its agents. The caller tells it only of
// such a shutdown's steps.
func (c *Core) ClosedPaused(closed Closed) {
	ended := map[revier.SessionID]bool{}
	for _, r := range closed {
		if r.Err != nil || r.Open || r.Action.Leaves() {
			continue
		}
		for _, a := range r.Agents {
			if a.State.Session != "" {
				ended[a.State.Session] = true
			}
		}
	}
	if len(ended) == 0 {
		return
	}
	c.updatePause(func(st *state.State) bool {
		changed := false
		for i := range st.Paused {
			if p := &st.Paused[i]; p.Asked && !p.Closed && ended[p.Session] {
				p.Closed, changed = true, true
			}
		}
		return changed
	})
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
// twenty of them one after another would take a minute. Each agent is read
// again first, and is typed into only while it is still in the state the
// prompt is for: the survey that chose it can be seconds old, and an agent
// that shows a dialog since would take the prompt's Enter as its answer. It
// returns what came of each prompt that failed. An agent seen still at rest
// after the text arrived (ErrStillIdle) is asked: the text is in its panel.
func (c *Core) ask(ctx context.Context, agents []pauseAgent, paused []state.Paused, text string) map[revier.SessionID]askResult {
	kind, want := "stop", func(s revier.Status) bool { return s == revier.StatusWorking }
	if text == ContinuePrompt {
		kind, want = "continue", atRest
	}
	var mu sync.Mutex
	failed := map[revier.SessionID]askResult{}
	var wg sync.WaitGroup
	for _, p := range paused {
		a, ok := holding(agents, p)
		if !ok {
			continue
		}
		wg.Go(func() {
			err := c.askOne(ctx, a.agent, text, want)
			still := errors.Is(err, ErrStillIdle)
			if still {
				err = nil
			}
			// One "pause prompt" per prompt asked for, with project, panel,
			// session, kind (stop or continue), err, empty when the text
			// reached the agent, and still_idle, an agent still at rest after
			// it arrived. INFO for a prompt that reached the agent, or that
			// was not typed because the agent moved on or the pause ended;
			// ERROR for one that failed.
			level := slog.LevelInfo
			if err != nil && !errors.Is(err, errMovedOn) && !errors.Is(err, context.Canceled) {
				level = slog.LevelError
			}
			slog.Log(ctx, level, "pause prompt", "project", p.Project, "panel", a.agent.Panel.ID, "session", p.Session, "kind", kind, "err", errText(err), "still_idle", still)
			if err != nil {
				mu.Lock()
				failed[p.Session] = askResult{err: err.Error(), typed: errors.Is(err, errUnsubmitted)}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return failed
}

// askOne reads the agent again and prompts it while its status is one want
// takes.
func (c *Core) askOne(ctx context.Context, a Agent, text string, want func(revier.Status) bool) error {
	now, err := c.reread(ctx, a)
	if err != nil {
		return err
	}
	if !want(now.Status) {
		return fmt.Errorf("%w: it is %s now, so nothing was typed", errMovedOn, now.Status)
	}
	a.State = now
	_, err = c.Prompt(ctx, a, text, c.PollOf(a))
	return err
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
	agents := c.pauseAgents(r)
	return c.pauseRows(c.state(), agents, unsure(r, agents), true)
}

// pauseRows are a row for each paused agent and, with outside, one for each
// working or blocked agent outside the pause, by project and address. unsure
// is a survey that may have missed an agent, where a paused agent it does not
// find may still work. A busy agent that holds a paused conversation in a
// second panel, beside the one the pause follows, is outside it: the pause
// cannot ask it, and it holds a shutdown back.
func (c *Core) pauseRows(st *state.State, agents []pauseAgent, unsure, outside bool) []PauseRow {
	var rows []PauseRow
	for _, p := range st.Paused {
		a, ok := holding(agents, p)
		switch {
		case ok:
			rows = append(rows, a.row(phaseOf(a, p), p.Err))
		case unsure:
			rows = append(rows, PauseRow{Project: p.Project, Harness: p.Harness, Session: p.Session, Phase: PauseUnknown,
				Err: "a host or probe did not answer, so whether it still works is not known"})
		default:
			rows = append(rows, PauseRow{Project: p.Project, Harness: p.Harness, Session: p.Session, Phase: PauseGone, Err: p.Err})
		}
	}
	for _, a := range agents {
		if !outside || !a.busy() {
			continue
		}
		i := slices.IndexFunc(st.Paused, a.of)
		switch {
		case i >= 0:
			if h, _ := holding(agents, st.Paused[i]); !h.is(a) {
				rows = append(rows, a.row(PauseSkipped, "another panel holds its conversation in the pause, so revier cannot ask it"))
			}
		case a.skipReason() != "":
			rows = append(rows, a.row(PauseSkipped, a.skipReason()))
		default:
			rows = append(rows, a.row(PauseNotAsked, ""))
		}
	}
	slices.SortStableFunc(rows, func(x, y PauseRow) int {
		return cmp.Or(cmp.Compare(x.Project, y.Project), cmp.Compare(x.Address, y.Address))
	})
	return rows
}

// phaseOf is where the agent holding a paused conversation stands.
func phaseOf(a pauseAgent, p state.Paused) PausePhase {
	if !a.same(p) && a.busy() {
		return PauseNotAsked
	}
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
