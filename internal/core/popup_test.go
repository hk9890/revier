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

// RaiseSelf brings back the terminal this process runs in: its instance
// focused, its panel current, and its window raised, as a press on an agent
// brings that agent's.
func TestRaiseSelfRaisesTheTerminalThisProcessRunsIn(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	rt.SetCapabilities(revier.Capabilities{OSWindows: true})
	rt.Add("session:demo", "kitty", shellPanel("1"))
	own := rt.Add("revier", "kitty", shellPanel("2"), shellPanel("3"))
	wm := hosttest.New("wm")
	wm.AddInstance(revier.Instance{Title: "session:demo", Class: "kitty", PID: 1001})
	osw := wm.AddInstance(revier.Instance{Title: "revier", Class: "kitty", PID: 1002})
	c := &core.Core{Runtime: rt, View: rt, Window: wm, Self: func(p revier.Panel) bool { return p.ID == "3" }}

	if err := c.RaiseSelf(context.Background()); err != nil {
		t.Fatalf("RaiseSelf: %v", err)
	}
	if !slices.Equal(rt.Focuses, []revier.TargetRef{own}) || !slices.Equal(rt.PanelFocuses, []revier.PanelID{"3"}) {
		t.Errorf("runtime focuses %v, panels %v; want %v and panel 3", rt.Focuses, rt.PanelFocuses, own)
	}
	if !slices.Equal(wm.Focuses, []revier.TargetRef{osw}) {
		t.Errorf("window focuses = %v, want %v", wm.Focuses, osw)
	}
}

// The popup is raised by its class through the window host, as the press
// that raises it is, and no runtime is asked, which lists no popup.
func TestRaisePopupRaisesThePopupByItsClassAlone(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	wm := hosttest.New("wm")
	wm.AddInstance(revier.Instance{Title: "billing", Class: "kitty", PID: 1001})
	popup := wm.AddInstance(revier.Instance{Title: "revier", Class: core.PopupClass, PID: 1001})
	c := &core.Core{Runtime: rt, View: rt, Window: wm, Self: func(revier.Panel) bool { return true }}

	if err := c.RaisePopup(t.Context()); err != nil {
		t.Fatalf("RaisePopup: %v", err)
	}
	if !slices.Equal(wm.Focuses, []revier.TargetRef{popup}) {
		t.Errorf("window focuses = %v, want the popup %v", wm.Focuses, popup)
	}
	if rt.InstancesCalls != 0 {
		t.Errorf("the runtime was listed %d times, want never", rt.InstancesCalls)
	}
}

// With no window host there is nothing to raise the popup by, and with no
// popup open nothing to raise: both are refused, and nothing is focused.
func TestRaisePopupIsRefusedWithNothingToRaise(t *testing.T) {
	if err := (&core.Core{}).RaisePopup(t.Context()); !errors.Is(err, core.ErrNoPopupHost) {
		t.Errorf("no window host: err = %v, want ErrNoPopupHost", err)
	}
	wm := hosttest.New("wm")
	wm.Add("session:demo", "kitty")
	if err := (&core.Core{Window: wm}).RaisePopup(t.Context()); err == nil || len(wm.Focuses) != 0 {
		t.Errorf("no popup: err = %v, focuses = %v; want a refusal and nothing focused", err, wm.Focuses)
	}
}

// A process that runs in no terminal the runtime lists, or that cannot say
// which it runs in, raises nothing.
func TestRaiseSelfRaisesNothingWhereItRunsInNoListedTerminal(t *testing.T) {
	for name, self := range map[string]func(revier.Panel) bool{
		"no Self":          nil,
		"in no panel here": func(revier.Panel) bool { return false },
	} {
		rt := hosttest.NewRuntime("hc")
		rt.SetCapabilities(revier.Capabilities{OSWindows: true})
		rt.Add("session:demo", "kitty", shellPanel("1"))
		wm := hosttest.New("wm")
		wm.AddInstance(revier.Instance{Title: "session:demo", Class: "kitty", PID: 1001})
		c := &core.Core{Runtime: rt, View: rt, Window: wm, Self: self}

		if err := c.RaiseSelf(context.Background()); err != nil {
			t.Errorf("%s: RaiseSelf: %v", name, err)
		}
		if len(rt.Focuses)+len(wm.Focuses) != 0 {
			t.Errorf("%s: focused %v and %v, want nothing", name, rt.Focuses, wm.Focuses)
		}
	}
}

