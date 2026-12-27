// Layer L2: what a shutdown closes, and in what order, is decided from what a
// host reports, so the fake host reports it.
package core_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// withOther is projects with a second project "other" added, its own
// workspace open on rt.
func withOther(t *testing.T, rt *hosttest.FakeRuntime, projects []core.Project) []core.Project {
	t.Helper()
	other := agentProject()
	other.Name = "other"
	other.Targets[0].Runtime.Name = "session:other"
	other.Targets[0].Runtime.Match = revier.Match{Title: "^session:other$"}
	other.Targets = other.Targets[:1]
	rt.Add("session:other", "kitty")
	return append(projects, prepared(t, other))
}

func stepNames(plan []core.CloseStep) []string {
	var out []string
	for _, s := range plan {
		name := string(s.Target)
		if s.Panel != "" {
			name += "#" + string(s.Panel)
		}
		out = append(out, name)
	}
	return out
}

// runtimeEditor is openDesktop with the editor a terminal of the runtime, so
// a test of the close itself has a third step: a window is no step
// (decisions/0214). It returns the editor's ref.
func runtimeEditor(t *testing.T, status revier.Status) (*core.Core, *hosttest.FakeRuntime, revier.TargetRef, []core.Project) {
	t.Helper()
	c, rt, _, _ := openDesktop(t, status)
	p := agentProject()
	p.Targets[2] = revier.Target{Name: "editor", Runtime: &revier.Realization{
		Name: "editor:revier", Launch: []string{"vim"}, Match: revier.Match{Title: "^editor:revier$"},
	}}
	editor := rt.Add("editor:revier", "kitty", revier.Panel{ID: "4", Kind: revier.PanelTool, Title: "vim"})
	return c, rt, editor, []core.Project{prepared(t, p)}
}

// failingClose is a runtime whose close fails with err for the instance ids
// in fail, and closes the rest.
type failingClose struct {
	*hosttest.FakeRuntime
	fail map[string]bool
	err  error
}

func (f failingClose) Close(ctx context.Context, ref revier.TargetRef) error {
	if f.fail[ref.ID] {
		return f.err
	}
	return f.FakeRuntime.Close(ctx, ref)
}

// A full shutdown closes every open target of the runtime, and the agent in
// the workspace ends with the workspace. The editor's window is its
// application's, and stays open (decisions/0214).
func TestShutdownAllClosesEveryOpenRuntimeTarget(t *testing.T) {
	c, rt, wm, projects := openDesktop(t, revier.StatusIdle)
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)

	if got, want := stepNames(plan), []string{"home", "notes"}; !slices.Equal(got, want) {
		t.Fatalf("plan = %v, want %v", got, want)
	}
	if len(plan[0].Agents) != 1 || plan[0].Busy() {
		t.Errorf("home step = %+v, want its one idle agent", plan[0])
	}

	out, _ := c.Shutdown(t.Context(), plan, 0, reading(projects))
	if closed, open, failed := out.Counts(); closed != 2 || open != 0 || failed != 0 {
		t.Errorf("counts = %d closed, %d open, %d failed; want 2 closed", closed, open, failed)
	}
	if len(rt.Closed) != 2 || len(wm.Closed) != 0 {
		t.Errorf("runtime closed %v, window host closed %v; want two and none", rt.Closed, wm.Closed)
	}
	if left := survey(t, c, projects).Instances; len(left) != 1 || left[0].Ref.Host != "wm" {
		t.Errorf("instances after = %+v, want the editor's window alone", left)
	}
}

// Only the agents: each agent panel closes, and the workspace that held it
// stays with its shell.
func TestShutdownAgentsClosesOnlyTheAgentPanels(t *testing.T) {
	c, rt, wm, projects := openDesktop(t, revier.StatusIdle)
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAgents)

	if got := stepNames(plan); !slices.Equal(got, []string{"#2"}) || plan[0].Action != core.ClosePanel {
		t.Fatalf("plan = %+v, want the agent panel alone", plan)
	}
	_, _ = c.Shutdown(context.Background(), plan, 0, reading(projects))
	if len(rt.Closed) != 0 || len(wm.Closed) != 0 || !slices.Equal(rt.ClosedPanels, []revier.PanelID{"2"}) {
		t.Errorf("closed %v and %v, panels %v; want panel 2 only", rt.Closed, wm.Closed, rt.ClosedPanels)
	}
}

// Only the targets: whatever holds no agent closes, and the workspace with
// the agent stays, so no conversation ends.
func TestShutdownTargetsLeavesWhatHoldsAnAgent(t *testing.T) {
	c, _, _, projects := openDesktop(t, revier.StatusIdle)
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownTargets)

	if got, want := stepNames(plan), []string{"notes"}; !slices.Equal(got, want) {
		t.Errorf("plan = %v, want %v", got, want)
	}
}

// An agent that works or waits for an answer makes its step busy: the caller
// refuses on it unless forced.
func TestShutdownPlanMarksABusyAgent(t *testing.T) {
	for _, status := range []revier.Status{revier.StatusWorking, revier.StatusBlocked} {
		c, _, _, projects := openDesktop(t, status)
		plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
		if busy := core.Busy(plan); len(busy) != 1 || busy[0].Target != "home" {
			t.Errorf("status %v: busy = %v, want home", status, stepNames(busy))
		}
	}
}

// A project shutdown closes that project's targets and nothing of another's.
func TestShutdownOfOneProjectLeavesTheOthers(t *testing.T) {
	c, rt, _, projects := openDesktop(t, revier.StatusIdle)
	projects = withOther(t, rt, projects)

	plan := c.ShutdownPlan(survey(t, c, projects), "other", core.ShutdownAll)
	if len(plan) != 1 || plan[0].Project != "other" {
		t.Errorf("plan = %+v, want other's home alone", plan)
	}
}

// An instance two projects hold stays open when one of them shuts down: the
// other still uses it. A full shutdown closes it once.
func TestShutdownOfOneProjectKeepsWhatAnotherHolds(t *testing.T) {
	c, _, _, projects := openDesktop(t, revier.StatusIdle)
	other := agentProject()
	other.Name = "other"
	other.Targets = other.Targets[:1]
	projects = append(projects, prepared(t, other))
	report := survey(t, c, projects)

	if got, want := stepNames(c.ShutdownPlan(report, "revier", core.ShutdownAll)), []string{"notes"}; !slices.Equal(got, want) {
		t.Errorf("revier alone = %v, want %v, the shared workspace kept", got, want)
	}
	if got := c.ShutdownPlan(report, "revier", core.ShutdownAgents); len(got) != 0 {
		t.Errorf("revier's agents = %v, want the shared workspace's agent kept", stepNames(got))
	}
	if got, want := stepNames(c.ShutdownPlan(report, "", core.ShutdownAll)), []string{"home", "notes"}; !slices.Equal(got, want) {
		t.Errorf("everything = %v, want %v", got, want)
	}
	if got := c.SharedWith(report, "revier"); !slices.Equal(got, []revier.ProjectName{"other"}) {
		t.Errorf("SharedWith(revier) = %v, want other, which holds the workspace", got)
	}
	if got := c.SharedWith(report, ""); len(got) != 0 {
		t.Errorf("SharedWith of everything = %v, want nothing", got)
	}

	third := agentProject()
	third.Name = "third"
	third.Targets = third.Targets[:1]
	report = survey(t, c, append(projects, prepared(t, third)))
	if got := c.SharedWith(report, "revier"); !slices.Equal(got, []revier.ProjectName{"other", "third"}) {
		t.Errorf("SharedWith(revier) = %v, want other and third, which both hold the workspace", got)
	}
}

// A window two projects match is no project's to keep open for the other: a
// project's close leaves every window (decisions/0214), so it names no
// holder and counts the window as left.
func TestAProjectsCloseNamesNoHolderOfASharedWindow(t *testing.T) {
	c, _, _, projects := openDesktop(t, revier.StatusIdle)
	other := agentProject()
	other.Name = "other"
	other.Targets = other.Targets[2:3]
	report := survey(t, c, append(projects, prepared(t, other)))

	if got := c.SharedWith(report, "revier"); len(got) != 0 {
		t.Errorf("SharedWith(revier) = %v, want nothing: the editor both match is a window", got)
	}
	if got := c.WindowsLeft(report, "revier"); got != 1 {
		t.Errorf("WindowsLeft(revier) = %d, want 1, the shared editor", got)
	}
}

