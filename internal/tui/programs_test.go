package tui_test

import (
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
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
