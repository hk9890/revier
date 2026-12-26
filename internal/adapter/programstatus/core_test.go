package programstatus_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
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

// claude stands for the Claude probe: it claims a panel titled claude, in
// any panel, and reads it idle in a session.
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

// newCore is the core as the wiring builds it: the Claude probe first, then
// the probe of declared agent panels, and the status probe beside them.
func newCore(rt revier.Runtime, view revier.View) *core.Core {
	return &core.Core{Runtime: rt, View: view, Probes: []revier.AgentProbe{claude(), programstatus.Declared()}, StatusProbe: programstatus.New(), Poll: time.Millisecond}
}

// coreOver is newCore over a runtime that holds the one panel.
func coreOver(p revier.Panel) *core.Core {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "kitty", p)
	return newCore(rt, rt)
}

// A program that is no shell, in a panel its project declares an agent's, is
// an agent: the leading record of any app gives its status, with no record in
// a word of the protocol it is idle, and either way it is named by the
// program it runs. Claude Code is an agent in any panel; outside a declared
// one, no record gives its status but the Claude probe's read, which reads
// Claude Code's own. A record anywhere else makes a program, not an agent.
func TestTheRecordsGiveTheStatus(t *testing.T) {
	none := revier.AgentState{}
	cases := []struct {
		name    string
		panel   revier.Panel
		want    revier.AgentState
		program bool
	}{
		{
			name:  "an agent panel blocked in the record of an app no list names is named by its program",
			panel: agentPanel(panel(revier.PanelTool, "zed", revier.ProgramStatus{State: "blocked", App: "zed-agent"})),
			want:  revier.AgentState{Harness: "zed", Status: revier.StatusBlocked},
		},
		{
			name:  "an agent panel's activity is the record's message on one line",
			panel: agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "working", App: "codex", Msg: "running\ttests\n"})),
			want:  revier.AgentState{Harness: "codex", Status: revier.StatusWorking, Activity: "running tests", Message: "running tests"},
		},
		{
			name:  "an agent panel's activity is the record's title with no message",
			panel: agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "done", App: "codex", Title: "Codex"})),
			want:  revier.AgentState{Harness: "codex", Status: revier.StatusDone, Activity: "Codex"},
		},
		{
			name:  "an agent's message has no control character",
			panel: agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "done", App: "codex", Msg: "\x1b[31mtests\x1b[0m\npass\a"})),
			want:  revier.AgentState{Harness: "codex", Status: revier.StatusDone, Activity: "tests pass", Message: "tests pass"},
		},
		{
			name:  "Claude in an agent panel has the message of the record that gives its status",
			panel: agentPanel(panel(revier.PanelTool, "claude", revier.ProgramStatus{State: "blocked", App: "claude-code", Msg: "Run make?"})),
			want:  revier.AgentState{Harness: "claude", Status: revier.StatusBlocked, Session: "s1", Message: "Run make?"},
		},
		{
			name:  "an agent panel that reports no command is named by the app, drawn as text",
			panel: agentPanel(revier.Panel{ID: "1", Kind: revier.PanelTool, ProgramStatus: []revier.ProgramStatus{{State: "idle", App: "my\x1b[31magent\n"}}}),
			want:  revier.AgentState{Harness: "myagent", Status: revier.StatusIdle},
		},
		{
			name:  "a record with no app is named by the program",
			panel: agentPanel(panel(revier.PanelTool, "/home/user/bin/fakeagent", revier.ProgramStatus{State: "working"})),
			want:  revier.AgentState{Harness: "fakeagent", Status: revier.StatusWorking},
		},
		{
			name: "a blocked record wins",
			panel: agentPanel(panel(revier.PanelTool, "codex",
				revier.ProgramStatus{State: "working", App: "codex"},
				revier.ProgramStatus{ID: "startup/trust", State: "blocked", Kind: "permission", App: "codex"},
				revier.ProgramStatus{ID: "plan", State: "error", App: "terraform"})),
			want: revier.AgentState{Harness: "codex", Status: revier.StatusBlocked},
		},
		{
			name: "a part that finished does not hide a main record that works",
			panel: agentPanel(panel(revier.PanelTool, "codex",
				revier.ProgramStatus{ID: "task/1", State: "done", App: "codex"},
				revier.ProgramStatus{State: "working", App: "codex"})),
			want: revier.AgentState{Harness: "codex", Status: revier.StatusWorking},
		},
		{
			name:  "an agent panel works in the panel's directory",
			panel: agentPanel(inDir(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "working", App: "codex"}), "/home/user/dev/demo-wt")),
			want:  revier.AgentState{Harness: "codex", Status: revier.StatusWorking, Dir: "/home/user/dev/demo-wt"},
		},
		{
			name:  "an agent panel with no record is idle under its program",
			panel: agentPanel(inDir(panel(revier.PanelTool, "goose"), "/home/user/dev/demo-wt")),
			want:  revier.AgentState{Harness: "goose", Status: revier.StatusIdle, Dir: "/home/user/dev/demo-wt"},
		},
		{
			name:  "an agent panel that node runs is named by its script",
			panel: agentPanel(revier.Panel{ID: "1", Kind: revier.PanelTool, Command: []string{"node", "--no-warnings", "/usr/lib/node_modules/@qwen-code/qwen-code/qwen"}}),
			want:  revier.AgentState{Harness: "qwen", Status: revier.StatusIdle},
		},
		{
			name:  "an agent panel is idle beside a record in a word the protocol does not know",
			panel: agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "running", App: "codex"})),
			want:  revier.AgentState{Harness: "codex", Status: revier.StatusIdle},
		},
		{
			name:    "a record in a panel no project declares an agent's is a program",
			panel:   panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "working", App: "codex"}),
			want:    none,
			program: true,
		},
		{
			name:  "a program in a panel no project declares an agent's is no agent with no record",
			panel: panel(revier.PanelTool, "goose"),
			want:  none,
		},
		{
			name:    "a shell in the foreground of an agent panel is no agent beside a done record",
			panel:   agentPanel(panel(revier.PanelShell, "zsh", revier.ProgramStatus{State: "done", App: "codex"})),
			want:    none,
			program: true,
		},
		{
			name:  "Claude in a panel no project declares an agent's has the Claude probe's status beside its record",
			panel: panel(revier.PanelTool, "claude", revier.ProgramStatus{State: "blocked", App: "claude-code"}),
			want:  revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Session: "s1"},
		},
		{
			name:  "a stale record of another program in a shell tab does not set Claude's status",
			panel: panel(revier.PanelTool, "claude", revier.ProgramStatus{State: "working", App: "terraform"}),
			want:  revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Session: "s1"},
		},
		{
			name:  "Claude in an agent panel is the Claude probe's",
			panel: agentPanel(panel(revier.PanelTool, "claude", revier.ProgramStatus{State: "working", App: "claude-code"})),
			want:  revier.AgentState{Harness: "claude", Status: revier.StatusWorking, Session: "s1"},
		},
		{
			name:  "Claude with no record keeps the Claude probe's status",
			panel: panel(revier.PanelTool, "claude"),
			want:  revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Session: "s1"},
		},
		{
			name:  "a word the protocol does not know leaves the Claude probe's status in an agent panel",
			panel: agentPanel(panel(revier.PanelTool, "claude", revier.ProgramStatus{State: "thinking", App: "claude-code"})),
			want:  revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Session: "s1"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, p := coreOver(tc.panel), demo()
			v := c.Survey(t.Context(), []core.Project{p}).Views[0]
			var got revier.AgentState
			if len(v.Agents) > 1 {
				t.Fatalf("agents = %+v, want at most one", v.Agents)
			}
			if len(v.Agents) == 1 {
				got = v.Agents[0].State
			}
			if got != tc.want {
				t.Errorf("survey reads %+v, want %+v", got, tc.want)
			}
			if programs := len(v.Programs) == 1; programs != tc.program {
				t.Errorf("programs = %+v, want a program: %v", v.Programs, tc.program)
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

// A save records an agent in a declared panel under the program it runs,
// with a record or without one and whatever app the record names, which a
// restore matches to the named agent of that name, and an agent another probe
// claims under that probe's name, by which a restore finds its resumer.
func TestASaveRecordsTheHarnessOfADeclaredAgent(t *testing.T) {
	cases := map[string]struct {
		panel revier.Panel
		want  string
	}{
		"codex":         {agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "working", App: "openai-codex"})), "codex"},
		"codex at rest": {agentPanel(panel(revier.PanelTool, "codex")), "codex"},
		"claude":        {panel(revier.PanelTool, "claude", revier.ProgramStatus{State: "working", App: "claude-code"}), "claude"},
	}
	for name, tc := range cases {
		c, p := coreOver(tc.panel), demo()
		s, _ := c.Session(t.Context(), c.Survey(t.Context(), []core.Project{p}))
		if len(s.Projects) != 1 || len(s.Projects[0].Targets) != 1 || len(s.Projects[0].Targets[0].Agents) != 1 {
			t.Fatalf("%s: session = %+v, want the one agent", name, s)
		}
		if got := s.Projects[0].Targets[0].Agents[0].Harness; got != tc.want {
			t.Errorf("%s: recorded harness %q, want %q", name, got, tc.want)
		}
	}
}

