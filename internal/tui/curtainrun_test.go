package tui_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/curtain"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// watcher is a curtain's end of the socket: every state it was sent, and
// whether the socket ended.
type watcher struct {
	client *curtain.Client
	mu     sync.Mutex
	states []curtain.State
	ended  bool
}

func watch(t *testing.T, path string) *watcher {
	t.Helper()
	c, err := curtain.Dial(path)
	if err != nil {
		t.Errorf("dial the curtain's socket: %v", err)
		return &watcher{ended: true}
	}
	t.Cleanup(c.Close)
	w := &watcher{client: c}
	go func() {
		for st := range c.States() {
			w.mu.Lock()
			w.states = append(w.states, st)
			w.mu.Unlock()
		}
		w.mu.Lock()
		w.ended = true
		w.mu.Unlock()
	}()
	return w
}

// last is the latest state, and whether the socket has ended.
func (w *watcher) last() (curtain.State, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.states) == 0 {
		return curtain.State{}, w.ended
	}
	return w.states[len(w.states)-1], w.ended
}

// waitFor waits until a state the curtain was sent holds cond.
func (w *watcher) waitFor(t *testing.T, what string, cond func(curtain.State) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st, _ := w.last(); cond(st) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("waited 5s for a curtain state with %s", what)
}

// curtained is a world whose window host has two monitors, the primary one
// second, and a popup window to raise; and the channel the curtains of
// underCurtain come on, the primary one first.
func curtained(t *testing.T, n int) (*hosttest.FakeRuntime, *hosttest.Fake, *core.Core, []core.Project, chan *watcher) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", testenv.SocketDir(t))
	rt, wm, c, projects := world(t, n)
	wm.MonitorList = []revier.Monitor{{Index: 0}, {Index: 1, Primary: true}}
	wm.Add("revier", core.PopupClass)
	return rt, wm, c, projects, make(chan *watcher, 8)
}

// underCurtain is the popup's surface with a curtain's launch that connects
// to the socket at once, as a curtain's program does, and hands the curtain
// on.
func underCurtain(t *testing.T, m tui.Model, curtains chan<- *watcher) tui.Model {
	tui.CurtainDrawWait(t, 0)
	return m.WithPopup().WithCurtainLift(50 * time.Millisecond).WithCurtain(func(_ revier.Monitor, socket string, main bool) []string {
		curtains <- watch(t, socket)
		return []string{"curtain", socket}
	})
}

// mainOf is the first curtain launched, the primary monitor's. It runs on the
// walk's goroutine too, so it fails the test without stopping it.
func mainOf(t *testing.T, curtains <-chan *watcher) *watcher {
	t.Helper()
	select {
	case w := <-curtains:
		return w
	case <-time.After(5 * time.Second):
		t.Error("no curtain was launched")
		return &watcher{ended: true}
	}
}

