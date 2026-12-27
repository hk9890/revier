package core

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/pkg/revier"
)

// RestoreAction is what restoring one recorded target comes to. Every value
// but RestoreLaunch is a normal outcome that the command reports and steps
// over: a machine two weeks after the save is not the machine that saved.
type RestoreAction uint8

const (
	// RestoreLaunch is the only action that does anything: run-or-raise.
	RestoreLaunch RestoreAction = iota
	// RestoreRunning is a target that is already up. Restore leaves it alone
	// rather than raising it, so a re-run does not walk focus across the
	// desktop for no reason.
	RestoreRunning
	// RestoreNoProject is a project file that is gone since the save.
	RestoreNoProject
	// RestoreNoTarget is a project that no longer declares the target.
	RestoreNoTarget
	// RestoreNoHost is a target no host on this machine can realize - a
	// window target on a headless box - which is ErrNoHost's outcome seen
	// from here.
	RestoreNoHost
	// RestoreRefused is a target its project file refuses, or whose project
	// is invalid: a mistake in a file, which revier doctor names.
	RestoreRefused
	// RestoreCommand is a target that runs a command now: it held a window
	// when the session was saved, and a run is no open, so nothing restores
	// it.
	RestoreCommand
	// RestoreWindow is a target that opens a window: its application keeps
	// its windows, and a press of its key reaches one, so nothing restores it
	// (decisions/0214). A save records no window, so a step of it comes from
	// an older session, or from a target with both parts that resolves to its
	// window now.
	RestoreWindow
)

var restoreNames = map[RestoreAction]string{
	RestoreLaunch:    "open",
	RestoreRunning:   "running",
	RestoreNoProject: "no such project",
	RestoreNoTarget:  "no such target",
	RestoreNoHost:    "no host for it here",
	RestoreRefused:   "refused by its project file; see revier doctor",
	RestoreCommand:   "runs a command; not restored",
	RestoreWindow:    "opens a window; not restored",
}

func (a RestoreAction) String() string { return restoreNames[a] }

// Skips reports a target the session holds that a restore leaves out because
// it cannot open it here. A command and a window are left out on purpose, in
// every restore (decisions/0214), so they are none.
func (a RestoreAction) Skips() bool {
	switch a {
	case RestoreNoProject, RestoreNoTarget, RestoreNoHost, RestoreRefused:
		return true
	}
	return false
}

// Resume is one recorded agent of a target: the harness its probe named, the
// probe's own word for its conversation, and the directory it worked in.
// Either of the last two may be empty. Agent is the named agent it runs, and
// empty when its tab carried no mark: the project's default agent, or a
// program started by hand in a panel. Past the layout, a restore gives an
// agent with no name the agent that runs its harness. Unfiled is the save's
// word that the harness kept no conversation under Session at the save.
type Resume struct {
	Harness string
	Session revier.SessionID
	Dir     string
	Agent   string
	Unfiled bool
}

// AgentOutcome is what restoring one recorded agent comes to. The zero value
// is no outcome, so a slot nothing wrote to is not read as a resume.
type AgentOutcome uint8

const (
	// AgentResumed starts on the conversation it held, in its directory.
	AgentResumed AgentOutcome = iota + 1
	// AgentEmpty starts with no conversation, because none was recorded, or
	// the one recorded was never filed and still is not.
	AgentEmpty
	// AgentUnresumable starts empty although a conversation was recorded: no
	// probe here can resume that harness, or the panel it starts in runs
	// another harness, whose command a resume flag would break.
	AgentUnresumable
	// AgentDirGone starts empty in the project, because the directory it
	// worked in is gone - a worktree removed since the save. Resuming it
	// anywhere else would carry the conversation on in the wrong checkout.
	AgentDirGone
	// AgentDropped is not restored: the target declares no agent panel to
	// start it from, or it is past the declared ones and the workspace is a
	// window of the window host, which holds no tab.
	AgentDropped
	// AgentNotAdded is past the declared ones, and its tab failed to open
	// after the workspace itself opened. Result.AgentErr says why.
	AgentNotAdded
	// AgentInTab ran in a tab target. The tab is opened with its own launch
	// argv, which need not be the agent, so no resume flag is added to it.
	AgentInTab
	// AgentConversationGone starts empty in its directory, because its
	// harness no longer keeps the conversation recorded: one pruned since
	// the save, or one it never filed, in a save that did not ask.
	AgentConversationGone
	// AgentUnknown is not restored: it ran a named agent its project no
	// longer declares, or it has no name and no agent of its project runs its
	// harness. Another program in its place is not that agent.
	AgentUnknown
	// AgentNotResumed held a conversation that no agent holds now, and its
	// target ran already: an agent's start runs a workspace with none of its
	// conversations (decisions/0234). The session keeps it.
	AgentNotResumed
	// AgentMayRun is AgentNotResumed where the survey could not read the
	// conversation of every agent of its harness in the target: one of them may
	// hold it.
	AgentMayRun
)

