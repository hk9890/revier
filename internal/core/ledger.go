package core

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// Ledger is where the core keeps what it learned at runtime and what it did:
// the one way state reaches the core, and the one way out. It is storage. The
// rules - what a launch records, what a landing consumes, what a survey settles
// - are the core's and internal/state's, so a second ledger cannot hold a
// second form of one. A method for each rule would make every fake write the
// rule again. Two rules of the files themselves are the ledger's: Saw writes
// only what changed since the last survey, and Sessions only a conversation
// not yet recorded that day (internal/record, internal/events). A fake keeps
// each call as it came.
type Ledger interface {
	// State is the state as it is now, and never nil; a store that cannot be
	// read is the state it held last, or an empty one. It is a copy of the
	// caller's own: Settle changes the one it reads, and that must not reach
	// the store.
	State() *state.State
	// Update applies a change under the store's lock and returns the state
	// after it. apply reports whether it changed anything.
	Update(apply func(*state.State) bool) *state.State
	// HoldPress waits for the project's press lock and returns its release,
	// and whether another press held it first. One press that can launch
	// holds it from its listing through the write of what it did. It fails only
	// when ctx ends first.
	HoldPress(ctx context.Context, p revier.ProjectName) (release func(), waited bool, err error)
	// TryTabClose takes the project's tab close lock without a wait, and
	// reports false when another close of a tab of the project holds it.
	TryTabClose(p revier.ProjectName) (release func(), ok bool)
	// Record appends one event.
	Record(e revier.Event)
	// Note appends one line to the state record: what an operation did,
	// failed or not, or what a save saw. A line with no By is one an
	// operation did.
	Note(l record.Line)
	// Saw records what a surface's survey saw of each scope in the state
	// record: the difference from the last survey of that scope, a
	// snapshot, or nothing.
	Saw(seen ...record.Seen)
	// Sessions records the conversation each surveyed agent holds, as
	// events: each conversation once a day.
	Sessions(views []revier.ProjectView)
	PopupMarks
}

// PopupMarks is the part of a ledger that keeps the mark of a press that raised the
// popup from minimized, until the popup's surface takes it at the focus the
// raise gives it. The mark is on the raise's path, so it
// is kept apart from the state, whose save is made to last.
type PopupMarks interface {
	MarkPopupHidden() error
	// TakePopupHidden reports whether the mark was there, and removes it.
	TakePopupHidden() bool
}

// state is the state an operation starts from. Each operation reads it once,
// so one operation never sees two states. A core with no ledger remembers
// nothing: every state is empty, and a write is dropped.
func (c *Core) state() *state.State {
	if c.Ledger == nil {
		return &state.State{}
	}
	return c.Ledger.State()
}

func (c *Core) update(apply func(*state.State)) {
	if c.Ledger == nil {
		return
	}
	c.Ledger.Update(func(st *state.State) bool {
		apply(st)
		return true
	})
}

func (c *Core) record(e revier.Event) {
	if c.Ledger != nil {
		c.Ledger.Record(e)
	}
}

func (c *Core) note(l record.Line) {
	if c.Ledger != nil {
		c.Ledger.Note(l)
	}
}

// ActivateAgentWaiting is one press of an agent: the agent is brought to the
// front, unless the project is a link whose workspace is still coming up from
// an earlier press. Only the current project is written to state, as
// FocusAgent makes the agent's project the current one: an agent is focused
// where the survey saw it, and a workspace still coming up is left to the
// press that launched it.
func (c *Core) ActivateAgentWaiting(ctx context.Context, p Project, a revier.AgentView) (Result, error) {
	if home, ok := p.Home(); ok && p.Remote != nil {
		st := c.state()
		pending := st.Pending(p.Name, home.Name, time.Now())
		if coming, err := c.comingUp(ctx, p, home.Name, st.Bound[p.Name], pending); err != nil || coming {
			return Result{Target: home.Name, ComingUp: coming}, err
		}
	}
	return c.goAgent(ctx, p, a)
}

