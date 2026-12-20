package programstatus_test

import (
	"context"
	"errors"
	"testing"
	"time"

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

// A runtime that draws nothing, as hc, keeps a done or an error record until
// the program sends the next one, and the window that shows the panel drops it
// once the person looked: such a record was seen, and the agent is at rest.
// Everything else of the records stays as the runtime lists it.
func TestARecordTheWindowDroppedWasSeen(t *testing.T) {
	record := func(id, state string) revier.ProgramStatus {
		return revier.ProgramStatus{ID: id, State: state, App: "codex"}
	}
	shown := func(records ...revier.ProgramStatus) []revier.KeptRecords {
		return []revier.KeptRecords{{Panel: "1", Records: records}}
	}
	for name, tc := range map[string]struct {
		records []revier.ProgramStatus
		kept    []revier.KeptRecords
		err     error
		want    revier.Status
		reads   int
	}{
		"done and dropped":              {records: []revier.ProgramStatus{record("", "done")}, kept: shown(), want: revier.StatusIdle, reads: 1},
		"error and dropped":             {records: []revier.ProgramStatus{record("", "error")}, kept: shown(), want: revier.StatusIdle, reads: 1},
		"done and kept":                 {records: []revier.ProgramStatus{record("", "done")}, kept: shown(record("", "done")), want: revier.StatusDone, reads: 1},
		"done in no window":             {records: []revier.ProgramStatus{record("", "done")}, want: revier.StatusDone, reads: 1},
		"done, and the view fails":      {records: []revier.ProgramStatus{record("", "done")}, err: errors.New("kitty does not answer"), want: revier.StatusDone, reads: 1},
		"blocked waits for an answer":   {records: []revier.ProgramStatus{record("", "blocked"), record("a", "done")}, kept: shown(), want: revier.StatusBlocked, reads: 1},
		"a part is dropped, not a main": {records: []revier.ProgramStatus{record("", "done"), record("a", "done")}, kept: shown(record("", "done")), want: revier.StatusDone, reads: 1},
		"working asks no view":          {records: []revier.ProgramStatus{record("", "working")}, kept: shown(), want: revier.StatusWorking},
	} {
		t.Run(name, func(t *testing.T) {
			rt, view := hosttest.NewRuntime("hc"), hosttest.NewView("kitty")
			ref := rt.Add("session:demo", "", agentPanel(panel(revier.PanelTool, "codex", tc.records...)))
			for _, k := range tc.kept {
				k.Ref = ref
				view.Kept = append(view.Kept, k)
			}
			view.KeptErr = tc.err
			status := programstatus.New(nil)
			c := &core.Core{Runtime: rt, View: view, Probes: []revier.AgentProbe{status, status.AtRest()}, StatusProbe: status}

			agents := c.Survey(t.Context(), []core.Project{demo()}).Views[0].Agents
			if len(agents) != 1 || agents[0].State.Status != tc.want {
				t.Errorf("survey: agents = %+v, want one %s", agents, tc.want)
			}
			if view.KeptReads != tc.reads {
				t.Errorf("the view was asked %d times, want %d", view.KeptReads, tc.reads)
			}
			a, err := c.Agent(t.Context(), demo(), "")
			if err != nil || a.State.Status != tc.want {
				t.Errorf("Agent = %+v, %v; want %s", a.State, err, tc.want)
			}
			// The runtime's own listing still holds every record.
			if in, _ := rt.Instances(t.Context()); len(in[0].Panels[0].ProgramStatus) != len(tc.records) {
				t.Errorf("the runtime's records = %+v, want all of them", in[0].Panels[0].ProgramStatus)
			}
		})
	}
}

// `revier agent wait` reads the panel again and again, so a result seen
// while it waits is at rest there too.
func TestAWaitReadsASeenRecordAsAtRest(t *testing.T) {
	rt, view := hosttest.NewRuntime("hc"), hosttest.NewView("kitty")
	ref := rt.Add("session:demo", "", agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "working", App: "codex"})))
	status := programstatus.New(nil)
	c := &core.Core{Runtime: rt, View: view, Probes: []revier.AgentProbe{status, status.AtRest()}, StatusProbe: status}
	a, err := c.Agent(t.Context(), demo(), "")
	if err != nil {
		t.Fatal(err)
	}
	rt.Replace(agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "done", App: "codex"})))
	view.Kept = []revier.KeptRecords{{Ref: ref, Panel: "1"}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := c.Wait(ctx, a, []revier.Status{revier.StatusIdle, revier.StatusDone}, time.Millisecond)
	if err != nil || got.Status != revier.StatusIdle {
		t.Errorf("wait = %+v, %v; want idle", got, err)
	}
}

// hangingView is a view that does not answer before its caller gives up.
type hangingView struct{ *hosttest.FakeView }

func (v hangingView) KeptRecords(ctx context.Context) ([]revier.KeptRecords, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// A view that hangs costs a survey a moment and the answer to what was seen,
// not its agents: they are read after it, on time that is left.
func TestAViewThatHangsCostsNoAgentItsState(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	rt.Add("session:demo", "", agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "done", App: "codex"})))
	status := programstatus.New(nil)
	c := &core.Core{Runtime: rt, View: hangingView{hosttest.NewView("kitty")}, Probes: []revier.AgentProbe{status, status.AtRest()}, StatusProbe: status}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	agents := c.Survey(ctx, []core.Project{demo()}).Views[0].Agents
	if ctx.Err() != nil {
		t.Fatal("the view used up the time of the survey")
	}
	if len(agents) != 1 || agents[0].State.Status != revier.StatusDone {
		t.Errorf("agents = %+v, want one done", agents)
	}
}
