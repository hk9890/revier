package core_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

// viewedTabs is addedTab's workspace drawn by a view of its own, as kitty
// draws hc, with its agents working: window w1 shows panel 1, w2 panel 2,
// and w3 panel 3.
func viewedTabs(t *testing.T) (*core.Core, *hosttest.FakeRuntime, []core.Project) {
	t.Helper()
	c, rt, projects := addedTab(t)
	c.Probes[0].(*hosttest.FakeProbe).State.Status = revier.StatusWorking
	view := hosttest.NewView("kitty")
	view.Keys = map[revier.PanelID]revier.PanelID{"w1": "1", "w2": "2", "w3": "3"}
	c.View = view
	return c, rt, projects
}

// tabClosePlan finds the tab of panel and plans its close.
func tabClosePlan(ctx context.Context, c *core.Core, projects []core.Project, panel revier.PanelID) (core.TabClose, error) {
	tc, err := c.FindTab(ctx, projects, panel)
	if err != nil {
		return core.TabClose{}, err
	}
	return c.TabClosePlan(ctx, tc)
}

// The close key in a window of a declared tab closes every panel of the
// tab, the declared shell and the working agent with it, as a terminal's
// own close of a tab ends every program in it. An agent's close there takes
// its panel alone, and refuses while it works; the tab close is forced, and
// the other tab stays.
func TestATabCloseEndsEveryPanelOfTheTab(t *testing.T) {
	c, rt, projects := viewedTabs(t)
	tc, err := tabClosePlan(t.Context(), c, projects, "w2")
	if err != nil {
		t.Fatalf("TabClosePlan: %v", err)
	}
	if tc.Project.Name != "revier" || len(tc.Plan) != 1 {
		t.Fatalf("project %q, plan %+v; want one step of revier", tc.Project.Name, tc.Plan)
	}
	step := tc.Plan[0]
	if !step.Tab || step.Action != core.ClosePanel || !slices.Equal(step.Panels, []revier.PanelID{"1", "2"}) || !step.Busy() {
		t.Fatalf("step = %+v, want the declared tab whole, its working agent in it", step)
	}
	a := agentOn(t, tc.Report, "2")
	if agentStep := c.ClosePlan(tc.Report, "revier", core.CloseRow{Agent: a.Ref, Panel: a.Panel}); !slices.Equal(agentStep[0].Panels, []revier.PanelID{"2"}) {
		t.Errorf("the agent's close takes %v, want its panel alone", agentStep[0].Panels)
	}

	out, err := c.Shutdown(t.Context(), tc.Plan, 0, core.ShutdownOpts{Projects: projects, Force: true})
	if err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if closed, open, failed := out.Counts(); closed != 1 || open != 0 || failed != 0 {
		t.Errorf("counts = %d closed, %d open, %d failed; want the step closed", closed, open, failed)
	}
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"1", "2"}) {
		t.Errorf("panels closed = %v, want the shell and the agent of the tab", rt.ClosedPanels)
	}
	left := survey(t, c, projects, nil).Instances
	if len(left) != 1 || len(left[0].Panels) != 2 || left[0].Panels[0].ID != "3" {
		t.Errorf("instances after = %+v, want the added tab alone", left)
	}
}

// A panel added to the tab between the plan and the close closes with it:
// the close means the tab, not the panels it held when the plan was drawn.
func TestATabCloseTakesAPanelAddedSince(t *testing.T) {
	c, rt, projects := viewedTabs(t)
	tc, err := tabClosePlan(t.Context(), c, projects, "w3")
	if err != nil {
		t.Fatalf("TabClosePlan: %v", err)
	}
	ref := tc.Plan[0].Ref
	rt.AddPanel(ref, revier.Panel{ID: "5", Kind: revier.PanelShell, Title: "zsh", Tab: "t2"})
	if _, err := c.Shutdown(t.Context(), tc.Plan, 0, core.ShutdownOpts{Projects: projects, Force: true}); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"3", "4", "5"}) {
		t.Errorf("panels closed = %v, want the added tab whole, the new shell in it", rt.ClosedPanels)
	}
}

// A window of the view that shows no panel, and a panel no project's
// workspace holds, close nothing: the key's own fallback closes the
// terminal's tab.
func TestATabCloseOutsideAWorkspaceClosesNothing(t *testing.T) {
	c, rt, projects := viewedTabs(t)
	rt.Add("htop", "kitty", revier.Panel{ID: "9", Kind: revier.PanelTool, Title: "htop"})
	c.View.(*hosttest.FakeView).Keys["w9"] = "9"
	for _, window := range []revier.PanelID{"w8", "w9"} {
		if _, err := tabClosePlan(t.Context(), c, projects, window); !errors.Is(err, core.ErrNoWorkspace) {
			t.Errorf("%s: err = %v, want ErrNoWorkspace", window, err)
		}
	}
	if len(rt.ClosedPanels) != 0 {
		t.Errorf("panels closed = %v, want none", rt.ClosedPanels)
	}
}