// Settle is what a survey settles in state, under one write: refs to windows
// the listing no longer holds are pruned; the window that appeared since the
// previous listing is claimed for the last launch (claim-on-appear); a
// launch past its window expires, into the late launches when it is a
// target's; a late launch is bound to the window it awaits, or ends past
// LateWindow. It returns the state after it.
//
// A ref written since the survey started is to a window the listing may have
// missed, and is kept. A launch written since now was read is kept too:
// another process writes one while this waits for the lock, and it is not
// past its window. The previous listing is the core's own, of the last
// report it settled: with none no window is new, so the first settle of a
// process claims nothing and expires nothing of the launch on record; a late
// launch needs no previous listing, as its window need not be new. The lock
// is taken only when there is something to settle, since `revier list`
// settles on every refresh of a surface that links to this machine.
func (c *Core) Settle(r Report, projects []Project, now time.Time) *state.State {
	prev, surveyed := c.lastWindows(r, projects)
	st := c.state()
	// The first pass only asks whether there is something to settle, on a
	// copy nobody keeps, so it says nothing: the pass under the lock does.
	quiet := func(string, ...any) {}
	if c.Ledger == nil || !c.settle(st, r, prev, surveyed, projects, now, quiet) {
		return st
	}
	return c.Ledger.Update(func(st *state.State) bool {
		return c.settle(st, r, prev, surveyed, projects, now, slog.Info)
	})
}

// lastWindows is the window host's listing of the last report settled, and
// whether there was one; r's listing takes its place, and projects the place
// of the projects settled. A report the window host is missing from leaves
// the listing as it was: a missing listing is not an empty one, and the next
// settle would take every window as new and claim one of them.
func (c *Core) lastWindows(r Report, projects []Project) ([]revier.Instance, bool) {
	c.seenMu.Lock()
	defer c.seenMu.Unlock()
	c.settled = projects
	prev, surveyed := c.windows, c.listedWindows
	if c.Window == nil || slices.Contains(r.Hosts, c.Window.Name()) {
		c.windows, c.listedWindows = r.Windows, true
	}
	return prev, surveyed
}

// settledProjects is the projects of the last report settled, or nil before
// the first.
func (c *Core) settledProjects() []Project {
	c.seenMu.Lock()
	defer c.seenMu.Unlock()
	return c.settled
}

// LogReplacedLaunch writes the line of a launch still pending that the launch
// of p's target t, at at, replaced. A target's launch is set aside as late,
// and its window is still bound when it comes; an action's is lost, because
// the one launch on record is the only one a window is attached for.
//
// The line is "claim: launch set aside" for a target's launch, kept until
// LateWindow after launched_at, and "claim: launch replaced" for an action's.
// project, target and launched_at are the replaced launch's, by_project and
// by_target the new one's, and age_ms is
// the replaced launch's age at at. A target's launch past BindWindow, still
// kept, that another replaces before a settle set it aside is set aside with no
// line: Launched returns only a launch still pending.
func LogReplacedLaunch(replaced *state.Launch, p revier.ProjectName, t revier.TargetName, at time.Time) {
	if replaced == nil {
		return
	}
	msg := "claim: launch replaced"
	if replaced.Target != "" {
		msg = "claim: launch set aside"
	}
	slog.Info(msg, "project", replaced.Project, "target", replaced.Target, "launched_at", replaced.At,
		"by_project", p, "by_target", t, "age_ms", at.Sub(replaced.At).Milliseconds())
}

// settle is one pass of Settle over st. say takes the log line of a dropped
// binding, of a claim or of an expiry.
func (c *Core) settle(st *state.State, r Report, prev []revier.Instance, surveyed bool, projects []Project, now time.Time, say func(msg string, args ...any)) bool {
	dropped := st.Prune(r.Hosts, r.Instances, r.before)
	for _, d := range dropped {
		// Logs "binding dropped" for each ref the survey found gone, with
		// project, target and ref (state.Dropped).
		say("binding dropped", "project", d.Project, "target", d.Target, "ref", d.Ref)
	}
	changed := c.claimLate(st, r, projects, now, say) || len(dropped) > 0
	l := st.Launch
	if !surveyed || l == nil {
		return changed
	}
	p, ok := ProjectNamed(projects, l.Project)
	if !ok {
		return changed
	}
	if ref, ok := c.claim(prev, r.Windows, p, st, now, projects); ok {
		// Logs "claim" with project, target and ref. An empty target is an
		// action's launch, whose window is attached; else the window is bound.
		// The first settle of a process claims nothing (Settle), so only the TUI
		// writes this line.
		say("claim", "project", p.Name, "target", l.Target, "ref", ref)
		// An attachment records the terminal inside the window as well; a
		// binding is of the window itself.
		refs := []revier.TargetRef{ref}
		if l.Target == "" {
			refs = c.attachment(r.Instances, ref)
		}
		st.Claim(l.Target, refs...)
		return true
	}
	if !l.Pending(now) {
		if l.Target != "" && l.Kept(now) {
			// A target's launch past BindWindow with no window, and still
			// kept: logs "claim: launch set aside" as LogReplacedLaunch
			// describes, with no by_project or by_target.
			say("claim: launch set aside", "project", p.Name, "target", l.Target, "launched_at", l.At, "age_ms", now.Sub(l.At).Milliseconds())
			st.SetAside(*l)
		} else {
			// An action's launch past ClaimWindow, or a target's launch past
			// LateWindow, ends here with no window claimed. The line carries
			// project, target (empty for an action) and launched_at.
			say("claim: launch expired with no window claimed", "project", p.Name, "target", l.Target, "launched_at", l.At)
		}
		st.Launch = nil
		return true
	}
	return changed
}