// A program may keep its terminal open. The shutdown waits for it, and then
// names it as still open.
func TestShutdownNamesAnInstanceThatStayed(t *testing.T) {
	c, rt, _, projects := openDesktop(t, revier.StatusIdle)
	report := survey(t, c, projects)
	rt.Refuses = map[string]bool{report.Views[0].Targets[1].Ref.ID: true}

	out, _ := c.Shutdown(t.Context(), c.ShutdownPlan(report, "", core.ShutdownAll), 2*core.ClosePoll, reading(projects))
	if closed, open, _ := out.Counts(); closed != 1 || open != 1 || out[1].Note() != "still open" {
		t.Errorf("counts = %d closed, %d open; want the notes still open", closed, open)
	}
}

// An instance can go some time after its close was asked for. The shutdown
// keeps listing until the instance goes or the wait ends, so one that goes
// within it is closed.
func TestShutdownCountsAnInstanceThatGoesDuringTheWaitAsClosed(t *testing.T) {
	c, rt, editor, projects := runtimeEditor(t, revier.StatusIdle)
	report := survey(t, c, projects)
	rt.Refuses = map[string]bool{editor.ID: true}
	rt.OnClose = func(ref revier.TargetRef) {
		time.AfterFunc(3*core.ClosePoll, func() { rt.Remove(ref) })
	}

	out, err := c.Shutdown(t.Context(), c.ShutdownPlan(report, "", core.ShutdownAll), 30*core.ClosePoll, reading(projects))
	if err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if closed, open, _ := out.Counts(); closed != 3 || open != 0 {
		t.Errorf("counts = %d closed, %d open; want the editor closed", closed, open)
	}
}

// An instance its program keeps open costs the wait a listing of every host
// each time it asks. The gap between two listings doubles, so a wait of two
// seconds lists a handful of times, not once each ClosePoll.
func TestTheWaitListsLessOftenAsItGoesOn(t *testing.T) {
	c, rt, editor, projects := runtimeEditor(t, revier.StatusIdle)
	report := survey(t, c, projects)
	rt.Refuses = map[string]bool{editor.ID: true}
	var before int
	rt.OnClose = func(ref revier.TargetRef) {
		if ref.ID == editor.ID {
			before = rt.InstancesCalls
		}
	}

	out, err := c.Shutdown(context.Background(), c.ShutdownPlan(report, "", core.ShutdownAll), 20*core.ClosePoll, reading(projects))
	if err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if _, open, _ := out.Counts(); open != 1 {
		t.Fatalf("%d still open, want the editor", open)
	}
	if n := rt.InstancesCalls - before; n > 8 {
		t.Errorf("the wait listed %d times in %v, want the gap to grow", n, 20*core.ClosePoll)
	}
}

// A cancel during the wait ends it at once, a listing that hangs included: a
// host that does not answer does not hold the shutdown for the whole wait,
// and each instance no listing showed gone is reported still open.
func TestShutdownEndsTheWaitWhenTheCallerCancels(t *testing.T) {
	c, rt, editor, projects := runtimeEditor(t, revier.StatusIdle)
	report := survey(t, c, projects)
	hang := &atomic.Bool{}
	c.Runtime = hangingRuntime{FakeRuntime: rt, hang: hang}
	c.View = hangingRuntime{FakeRuntime: rt, hang: hang}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var cancelledAt atomic.Int64
	rt.OnClose = func(ref revier.TargetRef) {
		if ref.ID != editor.ID {
			return
		}
		hang.Store(true)
		time.AfterFunc(2*core.ClosePoll, func() {
			cancelledAt.Store(time.Now().UnixNano())
			cancel()
		})
	}

	out, err := c.Shutdown(ctx, c.ShutdownPlan(report, "", core.ShutdownAll), time.Minute, reading(projects))
	if err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if lag := time.Since(time.Unix(0, cancelledAt.Load())); lag > core.CloseListBudget/2 {
		t.Errorf("shutdown returned %v after the cancel; want it at once", lag)
	}
	if closed, open, _ := out.Counts(); closed != 0 || open != 3 {
		t.Errorf("counts = %d closed, %d open; want every step still open", closed, open)
	}
}

// hangingRuntime is a runtime whose listing, once hang is set, answers only
// when its context ends.
type hangingRuntime struct {
	*hosttest.FakeRuntime
	hang *atomic.Bool
}

func (h hangingRuntime) Instances(ctx context.Context) ([]revier.Instance, error) {
	if h.hang.Load() {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return h.FakeRuntime.Instances(ctx)
}

// A listing the wait's budget cuts short says nothing about what went: each
// instance it was asked about is still open, not taken as gone, so the
// shutdown never says it is safe to leave on a listing that did not answer.
func TestAListingTheWaitCutsShortLeavesTheStepOpen(t *testing.T) {
	was := core.CloseListBudget
	t.Cleanup(func() { core.CloseListBudget = was })
	core.CloseListBudget = 2 * core.ClosePoll
	c, rt, editor, projects := runtimeEditor(t, revier.StatusIdle)
	report := survey(t, c, projects)
	hang := &atomic.Bool{}
	c.Runtime = hangingRuntime{FakeRuntime: rt, hang: hang}
	c.View = hangingRuntime{FakeRuntime: rt, hang: hang}
	rt.OnClose = func(ref revier.TargetRef) {
		if ref.ID == editor.ID {
			hang.Store(true)
		}
	}

	out, err := c.Shutdown(context.Background(), c.ShutdownPlan(report, "", core.ShutdownAll), 0, reading(projects))
	if err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if closed, open, _ := out.Counts(); closed != 0 || open != 3 {
		t.Errorf("counts = %d closed, %d open; want every step still open", closed, open)
	}
}

// A close that fails is that step's failure, and the rest still close.
func TestShutdownGoesOnPastAFailedClose(t *testing.T) {
	c, rt, _, projects := runtimeEditor(t, revier.StatusIdle)
	c.Runtime = failingClose{rt, map[string]bool{"1": true, "2": true}, errors.New("socket gone")}
	out, _ := c.Shutdown(context.Background(), c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll), 0, reading(projects))
	if closed, _, failed := out.Counts(); failed != 2 || closed != 1 {
		t.Errorf("counts = %d closed, %d failed; want the editor closed past two failures", closed, failed)
	}
}

// The state record has each close, failed or not, then the shutdown with
// what it came to; a refused shutdown has its refusal alone.
func TestAShutdownRecordsEachClose(t *testing.T) {
	c, rt, _, projects := runtimeEditor(t, revier.StatusIdle)
	l := &hosttest.FakeLedger{}
	c.Ledger = l
	c.Runtime = failingClose{rt, map[string]bool{"1": true, "2": true}, errors.New("socket gone")}
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	if _, err := c.Shutdown(context.Background(), plan, 0, reading(projects)); err != nil {
		t.Fatal(err)
	}
	closes := l.Noted(record.KindClose)
	failed := slices.DeleteFunc(slices.Clone(closes), func(n record.Line) bool { return !strings.Contains(n.Err, "socket gone") })
	if len(closes) != len(plan) || len(failed) != 2 {
		t.Errorf("close lines = %+v, want one per step of %d, the two workspaces with the error", closes, len(plan))
	}
	ended := l.Noted(record.KindShutdown)
	if len(ended) != 1 || ended[0].Counts["closed"] != 1 || ended[0].Counts["failed"] != 2 {
		t.Errorf("shutdown lines = %+v, want one: 1 closed, 2 failed", ended)
	}

	busy, _, _, projects := openDesktop(t, revier.StatusWorking)
	refused := &hosttest.FakeLedger{}
	busy.Ledger = refused
	plan = busy.ShutdownPlan(survey(t, busy, projects), "", core.ShutdownAll)
	if _, err := busy.Shutdown(context.Background(), plan, 0, reading(projects)); err == nil {
		t.Fatal("a shutdown over a busy agent went ahead")
	}
	if got := refused.Noted(); len(got) != 1 || got[0].Kind != record.KindShutdownRefused || got[0].Counts["busy"] != 1 {
		t.Errorf("lines = %+v, want the refusal alone, with one busy", got)
	}
}

