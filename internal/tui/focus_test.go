package tui_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// Without the focus nobody reads the surface closely, so it refreshes every
// ten seconds instead of every second, and with the focus back at the
// refresh again.
func TestWithoutTheFocusTheSurfaceRefreshesSlowly(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := refreshed(t, c, projects, emptyState(t))
	if got := m.Interval(); got != time.Second {
		t.Fatalf("interval with the focus = %v, want the refresh", got)
	}
	m, _ = update(m, tea.BlurMsg{})
	if got := m.Interval(); got != 10*time.Second {
		t.Errorf("interval without the focus = %v, want 10s", got)
	}
	m, _ = update(m, tea.FocusMsg{})
	if got := m.Interval(); got != time.Second {
		t.Errorf("interval with the focus back = %v, want the refresh", got)
	}
}

// Without the focus the pointer is reported only while a button is held: a
// pointer that only moves would rebuild the surface for every cell it
// crosses, with nobody at it. The hover needs every motion back with the
// focus.
func TestWithoutTheFocusOnlyAHeldPointerIsReported(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := refreshed(t, c, projects, emptyState(t))
	if got := m.View().MouseMode; got != tea.MouseModeAllMotion {
		t.Fatalf("mouse mode with the focus = %v, want every motion", got)
	}
	m, _ = update(m, tea.BlurMsg{})
	if got := m.View().MouseMode; got != tea.MouseModeCellMotion {
		t.Errorf("mouse mode without the focus = %v, want motion with a button held only", got)
	}
	m, _ = update(m, tea.FocusMsg{})
	if got := m.View().MouseMode; got != tea.MouseModeAllMotion {
		t.Errorf("mouse mode with the focus back = %v, want every motion", got)
	}
}

// The focus regained surveys at once, and the slow tick that was out is
// dropped when it comes: one chain runs, at the refresh.
func TestTheFocusRegainedSurveysAtOnce(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := refreshed(t, c, projects, emptyState(t))
	m, _ = update(m, tea.BlurMsg{})
	slow := m.Ticked()

	m, cmd := update(m, tea.FocusMsg{})
	if cmd == nil {
		t.Fatal("the focus regained asked for nothing")
	}
	if _, again := update(m, tea.FocusMsg{}); again != nil {
		t.Error("a second focus report started a second survey")
	}
	if _, dropped := update(m, slow); dropped != nil {
		t.Error("the slow tick that was out surveyed again after the focus came back")
	}
	// The files first, as the assistant beside the surface writes them; the
	// survey after them.
	if m, cmd = deliver(m, cmd); cmd == nil {
		t.Fatal("the files read again at the focus regained started no survey")
	}
	if m, cmd = deliver(m, cmd); cmd == nil {
		t.Fatal("the survey of the focus regained scheduled no refresh")
	}
	if _, next := update(m, m.Ticked()); next == nil {
		t.Error("the tick the survey scheduled surveyed nothing")
	}
}

// A focus report while a survey is out starts no second one: the survey
// answers soon, and its answer schedules the refresh.
func TestTheFocusRegainedWithASurveyOutStartsNoOther(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := refreshed(t, c, projects, emptyState(t))
	m, _ = update(m, tea.BlurMsg{})
	m, survey := update(m, m.Ticked())
	if survey == nil {
		t.Fatal("the tick surveyed nothing")
	}
	m, cmd := update(m, tea.FocusMsg{})
	if got := m.View().MouseMode; got != tea.MouseModeAllMotion {
		t.Errorf("mouse mode after the focus regained = %v, want the pointer reports back", got)
	}
	each(cmd, func(msg tea.Msg) {
		if fmt.Sprintf("%T", msg) == "tui.surveyMsg" {
			t.Error("the focus regained surveyed beside the survey that was out")
		}
	})
	if m, cmd = deliver(m, survey); cmd == nil {
		t.Fatal("the survey that was out scheduled no refresh")
	}
	if got := m.Interval(); got != time.Second {
		t.Errorf("interval after the survey that was out = %v, want the refresh", got)
	}
}