// claim finds the window that is new since the previous survey and belongs to
// st's launch, which is of the project p. For a target's launch it is
// a binding: the window the target's rule accepts by class, which the
// activation may have missed because the window took longer than its wait.
// For an action's launch, which has no target, it is an attachment: a window
// no declared target of any project matches, since a declared one is reached
// by its key already. Either way it claims nothing rather than the wrong
// thing: nothing outside the window after the launch, nothing another
// project's binding or attachment holds, for an action nothing a binding of
// its own project holds, and nothing when more than one
// candidate appeared at once. A restore launches one step after another, so
// the window an earlier step bound can still be new to this survey.
func (c *Core) claim(before, after []revier.Instance, p Project, st *state.State, now time.Time, projects []Project) (revier.TargetRef, bool) {
	l := st.Launch
	// A launch stamped after now was written after the listing was taken, so
	// no window in the listing is its.
	if !l.Pending(now) || l.At.After(now) {
		return revier.TargetRef{}, false
	}
	seen := map[string]bool{}
	for _, inst := range before {
		seen[key(inst.Ref)] = true
	}
	var candidates []revier.Instance
	for _, inst := range after {
		if !seen[key(inst.Ref)] && !st.HeldByAnother(p.Name, inst.Ref) && c.candidate(inst, p, l.Target, st, now, projects) {
			candidates = append(candidates, inst)
		}
	}
	if len(candidates) != 1 {
		return revier.TargetRef{}, false
	}
	return candidates[0].Ref, true
}

// candidate reports whether inst may be the window of p's launch of target,
// or of p's action when target is empty. A target's launch takes by class no
// window of a class another target's late launch awaits.
// An action's launch takes no window of such a class at all. A target's
// launch takes by class no window that any binding or attachment holds: a
// late launch's claim may have bound it to another target of p. An action's
// launch takes no window a binding of p holds either: a launch's bind takes
// its window by class, before the title its rule matches has settled. A
// window p attached by hand before the survey is still the action's.
func (c *Core) candidate(inst revier.Instance, p Project, target revier.TargetName, st *state.State, now time.Time, projects []Project) bool {
	if target == "" {
		return !c.declared(inst, projects) && !boundTo(st, p.Name, inst.Ref) && !awaitedElsewhere(st, p.Name, target, inst, now, projects)
	}
	i, ok := p.index(target)
	if !ok || p.Targets[i].Window == nil {
		return false
	}
	return p.compiled[i].window.Matches(inst) ||
		(c.classOK(p, i, inst) && !st.Held(inst.Ref) && !awaitedElsewhere(st, p.Name, target, inst, now, projects))
}

// boundTo reports whether a binding of the project p holds ref.
func boundTo(st *state.State, p revier.ProjectName, ref revier.TargetRef) bool {
	for _, bound := range st.Bound[p] {
		if key(bound) == key(ref) {
			return true
		}
	}
	return false
}

// awaitedElsewhere reports whether a launch of a target other than p's t
// awaits a window of w's class: the launch on record while it is pending, or
// a late launch while it is kept and is of a window target of projects. A
// late launch of a project or target projects lacks is never bound here, so
// it holds back nothing; with no projects, as in a process that has not
// settled, every late launch counts. A launch whose rule has no class awaits
// no class: it would hold back every window of every class.
func awaitedElsewhere(st *state.State, p revier.ProjectName, t revier.TargetName, w revier.Instance, now time.Time, projects []Project) bool {
	if l := st.Launch; l.Pending(now) && awaitsClass(*l, p, t, w) {
		return true
	}
	for _, l := range st.Late {
		if l.Kept(now) && (projects == nil || Bindable(projects, l)) && awaitsClass(l, p, t, w) {
			return true
		}
	}
	return false
}

func awaitsClass(l state.Launch, p revier.ProjectName, t revier.TargetName, w revier.Instance) bool {
	if l.Class == "" || (l.Project == p && l.Target == t) {
		return false
	}
	m, ok := classMatch(l.Class)
	return ok && m.Matches(w)
}