// A close that fails on something already gone is closed: the listing, not
// Close, says whether it went.
func TestShutdownCountsAFailedCloseOfWhatIsGoneAsClosed(t *testing.T) {
	c, rt, _, projects := runtimeEditor(t, revier.StatusIdle)
	report := survey(t, c, projects)
	plan := c.ShutdownPlan(report, "", core.ShutdownAll)
	rt.Remove(plan[1].Ref)
	c.Runtime = failingClose{rt, map[string]bool{plan[0].Ref.ID: true, plan[1].Ref.ID: true}, errors.New("no such window")}

	logged := testenv.CaptureLog(t)
	out, _ := c.Shutdown(context.Background(), plan, 0, reading(projects))
	if closed, _, failed := out.Counts(); closed != 2 || failed != 1 || out[0].Err == nil {
		t.Errorf("counts = %d closed, %d failed, home err %v; want home failed, notes and editor closed", closed, failed, out[0].Err)
	}
	var warned []string
	for line := range strings.Lines(logged.String()) {
		if strings.Contains(line, `"level":"WARN"`) {
			warned = append(warned, line)
		}
	}
	if len(warned) != 1 || !strings.Contains(warned[0], "no such window") || !strings.Contains(warned[0], `"target":"home"`) {
		t.Errorf("warnings = %q, want one, of home", warned)
	}
}

// A tab lives in its workspace. A full shutdown closes the workspace once;
// closing only the targets closes the tab alone when the workspace holds an
// agent.
func TestShutdownClosesATabWithItsWorkspaceOrAlone(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	rt.Add("session:revier", "kitty",
		agent("1", "", ""),
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "taskmgr-ui", Vars: map[string]string{core.PanelTargetVar: "tickets"}},
	)
	probe := &hosttest.FakeProbe{Harness: "claude", Marker: "claude"}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}
	projects := []core.Project{prepared(t, tabProject())}
	report := survey(t, c, projects)

	if got := stepNames(c.ShutdownPlan(report, "", core.ShutdownAll)); !slices.Equal(got, []string{"home"}) {
		t.Errorf("all = %v, want the workspace once", got)
	}
	if got := stepNames(c.ShutdownPlan(report, "", core.ShutdownTargets)); !slices.Equal(got, []string{"tickets#2"}) {
		t.Errorf("targets = %v, want the tab alone", got)
	}
}

// del on a target closes that target alone, with the agent it holds.
func TestClosePlanClosesOneTarget(t *testing.T) {
	c, rt, wm, projects := openDesktop(t, revier.StatusIdle)
	report := survey(t, c, projects)

	plan := c.ClosePlan(report, "revier", core.CloseRow{Target: "home"})
	if got := stepNames(plan); !slices.Equal(got, []string{"home"}) || len(plan[0].Agents) != 1 {
		t.Fatalf("plan = %+v, want home with its agent", plan)
	}
	_, _ = c.Shutdown(context.Background(), plan, 0, reading(projects))
	if len(rt.Closed) != 1 || len(wm.Closed) != 0 {
		t.Errorf("runtime closed %v, window host closed %v; want the workspace alone", rt.Closed, wm.Closed)
	}
}

// A tab target closes its tab and leaves the workspace it lives in.
func TestClosePlanClosesATabAlone(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	rt.Add("session:revier", "kitty",
		agent("1", "", ""),
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "taskmgr-ui", Vars: map[string]string{core.PanelTargetVar: "tickets"}},
	)
	c := &core.Core{Runtime: rt, View: rt}
	projects := []core.Project{prepared(t, tabProject())}

	plan := c.ClosePlan(survey(t, c, projects), "revier", core.CloseRow{Target: "tickets"})
	if got := stepNames(plan); !slices.Equal(got, []string{"tickets#2"}) || plan[0].Action != core.ClosePanel {
		t.Errorf("plan = %+v, want the tab's panel", plan)
	}
}

// groupTab is a workspace whose tickets tab holds a panel group: the panel
// the target is found by, and an agent beside it in the same tab.
func groupTab(t *testing.T, status revier.Status) (*core.Core, *hosttest.FakeRuntime, []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("hc")
	home := agent("1", "", "")
	home.Tab = "t1"
	marked := revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "taskmgr-ui", Tab: "t2", Vars: map[string]string{core.PanelTargetVar: "tickets"}}
	sibling := agent("3", "", "")
	sibling.Tab, sibling.Vars[core.PanelTargetVar] = "t2", "tickets"
	rt.Add("session:revier", "kitty", home, marked, sibling)
	probe := &hosttest.FakeProbe{Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: status}}
	return &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}, rt, []core.Project{prepared(t, tabProject())}
}

// A tab target covers every panel of its tab: its step holds the agent in
// the panel the target is not found by, so a busy one refuses the step and a
// shutdown of the targets alone leaves the tab.
func TestATabStepHoldsTheAgentsOfEveryPanelInTheTab(t *testing.T) {
	c, _, projects := groupTab(t, revier.StatusWorking)
	report := survey(t, c, projects)

	plan := c.ClosePlan(report, "revier", core.CloseRow{Target: "tickets"})
	if len(plan) != 1 || plan[0].Action != core.ClosePanel || len(plan[0].Agents) != 1 || plan[0].Agents[0].Panel != "3" || !plan[0].Busy() {
		t.Fatalf("del plan = %+v, want one busy tab step holding the agent in panel 3", plan)
	}
	if !slices.Equal(plan[0].Panels, []revier.PanelID{"2", "3"}) {
		t.Errorf("panels = %v, want both panels of the tab", plan[0].Panels)
	}
	if got := stepNames(c.ShutdownPlan(report, "", core.ShutdownTargets)); len(got) != 0 {
		t.Errorf("targets = %v, want the tab left: it holds an agent", got)
	}
}

// A tab closes whole: every panel of it goes through the panel closer, the
// workspace's own panel stays, and the step is closed.
func TestShutdownClosesTheWholeTab(t *testing.T) {
	c, rt, projects := groupTab(t, revier.StatusIdle)
	plan := c.ClosePlan(survey(t, c, projects), "revier", core.CloseRow{Target: "tickets"})

	out, _ := c.Shutdown(context.Background(), plan, 0, reading(projects))
	if closed, open, failed := out.Counts(); closed != 1 || open != 0 || failed != 0 {
		t.Errorf("counts = %d closed, %d open, %d failed; want the tab closed", closed, open, failed)
	}
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"2", "3"}) {
		t.Errorf("panels closed = %v, want both panels of the tab", rt.ClosedPanels)
	}
	left := survey(t, c, projects).Instances
	if len(left) != 1 || len(left[0].Panels) != 1 || left[0].Panels[0].ID != "1" {
		t.Errorf("instances after = %+v, want the workspace with its own panel", left)
	}
}

// keepsPanel is a runtime that drops one panel of the tab and leaves the
// other listed, as a runtime that closed the panel without ending it would.
type keepsPanel struct {
	*hosttest.FakeRuntime
	keep revier.PanelID
}

func (k keepsPanel) ClosePanel(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	if panel == k.keep {
		return nil
	}
	return k.FakeRuntime.ClosePanel(ctx, ref, panel)
}