var agentNames = map[AgentOutcome]string{
	AgentResumed:     "resumed",
	AgentEmpty:       "empty",
	AgentUnresumable: "unresumable",
	AgentDirGone:     "directory gone",
	AgentDropped:     "dropped",
	AgentNotAdded:    "not added",
	AgentInTab:       "in tab",

	AgentConversationGone: "conversation gone",
	AgentUnknown:          "no such agent",
	AgentNotResumed:       "not resumed",
	AgentMayRun:           "may run",
}

func (o AgentOutcome) String() string { return agentNames[o] }

// Skips reports a recorded agent that a restore does not start.
func (o AgentOutcome) Skips() bool {
	return o == AgentDropped || o == AgentNotAdded || o == AgentUnknown || o == AgentNotResumed
}

// MarshalText names the outcome in the log, where a slice of them would
// otherwise be the base64 of their bytes.
func (o AgentOutcome) MarshalText() ([]byte, error) { return []byte(o.String()), nil }

// RestoreStep is one recorded target and what restoring it means here.
type RestoreStep struct {
	Project revier.ProjectName
	Target  revier.TargetName
	Action  RestoreAction
	Resumes []Resume
}

// Session records what a survey found open, as the set that restoring opens
// again. It records names: which project, which target, and for each agent the
// conversation and directory its probe can name, and the named agent its
// panel's mark says it runs. Everything else - the host
// that won, the instance, the argv - is derived again at restore, because a
// project file edited in between must win over this file.
//
// The current project, the one a restore ends on, is the project of the
// focused window, so a restore lands where the person stood at the save
// (decisions/0225). When
// no window has the focus, the focused window is no project's, or the session
// does not hold its project, it is the project revier acted on last, the
// ledger's. It costs the save one question to the focus authority; the
// window is looked up in the survey's own listing. Seen asks nobody and keeps
// the ledger's.
//
// Every agent a probe claims is recorded, in the order its runtime lists it,
// with or without a conversation: the order is what a restore lays the agents
// out by, and an agent left out would move every agent after it.
//
// What the save could not record is returned beside it, so a save can say so
// while the agents are still running. A resume that cannot happen is
// otherwise found after the reboot, which is the worst moment. None of it
// fails the save.
//
// An agent whose harness keeps no conversation under its id, as a Claude
// Code agent that never got a prompt, keeps the id and is marked unfiled. A
// restore resumes it when the agent got its first prompt after the save, and
// otherwise starts it empty and does not say its conversation is gone. Every
// save keeps the id, a shutdown's too: a first prompt can still come, as a
// close can stop before it ends the agent. A restore asks the probe and does
// not watch the panel after the launch, which sees a failure only once its
// window is open.
func (c *Core) Session(ctx context.Context, r Report) (session.Session, SessionGaps) {
	current := c.state().Current
	s, gaps := c.sessionOf(r, true, func(agents []agentPanel) ([]revier.Conversation, []error) {
		return c.conversations(ctx, agents)
	})
	s.Current = c.focusedProject(ctx, r)
	if s.LeftOn() == "" {
		s.Current = current
	}
	s.Current = s.LeftOn()
	return s, gaps
}