// A press with the popup open raises it where the user left it: no second
// terminal, and no placement.
func TestPopupRaisesTheOneAlreadyOpen(t *testing.T) {
	wm := hosttest.New("wm")
	wm.Workarea = 5120
	open := wm.Add("revier", core.PopupClass)
	wm.Add("session:demo", "kitty")
	c := &core.Core{Window: wm}

	ref, err := c.Popup(context.Background(), core.PopupPick{}, nil, popupArgv)
	if err != nil {
		t.Fatalf("Popup: %v", err)
	}
	if ref != open || !slices.Equal(wm.Focuses, []revier.TargetRef{open}) {
		t.Errorf("ref = %v, focuses = %v; want the open popup raised", ref, wm.Focuses)
	}
	if len(wm.Opened) != 0 || len(wm.Placements) != 0 {
		t.Errorf("opened = %v, placements = %v; want neither", wm.Opened, wm.Placements)
	}
}

// Esc hides the open popup, so the next press raises it with everything it
// holds. It stays listed, which is what the raise finds.
func TestHidePopupHidesTheOpenPopup(t *testing.T) {
	wm := hosttest.New("wm")
	open := wm.Add("revier", core.PopupClass)
	wm.Add("session:demo", "kitty")
	c := &core.Core{Window: wm}

	if err := c.HidePopup(context.Background()); err != nil {
		t.Fatalf("HidePopup: %v", err)
	}
	if !slices.Equal(wm.Hidden, []revier.TargetRef{open}) {
		t.Errorf("hidden = %v, want the popup alone", wm.Hidden)
	}
	ref, err := c.Popup(context.Background(), core.PopupPick{}, nil, popupArgv)
	if err != nil || ref != open || len(wm.Opened) != 0 {
		t.Errorf("Popup after the hide: ref %v, err %v, opened %v; want the hidden popup raised", ref, err, wm.Opened)
	}
}

// Without a window host that can hide, or with no popup open, the hide is
// refused, and the surface exits.
func TestHidePopupIsRefusedWithNothingToHide(t *testing.T) {
	if err := (&core.Core{}).HidePopup(context.Background()); !errors.Is(err, core.ErrNoPopupHost) {
		t.Errorf("no window host: err = %v, want ErrNoPopupHost", err)
	}
	wm := hosttest.New("wm")
	wm.Add("session:demo", "kitty")
	if err := (&core.Core{Window: wm}).HidePopup(context.Background()); err == nil || len(wm.Hidden) != 0 {
		t.Errorf("no popup: err = %v, hidden = %v; want a refusal and nothing hidden", err, wm.Hidden)
	}
}

// A raise of a minimized popup puts that on record for the surface, and
// costs what the raise of one on the screen costs otherwise: the same
// listings, and no switch.
func TestARaiseOfAMinimizedPopupIsOnRecord(t *testing.T) {
	raise := func(minimized bool) (*hosttest.Fake, *hosttest.FakeRuntime) {
		wm := hosttest.New("wm")
		open := wm.AddInstance(revier.Instance{Title: "revier", Class: core.PopupClass, Minimized: minimized})
		wm.SetFocus(wm.Add("session:demo", "kitty"))
		rt := hosttest.NewRuntime("rt")
		rt.Add("revier", core.PopupClass, revier.Panel{ID: "9", Command: []string{"revier"}})
		l := &hosttest.FakeLedger{}
		surface := &hosttest.FakePopupSurface{}
		if _, err := (&core.Core{Window: wm, Runtime: rt, View: rt, Ledger: l, PopupSurface: surface}).Popup(context.Background(), core.PopupPick{}, nil, popupArgv); err != nil {
			t.Fatalf("Popup: %v", err)
		}
		if !slices.Equal(wm.Focuses, []revier.TargetRef{open}) || len(surface.Told) != 0 {
			t.Errorf("minimized %v: focuses = %v, told = %v; want the popup raised and no switch", minimized, wm.Focuses, surface.Told)
		}
		if l.PopupHidden != minimized {
			t.Errorf("minimized %v: marked = %v, want %v", minimized, l.PopupHidden, minimized)
		}
		return wm, rt
	}
	wm, rt := raise(true)
	shownWM, shownRT := raise(false)
	if wm.InstancesCalls != shownWM.InstancesCalls || rt.InstancesCalls != shownRT.InstancesCalls {
		t.Errorf("listings minimized = %d window, %d runtime; on the screen = %d, %d; want the same",
			wm.InstancesCalls, rt.InstancesCalls, shownWM.InstancesCalls, shownRT.InstancesCalls)
	}
}

