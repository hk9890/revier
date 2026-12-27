package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/pkg/revier"
)

// Driving one agent from a script: find it, wait on its state, type into it.
// Which panel may be typed into, and when, is policy, so every refusal is made
// here. A runtime only delivers the text.

var (
	// ErrNoAgent means a project, or one of its targets, holds no agent panel.
	ErrNoAgent = errors.New("no agent panel")

	// ErrNotAgent refuses a panel no probe claims, or one whose foreground is
	// a shell, which holds no agent to type to or read. A probe can still claim a
	// shell, by a marker its agent left, which is why the foreground is checked
	// as well.
	ErrNotAgent = errors.New("not an agent panel")

	// ErrAmbiguous refuses an address that names more than one agent.
	ErrAmbiguous = errors.New("names more than one agent")

	// ErrBlocked refuses a prompt to an agent that is waiting for the human.
	// It shows a question or a permission dialog, where the Enter that submits
	// a prompt picks the highlighted option instead.
	ErrBlocked = errors.New("agent is waiting for an answer")

	// ErrAgentGone means the agent a wait or a prompt was following, or an
	// address names by its panel, is no longer there: it exited, or its panel
	// is closed. What follows it says which.
	ErrAgentGone = errors.New("the agent is gone")

	// ErrNoAnswer means a wait, or a lookup of an agent that its deadline cut,
	// ended while the runtime did not answer. What follows it says why.
	ErrNoAnswer = errors.New("does not answer")

	// ErrNoMessage means nothing here can say what the agent said last: its
	// probe reads no conversation, or it has said nothing yet. It is a normal
	// outcome, and what the agent's panel shows can still be read
	// (revier.Runtime.ReadPanel).
	ErrNoMessage = errors.New("the agent's last message cannot be read")

	// ErrStillIdle means a prompt was delivered and the agent was still at
	// rest, in the idle, done or error state it was in, when Prompt stopped
	// watching it (decisions/0196). The text is in the
	// panel, so prompting again can type it twice.
	ErrStillIdle = errors.New("the agent was still at rest after the prompt was delivered")

	// errUnsubmitted marks a prompt whose text reached the panel and whose
	// Enter did not: typing it again would type the text twice.
	errUnsubmitted = errors.New("the text reached the panel but the Enter did not, so it sits unsent in the composer")
)

// AgentPoll is how often a core whose Poll is zero reads an agent again
// (Core.Poll).
const AgentPoll = 500 * time.Millisecond

// pollEvery is how often an agent is read again.
func (c *Core) pollEvery() time.Duration {
	if c.Poll > 0 {
		return c.Poll
	}
	return AgentPoll
}

// AwayWait is how long a wait with no deadline goes on while the runtime does
// not answer. hc is away for less while an update restarts it.
const AwayWait = 10 * time.Second

// SilentAfter is how long a runtime has not answered when a deadline cuts its
// listing and it counts as silent, not as slow.
const SilentAfter = 2 * time.Second

// ShellWait is how long a shell stands in a panel whose harness was not seen
// before it is what the agent exited to, and not a wrapper's shell between two
// of its programs.
const ShellWait = 10 * time.Second

// KeyGap is the pause between two keys of one SendKeys call. Two keys that reach
// a terminal program in one read are one key to it: an Esc directly before a
// letter is alt and that letter.
const KeyGap = 50 * time.Millisecond

// A prompt's Enter waits until the text stands in the agent's input: an Enter
// that Claude Code reads together with the text in front of it is a part of the
// text and submits nothing, which a busy machine makes likely. EnterPoll is how
// often the input is read for it, and EnterWait how long: a screen the probe
// cannot read never shows the text. EnterCheck is how often it looks meanwhile
// whether the agent is still there. EnterGap is the pause before the Enter for an
// agent whose probe reads no input, and how long a mark in place of the text has
// to stand.
const (
	EnterPoll  = 50 * time.Millisecond
	EnterWait  = 5 * time.Second
	EnterCheck = 500 * time.Millisecond
	EnterGap   = 200 * time.Millisecond
)

// PromptConfirmPolls is how many polls Prompt watches an idle agent for the
// turn it asked for. A runtime reports that text was delivered, never that it
// was read, so an agent leaving idle is the only confirmation there is.
const PromptConfirmPolls = 6

// Agent is one agent panel: the instance holding it, the panel, and what its
// probe read there.
type Agent struct {
	Ref   revier.TargetRef
	Panel revier.Panel
	State revier.AgentState

	// target is the target the agent was found through.
	target revier.TargetName
	// starting is a panel whose harness was not seen yet (harnessSeen). ran
	// says that a program ran in it, and shellSince since when a shell is back
	// in its foreground after that, zero while none is (mayStart).
	starting   bool
	ran        bool
	shellSince time.Time
	// Gone is an agent that ended, or whose panel closed: its program had
	// ended when Agents found it, or it went while WaitAny followed it. State
	// is the last one read, and Panel is zero where the panel closed.
	Gone bool
}

