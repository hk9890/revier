// Layer L2: an activation and a settle against a ledger in memory, with no
// surface driving either.
package core_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// An activation through the ledger writes the launch before the wait for its
// window, so a second press finds it and does not launch again, and lands
// where the window then is.
func TestActivateWaitingWritesTheLaunchThenTheLanding(t *testing.T) {
	shortBindWait(t)
	wm := hosttest.NewLateWindows("wm")
	l := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm, Ledger: l}
	p := prepared(t, project())

	if _, _, err := c.ActivateWaiting(context.Background(), p, "editor", nil); err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	if !l.State().Pending("revier", "editor", time.Now()) {
		t.Fatal("the launch is not on record after the wait ran out")
	}
	if _, _, err := c.ActivateWaiting(context.Background(), p, "editor", nil); err != nil {
		t.Fatalf("second ActivateWaiting: %v", err)
	}
	if len(wm.Opened) != 1 {
		t.Errorf("the editor was launched %d times, want once: the second press found the launch", len(wm.Opened))
	}
}

// A launch that replaces one still pending of another target says it set
// that one aside: its window is bound as a late launch's when it comes.
func TestALaunchOverAPendingOneOfAnotherTargetSaysItSetItAside(t *testing.T) {
	shortBindWait(t)
	logged := testenv.CaptureLog(t)
	l := &hosttest.FakeLedger{Stored: state.State{Launch: &state.Launch{Project: "other", Target: "editor", At: time.Now()}}}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.NewLateWindows("wm"), Ledger: l}

	if _, _, err := c.ActivateWaiting(t.Context(), prepared(t, project()), "editor", nil); err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	if !strings.Contains(logged.String(), `"msg":"claim: launch set aside","project":"other","target":"editor"`) ||
		!strings.Contains(logged.String(), `"by_project":"revier","by_target":"editor"`) {
		t.Errorf("log = %s, want other's editor launch set aside by revier's", logged.String())
	}
	if late := l.State().Late; len(late) != 1 || late[0].Project != "other" {
		t.Errorf("late = %+v, want other's editor", late)
	}
}

// An action's launch that another replaces is lost, and says so: no rule
// says which window is its.
func TestALaunchOverAPendingActionSaysItReplacedIt(t *testing.T) {
	shortBindWait(t)
	logged := testenv.CaptureLog(t)
	l := &hosttest.FakeLedger{Stored: state.State{Launch: &state.Launch{Project: "other", At: time.Now()}}}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.NewLateWindows("wm"), Ledger: l}

	if _, _, err := c.ActivateWaiting(t.Context(), prepared(t, project()), "editor", nil); err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	if !strings.Contains(logged.String(), `"msg":"claim: launch replaced","project":"other","target":""`) {
		t.Errorf("log = %s, want other's action launch replaced", logged.String())
	}
	if late := l.State().Late; len(late) != 0 {
		t.Errorf("late = %+v, want none", late)
	}
}

// A press reads the ledger as it is when the press is made, so it sees what
// another user of the ledger wrote since the core was built: here a launch
// by a second core on the same ledger, as a desktop key's process is to the
// surface.
func TestAnActivationSeesWhatASecondLedgerUserWrote(t *testing.T) {
	shortBindWait(t)
	l := &hosttest.FakeLedger{}
	wm := hosttest.NewLateWindows("wm")
	surface := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm, Ledger: l}
	key := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm, Ledger: l}
	p := prepared(t, project())

	if _, _, err := key.ActivateWaiting(context.Background(), p, "editor", nil); err != nil {
		t.Fatalf("the key's press: %v", err)
	}
	_, res, err := surface.ActivateWaiting(context.Background(), p, "editor", nil)
	if err != nil || !res.ComingUp {
		t.Fatalf("the surface's press = %+v, %v; want the editor still coming up", res, err)
	}
	if len(wm.Opened) != 1 {
		t.Errorf("the editor was launched %d times, want once", len(wm.Opened))
	}

	// A binding written by one is the other's too.
	editor := wm.AddInstance(revier.Instance{Title: "moved on", Class: "code"})
	l.Update(func(st *state.State) bool { st.Landed("revier", "editor", editor); return true })
	if _, res, err = surface.ActivateWaiting(context.Background(), p, "editor", nil); err != nil || res.Ref != editor {
		t.Errorf("the press after the landing = %+v, %v; want the bound window %v raised", res, err, editor)
	}
}

