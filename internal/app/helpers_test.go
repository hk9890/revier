package app_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// TestMain keeps every test off the user's own revier files (testenv.Run).
func TestMain(m *testing.M) {
	os.Exit(testenv.Run(m))
}

// desktop is a core whose runtime holds the workspace, with an agent in it,
// and the notes of demo, the project the ledger focused last.
func desktop(t *testing.T) (*core.Core, *hosttest.FakeRuntime, core.Report, []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude", Vars: map[string]string{"session": "abc-123"}})
	rt.Add("notes:demo", "kitty")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.NewResumableProbe("claude", "claude")}, Ledger: &hosttest.FakeLedger{Stored: state.State{Current: "demo"}}}
	projects := []core.Project{core.PrepareProject(revier.Project{Name: "demo", Path: "/src/demo", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{Name: "session:demo", Match: revier.Match{Title: "^session:demo$"}}},
		{Name: "notes", Runtime: &revier.Realization{Name: "notes:demo", Launch: []string{"less"}, Match: revier.Match{Title: "^notes:demo$"}}},
	}})}
	return c, rt, surveyed(t, c, projects), projects
}

func surveyed(t *testing.T, c *core.Core, projects []core.Project) core.Report {
	t.Helper()
	return c.Survey(context.Background(), projects)
}

func shutDownOnRecord(c *core.Core) bool { return c.Ledger.State().ShutDown != nil }

// earlierShutdown puts the record of an earlier full shutdown in c's state.
func earlierShutdown(c *core.Core) state.ShutDown {
	at := time.Date(2026, 9, 15, 18, 30, 0, 0, time.UTC)
	c.Ledger.Update(func(st *state.State) bool {
		st.MarkShutDown(at, "earlier")
		return true
	})
	return *c.Ledger.State().ShutDown
}