// untils are the statuses a wait can ask for: each state by its name, and
// "stopped", an agent doing no work, at rest, done, failed or waiting for the
// human: what a script that prompted it waits for before it reads the
// result.
var untils = map[string][]revier.Status{
	"idle":    {revier.StatusIdle},
	"working": {revier.StatusWorking},
	"done":    {revier.StatusDone},
	"error":   {revier.StatusError},
	"blocked": {revier.StatusBlocked},
	"stopped": {revier.StatusIdle, revier.StatusDone, revier.StatusError, revier.StatusBlocked},
}

// Until returns the statuses a wait for name ends on.
func Until(name string) ([]revier.Status, error) {
	if s, ok := untils[name]; ok {
		return s, nil
	}
	return nil, fmt.Errorf("unknown status %q: want idle, working, done, error, blocked or stopped", name)
}

// Worst is the one agent a project is summed up by, where a surface has room
// for one: the agent in the most urgent state (revier.Status), and of two in
// that state the first. `revier list` shows it. The second return is false
// for a project with no agent.
func Worst(agents []revier.AgentView) (revier.AgentState, bool) {
	if len(agents) == 0 {
		return revier.AgentState{}, false
	}
	worst := agents[0].State
	for _, a := range agents[1:] {
		if a.State.Status > worst.Status {
			worst = a.State
		}
	}
	return worst, true
}

// Agent finds the agent panel addr names in a project. addr is what follows
// the project in the agent's address: empty, for the project's only agent; a
// target name, for the only agent in that target; or a target and a panel id,
// <target>:<panel>, for that panel of the target, unless a tab of another
// target holds it, whose address it is then. Where
// several agents run in what addr names, the only one that is no named
// agent's is the default agent, and the one meant. A panel whose program ended
// is ErrAgentGone, and the Agent that comes with it holds that panel alone, for
// a caller that reads what the program left.
func (c *Core) Agent(ctx context.Context, p Project, addr string) (Agent, error) {
	a, err := parseAddress(p, addr)
	if err != nil {
		return Agent{}, err
	}
	bound := c.state().Bound[p.Name]
	snap, err := c.panels(ctx)
	if err != nil {
		return Agent{}, err
	}
	reads := newStateWalk()
	defer reads.log()
	return c.agentIn(ctx, snap, reads, p, bound, a)
}

// Addressed is an agent as its address names it: the project, and what
// follows the project (Agent).
type Addressed struct {
	Project Project
	Addr    string
}

// Agents is the agent each of named names, in their order, all from one
// listing. A panel that is not an agent's yet is kept, with no state: its
// harness can still start, and a wait goes on for that. One whose program ended
// is kept as Gone, which ends a wait at once. Every other address that Agent
// refuses refuses them all.
func (c *Core) Agents(ctx context.Context, named []Addressed) ([]Agent, error) {
	addrs := make([]address, len(named))
	for i, n := range named {
		var err error
		if addrs[i], err = parseAddress(n.Project, n.Addr); err != nil {
			return nil, err
		}
	}
	bound := c.state().Bound
	snap, err := c.panels(ctx)
	if err != nil {
		return nil, err
	}
	reads := newStateWalk()
	defer reads.log()
	agents := make([]Agent, len(named))
	for i, n := range named {
		agents[i], err = c.agentIn(ctx, snap, reads, n.Project, bound[n.Project.Name], addrs[i])
		agents[i].Gone = errors.Is(err, ErrAgentGone)
		if err != nil && !agents[i].Gone && !errors.Is(err, ErrNotAgent) {
			return nil, err
		}
		probe, ok := c.agentProbe(agents[i].Panel)
		agents[i].ran, agents[i].starting = ok, !ok || !c.harnessSeen(probe, agents[i].Panel)
	}
	return agents, nil
}

// panels is a listing to find agents in. Agents are panels, and only the
// runtime lists instances with panels, so another host's failure costs nothing.
// A ctx with no deadline gets AwayWait, so a runtime that hangs does not hold
// the caller for good.
func (c *Core) panels(ctx context.Context) (snapshot, error) {
	if _, ends := ctx.Deadline(); !ends {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, AwayWait)
		defer stop()
	}
	asked := time.Now()
	snap, err := c.answered(ctx, nameOf(c.Runtime))
	if err != nil && ctx.Err() != nil && time.Since(asked) >= SilentAfter {
		return nil, c.noAnswer(err)
	}
	if err != nil {
		return nil, err
	}
	snap = c.unseen(ctx, snap)
	// Cut short, unseen leaves in the records it could not ask about.
	return snap, ctx.Err()
}

// agentIn is the agent a names in a listing, as Agent finds it.
func (c *Core) agentIn(ctx context.Context, snap snapshot, reads *probeWalk, p Project, bound Bindings, a address) (Agent, error) {
	scope := c.running(snap, p, bound, a.target)
	if a.target != "" && len(scope) == 0 {
		return Agent{}, fmt.Errorf("%s is not running", a.where)
	}
	if a.byPanel {
		if err := c.inAnotherTab(snap, p, bound, a, scope); err != nil {
			return Agent{}, err
		}
	}

	var found []Agent
	for _, h := range scope {
		for _, panel := range h.inst.Panels {
			if a.byPanel && panel.ID != a.panel {
				continue
			}
			probe, ok := c.agentProbe(panel)
			if !ok {
				if a.byPanel && panel.Ended {
					return Agent{Ref: h.inst.Ref, Panel: panel}, fmt.Errorf("%s: %w: %s", a.where, ErrAgentGone, leftBehind(panel))
				}
				if a.byPanel {
					return Agent{Ref: h.inst.Ref, Panel: panel}, fmt.Errorf("%s is %w: %s", a.where, ErrNotAgent, notAgentReason(panel))
				}
				continue
			}
			found = append(found, Agent{Ref: h.inst.Ref, Panel: panel, State: c.statusOf(ctx, panel, reads.state(ctx, probe, h.inst.Ref, panel)), target: h.target})
		}
	}
	switch {
	case len(found) == 0 && a.byPanel:
		return Agent{}, a.noPanel()
	case len(found) == 0:
		return Agent{}, fmt.Errorf("%s: %w", a.where, ErrNoAgent)
	case len(found) == 1:
		return found[0], nil
	}
	if def, ok := defaultAgent(found); ok && !a.byPanel {
		return def, nil
	}
	return Agent{}, c.ambiguous(snap, p, bound, a.where, found)
}

