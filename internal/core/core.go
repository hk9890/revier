// Package core holds everything that is not tool-specific: matching instances
// against realizations, choosing which realization wins, run-or-raise, and
// toggle-back. Adapters implement a few methods per port and hold no policy,
// so this package is where behaviour is pinned and where most tests point.
package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

var (
	// ErrNoHost is returned when no configured host can realize a target.
	// It is a normal outcome, not a failure: a window-only target on a machine
	// with no WindowController reports this rather than erroring at the
	// keystroke.
	ErrNoHost = errors.New("no host can realize this target")

	// ErrNoTarget is returned for a name the project does not declare.
	ErrNoTarget = errors.New("no such target")

	// ErrUnboundedMatch rejects a realization whose match constrains nothing.
	// Such a match would select the first instance the host happens to list.
	ErrUnboundedMatch = errors.New("realization match constrains nothing")
)

// Core orchestrates hosts and probes. Runtime may be nil on a machine with no
// usable terminal, and Window may be nil on one with no window control;
// targets degrade individually rather than the product failing as a whole.
// View shows the runtime's instances, and is nil where
// nothing shows them: a press then starts what is missing and focuses
// nothing, and nothing reports the runtime's focus.
type Core struct {
	Runtime revier.Runtime
	View    revier.View
	Window  revier.WindowController
	Probes  []revier.AgentProbe

	// StatusProbe gives the status of every agent whose panel it claims, as
	// the panel's OSC 7501 records say it (decisions/0228): its read replaces
	// the status of the probe that matched the panel, and that probe keeps
	// every other field, such as the session.
	// It claims a panel no probe of Probes claims only where Probes lists
	// it. Nil keeps each probe's own status.
	StatusProbe revier.AgentProbe

	// Served lists what `revier agent exec` started here for a terminal on
	// another machine, where no runtime of this machine holds it
	// (decisions/0084). Its instances are matched by a target's runtime
	// realization and probed beside the instance the runtime holds. It opens
	// and focuses nothing, and no target resolves to it. Nil without one.
	Served revier.Host

	// Self reports a panel this process runs under: the panel's process is
	// this process or one of its ancestors. Shutdown puts the steps that
	// would end this process last (CloseLast), so a shutdown run from a
	// terminal of a workspace closes everything else before its own
	// terminal. Reading a process's ancestors is a fact about this machine,
	// so the wiring supplies it; nil keeps a plan's order.
	Self func(revier.Panel) bool

	// Run runs a command target's argv in dir to its end, and returns why it
	// failed: its exit status and what it said, or the end of ctx, wrapped
	// as "<ctx's error>: <what it said>" when it said something. Starting a
	// process is a fact about this machine, so the wiring supplies it; nil
	// refuses the press of every command target.
	Run func(ctx context.Context, argv []string, dir string) error

	// SwitchPopup tells the popup's surface to switch its list, over the
	// socket that surface listens on, and fails when no
	// surface listens. The socket is a fact about this machine, so the wiring
	// supplies it; nil leaves the second press the raise of the popup.
	SwitchPopup func(ctx context.Context) error

	// PickPopup tells the popup's surface what a press picked (PopupPick),
	// over the same socket as SwitchPopup, and fails when no surface
	// listens. Nil leaves a press that picks the raise of the popup alone.
	PickPopup func(ctx context.Context, pick PopupPick) error

	// FocusedPopup tells the popup's surface the project of the window the
	// key was pressed over, before the press raises the hidden popup, over
	// the same socket as SwitchPopup. It fails when no surface listens. Nil
	// leaves the raise on the row the hide left.
	FocusedPopup func(ctx context.Context, project revier.ProjectName) error

	// GoPopup tells the popup's surface to run a target for the row under
	// its cursor (GoInPopup), over the same socket as SwitchPopup. It fails
	// when no surface listens.
	GoPopup func(ctx context.Context, target revier.TargetName) error

	// Machine is this machine's name, as `uname -n` prints it: the first half
	// of the tag a link's panel gives what it starts on a host. Empty reads
	// it from the kernel.
	Machine string

	// Remotes are the revier installations on other machines, by host
	// (decisions/0040). NewRemote makes one for a host not yet here - a
	// link written while the surface runs, or a host the remote screen asks
	// about - and the result is kept. With no NewRemote, a host with no
	// entry is reported unreachable, not refused.
	Remotes   map[string]revier.Remote
	NewRemote func(host string) revier.Remote
	remotesMu sync.Mutex
	// down is each linked host that gave no answer to its last survey, and
	// why (HostDownFor). Guarded by remotesMu.
	down map[string]hostDown

	// seen is the last listing of every host: where Details finds an agent's
	// panel, so a detail costs no listing of its own.
	seen   snapshot
	seenMu sync.Mutex

	// windows is the window host's listing in the last report Settle took,
	// and listedWindows whether there was one: what a window must be new
	// since to be claimed. Guarded by seenMu.
	windows       []revier.Instance
	listedWindows bool
	// settled is the projects of the last report Settle took: the late
	// launches a bind can tell are this process's own. Guarded by seenMu.
	settled []Project

	// Ledger is the state and the events of this installation: where every
	// operation reads what was learned at runtime, and where it writes. Nil
	// remembers nothing.
	Ledger Ledger

	// KeyBinder reads the desktop's keyboard shortcuts. It is not a Host: it
	// provides no instances and takes no part in run-or-raise, and a machine
	// with no desktop leaves it nil.
	KeyBinder revier.KeyBinder

	// TermKeys reads the keys the terminal holds for revier: the second key
	// store, beside the desktop's. Nil leaves `revier
	// setup` with no terminal.
	TermKeys revier.TermKeys

	// WindowRules reads the window host's placement rules, the popup's among
	// them. Nil leaves `revier setup` with no rules.
	WindowRules revier.WindowRules

	// ShellPanel reads revier's extension of the desktop shell's top bar.
	// Nil leaves `revier setup` with no panel button.
	ShellPanel revier.ShellPanel

	// Poll is how often an agent of this machine is read again: the
	// interval PollOf gives Wait and Prompt, and StartedAgent's. Zero is
	// AgentPoll. A link's agent is read every LinkPoll whatever Poll is.
	Poll time.Duration
}

// WithRuntime is the same core over another runtime and the view that shows
// it. It is a new core and not a changed field, so a survey still running on
// the old one reads the runtime it started with, and the two never share a
// mutable map: the remotes known so far are copied.
func (c *Core) WithRuntime(rt revier.Runtime, view revier.View) *Core {
	out := c.clone()
	out.Runtime, out.View = rt, view
	return out
}

// WithLedger is the same core over another ledger: a new core, as
// WithRuntime's is. A surface uses it for a restore whose writes it wants to
// hear of.
func (c *Core) WithLedger(l Ledger) *Core {
	out := c.clone()
	out.Ledger = l
	return out
}

// clone copies what a core is configured with and the window listing it last
// settled, which is of the window host and so stands for the copy too.
func (c *Core) clone() *Core {
	c.remotesMu.Lock()
	defer c.remotesMu.Unlock()
	c.seenMu.Lock()
	defer c.seenMu.Unlock()
	return &Core{
		Runtime:       c.Runtime,
		View:          c.View,
		Window:        c.Window,
		Probes:        c.Probes,
		StatusProbe:   c.StatusProbe,
		Served:        c.Served,
		Self:          c.Self,
		Run:           c.Run,
		SwitchPopup:   c.SwitchPopup,
		PickPopup:     c.PickPopup,
		FocusedPopup:  c.FocusedPopup,
		GoPopup:       c.GoPopup,
		Machine:       c.Machine,
		Remotes:       maps.Clone(c.Remotes),
		down:          maps.Clone(c.down),
		NewRemote:     c.NewRemote,
		windows:       c.windows,
		listedWindows: c.listedWindows,
		settled:       c.settled,
		Ledger:        c.Ledger,
		KeyBinder:     c.KeyBinder,
		TermKeys:      c.TermKeys,
		WindowRules:   c.WindowRules,
		ShellPanel:    c.ShellPanel,
		Poll:          c.Poll,
	}
}

// hosts returns the configured hosts, window first so the default resolution
// rule and the focus question both read it first.
func (c *Core) hosts() []revier.Host {
	var out []revier.Host
	if c.Window != nil {
		out = append(out, c.Window)
	}
	if c.Runtime != nil {
		out = append(out, c.terminal())
	}
	return out
}

// allHosts is every host a snapshot lists: the configured ones, and the served
// processes.
func (c *Core) allHosts() []revier.Host {
	out := c.hosts()
	if c.Served != nil {
		out = append(out, c.Served)
	}
	return out
}

// served is the instance of the served processes that the i-th target's
// runtime realization matches.
func (c *Core) served(snap snapshot, p Project, i int) (revier.Instance, bool) {
	if c.Served == nil || p.Targets[i].Runtime == nil {
		return revier.Instance{}, false
	}
	return find(snap, c.Served, p.compiled[i].runtime)
}

// Resolve reports which host and realization serve a target. It returns
// ErrNoHost when the target declares no realization for any configured host.
func (c *Core) Resolve(t revier.Target) (revier.Host, revier.Realization, error) {
	host, real, _, err := c.resolve(t)
	if err != nil {
		return nil, revier.Realization{}, noHost{err: err, target: t.Name, reason: noHostReason(t)}
	}
	return host, real, nil
}

// noHost is ErrNoHost for one target: which target, of which project, and the
// kind of host it lacks. The message is built when it is read: a survey
// resolves every target on every refresh, and drops this error for each one
// no host here can realize.
type noHost struct {
	err     error
	target  revier.TargetName
	project revier.ProjectName
	reason  string
}

func (e noHost) Error() string {
	if e.project == "" {
		return fmt.Sprintf("%v: target %q %s", e.err, e.target, e.reason)
	}
	return fmt.Sprintf("%v: target %q of project %q %s", e.err, e.target, e.project, e.reason)
}

func (e noHost) Unwrap() error { return e.err }

// noHostReason says which kind of host a target that resolved to none needs.
func noHostReason(t revier.Target) string {
	switch {
	case t.Window != nil && t.Runtime != nil:
		return "has a window and a runtime realization, and neither a window host nor a runtime is configured or available"
	case t.Window != nil:
		return "has only a window realization, and no window host is configured or available"
	case t.Runtime != nil:
		return "has only a runtime realization, and no runtime is configured or available"
	}
	return "declares no realization"
}

