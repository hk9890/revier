// Layer L2: recording a session and planning its restore are decisions the
// core makes from what a host reports, so the fake host reports it.
package core_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// The recording is names: which project, which target, and what each agent was
// doing. A target with no live instance was not open and is left out, so
// restoring opens what was there and nothing else.
func TestSessionRecordsOnlyWhatIsOpen(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty",
		revier.Panel{ID: "1", Kind: revier.PanelShell, Title: "zsh"},
		agent("2", "abc-123", "/home/user/dev/github/revier"),
	)
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}, Ledger: &hosttest.FakeLedger{Stored: state.State{Current: "revier"}}}

	report := c.Survey(context.Background(), []core.Project{prepared(t, agentProject())})
	s, _ := c.Session(context.Background(), report)

	if s.Current != "revier" {
		t.Errorf("Current = %q, want the ledger's focused project", s.Current)
	}
	if len(s.Projects) != 1 {
		t.Fatalf("Projects = %+v, want one", s.Projects)
	}
	names := []revier.TargetName{}
	for _, tv := range s.Projects[0].Targets {
		names = append(names, tv.Name)
	}
	// notes is declared and not running; editor has no host here at all.
	if !slices.Equal(names, []revier.TargetName{"home"}) {
		t.Errorf("targets = %v, want only the live one", names)
	}
	want := []session.Agent{{Harness: "claude", Session: "abc-123", Dir: "/home/user/dev/github/revier"}}
	if got := s.Projects[0].Targets[0].Agents; !slices.Equal(got, want) {
		t.Errorf("agents = %+v, want %+v", got, want)
	}
}

// A save ends on the project of the focused window, where the person stood,
// and not on the project revier acted on last. A focused window no project
// owns leaves it the project revier acted on last.
func TestASaveEndsOnTheProjectOfTheFocusedWindow(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty")
	other := rt.Add("session:other", "kitty")
	stray := rt.Add("some tool nobody declared", "meld")
	c := &core.Core{Runtime: rt, View: rt, Ledger: &hosttest.FakeLedger{Stored: state.State{Current: "revier"}}}
	projects := []core.Project{prepared(t, project()), prepared(t, otherProject())}

	rt.SetFocus(other)
	if s, _ := c.Session(t.Context(), c.Survey(t.Context(), projects)); s.Current != "other" {
		t.Errorf("Current = %q, want other, the project of the focused window", s.Current)
	}
	rt.SetFocus(stray)
	if s, _ := c.Session(t.Context(), c.Survey(t.Context(), projects)); s.Current != "revier" {
		t.Errorf("Current = %q, want revier, the project acted on last: no project owns the focused window", s.Current)
	}
}

// The focused window is a project's by the survey's own word: a window bound
// to a target whose title its application changed is still that target's, and
// a terminal's OS window, which the window host reports focused, is the
// terminal's.
func TestASaveEndsOnTheProjectOfTheFocusedBoundOrBridgedWindow(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.SetCapabilities(revier.Capabilities{OSWindows: true})
	rt.Add("session:revier", "kitty")
	renamed := rt.Add("renamed by its app", "kitty")
	bound := map[revier.ProjectName]map[revier.TargetName]revier.TargetRef{"other": {"home": renamed}}
	c := &core.Core{Runtime: rt, View: rt, Ledger: &hosttest.FakeLedger{Stored: state.State{Current: "revier", Bound: bound}}}
	projects := []core.Project{prepared(t, project()), prepared(t, otherProject())}

	rt.SetFocus(renamed)
	if s, _ := c.Session(t.Context(), c.Survey(t.Context(), projects)); s.Current != "other" {
		t.Errorf("Current = %q, want other, whose bound window has the focus", s.Current)
	}

	wm := hosttest.New("wm")
	osw := wm.AddInstance(revier.Instance{Title: "renamed by its app", Class: "kitty", PID: 1002})
	wm.SetFocus(osw)
	c.Window = wm
	if s, _ := c.Session(t.Context(), c.Survey(t.Context(), projects)); s.Current != "other" {
		t.Errorf("Current = %q, want other, whose terminal the focused OS window holds", s.Current)
	}
}

// A save records the runtime targets alone. An open editor window is its
// application's to bring back, so the save leaves it out (decisions/0214).
func TestASaveRecordsHomeAndNotTheOpenEditorWindow(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty")
	wm := hosttest.New("wm")
	wm.Add("revier - code", "code")
	c := &core.Core{Runtime: rt, View: rt, Window: wm}

	report := c.Survey(t.Context(), []core.Project{prepared(t, agentProject())})
	s, gaps := c.Session(t.Context(), report)
	if len(s.Projects) != 1 {
		t.Fatalf("Projects = %+v, want one", s.Projects)
	}
	var names []revier.TargetName
	for _, tv := range s.Projects[0].Targets {
		names = append(names, tv.Name)
	}
	if !slices.Equal(names, []revier.TargetName{"home"}) {
		t.Errorf("targets = %v, want home alone and not the editor", names)
	}
	if notes := gaps.Notes(); len(notes) != 0 {
		t.Errorf("gaps = %q, want none: a window left out is no gap", notes)
	}
}

// Every agent is recorded in the order the runtime lists it, the one with no
// conversation too: the order is what a restore lays agents out by, and one
// left out would move every agent after it.
func TestSessionRecordsEveryAgentInOrder(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty",
		agent("1", "first", "/a"),
		revier.Panel{ID: "2", Kind: revier.PanelShell, Title: "zsh"},
		agent("3", "", ""),
		agent("4", "third", "/a/.claude/worktrees/tui"),
	)
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}}
	report := c.Survey(context.Background(), []core.Project{prepared(t, agentProject())})
	s, gaps := c.Session(context.Background(), report)

	want := []session.Agent{
		{Harness: "claude", Session: "first", Dir: "/a"},
		{Harness: "claude"},
		{Harness: "claude", Session: "third", Dir: "/a/.claude/worktrees/tui"},
	}
	if got := s.Projects[0].Targets[0].Agents; !slices.Equal(got, want) {
		t.Errorf("agents = %+v, want %+v", got, want)
	}
	if gaps.Unnamed != 1 {
		t.Errorf("Unnamed = %d, want the one with no conversation", gaps.Unnamed)
	}
}