// A tab is closed only once no panel of it is listed: one panel left behind
// keeps the whole step open.
func TestATabIsClosedOnlyWhenNoPanelOfItIsListed(t *testing.T) {
	c, rt, projects := groupTab(t, revier.StatusIdle)
	c.Runtime = keepsPanel{rt, "3"}
	c.View = keepsPanel{rt, "3"}
	plan := c.ClosePlan(survey(t, c, projects), "revier", core.CloseRow{Target: "tickets"})

	out, _ := c.Shutdown(context.Background(), plan, 0, reading(projects))
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"2"}) {
		t.Errorf("panels closed = %v, want panel 2: panel 3 was left listed", rt.ClosedPanels)
	}
	if closed, open, _ := out.Counts(); closed != 0 || open != 1 || out[0].Note() != "still open" {
		t.Errorf("counts = %d closed, %d open, note %q; want still open: panel 3 is listed", closed, open, out[0].Note())
	}
}

// del on an agent `revier agent new` opened closes the tab it opened, so the
// shell beside it goes too: that tab carries no target mark of its own to be
// closed by.
func TestClosePlanClosesAnAddedAgentWithItsTab(t *testing.T) {
	c, rt, projects := addedTab(t)
	report := survey(t, c, projects)
	a := agentOn(t, report, "3")

	plan := c.ClosePlan(report, "revier", core.CloseRow{Agent: a.Ref, Panel: a.Panel})
	if len(plan) != 1 || plan[0].Action != core.ClosePanel || !slices.Equal(plan[0].Panels, []revier.PanelID{"3", "4"}) {
		t.Fatalf("plan = %+v, want the agent tab whole", plan)
	}
	_, _ = c.Shutdown(context.Background(), plan, 0, reading(projects))
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"3", "4"}) {
		t.Errorf("panels closed = %v, want the agent and the shell beside it", rt.ClosedPanels)
	}
	left := survey(t, c, projects).Instances
	if len(left) != 1 || len(left[0].Panels) != 2 {
		t.Errorf("instances after = %+v, want the workspace tab with its shell and agent", left)
	}
}

// A shutdown of the agents alone closes an added agent's tab whole and the
// declared agent as its panel alone: the workspace keeps the shell it
// declares beside it.
func TestShutdownAgentsClosesAnAddedTabAndKeepsTheDeclaredShell(t *testing.T) {
	c, rt, projects := addedTab(t)
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAgents)

	if got := stepNames(plan); !slices.Equal(got, []string{"#2", "#3"}) {
		t.Fatalf("plan = %v, want a step for each agent", got)
	}
	if !slices.Equal(plan[0].Panels, []revier.PanelID{"2"}) || !slices.Equal(plan[1].Panels, []revier.PanelID{"3", "4"}) {
		t.Fatalf("panels = %v and %v, want the declared agent alone and the added tab whole", plan[0].Panels, plan[1].Panels)
	}
	_, _ = c.Shutdown(context.Background(), plan, 0, reading(projects))
	left := survey(t, c, projects).Instances
	if len(left) != 1 || len(left[0].Panels) != 1 || left[0].Panels[0].ID != "1" {
		t.Errorf("instances after = %+v, want the workspace shell alone", left)
	}
	if len(rt.ClosedPanels) != 3 {
		t.Errorf("panels closed = %v, want three", rt.ClosedPanels)
	}
}

// An agent closes its panel; the workspace and its shell stay.
func TestClosePlanClosesOneAgent(t *testing.T) {
	c, _, _, projects := openDesktop(t, revier.StatusWorking)
	report := survey(t, c, projects)
	a := report.Views[0].Agents[0]

	plan := c.ClosePlan(report, "revier", core.CloseRow{Agent: a.Ref, Panel: a.Panel})
	if got := stepNames(plan); !slices.Equal(got, []string{"#2"}) || plan[0].Action != core.ClosePanel || !plan[0].Busy() {
		t.Errorf("plan = %+v, want the busy agent's panel alone", plan)
	}
}

// del on a window target's row closes its window: the row names it
// (decisions/0214). A shutdown of the project leaves it, and WindowsLeft
// counts it.
func TestTheRowOfAWindowTargetClosesItAndTheProjectsCloseLeavesIt(t *testing.T) {
	c, _, wm, projects := openDesktop(t, revier.StatusIdle)
	report := survey(t, c, projects)
	editor := report.Windows[0].Ref

	plan := c.ClosePlan(report, "revier", core.CloseRow{Target: "editor"})
	if len(plan) != 1 || plan[0].Ref != editor || plan[0].Action != core.CloseInstance {
		t.Errorf("editor plan = %+v, want its window", plan)
	}
	if slices.ContainsFunc(c.ShutdownPlan(report, "revier", core.ShutdownAll), func(s core.CloseStep) bool { return s.Ref == editor }) {
		t.Error("the project's shutdown plan holds the editor, want it left")
	}
	if n := c.WindowsLeft(report, "revier"); n != 1 {
		t.Errorf("windows left = %d, want the editor", n)
	}
	if _, err := c.Shutdown(t.Context(), plan, 0, reading(projects)); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if !slices.Equal(wm.Closed, []revier.TargetRef{editor}) {
		t.Errorf("window host closed %v, want the editor", wm.Closed)
	}
}

// A row with nothing open closes nothing.
func TestClosePlanOfWhatIsNotOpenIsEmpty(t *testing.T) {
	c, _, _, _ := openDesktop(t, revier.StatusIdle)
	projects := []core.Project{prepared(t, agentProject())}
	empty := hosttest.NewRuntime("rt")
	c.Runtime, c.View = empty, empty
	report := survey(t, c, projects)

	for _, row := range []core.CloseRow{{Target: "home"}, {Target: "nothing"}, {Agent: revier.TargetRef{Host: "rt", ID: "1"}, Panel: "2"}} {
		if plan := c.ClosePlan(report, "revier", row); len(plan) != 0 {
			t.Errorf("row %+v: plan = %+v, want none", row, plan)
		}
	}
}

// The terminal a shutdown runs in closes last, so the process lives until
// everything else is closed.
func TestCloseLastPutsTheCallersOwnTerminalAtTheEnd(t *testing.T) {
	c, _, _, projects := runtimeEditor(t, revier.StatusIdle)
	report := survey(t, c, projects)
	plan := c.ShutdownPlan(report, "", core.ShutdownAll)

	self := func(p revier.Panel) bool { return p.ID == "1" }
	if got, want := stepNames(core.CloseLast(plan, report.Instances, self)), []string{"notes", "editor", "home"}; !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

// A tab that holds the caller's own panel closes that panel last: its close
// ends the process, and a panel after it would stay open.
func TestShutdownClosesTheCallersOwnPanelOfATabLast(t *testing.T) {
	c, rt, projects := groupTab(t, revier.StatusIdle)
	c.Self = func(p revier.Panel) bool { return p.ID == "2" }
	plan := c.ClosePlan(survey(t, c, projects), "revier", core.CloseRow{Target: "tickets"})

	if _, err := c.Shutdown(context.Background(), plan, 0, reading(projects)); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"3", "2"}) {
		t.Errorf("panels closed = %v, want the caller's own panel last", rt.ClosedPanels)
	}
}

// A tab step is rechecked against every panel of its tab, so an agent that
// turns busy in the panel beside the one that names the step refuses the
// close.
func TestShutdownRefusesABusyAgentBesideTheMarkedPanelOfATab(t *testing.T) {
	c, _, projects := groupTab(t, revier.StatusIdle)
	plan := c.ClosePlan(survey(t, c, projects), "revier", core.CloseRow{Target: "tickets"})
	if len(plan) != 1 {
		t.Fatalf("plan = %+v, want one tab step", plan)
	}

	c.Probes = []revier.AgentProbe{&hosttest.FakeProbe{Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking}}}
	out, err := c.Shutdown(context.Background(), plan, 0, core.ShutdownOpts{Projects: projects})
	var refused *core.BusyRefusal
	if !errors.As(err, &refused) || out != nil {
		t.Fatalf("shutdown = %+v, %v; want a busy refusal", out, err)
	}
	if len(refused.Plan) != 1 || !refused.Plan[0].Busy() {
		t.Errorf("refused plan = %+v, want the busy agent in panel 3", refused.Plan)
	}
}