// A launch still coming up is claimed by the survey, so a
// surface without the focus keeps the refresh, and a hidden popup keeps
// surveying, until the launch is claimed or expires.
func TestALaunchComingUpKeepsTheRefresh(t *testing.T) {
	_, wm, c, projects := world(t, 2)
	wm.Add("revier", core.PopupClass)
	root := emptyState(t)
	m := popupOf(c, projects, root)
	m = survey(m)
	st, _ := state.Load(root)
	st.Launch = &state.Launch{Project: "project-00", Target: "home", At: time.Now()}
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
	m, _ = update(m, tea.BlurMsg{})
	m = survey(m)
	if got := m.Interval(); got != time.Second {
		t.Errorf("interval without the focus with a launch coming up = %v, want the refresh", got)
	}

	m, hide := press(m, "esc")
	m = run(m, hide)
	if _, cmd := update(m, m.Survey()()); cmd == nil {
		t.Error("a hidden popup with a launch coming up ended its survey chain")
	}
}

// A launch past its window keeps nothing: one for a project this surface
// does not hold is never settled, and would keep the refresh for good.
func TestALaunchPastItsWindowKeepsNoRefresh(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	m := tui.NewWithoutWaits(c, projects, root, configHome(), &config.Config{}, time.Second, theme.Default(), "").StaticCursors()
	m = survey(m)
	st, _ := state.Load(root)
	st.Launch = &state.Launch{Project: "not-here", Target: "editor", At: time.Now().Add(-time.Hour)}
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
	m, _ = update(m, tea.BlurMsg{})
	m = survey(m)
	if got := m.Interval(); got != 10*time.Second {
		t.Errorf("interval without the focus with a launch an hour old = %v, want 10s", got)
	}
}

// A late launch is bound by the survey too, so it keeps the refresh while it
// is kept, and not after.
func TestALateLaunchKeepsTheRefreshWhileItIsKept(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	m := tui.NewWithoutWaits(c, projects, root, configHome(), &config.Config{}, time.Second, theme.Default(), "").StaticCursors()
	m, now := clocked(m)
	m = survey(m)
	late := func(launches ...state.Launch) {
		t.Helper()
		st, _ := state.Load(root)
		st.Late = launches
		if err := st.Save(root); err != nil {
			t.Fatal(err)
		}
		m = survey(m)
	}
	m, _ = update(m, tea.BlurMsg{})

	// One this surface cannot bind keeps nothing: a project it does not
	// hold, or a target of it with no window.
	late(state.Launch{Project: "not-here", Target: "editor", At: *now}, state.Launch{Project: "project-00", Target: "home", At: *now})
	if got := m.Interval(); got != 10*time.Second {
		t.Errorf("interval without the focus with late launches this surface cannot bind = %v, want 10s", got)
	}

	late(state.Launch{Project: "project-00", Target: "editor", At: *now})
	if got := m.Interval(); got != time.Second {
		t.Errorf("interval without the focus with a late launch kept = %v, want the refresh", got)
	}
	*now = now.Add(state.LateWindow)
	if got := m.Interval(); got != 10*time.Second {
		t.Errorf("interval without the focus with a late launch past its window = %v, want 10s", got)
	}
}

// The popup can hide while a tick set without the focus is out, ten seconds
// long. The raise drops it and surveys once the files are read again, as it
// does when the chain had ended.
func TestTheRaiseDropsTheSlowTickThatWasOut(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	_, wm, c, projects := world(t, 3)
	wm.Add("revier", core.PopupClass)
	m := popupOf(c, projects, emptyState(t))
	m = survey(m)
	m, _ = update(m, tea.BlurMsg{})
	m, _ = update(m, m.Survey()())
	slow := m.Ticked()
	m, hide := press(m, "esc")
	m = run(m, hide)

	m, cmd := update(m, tea.FocusMsg{})
	m, cmd = deliver(m, cmd)
	surveyed := false
	each(cmd, func(msg tea.Msg) {
		if fmt.Sprintf("%T", msg) == "tui.surveyMsg" {
			surveyed = true
		}
	})
	if !surveyed {
		t.Error("the raise surveyed nothing; the rows waited for the slow tick")
	}
	if _, dropped := update(m, slow); dropped != nil {
		t.Error("the slow tick that was out surveyed again after the raise")
	}
}

