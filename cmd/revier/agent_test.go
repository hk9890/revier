package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

func TestAgentNewTakesOneName(t *testing.T) {
	err := cmdAgentNew(io.Discard, []string{"dtop", "review"})
	if err == nil || !strings.Contains(err.Error(), "usage: revier agent new [<name>]") {
		t.Errorf("err = %v, want the usage", err)
	}
}

// A negative --lines is a wrong value, not a wrong form, so the refusal
// names the flag; the other mistakes still get the usage line.
func TestAgentReadNamesANegativeLines(t *testing.T) {
	err := cmdAgentRead(io.Discard, []string{"demo:agent:t1", "--screen", "--lines", "-1"})
	if err == nil || !strings.Contains(err.Error(), "--lines must not be negative") {
		t.Errorf("err = %v, want --lines named", err)
	}
	if err := cmdAgentRead(io.Discard, nil); err == nil || !strings.Contains(err.Error(), "usage: revier agent read <agent>") {
		t.Errorf("err = %v, want the usage", err)
	}
}

// An agent held idle has the text in its panel and starts no turn: the
// command fails with the status of its own, so `prompt && wait` stops there.
func TestAgentPromptToAnAgentThatStaysIdleExitsSeven(t *testing.T) {
	a, rt := agentDesktop(t, revier.StatusIdle)
	a.core.Poll = time.Millisecond
	open := func(context.Context, io.Writer) (*app, error) { return a, nil }

	err := agentPrompt(io.Discard, []string{"demo:home:2", "hello"}, open)
	if !errors.Is(err, core.ErrStillIdle) {
		t.Fatalf("err = %v, want core.ErrStillIdle", err)
	}
	if status, say := outcome(err); status != 7 || say {
		t.Errorf("outcome = %d, %v; want 7 and no second message after the warning", status, say)
	}
	if len(rt.Sent) != 2 || rt.Sent[0].Text != "hello" || rt.Sent[1].Text != "\r" {
		t.Errorf("sent = %+v, want the text and its Enter delivered", rt.Sent)
	}
}

// An agent whose program ended is refused as gone, and its screen, which says
// why it ended, is still read while its panel shows it.
func TestAgentReadPrintsTheScreenAnEndedAgentLeft(t *testing.T) {
	a, rt := agentDesktop(t, revier.StatusIdle)
	rt.Replace(revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "claude", Tab: "t1", Ended: true})
	rt.Draw("2", "fatal: no API key\n")
	open := func(context.Context, io.Writer) (*app, error) { return a, nil }

	var out strings.Builder
	if err := agentRead(&out, []string{"demo:home:2"}, open); !errors.Is(err, core.ErrAgentGone) {
		t.Errorf("err = %v, want core.ErrAgentGone", err)
	}
	if err := agentRead(&out, []string{"demo:home:2", "--screen"}, open); err != nil || out.String() != "fatal: no API key\n" {
		t.Errorf("--screen printed %q, %v; want what the program left", out.String(), err)
	}
}

// closeAgent runs `revier agent close` on the app, and returns what it
// printed and its error.
func closeAgent(a *app, address string, force bool) (string, error) {
	var out strings.Builder
	a.out = &out
	err := a.closeAgent(context.Background(), address, force)
	return out.String(), err
}

// An agent in the tab `revier agent new` opened closes with that tab: the
// shell beside it goes too, and the command says it closed the tab.
func TestAgentCloseClosesTheTabAgentNewOpened(t *testing.T) {
	a, rt := agentDesktop(t, revier.StatusIdle)

	out, err := closeAgent(a, "demo:home:3", false)
	if err != nil {
		t.Fatalf("err = %v, want the agent closed", err)
	}
	if out != "closed the tab\n" {
		t.Errorf("output = %q, want the tab said closed", out)
	}
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"3", "4"}) {
		t.Errorf("panels closed = %v, want the agent and the shell beside it", rt.ClosedPanels)
	}
}

// An agent in the workspace's own tab closes as its panel alone: the shell
// the tab holds beside it stays, and the command says so.
func TestAgentCloseInTheWorkspacesOwnTabClosesTheAgentPanelAlone(t *testing.T) {
	a, rt := agentDesktop(t, revier.StatusIdle)

	out, err := closeAgent(a, "demo:home:2", false)
	if err != nil {
		t.Fatalf("err = %v, want the agent closed", err)
	}
	if out != "closed the agent panel\n" {
		t.Errorf("output = %q, want the agent panel said closed", out)
	}
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"2"}) {
		t.Errorf("panels closed = %v, want the agent's panel alone", rt.ClosedPanels)
	}
}