// The close key in the last tab of a workspace closes the tab, and the
// runtime ends the instance with it, as hc ends a session with its last
// terminal: the close reads an instance that is gone as closed.
func TestATabCloseOfTheLastTabEndsTheWorkspace(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.EndsEmpty = true
	declared := agent("2", "", "")
	declared.Tab = "t1"
	rt.Add("session:revier", "kitty", revier.Panel{ID: "1", Kind: revier.PanelShell, Title: "zsh", Tab: "t1"}, declared)
	probe := &hosttest.FakeProbe{Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking}}
	view := hosttest.NewView("kitty")
	view.Keys = map[revier.PanelID]revier.PanelID{"w2": "2"}
	c := &core.Core{Runtime: rt, View: view, Probes: []revier.AgentProbe{probe}}
	projects := []core.Project{prepared(t, agentProject())}

	tc, err := tabClosePlan(t.Context(), c, projects, "w2")
	if err != nil {
		t.Fatalf("TabClosePlan: %v", err)
	}
	if len(tc.Plan) != 1 || !slices.Equal(tc.Plan[0].Panels, []revier.PanelID{"1", "2"}) {
		t.Fatalf("plan = %+v, want the workspace's one tab whole", tc.Plan)
	}
	out, err := c.Shutdown(t.Context(), tc.Plan, 0, core.ShutdownOpts{Projects: projects, Force: true})
	if err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if closed, open, failed := out.Counts(); closed != 1 || open != 0 || failed != 0 || out[0].Open {
		t.Errorf("counts = %d closed, %d open, %d failed, result %+v; want the step closed", closed, open, failed, out[0])
	}
	if left := survey(t, c, projects, nil).Instances; len(left) != 0 {
		t.Errorf("instances after = %+v, want none", left)
	}
}

// The close key in the workspace of a link whose host did not answer marks
// the step as one whose agents could not be read. The close told to close
// such a step closes the tab's panels here; without it the tab stays.
func TestATabCloseOfALinkWhoseHostDidNotAnswer(t *testing.T) {
	for _, tc := range []struct {
		name   string
		unread bool
		closed int
		panels []revier.PanelID
	}{
		{"closed unread", true, 1, []revier.PanelID{"9", "10"}},
		{"left unread", false, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remote := hosttest.NewRemote("buildbox")
			remote.Err = errors.New("buildbox: hostname does not resolve")
			rt := hosttest.NewRuntime("rt")
			ssh := []string{"ssh", "-t", "buildbox"}
			rt.Add("far", "",
				revier.Panel{ID: "9", Kind: revier.PanelTool, Command: ssh, Tab: "t1"},
				revier.Panel{ID: "10", Kind: revier.PanelTool, Command: ssh, Tab: "t1"},
				revier.Panel{ID: "11", Kind: revier.PanelShell, Title: "zsh", Tab: "t2"})
			view := hosttest.NewView("kitty")
			view.Keys = map[revier.PanelID]revier.PanelID{"w9": "9"}
			c := &core.Core{Runtime: rt, View: view, Machine: "box", Remotes: map[string]revier.Remote{"buildbox": remote}}
			projects := []core.Project{linkProject(t)}

			plan, err := tabClosePlan(t.Context(), c, projects, "w9")
			if err != nil {
				t.Fatalf("TabClosePlan: %v", err)
			}
			if step := plan.Plan[0]; step.Unread == "" || step.Action != core.CloseUnread {
				t.Fatalf("step = %+v, want it marked as one whose agents could not be read", step)
			}
			out, err := c.Shutdown(t.Context(), plan.Plan, 0, core.ShutdownOpts{Projects: projects, Force: true, CloseUnread: tc.unread})
			if err != nil {
				t.Fatalf("Shutdown: %v", err)
			}
			if closed, _, _ := out.Counts(); closed != tc.closed || !slices.Equal(rt.ClosedPanels, tc.panels) {
				t.Errorf("closed %d, panels closed %v; want %d, %v", closed, rt.ClosedPanels, tc.closed, tc.panels)
			}
		})
	}
}