// resolve is Resolve plus which side of the host split answered, so the caller
// can pick the compiled match that belongs to the winning realization.
func (c *Core) resolve(t revier.Target) (revier.Host, revier.Realization, revier.HostKind, error) {
	hasWindow := c.Window != nil && t.Window != nil
	hasRuntime := c.Runtime != nil && t.Runtime != nil

	switch {
	case t.Prefer == revier.HostRuntime && hasRuntime:
		return c.terminal(), *t.Runtime, revier.HostRuntime, nil
	case t.Prefer == revier.HostWindow && hasWindow:
		return c.Window, *t.Window, revier.HostWindow, nil
	case hasWindow:
		// The default rule. A separate window is what a desktop user expects;
		// `prefer = "runtime"` on the target overrides it.
		return c.Window, *t.Window, revier.HostWindow, nil
	case hasRuntime:
		return c.terminal(), *t.Runtime, revier.HostRuntime, nil
	}
	return nil, revier.Realization{}, "", ErrNoHost
}

// resolveAt resolves the i-th target of a prepared project, returning the
// compiled match of the realization that won.
//
// A tab and a command target have no instance of their own to match, and are
// refused here. Every lookup that walks a project's targets resolves each one
// first, so both fail closed in all of them; the few that serve them branch
// before this.
func (c *Core) resolveAt(p Project, i int) (revier.Host, revier.Realization, revier.CompiledMatch, error) {
	// A project its file refused as a whole, and a target its own
	// configuration refused, resolve to nothing, here, where every lookup
	// that walks a project's targets passes. The keypress then fails loudly
	// with the reason instead of running something built from a launch argv
	// that did not render, or in a project with no path.
	if p.Invalid != nil {
		return nil, revier.Realization{}, revier.CompiledMatch{}, p.Invalid
	}
	if err := p.compiled[i].err; err != nil {
		return nil, revier.Realization{}, revier.CompiledMatch{}, err
	}
	if p.isTab(i) {
		return nil, revier.Realization{}, revier.CompiledMatch{}, fmt.Errorf("target %q: %w", p.Targets[i].Name, errTab)
	}
	if p.isCommand(i) {
		return nil, revier.Realization{}, revier.CompiledMatch{}, fmt.Errorf("target %q: %w", p.Targets[i].Name, errCommand)
	}
	host, real, kind, err := c.resolve(p.Targets[i])
	if err != nil {
		return nil, revier.Realization{}, revier.CompiledMatch{}, noHost{err: err, target: p.Targets[i].Name, project: p.Name, reason: noHostReason(p.Targets[i])}
	}
	m := p.compiled[i].runtime
	if kind == revier.HostWindow {
		m = p.compiled[i].window
	}
	return host, real, m, nil
}

// linkPanels gives the panels of a link's tab the argv that reaches the host:
// the remote port's, asked here so that config, which derives the panels,
// knows no transport, and every consumer of the tab - a launch, an agent tab,
// a resume - sees one argv. A panel the link declared with a command of its own
// keeps it, and a project that is not a link keeps every panel as declared.
// Every panel of a link carries the link's mark (revier.PanelLinkVar), so
// agentProbe knows it in whatever window it is moved to.
func (c *Core) linkPanels(p Project, real revier.Realization) (revier.Realization, error) {
	if p.Remote == nil || len(real.Panels) == 0 {
		return real, nil
	}
	needs := func(spec revier.PanelSpec) bool {
		return len(spec.Command) == 0 && (spec.Kind == revier.PanelAgent || spec.Kind == revier.PanelShell)
	}
	var remote revier.Remote
	if slices.ContainsFunc(real.Panels, needs) {
		var err error
		if remote, err = c.remote(p.Remote.Host); err != nil {
			return revier.Realization{}, err
		}
	}
	real.Panels = slices.Clone(real.Panels)
	for i, spec := range real.Panels {
		if needs(spec) {
			real.Panels[i].Command = remote.PanelCommand(p.Remote.Project, spec.Kind, "")
		}
		real.Panels[i].Link = true
	}
	return real, nil
}

// snapshot is one bulk listing per host, taken once and matched against every
// project locally. This is why a refresh costs one call per host rather than
// one per project.
type snapshot map[string][]revier.Instance

// answered is a listing the named hosts answered. Another host's failure
// costs only what that host lists, so an operation names
// the hosts whose instances it reads, and no others. An empty name is no host.
func (c *Core) answered(ctx context.Context, hosts ...string) (snapshot, error) {
	snap, failed := c.listing(ctx)
	for _, h := range hosts {
		if err := failed[h]; err != nil {
			return nil, err
		}
	}
	return snap, nil
}

// nameOf is the host's name, or empty for no host.
func nameOf(h interface{ Name() string }) string {
	if h == nil {
		return ""
	}
	return h.Name()
}

// hostErrs is why each host that could not list is missing from a listing,
// by host name.
type hostErrs map[string]error

// err is every host's failure, by host name, or nil.
func (e hostErrs) err() error {
	if len(e) == 0 {
		return nil
	}
	hosts := slices.Sorted(maps.Keys(e))
	errs := make([]error, 0, len(hosts))
	for _, h := range hosts {
		errs = append(errs, e[h])
	}
	return errors.Join(errs...)
}

// listing is one bulk listing per host, with the hosts that could not list left
// out and their failures returned beside it. A host that cannot answer costs
// its own targets and no other's: a survey over the other
// hosts still stands, its targets show unknown, and a press on a target of the
// failed host is refused with its reason. The failure is logged here as
// "instances" at Warn with host and err, once per host and cause, and the first
// listing that succeeds after it logs "instances: recovered" (logging.Repeat):
// a survey that degraded is not a survey that failed, so nothing above logs it.
// The hosts are independent and listed at once, so a listing costs the slowest
// host and not the sum of them.
func (c *Core) listing(ctx context.Context) (snapshot, hostErrs) {
	hosts := c.allHosts()
	lists := make([][]revier.Instance, len(hosts))
	errs := make([]error, len(hosts))
	var wg sync.WaitGroup
	for i, h := range hosts {
		wg.Go(func() { lists[i], errs[i] = h.Instances(ctx) })
	}
	wg.Wait()
	s := make(snapshot)
	failed := hostErrs{}
	for i, h := range hosts {
		in, err := lists[i], errs[i]
		logging.Repeat("instances\x00"+h.Name(), "instances", err, "host", h.Name())
		if err != nil {
			failed[h.Name()] = fmt.Errorf("%s: instances: %w", h.Name(), err)
			continue
		}
		s[h.Name()] = in
	}
	c.identify(s)
	c.seenMu.Lock()
	c.seen = s
	c.seenMu.Unlock()
	return s, failed
}

// identify gives a runtime instance with no identity of its own the title the
// window host reports for the same process.
//
// It is policy, not an adapter's business: neither host can do it alone. The
// runtime knows the window has no name; only the window host knows what the
// window manager calls it.
//
// The pairing is by process, and it is refused unless that process owns
// exactly one unnamed window on the runtime side and exactly one window on the
// window host's side that no named runtime window already claims by title, and
// every named runtime window of the process is found there by its title, one
// window per named window, so two named windows of one title need two. The
// process id was rejected for pairing a pane to a window, because every OS
// window of one kitty process shares its pid; that objection is exactly
// this refusal, so an ambiguous process is left as it was rather than guessed
// at. A named window the window host does not list could
// be the one left over, and its title would then be lent to the wrong window.
func (c *Core) identify(s snapshot) {
	if c.Runtime == nil || c.Window == nil || !c.osWindows() {
		return
	}
	runtimes, windows := s[c.Runtime.Name()], s[c.Window.Name()]

	unnamed := map[int]int{}
	claimed := map[int]map[string]int{}
	for _, r := range runtimes {
		if r.PID == 0 {
			continue
		}
		if r.Title == "" {
			unnamed[r.PID]++
			continue
		}
		if claimed[r.PID] == nil {
			claimed[r.PID] = map[string]int{}
		}
		claimed[r.PID][r.Title]++
	}
	byPID := map[int]revier.Instance{}
	seen := map[int]int{}
	found := map[int]map[string]int{}
	for _, w := range windows {
		if w.PID == 0 {
			continue
		}
		if claimed[w.PID][w.Title] > 0 {
			if found[w.PID] == nil {
				found[w.PID] = map[string]int{}
			}
			found[w.PID][w.Title]++
			continue
		}
		seen[w.PID]++
		byPID[w.PID] = w
	}

	for i, r := range runtimes {
		if r.Title != "" || r.PID == 0 || unnamed[r.PID] != 1 || seen[r.PID] != 1 || !maps.Equal(found[r.PID], claimed[r.PID]) {
			continue
		}
		w := byPID[r.PID]
		runtimes[i].Title = w.Title
		runtimes[i].Ref.Title = w.Title
		if runtimes[i].Class == "" {
			runtimes[i].Class = w.Class
		}
	}
}

// ProjectOfFocused reports the project the focused window belongs to.
//
// The match rules a project already declares are the mapping: a kitty window
// titled `session:revier`, an editor window whose title carries the project
// name, a browser window with the class the project gave it. Nothing is
// declared twice.
//
// The host that owns the focused instance is not required to be the host that
// would realize the target. The question here is which project a window
// belongs to, not which host provides it: the focused window of a running
// session is reported by the window host, while its home target is realized by
// the runtime, and requiring agreement would answer nothing.
func (c *Core) ProjectOfFocused(ctx context.Context, projects []Project) (Project, bool, error) {
	inst, ok, err := c.focusedInstance(ctx)
	if err != nil || !ok {
		return Project{}, false, err
	}
	p, ok := c.projectOf(projects, inst)
	return p, ok, nil
}

// focusedInstance is the instance the focus authority reports focused, as
// its host lists it. It is false when nothing is focused or the host does
// not list it.
func (c *Core) focusedInstance(ctx context.Context) (revier.Instance, bool, error) {
	h := c.focusAuthority()
	if h == nil {
		return revier.Instance{}, false, nil
	}
	ref, err := h.Focused(ctx)
	if err != nil {
		return revier.Instance{}, false, fmt.Errorf("%s: focused: %w", h.Name(), err)
	}
	if ref.IsZero() {
		return revier.Instance{}, false, nil
	}
	snap, err := c.answered(ctx, ref.Host)
	if err != nil {
		return revier.Instance{}, false, err
	}
	inst, ok := byRef(snap, ref)
	return inst, ok, nil
}