// No mark outlives a raise that failed, as no focus comes to take it, and a
// launch takes the mark a popup that went away left.
func TestNoMarkOutlivesAFailedRaiseOrALaunch(t *testing.T) {
	wm := hosttest.New("wm")
	wm.AddInstance(revier.Instance{Title: "revier", Class: core.PopupClass, Minimized: true})
	wm.FocusErr = errors.New("wctl: no answer")
	l := &hosttest.FakeLedger{}
	if _, err := (&core.Core{Window: wm, Ledger: l}).Popup(context.Background(), core.PopupPick{}, nil, popupArgv); err == nil {
		t.Fatal("a raise whose focus failed reported no error")
	}
	if l.PopupHidden {
		t.Error("a raise whose focus failed left its mark")
	}

	l = &hosttest.FakeLedger{PopupHidden: true}
	if _, err := (&core.Core{Window: hosttest.New("wm"), Ledger: l}).Popup(context.Background(), core.PopupPick{}, nil, popupArgv); err != nil {
		t.Fatalf("launch: %v", err)
	}
	if l.PopupHidden {
		t.Error("a launch kept the mark a popup that went away left")
	}
}

// The surface takes the raise of a minimized popup once: the next focus,
// with no press, finds none. A core with no ledger has none to take.
func TestTakePopupHiddenTakesItOnce(t *testing.T) {
	if (&core.Core{}).TakePopupHidden() {
		t.Error("a core with no ledger took a raise")
	}
	l := &hosttest.FakeLedger{PopupHidden: true}
	c := &core.Core{Ledger: l}
	if !c.TakePopupHidden() {
		t.Error("the marked raise was not taken")
	}
	if c.TakePopupHidden() || l.PopupHidden {
		t.Errorf("taken again = true or still marked = %v, want neither", l.PopupHidden)
	}
}

// With no popup open, the terminal is launched, and its window is placed and
// raised. Height is always 100%. Width is a fixed 1800 px, centred, on a very
// wide workarea, 75% on a 29 inch wide screen, and 100% on a laptop.
func TestPopupLaunchesAndPlacesByTheWorkarea(t *testing.T) {
	cases := []struct {
		width int
		want  []string
	}{
		{width: 5120, want: []string{"center", "top", "1800", "100%"}},
		{width: 3400, want: []string{"center", "top", "1800", "100%"}},
		{width: 3399, want: []string{"center", "top", "75%", "100%"}},
		{width: 2560, want: []string{"center", "top", "75%", "100%"}},
		{width: 2200, want: []string{"center", "top", "75%", "100%"}},
		{width: 2199, want: []string{"left", "top", "100%", "100%"}},
		{width: 1440, want: []string{"left", "top", "100%", "100%"}},
	}
	for _, tc := range cases {
		wm := hosttest.New("wm")
		wm.Detached = true
		wm.Workarea = tc.width
		wm.Add("session:demo", "kitty")
		c := &core.Core{Window: wm}

		ref, err := c.Popup(context.Background(), core.PopupPick{}, nil, popupArgv)
		if err != nil {
			t.Fatalf("width %d: Popup: %v", tc.width, err)
		}
		if len(wm.Opened) != 1 || !slices.Equal(wm.Opened[0].Launch, popupArgv(context.Background())) {
			t.Fatalf("width %d: opened = %v, want one launch of the argv", tc.width, wm.Opened)
		}
		if ref.IsZero() || !slices.Equal(wm.Placements[ref.ID], tc.want) {
			t.Errorf("width %d: placement of %v = %v, want %v", tc.width, ref, wm.Placements, tc.want)
		}
		if !slices.Equal(wm.Focuses, []revier.TargetRef{ref}) {
			t.Errorf("width %d: focuses = %v, want the new popup", tc.width, wm.Focuses)
		}
	}
}