// A shell in the foreground overrules a probe in a save as in the survey: a
// probe that reads what a host passed on, not the program, can still claim the
// panel of an agent that has ended, and a restore would open it again.
func TestSessionRecordsNoAgentWithAShellInTheForeground(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty",
		revier.Panel{ID: "1", Kind: revier.PanelShell, Title: "zsh"},
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "codex"},
	)
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{&hosttest.FakeProbe{Harness: "any"}}}
	report := c.Survey(context.Background(), []core.Project{prepared(t, agentProject())})
	s, _ := c.Session(context.Background(), report)
	if got := s.Projects[0].Targets[0].Agents; len(got) != 1 {
		t.Errorf("agents = %+v, want the tool's alone", got)
	}
}

// A save records the name of the probe that claimed the panel, not the
// harness the probe read in it, for the agent of the instance and of a tab
// target alike: a restore finds the agent that runs it by that name, and a
// probe may report any harness it reads in the panel, such as codex.
func TestSessionRecordsTheProbeThatClaimedTheAgent(t *testing.T) {
	rt := hosttest.NewRuntime("kitty")
	rt.Add("session:revier", "kitty",
		revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "codex"},
		revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "codex", Vars: map[string]string{core.PanelTargetVar: "tickets"}},
	)
	probe := &hosttest.FakeProbe{Harness: "agents", State: revier.AgentState{Harness: "codex", Status: revier.StatusIdle}}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}
	report := c.Survey(context.Background(), []core.Project{prepared(t, tabProject())})
	s, _ := c.Session(context.Background(), report)
	targets := s.Projects[0].Targets
	if len(targets) != 2 {
		t.Fatalf("targets = %+v, want home and the tickets tab", targets)
	}
	for _, target := range targets {
		if !slices.Equal(target.Agents, []session.Agent{{Harness: "agents"}}) {
			t.Errorf("%s agents = %+v, want the one of the probe agents", target.Name, target.Agents)
		}
	}
}

// A probe that can resume is recorded by its name whatever harness it reads:
// a restore finds the probe that resumes the conversation by that name.
func TestSessionRecordsAResumableProbeByItsName(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", agent("1", "first", "/a"))
	probe := resumable()
	probe.State = revier.AgentState{Harness: "claude-code", Status: revier.StatusIdle}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}
	report := c.Survey(context.Background(), []core.Project{prepared(t, agentProject())})
	s, _ := c.Session(context.Background(), report)
	want := []session.Agent{{Harness: "claude", Session: "first", Dir: "/a"}}
	if got := s.Projects[0].Targets[0].Agents; !slices.Equal(got, want) {
		t.Errorf("agents = %+v, want %+v", got, want)
	}
}

// A project with nothing open is not in the file: restoring it would open a
// workspace the save did not have.
func TestSessionLeavesOutAProjectWithNothingOpen(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("rt")}
	report := c.Survey(context.Background(), []core.Project{prepared(t, agentProject())})
	if s, _ := c.Session(context.Background(), report); len(s.Projects) != 0 {
		t.Errorf("Projects = %+v, want none", s.Projects)
	}
}

// An attachment is a live id with no launch argv anywhere in the model. It
// cannot be recorded, and recording it under a name it does not have would
// promise a restore that cannot happen.
func TestSessionLeavesOutAttachedInstances(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty")
	stray := rt.Add("some tool nobody declared", "meld")
	c := &core.Core{Runtime: rt, View: rt}

	attached := map[revier.ProjectName][]revier.TargetRef{"revier": {stray}}
	c.Ledger = attachments(attached)
	report := c.Survey(context.Background(), []core.Project{prepared(t, agentProject())})
	s, gaps := c.Session(context.Background(), report)
	if gaps.Attached != 1 {
		t.Errorf("gaps.Attached = %d, want the one attachment counted as left out", gaps.Attached)
	}
	for _, tv := range s.Projects[0].Targets {
		if tv.Name == "" {
			t.Errorf("an attachment was recorded: %+v", tv)
		}
	}
	if len(s.Projects[0].Targets) != 1 {
		t.Errorf("targets = %+v, want only home", s.Projects[0].Targets)
	}
}

// A probe without the capability, and one that cannot say, both record the
// agent with no conversation: it restores empty, which is the whole
// degradation. Either way the save counts the agent as unnamed, so the gap is
// said before the reboot.
func TestSessionRecordsNoConversationWithoutAResumableProbe(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", agent("1", "abc-123", "/a"))
	noConversation := []session.Agent{{Harness: "claude"}}

	plain := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{&hosttest.FakeProbe{Harness: "claude", Marker: "claude"}}}
	report := plain.Survey(context.Background(), []core.Project{prepared(t, agentProject())})
	s, gaps := plain.Session(context.Background(), report)
	if got := s.Projects[0].Targets[0].Agents; !slices.Equal(got, noConversation) {
		t.Errorf("agents = %+v, want the agent with no conversation from a probe that cannot name one", got)
	}
	if gaps.Unnamed != 1 {
		t.Errorf("Unnamed = %d, want the one agent", gaps.Unnamed)
	}

	failing := resumable()
	failing.SessionErr = errors.New("the harness did not answer")
	broken := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{failing}}
	report = broken.Survey(context.Background(), []core.Project{prepared(t, agentProject())})
	s, gaps = broken.Session(context.Background(), report)
	if got := s.Projects[0].Targets[0].Agents; !slices.Equal(got, noConversation) {
		t.Errorf("agents = %+v, want the agent with no conversation when the probe failed", got)
	}
	if gaps.Unnamed != 1 {
		t.Errorf("Unnamed = %d, want the one agent", gaps.Unnamed)
	}
	// The failure is said, with the probe's name, so an agent a broken probe
	// could not name is not taken for one no listing matched.
	if len(gaps.Failed) != 1 || !errors.Is(gaps.Failed[0], failing.SessionErr) || !strings.HasPrefix(gaps.Failed[0].Error(), "claude: ") {
		t.Errorf("Failed = %v, want the probe's error, named", gaps.Failed)
	}
}