// address is what follows the project in an agent's address, parsed: where
// is the whole of it, for a refusal to name.
type address struct {
	where   string
	target  revier.TargetName
	panel   revier.PanelID
	byPanel bool
}

// parseAddress refuses an address in a project its file refused, with that
// reason, and one whose target the project does not declare, before any host is
// listed: the removed <project>:<panel> lands here.
func parseAddress(p Project, addr string) (address, error) {
	if p.Invalid != nil {
		return address{}, p.Invalid
	}
	target, panel, byPanel := strings.Cut(addr, ":")
	a := address{where: string(p.Name), target: revier.TargetName(target), panel: revier.PanelID(panel), byPanel: byPanel}
	if addr == "" {
		return a, nil
	}
	a.where += ":" + addr
	if _, ok := p.index(a.target); !ok {
		return address{}, fmt.Errorf("%s has no target %q: an agent's address is <project>, <project>:<target> or <project>:<target>:<panel>", p.Name, target)
	}
	return a, nil
}

// noPanel refuses an address whose panel its target does not hold.
func (a address) noPanel() error {
	return fmt.Errorf("%s: target %q holds no running panel %s", a.where, a.target, a.panel)
}

// inAnotherTab refuses a panel address whose panel sits in a tab of another
// target than the one it names: the tab's target is its one address, and the
// refusal gives it.
func (c *Core) inAnotherTab(snap snapshot, p Project, bound Bindings, a address, scope []held) error {
	tabs := c.tabPlaces(snap, p, bound)
	for _, h := range scope {
		if t := tabs.of(h.inst.Ref, a.panel); t != "" && t != h.target {
			return fmt.Errorf("%s: panel %q is in the tab %s; its address is %s", a.where, a.panel, t, Address(p.Name, t, a.panel))
		}
	}
	return nil
}

// ambiguous refuses where, which names every agent of found, with the
// address of each.
func (c *Core) ambiguous(snap snapshot, p Project, bound Bindings, where string, found []Agent) error {
	tabs := c.tabPlaces(snap, p, bound)
	addrs := make([]string, len(found))
	for i, a := range found {
		t := tabs.of(a.Ref, a.Panel.ID)
		if t == "" {
			t = a.target
		}
		addrs[i] = Address(p.Name, t, a.Panel.ID)
	}
	return fmt.Errorf("%s %w: use one of %s", where, ErrAmbiguous, strings.Join(addrs, ", "))
}

// Address is an agent's address: its project, the target that holds it and
// its panel.
func Address(project revier.ProjectName, target revier.TargetName, panel revier.PanelID) string {
	return string(project) + ":" + string(target) + ":" + panel.String()
}

// places is the target each panel of one project's instances is addressed
// through: the first open tab target, in the project's order, that lists it,
// else the first target whose instance holds it, as running walks them. Each
// is a target Agent finds the panel in, so the address made of it names the
// agent back. The survey labels its agents by the same rule, from the walk
// view does (TestEveryAgentsAddressNamesItBack holds the two together).
type places struct {
	tabs map[string]revier.TargetName
	refs map[string]revier.TargetName
}

func (c *Core) places(snap snapshot, p Project, bound Bindings) places {
	pl := c.tabPlaces(snap, p, bound)
	pl.refs = map[string]revier.TargetName{}
	for _, h := range c.running(snap, p, bound, "") {
		pl.refs[key(h.inst.Ref)] = h.target
	}
	return pl
}

// tabPlaces is places of the open tabs alone: the tabs tabView reports, so
// that a refused tab, or one with no runtime here to open it, places no panel the
// survey labels as its container's.
func (c *Core) tabPlaces(snap snapshot, p Project, bound Bindings) places {
	pl := places{tabs: map[string]revier.TargetName{}}
	if _, ok := c.tabsOf(c.terminal(), false); !ok {
		return pl
	}
	for i := range p.Targets {
		if p.isTab(i) && p.compiled[i].err == nil {
			pl.addTab(c.heldTab(snap, p, i, bound))
		}
	}
	return pl
}

// addTab places the panels of an open tab, each under the first tab that
// lists it.
func (pl places) addTab(tab []held) {
	for _, h := range tab {
		for _, panel := range h.inst.Panels {
			k := panelKey(h.inst.Ref, panel.ID)
			if _, ok := pl.tabs[k]; !ok {
				pl.tabs[k] = h.target
			}
		}
	}
}

