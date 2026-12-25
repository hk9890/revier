package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/hk9890/revier/internal/adapter/claude"
	"github.com/hk9890/revier/internal/adapter/gnome"
	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/adapter/kitty"
	"github.com/hk9890/revier/internal/adapter/proc"
	"github.com/hk9890/revier/internal/adapter/programstatus"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/popupswitch"
	"github.com/hk9890/revier/pkg/revier"
)

// newRuntime is hc, the one runtime (decisions/0233). Nothing probes it before a
// command runs: a command that needs it fails with what is wrong (hc.Unusable), and any other,
// the surface included, runs without it.
func newRuntime() *hc.Host {
	// Without its own path, a view's window over hc is not held once its
	// program ends: nothing worse.
	self, _ := os.Executable()
	return &hc.Host{Revier: self}
}

// The compiled-in views and window hosts, by name. Adding one is a line here
// and its name in the preference order below, not an init() somewhere, so what
// a build contains is readable in one place.
//
// viewAdapters is a variable, so a live test shows hc in a view that opens no
// window.
var viewAdapters = func(rt *hc.Host) map[string]revier.View {
	return map[string]revier.View{
		"kitty": &kitty.View{Runtime: rt},
	}
}

// popupListenOn is the control socket of the kitty the popup runs in.
var popupListenOn = kitty.PopupListenOn

func windowAdapters() map[string]revier.WindowController {
	return map[string]revier.WindowController{
		"gnome": &gnome.Host{},
	}
}

// retiredHosts is the runtime an older release ran workspaces in, whose refs a
// state file can still hold. kitty is a view now, and a view has no refs.
var retiredHosts = []string{"kitty"}

// probes lists the Claude probe, which claims Claude Code in any panel, then
// the probe of the panels a project declares an agent's. The status probe
// gives the status of every agent in such a panel that carries an OSC 7501
// record, over the matched probe's (decisions/0228).
func probes() (all []revier.AgentProbe, status revier.AgentProbe) {
	return []revier.AgentProbe{&claude.Probe{}, programstatus.Declared()}, programstatus.New()
}

// preference order used when config names none.
var (
	defaultViewOrder   = []string{"kitty"}
	defaultWindowOrder = []string{"gnome"}
)

// hostNone disables a host class. Listing it is how a machine that HAS a usable
// adapter runs without one anyway - a test that must not touch the desktop, or
// a user who wants revier to leave their windows alone. An empty list cannot
// express this: it means "search the defaults".
const hostNone = "none"

// selectHosts picks the view that shows rt and the window host of this machine.
// A run for another machine's desktop draws there, whatever [hosts] names, and
// its windows are that desktop's.
func selectHosts(ctx context.Context, cfg *config.Config, rt *hc.Host) (revier.View, revier.WindowController, error) {
	if relayed != nil {
		return relayed, nil, nil
	}
	view, err := selectHost(ctx, "view", cfg.Hosts.View, defaultViewOrder, viewAdapters(rt))
	if err != nil {
		return nil, nil, err
	}
	win, err := selectWindow(ctx, cfg)
	return view, win, err
}

// selectWindow picks the window host.
func selectWindow(ctx context.Context, cfg *config.Config) (revier.WindowController, error) {
	return selectHost(ctx, "window", cfg.Hosts.Window, defaultWindowOrder, windowAdapters())
}

// hostProblems is every name in [hosts] that no compiled-in adapter carries,
// in any position of its list. selectHost stops at the first name that
// works, so a name after it is never checked there, and an unknown name it
// does reach stops every command but doctor; doctor reads these instead.
func hostProblems(cfg *config.Config) []error {
	var errs []error
	check := func(kind string, want, adapters []string) {
		for _, name := range want {
			if name != hostNone && !slices.Contains(adapters, name) {
				errs = append(errs, unknownHost(kind, name, adapters))
			}
		}
	}
	check("view", cfg.Hosts.View, slices.Sorted(maps.Keys(viewAdapters(nil))))
	check("window", cfg.Hosts.Window, slices.Sorted(maps.Keys(windowAdapters())))
	return errs
}

// unknownHost is the error for a name in [hosts] that none of the adapters
// carries; it names theirs, and hostNone, as the names to use.
func unknownHost(kind, name string, adapters []string) error {
	return fmt.Errorf("hosts.%s: unknown host %q; known: %s", kind, name, strings.Join(slices.Concat(adapters, []string{hostNone}), ", "))
}

// probed is an adapter that selectHost can try: a view or a window host.
type probed interface {
	Name() string
	Probe(ctx context.Context) error
}