// The working spinner redraws the surface eight times a second; without the
// focus it stands, and a working agent shows the theme's own glyph, until
// the focus is back.
func TestTheSpinnerStopsWithoutTheFocus(t *testing.T) {
	_, _, c, projects := world(t, 3)
	c.Probes[0].(*hosttest.FakeProbe).State.Status = revier.StatusWorking
	m := refreshed(t, c, projects, emptyState(t))
	if _, cmd := update(m, tui.Spin()); cmd == nil {
		t.Fatal("a working agent with the focus scheduled no spin")
	}
	m, _ = update(m, tea.BlurMsg{})
	if _, cmd := update(m, tui.Spin()); cmd != nil {
		t.Error("the spinner went on without the focus")
	}
	if view := drawn(m); !strings.Contains(view, theme.Default().Glyphs.Working) {
		t.Errorf("a working agent without the focus does not show the working glyph:\n%s", view)
	}
	m, _ = update(m, tea.FocusMsg{})
	if _, cmd := update(m, tui.Spin()); cmd == nil {
		t.Error("the spinner did not go on with the focus back")
	}
}

// The focus regained reads the mirrored panel at once, not at the end of the
// slow tick that was out.
func TestTheFocusRegainedReadsTheMirrorAtOnce(t *testing.T) {
	m, _, _ := listedWorld(t, 160, 30,
		listed{project: "alpha", status: revier.StatusWorking, on: "one", screen: "first screen"})
	m = m.MirrorTicked()
	m, _ = update(m, tea.BlurMsg{})
	asked := m.MirrorAsked()
	m, _ = update(m, tea.FocusMsg{})
	if got := m.MirrorAsked(); got != asked+1 {
		t.Errorf("reads asked for = %d after the focus came back, want %d", got, asked+1)
	}
}

// A blur report with other input behind it in the same read is the blur all
// the same, as a focus report is. The messages are the ones bubbletea itself
// makes of those bytes, so its next version cannot change them unseen.
func TestABlurReportWithAMouseReportBehindItIsTheBlur(t *testing.T) {
	read := readInput(t, strings.NewReader("\x1b[O\x1b[<35;10;10M"), "mouse report behind the blur report")

	_, _, c, projects := world(t, 3)
	m := refreshed(t, c, projects, emptyState(t))
	for _, msg := range read {
		m, _ = update(m, msg)
	}
	if got := m.Interval(); got != 10*time.Second {
		t.Errorf("interval after the blur report = %v, want 10s; bubbletea handed over %#v", got, read)
	}
}

// A press that brings a target to the front is done with the popup, so the
// popup hides; a failed one stays to be read, and a surface that is not the
// popup has nothing to hide.
func TestAGoFromThePopupHidesIt(t *testing.T) {
	_, wm, c, projects := world(t, 2)
	popup := wm.Add("revier", core.PopupClass)
	m := popupOf(c, projects, emptyState(t))
	m = survey(m)
	m, _ = press(m, "alt+t")
	m, _ = press(m, "down") // editor
	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter on a target returned no command")
	}
	m, hide := deliver(m, cmd)
	m = run(m, hide)
	if len(wm.Hidden) != 1 || wm.Hidden[0] != popup {
		t.Errorf("hidden = %v after a go, want the popup", wm.Hidden)
	}

	wm.Hidden = nil
	wm.OpenErr, wm.FocusErr = errors.New("no editor"), errors.New("no editor")
	m, _ = update(m, tea.FocusMsg{})
	m, _ = press(m, "alt+t")
	m, _ = press(m, "down")
	m, cmd = press(m, "enter")
	if cmd == nil {
		t.Fatal("enter on a target returned no command")
	}
	run(m, cmd)
	if len(wm.Hidden) != 0 {
		t.Errorf("hidden = %v after a failed go, want the popup on the screen", wm.Hidden)
	}
}