// of is the target the panel of the instance ref is addressed through, empty
// for one no target holds.
func (pl places) of(ref revier.TargetRef, panel revier.PanelID) revier.TargetName {
	if t, ok := pl.tabs[panelKey(ref, panel)]; ok {
		return t
	}
	return pl.refs[key(ref)]
}

// label sets the target of each agent that pl places, and leaves the target
// of any other as it is.
func (pl places) label(agents []revier.AgentView) {
	for i, a := range agents {
		if t := pl.of(a.Ref, a.Panel); t != "" {
			agents[i].Target = t
		}
	}
}

// defaultAgent is the only agent of found that carries no named agent's mark.
func defaultAgent(found []Agent) (Agent, bool) {
	var def []Agent
	for _, a := range found {
		if a.Panel.Vars[revier.PanelAgentVar] == "" {
			def = append(def, a)
		}
	}
	if len(def) != 1 {
		return Agent{}, false
	}
	return def[0], true
}

func notAgentReason(panel revier.Panel) string {
	if panel.Kind == revier.PanelShell {
		return "its foreground is a shell, not an agent"
	}
	return "it is no agent panel, and what runs in it is not Claude Code"
}

// held is a running instance and the target it backs.
type held struct {
	target revier.TargetName
	inst   revier.Instance
}

// running lists the instances backing a project's targets, each once, in
// target order; with only set, that target's alone.
func (c *Core) running(snap snapshot, p Project, bound Bindings, only revier.TargetName) []held {
	var out []held
	seen := map[string]bool{}
	for i, t := range p.Targets {
		if only != "" && t.Name != only {
			continue
		}
		if p.isTab(i) {
			// A tab's panels are listed with the instance that holds it, and
			// alone when the tab is asked for by name.
			if only != "" {
				out = append(out, c.heldTab(snap, p, i, bound)...)
			}
			continue
		}
		host, _, m, err := c.resolveAt(p, i)
		if err != nil {
			continue
		}
		if inst, ok := c.locate(snap, p, i, host, m, bound[t.Name]); ok && !seen[key(inst.Ref)] {
			seen[key(inst.Ref)] = true
			out = append(out, held{target: t.Name, inst: inst})
		}
	}
	return out
}

// heldTab is the open tab of the i-th target: the instance that holds it,
// narrowed to the panels of the tab. Every one of them is kept, so the agent
// of a tab that declares its shell first is found.
func (c *Core) heldTab(snap snapshot, p Project, i int, bound Bindings) []held {
	in, _, _, open, err := c.container(snap, p, i, bound)
	if err != nil || !open {
		return nil
	}
	return []held{tabIn(in, p.Targets[i].Name)}
}

// tabIn is the open tab name of the instance in: the panels that carry its
// mark, as every panel of it does.
func tabIn(in revier.Instance, name revier.TargetName) held {
	var panels []revier.Panel
	for _, panel := range in.Panels {
		if panel.Vars[PanelTargetVar] == string(name) {
			panels = append(panels, panel)
		}
	}
	in.Panels = panels
	return held{target: name, inst: in}
}

// agentProbe returns the probe that reads the panel, when the panel is an
// agent's: a probe claims it, its program still runs, and its foreground is
// not a shell.
func (c *Core) agentProbe(panel revier.Panel) (revier.AgentProbe, bool) {
	if panel.Ended || panel.Kind == revier.PanelShell {
		return nil, false
	}
	return c.probeFor(panel)
}

// Wait is WaitAny on the one agent, and returns its last state. An agent that
// is gone is ErrAgentGone, with the reason, and a panel that holds no agent when
// ctx ends is ErrNotAgent, unless the runtime does not answer then.
func (c *Core) Wait(ctx context.Context, a Agent, until []revier.Status) (revier.AgentState, error) {
	agents := []Agent{a}
	_, err := c.WaitAny(ctx, agents, until)
	a = agents[0]
	if a.Gone {
		return a.State, goneFrom(a.Panel)
	}
	if _, ok := c.agentProbe(a.Panel); !ok && ctx.Err() != nil && !errors.Is(err, ErrNoAnswer) {
		return a.State, fmt.Errorf("%w: %s", ErrNotAgent, notAgentReason(a.Panel))
	}
	return a.State, err
}