// A busy agent is refused and nothing closes, and so is one whose status is
// unknown, which may be busy; --force closes it.
func TestAgentCloseRefusesABusyAgentUnlessForced(t *testing.T) {
	for _, status := range []revier.Status{revier.StatusWorking, revier.StatusBlocked, revier.StatusUnknown} {
		a, rt := agentDesktop(t, status)

		out, err := closeAgent(a, "demo:home:3", false)
		if err == nil || !strings.Contains(err.Error(), "--force") || out != "" {
			t.Errorf("%s: err = %v, output = %q; want a refusal that names --force", status, err, out)
		}
		if len(rt.ClosedPanels) != 0 {
			t.Errorf("%s: panels closed = %v after the refusal, want none", status, rt.ClosedPanels)
		}

		if out, err := closeAgent(a, "demo:home:3", true); err != nil || out != "closed the tab\n" {
			t.Errorf("%s: forced: err = %v, output = %q; want the tab closed", status, err, out)
		}
		if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"3", "4"}) {
			t.Errorf("%s: forced: panels closed = %v, want the agent's tab", status, rt.ClosedPanels)
		}
	}
}

// The refusal of an agent whose status is unknown says how to find out what the
// agent does.
func TestAgentCloseOfAnUnknownAgentSaysToReadItsScreen(t *testing.T) {
	a, _ := agentDesktop(t, revier.StatusUnknown)

	_, err := closeAgent(a, "demo:home:3", false)
	if err == nil || !strings.Contains(err.Error(), "claude unknown") || !strings.Contains(err.Error(), "revier agent read <agent> --screen") {
		t.Errorf("err = %v, want the status, and the command that shows the screen", err)
	}
}

// goesDeaf is a runtime that lists once and fails from then on.
type goesDeaf struct {
	*hosttest.FakeRuntime
	listed bool
}

func (g *goesDeaf) Instances(ctx context.Context) ([]revier.Instance, error) {
	if g.listed {
		return nil, errors.New("no answer")
	}
	g.listed = true
	return g.FakeRuntime.Instances(ctx)
}

// A runtime that stops to list says nothing about the agent, so the close
// does not call it gone.
func TestAgentCloseCallsNoAgentGoneThatItCouldNotRead(t *testing.T) {
	a, rt := agentDesktop(t, revier.StatusIdle)
	a.core.Runtime = &goesDeaf{FakeRuntime: rt}

	_, err := closeAgent(a, "demo:home:3", false)
	if err == nil || errors.Is(err, core.ErrAgentGone) || !strings.Contains(err.Error(), "no answer") {
		t.Errorf("err = %v, want the runtime's own failure", err)
	}
}

// A panel that runs no agent is refused with that said, and nothing closes.
func TestAgentCloseRefusesAPanelThatRunsNoAgent(t *testing.T) {
	a, rt := agentDesktop(t, revier.StatusIdle)

	_, err := closeAgent(a, "demo:home:4", false)
	if err == nil || err.Error() != "demo:home:4: no agent runs in that panel" {
		t.Errorf("err = %v, want no agent said to run in the panel", err)
	}
	if len(rt.ClosedPanels) != 0 {
		t.Errorf("panels closed = %v, want none", rt.ClosedPanels)
	}
}

// shellTab is demo's home workspace on a fake runtime, holding panel 1, a
// shell, as the agent panel of a new tab is until its harness has started.
// open makes the app on it, for agentWait. Its core reads every testPoll.
func shellTab(t *testing.T) (*hosttest.FakeRuntime, func(context.Context, io.Writer) (*app, error)) {
	t.Helper()
	rt := hosttest.NewRuntime("hc")
	rt.Add("home", "", revier.Panel{ID: "1", Kind: revier.PanelShell, Title: "zsh", Command: []string{"zsh"}})
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "agent"}}, Poll: testPoll}
	a := withState(t, &app{cfg: &config.Config{}, cfgRoot: t.TempDir(), stateRoot: t.TempDir(), core: c, projects: []core.Project{demoProject(t)}}, &state.State{})
	return rt, func(_ context.Context, out io.Writer) (*app, error) {
		a.out = out
		return a, nil
	}
}

