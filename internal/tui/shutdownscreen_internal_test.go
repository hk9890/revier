package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/testenv"
)

// projectShutdown is the confirm of demo's shutdown, opened from the screen
// back, with the plan of the survey it asks for.
func projectShutdown(t *testing.T, sf surface, back screen) *shutdown {
	t.Helper()
	s := &shutdown{project: "demo", scope: core.ShutdownAll, pauses: &core.PauseScope{Project: "demo"}, back: back}
	msg, ok := s.survey(sf.core, sf.projects)().(plannedMsg)
	if !ok || msg.project != "demo" || len(msg.plans) != len(projectParts) {
		t.Fatalf("answer = %+v, want a plan for each part of demo", msg)
	}
	s.takePlans(msg.plans)
	return s
}

// The shutdown confirm runs with no root model: each way out of it unrun
// writes that it was declined, once, and asks the surface for its own thing.
func TestEachWayOutOfTheShutdownConfirmDeclinesItOnce(t *testing.T) {
	sf, _ := agentSurface(t, "agent busy")
	back := &sessionsScreen{}
	press := func(s *shutdown, k tea.KeyPressMsg) effect {
		t.Helper()
		res, cmd := s.key(sf, pressedKey(k))
		if cmd != nil || s.running {
			t.Errorf("a press on the confirm ran something, want it declined")
		}
		return res.then
	}
	for name, c := range map[string]struct {
		press tea.KeyPressMsg
		want  effect
	}{
		"Esc":    {tea.KeyPressMsg{Code: tea.KeyEscape}, shutLeft{to: back}},
		"Cancel": {tea.KeyPressMsg{Code: tea.KeyEnter}, shutLeft{to: back}},
		"ctrl+c": {tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}, quits{}},
		"alt+p":  {tea.KeyPressMsg{Code: 'p', Mod: tea.ModAlt}, pausesFirst{scope: core.PauseScope{Project: "demo"}, to: back}},
	} {
		t.Run(name, func(t *testing.T) {
			s := projectShutdown(t, sf, back)
			if s.row != s.cancelRow() {
				t.Fatalf("row = %d, want the cursor on Cancel over a working agent", s.row)
			}
			logged := testenv.CaptureLog(t)
			if got := press(s, c.press); got != c.want {
				t.Errorf("asked %+v, want %+v", got, c.want)
			}
			if n := strings.Count(logged.String(), `"msg":"shutdown declined"`); n != 1 {
				t.Errorf("log = %s, want the shutdown declined once", logged.String())
			}
		})
	}
}

// A close refused because an agent turned busy asks again over the new plan
// with the cursor on Cancel, so the next Enter leaves it unrun.
func TestARefusedShutdownAsksAgainOnCancel(t *testing.T) {
	idle, _ := agentSurface(t, "agent idle")
	back := &sessionsScreen{}
	s := projectShutdown(t, idle, back)
	if s.row != 0 || strings.Contains(s.choices(idle.projects)[0], "anyway") {
		t.Fatalf("row = %d of %q, want the cursor on the shutdown", s.row, s.choices(idle.projects))
	}
	s.reading = true

	busy, _ := agentSurface(t, "agent busy")
	s.asksAgain(projectShutdown(t, busy, back).plan)
	if s.row != s.cancelRow() || s.reading {
		t.Errorf("row = %d, reading = %v, want Cancel under the cursor and in view", s.row, s.reading)
	}
	if text := ansi.Strip(s.body(busy).text); !strings.Contains(text, "Shut down demo anyway") || !strings.Contains(text, "1 working") {
		t.Errorf("body = %q, want the agent counted and the choice to close anyway", text)
	}
	if res, cmd := s.key(busy, pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter})); res.then != (shutLeft{to: back}) || cmd != nil {
		t.Errorf("Enter = %+v, want the confirm left", res)
	}
}