// The probe may answer with a process - `claude agents --json` - so a save
// asks it once for every agent it claimed, across every project, not once per
// panel. An agent with an id and one without are told apart in that one
// answer.
func TestSessionAsksEachProbeOnceForTheWholeSave(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty",
		revier.Panel{ID: "1", Kind: revier.PanelShell, Title: "zsh"},
		agent("2", "abc-123", ""),
	)
	rt.Add("session:other", "kitty", agent("3", "", ""), agent("4", "def-456", ""))
	other := agentProject()
	other.Name = "other"
	other.Targets[0].Runtime.Name = "session:other"
	other.Targets[0].Runtime.Match = revier.Match{Title: "^session:other$"}
	probe := resumable()
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}

	report := c.Survey(context.Background(), []core.Project{prepared(t, agentProject()), prepared(t, other)})
	s, gaps := c.Session(context.Background(), report)

	if probe.Calls != 1 {
		t.Errorf("Sessions was called %d times, want once for the whole save", probe.Calls)
	}
	if gaps.Unnamed != 1 {
		t.Errorf("Unnamed = %d, want the one agent with no id", gaps.Unnamed)
	}
	if len(s.Projects) != 2 {
		t.Fatalf("projects = %+v, want both", s.Projects)
	}
	got := map[revier.ProjectName][]session.Agent{}
	for _, p := range s.Projects {
		got[p.Name] = p.Targets[0].Agents
	}
	if want := []session.Agent{{Harness: "claude", Session: "abc-123"}}; !slices.Equal(got["revier"], want) {
		t.Errorf("revier agents = %+v, want %+v", got["revier"], want)
	}
	if want := []session.Agent{{Harness: "claude"}, {Harness: "claude", Session: "def-456"}}; !slices.Equal(got["other"], want) {
		t.Errorf("other agents = %+v, want %+v", got["other"], want)
	}
}

// The plan is the whole of restore's policy, and every outcome but the launch
// is a normal one the command steps over.
func TestRestorePlanClassifiesEveryRecordedTarget(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty")      // home is up; notes is not
	c := &core.Core{Runtime: rt, View: rt} // no window host, so editor has none

	report := c.Survey(context.Background(), []core.Project{prepared(t, agentProject())})
	s := session.Session{Projects: []session.Project{
		{Name: "revier", Targets: []session.Target{
			{Name: "home"}, {Name: "notes"}, {Name: "editor"}, {Name: "gone"},
		}},
		{Name: "deleted-since", Targets: []session.Target{{Name: "home"}}},
	}}

	want := []core.RestoreAction{
		core.RestoreRunning,   // home, already up: restore leaves it alone
		core.RestoreLaunch,    // notes, declared and not running
		core.RestoreNoHost,    // editor, window-only on a headless machine
		core.RestoreNoTarget,  // gone, no longer declared
		core.RestoreNoProject, // the project file is not here any more
	}
	plan := c.RestorePlan(s, report)
	if len(plan) != len(want) {
		t.Fatalf("plan = %+v, want %d steps", plan, len(want))
	}
	for i, step := range plan {
		if step.Action != want[i] {
			t.Errorf("step %d (%s/%s) = %v, want %v", i, step.Project, step.Target, step.Action, want[i])
		}
	}
}

// Order is the file's and nothing reorders it: a launch is bound to the window
// that appears after it, so the caller has to walk the plan one at a time.
func TestRestorePlanKeepsTheFileOrder(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("rt")}
	report := c.Survey(context.Background(), []core.Project{prepared(t, agentProject())})
	s := session.Session{Projects: []session.Project{{Name: "revier", Targets: []session.Target{
		{Name: "notes"}, {Name: "home"},
	}}}}
	plan := c.RestorePlan(s, report)
	if plan[0].Target != "notes" || plan[1].Target != "home" {
		t.Errorf("plan = %+v, want the file's order", plan)
	}
}

// A dry run says what becomes of every recorded agent before anything opens,
// from the same realization a launch resolves, so the two cannot disagree.
func TestResumesSaysWhatBecomesOfEachAgent(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Probes: []revier.AgentProbe{resumable()}}
	p := prepared(t, agentProject())
	worktree := t.TempDir()

	home := c.Resumes(p, "home", []core.Resume{
		{Harness: "claude", Session: "abc-123", Dir: worktree},
		{Harness: "claude", Session: "def-456", Dir: worktree + "/removed"},
		{Harness: "claude"},
	})
	if want := []core.AgentOutcome{core.AgentResumed, core.AgentDirGone, core.AgentEmpty}; !slices.Equal(home, want) {
		t.Errorf("home agents = %v, want %v", home, want)
	}
}

// A target that lists no tab has no agent panel: its launch runs as declared
// and drops the recorded agents, and the dry run says the same.
func TestARestoreOfATargetWithNoTabsDropsItsAgents(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}}
	p := prepared(t, agentProject())
	resumes := []core.Resume{{Harness: "claude", Session: "abc-123"}}

	res, err := pressResuming(context.Background(), c, p, "notes", resumes)
	if err != nil {
		t.Fatalf("Go: %v", err)
	}
	want := []core.AgentOutcome{core.AgentDropped}
	if !slices.Equal(res.Agents, want) {
		t.Errorf("Agents = %v, want %v", res.Agents, want)
	}
	if dry := c.Resumes(p, "notes", resumes); !slices.Equal(dry, want) {
		t.Errorf("dry run = %v, want %v", dry, want)
	}
	if len(rt.Opened) != 1 || !slices.Equal(rt.Opened[0].Launch, []string{"less"}) || len(rt.Opened[0].Panels) != 0 || len(rt.Tabs) != 0 {
		t.Errorf("opened = %+v, tabs = %+v; want the launch alone", rt.Opened, rt.Tabs)
	}
}

// A target a window host realizes here has no panels, whatever its runtime
// realization declares: the launch drops its agents, and the dry run says so.
func TestResumesLaysAgentsOverTheRealizationThatWins(t *testing.T) {
	proj := agentProject()
	proj.Targets[0].Window = &revier.Realization{Launch: []string{"kitty"}, Match: revier.Match{Class: "^kitty$"}}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: hosttest.New("wm"), Probes: []revier.AgentProbe{resumable()}}

	got := c.Resumes(prepared(t, proj), "home", []core.Resume{{Harness: "claude", Session: "abc-123"}})
	if want := []core.AgentOutcome{core.AgentDropped}; !slices.Equal(got, want) {
		t.Errorf("agents = %v, want %v", got, want)
	}
}

