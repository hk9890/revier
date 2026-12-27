package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// RestoreResult is one step of a restore and what came of it. Ref is zero for
// a step that launched nothing, and for a launch whose window is not up yet.
type RestoreResult struct {
	RestoreStep
	Ref    revier.TargetRef
	Agents []AgentOutcome
	// As is, parallel to Agents, the named agent each agent recorded with no
	// name came back as, or would: empty for every other agent.
	As []string
	// AgentErr is why an agent tab failed to open in a workspace that did.
	AgentErr error
	Err      error
	// dry is a step planned and not walked: its agents are what a launch
	// would do with them.
	dry bool
}

// Planned reports a step from RestorePreview: planned, and not walked.
func (r RestoreResult) Planned() bool { return r.dry }

// Note is what a restore says about the step: why it was stepped over, or
// what its launch did, or would do, with the agents it recorded.
func (r RestoreResult) Note() string {
	switch {
	case r.Action == RestoreRunning:
		return AgentsNote(r.Action.String(), r.Agents, r.Resumes, nil)
	case r.Action != RestoreLaunch:
		return r.Action.String()
	case r.dry:
		return AgentsNote("would open", r.Agents, r.Resumes, nil)
	case r.Err != nil:
		return r.Err.Error()
	case r.Ref.IsZero():
		// A window that has not shown yet is not a target that came back.
		return AgentsNote("launched, not up yet", r.Agents, r.Resumes, r.AgentErr)
	}
	return AgentsNote("opened", r.Agents, r.Resumes, r.AgentErr)
}

// as is the named agent the recorded agent at i came back as, when it was
// recorded with no name.
func (r RestoreResult) as(i int) string {
	if i < len(r.As) {
		return r.As[i]
	}
	return ""
}

// outcome is what came of the recorded agent at i, "none" when nothing did.
func (r RestoreResult) outcome(i int) string {
	if i < len(r.Agents) {
		return r.Agents[i].String()
	}
	return "none"
}

// Restored is every step of one restore, in the order it walked them.
type Restored []RestoreResult

// Counts is how many launches opened, how many are not up yet, and how many
// failed. A step stepped over is none of them.
func (rs Restored) Counts() (opened, pending, failed int) {
	for _, r := range rs {
		switch {
		case r.Action != RestoreLaunch:
		case r.Err != nil:
			failed++
		case r.Ref.IsZero():
			pending++
		default:
			opened++
		}
	}
	return opened, pending, failed
}

// Skipped is how many targets the restore left out because it could not open
// them here, and how many agents it did not start in a target that opened.
func (rs Restored) Skipped() (targets, agents int) {
	for _, r := range rs {
		if r.Action.Skips() {
			targets++
		}
		for _, o := range r.Agents {
			if o.Skips() {
				agents++
			}
		}
	}
	return targets, agents
}

// RestorePreview is the plan with what each launch would do with its agents,
// for a dry run. It opens nothing and writes nothing.
func (c *Core) RestorePreview(s session.Session, r Report, projects []Project) Restored {
	var out Restored
	for _, step := range c.RestorePlan(s, r) {
		res := RestoreResult{RestoreStep: step, dry: true}
		if step.Action == RestoreRunning {
			res.Agents = notResumed(step, r)
		}
		if step.Action == RestoreLaunch {
			if p, ok := ProjectNamed(projects, step.Project); ok {
				res.Agents, res.As = c.wouldResume(p, step.Target, step.Resumes)
			} else {
				res.Action = RestoreNoProject
			}
		}
		out = append(out, res)
	}
	return out
}

// notResumed marks each recorded agent of a step whose target runs already
// that held a conversation no agent of the survey r holds: the restore leaves
// the target as it is, and does not resume it. Where r does not know the
// conversation of every agent of its harness in the target, one of them may hold
// it. An unfiled one never got a prompt, so nothing is lost with it. Every other
// agent has no outcome.
func notResumed(step RestoreStep, r Report) []AgentOutcome {
	at := instanceOf(step, r)
	unread := map[string]bool{}
	held := map[revier.SessionID]bool{}
	for _, v := range r.Views {
		for _, a := range v.Agents {
			held[a.State.Session] = true
			if a.State.Session == "" && key(a.Ref) == key(at) {
				unread[a.State.Harness] = true
			}
		}
	}
	outcomes := make([]AgentOutcome, len(step.Resumes))
	for i, a := range step.Resumes {
		if a.Session != "" && !a.Unfiled && !held[a.Session] {
			outcomes[i] = AgentNotResumed
			if at.IsZero() || unread[a.Harness] {
				outcomes[i] = AgentMayRun
			}
		}
	}
	return outcomes
}