// Seen is what a surface's survey saw open, as the session a save would
// record. It asks no probe, since a surface builds it on every refresh: each
// agent's conversation is the one its survey read, and its directory is the
// project's when the survey left it out for being the project's own, as a save
// names it.
//
// It records nothing while a host could not list, since what that host holds
// would be missing.
func (c *Core) Seen(r Report) (session.Session, bool) {
	if len(r.Failed) > 0 {
		return session.Session{}, false
	}
	conversations := map[string]revier.Conversation{}
	for _, v := range r.Views {
		for _, a := range v.Agents {
			held := revier.Conversation{ID: a.State.Session, Dir: a.State.Dir}
			if held.ID != "" && held.Dir == "" {
				held.Dir = v.Project.Path
			}
			conversations[panelKey(a.Ref, a.Panel)] = held
		}
	}
	s, _ := c.sessionOf(r, false, func(agents []agentPanel) ([]revier.Conversation, []error) {
		out := make([]revier.Conversation, len(agents))
		for i, a := range agents {
			out[i] = conversations[panelKey(a.ref, a.panel.ID)]
		}
		return out, nil
	})
	if r.before != nil {
		s.Current = r.before.Current
	}
	s.Current = s.LeftOn()
	return s, true
}

// KeepSeen is what a surface writes as what it last saw, from its survey,
// given last, what it wrote last, and held, a smaller survey kept back. It
// keeps nothing when Seen records nothing, nothing is open, or nothing changed.
// A survey that holds less than last is kept only when the next one agrees: a
// terminal killed before the surface lists as closed, not as failed, for the
// moment before the surface goes too. hold is the survey to keep back for the
// next.
func (c *Core) KeepSeen(r Report, last, held session.Session) (keep session.Session, ok bool, hold session.Session) {
	s, ok := c.Seen(r)
	if !ok || len(s.Projects) == 0 || s.SameAs(last) {
		return session.Session{}, false, session.Session{}
	}
	if lacks(s, last) && !s.SameAs(held) {
		return session.Session{}, false, s
	}
	return s, true, session.Session{}
}

// lacks reports a target that was holds and s does not.
func lacks(s, was session.Session) bool {
	type at struct {
		project revier.ProjectName
		target  revier.TargetName
	}
	has := map[at]bool{}
	for _, p := range s.Projects {
		for _, t := range p.Targets {
			has[at{p.Name, t.Name}] = true
		}
	}
	for _, p := range was.Projects {
		for _, t := range p.Targets {
			if !has[at{p.Name, t.Name}] {
				return true
			}
		}
	}
	return false
}

// focusedProject is the project whose target r found in the window the focus
// authority reports focused, or none. The survey's targets are the word on
// which window is whose: a window bound to a target keeps it after its
// application changes the title, and a terminal is judged through the OS
// window that holds it.
//
// A focus that cannot be read logs a Warn
// "session: focused, ends on the project acted on last" with host and err.
func (c *Core) focusedProject(ctx context.Context, r Report) revier.ProjectName {
	h := c.focusAuthority()
	if h == nil {
		return ""
	}
	focused, err := h.Focused(ctx)
	if err != nil {
		slog.Warn("session: focused, ends on the project acted on last", "host", h.Name(), "err", err)
		return ""
	}
	if focused.IsZero() {
		return ""
	}
	snap := snapshot{}
	for _, in := range r.Instances {
		snap[in.Ref.Host] = append(snap[in.Ref.Host], in)
	}
	for _, v := range r.Views {
		for _, tv := range v.Targets {
			inst, ok := byRef(snap, tv.Ref)
			if !ok {
				continue
			}
			if osw, ok := c.osWindowOf(snap, inst); ok {
				inst = osw
			}
			if key(inst.Ref) == key(focused) {
				return v.Project.Name
			}
		}
	}
	return ""
}

// Lost reports whether the end after what a surface last saw lost something of
// it (LostSteps).
func (c *Core) Lost(seen session.Session, r Report) bool { return len(c.LostSteps(seen, r)) > 0 }

