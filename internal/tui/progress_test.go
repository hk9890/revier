package tui_test

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// held is a host call a test holds until it lets it go: entered says the
// first call arrived, and release lets it return. Every later call passes.
type held struct {
	once    sync.Once
	entered chan struct{}
	release chan struct{}
}

func newHeld() *held {
	return &held{entered: make(chan struct{}), release: make(chan struct{})}
}

func (h *held) hold() {
	h.once.Do(func() {
		close(h.entered)
		<-h.release
	})
}

// walkInBackground splits the batch a run returned into the walk, started
// on its own goroutine as the program starts it, and the wait on the walk's
// reports, which is the batch's last command.
func walkInBackground(t *testing.T, cmd tea.Cmd) (answer <-chan tea.Msg, reports tea.Cmd) {
	t.Helper()
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) < 2 {
		t.Fatalf("the run returned %T, want the walk and the wait on its reports", cmd())
	}
	out := make(chan tea.Msg, 1)
	go func() { out <- batch[0]() }()
	return out, batch[len(batch)-1]
}

// readReports feeds n reports of a walk to the model.
func readReports(t *testing.T, m tui.Model, wait tea.Cmd, n int) tui.Model {
	t.Helper()
	for range n {
		if wait == nil {
			t.Fatal("the model stopped waiting for the walk's reports")
		}
		m, wait = deliver(m, wait)
	}
	return m
}

// A shutdown names the step it closes while it closes it. While it runs the
// surface takes no key and no click, and no error hides its footer; ctrl+c
// cancels it rather than quitting, the close that runs finishes, and the
// surface stays up to say what closed, what the wait still found open, and
// what was not reached. The full shutdown the save recorded is taken back.
func TestAShutdownShowsEachStepHoldsTheInputAndCtrlCCancelsIt(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	ref := rt.Add("session:project-00", "kitty")
	rt.Refuses = map[string]bool{ref.ID: true}
	first := newHeld()
	rt.OnClose = func(revier.TargetRef) { first.hold() }
	root := emptyState(t)
	m := fullShutdownPlanned(t, c, projects, root)

	m, cmd := press(m, "enter")
	answer, wait := walkInBackground(t, cmd)
	<-first.entered
	if shutDownOnRecord(t, root) == nil {
		t.Error("no shutdown on record when the first close ran, want it written after the save")
	}
	// The recheck, the save, and project-00's close begun.
	m = readReports(t, m, wait, 3)
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "closing 1 of 2: project-00 home") {
		t.Errorf("rows = %q, want the step that runs named", body)
	}
	if p := pane(m); !strings.Contains(p, "Closing") || !strings.Contains(p, "closing") || !strings.Contains(p, "1 step to go") {
		t.Errorf("pane = %q, want the step that runs and the one to go", p)
	}

	for _, k := range []string{"esc", "enter", "alt+q", "x"} {
		next, out := press(m, k)
		if out != nil || !strings.Contains(barLine(next), "Shutdown") || !strings.Contains(pane(next), "Closing") {
			t.Errorf("%s while the shutdown runs: command %v, screen %q; want it held", k, out != nil, screen(next))
		}
	}
	if next, out := update(m, tea.MouseClickMsg{X: 3, Y: 0, Button: tea.MouseLeft}); out != nil || !strings.Contains(pane(next), "Closing") {
		t.Error("a click while the shutdown runs did something, want it held")
	}
	rt.SetInstancesErr(errors.New("hc went away"))
	if foot := footer(survey(m)); !strings.Contains(foot, "closing 1 of 2: project-00 home") || !strings.Contains(foot, "ctrl+c cancels") {
		t.Errorf("footer after a survey failed = %q, want the walk and its cancel kept", foot)
	}
	rt.SetInstancesErr(nil)

	m, quit := send(m, ctrlC)
	if quit != nil {
		t.Error("ctrl+c while the shutdown runs returned a command, want the cancel alone and the surface up")
	}
	if foot := footer(m); !strings.Contains(foot, "cancelling") || !strings.Contains(foot, "ctrl+c again quits") {
		t.Errorf("footer = %q, want the cancel and the way out said", foot)
	}
	if _, quit := send(m, ctrlC); quit == nil || quit() != tea.Quit() {
		t.Error("a second ctrl+c while the shutdown runs did not quit")
	}
	// The surface is gone before the walk returns, so the record is taken
	// back as it quits.
	if sd := shutDownOnRecord(t, root); sd != nil {
		t.Errorf("shutdown on record = %+v as the second ctrl+c quits, want it taken back", sd)
	}
	close(first.release)
	m, _ = update(m, <-answer)

	if sd := shutDownOnRecord(t, root); sd != nil {
		t.Errorf("shutdown on record = %+v after the cancel, want it taken back", sd)
	}
	if !slices.Equal(rt.Closed, []revier.TargetRef{ref}) {
		t.Errorf("runtime closed %v, want project-01's home not reached after the cancel", rt.Closed)
	}
	body := strings.Join(rows(m), "\n")
	for _, want := range []string{"0 targets closed · 1 still open · 1 not reached", "1 step asked to close may still close"} {
		if !strings.Contains(body, want) {
			t.Errorf("rows lack %q:\n%s", want, body)
		}
	}
	if p := pane(m); !strings.Contains(p, "Result") || !strings.Contains(p, "project-00") {
		t.Errorf("pane = %q, want the step that closed", p)
	}
	m, _ = press(m, "esc")
	if bar := barLine(m); !strings.Contains(bar, "Sessions") {
		t.Errorf("bar = %q, want the sessions screen it was opened from back once the shutdown ended", bar)
	}
	if _, out := send(m, ctrlC); out == nil {
		t.Error("ctrl+c with nothing running returned no command, want it to quit")
	}
}