// The resume reaches the host as a rewritten panel command, with the project's
// own arguments kept, started in the directory the agent worked in: a project
// that runs its agent with a model flag keeps the flag across a restore, and a
// worktree agent carries on in its worktree.
func TestRestoreLaunchesTheAgentOnItsConversation(t *testing.T) {
	c := &core.Core{Probes: []revier.AgentProbe{resumable()}}
	worktree := t.TempDir()

	panels := launched(t, c, agentProject(), []core.Resume{{Harness: "claude", Session: "abc-123", Dir: worktree}})
	if len(panels) != 2 {
		t.Fatalf("panels = %+v, want the layout", panels)
	}
	if !slices.Equal(panels[0].Command, []string{"zsh"}) || panels[0].Dir != "/home/user/dev/github/revier" {
		t.Errorf("the shell panel was rewritten: %+v", panels[0])
	}
	want := []string{"claude", "--model", "opus", "--resume", "abc-123"}
	if !slices.Equal(panels[1].Command, want) {
		t.Errorf("agent command = %v, want %v", panels[1].Command, want)
	}
	if panels[1].Dir != worktree {
		t.Errorf("agent starts in %q, want its worktree %q", panels[1].Dir, worktree)
	}
}

// tabPanels is the panels of each agent tab a runtime was asked to open.
func tabPanels(rt *hosttest.FakeRuntime) [][]revier.PanelSpec {
	var out [][]revier.PanelSpec
	for _, tab := range rt.Tabs {
		out = append(out, tab.Real.Panels)
	}
	return out
}

// Agents past the ones the layout declares were opened beside it by hand. Once
// the workspace is open, each gets an agent tab, in order - the tab `revier
// agent new` opens: the project's agent panel on its own conversation and the
// project's shell, both in the agent's directory. The panel that was current
// when the workspace opened is current again after them.
func TestRestoreOpensTheAgentsPastTheLayoutAsAgentTabs(t *testing.T) {
	root, worktree := t.TempDir(), t.TempDir()
	project := "/home/user/dev/github/revier"

	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}}
	res, err := pressResuming(context.Background(), c, prepared(t, agentProject()), "home", []core.Resume{
		{Harness: "claude", Session: "declared", Dir: root},
		{Harness: "claude", Session: "by-hand", Dir: worktree},
		{Harness: "claude"},
	})
	if err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	samePanels(t, "opened", rt.Opened[0].Panels, []revier.PanelSpec{
		{Kind: revier.PanelShell, Command: []string{"zsh"}, Dir: project},
		{Kind: revier.PanelAgent, Title: "Claude Code", Command: []string{"claude", "--model", "opus", "--resume", "declared"}, Dir: root},
	})
	tabs := tabPanels(rt)
	if len(tabs) != 2 {
		t.Fatalf("tabs = %+v, want an agent tab for each agent past the layout", tabs)
	}
	samePanels(t, "first tab", tabs[0], []revier.PanelSpec{
		{Kind: revier.PanelAgent, Title: "Claude Code", Command: []string{"claude", "--model", "opus", "--resume", "by-hand"}, Dir: worktree},
		{Kind: revier.PanelShell, Command: []string{"zsh"}, Dir: worktree},
	})
	samePanels(t, "second tab", tabs[1], []revier.PanelSpec{
		{Kind: revier.PanelAgent, Title: "Claude Code", Command: []string{"claude", "--model", "opus"}, Dir: project},
		{Kind: revier.PanelShell, Command: []string{"zsh"}, Dir: project},
	})
	if n := len(rt.PanelFocuses); n == 0 || rt.PanelFocuses[n-1] != rt.FirstPanel(res.Ref) {
		t.Errorf("panel focuses = %v, want the workspace's current panel last", rt.PanelFocuses)
	}
	if want := []core.AgentOutcome{core.AgentResumed, core.AgentResumed, core.AgentEmpty}; !slices.Equal(res.Agents, want) {
		t.Errorf("Agents = %v, want %v", res.Agents, want)
	}
}

// A worktree removed since the save: resumed anywhere else, the conversation
// carries on in the wrong checkout and its edits land there. The agent starts
// empty where the workspace starts instead.
func TestRestoreStartsAnAgentEmptyWhenItsDirectoryIsGone(t *testing.T) {
	c := &core.Core{Probes: []revier.AgentProbe{resumable()}}
	gone := t.TempDir() + "/removed-worktree"

	rt := restored(t, c, agentProject(), []core.Resume{
		{Harness: "claude", Session: "declared", Dir: gone},
		{Harness: "claude", Session: "by-hand", Dir: gone},
	})
	declared := rt.Opened[0].Panels[1]
	if !slices.Equal(declared.Command, []string{"claude", "--model", "opus"}) || declared.Dir != "/home/user/dev/github/revier" {
		t.Errorf("declared agent = %+v, want it empty where the workspace starts", declared)
	}
	tabs := tabPanels(rt)
	if len(tabs) != 1 {
		t.Fatalf("tabs = %+v, want the agent past the layout still opened", tabs)
	}
	if tab := tabs[0][0]; !slices.Equal(tab.Command, []string{"claude", "--model", "opus"}) || tab.Dir != "/home/user/dev/github/revier" {
		t.Errorf("tab agent = %+v, want it empty where the workspace starts", tab)
	}
}

// An agent whose harness gave a directory and no conversation starts empty in
// that directory, not where the workspace starts.
func TestRestoreStartsAnAgentWithNoConversationInItsDirectory(t *testing.T) {
	c := &core.Core{Probes: []revier.AgentProbe{resumable()}}
	sub := t.TempDir()

	rt := restored(t, c, agentProject(), []core.Resume{{Harness: "claude", Dir: sub}})
	agent := rt.Opened[0].Panels[1]
	if !slices.Equal(agent.Command, []string{"claude", "--model", "opus"}) || agent.Dir != sub {
		t.Errorf("agent = %+v, want it empty in %s", agent, sub)
	}
}

// A conversation its harness no longer keeps - one never filed, or pruned
// since the save - is not resumed: the harness would refuse it and end at
// once. The agent starts empty in its directory, and the restore says why.
func TestRestoreStartsAnAgentWhoseConversationIsGoneEmptyInItsDirectory(t *testing.T) {
	probe := resumable()
	probe.Gone = []revier.SessionID{"never-filed"}
	c := &core.Core{Probes: []revier.AgentProbe{probe}}
	sub := t.TempDir()

	rt := restored(t, c, agentProject(), []core.Resume{{Harness: "claude", Session: "never-filed", Dir: sub}})
	agent := rt.Opened[0].Panels[1]
	if !slices.Equal(agent.Command, []string{"claude", "--model", "opus"}) || agent.Dir != sub {
		t.Errorf("agent = %+v, want it empty in %s", agent, sub)
	}
	outcomes := c.Resumes(prepared(t, agentProject()), "home", []core.Resume{{Harness: "claude", Session: "never-filed", Dir: sub}})
	if want := []core.AgentOutcome{core.AgentConversationGone}; !slices.Equal(outcomes, want) {
		t.Errorf("outcomes = %v, want %v", outcomes, want)
	}
}

