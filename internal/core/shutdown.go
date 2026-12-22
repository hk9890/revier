package core

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/pkg/revier"
)

// ShutdownScope is what a shutdown closes.
type ShutdownScope uint8

const (
	// ShutdownAll closes every open target and attached instance of the
	// runtime, and with them the agents they hold. No scope closes a window
	// (decisions/0214).
	ShutdownAll ShutdownScope = iota
	// ShutdownAgents closes the agent panels and leaves their workspaces.
	ShutdownAgents
	// ShutdownTargets closes the targets and attached instances of the
	// runtime that hold no agent, so no conversation ends.
	ShutdownTargets
)

// CloseAction is how a shutdown closes one step.
type CloseAction uint8

const (
	// CloseInstance closes the whole instance through its host.
	CloseInstance CloseAction = iota
	// ClosePanel closes the step's panels of the instance through the
	// runtime, one by one.
	ClosePanel
	// CloseUnsupported is a step whose host cannot close it. It is a normal
	// outcome: the shutdown names it and leaves it open.
	CloseUnsupported
	// CloseUnread is a step whose agents the recheck could not read. It is a
	// normal outcome too: the shutdown names it, leaves it open, and closes
	// the rest of the plan.
	CloseUnread
	// CloseUnplanned is no step of the plan: a live runtime instance a shut
	// target's rule still matches, or a runtime that could not say whether
	// one is left.
	// The shutdown adds it to its result after the wait and closes nothing.
	CloseUnplanned
)

// Leaves reports an action that closes nothing and leaves the step open. It
// is one predicate rather than a list repeated at every place that counts,
// waits on, or draws a step, so an action added later cannot be missed at one
// of them.
func (a CloseAction) Leaves() bool {
	return a == CloseUnsupported || a == CloseUnread || a == CloseUnplanned
}

// CloseStep is one thing a shutdown closes. Target is empty for an attached
// window, for an agent and for a tab a terminal key closes. Panel is set when
// panels close rather than the instance, and names the step; Panels is every
// panel that closes with it, which for a whole tab is the tab. Tab marks a
// step that closes the whole tab of Panel, whatever the tab holds. Agents
// are the agents on this machine that end with it.
type CloseStep struct {
	Project revier.ProjectName
	Target  revier.TargetName
	Ref     revier.TargetRef
	Panel   revier.PanelID
	Panels  []revier.PanelID
	Tab     bool
	Action  CloseAction
	Agents  []revier.AgentView

	// Unread is why this step's agents could not be read: the link's host
	// did not answer the survey the plan was drawn from, or the recheck's. A
	// step that carries one closes nothing and is named in the result; the
	// rest of the plan closes. A plan that marked it already closes it when
	// ShutdownOpts.CloseUnread is set. On a CloseUnplanned result it is
	// what the shutdown says about that instance.
	Unread string

	// Whole marks a target's step of a full close of its project, the one
	// close after which no instance of that target's rule should be left.
	Whole bool
}

// closes are the panels the step closes: its tab, or the one panel that
// names it.
func (s CloseStep) closes() []revier.PanelID {
	if len(s.Panels) > 0 {
		return s.Panels
	}
	return []revier.PanelID{s.Panel}
}

// panels are the panels whose agents the step ends, and none for a step that
// closes the whole instance, where every agent in it ends.
func (s CloseStep) panels() []revier.PanelID {
	if s.Panel == "" {
		return nil
	}
	return s.closes()
}

// Name is how a step is named to the user: its target, the tab of the panel
// a terminal key closed, the harness of the agent in the panel it ends, that
// panel when no probe named one, or an attached window's title. A step that closes a whole instance is named by
// the instance, not by an agent inside it: two attached terminals each
// holding a claude would otherwise be one name twice.
func (s CloseStep) Name() string {
	switch {
	case s.Target != "":
		return string(s.Target)
	case s.Tab:
		return "the tab of panel " + s.Panel.String()
	case s.Panel != "":
		if len(s.Agents) > 0 {
			return s.Agents[0].State.Harness
		}
		return "panel " + s.Panel.String()
	}
	return s.Ref.Title
}

// Busy reports an agent of the step that is working or waiting for an answer:
// closing it loses the turn it is in.
func (s CloseStep) Busy() bool { return len(s.BusyAgents()) > 0 }

// BusyAgents are the step's agents that work or wait for an answer. A step
// the recheck could not read has none: its Agents are the ones the plan was
// drawn with, and closing nothing ends nobody's turn. That refusal is the
// step's alone, so the stale reading must not refuse the whole plan.
func (s CloseStep) BusyAgents() []revier.AgentView {
	if s.Unread != "" {
		return nil
	}
	var out []revier.AgentView
	for _, a := range s.Agents {
		if a.State.Status == revier.StatusWorking || a.State.Status == revier.StatusBlocked {
			out = append(out, a)
		}
	}
	return out
}

// UnreadSteps returns the steps of a plan whose agents could not be read.
func UnreadSteps(plan []CloseStep) []CloseStep {
	var out []CloseStep
	for _, s := range plan {
		if s.Unread != "" {
			out = append(out, s)
		}
	}
	return out
}

// unanswered is why a link's host gave no answer for v, as a step says it,
// and "" for a view its host answered for and for a project here.
func unanswered(v revier.ProjectView) string {
	if v.Unreachable == "" {
		return ""
	}
	return string(v.Project.Name) + " did not answer: " + v.Unreachable
}