// LostSteps are the targets that what a surface last saw holds and that are not
// open now, or that an agent started since and the person has not reached: such
// a workspace holds none of the conversations of the one before it
// (decisions/0234). r is a survey in which every host here listed, since a host
// that could not list hides what it holds.
func (c *Core) LostSteps(seen session.Session, r Report) []RestoreStep {
	if len(r.Failed) > 0 {
		return nil
	}
	st := c.state()
	return slices.DeleteFunc(c.RestorePlan(seen, r), func(step RestoreStep) bool {
		if step.Action != RestoreRunning {
			return step.Action != RestoreLaunch
		}
		started, unreached := st.UnreachedSince(instanceOf(step, r))
		return !unreached || !started.After(seen.At)
	})
}

// instanceOf is the instance the survey r found the target of step in, or zero.
func instanceOf(step RestoreStep, r Report) revier.TargetRef {
	for _, v := range r.Views {
		if v.Project.Name == step.Project {
			tv, _ := targetView(v, step.Target)
			return tv.Ref
		}
	}
	return revier.TargetRef{}
}

// sessionOf is the walk a save and a snapshot share, so the two cannot disagree
// on the order of the agents, on tabs or on the named agents.
// name is the conversation of each agent panel, in order, with why a probe
// could not say. asks says that each probe is also asked whether its harness
// filed the conversation it named.
func (c *Core) sessionOf(r Report, asks bool,
	name func([]agentPanel) ([]revier.Conversation, []error),
) (session.Session, SessionGaps) {
	byRef := make(map[string]revier.Instance, len(r.Instances))
	for _, inst := range r.Instances {
		byRef[key(inst.Ref)] = inst
	}
	read := map[string]string{}
	for _, v := range r.Views {
		for _, a := range v.Agents {
			read[panelKey(a.Ref, a.Panel)] = a.State.Harness
		}
	}
	harness := func(ref revier.TargetRef, panel revier.Panel, probe revier.AgentProbe) string {
		return c.recordedHarness(probe, read[panelKey(ref, panel.ID)])
	}

	var s session.Session
	var gaps SessionGaps
	// One instance can back two targets. Its agents are recorded once, under
	// the first, or a restore would resume each of them twice.
	recorded := map[string]bool{}
	var agents []agentPanel
	for _, v := range r.Views {
		addressed := make(map[string]revier.TargetName, len(v.Agents))
		for _, a := range v.Agents {
			addressed[panelKey(a.Ref, a.Panel)] = a.Target
		}
		var targets, tabs []session.Target
		for _, tv := range v.Targets {
			// A target with no live ref was not open, and a window is its
			// application's to bring back (decisions/0214).
			if tv.Ref.IsZero() || !c.onRuntime(tv.Ref) {
				continue
			}
			inst, listed := byRef[key(tv.Ref)]
			// A tab's ref is the instance that holds it. Its own panel is
			// recorded under the tab, and the tab after the other targets: a
			// restore that reached the tab first would open the instance for
			// it with none of its agents resumed. Its agent is recorded by
			// harness alone: a restore never resumes it, so
			// its conversation is neither asked for nor counted as recorded.
			if t, ok := v.Project.Target(tv.Name); ok && tabTarget(t) {
				// A listed tab that holds panels is a part of the workspace's
				// layout: its agents are recorded below,
				// under the instance, with their conversations.
				if panelTab(v.Project, t) {
					continue
				}
				tab := session.Target{Name: tv.Name}
				id, open := tabOf(inst, tv.Name)
				for _, panel := range inst.Panels {
					if !open || panel.ID != id {
						continue
					}
					if probe, ok := c.agentProbe(panel); ok {
						tab.Agents = append(tab.Agents, session.Agent{Harness: harness(inst.Ref, panel, probe)})
						gaps.InTab = append(gaps.InTab, fmt.Sprintf("%s:%s", v.Project.Name, tv.Name))
					}
				}
				// A tab its target lists comes back with the instance, so it
				// is no step of a restore: a step would leave it the current
				// tab.
				if !listedTab(v.Project, t) {
					tabs = append(tabs, tab)
				}
				continue
			}
			targets = append(targets, session.Target{Name: tv.Name})
			if !listed || recorded[key(inst.Ref)] {
				continue
			}
			recorded[key(inst.Ref)] = true
			for _, panel := range inst.Panels {
				// A tab's panel is its tab target's, and a restore of the
				// instance would otherwise open it a second time. The panels
				// of a listed tab that holds panels stay here.
				if recordedAsTab(v, inst, panel) {
					continue
				}
				if probe, ok := c.agentProbe(panel); ok {
					agents = append(agents, agentPanel{
						project: len(s.Projects), target: len(targets) - 1,
						ref: inst.Ref, panel: panel, probe: probe,
						addressed: addressed[panelKey(inst.Ref, panel.ID)],
					})
				}
			}
		}
		targets = append(targets, tabs...)
		if len(targets) > 0 {
			s.Projects = append(s.Projects, session.Project{Name: v.Project.Name, Targets: targets})
		}
	}

	named, failed := name(agents)
	gaps.Failed = failed
	for i, a := range agents {
		if named[i].ID == "" {
			gaps.Unnamed = append(gaps.Unnamed, Address(s.Projects[a.project].Name, a.addressed, a.panel.ID))
		}
		t := &s.Projects[a.project].Targets[a.target]
		t.Agents = append(t.Agents, session.Agent{
			Harness: harness(a.ref, a.panel, a.probe), Session: named[i].ID, Dir: named[i].Dir, Name: a.panel.Vars[revier.PanelAgentVar],
			Unfiled: asks && unfiled(a.probe, named[i]),
		})
	}
	return s, gaps
}

