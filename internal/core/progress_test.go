// Layer L2: what a shutdown and a restore report while they run, and where a
// cancel stops them.
package core_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/pkg/revier"
)

// progressLog keeps every report as one line: the phase, the step, its label,
// and whether it is the report after the step.
type progressLog []string

func (l *progressLog) add(p core.Progress) {
	line := fmt.Sprintf("%s %d/%d %s", phaseNames[p.Phase], p.N, p.Of, p.Label)
	if p.Done {
		line += " done"
	}
	*l = append(*l, line)
}

var phaseNames = map[core.Phase]string{
	core.PhaseRecheck: "recheck", core.PhaseSave: "save", core.PhaseClose: "close", core.PhaseWait: "wait",
	core.PhaseSurvey: "survey", core.PhaseLaunch: "launch", core.PhaseHome: "home",
}

// logsProject is agentProject with a third runtime target, logs, after the
// editor.
func logsProject() revier.Project {
	p := agentProject()
	p.Targets = append(p.Targets, revier.Target{Name: "logs", Runtime: &revier.Realization{
		Name: "logs:revier", Launch: []string{"tail"}, Match: revier.Match{Title: "^logs:revier$"},
	}})
	return p
}

// logsDesktop is openDesktop with logsProject's logs open: a shutdown of it
// closes three runtime instances and leaves the editor's window to its
// application.
func logsDesktop(t *testing.T, status revier.Status) (*core.Core, *hosttest.FakeRuntime, *hosttest.Fake, []core.Project) {
	t.Helper()
	c, rt, wm, _ := openDesktop(t, status)
	rt.Add("logs:revier", "kitty", revier.Panel{ID: "4", Kind: revier.PanelTool, Title: "tail"})
	return c, rt, wm, []core.Project{prepared(t, logsProject())}
}

// A shutdown reports the recheck, the save and the wait as each starts, and
// each step before and after it closes, in the order it closes them: the
// step that ends this process last. The editor's window is no step, so it is
// in no report.
func TestShutdownReportsEachPhaseAndEachStepInTheOrderItCloses(t *testing.T) {
	c, _, wm, projects := logsDesktop(t, revier.StatusIdle)
	c.Self = func(p revier.Panel) bool { return p.ID == "1" }
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	var got progressLog
	var closedAt []bool

	out, err := c.Shutdown(t.Context(), plan, 0, core.ShutdownOpts{
		Projects: projects,
		Before:   func(context.Context, core.Report) error { return nil },
		Progress: func(p core.Progress) {
			got.add(p)
			if p.Phase == core.PhaseClose && p.Done {
				closedAt = append(closedAt, p.Closed.Err == nil)
			}
		},
	})
	if err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	want := progressLog{
		"recheck 0/3 ", "save 0/3 ",
		"close 1/3 notes", "close 1/3 notes done",
		"close 2/3 logs", "close 2/3 logs done",
		"close 3/3 home", "close 3/3 home done",
		"wait 0/3 ",
	}
	if !slices.Equal(got, want) {
		t.Errorf("progress =\n%q\nwant\n%q", got, want)
	}
	if !slices.Equal(closedAt, []bool{true, true, true}) || len(out) != 3 {
		t.Errorf("results after each step = %v over %d steps, want each step's close as it came", closedAt, len(out))
	}
	if len(wm.Closed) != 0 {
		t.Errorf("window host closed %v, want the editor left to its application", wm.Closed)
	}
}

// A shutdown the busy guard refuses reports no save, no step and no wait: the
// recheck that refused it is all it did.
func TestARefusedShutdownReportsNothingPastTheRecheck(t *testing.T) {
	c, _, _, projects := logsDesktop(t, revier.StatusWorking)
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	var got progressLog

	_, err := c.Shutdown(t.Context(), plan, 0, core.ShutdownOpts{Projects: projects, Progress: got.add})
	var refused *core.BusyRefusal
	if !errors.As(err, &refused) {
		t.Fatalf("shutdown err = %v, want the busy agent to refuse it", err)
	}
	if want := (progressLog{"recheck 0/3 "}); !slices.Equal(got, want) {
		t.Errorf("progress = %q, want %q", got, want)
	}
}

