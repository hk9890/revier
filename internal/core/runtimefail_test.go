// Layer L2: what the core reports when the runtime fails in the middle of an
// operation. Each failure has a contract of its own: whether the caller is
// told to do it again, and whether what did open is still reported so the
// next press finds it.
package core_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// The text arrived and the Enter did not. The error says so, because a caller
// that prompts again types the text a second time.
func TestAPromptWhoseEnterIsLostSaysTheTextSitsUnsent(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "idle"))
	a, err := c.Agent(context.Background(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}
	rt.SendErr, rt.SendsBeforeErr = errRuntimeGone, 1

	state, err := c.Prompt(context.Background(), a, "hello", time.Millisecond)
	if !errors.Is(err, errRuntimeGone) || !strings.Contains(err.Error(), "sits unsent in the composer") {
		t.Fatalf("err = %v, want the runtime's failure, named as a text left unsent", err)
	}
	if state.Status != revier.StatusIdle {
		t.Errorf("state = %v, want the idle the agent was read in", state.Status)
	}
	if want := []hosttest.Sent{{Ref: a.Ref, Panel: "1", Text: "hello"}}; !slices.Equal(rt.Sent, want) {
		t.Errorf("sent = %+v, want the text alone", rt.Sent)
	}
}

// Nothing arrived, so nothing sits in the composer and the error does not say
// that it does: this prompt can be given again.
func TestAPromptThatTypesNothingIsThePlainFailure(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "idle"))
	a, err := c.Agent(context.Background(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}
	rt.SendErr = errRuntimeGone

	_, err = c.Prompt(context.Background(), a, "hello", time.Millisecond)
	if !errors.Is(err, errRuntimeGone) || strings.Contains(err.Error(), "unsent") {
		t.Fatalf("err = %v, want the runtime's failure and no word of a text left unsent", err)
	}
	if len(rt.Sent) != 0 {
		t.Errorf("sent = %+v, want nothing", rt.Sent)
	}
}

// Two of three keys arrived. The error says how many, because a caller that
// sends them all again types those two a second time.
func TestSendKeysThatStopPartWaySayHowManyArrived(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "idle"))
	a, err := c.Agent(context.Background(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}
	rt.SendErr, rt.SendsBeforeErr = errRuntimeGone, 2

	err = c.SendKeys(context.Background(), a, []string{"down", "2", "enter"}, time.Millisecond)
	if !errors.Is(err, errRuntimeGone) || !strings.Contains(err.Error(), "2 of 3 keys reached the panel") {
		t.Fatalf("err = %v, want the runtime's failure, with the two keys that arrived counted", err)
	}
	if len(rt.Sent) != 2 {
		t.Errorf("sent = %+v, want the first two keys", rt.Sent)
	}
}

// A workspace this press opened for a tab is reported when the tab cannot be
// focused, as it is when the tab cannot be opened: the caller pins it and the
// next press does not open another. The workspace lists no tab here, so the
// focus that fails is the tab's and not the one of the workspace's own tabs.
func TestATabThatCannotBeFocusedInTheWorkspaceItOpenedReportsTheWorkspace(t *testing.T) {
	rt := hosttest.NewRuntime("kitty")
	rt.FocusPanelErr = errRuntimeGone
	c := &core.Core{Runtime: rt, View: rt}
	proj := tabProject()
	proj.Targets[0].Runtime.Tabs, proj.Targets[0].Runtime.Launch = nil, []string{"zsh"}

	res, err := press(context.Background(), c, prepared(t, proj), "tickets")
	if !errors.Is(err, errRuntimeGone) {
		t.Fatalf("err = %v, want the focus failure", err)
	}
	if len(rt.Opened) != 1 || len(rt.Tabs) != 1 || res.Target != "home" || res.Ref.IsZero() {
		t.Errorf("result = %+v, opened %d, tabs %d; want the opened workspace reported as home", res, len(rt.Opened), len(rt.Tabs))
	}
}

