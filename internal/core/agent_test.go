package core_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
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

func TestAgentIsTheProjectsOnlyAgent(t *testing.T) {
	c, _ := agentCore(shellPanel("1"), agentPanel("2", "idle"))

	a, err := c.Agent(context.Background(), prepared(t, project()), "")
	if err != nil {
		t.Fatalf("Agent: %v", err)
	}
	if a.Panel.ID != "2" || a.State.Status != revier.StatusIdle {
		t.Errorf("agent = %+v, want panel 2, idle", a)
	}
}

// Two agents cannot be told apart by the project name, so the address must
// name one, and the refusal says how.
func TestAgentRefusesAnAmbiguousProject(t *testing.T) {
	c, _ := agentCore(agentPanel("1", "idle"), agentPanel("2", "busy"))
	p := prepared(t, project())

	_, err := c.Agent(context.Background(), p, "")
	if !errors.Is(err, core.ErrAmbiguous) || !strings.Contains(err.Error(), "revier:home:1, revier:home:2") {
		t.Fatalf("err = %v, want ErrAmbiguous naming revier:home:1 and revier:home:2", err)
	}
	a, err := c.Agent(context.Background(), p, "home:2")
	if err != nil || a.Panel.ID != "2" {
		t.Fatalf("Agent by panel id = %+v, %v; want panel 2", a, err)
	}
}

// Beside named agents, the project's address names its default agent: the
// one panel that carries no named agent's mark.
func TestAgentIsTheDefaultAgentAmongNamedOnes(t *testing.T) {
	named := agentPanel("1", "idle")
	named.Vars = map[string]string{revier.PanelAgentVar: "dtop"}
	c, _ := agentCore(named, agentPanel("2", "busy"))

	a, err := c.Agent(context.Background(), prepared(t, project()), "")
	if err != nil || a.Panel.ID != "2" {
		t.Fatalf("Agent = %+v, %v; want panel 2, the default agent", a, err)
	}
}

// Two agents with no mark, or none without one, are still ambiguous.
func TestAgentRefusesTwoDefaultAgentsAndOnlyNamedOnes(t *testing.T) {
	mark := func(p revier.Panel, name string) revier.Panel {
		p.Vars = map[string]string{revier.PanelAgentVar: name}
		return p
	}
	for what, panels := range map[string][]revier.Panel{
		"two default":     {agentPanel("1", "idle"), agentPanel("2", "busy"), mark(agentPanel("3", "idle"), "dtop")},
		"only named ones": {mark(agentPanel("1", "idle"), "dtop"), mark(agentPanel("2", "busy"), "review")},
	} {
		c, _ := agentCore(panels...)
		if _, err := c.Agent(context.Background(), prepared(t, project()), ""); !errors.Is(err, core.ErrAmbiguous) {
			t.Errorf("%s: err = %v, want ErrAmbiguous", what, err)
		}
	}
}

// A target name narrows the address to that target's instance.
func TestAgentByTargetName(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "idle"))
	rt.Add("diff:revier", "kitty", agentPanel("7", "busy"))
	p := prepared(t, project())

	a, err := c.Agent(context.Background(), p, "diff")
	if err != nil || a.Panel.ID != "7" {
		t.Fatalf("Agent(diff) = %+v, %v; want panel 7", a, err)
	}
	if _, err := c.Agent(context.Background(), p, "editor"); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Errorf("Agent(editor) err = %v, want not running", err)
	}
}

func TestAgentRefusesWhatIsNotAnAgent(t *testing.T) {
	// The probe claims panel 3 by its command, but the host sees a shell in
	// its foreground: the agent exited and left the marker behind.
	exited := agentPanel("3", "idle")
	exited.Kind = revier.PanelShell
	c, rt := agentCore(shellPanel("1"), exited)
	rt.Add("diff:revier", "kitty", shellPanel("5"))
	p := prepared(t, project())

	for _, tc := range []struct {
		addr string
		want error
	}{
		{"", core.ErrNoAgent},
		{"diff", core.ErrNoAgent},
		{"home:1", core.ErrNotAgent},
		{"home:3", core.ErrNotAgent},
		{"diff:5", core.ErrNotAgent},
	} {
		if _, err := c.Agent(context.Background(), p, tc.addr); !errors.Is(err, tc.want) {
			t.Errorf("Agent(%q) err = %v, want %v", tc.addr, err, tc.want)
		}
	}
	// The reason holds for every command that names a panel, a read too.
	if _, err := c.Agent(t.Context(), p, "home:1"); err == nil || !strings.Contains(err.Error(), "its foreground is a shell, not an agent") {
		t.Errorf("Agent(home:1) err = %v, want the shell named as what is in the panel", err)
	}
	for _, addr := range []string{"nosuch", "home:9"} {
		if _, err := c.Agent(context.Background(), p, addr); err == nil {
			t.Errorf("Agent(%q): an address naming nothing must be an error", addr)
		}
	}
}

// A program that ended is no agent, although its window still shows it: the
// survey lists the live agent beside it alone, and the workspace is still up.
// An address that names the ended panel is refused with the reason, and at
// once: nothing starts there again.
func TestAProgramThatEndedIsNoAgent(t *testing.T) {
	ended := agentPanel("1", "idle")
	ended.Ended = true
	c, _ := agentCore(ended, agentPanel("2", "idle"))
	p := prepared(t, project())

	v := survey(t, c, []core.Project{p}).Views[0]
	if len(v.Agents) != 1 || v.Agents[0].Panel != "2" {
		t.Errorf("agents = %+v, want the live agent alone", v.Agents)
	}
	if home := v.Targets[0]; home.Ref == (revier.TargetRef{}) {
		t.Errorf("home = %+v, want it still up", home)
	}
	if _, err := waitOne(t.Context(), t, c, "home:1"); !errors.Is(err, core.ErrAgentGone) || !strings.Contains(err.Error(), "its program ended") {
		t.Errorf("Wait = %v, want ErrAgentGone with the reason", err)
	}
}

// Each state is a wait of its own, and stopped is idle, done, error or
// blocked, on the words of the Program Status Protocol: neither working nor
// unknown ends it. A word revier wrote before
// is refused here: a script names its wait in this build's words.
func TestUntil(t *testing.T) {
	stopped, err := core.Until("stopped")
	want := []revier.Status{revier.StatusIdle, revier.StatusDone, revier.StatusError, revier.StatusBlocked}
	if err != nil || !slices.Equal(stopped, want) {
		t.Fatalf("Until(stopped) = %v, %v; want %v", stopped, err, want)
	}
	for _, name := range []string{"idle", "working", "done", "error", "blocked"} {
		if got, err := core.Until(name); err != nil || len(got) != 1 || got[0].String() != name {
			t.Errorf("Until(%s) = %v, %v; want that state alone", name, got, err)
		}
	}
	for _, name := range []string{"running", "attention", "busy"} {
		if _, err := core.Until(name); err == nil {
			t.Errorf("Until(%s): an unknown status must be refused, not waited on forever", name)
		}
	}
}

