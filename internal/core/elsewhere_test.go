package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// awayInstance is a workspace of the machine box, shown on this desktop.
func awayInstance() revier.Instance {
	return revier.Instance{
		Ref: revier.TargetRef{Host: "rt", ID: "c0re/0123"}.OnMachine("box"), Title: "box: demo",
		Panels: []revier.Panel{{ID: "t1"}},
	}
}

// A window of another machine's project means that project: a command that asks
// for the project in front never falls back to one of this machine.
func TestAWindowOfAnotherMachineIsNoProjectHere(t *testing.T) {
	rt, view := hosttest.NewRuntime("rt"), hosttest.NewView("kitty")
	c := &core.Core{Runtime: rt, View: view, Ledger: &hosttest.FakeLedger{Stored: state.State{Current: "revier"}}}
	projects := []core.Project{prepared(t, splitProject())}
	if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true}); err != nil || p.Name != "revier" {
		t.Fatalf("with no window: %s, %v; want the last project", p.Name, err)
	}
	inst := awayInstance()
	if _, err := view.Show(t.Context(), inst, true); err != nil {
		t.Fatal(err)
	}
	if err := view.Focus(t.Context(), inst.Ref); err != nil {
		t.Fatal(err)
	}
	for _, where := range []string{"focused", "focused last"} {
		_, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true})
		var away core.Elsewhere
		if !errors.As(err, &away) || away.Machine != "box" || away.Ref.ID != inst.Ref.ID {
			t.Errorf("%s: %v, want box named", where, err)
		}
		view.Blur()
	}
	if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Name: "revier", Away: true}); err != nil || p.Name != "revier" {
		t.Errorf("a project named: %s, %v; want it obeyed", p.Name, err)
	}
}

// awayFinder is a view whose key window 7 shows a panel of another machine.
type awayFinder struct{ *hosttest.FakeView }

func (awayFinder) FindPanel(context.Context, []revier.Instance, revier.PanelID) (revier.TargetRef, revier.PanelID, error) {
	return awayInstance().Ref, "t1", nil
}

// A key pressed in a window of another machine opens and closes nothing here,
// whatever the key does outside a workspace.
func TestAKeyInAWindowOfAnotherMachineActsOnNothingHere(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("home", "kitty", revier.Panel{ID: "t1"})
	view := awayFinder{hosttest.NewView("kitty")}
	c := &core.Core{Runtime: rt, View: view}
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
	if len(rt.Tabs) != 0 || len(view.Beside) != 0 || len(rt.Opened) != 0 {
		t.Errorf("tabs %+v, beside %+v; want nothing opened here", rt.Tabs, view.Beside)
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