// recordedHarness is the harness a save records for an agent the probe
// claims, given the harness its read gave: the probe's name, by which a
// restore finds the probe that resumes it. A probe of the status probe's
// name claims an agent in a panel its project declares an agent's, and names
// it by the program it runs, so the read's harness is recorded: a restore matches it to the named agent of that name,
// and that probe resumes nothing to look up by name.
func (c *Core) recordedHarness(probe revier.AgentProbe, read string) string {
	if c.StatusProbe != nil && probe.Name() == c.StatusProbe.Name() && read != "" {
		return read
	}
	return probe.Name()
}

// recordedAsTab reports whether the panel is the one an open tab target of the
// view records as its own. A panel that names a target no longer a tab, or a
// tab open in another instance, stays with its instance, so its agent is not
// left out of the save. So does every panel of a listed tab that holds panels:
// a restore resumes its agents with the instance.
func recordedAsTab(v revier.ProjectView, inst revier.Instance, panel revier.Panel) bool {
	name := revier.TargetName(panel.Vars[PanelTargetVar])
	if t, ok := v.Project.Target(name); !ok || !tabTarget(t) || panelTab(v.Project, t) {
		return false
	}
	tv, _ := targetView(v, name)
	id, _ := tabOf(inst, name)
	return key(tv.Ref) == key(inst.Ref) && id == panel.ID
}

// SessionGaps is what a save found open and could not record. Unnamed
// addresses the agents recorded without a conversation. Failed holds why a probe could not
// answer at all - claude not on PATH - so those agents are not mistaken for
// the ones no listing could match. InTab addresses the agents that run in a
// tab target, which a restore opens without their conversation.
type SessionGaps struct {
	Unnamed []string
	Failed  []error
	InTab   []string
}

// agentPanel is one panel a probe claimed, and the target of the session being
// recorded that it belongs to.
type agentPanel struct {
	project, target int
	ref             revier.TargetRef
	panel           revier.Panel
	probe           revier.AgentProbe
	addressed       revier.TargetName // the target of the agent's address
}