// A raise can overtake the answer of the hide before it: the popup is on the
// screen then, and the late answer does not take it as hidden. One with no
// focus since does.
func TestAHideThatAnswersAfterTheRaiseHidesNothing(t *testing.T) {
	for name, c := range map[string]struct {
		since  []tea.Msg
		hidden bool
	}{
		"before the blur":            {nil, true},
		"after the blur":             {[]tea.Msg{tea.BlurMsg{}}, true},
		"after the raise":            {[]tea.Msg{tea.BlurMsg{}, tea.FocusMsg{}}, false},
		"after the raise and a blur": {[]tea.Msg{tea.BlurMsg{}, tea.FocusMsg{}, tea.BlurMsg{}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			_, wm, co, projects := world(t, 2)
			wm.Add("revier", core.PopupClass)
			m, hide := press(survey(popupOf(co, projects, emptyState(t))), "esc")
			for _, msg := range c.since {
				m, _ = update(m, msg)
			}
			if m = run(m, hide); m.Hidden() != c.hidden {
				t.Errorf("hidden = %v, want %v", m.Hidden(), c.hidden)
			}
		})
	}
}

// raisedAgain fails the test unless cmd, what a go that landed past the
// user's next errand answered with, raises the popup over the window the go
// brought up and hides nothing.
func raisedAgain(t *testing.T, wm *hosttest.Fake, popup revier.TargetRef, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("a go that landed past the next errand answered with no command, want the popup raised again")
	}
	runAll(cmd)
	if n := len(wm.Focuses); n == 0 || wm.Focuses[n-1] != popup || len(wm.Hidden) != 0 {
		t.Errorf("focuses = %v, hidden = %v; want the popup raised last and nothing hidden", wm.Focuses, wm.Hidden)
	}
}

// A go that lands after the popup hid and was raised again leaves it on the
// screen, with no press since its own: the user raised it for the next
// errand. The window the go brought up took the focus, so the popup is
// raised over it again, and what the user types next reaches the popup.
func TestALateGoDoesNotHideAPopupRaisedSinceThePress(t *testing.T) {
	_, wm, c, projects := world(t, 2)
	popup := wm.Add("revier", core.PopupClass)
	m := popupOf(c, projects, emptyState(t))
	m = survey(m)
	m, _ = press(m, "alt+t")
	m, _ = press(m, "down") // editor
	m, slow := press(m, "enter")
	if slow == nil {
		t.Fatal("enter on a target returned no command")
	}
	m = m.Raised()

	_, cmd := deliver(m, slow)
	raisedAgain(t, wm, popup, cmd)
}

// A go that lands after the next press leaves the popup on the screen,
// behind the window the go brought up: the press began the user's next
// errand, such as a delete still to be answered, and the user may have moved
// to another window on purpose since.
func TestALateGoLeavesAPopupPressedSinceThePressWhereItIs(t *testing.T) {
	wm := hosttest.New("wm")
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm}
	wm.Add("revier", core.PopupClass)
	projects, _ := onDisk(t, []string{"alpha", "beta"}, nil, nil)
	m := popupOf(c, projects, emptyState(t))
	m = survey(m)
	m, slow := press(m, "enter")
	if slow == nil {
		t.Fatal("enter on a project returned no command")
	}
	m, _ = press(m, "alt+d")

	m, cmd := deliver(m, slow)
	leftWhereItIs(t, wm, cmd)
	if f := footer(m); !strings.Contains(f, "delete alpha?") {
		t.Errorf("footer = %q, want the delete question still asked", f)
	}
}