// Restore opens what a saved session recorded, and ends on the project the
// save was left on, so a restored desktop lands where the saved one was. back
// is why it could not return there. It returns only to a home the session
// recorded open or that runs now: the project last acted on may have been
// closed before the save, and a restore launches nothing its plan did not
// show.
//
// It walks the plan in file order and never in parallel: a launch is bound to
// the window that appears after it, so two at once are two windows neither
// can be attributed to. One step's failure is not the restore's: the other
// workspaces still come back, and the one that did not is named.
//
// A caller that cancels stops the walk between two steps: the step that runs
// does not see the cancel and finishes, and the result holds the steps
// walked. A restore cancelled before its return home launches does not
// return, and back is ErrHomeCancelled; one cancelled during that launch lets
// it finish.
func (c *Core) Restore(ctx context.Context, s session.Session, r Report, projects []Project, opts RestoreOpts) (out Restored, back error) {
	// A restore logs "session restore" with id, name, saved_at and dry_run,
	// then "restore step" per step with project, target, action and dry_run,
	// written before the launch, and "restore agent" per recorded agent of a
	// launch, and per agent of a running target that was not resumed or may
	// run, with project, target, dry_run, harness, agent, as, session, dir and
	// outcome. as is RestoreResult.As, empty for every other agent. The state
	// record's "restore step" line carries the same as for each of its agents.
	// It ends with "session restored" with id and the counts opened, pending
	// and failed. A WARN "restore step" with err "planned project not loaded"
	// is a launch whose project no file loads now. showRunning logs what it
	// could not show.
	slog.Info("session restore", "id", s.ID, "name", s.Name, "saved_at", s.At, "dry_run", false)
	plan := c.RestorePlan(s, r)
	// Each step, and the launch that returns home, runs on a context the
	// cancel does not reach, with its own deadline; the cancel is read
	// between two steps.
	walking := context.WithoutCancel(ctx)
	for i, step := range plan {
		if ctx.Err() != nil {
			break
		}
		res := RestoreResult{RestoreStep: step}
		p, loaded := ProjectNamed(projects, step.Project)
		// The plan was built from a survey of these projects, so a project it
		// knew cannot be missing here. Reported rather than asserted.
		if step.Action == RestoreLaunch && !loaded {
			slog.Warn("restore step", "project", step.Project, "target", step.Target, "err", "planned project not loaded")
			res.Action = RestoreNoProject
		}
		// Logged before the launch, so a step that hangs on its window is
		// the last one the log names.
		logStep(res.RestoreStep, false)
		opts.report(Progress{Phase: PhaseLaunch, N: i + 1, Of: len(plan), Label: string(step.Target), Restored: res})
		now := r
		if res.Action == RestoreLaunch {
			res = c.restoreLaunch(walking, p, step, false)
			if res.Action == RestoreLaunch {
				logAgents(res)
				c.note(stepLine(res))
			} else {
				// r is older than this workspace, so it holds none of its agents.
				surveying, stop := context.WithTimeout(walking, BindWait)
				now = c.Survey(surveying, projects)
				stop()
			}
		}
		if res.Action == RestoreRunning {
			res.Agents = notResumed(step, now)
			logAgents(res)
			c.showRunning(walking, p, step.Target)
		}
		out = append(out, res)
		opts.report(Progress{Phase: PhaseLaunch, N: i + 1, Of: len(plan), Label: string(step.Target), Done: true, Restored: res})
	}
	// A cancel by ctrl+c in the TUI or on revier session
	// restore logs "session restore cancelled" with id, walked and steps.
	// walked is equal to steps when the cancel came during the last step. The
	// "session restored" line still follows, with its counts.
	cancelled := ctx.Err() != nil
	if cancelled {
		slog.Info("session restore cancelled", "id", s.ID, "walked", len(out), "steps", len(plan))
	}
	if p, ok := ProjectNamed(projects, s.LeftOn()); ok {
		home, has := p.Home()
		// Whether home is there to return to is read on the caller's
		// context, so a cancel during that read cancels the return, and with
		// a deadline of its own, so a host that hangs on its listing costs
		// the restore its return and not the rest of the session.
		asking, stop := context.WithTimeout(ctx, BindWait)
		returns := has && !cancelled && c.returnable(asking, s, p, home.Name)
		stop()
		switch {
		case has && ctx.Err() != nil:
			back = ErrHomeCancelled
		case returns:
			opts.report(Progress{Phase: PhaseHome, Label: string(p.Name)})
			if res := c.restoreLaunch(walking, p, RestoreStep{Project: p.Name, Target: home.Name}, true); res.Err != nil {
				back = fmt.Errorf("could not return to %s: %w", s.Current, res.Err)
			}
		}
	}
	opened, pending, failed := out.Counts()
	slog.Info("session restored", "id", s.ID, "opened", opened, "pending", pending, "failed", failed)
	c.note(record.Line{
		Kind: record.KindSessionRestored, Saved: s.ID, Reason: s.Reason, Projects: s.Projects,
		Counts: map[string]int{"opened": opened, "pending": pending, "failed": failed, "cancelled": len(plan) - len(out)},
	}.Failed(back))
	return out, back
}