// projectOf is the first project with a target whose match finds inst.
func (c *Core) projectOf(projects []Project, inst revier.Instance) (Project, bool) {
	for _, p := range projects {
		for i := range p.Targets {
			_, _, m, err := c.resolveAt(p, i)
			if err != nil {
				continue
			}
			if m.Matches(inst) {
				return p, true
			}
		}
	}
	return Project{}, false
}

// find returns the first instance of the host that satisfies the match. The
// match was compiled at load, so this is a scan and nothing else.
func find(s snapshot, h revier.Host, m revier.CompiledMatch) (revier.Instance, bool) {
	// Indexed rather than ranged by value: this is the survey's hottest loop,
	// and a copy of each instance into a loop variable is a measurable part of
	// BenchmarkSurvey360.
	instances := s[h.Name()]
	for k := range instances {
		if m.Matches(instances[k]) {
			return instances[k], true
		}
	}
	return revier.Instance{}, false
}

// byRef returns the instance a ref points at, if the host still lists it.
func byRef(s snapshot, ref revier.TargetRef) (revier.Instance, bool) {
	if ref.IsZero() {
		return revier.Instance{}, false
	}
	for _, i := range s[ref.Host] {
		if i.Ref.ID == ref.ID {
			return i, true
		}
	}
	return revier.Instance{}, false
}

// instanceIn returns the instance a ref points at, if instances holds it.
func instanceIn(instances []revier.Instance, ref revier.TargetRef) (revier.Instance, bool) {
	i := slices.IndexFunc(instances, func(in revier.Instance) bool { return key(in.Ref) == key(ref) })
	if i < 0 {
		return revier.Instance{}, false
	}
	return instances[i], true
}

// Bindings is where a project's targets last landed, by instance id: the
// state a caller keeps between keypresses. A bound instance that is still
// listed is the target, whatever its title says now; the rule is consulted
// only when there is no binding, which is after a restart or for a window
// revier did not launch. This is what makes a key stable across the title
// changes an application makes after it opens.
type Bindings = map[revier.TargetName]revier.TargetRef

// locate finds the instance backing a target: its binding when alive, else
// the first instance the rule matches.
func (c *Core) locate(snap snapshot, p Project, i int, host revier.Host, m revier.CompiledMatch, bound revier.TargetRef) (revier.Instance, bool) {
	if bound.Host == host.Name() {
		if inst, ok := byRef(snap, bound); ok && c.bindingHolds(p, i, host, inst) {
			return inst, true
		}
	}
	return find(snap, host, m)
}

// bindingHolds re-checks a remembered instance against the class the target
// declares, before a keypress is sent to it.
//
// Pruning already drops a binding whose instance is gone. What is left is a
// binding that is alive and wrong: a window manager reuses window ids, so the
// id a target was bound to can come back as an unrelated window, and the
// keypress then raises that. Nothing about the failure is visible - the wrong
// window simply comes forward - which is why it is checked rather than left to
// be noticed.
//
// Only the class is re-checked, never the title. The whole point of a binding
// is to survive a title the rule no longer matches (decisions/0190): an
// editor window is bound while its title still says the file it opened with.
// A target that declares no class is trusted, and so is a runtime
// binding: a runtime id is never handed back out, because the kitty and hc
// hosts put the process or the core that assigned it into it.
func (c *Core) bindingHolds(p Project, i int, host revier.Host, inst revier.Instance) bool {
	if c.Window == nil || host.Name() != c.Window.Name() {
		return true
	}
	return c.classOK(p, i, inst)
}

// Result is what a press did. Target is the target the key landed on: the one
// asked for, the project's home when the press toggled back, or the target a
// tab is inside, and the one a caller pins Ref to. Ref is where the key landed,
// and it survives a failure to focus an instance the launch made. Launched
// reports that the run half ran; with a zero Ref the host could not name the
// window it started, and Before is the window listing from before the launch,
// which the wait for its window diffs against. Agents is what the launch did
// with each recorded agent. ComingUp reports a press that did nothing because
// the target's earlier launch has not produced its window yet.
type Result struct {
	Target revier.TargetName
	// Tab is the tab target the press made current inside Target. Target
	// stays the instance's, which is what a caller binds; Tab is what the
	// user pressed and reached, and Launched then says the tab was opened.
	Tab revier.TargetName
	// Tabs is the tab targets a launch of Target opened with the new
	// instance, in order. It is set also when the launch
	// then failed: the instance is open, and those tabs are in it.
	Tabs     []revier.TargetName
	Ref      revier.TargetRef
	Launched bool
	// Opened reports that the press launched the instance Ref names, which
	// the activation raises. A tab opened in an instance
	// that was open is not one: the press raised that instance already.
	Opened   bool
	ComingUp bool
	Before   []revier.Instance
	Agents   []AgentOutcome
	// As is, parallel to Agents, the named agent each agent recorded with no
	// name came back as: empty for every other agent.
	As []string
	// AgentErr is why an agent tab failed to open in a workspace that did
	// open: the launch succeeded, and the agents it names are AgentNotAdded.
	AgentErr error
	// Ran reports a command target whose command ran and ended well, and
	// Focused the window the run moved focus to, zero when focus stayed.
	Ran     bool
	Focused revier.TargetRef
	// placed is the OS window place waited for, for the instance the press
	// opened, and sought whether it waited, found or not: the raise after the
	// press takes the window from here, and waits no second time.
	placed revier.TargetRef
	sought bool
}

// goTo runs-or-raises a target. Pressing the same key twice returns to the
// project's home target, which is what makes a binding a round trip rather than
// a one-way jump. bound is where the project's targets last landed; the
// activation records Result.Ref there afterwards, so the next press needs no
// rule.
func (c *Core) goTo(ctx context.Context, p Project, name revier.TargetName, bound Bindings) (Result, error) {
	return c.goToResuming(ctx, p, name, bound, nil, false)
}

// goToResuming is goTo with the agent panels of a launch started on the
// conversations they held, which is what makes a restored workspace a
// continuation rather than an empty one. It is goTo in every other respect,
// toggle-back included, and resumes apply only to the run half: a target
// already up is raised as it stands, because the agent in it is already the
// one the recording named. raiseOnly is a press that waited for another
// press's lock: it raises what it finds and never toggles back.
//
// Every call is one "go" line of the log when run-or-raise ends: at Info, or
// at Error with err when the press failed. It carries project, target,
// landed, launched, tabs, ref, resumes, agents, agent_err for an agent tab
// that did not open, and duration_ms. A press that calls goTo writes the
// line of that goTo first: a way home that is a goTo writes its line, and a
// tab whose workspace is not open writes the line of its workspace. A second
// press on a tab inside its home instance calls no goTo: it writes this one
// line, with landed set to the home. A command target writes its own "go"
// line (runCommand).
func (c *Core) goToResuming(ctx context.Context, p Project, name revier.TargetName, bound Bindings, resumes []Resume, raiseOnly bool) (res Result, err error) {
	start := time.Now()
	defer func() {
		logging.Op("go", start, err, "project", p.Name, "target", name, "landed", res.Target,
			"launched", res.Launched, "tabs", res.Tabs, "ref", res.Ref, "resumes", len(resumes), "agents", res.Agents, "agent_err", res.AgentErr)
	}()
	return c.goResuming(ctx, p, name, bound, resumes, raiseOnly)
}

func (c *Core) goResuming(ctx context.Context, p Project, name revier.TargetName, bound Bindings, resumes []Resume, raiseOnly bool) (Result, error) {
	i, ok := p.index(name)
	if !ok {
		return Result{}, p.noTarget(name)
	}
	if p.isTab(i) {
		return c.goTab(ctx, p, i, bound, resumes, raiseOnly)
	}
	t := p.Targets[i]
	host, real, m, err := c.resolveAt(p, i)
	if err != nil {
		return Result{}, err
	}
	opener := c.tabsHost(real)
	// The target's own host must have answered: a launch over a listing it
	// is missing from would open a second copy. Another host's failure costs
	// only what that host lists.
	snap, failed := c.listing(ctx)
	if err := failed[host.Name()]; err != nil {
		return Result{}, err
	}

	inst, found := c.locate(snap, p, i, host, m, bound[name])
	if !found {
		res := Result{Target: name, Launched: true, Opened: true}
		if c.Window != nil {
			res.Before = snap[c.Window.Name()]
		}
		var (
			launch revier.Realization
			agents []AgentOutcome
			extra  []Resume
			tabs   opening
		)
		layout, err := c.layout(p, real)
		if err != nil {
			return Result{}, err
		}
		if opener != nil {
			// A target that lists its tabs opens as the first of them, under
			// that tab's mark, and the others open after it: the order of the
			// tabs is the order they are opened in.
			if tabs, err = c.opening(p, name, real); err != nil {
				return Result{}, err
			}
			tabs, agents, extra = c.resumingTabs(tabs, resumes, p.Remote != nil)
			launch = tabs.first(real)
		} else {
			// A target that lists no tab has no agent panel to lay a recorded
			// agent over. The panel its launch runs in is
			// marked with the target it was opened for, so a return home from
			// a tab lands in it rather than in the first panel that happens to
			// carry no tab mark.
			launch, extra = real, resumes
			launch.Vars = map[string]string{PanelHomeVar: string(name)}
		}
		ref, err := host.Open(ctx, launch)
		if err != nil {
			return Result{}, fmt.Errorf("%s: open %s: %w", host.Name(), name, err)
		}
		if opener != nil {
			res.Tabs = []revier.TargetName{tabs.tabs[0].Name}
		}
		if ref.IsZero() {
			// The host launched a process and cannot name the window it will
			// produce; a window host is like this. bindWindow waits for it, and
			// nothing can be added to a window not yet named.
			for range extra {
				agents = append(agents, AgentDropped)
			}
			res.Agents = agents
			return res, nil
		}
		res.Ref = ref
		noWindow := false
		err = func() error {
			var active revier.PanelID
			if opener != nil {
				var err error
				if res.Tabs, active, err = tabs.rest(ctx, opener, ref); err != nil {
					// The instance stays open with the tabs it has, and is
					// reported with the failure, so the caller pins it and the
					// next press raises it instead of opening another. The
					// agents of the tabs that opened started; no other did.
					res.Agents = notAdded(append(agents, make([]AgentOutcome, len(extra))...), tabs.laid[len(res.Tabs)-1])
					// A view that draws its own windows has drawn none yet.
					_, noWindow = c.shower(ref)
					return fmt.Errorf("%s: %w", host.Name(), err)
				}
			}
			added, as, err := c.addAgents(ctx, host, p, layout, ref, extra)
			res.Agents, res.AgentErr = append(agents, added...), err
			res.As = append(make([]string, len(agents)), as...)
			// A view that opens its own windows draws the instance once every
			// tab of it runs.
			if opened, err := c.show(ctx, ref, true); err != nil {
				noWindow = !opened
				return fmt.Errorf("%s: show new %s: %w", c.View.Name(), name, err)
			}
			// Focus explicitly. Some hosts focus what they launch and some do
			// not, so without this the raise half of run-or-raise holds only by
			// accident of the host - the window opens behind on the ones that
			// do not. A press always leaves the target focused.
			if err := host.Focus(ctx, ref); err != nil {
				// The launch ran and the instance exists: its ref and agents
				// are reported with the failure, so the caller pins it and the
				// next press raises it instead of opening another.
				return fmt.Errorf("%s: focus new %s: %w", host.Name(), name, err)
			}
			if opener != nil {
				// After every tab and every agent tab is open, so that neither
				// leaves another tab current.
				return c.focusActive(ctx, opener, tabs, ref, active)
			}
			return nil
		}()
		// Also after a failure above: the instance is open, and the next press
		// raises it and never places it. place returns no
		// error, so the failure above is the one the press reports. A show
		// that failed with no window leaves nothing to place: the press that
		// opens the window places it.
		if !noWindow {
			res.placed, res.sought = c.place(ctx, real, ref)
		}
		return res, err
	}

	// Toggle back: the target is already where focus is, so the second press
	// returns home instead of doing nothing.
	if !t.Home && !raiseOnly && c.focusedOn(ctx, snap, inst) {
		if home, ok := p.Home(); ok {
			return c.goTo(ctx, p, home.Name, bound)
		}
	}
	osw, err := c.raisableShown(ctx, snap, failed, inst, name, real.Place)
	if err != nil {
		return Result{}, err
	}
	if err := host.Focus(ctx, inst.Ref); err != nil {
		return Result{}, fmt.Errorf("%s: focus %s: %w", host.Name(), name, err)
	}
	if err := c.raise(ctx, osw, name); err != nil {
		return Result{}, err
	}
	return Result{Target: name, Ref: inst.Ref}, nil
}

