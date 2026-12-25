package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

// An agent on this machine is reached by its tab: its instance is focused, the
// tab becomes current and the OS window holding it is raised.
func TestGoAgentFocusesItsTabAndRaisesTheWindow(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	rt.SetCapabilities(revier.Capabilities{OSWindows: true})
	workspace := rt.Add("session:revier", "kitty", shellPanel("1"), agentPanel("2", "idle"), agentPanel("3", "busy"))
	wm := hosttest.New("wm")
	osw := wm.AddInstance(revier.Instance{Title: "session:revier", Class: "kitty", PID: 1001})
	c := &core.Core{Runtime: rt, View: rt, Window: wm, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "agent"}}}
	p := prepared(t, project())

	if err := c.GoAgent(context.Background(), p.Name, agentsOf(t, c, p)[1]); err != nil {
		t.Fatalf("GoAgent: %v", err)
	}
	if len(rt.Focuses) != 1 || rt.Focuses[0] != workspace {
		t.Errorf("runtime focuses = %v, want the workspace %v", rt.Focuses, workspace)
	}
	if len(rt.PanelFocuses) != 1 || rt.PanelFocuses[0] != "3" {
		t.Errorf("panel focuses = %v, want panel 3", rt.PanelFocuses)
	}
	if len(wm.Focuses) != 1 || wm.Focuses[0] != osw {
		t.Errorf("window focuses = %v, want the workspace raised", wm.Focuses)
	}
}

// An agent whose panel closed since the survey is said to be gone, and nothing
// is focused.
func TestGoAgentRefusesAnAgentThatIsGone(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "idle"))
	p := prepared(t, project())
	a := agentsOf(t, c, p)[0]
	a.Panel = "9"

	if err := c.GoAgent(context.Background(), p.Name, a); !errors.Is(err, core.ErrAgentGone) {
		t.Errorf("err = %v, want ErrAgentGone", err)
	}
	if len(rt.PanelFocuses) != 0 {
		t.Errorf("panel focuses = %v, want none", rt.PanelFocuses)
	}
}

// A view that cannot focus a panel still brings the user to the instance the
// agent is in.
func TestGoAgentInAViewWithoutPanelFocusFocusesTheInstance(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	ref := rt.Add("session:revier", "kitty", agentPanel("2", "idle"))
	c := &core.Core{Runtime: bareRuntime{rt}, View: bareView{rt}, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "agent"}}}
	p := prepared(t, project())

	if err := c.GoAgent(context.Background(), p.Name, agentsOf(t, c, p)[0]); err != nil {
		t.Fatalf("GoAgent: %v", err)
	}
	if len(rt.Focuses) != 1 || rt.Focuses[0] != ref {
		t.Errorf("focuses = %v, want the instance %v", rt.Focuses, ref)
	}
}
