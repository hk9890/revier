package app

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// CloseRequest is a close of what a plan names, as either surface asks for
// it: a shutdown of every project or of one, or the close of one agent or of
// one tab.
type CloseRequest struct {
	Core      *core.Core
	StateRoot string
	Plan      []core.CloseStep
	// Projects are what the recheck surveys, as core.ShutdownOpts says.
	Projects []core.Project
	// Project is the one project the plan closes, and empty for every
	// project.
	Project revier.ProjectName
	Scope   core.ShutdownScope
	// Force closes a step whose agent is busy.
	Force bool
	// Save saves the session the close ends, when it changed.
	Save bool
	Wait time.Duration
	// Progress, when set, is told of each phase and step, as
	// core.ShutdownOpts says.
	Progress func(core.Progress)
	// Saved, when set, is told what the save came to once it is made and
	// before the first close.
	Saved func(Saved)
	// Record is the caller's handle on the record of a full shutdown, which
	// it abandons when it quits before Close returns. Close alone decides
	// whether it is written, and makes its own when the caller holds none.
	Record *ShutdownRecord
}

// Saved is what the save before a close came to: the session that holds what
// is open, zero when nothing was, whether this save wrote it, and what the
// save could not record.
type Saved struct {
	Session session.Session
	New     bool
	Gaps    core.SessionGaps
}

// CloseResult is what a close came to. Refused is the plan as the recheck
// read it when an agent turned busy since the plan was made; nothing closed
// then. Save is nil when no save ran. Recorded is a full shutdown the state
// now holds, as ShutdownRecord.Recorded says.
type CloseResult struct {
	Closed   core.Closed
	Refused  []core.CloseStep
	Save     *Saved
	Recorded bool
}

// Close closes the plan as core.Shutdown does, for both surfaces. A close of
// every project saves as a shutdown, and one of a single project as that
// project's close. The save runs after the busy guard, so a close the guard
// refuses saves nothing either. A refusal is returned as
// core.ErrAgentBusy, with the rechecked plan in Refused.
//
// A full shutdown, of every project, all of each, is recorded in the state
// with the session it saved, so the next surface offers to restore what it
// closed. The record is written once the save is made and before the
// first close, because the close may end the caller's own terminal last. A
// close the busy guard refuses, or whose save fails, records nothing, and
// neither does one cancelled before the record is written: the cancel stops
// it before its first step. A record whose write did not reach the state does
// not stop the close; the shutdown is then not on record. A close cancelled
// on its walk takes the record back as ShutdownRecord says. So does a close
// that left a step open, found a second workspace its plan did not name, or
// could not check for one: the next surface must not offer a restore over what
// still runs.
//
// A workspace an agent started is not the person's open (decisions/0234). One
// that stays open, or that the check finds, takes nothing back. A full shutdown that closes nothing
// else keeps the earlier end on record (endOnRecord) when that one has a session
// to restore, and saves as a project's close, which a plain restore steps over.
func Close(ctx context.Context, req CloseRequest) (CloseResult, error) {
	c := req.Core
	var res CloseResult
	record := req.Record
	switch {
	case req.Project != "" || req.Scope != core.ShutdownAll:
		record = nil
	case record == nil:
		record = NewShutdownRecord(c, req.StateRoot)
	}
	// A save that writes a session logs this reason in the by field of its
	// "session saved" line: "shutdown" for every project, "project-closed" for
	// one, and for a full shutdown that keeps the record of an earlier end.
	reason := session.ReasonShutdown
	if req.Project != "" {
		reason = session.ReasonProjectClosed
	}
	opts := core.ShutdownOpts{Force: req.Force, Projects: req.Projects, Progress: req.Progress}
	if record != nil {
		record.start(len(req.Plan))
		opts.Progress = func(p core.Progress) {
			if p.Phase == core.PhaseClose && !p.Done {
				record.reach()
			}
			if p.Phase == core.PhaseWait {
				record.awaitCheck(true)
			}
			if req.Progress != nil {
				req.Progress(p)
			}
		}
	}
	if req.Save || record != nil {
		opts.Before = func(saving context.Context, now core.Report) error {
			var id string
			reason, keeps := reason, record != nil && onlyUnreached(c.Ledger.State(), req.Plan, now.Instances)
			if keeps {
				reason = session.ReasonProjectClosed
			}
			if req.Save {
				stored, saved, gaps, err := SaveChanged(saving, c, req.StateRoot, now, reason, time.Now())
				if err != nil {
					return err
				}
				res.Save = &Saved{Session: stored, New: saved, Gaps: gaps}
				if req.Saved != nil {
					req.Saved(*res.Save)
				}
				id = stored.ID
			}
			// A cancel that came during the save leaves the save made and
			// writes no record. The walk reads the cancel before its first
			// step, so nothing closes.
			if record != nil {
				record.write(ctx, id, keeps)
			}
			return nil
		}
	}
	closed, err := c.Shutdown(ctx, req.Plan, req.Wait, opts)
	if record != nil {
		record.awaitCheck(false)
		if errors.Is(ctx.Err(), context.Canceled) {
			record.takeBack()
		}
		st := c.Ledger.State()
		if slices.ContainsFunc(closed, func(r core.CloseResult) bool {
			_, unreached := st.UnreachedSince(r.Ref)
			return !unreached && (r.Err != nil || r.Open || r.Action.Leaves())
		}) {
			record.withdraw()
		}
	}
	res.Closed = closed
	var refused *core.BusyRefusal
	if errors.As(err, &refused) {
		res.Refused = refused.Plan
	}
	res.Recorded = record != nil && record.Recorded()
	return res, err
}