// A Resumable probe that cannot say whether its harness keeps a conversation
// has every conversation resumed, as before the question existed: an adapter
// written before it keeps working.
func TestAProbeThatIsNoHolderResumesEveryConversation(t *testing.T) {
	probe := resumable()
	probe.Gone = []revier.SessionID{"abc-123"}
	noHolder := struct {
		revier.AgentProbe
		revier.Resumable
	}{probe, probe}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Probes: []revier.AgentProbe{noHolder}}

	outcomes := c.Resumes(prepared(t, agentProject()), "home", []core.Resume{{Harness: "claude", Session: "abc-123"}})
	if want := []core.AgentOutcome{core.AgentResumed}; !slices.Equal(outcomes, want) {
		t.Errorf("outcomes = %v, want %v", outcomes, want)
	}
}

// A restore and `revier agent new` build an agent tab through the same code:
// the tab a restore opens for an agent is the tab agent new opens for the same
// conversation and directory.
func TestRestoreOpensTheTabAgentNewOpens(t *testing.T) {
	worktree := t.TempDir()
	r := core.Resume{Harness: "claude", Session: "by-hand", Dir: worktree}

	c := &core.Core{Probes: []revier.AgentProbe{resumable()}}
	restoredTab := tabPanels(restored(t, c, agentProject(), []core.Resume{{Harness: "claude"}, r}))[0]

	c, rt, p, _ := openWorkspace(t)
	if _, err := newAgent(t, c, p, "home", core.Resume{Session: "by-hand", Dir: worktree}); err != nil {
		t.Fatalf("NewAgent: %v", err)
	}
	samePanels(t, "agent new tab", tabPanels(rt)[0], restoredTab)
}

// A tab that fails after the workspace opened does not fail the launch: the
// workspace is focused and returned for binding, and the agents past the
// layout are named as not added, with the reason.
func TestRestoreKeepsTheWorkspaceWhenAnAgentTabFails(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.OpenTabErr = errors.New("kitty went away")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}}

	res, err := pressResuming(context.Background(), c, prepared(t, agentProject()), "home", []core.Resume{
		{Harness: "claude", Session: "a"}, {Harness: "claude", Session: "b"}, {Harness: "claude", Session: "c"},
	})
	if err != nil {
		t.Fatalf("ActivateWaiting: %v, want the open workspace kept", err)
	}
	if res.Ref.IsZero() || len(rt.Focuses) != 1 || rt.Focuses[0] != res.Ref {
		t.Errorf("Ref = %+v, focuses = %+v, want the workspace returned and focused", res.Ref, rt.Focuses)
	}
	if want := []core.AgentOutcome{core.AgentResumed, core.AgentNotAdded, core.AgentNotAdded}; !slices.Equal(res.Agents, want) {
		t.Errorf("Agents = %v, want %v", res.Agents, want)
	}
	if res.AgentErr == nil || !strings.Contains(res.AgentErr.Error(), "kitty went away") {
		t.Errorf("AgentErr = %v, want the reason", res.AgentErr)
	}
	if n := len(rt.PanelFocuses); n == 0 || rt.PanelFocuses[n-1] != rt.FirstPanel(res.Ref) {
		t.Errorf("panel focuses = %v, want the workspace's current panel again after the failed tab", rt.PanelFocuses)
	}
}

// The launch reports what it did with each recorded agent, which is what the
// restore prints: a count taken from the recording would say resumed for an
// agent the launch dropped.
func TestActivateWaitingReportsWhatBecameOfEachAgent(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Probes: []revier.AgentProbe{resumable()}}
	res, err := pressResuming(context.Background(), c, prepared(t, agentProject()), "home", []core.Resume{
		{Harness: "claude", Session: "abc-123"},
		{Harness: "opencode", Session: "def-456"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []core.AgentOutcome{core.AgentResumed, core.AgentUnresumable}; !slices.Equal(res.Agents, want) {
		t.Errorf("Agents = %v, want %v", res.Agents, want)
	}
}

// The realization arrives sharing the prepared project's panels. Writing the
// resume into it would leave the flag on every later keypress.
func TestResumeDoesNotEditTheProject(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}}
	p := prepared(t, agentProject())

	resumes := []core.Resume{{Harness: "claude", Session: "abc-123", Dir: t.TempDir()}, {Harness: "claude", Session: "def-456"}}
	if _, err := pressResuming(context.Background(), c, p, "home", resumes); err != nil {
		t.Fatal(err)
	}
	panels := p.Targets[3].Runtime.Panels
	if len(panels) != 2 {
		t.Errorf("the project now has %d panels, want its 2: a tab was added to it", len(panels))
	}
	want := []string{"claude", "--model", "opus"}
	if got := panels[1]; !slices.Equal(got.Command, want) || got.Dir != "/home/user/dev/github/revier" {
		t.Errorf("the project now reads %+v, want %v: the resume was written into it", got, want)
	}
}

// A recording this machine cannot honour is dropped, and that agent starts
// empty. Failing the restore instead would lose nineteen workspaces over one
// harness that is not installed here.
func TestResumeIsDroppedWhenNothingCanHonourIt(t *testing.T) {
	cases := []struct {
		name   string
		probes []revier.AgentProbe
		resume core.Resume
	}{
		{
			name:   "no probe of that harness",
			probes: []revier.AgentProbe{resumable()},
			resume: core.Resume{Harness: "opencode", Session: "abc-123"},
		},
		{
			name:   "the probe cannot resume",
			probes: []revier.AgentProbe{&hosttest.FakeProbe{Harness: "claude"}},
			resume: core.Resume{Harness: "claude", Session: "abc-123"},
		},
		{
			name:   "no conversation recorded",
			probes: []revier.AgentProbe{resumable()},
			resume: core.Resume{Harness: "claude"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			panels := launched(t, &core.Core{Probes: tc.probes}, agentProject(), []core.Resume{tc.resume})
			if !slices.Equal(panels[0].Command, []string{"zsh"}) {
				t.Errorf("shell command = %v, want the project as written", panels[0].Command)
			}
			if want := []string{"claude", "--model", "opus"}; !slices.Equal(panels[1].Command, want) {
				t.Errorf("agent command = %v, want the project as written", panels[1].Command)
			}
		})
	}
}

