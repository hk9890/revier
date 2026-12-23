// Layer L2: where `revier shell new --split` opens its shell, and what the
// close of one panel ends, are decisions the core makes from what the hosts
// report.
package core_test

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/pkg/revier"
)

// splitDesktop is demo's workspace with one tab of a named agent, drawn by a
// view of its own, as kitty draws hc: window w1 shows the agent's panel, which
// sits in dir.
func splitDesktop(t *testing.T, demo core.Project, dir string) (*core.Core, *hosttest.FakeRuntime, revier.TargetRef) {
	t.Helper()
	rt := hosttest.NewRuntime("hc")
	ref := rt.Add("demo", "", revier.Panel{ID: "1", Kind: revier.PanelTool, Tab: "t1", Dir: dir, Vars: map[string]string{
		core.PanelTargetVar: "agent", core.PanelHomeVar: "home", revier.PanelAgentVar: "dtop", revier.PanelKindVar: "agent", revier.PanelLinkVar: "1",
	}})
	view := hosttest.NewView("kitty")
	view.Keys = map[revier.PanelID]revier.PanelID{"w1": "1"}
	return &core.Core{Runtime: rt, View: view}, rt, ref
}

// A split is the project's shell in the tab of the panel the key was pressed
// in, in that panel's directory, drawn and made current. It carries the marks
// of the target, and none of the agent beside it: an editor in it would count
// as an agent, and a Claude started in it would be restored as that agent.
func TestAShellSplitJoinsTheTabOfThePanel(t *testing.T) {
	demo := placeProject(t, "demo")
	here := mkdir(t, filepath.Join(demo.Path, "wt"))
	c, rt, ref := splitDesktop(t, demo, here)

	placeTab(t, c, []core.Project{demo}, core.TabRequest{Kind: revier.PanelShell, Panel: "w1", Split: true})
	if len(rt.Tabs) != 0 || len(rt.Splits) != 1 {
		t.Fatalf("tabs %+v, splits %+v; want one split and no tab", rt.Tabs, rt.Splits)
	}
	split := rt.Splits[0]
	if split.Ref != ref || split.Beside != "1" || split.Spec.Kind != revier.PanelShell || split.Spec.Dir != here {
		t.Errorf("split = %+v, want a shell beside panel 1 in %s", split, here)
	}
	if want := map[string]string{core.PanelTargetVar: "agent", core.PanelHomeVar: "home"}; !maps.Equal(split.Vars, want) {
		t.Errorf("vars = %v, want the target's marks %v", split.Vars, want)
	}
	view := c.View.(*hosttest.FakeView)
	if shown, _ := view.Showing(ref); !slices.Equal(shown, []revier.PanelID{"1", split.Panel}) {
		t.Errorf("view shows %v, want the split beside panel 1", shown)
	}
	if cur, err := view.FocusedPanel(t.Context(), ref); err != nil || cur != split.Panel {
		t.Errorf("current panel = %s, %v; want the split %s", cur, err, split.Panel)
	}
}

// A window no workspace holds gets no split, whatever a tab key does there,
// so the key's own fallback splits the terminal's way.
func TestAShellSplitOutsideAWorkspaceFails(t *testing.T) {
	demo := placeProject(t, "demo")
	c, rt, _ := splitDesktop(t, demo, demo.Path)
	_, err := c.PlaceTab(t.Context(), []core.Project{demo}, core.TabRequest{
		Kind: revier.PanelShell, Panel: "w8", Split: true, Outside: core.OutsideKey{Outside: core.OutsideTab},
	})
	if !errors.Is(err, core.ErrNoWorkspace) {
		t.Errorf("err = %v, want ErrNoWorkspace", err)
	}
	if beside := c.View.(*hosttest.FakeView).Beside; len(beside) != 0 || len(rt.Splits) != 0 {
		t.Errorf("beside %+v, splits %+v; want nothing opened", beside, rt.Splits)
	}
}

// plainRuntime is a runtime that adds no panel to an open tab, as kitty,
// whose own split is one.
type plainRuntime struct{ revier.Runtime }

func TestAShellSplitOnARuntimeWithoutOneFails(t *testing.T) {
	demo := placeProject(t, "demo")
	c, rt, _ := splitDesktop(t, demo, demo.Path)
	c.Runtime = plainRuntime{rt}
	_, err := c.PlaceTab(t.Context(), []core.Project{demo}, core.TabRequest{Kind: revier.PanelShell, Panel: "w1", Split: true})
	if !errors.Is(err, core.ErrNoSplit) || len(rt.Tabs) != 0 {
		t.Errorf("err = %v, tabs %+v; want ErrNoSplit and no tab in its place", err, rt.Tabs)
	}
}

// The close of a panel ends that panel alone, a working agent too, also in a
// tab agent new opened, where the agent's own close takes the tab.
func TestAPanelCloseEndsThePanelAlone(t *testing.T) {
	c, rt, projects := viewedTabs(t)
	l := &hosttest.FakeLedger{}
	c.Ledger = l
	project, err := c.ClosePanel(t.Context(), projects, "w3")
	if err != nil || project != "revier" {
		t.Fatalf("ClosePanel = %q, %v; want revier", project, err)
	}
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"3"}) {
		t.Errorf("panels closed = %v, want the agent's panel 3 alone", rt.ClosedPanels)
	}
	if lines := l.Noted(record.KindClose); len(lines) != 1 || lines[0].Project != "revier" || lines[0].Panel != "3" || lines[0].Err != "" {
		t.Errorf("close lines = %+v, want one of panel 3", lines)
	}
}

func TestAPanelCloseOutsideAWorkspaceClosesNothing(t *testing.T) {
	c, rt, projects := viewedTabs(t)
	if _, err := c.ClosePanel(t.Context(), projects, "w8"); !errors.Is(err, core.ErrNoWorkspace) {
		t.Errorf("err = %v, want ErrNoWorkspace", err)
	}
	if len(rt.ClosedPanels) != 0 {
		t.Errorf("panels closed = %v, want none", rt.ClosedPanels)
	}
}
