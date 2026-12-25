package tui

import (
	"image/color"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/curtain"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/statusrun"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// curtainServer is a curtain server on a real socket, in a runtime directory
// of the test's own.
func curtainServer(t *testing.T) *curtain.Server {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", testenv.SocketDir(t))
	s, err := curtain.Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// bare is a model built field by field, as a test that needs only a few of
// them builds it, with the screens New would give it: Model holds them by
// pointer.
func bare(m Model) Model {
	m.machines, m.sessions, m.config, m.proj, m.agents, m.create, m.logs, m.fscreen = &machinesScreen{}, &sessionsScreen{}, &configScreen{}, &projectScreen{}, &agentList{}, &createScreen{}, &logsScreen{}, &filterScreen{}
	m.shut, m.pause, m.resume, m.restoreAsk = &shutdown{}, &pauseScreen{}, &resumeScreen{}, &restoreConfirm{}
	return m
}

// shutRowsText is the text of the shutdown confirm.
func shutRowsText(m Model) string {
	text, _ := m.shut.text(m.surface())
	return text
}

// onTerminal is a model over projects, with its state under root, on a terminal
// of w by h cells.
func onTerminal(t *testing.T, projects []core.Project, root string, w, h int) Model {
	t.Helper()
	m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, projects, root, t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return next.(Model)
}

// agentSurface is what a screen reads of a surface over the project demo, whose
// home target runs one agent, as busy as the panel's title says: "agent busy"
// works. The runtime is the one the agent runs in.
func agentSurface(t *testing.T, title string) (surface, *hosttest.FakeRuntime) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: title, Command: []string{"agent"}, PID: 11})
	c := &core.Core{
		Runtime: rt, View: rt, Ledger: &hosttest.FakeLedger{}, Poll: time.Millisecond,
		Probes: []revier.AgentProbe{hosttest.SessionProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}, Steer: true}},
	}
	projects := core.Prepare([]revier.Project{{Name: "demo", Path: t.TempDir(), Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{Launch: []string{"kitty"}, Match: revier.Match{Title: "^session:demo$"}}},
	}}})
	r := c.SurveyToClose(t.Context(), projects, "")
	th := theme.Default()
	return surface{
		theme: th, spun: th, keys: newKeyMap(nil), core: c, stateRoot: t.TempDir(), projects: projects,
		views: r.Views, local: r, settled: core.Settled{Surveyed: true}, list: 60, pane: 60, rows: 30, page: 5, room: 20, life: t.Context(),
	}, rt
}

// fold is a press as it reaches the screens: folded as Update folds it.
func fold(k tea.KeyPressMsg) keyPress {
	folded, _ := legacyKey(k)
	return pressedKey(folded)
}

// alphaInfo is the status place of project alpha's pane.
var alphaInfo = statusKey{at: core.StatusProject, project: "alpha"}

func texts(segs []statusrun.Segment) []string {
	var out []string
	for _, s := range segs {
		out = append(out, s.Text)
	}
	return out
}

// sameColor reports whether two colours are one, by their RGBA.
func sameColor(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == b
	}
	r1, g1, b1, a1 := a.RGBA()
	r2, g2, b2, a2 := b.RGBA()
	return r1 == r2 && g1 == g2 && b1 == b2 && a1 == a2
}

func spinModel(t *testing.T, status revier.Status) Model {
	t.Helper()
	m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, nil, "", t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	m.views = []revier.ProjectView{{Agents: []revier.AgentView{{State: revier.AgentState{Status: status}}}}}
	m.spinning = true
	return m
}

func tagList(pairs ...string) []core.Tag {
	var out []core.Tag
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, core.Tag{Key: pairs[i], Value: pairs[i+1]})
	}
	return out
}
