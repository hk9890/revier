package tui_test

import (
	"strings"
	"testing"
	"time"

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

	rt.Remove(ref)
	rt.Add("session:demo", "", revier.Panel{ID: "9", Kind: revier.PanelTool, Title: "agent idle", Command: []string{"agent"}, PID: 99, Vars: map[string]string{"session": "s1"}})
	// The first survey's own tend, which refreshed would drop.
	m, _ := clocked(tui.NewWithoutWaits(c, projects(), t.TempDir(), &config.Config{}, time.Millisecond, theme.Default(), "").StaticCursors())
	next, cmd := m.Update(m.Survey()())
	run(next.(tui.Model), cmd)

	if last := rt.Sent[len(rt.Sent)-2]; last.Panel != "9" || last.Text != core.ContinuePrompt {
		t.Errorf("last prompt %+v, want the continue prompt in panel 9", last)
	}
	if len(l.State().Paused) != 0 {
		t.Errorf("paused = %+v, want the pause ended", l.State().Paused)
	}
}