// leftWhereItIs fails the test unless cmd, what a go that landed past an
// errand other than a raise answered with, neither raises nor hides the
// popup.
func leftWhereItIs(t *testing.T, wm *hosttest.Fake, cmd tea.Cmd) {
	t.Helper()
	focuses := len(wm.Focuses)
	runAll(cmd)
	if len(wm.Focuses) != focuses || len(wm.Hidden) != 0 {
		t.Errorf("focuses = %v, hidden = %v; want the popup neither raised nor hidden", wm.Focuses, wm.Hidden)
	}
}

// A go that lands after a wheel turn, or after the focus came back with no
// press of the popup's key, leaves the popup where it is: the user may have
// moved to another window on purpose. After the key raised the popup the
// desktop had hidden, the go raises it again over the window it brought up.
func TestALateGoRaisesThePopupAgainOnlyAfterARaiseByItsKey(t *testing.T) {
	for name, since := range map[string]tea.Msg{
		"wheel": tea.MouseWheelMsg{X: 2, Y: 4, Button: tea.MouseWheelDown},
		"focus": tea.FocusMsg{},
		"raise": tea.FocusMsg{},
	} {
		t.Run(name, func(t *testing.T) {
			_, wm, c, projects := world(t, 2)
			popup := wm.Add("revier", core.PopupClass)
			m := popupOf(c, projects, emptyState(t))
			m = survey(m)
			m, slow := press(m, "enter")
			if slow == nil {
				t.Fatal("enter on a project returned no command")
			}
			m, _ = update(m, tea.BlurMsg{})
			if name == "raise" {
				if err := m.Core().Ledger.MarkPopupHidden(); err != nil {
					t.Fatal(err)
				}
			}
			m, _ = update(m, since)
			_, cmd := deliver(m, slow)
			if name == "raise" {
				raisedAgain(t, wm, popup, cmd)
				return
			}
			leftWhereItIs(t, wm, cmd)
		})
	}
}

// The go that follows a clone is the Enter's that started it, and a switch
// of the list by the popup's key since is the user asking for the popup: the
// go does not hide it, and raises it again over the window it brought up.
func TestAGoAfterACloneRaisesThePopupAgainAfterASwitch(t *testing.T) {
	testenv.NoTools(t)
	wm := hosttest.New("wm")
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm}
	popup := wm.Add("revier", core.PopupClass)
	path := filepath.Join(t.TempDir(), "cloneable")
	projects, _ := onDisk(t, []string{"cloneable"}, map[string]string{"cloneable": path},
		map[string]string{"cloneable": "/srv/git/a.git"})
	m := survey(popupOf(c, projects, emptyState(t)))
	m, clone := press(m, "enter")
	if clone == nil {
		t.Fatal("Enter started no clone")
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	m, _ = update(m, tui.SwitchPressed())

	m, slow := m.Cloned(projects[0], nil)
	if slow == nil {
		t.Fatal("the clone that ended opened nothing")
	}
	_, cmd := deliver(m, slow)
	raisedAgain(t, wm, popup, cmd)
}

// A go that landed while the popup could not hide leaves the popup where it
// is, with its query and cursor: only Esc, which had nothing else to do,
// quits instead.
func TestAGoFromAPopupThatCannotHideStays(t *testing.T) {
	_, _, c, projects := world(t, 2) // no popup window: the hide fails
	m := popupOf(c, projects, emptyState(t))
	m = survey(m)
	m, _ = press(m, "alt+t")
	m, _ = press(m, "down")
	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter on a target returned no command")
	}
	m, hide := deliver(m, cmd)
	if hide == nil {
		t.Fatal("the go asked for no hide")
	}
	quit := false
	each(hide, func(msg tea.Msg) {
		if _, after := update(m, msg); after != nil {
			if _, ok := after().(tea.QuitMsg); ok {
				quit = true
			}
		}
	})
	if quit {
		t.Error("a go from a popup that could not hide quit the popup")
	}
}