// A survey settles state in one write: a gone ref is pruned, the window that
// appeared after an action's launch is claimed, and a launch past its window
// expires. This is claim-on-appear with no surface: the core keeps the
// listing a window must be new since.
func TestSettlePrunesClaimsAndExpires(t *testing.T) {
	now := time.Now()
	wm := hosttest.New("wm")
	gone := revier.TargetRef{Host: "wm", ID: "99"}
	l := &hosttest.FakeLedger{Stored: state.State{Launch: &state.Launch{Project: "revier", At: now}}}
	l.Stored.Attach("revier", gone)
	settle := settling(t, &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm}, l, now)

	// Before the first listing nothing is new: no claim and no expiry. The
	// ref the listing lacks is pruned all the same.
	if st := settle(); st.Launch == nil || len(st.Attached["revier"]) != 0 {
		t.Fatalf("state after the first settle = %+v; want the launch kept and the gone ref pruned", st)
	}
	stray := wm.Add("Pull requests - Chromium", "chromium")
	st := settle()
	if refs := st.Attached["revier"]; len(refs) != 1 || refs[0] != stray {
		t.Errorf("attached = %v, want the stray window claimed", st.Attached)
	}
	if st.Launch != nil {
		t.Error("a claim must consume the launch")
	}
	if on := l.State(); len(on.Attached["revier"]) != 1 || on.Launch != nil {
		t.Errorf("the ledger holds %+v, want what Settle returned", on)
	}

	l = &hosttest.FakeLedger{Stored: state.State{Launch: &state.Launch{Project: "revier", At: now.Add(-state.ClaimWindow - time.Second)}}}
	settle = settling(t, &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.New("wm")}, l, now)
	if st := settle(); st.Launch == nil {
		t.Error("the first settle of a process expired a launch: with no previous listing nothing expires")
	}
	if st := settle(); st.Launch != nil {
		t.Errorf("launch = %+v, want the expired launch cleared", st.Launch)
	}
}

// A binding a survey drops is a line: a later open of its target otherwise
// has nothing that says why its window was not raised.
func TestSettleLogsTheBindingItDrops(t *testing.T) {
	logged := testenv.CaptureLog(t)
	gone := revier.TargetRef{Host: "wm", ID: "99"}
	l := &hosttest.FakeLedger{}
	l.Stored.Bind("revier", "editor", gone)
	settle := settling(t, &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.New("wm")}, l, time.Now())

	if st := settle(); len(st.Bound["revier"]) != 0 {
		t.Fatalf("bound = %v, want the gone window's binding dropped", st.Bound)
	}
	if !strings.Contains(logged.String(), `"msg":"binding dropped","project":"revier","target":"editor"`) {
		t.Errorf("log = %s, want the dropped binding of revier's editor", logged.String())
	}
}

// A ref written while a survey listed is to a window the listing may have
// missed: the settle of that survey keeps it.
func TestSettleKeepsARefWrittenSinceTheSurveyStarted(t *testing.T) {
	now := time.Now()
	l := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.New("wm"), Ledger: l}
	projects := []core.Project{prepared(t, project())}
	r := c.Survey(context.Background(), projects)
	late := revier.TargetRef{Host: "wm", ID: "7"}
	l.Update(func(st *state.State) bool { st.Bind("revier", "editor", late); return true })

	if st := c.Settle(r, projects, now); st.Bound["revier"]["editor"] != late {
		t.Errorf("bound = %v, want the ref written during the survey kept", st.Bound)
	}
}