// The address agent new --no-focus prints names a shell until the harness
// starts in it: wait waits for that, then for the status. The agent goes idle
// only after the lookup that finds it busy, so the wait after the lookup is
// what sees it go idle.
func TestAgentWaitWaitsForTheHarnessToStart(t *testing.T) {
	rt, open := shellTab(t)
	go func() {
		time.Sleep(2 * testPoll)
		rt.Replace(revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "agent busy", Command: []string{"agent"}})
		time.Sleep(25 * testPoll)
		rt.Retitle("1", "agent idle")
	}()
	var out bytes.Buffer
	if err := agentWait(&out, []string{"demo:home:1", "--until", "idle", "--timeout", "10"}, open); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if strings.TrimSpace(out.String()) != "idle" {
		t.Errorf("wait printed %q, want idle", out.String())
	}
}

// A panel that never becomes an agent's ends the wait on its timeout, which
// says what the panel still is rather than a status it never had.
func TestAgentWaitOnAShellTimesOutSayingSo(t *testing.T) {
	_, open := shellTab(t)
	start := time.Now()
	err := agentWait(io.Discard, []string{"demo:home:1", "--until", "idle", "--timeout", "0.3"}, open)
	if !errors.Is(err, errWaitTimeout) || !errors.Is(err, core.ErrNotAgent) || !strings.Contains(err.Error(), "its foreground is a shell") {
		t.Fatalf("err = %v, want the timeout, saying the panel is still a shell", err)
	}
	if time.Since(start) < 300*time.Millisecond {
		t.Error("the wait gave up before its timeout")
	}
}

// A timeout too large to be a duration, infinite or not a number is refused
// before any host is asked: converted, it would end the wait at once or never.
func TestAgentWaitRefusesATimeoutItCannotWait(t *testing.T) {
	for _, timeout := range []string{"1e10", "inf", "NaN"} {
		opened := false
		open := func(context.Context, io.Writer) (*app, error) {
			opened = true
			return nil, errors.New("no host in this test")
		}
		err := agentWait(io.Discard, []string{"demo:home:1", "--until", "idle", "--timeout", timeout}, open)
		if err == nil || !strings.Contains(err.Error(), "--timeout") || opened {
			t.Errorf("--timeout %s: err = %v, opened = %v; want --timeout refused before any host is asked", timeout, err, opened)
		}
	}
}

// Only a panel address waits for its harness: a project with no agent in it
// fails at once, as prompt does.
func TestAgentWaitOnAProjectWithNoAgentFailsAtOnce(t *testing.T) {
	_, open := shellTab(t)
	err := agentWait(io.Discard, []string{"demo", "--until", "idle", "--timeout", "10"}, open)
	if !errors.Is(err, core.ErrNoAgent) {
		t.Fatalf("err = %v, want ErrNoAgent", err)
	}
}

// With --json, wait prints the id of the conversation the agent holds beside
// the status: how a script learns it for the agent it started. A harness that
// names none gives an empty id, which stays in the output for the script to
// read.
func TestAgentWaitJSONPrintsTheConversation(t *testing.T) {
	for _, session := range []revier.SessionID{"abc-123", ""} {
		rt := hosttest.NewRuntime("hc")
		rt.Add("home", "", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "agent", Command: []string{"agent"}})
		probe := &hosttest.FakeProbe{Harness: "agent", State: revier.AgentState{Harness: "agent", Status: revier.StatusIdle, Session: session}}
		c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}, Poll: testPoll}
		a := withState(t, &app{cfg: &config.Config{}, cfgRoot: t.TempDir(), stateRoot: t.TempDir(), core: c, projects: []core.Project{demoProject(t)}}, &state.State{})
		open := func(_ context.Context, out io.Writer) (*app, error) {
			a.out = out
			return a, nil
		}
		var out bytes.Buffer
		if err := agentWait(&out, []string{"demo:home:1", "--until", "idle", "--timeout", "10", "--json"}, open); err != nil {
			t.Fatalf("wait: %v", err)
		}
		var got map[string]string
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("wait printed %q, not JSON: %v", out.String(), err)
		}
		want := map[string]string{"status": "idle", "session": string(session)}
		if !maps.Equal(got, want) {
			t.Errorf("wait printed %v, want %v", got, want)
		}
	}
}

