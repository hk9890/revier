package core_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// awayWindows are this desktop's windows of other machines.
type awayWindows struct {
	now, last, key revier.TargetRef
	panel          revier.PanelID
	err            error
}

func (a *awayWindows) AwayFocused(context.Context) (now, last revier.TargetRef, err error) {
	return a.now, a.last, a.err
}

func (a *awayWindows) AwayPanel(context.Context, revier.PanelID) (revier.TargetRef, revier.PanelID, error) {
	return a.key, a.panel, a.err
}

// A window of another machine's project means that project: a command that asks
// for the project in front never falls back to one of this machine.
func TestAWindowOfAnotherMachineIsNoProjectHere(t *testing.T) {
	win, windows := hosttest.New("gnome"), &awayWindows{}
	// A project of this machine whose rule would take the window by its title.
	local := revier.Project{Name: "demo", Path: "/p", Targets: []revier.Target{{Name: "home", Home: true, Window: &revier.Realization{Launch: []string{"x"}, Match: revier.Match{Title: "demo"}}}}}
	led := &hosttest.FakeLedger{Stored: state.State{Current: "demo", Bound: map[revier.ProjectName]map[revier.TargetName]revier.TargetRef{}}}
	c := &core.Core{Window: win, Away: windows, Ledger: led}
	projects := []core.Project{prepared(t, local)}
	want := func(what string, project revier.ProjectName) {
		t.Helper()
		p, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true})
		var away core.Elsewhere
		if !errors.As(err, &away) || away.Machine != "box" || away.Project != project {
			t.Errorf("%s: %s, %v; want box named", what, p.Name, err)
		}
	}
	if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true}); err != nil || p.Name != "demo" {
		t.Fatalf("with no window: %s, %v; want the last project", p.Name, err)
	}
	win.SetFocus(win.Add("box: demo", "kitty"))
	windows.now = awayInstance()
	want("in front", "")
	windows.now, windows.last = revier.TargetRef{}, awayInstance()
	win.SetFocus(win.Add("a page", "browser"))
	want("in front last", "")
	// A window this desktop opened for a target of the project there.
	code := win.Add("demo [SSH: box]", "Code")
	led.Stored.Bound[core.AwayProject("box", "shop")] = map[revier.TargetName]revier.TargetRef{"code": code}
	win.SetFocus(code)
	windows.last = revier.TargetRef{}
	want("a window opened for it", "shop")
	led.Stored.Bound = map[revier.ProjectName]map[revier.TargetName]revier.TargetRef{core.AwayProject("fd00::5", "shop"): {"code": code}}
	var away core.Elsewhere
	if _, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true}); !errors.As(err, &away) || away.Machine != "fd00::5" || away.Project != "shop" {
		t.Errorf("a machine named by its address: %v (%+v), want fd00::5 and shop", err, away)
	}
	if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Name: "demo", Away: true}); err != nil || p.Name != "demo" {
		t.Errorf("a project named: %s, %v; want it obeyed", p.Name, err)
	}
}

// awayInstance is a workspace of the machine box, as this desktop knows it.
func awayInstance() revier.TargetRef {
	return revier.TargetRef{Host: "hc", ID: "c0re/0123"}.OnMachine("box")
}

// A key pressed in a window of another machine opens and closes nothing here,
// whatever the key does outside a workspace, and also while this machine's own
// runtime does not answer.
func TestAKeyInAWindowOfAnotherMachineActsOnNothingHere(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("home", "kitty", revier.Panel{ID: "t1"})
	rt.SetInstancesErr(errors.New("down"))
	c := &core.Core{Runtime: rt, View: rt, Away: &awayWindows{key: awayInstance(), panel: "t1"}}
	projects := []core.Project{prepared(t, splitProject())}
	want := func(what string, err error) {
		t.Helper()
		var away core.Elsewhere
		if !errors.As(err, &away) || away.Machine != "box" || away.Panel != "t1" {
			t.Errorf("%s: %v, want panel t1 of box", what, err)
		}
	}
	for _, kind := range []revier.PanelKind{revier.PanelShell, revier.PanelAgent} {
		_, err := c.PlaceTab(t.Context(), projects, core.TabRequest{Kind: kind, Panel: "7", Outside: core.OutsideKey{Outside: core.OutsideAgent}})
		want("a new "+string(kind), err)
	}
	_, err := c.PlaceTab(t.Context(), projects, core.TabRequest{Kind: revier.PanelShell, Panel: "7", Split: true})
	want("a split", err)
	_, err = c.TabClosePlan(t.Context(), projects, "7")
	want("a tab close", err)
	_, err = c.ClosePanel(t.Context(), projects, "7")
	want("a panel close", err)
	c.Away = &awayWindows{err: errors.New("kitty does not answer")}
	if _, err := c.PlaceTab(t.Context(), projects, core.TabRequest{Kind: revier.PanelShell, Panel: "7"}); err == nil || !strings.Contains(err.Error(), "does not answer") {
		t.Errorf("a key in a window nobody can tell = %v, want it refused", err)
	}
	if len(rt.Tabs) != 0 {
		t.Errorf("tabs %+v, want nothing opened here", rt.Tabs)
	}
}

