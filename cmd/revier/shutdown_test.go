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
	if wait < 0 || wait > strings.Index(out, "closed 2, 0 still open") {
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
	if !strings.Contains(out, "closed 1, 1 still open") || strings.Contains(out, "safe to leave") {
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
		if strings.Contains(out, "safe to leave") || !strings.Contains(out, "closed 1, 1 still open") ||
			!strings.Contains(out, "still open: another instance, "+second.ID) {
			t.Errorf("args %v: output = %q, want the second instance named and no safe to leave", args, out)
		}
		if a.core.Ledger.State().ShutDown != nil {
			t.Errorf("args %v: the shutdown is on record with an instance still open", args)
		}
	}
}

// A dry run with --force says it closes a link whose host did not answer, as
// the forced shutdown does; without --force it says the link stays open.
func TestAForcedDryRunSaysItClosesALinkThatDidNotAnswer(t *testing.T) {
	plan := []core.CloseStep{{Project: "demo", Target: "box", Unread: "box did not answer", Action: core.CloseUnread}}
	for force, want := range map[bool]string{
		true:  "close: box did not answer; its agents are not read",
		false: "leave open: box did not answer",
	} {
		var out strings.Builder
		if err := printClosePlan(&out, plan, force); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), want) {
			t.Errorf("force %v printed %q, want %q", force, out.String(), want)
		}
	}
}