func TestWaitReturnsWhenTheStatusArrives(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "busy"))
	a, err := c.Agent(context.Background(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(20 * time.Millisecond)
		rt.Retitle("1", "idle")
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	state, err := c.Wait(ctx, a, []revier.Status{revier.StatusIdle})
	if err != nil || state.Status != revier.StatusIdle {
		t.Fatalf("Wait = %v, %v; want idle", state.Status, err)
	}
}

// A timeout is the context's deadline, with the state the agent was last in,
// so the caller can report it and exit with its own status.
func TestWaitTimesOutWithTheLastState(t *testing.T) {
	c, _ := agentCore(agentPanel("1", "busy"))
	a, err := c.Agent(context.Background(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	state, err := c.Wait(ctx, a, []revier.Status{revier.StatusIdle})
	if !errors.Is(err, context.DeadlineExceeded) || state.Status != revier.StatusWorking {
		t.Fatalf("Wait = %v, %v; want the deadline and running", state.Status, err)
	}
}

// A wait with no timeout must still end when the agent does.
func TestWaitEndsWhenTheAgentIsGone(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "busy"))
	a, err := c.Agent(context.Background(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}
	rt.Remove(a.Ref)
	// The deadline only bounds this test; the wait under test has none.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := c.Wait(ctx, a, []revier.Status{revier.StatusIdle}); !errors.Is(err, core.ErrAgentGone) {
		t.Fatalf("err = %v, want ErrAgentGone", err)
	}
}

// restarting is a runtime whose core is away for some listings after the
// first, and that does not say so: it lists nothing, with no error, and answers
// for no panel.
type restarting struct {
	*hosttest.FakeRuntime
	listed bool
	away   int
}

func (r *restarting) Instances(ctx context.Context) ([]revier.Instance, error) {
	if r.listed && r.away > 0 {
		r.away--
		return nil, nil
	}
	r.listed = true
	return r.FakeRuntime.Instances(ctx)
}

func (r *restarting) ReadPanel(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) (string, error) {
	if r.away > 0 {
		return "", errors.New("no core running")
	}
	return r.FakeRuntime.ReadPanel(ctx, ref, panel)
}

// A runtime that restarts during a wait ends no agent, and neither does a
// listing it fails: the wait sees the agent come to rest after it.
func TestAWaitOutlastsARestartOfTheRuntime(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "busy"), agentPanel("2", "busy"))
	idle := []revier.Status{revier.StatusIdle}
	for _, addrs := range [][]string{{"home:1"}, {"home:1", "home:2"}} {
		rt.Retitle("1", "busy")
		c.Runtime = &restarting{FakeRuntime: rt, away: 3}
		onListing(rt, 3, func() { rt.Retitle("1", "idle") })
		if agents, i, err := waitAny(t, c, addrs...); err != nil || i != 0 || agents[0].Gone {
			t.Errorf("WaitAny(%v) = %d, %v with %+v; want place 0, idle", addrs, i, err, agents)
		}
	}

	rt.Retitle("1", "busy")
	c.Runtime = rt
	a, err := c.Agent(t.Context(), prepared(t, project()), "home:1")
	if err != nil {
		t.Fatal(err)
	}
	c.Runtime = &restarting{FakeRuntime: rt, listed: true, away: 3}
	onListing(rt, 2, func() { rt.Retitle("1", "idle") })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if state, err := c.Wait(ctx, a, idle); err != nil || state.Status != revier.StatusIdle {
		t.Errorf("Wait = %+v, %v; want idle", state, err)
	}
}

// A runtime that stays away holds a wait to its timeout. A wait with none
// fails with the runtime's reason, and calls no agent gone.
func TestAWaitOnARuntimeThatStaysAwayEnds(t *testing.T) {
	for name, tc := range map[string]struct {
		timeout, want time.Duration
		says          string
	}{
		"with a timeout": {timeout: time.Minute, want: time.Minute, says: "rt does not answer"},
		"with none":      {want: core.AwayWait, says: "rt does not answer"},
	} {
		synctest.Test(t, func(t *testing.T) {
			c, rt := agentCore(agentPanel("1", "busy"), agentPanel("2", "busy"))
			agents, err := c.Agents(t.Context(), addressed(t, "home:1", "home:2"))
			if err != nil {
				t.Fatal(err)
			}
			c.Runtime = &restarting{FakeRuntime: rt, listed: true, away: 1 << 30}
			ctx := t.Context()
			if tc.timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.timeout)
				defer cancel()
			}
			start := time.Now()
			_, err = c.WaitAny(ctx, agents, []revier.Status{revier.StatusIdle})
			if err == nil || !strings.Contains(err.Error(), tc.says) || !strings.Contains(err.Error(), "no core running") || agents[0].Gone {
				t.Errorf("%s: WaitAny = %v with %+v; want %q and no agent gone", name, err, agents, tc.says)
			}
			if took := time.Since(start).Round(time.Second); took != tc.want {
				t.Errorf("%s: the wait took %s, want %s", name, took, tc.want)
			}
		})
	}
}

// wedged is a runtime that takes a listing and does not answer it for an hour.
type wedged struct{ *hosttest.FakeRuntime }

func (w wedged) Instances(ctx context.Context) ([]revier.Instance, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(time.Hour):
		return nil, errors.New("an hour with no answer")
	}
}

