package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// pauseDesktop is demo's home workspace on a fake runtime with two agents,
// busy, in panels 1 and 2, and other's home workspace with one, busy, in
// panel 3; and the app on it, writing to out.
func pauseDesktop(t *testing.T, out *bytes.Buffer) (*hosttest.FakeRuntime, *app) {
	t.Helper()
	rt := hosttest.NewRuntime("hc")
	busy := func(id revier.PanelID) revier.Panel {
		return revier.Panel{ID: id, Kind: revier.PanelTool, Title: "agent busy", Command: []string{"agent"}, PID: 10 + int(id[0]-'0'), Vars: map[string]string{"session": "s" + string(id)}}
	}
	rt.Add("home", "", busy("1"), busy("2"))
	rt.Add("other", "", busy("3"))
	other := core.PrepareProject(revier.Project{Name: "other", Path: t.TempDir(), Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{Name: "other", Launch: []string{"x"}, Match: revier.Match{Title: "^other$"}}},
	}})
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.SessionProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}, Steer: true}}, Poll: testPoll}
	a := withState(t, &app{cfg: &config.Config{}, cfgRoot: t.TempDir(), stateRoot: t.TempDir(), core: c, projects: []core.Project{demoProject(t), other}, out: out}, &state.State{})
	return rt, a
}

// stopsSent are the panels the stop prompt was typed into.
func stopsSent(rt *hosttest.FakeRuntime) []revier.PanelID {
	var panels []revier.PanelID
	for _, s := range rt.Sent {
		if s.Text == core.StopPrompt {
			panels = append(panels, s.Panel)
		}
	}
	return panels
}

// pause with no argument types the stop prompt into every working agent, and
// says it asked them.
func TestPauseAsksEveryWorkingAgent(t *testing.T) {
	var out bytes.Buffer
	rt, a := pauseDesktop(t, &out)
	if err := cmdPause(t.Context(), a, nil); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if got := stopsSent(rt); len(got) != 3 {
		t.Errorf("stop prompt typed into %v, want all three agents", got)
	}
	if got := out.String(); !strings.Contains(got, "demo:home:1") || !strings.Contains(got, "asked 3 agents to stop") {
		t.Errorf("pause printed %q, want every agent asked", got)
	}
}

// pause <project> asks only that project's working agent.
func TestPauseOfAProjectAsksOnlyItsAgents(t *testing.T) {
	var out bytes.Buffer
	rt, a := pauseDesktop(t, &out)
	if err := cmdPause(t.Context(), a, []string{"other"}); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if got := stopsSent(rt); len(got) != 1 || got[0] != "3" {
		t.Errorf("stop prompt typed into %v, want other's agent alone", got)
	}
	if got := out.String(); strings.Contains(got, "demo") || !strings.Contains(got, "asked 1 agent to stop") {
		t.Errorf("pause printed %q, want other's agent alone", got)
	}
}

// pause <address> asks only the agent the address names.
func TestPauseOfAnAddressAsksOnlyThatAgent(t *testing.T) {
	var out bytes.Buffer
	rt, a := pauseDesktop(t, &out)
	if err := cmdPause(t.Context(), a, []string{"demo:home:2"}); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if got := stopsSent(rt); len(got) != 1 || got[0] != "2" {
		t.Errorf("stop prompt typed into %v, want panel 2 alone", got)
	}
	if got := out.String(); strings.Contains(got, "demo:home:1") || !strings.Contains(got, "demo:home:2") {
		t.Errorf("pause printed %q, want demo:home:2 alone", got)
	}
}

// pause <project>:<target> asks only the agents of that target, not the
// whole project.
func TestPauseOfATargetAsksOnlyItsAgents(t *testing.T) {
	var out bytes.Buffer
	rt, a := pauseDesktop(t, &out)
	if err := cmdPause(t.Context(), a, []string{"demo:diff"}); err == nil {
		t.Errorf("pause demo:diff printed %q, want no agent there", out.String())
	}
	if len(rt.Sent) != 0 {
		t.Errorf("pause demo:diff sent %+v, want nothing: no agent of diff runs", rt.Sent)
	}
	out.Reset()
	if err := cmdPause(t.Context(), a, []string{"demo:home"}); err != nil {
		t.Fatalf("pause demo:home: %v", err)
	}
	if got := stopsSent(rt); len(got) != 2 {
		t.Errorf("stop prompt typed into %v, want demo's two home agents", got)
	}
}

// pause --dry-run types nothing and prints what it would ask.
func TestPauseDryRunTypesNothing(t *testing.T) {
	var out bytes.Buffer
	rt, a := pauseDesktop(t, &out)
	if err := cmdPause(t.Context(), a, []string{"--dry-run", "demo"}); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if len(rt.Sent) != 0 {
		t.Errorf("sent %+v, want nothing", rt.Sent)
	}
	if got := out.String(); !strings.Contains(got, "demo:home:1") || !strings.Contains(got, "dry run: would ask 2 agents; typed nothing") {
		t.Errorf("pause --dry-run printed %q, want the plan", got)
	}
}