// A state file of an older release can hold refs on a host no adapter provides
// any more. No survey lists that host, so the first settle drops them. A ref on
// a host that is only not here, as over ssh, stays.
func TestTheFirstSettleDropsTheRefsOfARetiredHost(t *testing.T) {
	retired, away := revier.TargetRef{Host: "old", ID: "1"}, revier.TargetRef{Host: "wm", ID: "2"}
	l := &hosttest.FakeLedger{}
	for _, ref := range []revier.TargetRef{retired, away} {
		l.Stored.Attach("revier", ref)
	}
	l.Stored.Bind("revier", "home", retired)
	l.Stored.Bind("revier", "editor", away)

	settling(t, &core.Core{Runtime: hosttest.NewRuntime("rt"), Retired: []string{"old"}}, l, time.Now())()

	st := l.State()
	if got := st.Attached["revier"]; !slices.Equal(got, []revier.TargetRef{away}) {
		t.Errorf("attached = %v, want only %v", got, away)
	}
	if got := st.Bound["revier"]; len(got) != 1 || got["editor"] != away {
		t.Errorf("bound = %v, want only the editor on %v", got, away)
	}
}

// A launch stamped after the settle's clock was read was written since, by a
// press in another process. It is not past its window: the settle keeps it,
// or the next press would launch the target a second time.
func TestSettleKeepsALaunchWrittenSinceItsClockWasRead(t *testing.T) {
	now := time.Now()
	l := &hosttest.FakeLedger{}
	settle := settling(t, &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.New("wm")}, l, now)
	settle()
	l.Update(func(st *state.State) bool {
		st.Launched("revier", "editor", "", now.Add(time.Millisecond))
		return true
	})

	if st := settle(); !st.Pending("revier", "editor", now.Add(time.Second)) {
		t.Errorf("launch = %+v, want the launch written since the clock was read kept", st.Launch)
	}
}

// A window claimed for an action's launch is attached with the terminal
// inside it, exactly as `revier attach` records one, so the agent a launched
// terminal holds is surveyed from the moment it is claimed.
func TestSettleClaimsTheTerminalWithTheWindow(t *testing.T) {
	now := time.Now()
	rt := hosttest.NewRuntime("rt")
	rt.SetCapabilities(revier.Capabilities{OSWindows: true})
	wm := hosttest.New("wm")
	l := &hosttest.FakeLedger{Stored: state.State{Launch: &state.Launch{Project: "revier", At: now}}}
	settle := settling(t, &core.Core{Runtime: rt, View: rt, Window: wm}, l, now)
	settle()

	term := rt.AddInstance(revier.Instance{Title: "scratch", Class: "kitty", PID: 4242})
	window := wm.AddInstance(revier.Instance{Title: "scratch", Class: "kitty", PID: 4242})

	want := []revier.TargetRef{window, term}
	if st := settle(); !slices.Equal(st.Attached["revier"], want) {
		t.Errorf("attached = %v, want %v", st.Attached["revier"], want)
	}
}

// An open ends the full shutdown on record, so the next surface does not
// offer a restore over what the user opened since. A
// survey and its settle open nothing, and leave it.
func TestAnOpenEndsTheShutdownOnRecordAndASettleDoesNot(t *testing.T) {
	shortBindWait(t)
	l := &hosttest.FakeLedger{}
	l.Stored.MarkShutDown(time.Now(), "s1")
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.NewLateWindows("wm")}
	settle := settling(t, c, l, time.Now())

	settle()
	if st := settle(); st.ShutDown == nil {
		t.Fatal("a settle ended the shutdown on record, want it kept")
	}
	if _, _, err := c.ActivateWaiting(context.Background(), prepared(t, project()), "editor", nil); err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	if st := l.State(); st.ShutDown != nil {
		t.Errorf("shutdown on record = %+v after an open, want none", st.ShutDown)
	}
}

// A press that raises a window a shutdown left open opens nothing, so the
// shutdown stays on record and the next start still offers the restore
// (decisions/0214).
func TestARaiseOfAWindowTheShutdownLeftKeepsItOnRecord(t *testing.T) {
	l := &hosttest.FakeLedger{}
	l.Stored.MarkShutDown(time.Now(), "s1")
	wm := hosttest.New("wm")
	wm.Add("revier - code", "code")
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm, Ledger: l}

	if _, res, err := c.ActivateWaiting(t.Context(), prepared(t, project()), "editor", nil); err != nil || res.Launched {
		t.Fatalf("ActivateWaiting = %+v, %v; want the open editor raised", res, err)
	}
	if st := l.State(); st.ShutDown == nil || st.Bound["revier"]["editor"].IsZero() {
		t.Errorf("state = %+v, want the shutdown kept and the editor bound", st)
	}
}