// A listing that is never answered holds neither the lookup nor the wait for
// good where they have no timeout, and a timeout says why.
func TestAWaitOnARuntimeThatHangsEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, rt := agentCore(agentPanel("1", "busy"))
		agents, err := c.Agents(t.Context(), addressed(t, "home:1"))
		if err != nil {
			t.Fatal(err)
		}
		c.Runtime = wedged{rt}
		for name, call := range map[string]func() error{
			"Agents": func() error { _, err := c.Agents(t.Context(), addressed(t, "home:1")); return err },
			"WaitAny": func() error {
				_, err := c.WaitAny(t.Context(), agents, []revier.Status{revier.StatusIdle})
				return err
			},
		} {
			start := time.Now()
			if err := call(); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%s = %v, want the end of its listing", name, err)
			}
			if took := time.Since(start).Round(time.Second); took != core.AwayWait {
				t.Errorf("%s took %s, want %s", name, took, core.AwayWait)
			}
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		if _, err := c.WaitAny(ctx, agents, []revier.Status{revier.StatusIdle}); err == nil || !strings.Contains(err.Error(), "rt does not answer") {
			t.Errorf("WaitAny with a timeout = %v, want that rt does not answer", err)
		}
		// Below the bound of a listing the timeout cuts the first one.
		ctx, cancel = context.WithTimeout(t.Context(), core.AwayWait/2)
		defer cancel()
		if _, err := c.WaitAny(ctx, agents, []revier.Status{revier.StatusIdle}); !errors.Is(err, core.ErrNoAnswer) {
			t.Errorf("WaitAny with a short timeout = %v, want that rt does not answer", err)
		}
		ctx, cancel = context.WithTimeout(t.Context(), core.AwayWait/2)
		defer cancel()
		if _, err := c.Agents(ctx, addressed(t, "home:1")); !errors.Is(err, core.ErrNoAnswer) {
			t.Errorf("Agents with a short timeout = %v, want that rt does not answer", err)
		}
		// A listing the timeout cuts before that can be a slow one.
		ctx, cancel = context.WithTimeout(t.Context(), core.SilentAfter/2)
		defer cancel()
		if _, err := c.Agents(ctx, addressed(t, "home:1")); errors.Is(err, core.ErrNoAnswer) || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Agents cut early = %v, want the timeout alone", err)
		}
		// The time between two listings is no silence.
		c.Poll = core.SilentAfter
		ctx, cancel = context.WithTimeout(t.Context(), core.SilentAfter+core.SilentAfter/2)
		defer cancel()
		if _, err := c.WaitAny(ctx, agents, []revier.Status{revier.StatusIdle}); errors.Is(err, core.ErrNoAnswer) || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("WaitAny cut early = %v, want the timeout alone", err)
		}
	})
}

// A runtime whose core is away says so itself: the end of the wait gives that
// once, with no other word for it in front, and is ErrNoAnswer all the same.
func TestAWaitSaysOnceThatTheRuntimeIsAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, rt := agentCore(agentPanel("1", "busy"))
		agents, err := c.Agents(t.Context(), addressed(t, "home:1"))
		if err != nil {
			t.Fatal(err)
		}
		rt.SetInstancesErr(fmt.Errorf("the core is off; start it: %w", revier.ErrRuntimeAway))
		_, err = c.WaitAny(t.Context(), agents, []revier.Status{revier.StatusIdle})
		if want := "rt: instances: the core is off; start it: the runtime is away"; !errors.Is(err, core.ErrNoAnswer) || !errors.Is(err, revier.ErrRuntimeAway) || err.Error() != want {
			t.Errorf("WaitAny = %v, want %q as ErrNoAnswer", err, want)
		}
	})
}

// An outage in a wait is one line in the log, and its end another.
func TestAWaitLogsAnOutageOnce(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "busy"))
	agents, err := c.Agents(t.Context(), addressed(t, "home:1"))
	if err != nil {
		t.Fatal(err)
	}
	c.Runtime = &restarting{FakeRuntime: rt, listed: true, away: 5}
	onListing(rt, 2, func() { rt.Retitle("1", "idle") })
	logged := testenv.CaptureLog(t)
	if _, err := c.WaitAny(t.Context(), agents, []revier.Status{revier.StatusIdle}); err != nil {
		t.Fatal(err)
	}
	for _, msg := range []string{`"msg":"instances"`, `"msg":"instances: recovered"`} {
		if n := strings.Count(logged.String(), msg); n != 1 {
			t.Errorf("%d lines with %s, want 1:\n%s", n, msg, logged.String())
		}
	}
}

// waitAny finds the agents of addrs in the project and waits until one is at
// rest. The deadline only bounds the test.
func waitAny(t *testing.T, c *core.Core, addrs ...string) ([]core.Agent, int, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	agents, err := c.Agents(ctx, addressed(t, addrs...))
	if err != nil {
		t.Fatal(err)
	}
	i, err := c.WaitAny(ctx, agents, []revier.Status{revier.StatusIdle})
	return agents, i, err
}

func addressed(t *testing.T, addrs ...string) []core.Addressed {
	t.Helper()
	p := prepared(t, project())
	named := make([]core.Addressed, len(addrs))
	for i, addr := range addrs {
		named[i] = core.Addressed{Project: p, Addr: addr}
	}
	return named
}

// onListing runs then at the nth listing of the runtime, before it answers.
func onListing(rt *hosttest.FakeRuntime, n int, then func()) {
	rt.OnInstances = func() {
		if n--; n == 0 {
			then()
		}
	}
}

func TestWaitAnyEndsOnTheFirstThatMatches(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "busy"), agentPanel("2", "busy"), agentPanel("3", "busy"))
	onListing(rt, 3, func() { rt.Retitle("2", "idle") })

	agents, i, err := waitAny(t, c, "home:1", "home:2", "home:3")
	if err != nil || i != 1 || agents[i].State.Status != revier.StatusIdle {
		t.Fatalf("WaitAny = %d, %v with %+v; want place 1, idle", i, err, agents)
	}
}

// Several that match in one listing are the first in the order given, at the
// start and later alike.
func TestWaitAnyTakesTheOrderGiven(t *testing.T) {
	for _, listing := range []int{1, 2} {
		c, rt := agentCore(agentPanel("1", "busy"), agentPanel("2", "busy"), agentPanel("3", "busy"))
		onListing(rt, listing, func() {
			rt.Retitle("1", "idle")
			rt.Retitle("3", "idle")
		})
		if _, i, err := waitAny(t, c, "home:2", "home:3", "home:1"); err != nil || i != 1 {
			t.Errorf("idle at listing %d: WaitAny = %d, %v; want place 1, home:3", listing, i, err)
		}
	}
}