// conversations asks each resumable probe once, for every panel it claimed
// across the whole save, and returns a conversation per agent panel in order.
// A panel whose probe cannot resume, cannot say, or failed gets a zero one: it
// restores empty, which is not a failure of the save; a probe that failed is
// returned with its error, named.
func (c *Core) conversations(ctx context.Context, agents []agentPanel) ([]revier.Conversation, []error) {
	var failed []error
	out := make([]revier.Conversation, len(agents))
	// Grouped by name, the identity a restore finds a probe by. A probe is an
	// interface value, and one whose dynamic type is not comparable panics as
	// a map key.
	byProbe := map[string][]int{}
	var order []string
	for i, a := range agents {
		if _, ok := a.probe.(revier.Resumable); !ok {
			continue
		}
		name := a.probe.Name()
		if _, seen := byProbe[name]; !seen {
			order = append(order, name)
		}
		byProbe[name] = append(byProbe[name], i)
	}
	for _, name := range order {
		at := byProbe[name]
		panels := make([]revier.Panel, len(at))
		for j, i := range at {
			panels[j] = agents[i].panel
		}
		named, err := agents[at[0]].probe.(revier.Resumable).Sessions(ctx, panels)
		if err == nil && len(named) != len(panels) {
			err = fmt.Errorf("answered %d panels of %d", len(named), len(panels))
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", name, err))
			continue
		}
		for j, i := range at {
			out[i] = named[j]
		}
	}
	return out, failed
}

// unfiled reports whether the harness keeps no conversation under the id its
// probe named.
func unfiled(probe revier.AgentProbe, named revier.Conversation) bool {
	holder, ok := probe.(revier.Holder)
	return ok && named.ID != "" && !holder.Holds(named.ID, named.Dir)
}

// RestorePlan decides what each recorded target means on this machine now. It
// is the whole of restore's policy; the caller walks the plan and presses
// every RestoreLaunch, in order.
//
// Order is the file's, and the caller keeps it: a launch is bound to the
// window that appears after it, so two launches at once are two windows
// neither can be attributed to.
func (c *Core) RestorePlan(s session.Session, r Report) []RestoreStep {
	views := make(map[revier.ProjectName]revier.ProjectView, len(r.Views))
	for _, v := range r.Views {
		views[v.Project.Name] = v
	}

	var plan []RestoreStep
	for _, p := range s.Projects {
		v, known := views[p.Name]
		for _, t := range p.Targets {
			// A file saved before the target listed its tabs holds a step for
			// one of them. The tab opens with its instance now, and a step
			// for it would leave it the current tab, not the active one.
			if tab, ok := v.Project.Target(t.Name); ok && tabTarget(tab) && listedTab(v.Project, tab) {
				continue
			}
			// Every step carries its recorded agents, so a step stepped
			// over can still say which conversations it held.
			step := RestoreStep{Project: p.Name, Target: t.Name, Resumes: resumesOf(t)}
			switch {
			case !known:
				step.Action = RestoreNoProject
			default:
				tv, declared := targetView(v, t.Name)
				switch {
				case v.Invalid != "":
					step.Action = RestoreRefused
				case !declared:
					step.Action = RestoreNoTarget
				case tv.Command:
					step.Action = RestoreCommand
				case tv.Available && !c.runsOnRuntime(tv.Host):
					step.Action = RestoreWindow
				case tv.Reason != "":
					step.Action = RestoreRefused
				case !tv.Available:
					step.Action = RestoreNoHost
				case !tv.Ref.IsZero():
					step.Action = RestoreRunning
				default:
					step.Action = RestoreLaunch
				}
			}
			plan = append(plan, step)
		}
	}
	return plan
}

func targetView(v revier.ProjectView, name revier.TargetName) (revier.TargetView, bool) {
	for _, tv := range v.Targets {
		if tv.Name == name {
			return tv, true
		}
	}
	return revier.TargetView{}, false
}

func resumesOf(t session.Target) []Resume {
	var out []Resume
	for _, a := range t.Agents {
		out = append(out, Resume{Harness: a.Harness, Session: a.Session, Dir: a.Dir, Agent: a.Name, Unfiled: a.Unfiled})
	}
	return out
}

