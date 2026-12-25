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
	rt := hosttest.NewRuntime("kitty")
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

// Two processes can each have an OS window of one title. The window raised is
// the one of the process the instance runs in, whichever the window host
// lists first: the title says which window, the pid says whose.
func TestGoAgentRaisesTheWindowOfItsOwnProcess(t *testing.T) {
	rt := hosttest.NewRuntime("kitty")
	rt.SetCapabilities(revier.Capabilities{OSWindows: true})
	rt.Add("session:revier", "kitty", shellPanel("1"), agentPanel("2", "idle"))
	wm := hosttest.New("wm")
	wm.AddInstance(revier.Instance{Title: "session:revier", Class: "kitty", PID: 4242})
	own := wm.AddInstance(revier.Instance{Title: "session:revier", Class: "kitty", PID: 1001})
	c := &core.Core{Runtime: rt, View: rt, Window: wm, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "agent"}}}
	p := prepared(t, project())

	if err := c.GoAgent(context.Background(), p.Name, agentsOf(t, c, p)[0]); err != nil {
		t.Fatalf("GoAgent: %v", err)
	}
	if len(wm.Focuses) != 1 || wm.Focuses[0] != own {
		t.Errorf("window focuses = %v, want only the window of pid 1001 %v", wm.Focuses, own)
	}
}

// Two instances of one project, as two kitty processes, can each hold a panel
// 1. The survey reports each agent with its instance, and going to one focuses
// that one, though a lookup by panel id alone is ambiguous.
func TestGoAgentReachesOneOfTwoAgentsThatShareAPanelID(t *testing.T) {
	c, rt := agentCore(agentPanel("1", "idle"))
	diff := rt.Add("diff:revier", "kitty", agentPanel("1", "busy"))
	p := prepared(t, project())

	agents := agentsOf(t, c, p)
	if len(agents) != 2 || agents[1].Ref != diff {
		t.Fatalf("agents = %+v, want two, the second in %v", agents, diff)
	}
	if err := c.GoAgent(context.Background(), p.Name, agents[1]); err != nil {
		t.Fatalf("GoAgent: %v", err)
	}
	if got, _ := rt.FocusedPanel(context.Background(), diff); got != "1" {
		t.Errorf("focused panel in %v = %q, want panel 1 there", diff, got)
	}
	if got, _ := rt.FocusedPanel(context.Background(), agents[0].Ref); got != "" {
		t.Errorf("focused panel in %v = %q, want the other workspace untouched", agents[0].Ref, got)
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