// Busy returns the steps of a plan that would end a busy agent.
func Busy(plan []CloseStep) []CloseStep {
	var out []CloseStep
	for _, s := range plan {
		if s.Busy() {
			out = append(out, s)
		}
	}
	return out
}

// ShutdownPlan decides what a shutdown of one project, or of every project
// when only is empty, closes. It is the whole of shutdown's policy; Shutdown
// walks it.
//
// Each instance is closed once: one instance can back two targets, and a tab
// target's ref is the instance that holds it. A remote project's agent is
// closed by closing the panel here that shows it, which ends the ssh and with
// it the agent; one no panel here shows is its host's alone. An instance of
// another host, a window, is its application's and is no step
// (decisions/0214). A step of a link whose host did not answer is marked
// Unread, so the plan says so before anything closes.
func (c *Core) ShutdownPlan(r Report, only revier.ProjectName, scope ShutdownScope) []CloseStep {
	instances := make(map[string]revier.Instance, len(r.Instances))
	for _, inst := range r.Instances {
		instances[key(inst.Ref)] = inst
	}
	seen := map[string]bool{}
	for k := range c.heldElsewhere(r, only) {
		seen[k] = true
	}
	var plan []CloseStep
	for _, v := range r.Views {
		if only != "" && v.Project.Name != only {
			continue
		}
		local := c.agentsHere(v)
		why := unanswered(v)
		if scope == ShutdownAgents {
			for _, a := range local {
				if seen[panelKey(a.Ref, a.Panel)] || seen[key(a.Ref)] {
					continue
				}
				panels := agentPanels(instances[key(a.Ref)], a.Panel)
				for _, p := range panels {
					seen[panelKey(a.Ref, p)] = true
				}
				plan = append(plan, c.closeStep(CloseStep{Project: v.Project.Name, Ref: a.Ref, Panel: a.Panel, Panels: panels, Agents: agentsIn(local, a.Ref, panels), Unread: why}))
			}
			continue
		}
		// The instances first and the tabs after, so a tab in an instance
		// that closes is not closed on its own too.
		var tabs []revier.TargetView
		for _, tv := range v.Targets {
			if tv.Ref.IsZero() || !c.onRuntime(tv.Ref) {
				continue
			}
			if t, ok := v.Project.Target(tv.Name); ok && !tv.Attached && tabTarget(t) {
				tabs = append(tabs, tv)
				continue
			}
			held := agentsIn(local, tv.Ref, nil)
			if scope == ShutdownTargets && len(held) > 0 {
				continue
			}
			if k := key(tv.Ref); !seen[k] {
				seen[k] = true
				plan = append(plan, c.closeStep(CloseStep{Project: v.Project.Name, Target: tv.Name, Ref: tv.Ref, Agents: held, Whole: scope == ShutdownAll && !tv.Attached, Unread: why}))
			}
		}
		for _, tv := range tabs {
			if seen[key(tv.Ref)] {
				continue
			}
			inst := instances[key(tv.Ref)]
			panel, open := tabOf(inst, tv.Name)
			if !open {
				continue
			}
			panels := tabAt(inst, panel)
			held := agentsIn(local, tv.Ref, panels)
			if scope == ShutdownTargets && len(held) > 0 {
				continue
			}
			plan = append(plan, c.closeStep(CloseStep{Project: v.Project.Name, Target: tv.Name, Ref: tv.Ref, Panel: panel, Panels: panels, Agents: held, Unread: why}))
		}
	}
	return plan
}

// heldElsewhere is each runtime instance, by key, that a project other than
// only holds, with every such project: a shared target, or one workspace two
// projects match. A shutdown of only alone leaves it open for them. With no
// only, every project shuts down and nothing is held. A window is no close's
// to keep, so none is listed.
func (c *Core) heldElsewhere(r Report, only revier.ProjectName) map[string][]revier.ProjectName {
	held := map[string][]revier.ProjectName{}
	for _, v := range r.Views {
		if only == "" || v.Project.Name == only {
			continue
		}
		for _, tv := range v.Targets {
			if k := key(tv.Ref); !tv.Ref.IsZero() && c.onRuntime(tv.Ref) && !slices.Contains(held[k], v.Project.Name) {
				held[k] = append(held[k], v.Project.Name)
			}
		}
	}
	return held
}