// A restore reports each step before and after it is walked, a step that
// failed and one it kept included, and the return home before it.
func TestRestoreReportsEachStepAndTheReturnHome(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty")
	rt.OpenErr = errors.New("no socket")
	c := &core.Core{Runtime: rt, View: rt}
	projects := []core.Project{prepared(t, agentProject())}
	s := session.Session{Current: "revier", Projects: []session.Project{{Name: "revier", Targets: []session.Target{
		{Name: "home"}, {Name: "notes"},
	}}}}
	var got progressLog
	var failed []string

	_, _ = c.Restore(context.Background(), s, survey(t, c, projects), projects, core.RestoreOpts{Progress: func(p core.Progress) {
		got.add(p)
		if p.Done && p.Restored.Err != nil {
			failed = append(failed, p.Label)
		}
	}})
	want := progressLog{
		"launch 1/2 home", "launch 1/2 home done",
		"launch 2/2 notes", "launch 2/2 notes done",
		"home 0/0 revier",
	}
	if !slices.Equal(got, want) {
		t.Errorf("progress =\n%q\nwant\n%q", got, want)
	}
	if !slices.Equal(failed, []string{"notes"}) {
		t.Errorf("failed steps = %v, want notes reported with its failure", failed)
	}
}

// cancelAware is a runtime that fails a call whose context the caller
// cancelled while it ran, as a real host does. onFocus runs as Focus is
// called.
type cancelAware struct {
	*hosttest.FakeRuntime
	onFocus func(revier.TargetRef)
}

func (r cancelAware) Open(ctx context.Context, real revier.Realization) (revier.TargetRef, error) {
	ref, err := r.FakeRuntime.Open(ctx, real)
	return ref, errors.Join(err, ctx.Err())
}

func (r cancelAware) Focus(ctx context.Context, ref revier.TargetRef) error {
	if r.onFocus != nil {
		r.onFocus(ref)
	}
	return errors.Join(r.FakeRuntime.Focus(ctx, ref), ctx.Err())
}

// Instances fails on a context that has ended.
func (r cancelAware) Instances(ctx context.Context) ([]revier.Instance, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return r.FakeRuntime.Instances(ctx)
}

// Close fails on a context the caller cancelled while it ran.
func (r cancelAware) Close(ctx context.Context, ref revier.TargetRef) error {
	return errors.Join(r.FakeRuntime.Close(ctx, ref), ctx.Err())
}

// A cancel during a close lets that close finish, closes nothing after it,
// and ends the wait after one listing: a step that did not go reads as still
// open.
func TestACancelledShutdownFinishesTheStepThatRunsAndListsItOnce(t *testing.T) {
	c, rt, _, projects := logsDesktop(t, revier.StatusIdle)
	c.Self = func(p revier.Panel) bool { return p.ID == "1" }
	aware := cancelAware{FakeRuntime: rt}
	c.Runtime, c.View = aware, aware
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, s := range plan {
		if s.Target == "logs" {
			rt.Refuses = map[string]bool{s.Ref.ID: true}
			rt.OnClose = func(ref revier.TargetRef) {
				if ref == s.Ref {
					cancel()
				}
			}
		}
	}
	var got progressLog
	var logsErr error

	out, err := c.Shutdown(ctx, plan, 0, core.ShutdownOpts{Projects: projects, Progress: func(p core.Progress) {
		got.add(p)
		if p.Done && p.Label == "logs" {
			logsErr = p.Closed.Err
		}
	}})
	if err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if logsErr != nil {
		t.Errorf("the logs' close failed with %v, want it to finish unaware of the cancel", logsErr)
	}
	if len(out) != 2 || len(rt.Closed) != 2 {
		t.Errorf("walked %d steps, runtime closed %v; want notes and the logs, and home not reached", len(out), rt.Closed)
	}
	if closed, open, _ := out.Counts(); closed != 1 || open != 1 {
		t.Errorf("closed %d, %d still open; want the listing to find the logs still there", closed, open)
	}
	want := progressLog{
		"recheck 0/3 ",
		"close 1/3 notes", "close 1/3 notes done",
		"close 2/3 logs", "close 2/3 logs done",
		"wait 0/3 ",
	}
	if !slices.Equal(got, want) {
		t.Errorf("progress =\n%q\nwant\n%q", got, want)
	}
}