// Only the second ctrl+c on a step that hangs ends the step's host command,
// and before the record is taken back, which can wait on the state's lock. A
// quit with no walk running leaves the commands to the caller of the surface.
func TestOnlyASecondCtrlCOnAHungStepEndsItsCommand(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	ref := rt.Add("session:project-00", "kitty")
	rt.Refuses = map[string]bool{ref.ID: true}
	first := newHeld()
	rt.OnClose = func(revier.TargetRef) { first.hold() }
	root := emptyState(t)
	ended := 0
	var onRecord *state.ShutDown
	end := func() {
		ended++
		onRecord = shutDownOnRecord(t, root)
	}

	idle := resize(refreshed(t, c, projects, root), 150, 30).WithHungEnd(end)
	if _, quit := send(idle, ctrlC); quit == nil {
		t.Fatal("ctrl+c with nothing running did not quit")
	}
	if _, quit := press(idle, "esc"); quit == nil {
		t.Fatal("esc with nothing running did not quit")
	}
	if ended != 0 {
		t.Fatalf("a quit with nothing running ended the commands %d times, want none", ended)
	}

	m := fullShutdownPlanned(t, c, projects, root).WithHungEnd(end)
	m, cmd := press(m, "enter")
	answer, _ := walkInBackground(t, cmd)
	<-first.entered
	m, _ = send(m, ctrlC)
	if ended != 0 {
		t.Fatal("the first ctrl+c ended the commands, want the step left to finish")
	}
	if _, quit := send(m, ctrlC); quit == nil || quit() != tea.Quit() {
		t.Fatal("a second ctrl+c while the shutdown runs did not quit")
	}
	if ended != 1 {
		t.Errorf("the second ctrl+c ended the commands %d times, want once", ended)
	}
	if onRecord == nil {
		t.Error("the commands were ended after the record was taken back, want before")
	}
	close(first.release)
	<-answer
}

// A second ctrl+c before the shutdown wrote its record quits and takes
// nothing back: the record of an earlier full shutdown stays.
func TestASecondCtrlCBeforeTheRecordKeepsAnEarlierOne(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	rt.Add("session:project-00", "kitty")
	root := emptyState(t)
	m := fullShutdownPlanned(t, c, projects, root)
	st, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	st.MarkShutDown(time.Date(2026, 9, 15, 18, 30, 0, 0, time.UTC), "earlier")
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
	recheck := newHeld()
	rt.OnInstances = recheck.hold

	m, cmd := press(m, "enter")
	answer, _ := walkInBackground(t, cmd)
	<-recheck.entered
	m, _ = send(m, ctrlC)
	if _, quit := send(m, ctrlC); quit == nil || quit() != tea.Quit() {
		t.Error("a second ctrl+c while the shutdown runs did not quit")
	}
	if sd := shutDownOnRecord(t, root); sd == nil || sd.Session != "earlier" {
		t.Errorf("shutdown on record = %+v as the second ctrl+c quits, want the earlier one kept", sd)
	}
	close(recheck.release)
	<-answer
	if sd := shutDownOnRecord(t, root); sd == nil || sd.Session != "earlier" {
		t.Errorf("shutdown on record = %+v after the walk, want the earlier one kept", sd)
	}
}

