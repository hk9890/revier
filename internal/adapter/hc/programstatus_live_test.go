//go:build live

// Layer L4: the core reading the status of an agent in a panel its project
// declares an agent's from the OSC 7501 records a real hc core of the test's
// own keeps. The app is one no list names: the declaration makes the agent.
package hc_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/programstatus"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/shell"
	"github.com/hk9890/revier/pkg/revier"
)

// A program in an agent panel that reports as zed-agent is an agent working
// during its turn and done after it, named by the program it runs. The turn runs beside sleep, which holds the foreground, so
// the panel is no shell; it ends when the test writes the file finished.
func TestAnAgentThatReportsOnHcIsWorkingThenDone(t *testing.T) {
	h, c := world(t), ctx(t)
	dir := t.TempDir()
	finished := shell.Quote(filepath.Join(dir, "finished"))
	turn := `printf '\033]7501;state=working:app=zed-agent\033\\'; ` +
		`while [ ! -e ` + finished + ` ]; do sleep 0.05; done; ` +
		`printf '\033]7501;state=done:app=zed-agent\033\\'`
	cr := &core.Core{Runtime: h, View: hosttest.NewView("kitty"), Probes: []revier.AgentProbe{programstatus.Declared()}, StatusProbe: programstatus.New()}
	p := core.PrepareProject(revier.Project{Name: "demo", Path: dir, Targets: []revier.Target{{
		Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Match: revier.Match{Title: "^session:demo$"},
			Panels: []revier.PanelSpec{{Kind: revier.PanelAgent, Command: []string{"sh", "-c", "(" + turn + ") & exec sleep 60"}}},
		},
	}}})
	if _, err := press(c, cr, p, "home"); err != nil {
		t.Fatalf("press home: %v", err)
	}

	waitForAgent(t, cr, p, revier.StatusWorking)
	if err := os.WriteFile(filepath.Join(dir, "finished"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitForAgent(t, cr, p, revier.StatusDone)
}

// An agent a /bin/sh script starts without exec in an agent panel is an agent: hc reports the
// script's shell as the foreground, and the panel is the program under it, not
// the helper the script put in the background first.
// Until hc has read the foreground the panel is the script by its path, which
// is no shell, so the test first waits for the program.
func TestAnAgentAScriptStartsWithoutExecIsAnAgentOnHc(t *testing.T) {
	h, c := world(t), ctx(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "agent.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf '\\033]7501;state=working:app=zed-agent\\033\\\\'\nsleep 111 &\nsleep 60\ntrue\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cr := &core.Core{Runtime: h, View: hosttest.NewView("kitty"), Probes: []revier.AgentProbe{programstatus.Declared()}, StatusProbe: programstatus.New()}
	p := core.PrepareProject(revier.Project{Name: "demo", Path: dir, Targets: []revier.Target{{
		Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Match: revier.Match{Title: "^session:demo$"},
			Panels: []revier.PanelSpec{{Kind: revier.PanelAgent, Command: []string{script}}},
		},
	}}})
	if _, err := press(c, cr, p, "home"); err != nil {
		t.Fatalf("press home: %v", err)
	}

	waitFor(t, h, func(in []revier.Instance) bool {
		return len(in) == 1 && slices.Equal(in[0].Panels[0].Command, []string{"sleep", "60"})
	})
	waitForAgent(t, cr, p, revier.StatusWorking)
}

// waitForAgent waits until a survey reads the project's one agent in the
// status want, named by the program its panel runs, sleep, and not by the app
// its record names.
func waitForAgent(t *testing.T, cr *core.Core, p core.Project, want revier.Status) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		agents := cr.Survey(ctx(t), []core.Project{p}).Views[0].Agents
		if len(agents) == 1 && agents[0].State.Harness == "sleep" && agents[0].State.Status == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("agents = %+v, want one sleep agent %s", agents, want)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