// ErrUnraisable is returned when a runtime instance's OS window cannot be
// found in the window host's listing, so it could be focused inside the
// terminal but not raised.
var ErrUnraisable = errors.New("cannot raise: the window host lists no window for it")

// raisable finds the OS window a raise of inst goes through: zero when inst
// needs none, and an error when it needs one and the window host lists none.
//
// A terminal cannot always raise the OS window it lives in - kitty on Wayland
// cannot - so the window host raises it. Focusing inside the terminal without
// that raise is refused rather than done: GNOME answers such a request with a
// "is ready" notification instead of the window, which reads as a raise that
// half worked. The error names the target, and nothing moves.
//
// A window host that did not answer lists no window for anything, so that
// refusal would tell the user the window is gone. What went wrong is named
// instead, as every refusal a host's silence causes is.
func (c *Core) raisable(snap snapshot, failed hostErrs, inst revier.Instance, name revier.TargetName) (revier.TargetRef, error) {
	if !c.bridged(inst) {
		return revier.TargetRef{}, nil
	}
	if err := failed[c.Window.Name()]; err != nil {
		return revier.TargetRef{}, fmt.Errorf("%s: %s: %w", c.Window.Name(), name, err)
	}
	osw, ok := c.osWindowOf(snap, inst)
	if !ok {
		return revier.TargetRef{}, fmt.Errorf("%s: %s: %w", c.Window.Name(), name, ErrUnraisable)
	}
	return osw.Ref, nil
}

// raise activates the OS window raisable found, if it found one.
func (c *Core) raise(ctx context.Context, osw revier.TargetRef, name revier.TargetName) error {
	if osw.IsZero() {
		return nil
	}
	if err := c.Window.Focus(ctx, osw); err != nil {
		return fmt.Errorf("%s: raise %s: %w", c.Window.Name(), name, err)
	}
	return nil
}

// Running reports whether a target has an instance to raise: its binding while
// that is alive, else the first instance its rule matches. It is the raise
// half of a press without the run half, for a press that must not launch a
// second copy of a target still coming up, and must still reach it once it is
// there.
func (c *Core) Running(ctx context.Context, p Project, name revier.TargetName) (bool, error) {
	return c.isUp(ctx, p, name, c.state().Bound[p.Name])
}

func (c *Core) isUp(ctx context.Context, p Project, name revier.TargetName, bound Bindings) (bool, error) {
	i, ok := p.index(name)
	if !ok {
		return false, p.noTarget(name)
	}
	if p.isTab(i) {
		snap, err := c.answered(ctx, nameOf(c.Runtime))
		if err != nil {
			return false, err
		}
		_, _, _, open, err := c.container(snap, p, i, bound)
		return open, err
	}
	host, _, m, err := c.resolveAt(p, i)
	if err != nil {
		return false, err
	}
	snap, failed := c.listing(ctx)
	if err := failed[host.Name()]; err != nil {
		return false, err
	}
	_, found := c.locate(snap, p, i, host, m, bound[name])
	return found, nil
}

// BindPoll is how often the wait for a launch's window asks the window host.
// A window is bound on average half of this after it shows, and one listing
// costs the window host a few milliseconds, so the wait asks often.
const BindPoll = 50 * time.Millisecond

// bindWindow waits for the window a detached launch produces and binds it, then
// raises it when raise is set. The window is the first one, new since before,
// that the target's rule accepts by class alone: the class is right from the
// first frame while a title settles later, which is exactly when a rule would
// miss it. A window the full rule matches is taken at once; otherwise a single
// class candidate is taken and two at once are left alone, because the launch
// does not say which. A class candidate a binding or an attachment holds is not
// this launch's: a press in another process, or a late launch's claim, bound it
// while this one waited. Nor is one of a class another target's pending launch
// awaits. Nor is one of a class another target's late launch awaits: a cold
// application opens the windows of earlier launches late and in any order
// (decisions/0208). It gives up after wait and reports false. A window it
// found and could not raise is placed and reported with the failure, as goTo
// reports an instance it launched and could not focus, so the activation pins
// it: the window is a launch's either way.
func (c *Core) bindWindow(ctx context.Context, p Project, name revier.TargetName, before []revier.Instance, wait time.Duration, raise bool) (inst revier.Instance, ok bool, err error) {
	start := time.Now()
	// Each call writes one "bind" line when it returns: at Info with
	// project, target, bound, ref and duration_ms, and at Error with err as
	// well. A target with no window rule, or a core with no window host,
	// waits for nothing and writes bound false. A Warn "bind" with err comes
	// first when no window appeared in the wait, with wait, or when more than
	// one class candidate appeared, with candidates. No window is bound then:
	// the window is left for a claim by the TUI.
	defer func() {
		logging.Op("bind", start, err, "project", p.Name, "target", name, "bound", ok, "ref", inst.Ref)
	}()
	return c.bind(ctx, p, name, before, wait, raise)
}

func (c *Core) bind(ctx context.Context, p Project, name revier.TargetName, before []revier.Instance, wait time.Duration, raise bool) (revier.Instance, bool, error) {
	i, ok := p.index(name)
	if !ok || c.Window == nil || p.Targets[i].Window == nil {
		return revier.Instance{}, false, nil
	}
	known := c.settledProjects()
	w, found, err := c.awaitNew(ctx, before, wait, BindPoll, func(fresh []revier.Instance) (revier.Instance, bool, bool) {
		var candidates []revier.Instance
		var st *state.State
		for _, w := range fresh {
			if p.compiled[i].window.Matches(w) {
				return w, true, false
			}
			if !c.classOK(p, i, w) {
				continue
			}
			if st == nil {
				st = c.state()
			}
			if !st.Held(w.Ref) && !awaitedElsewhere(st, p.Name, name, w, time.Now(), known) {
				candidates = append(candidates, w)
			}
		}
		if len(candidates) > 1 {
			slog.Warn("bind", "project", p.Name, "target", name, "err", "more than one new window of the class, none bound", "candidates", len(candidates))
			return revier.Instance{}, false, true
		}
		if len(candidates) == 1 {
			return candidates[0], true, false
		}
		return revier.Instance{}, false, false
	})
	if errors.Is(err, errNoNewWindow) {
		slog.Warn("bind", "project", p.Name, "target", name, "err", "no window appeared in the wait, left to the TUI", "wait", wait.String())
		return revier.Instance{}, false, nil
	}
	if err != nil || !found {
		return revier.Instance{}, false, err
	}
	var raised error
	if raise {
		raised = c.Window.Focus(ctx, w.Ref)
	}
	c.place(ctx, *p.Targets[i].Window, w.Ref)
	if raised != nil {
		return w, true, fmt.Errorf("%s: raise new %s: %w", c.Window.Name(), name, raised)
	}
	return w, true, nil
}

// errNoNewWindow is awaitNew running out of time.
var errNoNewWindow = errors.New("no new window appeared")

// awaitNew asks the window host every poll, for at most wait, for the windows
// not listed in before, and hands them to pick. pick returns the window it
// settles on and found, or stop to end the wait without one. bind, Popup and
// awaitCurtains share this, so their waits cannot drift apart.
func (c *Core) awaitNew(ctx context.Context, before []revier.Instance, wait, poll time.Duration,
	pick func(fresh []revier.Instance) (w revier.Instance, found, stop bool),
) (revier.Instance, bool, error) {
	seen := map[string]bool{}
	for _, inst := range before {
		seen[key(inst.Ref)] = true
	}
	deadline := time.Now().Add(wait)
	for {
		windows, err := c.Window.Instances(ctx)
		if err != nil {
			return revier.Instance{}, false, err
		}
		fresh := make([]revier.Instance, 0, len(windows))
		for _, w := range windows {
			if !seen[key(w.Ref)] {
				fresh = append(fresh, w)
			}
		}
		if w, found, stop := pick(fresh); found || stop {
			return w, found, nil
		}
		if !time.Now().Before(deadline) {
			return revier.Instance{}, false, errNoNewWindow
		}
		select {
		case <-ctx.Done():
			return revier.Instance{}, false, ctx.Err()
		case <-time.After(poll):
		}
	}
}