// A tab gone between the key and the plan closes nothing: the plan's survey
// finds no tab of the panel, and the key's fallback closes the terminal's
// tab.
func TestATabGoneBeforeThePlanClosesNothing(t *testing.T) {
	c, rt, projects := viewedTabs(t)
	listed, err := rt.Instances(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ref := listed[0].Ref
	lists := 0
	rt.OnInstances = func() {
		// The first listing is the one that finds the panel's workspace; the
		// second is the plan's survey.
		if lists++; lists == 2 {
			rt.Remove(ref)
		}
	}
	if _, err := tabClosePlan(t.Context(), c, projects, "w2"); !errors.Is(err, core.ErrNoPanel) {
		t.Errorf("err = %v, want ErrNoPanel", err)
	}
	if len(rt.ClosedPanels) != 0 {
		t.Errorf("panels closed = %v, want none", rt.ClosedPanels)
	}
}

// A tab row closes nothing of an instance that does not hold its panel, is
// not listed, or is no target of the project the row is of.
func TestATabRowClosesOnlyATabOfItsProject(t *testing.T) {
	c, rt, projects := viewedTabs(t)
	other := rt.Add("session:other", "kitty", revier.Panel{ID: "7", Kind: revier.PanelShell, Title: "zsh", Tab: "t1"})
	projects = append(projects, prepared(t, otherProject()))
	r := c.Survey(t.Context(), projects)
	i := slices.IndexFunc(r.Instances, func(in revier.Instance) bool { return in.Title == "session:revier" })
	if i < 0 {
		t.Fatalf("instances = %+v, want revier's workspace", r.Instances)
	}
	own := r.Instances[i].Ref
	if plan := c.ClosePlan(r, "other", core.CloseRow{Tab: other, Panel: "7"}); len(plan) != 1 || !plan[0].Tab {
		t.Fatalf("other's own tab: plan = %+v, want one tab step", plan)
	}
	for name, row := range map[string]core.CloseRow{
		"another project's instance": {Tab: other, Panel: "7"},
		"a panel it does not hold":   {Tab: own, Panel: "7"},
		"an instance not listed":     {Tab: revier.TargetRef{Host: "rt", ID: "99"}, Panel: "1"},
	} {
		if plan := c.ClosePlan(r, "revier", row); plan != nil {
			t.Errorf("%s: plan = %+v, want none", name, plan)
		}
	}
}

// The panel the key was pressed in can end between the plan and the close,
// as a shell that exits. The rest of its tab still closes, the working agent
// with it, and the other tab stays.
func TestATabCloseWhosePanelEndedSinceClosesTheRest(t *testing.T) {
	c, rt, projects := viewedTabs(t)
	tc, err := tabClosePlan(t.Context(), c, projects, "w1")
	if err != nil {
		t.Fatalf("TabClosePlan: %v", err)
	}
	if err := rt.ClosePanel(t.Context(), tc.Plan[0].Ref, "1"); err != nil {
		t.Fatal(err)
	}
	rt.ClosedPanels = nil
	out, err := c.Shutdown(t.Context(), tc.Plan, 0, core.ShutdownOpts{Projects: projects, Force: true})
	if err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if closed, open, _ := out.Counts(); closed != 1 || open != 0 || !slices.Equal(rt.ClosedPanels, []revier.PanelID{"2"}) {
		t.Errorf("%d closed, %d open, panels closed %v; want the agent's panel 2 closed", closed, open, rt.ClosedPanels)
	}
}

// The tab is hidden, and the view's own windows of it close, also where the
// survey used up the command's time: each runs on a budget of its own, and the
// view's own windows are read before the survey.
func TestATabsRestClosesWhenTheSurveyUsedUpTheTime(t *testing.T) {
	c, rt, projects := viewedTabs(t)
	view := c.View.(*hosttest.FakeView)
	view.Rest = map[revier.PanelID]string{"w2": "tab4"}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	lists := 0
	rt.OnInstances = func() {
		// The second listing is the plan's survey.
		if lists++; lists == 2 {
			<-ctx.Done()
		}
	}
	tc, err := tabClosePlan(ctx, c, projects, "w2")
	if err != nil {
		t.Fatalf("TabClosePlan: %v", err)
	}
	if c.HideTab(ctx, tc); !slices.Equal(view.Hidden, []revier.PanelID{"1", "2"}) {
		t.Errorf("hidden = %v, want the tab's panels", view.Hidden)
	}
	if err := c.CloseTabRest(ctx, tc); err != nil || !slices.Equal(view.RestClosed, []string{"tab4"}) {
		t.Errorf("CloseTabRest = %v, closed %q; want tab4 closed", err, view.RestClosed)
	}
}