// A press that comes while another launches the popup waits for it: it opens no
// second popup, and is the second press of the key, which switches the list.
func TestAPressDuringALaunchOpensNoSecondPopup(t *testing.T) {
	wm := hosttest.New("wm")
	wm.Detached = true
	surface := &hosttest.FakePopupSurface{Starting: 2}
	c := &core.Core{Window: wm, Ledger: &hosttest.FakeLedger{}, PopupSurface: surface}
	second := make(chan error, 1)

	_, err := c.Popup(t.Context(), core.PopupPick{}, nil, func(ctx context.Context) []string {
		go func() {
			_, err := c.Popup(ctx, core.PopupPick{}, nil, popupArgv)
			second <- err
		}()
		// Time for a press that does not wait to list the windows.
		time.Sleep(50 * time.Millisecond)
		return popupArgv(ctx)
	})
	if err := errors.Join(err, <-second); err != nil {
		t.Fatalf("Popup: %v", err)
	}
	if len(wm.Opened) != 1 || !slices.Equal(surface.Told, []core.PopupMessage{core.PopupSwitch{}}) {
		t.Errorf("opened %d popups and told %v, want one popup and one switch", len(wm.Opened), surface.Told)
	}
	if surface.Starting != 0 {
		t.Error("the launch let the next press go before its surface listened")
	}
}

// A press before that hangs, as a launch whose window never comes does, holds
// the key no longer than PopupHoldWait.
func TestAPressDoesNotWaitOutAnotherThatHangs(t *testing.T) {
	was := core.PopupHoldWait
	core.PopupHoldWait = 20 * time.Millisecond
	t.Cleanup(func() { core.PopupHoldWait = was })
	wm := hosttest.New("wm")
	open := wm.Add("revier", core.PopupClass)
	l := &hosttest.FakeLedger{}
	release, err := l.HoldPopup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	if _, err := (&core.Core{Window: wm, Ledger: l}).Popup(t.Context(), core.PopupPick{}, nil, popupArgv); err != nil {
		t.Fatalf("Popup: %v", err)
	}
	if !slices.Equal(wm.Focuses, []revier.TargetRef{open}) {
		t.Errorf("focuses = %v, want the popup raised", wm.Focuses)
	}
}

// A press that cannot bring up the popup fails with the reason, and places no
// window. A listing that fails launches nothing: the popup can be open and
// unseen. A raise refused after the launch still names the popup's window.
func TestAPopupThatCannotComeUpFailsThePress(t *testing.T) {
	shortBindWait(t)
	for name, tc := range map[string]struct {
		set      func(*hosttest.Fake)
		want     string
		launches int
		up       bool
	}{
		"the listing fails":           {func(wm *hosttest.Fake) { wm.InstancesErr = errors.New("wctl timed out") }, "wctl timed out", 0, false},
		"the terminal does not start": {func(wm *hosttest.Fake) { wm.OpenErr = errors.New("no kitty") }, "no kitty", 1, false},
		"no window appears":           {nil, "no window of class " + core.PopupClass, 1, false},
		"the raise fails":             {func(wm *hosttest.Fake) { wm.FocusErr = errors.New("focus refused") }, "focus refused", 1, true},
	} {
		t.Run(name, func(t *testing.T) {
			wm := hosttest.NewLateWindows("wm")
			c := &core.Core{Window: wm}
			if tc.set != nil {
				wm.Detached = true
				tc.set(wm.Fake)
				c.Window = wm.Fake
			}

			ref, err := c.Popup(t.Context(), core.PopupPick{}, nil, popupArgv)
			if err == nil || !strings.Contains(err.Error(), tc.want) || ref.IsZero() == tc.up {
				t.Errorf("Popup = %v, %v; want an error with %q", ref, err, tc.want)
			}
			if len(wm.Opened) != tc.launches || len(wm.Placements) != 0 {
				t.Errorf("opened %v, placements %v; want %d launches and no placement", wm.Opened, wm.Placements, tc.launches)
			}
		})
	}
}