// raiseNew raises the OS window of a runtime instance a launch has just
// opened. A terminal's own focus does not raise its OS window where the
// compositor refuses it, kitty's on GNOME Wayland, and the workspace kitty
// never holds the window the key was pressed in. So the
// window host raises it, as it raises one already open. A failure is
// not returned, unlike a raise of an open window: the launch ran, and
// the press is one, with only the raise missing, as place says of a placement.
// The OS window is the one place waited for, if it did; one place waited for
// in vain is not looked for again, and place has said so in the log.
//
// A window the host never lists within PlaceWait logs a Warn
// "raise: the window host never listed the new window" with ref and target: it
// is not raised and not placed. A raise that fails logs a Warn "raise new" with
// ref and err.
func (c *Core) raiseNew(ctx context.Context, res Result) {
	ref, name := res.Ref, res.Target
	if !c.bridged(revier.Instance{Ref: ref}) {
		return
	}
	osw := res.placed
	if !res.sought {
		var ok bool
		if osw, ok = c.windowOfNew(ctx, ref); !ok {
			slog.Warn("raise: the window host never listed the new window", "ref", ref, "target", name)
		}
	}
	if osw.IsZero() {
		return
	}
	if err := c.raise(ctx, osw, name); err != nil {
		slog.Warn("raise new", "ref", ref, "err", err)
	}
}

// PlaceWait is how long placement waits for the window host to see the OS
// window of a runtime instance that was just opened. A window the compositor
// never maps holds the keypress this long, so the wait stays short.
const PlaceWait = 2 * time.Second

// placePoll is how often that wait lists the hosts. Slower than BindPoll,
// because each look lists the runtime too, and a terminal lists itself once
// per process it runs in.
const placePoll = 250 * time.Millisecond

// place positions a window a launch has just produced. It applies to a launch
// and never to a raise: moving a window the user has already put somewhere is
// not revier's business. revier places what it starts, since
// a compositor rule cannot name the window a launch just produced. The
// compositor places what the user's script starts.
//
// A failure is not returned. The window is open and focused either way, and
// the alternative - failing the keypress because a geometry was refused -
// would turn a cosmetic problem into a broken key. A window pinned by
// maximize or tiling is refused by the host as a matter of course.
//
// It returns the OS window it waited for, of a runtime instance, and whether it
// waited, found or not, so the raise after the press waits no second time. A
// launch's window that the host never lists logs a Warn
// "place: the window host never listed the new window" with ref and place: it
// is not placed, and raiseNew does not raise it.
func (c *Core) place(ctx context.Context, real revier.Realization, ref revier.TargetRef) (revier.TargetRef, bool) {
	if real.Place == "" || c.Window == nil || ref.IsZero() {
		return revier.TargetRef{}, false
	}
	placer, ok := c.Window.(revier.WindowPlacer)
	if !ok {
		return revier.TargetRef{}, false
	}
	if ref.Host == c.Window.Name() {
		c.placeOn(ctx, placer, ref, real.Place)
		return revier.TargetRef{}, false
	}
	w, ok := c.windowOfNew(ctx, ref)
	if !ok {
		slog.Warn("place: the window host never listed the new window", "ref", ref, "place", real.Place)
		return revier.TargetRef{}, true
	}
	c.placeOn(ctx, placer, w, real.Place)
	return w, true
}

// placeOn puts the window w where place says. A placement the window host
// refuses logs a Warn "place" with ref, place and err.
func (c *Core) placeOn(ctx context.Context, placer revier.WindowPlacer, w revier.TargetRef, place string) {
	if err := placer.Place(ctx, w, strings.Fields(place)); err != nil {
		slog.Warn("place", "ref", w, "place", place, "err", err)
	}
}

// windowOfNew waits for the window host to report the OS window of a runtime
// instance that has just been opened. A terminal reports its window before the
// compositor has mapped it, so the first look often finds nothing. It reads
// the runtime and the window host alone, so another host that cannot list
// does not cost the placement.
//
// When the last listing failed at PlaceWait, it logs a Warn
// "place: listing the hosts" with err before it gives up; a cancel logs
// nothing. The caller's Warn that the host never listed the window follows.
func (c *Core) windowOfNew(ctx context.Context, ref revier.TargetRef) (revier.TargetRef, bool) {
	deadline := time.Now().Add(PlaceWait)
	for {
		snap, err := c.answered(ctx, ref.Host, c.Window.Name())
		if err == nil {
			if inst, ok := byRef(snap, ref); ok {
				if w, ok := c.osWindowOf(snap, inst); ok {
					return w.Ref, true
				}
			}
		}
		if !time.Now().Before(deadline) {
			if err != nil {
				slog.Warn("place: listing the hosts", "err", err)
			}
			return revier.TargetRef{}, false
		}
		select {
		case <-ctx.Done():
			return revier.TargetRef{}, false
		case <-time.After(placePoll):
		}
	}
}

// classOK reports whether a window could be the i-th target's by class: the
// rule's class matches, or the rule constrains none.
func (c *Core) classOK(p Project, i int, w revier.Instance) bool {
	if !p.compiled[i].hasClass {
		return true
	}
	return p.compiled[i].windowClass.Matches(w)
}

// osWindowOf finds the window-host instance that is the OS window of a runtime
// instance. Only a runtime whose view reports OSWindows takes part: it gives
// each instance the title a window host reports for the same window, so the two
// listings describe one window from two sides. The pid is a filter on top -
// every OS window of one kitty process shares it - never the identity.
//
// It refuses as soon as two windows answer to one terminal, as runtimeOf read
// the other way does and for the same reason: the window that is raised, and
// the window a row is folded into, are both the wrong one when the title is
// shared and the pairing was a guess.
func (c *Core) osWindowOf(snap snapshot, inst revier.Instance) (revier.Instance, bool) {
	if !c.bridged(inst) || inst.Title == "" {
		return revier.Instance{}, false
	}
	var found revier.Instance
	n := 0
	for _, w := range snap[c.Window.Name()] {
		if w.Title != inst.Title {
			continue
		}
		if w.PID != 0 && inst.PID != 0 && w.PID != inst.PID {
			continue
		}
		found, n = w, n+1
	}
	return found, n == 1
}

// runtimeOf finds the runtime instance that is the terminal inside an OS
// window. It is osWindowOf read the other way, through the same identity -
// the title the two listings share, with the pid as a filter - and it refuses
// as soon as two runtime instances answer to it, because a guess here would
// attach a project to the wrong terminal.
func (c *Core) runtimeOf(instances []revier.Instance, w revier.Instance) (revier.Instance, bool) {
	if c.Runtime == nil || c.Window == nil || !c.osWindows() ||
		w.Ref.Host != c.Window.Name() || w.Title == "" {
		return revier.Instance{}, false
	}
	var found revier.Instance
	n := 0
	for _, r := range instances {
		if r.Ref.Host != c.Runtime.Name() || r.Title != w.Title {
			continue
		}
		if r.PID != 0 && w.PID != 0 && r.PID != w.PID {
			continue
		}
		found, n = r, n+1
	}
	return found, n == 1
}

// Attachment is what attaching an instance records: the ref the user pointed
// at, and the terminal inside it when that window is one this machine's
// runtime holds and the two listings pair beyond doubt. It
// takes its own listing; a host that could not answer costs the pairing and
// not the attachment, so the window alone is recorded.
func (c *Core) Attachment(ctx context.Context, ref revier.TargetRef) []revier.TargetRef {
	snap, _ := c.listing(ctx)
	var instances []revier.Instance
	for _, h := range c.allHosts() {
		instances = append(instances, snap[h.Name()]...)
	}
	return c.attachment(instances, ref)
}

// attachment is Attachment against a listing already taken.
func (c *Core) attachment(instances []revier.Instance, ref revier.TargetRef) []revier.TargetRef {
	refs := []revier.TargetRef{ref}
	inst, ok := instanceIn(instances, ref)
	if !ok {
		return refs
	}
	if rt, ok := c.runtimeOf(instances, inst); ok {
		refs = append(refs, rt.Ref)
	}
	return refs
}

// bridged reports whether inst lives in an OS window the window host raises:
// it is the runtime's, and its view reports OSWindows.
func (c *Core) bridged(inst revier.Instance) bool {
	return c.Window != nil && c.Runtime != nil && inst.Ref.Host == c.Runtime.Name() && c.osWindows()
}

// Focus activates a ref on the host that produced it and raises the OS window
// a terminal of it lives in. The picker uses it for an attached instance,
// which has no target to resolve: the ref is all revier knows about it, and
// since an attachment is the terminal as well as its window that ref can be a
// terminal that cannot raise itself. A terminal whose window the window host
// does not list is not focused at all, as an activation of one is not.
func (c *Core) Focus(ctx context.Context, ref revier.TargetRef) error {
	snap, failed := c.listing(ctx)
	inst, ok := byRef(snap, ref)
	if !ok {
		return c.focus(ctx, ref)
	}
	name := revier.TargetName(ref.Title)
	osw, err := c.raisableShown(ctx, snap, failed, inst, name, "")
	if err != nil {
		return err
	}
	if err := c.focus(ctx, ref); err != nil {
		return err
	}
	return c.raise(ctx, osw, name)
}

// focus activates a bare ref on the host that produced it, and nothing else:
// the caller has already decided what raising it takes.
func (c *Core) focus(ctx context.Context, ref revier.TargetRef) error {
	h, ok := c.hostNamed(ref.Host)
	if !ok {
		return fmt.Errorf("%w: no host named %q", ErrNoHost, ref.Host)
	}
	return h.Focus(ctx, ref)
}

// hostNamed is the configured host of that name: the one that produced a ref.
func (c *Core) hostNamed(name string) (revier.Host, bool) {
	for _, h := range c.hosts() {
		if h.Name() == name {
			return h, true
		}
	}
	return nil, false
}