// A workspace that was there is the caller's already, so the failure reports
// nothing to pin, and the OS window is not raised around a tab that is not
// showing.
func TestATabThatCannotBeFocusedInAnOpenWorkspaceReportsNothing(t *testing.T) {
	rt, wm, _ := tabHosts(t)
	rt.FocusPanelErr = errRuntimeGone
	c := &core.Core{Runtime: rt, View: rt, Window: wm}

	res, err := press(context.Background(), c, prepared(t, tabProject()), "tickets")
	if !errors.Is(err, errRuntimeGone) {
		t.Fatalf("err = %v, want the focus failure", err)
	}
	if !res.Ref.IsZero() || res.Launched {
		t.Errorf("result = %+v, want nothing to pin", res)
	}
	if len(wm.Focuses) != 0 {
		t.Errorf("window focuses = %v, want none", wm.Focuses)
	}
}

// The second press on a tab goes home by making the workspace's own panel
// current. When that fails the press is a failure and reports nothing: the
// tab is still the one showing.
func TestAReturnHomeFromATabThatCannotBeFocusedIsAFailure(t *testing.T) {
	rt, wm, osw := tabHosts(t)
	c := &core.Core{Runtime: rt, View: rt, Window: wm}
	p := prepared(t, tabProject())
	if _, err := press(context.Background(), c, p, "tickets"); err != nil {
		t.Fatalf("Go: %v", err)
	}
	wm.SetFocus(osw)
	rt.FocusPanelErr = errRuntimeGone

	res, err := press(context.Background(), c, p, "tickets")
	if !errors.Is(err, errRuntimeGone) || !strings.Contains(err.Error(), "focus home") {
		t.Fatalf("err = %v, want the failure to focus home", err)
	}
	if res.Target != "" || !res.Ref.IsZero() {
		t.Errorf("result = %+v, want nothing: the press did not land on home", res)
	}
	if last := lastPanelFocus(t, rt); last != "1" {
		t.Errorf("last panel focus = %s, want the workspace's own panel asked for", last)
	}
}

// restoreWithAgentTabs is agentProject restored on a fresh runtime with one agent in the
// layout and two past it, after the runtime was set up to fail. The error is
// the launch's: the workspace is reported with it or without it.
func restoreWithAgentTabs(t *testing.T, fail func(*hosttest.FakeRuntime)) (core.Result, *hosttest.FakeRuntime, error) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	fail(rt)
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}}
	res, err := pressResuming(context.Background(), c, prepared(t, agentProject()), "home", []core.Resume{
		{Harness: "claude", Session: "declared"},
		{Harness: "claude", Session: "second"},
		{Harness: "claude", Session: "third"},
	})
	if res.Ref.IsZero() {
		t.Fatalf("the opened workspace is not reported: %v", err)
	}
	return res, rt, err
}

// A restore reads the current panel before its first agent tab, to make it
// current again after them. When that read fails no tab is opened: every agent
// past the layout is named as not added, with the reason beside them.
func TestARestoreThatCannotReadTheCurrentPanelAddsNoAgentTab(t *testing.T) {
	res, rt, err := restoreWithAgentTabs(t, func(rt *hosttest.FakeRuntime) { rt.FocusedPanelErr = errRuntimeGone })

	if err != nil {
		t.Errorf("ActivateWaiting: %v; the workspace opened, so an agent tab's failure is not the launch's", err)
	}
	if !errors.Is(res.AgentErr, errRuntimeGone) {
		t.Errorf("AgentErr = %v, want the runtime's failure", res.AgentErr)
	}
	if want := []core.AgentOutcome{core.AgentResumed, core.AgentNotAdded, core.AgentNotAdded}; !slices.Equal(res.Agents, want) {
		t.Errorf("Agents = %v, want %v", res.Agents, want)
	}
	if len(rt.Tabs) != 0 {
		t.Errorf("tabs = %+v, want none", rt.Tabs)
	}
}