// WaitAny blocks until the status of one of agents is one of until, and returns
// its place, the first in their order where several match in one listing. An
// agent that is gone ends the wait too, marked Gone: the others still work, so
// it is no error. agents hold the last state read, also when ctx ends first,
// which returns ctx's error. One listing serves all agents of a poll.
//
// A runtime that does not answer ends no agent. The wait goes on to its
// deadline, or for AwayWait where it has none, and is ErrNoAnswer when it ends
// so, also when the deadline cuts a listing asked SilentAfter before. A
// runtime that cannot be used at all (revier.ErrNoRuntime) ends it at once.
func (c *Core) WaitAny(ctx context.Context, agents []Agent, until []revier.Status) (int, error) {
	if i := slices.IndexFunc(agents, func(a Agent) bool { return a.Gone || slices.Contains(until, a.State.Status) }); i >= 0 {
		return i, nil
	}
	_, ends := ctx.Deadline()
	answered := time.Now()
	var away error // why the runtime does not answer, nil while it does
	cut := func() error {
		if away != nil {
			return c.noAnswer(away)
		}
		return ctx.Err()
	}
	for {
		select {
		case <-ctx.Done():
			return -1, cut()
		case <-time.After(c.pollEvery()):
		}
		left := AwayWait
		if !ends {
			left = max(AwayWait-time.Since(answered), c.pollEvery())
		}
		listing, stop := context.WithTimeout(ctx, left)
		asked := time.Now()
		instances, err := c.listed(listing, agents...)
		stop()
		if ctx.Err() != nil {
			// With instances, the runtime answered and the view did not.
			if away == nil && instances == nil && time.Since(asked) >= SilentAfter {
				away = err
			}
			return -1, cut()
		}
		// Logs "instances" at Warn with host and err, and "instances:
		// recovered", as Core.listing does and under its key: once per cause
		// while the runtime does not answer the wait. One the end of revier
		// stopped logs nothing.
		logging.Repeat("instances\x00"+c.Runtime.Name(), "instances", err, "host", c.Runtime.Name())
		away = err
		switch {
		case errors.Is(err, revier.ErrNoRuntime):
			return -1, err
		case err != nil && !ends && time.Since(answered) >= AwayWait:
			return -1, c.noAnswer(away)
		case err != nil:
			continue
		}
		answered = time.Now()
		i, err := c.anyIn(ctx, instances, agents, until)
		if err != nil || i >= 0 {
			return i, err
		}
	}
}

// noAnswer is ErrNoAnswer with why the runtime gave none. One that is away says
// so in why, as in RuntimeErr.
func (c *Core) noAnswer(why error) error {
	if errors.Is(why, revier.ErrRuntimeAway) {
		return awayWait{why}
	}
	return fmt.Errorf("%s %w: %w", c.Runtime.Name(), ErrNoAnswer, why)
}

// awayWait is ErrNoAnswer in the words of the error it holds.
type awayWait struct{ error }

func (awayWait) Is(target error) bool { return target == ErrNoAnswer }
func (a awayWait) Unwrap() error      { return a.error }

// anyIn is one poll of WaitAny: it reads agents from one listing, in order, up
// to the one that ends the wait, and returns its place, -1 for none.
func (c *Core) anyIn(ctx context.Context, instances []revier.Instance, agents []Agent, until []revier.Status) (int, error) {
	reads := newStateWalk()
	defer reads.log()
	for i := range agents {
		a := &agents[i]
		panel, probe, err := c.panelOf(instances, *a)
		a.Panel = panel
		if err != nil && panel.ID != "" && !panel.Ended && a.mayStart() {
			continue
		}
		if err != nil {
			a.Gone = true
			return i, nil
		}
		state := c.statusOf(ctx, panel, reads.state(ctx, probe, a.Ref, panel))
		matched := slices.Contains(until, state.Status)
		if !matched && ctx.Err() != nil {
			// A read the deadline cut says nothing of the agent.
			return -1, ctx.Err()
		}
		a.State, a.starting = state, a.starting && !c.harnessSeen(probe, panel)
		a.ran, a.shellSince = true, time.Time{}
		if matched {
			return i, nil
		}
	}
	return -1, nil
}

// mayStart reports whether the harness of a panel that runs no agent now can
// still start: until it was seen, and for ShellWait once a program ran, which can
// have been a harness that sends no records.
func (a *Agent) mayStart() bool {
	if a.ran && a.shellSince.IsZero() {
		a.shellSince = time.Now()
	}
	return a.starting && (!a.ran || time.Since(a.shellSince) < ShellWait)
}

// harnessSeen reports whether the program in an agent's panel is known to be
// its harness. The probe of the status probe's name claims any program in a
// panel its project declares an agent's, also one that a wrapper runs before
// the harness, so there a record says it.
func (c *Core) harnessSeen(probe revier.AgentProbe, panel revier.Panel) bool {
	return c.StatusProbe == nil || probe.Name() != c.StatusProbe.Name() || c.StatusProbe.Match(panel)
}

