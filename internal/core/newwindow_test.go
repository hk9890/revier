// Layer L2: the compositor maps the OS window of a new terminal after the
// terminal reports it, or never. The clock is testing/synctest's, so no wait
// is real.
package core_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// newTerminal is one press on home that starts a terminal window.
type newTerminal struct {
	place []string
	// running is a workspace that runs with no window, so the press opens a
	// window over it and launches nothing.
	running bool
}

// press presses home, and runs mapped each time the view opened a window. It
// returns the window host and how long the press took.
func (n newTerminal) press(t *testing.T, mapped func(*hosttest.Fake)) (*hosttest.Fake, time.Duration) {
	t.Helper()
	proj := viewedProject()
	proj.Targets[0].Runtime.Place = strings.Join(n.place, " ")
	rt, wm := hosttest.NewRuntime("hc"), hosttest.New("wm")
	if n.running {
		rt.Add("session:revier", "", shellPanel("1"))
	}
	view := &lateView{FakeView: hosttest.NewView("kitty"), opened: func() { mapped(wm) }}
	c := &core.Core{Runtime: rt, View: view, Window: wm}

	start := time.Now()
	res, err := press(t.Context(), c, prepared(t, proj), "home")
	if err != nil || res.Ref.IsZero() || res.Launched == n.running || len(view.Opened) != 1 {
		t.Fatalf("press = %+v, %v, view opened %v; want one window and no error", res, err, view.Opened)
	}
	return wm, time.Since(start)
}

// lateView is FakeView whose windows are OS windows that a test maps.
type lateView struct {
	*hosttest.FakeView
	opened func()
}

func (v *lateView) Capabilities() revier.Capabilities {
	return revier.Capabilities{OSWindows: true}
}

func (v *lateView) Show(ctx context.Context, inst revier.Instance, open bool) (bool, error) {
	opened, err := v.FakeView.Show(ctx, inst, open)
	if opened {
		v.opened()
	}
	return opened, err
}

// A window the compositor maps after the press looked for it first is placed
// where its target says, and raised.
func TestANewTerminalMappedLateIsPlacedAndRaised(t *testing.T) {
	const late = 600 * time.Millisecond
	for name, terminal := range map[string]newTerminal{
		"launched":              {place: placeAt},
		"launched, no place":    {},
		"over a live workspace": {place: placeAt, running: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var osw revier.TargetRef
				wm, took := terminal.press(t, func(wm *hosttest.Fake) {
					time.AfterFunc(late, func() {
						osw = wm.AddInstance(revier.Instance{Title: "session:revier", Class: "kitty"})
					})
				})
				synctest.Wait() // for the write of osw
				if took < late || took >= core.PlaceWait {
					t.Fatalf("the press took %v, want it to end once the window came after %v", took, late)
				}
				if got := wm.Placements[osw.ID]; !slices.Equal(got, terminal.place) {
					t.Errorf("placed %v, want %v", got, terminal.place)
				}
				if !slices.Equal(wm.Focuses, []revier.TargetRef{osw}) {
					t.Errorf("window host focused %v, want the new window %v", wm.Focuses, osw)
				}
			})
		})
	}
}

// A window the compositor never maps holds the press for PlaceWait once. The
// press succeeds, and one warning says the window was not found.
func TestANewTerminalNeverMappedWarnsAndIsNotRaised(t *testing.T) {
	for name, tc := range map[string]struct {
		terminal newTerminal
		warning  string
	}{
		"launched":              {newTerminal{place: placeAt}, "place: the window host never listed the new window"},
		"launched, no place":    {newTerminal{}, "raise: the window host never listed the new window"},
		"over a live workspace": {newTerminal{place: placeAt, running: true}, "raise: the window host never listed the new window"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				out := testenv.CaptureLog(t)
				wm, took := tc.terminal.press(t, func(*hosttest.Fake) {})
				if took != core.PlaceWait {
					t.Errorf("the press took %v, want one wait of %v", took, core.PlaceWait)
				}
				if len(wm.Placements) != 0 || len(wm.Focuses) != 0 {
					t.Errorf("placements %v, focuses %v; want neither", wm.Placements, wm.Focuses)
				}
				if strings.Count(out.String(), `"level":"WARN"`) != 1 || !strings.Contains(out.String(), `"msg":"`+tc.warning+`"`) {
					t.Errorf("log = %s, want one warning: %s", out, tc.warning)
				}
			})
		})
	}
}