// A second ctrl+c once the walk walked every step keeps the record, however
// few of the walk's reports the surface has read.
func TestASecondCtrlCAfterEveryStepKeepsTheRecord(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	rt.Add("session:project-00", "kitty")
	root := emptyState(t)
	m := fullShutdownPlanned(t, c, projects, root)

	m, cmd := press(m, "enter")
	answer, _ := walkInBackground(t, cmd)
	<-answer
	m, _ = send(m, ctrlC)
	if _, quit := send(m, ctrlC); quit == nil || quit() != tea.Quit() {
		t.Error("a second ctrl+c while the shutdown's answer is out did not quit")
	}
	if shutDownOnRecord(t, root) == nil {
		t.Error("a shutdown that walked every step was taken off the record")
	}
}

// A restore shows each target as it walks it and keeps its screen: no key or
// click leaves it while it runs. ctrl+c cancels it before the next target,
// and it ends on the project list with the footer saying the rest was not
// reached.
func TestARestoreShowsEachStepHoldsTheInputAndCtrlCCancelsIt(t *testing.T) {
	rt, _, c, projects := world(t, 3)
	root := emptyState(t)
	saved(t, root, "work", 10,
		session.Project{Name: "project-00", Targets: []session.Target{{Name: "home"}}},
		session.Project{Name: "project-01", Targets: []session.Target{{Name: "home"}}})
	home := newHeld()
	rt.OnOpen = func(revier.Realization) { home.hold() }
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	m, cmd := restoreConfirmed(t, m)
	answer, wait := walkInBackground(t, cmd)
	if p := pane(m); !strings.Contains(p, "surveying what is open now") {
		t.Errorf("pane = %q, want the survey before the walk said", p)
	}
	<-home.entered
	m = readReports(t, m, wait, 1)
	if p := pane(m); !strings.Contains(p, "Restoring") || !strings.Contains(p, "opening 1 of 2: project-00 home") {
		t.Errorf("pane = %q, want the target that opens named", p)
	}

	for _, k := range []string{"esc", "enter", "alt+s", "down"} {
		next, out := press(m, k)
		if out != nil || !strings.Contains(pane(next), "opening 1 of 2: project-00 home") {
			t.Errorf("%s while the restore runs: command %v, pane %q; want it held", k, out != nil, pane(next))
		}
	}
	if next, out := update(m, tea.MouseClickMsg{X: 3, Y: 0, Button: tea.MouseLeft}); out != nil || !strings.Contains(pane(next), "Restoring") {
		t.Error("a click while the restore runs did something, want it held")
	}

	m, quit := send(m, ctrlC)
	if quit != nil {
		t.Error("ctrl+c while the restore runs returned a command, want the cancel alone and the surface up")
	}
	close(home.release)
	m, _ = update(m, <-answer)

	if len(rt.Opened) != 1 {
		t.Errorf("runtime opened %+v, want project-01's home not reached after the cancel", rt.Opened)
	}
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the project list once the restore ended", bar)
	}
	if foot := strings.TrimSpace(footer(m)); foot != "the restore of work was cancelled: 1 target not reached" {
		t.Errorf("footer = %q, want the cancel alone said", foot)
	}
}

// A cancelled restore says what it skipped before the cancel, after the targets
// it did not reach.
func TestACancelledRestoreSaysWhatItHadSkipped(t *testing.T) {
	rt, _, c, projects := world(t, 2)

	foot := footerOfACancelDuringProject00(t, rt, c, projects, homeOf("deleted"), homeOf("project-00"), homeOf("project-01"))

	if !strings.Contains(foot, "the restore of work was cancelled: 1 target not reached; deleted skipped (no such project)") {
		t.Errorf("footer = %q, want the cancel and then the skipped project with its reason", foot)
	}
}

// A cancelled restore names the target that did not open before the cancel, and
// the key to why.
func TestACancelledRestoreSaysWhatDidNotOpen(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	rt.OpenErr = errors.New("boom")

	foot := footerOfACancelDuringProject00(t, rt, c, projects, homeOf("project-00"), homeOf("project-01"))

	if !strings.Contains(foot, "the restore of work was cancelled: 1 target not reached; project-00:home did not open (alt+l for details)") {
		t.Errorf("footer = %q, want the cancel and then the target that did not open", foot)
	}
}