// endOnRecord is the end the next surface offers to restore, a full shutdown or
// an end set aside: when it was, zero with none, and the session it offers.
func endOnRecord(st *state.State) (at time.Time, sessionID string) {
	switch {
	case st.ShutDown != nil:
		return st.ShutDown.At, st.ShutDown.Session
	case st.Unclean != nil:
		return st.Unclean.At, st.Unclean.Session
	}
	return time.Time{}, ""
}

// onlyUnreached reports an end on record whose restore is still to be offered
// over plan: agents started since all of plan that instances still list.
func onlyUnreached(st *state.State, plan []core.CloseStep, instances []revier.Instance) bool {
	_, offered := endOnRecord(st)
	return offered != "" && !slices.ContainsFunc(plan, func(s core.CloseStep) bool {
		_, unreached := st.UnreachedSince(s.Ref)
		return !unreached && slices.ContainsFunc(instances, func(in revier.Instance) bool {
			return in.Ref.Host == s.Ref.Host && in.Ref.ID == s.Ref.ID
		})
	})
}

// OfferStands reports an end on record that what r found open does not replace:
// no more than agents started since (decisions/0234).
func OfferStands(c *core.Core, r core.Report) bool {
	return onlyUnreached(c.Ledger.State(), c.ShutdownPlan(r, "", core.ShutdownAll), r.Instances)
}

// ShutdownRecord is one full shutdown's entry in the state: whether this
// shutdown wrote it, and how many of its steps the walk has reached. It alone
// decides whether a cancelled shutdown takes its record back, for the walk's
// own end and for a surface that quits before the walk returns.
//
// A cancel takes the record back only when this shutdown wrote it and the
// walk left a step not reached: what it did not reach is still open. A cancel
// that came before the record was written takes nothing back, so an earlier
// shutdown's record stays. One that came during the last step keeps the
// record when every step then went, and when the second ctrl+c ends that step
// as it hangs. A surface that quits from the wait on, before the check for a
// second workspace ended, withdraws the record: nothing checked. A step is
// reached as the core starts it, not as it ends: the count is the core's, read
// as it reports each step, not a surface's reading of those reports, which
// lags the walk.
type ShutdownRecord struct {
	c       *core.Core
	root    string // the state root, whose record of what was last seen the shutdown ends
	mu      sync.Mutex
	at      time.Time // when this shutdown wrote its record, which the state may not hold; zero when it holds none
	earlier bool      // at is of an earlier end's record, which this one keeps and never ends
	started bool      // Close runs a full shutdown on this record
	steps   int
	reached int
	// checking is the time from the wait through the check for a second
	// workspace, which a surface that quits then leaves unmade.
	checking bool
}

