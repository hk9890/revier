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
	// shell - the kitty marker outlives the agent in a `--hold` window - which
	// is why the foreground is checked as well.
	ErrNotAgent = errors.New("not an agent panel")

	// ErrAmbiguous refuses an address that names more than one agent.
	ErrAmbiguous = errors.New("names more than one agent")

	// ErrBlocked refuses a prompt to an agent that is waiting for the human.
	// It shows a question or a permission dialog, where the Enter that submits
	// a prompt picks the highlighted option instead.
	ErrBlocked = errors.New("agent is waiting for an answer")

	// ErrAgentGone means the agent a wait or a prompt was following is no
	// longer in its panel: it exited, or its panel is closed. What follows it
	// says which.
	ErrAgentGone = errors.New("the agent is gone")

	// ErrNoWriter means no runtime of this machine holds the agent's panel, so
	// nothing here can type into it.
	ErrNoWriter = errors.New("no runtime here holds the agent's panel")

	// ErrNoMessage means nothing here can say what the agent said last: its
	// probe reads no conversation, the conversation is on another machine, or
	// it has said nothing yet. It is a normal outcome, and what the agent's
	// panel shows can still be read (Screen).
	ErrNoMessage = errors.New("the agent's last message cannot be read")

	// ErrStillIdle means a prompt was delivered and the agent was still at
	// rest, in the idle, done or error state it was in, when Prompt stopped
	// watching it (decisions/0196). The text is in the
	// panel, so prompting again can type it twice.
	ErrStillIdle = errors.New("the agent was still at rest after the prompt was delivered")

	// ErrComposerBusy refuses a prompt to an agent whose input holds text the
	// user typed and has not sent: the Enter would submit both as one message.
	ErrComposerBusy = errors.New("the composer holds text the user has not sent; nothing was typed")

	// errUnsubmitted marks a prompt whose text reached the panel and whose
	// Enter did not: typing it again would type the text twice.
	errUnsubmitted = errors.New("the text reached the panel but the Enter did not, so it sits unsent in the composer")
)

// AgentPoll is how often a core whose Poll is zero reads an agent again
// (Core.Poll). LinkPoll is how often a link's agent is read again, whose
// every read is an ssh to its host.
const (
	AgentPoll = 500 * time.Millisecond
	LinkPoll  = 2 * time.Second
)

// KeyGap is the pause between two keys of one SendKeys call. Two keys that reach
// a terminal program in one read are one key to it: an Esc directly before a
// letter is alt and that letter.
const KeyGap = 50 * time.Millisecond

// A prompt's Enter waits until the text stands in the agent's input: an Enter
// that Claude Code reads together with the text in front of it is a part of the
// text and submits nothing, which a busy machine makes likely. EnterPoll is how
// often the input is read for it, and EnterWait how long: a screen the probe
// cannot read never shows the text. EnterCheck is how often it looks meanwhile
// whether the agent is still there, a link's as often as LinkPoll. EnterGap is the pause before the Enter for an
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

	// target is the target the agent was found through, empty for a link's
	// agent no target here holds.
	target revier.TargetName
	// link is set for an agent of a link: its state is its host's to say.
	link *Project
}

// PollOf is how often the agent is read again: over ssh for a link's.
func (c *Core) PollOf(a Agent) time.Duration { return c.pollOf(a.link != nil) }