// -n is --dry-run on each command that opens, closes or types: it opens,
// closes and types nothing, and prints what --dry-run prints.
func TestShortDryRunFlag(t *testing.T) {
	for name, cmd := range map[string]func(context.Context, *app, []string) error{
		"session restore": cmdSessionRestore, "shutdown": cmdShutdown, "pause": cmdPause,
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			rt, a := pauseDesktop(t, &out)
			if _, _, err := session.Save(a.stateRoot, session.Session{At: time.Now(), Projects: []session.Project{
				{Name: "demo", Targets: []session.Target{{Name: "home"}, {Name: "diff"}}},
			}}); err != nil {
				t.Fatal(err)
			}
			long := output(t, a, func() error { return cmd(t.Context(), a, []string{"--dry-run"}) })
			short := output(t, a, func() error { return cmd(t.Context(), a, []string{"-n"}) })
			if short != long || short == "" {
				t.Errorf("-n printed %q, want what --dry-run prints: %q", short, long)
			}
			if len(rt.Opened)+len(rt.Closed)+len(rt.Sent) != 0 {
				t.Errorf("opened %v, closed %v, sent %v, want nothing", rt.Opened, rt.Closed, rt.Sent)
			}
		})
	}
}

// pause --json prints the rows, each with its verb and, for an agent it does
// not ask, the reason.
func TestPauseJSONPrintsVerbAndReason(t *testing.T) {
	var out bytes.Buffer
	rt, a := pauseDesktop(t, &out)
	rt.Retitle("2", "agent idle")
	if err := cmdPause(t.Context(), a, []string{"--json", "demo"}); err != nil {
		t.Fatalf("pause: %v", err)
	}
	var got []map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("pause --json printed %q: %v", out.String(), err)
	}
	if len(got) != 2 || got[0]["verb"] != "running" || got[0]["address"] != "demo:home:1" ||
		got[1]["verb"] != "paused" || got[1]["reason"] != "idle" {
		t.Errorf("pause --json = %+v, want panel 1 asked and panel 2 left as idle", got)
	}
}

// An unknown project or address is an error, and types nothing.
func TestPauseRefusesAnUnknownScope(t *testing.T) {
	for _, arg := range []string{"nowhere", "nowhere:home:1", "demo:home:9", "demo:nope", "demo:nope:1", "demo:"} {
		t.Run(arg, func(t *testing.T) {
			var out bytes.Buffer
			rt, a := pauseDesktop(t, &out)
			if err := cmdPause(t.Context(), a, []string{arg}); err == nil {
				t.Errorf("pause %s printed %q, want an error", arg, out.String())
			}
			if len(rt.Sent) != 0 {
				t.Errorf("sent %+v, want nothing", rt.Sent)
			}
		})
	}
}

// A pause keeps nothing: the state file is as it was.
func TestPauseWritesNothingToTheState(t *testing.T) {
	var out bytes.Buffer
	_, a := pauseDesktop(t, &out)
	file := filepath.Join(a.stateRoot, "state.json")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := cmdPause(t.Context(), a, nil); err != nil {
		t.Fatalf("pause: %v", err)
	}
	after, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("state file changed from %s to %s", before, after)
	}
}

// A message that does not reach its agent is no ask: the summary counts the
// agents asked, a line counts the ones it could not ask, and the command fails.
func TestPauseFailsWhenAMessageDoesNotReachItsAgent(t *testing.T) {
	var out bytes.Buffer
	rt, a := pauseDesktop(t, &out)
	rt.SendErr = errors.New("the panel is gone")
	if err := cmdPause(t.Context(), a, []string{"other"}); err == nil {
		t.Errorf("pause printed %q, want an error", out.String())
	}
	if got := out.String(); !strings.Contains(got, "the panel is gone") ||
		!strings.Contains(got, "asked 0 agents to stop") || !strings.Contains(got, "could not ask 1 agent") {
		t.Errorf("pause printed %q, want the failure counted", got)
	}
}

// pause --json fails as the text does when a message does not reach its
// agent, and still prints the row with its error.
func TestPauseJSONFailsWhenAMessageDoesNotReachItsAgent(t *testing.T) {
	var out bytes.Buffer
	rt, a := pauseDesktop(t, &out)
	rt.SendErr = errors.New("the panel is gone")
	if err := cmdPause(t.Context(), a, []string{"--json", "other"}); err == nil {
		t.Errorf("pause --json printed %q, want an error", out.String())
	}
	var got []map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("pause --json printed %q: %v", out.String(), err)
	}
	if len(got) != 1 || got[0]["error"] != "the panel is gone" {
		t.Errorf("rows = %+v, want the one of other with its error", got)
	}
}

// A scope with no agent to ask says so, and is no failure.
func TestPauseWithNoAgentToAskSaysSo(t *testing.T) {
	var out bytes.Buffer
	rt, a := pauseDesktop(t, &out)
	rt.Retitle("3", "agent idle")
	if err := cmdPause(t.Context(), a, []string{"other"}); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if got := out.String(); !strings.Contains(got, "no agent to ask") {
		t.Errorf("pause printed %q, want no agent to ask", got)
	}
}

// pause --json of a scope with no agent prints an empty array, not null.
func TestPauseJSONOfNoAgentPrintsAnEmptyArray(t *testing.T) {
	var out bytes.Buffer
	rt, a := pauseDesktop(t, &out)
	insts, err := rt.Instances(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, inst := range insts {
		if inst.Title == "other" {
			rt.Remove(inst.Ref)
		}
	}
	if err := cmdPause(t.Context(), a, []string{"--json", "other"}); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if got := strings.TrimSpace(out.String()); got != "[]" {
		t.Errorf("pause --json printed %q, want []", got)
	}
}