// Prompt types one line into an agent and submits it. It refuses an agent that
// is waiting for the human, and one whose state is unknown, since either may
// be showing a dialog the Enter would answer. It refuses an empty or blank
// text too, whose Enter starts no turn that a wait could follow. Text the user
// typed into the agent's input and has not sent goes out together with the
// prompt: nothing here can tell it from a hint the harness draws there.
//
// It returns once an agent at rest (idle, done or error) has left the state
// it was in for another that is not idle, so a following Wait sees the turn
// it asked for rather than the rest before it. An agent not seen to leave it
// answers ErrStillIdle (decisions/0196), unless it said something since: a
// turn can start and end between two reads. One that exited or whose panel
// closed answers ErrAgentGone at once. An agent that was already working queues
// the prompt, and nothing marks its arrival, so Prompt returns once the Enter
// is out.
//
// The Enter follows the text once the input shows it, EnterWait later at the
// latest (awaitTyped). An agent found gone, one that asks something by then
// (ErrBlocked) or whose state is unknown get no Enter, and neither does one
// whose ctx ends: the text is typed and sits unsent, so prompting again would
// type it twice.
func (c *Core) Prompt(ctx context.Context, a Agent, text string) (revier.AgentState, error) {
	switch a.State.Status {
	case revier.StatusBlocked:
		return a.State, fmt.Errorf("%w: it shows a question or a permission dialog, where the Enter that submits a prompt would pick the highlighted option; answer it in the panel, or with agent send-keys", ErrBlocked)
	case revier.StatusUnknown:
		return a.State, errors.New("the agent's state is unknown, so it may be showing a dialog the Enter would answer; agent send-keys reaches it")
	}
	if strings.ContainsAny(text, "\r\n") {
		return a.State, errors.New("a prompt is one line: a newline submits the text early and sends the rest as further prompts")
	}
	if strings.TrimSpace(text) == "" {
		return a.State, errors.New("a prompt has text: an empty Enter starts no turn; agent send-keys sends one")
	}

	composer, reads := c.composerOf(a)
	var before string
	if reads {
		var err error
		if before, err = c.Runtime.ReadPanel(ctx, a.Ref, a.Panel.ID); err != nil {
			return a.State, fmt.Errorf("the panel could not be read, so nothing was typed: %w", err)
		}
	}
	if err := c.Runtime.SendText(ctx, a.Ref, a.Panel.ID, text); err != nil {
		return a.State, err
	}
	if err := c.awaitTyped(ctx, a, composer, before, text); err != nil {
		return a.State, err
	}
	if a.State.Status == revier.StatusWorking {
		// It can have come to rest while the text was on its way. The turn the
		// Enter starts then has to be seen, as that of any agent at rest.
		if now, err := c.reread(ctx, a); err == nil {
			a.State = now
		}
	}
	sent := time.Now()
	if err := c.Runtime.SendText(ctx, a.Ref, a.Panel.ID, "\r"); err != nil {
		// Say so: prompting again would type the text a second time.
		return a.State, fmt.Errorf("%w; submit it there: %w", errUnsubmitted, err)
	}
	if a.State.Status == revier.StatusWorking {
		return a.State, nil
	}
	for range PromptConfirmPolls {
		select {
		case <-ctx.Done():
			return a.State, ErrStillIdle
		case <-time.After(c.pollEvery()):
		}
		// Any other failed read proves nothing about a text already delivered,
		// so it only costs a poll. A probe that failed reads as unknown, not
		// as an error, and is no more proof of a turn.
		s, err := c.reread(ctx, a)
		if errors.Is(err, ErrAgentGone) {
			return a.State, err
		}
		if err == nil && s.Status != a.State.Status && s.Status != revier.StatusIdle && s.Status != revier.StatusUnknown {
			return s, nil
		}
		if err == nil && c.spokeSince(ctx, a, sent) {
			return s, nil
		}
	}
	return a.State, ErrStillIdle
}

// awaitTyped returns once the Enter can follow text, just typed into the agent.
// composer is its probe, where that reads the input, and before the screen as it
// was read directly before the typing. Where composer is nil, or the input
// looked as if it held the text already, the Enter follows after EnterGap.
//
// Else it follows once the input shows the text to its end, or has hidden it
// behind the same mark for EnterGap: more of a long text can be on its way. An
// input that shows neither within EnterWait gets the Enter all the same. None
// follows where the agent has gone or asks something since, or its state is not
// known at the end: the Enter would run the text in the shell the agent left, or
// answer the question.
func (c *Core) awaitTyped(ctx context.Context, a Agent, composer revier.Composer, before, text string) error {
	wait := func(d time.Duration) error {
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w; submit it there: %w", errUnsubmitted, ctx.Err())
		case <-time.After(d):
			return nil
		}
	}
	asks := fmt.Errorf("%w, and it asks something since: %w", errUnsubmitted, ErrBlocked)
	if composer == nil {
		return wait(EnterGap)
	}
	if shown, _ := composer.Shows(before, text); shown == revier.TextShownWhole {
		return wait(EnterGap)
	}
	var hidden string
	var since time.Time // when the input first held hidden
	start := time.Now()
	checked := start
	for time.Since(start) < EnterWait {
		screen, err := c.Runtime.ReadPanel(ctx, a.Ref, a.Panel.ID)
		if errors.Is(err, revier.ErrPanelGone) {
			return fmt.Errorf("%w: its panel is closed", ErrAgentGone)
		}
		shown, holds := composer.Shows(screen, text)
		switch {
		case err != nil:
		case shown == revier.TextShownWhole:
			return nil
		case shown != revier.TextHidden:
			since = time.Time{}
		case since.IsZero() || holds != hidden:
			hidden, since = holds, time.Now()
		case time.Since(since) >= EnterGap:
			return nil
		}
		if time.Since(checked) >= EnterCheck {
			look, cancel := context.WithDeadline(ctx, start.Add(EnterWait))
			now, err := c.reread(look, a)
			cancel()
			checked = time.Now()
			if errors.Is(err, ErrAgentGone) {
				return err
			}
			if now.Status == revier.StatusBlocked {
				return asks
			}
		}
		if err := wait(EnterPoll); err != nil {
			return err
		}
	}
	now, err := c.reread(ctx, a)
	switch {
	case errors.Is(err, ErrAgentGone):
		return err
	case err != nil:
		return fmt.Errorf("%w: %w", errUnsubmitted, err)
	case now.Status == revier.StatusBlocked:
		return asks
	case now.Status == revier.StatusUnknown:
		return fmt.Errorf("%w, and its state is unknown since, so it may be showing a dialog the Enter would answer", errUnsubmitted)
	}
	// Logs "prompt: the text does not show" at Warn with ref and panel: the
	// probe did not find the text in the agent's input within EnterWait, and
	// the Enter follows all the same.
	slog.Warn("prompt: the text does not show", "ref", a.Ref, "panel", a.Panel.ID)
	return nil
}