// A target its project file refuses is a mistake in the file, and the plan
// says so rather than blaming the machine for having no host.
func TestRestorePlanNamesARefusedTarget(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("rt")}
	p := prepared(t, agentProject())
	p.Refuse(1, errors.New("launch renders empty"))
	report := c.Survey(context.Background(), []core.Project{p})
	s := session.Session{Projects: []session.Project{{Name: "revier", Targets: []session.Target{{Name: "notes"}}}}}

	if plan := c.RestorePlan(s, report); len(plan) != 1 || plan[0].Action != core.RestoreRefused {
		t.Errorf("plan = %+v, want notes refused", plan)
	}
}

// A project whose file is refused can hold no target, and a recorded one is
// then refused with it, not missing from it.
func TestRestorePlanNamesARefusedProject(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("rt")}
	p := prepared(t, revier.Project{Name: "revier"})
	p.Invalid = errors.New("revier.toml: expected a key at line 2")
	report := c.Survey(t.Context(), []core.Project{p})
	s := session.Session{Projects: []session.Project{{Name: "revier", Targets: []session.Target{{Name: "home"}}}}}

	if plan := c.RestorePlan(s, report); len(plan) != 1 || plan[0].Action != core.RestoreRefused {
		t.Errorf("plan = %+v, want home refused", plan)
	}
}

// One instance can back two targets. Its agents are recorded once, or a
// restore would resume each conversation twice.
func TestSessionRecordsTheAgentsOfASharedInstanceOnce(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", agent("1", "abc-123", "/a"))
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}}
	proj := agentProject()
	proj.Targets[1].Runtime.Match = revier.Match{Title: "^session:revier$"}
	report := c.Survey(context.Background(), []core.Project{prepared(t, proj)})
	s, _ := c.Session(context.Background(), report)

	if got := s.Conversations(); got != 1 {
		t.Errorf("conversations = %d in %+v, want the one agent once", got, s.Projects)
	}
}

// named is the agentProject with a named agent, dtop, declared.
func named(t *testing.T) core.Project {
	t.Helper()
	p := prepared(t, agentProject())
	p.Agents = []core.NamedAgent{{Name: "dtop", Command: []string{"dtop"}}}
	return p
}

// A save records the named agent each agent's panel is marked with, and no
// name for the default agent, whose panel carries no mark.
func TestSessionRecordsTheNamedAgentEachPanelRuns(t *testing.T) {
	marked := agent("3", "", "")
	marked.Vars[revier.PanelAgentVar] = "dtop"
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", agent("1", "abc-123", "/a"), marked)
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}}
	report := c.Survey(context.Background(), []core.Project{named(t)})
	s, _ := c.Session(context.Background(), report)

	want := []session.Agent{{Harness: "claude", Session: "abc-123", Dir: "/a"}, {Harness: "claude", Name: "dtop"}}
	if got := s.Projects[0].Targets[0].Agents; !slices.Equal(got, want) {
		t.Errorf("agents = %+v, want %+v", got, want)
	}
	if plan := c.RestorePlan(s, report); len(plan) != 1 || plan[0].Resumes[1].Agent != "dtop" {
		t.Errorf("plan = %+v, want the name carried to the restore", plan)
	}
}

// A named agent past the layout comes back as its own tab, marked with its
// name as agent new marks it; the default agent beside it gets the default
// agent's tab with no mark.
func TestRestoreOpensANamedAgentInItsOwnTab(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}}
	res, err := pressResuming(context.Background(), c, named(t), "home", []core.Resume{
		{Harness: "claude"}, {Harness: "dtop", Agent: "dtop"}, {Harness: "claude"},
	})
	if err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	if len(rt.Tabs) != 2 {
		t.Fatalf("tabs = %+v, want one per agent past the layout", rt.Tabs)
	}
	project := "/home/user/dev/github/revier"
	samePanels(t, "named tab", rt.Tabs[0].Real.Panels, []revier.PanelSpec{
		{Kind: revier.PanelAgent, Title: "dtop", Command: []string{"dtop"}, Dir: project},
		{Kind: revier.PanelShell, Command: []string{"zsh"}, Dir: project},
	})
	if want := map[string]string{revier.PanelAgentVar: "dtop"}; !maps.Equal(rt.Tabs[0].Vars, want) {
		t.Errorf("named tab vars = %v, want %v", rt.Tabs[0].Vars, want)
	}
	if rt.Tabs[1].Real.Panels[0].Title != "Claude Code" || len(rt.Tabs[1].Vars) != 0 {
		t.Errorf("default tab = %+v, want the default agent, unmarked", rt.Tabs[1])
	}
	if want := []core.AgentOutcome{core.AgentEmpty, core.AgentEmpty, core.AgentEmpty}; !slices.Equal(res.Agents, want) {
		t.Errorf("Agents = %v, want %v", res.Agents, want)
	}
}

// A name the project no longer declares is not restored, and never as
// another program: the default agent in its place is not the agent that ran.
// The agents after it still come back, and the dry run says the same.
func TestRestoreDropsANamedAgentItsProjectNoLongerDeclares(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}}
	resumes := []core.Resume{{Harness: "claude"}, {Harness: "claude", Session: "abc-123", Agent: "review"}, {Harness: "dtop", Agent: "dtop"}}
	want := []core.AgentOutcome{core.AgentEmpty, core.AgentUnknown, core.AgentEmpty}
	if got := c.Resumes(named(t), "home", resumes); !slices.Equal(got, want) {
		t.Errorf("Resumes = %v, want %v", got, want)
	}

	res, err := pressResuming(context.Background(), c, named(t), "home", resumes)
	if err != nil || !slices.Equal(res.Agents, want) {
		t.Fatalf("press = %+v, %v; want %v", res.Agents, err, want)
	}
	if len(rt.Tabs) != 1 || rt.Tabs[0].Real.Panels[0].Title != "dtop" {
		t.Errorf("tabs = %+v, want dtop's tab alone", rt.Tabs)
	}
	if note := core.AgentsNote("opened", res.Agents, resumes, nil); !strings.Contains(note, `1 agent not restored: the project no longer declares the named agent "review"`) {
		t.Errorf("note = %q, want the agent with no declaration named", note)
	}
	two := []core.Resume{{Agent: "review"}, {Agent: "old"}, {Agent: "review"}}
	unknown := []core.AgentOutcome{core.AgentUnknown, core.AgentUnknown, core.AgentUnknown}
	if note, want := core.AgentsNote("opened", unknown, two, nil), `opened, 3 agents not restored: the project no longer declares the named agents "review", "old"`; note != want {
		t.Errorf("note = %q, want %q", note, want)
	}
}