// focusAuthority is the host whose Focused answer describes where the user
// actually is. OS focus is global, so a window host outranks a runtime, which
// knows only which of its own panes is current.
func (c *Core) focusAuthority() revier.Host {
	if c.Window != nil {
		return c.Window
	}
	if c.Runtime != nil {
		return c.terminal()
	}
	return nil
}

// focusedOn reports whether inst is certainly where the user is standing.
//
// Certainty matters more than coverage here, because the consequence of a
// false positive is a keypress that goes home when the user asked to go
// somewhere: strictly worse than a keypress that does nothing surprising.
//
// So only the focus authority's answer counts, and only about its own ids.
// Ids are host-scoped - a GNOME window id and an hc address are unrelated -
// so comparing across hosts is meaningless, and a view's current instance
// says nothing about OS focus: a view can show one current while the user is
// looking at the editor.
//
// A runtime instance is therefore judged through the OS window that holds it,
// when its view can name one (osWindowOf). A view that cannot, and no view,
// leave toggle-back unfired on a machine that has a window host.
//
// A focus that cannot be read logs a Warn
// "toggle-back: focused, taken as not focused" with host and err: the press
// raises, and does not go home.
func (c *Core) focusedOn(ctx context.Context, snap snapshot, inst revier.Instance) bool {
	auth := c.focusAuthority()
	if auth == nil || inst.Ref.ID == "" {
		return false
	}
	want := inst.Ref
	if want.Host != auth.Name() {
		osw, ok := c.osWindowOf(snap, inst)
		if !ok {
			return false
		}
		want = osw.Ref
	}
	cur, err := auth.Focused(ctx)
	if err != nil {
		slog.Warn("toggle-back: focused, taken as not focused", "host", auth.Name(), "err", err)
		return false
	}
	return cur.Host == want.Host && cur.ID == want.ID
}

// Report is one survey: the view every renderer reads, every instance it was
// built from, and the window host's part of that, which claim-on-appear diffs
// between refreshes. Carrying the listings out keeps a refresh at one
// Instances call per host, and gives state the live set to prune against.
// Hosts names the hosts listed, because a ref on any other host is absent
// from Instances whether or not it is alive.
type Report struct {
	Views     []revier.ProjectView
	Instances []revier.Instance
	Windows   []revier.Instance
	// Hosts are the hosts that listed. A host that could not is not here,
	// so nothing bound to it is taken as gone, and its failure is in Failed.
	Hosts []string
	// Failed is why each host that could not list is missing, by host name.
	// Its targets are in the views marked Unknown.
	Failed map[string]error
	// tags is where the runtime here shows each panel a linked host can name:
	// what places a host's agents, whenever its answer is laid over.
	tags map[revier.PanelID]shown
	// places is the target each link's panels here are addressed through:
	// what labels a host's agents once localise placed them.
	places map[revier.ProjectName]places
	// asked is each linked host an answer laid over the report came from,
	// with why it gave no answer, or "" when it answered: what a record of
	// the survey says of each host (decisions/0206).
	asked map[string]string
	// before is the state the survey started from: what Settle may judge. A
	// ref written since is to a window the listing may have missed.
	before *state.State
	// read is each instance's agents as their probes read them, before a
	// view left out a directory for being the project's own: what
	// NameConversations records.
	read probeCache
}

// HostErr is every failure a survey degraded over, joined, or nil: what a
// surface says beside the view it still has.
func (r Report) HostErr() error { return hostErrs(r.Failed).err() }

// Survey builds the view every renderer reads: one bulk listing per host, then
// local matching for every project, with what each linked host says laid over
// its projects. The ledger says where each project's targets last landed; a
// bound instance that is still listed is its target. It also says what was
// bound to each project by hand or by a claim; an attachment that is still
// listed follows the project's targets, marked Attached.
//
// Every project here is already rendered and compiled, so the survey does no
// work that a previous refresh did not also have to do. What could not be
// rendered or compiled arrives marked rather than missing: an invalid project
// and a refused target each carry their reason into the view, because the
// survey is the one place a user reads why something is not there.
//
// It answers when the slowest linked host has. A surface that refreshes takes
// the two parts apart instead, SurveyLocal and PollRemotes, and lays one over
// the other with Lay.
//
// Its line, "survey", is written only when the survey was slow
// (slowSurvey), at most once a minute, with slow true. A fast survey writes
// nothing, and a survey never fails. The line carries projects, hosts,
// instances and duration_ms, and the fields surveyLine adds. It names the
// linked hosts as a close's survey does: a slow survey is most often a host
// elsewhere, whose own Warn may be another survey's.
func (c *Core) Survey(ctx context.Context, projects []Project) (r Report) {
	start := time.Now()
	var answers RemoteAnswers
	var local time.Duration
	defer func() {
		logging.PollAt("survey", "survey", slowSurvey(answers, local), start, nil, surveyLine(len(projects), r, answers, local)...)
	}()
	// The remote hosts are asked while the local ones are listed and the
	// local agents probed: a round trip to another machine is the slow part,
	// and nothing local waits for it.
	remote := make(chan RemoteAnswers, 1)
	go func() { remote <- c.AskRemotes(ctx, projects) }()
	st := c.state()
	r = c.listed(ctx, projects, st, st.Attached)
	local = time.Since(start)
	answers = <-remote
	c.lay(&r, answers)
	return r
}

// slowSurvey is the time at which a survey is slow, given how long its
// listing of this machine took. One that waited for a linked host holds that
// host's ssh round trip, as its remote survey does, so it is slow at the same
// time, unless the listing of this machine alone was slow already.
func slowSurvey(answers RemoteAnswers, local time.Duration) time.Duration {
	if len(answers.hosts()) > 0 && local < logging.SlowPoll {
		return logging.SlowRemotePoll
	}
	return logging.SlowPoll
}

// surveyLine is what the line of a survey says: asked, unanswered and
// local_ms, the time of the listing of this machine, only when it waited for
// a linked host, so their presence says it did.
func surveyLine(projects int, r Report, answers RemoteAnswers, local time.Duration) []any {
	line := []any{"projects", projects, "hosts", r.Hosts, "instances", len(r.Instances)}
	if asked := answers.hosts(); len(asked) > 0 {
		line = append(line, "asked", asked, "unanswered", answers.failures(), "local_ms", local.Milliseconds())
	}
	return line
}

// SurveyToClose is the survey a close draws its plan from: this machine
// listed, then only the linked hosts the close is about asked. A close of one
// project asks that project's host. A close of every project asks the hosts of
// the links with something open here: a link with nothing open has nothing a
// close could end, so its host is not waited for, and a host that is gone costs
// a close of something else nothing. Shorter phase budgets are no answer: they
// cut a slow desktop short and still wait once a phase.
//
// An agent of a link in a panel of an instance the link no longer holds - its
// tab moved to another window - is therefore missing from a plan of every
// project. A close of its own project still finds it.
func (c *Core) SurveyToClose(ctx context.Context, projects []Project, only revier.ProjectName) Report {
	start := time.Now()
	r, answers := c.surveyAsking(ctx, projects, func(v revier.ProjectView) bool {
		if only != "" {
			return v.Project.Name == only
		}
		return v.Held()
	})
	// Logs "shutdown survey" at Info when the plan's survey ends: project,
	// the project a close of one project closes, empty for a close of every
	// project; asked, the linked hosts waited for; unanswered, why a host gave
	// no answer for a link; and duration_ms.
	logging.Op("shutdown survey", start, nil, "project", only, "asked", answers.hosts(), "unanswered", answers.failures())
	return r
}

// SurveyToSave is the survey a save records: this machine listed, then only
// the linked hosts of the links with something open here asked. A save
// records nothing of a link with nothing open, so its host is not waited for,
// and a host that is gone costs a save that holds none of its links nothing.
func (c *Core) SurveyToSave(ctx context.Context, projects []Project) Report {
	start := time.Now()
	r, answers := c.surveyAsking(ctx, projects, revier.ProjectView.Held)
	// Logs "save survey" at Info when the save's survey ends: asked, the
	// linked hosts waited for; unanswered, why a host gave no answer for a
	// link; and duration_ms.
	logging.Op("save survey", start, nil, "asked", answers.hosts(), "unanswered", answers.failures())
	return r
}

// surveyAsking is a survey that asks only the hosts of the links ask picks
// from the listing of this machine, and returns what they said beside it.
// The other links keep the view of the window that reaches them, as
// SurveyLocal leaves it.
func (c *Core) surveyAsking(ctx context.Context, projects []Project, ask func(revier.ProjectView) bool) (Report, RemoteAnswers) {
	st := c.state()
	r := c.listed(ctx, projects, st, st.Attached)
	var links []Project
	for i, p := range projects {
		if p.Remote != nil && ask(r.Views[i]) {
			links = append(links, p)
		}
	}
	answers := c.AskRemotes(ctx, links)
	c.lay(&r, answers)
	return r, answers
}

// SurveyLocal is the part of a survey this machine answers by itself: the
// hosts here listed, every project matched, the agents here probed. A linked
// project's view is the one of the window that reaches it, with nothing of
// its host's yet. No linked host is asked, so it costs what the hosts here
// cost however a host elsewhere answers.
//
// It lists no attachment as a target either: a surface lists them from the
// state Settle returns, which a claim changes between surveys, so a claimed
// window shows at once and not a refresh later (AttachedRows). The agents in
// the attachments of the state the survey read are listed, as an agent is
// read in a survey alone.
//
// The TUI surveys every refresh, so it logs "survey" as Survey describes,
// slow at 500 ms (logging.Poll), and with no asked, unanswered or local_ms.
func (c *Core) SurveyLocal(ctx context.Context, projects []Project) Report {
	return c.surveyLocal(ctx, projects, false)
}

// SurveyLocalAttached is SurveyLocal with the attachments the state holds
// listed as they are, settled by nothing: what a command that reads once and
// writes no state lists. It logs as SurveyLocal does.
func (c *Core) SurveyLocalAttached(ctx context.Context, projects []Project) Report {
	return c.surveyLocal(ctx, projects, true)
}

func (c *Core) surveyLocal(ctx context.Context, projects []Project, attachments bool) (r Report) {
	start := time.Now()
	defer func() {
		logging.Poll("local survey", "survey", start, nil, "projects", len(projects), "hosts", r.Hosts, "instances", len(r.Instances))
	}()
	st := c.state()
	r = c.listed(ctx, projects, st, st.Attached)
	if !attachments {
		for i := range r.Views {
			r.Views[i].Targets = slices.DeleteFunc(r.Views[i].Targets, func(tv revier.TargetView) bool { return tv.Attached })
		}
	}
	return r
}