// Whether the agent exited to its shell, its program ended or its tab was
// closed, the wait ends on it, with the state it was in last.
func TestWaitAnyEndsOnAnAgentThatIsGone(t *testing.T) {
	ended := agentPanel("2", "busy")
	ended.Ended = true
	for name, end := range map[string]func(*hosttest.FakeRuntime, revier.TargetRef){
		"exited to its shell": func(rt *hosttest.FakeRuntime, _ revier.TargetRef) { rt.Replace(shellPanel("2")) },
		"program ended":       func(rt *hosttest.FakeRuntime, _ revier.TargetRef) { rt.Replace(ended) },
		"tab closed": func(rt *hosttest.FakeRuntime, ref revier.TargetRef) {
			if err := rt.ClosePanel(t.Context(), ref, "2"); err != nil {
				t.Error(err)
			}
		},
	} {
		c, rt := agentCore(agentPanel("1", "busy"), agentPanel("2", "busy"))
		first, err := c.Agent(t.Context(), prepared(t, project()), "home:2")
		if err != nil {
			t.Fatal(err)
		}
		onListing(rt, 2, func() { end(rt, first.Ref) })

		agents, i, err := waitAny(t, c, "home:1", "home:2")
		if err != nil || i != 1 || !agents[i].Gone || agents[i].State.Status != revier.StatusWorking {
			t.Errorf("%s: WaitAny = %d, %v with %+v; want place 1, gone, last working", name, i, err, agents)
		}
	}
}

// A panel whose harness has not started is waited for, and is not gone. One
// that closes before its harness starts is.
func TestWaitAnyWaitsForAHarnessToStart(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "busy"), shellPanel("2"))
	onListing(rt, 4, func() { rt.Replace(agentPanel("2", "idle")) })
	if agents, i, err := waitAny(t, c, "home:1", "home:2"); err != nil || i != 1 || agents[i].Gone {
		t.Errorf("WaitAny = %d, %v with %+v; want place 1, started", i, err, agents)
	}

	ended := shellPanel("2")
	ended.Ended = true
	c, rt = agentCore(agentPanel("1", "busy"), shellPanel("2"))
	onListing(rt, 4, func() { rt.Replace(ended) })
	if agents, i, err := waitAny(t, c, "home:1", "home:2"); err != nil || i != 1 || !agents[i].Gone {
		t.Errorf("WaitAny = %d, %v with %+v; want place 1, gone", i, err, agents)
	}
}

func TestWaitAnyTimesOutWithTheLastStates(t *testing.T) {
	c, _ := agentCore(agentPanel("1", "busy"), agentPanel("2", "ask"))
	agents, err := c.Agents(t.Context(), addressed(t, "home:1", "home:2"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err = c.WaitAny(ctx, agents, []revier.Status{revier.StatusIdle})
	if !errors.Is(err, context.DeadlineExceeded) || agents[0].State.Status != revier.StatusWorking || agents[1].State.Status != revier.StatusBlocked {
		t.Fatalf("WaitAny = %v with %+v; want the deadline, working and blocked", err, agents)
	}
}

// The lookup and each poll cost one listing of the runtime, however many
// agents are waited for.
func TestWaitAnyListsOncePerPoll(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "busy"), agentPanel("2", "busy"), agentPanel("3", "busy"))
	onListing(rt, 4, func() { rt.Retitle("3", "idle") })
	if _, i, err := waitAny(t, c, "home:1", "home:2", "home:3"); err != nil || i != 2 {
		t.Fatalf("WaitAny = %d, %v; want place 2", i, err)
	}
	if rt.InstancesCalls != 4 {
		t.Errorf("%d listings, want 4: one for the lookup and one for each of 3 polls", rt.InstancesCalls)
	}
}

// An agent whose program ended before the wait ends it at once, in the order
// given: of two that end together, the wait after the first finds the second.
func TestWaitAnyEndsAtOnceOnAnAgentThatEndedBefore(t *testing.T) {
	ended := agentPanel("3", "idle")
	ended.Ended = true
	c, _ := agentCore(agentPanel("1", "busy"), agentPanel("2", "idle"), ended)
	for _, tc := range []struct {
		addrs []string
		place int
		gone  bool
	}{
		{[]string{"home:1", "home:3"}, 1, true},
		{[]string{"home:3", "home:2"}, 0, true},
		{[]string{"home:2", "home:3"}, 0, false},
	} {
		if agents, i, err := waitAny(t, c, tc.addrs...); err != nil || i != tc.place || agents[i].Gone != tc.gone {
			t.Errorf("WaitAny(%v) = %d, %v with %+v; want place %d, gone %v", tc.addrs, i, err, agents, tc.place, tc.gone)
		}
	}
}

// One address that names no agent refuses them all, as it refuses Agent.
func TestAgentsRefusesAnAddressThatNamesNoAgent(t *testing.T) {
	c, _ := agentCore(agentPanel("1", "idle"))
	for _, addr := range []string{"home:9", "nosuch", "editor"} {
		if agents, err := c.Agents(t.Context(), addressed(t, "home:1", addr)); err == nil {
			t.Errorf("Agents(home:1, %s) = %+v, want it refused", addr, agents)
		}
	}
}

// waitOne finds the agent of addr and waits until it is at rest.
func waitOne(ctx context.Context, t *testing.T, c *core.Core, addr string) (revier.AgentState, error) {
	t.Helper()
	agents, err := c.Agents(ctx, addressed(t, addr))
	if err != nil {
		return revier.AgentState{}, err
	}
	return c.Wait(ctx, agents[0], []revier.Status{revier.StatusIdle})
}

// The panel of a new agent tab is a shell until its harness starts: a wait
// goes on, reading at the core's Poll and not at AgentPoll.
func TestWaitWaitsForTheHarnessToStart(t *testing.T) {
	c, rt := agentCore(shellPanel("1"))
	onListing(rt, 5, func() { rt.Replace(agentPanel("1", "idle")) })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	start := time.Now()
	if state, err := waitOne(ctx, t, c, "home:1"); err != nil || state.Status != revier.StatusIdle {
		t.Fatalf("Wait = %+v, %v; want idle", state, err)
	}
	if time.Since(start) >= core.AgentPoll {
		t.Error("Wait read the panel again at AgentPoll, not at the core's Poll")
	}
}

// A panel that never becomes an agent's ends the wait on ctx with what the
// panel still is.
func TestWaitOnAShellEndsOnItsContextWithTheRefusal(t *testing.T) {
	c, _ := agentCore(shellPanel("1"))
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	if _, err := waitOne(ctx, t, c, "home:1"); !errors.Is(err, core.ErrNotAgent) || !strings.Contains(err.Error(), "its foreground is a shell") {
		t.Fatalf("err = %v, want ErrNotAgent with the reason", err)
	}
}

// Only a panel address waits for a harness: a project with no agent in it
// fails at once.
func TestAgentsFailsWhereNoPanelIsNamed(t *testing.T) {
	c, _ := agentCore(shellPanel("1"))
	if _, err := c.Agents(t.Context(), addressed(t, "")); !errors.Is(err, core.ErrNoAgent) {
		t.Fatalf("err = %v, want ErrNoAgent", err)
	}
}