// severalAgents is the demo workspace with an agent in panels 1 and 2, each
// with a conversation, and a shell in 3, and an open for agentWait.
func severalAgents(t *testing.T, first, second string) (*hosttest.FakeRuntime, func(context.Context, io.Writer) (*app, error)) {
	t.Helper()
	rt := hosttest.NewRuntime("hc")
	rt.Add("home", "",
		revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "agent " + first, Command: []string{"agent"}, Vars: map[string]string{"session": "s1"}},
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "agent " + second, Command: []string{"agent"}, Vars: map[string]string{"session": "s2"}},
		revier.Panel{ID: "3", Kind: revier.PanelShell, Title: "zsh", Command: []string{"zsh"}})
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.SessionProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}}}, Poll: testPoll}
	a := withState(t, &app{cfg: &config.Config{}, stateRoot: t.TempDir(), core: c, projects: []core.Project{demoProject(t)}}, &state.State{})
	return rt, func(_ context.Context, out io.Writer) (*app, error) {
		a.out = out
		return a, nil
	}
}

// With several agents, wait names the one it ended on, and with --json its
// address beside what one agent gives.
func TestAgentWaitOnSeveralNamesTheOneItEndedOn(t *testing.T) {
	rt, open := severalAgents(t, "busy", "busy")
	listings := 0
	rt.OnInstances = func() {
		if listings++; listings == 3 {
			rt.Retitle("2", "agent done")
		}
	}
	args := []string{"demo:home:1", "demo:home:2", "--until", "stopped", "--timeout", "10"}
	var out bytes.Buffer
	if err := agentWait(&out, args, open); err != nil || out.String() != "demo:home:2 done\n" {
		t.Errorf("wait printed %q, %v; want demo:home:2 done", out.String(), err)
	}

	out.Reset()
	if err := agentWait(&out, append(args, "--json"), open); err != nil {
		t.Fatalf("wait --json: %v", err)
	}
	var got map[string]string
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("wait printed %q, not JSON: %v", out.String(), err)
	}
	if want := map[string]string{"address": "demo:home:2", "status": "done", "session": "s2"}; !maps.Equal(got, want) {
		t.Errorf("wait printed %v, want %v", got, want)
	}
}

// An agent that ends during the wait is a result: the others still work.
func TestAgentWaitOnSeveralSaysWhichIsGone(t *testing.T) {
	rt, open := severalAgents(t, "busy", "busy")
	listings := 0
	rt.OnInstances = func() {
		if listings++; listings == 2 {
			rt.Replace(revier.Panel{ID: "2", Kind: revier.PanelShell, Title: "zsh"})
		}
	}
	var out bytes.Buffer
	if err := agentWait(&out, []string{"demo:home:1", "demo:home:2", "--until", "stopped", "--timeout", "10"}, open); err != nil || out.String() != "demo:home:2 gone\n" {
		t.Errorf("wait printed %q, %v; want demo:home:2 gone", out.String(), err)
	}
}

// A timeout names each agent with the last status read. A panel whose harness
// never started has none, and does not end the wait.
func TestAgentWaitOnSeveralTimesOutNamingEach(t *testing.T) {
	_, open := severalAgents(t, "busy", "ask")
	var out bytes.Buffer
	err := agentWait(&out, []string{"demo:home:1", "demo:home:2", "demo:home:3", "--until", "idle", "--timeout", "0.3"}, open)
	if !errors.Is(err, errWaitTimeout) || !strings.HasSuffix(err.Error(), ": demo:home:1 working, demo:home:2 blocked, demo:home:3 unknown") {
		t.Errorf("err = %v, want the timeout, naming each agent with its status", err)
	}
	if status, _ := outcome(err); status != exitTimeout || out.Len() > 0 {
		t.Errorf("exit %d and %q on stdout, want %d and nothing", status, out.String(), exitTimeout)
	}
}

// An agent whose program ended before the wait is gone at once among several,
// and an error alone.
func TestAgentWaitOnAnAgentThatEndedBefore(t *testing.T) {
	rt, open := severalAgents(t, "busy", "idle")
	rt.Replace(revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "agent idle", Command: []string{"agent"}, Ended: true})
	var out bytes.Buffer
	if err := agentWait(&out, []string{"demo:home:1", "demo:home:2", "--until", "idle", "--timeout", "10"}, open); err != nil || out.String() != "demo:home:2 gone\n" {
		t.Errorf("wait printed %q, %v; want demo:home:2 gone", out.String(), err)
	}
	err := agentWait(io.Discard, []string{"demo:home:2", "--until", "idle", "--timeout", "10"}, open)
	if !errors.Is(err, core.ErrAgentGone) || !strings.Contains(err.Error(), "its program ended") {
		t.Errorf("wait on it alone = %v, want ErrAgentGone with the reason", err)
	}
}