// footerOfACancelDuringProject00 restores a session of the recorded projects,
// cancels it while project-00 opens, and is the footer it ends on.
func footerOfACancelDuringProject00(t *testing.T, rt *hosttest.FakeRuntime, c *core.Core, projects []core.Project, recorded ...session.Project) string {
	t.Helper()
	root := emptyState(t)
	saved(t, root, "work", 10, recorded...)
	home := newHeld()
	rt.OnOpen = holdOpenOf("session:project-00", home)
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	m, cmd := restoreConfirmed(t, m)
	answer, _ := walkInBackground(t, cmd)
	<-home.entered
	m, _ = send(m, ctrlC)
	close(home.release)
	m, _ = update(m, <-answer)
	return footer(m)
}

// A restore cancelled before the project the session was left on ends on that
// project where it ran already, and else on the one the restore did open.
func TestACancelledRestoreEndsOnAnOpenProject(t *testing.T) {
	for leftOn, want := range map[string]string{"project-01": "project-00", "project-02": "project-02"} {
		t.Run(leftOn, func(t *testing.T) {
			rt, _, c, projects := world(t, 3)
			root := emptyState(t)
			if _, _, err := session.Save(root, session.Session{
				Current: revier.ProjectName(leftOn), At: time.Date(2026, 9, 15, 18, 10, 0, 0, time.Local),
				Projects: []session.Project{homeOf("project-00"), homeOf(leftOn)},
			}); err != nil {
				t.Fatal(err)
			}
			first := newHeld()
			rt.OnOpen = func(revier.Realization) { first.hold() }
			m := resize(refreshed(t, c, projects, root), 150, 30)
			m, _ = press(m, "alt+s")

			m, cmd := restoreConfirmed(t, m)
			answer, _ := walkInBackground(t, cmd)
			<-first.entered
			m, _ = send(m, ctrlC)
			close(first.release)
			m, _ = update(m, <-answer)

			if len(rt.Opened) != 1 || rt.Opened[0].Name != "session:project-00" {
				t.Fatalf("Opened = %+v, want project-00's home alone", rt.Opened)
			}
			wantSelected(t, m, want, "the project that is open")
		})
	}
}

// An agent that a press of `revier popup` picks while a restore runs is on the
// screen once the restore ends.
func TestAPickDuringARestoreOutlivesIt(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	root := emptyState(t)
	saved(t, root, "work", 10, homeOf("project-00"))
	first := newHeld()
	rt.OnOpen = func(revier.Realization) { first.hold() }
	m := resize(refreshed(t, c, projects, root).WithPopup(), 150, 30)
	m, _ = press(m, "alt+s")

	m, cmd := restoreConfirmed(t, m)
	answer, _ := walkInBackground(t, cmd)
	<-first.entered
	m, _ = update(m, tui.Picked(core.PopupPick{Agent: "project-01:home:1"}))
	close(first.release)
	m, _ = update(m, <-answer)

	if bar := barLine(m); !strings.Contains(bar, "projects") {
		t.Errorf("bar = %q, want the agent list, whose first button goes to the projects", bar)
	}
	wantSelected(t, m, "needs a decision", "the agent picked")
}