// The prompt lands in the agent's panel and is submitted, and Prompt returns
// only once the agent has left idle: `prompt && wait --until stopped` must
// wait for the turn it asked for, not match the rest before it.
func TestPromptTypesSubmitsAndWaitsForTheTurn(t *testing.T) {
	c, rt := agentCore(shellPanel("1"), agentPanel("2", "idle"))
	rt.OnSend = func(panel revier.PanelID, text string) {
		if text == "\r" {
			rt.Retitle(panel, "busy")
		}
	}
	a, err := c.Agent(context.Background(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}

	state, err := c.Prompt(context.Background(), a, `fix the \n bug`)
	if err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	if state.Status != revier.StatusWorking {
		t.Errorf("state = %v, want working: Prompt returns after the agent leaves idle", state.Status)
	}
	want := []hosttest.Sent{
		{Ref: a.Ref, Panel: "2", Text: `fix the \n bug`},
		{Ref: a.Ref, Panel: "2", Text: "\r"},
	}
	if len(rt.Sent) != len(want) || rt.Sent[0] != want[0] || rt.Sent[1] != want[1] {
		t.Errorf("sent = %+v, want %+v", rt.Sent, want)
	}
}

// An Enter that the agent reads together with the text submits nothing, so it
// goes out only once the text stands in the input, however long a busy agent
// takes to draw it. A mark in place of the text has to stand for EnterGap, as more
// can come. An input that never shows the text gets the Enter after EnterWait, and
// one that nobody reads, or that looked like the text before it was typed, after
// EnterGap.
func TestPromptPressesEnterOnceTheTextStandsInTheInput(t *testing.T) {
	const late = 700 * time.Millisecond
	composer := hosttest.ComposerProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}}
	shows := func(screens ...string) func(*hosttest.FakeRuntime) {
		return func(rt *hosttest.FakeRuntime) {
			for i, s := range screens {
				time.AfterFunc(time.Duration(i)*core.EnterGap/2, func() { rt.Draw("1", s) })
			}
		}
	}
	for name, tc := range map[string]struct {
		probe  revier.AgentProbe
		before string
		typed  func(*hosttest.FakeRuntime) // what the input shows, late after the text
		after  time.Duration               // how long after the text the Enter goes
	}{
		"drawn late":        {composer, "❯ ", shows("❯ hello"), late},
		"drawn in two":      {composer, "❯ ", shows("❯ hel", "❯ hello"), late + core.EnterGap/2},
		"a mark":            {composer, "❯ ", shows("❯ [paste]"), late + core.EnterGap},
		"a mark, then more": {composer, "❯ ", shows("❯ [paste]", "❯ [paste][paste]"), late + core.EnterGap/2 + core.EnterGap},
		"never drawn":       {composer, "❯ ", shows(), core.EnterWait},
		"a hint like it":    {composer, "❯ hello", shows(), core.EnterGap},
		"no input read":     {composer.TitleProbe, "❯ ", shows(), core.EnterGap},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				after, sent, err := promptInto(t, tc.probe, tc.before, late, tc.typed)
				if err != nil {
					t.Fatalf("Prompt: %v", err)
				}
				if len(sent) != 2 || after < tc.after || after > tc.after+2*core.EnterPoll {
					t.Errorf("sent = %+v, the Enter %v after the text; want it after %v", sent, after, tc.after)
				}
			})
		})
	}
}

// No Enter follows the text where it would do harm: in the shell of an agent that
// exited, or over a question. The caller hears of it as soon as it is seen, and not after EnterWait.
func TestPromptPressesNoEnterWhereItDoesHarm(t *testing.T) {
	const late = 700 * time.Millisecond
	unseen := late + core.EnterCheck + 2*core.EnterPoll
	for name, tc := range map[string]struct {
		typed func(*hosttest.FakeRuntime)
		want  string
		is    error
		most  time.Duration
	}{
		"exited":         {func(rt *hosttest.FakeRuntime) { rt.Replace(shellPanel("1")) }, "", core.ErrAgentGone, unseen},
		"asks something": {func(rt *hosttest.FakeRuntime) { rt.Retitle("1", "ask permission") }, "sits unsent", core.ErrBlocked, unseen},
		"state unknown":  {func(rt *hosttest.FakeRuntime) { rt.Retitle("1", "mystery") }, "its state is unknown", nil, core.EnterWait + 2*core.EnterPoll},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				_, sent, err := promptInto(t, hosttest.ComposerProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}}, "❯ ", late, tc.typed)
				if err == nil || !strings.Contains(err.Error(), tc.want) || tc.is != nil && !errors.Is(err, tc.is) {
					t.Errorf("Prompt err = %v, want %q and %v", err, tc.want, tc.is)
				}
				if took := time.Since(start); len(sent) != 1 || took > tc.most {
					t.Errorf("sent = %+v after %v, want the text alone within %v", sent, took, tc.most)
				}
			})
		})
	}
}