// A program started by hand in a panel carries no mark, so a save records it
// by harness alone. Its restore opens the agent that runs that harness, marked
// with its name so the next save records it, and never the default agent: a
// dtop came back as claude. The probe that read dtop at the save need not
// read the wrapper at the restore: the named agent dtop runs dtop.
func TestRestoreOpensTheAgentThatRunsARecordedHarness(t *testing.T) {
	dtop := revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "dtop", Vars: map[string]string{}}
	rt := hosttest.NewRuntime("rt")
	dir := t.TempDir()
	rt.Add("session:revier", "kitty", agent("1", "abc-123", dir), dtop)
	saver := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable(), &hosttest.FakeProbe{Harness: "dtop", Marker: "dtop"}}}
	report := saver.Survey(t.Context(), []core.Project{wrapped(t)})
	s, _ := saver.Session(t.Context(), report)
	if got, want := s.Projects[0].Targets[0].Agents, []session.Agent{{Harness: "claude", Session: "abc-123", Dir: dir}, {Harness: "dtop"}}; !slices.Equal(got, want) {
		t.Fatalf("agents = %+v, want %+v", got, want)
	}
	plan := saver.RestorePlan(s, report)
	if len(plan) != 1 {
		t.Fatalf("plan = %+v, want the workspace", plan)
	}

	for name, probes := range map[string][]revier.AgentProbe{
		"a probe reads dtop":      {resumable(), &hosttest.FakeProbe{Harness: "dtop", Marker: "dtop"}},
		"no probe reads wrappers": {resumable()},
	} {
		t.Run(name, func(t *testing.T) {
			rt := hosttest.NewRuntime("rt")
			c := &core.Core{Runtime: rt, View: rt, Probes: probes}
			want := []core.AgentOutcome{core.AgentResumed, core.AgentEmpty}
			if got := c.Resumes(wrapped(t), "home", plan[0].Resumes); !slices.Equal(got, want) {
				t.Errorf("Resumes = %v, want %v", got, want)
			}
			res, err := pressResuming(t.Context(), c, wrapped(t), "home", plan[0].Resumes)
			if err != nil || !slices.Equal(res.Agents, want) {
				t.Fatalf("press = %v, %v; want %v", res.Agents, err, want)
			}
			if len(rt.Tabs) != 1 || rt.Tabs[0].Real.Panels[0].Title != "dtop" || !slices.Equal(rt.Tabs[0].Real.Panels[0].Command, wrapped(t).Agents[1].Command) {
				t.Fatalf("tabs = %+v, want the dtop agent's tab alone", rt.Tabs)
			}
			if want := map[string]string{revier.PanelAgentVar: "dtop"}; !maps.Equal(rt.Tabs[0].Vars, want) {
				t.Errorf("vars = %v, want %v", rt.Tabs[0].Vars, want)
			}
		})
	}
}

// An agent with no name whose harness no agent of the project runs is not
// restored when the default agent is known to run another one: claude in its
// place is not the agent that ran. The note names the harness.
func TestRestoreDropsAnAgentWhoseHarnessNoAgentRuns(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.NewResumableProbe("claude", "Claude")}}
	resumes := []core.Resume{{Harness: "claude"}, {Harness: "codex"}, {Harness: "claude"}}
	want := []core.AgentOutcome{core.AgentEmpty, core.AgentUnknown, core.AgentEmpty}
	if got := c.Resumes(named(t), "home", resumes); !slices.Equal(got, want) {
		t.Errorf("Resumes = %v, want %v", got, want)
	}
	res, err := pressResuming(t.Context(), c, named(t), "home", resumes)
	if err != nil || !slices.Equal(res.Agents, want) {
		t.Fatalf("press = %v, %v; want %v", res.Agents, err, want)
	}
	if len(rt.Tabs) != 1 || rt.Tabs[0].Real.Panels[0].Title != "Claude Code" || len(rt.Tabs[0].Vars) != 0 {
		t.Errorf("tabs = %+v, want the default agent's tab for claude alone", rt.Tabs)
	}
	if note, want := core.AgentsNote("opened", res.Agents, resumes, nil), `opened, 1 agent not restored: no agent of the project runs "codex"`; note != want {
		t.Errorf("note = %q, want %q", note, want)
	}
}

// A default agent that is a wrapper can run any harness, so an unmarked tab
// of it comes back as the default agent, also when a named agent that a probe
// reads runs the same harness: that agent is not the one that ran. Only a
// named agent whose name is the harness comes back in its place.
func TestRestoreKeepsAWrapperDefaultForAHarnessAnotherAgentRuns(t *testing.T) {
	proj := agentProject()
	proj.Targets[3].Runtime.Panels[1] = revier.PanelSpec{
		Kind: revier.PanelAgent, Title: "Claude Code",
		Command: []string{"zsh", "-ilc", "exec claude"},
	}
	p := prepared(t, proj)
	p.Agents = []core.NamedAgent{{Name: "opus", Command: []string{"claude", "--model", "opus"}}}
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.NewResumableProbe("claude", "opus")}}

	// The first agent fills the layout's agent panel; the second is past it.
	if _, err := pressResuming(t.Context(), c, p, "home", []core.Resume{{Harness: "claude"}, {Harness: "claude"}}); err != nil {
		t.Fatal(err)
	}
	if len(rt.Tabs) != 1 || rt.Tabs[0].Real.Panels[0].Title != "Claude Code" || len(rt.Tabs[0].Vars) != 0 {
		t.Errorf("tabs = %+v, want the default agent's tab, unmarked", rt.Tabs)
	}
}