// The tabs opened and the workspace's own panel could not be made current
// again. The agents run, so each keeps its outcome, and the failure is told.
// The active tab cannot be made current either, which is the launch's failure.
func TestARestoreThatCannotFocusTheWorkspaceAgainKeepsItsAgents(t *testing.T) {
	whole, _, err := restoreWithAgentTabs(t, func(*hosttest.FakeRuntime) {})
	if err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	res, rt, err := restoreWithAgentTabs(t, func(rt *hosttest.FakeRuntime) { rt.FocusPanelErr = errRuntimeGone })

	if !errors.Is(err, errRuntimeGone) || !strings.Contains(err.Error(), "focus tab agent of home") {
		t.Errorf("err = %v, want the failure to focus the active tab", err)
	}
	if !errors.Is(res.AgentErr, errRuntimeGone) || !strings.Contains(res.AgentErr.Error(), "focus the workspace after its agent tabs") {
		t.Errorf("AgentErr = %v, want the focus failure after the tabs", res.AgentErr)
	}
	if !slices.Equal(res.Agents, whole.Agents) || slices.Contains(res.Agents, core.AgentNotAdded) {
		t.Errorf("Agents = %v, want %v as with no failure", res.Agents, whole.Agents)
	}
	if len(rt.Tabs) != 2 {
		t.Errorf("tabs = %d, want both agents past the layout opened", len(rt.Tabs))
	}
}

// A tab that did not open and a workspace that could not be made current
// again are two failures. The second does not replace the first, which is why
// the agents are named as not added.
func TestARestoreTellsTheTabFailureWithTheFocusFailureAfterIt(t *testing.T) {
	errNoTab := errors.New("the tab did not open")
	res, _, err := restoreWithAgentTabs(t, func(rt *hosttest.FakeRuntime) {
		rt.OpenTabErr, rt.FocusPanelErr = errNoTab, errRuntimeGone
	})

	if !errors.Is(err, errRuntimeGone) || errors.Is(err, errNoTab) {
		t.Errorf("err = %v, want the failure to focus the active tab alone: an agent tab's failure is not the launch's", err)
	}
	if !errors.Is(res.AgentErr, errNoTab) || !errors.Is(res.AgentErr, errRuntimeGone) {
		t.Errorf("AgentErr = %v, want the tab's failure and the focus failure", res.AgentErr)
	}
	if want := []core.AgentOutcome{core.AgentResumed, core.AgentNotAdded, core.AgentNotAdded}; !slices.Equal(res.Agents, want) {
		t.Errorf("Agents = %v, want %v", res.Agents, want)
	}
}

// An agent that cannot be focused is ended with its tab. The outcome says it
// was not added, so a caller that opens it again has one.
func TestANewAgentThatCannotBeFocusedIsEnded(t *testing.T) {
	c, rt, p, _ := openWorkspace(t)
	rt.FocusPanelErr = errRuntimeGone

	outcome, err := newAgent(t, c, p, "home", core.Resume{})
	if !errors.Is(err, errRuntimeGone) {
		t.Fatalf("err = %v, want the focus failure", err)
	}
	if outcome != core.AgentNotAdded || len(rt.Tabs) != 1 || len(rt.ClosedPanels) != 2 {
		t.Errorf("outcome = %v, tabs = %d, closed = %v; want the agent and its shell ended, and not added", outcome, len(rt.Tabs), rt.ClosedPanels)
	}
}

// unlistedAtFocus is a runtime that cannot list from the focus on.
type unlistedAtFocus struct{ *hosttest.FakeRuntime }

func (u unlistedAtFocus) FocusPanel(context.Context, revier.TargetRef, revier.PanelID) error {
	u.SetInstancesErr(errRuntimeGone)
	return errPaneGone
}

// Without a listing the panels beside the agent are unknown, and the agent is
// ended all the same.
func TestANewAgentThatCannotBeFocusedIsEndedWithoutAListing(t *testing.T) {
	c, rt, p, _ := openWorkspace(t)
	c.Runtime, c.View = unlistedAtFocus{rt}, unlistedAtFocus{rt}

	if _, err := newAgent(t, c, p, "home", core.Resume{}); !errors.Is(err, errPaneGone) || !errors.Is(err, errRuntimeGone) {
		t.Fatalf("err = %v, want the focus and the listing failure", err)
	}
	if len(rt.Tabs) != 1 || !slices.Equal(rt.ClosedPanels, []revier.PanelID{rt.Tabs[0].Panel}) {
		t.Errorf("closed %v of tabs %+v; want the agent's panel", rt.ClosedPanels, rt.Tabs)
	}
}

