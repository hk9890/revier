package tui_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// pauseSurface is the surface over one project whose workspace holds an
// agent, busy in the conversation s1, read by a probe a pause can ask.
func pauseSurface(t *testing.T) (*hosttest.FakeRuntime, *hosttest.FakeLedger, revier.TargetRef, func() []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	ref := rt.Add("session:demo", "", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "agent busy", Command: []string{"agent"}, PID: 11, Vars: map[string]string{"session": "s1"}})
	projects := func() []core.Project {
		return []core.Project{core.PrepareProject(revier.Project{Name: "demo", Path: t.TempDir(), Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{Launch: []string{"kitty"}, Match: revier.Match{Title: "^session:demo$"}}},
		}})}
	}
	return rt, &hosttest.FakeLedger{}, ref, projects
}

// alt+p asks the working agent to stop and lists it on a screen of the
// surface's own; the screen follows it to stopped, and says a shutdown is
// safe then.
func TestPauseScreenAsksTheWorkingAgentAndFollowsIt(t *testing.T) {
	rt, l, _, projects := pauseSurface(t)
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.SessionProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}, Steer: true}}, Ledger: l, Poll: time.Millisecond}
	m := refreshed(t, c, projects(), t.TempDir(), nil)

	m, cmd := press(m, "alt+p")
	m = run(m, cmd)
	if len(rt.Sent) != 2 || rt.Sent[0].Text != core.StopPrompt {
		t.Fatalf("sent %+v, want the stop prompt and its Enter", rt.Sent)
	}
	if s := screen(m); !strings.Contains(s, "Pause") || !strings.Contains(s, "stopping") || !strings.Contains(s, "demo:home:1") {
		t.Errorf("screen = %q, want the pause screen with the agent stopping", s)
	}

	rt.Retitle("1", "agent idle")
	next, cmd := m.Update(m.Survey()())
	m = run(next.(tui.Model), cmd)
	if s := screen(m); !strings.Contains(s, "1 stopped") || strings.Contains(s, "stopping") {
		t.Errorf("screen = %q, want the agent stopped", s)
	}
	if len(rt.Sent) != 2 {
		t.Errorf("sent %+v, want no second prompt", rt.Sent)
	}
}

// After a restart, the surface asks the agent the pause stopped to continue,
// on any screen, and the pause ends.
func TestTheSurfaceAsksARestartedAgentToContinue(t *testing.T) {
	rt, l, ref, projects := pauseSurface(t)
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.SessionProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}, Steer: true}}, Ledger: l, Poll: time.Millisecond}
	c.Pause(t.Context(), c.Survey(t.Context(), projects()))
	// The shutdown closes it.
	c.ClosedPaused(core.Closed{{CloseStep: core.CloseStep{Agents: []revier.AgentView{{State: revier.AgentState{Session: "s1"}}}}}})

	rt.Remove(ref)
	rt.Add("session:demo", "", revier.Panel{ID: "9", Kind: revier.PanelTool, Title: "agent idle", Command: []string{"agent"}, PID: 99, Vars: map[string]string{"session": "s1"}})
	// The first survey's own tend, which refreshed would drop.
	m, _ := clocked(tui.NewWithoutWaits(c, projects(), t.TempDir(), configHome(), &config.Config{}, time.Millisecond, theme.Default(), "").StaticCursors())
	next, cmd := m.Update(m.Survey()())
	run(next.(tui.Model), cmd)

	if last := rt.Sent[len(rt.Sent)-2]; last.Panel != "9" || last.Text != core.ContinuePrompt {
		t.Errorf("last prompt %+v, want the continue prompt in panel 9", last)
	}
	if len(l.State().Paused) != 0 {
		t.Errorf("paused = %+v, want the pause ended", l.State().Paused)
	}
}

// pauseCoreOn is the core over the pause surface's runtime and ledger.
func pauseCoreOn(rt *hosttest.FakeRuntime, l *hosttest.FakeLedger) *core.Core {
	return &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.SessionProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}, Steer: true}}, Ledger: l, Poll: time.Millisecond}
}

// alt+p on the sessions screen opens the pause, as its button says.
func TestAltPOnTheSessionsScreenOpensThePause(t *testing.T) {
	rt, l, _, projects := pauseSurface(t)
	m := refreshed(t, pauseCoreOn(rt, l), projects(), t.TempDir(), nil)
	m, _ = press(m, "alt+s")
	m, cmd := press(m, "alt+p")
	m = run(m, cmd)
	if s := screen(m); !strings.Contains(s, "stopping") || len(rt.Sent) != 2 {
		t.Errorf("screen = %q, sent %+v; want the pause screen and the agent asked", s, rt.Sent)
	}
}

// ctrl+c quits from the pause screen, as its footer says.
func TestCtrlCQuitsFromThePauseScreen(t *testing.T) {
	rt, l, _, projects := pauseSurface(t)
	m := refreshed(t, pauseCoreOn(rt, l), projects(), t.TempDir(), nil)
	m, cmd := press(m, "alt+p")
	m = run(m, cmd)
	if _, cmd := send(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); cmd == nil || cmd() != (tea.QuitMsg{}) {
		t.Error("ctrl+c on the pause screen did not quit")
	}
}