// A timeout while the runtime does not answer says so, and not the status it
// read before.
func TestAgentWaitTimesOutSayingTheRuntimeDoesNotAnswer(t *testing.T) {
	for _, addresses := range [][]string{{"demo:home:1"}, {"demo:home:1", "demo:home:2"}} {
		rt, open := severalAgents(t, "busy", "busy")
		listings := 0
		rt.OnInstances = func() {
			if listings++; listings == 2 {
				rt.SetInstancesErr(errors.New("connection reset"))
			}
		}
		err := agentWait(io.Discard, append(addresses, "--until", "idle", "--timeout", "0.3"), open)
		if !errors.Is(err, errWaitTimeout) || !strings.Contains(err.Error(), "hc does not answer") || !strings.Contains(err.Error(), "connection reset") || strings.Contains(err.Error(), "working") {
			t.Errorf("wait on %v = %v, want the timeout with the runtime's error alone", addresses, err)
		}
	}
}

// An address that names no agent at the start is an error, although another
// agent matches already.
func TestAgentWaitOnSeveralRefusesAnAddressThatNamesNoAgent(t *testing.T) {
	_, open := severalAgents(t, "idle", "idle")
	for _, address := range []string{"nosuch", "demo:home:9"} {
		var out bytes.Buffer
		err := agentWait(&out, []string{"demo:home:1", address, "--until", "idle", "--timeout", "10"}, open)
		if err == nil || errors.Is(err, errWaitTimeout) || !strings.Contains(err.Error(), address) || out.Len() > 0 {
			t.Errorf("wait on %s: err = %v, printed %q; want it refused by name", address, err, out.String())
		}
	}
}

// focusedOther is two open workspaces, demo's and other's. other's is
// focused and other is the project revier acted on last, so the focused
// window and the last project both answer other. It returns demo's home.
func focusedOther(t *testing.T) (*app, *hosttest.FakeRuntime, core.Project, revier.TargetRef) {
	t.Helper()
	demo := demoProject(t)
	other := core.PrepareProject(revier.Project{Name: "other", Path: t.TempDir(), Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "other", Launch: []string{"x"}, Match: revier.Match{Title: "^other$"}}},
	}})
	rt := hosttest.NewRuntime("hc")
	home := rt.Add("home", "")
	rt.SetFocus(rt.Add("other", ""))
	a := withState(t, &app{cfg: &config.Config{}, projects: []core.Project{demo, other}, stateRoot: t.TempDir(), core: &core.Core{Runtime: rt, View: rt}}, &state.State{Current: other.Name})
	return a, rt, demo, home
}

// Without -p, --panel and --dir, a tab is asked for from the working
// directory: one in no project fails with core.ErrNoProject and opens no tab,
// though the focused window and the last project answer other.
func TestATabFromAWorkingDirectoryInNoProjectFails(t *testing.T) {
	a, rt, _, _ := focusedOther(t)
	nowhere := t.TempDir()
	t.Chdir(nowhere)

	err := a.newShell(t.Context(), "", "", "", false)
	if !errors.Is(err, core.ErrNoProject) || !strings.Contains(err.Error(), nowhere) {
		t.Errorf("shell new in %s: err = %v, want core.ErrNoProject naming the directory", nowhere, err)
	}
	if len(rt.Tabs) != 0 {
		t.Errorf("tabs = %+v, want none", rt.Tabs)
	}
}

// Without -p, --panel and --dir, a tab opens in the project of the working
// directory, not in the focused window's or the last one.
func TestATabOpensInTheProjectOfItsWorkingDirectory(t *testing.T) {
	a, rt, demo, home := focusedOther(t)
	t.Chdir(demo.Path)

	if err := a.newShell(t.Context(), "", "", "", false); err != nil {
		t.Fatalf("shell new in %s: %v", demo.Path, err)
	}
	if len(rt.Tabs) != 1 || rt.Tabs[0].Ref != home {
		t.Errorf("tabs = %+v, want one in %v", rt.Tabs, home)
	}
}