// curtainRefs are the curtain windows the host lists, and whether each is
// minimized.
func curtainRefs(t *testing.T, wm *hosttest.Fake) map[string]bool {
	t.Helper()
	windows, err := wm.Instances(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, w := range windows {
		if w.Class == core.CurtainClass {
			out[w.Ref.ID] = w.Minimized
		}
	}
	return out
}

func covered(ops []string) int {
	n := 0
	for _, op := range ops {
		if strings.HasPrefix(op, "cover ") {
			n++
		}
	}
	return n
}

// A full shutdown from the popup covers every monitor before its first close,
// sends each step to the curtains, and lifts them once it went well.
func TestAFullShutdownFromThePopupRunsUnderACurtain(t *testing.T) {
	rt, wm, c, projects, curtains := curtained(t, 2)
	coversAtClose := -1
	l, dialed := fullShutdownUnder(t, rt, c, projects, curtains, func(w *watcher) {
		coversAtClose = covered(wm.Ops())
		w.waitFor(t, "the close running", func(st curtain.State) bool {
			return st.Mode == "shutdown" && slices.ContainsFunc(st.Rows, func(r curtain.Row) bool {
				return r.Project == "project-01" && r.Label == "home" && r.State == curtain.RowRunning
			})
		})
	})
	l.until("the shutdown's result", func(m tui.Model) bool { return strings.Contains(strings.Join(rows(m), "\n"), "Shutdown complete") })

	seen := dialed()
	if seen == nil {
		t.Fatal("the shutdown closed nothing")
	}
	if coversAtClose != 2 {
		t.Errorf("covers at the first close = %d, want both monitors covered before it", coversAtClose)
	}
	seen.waitFor(t, "the end", func(st curtain.State) bool { return st.End != nil })
	l.until("the curtains lifted", func(tui.Model) bool { _, ended := seen.last(); return ended })
	if st, _ := seen.last(); !st.End.OK || st.End.Title != "Shutdown done" || st.N != st.Of {
		t.Errorf("last state = %+v, end %+v; want a shutdown done with every step walked", st, st.End)
	}
}

// restoreUnder starts the restore of the newest session from the sessions
// screen of a popup under a curtain.
func restoreUnder(t *testing.T, c *core.Core, projects []core.Project, root string, curtains chan *watcher) *loop {
	t.Helper()
	m := underCurtain(t, resize(refreshed(t, c, projects, root), 150, 30), curtains)
	m, _ = press(m, "alt+s")
	m, cmd := restoreConfirmed(t, m)
	return loopOf(t, m, cmd)
}

// restoring reports a surface whose restore still runs.
func restoring(m tui.Model) bool { return m.Walking() }

// A restore from the popup opens under the curtains, gives the main curtain
// the keyboard back once the walk is done, raises the popup, and lifts them.
func TestARestoreFromThePopupRunsUnderACurtainAndRaisesThePopupAfter(t *testing.T) {
	rt, wm, c, projects, curtains := curtained(t, 3)
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"), homeOf("project-01"))
	var seen *watcher
	rt.OnOpen = func(revier.Realization) {
		if seen == nil {
			seen = mainOf(t, curtains)
		}
	}

	l := restoreUnder(t, c, projects, root, curtains)
	l.until("the restore's end", func(m tui.Model) bool { return !restoring(m) })
	l.until("the curtains lifted", func(tui.Model) bool { _, ended := seen.last(); return ended })
	l.until("the popup raised", func(tui.Model) bool {
		ops := wm.Ops()
		return len(ops) > 0 && ops[len(ops)-1] == "focus 1"
	})

	st, _ := seen.last()
	if st.End == nil || !st.End.OK || st.End.Title != "Restore done" || st.End.Summary != "2 opened" {
		t.Errorf("end = %+v, want a restore done with 2 opened", st.End)
	}
	if len(st.Rows) != 2 || st.Rows[0].Label != "home" || st.Rows[0].State != curtain.RowDone {
		t.Errorf("rows = %+v, want both homes done", st.Rows)
	}
	main := ""
	for id := range curtainRefs(t, wm) {
		if covers := wm.Ops(); slices.Contains(covers, "cover "+id+" 1") {
			main = id
		}
	}
	focuses := 0
	for _, op := range wm.Ops() {
		if op == "focus "+main {
			focuses++
		}
	}
	if main == "" || focuses != 2 {
		t.Errorf("window calls = %q, want the main curtain focused at the open and again after the walk", wm.Ops())
	}
}

// raisedUnder is a window host that tells, at each raise of the popup, whether
// the curtain's socket had ended.
type raisedUnder struct {
	*hosttest.Fake
	popup string
	ended func() bool
	mu    sync.Mutex
	after []bool
}

func (h *raisedUnder) Focus(ctx context.Context, ref revier.TargetRef) error {
	if ref.ID == h.popup {
		// Time for the curtain to see its socket end, where it did.
		time.Sleep(50 * time.Millisecond)
		h.mu.Lock()
		h.after = append(h.after, h.ended())
		h.mu.Unlock()
	}
	return h.Fake.Focus(ctx, ref)
}

func (h *raisedUnder) raises() []bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.after)
}

// A restore that went well raises the popup once, while the curtain still
// covers the screen: the popup's window holds the picture it drew before the
// restore, and showed it until it drew again.
func TestARestoreRaisesThePopupUnderTheCurtain(t *testing.T) {
	rt, wm, c, projects, curtains := curtained(t, 3)
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"))
	var seen *watcher
	rt.OnOpen = func(revier.Realization) { seen = mainOf(t, curtains) }
	host := &raisedUnder{Fake: wm, popup: "1", ended: func() bool { _, ended := seen.last(); return ended }}
	c.Window = host

	l := restoreUnder(t, c, projects, root, curtains)
	l.until("the curtains lifted", func(m tui.Model) bool {
		if restoring(m) {
			return false
		}
		_, ended := seen.last()
		return ended
	})
	l.until("the popup raised", func(tui.Model) bool { return len(host.raises()) > 0 })
	if got := host.raises(); !slices.Equal(got, []bool{false}) {
		t.Errorf("curtain gone at each raise = %v, want one raise, under the curtain", got)
	}
}

