package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/state"
)

// `revier shutdown` says when it starts to wait for what it closed to go,
// and how many it waits for, and once everything went, that the shutdown is
// complete and it is safe to leave.
func TestAShutdownSaysWhenItWaitsAndWhenItIsComplete(t *testing.T) {
	a, _ := demoDesktop(t, &state.State{}, "home", "diff")

	out := output(t, a, func() error { return cmdShutdown(context.Background(), a, nil) })
	wait := strings.Index(out, "waiting for 2 to close\n")
	if wait < 0 || wait > strings.Index(out, "2 targets closed\n") {
		t.Errorf("output = %q, want the wait for both steps said before the result", out)
	}
	if !strings.HasSuffix(out, "shutdown complete; safe to leave\n") {
		t.Errorf("output = %q, want the shutdown said complete last", out)
	}
}

// A shutdown of one project ends on that project: other projects can still be
// open, so it does not say that it is safe to leave.
func TestAProjectShutdownDoesNotSayItIsSafeToLeave(t *testing.T) {
	a, _ := demoDesktop(t, &state.State{}, "home")

	out := output(t, a, func() error { return cmdShutdown(t.Context(), a, []string{"demo"}) })
	if !strings.HasSuffix(out, "demo is shut down\n") || strings.Contains(out, "safe to leave") {
		t.Errorf("output = %q, want demo said shut down last, and no safe to leave", out)
	}
}

// A target still open after the wait, as an editor that asks about unsaved
// work is, fails `revier shutdown`: `revier shutdown && poweroff` must not
// power off under it.
func TestAShutdownThatLeavesATargetOpenFails(t *testing.T) {
	a, rt := demoDesktop(t, &state.State{}, "home")
	rt.Refuses = map[string]bool{rt.Add("diff", "").ID: true}
	was := closeWait
	t.Cleanup(func() { closeWait = was })
	closeWait = 2 * core.ClosePoll

	var err error
	out := output(t, a, func() error { err = cmdShutdown(context.Background(), a, nil); return nil })
	if !errors.Is(err, errShutdownIncomplete) {
		t.Errorf("err = %v, want the shutdown incomplete", err)
	}
	if !strings.Contains(out, "1 target closed · 1 still open\n") || strings.Contains(out, "safe to leave") {
		t.Errorf("output = %q, want the target still open and no safe to leave said", out)
	}
}

// A step that did not close keeps `revier shutdown` from saying it is
// complete.
func TestAShutdownWithAStepThatFailedIsNotComplete(t *testing.T) {
	a, rt := demoDesktop(t, &state.State{}, "home", "diff")
	rt.CloseErr = errors.New("hc refused")

	var err error
	out := output(t, a, func() error { err = cmdShutdown(context.Background(), a, nil); return nil })
	if err == nil || !strings.Contains(err.Error(), "did not close") {
		t.Errorf("err = %v, want the steps that did not close", err)
	}
	if strings.Contains(out, "complete") || strings.Contains(out, "waiting for") {
		t.Errorf("output = %q, want no complete said, and no wait for nothing", out)
	}
}

// One step that did not close fails `revier shutdown` with its count, also
// when nothing is left open: `revier shutdown && poweroff` must not power
// off after a close that failed.
func TestAShutdownWithOneStepThatFailedSaysSoAndIsNotComplete(t *testing.T) {
	a, rt := demoDesktop(t, &state.State{}, "home")
	rt.CloseErr = errors.New("hc refused")

	var err error
	out := output(t, a, func() error { err = cmdShutdown(t.Context(), a, nil); return nil })
	if err == nil || err.Error() != "1 step did not close" {
		t.Errorf("err = %v, want the one step that did not close", err)
	}
	if strings.Contains(out, "shutdown complete; safe to leave") {
		t.Errorf("output = %q, want no shutdown said complete", out)
	}
}

// A second live copy of a shut target fails `revier shutdown`, forced or not:
// `revier shutdown && poweroff` must not power off a running agent.
func TestAShutdownThatLeavesASecondInstanceFails(t *testing.T) {
	for _, args := range [][]string{nil, {"--force"}} {
		a, rt := demoDesktop(t, &state.State{}, "home")
		second := rt.Add("home", "")

		var err error
		out := output(t, a, func() error { err = cmdShutdown(t.Context(), a, args); return nil })
		if !errors.Is(err, errShutdownIncomplete) {
			t.Errorf("args %v: err = %v, want the shutdown incomplete", args, err)
		}
		if strings.Contains(out, "safe to leave") || !strings.Contains(out, "1 target closed · 1 still open\n") ||
			!strings.Contains(out, "still open: another instance, "+second.ID) {
			t.Errorf("args %v: output = %q, want the second instance named and no safe to leave", args, out)
		}
		if a.core.Ledger.State().ShutDown != nil {
			t.Errorf("args %v: the shutdown is on record with an instance still open", args)
		}
	}
}