// -p :<target> names a target and no project: the tab opens in that target
// of the working directory's project.
func TestATabForATargetAloneOpensInTheProjectOfItsWorkingDirectory(t *testing.T) {
	a, rt, demo, _ := focusedOther(t)
	diff := rt.Add("diff", "")
	t.Chdir(demo.Path)

	if err := a.newShell(t.Context(), ":diff", "", "", false); err != nil {
		t.Fatalf("shell new -p :diff in %s: %v", demo.Path, err)
	}
	if len(rt.Tabs) != 1 || rt.Tabs[0].Ref != diff {
		t.Errorf("tabs = %+v, want one in %v", rt.Tabs, diff)
	}
}

// Without -p and --panel, a tab asked for with --dir opens in the project
// --dir is in, not in the one of the working directory or the focused
// window's.
func TestATabFromADirOpensInItsProject(t *testing.T) {
	a, rt, demo, home := focusedOther(t)
	t.Chdir(t.TempDir())

	if err := a.newShell(t.Context(), "", "", demo.Path, false); err != nil {
		t.Fatalf("shell new --dir %s: %v", demo.Path, err)
	}
	if len(rt.Tabs) != 1 || rt.Tabs[0].Ref != home {
		t.Errorf("tabs = %+v, want one in %v", rt.Tabs, home)
	}
}

// An agent that exits on the prompt fails as a gone agent, not as exit 7: no
// panel is left to check before a second prompt.
func TestAgentPromptToAnAgentThatExitsIsNoExitSeven(t *testing.T) {
	a, rt := agentDesktop(t, revier.StatusIdle)
	a.core.Poll = time.Millisecond
	a.core.Runtime = goneAfterEnter{rt}
	open := func(context.Context, io.Writer) (*app, error) { return a, nil }

	err := agentPrompt(io.Discard, []string{"demo:home:2", "hello"}, open)
	if !errors.Is(err, core.ErrAgentGone) {
		t.Fatalf("err = %v, want core.ErrAgentGone", err)
	}
	if status, say := outcome(err); status != 1 || !say {
		t.Errorf("outcome = %d, %v; want 1 and the message", status, say)
	}
}

// goneAfterEnter is a runtime whose agent exits on the Enter of a prompt.
type goneAfterEnter struct{ *hosttest.FakeRuntime }

func (g goneAfterEnter) SendText(ctx context.Context, ref revier.TargetRef, panel revier.PanelID, text string) error {
	err := g.FakeRuntime.SendText(ctx, ref, panel, text)
	if text == "\r" {
		g.Remove(ref)
	}
	return err
}

// With outside "agent", in a kitty window that is no project's workspace, a
// named agent's key opens a tab of that agent of config.toml in the window's
// directory.
func TestTabAtAPanelOutsideAWorkspaceRunsTheAgentTheKeyAsksFor(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	dir := t.TempDir()
	rt.Add("a terminal of no project", "", revier.Panel{ID: "3", Dir: dir})
	cfg := &config.Config{Terminal: config.Terminal{Outside: core.OutsideAgent}, Agents: []map[string]any{
		{"name": "claude", "command": []any{"claude"}},
		{"name": "dtop", "command": []any{"dtop", "--fast"}},
	}}
	a := withState(t, &app{cfg: cfg, projects: []core.Project{demoProject(t)}, stateRoot: t.TempDir(), core: &core.Core{Runtime: rt, View: rt}}, &state.State{})

	if err := a.agentTab(t.Context(), "", "3", "", core.Resume{Agent: "dtop"}, false); err != nil {
		t.Fatalf("agent new dtop --panel 3: %v", err)
	}
	if len(rt.Tabs) != 1 {
		t.Fatalf("tabs = %+v, want one", rt.Tabs)
	}
	if p := rt.Tabs[0].Real.Panels[0]; p.Kind != revier.PanelAgent || !slices.Equal(p.Command, []string{"dtop", "--fast"}) || p.Dir != dir {
		t.Errorf("panel = %+v, want the dtop agent in %s", p, dir)
	}
}

