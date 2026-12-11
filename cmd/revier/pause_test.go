package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// pauseDesktop is demo's home workspace on a fake runtime with one agent,
// busy, holding the conversation s1, and the app on it for pause.
func pauseDesktop(t *testing.T) (*hosttest.FakeRuntime, func(context.Context, io.Writer) (*app, error)) {
	t.Helper()
	pausePoll = testPoll
	t.Cleanup(func() { pausePoll = 2 * time.Second })
	rt := hosttest.NewRuntime("hc")
	rt.Add("home", "", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "agent busy", Command: []string{"agent"}, PID: 11, Vars: map[string]string{"session": "s1"}})
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.SessionProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}, Steer: true}}, Poll: testPoll}
	a := withState(t, &app{cfg: &config.Config{}, cfgRoot: t.TempDir(), stateRoot: t.TempDir(), core: c, projects: []core.Project{demoProject(t)}}, &state.State{})
	return rt, func(_ context.Context, out io.Writer) (*app, error) {
		a.out = out
		return a, nil
	}
}

// pause --wait types the stop prompt into the working agent, and returns once
// it stopped, saying a shutdown ends no turn.
func TestPauseWaitEndsOnceEveryAgentStopped(t *testing.T) {
	rt, open := pauseDesktop(t)
	go func() {
		time.Sleep(5 * testPoll)
		rt.Retitle("1", "agent idle")
	}()
	var out bytes.Buffer
	if err := pause(&out, []string{"--wait", "--timeout", "10"}, open); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if len(rt.Sent) != 2 || rt.Sent[0].Text != core.StopPrompt {
		t.Errorf("sent %+v, want the stop prompt and its Enter", rt.Sent)
	}
	if got := out.String(); !strings.Contains(got, "demo:home:1") || !strings.Contains(got, "stopped") || !strings.Contains(got, "a shutdown ends no turn") {
		t.Errorf("pause printed %q, want the agent stopped and the shutdown safe", got)
	}
}

// A wait that runs out with an agent still working fails with the timeout's
// status, after it printed where each agent stands.
func TestPauseWaitTimesOutWhileAnAgentWorks(t *testing.T) {
	_, open := pauseDesktop(t)
	var out bytes.Buffer
	err := pause(&out, []string{"--wait", "--timeout", "0.2"}, open)
	if !errors.Is(err, errWaitTimeout) {
		t.Fatalf("err = %v, want the timeout", err)
	}
	if !strings.Contains(out.String(), "stopping") {
		t.Errorf("pause printed %q, want the agent stopping", out.String())
	}
}

// resume asks the stopped agent to continue and empties the pause.
func TestResumeAsksTheStoppedAgentToContinue(t *testing.T) {
	rt, open := pauseDesktop(t)
	if err := pause(io.Discard, nil, open); err != nil {
		t.Fatal(err)
	}
	rt.Retitle("1", "agent idle")
	var out bytes.Buffer
	a, _ := open(t.Context(), &out)
	if err := cmdResume(t.Context(), a, nil); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if last := rt.Sent[len(rt.Sent)-2]; last.Text != core.ContinuePrompt {
		t.Errorf("last prompt %q, want the continue prompt", last.Text)
	}
	if !strings.Contains(out.String(), "asked to continue: 1 agent") || len(a.core.Ledger.State().Paused) != 0 {
		t.Errorf("resume printed %q, paused %+v; want one agent continued and the pause empty", out.String(), a.core.Ledger.State().Paused)
	}
}

// A continue that did not reach the agent is listed apart, with why, and
// not as asked: the agent stays in the pause.
func TestResumeListsAContinueThatFailedApart(t *testing.T) {
	rt, open := pauseDesktop(t)
	if err := pause(io.Discard, nil, open); err != nil {
		t.Fatal(err)
	}
	rt.Retitle("1", "agent idle")
	rt.SendErr, rt.SendsBeforeErr = errors.New("socket closed"), len(rt.Sent)
	var out bytes.Buffer
	a, _ := open(t.Context(), &out)
	if err := cmdResume(t.Context(), a, nil); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if got := out.String(); strings.Contains(got, "asked to continue") || !strings.Contains(got, "could not ask to continue: 1 agent") || !strings.Contains(got, "socket closed") {
		t.Errorf("resume printed %q, want the agent under could not ask, with why", got)
	}
}

// resume --json puts a continue that failed under failed, not continued.
func TestResumeJSONListsAContinueThatFailedApart(t *testing.T) {
	rt, open := pauseDesktop(t)
	if err := pause(io.Discard, nil, open); err != nil {
		t.Fatal(err)
	}
	rt.Retitle("1", "agent idle")
	rt.SendErr, rt.SendsBeforeErr = errors.New("socket closed"), len(rt.Sent)
	var out bytes.Buffer
	a, _ := open(t.Context(), &out)
	if err := cmdResume(t.Context(), a, []string{"--json"}); err != nil {
		t.Fatalf("resume: %v", err)
	}
	var got struct{ Continued, Failed []map[string]any }
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("resume --json printed %q: %v", out.String(), err)
	}
	if len(got.Continued) != 0 || len(got.Failed) != 1 || got.Failed[0]["error"] == nil {
		t.Errorf("resume --json = %+v, want the agent under failed, with why", got)
	}
}

// A timeout too small to be a wait is refused: it would read as none, which
// waits for good.
func TestPauseRefusesATimeoutBelowANanosecond(t *testing.T) {
	_, open := pauseDesktop(t)
	if err := pause(io.Discard, []string{"--wait", "--timeout", "1e-10"}, open); err == nil || !strings.Contains(err.Error(), "--timeout") {
		t.Errorf("err = %v, want the timeout refused", err)
	}
}

func TestPauseCancelTellsNoAgent(t *testing.T) {
	rt, open := pauseDesktop(t)
	if err := pause(io.Discard, nil, open); err != nil {
		t.Fatal(err)
	}
	sent := len(rt.Sent)
	var out bytes.Buffer
	if err := pause(&out, []string{"--cancel"}, open); err != nil {
		t.Fatal(err)
	}
	if len(rt.Sent) != sent || !strings.Contains(out.String(), "1 agent forgotten") {
		t.Errorf("sent %d more, printed %q; want nothing sent and one agent forgotten", len(rt.Sent)-sent, out.String())
	}
}