// A restore cancelled during its last target reports every target as it came
// and the return home as cancelled, not a target as not opened.
func TestARestoreCancelledOnItsLastTargetCancelsTheReturnHomeAlone(t *testing.T) {
	rt, _, c, projects := world(t, 3)
	root := emptyState(t)
	if _, _, err := session.Save(root, session.Session{
		Current: "project-00", At: time.Date(2026, 9, 15, 18, 10, 0, 0, time.Local),
		Projects: []session.Project{
			{Name: "project-00", Targets: []session.Target{{Name: "home"}}},
			{Name: "project-01", Targets: []session.Target{{Name: "home"}}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	last := newHeld()
	rt.OnOpen = holdOpenOf("session:project-01", last)
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	m, cmd := restoreConfirmed(t, m)
	answer, wait := walkInBackground(t, cmd)
	<-last.entered
	// project-00 before and after, and project-01 begun.
	m = readReports(t, m, wait, 3)
	m, _ = send(m, ctrlC)
	close(last.release)
	m, _ = update(m, <-answer)

	if foot := footer(m); !strings.Contains(foot, "return home cancelled") || strings.Contains(foot, "not reached") {
		t.Errorf("footer = %q, want the return home cancelled and no target left", foot)
	}
	if len(rt.Opened) != 2 {
		t.Errorf("runtime opened %+v, want both homes", rt.Opened)
	}
}

// A shutdown cancelled during its first step says so over its result, counts the
// step it never reached apart, as the curtain does, and lists it, and its footer
// keeps the keys.
func TestACancelledShutdownCountsTheStepsNotReached(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	rt.Add("session:project-00", "kitty")
	first := newHeld()
	rt.OnClose = func(revier.TargetRef) { first.hold() }
	m := fullShutdownPlanned(t, c, projects, emptyState(t))

	m, cmd := press(m, "enter")
	answer, wait := walkInBackground(t, cmd)
	<-first.entered
	m = readReports(t, m, wait, 3)
	m, _ = send(m, ctrlC)
	close(first.release)
	m, _ = update(m, <-answer)

	if sub := lines(m)[2]; !strings.Contains(sub, "Shutdown cancelled") {
		t.Errorf("subtitle = %q, want the cancel said", sub)
	}
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "1 target closed · 1 not reached") {
		t.Errorf("rows = %q, want the step not reached counted", body)
	}
	if p := pane(m); !strings.Contains(p, "project-01") || !strings.Contains(p, "not reached") {
		t.Errorf("pane = %q, want project-01's home listed as not reached", p)
	}
	if foot := footer(m); !strings.Contains(foot, "esc") || !strings.Contains(foot, "back") {
		t.Errorf("footer = %q, want the result screen's keys", foot)
	}
}

// Up and Down on the result of a cancelled project shutdown of only its
// targets change nothing: the steps not reached stay the ones of the part
// that ran, not of another part.
func TestUpAndDownOnACancelledShutdownsResultKeepIt(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	raw := withNotes(projects[1]).Project
	raw.Targets = append(raw.Targets, revier.Target{Name: "docs", Key: "ctrl-shift-d", Runtime: &revier.Realization{
		Name: "docs:project-01", Launch: []string{"less"}, Match: revier.Match{Title: "^docs:project-01$"}}})
	projects[1] = core.PrepareProject(raw)
	rt.Add("notes:project-01", "kitty")
	rt.Add("docs:project-01", "kitty")
	first := newHeld()
	rt.OnClose = func(revier.TargetRef) { first.hold() }
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m = run(press(m, "alt+q"))
	m, _ = press(m, "up")
	m, cmd := press(m, "enter")
	answer, _ := walkInBackground(t, cmd)
	<-first.entered
	m, _ = send(m, ctrlC)
	close(first.release)
	m, _ = update(m, <-answer)
	result := pane(m)
	if !strings.Contains(result, "not reached") || strings.Contains(result, "home") {
		t.Fatalf("pane = %q, want a target not reached and no home", result)
	}

	for _, k := range []string{"up", "down"} {
		m, _ = press(m, k)
		if got := pane(m); got != result {
			t.Errorf("after %s the pane is %q, want it unchanged from %q", k, got, result)
		}
	}
}

// While a shutdown waits for what it closed to go, the title says to wait
// until it ends, the walk says how many it waits for, and the pane marks no
// step closed before the wait has found it gone. The result then says the
// shutdown is complete and safe to leave.
func TestAShutdownWaitingForWhatItClosedSaysSo(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	rt.Add("session:project-00", "kitty")
	m := fullShutdownPlanned(t, c, projects, emptyState(t))

	m, cmd := press(m, "enter")
	answer, wait := walkInBackground(t, cmd)
	// The recheck, the save, two steps before and after, and the wait.
	m = readReports(t, m, wait, 7)
	if sub := lines(m)[2]; !strings.Contains(sub, "Shutting down: wait until it ends") {
		t.Errorf("subtitle = %q, want it said to wait until the shutdown ends", sub)
	}
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "waiting for 2 to close") {
		t.Errorf("rows = %q, want the wait for both steps said", body)
	}
	p := pane(m)
	if !strings.Contains(p, "waiting for 2 to close") || strings.Contains(p, "to go") {
		t.Errorf("pane = %q, want the wait said and no step to go", p)
	}
	if strings.Contains(p, "closed") || !strings.Contains(p, "waiting") {
		t.Errorf("pane = %q, want both steps waited for and neither closed yet", p)
	}

	m, _ = update(m, <-answer)
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "Shutdown complete: closed 2 targets. It is safe to leave.") {
		t.Errorf("rows = %q, want the shutdown said complete", body)
	}
}

// A cancel during the last close stops nothing: the full shutdown stays on
// record, its result says nothing was left, and the surface quits as after
// one nobody cancelled.
func TestAShutdownCancelledDuringItsLastCloseQuitsAsAFullOne(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	rt.Add("session:project-00", "kitty")
	home := newHeld()
	rt.OnClose = func(ref revier.TargetRef) {
		if ref.Title == "session:project-01" {
			home.hold()
		}
	}
	root := emptyState(t)
	m := fullShutdownPlanned(t, c, projects, root)

	m, cmd := press(m, "enter")
	answer, wait := walkInBackground(t, cmd)
	<-home.entered
	// The recheck, the save, project-00 before and after, and project-01
	// begun.
	m = readReports(t, m, wait, 5)
	m, _ = send(m, ctrlC)
	close(home.release)
	m, quit := update(m, <-answer)

	if shutDownOnRecord(t, root) == nil {
		t.Error("a shutdown that walked every step was taken off the record")
	}
	if body := strings.Join(rows(m), "\n"); strings.Contains(body, "cancelled") || !strings.Contains(body, "revier quits") {
		t.Errorf("rows = %q, want no step left and the quit said", body)
	}
	if quit == nil {
		t.Error("the surface waits after a full shutdown that walked every step, want it to quit")
	}
}

// A cancel during the last close of a del stops nothing: the footer says no
// step was left, as after a close nobody cancelled.
func TestADelCancelledDuringItsLastCloseLeavesNoStep(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	workspace := newHeld()
	rt.OnClose = func(revier.TargetRef) { workspace.hold() }
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, cmd := press(m, "delete")
	m = run(m, cmd)

	m, _ = press(m, "up")
	m, cmd = press(m, "enter")
	answer, _ := walkInBackground(t, cmd)
	<-workspace.entered
	m, _ = send(m, ctrlC)
	close(workspace.release)
	m, _ = update(m, <-answer)

	if len(rt.Closed) != 1 {
		t.Errorf("runtime closed %v, want the workspace", rt.Closed)
	}
	if foot := footer(m); strings.Contains(foot, "cancelled") {
		t.Errorf("footer = %q, want no step said to be left", foot)
	}
}

// A step that did not close is said on the result's rows, and the footer
// keeps the result's keys.
func TestAShutdownStepThatDidNotCloseIsSaidOnTheResult(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	rt.CloseErr = errors.New("kitty refused")
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	// A project shutdown of project-01, all of it: it stays up to say what
	// came of it.
	m = run(press(m, "alt+q"))
	m = toFirstChoice(m)
	m = run(press(m, "enter"))

	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "0 targets closed · 1 failed") {
		t.Errorf("rows = %q, want the step that did not close said", body)
	}
	if foot := footer(m); !strings.Contains(foot, "esc") || !strings.Contains(foot, "back") || strings.Contains(foot, "did not close") {
		t.Errorf("footer = %q, want the result screen's keys and no error", foot)
	}
}