// Outside a workspace no tab resumes a conversation, so --resume there warns
// that it was not resumed, whatever outside opens; without --resume nothing is said.
func TestTabAtAPanelOutsideAWorkspaceSaysItDidNotResume(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	rt.Add("a terminal of no project", "", revier.Panel{ID: "3", Dir: t.TempDir()})
	a := withState(t, &app{projects: []core.Project{demoProject(t)}, stateRoot: t.TempDir(), core: &core.Core{Runtime: rt, View: rt}}, &state.State{})
	ctx := t.Context()
	for _, outside := range []core.Outside{core.OutsideTab, core.OutsideNone, core.OutsideAgent} {
		a.cfg = &config.Config{Terminal: config.Terminal{Outside: outside}, Agents: []map[string]any{{"name": "claude", "command": []any{"claude"}}}}
		for _, r := range []core.Resume{{Session: "abc-123"}, {}} {
			printed, err := stderrOf(t, func() error { return a.agentTab(ctx, "", "3", "", r, false) })
			if err != nil {
				t.Fatalf("outside %s, --resume %q: %v", outside, r.Session, err)
			}
			want := ""
			if r.Session != "" {
				want = "revier: warning: abc-123 was not resumed (no workspace holds panel 3)\n"
			}
			if printed != want {
				t.Errorf("outside %s, --resume %q: stderr = %q, want %q", outside, r.Session, printed, want)
			}
		}
	}
}

// A dry run of the agents names each agent's row by the agent, so the row
// does not say that it holds an agent too; and it says that the shutdown
// saves the session first.
func TestADryRunOfTheAgentsSaysEachRowOnce(t *testing.T) {
	a, _ := agentDesktop(t, revier.StatusIdle)

	out := output(t, a, func() error { return cmdShutdown(t.Context(), a, []string{"--dry-run", "--agents"}) })
	if strings.Contains(out, "agent in it") || !strings.Contains(out, "claude") {
		t.Errorf("output = %q, want each agent's row with no agent in it", out)
	}
	if !strings.HasSuffix(out, "the shutdown saves the session first, when it changed\n") {
		t.Errorf("output = %q, want the save said last", out)
	}
}

// A script's empty variable is no conversation and no directory: read as no
// flag, it started an agent that knows nothing, or resumed in the project's
// checkout. Both are refused before a host is asked.
func TestAgentNewRefusesAnEmptyResumeAndItsEmptyDir(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--resume", ""}, "--resume: it names no conversation"},
		{[]string{"--resume", "abc-123", "--dir", ""}, "--dir: it names no directory"},
	} {
		if err := cmdAgentNew(io.Discard, append([]string{"-p", "demo"}, c.args...)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("agent new %q: err = %v, want %q", c.args, err, c.want)
		}
	}
}

// wedgedCore points revier at an hc core that never answers: a socket that
// accepts every connection and says nothing on it, so every call to
// hc hangs. It stands in for a core that stopped
// responding, which a host call gives up on only after its wait for the hello.
func wedgedCore(t *testing.T) {
	t.Helper()
	testenv.Tool(t, "herdr-core", "exit 1")
	sock := listen(t, func(conn net.Conn) { t.Cleanup(func() { _ = conn.Close() }) })
	t.Setenv("HC_SOCKET", sock)
	root := configRoot(t, "[hosts]\nview = [\"none\"]\nwindow = [\"none\"]\n", map[string]string{
		"demo.toml": strings.ReplaceAll(projectTOML, "%PATH%", t.TempDir()),
	})
	t.Setenv("REVIER_STATE_HOME", filepath.Join(root, "state"))
}

// The timeout covers finding the agent, not only waiting on it: a host that
// never answers the lookup still ends the wait on time, with the timeout's
// status.
func TestAgentWaitTimesOutOnAHostThatNeverAnswers(t *testing.T) {
	wedgedCore(t)
	start := time.Now()
	err := run(io.Discard, []string{"agent", "wait", "demo", "--until", "idle", "--timeout", "0.3"})
	if !errors.Is(err, errWaitTimeout) {
		t.Fatalf("err = %v, want the timeout, which exits %d", err, exitTimeout)
	}
	if !strings.Contains(err.Error(), "hc does not answer") {
		t.Errorf("err = %v, want that hc does not answer", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Error("the wait outlived its timeout")
	}
}

// A prompt has a bound of its own, so a host that never answers fails it
// rather than holding the script that called it for good.
func TestAgentPromptGivesUpOnAHostThatNeverAnswers(t *testing.T) {
	wedgedCore(t)
	old := promptWait
	promptWait = 300 * time.Millisecond
	t.Cleanup(func() { promptWait = old })
	start := time.Now()
	if err := run(io.Discard, []string{"agent", "prompt", "demo", "hello"}); err == nil {
		t.Fatal("prompt succeeded against a host that never answered")
	}
	if time.Since(start) > 5*time.Second {
		t.Error("the prompt outlived its bound")
	}
}