// The agent's command exited before the focus: no agent runs, so it was not
// added, and the focus failure stands.
func TestANewAgentWhoseCommandEndedBesideItsShellIsNotAdded(t *testing.T) {
	c, rt, p, _ := openWorkspace(t)
	c.Runtime = endingTab{rt}
	c.View = endingTab{rt}

	outcome, err := newAgent(t, c, p, "home", core.Resume{})
	if !errors.Is(err, errPaneGone) {
		t.Fatalf("err = %v, want the focus failure", err)
	}
	if outcome != core.AgentNotAdded {
		t.Errorf("outcome = %v, want the ended agent not added", outcome)
	}
}

// A shell tab is one panel: when its shell exits before the focus nothing
// runs, and the error says the shell exited.
func TestANewShellWhoseShellEndedBeforeItsFocusSaysItExited(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: endingTab{rt}, View: endingTab{rt}}
	rt.Add("notes:revier", "")
	w, err := c.AgentWorkspace(context.Background(), prepared(t, agentProject()), "notes")
	if err != nil {
		t.Fatalf("AgentWorkspace: %v", err)
	}

	err = c.NewShell(context.Background(), w, "")
	want := `rt: shell tab: the shell panel's shell exited as soon as it started`
	if err == nil || err.Error() != want {
		t.Fatalf("NewShell = %v, want %q", err, want)
	}
}

// errPaneGone is what a runtime says when asked to focus a panel that is not
// there.
var errPaneGone = errors.New("can't find pane")

// endingTab is a runtime whose tab commands exit as soon as they start, as
// `true` does: the tab's panel is gone when the core focuses it, and the
// focus fails.
type endingTab struct{ *hosttest.FakeRuntime }

func (e endingTab) FocusPanel(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	_ = e.ClosePanel(ctx, ref, panel)
	return errPaneGone
}

// FocusTab ends the panel as FocusPanel does: the tab's command ends at its
// focus however the tab is made current.
func (e endingTab) FocusTab(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	return e.FocusPanel(ctx, ref, panel)
}