// showRunning has the view show the instance of a
// target the restore found running, as a press would: a view closed since
// the save comes back over the live terminals on the panel that had the
// focus last, else its own tab, and starts nothing. The window host does not
// raise it, as no step of a restore is raised. A tab's instance is the one it
// is inside. What fails is a WARN "restore: show a running target" with
// project, target and err: the runtime did not list, or the view's window
// did not open over it again, or that panel did not become current. For a
// tab, target is the target the tab is inside. The target runs, and the next
// press shows it. A workspace an agent started is reached once it shows.
func (c *Core) showRunning(ctx context.Context, p Project, name revier.TargetName) {
	if c.View == nil {
		return
	}
	i, ok := p.index(name)
	if !ok {
		return
	}
	if p.isTab(i) {
		name = p.Targets[i].Runtime.Inside
		if i, ok = p.index(name); !ok {
			return
		}
	}
	host, real, m, err := c.resolveAt(p, i)
	if err != nil || host.Name() != c.Runtime.Name() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*BindWait)
	defer cancel()
	// The runtime alone is listed: the instance is the runtime's, and the
	// view draws it from that listing.
	instances, err := c.Runtime.Instances(ctx)
	if err != nil {
		slog.Warn("restore: show a running target", "project", p.Name, "target", name, "err", err)
		return
	}
	inst, found := c.locate(snapshot{host.Name(): instances}, p, i, host, m, c.state().Bound[p.Name][name])
	if !found {
		return
	}
	recalled := c.recalled(ctx, inst.Ref)
	opened, err := c.View.Show(ctx, inst, true)
	if err == nil && opened {
		// The window opens again as a press opens it: on the panel it had
		// the focus on last, and where a launch's goes.
		_, err = c.shownAgain(ctx, inst, name, real.Place, recalled)
	}
	if err != nil {
		slog.Warn("restore: show a running target", "project", p.Name, "target", name, "err", err)
		return
	}
	c.update(func(st *state.State) { st.Shown(inst.Ref) })
}

// stepLine is the state record's line of one launch of a restore: where it
// landed, and what came of each agent it recorded.
func stepLine(r RestoreResult) record.Line {
	l := record.Line{Kind: record.KindRestoreStep, Project: r.Project, Target: r.Target, Host: r.Ref.Host, Ref: r.Ref.ID}.Failed(r.Err)
	for i, a := range r.Resumes {
		l.Agents = append(l.Agents, record.Outcome{Harness: a.Harness, Session: a.Session, Dir: a.Dir, Agent: a.Agent, As: r.as(i), Outcome: r.outcome(i)})
	}
	return l
}

