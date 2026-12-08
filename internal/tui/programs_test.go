package tui_test

import (
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// A program that is no agent shows on its row in the pane: its name, its
// record's own word and its message. It is no agent, so the agent list does
// not hold it.
func TestAProgramThatIsNoAgentShowsItsStateInThePaneAndNotInTheAgentList(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "kitty",
		revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"},
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "terraform", Command: []string{"terraform", "apply"},
			ProgramStatus: []revier.ProgramStatus{{State: "blocked", App: "terraform", Msg: "apply?"}}})
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{&hosttest.FakeProbe{
		Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Activity: "at rest"},
	}}}
	projects := core.Prepare([]revier.Project{{Name: "demo", Path: "/p/demo", Targets: []revier.Target{{
		Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Launch: []string{"x"}, Match: revier.Match{Title: "^session:demo$"}}}}}})
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 140, 40)

	var row string
	for _, line := range strings.Split(pane(m), "\n") {
		if strings.Contains(line, "terraform") {
			row = line
		}
	}
	if !strings.Contains(row, "blocked") || !strings.Contains(row, "apply?") {
		t.Errorf("terraform's row = %q, want blocked and apply? on it; pane:\n%s", row, pane(m))
	}

	rows := listedRows(switched(m))
	if len(rows) != 1 || !strings.Contains(rows[0], "at rest") {
		t.Errorf("agent list = %q, want the claude agent alone", rows)
	}
	for _, r := range rows {
		if strings.Contains(r, "terraform") || strings.Contains(r, "apply?") {
			t.Errorf("agent list row %q holds terraform, which is no agent", r)
		}
	}
}

// A program's app is its own text, as its message is: a control character or
// an escape sequence in it is taken off, so the row stays one line.
func TestAProgramsAppIsDrawnAsText(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "kitty",
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "tf", Command: []string{"tf"},
			ProgramStatus: []revier.ProgramStatus{{State: "blocked", App: "terra\nform\x1b[2J", Msg: "apply?"}}})
	c := &core.Core{Runtime: rt, View: rt}
	projects := core.Prepare([]revier.Project{{Name: "demo", Path: "/p/demo", Targets: []revier.Target{{
		Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Launch: []string{"x"}, Match: revier.Match{Title: "^session:demo$"}}}}}})
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 140, 40)

	for _, line := range strings.Split(pane(m), "\n") {
		if strings.Contains(line, "terraform") && strings.Contains(line, "apply?") {
			return
		}
	}
	t.Errorf("want terraform and apply? on one row; pane:\n%s", pane(m))
}

// A program at work turns the spinner, as an agent in a turn does: its
// glyph on its row moves with each frame.
func TestAWorkingProgramsGlyphTurns(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "kitty",
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "dtop", Command: []string{"dtop"},
			ProgramStatus: []revier.ProgramStatus{{State: "working", App: "dtop", Msg: "deploying"}}})
	c := &core.Core{Runtime: rt, View: rt}
	projects := core.Prepare([]revier.Project{{Name: "demo", Path: "/p/demo", Targets: []revier.Target{{
		Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Launch: []string{"x"}, Match: revier.Match{Title: "^session:demo$"}}}}}})
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 140, 40)
	row := func(m tui.Model) string {
		for _, line := range strings.Split(pane(m), "\n") {
			if strings.Contains(line, "deploying") {
				return line
			}
		}
		t.Fatalf("no row for dtop; pane:\n%s", pane(m))
		return ""
	}

	before := row(m)
	m, cmd := update(m, tui.Spin())
	if cmd == nil {
		t.Fatal("a working program scheduled no spin")
	}
	if after := row(m); after == before {
		t.Errorf("dtop's row = %q after a frame, the same as before", after)
	}
}

// A record that names no app shows under what its panel runs: the command's
// program, else the panel's title.
func TestAProgramWhoseRecordNamesNoAppShowsWhatItsPanelRuns(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "kitty",
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "tf", Command: []string{"/usr/bin/terraform", "apply"},
			ProgramStatus: []revier.ProgramStatus{{State: "blocked", Msg: "apply?"}}},
		revier.Panel{ID: "3", Kind: revier.PanelTool, Title: "nightly",
			ProgramStatus: []revier.ProgramStatus{{State: "error", Msg: "build failed"}}})
	c := &core.Core{Runtime: rt, View: rt}
	projects := core.Prepare([]revier.Project{{Name: "demo", Path: "/p/demo", Targets: []revier.Target{{
		Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Launch: []string{"x"}, Match: revier.Match{Title: "^session:demo$"}}}}}})
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 140, 40)

	for name, msg := range map[string]string{"terraform": "apply?", "nightly": "build failed"} {
		found := false
		for _, line := range strings.Split(pane(m), "\n") {
			found = found || strings.Contains(line, name) && strings.Contains(line, msg)
		}
		if !found {
			t.Errorf("want %s and %s on one row; pane:\n%s", name, msg, pane(m))
		}
	}
}
