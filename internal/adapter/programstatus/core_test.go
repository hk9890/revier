package programstatus_test

import (
	"testing"

	"github.com/hk9890/revier/internal/adapter/programstatus"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

// demo is a project whose workspace is the one instance of the runtime.
func demo() core.Project {
	return core.PrepareProject(revier.Project{Name: "demo", Path: "/home/user/dev/demo", Targets: []revier.Target{{
		Name: "home", Home: true,
		Runtime: &revier.Realization{Launch: []string{"kitty"}, Match: revier.Match{Title: "^session:demo$"}},
	}}})
}

// claude stands for the Claude probe: it claims a panel titled claude, and
// reads it idle in a session.
func claude() *hosttest.FakeProbe {
	return &hosttest.FakeProbe{Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Session: "s1"}}
}

// inDir is the panel, working in dir.
func inDir(p revier.Panel, dir string) revier.Panel {
	p.Dir = dir
	return p
}

// agentPanel is the panel as revier made it for a panel its project file
// declares an agent's.
func agentPanel(p revier.Panel) revier.Panel {
	p.Vars = map[string]string{revier.PanelKindVar: string(revier.PanelAgent)}
	return p
}

// panel is a panel running program, with the records given.
func panel(kind revier.PanelKind, program string, records ...revier.ProgramStatus) revier.Panel {
	return revier.Panel{ID: "1", Kind: kind, Title: program, Command: []string{program}, ProgramStatus: records}
}

// The core as the wiring builds it: the program-status probe claims what the
// Claude probe does not and gives the status of every panel it claims, and
// its probe of agents at rest comes last.
func coreOver(apps []string, p revier.Panel) *core.Core {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "kitty", p)
	status := programstatus.New(apps)
	return &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{claude(), status, status.AtRest()}, StatusProbe: status}
}