// An agent whose status turns unknown before the recheck refuses the close of
// a step that refuses unknown, and of no other: a shutdown closes it.
func TestAnUnknownAgentRefusesOnlyTheStepThatRefusesUnknown(t *testing.T) {
	for _, refuses := range []bool{true, false} {
		c, _, projects := groupTab(t, revier.StatusIdle)
		plan := c.ClosePlan(survey(t, c, projects), "revier", core.CloseRow{Target: "tickets"})
		plan[0].RefusesUnknown = refuses

		c.Probes = []revier.AgentProbe{&hosttest.FakeProbe{Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusUnknown}}}
		_, err := c.Shutdown(t.Context(), plan, 0, core.ShutdownOpts{Projects: projects})
		if errors.Is(err, core.ErrAgentBusy) != refuses {
			t.Errorf("RefusesUnknown %v: err = %v", refuses, err)
		}
	}
}

// A step whose agents the recheck could not read closes nothing and says why:
// a degraded survey reports no agent, and no agent read is not idle. The
// state record has no close of a step that was never asked to close.
func TestShutdownLeavesOpenAStepTheRecheckCannotRead(t *testing.T) {
	c, rt, wm, projects := openDesktop(t, revier.StatusIdle)
	l := &hosttest.FakeLedger{}
	c.Ledger = l
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)

	out, err := c.Shutdown(context.Background(), plan, 0, core.ShutdownOpts{})
	if err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if len(rt.Closed) != 0 || len(wm.Closed) != 0 {
		t.Errorf("closed %v and %v, want nothing: no project was surveyed", rt.Closed, wm.Closed)
	}
	if closed, open, _ := out.Counts(); closed != 0 || open != len(plan) {
		t.Errorf("counts = %d closed, %d open; want every step left open", closed, open)
	}
	if note := out[0].Note(); !strings.Contains(note, "no longer surveyed") {
		t.Errorf("note = %q, want the reason the step was left", note)
	}
	if closes := l.Noted(record.KindClose); len(closes) != 0 {
		t.Errorf("close lines = %+v, want none for steps left open", closes)
	}
}

// One project the survey could not reach leaves its own steps open and closes
// every other project's: a refusal disables the smallest thing that is wrong.
func TestShutdownClosesTheProjectsTheRecheckCouldRead(t *testing.T) {
	c, rt, _, projects := runtimeEditor(t, revier.StatusIdle)
	projects = withOther(t, rt, projects)
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)

	// Only "other" is surveyed again, so every step of "revier" is unread.
	out, err := c.Shutdown(context.Background(), plan, 0, core.ShutdownOpts{Projects: projects[1:]})
	if err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if closed, open, _ := out.Counts(); closed != 1 || open != 3 {
		t.Errorf("counts = %d closed, %d open; want other's workspace closed and revier's three steps left", closed, open)
	}
	if len(rt.Closed) != 1 || rt.Closed[0].Title != "session:other" {
		t.Errorf("runtime closed %v, want other's workspace alone", rt.Closed)
	}
}

// A force says not to refuse, and nothing else. The plan a refusal hands back
// carries the mark of a step its survey could not read, and the force reads
// everything again rather than carrying that mark: a project surveyed once
// more closes the step the user asked for.
func TestAForcedCloseReadsAStepARefusalCouldNotRead(t *testing.T) {
	c, rt, _, projects := openDesktop(t, revier.StatusWorking)
	projects = withOther(t, rt, projects)
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)

	_, err := c.Shutdown(context.Background(), plan, 0, reading(projects[:1]))
	var refused *core.BusyRefusal
	if !errors.As(err, &refused) {
		t.Fatalf("shutdown err = %v, want the busy agent to refuse it", err)
	}
	i := slices.IndexFunc(refused.Plan, func(s core.CloseStep) bool { return s.Project == "other" })
	if i < 0 || refused.Plan[i].Unread == "" {
		t.Fatalf("refused plan = %+v, want other's workspace marked as unread", refused.Plan)
	}

	out, err := c.Shutdown(context.Background(), refused.Plan, 0,
		core.ShutdownOpts{Force: true, Projects: projects})
	if err != nil {
		t.Fatalf("forced shutdown: %v", err)
	}
	if closed, open, _ := out.Counts(); closed != 3 || open != 0 {
		t.Errorf("counts = %d closed, %d open; want the busy agent and other's workspace closed", closed, open)
	}
	if !slices.ContainsFunc(rt.Closed, func(ref revier.TargetRef) bool { return ref.Title == "session:other" }) {
		t.Errorf("runtime closed %v, want other's workspace: its project is surveyed again", rt.Closed)
	}
}

// The step that would end the calling process goes last, ordered off the
// survey the recheck took: a plan-time listing can name an instance that is
// already gone. A forced close reads that survey too, so it orders the same.
func TestShutdownOrdersItsOwnStepLastFromTheRecheck(t *testing.T) {
	self := func(p revier.Panel) bool { return p.ID == "1" }
	for _, tc := range []struct {
		name   string
		status revier.Status
		force  bool
	}{
		{"unforced", revier.StatusIdle, false},
		{"forced past a busy agent", revier.StatusWorking, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _, _, projects := runtimeEditor(t, tc.status)
			c.Self = self
			plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
			if got, want := stepNames(plan), []string{"home", "notes", "editor"}; !slices.Equal(got, want) {
				t.Fatalf("plan = %v, want %v", got, want)
			}

			out, err := c.Shutdown(context.Background(), plan, 0,
				core.ShutdownOpts{Force: tc.force, Projects: projects})
			if err != nil {
				t.Fatalf("shutdown: %v", err)
			}
			if got, want := closedNames(out), []string{"notes", "editor", "home"}; !slices.Equal(got, want) {
				t.Errorf("closed in %v, want %v: the workspace this process runs under goes last", got, want)
			}
		})
	}
}

// closedNames names the steps of a shutdown in the order it walked them.
func closedNames(out core.Closed) []string {
	plan := make([]core.CloseStep, len(out))
	for i, r := range out {
		plan[i] = r.CloseStep
	}
	return stepNames(plan)
}

// ctxCloser closes only on a live context, as a host that runs a command
// does: an exec on a context already done fails without reaching the tool.
type ctxCloser struct{ *hosttest.FakeRuntime }

func (h ctxCloser) Close(ctx context.Context, ref revier.TargetRef) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return h.FakeRuntime.Close(ctx, ref)
}

// The closes have a budget of their own, so whatever the recheck and the save
// spent of the caller's, every step is still asked to close. A host that is
// slow to list is where a caller's bound runs out before the first close.
func TestShutdownClosesOnItsOwnBudgetAfterASlowSave(t *testing.T) {
	c, rt, _, projects := runtimeEditor(t, revier.StatusIdle)
	c.Runtime = ctxCloser{rt}
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	out, err := c.Shutdown(ctx, plan, 0, core.ShutdownOpts{Projects: projects, Before: func(context.Context, core.Report) error {
		time.Sleep(50 * time.Millisecond)
		return nil
	}})
	if err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if closed, _, failed := out.Counts(); closed != 3 || failed != 0 {
		t.Errorf("counts = %d closed, %d failed; want every step closed past the caller's deadline", closed, failed)
	}
}

// slowRuntime takes takes over each close and lists at once. A close whose
// context ends first fails with it.
type slowRuntime struct {
	*hosttest.FakeRuntime
	takes time.Duration
}

func (r slowRuntime) Close(ctx context.Context, ref revier.TargetRef) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(r.takes):
		return r.FakeRuntime.Close(ctx, ref)
	}
}

// manyWorkspaces is a runtime of n projects, one workspace open in each.
func manyWorkspaces(t *testing.T, n int) (*core.Core, *hosttest.FakeRuntime, []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	projects := make([]core.Project, n)
	for i := range projects {
		p := agentProject()
		p.Name = revier.ProjectName(fmt.Sprintf("project-%02d", i))
		p.Targets = p.Targets[:1]
		p.Targets[0].Runtime.Name = "session:" + string(p.Name)
		p.Targets[0].Runtime.Match = revier.Match{Title: "^session:" + string(p.Name) + "$"}
		rt.Add("session:"+string(p.Name), "kitty", shellPanel(fmt.Sprint(i)))
		projects[i] = prepared(t, p)
	}
	return &core.Core{Runtime: rt, View: rt}, rt, projects
}