// The popup is raised, and the curtain lifts, only once a survey that started
// after the restore is on the popup: its first picture otherwise says that the
// projects are stopped.
func TestThePopupIsRaisedOnceItShowsWhatTheRestoreOpened(t *testing.T) {
	rt, wm, c, projects, curtains := curtained(t, 3)
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"))
	var seen *watcher
	rt.OnOpen = func(revier.Realization) { seen = mainOf(t, curtains) }

	l := restoreUnder(t, c, projects, root, curtains)
	tui.CurtainDrawWait(t, time.Minute)
	release := make(chan struct{})
	heldSurveys(rt, wm, release)
	l.until("the restore's end", func(m tui.Model) bool { return !restoring(m) })
	start := time.Now()
	l.until("a raise with no survey", func(tui.Model) bool { return time.Since(start) > 300*time.Millisecond })
	if _, ended := seen.last(); ended || slices.Contains(wm.Ops(), "focus 1") {
		t.Fatalf("curtain gone %v, window calls %q; want no raise before the popup shows the restore", ended, wm.Ops())
	}
	close(release)
	l.until("the popup raised", func(m tui.Model) bool {
		if !slices.Contains(wm.Ops(), "focus 1") {
			return false
		}
		if pane := pane(m); !strings.Contains(pane, "running") {
			t.Errorf("pane = %q at the raise, want project-00 running", pane)
		}
		return true
	})
	l.until("the curtains lifted", func(tui.Model) bool { _, ended := seen.last(); return ended })
}

// The popup draws nothing while its walk runs under a curtain, so the picture its
// window hid with says nothing false when it is raised. With no curtain up it
// draws the walk.
func TestThePopupDrawsNoWalkUnderACurtain(t *testing.T) {
	for _, fails := range []bool{false, true} {
		rt, wm, c, projects, curtains := curtained(t, 2)
		if fails {
			wm.MonitorsErr = errors.New("wctl: not running")
		}
		root := t.TempDir()
		saved(t, root, "", 10, homeOf("project-00"))
		release := make(chan struct{})
		opening := make(chan struct{})
		rt.OnOpen = func(revier.Realization) { close(opening); <-release }
		l := restoreUnder(t, c, projects, root, curtains)
		l.until("the open", func(tui.Model) bool {
			select {
			case <-opening:
				return true
			default:
				return false
			}
		})
		if drawn := strings.TrimSpace(screen(l.m)) != ""; drawn != fails {
			t.Errorf("curtain fails %v: screen = %q", fails, screen(l.m))
		}
		close(release)
		l.until("the project list", func(m tui.Model) bool { return !restoring(m) && strings.Contains(screen(m), "project-00") })
	}
}

// Once the user put the curtain away, the popup draws the walk: it can be raised
// then, and an empty window says nothing.
func TestThePopupDrawsTheWalkOnceTheCurtainIsHidden(t *testing.T) {
	rt, _, c, projects, curtains := curtained(t, 2)
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"))
	var seen *watcher
	release := make(chan struct{})
	rt.OnOpen = func(revier.Realization) {
		seen = mainOf(t, curtains)
		if err := seen.client.Send(curtain.Hide); err != nil {
			t.Error(err)
		}
		<-release
	}
	l := restoreUnder(t, c, projects, root, curtains)
	l.until("the walk drawn", func(m tui.Model) bool { return restoring(m) && strings.Contains(screen(m), "Restoring") })
	close(release)
	l.until("the project list", func(m tui.Model) bool { return !restoring(m) && strings.Contains(screen(m), "filter projects") })
}

// While the runtime does not answer the survey of a restore, the curtain says that
// it surveys, and counts no steps: there is no plan yet.
func TestTheCurtainOfARestoreSaysItSurveysBeforeThePlan(t *testing.T) {
	rt, _, c, projects, curtains := curtained(t, 2)
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"))
	var first curtain.State
	var once sync.Once
	rt.OnInstances = func() {
		if len(curtains) == 0 {
			return // a survey of the surface before the restore
		}
		once.Do(func() {
			w := mainOf(t, curtains)
			w.waitFor(t, "a line", func(st curtain.State) bool { return st.Line != "" })
			first, _ = w.last()
		})
	}
	l := restoreUnder(t, c, projects, root, curtains)
	l.until("the project list", func(m tui.Model) bool { return !restoring(m) && strings.Contains(screen(m), "filter projects") })
	if first.Line != "surveying what is open now" || first.Of != 0 {
		t.Errorf("state before the survey = %+v, want the survey named and no steps", first)
	}
}