// ErrHomeCancelled is the back of a restore cancelled before it returned
// home: the steps it walked stand, and it did not return.
var ErrHomeCancelled = errors.New("return home cancelled")

// RestoreOpts is what a restore needs beyond its session.
type RestoreOpts struct {
	// Progress, when set, is told of each step before and after it is
	// walked, and of the return home before it. It runs on the restore's own
	// goroutine and must not block: the walk waits for it.
	Progress func(Progress)
}

// report hands p to the caller's Progress, if it set one.
func (o RestoreOpts) report(p Progress) {
	if o.Progress != nil {
		o.Progress(p)
	}
}

// restoreLaunch is one step of a restore, walked by activateWaiting. It has
// the deadline a keypress and the bind after it have, so a host that never
// answers costs the restore one step and not the rest of the walk. raise is
// whether a window it binds or a terminal window it opens is raised: only the
// return home raises, so the desktop does not flip through every window a
// restore opens. A terminal a step opens is still focused,
// because that focus picks its current tab. A target something else opened
// since the plan was made is raised as it stands, and the result says it runs.
func (c *Core) restoreLaunch(ctx context.Context, p Project, step RestoreStep, raise bool) RestoreResult {
	ctx, cancel := context.WithTimeout(ctx, 2*BindWait)
	defer cancel()
	ref, res, err := c.activateWaiting(ctx, p, step.Target, step.Resumes, raise)
	if err == nil && !res.Launched && !res.ComingUp {
		step.Action = RestoreRunning
	}
	return RestoreResult{RestoreStep: step, Ref: ref, Agents: res.Agents, As: res.As, AgentErr: res.AgentErr, Err: err}
}

// ActivateWaiting is the whole run-or-raise for one target, and the one way
// to press a target: the press with the project's bindings from the ledger,
// then, for a detached launch, the wait that binds its window. The launch is
// recorded before the wait, so a press elsewhere during it does not launch
// again, and every ref it lands on is recorded after, so the next press finds
// the target by id whatever the application has done to its title since. A
// zero ref with no error is a target launched and not yet up, or a command
// target that ran (Result.Ran), whose run is recorded instead. The Result is
// returned also when the wait failed: the launch ran, and its agents came to
// Result.Agents.
//
// It is one press, and a press that ran or raised something is one EventGo of
// where it landed: the tab it made current, else the target. A press that
// opens a view's window again lands on the panel that had the focus last,
// which may be another tab's, and its EventGo names the target pressed. It is recorded
// here and not in goTo, which a toggle back and a tab each run twice, and not
// for a step of a restore, which opens what was open and is nobody's use of
// the project. Its time is the press's: the wait for a window comes after it,
// and a press made during that wait happened later.
func (c *Core) ActivateWaiting(ctx context.Context, p Project, name revier.TargetName, resumes []Resume) (revier.TargetRef, Result, error) {
	pressed := time.Now()
	ref, res, err := c.activateWaiting(ctx, p, name, resumes, true)
	landed := res.Target
	if res.Tab != "" {
		landed = res.Tab
	}
	if err == nil && !res.ComingUp {
		c.record(revier.Event{Time: pressed, Kind: revier.EventGo, Project: p.Name, Target: landed, Launched: res.Launched})
	}
	// The state record has the press failed or not, of the target it named
	// when it failed before it found one (decisions/0151).
	if landed == "" {
		landed = name
	}
	c.note(record.Line{Time: pressed, Kind: record.KindGo, Project: p.Name, Target: landed, Host: ref.Host, Ref: ref.ID, Launched: res.Launched}.Failed(err))
	return ref, res, err
}