// Each close that succeeds gives the next one the whole budget, so a runtime
// that is slow and works closes any number of workspaces.
func TestManySlowClosesOutlastOneCloseBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, rt, projects := manyWorkspaces(t, 50)
		c.Runtime = slowRuntime{FakeRuntime: rt, takes: 1800 * time.Millisecond}

		out, err := c.Shutdown(t.Context(), c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll), 0, reading(projects))
		if err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
		if closed, open, failed := out.Counts(); closed != 50 || open != 0 || failed != 0 {
			t.Errorf("counts = %d closed, %d open, %d failed; want all 50 closed", closed, open, failed)
		}
	})
}

// A close that fails gives the next one no new budget: with a runtime that
// stops answering after its first close, the walk ends CloseBudget after it.
func TestClosesThatFailShareOneCloseBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, rt, projects := manyWorkspaces(t, 5)
		c.Runtime = hangsAfterOneClose{FakeRuntime: rt, closed: &atomic.Bool{}}
		plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)

		start := time.Now()
		out, err := c.Shutdown(t.Context(), plan, 0, reading(projects))
		if err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
		if closed, open, failed := out.Counts(); closed != 1 || open != 0 || failed != 4 {
			t.Errorf("counts = %d closed, %d open, %d failed; want the first closed and the rest failed", closed, open, failed)
		}
		if took := time.Since(start); took != core.CloseBudget {
			t.Errorf("the closes took %v, want %v after the one that succeeded", took, core.CloseBudget)
		}
	})
}

// hangsAfterOneClose is a runtime that closes one instance at once and then
// answers no other close.
type hangsAfterOneClose struct {
	*hosttest.FakeRuntime
	closed *atomic.Bool
}

func (r hangsAfterOneClose) Close(ctx context.Context, ref revier.TargetRef) error {
	if r.closed.Swap(true) {
		<-ctx.Done()
		return ctx.Err()
	}
	return r.FakeRuntime.Close(ctx, ref)
}

// The save runs on a budget of its own too. A caller's bound spent on the two
// surveys left the save asking its probes on a context already done, which
// failed the save and closed nothing.
func TestShutdownSavesOnItsOwnBudgetAfterASlowRecheck(t *testing.T) {
	c, _, _, projects := runtimeEditor(t, revier.StatusIdle)
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	time.Sleep(30 * time.Millisecond) // the caller's bound passes before the save

	var live bool
	out, err := c.Shutdown(ctx, plan, 0, core.ShutdownOpts{Projects: projects, Before: func(saving context.Context, _ core.Report) error {
		live = saving.Err() == nil
		return saving.Err()
	}})
	if err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if !live {
		t.Error("the save was handed a context already done, want its own budget")
	}
	if closed, _, _ := out.Counts(); closed != 3 {
		t.Errorf("counts = %d closed, want every step closed", closed)
	}
}

// A save that fails is the shutdown's failure, and nothing closes: a desktop
// closed with no session to restore loses what was open.
func TestShutdownClosesNothingWhenTheSaveFails(t *testing.T) {
	c, rt, wm, projects := openDesktop(t, revier.StatusIdle)
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	full := errors.New("disk full")

	_, err := c.Shutdown(context.Background(), plan, 0, core.ShutdownOpts{Projects: projects, Before: func(context.Context, core.Report) error {
		return full
	}})
	if !errors.Is(err, full) {
		t.Errorf("shutdown = %v, want the save's error", err)
	}
	if len(rt.Closed) != 0 || len(rt.ClosedPanels) != 0 || len(wm.Closed) != 0 {
		t.Errorf("closed %v, panels %v, windows %v; want nothing closed", rt.Closed, rt.ClosedPanels, wm.Closed)
	}
}

// A caller that cancels stops the closes too: a deadline that passed before
// them is not a decision, and a cancel is. The walk stops before the next
// step rather than asking each host to close on a context already done.
func TestShutdownStopsClosingWhenTheCallerCancels(t *testing.T) {
	c, rt, wm, projects := openDesktop(t, revier.StatusIdle)
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	out, err := c.Shutdown(ctx, plan, 0, core.ShutdownOpts{Projects: projects, Before: func(context.Context, core.Report) error {
		cancel()
		return nil
	}})
	if err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if len(out) != 0 || len(rt.Closed) != 0 || len(rt.ClosedPanels) != 0 || len(wm.Closed) != 0 {
		t.Errorf("walked %d steps, closed %v, %v, %v; want the cancel to stop the walk before any close", len(out), rt.Closed, rt.ClosedPanels, wm.Closed)
	}
}

// The recheck reads a step's panels again, not only its agents. A tab that
// gained a panel between the plan and the close closes whole, and an agent
// working in that panel refuses the close like any other: a step drawn from
// the older listing would neither see it nor end it, and the tab would stay
// open while the result called it closed.
func TestTheRecheckReadsTheTabAgainAndRefusesAnAgentAddedToIt(t *testing.T) {
	c, rt, projects := groupTab(t, revier.StatusIdle)
	report := survey(t, c, projects)
	plan := c.ClosePlan(report, "revier", core.CloseRow{Target: "tickets"})
	if len(plan) != 1 || !slices.Equal(plan[0].Panels, []revier.PanelID{"2", "3"}) {
		t.Fatalf("plan = %+v, want the tab as it was listed", plan)
	}

	// A second harness, so the panel added to the tab is the only busy one:
	// the agent the plan was drawn with stays idle.
	c.Probes = append(c.Probes, &hosttest.FakeProbe{
		Harness: "aider", Marker: "aider",
		State: revier.AgentState{Harness: "aider", Status: revier.StatusWorking},
	})
	rt.AddPanel(report.Instances[0].Ref, revier.Panel{ID: "4", Kind: revier.PanelTool, Title: "aider", Tab: "t2"})

	out, err := c.Shutdown(context.Background(), plan, 0, reading(projects))
	var refused *core.BusyRefusal
	if !errors.As(err, &refused) || out != nil {
		t.Fatalf("shutdown = %+v, %v; want a busy refusal for the agent added to the tab", out, err)
	}
	if len(refused.Plan) != 1 || !slices.Equal(refused.Plan[0].Panels, []revier.PanelID{"2", "3", "4"}) {
		t.Errorf("refused panels = %v, want the tab as it is now", refused.Plan[0].Panels)
	}
	if len(rt.ClosedPanels) != 0 {
		t.Errorf("closed %v, want nothing closed", rt.ClosedPanels)
	}
}

// Forced, the same tab closes whole: the added panel goes with it, because
// force says not to refuse a busy agent and nothing else.
func TestAForcedCloseClosesTheTabTheRecheckReadAgain(t *testing.T) {
	c, rt, projects := groupTab(t, revier.StatusIdle)
	report := survey(t, c, projects)
	plan := c.ClosePlan(report, "revier", core.CloseRow{Target: "tickets"})
	rt.AddPanel(report.Instances[0].Ref, revier.Panel{ID: "4", Kind: revier.PanelTool, Title: "less", Tab: "t2"})

	if _, err := c.Shutdown(context.Background(), plan, 0, core.ShutdownOpts{Projects: projects, Force: true}); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"2", "3", "4"}) {
		t.Errorf("panels closed = %v, want every panel the tab holds now", rt.ClosedPanels)
	}
}

// A shutdown whose every step leaves saves nothing: it changes nothing, so
// there is nothing to record, and a session written from it would say the
// desktop had been closed.
func TestAShutdownThatClosesNothingSavesNothing(t *testing.T) {
	c, rt, _, projects := openDesktop(t, revier.StatusIdle)
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	if len(plan) == 0 {
		t.Fatal("plan is empty; want steps the recheck cannot read")
	}
	rt.SetInstancesErr(errRuntimeGone)

	saved := false
	opts := reading(projects)
	opts.Before = func(context.Context, core.Report) error { saved = true; return nil }
	out, err := c.Shutdown(context.Background(), plan, 0, opts)
	if err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if saved {
		t.Error("the session was saved; want no save when nothing closes")
	}
	if closed, open, _ := out.Counts(); closed != 0 || open != len(plan) {
		t.Errorf("counts = %d closed, %d open; want every step left open", closed, open)
	}
}