// classMatches is each launch's class pattern compiled, by pattern: the
// patterns are the configuration's, few, and asked of every new window.
var classMatches sync.Map

func classMatch(pattern string) (revier.CompiledMatch, bool) {
	if m, ok := classMatches.Load(pattern); ok {
		return m.(revier.CompiledMatch), true
	}
	m, err := revier.Match{Class: pattern}.Compile()
	if err != nil {
		return revier.CompiledMatch{}, false
	}
	classMatches.Store(pattern, m)
	return m, true
}

// Bindable reports whether the late launch l is of a window target of one
// of projects: one whose window this process can bind.
func Bindable(projects []Project, l state.Launch) bool {
	p, ok := ProjectNamed(projects, l.Project)
	if !ok {
		return false
	}
	i, ok := p.index(l.Target)
	return ok && p.Targets[i].Window != nil
}

// declared reports whether any project's rule matches the instance: it is
// then a declared target, not a stray. A runtime rule counts as well as a
// window rule: a terminal's OS window carries the title its runtime rule
// matches, and the window host lists it.
func (c *Core) declared(inst revier.Instance, projects []Project) bool {
	for _, p := range projects {
		for i, t := range p.Targets {
			if t.Window != nil && p.compiled[i].window.Matches(inst) {
				return true
			}
			if t.Runtime != nil && p.compiled[i].runtime.Matches(inst) {
				return true
			}
		}
	}
	return false
}

// claimLate ends each late launch past LateWindow, then binds each one that
// awaits exactly one window of the window host's listing. No two late
// launches await one window: a window either awaits is matched by no other
// target's rule, and a launch ends the late one of its own target. It needs
// no previous listing: a late launch's window may have been listed for
// minutes, under a title its rule came to match only now. `revier list`
// logs only WARN and ERROR, so its expiries and binds write no line. A rule of
// another target that also matches a window stops this bind, and the launch
// then ends at LateWindow unless that target takes the window. Holding the
// window back for the launch would make claim and bind read every late
// launch's rendered rule.
func (c *Core) claimLate(st *state.State, r Report, projects []Project, now time.Time, say func(msg string, args ...any)) bool {
	n := len(st.Late)
	st.Late = slices.DeleteFunc(st.Late, func(l state.Launch) bool {
		if l.Kept(now) {
			return false
		}
		// Logs "claim: late launch expired with no window bound" with
		// project, target and launched_at: the late launch reached LateWindow
		// with no window bound. Its window never came, or no settle found the
		// one window it awaits (awaits).
		say("claim: late launch expired with no window bound", "project", l.Project, "target", l.Target, "launched_at", l.At)
		return true
	})
	changed := len(st.Late) < n
	if len(st.Late) == 0 || c.Window == nil || !slices.Contains(r.Hosts, c.Window.Name()) {
		return changed
	}
	// Backwards, so that a claim, which removes its launch, moves none of
	// the launches still to be asked.
	for i := len(st.Late) - 1; i >= 0; i-- {
		l := st.Late[i]
		// A launch stamped after now was written after the listing was
		// taken, so no window in the listing is its.
		if l.At.After(now) {
			continue
		}
		var awaited []revier.TargetRef
		for _, w := range r.Windows {
			if c.awaits(l, w, st, projects) {
				awaited = append(awaited, w.Ref)
			}
		}
		if len(awaited) != 1 {
			continue
		}
		// The line carries project, target, ref and age_ms, the time since
		// the launch: a late launch's window can come minutes after it
		// (decisions/0208). Any process that settles can bind one.
		say("claim: late launch bound", "project", l.Project, "target", l.Target, "ref", awaited[0], "age_ms", now.Sub(l.At).Milliseconds())
		st.ClaimLate(i, awaited[0])
		changed = true
	}
	return changed
}

// awaits reports whether w is the window the late launch l awaits: its
// target's full window rule matches it, no binding or attachment holds it,
// and no other target's window rule matches it. Its own rule is asked first,
// so the rules of every project are asked only of the few windows it takes.
func (c *Core) awaits(l state.Launch, w revier.Instance, st *state.State, projects []Project) bool {
	p, ok := ProjectNamed(projects, l.Project)
	if !ok {
		return false
	}
	i, ok := p.index(l.Target)
	if !ok || p.Targets[i].Window == nil || !p.compiled[i].window.Matches(w) || st.Held(w.Ref) {
		return false
	}
	for _, q := range projects {
		for j, t := range q.Targets {
			if t.Window != nil && (q.Name != p.Name || j != i) && q.compiled[j].window.Matches(w) {
				return false
			}
		}
	}
	return true
}