// Rules of revier's for the popup that are current placed it before its
// first frame, by the monitor it opened on, so the launch raises it and
// does not place it again: a place by the primary workarea would undo the
// size they gave on another monitor. Rules that are not current, or that
// cannot be read, leave the place to revier.
func TestPopupLeavesThePlaceToRulesThatAreCurrent(t *testing.T) {
	withOwn := func(own []revier.WindowRule, user ...revier.WindowRule) *hosttest.FakeWindowRules {
		r := hosttest.NewWindowRules(user...)
		r.Own = own
		return r
	}
	unread := withOwn(core.PopupRules())
	unread.ReadErr = errors.New("wctl not answering")
	overlayAhead := revier.WindowRule{Class: core.PopupClass, Overlay: true}
	cases := []struct {
		name   string
		rules  revier.WindowRules
		placed bool
	}{
		{name: "current", rules: withOwn(core.PopupRules()), placed: false},
		{name: "stale", rules: withOwn(core.PopupRules()[1:]), placed: true},
		{name: "none, and the user's place it", rules: hosttest.NewWindowRules(core.PopupRules()...), placed: false},
		{name: "a rule ahead that places nothing", rules: withOwn(core.PopupRules(), overlayAhead), placed: true},
		{name: "unread", rules: unread, placed: true},
		{name: "none", rules: nil, placed: true},
	}
	for _, tc := range cases {
		wm := hosttest.New("wm")
		wm.Detached = true
		wm.Workarea = 2560
		c := &core.Core{Window: wm, WindowRules: tc.rules}

		ref, err := c.Popup(t.Context(), core.PopupPick{}, nil, popupArgv)
		if err != nil {
			t.Fatalf("%s: Popup: %v", tc.name, err)
		}
		if _, placed := wm.Placements[ref.ID]; placed != tc.placed {
			t.Errorf("%s: placed = %v, want %v", tc.name, placed, tc.placed)
		}
		if !slices.Equal(wm.Focuses, []revier.TargetRef{ref}) {
			t.Errorf("%s: focuses = %v, want the new popup", tc.name, wm.Focuses)
		}
	}
}

// popupOver is a hidden popup placed for a workarea of 5120x1408, on a workarea
// of the size now, and the core that raises it.
func popupOver(now revier.Size, rules revier.WindowRules) (*core.Core, *hosttest.Fake, *hosttest.FakeLedger, revier.TargetRef) {
	wm := hosttest.New("wm")
	wm.Workarea, wm.WorkareaHeight = now.Width, now.Height
	ref := wm.AddInstance(revier.Instance{Title: "revier", Class: core.PopupClass, Minimized: true})
	l := &hosttest.FakeLedger{Stored: state.State{Popup: &state.Popup{Window: ref.ID, Workarea: revier.Size{Width: 5120, Height: 1408}}}}
	return &core.Core{Window: wm, Ledger: l, WindowRules: rules}, wm, l, ref
}

// The window host's rules place the popup only as it opens, so a raise after
// the workarea changed places it again: where the rules would open it, the
// user's own rule ahead of revier's included. A rule revier cannot read keeps
// the popup where it is. The same workarea moves nothing, so a popup the user
// moved stays there.
func TestARaiseAfterAMonitorChangePlacesThePopupAgain(t *testing.T) {
	ahead := func(user revier.WindowRule) revier.WindowRules {
		r := hosttest.NewWindowRules(user)
		r.Own = core.PopupRules()
		return r
	}
	unread := hosttest.NewWindowRules()
	unread.ReadErr = errors.New("wctl not answering")
	laptop := revier.Size{Width: 1920, Height: 1048}
	whole := []string{"left", "top", "100%", "100%"}
	own := revier.WindowRule{Class: core.PopupClass, Place: []string{"right", "top", "40%", "100%"}}
	for _, tc := range []struct {
		name  string
		now   revier.Size
		rules revier.WindowRules
		want  []string
	}{
		{"same size", revier.Size{Width: 5120, Height: 1408}, nil, nil},
		{"another width", laptop, nil, whole},
		{"another height", revier.Size{Width: 5120, Height: 1000}, nil, []string{"center", "top", "1800", "100%"}},
		{"rules not read", laptop, unread, whole},
		{"a rule of the user's", laptop, ahead(own), own.Place},
		{"a rule of the user's for a wider monitor", laptop, ahead(revier.WindowRule{Class: core.PopupClass, MinWidth: 3000, Place: own.Place}), whole},
		{"a rule of the user's that places nothing", laptop, ahead(revier.WindowRule{Class: core.PopupClass, Overlay: true}), whole},
		{"a rule of the user's that revier cannot read", laptop, ahead(revier.WindowRule{Class: core.PopupClass, Other: true}), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, wm, l, ref := popupOver(tc.now, tc.rules)
			if _, err := c.Popup(t.Context(), core.PopupPick{}, nil, popupArgv); err != nil {
				t.Fatalf("Popup: %v", err)
			}
			if got := wm.Placements[ref.ID]; !slices.Equal(got, tc.want) {
				t.Errorf("placed at %v, want %v", got, tc.want)
			}
			if !slices.Equal(wm.Focuses, []revier.TargetRef{ref}) {
				t.Errorf("focuses = %v, want the popup", wm.Focuses)
			}
			if got := l.Stored.Popup.Workarea; got != tc.now {
				t.Errorf("the workarea on record = %v, want %v", got, tc.now)
			}
		})
	}
}