// heldSurveys makes each survey after the walk wait for release: the walk gives
// the main curtain the keyboard back at its end, so every listing of the runtime
// from then on is a survey's.
func heldSurveys(rt *hosttest.FakeRuntime, wm *hosttest.Fake, release <-chan struct{}) {
	rt.OnInstances = func() {
		focuses := 0
		for _, op := range wm.Ops() {
			if strings.HasPrefix(op, "focus ") {
				focuses++
			}
		}
		if focuses > 1 {
			<-release
		}
	}
}

// The popup draws again once the curtain lifted, also where no survey came in
// time.
func TestThePopupDrawsAgainWithNoSurveyInTime(t *testing.T) {
	rt, wm, c, projects, curtains := curtained(t, 2)
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"))
	var seen *watcher
	rt.OnOpen = func(revier.Realization) { seen = mainOf(t, curtains) }
	release := make(chan struct{})
	heldSurveys(rt, wm, release)
	defer close(release)
	l := restoreUnder(t, c, projects, root, curtains)
	l.until("the restore's end", func(m tui.Model) bool { return !restoring(m) })
	if s := strings.TrimSpace(screen(l.m)); s != "" {
		t.Errorf("screen before the survey = %q, want nothing", s)
	}
	l.until("the project list after the lift", func(m tui.Model) bool {
		_, ended := seen.last()
		return ended && strings.Contains(screen(m), "filter projects")
	})
}

// A popup that gets the focus while the curtain is up is in sight, and draws the
// walk. Once the curtain has the focus again, the popup draws nothing. An Esc on
// the curtain puts it away.
func TestThePopupDrawsTheWalkWhileItHasTheFocus(t *testing.T) {
	rt, wm, c, projects, curtains := curtained(t, 2)
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"))
	release := make(chan struct{})
	seen := make(chan *watcher, 1)
	rt.OnOpen = func(revier.Realization) { seen <- mainOf(t, curtains); <-release }
	l := restoreUnder(t, c, projects, root, curtains)
	defer close(release)
	var w *watcher
	l.until("the curtain", func(tui.Model) bool {
		select {
		case w = <-seen:
		default:
		}
		return w != nil
	})
	drawn := func() bool { return strings.TrimSpace(screen(l.m)) != "" }
	for _, step := range []struct {
		msg   tea.Msg
		drawn bool
	}{{tea.FocusMsg{}, true}, {tea.BlurMsg{}, false}} {
		l.m, _ = update(l.m, step.msg)
		if drawn() != step.drawn {
			t.Errorf("after %T: drawn %v, want %v", step.msg, drawn(), step.drawn)
		}
	}
	// Esc on the curtain, a click on another window, and the popup's key, which
	// gives the main curtain the focus again.
	if err := w.client.Send(curtain.Hide); err != nil {
		t.Fatal(err)
	}
	l.until("the walk after a hide", func(tui.Model) bool { return drawn() })
	l.until("the curtains hidden", func(tui.Model) bool {
		return !slices.Contains(slices.Collect(maps.Values(curtainRefs(t, wm))), false)
	})
	l.m, _ = update(l.m, tea.FocusMsg{})
	l.m, _ = update(l.m, tea.BlurMsg{})
	if !drawn() {
		t.Error("a blur while the curtain is away left the popup empty")
	}
	if err := w.client.Send(curtain.Shown); err != nil {
		t.Fatal(err)
	}
	l.until("nothing under the curtain that is back", func(tui.Model) bool { return !drawn() })
}

// slowRaise is a window host whose raise of the popup hangs until release.
type slowRaise struct {
	*hosttest.Fake
	release chan struct{}
}

func (h slowRaise) Focus(ctx context.Context, ref revier.TargetRef) error {
	if ref.ID == "1" {
		<-h.release
	}
	return h.Fake.Focus(ctx, ref)
}