// An agent app's record gives the status, and the probe that matched keeps
// the rest of the state. A program that is no agent app, a word the protocol
// does not know and a shell in the foreground claim no agent.
func TestTheRecordsGiveTheStatus(t *testing.T) {
	none := revier.AgentState{}
	cases := []struct {
		name  string
		apps  []string
		panel revier.Panel
		want  revier.AgentState
	}{
		{
			name:  "a Claude panel blocked in its record keeps its session",
			panel: panel(revier.PanelTool, "claude", revier.ProgramStatus{State: "blocked", App: "claude-code"}),
			want:  revier.AgentState{Harness: "claude", Status: revier.StatusBlocked, Session: "s1"},
		},
		{
			name:  "a Codex panel no probe claims is working",
			panel: panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "working", App: "codex", Msg: "running\ttests\n"}),
			want:  revier.AgentState{Harness: "codex", Status: revier.StatusWorking, Activity: "running tests"},
		},
		{
			name:  "a Codex panel is done",
			panel: panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "done", App: "codex", Title: "Codex"}),
			want:  revier.AgentState{Harness: "codex", Status: revier.StatusDone, Activity: "Codex"},
		},
		{
			name: "a blocked record of an agent app wins",
			panel: panel(revier.PanelTool, "codex",
				revier.ProgramStatus{State: "working", App: "codex"},
				revier.ProgramStatus{ID: "startup/trust", State: "blocked", Kind: "permission", App: "codex"},
				revier.ProgramStatus{ID: "plan", State: "error", App: "terraform"}),
			want: revier.AgentState{Harness: "codex", Status: revier.StatusBlocked},
		},
		{
			name: "a part that finished does not hide a main record that works",
			panel: panel(revier.PanelTool, "codex",
				revier.ProgramStatus{ID: "task/1", State: "done", App: "codex"},
				revier.ProgramStatus{State: "working", App: "codex"}),
			want: revier.AgentState{Harness: "codex", Status: revier.StatusWorking},
		},
		{
			name: "a part that failed does not hide a Claude main record that works",
			panel: panel(revier.PanelTool, "claude",
				revier.ProgramStatus{State: "working", App: "claude-code"},
				revier.ProgramStatus{ID: "agent/1", State: "error", App: "claude-code"}),
			want: revier.AgentState{Harness: "claude", Status: revier.StatusWorking, Session: "s1"},
		},
		{
			name:  "an app the user adds is a harness drawn as text",
			apps:  []string{"my\x1b[31magent\n"},
			panel: panel(revier.PanelTool, "myagent", revier.ProgramStatus{State: "idle", App: "my\x1b[31magent\n"}),
			want:  revier.AgentState{Harness: "myagent", Status: revier.StatusIdle},
		},
		{
			name:  "a Codex panel works in the panel's directory",
			panel: inDir(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "working", App: "codex"}), "/home/user/dev/demo-wt"),
			want:  revier.AgentState{Harness: "codex", Status: revier.StatusWorking, Dir: "/home/user/dev/demo-wt"},
		},
		{
			name:  "a Codex panel whose done record was seen is at rest",
			panel: agentPanel(inDir(panel(revier.PanelTool, "codex"), "/home/user/dev/demo-wt")),
			want:  revier.AgentState{Harness: "codex", Status: revier.StatusIdle, Dir: "/home/user/dev/demo-wt"},
		},
		{
			name:  "goose with no record in a panel revier did not make an agent's is no agent",
			panel: panel(revier.PanelTool, "goose"),
			want:  none,
		},
		{
			name:  "Qwen Code that node runs is at rest with no record",
			panel: agentPanel(revier.Panel{ID: "1", Kind: revier.PanelTool, Command: []string{"node", "/usr/lib/node_modules/@qwen-code/qwen-code/qwen"}}),
			want:  revier.AgentState{Harness: "qwen-code", Status: revier.StatusIdle},
		},
		{
			name:  "an app the user adds is at rest with no record",
			apps:  []string{"fakeagent"},
			panel: agentPanel(panel(revier.PanelTool, "/home/user/fa/fakeagent")),
			want:  revier.AgentState{Harness: "fakeagent", Status: revier.StatusIdle},
		},
		{
			// The probe of agents at rest claims only a panel with no record
			// of an agent app in any word: a record it cannot read is no
			// sign that the agent rests.
			name:  "a Codex agent panel is not at rest beside a record in a word the protocol does not know",
			panel: agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "running", App: "codex"})),
			want:  none,
		},
		{
			name:  "a Claude panel with no record keeps the Claude probe's status",
			panel: panel(revier.PanelTool, "claude"),
			want:  revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Session: "s1"},
		},
		{
			name:  "a program that is no agent app is no agent with no record",
			panel: panel(revier.PanelTool, "nvim"),
			want:  none,
		},
		{
			name:  "terraform is no agent",
			panel: panel(revier.PanelTool, "terraform", revier.ProgramStatus{State: "working", App: "terraform"}),
			want:  none,
		},
		{
			name:  "terraform the user adds is an agent",
			apps:  []string{"terraform"},
			panel: panel(revier.PanelTool, "terraform", revier.ProgramStatus{State: "working", App: "terraform"}),
			want:  revier.AgentState{Harness: "terraform", Status: revier.StatusWorking},
		},
		{
			name:  "a word the protocol does not know leaves the Claude probe's status",
			panel: panel(revier.PanelTool, "claude", revier.ProgramStatus{State: "thinking", App: "claude-code"}),
			want:  revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Session: "s1"},
		},
		{
			name:  "a word the protocol does not know claims no panel",
			panel: panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "running", App: "codex"}),
			want:  none,
		},
		{
			name:  "a shell in the foreground is no agent beside a done record",
			panel: panel(revier.PanelShell, "zsh", revier.ProgramStatus{State: "done", App: "codex"}),
			want:  none,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, p := coreOver(tc.apps, tc.panel), demo()
			agents := c.Survey(t.Context(), []core.Project{p}).Views[0].Agents
			var got revier.AgentState
			if len(agents) > 1 {
				t.Fatalf("agents = %+v, want at most one", agents)
			}
			if len(agents) == 1 {
				got = agents[0].State
			}
			if got != tc.want {
				t.Errorf("survey reads %+v, want %+v", got, tc.want)
			}
			if tc.want == none {
				return
			}
			a, err := c.Agent(t.Context(), p, "")
			if err != nil || a.State != tc.want {
				t.Errorf("Agent = %+v, %v; want %+v", a.State, err, tc.want)
			}
		})
	}
}

// A save records an agent that the status probe alone claims under the app
// its record names, or whose program runs at rest, which a restore matches to the named agent that runs it,
// and an agent another probe claims under that probe's name, by which a
// restore finds its resumer.
func TestASaveRecordsTheAppOfAnAgentTheRecordsAloneClaim(t *testing.T) {
	cases := map[string]struct {
		panel revier.Panel
		want  string
	}{
		"codex":         {panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "working", App: "codex"}), "codex"},
		"codex at rest": {agentPanel(panel(revier.PanelTool, "codex")), "codex"},
		"claude":        {panel(revier.PanelTool, "claude", revier.ProgramStatus{State: "working", App: "claude-code"}), "claude"},
	}
	for name, tc := range cases {
		c, p := coreOver(nil, tc.panel), demo()
		s, _ := c.Session(t.Context(), c.Survey(t.Context(), []core.Project{p}))
		if len(s.Projects) != 1 || len(s.Projects[0].Targets) != 1 || len(s.Projects[0].Targets[0].Agents) != 1 {
			t.Fatalf("%s: session = %+v, want the one agent", name, s)
		}
		if got := s.Projects[0].Targets[0].Agents[0].Harness; got != tc.want {
			t.Errorf("%s: recorded harness %q, want %q", name, got, tc.want)
		}
	}
}
