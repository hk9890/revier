package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// The pause confirm runs with no root model: Enter types the stop message
// into the working agent, no press is taken while it asks, and Esc goes back
// to the screen it was opened from.
func TestThePauseConfirmAsksWithNoRootModel(t *testing.T) {
	sf, rt := agentSurface(t, "agent busy")
	sf.err = errors.New("boom")
	sessions := &sessionsScreen{}
	p := &pauseScreen{scope: core.PauseScope{Project: "demo"}, back: sessions}
	p.plan(sf)
	if text := ansi.Strip(p.body(sf).text); !strings.Contains(text, "asks 1") || !strings.Contains(text, "Pause demo") {
		t.Errorf("body = %q, want the one agent it asks and the choice", text)
	}

	if res, _ := p.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyPgDown})); res.scroll != sf.page || res.err != nil {
		t.Errorf("result = %+v, want a page scrolled and the footer's error gone", res)
	}
	if res, _ := p.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEscape})); res.then != (goes{to: sessions}) {
		t.Errorf("result = %+v, want Esc back on the sessions", res)
	}

	res, cmd := p.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
	if !p.asking || res.then != nil || cmd == nil {
		t.Fatalf("asking = %v, result = %+v, want the pause to run on the confirm", p.asking, res)
	}
	if res, _ := p.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEscape})); res.then != nil {
		t.Errorf("result = %+v, want no press taken while it asks", res)
	}
	msg, ok := cmd().(pausedMsg)
	if !ok || len(msg.rows) != 1 || msg.rows[0].Err != "" {
		t.Errorf("answer = %+v, want the one agent asked", msg)
	}
	if len(rt.Sent) == 0 || rt.Sent[0].Text != core.StopPrompt {
		t.Errorf("sent %+v, want the stop message", rt.Sent)
	}
}

// A pause that asks no agent keeps the cursor on Cancel, so Enter goes back
// and types nothing.
func TestAPauseThatAsksNobodyStaysOnCancel(t *testing.T) {
	sf, rt := agentSurface(t, "agent idle")
	p := &pauseScreen{scope: core.PauseScope{Project: "demo"}}
	p.plan(sf)
	p.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyUp}))
	if p.row != pauseCancelRow {
		t.Errorf("row = %d, want the cursor held on Cancel", p.row)
	}
	if res, cmd := p.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter})); res.then != (goes{}) || cmd != nil || len(rt.Sent) != 0 {
		t.Errorf("result = %+v, sent %+v, want Enter back on the surface with nothing typed", res, rt.Sent)
	}
}

// With no pane, the plan under the choices stands in the column of the lines
// around it, within the terminal, and the message has the pane's heading over
// it: with none it reads as an instruction to the person.
func TestTheNarrowPausePlanStandsInThePagesColumn(t *testing.T) {
	sf, _ := agentSurface(t, "agent busy")
	sf.pane = 0
	long := revier.ProjectName("observability-platform-metrics-and-tracing-collector-of-the-platform-team-001")
	for _, project := range []revier.ProjectName{"demo", long} {
		p := &pauseScreen{rows: []core.PauseRow{
			{Project: project, Address: string(project) + ":home", Harness: "agent", Status: revier.StatusWorking, Verb: core.PauseAsk},
			{Project: project, Address: string(project) + ":t2", Harness: "agent", Verb: core.PauseSkip, Reason: "its state cannot be read"},
		}}
		for _, width := range []int{38, 60, 80} {
			sf.list = width
			body := ansi.Strip(p.body(sf).text)
			if !strings.Contains(body, "\n "+string(project)[:4]) {
				t.Errorf("at %d columns:\n%s\nwant the project a column in", width, body)
			}
			for line := range strings.Lines(body) {
				if line = strings.TrimSuffix(line, "\n"); lipgloss.Width(line) > width || line != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "▌") {
					t.Errorf("at %d columns the line %q, want it a column in and within the terminal", width, line)
				}
			}
			if _, after, _ := strings.Cut(body, "\n\n Message ─"); !strings.HasPrefix(strings.TrimLeft(after, "─"), "\n revier: finish the step") {
				t.Errorf("at %d columns:\n%s\nwant the heading over the message", width, body)
			}
		}
	}
}