// alt+p before the first survey asks the agents once the survey answers,
// and says it waits for it rather than that a shutdown is safe.
func TestAPauseAskedBeforeTheFirstSurveyRunsOnIt(t *testing.T) {
	rt, l, _, projects := pauseSurface(t)
	c := pauseCoreOn(rt, l)
	m, _ := clocked(tui.NewWithoutWaits(c, projects(), t.TempDir(), configHome(), &config.Config{}, time.Millisecond, theme.Default(), "").StaticCursors())
	m, _ = press(m, "alt+p")
	if s := screen(m); !strings.Contains(s, "waiting for the first survey") || len(rt.Sent) != 0 {
		t.Fatalf("screen = %q, sent %+v; want the wait said and nothing sent", s, rt.Sent)
	}
	next, cmd := m.Update(m.Survey()())
	run(next.(tui.Model), cmd)
	if len(rt.Sent) != 2 || rt.Sent[0].Text != core.StopPrompt {
		t.Errorf("sent %+v, want the stop prompt after the first survey", rt.Sent)
	}
}

// alt+x before the first survey ends the pause alt+p asked for: the survey
// asks no agent.
func TestAPauseEndedBeforeTheFirstSurveyAsksNoAgent(t *testing.T) {
	rt, l, _, projects := pauseSurface(t)
	m, _ := clocked(tui.NewWithoutWaits(pauseCoreOn(rt, l), projects(), t.TempDir(), configHome(), &config.Config{}, time.Millisecond, theme.Default(), "").StaticCursors())
	m, _ = press(m, "alt+p")
	m, _ = press(m, "alt+x")

	next, cmd := m.Update(m.Survey()())
	run(next.(tui.Model), cmd)
	if len(rt.Sent) != 0 || len(l.State().Paused) != 0 {
		t.Errorf("sent %+v, paused %+v; want nothing sent and no pause", rt.Sent, l.State().Paused)
	}
}

// A pause out when alt+x ended it leaves no pause behind when it answers:
// the end cancelled it, so it records nothing after the end.
func TestAPauseOutWhenItEndedLeavesNoPause(t *testing.T) {
	rt, l, _, projects := pauseSurface(t)
	m := refreshed(t, pauseCoreOn(rt, l), projects(), t.TempDir(), nil)
	m, out := press(m, "alt+p")
	m, _ = press(m, "alt+x")

	m = run(m, out)
	if len(l.State().Paused) != 0 {
		t.Errorf("paused = %+v, want the pause ended", l.State().Paused)
	}
	if s := screen(m); strings.Contains(s, "stopping") {
		t.Errorf("screen = %q, want no agent of the ended pause", s)
	}
}

// alt+p right after alt+x starts a new pause, which the answer of the one
// ended does not undo.
func TestAPauseAskedAgainAfterAnEndRuns(t *testing.T) {
	rt, l, _, projects := pauseSurface(t)
	m := refreshed(t, pauseCoreOn(rt, l), projects(), t.TempDir(), nil)
	m, ended := press(m, "alt+p")
	m, _ = press(m, "alt+x")
	m, again := press(m, "alt+p")
	if again == nil {
		t.Fatal("alt+p after alt+x asked nothing")
	}

	m = run(m, again)
	m = run(m, ended)
	if len(rt.Sent) != 2 || len(l.State().Paused) != 1 {
		t.Errorf("sent %+v, paused %+v; want one stop prompt and the new pause kept", rt.Sent, l.State().Paused)
	}
	if s := screen(m); !strings.Contains(s, "stopping") {
		t.Errorf("screen = %q, want the new pause's agent stopping", s)
	}
}

// The pause screen scrolls when its agents do not fit: the last one is
// reached with the keys.
func TestThePauseScreenScrolls(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	var panels []revier.Panel
	for i := range 30 {
		id := fmt.Sprint(i + 1)
		panels = append(panels, revier.Panel{ID: revier.PanelID(id), Kind: revier.PanelTool, Title: "agent busy", Command: []string{"agent"}, PID: 100 + i, Vars: map[string]string{"session": "s" + id}})
	}
	rt.Add("session:demo", "", panels...)
	_, l, _, projects := pauseSurface(t)
	m := resize(refreshed(t, pauseCoreOn(rt, l), projects(), t.TempDir(), nil), 140, 20)
	m, cmd := press(m, "alt+p")
	m = run(m, cmd)
	if strings.Contains(screen(m), "demo:home:30") {
		t.Fatalf("screen = %q, want the last agent below the body", screen(m))
	}

	m, _ = press(m, "end")
	if s := screen(m); !strings.Contains(s, "demo:home:30") {
		t.Errorf("screen after end = %q, want the last agent", s)
	}
}