// The popup is placed for the monitor it is on: a change of another one, the
// primary included, moves nothing, and a raise on a monitor of another size
// than the one it was placed for fits it there.
func TestARaiseFitsThePopupToItsOwnMonitor(t *testing.T) {
	primary, laptop := revier.Size{Width: 5120, Height: 1408}, revier.Size{Width: 1920, Height: 1048}
	for _, tc := range []struct {
		name string
		kept revier.Size
		want []string
	}{
		{"placed for this monitor", laptop, nil},
		{"placed for another", primary, []string{"left", "top", "100%", "100%"}},
	} {
		wm := hosttest.New("wm")
		wm.Workarea, wm.WorkareaHeight = 3000, 1000 // the primary, changed
		wm.Workareas = map[int]revier.Size{1: laptop}
		ref := wm.AddInstance(revier.Instance{Class: core.PopupClass, Minimized: true, Monitor: 1})
		l := &hosttest.FakeLedger{Stored: state.State{Popup: &state.Popup{Window: ref.ID, Workarea: tc.kept}}}
		if _, err := (&core.Core{Window: wm, Ledger: l}).Popup(t.Context(), core.PopupPick{}, nil, popupArgv); err != nil {
			t.Fatalf("%s: Popup: %v", tc.name, err)
		}
		if got := wm.Placements[ref.ID]; !slices.Equal(got, tc.want) || l.Stored.Popup.Workarea != laptop {
			t.Errorf("%s: placed at %v for %v, want %v for %v", tc.name, got, l.Stored.Popup.Workarea, tc.want, laptop)
		}
	}
}

// A popup whose workarea is not on record - another window's is, or none - is
// not moved, and the next change finds the record.
func TestARaiseRecordsTheWorkareaOfAPopupItDoesNotKnow(t *testing.T) {
	laptop := revier.Size{Width: 1920, Height: 1048}
	for name, kept := range map[string]*state.Popup{"none": nil, "another window's": {Window: "other"}} {
		c, wm, l, ref := popupOver(laptop, nil)
		l.Stored.Popup = kept
		if _, err := c.Popup(t.Context(), core.PopupPick{}, nil, popupArgv); err != nil {
			t.Fatalf("%s: Popup: %v", name, err)
		}
		if len(wm.Placements) != 0 || *l.Stored.Popup != (state.Popup{Window: ref.ID, Workarea: laptop}) {
			t.Errorf("%s: placements %v, record %+v; want none, and the popup's workarea", name, wm.Placements, l.Stored.Popup)
		}
	}
}

// A placement the window host refused, or a workarea it could not say, leaves
// the raise and the record as they are, so the next raise tries again.
func TestARaiseGoesOnWhereThePopupCannotBePlacedAgain(t *testing.T) {
	for name, fail := range map[string]func(*hosttest.Fake){
		"place":    func(wm *hosttest.Fake) { wm.PlaceErr = errors.New("refused") },
		"workarea": func(wm *hosttest.Fake) { wm.WorkareaErr = errors.New("no answer") },
	} {
		c, wm, l, ref := popupOver(revier.Size{Width: 1920, Height: 1048}, nil)
		fail(wm)
		if _, err := c.Popup(t.Context(), core.PopupPick{}, nil, popupArgv); err != nil || !slices.Equal(wm.Focuses, []revier.TargetRef{ref}) {
			t.Errorf("%s: Popup = %v, focuses %v; want the popup raised", name, err, wm.Focuses)
		}
		if got := l.Stored.Popup.Workarea.Width; got != 5120 {
			t.Errorf("%s: the width on record = %d, want 5120 kept", name, got)
		}
	}
}