// Outside the popup a go hides nothing.
func TestAGoOutsideThePopupHidesNothing(t *testing.T) {
	_, wm, c, projects := world(t, 2)
	m := refreshed(t, c, projects, emptyState(t))
	m, _ = press(m, "alt+t")
	m, _ = press(m, "down")
	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter on a target returned no command")
	}
	run(m, cmd)
	if len(wm.Hidden) != 0 {
		t.Errorf("hidden = %v after a go outside the popup, want nothing", wm.Hidden)
	}
}

// agentsPopup is the popup with the agent list in view and the focus, the
// window host it is listed by, and its core: the raise after a hide opens on
// the projects, and a focus regained leaves the list where it was, so the
// list in view says which of the two ran.
func agentsPopup(t *testing.T, minimized bool) (tui.Model, *hosttest.Fake, *core.Core) {
	t.Helper()
	_, wm, c, projects := world(t, 3)
	wm.AddInstance(revier.Instance{Title: "revier", Class: core.PopupClass, Minimized: minimized})
	m, _ := clocked(popupOf(c, projects, emptyState(t)))
	m = switched(survey(m))
	if q := query(m); !strings.Contains(q, "filter agents") {
		t.Fatalf("query line = %q, want the agent list", q)
	}
	return m, wm, c
}

// raisedByKey is the press of the popup's key, `revier popup`, and the focus
// its raise gives the popup.
func raisedByKey(t *testing.T, m tui.Model, c *core.Core) tui.Model {
	t.Helper()
	if _, err := c.Popup(t.Context(), core.PopupPick{}, nil, nil); err != nil {
		t.Fatalf("Popup: %v", err)
	}
	m, _ = update(m, tea.FocusMsg{})
	return m
}

// escapedAndRaised is the popup hidden by Esc, as many presses as it takes,
// and raised by its key.
func escapedAndRaised(t *testing.T, m tui.Model, c *core.Core) tui.Model {
	t.Helper()
	for range 4 {
		next, cmd := press(m, "esc")
		m = next
		if cmd != nil {
			m = run(m, cmd)
			break
		}
	}
	if !m.Hidden() {
		t.Fatal("Esc did not hide the popup")
	}
	m, _ = update(m, tea.BlurMsg{})
	return raisedByKey(t, m, c)
}

// onAgents reports whether the agent list is in view: the popup was not taken
// as hidden and raised.
func onAgents(m tui.Model) bool { return strings.Contains(query(m), "filter agents") }

// surveys reports whether the next tick of m surveys: a popup taken as
// hidden does not.
func surveys(m tui.Model) bool {
	_, cmd := update(m, m.Ticked())
	return cmd != nil
}

// A popup the desktop hid while another window had the focus is raised by
// the next press as Esc's hide is: on the projects, exactly as after Esc.
func TestAHideByTheDesktopIsTakenAsEscs(t *testing.T) {
	escaped, _, ec := agentsPopup(t, false)
	escaped = escapedAndRaised(t, escaped, ec)

	overlaid, _, oc := agentsPopup(t, true)
	overlaid, _ = update(overlaid, tea.BlurMsg{})
	overlaid = raisedByKey(t, overlaid, oc)

	if onAgents(overlaid) {
		t.Errorf("query line = %q after the raise, want the projects", query(overlaid))
	}
	if got, want := screen(overlaid), screen(escaped); got != want {
		t.Errorf("raised after the desktop's hide:\n%s\nwant as after Esc:\n%s", got, want)
	}
}

// overlaidPopup is the popup the desktop hid, over what over left on it, its
// core, and its window host.
func overlaidPopup(t *testing.T, over func(tui.Model) tui.Model) (tui.Model, *core.Core) {
	t.Helper()
	_, wm, c, projects := world(t, 3)
	wm.AddInstance(revier.Instance{Title: "revier", Class: core.PopupClass, Minimized: true})
	m, _ := clocked(popupOf(c, projects, emptyState(t)))
	m, _ = update(over(survey(m)), tea.BlurMsg{})
	return m, c
}