// An instance that names no own panel - every panel carries a target mark and
// none carries the home one, as an instance whose active tab was closed -
// closes an agent as that panel alone. Reading it as a tab opened
// beside the workspace is a guess, and the guess that is wrong takes the
// shell the layout declares with it.
func TestAnAgentClosesAloneWhenTheInstanceNamesNoOwnPanel(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	marked := func(id revier.PanelID, tab string, p revier.Panel) revier.Panel {
		p.ID, p.Tab, p.Vars = id, tab, map[string]string{core.PanelTargetVar: "tickets"}
		return p
	}
	rt.Add("session:revier", "kitty",
		marked("1", "t1", revier.Panel{Kind: revier.PanelTool, Title: "taskmgr-ui"}),
		marked("2", "t2", agent("2", "", "")),
		marked("3", "t2", revier.Panel{Kind: revier.PanelShell, Title: "zsh"}),
	)
	probe := &hosttest.FakeProbe{Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle}}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}
	projects := []core.Project{prepared(t, tabProject())}

	report := survey(t, c, projects)
	a := agentOn(t, report, "2")
	plan := c.ClosePlan(report, "revier", core.CloseRow{Agent: a.Ref, Panel: a.Panel})
	if len(plan) != 1 || !slices.Equal(plan[0].Panels, []revier.PanelID{"2"}) {
		t.Fatalf("plan = %+v, want the agent's panel alone", plan)
	}

	if _, err := c.Shutdown(context.Background(), plan, 0, reading(projects)); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"2"}) {
		t.Errorf("panels closed = %v, want the agent alone: the shell beside it stays", rt.ClosedPanels)
	}
}

// ctxRuntime is a runtime that refuses to list on a context that is done, as
// a host asked over a process does and the fake by itself does not.
type ctxRuntime struct{ *hosttest.FakeRuntime }

func (c ctxRuntime) Instances(ctx context.Context) ([]revier.Instance, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.FakeRuntime.Instances(ctx)
}

// A shutdown whose caller has no time left still closes. The survey the plan
// was drawn from is paid for out of the same bound, and a host that hangs
// spends most of it; a recheck handed the remains reads no host, marks every
// step unread and closes nothing.
func TestShutdownRechecksOnItsOwnBudgetAfterASlowPlan(t *testing.T) {
	c, rt, _, projects := runtimeEditor(t, revier.StatusIdle)
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	c.Runtime = ctxRuntime{rt}
	c.View = ctxRuntime{rt}

	spent, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	out, err := c.Shutdown(spent, plan, 0, reading(projects))
	if err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if closed, open, failed := out.Counts(); closed != 3 || open != 0 || failed != 0 {
		t.Errorf("counts = %d closed, %d open, %d failed; want everything closed", closed, open, failed)
	}
	if len(rt.Closed) != 3 {
		t.Errorf("closed %v, want both workspaces and the editor", rt.Closed)
	}
}

// A caller that cancelled before the call still stops the closes: the budget
// each phase counts for itself drops the caller's deadline and not the
// caller's cancellation, which is a decision about this close.
func TestShutdownStopsWhenTheCallerCancelledBeforeIt(t *testing.T) {
	c, rt, wm, projects := openDesktop(t, revier.StatusIdle)
	ctx, cancel := context.WithCancel(context.Background())
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	cancel()

	out, err := c.Shutdown(ctx, plan, 0, reading(projects))
	if err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if len(out) != 0 || len(rt.Closed) != 0 || len(rt.ClosedPanels) != 0 || len(wm.Closed) != 0 {
		t.Errorf("walked %d steps, closed %v, %v, %v; want the cancel to stop the walk before any close", len(out), rt.Closed, rt.ClosedPanels, wm.Closed)
	}
}

// twoHomes is one project whose home rule matches two live instances, as two
// concurrent presses left them, and the second instance's ref.
func twoHomes(t *testing.T) (*core.Core, *hosttest.FakeRuntime, []core.Project, revier.TargetRef) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "kitty", revier.Panel{ID: "1", Kind: revier.PanelShell})
	second := rt.Add("session:demo", "kitty", revier.Panel{ID: "2", Kind: revier.PanelShell})
	projects := []core.Project{prepared(t, revier.Project{Name: "demo", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{Name: "session:demo", Match: revier.Match{Title: "^session:demo$"}}},
	}})}
	return &core.Core{Runtime: rt, View: rt}, rt, projects, second
}

// A second live instance of a shut target has no step, and still counts as
// open: the shutdown names it, closes nothing the plan did not name, and logs
// one WARN with its project, target and ref. Forcing changes none of it.
func TestAShutdownCountsAnInstanceItsPlanDidNotNameAsOpen(t *testing.T) {
	for _, force := range []bool{false, true} {
		c, rt, projects, second := twoHomes(t)
		logged := testenv.CaptureLog(t)
		plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
		if len(plan) != 1 {
			t.Fatalf("plan = %+v, want one step", plan)
		}

		out, err := c.Shutdown(t.Context(), plan, 0, core.ShutdownOpts{Projects: projects, Force: force})
		if err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
		if closed, open, failed := out.Counts(); closed != 1 || open != 1 || failed != 0 {
			t.Errorf("force %v: counts = %d closed, %d open, %d failed; want 1, 1, 0", force, closed, open, failed)
		}
		if len(out) != 2 || out[1].Action != core.CloseUnplanned || out[1].Ref != second || out[0].Ref == second {
			t.Errorf("force %v: result = %+v, want the second instance reported last", force, out)
		}
		if len(rt.Closed) != 1 {
			t.Errorf("force %v: closed %v, want the planned step alone", force, rt.Closed)
		}
		line := logged.String()
		if strings.Count(line, `"msg":"shutdown: instance left open"`) != 1 || !strings.Contains(line, `"level":"WARN"`) ||
			!strings.Contains(line, `"project":"demo"`) || !strings.Contains(line, `"target":"home"`) || !strings.Contains(line, second.ID) {
			t.Errorf("force %v: log = %q, want one WARN naming project, target and ref", force, line)
		}
	}
}

// A shutdown of the agents or the targets alone, and the close of one row,
// leave instances open on purpose: none of them reports what stays.
func TestACloseThatIsNotWholeReportsNoExtraInstance(t *testing.T) {
	c, _, _, projects := openDesktop(t, revier.StatusIdle)
	r := survey(t, c, projects)
	for name, plan := range map[string][]core.CloseStep{
		"agents":  c.ShutdownPlan(r, "", core.ShutdownAgents),
		"targets": c.ShutdownPlan(r, "", core.ShutdownTargets),
		"row":     c.ClosePlan(r, "revier", core.CloseRow{Target: "notes"}),
	} {
		out, err := c.Shutdown(t.Context(), plan, 0, reading(projects))
		if err != nil {
			t.Fatalf("%s: Shutdown: %v", name, err)
		}
		if slices.ContainsFunc(out, func(res core.CloseResult) bool { return res.Action == core.CloseUnplanned }) {
			t.Errorf("%s: result = %+v, want no extra instance", name, out)
		}
	}
}

// An instance another project holds stays open for it, also when the shut
// project's rule matches it too.
func TestAShutdownOfOneProjectDoesNotReportWhatAnotherHolds(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:one", "kitty", revier.Panel{ID: "1", Kind: revier.PanelShell})
	rt.Add("session:two", "kitty", revier.Panel{ID: "2", Kind: revier.PanelShell})
	c := &core.Core{Runtime: rt, View: rt}
	projects := []core.Project{
		prepared(t, revier.Project{Name: "one", Path: "/one", Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{Name: "session:one", Match: revier.Match{Title: "^session:"}}},
		}}),
		prepared(t, revier.Project{Name: "two", Path: "/two", Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{Name: "session:two", Match: revier.Match{Title: "^session:two$"}}},
		}}),
	}
	plan := c.ShutdownPlan(survey(t, c, projects), "one", core.ShutdownAll)

	out, err := c.Shutdown(t.Context(), plan, 0, reading(projects))
	if err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if _, open, _ := out.Counts(); open != 0 {
		t.Errorf("result = %+v, want nothing reported as open", out)
	}
}