// A window host that hangs on the raise does not keep the curtain over the
// screen: a curtain of a restore that went well takes no key.
func TestARaiseThatHangsDoesNotHoldTheCurtain(t *testing.T) {
	rt, wm, c, projects, curtains := curtained(t, 2)
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"))
	var seen *watcher
	rt.OnOpen = func(revier.Realization) { seen = mainOf(t, curtains) }
	host := slowRaise{Fake: wm, release: make(chan struct{})}
	defer close(host.release)
	c.Window = host
	l := restoreUnder(t, c, projects, root, curtains)
	l.until("the curtains lifted", func(m tui.Model) bool {
		if restoring(m) {
			return false
		}
		_, ended := seen.last()
		return ended
	})
}

// A restore with a target that fails keeps the curtains up with the summary,
// brings them back over everything, and raises the popup only once the user
// closed the summary.
func TestACurtainStaysOverARestoreThatFailedUntilItIsClosed(t *testing.T) {
	rt, wm, c, projects, curtains := curtained(t, 2)
	rt.OpenErr = errors.New("kitty refused")
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"))
	var seen *watcher
	rt.OnOpen = func(revier.Realization) { seen = mainOf(t, curtains) }

	l := restoreUnder(t, c, projects, root, curtains)
	l.until("the restore's end", func(m tui.Model) bool { return !restoring(m) })
	seen.waitFor(t, "the summary", func(st curtain.State) bool { return st.End != nil })
	st, ended := seen.last()
	if ended || st.End.OK || st.End.Title != "Restore finished with problems" || st.End.Summary != "0 opened · 1 failed" {
		t.Errorf("end = %+v, ended %v; want the summary of a failed step, and the curtains up", st.End, ended)
	}
	if len(st.Rows) != 1 || st.Rows[0].State != curtain.RowFailed || st.Rows[0].Note != "kitty refused" {
		t.Errorf("rows = %+v, want the failed step with why", st.Rows)
	}
	l.until("the curtains shown again", func(tui.Model) bool {
		ops := wm.Ops()
		return len(ops) > 0 && strings.HasPrefix(ops[len(ops)-1], "above ") && strings.HasSuffix(ops[len(ops)-1], " on")
	})
	if ops := wm.Ops(); slices.Contains(ops, "focus 1") {
		t.Errorf("window calls = %q, want no raise of the popup under the summary", ops)
	}

	if err := seen.client.Send(curtain.Close); err != nil {
		t.Fatal(err)
	}
	l.until("the curtains closed", func(tui.Model) bool { _, ended := seen.last(); return ended })
	l.until("the popup raised", func(tui.Model) bool { return slices.Contains(wm.Ops(), "focus 1") })
}

// A cancel on the curtain is the first ctrl+c: the walk stops after the step
// that runs, the curtain says so, and its summary stays.
func TestACancelOnTheCurtainCancelsTheWalk(t *testing.T) {
	rt, _, c, projects, curtains := curtained(t, 3)
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"), homeOf("project-01"))
	var seen *watcher
	rt.OnOpen = func(revier.Realization) {
		if seen != nil {
			return
		}
		seen = mainOf(t, curtains)
		if err := seen.client.Send(curtain.Cancel); err != nil {
			t.Error(err)
		}
		seen.waitFor(t, "the cancel taken", func(st curtain.State) bool { return st.Cancelling })
	}

	l := restoreUnder(t, c, projects, root, curtains)
	l.until("the restore's end", func(m tui.Model) bool { return !restoring(m) })
	seen.waitFor(t, "the summary", func(st curtain.State) bool { return st.End != nil })
	st, ended := seen.last()
	if ended || st.End.Title != "Restore cancelled" || st.End.Summary != "1 opened · 1 not reached" {
		t.Errorf("end = %+v, ended %v; want the cancel's summary, and the curtains up", st.End, ended)
	}
	if foot := footer(l.m); !strings.Contains(foot, "cancelled: 1 target not reached") {
		t.Errorf("footer = %q, want the surface's own word on the cancel", foot)
	}
}