// A panel that closed after the text was typed ends the prompt at once.
func TestPromptEndsWhereThePanelClosedAfterTheText(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "idle"))
	c.Probes = []revier.AgentProbe{hosttest.ComposerProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}}}
	rt.Draw("1", "❯ ")
	rt.OnSend = func(revier.PanelID, string) { rt.ScreenErr = revier.ErrPanelGone }
	a, err := c.Agent(t.Context(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Prompt(t.Context(), a, "hello"); !errors.Is(err, core.ErrAgentGone) || len(rt.Sent) != 1 || len(rt.ScreenReads) != 2 {
		t.Errorf("err = %v, sent %+v, %d reads; want the agent gone, the text alone, and one read after it", err, rt.Sent, len(rt.ScreenReads))
	}
}

// promptInto prompts "hello" into an idle agent whose input shows before. typed
// runs late after the text. It returns how long after the text the Enter went out,
// and what was sent.
func promptInto(t *testing.T, probe revier.AgentProbe, before string, late time.Duration, typed func(*hosttest.FakeRuntime)) (after time.Duration, sent []hosttest.Sent, err error) {
	t.Helper()
	c, rt := agentCore(agentPanel("1", "idle"))
	c.Probes = []revier.AgentProbe{probe}
	rt.Draw("1", before)
	var at time.Time
	rt.OnSend = func(panel revier.PanelID, text string) {
		if text != "\r" {
			at = time.Now()
			time.AfterFunc(late, func() { typed(rt) })
			return
		}
		after = time.Since(at)
		rt.Retitle(panel, "busy")
	}
	a, err := c.Agent(t.Context(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Prompt(t.Context(), a, "hello")
	return after, rt.Sent, err
}

// Where the panel cannot be read nothing is typed: nothing could tell when the
// Enter may follow.
func TestPromptTypesNothingWhereThePanelCannotBeRead(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "idle"))
	c.Probes = []revier.AgentProbe{hosttest.ComposerProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}}}
	rt.ScreenErr = errors.New("no answer")
	a, err := c.Agent(t.Context(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Prompt(t.Context(), a, "hello"); !errors.Is(err, rt.ScreenErr) || len(rt.Sent) != 0 {
		t.Errorf("err = %v, sent %+v; want the failed read and nothing sent", err, rt.Sent)
	}
}

// An idle agent that never starts is reported, not waited on forever.
func TestPromptReportsAnAgentThatStaysIdle(t *testing.T) {
	c, _ := agentCore(agentPanel("1", "idle"))
	a, err := c.Agent(context.Background(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}
	state, err := c.Prompt(context.Background(), a, "hello")
	if !errors.Is(err, core.ErrStillIdle) || state.Status != revier.StatusIdle {
		t.Fatalf("Prompt = %v, %v; want idle and ErrStillIdle", state.Status, err)
	}
}

// A turn can start and end between two reads of the status. An agent that said
// something since the prompt had one; a message from before the prompt, or a
// conversation that cannot be read, proves nothing.
func TestPromptTakesANewMessageForTheTurn(t *testing.T) {
	for _, tc := range []struct {
		name string
		said string
		at   time.Duration // when it was said, from the prompt on
		err  error
		want error
	}{
		{"said since", "done", time.Hour, nil, nil},
		{"said between the text and the Enter", "done", core.EnterGap / 2, nil, core.ErrStillIdle},
		{"said before", "done", -time.Hour, nil, core.ErrStillIdle},
		{"said nothing", "", 0, nil, core.ErrStillIdle},
		{"not read", "", 0, errors.New("another format"), core.ErrStillIdle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				probe := hosttest.NewDetailedProbe("agent", "agent")
				probe.State = revier.AgentState{Status: revier.StatusDone}
				probe.DetailErr = tc.err
				c, _ := agentCore(agentPanel("1", "agent"))
				c.Probes = []revier.AgentProbe{probe}
				a, err := c.Agent(t.Context(), prepared(t, project()), "")
				if err != nil {
					t.Fatal(err)
				}
				probe.Said["1"] = revier.AgentDetail{Message: tc.said, At: time.Now().Add(tc.at)}
				if _, err := c.Prompt(t.Context(), a, "hello"); !errors.Is(err, tc.want) {
					t.Errorf("Prompt err = %v, want %v", err, tc.want)
				}
			})
		})
	}
}

// The agents of two targets are each named by an address that holds its target,
// which reaches the one it names.
func TestAgentsOfTwoTargetsAreNamedByTheirAddresses(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", agentPanel("1", "idle"))
	rt.Add("diff:revier", "kitty", agentPanel("2", "idle"))
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "agent"}}}
	p := prepared(t, project())

	_, err := c.Agent(context.Background(), p, "")
	if !errors.Is(err, core.ErrAmbiguous) || !strings.Contains(err.Error(), "revier:home:1, revier:diff:2") {
		t.Errorf("Agent() = %v, want both agents named by their addresses", err)
	}
	for addr, title := range map[string]string{"home:1": "session:revier", "diff:2": "diff:revier"} {
		if a, err := c.Agent(context.Background(), p, addr); err != nil || a.Ref.Title != title {
			t.Errorf("Agent(%s) = %+v, %v; want the agent in %s", addr, a, err, title)
		}
	}
}

// A panel id alone is no address: the target comes first, and the refusal says
// so.
func TestAnAddressOfAPanelAloneIsRefused(t *testing.T) {
	c, _ := agentCore(agentPanel("1", "idle"), agentPanel("2", "busy"))
	_, err := c.Agent(context.Background(), prepared(t, project()), "2")
	if err == nil || !strings.Contains(err.Error(), `no target "2"`) || !strings.Contains(err.Error(), "<project>:<target>:<panel>") {
		t.Errorf("Agent(2) err = %v, want the address form named", err)
	}
}

// A panel named in full is that panel, a named agent's too: the default
// agent is what an address that names no panel means.
func TestAnAddressWithAPanelNamesANamedAgent(t *testing.T) {
	named := agentPanel("1", "idle")
	named.Vars = map[string]string{revier.PanelAgentVar: "dtop"}
	c, _ := agentCore(named, agentPanel("2", "busy"))
	a, err := c.Agent(context.Background(), prepared(t, project()), "home:1")
	if err != nil || a.Panel.ID != "1" {
		t.Errorf("Agent(home:1) = %+v, %v; want the named agent in panel 1", a, err)
	}
}

// Every agent a survey reports carries the target its address names, and
// the address names it back.
func TestEveryAgentsAddressNamesItBack(t *testing.T) {
	c, rt := agentCore(shellPanel("1"), agentPanel("2", "idle"), agentPanel("3", "busy"))
	rt.Add("diff:revier", "kitty", agentPanel("2", "busy"))
	p := prepared(t, project())

	agents := agentsOf(t, c, p)
	if len(agents) != 3 {
		t.Fatalf("agents = %+v, want three", agents)
	}
	for _, v := range agents {
		addr := core.Address(p.Name, v.Target, v.Panel)
		_, rest, _ := strings.Cut(addr, ":")
		a, err := c.Agent(context.Background(), p, rest)
		if err != nil || a.Ref != v.Ref || a.Panel.ID != v.Panel {
			t.Errorf("Agent(%s) = %+v, %v; want panel %s of %v", addr, a, err, v.Panel, v.Ref)
		}
	}
}

// A read that comes back unknown after the prompt is no proof that the turn
// started: a probe that failed reads that way. Prompt keeps watching, and
// reports the agent still idle when that is all it saw, so the caller is
// warned rather than told the turn is under way.
func TestPromptDoesNotTakeAnUnknownReadForTheTurn(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "idle"))
	rt.OnSend = func(panel revier.PanelID, text string) {
		if text == "\r" {
			rt.Retitle(panel, "mystery") // TitleProbe reads this as unknown
		}
	}
	a, err := c.Agent(context.Background(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}
	state, err := c.Prompt(context.Background(), a, "hello")
	if !errors.Is(err, core.ErrStillIdle) || state.Status != revier.StatusIdle {
		t.Fatalf("Prompt = %v, %v; want idle and ErrStillIdle: an unknown read is not the turn", state.Status, err)
	}
}