// A launch puts the workarea it placed the popup for on record.
func TestALaunchRecordsTheWorkarea(t *testing.T) {
	wm := hosttest.New("wm")
	wm.Detached, wm.Workarea, wm.WorkareaHeight = true, 2560, 1408
	l := &hosttest.FakeLedger{}
	ref, err := (&core.Core{Window: wm, Ledger: l}).Popup(t.Context(), core.PopupPick{}, nil, popupArgv)
	if err != nil {
		t.Fatalf("Popup: %v", err)
	}
	want := state.Popup{Window: ref.ID, Workarea: revier.Size{Width: 2560, Height: 1408}}
	if l.Stored.Popup == nil || *l.Stored.Popup != want {
		t.Errorf("on record = %+v, want %+v", l.Stored.Popup, want)
	}
}

// A press on the popup that is the focused window already is the second
// press of its key: the popup is told over its socket to switch its list, and
// nothing is raised. The popup is found by its class alone, so no runtime is
// asked.
func TestPopupSwitchesItsListWhenItIsFocusedAlready(t *testing.T) {
	wm := hosttest.New("wm")
	open := wm.Add("revier", core.PopupClass)
	wm.SetFocus(open)
	rt := hosttest.NewRuntime("hc")
	surface := &hosttest.FakePopupSurface{}
	c := &core.Core{Window: wm, Runtime: rt, View: rt, PopupSurface: surface}

	ref, err := c.Popup(context.Background(), core.PopupPick{}, nil, popupArgv)
	if err != nil || ref != open {
		t.Fatalf("Popup = %v, %v; want the open popup", ref, err)
	}
	if !slices.Equal(surface.Told, []core.PopupMessage{core.PopupSwitch{}}) {
		t.Errorf("told %v, want one switch", surface.Told)
	}
	if len(wm.Focuses) != 0 || len(wm.Opened) != 0 || rt.InstancesCalls != 0 {
		t.Errorf("focuses = %v, opened = %v, runtime listings = %d; want none", wm.Focuses, wm.Opened, rt.InstancesCalls)
	}
}

// A press with the popup open and another window focused raises it, and
// switches nothing: the popup opens on what it showed, and its first press is
// no switch.
func TestPopupSwitchesNothingWhenItIsNotFocused(t *testing.T) {
	wm := hosttest.New("wm")
	open := wm.Add("revier", core.PopupClass)
	wm.SetFocus(wm.Add("session:demo", "kitty"))
	surface := &hosttest.FakePopupSurface{}
	c := &core.Core{Window: wm, PopupSurface: surface}

	if _, err := c.Popup(t.Context(), core.PopupPick{}, nil, popupArgv); err != nil {
		t.Fatalf("Popup: %v", err)
	}
	if len(surface.Told) != 0 || !slices.Equal(wm.Focuses, []revier.TargetRef{open}) {
		t.Errorf("told = %v, focuses = %v; want the popup raised and no switch", surface.Told, wm.Focuses)
	}
}

// A focused popup that takes no switch - no socket wired, or none that a
// surface listens on, as in a popup an older revier started - stays the
// raise the press was before the surface had a second list.
func TestPopupRaisesAFocusedPopupThatTakesNoSwitch(t *testing.T) {
	wm := hosttest.New("wm")
	open := wm.Add("revier", core.PopupClass)
	wm.SetFocus(open)
	refused := &hosttest.FakePopupSurface{Err: errors.New("popup switch: connection refused")}

	for name, c := range map[string]*core.Core{
		"no surface wired":      {Window: wm},
		"no surface listens on": {Window: wm, PopupSurface: refused},
	} {
		wm.Focuses = nil
		ref, err := c.Popup(t.Context(), core.PopupPick{}, nil, popupArgv)
		if err != nil || ref != open {
			t.Fatalf("%s: Popup = %v, %v; want the open popup and no error", name, ref, err)
		}
		if !slices.Equal(wm.Focuses, []revier.TargetRef{open}) || len(wm.Opened) != 0 {
			t.Errorf("%s: focuses = %v, opened = %v; want the popup raised and none opened", name, wm.Focuses, wm.Opened)
		}
	}
	if !slices.Equal(refused.Told, []core.PopupMessage{core.PopupSwitch{}}) {
		t.Errorf("the surface that refused was told %v, want one switch", refused.Told)
	}
}