// A tab whose command exited before its focus is reported as a command that
// exited, under the tab's opening: the focus failure names neither the panel
// nor its command.
func TestATabWhoseCommandEndedBeforeItsFocusSaysItExited(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	rt.Add("session:revier", "", revier.Panel{ID: "1", Kind: revier.PanelTool})
	c := &core.Core{Runtime: endingTab{rt}, View: endingTab{rt}}
	proj := tabProject()
	proj.Targets = append(proj.Targets, revier.Target{Name: "quick", Runtime: &revier.Realization{
		Inside: "home", Panels: []revier.PanelSpec{{Kind: revier.PanelTool, Command: []string{"true"}}}}})

	_, err := press(context.Background(), c, prepared(t, proj), "quick")
	want := `hc: open tab quick: the tool panel's command "true" exited as soon as it started`
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

// quickTab is a project with a tab of one tool panel inside home, and a
// runtime whose home already holds that tab, as panel "2".
func quickTab(t *testing.T) (*hosttest.FakeRuntime, core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("hc")
	rt.Add("session:revier", "",
		revier.Panel{ID: "1", Kind: revier.PanelTool, Tab: "t1"},
		revier.Panel{ID: "2", Kind: revier.PanelTool, Tab: "t2", Vars: map[string]string{core.PanelTargetVar: "quick"}})
	proj := tabProject()
	proj.Targets = append(proj.Targets, revier.Target{Name: "quick", Runtime: &revier.Realization{
		Inside: "home", Panels: []revier.PanelSpec{{Kind: revier.PanelTool, Command: []string{"true"}}}}})
	return rt, prepared(t, proj)
}

// endedOnce is a runtime whose panel "2" ends as the core focuses it, as a
// tab's command does that exits between the listing and the focus.
type endedOnce struct{ *hosttest.FakeRuntime }

func (e endedOnce) FocusPanel(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	if panel == "2" {
		_ = e.ClosePanel(ctx, ref, panel)
		return errPaneGone
	}
	return e.FakeRuntime.FocusPanel(ctx, ref, panel)
}

// FocusTab ends panel "2" as FocusPanel does, and makes any other panel
// current itself.
func (e endedOnce) FocusTab(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	return e.FocusPanel(ctx, ref, panel)
}

// A tab the listing holds and that ends before its focus is opened again by
// the same press: a press on a tab that is not there opens it.
func TestATabThatEndsBeforeItsFocusOpensAgain(t *testing.T) {
	rt, p := quickTab(t)
	c := &core.Core{Runtime: endedOnce{rt}, View: endedOnce{rt}}

	res, err := press(context.Background(), c, p, "quick")
	if err != nil {
		t.Fatalf("press: %v", err)
	}
	if !res.Launched || len(rt.Tabs) != 1 || rt.Tabs[0].Vars[core.PanelTargetVar] != "quick" {
		t.Errorf("launched %v, tabs %+v; want one new tab for quick", res.Launched, rt.Tabs)
	}
}

// When the tab that opens again ends at once too, the press names the
// command as exited, not the focus of the tab that was there.
func TestATabThatEndsBeforeItsFocusAndAgainSaysItExited(t *testing.T) {
	rt, p := quickTab(t)
	c := &core.Core{Runtime: endingTab{rt}, View: endingTab{rt}}

	_, err := press(context.Background(), c, p, "quick")
	want := `hc: open tab quick: the tool panel's command "true" exited as soon as it started`
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

// A tab whose focus fails while its panel is still listed keeps the focus
// error, and the press is not made again: it focuses once.
func TestATabThatStaysButCannotBeFocusedKeepsItsError(t *testing.T) {
	rt, p := quickTab(t)
	rt.FocusPanelErr = errPaneGone
	c := &core.Core{Runtime: rt, View: rt}

	_, err := press(context.Background(), c, p, "quick")
	if err == nil || !errors.Is(err, errPaneGone) || !strings.Contains(err.Error(), "focus tab quick") {
		t.Fatalf("err = %v, want the focus error of tab quick", err)
	}
	if len(rt.PanelFocuses) != 1 || len(rt.Tabs) != 0 {
		t.Errorf("focuses %v, tabs %+v; want one focus and no tab opened", rt.PanelFocuses, rt.Tabs)
	}
}

// A tab of two panels whose first ends as the press focuses it lands on the
// second. The first pass focused the instance, so the press made again would
// read as one made on the tab, which goes home: it does not.
func TestATabThatLosesItsFirstPanelAtItsFocusLandsOnTheRest(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	ref := rt.Add("session:revier", "",
		revier.Panel{ID: "1", Kind: revier.PanelTool, Tab: "t1"},
		revier.Panel{ID: "2", Kind: revier.PanelTool, Tab: "t2", Vars: map[string]string{core.PanelTargetVar: "quick"}},
		revier.Panel{ID: "3", Kind: revier.PanelShell, Tab: "t2", Vars: map[string]string{core.PanelTargetVar: "quick"}})
	if err := rt.FocusPanel(context.Background(), ref, "3"); err != nil {
		t.Fatal(err)
	}
	rt.PanelFocuses = nil
	proj := tabProject()
	proj.Targets = append(proj.Targets, revier.Target{Name: "quick", Runtime: &revier.Realization{
		Inside: "home", Panels: []revier.PanelSpec{
			{Kind: revier.PanelTool, Command: []string{"true"}},
			{Kind: revier.PanelShell}}}})
	c := &core.Core{Runtime: endedOnce{rt}, View: endedOnce{rt}}

	res, err := press(context.Background(), c, prepared(t, proj), "quick")
	if err != nil {
		t.Fatalf("press: %v", err)
	}
	// endedOnce answers the focus of "2" itself, so the fake records only "3".
	if res.Tab != "quick" || !slices.Equal(rt.PanelFocuses, []revier.PanelID{"3"}) {
		t.Errorf("tab %q, focuses %v; want tab quick, focused on 3", res.Tab, rt.PanelFocuses)
	}
}

// A terminal key's plain tab is one shell panel: when the runtime's shell
// exits before the focus, the error says the shell exited, not the focus.
func TestAPlainTabWhoseShellEndedBeforeItsFocusSaysItExited(t *testing.T) {
	rt := hosttest.NewRuntime("kitty")
	rt.Add("a kitty window of no project", "", revier.Panel{ID: "9"})
	c := &core.Core{Runtime: endingTab{rt}, View: endingTab{rt}}

	_, err := c.PlaceTab(context.Background(), nil, core.TabRequest{Kind: revier.PanelShell, Panel: "9", Outside: core.OutsideKey{Outside: core.OutsideTab}})
	want := `kitty: plain tab: the shell panel's shell exited as soon as it started`
	if err == nil || err.Error() != want {
		t.Fatalf("PlaceTab = %v, want %q", err, want)
	}
}

// A plain tab that cannot be focused is ended while its shell runs, so the key's
// fallback opens the one tab. The error is the focus failure, and the shell is
// not called exited.
func TestAPlainTabWhoseFocusFailsWhileItsShellRunsIsEnded(t *testing.T) {
	rt := hosttest.NewRuntime("kitty")
	rt.Add("a kitty window of no project", "", revier.Panel{ID: "9"})
	rt.FocusPanelErr = errRuntimeGone
	c := &core.Core{Runtime: rt, View: rt}

	_, err := c.PlaceTab(context.Background(), nil, core.TabRequest{Kind: revier.PanelShell, Panel: "9", Outside: core.OutsideKey{Outside: core.OutsideTab}})
	if !errors.Is(err, errRuntimeGone) || !strings.Contains(err.Error(), "focus the plain tab") {
		t.Fatalf("PlaceTab = %v, want the focus failure of the plain tab", err)
	}
	if len(rt.Tabs) != 1 || !slices.Equal(rt.ClosedPanels, []revier.PanelID{rt.Tabs[0].Panel}) {
		t.Errorf("tabs %+v, closed %v; want the tab ended", rt.Tabs, rt.ClosedPanels)
	}
}

// A tab of two panels whose first command exited still holds the second, so
// it opened: the focus failure stands, and the tab is not called gone.
func TestATabWhoseFirstCommandEndedBesideAnotherReportsTheFocus(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	rt.Add("session:revier", "", revier.Panel{ID: "1", Kind: revier.PanelTool})
	c := &core.Core{Runtime: endingTab{rt}, View: endingTab{rt}}
	proj := tabProject()
	proj.Targets = append(proj.Targets, revier.Target{Name: "quick", Runtime: &revier.Realization{
		Inside: "home", Panels: []revier.PanelSpec{
			{Kind: revier.PanelTool, Command: []string{"true"}}, {Kind: revier.PanelShell}}}})

	_, err := press(context.Background(), c, prepared(t, proj), "quick")
	if !errors.Is(err, errPaneGone) || !strings.Contains(err.Error(), "focus tab quick") {
		t.Fatalf("err = %v, want the focus failure of tab quick", err)
	}
}

// An agent whose tab cannot be made current is not raised: the OS window would
// come up showing another tab.
func TestAnAgentWhoseTabCannotBeFocusedIsNotRaised(t *testing.T) {
	rt := hosttest.NewRuntime("kitty")
	rt.SetCapabilities(revier.Capabilities{OSWindows: true})
	workspace := rt.Add("session:revier", "kitty", shellPanel("1"), agentPanel("2", "idle"))
	wm := hosttest.New("wm")
	wm.AddInstance(revier.Instance{Title: "session:revier", Class: "kitty", PID: 1001})
	c := &core.Core{Runtime: rt, View: rt, Window: wm}
	rt.FocusPanelErr = errRuntimeGone

	err := c.FocusAgent(context.Background(), "revier", revier.AgentView{Ref: workspace, Panel: "2"})
	if !errors.Is(err, errRuntimeGone) {
		t.Fatalf("err = %v, want the focus failure", err)
	}
	if len(wm.Focuses) != 0 {
		t.Errorf("window focuses = %v, want none", wm.Focuses)
	}
}

// The surface's press of an agent: its tab is made current, the press is one
// agent event, and the ledger gets no launch and no landing, only the
// agent's project as the current one.
func TestActivateAgentWaitingFocusesTheAgentAndWritesOnlyTheCurrentProject(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	ref := rt.Add("diff:revier", "kitty", shellPanel("1"), agentPanel("2", "idle"))
	c := &core.Core{Runtime: rt, View: rt}
	a := revier.AgentView{Panel: "2", Ref: ref, State: revier.AgentState{Harness: "agent", Session: "abc"}}
	l := pendingLaunch("revier", "home")

	// A pending launch of a project on this machine does not hold its agent:
	// home is not up, and the agent is in the diff window, which is.
	c.Ledger = l
	res, err := c.ActivateAgentWaiting(context.Background(), prepared(t, project()), a)
	if err != nil || res.ComingUp {
		t.Fatalf("ActivateAgentWaiting = %+v, %v; want the agent reached", res, err)
	}
	if !slices.Equal(rt.PanelFocuses, []revier.PanelID{"2"}) {
		t.Errorf("panel focuses = %v, want panel 2", rt.PanelFocuses)
	}
	if len(l.Writes) != 0 {
		t.Errorf("ledger writes = %v, want none", l.Writes)
	}
	if l.Stored.Current != "revier" {
		t.Errorf("current project = %q, want revier, the agent's", l.Stored.Current)
	}
	want := []revier.Event{{Kind: revier.EventGoAgent, Project: "revier", Agent: "agent", Session: "abc"}}
	if got := l.Recorded(); !slices.Equal(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
}

// A link's agent is shown by a panel of the link's workspace. While that
// workspace is still coming up from an earlier press, the press of the agent
// waits with it: nothing is focused and no event is recorded.
func TestActivateAgentWaitingLeavesALinkThatIsComingUp(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Machine: "box"}
	a := revier.AgentView{Panel: "9", Ref: revier.TargetRef{Host: "rt", ID: "1"}, State: revier.AgentState{Harness: "claude"}}

	l := pendingLaunch("far", "home")
	c.Ledger = l
	res, err := c.ActivateAgentWaiting(context.Background(), linkProject(t), a)
	if err != nil || !res.ComingUp || res.Target != "home" {
		t.Fatalf("ActivateAgentWaiting = %+v, %v; want home coming up", res, err)
	}
	if len(rt.PanelFocuses) != 0 || len(rt.Focuses) != 0 || len(rt.Opened) != 0 {
		t.Errorf("panel focuses = %v, focuses = %v, opened = %v; want nothing done", rt.PanelFocuses, rt.Focuses, rt.Opened)
	}
	if got := l.Recorded(); len(got) != 0 {
		t.Errorf("events = %+v, want none", got)
	}
}

// A link's workspace that landed is up by its binding, whatever its title
// says now. The press reads the binding from the ledger, so a launch of home
// still on record does not hold the agent.
func TestActivateAgentWaitingFindsALinksWorkspaceByItsBinding(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	ref := rt.Add("renamed", "kitty", agentPanel("9", "idle"))
	c := &core.Core{Runtime: rt, View: rt, Machine: "box"}
	a := revier.AgentView{Panel: "9", Ref: ref, State: revier.AgentState{Harness: "claude"}}
	l := bindings("far", core.Bindings{"home": ref})
	l.Stored.Launch = &state.Launch{Project: "far", Target: "home", At: time.Now()}

	c.Ledger = l
	res, err := c.ActivateAgentWaiting(context.Background(), linkProject(t), a)
	if err != nil || res.ComingUp {
		t.Fatalf("ActivateAgentWaiting = %+v, %v; want the agent reached", res, err)
	}
	if !slices.Equal(rt.PanelFocuses, []revier.PanelID{"9"}) {
		t.Errorf("panel focuses = %v, want panel 9", rt.PanelFocuses)
	}
}

// An agent that could not be reached was not used: no event.
func TestActivateAgentWaitingRecordsNoEventForAFailure(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	ref := rt.Add("session:revier", "kitty", agentPanel("1", "idle"))
	rt.FocusPanelErr = errRuntimeGone
	c := &core.Core{Runtime: rt, View: rt}
	a := revier.AgentView{Panel: "1", Ref: ref, State: revier.AgentState{Harness: "agent"}}

	l := &hosttest.FakeLedger{}
	c.Ledger = l
	if _, err := c.ActivateAgentWaiting(context.Background(), prepared(t, project()), a); !errors.Is(err, errRuntimeGone) {
		t.Fatalf("err = %v, want the focus failure", err)
	}
	if got := l.Recorded(); len(got) != 0 {
		t.Errorf("events = %+v, want none", got)
	}
}