// SharedWith names the other projects that hold an open target of only's,
// which its shutdown leaves open for them.
func (c *Core) SharedWith(r Report, only revier.ProjectName) []revier.ProjectName {
	held := c.heldElsewhere(r, only)
	var out []revier.ProjectName
	for _, v := range r.Views {
		if v.Project.Name != only {
			continue
		}
		for _, tv := range v.Targets {
			for _, p := range held[key(tv.Ref)] {
				if !slices.Contains(out, p) {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

// CloseRow is one row of a project that del closes: a target, a window
// attached to the project, or the agent in a panel of an instance; or the
// tab a terminal key closes, of the panel it was pressed in. One of Target,
// Attached and Panel is set, and with Panel one of Agent and Tab.
type CloseRow struct {
	Target   revier.TargetName
	Attached revier.TargetRef
	Agent    revier.TargetRef // the instance that holds the agent's panel
	Tab      revier.TargetRef // the instance that holds the tab of Panel
	Panel    revier.PanelID
}

// ClosePlan decides what closing one row of a project closes. A tab target
// closes its tab and leaves the workspace; an agent closes its panel, which
// for a link's agent is the panel here that shows it. A tab closes every
// panel of it, a declared tab's too, as the terminal's own close of a tab
// ends every program in it. A row with nothing open
// here, a link's agent no panel here shows among them, closes nothing. A
// window target or an attached window closes too: the row names that window
// (decisions/0214). A row of a link whose host did not answer is marked
// Unread, as ShutdownPlan marks it, unless the row is a window.
func (c *Core) ClosePlan(r Report, project revier.ProjectName, row CloseRow) []CloseStep {
	i := slices.IndexFunc(r.Views, func(v revier.ProjectView) bool { return v.Project.Name == project })
	if i < 0 {
		return nil
	}
	v := r.Views[i]
	local := c.agentsHere(v)
	step := CloseStep{Project: project}
	var panels []revier.PanelID
	switch {
	case !row.Tab.IsZero():
		inst, ok := instanceIn(r.Instances, row.Tab)
		if !ok || !holdsPanel(inst, row.Panel) || !slices.ContainsFunc(v.Targets, func(tv revier.TargetView) bool { return key(tv.Ref) == key(row.Tab) }) {
			return nil
		}
		step.Ref, step.Panel, step.Tab = inst.Ref, row.Panel, true
		panels = tabAt(inst, row.Panel)
		step.Panels = panels
	case row.Panel != "":
		j := slices.IndexFunc(local, func(a revier.AgentView) bool { return key(a.Ref) == key(row.Agent) && a.Panel == row.Panel })
		if j < 0 {
			return nil
		}
		step.Ref, step.Panel = local[j].Ref, row.Panel
		panels = []revier.PanelID{row.Panel}
		if inst, ok := instanceIn(r.Instances, step.Ref); ok {
			panels = agentPanels(inst, row.Panel)
		}
		step.Panels = panels
	case !row.Attached.IsZero():
		j := slices.IndexFunc(v.Targets, func(tv revier.TargetView) bool { return tv.Attached && key(tv.Ref) == key(row.Attached) })
		if j < 0 {
			return nil
		}
		step.Ref = v.Targets[j].Ref
	default:
		j := slices.IndexFunc(v.Targets, func(tv revier.TargetView) bool {
			return !tv.Attached && tv.Name == row.Target && !tv.Ref.IsZero()
		})
		if j < 0 {
			return nil
		}
		step.Target, step.Ref = row.Target, v.Targets[j].Ref
		if t, ok := v.Project.Target(row.Target); ok && tabTarget(t) {
			inst, ok := instanceIn(r.Instances, step.Ref)
			if !ok {
				return nil
			}
			panel, open := tabOf(inst, row.Target)
			if !open {
				return nil
			}
			step.Panel = panel
			panels = tabAt(inst, panel)
			step.Panels = panels
		}
	}
	step.Agents = agentsIn(local, step.Ref, panels)
	// A window is its application's, and no agent of the link's ends with it.
	if c.onRuntime(step.Ref) {
		step.Unread = unanswered(v)
	}
	return []CloseStep{c.closeStep(step)}
}

// WindowsLeft counts the open windows of a project, which its close leaves
// to their applications (decisions/0214), so a close that comes to nothing
// can say why.
func (c *Core) WindowsLeft(r Report, project revier.ProjectName) int {
	n := 0
	for _, v := range r.Views {
		if v.Project.Name != project {
			continue
		}
		for _, tv := range v.Targets {
			if !tv.Ref.IsZero() && !c.onRuntime(tv.Ref) {
				n++
			}
		}
	}
	return n
}

// agentPanels is what closing an agent's panel closes: the whole tab that
// holds it, so the shell opened beside the agent by `revier agent new` goes
// with it, since that tab carries no target mark of its own to be closed by.
// A tab the workspace declares is the exception, its own tab and every tab
// with a target mark: a declared [agent, shell] layout keeps its shell, which
// is what a shutdown of the agents alone promises.
//
// An instance that names no own panel is read as the exception too. Taking
// the tab there is a guess, and the guess that is wrong closes the declared
// shell beside the agent; the guess the other way leaves one shell of an
// added tab open, which the next shutdown closes.
func agentPanels(in revier.Instance, panel revier.PanelID) []revier.PanelID {
	if !addedTab(in, panel) {
		return []revier.PanelID{panel}
	}
	return tabAt(in, panel)
}

// addedTab reports a panel in a tab the workspace opened beside its own and
// does not declare, the tab an agent's close takes whole (agentPanels): no
// panel of it carries a target mark.
func addedTab(in revier.Instance, panel revier.PanelID) bool {
	own, known := ownTab(in, panel)
	if !known || own {
		return false
	}
	return !slices.ContainsFunc(in.Panels, func(p revier.Panel) bool {
		return p.Vars[PanelTargetVar] != "" && slices.Contains(tabAt(in, panel), p.ID)
	})
}

// ClosesTab reports an agent's step that closes the whole tab the agent sits
// in, not the agent's panel alone, as the instances the plan was drawn from
// list it.
func ClosesTab(instances []revier.Instance, s CloseStep) bool {
	if s.Panel == "" || s.Target != "" {
		return false
	}
	inst, ok := instanceIn(instances, s.Ref)
	return ok && addedTab(inst, s.Panel)
}

// agentsIn are the agents in an instance, or in the given panels of it when
// there are any.
func agentsIn(agents []revier.AgentView, ref revier.TargetRef, panels []revier.PanelID) []revier.AgentView {
	var out []revier.AgentView
	for _, a := range agents {
		if key(a.Ref) == key(ref) && (len(panels) == 0 || slices.Contains(panels, a.Panel)) {
			out = append(out, a)
		}
	}
	return out
}

// closeStep sets how the step closes: through the host that listed the
// instance, when it can.
func (c *Core) closeStep(s CloseStep) CloseStep {
	s.Action = CloseUnsupported
	if s.Unread != "" {
		s.Action = CloseUnread
		return s
	}
	if s.Panel != "" {
		if c.onRuntime(s.Ref) {
			s.Action = ClosePanel
		}
		return s
	}
	if _, ok := c.closer(s.Ref); ok {
		s.Action = CloseInstance
	}
	return s
}

// closer is the host that holds ref, when it can close an instance. The host
// a runtime ref resolves to is the terminal, which wraps the runtime and
// hides its Close, so a runtime ref asks the runtime itself; every other ref
// asks its host.
func (c *Core) closer(ref revier.TargetRef) (revier.Closer, bool) {
	var h any = c.Runtime
	if !c.onRuntime(ref) {
		named, ok := c.hostNamed(ref.Host)
		if !ok {
			return nil, false
		}
		h = named
	}
	closer, ok := h.(revier.Closer)
	return closer, ok
}

// onRuntime reports whether ref is an instance of this machine's runtime, the
// one host that closes a panel, and the one host whose instances a shutdown,
// a project close, a save and a restore act on (decisions/0214).
func (c *Core) onRuntime(ref revier.TargetRef) bool {
	return c.runsOnRuntime(ref.Host)
}

// runsOnRuntime reports whether host names this machine's runtime.
func (c *Core) runsOnRuntime(host string) bool {
	return c.Runtime != nil && host == c.Runtime.Name()
}

// CloseLast moves the steps that would end the calling process to the end of
// the plan, so a shutdown run from a terminal of a workspace closes everything
// else before its own terminal. Inside a step that closes a tab, the panel the
// process runs under moves to the end of the tab too: `revier agent close` run
// from the shell beside the agent would otherwise end itself before the
// agent's panel. self reports a panel the process runs under, and nil keeps
// the plan's order.
// A window host lists a window with no panels, so its process stands for it.
func CloseLast(plan []CloseStep, instances []revier.Instance, self func(revier.Panel) bool) []CloseStep {
	if self == nil {
		return plan
	}
	byRef := make(map[string]revier.Instance, len(instances))
	for _, inst := range instances {
		byRef[key(inst.Ref)] = inst
	}
	ends := func(s CloseStep) bool {
		inst := byRef[key(s.Ref)]
		if s.Panel == "" && len(inst.Panels) == 0 {
			return self(revier.Panel{PID: inst.PID})
		}
		for _, p := range inst.Panels {
			if (s.Panel == "" || slices.Contains(s.closes(), p.ID)) && self(p) {
				return true
			}
		}
		return false
	}
	out := slices.Clone(plan)
	for i, s := range out {
		inst := byRef[key(s.Ref)]
		endsAt := func(id revier.PanelID) bool {
			j := slices.IndexFunc(inst.Panels, func(p revier.Panel) bool { return p.ID == id })
			return j >= 0 && self(inst.Panels[j])
		}
		if slices.ContainsFunc(s.Panels, endsAt) {
			out[i].Panels = slices.Clone(s.Panels)
			moveLast(out[i].Panels, endsAt)
		}
	}
	moveLast(out, ends)
	return out
}

// moveLast moves the elements last reports to the end of s, keeping the order
// of each part.
func moveLast[T any](s []T, last func(T) bool) {
	slices.SortStableFunc(s, func(a, b T) int {
		switch la, lb := last(a), last(b); {
		case la == lb:
			return 0
		case lb:
			return -1
		}
		return 1
	})
}

// CloseResult is one step of a shutdown and what came of it. Open is a step
// still listed once the shutdown stopped waiting: an application that asks
// about unsaved work, or a host that did not close it.
type CloseResult struct {
	CloseStep
	Err  error
	Open bool
}

// Note is what a shutdown says about the step.
func (r CloseResult) Note() string {
	switch {
	case r.Action == CloseUnplanned:
		return r.Unread
	case r.Action == CloseUnread:
		return "left open: " + r.Unread
	case r.Action == CloseUnsupported:
		return "left open: its host cannot close it"
	case r.Err != nil:
		return r.Err.Error()
	case r.Open:
		return "still open"
	}
	return "closed"
}

// Closed is every step of one shutdown, in the order it walked them, then
// each CloseUnplanned result of the check after the wait.
type Closed []CloseResult

// Counts is how many steps closed, how many are still open, and how many
// failed. A step whose host cannot close it counts as open.
func (cs Closed) Counts() (closed, open, failed int) {
	for _, r := range cs {
		switch {
		case r.Err != nil:
			failed++
		case r.Open || r.Action.Leaves():
			open++
		default:
			closed++
		}
	}
	return closed, open, failed
}

// Walked is how many steps of the plan the shutdown reached. The results after
// them are the instances no step named.
func (cs Closed) Walked() int {
	n := 0
	for _, r := range cs {
		if r.Action != CloseUnplanned {
			n++
		}
	}
	return n
}

// ClosePoll is how soon a shutdown lists the hosts again while it waits for
// what it closed to go. Each listing doubles the gap, up to ClosePollMax: most
// closes go within the first second, and a step that stays costs every host a
// listing each time.
const ClosePoll = 100 * time.Millisecond

// ClosePollMax is the longest gap between two listings of the wait.
const ClosePollMax = time.Second

// CloseWait is how long a shutdown waits for what it closed to go. The wait
// ends as soon as nothing is pending, so only a step that stays costs it all.
// An IDE window can take more than 4 s to go after its close.
const CloseWait = 10 * time.Second

// CloseBudget is how long the closes themselves may take. It counts from the
// moment the save is done. The wait after them has a budget of its own, so a
// slow close leaves it whole.
const CloseBudget = 40 * time.Second

// CloseListBudget is how long a listing the wait started before its end may
// still take. A listing it cuts short changes nothing: each step keeps what
// the listing before said of it. A variable so a test can cut one short.
var CloseListBudget = 5 * time.Second

// SaveBudget is how long the save before the closes may take. It counts from
// the moment the recheck is done. Within it the hosts of the links open
// here have HostWait to say what their agents are working on, and the agents
// on this machine are asked on the rest.
const SaveBudget = 30 * time.Second

// RecheckBudget is how long the survey the busy guard takes may run. It is
// the first phase, and it needs a budget of its own for the reason the
// others do: the caller's bound also paid for the survey the plan was drawn
// from, and a recheck handed what is left of it reads no host at all on a
// desktop with a link that does not answer. Every step would then be one the
// recheck could not read, and a shutdown that closes nothing is not what a
// slow host should cost.
const RecheckBudget = 30 * time.Second

// ShutdownOpts is what a close needs beyond its plan: whether a busy agent
// is closed anyway, and the survey that reads the plan's agents again.
type ShutdownOpts struct {
	// Force closes a step whose agent works or waits for an answer. It is
	// what `--force` sets, what a confirm means in a surface that named the
	// busy agents before it asked, and what the close of a tab by its key
	// always sets (decisions/0229). It says not to refuse and nothing else: the recheck still runs, and what it reads is
	// still what closes, is saved and is ordered.
	Force bool

	// CloseUnread closes a step the plan marked Unread: a link whose host did
	// not answer when the plan was drawn. It is what `--force` sets too, what
	// a confirm means in a surface that named those steps before it asked, and
	// what the close of a tab by its key always sets. The recheck does not ask such a step's host again, and reads
	// only the agents here in it; a step the recheck alone could not read
	// still closes nothing.
	CloseUnread bool

	// Projects are what the recheck surveys. With none there is nothing to
	// read the agents from, so every step is one the recheck could not
	// answer for and the close leaves them all open rather than closing
	// blind.
	Projects []Project

	// Before runs once the recheck has let the plan through and before the
	// first close, handed the survey the agents and the order were read
	// from. It is where the session a shutdown ends is saved, so a close the
	// busy guard refuses saves nothing either, and the session records what
	// is open now rather than what was open when the plan was drawn. Its
	// failure is the shutdown's, and nothing closes.
	//
	// The context it is handed is the save's own budget (SaveBudget), not
	// the caller's remains: the recheck may have waited for the hosts its
	// plan names, and the save asks the host of every link open here.
	Before func(context.Context, Report) error

	// Progress, when set, is told of each phase as it starts and of each
	// step before and after it closes. It runs on the shutdown's own
	// goroutine and must not block: the closes wait for it.
	Progress func(Progress)
}

// report hands p to the caller's Progress, if it set one.
func (o ShutdownOpts) report(p Progress) {
	if o.Progress != nil {
		o.Progress(p)
	}
}

// ErrAgentBusy is a close refused because a step would end an agent that
// works or waits for an answer. Nothing closed.
var ErrAgentBusy = errors.New("an agent is busy")

// BusyRefusal is ErrAgentBusy with the plan as the recheck read it, so a
// surface shows the plan again with the agents that refused it. The close
// forced after it reads its own survey, so it carries no listing of its own.
type BusyRefusal struct {
	Plan []CloseStep
}

func (r *BusyRefusal) Error() string { return ErrAgentBusy.Error() }

func (r *BusyRefusal) Unwrap() error { return ErrAgentBusy }

// Shutdown closes each step of the plan in order, then lists the hosts until
// every step it closed is gone or wait has passed. One step's failure is not
// the shutdown's: the others still close, and the one that did not is named.
//
// Every plan was made from a survey that has aged since, by a confirm the
// user read, so the agents are read again here, the one place every close
// goes through, forced or not. The order c.Self asks for and the session
// opts.Before saves come from that survey (see ShutdownOpts.Force,
// ShutdownOpts.Before). A busy agent then closes
// nothing at all unless forced. A step the recheck could not read closes
// nothing either, and that one is its own refusal: the rest of the plan
// still closes. A step the plan already marked as one it could not read
// closes under opts.CloseUnread.
//
// The closes and the wait after them then each run on a budget of their own,
// counted from where each starts, so however long the recheck took, the save
// is made, every step is asked to close, and the wait runs whole. Unlike the
// save's, their budgets are out of the cancel's reach. A shutdown whose every
// host hangs ends after RecheckBudget, SaveBudget, CloseBudget, the wait and
// two CloseListBudgets.
//
// A caller that cancels stops the walk between two steps: the step that runs
// does not see the cancel and finishes, and the steps not yet reached are left
// out of the result. A cancel also ends the wait at once, a listing that runs
// included, so a step that closed is still open in the result when no
// listing showed it gone. A budget that runs out is no such decision, and
// every step is still asked.
func (c *Core) Shutdown(ctx context.Context, plan []CloseStep, wait time.Duration, opts ShutdownOpts) (Closed, error) {
	start := time.Now()
	opts.report(Progress{Phase: PhaseRecheck, Of: len(plan)})
	r, plan := c.recheck(ctx, plan, opts)
	if busy := Busy(plan); len(busy) > 0 && !opts.Force {
		// Logs "shutdown refused" at Info with the plan's steps and busy
		// counts. The guard refuses the whole plan while one is busy, so
		// nothing closes and nothing is saved.
		slog.Info("shutdown refused", "steps", len(plan), "busy", len(busy))
		c.note(record.Line{Kind: record.KindShutdownRefused, Counts: map[string]int{"steps": len(plan), "busy": len(busy)}})
		return nil, &BusyRefusal{Plan: plan}
	}
	plan = CloseLast(plan, r.Instances, c.Self)
	// A shutdown with nothing left to close changes nothing, so there is
	// nothing to record: the save is skipped rather than writing a session
	// saying the desktop had been shut down. What leaves is read from each
	// step's action, so a step no host can close counts too - it carries no
	// reason, and closes nothing all the same.
	closes := slices.ContainsFunc(plan, func(s CloseStep) bool { return !s.Action.Leaves() })
	if opts.Before != nil && closes {
		opts.report(Progress{Phase: PhaseSave, Of: len(plan)})
		saving, stop := phaseContext(ctx, SaveBudget)
		saved := time.Now()
		err := opts.Before(saving, r)
		stop()
		// Logs "shutdown save" with duration_ms, at Error with err when the
		// save failed: the shutdown then ends with no "shutdown" line. A cancel
		// during the save can fail it, and is then this Error line alone. A
		// save made before a cancel logs no err: the cancel is "shutdown
		// cancelled" with walked 0.
		logging.Op("shutdown save", saved, err)
		if err != nil {
			return nil, err
		}
	}
	// The steps and the wait run on budgets the cancel does not reach; the
	// cancel is read between two steps, and between two listings of the wait.
	closing, stop := context.WithTimeout(context.WithoutCancel(ctx), CloseBudget)
	defer stop()
	cancelled := func() bool { return errors.Is(ctx.Err(), context.Canceled) }
	out := make(Closed, 0, len(plan))
	for i, s := range plan {
		if cancelled() {
			break
		}
		// The plan may come from a core whose hosts have changed since, as the
		// TUI's does after a runtime switch: a host that is gone cannot close.
		res := CloseResult{CloseStep: c.closeStep(s)}
		opts.report(Progress{Phase: PhaseClose, N: i + 1, Of: len(plan), Label: s.Name(), Closed: res})
		switch res.Action {
		case CloseInstance:
			closer, _ := c.closer(s.Ref)
			res.Err = closer.Close(closing, s.Ref)
		case ClosePanel:
			// A tab closes as its panels: the runtime ends the tab with the
			// last of them.
			for _, p := range res.closes() {
				res.Err = errors.Join(res.Err, c.Runtime.ClosePanel(closing, s.Ref, p))
			}
		}
		// One Info line for each step the walk reached, also one that failed:
		// its project, target, ref and panel; panels, the count of panels the
		// step closes; agents, its agent count; busy; unsupported, true when no
		// host can close it; unread, why its agents could not be read; and err.
		slog.Info("shutdown step", "project", s.Project, "target", s.Target, "ref", s.Ref, "panel", s.Panel, "panels", len(res.closes()),
			"agents", len(s.Agents), "busy", s.Busy(), "unsupported", res.Action == CloseUnsupported,
			"unread", s.Unread, "err", res.Err)
		// A step left open was never asked to close, so the state record has
		// no close of it.
		if !res.Action.Leaves() {
			c.note(record.Line{
				Kind: record.KindClose, Project: s.Project, Target: s.Target, Host: s.Ref.Host, Ref: s.Ref.ID, Panel: s.Panel,
			}.Failed(res.Err))
		}
		out = append(out, res)
		opts.report(Progress{Phase: PhaseClose, N: i + 1, Of: len(plan), Label: s.Name(), Done: true, Closed: res})
	}
	opts.report(Progress{Phase: PhaseWait, Of: len(plan)})
	waiting, stopWaiting := phaseContext(ctx, wait+CloseListBudget)
	defer stopWaiting()
	c.awaitClosed(waiting, out, wait)
	_, waited, _ := out.Counts()
	walked := len(out)
	// A cancel that ended the wait with a step still listed wants out now, and
	// that step already makes the shutdown incomplete. app.Close withdraws a
	// full shutdown's record then, as this check did not run. A step no host
	// can close is not listed as open, so it does not skip the check.
	stillListed := slices.ContainsFunc(out, func(r CloseResult) bool { return r.Open })
	if closes && walked == len(plan) && (!cancelled() || !stillListed) {
		out = append(out, c.leftOpen(ctx, r, out, opts.Projects)...)
	}
	closed, open, failed := out.Counts()
	// A cancel stopped something when it left a step unreached, or ended the
	// wait with a step still listed; one after the last step stopped nothing
	// else. ctrl+c in the TUI or on revier shutdown
	// cancels. A cancel that stopped something logs "shutdown cancelled" with
	// walked of steps; walked equal to steps is a cancel that ended the wait
	// after the last step. The "shutdown" line still follows.
	if cancelled() && (walked < len(plan) || waited > 0) {
		slog.Info("shutdown cancelled", "walked", walked, "steps", len(plan))
	}
	// The closing line of a shutdown that the guard let through and whose
	// save, if any, succeeded: the closed, open and failed counts, and
	// duration_ms from the start of the recheck to the end of the check after
	// the wait. open counts each instance that check reported.
	logging.Op("shutdown", start, nil, "closed", closed, "open", open, "failed", failed)
	c.note(record.Line{Kind: record.KindShutdown, Counts: map[string]int{"closed": closed, "open": open, "failed": failed}})
	return out, nil
}

// recheck surveys again and returns that survey with the plan whose steps
// carry the agents it found. Everything the close does from here - the order,
// the session it saves - is read off the returned report, not off the one the
// plan was drawn from.
//
// Only the linked hosts the plan has a step for are asked: a step's agents are
// its own project's host's word, and no other host's answer changes what
// closes. The session saved off this survey asks each open link's host for its
// conversations itself. A step the plan marked Unread, closed under
// opts.CloseUnread, asks its host nothing: it closes whatever the host
// would say, and a host that did not answer would hold the close for its
// whole wait again.
func (c *Core) recheck(ctx context.Context, plan []CloseStep, opts ShutdownOpts) (Report, []CloseStep) {
	reading, stop := phaseContext(ctx, RecheckBudget)
	defer stop()
	start := time.Now()
	r, answers := c.surveyAsking(reading, opts.Projects, func(v revier.ProjectView) bool {
		return slices.ContainsFunc(plan, func(s CloseStep) bool {
			return s.Project == v.Project.Name && (s.Unread == "" || !opts.CloseUnread)
		})
	})
	plan = c.rechecked(r, plan)
	unread := 0
	for _, s := range plan {
		if s.Unread != "" {
			unread++
		}
	}
	// Logs "shutdown recheck" at Info when the recheck survey ends: steps;
	// unread, the count of steps whose agents it could not read; asked, the
	// linked hosts waited for; unanswered, why a host gave no answer for a
	// link; and duration_ms.
	logging.Op("shutdown recheck", start, nil, "steps", len(plan), "unread", unread, "asked", answers.hosts(), "unanswered", answers.failures())
	return r, plan
}

// rechecked is the plan with each step's agents as a later survey finds them.
// It adds and drops no step: a plan confirmed is the plan that runs, and only
// what its agents do now can stop it.
//
// A step the survey could not answer for - the host that lists its instance
// did not answer, its project is no longer surveyed, or the link host that
// knows its agents did not answer - is marked Unread and closes nothing. A
// degraded survey reports no agents, and no agents read is not idle: taking
// it as idle would close it in the one case the survey knows least about.
// The refusal is that step's alone, so one dead remote host does not stop the
// other projects closing. A step the plan marked Unread and the close was
// told to close anyway (ShutdownOpts.CloseUnread) had its host left unasked,
// so it is read as the agents here in it.
func (c *Core) rechecked(r Report, plan []CloseStep) []CloseStep {
	here := make(map[revier.ProjectName][]revier.AgentView, len(r.Views))
	unreachable := map[revier.ProjectName]string{}
	for _, v := range r.Views {
		here[v.Project.Name] = c.agentsHere(v)
		if v.Unreachable != "" {
			unreachable[v.Project.Name] = v.Unreachable
		}
	}
	out := make([]CloseStep, len(plan))
	for i, step := range plan {
		local, surveyed := here[step.Project]
		// What an earlier reading found is dropped, not carried: this survey
		// is the answer, and a plan handed back by a refusal comes in with
		// the marks and agents that refusal read.
		step.Unread, step.Agents = "", nil
		// A link's agents are its host's word. A host that
		// stopped answering between the plan and the close reports none, and
		// no agents read is not idle, so the panel here that shows a busy
		// agent is not closed on a survey that could not ask about it.
		switch why, unreached := unreachable[step.Project]; {
		case r.Failed[step.Ref.Host] != nil:
			step.Unread = step.Ref.Host + " did not answer: " + r.Failed[step.Ref.Host].Error()
		case !surveyed:
			step.Unread = string(step.Project) + " is no longer surveyed"
		case unreached:
			step.Unread = string(step.Project) + " did not answer: " + why
		default:
			// The panels are read again with the agents. A step that closes
			// a tab means that tab, not the panels it held when the plan was
			// drawn: a panel added to it since closes with it, and an agent
			// working in that panel refuses the close like any other.
			step.Panels = c.panelsOf(r.Instances, step)
			step.Agents = agentsIn(local, step.Ref, step.panels())
		}
		// The action is set from what this survey read, so a step the
		// recheck could not answer for counts as one that leaves, wherever
		// the close asks.
		out[i] = c.closeStep(step)
	}
	return out
}

// panelsOf is the step's panels as the recheck's listing reports them. A step
// that closes a whole instance has none. One that closes a panel takes its
// tab again, by the rule the plan took it by: a tab target and a tab a
// terminal key closes close the tab, and an agent closes the tab `revier
// agent new` opened beside the workspace but not a tab the workspace
// declares (agentPanels). An instance the listing no longer holds
// keeps what the plan drew - there is nothing newer to read it from, and the
// close will find it gone.
func (c *Core) panelsOf(instances []revier.Instance, s CloseStep) []revier.PanelID {
	if s.Panel == "" {
		return nil
	}
	inst, ok := instanceIn(instances, s.Ref)
	if !ok {
		return s.Panels
	}
	if s.Target != "" || s.Tab {
		// The panel the plan knew the tab by can have ended since, and the
		// rest of the tab still closes.
		at := s.Panel
		if i := slices.IndexFunc(s.Panels, func(p revier.PanelID) bool { return holdsPanel(inst, p) }); i >= 0 && !holdsPanel(inst, at) {
			at = s.Panels[i]
		}
		return tabAt(inst, at)
	}
	return agentPanels(inst, s.Panel)
}

// awaitClosed marks every closed step that is still listed once wait has
// passed. A step asked to close is open until a listing shows it gone. A host
// whose listing fails, or that ctx cuts short, says nothing of what went: its
// steps stay as the listing before left them, and a step whose host answered
// is judged by that listing, whatever another host did. A
// close that failed on something the listing no longer holds is closed all
// the same: whether it is gone is the listing's word, not Close's
// (revier.Closer).
//
// ctx ends the wait at once, a listing that runs included: it is done when
// the caller cancels or the wait's budget is spent. A wait with no step asked
// to close lists nothing.
func (c *Core) awaitClosed(ctx context.Context, out Closed, wait time.Duration) {
	if !slices.ContainsFunc(out, func(r CloseResult) bool { return !r.Action.Leaves() }) {
		return
	}
	for i := range out {
		if !out[i].Action.Leaves() {
			out[i].Open = out[i].Err == nil
		}
	}
	deadline := time.Now().Add(wait)
	poll := ClosePoll
	for {
		snap, failed := c.listing(ctx)
		pending := false
		for i := range out {
			r := &out[i]
			if r.Action.Leaves() {
				continue
			}
			if failed[r.Ref.Host] == nil {
				still := listed(snap, r.CloseStep)
				if r.Err != nil && !still {
					r.Err = nil
				}
				r.Open = r.Err == nil && still
			}
			pending = pending || r.Open
		}
		if !pending || ctx.Err() != nil || time.Now().After(deadline) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(poll, time.Until(deadline))):
		}
		poll = min(2*poll, ClosePollMax)
	}
}

// leftOpen lists once more after a full close of a project and returns what
// its plan did not name: each live runtime instance a shut target's rule
// still matches, as a second workspace of one project is. Each is reported
// and none is closed: the user confirmed the plan, and this instance is not
// in it. A window a window target's rule matches is not counted: a loose class
// rule also matches the user's own windows. An instance another project still
// holds is left open on purpose and is not reported. A runtime that does not
// answer is reported too, because no answer is not "nothing open", unless a
// step on that host is already reported open.
// The listing has its own budget, out of the cancel's reach, so a cancel that
// came after everything went does not read as a failed listing.
func (c *Core) leftOpen(ctx context.Context, r Report, walked Closed, projects []Project) []CloseResult {
	if !slices.ContainsFunc(walked, func(s CloseResult) bool { return s.Whole }) {
		return nil
	}
	listing, stop := context.WithTimeout(context.WithoutCancel(ctx), CloseListBudget)
	defer stop()
	snap, failed := c.listing(listing)
	known := map[string]bool{}
	unchecked := map[string]bool{}
	for _, s := range walked {
		known[key(s.Ref)] = true
		if s.Open || s.Err != nil || s.Action.Leaves() {
			unchecked[s.Ref.Host] = true
		}
	}
	for _, v := range r.Views {
		if slices.ContainsFunc(walked, func(s CloseResult) bool { return s.Project == v.Project.Name }) {
			continue
		}
		for _, tv := range v.Targets {
			known[key(tv.Ref)] = true
		}
	}
	var out []CloseResult
	for _, s := range walked {
		if !s.Whole {
			continue
		}
		i := slices.IndexFunc(projects, func(p Project) bool { return p.Name == s.Project })
		if i < 0 {
			continue
		}
		t, ok := projects[i].index(s.Target)
		if !ok {
			continue
		}
		host, _, m, err := c.resolveAt(projects[i], t)
		if err != nil || host.Name() != nameOf(c.Runtime) {
			continue
		}
		if ferr := failed[host.Name()]; ferr != nil {
			if !unchecked[host.Name()] {
				unchecked[host.Name()] = true
				// One WARN when the runtime's listing failed after the wait,
				// so a second workspace of a shut target cannot be ruled out:
				// the first such step's project and target, host and err.
				slog.Warn("shutdown: instances not checked", "project", s.Project, "target", s.Target, "host", host.Name(), "err", ferr)
				out = append(out, CloseResult{CloseStep: CloseStep{
					Project: s.Project, Target: s.Target, Ref: revier.TargetRef{Host: host.Name()},
					Action: CloseUnplanned, Unread: "not checked for other instances: " + ferr.Error(),
				}})
			}
			continue
		}
		for _, inst := range snap[host.Name()] {
			if known[key(inst.Ref)] || !m.Matches(inst) {
				continue
			}
			known[key(inst.Ref)] = true
			// One WARN per live runtime instance a shut target's rule still
			// matches and no step of the plan names: its project, target and
			// ref.
			slog.Warn("shutdown: instance left open", "project", s.Project, "target", s.Target, "ref", inst.Ref)
			out = append(out, CloseResult{CloseStep: CloseStep{
				Project: s.Project, Target: s.Target, Ref: inst.Ref,
				Action: CloseUnplanned, Unread: "still open: another instance, " + inst.Ref.ID,
			}})
		}
	}
	return out
}

// listed reports what a step closes in a listing: its instance, or any panel
// it closes - a tab is still open while one panel of it is listed.
func listed(snap snapshot, s CloseStep) bool {
	inst, ok := byRef(snap, s.Ref)
	if !ok || s.Panel == "" {
		return ok
	}
	return slices.ContainsFunc(inst.Panels, func(p revier.Panel) bool {
		return slices.Contains(s.closes(), p.ID)
	})
}