// The status probe claims a panel its project declares an agent's that
// carries a record, and no other: a record in any other panel is a
// program's, or Claude Code's, which the Claude probe reads.
func TestTheStatusProbeClaimsADeclaredPanelWithARecord(t *testing.T) {
	record := revier.ProgramStatus{State: "working", App: "terraform"}
	for name, tc := range map[string]struct {
		panel revier.Panel
		want  bool
	}{
		"declared, with a record":      {agentPanel(panel(revier.PanelTool, "codex", record)), true},
		"declared, with no record":     {agentPanel(panel(revier.PanelTool, "codex")), false},
		"undeclared, with a record":    {panel(revier.PanelTool, "claude", record), false},
		"declared, in an unknown word": {agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "running"})), false},
	} {
		if got := programstatus.New().Match(tc.panel); got != tc.want {
			t.Errorf("%s: Match = %v, want %v", name, got, tc.want)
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
			c := newCore(rt, view)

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

// The line of a result stays true once the person looked at it. The line of an
// earlier result says nothing of the turn that follows.
func TestASeenResultKeepsItsMessageUntilTheNextTurn(t *testing.T) {
	seen := revier.ProgramStatus{State: "done", App: "codex", Msg: "2 tests fail; fix or skip?"}
	for name, tc := range map[string]struct {
		records []revier.ProgramStatus
		want    revier.AgentState
	}{
		"at rest": {[]revier.ProgramStatus{seen}, revier.AgentState{Harness: "codex", Status: revier.StatusIdle, Message: "2 tests fail; fix or skip?"}},
		"a part works": {[]revier.ProgramStatus{seen, {ID: "task/1", State: "working", App: "codex"}},
			revier.AgentState{Harness: "codex", Status: revier.StatusWorking}},
		"a part at rest": {[]revier.ProgramStatus{seen, {ID: "task/1", State: "idle", App: "codex"}},
			revier.AgentState{Harness: "codex", Status: revier.StatusIdle, Message: "2 tests fail; fix or skip?"}},
		"a part at rest with a text": {[]revier.ProgramStatus{seen, {ID: "task/1", State: "idle", App: "codex", Msg: "ready"}},
			revier.AgentState{Harness: "codex", Status: revier.StatusIdle, Activity: "ready", Message: "ready"}},
		"a part of another program at rest": {[]revier.ProgramStatus{seen, {ID: "task/1", State: "idle", App: "terraform"}},
			revier.AgentState{Harness: "codex", Status: revier.StatusIdle}},
		"the program at rest beside a seen part": {[]revier.ProgramStatus{{State: "idle", App: "codex"}, {ID: "task/1", State: "done", App: "codex", Msg: "part done"}},
			revier.AgentState{Harness: "codex", Status: revier.StatusIdle}},
		"the next turn": {[]revier.ProgramStatus{{State: "working", App: "codex"}}, revier.AgentState{Harness: "codex", Status: revier.StatusWorking}},
	} {
		rt, view := hosttest.NewRuntime("hc"), hosttest.NewView("kitty")
		ref := rt.Add("session:demo", "", agentPanel(panel(revier.PanelTool, "codex", tc.records...)))
		view.Kept = []revier.KeptRecords{{Ref: ref, Panel: "1"}}
		agents := newCore(rt, view).Survey(t.Context(), []core.Project{demo()}).Views[0].Agents
		if len(agents) != 1 || agents[0].State != tc.want {
			t.Errorf("%s: agents = %+v, want one %+v", name, agents, tc.want)
		}
	}
}

// The status probe's read replaces the message of Claude Code in a declared
// panel, so it keeps the seen line there too.
func TestClaudeInADeclaredPanelKeepsTheLineOfASeenResult(t *testing.T) {
	rt, view := hosttest.NewRuntime("hc"), hosttest.NewView("kitty")
	ref := rt.Add("session:demo", "", agentPanel(panel(revier.PanelTool, "claude",
		revier.ProgramStatus{State: "done", App: "claude-code", Msg: "merge it?"},
		revier.ProgramStatus{ID: "task/1", State: "idle", App: "claude-code"})))
	view.Kept = []revier.KeptRecords{{Ref: ref, Panel: "1"}}
	agents := newCore(rt, view).Survey(t.Context(), []core.Project{demo()}).Views[0].Agents
	want := revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Session: "s1", Message: "merge it?"}
	if len(agents) != 1 || agents[0].State != want {
		t.Errorf("agents = %+v, want one %+v", agents, want)
	}
}

// `revier agent wait` reads the panel again and again, so a result seen
// while it waits is at rest there too.
func TestAWaitReadsASeenRecordAsAtRest(t *testing.T) {
	rt, view := hosttest.NewRuntime("hc"), hosttest.NewView("kitty")
	ref := rt.Add("session:demo", "", agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "working", App: "codex"})))
	c := newCore(rt, view)
	a, err := c.Agent(t.Context(), demo(), "")
	if err != nil {
		t.Fatal(err)
	}
	rt.Replace(agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "done", App: "codex"})))
	view.Kept = []revier.KeptRecords{{Ref: ref, Panel: "1"}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := c.Wait(ctx, a, []revier.Status{revier.StatusIdle, revier.StatusDone})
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

// The time of a wait can run out while the view is asked what was seen: a done
// record nobody could say was seen is no result then.
func TestAWaitCutInTheQuestionToTheViewReadsNoRecord(t *testing.T) {
	stopped := []revier.Status{revier.StatusIdle, revier.StatusDone}
	named := []core.Addressed{{Project: demo()}}
	for name, wait := range map[string]func(context.Context, *core.Core, []core.Agent) error{
		"one": func(ctx context.Context, c *core.Core, agents []core.Agent) error {
			_, err := c.Wait(ctx, agents[0], stopped)
			return err
		},
		"several": func(ctx context.Context, c *core.Core, agents []core.Agent) error {
			_, err := c.WaitAny(ctx, agents, stopped)
			return err
		},
		"the lookup": func(ctx context.Context, c *core.Core, _ []core.Agent) error {
			_, err := c.Agents(ctx, named)
			return err
		},
	} {
		rt := hosttest.NewRuntime("hc")
		rt.Add("session:demo", "", agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "working", App: "codex"})))
		c := newCore(rt, hangingView{hosttest.NewView("kitty")})
		agents, err := c.Agents(t.Context(), named)
		if err != nil {
			t.Fatal(err)
		}
		rt.Replace(agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "done", App: "codex"})))
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if err := wait(ctx, c, agents); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: err = %v, want the deadline", name, err)
		}
	}
}