// A cancel between two steps still lists what the steps before it closed: the
// result says that they closed, and not that they are still open.
func TestACancelBetweenTwoStepsStillSeesWhatClosed(t *testing.T) {
	c, rt, _, projects := logsDesktop(t, revier.StatusIdle)
	aware := cancelAware{FakeRuntime: rt}
	c.Runtime, c.View = aware, aware
	plan := c.ShutdownPlan(survey(t, c, projects), "", core.ShutdownAll)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rt.OnClose = func(revier.TargetRef) {
		if len(rt.Closed) == 2 {
			cancel()
		}
	}

	out, err := c.Shutdown(ctx, plan, time.Minute, core.ShutdownOpts{Projects: projects})
	if err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if closed, open, failed := out.Counts(); len(plan) != 3 || len(out) != 2 || closed != 2 || open != 0 || failed != 0 {
		t.Errorf("walked %d of %d: closed %d, %d still open, %d failed; want the 2 steps walked closed", len(out), len(plan), closed, open, failed)
	}
}

// A cancel during a restore lets the launch that runs finish and stops before
// the next: the result holds what it walked, and it does not return home.
func TestACancelledRestoreStopsBeforeTheNextStep(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	home := rt.Add("session:revier", "kitty")
	c := &core.Core{Runtime: cancelAware{FakeRuntime: rt}, View: cancelAware{FakeRuntime: rt}}
	projects := []core.Project{prepared(t, logsProject())}
	s := session.Session{Current: "revier", Projects: []session.Project{{Name: "revier", Targets: []session.Target{
		{Name: "notes"}, {Name: "logs"},
	}}}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rt.OnOpen = func(revier.Realization) { cancel() }
	var got progressLog

	out, back := c.Restore(ctx, s, survey(t, c, projects), projects, core.RestoreOpts{Progress: got.add})
	if !errors.Is(back, core.ErrHomeCancelled) {
		t.Errorf("back = %v, want the return home cancelled", back)
	}
	if len(out) != 1 || out[0].Target != "notes" || out[0].Err != nil {
		t.Errorf("walked %+v, want notes alone, opened unaware of the cancel", out)
	}
	if len(rt.Opened) != 1 || rt.Opened[0].Name != "notes:revier" {
		t.Errorf("runtime opened %+v, want notes alone and the logs left after the cancel", rt.Opened)
	}
	if slices.Contains(rt.Focuses, home) {
		t.Errorf("Focuses = %+v, want no return home", rt.Focuses)
	}
	if want := (progressLog{"launch 1/2 notes", "launch 1/2 notes done"}); !slices.Equal(got, want) {
		t.Errorf("progress = %q, want %q", got, want)
	}
}

// A cancel during the last launch leaves no target unreached: every target
// is reported as it came, and only the return home is cancelled.
func TestARestoreCancelledOnItsLastStepCancelsTheReturnHomeAlone(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	home := rt.Add("session:revier", "kitty")
	c := &core.Core{Runtime: cancelAware{FakeRuntime: rt}, View: cancelAware{FakeRuntime: rt}}
	projects := []core.Project{prepared(t, agentProject())}
	s := session.Session{Current: "revier", Projects: []session.Project{{Name: "revier", Targets: []session.Target{{Name: "notes"}}}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt.OnOpen = func(revier.Realization) { cancel() }

	out, back := c.Restore(ctx, s, survey(t, c, projects), projects, core.RestoreOpts{})
	if !errors.Is(back, core.ErrHomeCancelled) {
		t.Errorf("back = %v, want the return home cancelled", back)
	}
	if opened, pending, failed := out.Counts(); len(out) != 1 || opened+pending != 1 || failed != 0 {
		t.Errorf("walked %+v, want notes opened", out)
	}
	if slices.Contains(rt.Focuses, home) {
		t.Errorf("Focuses = %+v, want no return home", rt.Focuses)
	}
}

// hangsOnList is a runtime whose listing, once hang is set, hangs until its
// context ends. entered, when set, runs as the listing starts to hang.
type hangsOnList struct {
	*hosttest.FakeRuntime
	hang    *atomic.Bool
	entered func()
}

func (r hangsOnList) Instances(ctx context.Context) ([]revier.Instance, error) {
	if !r.hang.Load() {
		return r.FakeRuntime.Instances(ctx)
	}
	if r.entered != nil {
		r.entered()
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

// restoreWithHungHome restores notes of a session that did not record home
// open, so the restore asks the runtime whether home is up, and that listing
// hangs. It fails the test when the restore does not return.
func restoreWithHungHome(t *testing.T, ctx context.Context, entered func()) (core.Restored, *hosttest.FakeRuntime, error) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty")
	hang := new(atomic.Bool)
	c := &core.Core{Runtime: hangsOnList{FakeRuntime: rt, hang: hang, entered: entered}, View: hangsOnList{FakeRuntime: rt, hang: hang, entered: entered}}
	projects := []core.Project{prepared(t, agentProject())}
	s := session.Session{Current: "revier", Projects: []session.Project{{Name: "revier", Targets: []session.Target{{Name: "notes"}}}}}
	report := survey(t, c, projects)
	type result struct {
		out  core.Restored
		back error
	}
	done := make(chan result, 1)
	go func() {
		out, back := c.Restore(ctx, s, report, projects, core.RestoreOpts{Progress: func(p core.Progress) {
			if p.Phase == core.PhaseLaunch && p.Done {
				hang.Store(true)
			}
		}})
		done <- result{out, back}
	}()
	select {
	case r := <-done:
		return r.out, rt, r.back
	case <-time.After(5 * time.Second):
		t.Fatal("the restore hangs on the listing that asks whether home is up")
	}
	return nil, nil, nil
}

// The listing that asks whether home is up has a deadline of its own: a
// host that hangs on it costs the return home, not the restore.
func TestARestoreDoesNotWaitOutAHomeListingThatHangs(t *testing.T) {
	shortBindWait(t)
	out, rt, back := restoreWithHungHome(t, context.Background(), nil)
	if back != nil || len(out) != 1 {
		t.Errorf("walked %+v, back %v; want notes walked and no return home", out, back)
	}
	if len(rt.Focuses) != 1 {
		t.Errorf("Focuses = %+v, want notes' alone", rt.Focuses)
	}
}

// A cancel while the restore asks whether home is up cancels the return.
func TestACancelWhileARestoreAsksForHomeCancelsTheReturn(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, _, back := restoreWithHungHome(t, ctx, cancel)
	if !errors.Is(back, core.ErrHomeCancelled) {
		t.Errorf("back = %v, want the return home cancelled", back)
	}
}

// A cancel during the return home lets it finish: the restore lands home, and
// says nothing failed.
func TestACancelDuringTheReturnHomeLetsItFinish(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	home := rt.Add("session:revier", "kitty")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	aware := cancelAware{FakeRuntime: rt, onFocus: func(ref revier.TargetRef) {
		if ref == home {
			cancel()
		}
	}}
	c := &core.Core{Runtime: aware, View: aware}
	projects := []core.Project{prepared(t, agentProject())}
	s := session.Session{Current: "revier", Projects: []session.Project{{Name: "revier", Targets: []session.Target{{Name: "notes"}}}}}

	_, back := c.Restore(ctx, s, survey(t, c, projects), projects, core.RestoreOpts{})
	if back != nil {
		t.Errorf("back = %v, want the return home finished unaware of the cancel", back)
	}
	if !slices.Contains(rt.Focuses, home) {
		t.Errorf("Focuses = %+v, want home raised", rt.Focuses)
	}
}