// spokeSince reports whether the agent's last message is from after t. It is
// false where no probe here reads the conversation.
func (c *Core) spokeSince(ctx context.Context, a Agent, t time.Time) bool {
	said, err := c.Said(ctx, a)
	return err == nil && said.At.After(t)
}

// composerOf is the agent's probe as it reads the composer.
func (c *Core) composerOf(a Agent) (revier.Composer, bool) {
	probe, _ := c.agentProbe(a.Panel)
	composer, ok := probe.(revier.Composer)
	return composer, ok
}

// typedKeys are the keys SendKeys types by name, each as the bytes a terminal sends
// for it.
var typedKeys = map[string]string{
	"esc":       "\x1b",
	"enter":     "\r",
	"tab":       "\t",
	"shift+tab": "\x1b[Z",
	"space":     " ",
	"backspace": "\x7f",
	"up":        "\x1b[A",
	"down":      "\x1b[B",
	"right":     "\x1b[C",
	"left":      "\x1b[D",
	"ctrl+c":    "\x03",
}

// keyBytes is what a terminal sends for the key name names: one of typedKeys, or
// one printable character, which stands for itself.
func keyBytes(name string) (string, error) {
	if b, ok := typedKeys[strings.ToLower(name)]; ok {
		return b, nil
	}
	if r := []rune(name); len(r) == 1 && unicode.IsPrint(r[0]) {
		return name, nil
	}
	names := slices.Sorted(maps.Keys(typedKeys))
	return "", fmt.Errorf("unknown key %q: want one character, or one of %s", name, strings.Join(names, ", "))
}

// SendKeys types the named keys into an agent's panel, in order, gap apart. It
// asks nothing of the agent's state, where Prompt refuses two of them: a key
// is how a dialog is answered and how a working agent is interrupted, and
// the caller named each one. A name that is no key
// refuses them all, so nothing is typed up to a mistake.
//
// An error after the first key says how many keys arrived: sending them again
// would type those twice.
func (c *Core) SendKeys(ctx context.Context, a Agent, names []string, gap time.Duration) error {
	typed := make([]string, len(names))
	for i, name := range names {
		var err error
		if typed[i], err = keyBytes(name); err != nil {
			return err
		}
	}
	for i, b := range typed {
		if i > 0 {
			select {
			case <-ctx.Done():
				return fmt.Errorf("%d of %d keys reached the panel: %w", i, len(typed), ctx.Err())
			case <-time.After(gap):
			}
		}
		if err := c.Runtime.SendText(ctx, a.Ref, a.Panel.ID, b); err != nil {
			return fmt.Errorf("%d of %d keys reached the panel: %w", i, len(typed), err)
		}
	}
	return nil
}

// Said is the last thing the agent said, as its probe reads it
// (revier.Detailed): what `revier agent read` prints. An agent with no
// message to read answers ErrNoMessage; any other error is a probe that broke.
func (c *Core) Said(ctx context.Context, a Agent) (revier.AgentDetail, error) {
	probe, ok := c.agentProbe(a.Panel)
	if !ok {
		return revier.AgentDetail{}, fmt.Errorf("%s is %w: %s", a.Panel.ID, ErrNotAgent, notAgentReason(a.Panel))
	}
	detailed, ok := probe.(revier.Detailed)
	if !ok {
		return revier.AgentDetail{}, fmt.Errorf("%w: the %s probe reads no conversation", ErrNoMessage, probe.Name())
	}
	d, err := detailed.Detail(ctx, a.Panel)
	if errors.Is(err, revier.ErrNoDetail) || (err == nil && d.Message == "") {
		return revier.AgentDetail{}, fmt.Errorf("%w: it has said nothing yet, or its harness lists no conversation for it", ErrNoMessage)
	}
	return d, err
}

// reread reads the agent's panel again, from one listing of the runtime.
func (c *Core) reread(ctx context.Context, a Agent) (revier.AgentState, error) {
	instances, err := c.listed(ctx, a)
	if err != nil {
		return revier.AgentState{}, err
	}
	panel, probe, err := c.panelOf(instances, a)
	if err != nil {
		return revier.AgentState{}, err
	}
	return c.read(ctx, probe, a.Ref, panel), nil
}

// listed is the runtime's instances, without what the person has seen, to look
// for agents in: a panel it lacks is closed. A runtime
// with no core running can list nothing and not fail, so a listing that lacks a
// panel is taken again once the runtime answered for that panel.
func (c *Core) listed(ctx context.Context, agents ...Agent) ([]revier.Instance, error) {
	instances, err := c.Runtime.Instances(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: instances: %w", c.Runtime.Name(), err)
	}
	for _, a := range agents {
		if holds(instances, a) {
			continue
		}
		if _, err := c.Runtime.ReadPanel(ctx, a.Ref, a.Panel.ID); err != nil && !errors.Is(err, revier.ErrPanelGone) {
			return nil, err
		}
		if instances, err = c.Runtime.Instances(ctx); err != nil {
			return nil, fmt.Errorf("%s: instances: %w", c.Runtime.Name(), err)
		}
		break
	}
	instances = c.withoutSeen(ctx, instances)
	// Cut short, withoutSeen leaves in the records it could not ask about.
	return instances, ctx.Err()
}