// An agent panel's command can run other programs before its harness, as a
// wrapper that installs tools first: the shell between them is no agent that
// exited.
func TestAWaitOutlastsTheProgramsBeforeTheHarness(t *testing.T) {
	shell := agentPanel(panel(revier.PanelShell, "sh"))
	rt := hosttest.NewRuntime("hc")
	c := newCore(rt, rt)
	starts := func() {
		listings := 0
		rt.OnInstances = func() {
			listings++
			switch listings {
			case 2:
				rt.Replace(agentPanel(panel(revier.PanelTool, "mise")))
			case 3:
				rt.Replace(shell)
			case 5:
				rt.Replace(agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "working", App: "codex"})))
			case 6:
				rt.Replace(shell)
			}
		}
	}
	rt.Add("session:demo", "", shell)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for name, tc := range map[string]struct {
		until revier.Status
		gone  bool
	}{
		"the harness starts":               {until: revier.StatusWorking},
		"the harness starts and then ends": {until: revier.StatusBlocked, gone: true},
	} {
		rt.Replace(shell)
		starts()
		agents, err := c.Agents(ctx, []core.Addressed{{Project: demo(), Addr: "home:1"}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.WaitAny(ctx, agents, []revier.Status{tc.until}); err != nil || agents[0].Gone != tc.gone || agents[0].State.Status != revier.StatusWorking {
			t.Errorf("%s: WaitAny = %v with %+v; want gone %v, last working", name, err, agents, tc.gone)
		}
		rt.Replace(shell)
		starts()
		if agents, err = c.Agents(ctx, []core.Addressed{{Project: demo(), Addr: "home:1"}}); err != nil {
			t.Fatal(err)
		}
		if state, err := c.Wait(ctx, agents[0], []revier.Status{tc.until}); errors.Is(err, core.ErrAgentGone) != tc.gone || state.Status != revier.StatusWorking {
			t.Errorf("%s: Wait = %+v, %v; want gone %v, last working", name, state, err, tc.gone)
		}
	}
}

// waitFrom finds the agent in panel 1 with the first program in it, and waits
// while the others follow, each a second after the one before. It says how long
// the wait took.
func waitFrom(t *testing.T, until revier.Status, first revier.Panel, then ...revier.Panel) (core.Agent, time.Duration) {
	t.Helper()
	rt := hosttest.NewRuntime("hc")
	rt.Add("session:demo", "", first)
	c := newCore(rt, rt)
	agents, err := c.Agents(t.Context(), []core.Addressed{{Project: demo(), Addr: "home:1"}})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	var fed sync.WaitGroup
	defer fed.Wait()
	fed.Go(func() {
		for _, p := range then {
			time.Sleep(time.Second)
			rt.Replace(p)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if _, err := c.WaitAny(ctx, agents, []revier.Status{until}); err != nil {
		t.Errorf("WaitAny = %v with %+v", err, agents)
	}
	return agents[0], time.Since(start).Round(time.Second)
}

// What runs in an agent panel before its harness is seen can be a wrapper's
// tool, also where the wait finds it running already, or a harness that sends
// no records. The shell after it is the end only once it stays.
func TestAShellAfterAProgramThatSentNoRecordIsTheEndOnceItStays(t *testing.T) {
	shell := agentPanel(panel(revier.PanelShell, "sh"))
	tool := agentPanel(panel(revier.PanelTool, "mise"))
	codex := agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "working", App: "codex"}))
	for name, tc := range map[string]struct {
		first revier.Panel
		then  []revier.Panel
		gone  bool
		took  time.Duration
	}{
		"a tool runs at the lookup, then the harness": {tool, []revier.Panel{shell, codex}, false, 2 * time.Second},
		"two tools, then the harness":                 {shell, []revier.Panel{tool, shell, tool, shell, codex}, false, 5 * time.Second},
		"a harness with no records exits":             {tool, []revier.Panel{shell}, true, 11 * time.Second},
		"one that started in the wait exits":          {shell, []revier.Panel{tool, shell}, true, 12 * time.Second},
	} {
		synctest.Test(t, func(t *testing.T) {
			if a, took := waitFrom(t, revier.StatusWorking, tc.first, tc.then...); a.Gone != tc.gone || took != tc.took {
				t.Errorf("%s: gone %v after %s with %+v; want gone %v after %s", name, a.Gone, took, a, tc.gone, tc.took)
			}
		})
	}
}

// A view that hangs costs a survey a moment and the answer to what was seen,
// not its agents: they are read after it, on time that is left.
func TestAViewThatHangsCostsNoAgentItsState(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	rt.Add("session:demo", "", agentPanel(panel(revier.PanelTool, "codex", revier.ProgramStatus{State: "done", App: "codex"})))
	c := newCore(rt, hangingView{hosttest.NewView("kitty")})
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