// An agent done with a turn is at rest as an idle one is: a prompt to it
// returns once it works on the new turn, and an agent that stays done or
// only goes idle has started none.
func TestPromptToADoneAgentWaitsForTheNewTurn(t *testing.T) {
	for after, want := range map[string]error{"busy": nil, "done": core.ErrStillIdle, "idle": core.ErrStillIdle} {
		c, rt := agentCore(agentPanel("1", "done"))
		rt.OnSend = func(panel revier.PanelID, text string) {
			if text == "\r" {
				rt.Retitle(panel, after)
			}
		}
		a, err := c.Agent(t.Context(), prepared(t, project()), "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Prompt(t.Context(), a, "hello"); !errors.Is(err, want) {
			t.Errorf("done, then %s: Prompt err = %v, want %v", after, err, want)
		}
	}
}

// The Enter that submits a prompt answers a dialog instead, so an agent
// waiting for the human, or one whose state is unknown, is not typed into.
func TestPromptRefusesAnAgentThatMayShowADialog(t *testing.T) {
	for _, title := range []string{"ask permission", "mystery"} {
		c, rt := agentCore(agentPanel("1", title))
		a, err := c.Agent(context.Background(), prepared(t, project()), "")
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Prompt(context.Background(), a, "yes")
		if err == nil || !strings.Contains(err.Error(), "agent send-keys") {
			t.Errorf("%q: err = %v, want a refusal that names what reaches the agent", title, err)
		}
		if title == "ask permission" && (!errors.Is(err, core.ErrBlocked) || !strings.Contains(err.Error(), "dialog")) {
			t.Errorf("err = %v, want ErrBlocked saying why", err)
		}
		if len(rt.Sent) != 0 {
			t.Errorf("%q: sent %+v, want nothing", title, rt.Sent)
		}
	}
}

func TestPromptRefusesMoreThanOneLine(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "idle"))
	a, _ := c.Agent(context.Background(), prepared(t, project()), "")
	if _, err := c.Prompt(context.Background(), a, "one\ntwo"); err == nil || len(rt.Sent) != 0 {
		t.Fatalf("err = %v, sent %+v; want a refusal and nothing sent", err, rt.Sent)
	}
}

// An empty or blank Enter starts no turn, so a wait after it would return at
// once as if the turn had ended.
func TestPromptRefusesAnEmptyOrBlankText(t *testing.T) {
	for _, text := range []string{"", "   "} {
		c, rt := agentCore(agentPanel("1", "idle"))
		a, err := c.Agent(t.Context(), prepared(t, project()), "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Prompt(t.Context(), a, text); err == nil || !strings.Contains(err.Error(), "a prompt has text") || len(rt.Sent) != 0 {
			t.Errorf("Prompt(%q): err = %v, sent %+v; want a refusal and nothing sent", text, err, rt.Sent)
		}
	}
}

// An agent that works queues the prompt, and nothing marks its arrival, so Prompt
// returns once the Enter is out and polls no more. One that came to rest while the
// text was on its way starts a turn on it as any agent at rest, which Prompt waits
// to see.
func TestPromptToAWorkingAgentReturnsOnceTheEnterIsOut(t *testing.T) {
	for _, tc := range []struct {
		name, meanwhile string
		want            error
		looks           int // at the agent, after the text
	}{
		{"works on", "busy", nil, 1},
		{"came to rest", "idle", core.ErrStillIdle, 1 + core.PromptConfirmPolls},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, rt := agentCore(agentPanel("1", "busy"))
				a, err := c.Agent(t.Context(), prepared(t, project()), "")
				if err != nil {
					t.Fatal(err)
				}
				rt.OnSend = func(panel revier.PanelID, _ string) { rt.Retitle(panel, "agent "+tc.meanwhile) }
				before := rt.InstancesCalls
				if _, err := c.Prompt(t.Context(), a, "and then the docs"); !errors.Is(err, tc.want) {
					t.Errorf("Prompt err = %v, want %v", err, tc.want)
				}
				if looks := rt.InstancesCalls - before; len(rt.Sent) != 2 || looks != tc.looks {
					t.Errorf("sent %d, looked %d times; want the prompt sent and %d looks", len(rt.Sent), looks, tc.looks)
				}
			})
		})
	}
}

// A project is summed up by one agent: the one closest to needing the human,
// and of two in that state the first, so `revier list` and the TUI row name
// the same one.
func TestWorstIsTheFirstAgentInTheWorstState(t *testing.T) {
	agent := func(s revier.Status, activity string) revier.AgentView {
		return revier.AgentView{State: revier.AgentState{Status: s, Activity: activity}}
	}
	for name, tc := range map[string]struct {
		agents []revier.AgentView
		want   string
	}{
		"worst wins":          {[]revier.AgentView{agent(revier.StatusIdle, "a"), agent(revier.StatusBlocked, "b")}, "b"},
		"first of two tied":   {[]revier.AgentView{agent(revier.StatusWorking, "a"), agent(revier.StatusWorking, "b")}, "a"},
		"unknown is an agent": {[]revier.AgentView{agent(revier.StatusUnknown, "a")}, "a"},
		"blocked over error":  {[]revier.AgentView{agent(revier.StatusError, "a"), agent(revier.StatusBlocked, "b")}, "b"},
		"error over done":     {[]revier.AgentView{agent(revier.StatusDone, "a"), agent(revier.StatusError, "b")}, "b"},
		"done over working":   {[]revier.AgentView{agent(revier.StatusWorking, "a"), agent(revier.StatusDone, "b")}, "b"},
		"working over idle":   {[]revier.AgentView{agent(revier.StatusIdle, "a"), agent(revier.StatusWorking, "b")}, "b"},
		"idle over unknown":   {[]revier.AgentView{agent(revier.StatusUnknown, "a"), agent(revier.StatusIdle, "b")}, "b"},
	} {
		got, ok := core.Worst(tc.agents)
		if !ok || got.Activity != tc.want {
			t.Errorf("%s: Worst = %+v, %v; want activity %q", name, got, ok, tc.want)
		}
	}
	if _, ok := core.Worst(nil); ok {
		t.Error("Worst(nil) reported an agent")
	}
}