// AttachedRows is the attachments of a project as a surface lists them beside
// the targets of the survey r: one for each, but none for a window whose
// terminal is attached too, as a full survey lists them.
func (c *Core) AttachedRows(r Report, attached []revier.TargetRef) []revier.TargetRef {
	folded := c.terminalWindows(r.Instances, r.Windows, attached)
	return slices.DeleteFunc(slices.Clone(attached), func(ref revier.TargetRef) bool { return folded[key(ref)] })
}

// terminalWindows is the attached windows whose terminal is attached too, by
// key: the two are one row, the terminal's.
//
// The window is dropped by the pairing the attachment was recorded with,
// read from the window's own side: runtimeOf refuses as soon as two
// terminals answer to one window, and the terminal it names has to be
// attached too. A window whose terminal cannot be named beyond doubt
// keeps its row rather than being folded away against a guess. The
// terminal's side cannot decide it, because a shared title names two
// windows.
func (c *Core) terminalWindows(terminals, windows []revier.Instance, attached []revier.TargetRef) map[string]bool {
	if c.Window == nil || len(attached) == 0 {
		return nil
	}
	folded := map[string]bool{}
	held := map[string]bool{}
	for _, ref := range attached {
		held[key(ref)] = true
	}
	for _, ref := range attached {
		if ref.Host != c.Window.Name() {
			continue
		}
		if inst, ok := instanceIn(windows, ref); ok {
			if rt, ok := c.runtimeOf(terminals, inst); ok && held[key(rt.Ref)] {
				folded[key(ref)] = true
			}
		}
	}
	return folded
}

// Lay returns the report with what the linked hosts said laid over their
// projects. The report is left as it was, so answers that arrive later are
// laid over the same listing again.
func (c *Core) Lay(r Report, answers RemoteAnswers) Report {
	views := slices.Clone(r.Views)
	for i := range views {
		// An agent or a program appended into room the listing left would be
		// written into the listing's own slice.
		views[i].Agents = slices.Clip(views[i].Agents)
		views[i].Programs = slices.Clip(views[i].Programs)
	}
	r.Views = views
	r.asked = maps.Clone(r.asked)
	c.lay(&r, answers)
	return r
}

// lay lays each answer over the view of the link it is for, in place.
func (c *Core) lay(r *Report, answers RemoteAnswers) {
	for i := range r.Views {
		v := &r.Views[i]
		a, ok := answers.of(v.Project)
		if !ok {
			continue
		}
		if r.asked == nil {
			r.asked = map[string]string{}
		}
		r.asked[a.link.Host] = ""
		if a.unreached {
			r.asked[a.link.Host] = a.err.Error()
		}
		at := len(v.Agents)
		added := merge(v, a)
		c.localise(r.tags, added)
		r.places[v.Project.Name].label(added)
		dropDoubles(v, at)
	}
}

// Unsurveyed is the view of every project before any host has answered: what
// the files alone say - the name, the path and whether it is here, each target
// and whether a host here could realize it - with nothing running and no agent.
// The TUI draws its first frame from it, so the names are on the screen while
// the hosts are listed. It lists nothing and asks nobody: with no listing there
// is no instance to bind to or to probe, so it takes no bindings and no
// context.
func (c *Core) Unsurveyed(projects []Project) []revier.ProjectView {
	views := make([]revier.ProjectView, 0, len(projects))
	probed := newProbeCache()
	for _, p := range projects {
		views = append(views, c.view(context.Background(), nil, nil, p, nil, nil, probed))
	}
	return views
}