// holds reports whether a listing has the agent's panel.
func holds(instances []revier.Instance, a Agent) bool {
	return slices.ContainsFunc(instances, func(in revier.Instance) bool {
		_, ok := panelIn(in, a.Panel.ID)
		return ok && in.Ref.ID == a.Ref.ID
	})
}

// panelOf is the agent's panel in a listing, and the probe that reads it. An
// agent that is gone answers ErrAgentGone, with the panel where it is still
// listed.
func (c *Core) panelOf(instances []revier.Instance, a Agent) (revier.Panel, revier.AgentProbe, error) {
	for _, inst := range instances {
		if inst.Ref.ID != a.Ref.ID {
			continue
		}
		if panel, ok := panelIn(inst, a.Panel.ID); ok {
			if probe, ok := c.agentProbe(panel); ok {
				return panel, probe, nil
			}
			return panel, nil, goneFrom(panel)
		}
	}
	return revier.Panel{}, nil, goneFrom(revier.Panel{})
}

// goneFrom is ErrAgentGone for the panel an agent left, zero for one that is
// closed.
func goneFrom(panel revier.Panel) error {
	if panel.ID == "" {
		return fmt.Errorf("%w: its panel is closed", ErrAgentGone)
	}
	return fmt.Errorf("%w: %s", ErrAgentGone, leftBehind(panel))
}

// leftBehind says what the panel of an agent no probe claims any more runs:
// a shell is what the agent exited to, as a panel that holds its window
// shows.
func leftBehind(panel revier.Panel) string {
	if panel.Ended {
		return "its program ended, and its panel shows what it left"
	}
	if panel.Kind == revier.PanelShell {
		return "it exited, and its panel runs a shell now"
	}
	return "what its panel runs now is not Claude Code, and the panel is no agent panel"
}

// Details is what each agent in the views said last, in the views' order, for
// the surface that shows them (revier.Detailed). The panels are
// the ones the last listing found, so a detail asks no host anything; an
// agent that listing did not hold has no detail until the next survey.
//
// A detail is empty for an agent whose probe does not say, and one whose probe
// failed: the detail is display, and the failure is logged rather than shown. A
// probe with nothing to read (revier.ErrNoDetail) has not failed, and is not
// logged either.
//
// The walk's reads, and what the log says of them, are probeWalk's: a cut, or
// a failure every read of a probe shares, is one WARN "detail" for the probe,
// and any other failed read is one for its panel. The surface keeps what an
// agent whose read failed said last, and its status, which the survey reads,
// is unchanged. A panel no longer read, or whose next read has nothing to
// read, writes no "detail: recovered". Where a cut stops one probe, another
// probe's agents are still read.
//
// complete is false when a cut, or a read that answers
// revier.ErrDetailPending, left an agent unread: the caller then does not know
// when every agent spoke.
func (c *Core) Details(ctx context.Context, agents []revier.AgentView) (details []revier.AgentDetail, complete bool) {
	c.seenMu.Lock()
	seen := c.seen
	c.seenMu.Unlock()
	// The agents are indexed first and the listing walked once. Walking the
	// listing per agent costs the instances of every host times the agents of
	// one project, on a surface that asks every refresh.
	wanted := make(map[string][]int, len(agents))
	for i, a := range agents {
		at := panelKey(a.Ref, a.Panel)
		wanted[at] = append(wanted[at], i)
	}
	out := make([]revier.AgentDetail, len(agents))
	walk := newDetailWalk()
	for _, instances := range seen {
		for _, inst := range instances {
			for _, panel := range inst.Panels {
				at, ok := wanted[panelKey(inst.Ref, panel.ID)]
				if !ok {
					continue
				}
				probe, ok := c.agentProbe(panel)
				if !ok {
					continue
				}
				detailed, ok := probe.(revier.Detailed)
				if !ok {
					continue
				}
				var d revier.AgentDetail
				if !walk.read(ctx, probe.Name(), inst.Ref, panel.ID, len(at), func() (err error) {
					d, err = detailed.Detail(ctx, panel)
					return err
				}) {
					continue
				}
				for _, i := range at {
					out[i] = d
				}
			}
		}
	}
	walk.log()
	return out, walk.complete()
}

// StatusWord is an agent state as the surfaces say it, the TUI and the top
// bar alike: a word for the person reading, not the name the JSON carries.
// "blocked" is a field value; "needs you" is what it means. "failed" says
// what the agent did, where "error" reads as revier's own.
func StatusWord(s revier.Status) string {
	switch s {
	case revier.StatusBlocked:
		return "needs you"
	case revier.StatusError:
		return "failed"
	case revier.StatusDone:
		return "done"
	case revier.StatusWorking:
		return "working"
	case revier.StatusIdle:
		return "idle"
	default:
		return "unknown"
	}
}