// A desktop hide over a query and the targets leaves what Esc leaves: no
// query, and the cursor on the project list.
func TestADesktopHideClearsWhatEscClears(t *testing.T) {
	over := func(m tui.Model) tui.Model {
		m, _ = press(m, "1")
		m, _ = press(m, "alt+t")
		return m
	}
	_, wm, c, projects := world(t, 3)
	wm.Add("revier", core.PopupClass)
	escaped, _ := clocked(popupOf(c, projects, emptyState(t)))
	escaped = escapedAndRaised(t, over(survey(escaped)), c)

	overlaid, oc := overlaidPopup(t, over)
	overlaid = raisedByKey(t, overlaid, oc)

	if q := query(overlaid); !strings.Contains(q, "filter projects") {
		t.Errorf("query line = %q after the raise, want the projects with no query", q)
	}
	if got, want := screen(overlaid), screen(escaped); got != want {
		t.Errorf("raised after the desktop's hide:\n%s\nwant as after Esc:\n%s", got, want)
	}
}

// A desktop hide over a screen is no hide Esc makes, as Esc cannot hide from
// one: the screen, with what it asks or offers, waits for the user, and the
// popup surveys on.
func TestADesktopHideOverAScreenLeavesIt(t *testing.T) {
	m, c := overlaidPopup(t, func(m tui.Model) tui.Model {
		m, _ = press(m, "alt+h")
		return m
	})
	m, tick := update(m, m.Ticked())
	m = run(m, tick)
	if !surveys(m) {
		t.Error("a popup over a screen took the desktop's hide in its survey")
	}
	m = raisedByKey(t, m, c)
	if head := barLine(m); !strings.Contains(head, "Help") {
		t.Errorf("top line = %q after the raise, want the help screen still open", head)
	}
}

// A desktop hide keeps an error on the footer: a go may fail once its window
// took the focus and the desktop hid the popup, and the failure is to be
// read.
func TestADesktopHideKeepsAnError(t *testing.T) {
	m, c := overlaidPopup(t, func(m tui.Model) tui.Model {
		return m.WithErr(errors.New("plain has no web target"))
	})
	m = raisedByKey(t, m, c)
	if f := footer(m); !strings.Contains(f, "plain has no web target") {
		t.Errorf("footer = %q after the raise, want the error still there", f)
	}
}

// A press that raises a popup still on the screen, without the focus, is a
// focus regained: the popup stays as it was.
func TestARaiseOfAPopupOnTheScreenKeepsIt(t *testing.T) {
	m, _, c := agentsPopup(t, false)
	m, _ = update(m, tea.BlurMsg{})
	m = raisedByKey(t, m, c)
	if !onAgents(m) {
		t.Errorf("query line = %q, want the popup still on the agent list", query(m))
	}
}

// The raise of a minimized popup is taken once: a focus regained later, with
// no press, keeps the popup as it was.
func TestTheRaiseOfAMinimizedPopupIsTakenOnce(t *testing.T) {
	m, _, c := agentsPopup(t, true)
	m, _ = update(m, tea.BlurMsg{})
	m = raisedByKey(t, m, c)
	m = switched(m)
	m, _ = update(m, tea.BlurMsg{})
	m, _ = update(m, tea.FocusMsg{})
	if !onAgents(m) {
		t.Errorf("query line = %q after a focus with no press, want the agent list", query(m))
	}
}

// A popup the desktop hid is found by the slow refresh's survey, which lists
// the windows once, and surveys no more until it is raised.
func TestTheSlowRefreshFindsAHideByTheDesktop(t *testing.T) {
	m, wm, _ := agentsPopup(t, false)
	m, _ = update(m, tea.BlurMsg{})
	m, tick := update(m, m.Ticked())
	m = run(m, tick)
	if !surveys(m) {
		t.Fatal("a popup on the screen stopped surveying")
	}

	listed, _ := wm.Instances(t.Context())
	wm.Remove(listed[0].Ref)
	wm.AddInstance(revier.Instance{Title: "revier", Class: core.PopupClass, Minimized: true})
	calls := wm.InstancesCalls
	m, tick = update(m, m.Ticked())
	m = run(m, tick)
	if got := wm.InstancesCalls - calls; got != 1 {
		t.Errorf("the slow refresh listed the windows %d times, want once", got)
	}
	if surveys(m) {
		t.Error("the refresh's survey did not find the hide: the popup still surveys")
	}
}