// failsLater is a runtime whose listing fails from a given call on, so the
// wait reads a good listing and the check after it does not.
type failsLater struct {
	*hosttest.FakeRuntime
	calls, from *atomic.Int32
}

func (f failsLater) Instances(ctx context.Context) ([]revier.Instance, error) {
	if f.calls.Add(1) >= f.from.Load() {
		return nil, errors.New("went away")
	}
	return f.FakeRuntime.Instances(ctx)
}

// A check that could not list says nothing of what is left, so the shutdown
// is not complete even though every step of its plan went.
func TestAShutdownWhoseLastListingFailsIsNotComplete(t *testing.T) {
	_, rt, projects, _ := twoHomes(t)
	host := failsLater{FakeRuntime: rt, calls: &atomic.Int32{}, from: &atomic.Int32{}}
	host.from.Store(1 << 30)
	c := &core.Core{Runtime: host, View: host}
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	rt.OnClose = func(revier.TargetRef) { host.from.Store(host.calls.Load() + 2) }

	out, err := c.Shutdown(t.Context(), plan, 0, reading(projects))
	if err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	last := out[len(out)-1]
	if closed, open, _ := out.Counts(); closed != 1 || open != 1 || last.Action != core.CloseUnplanned ||
		!strings.Contains(last.Note(), "not checked") {
		t.Errorf("result = %+v, want the step closed and the check reported as not made", out)
	}
}

// A window target's windows are their application's, the user's own that its
// loose class rule also matches among them: a full shutdown has no step for
// them, closes none and counts none as left open (decisions/0214).
func TestAShutdownNeitherClosesNorCountsTheWindowsOfAWindowTarget(t *testing.T) {
	wm := hosttest.New("wm")
	wm.Add("work", "firefox")
	wm.Add("personal", "firefox")
	c := &core.Core{Window: wm}
	projects := []core.Project{prepared(t, revier.Project{Name: "demo", Path: "/p", Targets: []revier.Target{
		{Name: "browser", Home: true, Window: &revier.Realization{Launch: []string{"firefox"}, Match: revier.Match{Class: "firefox"}}},
	}})}
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	if len(plan) != 0 {
		t.Fatalf("plan = %v, want no step", stepNames(plan))
	}

	out, err := c.Shutdown(t.Context(), plan, 0, reading(projects))
	if err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if closed, open, failed := out.Counts(); closed != 0 || open != 0 || failed != 0 {
		t.Errorf("counts = %d closed, %d open, %d failed in %+v; want nothing counted", closed, open, failed, out)
	}
	if len(wm.Closed) != 0 {
		t.Errorf("closed %v, want both windows left", wm.Closed)
	}
}

// An agent in a tab the workspace declares beside its own, a tab with a
// target mark that is not the active one, closes as its panel alone: the
// declared shell beside it stays, as it does in the workspace's own tab.
func TestClosePlanKeepsTheShellOfADeclaredTabThatIsNotTheOwnOne(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	declared := agent("2", "", "")
	declared.Tab, declared.Vars = "t1", map[string]string{core.PanelTargetVar: "agent"}
	shell := revier.Panel{ID: "3", Kind: revier.PanelShell, Title: "zsh", Tab: "t1", Vars: map[string]string{core.PanelTargetVar: "agent"}}
	own := revier.Panel{ID: "4", Kind: revier.PanelShell, Title: "zsh", Tab: "t2", Vars: map[string]string{core.PanelTargetVar: "multi", core.PanelHomeVar: "home"}}
	rt.Add("session:revier", "kitty", declared, shell, own)
	probe := &hosttest.FakeProbe{Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle}}
	c, projects := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}, []core.Project{prepared(t, agentProject())}
	report := survey(t, c, projects)
	a := agentOn(t, report, "2")

	plan := c.ClosePlan(report, "revier", core.CloseRow{Agent: a.Ref, Panel: a.Panel})
	if len(plan) != 1 || !slices.Equal(plan[0].Panels, []revier.PanelID{"2"}) {
		t.Fatalf("plan = %+v, want the agent's panel alone", plan)
	}
	if core.ClosesTab(report.Instances, plan[0]) {
		t.Error("ClosesTab = true, want false: the tab is declared")
	}
}

// A project is unknown while nothing is seen to hold it and the runtime, which
// holds its workspace, did not answer. A silent window host leaves its editor
// alone unknown, and a project that a window holds is open.
func TestAProjectIsUnknownOnlyWhileTheRuntimeIsSilent(t *testing.T) {
	timeout := errors.New("timeout")
	for name, tc := range map[string]struct {
		runtime, window error
		editor, want    bool
	}{
		"both answer":                     {},
		"the window host alone is silent": {window: timeout},
		"the runtime is silent":           {runtime: timeout, want: true},
		"both are silent":                 {runtime: timeout, window: timeout, want: true},
		"its editor holds it open":        {runtime: timeout, editor: true},
	} {
		rt, wm := hosttest.NewRuntime("rt"), hosttest.New("wm")
		c := &core.Core{Runtime: rt, View: rt, Window: wm}
		if tc.editor {
			wm.Add("Code", "code-shop")
		}
		rt.SetInstancesErr(tc.runtime)
		wm.SetInstancesErr(tc.window)
		projects := hosttest.Prepare([]revier.Project{{Name: "shop", Path: "/shop", Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{Name: "shop", Launch: []string{"x"}, Match: revier.Match{Title: "^shop$"}}},
			{Name: "editor", Window: &revier.Realization{Launch: []string{"code"}, Match: revier.Match{Class: "^code-shop$"}}},
		}}})
		r := c.Survey(t.Context(), projects)
		if got := c.RuntimeUnknown(r.Views[0]); got != tc.want {
			t.Errorf("%s: RuntimeUnknown = %v, want %v", name, got, tc.want)
		}
		if got := r.Views[0].Targets[1].Unknown != ""; got != (tc.window != nil) {
			t.Errorf("%s: the editor is unknown = %v, want %v", name, got, tc.window != nil)
		}
	}
}

// What closed has its noun: targets, agents, one that the recheck did not find
// included, and steps where one ends more agents.
func TestWhatClosedIsCountedWithItsNoun(t *testing.T) {
	ends := func(agents int) core.CloseResult {
		return core.CloseResult{CloseStep: core.CloseStep{Panel: "1", Agents: make([]revier.AgentView, agents)}}
	}
	target := core.CloseResult{CloseStep: core.CloseStep{Target: "home", Agents: make([]revier.AgentView, 1)}}
	open := target
	open.Open = true
	for want, closed := range map[string]core.Closed{
		"1 agent closed":                 {ends(1)},
		"2 agents closed":                {ends(1), ends(1)},
		"2 steps closed":                 {ends(1), ends(2)},
		"3 agents closed":                {ends(1), ends(0), ends(1)},
		"2 targets closed":               {target, target},
		"1 target closed · 1 still open": {target, open},
		"nothing closed":                 nil,
	} {
		if got := closed.Summary(0); got != want {
			t.Errorf("Summary = %q, want %q", got, want)
		}
	}
}

// A runtime whose core is away says so itself: that it does not answer would be said
// of it twice.
func TestRuntimeErrLeavesTheWordsToACoreThatIsAway(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("rt")}
	for err, want := range map[error]string{
		fmt.Errorf("the core is gone: %w", revier.ErrRuntimeAway): "the core is gone: the runtime is away",
		errors.New("timed out"):                                   "rt does not answer: timed out",
	} {
		if got := c.RuntimeErr(core.Report{Failed: map[string]error{"rt": err}}); got == nil || got.Error() != want {
			t.Errorf("RuntimeErr = %v, want %q", got, want)
		}
	}
}