func (c *Core) activateWaiting(ctx context.Context, p Project, name revier.TargetName, resumes []Resume, raise bool) (revier.TargetRef, Result, error) {
	res, err := c.activate(ctx, p, name, resumes)
	if res.Ran && err == nil {
		c.update(func(st *state.State) { st.RanCommand(p.Name, res.Target, res.Focused) })
	}
	ref := res.Ref
	if res.Opened && !ref.IsZero() && err == nil && raise {
		c.raiseNew(ctx, res)
	}
	if res.Launched && ref.IsZero() && err == nil {
		var inst revier.Instance
		var ok bool
		inst, ok, err = c.bindWindow(ctx, p, res.Target, res.Before, BindWait, raise)
		if ok {
			ref = inst.Ref
			c.update(func(st *state.State) { st.Landed(p.Name, res.Target, ref) })
		}
	}
	return ref, res, err
}

// LogRestore writes one line for a step, and, for a launch, one per recorded
// agent of it: the conversation and directory it was recorded with, and what
// the launch did with it. A launch that failed before it launched has no
// outcomes, and each of its agents is logged with outcome none.
func LogRestore(r RestoreResult) {
	logStep(r.RestoreStep, r.dry)
	logAgents(r)
}

// logStep and logAgents write the "restore step" and "restore agent" lines
// that Restore's comments describe.
func logStep(step RestoreStep, dry bool) {
	slog.Info("restore step", "project", step.Project, "target", step.Target, "action", step.Action.String(), "dry_run", dry)
}

// logAgents is LogRestore's agent lines. A step stepped over launches nothing,
// so only its agents with an outcome (notResumed) have a line.
func logAgents(r RestoreResult) {
	for i, a := range r.Resumes {
		if r.Action != RestoreLaunch && (i >= len(r.Agents) || r.Agents[i] == 0) {
			continue
		}
		slog.Info("restore agent", "project", r.Project, "target", r.Target, "dry_run", r.dry,
			"harness", a.Harness, "agent", a.Agent, "as", r.as(i), "session", a.Session, "dir", a.Dir, "outcome", r.outcome(i))
	}
}

// AgentsNote says what opening a target did, or would do, to the agents it
// recorded: how many start on their conversation, how many start empty because
// the directory they worked in is gone or their conversation cannot be resumed
// here, and how many cannot be started at all, with tabErr for the ones whose
// tab failed to open, the name of each named agent the project no longer
// declares, and each harness that no agent of the project runs. It names each
// conversation not resumed because the target ran already, and each that an
// agent there may hold. resumes is what was recorded, parallel to agents. An agent recorded with no
// conversation starts empty as it always would, and is not worth a word.
func AgentsNote(verb string, agents []AgentOutcome, resumes []Resume, tabErr error) string {
	n := map[AgentOutcome]int{}
	var unknown, harnesses, left, mayRun []string
	unrun := 0
	for i, o := range agents {
		if o == AgentUnknown && i < len(resumes) && resumes[i].Agent == "" {
			unrun++
			if !slices.Contains(harnesses, strconv.Quote(resumes[i].Harness)) {
				harnesses = append(harnesses, strconv.Quote(resumes[i].Harness))
			}
			continue
		}
		n[o]++
		if o == AgentNotResumed {
			left = append(left, string(resumes[i].Session))
		}
		if o == AgentMayRun {
			mayRun = append(mayRun, string(resumes[i].Session))
		}
		if o == AgentUnknown && i < len(resumes) && !slices.Contains(unknown, strconv.Quote(resumes[i].Agent)) {
			unknown = append(unknown, strconv.Quote(resumes[i].Agent))
		}
	}
	note := verb
	if n[AgentResumed] > 0 {
		note += fmt.Sprintf(", %s resumed", Count(n[AgentResumed], "agent"))
	}
	if len(left) > 0 {
		note += fmt.Sprintf(", %s not resumed: %s", Count(len(left), "conversation"), strings.Join(left, ", "))
	}
	if len(mayRun) > 0 {
		note += fmt.Sprintf(", unknown whether an agent holds %s: %s", Count(len(mayRun), "conversation"), strings.Join(mayRun, ", "))
	}
	if n[AgentDirGone] > 0 {
		note += fmt.Sprintf(", %s empty: directory gone", Count(n[AgentDirGone], "agent"))
	}
	if n[AgentConversationGone] > 0 {
		note += fmt.Sprintf(", %s empty: conversation gone", Count(n[AgentConversationGone], "agent"))
	}
	if n[AgentUnresumable] > 0 {
		note += fmt.Sprintf(", %s empty: no probe here resumes its harness in its panel", Count(n[AgentUnresumable], "agent"))
	}
	if n[AgentDropped] > 0 {
		note += fmt.Sprintf(", %s not restored: no agent panel declared, or no tab can be opened here", Count(n[AgentDropped], "agent"))
	}
	if n[AgentUnknown] > 0 {
		named := "the named agent "
		if len(unknown) > 1 {
			named = "the named agents "
		}
		note += fmt.Sprintf(", %s not restored: the project no longer declares %s%s", Count(n[AgentUnknown], "agent"), named, strings.Join(unknown, ", "))
	}
	if unrun > 0 {
		note += fmt.Sprintf(", %s not restored: no agent of the project runs %s", Count(unrun, "agent"), strings.Join(harnesses, ", "))
	}
	if n[AgentInTab] > 0 {
		note += fmt.Sprintf(", %s not resumed: it ran in a tab target", Count(n[AgentInTab], "agent"))
	}
	if n[AgentNotAdded] > 0 {
		note += fmt.Sprintf(", %s not restored: %v", Count(n[AgentNotAdded], "agent"), tabErr)
	}
	return note
}