// A revier the user runs in a terminal of their own is no popup: a press with
// that terminal focused opens the popup over it, whatever runs in it, the
// surface current included, and switches nothing. The
// runtime is not asked, and the window the key was pressed over is asked for
// once, for the switch and for the launch's line both.
func TestPopupOpensOverAFocusedTerminalOfTheUsersOwn(t *testing.T) {
	for name, panels := range map[string][]revier.Panel{
		"the surface current":        {{ID: "1", Command: []string{"zsh"}}, {ID: "2", Command: []string{"/usr/local/bin/revier"}}},
		"a shell":                    {{ID: "1", Command: []string{"zsh"}}},
		"a revier command":           {{ID: "1", Command: []string{"revier", "agent", "wait", "demo"}}},
		"the surface in another tab": {{ID: "1", Command: []string{"revier"}}, {ID: "2", Command: []string{"zsh"}}},
	} {
		wm, rt, _, _ := surfaceTerminal(panels...)
		wm.Workarea = 5120
		surface := &hosttest.FakePopupSurface{}
		c := &core.Core{Window: wm, Runtime: rt, View: rt, PopupSurface: surface}
		if _, err := c.Popup(t.Context(), core.PopupPick{}, nil, popupArgv); err != nil {
			t.Fatalf("%s: Popup: %v", name, err)
		}
		if len(surface.Told) != 0 || len(rt.Sent) != 0 || len(wm.Opened) != 1 {
			t.Errorf("%s: told = %v, sent = %+v, opened = %v; want no switch, nothing typed and the popup launched", name, surface.Told, rt.Sent, wm.Opened)
		}
		if rt.InstancesCalls != 0 {
			t.Errorf("%s: the runtime was listed %d times, want never", name, rt.InstancesCalls)
		}
		if wm.FocusedCalls != 1 {
			t.Errorf("%s: asked for the focused window %d times, want once", name, wm.FocusedCalls)
		}
	}
}

// The popup needs a window host that can measure and place a window. Without
// one nothing is launched, so a key does not open a window in the wrong place.
func TestPopupRefusesAHostThatCannotPlace(t *testing.T) {
	if _, err := (&core.Core{}).Popup(context.Background(), core.PopupPick{}, nil, popupArgv); !errors.Is(err, core.ErrNoPopupHost) {
		t.Errorf("no window host: err = %v, want ErrNoPopupHost", err)
	}
	fake := hosttest.New("wm")
	if _, err := (&core.Core{Window: bareWindow{fake}}).Popup(context.Background(), core.PopupPick{}, nil, popupArgv); !errors.Is(err, core.ErrNoPopupHost) {
		t.Errorf("host without placement: err = %v, want ErrNoPopupHost", err)
	}
	if len(fake.Opened) != 0 {
		t.Errorf("opened = %v, want nothing launched", fake.Opened)
	}
}

// A workarea that cannot be read is a window host that misbehaved: the launch
// does not happen, rather than a popup of a guessed size.
func TestPopupDoesNotLaunchWithoutTheWorkarea(t *testing.T) {
	wm := hosttest.New("wm")
	wm.WorkareaErr = errors.New("extension not running")
	c := &core.Core{Window: wm}

	if _, err := c.Popup(context.Background(), core.PopupPick{}, nil, popupArgv); !errors.Is(err, wm.WorkareaErr) {
		t.Fatalf("err = %v, want the workarea failure", err)
	}
	if len(wm.Opened) != 0 {
		t.Errorf("opened = %v, want nothing", wm.Opened)
	}
}

// surfaceTerminal is a window host and a runtime that pair one window with
// one terminal, as kitty and GNOME do: the terminal's panels are the given
// ones, and the second is the current one.
func surfaceTerminal(panels ...revier.Panel) (*hosttest.Fake, *hosttest.FakeRuntime, revier.TargetRef, revier.TargetRef) {
	wm := hosttest.New("wm")
	rt := hosttest.NewRuntime("rt")
	rt.SetCapabilities(revier.Capabilities{OSWindows: true})
	window := wm.AddInstance(revier.Instance{Title: "work", Class: "kitty", PID: 4000})
	terminal := rt.AddInstance(revier.Instance{Title: "work", Class: "kitty", PID: 4000, Panels: panels})
	wm.SetFocus(window)
	_ = rt.FocusPanel(context.Background(), terminal, panels[len(panels)-1].ID)
	rt.PanelFocuses = nil
	return wm, rt, window, terminal
}