// Claude Code names a session from its start, but keeps no transcript of it
// until its first prompt. A save records such an agent with its id, marked
// unfiled. Its restore starts it empty and does not say that its
// conversation is gone. When the agent ran on after the save, as after a
// close that stopped before it, and got its first prompt, the restore
// resumes it.
func TestASaveMarksAnAgentNeverPromptedUnfiled(t *testing.T) {
	dir := t.TempDir()
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", agent("1", "abc-123", dir), agent("2", "never-prompted", dir))
	probe := resumable()
	probe.Gone = []revier.SessionID{"never-prompted"}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}
	report := c.Survey(t.Context(), []core.Project{prepared(t, agentProject())})

	s, _ := c.Session(t.Context(), report)
	want := []session.Agent{{Harness: "claude", Session: "abc-123", Dir: dir}, {Harness: "claude", Session: "never-prompted", Dir: dir, Unfiled: true}}
	if got := s.Projects[0].Targets[0].Agents; !slices.Equal(got, want) {
		t.Fatalf("agents = %+v, want %+v", got, want)
	}
	plan := c.RestorePlan(s, report)

	for name, tc := range map[string]struct {
		gone []revier.SessionID
		want []core.AgentOutcome
	}{
		"never prompted":          {[]revier.SessionID{"never-prompted"}, []core.AgentOutcome{core.AgentResumed, core.AgentEmpty}},
		"prompted after the save": {nil, []core.AgentOutcome{core.AgentResumed, core.AgentResumed}},
	} {
		t.Run(name, func(t *testing.T) {
			probe := resumable()
			probe.Gone = tc.gone
			restoring := hosttest.NewRuntime("rt")
			restorer := &core.Core{Runtime: restoring, View: restoring, Probes: []revier.AgentProbe{probe}}
			if got := restorer.Resumes(prepared(t, agentProject()), "home", plan[0].Resumes); !slices.Equal(got, tc.want) {
				t.Errorf("Resumes = %v, want %v", got, tc.want)
			}
			res, err := pressResuming(t.Context(), restorer, prepared(t, agentProject()), "home", plan[0].Resumes)
			if err != nil || !slices.Equal(res.Agents, tc.want) {
				t.Fatalf("press = %v, %v; want %v", res.Agents, err, tc.want)
			}
			if note := core.AgentsNote("opened", res.Agents, plan[0].Resumes, nil); strings.Contains(note, "conversation gone") {
				t.Errorf("note = %q, want no conversation said gone", note)
			}
		})
	}
}

// A probe can report a harness under another name than its own, and a save
// records the probe's name, not the harness it reported. An agent so
// recorded with no name comes back as the default agent that probe reads.
func TestRestoreKeepsTheDefaultForAHarnessItsProbeReportedUnderAnotherName(t *testing.T) {
	proj := agentProject()
	proj.Targets[3].Runtime.Panels[1] = revier.PanelSpec{Kind: revier.PanelAgent, Title: "aider", Command: []string{"aider"}}
	probes := func() []revier.AgentProbe {
		return []revier.AgentProbe{resumable(), &hosttest.FakeProbe{Harness: "aider", Marker: "aider", State: revier.AgentState{Harness: "aider-chat"}}}
	}
	aider := revier.Panel{Kind: revier.PanelTool, Title: "aider", Vars: map[string]string{}}
	first, second := aider, aider
	first.ID, second.ID = "1", "2"
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", first, second)
	saver := &core.Core{Runtime: rt, View: rt, Probes: probes()}
	report := saver.Survey(t.Context(), []core.Project{prepared(t, proj)})
	s, _ := saver.Session(t.Context(), report)
	if got, want := s.Projects[0].Targets[0].Agents, []session.Agent{{Harness: "aider"}, {Harness: "aider"}}; !slices.Equal(got, want) {
		t.Fatalf("agents = %+v, want %+v", got, want)
	}
	plan := saver.RestorePlan(s, report)

	restoring := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: restoring, View: restoring, Probes: probes()}
	want := []core.AgentOutcome{core.AgentEmpty, core.AgentEmpty}
	res, err := pressResuming(t.Context(), c, prepared(t, proj), "home", plan[0].Resumes)
	if err != nil || !slices.Equal(res.Agents, want) {
		t.Fatalf("press = %v, %v; want %v", res.Agents, err, want)
	}
	if len(restoring.Tabs) != 1 || restoring.Tabs[0].Real.Panels[0].Title != "aider" || len(restoring.Tabs[0].Vars) != 0 {
		t.Errorf("tabs = %+v, want the default agent's tab, unmarked", restoring.Tabs)
	}
}

// A default agent whose probe cannot resume does not take an agent another
// probe claimed: an unnamed aider agent past the layout, whose probe reports
// another harness name, comes back as the named aider agent and not
// as the default opencode.
func TestAnUnnamedAgentOfAProbeThatReportsAnotherNameComesBackAsItsNamedAgent(t *testing.T) {
	proj := agentProject()
	proj.Targets[3].Runtime.Panels[1] = revier.PanelSpec{Kind: revier.PanelAgent, Title: "opencode", Command: []string{"opencode"}}
	probes := func() []revier.AgentProbe {
		return []revier.AgentProbe{
			resumable(),
			&hosttest.FakeProbe{Harness: "opencode", Marker: "opencode"},
			&hosttest.FakeProbe{Harness: "aider", Marker: "aider", State: revier.AgentState{Harness: "aider-chat"}},
		}
	}
	opencode := revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "opencode", Vars: map[string]string{}}
	aider := revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "aider", Vars: map[string]string{}}
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", opencode, aider)
	saver := &core.Core{Runtime: rt, View: rt, Probes: probes()}
	project := prepared(t, proj)
	project.Agents = []core.NamedAgent{{Name: "aider", Command: []string{"aider"}}}
	report := saver.Survey(t.Context(), []core.Project{project})
	s, _ := saver.Session(t.Context(), report)
	plan := saver.RestorePlan(s, report)

	restoring := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: restoring, View: restoring, Probes: probes()}
	res, err := pressResuming(t.Context(), c, project, "home", plan[0].Resumes)
	if err != nil || !slices.Equal(res.Agents, []core.AgentOutcome{core.AgentEmpty, core.AgentEmpty}) || !slices.Equal(res.As, []string{"", "aider"}) {
		t.Fatalf("press = %v as %q, %v; want both empty, the second as aider", res.Agents, res.As, err)
	}
	if len(restoring.Tabs) != 1 || restoring.Tabs[0].Real.Panels[0].Title != "aider" || restoring.Tabs[0].Vars[revier.PanelAgentVar] != "aider" {
		t.Errorf("tabs = %+v, want the aider agent's tab, marked", restoring.Tabs)
	}
}