// Only a popup without the focus takes a minimized window in a survey as the
// desktop's hide, and no surface but the popup takes a hide at all.
func TestOnlyABlurredPopupTakesAHide(t *testing.T) {
	focused, _, _ := agentsPopup(t, true)
	focused = survey(focused)
	if !surveys(focused) || !onAgents(focused) {
		t.Error("the refresh of a popup with the focus took it as hidden")
	}

	_, wm, c, projects := world(t, 3)
	wm.AddInstance(revier.Instance{Title: "revier", Class: core.PopupClass, Minimized: true})
	own := refreshed(t, c, projects, emptyState(t))
	own, _ = update(own, tea.BlurMsg{})
	own = survey(own)
	if !surveys(own) {
		t.Error("the slow refresh of a surface in a terminal of its own took it as hidden")
	}
}

// What a survey found during an earlier blur is dropped in the next: the
// focus between came back.
func TestASurveyFromAnEarlierBlurIsDropped(t *testing.T) {
	m, _, _ := agentsPopup(t, true)
	m, _ = update(m, tea.BlurMsg{})
	_, tick := update(m, m.Ticked())
	surveyed := tick()
	m, _ = update(m, tea.FocusMsg{})
	m, _ = update(m, tea.BlurMsg{})

	m, _ = update(m, surveyed)
	if !onAgents(m) || !surveys(m) {
		t.Errorf("query line = %q, want the popup still on the agent list and surveying", query(m))
	}
}

// A popup that asks a question, here a delete, takes no hide: the raise
// after a hide would drop the question, and it waits for its answer.
func TestAPopupThatAsksIsNotTakenAsHidden(t *testing.T) {
	wm := hosttest.New("wm")
	wm.AddInstance(revier.Instance{Title: "revier", Class: core.PopupClass, Minimized: true})
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm}
	projects, _ := onDisk(t, []string{"alpha", "beta"}, nil, nil)
	m, _ := clocked(popupOf(c, projects, emptyState(t)))
	m = survey(m)
	m, _ = press(m, "alt+d")
	m, _ = update(m, tea.BlurMsg{})
	m, tick := update(m, m.Ticked())
	m = run(m, tick)
	m = raisedByKey(t, m, c)
	if f := footer(m); !strings.Contains(f, "delete alpha?") {
		t.Errorf("footer = %q, want the delete question still asked", f)
	}
}

// A query field without the focus lights under the pointer, as a click moves
// the cursor there. The field with the focus stays as it is, and the light goes
// out as the pointer leaves or a key is pressed.
func TestAQueryFieldLightsUnderThePointer(t *testing.T) {
	inColour(t)
	th := theme.Default()
	m, _, _ := listedSurface(t, 140, 40, listed{project: "alpha", status: revier.StatusWorking, on: "one"})
	for _, tc := range []struct{ field, focus string }{{"agents", "projects"}, {"projects", "agents"}} {
		lit := th.OnHover(th.NameDim).Render("❯ filter " + tc.field)
		// The cursor stands on the first letter of the field with the focus.
		x, y := cellOf(t, m, "ilter "+tc.field)
		over := motion(m, x, y)
		if s := drawn(over); !strings.Contains(s, lit) {
			t.Errorf("%s under the pointer is not lit:\n%s", tc.field, s)
		}
		x2, y2 := cellOf(t, m, "ilter "+tc.focus)
		if s := drawn(motion(over, x2, y2)); s != drawn(m) {
			t.Errorf("the pointer on %s, which has the focus, changes the screen:\n%s", tc.focus, s)
		}
		if s := drawn(step(over, "down")); strings.Contains(s, lit) {
			t.Errorf("%s stays lit after a key:\n%s", tc.field, s)
		}
		m, _ = clickCell(m, x, y)
	}
}