// pollOf is how often an agent is read again, a link's or another.
func (c *Core) pollOf(link bool) time.Duration {
	switch {
	case link:
		return LinkPoll
	case c.Poll > 0:
		return c.Poll
	}
	return AgentPoll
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
// agent's is the default agent, and the one meant.
func (c *Core) Agent(ctx context.Context, p Project, addr string) (Agent, error) {
	a, err := parseAddress(p, addr)
	if err != nil {
		return Agent{}, err
	}
	bound := c.state().Bound[p.Name]
	// Agents are panels, and only the runtime and the served processes
	// list instances with panels.
	snap, err := c.answered(ctx, nameOf(c.Runtime), nameOf(c.Served))
	if err != nil {
		return Agent{}, err
	}
	snap = c.unseen(ctx, snap)
	scope := c.running(snap, p, bound, a.target)
	if a.target != "" && len(scope) == 0 {
		return Agent{}, fmt.Errorf("%s is not running", a.where)
	}
	if a.byPanel {
		if err := c.inAnotherTab(snap, p, bound, a, scope); err != nil {
			return Agent{}, err
		}
	}
	if p.Remote != nil {
		return c.linkAgent(ctx, p, a, scope, snap, bound)
	}

	var found []Agent
	// One walk over the panels: a cut, or a failure their probe's shared
	// source gives every panel, is one line, as probeReads.log says.
	reads := probeReads{}
	defer reads.log()
	for _, h := range scope {
		for _, panel := range h.inst.Panels {
			if a.byPanel && panel.ID != a.panel {
				continue
			}
			probe, ok := c.agentProbe(panel)
			if !ok {
				if a.byPanel {
					return Agent{}, fmt.Errorf("%s is %w: %s", a.where, ErrNotAgent, notAgentReason(panel))
				}
				continue
			}
			found = append(found, Agent{Ref: h.inst.Ref, Panel: panel, State: c.statusOf(ctx, panel, reads.read(ctx, probe, h.inst.Ref, panel)), target: h.target})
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

// parseAddress refuses an address whose target the project does not declare
// before any host is listed: the removed <project>:<panel> lands here.
func parseAddress(p Project, addr string) (address, error) {
	target, panel, byPanel := strings.Cut(addr, ":")
	a := address{where: string(p.Name), target: revier.TargetName(target), panel: revier.PanelID(panel), byPanel: byPanel}
	if addr == "" {
		return a, nil
	}
	a.where += ":" + addr
	if _, local := p.LocalOnly[a.target]; local {
		return address{}, p.noTarget(a.target)
	}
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
// address of each. An agent no target holds - a link's tab moved to another
// window - has none, and is named by its panel, which only the agent list
// reaches.
func (c *Core) ambiguous(snap snapshot, p Project, bound Bindings, where string, found []Agent) error {
	tabs := c.tabPlaces(snap, p, bound)
	var addrs, loose []string
	for _, a := range found {
		t := tabs.of(a.Ref, a.Panel.ID)
		if t == "" {
			t = a.target
		}
		if t != "" {
			addrs = append(addrs, Address(p.Name, t, a.Panel.ID))
		} else {
			loose = append(loose, a.Panel.ID.String())
		}
	}
	var hints []string
	if len(addrs) > 0 {
		hints = append(hints, "use one of "+strings.Join(addrs, ", "))
	}
	if len(loose) > 0 {
		hints = append(hints, fmt.Sprintf("no target of %s holds panel %s, which only the agent list reaches", p.Name, strings.Join(loose, ", ")))
	}
	return fmt.Errorf("%s %w: %s", where, ErrAmbiguous, strings.Join(hints, "; "))
}

// Address is an agent's address: its project, the target that holds it and
// its panel. A panel id is one process's - a kitty window
// id is - and the target names the process, so the three name one agent.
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
		if inst, ok := c.served(snap, p, i); ok && !seen[key(inst.Ref)] {
			seen[key(inst.Ref)] = true
			out = append(out, held{target: t.Name, inst: inst})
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
// of a tab that declares its shell first is found. They are the panels that
// carry the tab's mark, and the ones the runtime lists in the tab of the first
// of those: the mark of Open is best effort, so the panel that created the
// instance can be without it while the one split in after it has it.
func (c *Core) heldTab(snap snapshot, p Project, i int, bound Bindings) []held {
	in, _, tab, open, err := c.container(snap, p, i, bound)
	if err != nil || !open {
		return nil
	}
	return []held{tabIn(in, p.Targets[i].Name, tab)}
}

// tabIn is the open tab name of the instance in, whose first panel is tab.
func tabIn(in revier.Instance, name revier.TargetName, tab revier.PanelID) held {
	sameTab := tabAt(in, tab)
	var panels []revier.Panel
	for _, panel := range in.Panels {
		if panel.Vars[PanelTargetVar] == string(name) || slices.Contains(sameTab, panel.ID) {
			panels = append(panels, panel)
		}
	}
	in.Panels = panels
	return held{target: name, inst: in}
}

// linkPanel is a panel of a link as the probes read it: with no
// declaration of an agent. The link declares the agent on its host, and the
// panel here runs the ssh that reaches it, so the declaration would make the
// ssh an agent beside the one the host reports. agentProbe reads a panel
// with the link's mark (revier.PanelLinkVar) so wherever it is; the callers
// that know the panel's project is a link read it so too, for a panel an
// older build opened without the mark.
func linkPanel(panel revier.Panel) revier.Panel {
	if _, declared := panel.Vars[revier.PanelKindVar]; !declared {
		return panel
	}
	panel.Vars = maps.Clone(panel.Vars)
	delete(panel.Vars, revier.PanelKindVar)
	return panel
}

// agentProbe returns the probe that reads the panel, when the panel is an
// agent's: a probe claims it and its foreground is not a shell. A panel the
// core opened for a link is asked about as linkPanel says, whatever project's
// window holds it now: a tab moved into a local project's window still runs
// the ssh, whose agent is the link's host's to report.
func (c *Core) agentProbe(panel revier.Panel) (revier.AgentProbe, bool) {
	if panel.Kind == revier.PanelShell {
		return nil, false
	}
	if panel.Vars[revier.PanelLinkVar] != "" {
		panel = linkPanel(panel)
	}
	return c.probeFor(panel)
}

// Wait blocks until the agent's status is one of until, and returns the state
// that matched. When ctx ends first it returns ctx's error with the last state
// read, which is how a caller tells a timeout from a failure.
func (c *Core) Wait(ctx context.Context, a Agent, until []revier.Status, poll time.Duration) (revier.AgentState, error) {
	state := a.State
	for !slices.Contains(until, state.Status) {
		select {
		case <-ctx.Done():
			return state, ctx.Err()
		case <-time.After(poll):
		}
		next, err := c.reread(ctx, a)
		if err != nil {
			// A host call cut short by the deadline is the deadline.
			if ctx.Err() != nil {
				return state, ctx.Err()
			}
			return state, err
		}
		state = next
	}
	return state, nil
}

// StartedAgent is the agent addr names in p, once its harness has started.
// The panel of a new agent tab is a shell until then, so a panel that is not
// an agent's is looked up again, as often as Wait reads an agent of p, until
// ctx ends, and the refusal it ended on is returned. Only a panel address is
// refused with ErrNotAgent: an address with no agent in it fails at once.
func (c *Core) StartedAgent(ctx context.Context, p Project, addr string) (Agent, error) {
	var notAgent error
	for {
		a, err := c.Agent(ctx, p, addr)
		switch {
		case errors.Is(err, ErrNotAgent):
			notAgent = err
		case err != nil && ctx.Err() != nil && notAgent != nil:
			// The deadline cut the lookup short: the panel is still what the
			// last lookup found.
			return Agent{}, notAgent
		default:
			return a, err
		}
		select {
		case <-ctx.Done():
			return Agent{}, notAgent
		case <-time.After(c.pollOf(p.Remote != nil)):
		}
	}
}

// Prompt types one line into an agent and submits it. It refuses an agent that
// is waiting for the human, and one whose state is unknown, since either may
// be showing a dialog the Enter would answer. It refuses an empty or blank
// text too, whose Enter starts no turn that a wait could follow. An agent
// whose composer holds the user's unsent text is refused with ErrComposerBusy.
// The panel is read for it directly before the text is typed: what the caller
// read earlier misses a user who started to type since.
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
// (ErrBlocked) or whose state is unknown, and one whose input the user typed
// into meanwhile get no Enter, and neither does one whose ctx ends: the text is
// typed and sits unsent, so prompting again would type it twice.
func (c *Core) Prompt(ctx context.Context, a Agent, text string, poll time.Duration) (revier.AgentState, error) {
	w, err := c.writer(a)
	if err != nil {
		return a.State, err
	}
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
		// With the scrollback: without it, a runtime gives the view the user
		// scrolled to, which can show no composer.
		if before, err = w.ReadPanel(ctx, a.Ref, a.Panel.ID, true); err != nil {
			return a.State, fmt.Errorf("the composer could not be read, so nothing was typed: %w", err)
		}
		if composer.HoldsDraft(before) {
			return a.State, ErrComposerBusy
		}
	}
	if err := w.SendText(ctx, a.Ref, a.Panel.ID, text); err != nil {
		return a.State, err
	}
	if err := c.awaitTyped(ctx, w, a, composer, before, text); err != nil {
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
	if err := w.SendText(ctx, a.Ref, a.Panel.ID, "\r"); err != nil {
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
		case <-time.After(poll):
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
// follows where the user typed behind the text, as it would submit both, and
// none where the agent has gone or asks something since, or its state is not
// known at the end: the Enter would run the text in the shell the agent left, or
// answer the question.
func (c *Core) awaitTyped(ctx context.Context, w revier.Runtime, a Agent, composer revier.Composer, before, text string) error {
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
	every := max(EnterCheck, c.pollOf(a.link != nil))
	for time.Since(start) < EnterWait {
		screen, err := w.ReadPanel(ctx, a.Ref, a.Panel.ID, true)
		if errors.Is(err, revier.ErrPanelGone) {
			return fmt.Errorf("%w: its panel is closed", ErrAgentGone)
		}
		shown, holds := composer.Shows(screen, text)
		switch {
		case err != nil:
		case shown == revier.TextShownWhole:
			return nil
		case shown == revier.TextMixed:
			return fmt.Errorf("%w: the user typed behind it since", errUnsubmitted)
		case shown != revier.TextHidden:
			since = time.Time{}
		case since.IsZero() || holds != hidden:
			hidden, since = holds, time.Now()
		case time.Since(since) >= EnterGap:
			return nil
		}
		if time.Since(checked) >= every {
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
// false where no probe here reads the conversation, a linked agent's
// included.
func (c *Core) spokeSince(ctx context.Context, a Agent, t time.Time) bool {
	said, err := c.Said(ctx, a)
	return err == nil && said.At.After(t)
}

// composerOf is the agent's probe as it reads the composer. The panel of a
// link's agent runs an ssh, which no probe claims as the agent, so its probe
// is the one of the harness the host reported.
func (c *Core) composerOf(a Agent) (revier.Composer, bool) {
	probe, _ := c.agentProbe(a.Panel)
	if a.link != nil {
		probe = nil
		for _, p := range c.Probes {
			if p.Name() == a.State.Harness {
				probe = p
				break
			}
		}
	}
	composer, ok := probe.(revier.Composer)
	return composer, ok
}

// writer is the runtime as it types into the agent's panel.
func (c *Core) writer(a Agent) (revier.Runtime, error) {
	if c.Runtime == nil || a.Ref.Host != c.Runtime.Name() {
		return nil, fmt.Errorf("%w: %s", ErrNoWriter, a.Ref.Host)
	}
	return c.Runtime, nil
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
	w, err := c.writer(a)
	if err != nil {
		return err
	}
	typed := make([]string, len(names))
	for i, name := range names {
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
		if err := w.SendText(ctx, a.Ref, a.Panel.ID, b); err != nil {
			return fmt.Errorf("%d of %d keys reached the panel: %w", i, len(typed), err)
		}
	}
	return nil
}

// Said is the last thing the agent said, as its probe reads it
// (revier.Detailed): what `revier agent read` prints. An agent with no
// message to read answers ErrNoMessage; any other error is a probe that broke.
func (c *Core) Said(ctx context.Context, a Agent) (revier.AgentDetail, error) {
	if a.link != nil {
		return revier.AgentDetail{}, fmt.Errorf("%w: its conversation is on %s", ErrNoMessage, a.link.Remote.Host)
	}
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

// reread reads the agent's panel again, from one listing of its host.
func (c *Core) reread(ctx context.Context, a Agent) (revier.AgentState, error) {
	if a.link != nil {
		return c.rereadLink(ctx, a)
	}
	var host revier.Host
	for _, h := range c.allHosts() {
		if h.Name() == a.Ref.Host {
			host = h
		}
	}
	if host == nil {
		return revier.AgentState{}, fmt.Errorf("%w: no host named %q", ErrNoHost, a.Ref.Host)
	}
	instances, err := host.Instances(ctx)
	if err != nil {
		return revier.AgentState{}, fmt.Errorf("%s: instances: %w", host.Name(), err)
	}
	if c.Runtime != nil && host.Name() == c.Runtime.Name() {
		instances = c.withoutSeen(ctx, instances)
	}
	for _, inst := range instances {
		if inst.Ref.ID != a.Ref.ID {
			continue
		}
		for _, panel := range inst.Panels {
			if panel.ID != a.Panel.ID {
				continue
			}
			if probe, ok := c.agentProbe(panel); ok {
				return c.read(ctx, probe, inst.Ref, panel), nil
			}
			return revier.AgentState{}, fmt.Errorf("%w: %s", ErrAgentGone, leftBehind(panel))
		}
	}
	return revier.AgentState{}, fmt.Errorf("%w: its panel is closed", ErrAgentGone)
}

// leftBehind says what the panel of an agent no probe claims any more runs:
// a shell is what the agent exited to, as a panel that holds its window
// shows.
func leftBehind(panel revier.Panel) string {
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
// A detail is empty for an agent whose probe does not say, one on another
// machine, and one whose probe failed: the detail is display, and the failure
// is logged rather than shown. A probe with nothing to read
// (revier.ErrNoDetail) has not failed, and is not logged either.
//
// A failed read is one WARN "detail" per panel and distinct err, with probe,
// ref and panel. The surface keeps what that agent said last, and its
// status, which the survey reads, is unchanged. The first read of that panel
// that succeeds writes "detail: recovered"; a panel no longer read, or whose
// next read has nothing to read, writes none.
//
// A read whose error is the ctx's end cuts its probe: the probe is not asked
// again in this walk, and its agents not yet read stay empty. A read that fails
// for another cause after the deadline is logged as its own. The cut is logged
// once per probe, not once per agent: a probe that reads every panel through
// one shared source fails each read after a cut at once. The cut writes one
// WARN "detail" with err errCut and probe. cut is the error of the read that
// the deadline ended. read, failed and unread count the probe's agents that
// were read, whose read failed, and that were not read. Its "detail: recovered"
// comes at the next walk that reads that probe with no cut. Another probe's
// agents are still read.
//
// A read that answers revier.ErrDetailPending is not logged, and its agent
// counts as unread. complete is false when a cut or such a read left an agent
// unread: the caller then does not know when every agent spoke.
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
	complete = true
	walked := map[string]*probeWalk{}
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
				w := walked[probe.Name()]
				if w == nil {
					w = &probeWalk{}
					walked[probe.Name()] = w
				}
				if w.cut != "" {
					w.unread += len(at)
					continue
				}
				d, err := detailed.Detail(ctx, panel)
				switch {
				case errors.Is(err, revier.ErrDetailPending):
					w.unread += len(at)
					complete = false
					continue
				// A probe with nothing to read is a normal outcome and says
				// nothing to the log: a panel whose harness lists no session,
				// and a session that has not spoken yet, are both ordinary.
				case errors.Is(err, revier.ErrNoDetail):
				case ctx.Err() != nil && errors.Is(err, ctx.Err()):
					w.cut, w.unread = err.Error(), w.unread+len(at)
					complete = false
					continue
				default:
					logging.Repeat("detail\x00"+probe.Name()+"\x00"+key(inst.Ref)+"\x00"+string(panel.ID), "detail", err, "probe", probe.Name(), "ref", inst.Ref, "panel", panel.ID)
					if err != nil {
						w.failed += len(at)
						continue
					}
					for _, i := range at {
						out[i] = d
					}
				}
				w.read += len(at)
			}
		}
	}
	for name, w := range walked {
		// A walk that read nothing and was not cut says nothing about the cut:
		// it must not write the "detail: recovered" of one.
		if w.cut == "" && w.read+w.failed == 0 {
			continue
		}
		var err error
		if w.cut != "" {
			err = errCut
		}
		logging.Repeat("detail\x00cut\x00"+name, "detail", err, "probe", name, "read", w.read, "failed", w.failed, "unread", w.unread, "cut", w.cut)
	}
	return out, complete
}

// errCut is the err of the line for a probe a walk's ctx cut: one text
// whatever the read that was cut said, so an outage writes one line.
var errCut = errors.New("the walk's deadline passed: its agents not yet read keep what they said before")

// probeWalk is what one walk of Details read through one probe: the agents
// read, whose reads failed, and left unread after a cut, and the error of the
// cut read.
type probeWalk struct {
	read, failed, unread int
	cut                  string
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