// Notes is what a save says about what it could not record, one line each. It
// is said while the agents still run, so the gap can be closed before the
// reboot rather than found after it. Why a probe could not answer comes first:
// it is the reason for the agents with no id under it. A list of agents names
// at most most of them, and says how many more there are; 0 names all.
func (g SessionGaps) Notes(most int) []string {
	var out []string
	for _, err := range g.Failed {
		out = append(out, fmt.Sprintf("could not ask %v", err))
	}
	if len(g.Unnamed) > 0 {
		out = append(out, fmt.Sprintf("%s without a conversation id, to be restored empty: %s",
			Count(len(g.Unnamed), "agent"), atMost(g.Unnamed, most)))
	}
	if len(g.InTab) > 0 {
		out = append(out, fmt.Sprintf("%s in a tab target, to be restored without its conversation: %s",
			Count(len(g.InTab), "agent"), atMost(g.InTab, most)))
	}
	return out
}

// atMost lists the first most names and counts the rest; 0 lists all. A last
// one that is left is named: a count of it takes as much room. The spaces of
// the count do not break, so that a narrow pane keeps it on one line.
func atMost(names []string, most int) string {
	if most == 0 || len(names) <= most+1 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s, …\u00a0%d\u00a0more", strings.Join(names[:most], ", "), len(names)-most)
}

// Count writes a number and its noun, pluralised. A summary that reads
// "1 projects" is a summary nobody proofread.
func Count(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// returnable reports whether a restore may end on the project's home: the
// session recorded it open and it opens on the runtime, so the plan showed
// it, or it runs now, so the return raises it and launches nothing. A home
// that opens a window is no step of the plan (decisions/0214), so the
// return does not launch it either.
func (c *Core) returnable(ctx context.Context, s session.Session, p Project, home revier.TargetName) bool {
	if recorded(s, p.Name, home) && c.opensOnRuntime(p, home) {
		return true
	}
	running, err := c.Running(ctx, p, home)
	return err == nil && running
}

// opensOnRuntime reports whether the target of the project resolves to the
// runtime now.
func (c *Core) opensOnRuntime(p Project, name revier.TargetName) bool {
	i, ok := p.index(name)
	if !ok {
		return false
	}
	_, _, kind, err := c.resolve(p.Targets[i])
	return err == nil && kind == revier.HostRuntime
}

// recorded reports whether the session recorded the target of the project open.
func recorded(s session.Session, p revier.ProjectName, t revier.TargetName) bool {
	for _, sp := range s.Projects {
		if sp.Name != p {
			continue
		}
		for _, st := range sp.Targets {
			if st.Name == t {
				return true
			}
		}
	}
	return false
}

// ProjectNamed is the project of that name among projects.
func ProjectNamed(projects []Project, name revier.ProjectName) (Project, bool) {
	for _, p := range projects {
		if p.Name == name {
			return p, true
		}
	}
	return Project{}, false
}