// A command that another desktop sent for its window in front is for the project
// of that window, wherever the person went meanwhile.
func TestTheWindowInFrontThereNamesTheProject(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	diff := rt.Add("diff", "kitty")
	c := &core.Core{Runtime: rt, View: rt, Front: diff, Ledger: &hosttest.FakeLedger{Stored: state.State{Current: "other"}}}
	projects := []core.Project{prepared(t, revier.Project{Name: "other", Path: "/o"}), prepared(t, diffProject())}
	if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Dir: "/o", Away: true}); err != nil || p.Name != "revier" {
		t.Errorf("project = %s, %v; want the one of the window", p.Name, err)
	}
	// One that the person bound to the project by hand.
	c.Front = rt.Add("by hand", "kitty")
	c.Ledger = &hosttest.FakeLedger{Stored: state.State{Attached: map[revier.ProjectName][]revier.TargetRef{"revier": {c.Front}}}}
	if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true}); err != nil || p.Name != "revier" {
		t.Errorf("project of a terminal attached by hand = %s, %v; want revier", p.Name, err)
	}
	c.Front.ID = "gone"
	if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true}); !errors.Is(err, core.ErrNoProject) {
		t.Errorf("project = %s, %v; want none guessed for a window that is gone", p.Name, err)
	}
}

// The machine's own desktop has the target in a window; another desktop shows it
// in a terminal. The one is no launch the other waits for, and the terminal does
// not take the window's binding, by which alone it is found again.
func TestATargetShownElsewhereLeavesTheWindowHereAlone(t *testing.T) {
	window := revier.TargetRef{Host: "gnome", ID: "42"}
	led := &hosttest.FakeLedger{Stored: state.State{
		Launch: &state.Launch{Project: "revier", Target: "diff", At: time.Now()},
		Bound:  map[revier.ProjectName]map[revier.TargetName]revier.TargetRef{"revier": {"diff": window}},
	}}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), View: &raisingView{FakeView: hosttest.NewView("relay")}, Ledger: led}
	ref, _, err := c.ActivateWaiting(t.Context(), prepared(t, diffProject()), "diff", nil)
	if err != nil || ref.Host != "rt" {
		t.Fatalf("landed on %+v, %v; want the terminal opened", ref, err)
	}
	if got := led.State().Bound["revier"]["diff"]; got != window {
		t.Errorf("bound to %+v, want the window still", got)
	}
	if got := led.State().Launch; got == nil || got.Target != "diff" {
		t.Errorf("launch on record = %+v, want the window still awaited", got)
	}
}

// A runner that says that what the target shows is in front makes the press the
// second one: it goes home and records no run.
func TestARunOfWhatIsInFrontGoesHome(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	home := rt.Add("home", "kitty")
	led := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: rt, View: rt, Ledger: led, Run: func(context.Context, []string, string) error { return core.ErrInFront }}
	p := diffProject()
	p.Targets[1] = revier.Target{Name: "web", Command: &revier.Command{Run: []string{"open"}}}
	ref, res, err := c.ActivateWaiting(t.Context(), prepared(t, p), "web", nil)
	if err != nil || ref != home || res.Ran || led.State().LastRun != nil {
		t.Errorf("landed on %v, ran %v, %v; want home %v and no run", ref, res.Ran, err, home)
	}
}

// A press is the second one while the window the last run left the focus on
// still has it.
func TestInFrontIsTheWindowTheLastRunLeftTheFocusOn(t *testing.T) {
	win := hosttest.New("gnome")
	page, other := win.Add("page", "browser"), win.Add("other", "browser")
	c := &core.Core{Window: win, Ledger: &hosttest.FakeLedger{}, Run: func(ctx context.Context, _ []string, _ string) error { return win.Focus(ctx, page) }}
	p := prepared(t, revier.Project{Name: "demo", Targets: []revier.Target{{Name: "web", Command: &revier.Command{Run: []string{"open"}}}}})
	win.SetFocus(other)
	if c.InFront(t.Context(), p, "web") {
		t.Error("in front before any run")
	}
	if _, _, err := c.ActivateWaiting(t.Context(), p, "web", nil); err != nil {
		t.Fatal(err)
	}
	if !c.InFront(t.Context(), p, "web") {
		t.Error("not in front on the window the run raised")
	}
	win.SetFocus(other)
	if c.InFront(t.Context(), p, "web") {
		t.Error("in front with another window in front")
	}
}