// wouldResume is what a launch of the target would do with a step's recorded
// agents now, for a dry run that says what a restore would do. It lays them
// over the tabs the target lists, as a launch does, and builds the agent tabs
// a launch would add, so the two cannot disagree. A target that lists no tab
// has no agent panel, and every agent is past its layout. A target the launch
// refuses starts no agent, and has no outcome. The second result is the named
// agent each agent recorded with no name would come back as, parallel to the
// outcomes, as Result.As is.
func (c *Core) wouldResume(p Project, name revier.TargetName, resumes []Resume) ([]AgentOutcome, []string) {
	i, ok := p.index(name)
	if !ok {
		return nil, nil
	}
	if p.isTab(i) {
		return inTab(resumes), nil
	}
	host, real, _, err := c.resolveAt(p, i)
	if err != nil {
		return nil, nil
	}
	_, listsTabs := c.tabsHost(real)
	var outcomes []AgentOutcome
	extra := resumes
	if listsTabs {
		tabs, err := p.opening(name, real)
		if err != nil {
			return nil, nil
		}
		_, outcomes, extra = c.resumingTabs(tabs, resumes)
	}
	_, added, chosen := c.agentTabs(host, p, p.layout(real), extra)
	return append(outcomes, added...), append(make([]string, len(outcomes)), chosenAs(extra, chosen)...)
}

// layAgents lays recorded agents over a layout, in order, and says what each
// comes to.
//
// The first recorded agent goes to the first panel declared as an agent, the
// second to the second, and so on. The agents past the declared ones are
// returned: each is added to the open instance as an agent tab, which is what
// `revier agent new` adds, so an agent opened by hand beside a workspace comes
// back the way it was opened.
func (c *Core) layAgents(layout []revier.PanelSpec, resumes []Resume) ([]revier.PanelSpec, []AgentOutcome, []Resume) {
	panels := append([]revier.PanelSpec(nil), layout...)
	var outcomes []AgentOutcome
	n := 0
	for i := range panels {
		if panels[i].Kind != revier.PanelAgent || n == len(resumes) {
			continue
		}
		outcomes = append(outcomes, c.startAgent(&panels[i], resumes[n]))
		n++
	}
	return panels, outcomes, resumes[n:]
}

// startAgent points an agent panel at its recorded directory and conversation,
// and says what the agent comes to.
//
// An agent starts in the directory it worked in, and on its conversation when
// one was recorded and its probe here can resume it. A directory that is gone
// starts the agent empty where the realization starts: its conversation
// resumed there would carry on in the wrong checkout, and its edits would
// land there. Every other way a resume can fail starts the agent empty. A
// conversation its harness does not keep is gone, unless the save found it
// unfiled too: that agent never got a prompt, and is empty.
//
// The conversation is resumed only into a panel that runs its harness: a
// claude conversation laid over an opencode panel would start `opencode
// --resume <claude id>`. A panel no probe claims - a wrapper - is trusted.
func (c *Core) startAgent(spec *revier.PanelSpec, r Resume) AgentOutcome {
	if r.Dir != "" && !dirExists(r.Dir) {
		return AgentDirGone
	}
	if r.Dir != "" {
		spec.Dir = r.Dir
	}
	if r.Session == "" {
		return AgentEmpty
	}
	res, ok := c.resumer(r.Harness)
	if runs := c.harnessOf(*spec); !ok || (runs != "" && r.Harness != "" && runs != r.Harness) {
		return AgentUnresumable
	}
	if holder, ok := res.(revier.Holder); ok && !holder.Holds(r.Session, r.Dir) {
		if r.Unfiled {
			return AgentEmpty
		}
		return AgentConversationGone
	}
	spec.Command = res.ResumeCommand(*spec, r.Session)
	return AgentResumed
}

// resumer is the probe of that name here, when it can resume. With no name it
// is the first probe that can: `revier agent new --resume` names a
// conversation and not the harness that holds it.
func (c *Core) resumer(harness string) (revier.Resumable, bool) {
	for _, probe := range c.Probes {
		res, ok := probe.(revier.Resumable)
		if harness == "" && ok {
			return res, true
		}
		if probe.Name() == harness {
			return res, ok
		}
	}
	return nil, false
}
