package main

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/kitty"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

func TestSelectHostFallsThroughThePreferenceList(t *testing.T) {
	broken := hosttest.New("broken")
	broken.ProbeErr = errors.New("not here")
	working := hosttest.New("working")
	adapters := map[string]revier.WindowController{"broken": broken, "working": working}

	got, err := selectHost(t.Context(), "window", []string{"broken", "working"}, defaultWindowOrder, adapters)
	if err != nil {
		t.Fatalf("selectHost: %v", err)
	}
	if got == nil || got.Name() != "working" {
		t.Fatalf("selected %v, want the second entry: a list is a preference order", got)
	}
}

// A probe error that names its host already, as the kitty view's does, is not
// given the name a second time. One that does not is given it. The error names
// every failed host: silently running with no host would hide a broken setup
// the user described by name.
func TestSelectHostNamesEachHostOnce(t *testing.T) {
	kit := hosttest.New("kitty")
	kit.ProbeErr = errors.New("kitty: no display to show a window on")
	other := hosttest.New("other")
	other.ProbeErr = errors.New("not on PATH")
	adapters := map[string]revier.WindowController{"kitty": kit, "other": other}

	_, err := selectHost(t.Context(), "window", []string{"kitty", "other"}, defaultWindowOrder, adapters)
	want := "no configured window host is usable: kitty: no display to show a window on\nother: not on PATH"
	if err == nil || err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestSelectHostRejectsAnUnknownName(t *testing.T) {
	_, err := selectHost(t.Context(), "view", []string{"ghostty"}, defaultViewOrder, viewAdapters(newRuntime()))
	if want := `hosts.view: unknown host "ghostty"; known: kitty, none`; err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

// "none" disables a host class even on a machine where an adapter would work.
// It is how a test, or a user who wants their windows left alone, opts out.
func TestHostNoneDisablesTheClass(t *testing.T) {
	working := hosttest.New("gnome")
	adapters := map[string]revier.WindowController{"gnome": working}

	got, err := selectHost(context.Background(), "window", []string{hostNone, "gnome"}, defaultWindowOrder, adapters)
	if err != nil {
		t.Fatalf("selectHost: %v", err)
	}
	if got != nil {
		t.Fatalf("selected %v, want none", got)
	}
}

// No configured list and nothing usable is survivable: window-only targets
// report unavailable rather than the command failing.
func TestSelectWindowWithNoDefaultsAvailable(t *testing.T) {
	got, err := selectHost(context.Background(), "window", nil, defaultWindowOrder, map[string]revier.WindowController{})
	if err != nil {
		t.Fatalf("selectHost: %v", err)
	}
	if got != nil {
		t.Fatalf("selected %v, want nil", got)
	}
}

// The Claude probe comes first, so Claude Code in a panel its project
// declares an agent's keeps its resume and its detail. The probe of declared
// panels follows it, and the status probe is listed as no probe.
func TestTheClaudeProbeComesFirst(t *testing.T) {
	all, status := probes()
	var names []string
	for _, p := range all {
		names = append(names, p.Name())
	}
	if got, want := strings.Join(names, " "), "claude program-status"; got != want {
		t.Errorf("probes = %q, want %q", got, want)
	}
	if status == nil || slices.Contains(all, status) {
		t.Errorf("status probe = %v, want one that claims no agent", status)
	}
}

// A tool panel its project declares an agent's, whose OSC 7501 record says
// an app no list names is blocked, is a blocked agent named by the program
// it runs: no configuration is needed. The same panel with no declaration is no agent,
// and shows as a program.
func TestARecordInADeclaredPanelGivesTheStatus(t *testing.T) {
	for _, declared := range []bool{true, false} {
		panel := revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "zed", Command: []string{"zed"},
			ProgramStatus: []revier.ProgramStatus{{State: "blocked", App: "zed-agent"}}}
		if declared {
			panel.Vars = map[string]string{revier.PanelKindVar: string(revier.PanelAgent)}
		}
		rt := hosttest.NewRuntime("rt")
		rt.Add("session:demo", "kitty", panel)
		all, status := probes()
		c := &core.Core{Runtime: rt, View: rt, Probes: all, StatusProbe: status}
		p := core.PrepareProject(revier.Project{Name: "demo", Path: "/home/user/dev/demo", Targets: []revier.Target{{
			Name: "home", Home: true,
			Runtime: &revier.Realization{Launch: []string{"kitty"}, Match: revier.Match{Title: "^session:demo$"}},
		}}})
		v := c.Survey(t.Context(), []core.Project{p}).Views[0]
		switch {
		case declared && (len(v.Agents) != 1 || v.Agents[0].State.Harness != "zed" || v.Agents[0].State.Status != revier.StatusBlocked):
			t.Errorf("declared: agents = %+v, want one zed agent, blocked", v.Agents)
		case !declared && (len(v.Agents) != 0 || len(v.Programs) != 1 || v.Programs[0].Status.App != "zed-agent"):
			t.Errorf("not declared: agents = %+v, programs = %+v; want no agent and the one program", v.Agents, v.Programs)
		}
	}
}

// selectHost skips a default it cannot find without a word, so a name spelled
// one way in the order and another in the registry drops that adapter, and an
// adapter left out of the order is never tried.
func TestEveryAdapterIsInItsDefaultOrder(t *testing.T) {
	check := func(kind string, registry, order []string) {
		if !slices.Equal(registry, slices.Sorted(slices.Values(order))) {
			t.Errorf("%s adapters %q, default order %q: want the same names", kind, registry, order)
		}
	}
	check("view", slices.Sorted(maps.Keys(viewAdapters(nil))), defaultViewOrder)
	check("window", slices.Sorted(maps.Keys(windowAdapters())), defaultWindowOrder)
}

// With no list hc is shown by kitty where kitty and a display are, and by no
// view where they are not, as over ssh. A configured view is a preference order:
// kitty that cannot show hc is refused with the reason, and "none" leaves hc
// unshown.
func TestWhichViewShowsHc(t *testing.T) {
	for _, tc := range []struct {
		name    string
		want    []string
		display bool
		shown   bool
		refused string
	}{
		{"no list, a display", nil, true, true, ""},
		{"no list, no display", nil, false, false, ""},
		{"kitty, a display", []string{"kitty"}, true, true, ""},
		{"kitty, no display", []string{"kitty"}, false, false, "no configured view host is usable: kitty: no display"},
		{"kitty or none, no display", []string{"kitty", hostNone}, false, false, ""},
		{"none, a display", []string{hostNone}, true, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kittyOnPath(t, tc.display)
			rt := newRuntime()
			cfg := &config.Config{Hosts: config.Hosts{View: tc.want, Window: []string{hostNone}}}
			view, win, err := selectHosts(t.Context(), cfg, rt)
			if tc.refused != "" {
				if err == nil || !strings.HasPrefix(err.Error(), tc.refused) {
					t.Fatalf("err = %v, want %q", err, tc.refused)
				}
				return
			}
			if err != nil || win != nil {
				t.Fatalf("window %v, err %v; want none", win, err)
			}
			if kv, ok := view.(*kitty.View); ok != tc.shown || (view != nil) != tc.shown || ok && kv.Runtime != rt {
				t.Errorf("view %#v, want the kitty view over hc: %v", view, tc.shown)
			}
		})
	}
}