// A panel of a tab placed inside another target is addressed through the
// tab's target alone: the target it sits inside names it no second time. A tab
// no declared target holds stays the home's.
func TestAPanelOfATabInsideHomeIsNotAddressedThroughHome(t *testing.T) {
	marked := func(panel revier.Panel) revier.Panel {
		panel.Vars = map[string]string{core.PanelTargetVar: "agent"}
		return panel
	}
	rt := hosttest.NewRuntime("rt")
	rt.Add("demo", "", shellPanel("1"), marked(agentPanel("2", "idle")), marked(shellPanel("3")), agentPanel("4", "busy"))
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "agent"}}}
	p := placeProject(t, "demo")

	for _, panel := range []string{"2", "3"} {
		want := "its address is demo:agent:" + panel
		if _, err := c.Agent(t.Context(), p, "home:"+panel); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Agent(home:%s) err = %v, want the refusal to give %q", panel, err, want)
		}
	}
	if a, err := c.Agent(t.Context(), p, "agent:2"); err != nil || a.Panel.ID != "2" {
		t.Errorf("Agent(agent:2) = %+v, %v; want the tab's agent", a, err)
	}
	if a, err := c.Agent(t.Context(), p, "home:4"); err != nil || a.Panel.ID != "4" {
		t.Errorf("Agent(home:4) = %+v, %v; want the agent of a tab no target holds", a, err)
	}
}

// A panel of an instance two non-tab targets match answers to both addresses,
// the survey prints the first, and neither reaches another agent.
func TestAPanelOfTwoNonTabTargetsAnswersToBothAddresses(t *testing.T) {
	p := prepared(t, revier.Project{Name: "demo", Path: "/srv/demo", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{Match: revier.Match{Title: "^session:demo$"}}},
		{Name: "mirror", Runtime: &revier.Realization{Match: revier.Match{Title: "^session:"}}},
	}})
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "", agentPanel("2", "idle"), agentPanel("3", "busy"))
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "agent"}}}

	for _, addr := range []string{"home", "mirror"} {
		for _, panel := range []revier.PanelID{"2", "3"} {
			a, err := c.Agent(t.Context(), p, addr+":"+panel.String())
			if err != nil || a.Panel.ID != panel {
				t.Errorf("Agent(%s:%s) = %+v, %v; want panel %s", addr, panel, a, err, panel)
			}
		}
	}
	for _, a := range agentsOf(t, c, p) {
		if a.Target != "home" {
			t.Errorf("survey labels panel %s with %s, want the first target, home", a.Panel, a.Target)
		}
	}
}

// A refused tab target places no panel: the survey labels the agent of its
// open tab as the home's, and that address names it back.
func TestTheAgentOfARefusedTabIsAddressedAsTheSurveyLabelsIt(t *testing.T) {
	p := prepared(t, revier.Project{Name: "demo", Path: "/srv/demo", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Match: revier.Match{Title: "^session:demo$"}, Tabs: []revier.TargetName{"agent"}}},
		{Name: "agent", Runtime: &revier.Realization{Inside: "home", Panels: []revier.PanelSpec{
			{Kind: revier.PanelAgent, Command: []string{"agent", "{{.Vars.extra}}"}}, {Kind: revier.PanelShell}}}},
	}})
	if p.TargetErr(1) == nil {
		t.Fatal("the agent tab must be refused for the key it renders")
	}
	tabbed := agentPanel("2", "idle")
	tabbed.Vars = map[string]string{core.PanelTargetVar: "agent"}
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "", shellPanel("1"), tabbed)
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "agent"}}}

	agents := agentsOf(t, c, p)
	if len(agents) != 1 {
		t.Fatalf("agents = %+v, want one", agents)
	}
	_, rest, _ := strings.Cut(core.Address(p.Name, agents[0].Target, agents[0].Panel), ":")
	if a, err := c.Agent(t.Context(), p, rest); err != nil || a.Panel.ID != "2" {
		t.Errorf("Agent(%s) = %+v, %v; want the agent the survey listed", rest, a, err)
	}
}

// An agent that exits on the prompt is gone, not still idle: the watch ends at
// once and says so.
func TestPromptReportsAnAgentThatExits(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "idle"))
	a, err := c.Agent(t.Context(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}
	rt.OnSend = func(_ revier.PanelID, text string) {
		if text == "\r" {
			rt.Remove(a.Ref)
		}
	}

	if _, err := c.Prompt(t.Context(), a, "hello"); !errors.Is(err, core.ErrAgentGone) {
		t.Fatalf("err = %v, want ErrAgentGone", err)
	}
}

// An agent that exits to the shell of a panel that stays open is gone, and
// the error says it exited, not that its panel is gone.
func TestPromptSaysAnAgentExitedToItsShell(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "idle"))
	a, err := c.Agent(t.Context(), prepared(t, project()), "")
	if err != nil {
		t.Fatal(err)
	}
	rt.OnSend = func(_ revier.PanelID, text string) {
		if text == "\r" {
			rt.Replace(shellPanel("1"))
		}
	}

	_, err = c.Prompt(t.Context(), a, "exit")
	if want := "the agent is gone: it exited, and its panel runs a shell now"; !errors.Is(err, core.ErrAgentGone) || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

// StatusProbe's status replaces the matched probe's on every panel it
// claims, in a survey, an address and the reread of a wait (decisions/0228),
// and the matched probe keeps the harness and the activity. A panel it does
// not claim keeps its probe's status.
func TestTheStatusProbeGivesTheStatusOfAPanelItClaims(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "agent busy tests"), agentPanel("2", "agent busy build"))
	c.StatusProbe = &hosttest.FakeProbe{Harness: "records", Marker: "tests", State: revier.AgentState{Harness: "records", Status: revier.StatusDone, Activity: "finished"}}
	p := prepared(t, project())

	got := map[revier.PanelID]revier.AgentState{}
	for _, a := range agentsOf(t, c, p) {
		got[a.Panel] = a.State
	}
	want := map[revier.PanelID]revier.AgentState{
		"1": {Harness: "agent", Status: revier.StatusDone, Activity: "tests"},
		"2": {Harness: "agent", Status: revier.StatusWorking, Activity: "build"},
	}
	if !maps.Equal(got, want) {
		t.Errorf("survey reads %+v, want %+v", got, want)
	}

	a, err := c.Agent(t.Context(), p, "home:1")
	if err != nil || a.State != want["1"] {
		t.Fatalf("Agent = %+v, %v; want %+v", a.State, err, want["1"])
	}
	rt.Retitle("1", "agent idle tests")
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if state, err := c.Wait(ctx, a, []revier.Status{revier.StatusIdle}); err == nil {
		t.Errorf("Wait = %+v, want the done of the status probe to hold it until the timeout", state)
	}
}
