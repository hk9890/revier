package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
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
		if strings.Contains(out, "safe to leave") || !strings.Contains(out, "closed 1, 1 still open") ||
			!strings.Contains(out, "still open: another instance, "+second.ID) {
			t.Errorf("args %v: output = %q, want the second instance named and no safe to leave", args, out)
		}
		if a.core.Ledger.State().ShutDown != nil {
			t.Errorf("args %v: the shutdown is on record with an instance still open", args)
		}
	}
}

// A forced shutdown of a link whose host does not answer waits for that host
// once: the plan's survey asks it, and neither the recheck nor the save's
// conversations ask it again. The save asks the host of every other link open
// here once, as it records their agents, and no host of a link not open here.
func TestAForcedShutdownAsksADeadHostOnce(t *testing.T) {
	dead := hosttest.NewRemote("buildbox")
	dead.Err = errors.New("buildbox: hostname does not resolve")
	other, idle := hosttest.NewRemote("slowbox"), hosttest.NewRemote("idlebox")
	remotes := map[string]*hosttest.FakeRemote{"buildbox": dead, "slowbox": other, "idlebox": idle}
	rt := hosttest.NewRuntime("hc")
	rt.Add("far", "")
	rt.Add("near", "")
	c := &core.Core{Runtime: rt, View: rt, NewRemote: func(host string) revier.Remote { return remotes[host] }}
	link := func(name, host string) core.Project {
		return core.PrepareProject(revier.Project{Name: revier.ProjectName(name), Path: "~/dev/" + name,
			Remote: &revier.Link{Host: host, Project: revier.ProjectName(name)}, Targets: []revier.Target{
				{Name: "home", Home: true, Runtime: &revier.Realization{Name: name, Match: revier.Match{Title: "^" + name + "$"}}},
			}})
	}
	a := withState(t, &app{out: io.Discard, cfg: &config.Config{}, stateRoot: t.TempDir(), core: c,
		projects: []core.Project{remoteProject(t), link("near", "slowbox"), link("idle", "idlebox")}}, &state.State{})

	if err := cmdShutdown(t.Context(), a, []string{"far", "--force"}); err != nil {
		t.Fatalf("shutdown far --force: %v", err)
	}
	for host, want := range map[string]int{"buildbox": 1, "slowbox": 1, "idlebox": 0} {
		r := remotes[host]
		if asks := len(r.Asked) + len(r.Conversed); asks != want {
			t.Errorf("%s asked %d times (surveys %v, conversations %v), want %d", host, asks, r.Asked, r.Conversed, want)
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