// selectHost picks one host of a kind, "view" or "window".
//
// A configured list is a preference order: each name is tried until one probes
// successfully. If none does, that is a hard error naming all of them - the
// user asked for these by name, and silently falling back to an adapter they
// did not list would hide a broken setup (decisions/0085). With no list
// configured the defaults are searched, and finding nothing is survivable:
// without a view hc runs unshown, as over ssh, and without a window host
// the window-only targets report unavailable.
func selectHost[H probed](ctx context.Context, kind string, want, defaults []string, adapters map[string]H) (H, error) {
	var none H
	if len(want) > 0 {
		var errs []error
		for _, name := range want {
			if name == hostNone {
				return none, nil
			}
			h, ok := adapters[name]
			if !ok {
				return none, unknownHost(kind, name, slices.Sorted(maps.Keys(adapters)))
			}
			if err := h.Probe(ctx); err != nil {
				errs = append(errs, probeErr(name, err))
				continue
			}
			return h, nil
		}
		return none, fmt.Errorf("no configured %s host is usable: %w", kind, errors.Join(errs...))
	}
	for _, name := range defaults {
		if h, ok := adapters[name]; ok && h.Probe(ctx) == nil {
			return h, nil
		}
	}
	return none, nil
}

// probeErr is a host's probe error with the host's name before it, unless the
// error starts with that name already, as those of the kitty view do.
func probeErr(name string, err error) error {
	if s := err.Error(); strings.HasPrefix(s, name+":") || strings.HasPrefix(s, name+" ") {
		return err
	}
	return fmt.Errorf("%s: %w", name, err)
}

// keyBinders are the desktops whose keyboard shortcuts revier can read. This
// is a shorter list than windowAdapters on purpose: reading a compositor's
// window list and reading a desktop's shortcut store are different jobs.
func keyBinders() map[string]revier.KeyBinder {
	return map[string]revier.KeyBinder{"gnome": &gnome.Keys{}}
}

// keyWriters are the desktops whose shortcuts revier can change. A writer is a
// separate type from the reader in the same adapter, so that the reader stays
// read-only and `revier setup status` cannot reach a write through it.
func keyWriters() map[string]revier.KeyBinder {
	return map[string]revier.KeyBinder{"gnome": &gnome.KeyWriter{}}
}

// selectKeyBinder picks the desktop to read shortcuts from. Finding none is
// survivable: every other command works, and `revier setup` says so.
func selectKeyBinder(ctx context.Context, binders map[string]revier.KeyBinder) revier.KeyBinder {
	for _, name := range defaultWindowOrder {
		b, ok := binders[name].(interface {
			revier.KeyBinder
			Probe(context.Context) error
		})
		if ok && b.Probe(ctx) == nil {
			return b
		}
	}
	return nil
}

// selectKeyWriter is the same choice, refusing a desktop that can only be
// read: a command that changes keys must not silently do nothing.
func selectKeyWriter(ctx context.Context, binders map[string]revier.KeyBinder) revier.KeyBinder {
	b := selectKeyBinder(ctx, binders)
	if _, ok := b.(revier.KeyWriter); !ok {
		return nil
	}
	return b
}

// termKeys is the terminal whose keys revier writes, and termKeyWriter the
// same terminal behind the type that writes. kitty is the one there is, and
// its configuration directory is there to read on any machine, so nothing is
// probed. As with the desktop's keys, `revier setup status` is given only the
// reader.
func termKeys() revier.TermKeys { return kitty.TermKeys{} }

func termKeyWriter() revier.TermKeyWriter { return kitty.TermKeyWriter{} }

// popupRules reads the window host's rules where its extension reads the
// rules revier writes for the popup, so that a launch leaves the popup's
// place to them. Elsewhere it is nil, and the launch
// places the popup.
func popupRules(win revier.WindowController) revier.WindowRules {
	h, ok := win.(*gnome.Host)
	if !ok {
		return nil
	}
	rules := h.Rules()
	if rules.CanAdd() != nil {
		return nil
	}
	return rules
}

func newCore(rt revier.Runtime, view revier.View, win revier.WindowController) *core.Core {
	all, status := probes()
	run := runTargetCommand
	if relayed != nil {
		run = runOnDesktop(relayed)
	}
	return &core.Core{Runtime: rt, View: view, Window: win, Retired: retiredHosts, Self: proc.RunsUnder(), Run: run, PopupSurface: popupswitch.Surface{}, Probes: all, StatusProbe: status}
}