// While a restore runs, a target it opened and an agent it started carry no
// state: the survey they would be read from is older than the step.
func TestARestoreInProgressClaimsNoStateItHasNotRead(t *testing.T) {
	rt, _, c, projects := world(t, 3)
	root := emptyState(t)
	saved(t, root, "work", 10,
		session.Project{Name: "project-00", Targets: []session.Target{{Name: "home", Agents: []session.Agent{{Harness: "claude"}}}}},
		session.Project{Name: "project-01", Targets: []session.Target{{Name: "home"}}})
	last := newHeld()
	rt.OnOpen = holdOpenOf("session:project-01", last)
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	m, cmd := restoreConfirmed(t, m)
	answer, wait := walkInBackground(t, cmd)
	<-last.entered
	// project-00 before and after, and project-01 begun.
	m = readReports(t, m, wait, 3)
	p := pane(m)
	if !strings.Contains(p, "opened") || !strings.Contains(p, "claude") {
		t.Errorf("pane = %q, want home opened and its agent named", p)
	}
	if strings.Contains(p, "stopped") {
		t.Errorf("pane = %q, want no state read off the survey before the restore", p)
	}
	close(last.release)
	<-answer
}

// holdOpenOf holds the open of the instance named name, and passes every
// other open.
func holdOpenOf(name string, h *held) func(revier.Realization) {
	return func(r revier.Realization) {
		if r.Name == name {
			h.hold()
		}
	}
}