// NewShutdownRecord is the record of a full shutdown about to run, under the
// state root stateRoot.
func NewShutdownRecord(c *core.Core, stateRoot string) *ShutdownRecord {
	return &ShutdownRecord{c: c, root: stateRoot}
}

// Abandon is the end of a cancelled shutdown whose surface quits before the
// walk returns, on the second ctrl+c: the record is taken back as the walk
// would have taken it back on its cancel, and withdrawn when the check for a
// second workspace has not ended. The first ctrl+c cancelled the walk, so the
// walk writes no record after this.
//
// A surface holds a record for every close it runs, and Close starts only a
// full shutdown's. A record no shutdown started returns at once, without the
// state's lock, which another process can hold: the surface that quits has
// nothing to take back. One that started can still be on its write, so it
// waits for the lock.
func (r *ShutdownRecord) Abandon() {
	r.mu.Lock()
	started, checking := r.started, r.checking
	r.mu.Unlock()
	switch {
	case checking:
		r.withdraw()
	case started:
		r.takeBack()
	}
}

// Recorded reports whether the shutdown is on record: written by it, not
// taken back, and held by the state now. The ledger does not report a write
// that failed, and an open since ends the record, so the
// state is read: the surface that quits on a recorded shutdown stays when the
// state does not hold it, since its next start would not offer this one.
func (r *ShutdownRecord) Recorded() bool {
	r.mu.Lock()
	at := r.at
	r.mu.Unlock()
	if at.IsZero() {
		return false
	}
	onRecord, _ := endOnRecord(r.c.Ledger.State())
	return onRecord.Equal(at)
}

func (r *ShutdownRecord) start(steps int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.started, r.steps = true, steps
}

func (r *ShutdownRecord) awaitCheck(checking bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checking = checking
}

func (r *ShutdownRecord) reach() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reached++
}

// write records the shutdown unless ctx was cancelled. With keeps, the earlier
// record in the state stands for it. The cancel is read under the state's
// lock, so a surface that takes the record back after its
// cancel is never followed by this write. A recorded shutdown removes what a
// surface last saw: the end is a clean one, and a file left from before it
// would read as an end with no shutdown once the record ends. A record that did
// not reach the state leaves that file: the next start finds no shutdown on
// record and offers it. A file that is there and could not be removed logs a
// WARN "session seen" with err and path, the same msg that tui/seen.go logs for
// a write that failed.
func (r *ShutdownRecord) write(ctx context.Context, sessionID string, keeps bool) {
	at := time.Now().Round(0)
	r.c.Ledger.Update(func(st *state.State) bool {
		if ctx.Err() != nil {
			return false
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		earlier, _ := endOnRecord(st)
		if r.earlier = keeps && !earlier.IsZero(); r.earlier {
			r.at = earlier
			return false
		}
		st.MarkShutDown(at, sessionID)
		r.at = at
		return true
	})
	if !r.Recorded() {
		return
	}
	if err := session.DropSeen(r.root); err != nil && !errors.Is(err, session.ErrNoSession) {
		slog.Warn("session seen", "err", err, "path", session.SeenPath(r.root))
	}
}

// takeBack ends the record this shutdown wrote when its walk left a step not
// reached.
func (r *ShutdownRecord) takeBack() {
	r.end(func() bool { return r.reached < r.steps })
}

// withdraw ends the record this shutdown wrote, however far its walk came: a
// step did not close, a second workspace is still open that no step named, or no
// check ruled one out.
func (r *ShutdownRecord) withdraw() {
	r.end(func() bool { return true })
}

// end clears this shutdown's record when applies, read under the record's
// lock, says so. A record written since by another shutdown is not this one's.
func (r *ShutdownRecord) end(applies func() bool) {
	r.c.Ledger.Update(func(st *state.State) bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		if at, _ := endOnRecord(st); r.at.IsZero() || !applies() || !at.Equal(r.at) {
			return false
		}
		r.at = time.Time{}
		return !r.earlier && st.ClearShutDown()
	})
}

// ClearShutDown ends the full shutdown on record, and an end with no
// shutdown that the start dialog set aside: a restore started, or the start
// dialog started fresh.
func ClearShutDown(c *core.Core) {
	c.Ledger.Update(func(st *state.State) bool { return st.ClearShutDown() })
}
