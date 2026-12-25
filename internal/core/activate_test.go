package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
)

// A press while the target's launch is still coming up does nothing - also
// when a binding remains from a window of that target that has since closed,
// which is what made the launch necessary.
func TestActivateWaitingDoesNotLaunchATargetStillComingUp(t *testing.T) {
	wm := hosttest.New("wm")
	l := bindings("revier", core.Bindings{"editor": {Host: "wm", ID: "99"}})
	l.Stored.Launch = &state.Launch{Project: "revier", Target: "editor", At: time.Now()}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm, Ledger: l}

	res, err := press(context.Background(), c, prepared(t, project()), "editor")
	if err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	if !res.ComingUp || !res.Ref.IsZero() {
		t.Errorf("result = %+v, want the target coming up and no ref", res)
	}
	if len(wm.Opened) != 0 {
		t.Errorf("opened %d, want none", len(wm.Opened))
	}
}

// A pending launch whose window has appeared is raised like any other.
func TestActivateWaitingRaisesAPendingLaunchOnceItsWindowIsThere(t *testing.T) {
	wm := hosttest.New("wm")
	editor := wm.Add("Visual Studio Code", "code")
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm, Ledger: pendingLaunch("revier", "editor")}

	res, err := press(context.Background(), c, prepared(t, project()), "editor")
	if err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	if res.ComingUp || res.Ref != editor || len(wm.Opened) != 0 {
		t.Errorf("result = %+v, opened %d; want the editor %v raised", res, len(wm.Opened), editor)
	}
}

// With no launch on record a press is run-or-raise.
func TestActivateWaitingLaunchesWhenNothingIsPending(t *testing.T) {
	wm := hosttest.New("wm")
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm}

	res, err := press(context.Background(), c, prepared(t, project()), "editor")
	if err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	if !res.Launched || len(wm.Opened) != 1 {
		t.Errorf("result = %+v, opened %d; want one launch", res, len(wm.Opened))
	}
}