// listed is the local part of a survey, from the state st: its bindings, and
// the attachments the caller takes of it.
func (c *Core) listed(ctx context.Context, projects []Project, st *state.State, attached map[revier.ProjectName][]revier.TargetRef) Report {
	snap, failed := c.listing(ctx)
	snap = c.unseen(ctx, snap)
	bound := st.Bound
	r := Report{Views: make([]revier.ProjectView, 0, len(projects)), tags: c.tags(snap), places: map[revier.ProjectName]places{}, before: st}
	if len(failed) > 0 {
		r.Failed = failed
	}
	probed := newProbeCache()
	for _, p := range projects {
		v := c.view(ctx, snap, failed, p, bound[p.Name], attached[p.Name], probed)
		// view labelled each agent it probed. A link's agents are its host's,
		// placed once they are laid over, through the targets the link holds
		// here: a link that holds none places nothing.
		if p.Remote != nil && v.Held() {
			r.places[p.Name] = c.places(snap, p, bound[p.Name])
		}
		r.Views = append(r.Views, v)
	}
	probed.reads.log()
	r.read = probed
	for _, h := range c.hosts() {
		if failed[h.Name()] != nil {
			continue
		}
		r.Hosts = append(r.Hosts, h.Name())
		r.Instances = append(r.Instances, snap[h.Name()]...)
	}
	if c.Served != nil {
		r.Instances = append(r.Instances, snap[c.Served.Name()]...)
	}
	if c.Window != nil {
		r.Windows = snap[c.Window.Name()]
	}
	return r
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

// dirExists is one stat per project per survey. It scales with the project
// count, which the Instances rule forbids for host calls; a stat is not a host
// call and costs microseconds on a local filesystem, which is where a project
// directory is.
func dirExists(path string) bool {
	if path == "" {
		return false
	}
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// elsewhere is the directory an agent works in as its project's view carries
// it: the directory when it is not the project's own, and nothing when it is.
// The two are compared where both are paths of one
// machine, the one that read the agent, and with symbolic links resolved: a
// project reached through a link and an agent that reports the physical
// directory are in the same place. A path that cannot be resolved is compared
// as written.
func elsewhere(project, dir string) string {
	if dir == "" || sameDir(project, dir) {
		return ""
	}
	return dir
}

func sameDir(a, b string) bool {
	if a, b = filepath.Clean(a), filepath.Clean(b); a == b {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// probeCache is what the survey has already read of each instance, by ref.
// One terminal can be a target of one project and an attachment of another,
// and both views list its agents; reading it once per survey rather than once
// per view is what keeps the probe cost the instance count and not the
// project count. reads is what the survey read through each probe.
type probeCache struct {
	agents map[string][]revier.AgentView
	reads  probeReads
}

func newProbeCache() probeCache {
	return probeCache{agents: map[string][]revier.AgentView{}, reads: probeReads{}}
}

// probeReads is what one walk over panels read through each probe, by name:
// a survey's, or the walk that resolves an agent's address.
type probeReads map[string]*probeRun

// probeRun is what one walk read through one probe: how many agents were
// read and left unread after a cut, the error of the cut read, and each read
// that failed for a cause of its own, logged when the walk ends.
type probeRun struct {
	read, unread int
	cut          string
	failures     []failedRead
}

// failedRead is a read of one panel that failed for a cause other than a cut.
type failedRead struct {
	ref   revier.TargetRef
	panel revier.PanelID
	err   error
}

// read runs the probe over the panel and is what it reports: unknown for a
// read that failed or that a cut left out.
//
// A read whose error is the ctx's end cuts its probe for the rest of the
// walk: the probe is not asked again, and its agents not yet read are
// unknown. A read that fails for another cause is kept for log. A read that
// succeeds is logged at once, as logRead says, so a panel whose read failed
// before writes its "probe: recovered".
func (rs probeReads) read(ctx context.Context, probe revier.AgentProbe, ref revier.TargetRef, panel revier.Panel) revier.AgentState {
	unknown := revier.AgentState{Harness: probe.Name(), Status: revier.StatusUnknown}
	w := rs[probe.Name()]
	if w == nil {
		w = &probeRun{}
		rs[probe.Name()] = w
	}
	if w.cut != "" {
		w.unread++
		return unknown
	}
	state, err := probe.Inspect(ctx, panel)
	switch {
	case ctx.Err() != nil && errors.Is(err, ctx.Err()):
		w.cut = err.Error()
		w.unread++
		return unknown
	case err != nil:
		w.failures = append(w.failures, failedRead{ref: ref, panel: panel.ID, err: err})
		return unknown
	}
	w.read++
	return logRead(probe.Name(), ref, panel, state, nil)
}

// log writes, when the walk ends, what each probe's reads came to. A probe
// can read every panel through one shared source, as the claude probe reads
// its listing: a cut or a failure of that source fails every read at once,
// and a line per panel would say one thing as many times.
//
// The probe's line is a Warn "probe", once per different err, written for
// either of two walks:
//   - one whose ctx cut a read of the probe, with err errProbeCut;
//   - one in which every read of the probe failed, more than one, all with
//     the same err, with that err.
//
// Its fields are probe; read, failed and unread, how many of the probe's
// agents were read, whose read failed, and were not read; and cut, the error
// of the read the ctx's end cut. Its "probe: recovered", with the same fields,
// comes at the next walk that reads an agent through the probe with neither.
// A walk in which no read succeeded writes no "probe: recovered".
//
// Every other failed read is the line of its own panel, as logRead says: a
// probe that runs a command per panel can fail on two panels with one text
// for two causes, and only the panel says which agent failed.
func (rs probeReads) log() {
	for name, w := range rs {
		var errs []error
		if w.cut != "" {
			errs = append(errs, errProbeCut)
		}
		if shared := w.shared(); shared != nil {
			errs = append(errs, shared)
		} else {
			for _, f := range w.failures {
				logRead(name, f.ref, revier.Panel{ID: f.panel}, revier.AgentState{}, f.err)
			}
		}
		if len(errs) == 0 && w.read > 0 {
			errs = append(errs, nil)
		}
		for _, err := range errs {
			logging.Repeat("probe\x00walk\x00"+name, "probe", err, "probe", name, "read", w.read, "failed", len(w.failures), "unread", w.unread, "cut", w.cut)
		}
	}
}

// shared is the err every read of the walk failed with, where no read
// succeeded and more than one failed, all with the same err; else nil.
func (w *probeRun) shared() error {
	if w.read > 0 || len(w.failures) < 2 {
		return nil
	}
	for _, f := range w.failures[1:] {
		if f.err.Error() != w.failures[0].err.Error() {
			return nil
		}
	}
	return w.failures[0].err
}

// errProbeCut is the err of the line for a probe a walk's ctx cut, by its
// deadline or a cancel: one text whatever the read that was cut said, so an
// outage writes one line.
var errProbeCut = errors.New("the walk ended before the probe answered: its agents not yet read are unknown")

// agentsOf is the instance's agents, probed on the first view that asks.
func (c *Core) agentsOf(ctx context.Context, probed probeCache, inst revier.Instance) []revier.AgentView {
	k := key(inst.Ref)
	if agents, ok := probed.agents[k]; ok {
		return agents
	}
	agents := c.inspect(ctx, probed, inst)
	probed.agents[k] = agents
	return agents
}

func (c *Core) view(ctx context.Context, snap snapshot, failed hostErrs, p Project, bound Bindings, attached []revier.TargetRef, probed probeCache) revier.ProjectView {
	// A remote project's checkout, agents and programs are its host's word,
	// laid over this view by merge; the path is in the host's terms, and the
	// pane here that reaches the project is not the agent in it.
	local := p.Remote == nil
	v := revier.ProjectView{Project: p.Project, PathExists: local && dirExists(p.Path)}
	if p.Invalid != nil {
		v.Invalid = p.Invalid.Error()
	}

	// Probe every matched instance, not only home. An agent is wherever the
	// user put it - a pane of the workspace, or a target of its own - and a
	// dashboard that only looked at home would miss exactly the agent that had
	// been given its own window. One instance can back two targets, or a
	// target and an attachment; listing it twice would report the same agent
	// twice, so each lands in a view once, and the read behind it is the
	// survey's, not this view's.
	//
	// Each agent is labelled with the target its instance was first found
	// for, and then with the first open tab that lists its panel: the rule
	// places keeps for revier agent. An agent of a link that this side read
	// itself, in a terminal attached by hand, has none: the link's address
	// reaches the agents its host lists alone.
	seen := map[string]bool{}
	var tabs places
	probe := func(inst revier.Instance, target revier.TargetName) {
		if k := key(inst.Ref); !seen[k] {
			seen[k] = true
			read := inst
			if !local {
				read.Panels = make([]revier.Panel, len(inst.Panels))
				for i, panel := range inst.Panels {
					read.Panels[i] = linkPanel(panel)
				}
			}
			for _, a := range c.agentsOf(ctx, probed, read) {
				a.State.Dir = elsewhere(p.Path, a.State.Dir)
				a.Target = target
				v.Agents = append(v.Agents, a)
			}
			v.Programs = append(v.Programs, c.programs(inst)...)
		}
	}
	// A link's targets are panels running an ssh, and what the agent on the
	// far side is doing is its host's word, added by merge. Probing them
	// here would read the ssh.
	probeOnce := func(inst revier.Instance, target revier.TargetName) {
		if local {
			probe(inst, target)
		}
	}

	for i, t := range p.Targets {
		tv := revier.TargetView{Name: t.Name, Key: t.Key}
		if p.isTab(i) {
			tv, tab := c.tabView(snap, failed, p, i, bound, tv)
			if tab != nil && tabs.tabs == nil {
				tabs.tabs = map[string]revier.TargetName{}
			}
			tabs.addTab(tab)
			v.Targets = append(v.Targets, tv)
			continue
		}
		// A command target needs no host and holds no instance: it is
		// available unless its configuration refused it, and never held.
		if p.isCommand(i) {
			tv.Command = true
			switch {
			case p.Invalid != nil:
				tv.Reason = p.Invalid.Error()
			case p.compiled[i].err != nil:
				tv.Reason = p.compiled[i].err.Error()
			default:
				tv.Available = true
			}
			v.Targets = append(v.Targets, tv)
			continue
		}
		// What this machine serves to a terminal elsewhere is probed whether
		// or not a host here can realize the target: a machine reached over
		// ssh alone has no runtime.
		if inst, ok := c.served(snap, p, i); ok {
			probeOnce(inst, t.Name)
		}
		host, _, m, err := c.resolveAt(p, i)
		// A target no host here can realize is the expected headless result,
		// and Available already says it. A Reason is set only for the other
		// kind: a target its own configuration refused, which is a mistake in
		// a file and needs saying (decisions/0085).
		if err != nil && !errors.Is(err, ErrNoHost) {
			tv.Reason = err.Error()
		}
		if err == nil {
			tv.Available = true
			tv.Host = host.Name()
			// The host could not list: whether the target is up is not
			// known, which is not the same as stopped.
			if ferr := failed[host.Name()]; ferr != nil {
				tv.Unknown = ferr.Error()
				v.Targets = append(v.Targets, tv)
				continue
			}
			if inst, found := c.locate(snap, p, i, host, m, bound[t.Name]); found {
				tv.Ref = inst.Ref
				if t.Home {
					v.Running, v.Home = true, inst.Ref
				}
				probeOnce(inst, t.Name)
			}
		}
		v.Targets = append(v.Targets, tv)
	}
	// A gone attachment is left out rather than shown dead: the caller prunes
	// it from state against this same listing. A live one is probed like a
	// target, so a shutdown sees the agent in an attached terminal and keeps
	// it from ending unasked.
	//
	// A terminal attached by hand is recorded as the window and the terminal
	// inside it, and is one row here: the terminal's, the
	// side that holds the panels, so the agents of the row and the close that
	// ends them are the same instance's.
	window := c.terminalWindows(snap[nameOf(c.Runtime)], snap[nameOf(c.Window)], attached)
	// An attachment is probed for a link too: it is a
	// terminal of this machine, and taking the host's word as the project's
	// whole answer ended an agent in it unasked. An agent both sides report
	// is dropped to one by dropDoubles, on the panel it landed on. A panel the
	// link declares an agent's is read as declared by nobody, as linkPanel
	// says.
	for _, ref := range attached {
		if inst, ok := byRef(snap, ref); ok && !window[key(ref)] {
			v.Targets = append(v.Targets, revier.TargetView{Host: ref.Host, Ref: inst.Ref, Attached: true, Available: true})
			probe(inst, "")
		}
	}
	if local {
		tabs.label(v.Agents)
	}
	return v
}

// key is the identity of a ref within one survey.
func key(ref revier.TargetRef) string { return ref.Host + "\x00" + ref.ID }

// panelKey is the identity of a panel of a ref within one survey.
func panelKey(ref revier.TargetRef, panel revier.PanelID) string {
	return key(ref) + "\x00" + string(panel)
}

// inspect runs the first matching probe over every panel of an instance,
// with the status statusOf gives. A
// probe's Match decides what an agent panel is, not the host's PanelKind: a
// host says shell or tool and names no harness. A shell
// in the foreground is the one thing that overrules a probe, as it does for
// `revier agent`: the marker a harness leaves outlives it in a --hold window.
// Each read is one of the survey's walk, as probeReads.read says.
func (c *Core) inspect(ctx context.Context, probed probeCache, inst revier.Instance) []revier.AgentView {
	var out []revier.AgentView
	for _, panel := range inst.Panels {
		if probe, ok := c.agentProbe(panel); ok {
			out = append(out, revier.AgentView{Panel: panel.ID, Ref: inst.Ref, State: c.statusOf(ctx, panel, probed.reads.read(ctx, probe, inst.Ref, panel))})
		}
	}
	return out
}

// programs is each panel of inst that runs no agent and carries a record its
// programs reported, with the one that leads them (revier.Leading). A record
// names a program, not always an agent: terraform and rsync send them too.
// Only a panel with a record asks the probes whether it holds an agent.
func (c *Core) programs(inst revier.Instance) []revier.ProgramView {
	var out []revier.ProgramView
	for _, panel := range inst.Panels {
		r, ok := revier.Leading(panel.ProgramStatus, func(revier.ProgramStatus) bool { return true })
		if !ok {
			continue
		}
		if _, agent := c.agentProbe(panel); agent {
			continue
		}
		out = append(out, revier.ProgramView{Panel: panel.ID, Ref: inst.Ref, Status: r, Program: programOf(panel)})
	}
	return out
}

// programOf names what the panel runs: its command's program, else its
// title.
func programOf(panel revier.Panel) string {
	if len(panel.Command) > 0 {
		return filepath.Base(panel.Command[0])
	}
	return panel.Title
}

// probeFor returns the first probe that claims the panel.
func (c *Core) probeFor(panel revier.Panel) (revier.AgentProbe, bool) {
	for _, probe := range c.Probes {
		if probe.Match(panel) {
			return probe, true
		}
	}
	return nil, false
}

// read runs a probe over one agent's panel, the only read of its walk, and
// logs it as logRead says, a read its ctx cut included. A walk over several
// panels reads through probeReads.
func (c *Core) read(ctx context.Context, probe revier.AgentProbe, ref revier.TargetRef, panel revier.Panel) revier.AgentState {
	state, err := probe.Inspect(ctx, panel)
	return c.statusOf(ctx, panel, logRead(probe.Name(), ref, panel, state, err))
}

// statusOf is the state a probe read of the panel, with the status
// StatusProbe reads where it claims the panel. A read of StatusProbe that
// fails leaves the probe's status.
func (c *Core) statusOf(ctx context.Context, panel revier.Panel, state revier.AgentState) revier.AgentState {
	if c.StatusProbe == nil || !c.StatusProbe.Match(panel) {
		return state
	}
	if recorded, err := c.StatusProbe.Inspect(ctx, panel); err == nil {
		state.Status = recorded.Status
	}
	return state
}

// logRead is the state a read of a panel through the probe named reports. A
// probe that fails reports unknown rather than failing the survey: one broken
// harness must not blank the dashboard.
//
// A failure is one Warn "probe" per probe, panel and different err, with
// probe, ref, panel and err; the first success after it writes
// "probe: recovered". A panel id is unique only within its
// instance - a kitty window id within one kitty process - so the instance
// names the panel too. In a walk over several panels, a read its ctx cut,
// and a failure every read of the walk shares, write no such line:
// probeReads.log writes one for the probe.
func logRead(probe string, ref revier.TargetRef, panel revier.Panel, state revier.AgentState, err error) revier.AgentState {
	logging.Repeat("probe\x00"+probe+"\x00"+key(ref)+"\x00"+string(panel.ID), "probe", err, "probe", probe, "ref", ref, "panel", panel.ID)
	if err != nil {
		return revier.AgentState{Harness: probe, Status: revier.StatusUnknown}
	}
	return state
}