// Esc on the curtain hides every curtain and leaves the walk running.
func TestAHideOnTheCurtainHidesThemAndTheWalkGoesOn(t *testing.T) {
	rt, wm, c, projects, curtains := curtained(t, 2)
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"))
	var seen *watcher
	rt.OnOpen = func(revier.Realization) {
		seen = mainOf(t, curtains)
		if err := seen.client.Send(curtain.Hide); err != nil {
			t.Error(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			refs := curtainRefs(t, wm)
			if len(refs) == 2 && !slices.Contains(slices.Collect(maps.Values(refs)), false) {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Error("the curtains were not hidden while the walk ran")
	}

	l := restoreUnder(t, c, projects, root, curtains)
	l.until("the restore's end", func(m tui.Model) bool { return !restoring(m) })
	l.until("the curtains lifted", func(tui.Model) bool { _, ended := seen.last(); return ended })
	if foot := footer(l.m); l.quit || faulted(foot) {
		t.Errorf("quit %v, footer %q; want the restore done and the surface up", l.quit, foot)
	}
}

// faulted reports a footer that says a walk did not go well.
func faulted(foot string) bool {
	return strings.Contains(foot, "failed") || strings.Contains(foot, "cancelled") || strings.Contains(foot, "did not open")
}

// A popup with no curtain's launch opens no curtain.
func TestARestoreWithoutACurtainOpensNone(t *testing.T) {
	_, wm, c, projects, _ := curtained(t, 2)
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"))
	m := resize(refreshed(t, c, projects, root), 150, 30).WithPopup()
	m, _ = press(m, "alt+s")
	m, cmd := restoreConfirmed(t, m)
	m = run(m, cmd)

	if restoring(m) || len(curtainRefs(t, wm)) != 0 || covered(wm.Ops()) != 0 {
		t.Errorf("window calls = %q, want the restore done and no curtain", wm.Ops())
	}
}

// A curtain that does not open costs the restore nothing: it runs without
// one and raises the popup at its end.
func TestACurtainThatFailsToOpenDoesNotFailTheRestore(t *testing.T) {
	_, wm, c, projects, curtains := curtained(t, 2)
	wm.MonitorsErr = errors.New("wctl: not running")
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"))

	l := restoreUnder(t, c, projects, root, curtains)
	l.until("the restore's end", func(m tui.Model) bool { return !restoring(m) })
	l.until("the popup raised", func(tui.Model) bool { return slices.Contains(wm.Ops(), "focus 1") })
	if foot := footer(l.m); faulted(foot) || len(curtains) != 0 {
		t.Errorf("footer %q, curtains launched %d; want a restore with no curtain and no error", foot, len(curtains))
	}
}

// fullShutdownUnder starts a full shutdown from the popup under a curtain.
// The first close dials the curtain and hands it to first; seen is the
// curtain once it was dialed, nil before.
func fullShutdownUnder(t *testing.T, rt *hosttest.FakeRuntime, c *core.Core, projects []core.Project, curtains chan *watcher, first func(*watcher)) (l *loop, seen func() *watcher) {
	t.Helper()
	root := emptyState(t)
	m := underCurtain(t, resize(refreshed(t, c, projects, root), 150, 30), curtains)
	m, _ = press(m, "alt+s")
	m, cmd := press(m, "alt+q")
	m = run(m, cmd)
	var mu sync.Mutex
	var dialed *watcher
	rt.OnClose = func(revier.TargetRef) {
		mu.Lock()
		if dialed != nil {
			mu.Unlock()
			return
		}
		dialed = mainOf(t, curtains)
		w := dialed
		mu.Unlock()
		first(w)
	}
	// The plan ends world's busy agent, so its cursor starts on Cancel.
	m, _ = press(m, "up")
	m, cmd = press(m, "enter")
	return loopOf(t, m, cmd), func() *watcher {
		mu.Lock()
		defer mu.Unlock()
		return dialed
	}
}

// summarized waits for the curtain's end and returns it.
func summarized(l *loop, seen func() *watcher) (*watcher, curtain.End) {
	l.t.Helper()
	var end curtain.End
	l.until("the curtain's summary", func(tui.Model) bool {
		w := seen()
		if w == nil {
			return false
		}
		st, _ := w.last()
		if st.End != nil {
			end = *st.End
		}
		return st.End != nil
	})
	return seen(), end
}

// A full shutdown whose close failed keeps its summary up until the user closes
// it, and then the popup comes back with its result: something still runs, so
// there is a popup to keep.
func TestAFullShutdownWithProblemsRaisesThePopupOnceItsSummaryIsClosed(t *testing.T) {
	rt, wm, c, projects, curtains := curtained(t, 2)
	rt.CloseErr = errors.New("kitty refused")
	l, seen := fullShutdownUnder(t, rt, c, projects, curtains, func(*watcher) {})
	w, end := summarized(l, seen)
	if end.OK || end.Title != "Shutdown finished with problems" {
		t.Fatalf("end = %+v, want a shutdown with problems", end)
	}
	start := time.Now()
	l.until("a quit that does not wait for the summary", func(tui.Model) bool { return time.Since(start) > 100*time.Millisecond })
	if _, ended := w.last(); l.quit || ended {
		t.Fatalf("quit %v, curtains ended %v; want both held by the summary", l.quit, ended)
	}

	if err := w.client.Send(curtain.Close); err != nil {
		t.Fatal(err)
	}
	l.until("the popup raised", func(tui.Model) bool { return slices.Contains(wm.Ops(), "focus 1") })
	if sub := lines(l.m)[2]; l.quit || !strings.Contains(sub, "Shutdown finished with problems") {
		t.Errorf("quit %v, subtitle %q; want the popup kept on the result", l.quit, sub)
	}
}

// A full shutdown cancelled on the curtain keeps the popup: once the user
// closed the summary, the popup comes back from under the curtains' focus to
// show its own result.
func TestACancelledFullShutdownRaisesThePopupOnceItsSummaryIsClosed(t *testing.T) {
	rt, wm, c, projects, curtains := curtained(t, 3)
	rt.Add("session:project-00", "kitty", revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "claude"})
	l, seen := fullShutdownUnder(t, rt, c, projects, curtains, func(w *watcher) {
		if err := w.client.Send(curtain.Cancel); err != nil {
			t.Error(err)
		}
		w.waitFor(t, "the cancel taken", func(st curtain.State) bool { return st.Cancelling })
	})
	w, end := summarized(l, seen)
	if end.Title != "Shutdown cancelled" {
		t.Fatalf("end = %+v, want the cancel's", end)
	}
	if ops := wm.Ops(); slices.Contains(ops, "focus 1") {
		t.Errorf("window calls = %q, want no raise of the popup under the summary", ops)
	}

	if err := w.client.Send(curtain.Close); err != nil {
		t.Fatal(err)
	}
	l.until("the popup raised", func(tui.Model) bool { return slices.Contains(wm.Ops(), "focus 1") })
	if l.quit {
		t.Error("the popup quit after a cancelled shutdown, want it kept")
	}
}

// Curtains that all went some other way than the summary's Close, closed by
// the window manager or crashed, end their run: the popup comes back, and
// the socket is free for the next walk.
func TestCurtainsThatAllWentEndTheirRun(t *testing.T) {
	rt, wm, c, projects, curtains := curtained(t, 2)
	rt.OpenErr = errors.New("kitty refused")
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"))
	var seen *watcher
	rt.OnOpen = func(revier.Realization) { seen = mainOf(t, curtains) }

	l := restoreUnder(t, c, projects, root, curtains)
	l.until("the restore's end", func(m tui.Model) bool { return !restoring(m) })
	seen.waitFor(t, "the summary", func(st curtain.State) bool { return st.End != nil })
	seen.client.Close()
	for len(curtains) > 0 {
		(<-curtains).client.Close()
	}
	l.until("the popup raised", func(tui.Model) bool { return slices.Contains(wm.Ops(), "focus 1") })
	next, err := curtain.Listen()
	if err != nil {
		t.Fatalf("Listen after the curtains went: %v, want the socket free", err)
	}
	next.Close()
}

// Curtains whose program never connected cannot say they went: the walk runs
// without them and closes their socket at once. A walk that failed then has
// no summary to wait on: the popup comes back, and the socket is free for the
// next walk.
func TestCurtainsThatNeverConnectedLeaveTheWalkWithoutThem(t *testing.T) {
	tui.ShortCurtainOpen(t, 50*time.Millisecond)
	rt, wm, c, projects, _ := curtained(t, 2)
	rt.OpenErr = errors.New("kitty refused")
	root := t.TempDir()
	saved(t, root, "", 10, homeOf("project-00"))
	m := resize(refreshed(t, c, projects, root), 150, 30).WithPopup().WithCurtain(func(_ revier.Monitor, socket string, _ bool) []string {
		return []string{"curtain", socket}
	})
	m, _ = press(m, "alt+s")
	m, cmd := restoreConfirmed(t, m)
	l := loopOf(t, m, cmd)
	l.until("the restore's end", func(m tui.Model) bool { return !restoring(m) })
	l.until("the popup raised", func(tui.Model) bool { return slices.Contains(wm.Ops(), "focus 1") })
	next, err := curtain.Listen()
	if err != nil {
		t.Fatalf("Listen after the walk: %v, want the socket free", err)
	}
	next.Close()
}

// A full shutdown whose host keeps a step listed after its close ends with
// that step's row still open on the curtain, as the summary counts it: the
// close reports the step done before the wait finds it listed.
func TestAFullShutdownMarksAStepStillOpenOnTheCurtain(t *testing.T) {
	rt, _, c, projects, curtains := curtained(t, 2)
	instances, err := rt.Instances(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rt.Refuses = map[string]bool{instances[0].Ref.ID: true}
	l, seen := fullShutdownUnder(t, rt, c, projects, curtains, func(*watcher) {})
	w, end := summarized(l, seen)
	if end.OK || end.Summary != "0 targets closed · 1 still open" {
		t.Fatalf("end = %+v, want the step still open", end)
	}
	st, _ := w.last()
	open := slices.IndexFunc(st.Rows, func(r curtain.Row) bool { return r.State == curtain.RowSkipped && r.Note == "still open" })
	if len(st.Rows) != 1 || open != 0 {
		t.Errorf("rows = %+v, want the step left listed still open", st.Rows)
	}
}

// The second ctrl+c on the curtain quits the surface, and the quit closes
// the curtains' socket first: no socket file outlives the surface.
func TestAQuitFromTheCurtainRemovesItsSocket(t *testing.T) {
	rt, _, c, projects, curtains := curtained(t, 2)
	l, _ := fullShutdownUnder(t, rt, c, projects, curtains, func(w *watcher) {
		if err := w.client.Send(curtain.Cancel); err != nil {
			t.Error(err)
		}
		w.waitFor(t, "the cancel taken", func(st curtain.State) bool { return st.Cancelling })
		if err := w.client.Send(curtain.Quit); err != nil {
			t.Error(err)
		}
	})
	l.until("the popup quit", func(tui.Model) bool { return l.quit })
	path, err := curtain.Path()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat %s = %v, want the socket removed", path, err)
	}
}

// loop runs a model as a bubbletea program does: each command in a goroutine
// of its own, and each message it answers fed to Update in turn. A walk under
// a curtain waits on the curtain's socket beside the walk, which the batch
// helpers, running a batch in order, would wait on forever.
type loop struct {
	t        *testing.T
	m        tui.Model
	msgs     chan tea.Msg
	done     chan struct{}
	inFlight sync.WaitGroup
	quit     bool
}

func loopOf(t *testing.T, m tui.Model, cmd tea.Cmd) *loop {
	t.Helper()
	// The end of the test waits for the refresh tick that is out.
	m = m.WithRefresh(100 * time.Millisecond).WithSpinner()
	l := &loop{t: t, m: m, msgs: make(chan tea.Msg), done: make(chan struct{})}
	// A command still running when the test ends, such as a survey that
	// appends to the state record under the test's root, ends before that
	// root is removed.
	t.Cleanup(func() {
		close(l.done)
		ended := make(chan struct{})
		go func() { l.inFlight.Wait(); close(ended) }()
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Error("a command of the loop still runs after the test")
		}
	})
	l.exec(cmd)
	return l
}

func (l *loop) exec(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	l.inFlight.Go(func() {
		select {
		case l.msgs <- cmd():
		case <-l.done:
		}
	})
}

// until feeds messages until cond holds, and fails the test after a while.
func (l *loop) until(what string, cond func(tui.Model) bool) {
	l.t.Helper()
	deadline := time.After(5 * time.Second)
	for !cond(l.m) {
		select {
		case msg := <-l.msgs:
			l.feed(msg)
		case <-time.After(10 * time.Millisecond):
		case <-deadline:
			l.t.Fatalf("waited 5s for %s", what)
		}
	}
}

func (l *loop) feed(msg tea.Msg) {
	switch msg := msg.(type) {
	case nil:
		return
	case tea.BatchMsg:
		for _, c := range msg {
			l.exec(c)
		}
		return
	case tea.QuitMsg:
		l.quit = true
		return
	}
	next, cmd := l.m.Update(msg)
	l.m = next.(tui.Model)
	l.exec(cmd)
}
