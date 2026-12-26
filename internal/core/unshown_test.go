// Layer L2: an agent asked for with no focus in a project that is not open is
// a launch on the runtime alone, which the core decides.
package core_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// unshown is `revier agent new --no-focus -p demo`.
var unshown = core.TabRequest{Kind: revier.PanelAgent, Project: "demo", NoFocus: true}

// closedDemo is the project demo, not open, on a runtime shown by a view that
// opens windows, after a full shutdown that left other the current project.
func closedDemo(t *testing.T) (*core.Core, *hosttest.FakeRuntime, *osWindowView, []core.Project) {
	t.Helper()
	rt, wm := hosttest.NewRuntime("hc"), hosttest.New("wm")
	view := &osWindowView{FakeView: hosttest.NewView("kitty"), wm: wm, windows: map[string]revier.TargetRef{}}
	l := &hosttest.FakeLedger{Stored: state.State{Current: "other"}}
	l.Stored.MarkShutDown(time.Now(), "s1")
	c := &core.Core{Runtime: rt, View: view, Window: wm, Ledger: l, Probes: []revier.AgentProbe{resumable()}}
	return c, rt, view, []core.Project{placeProject(t, "demo")}
}

// The workspace runs with the layout's own agent and a tab for the caller's.
// No window opens and nothing takes the focus, and the current project and the
// shutdown on record stay the person's (decisions/0234).
func TestAnAgentWithNoFocusStartsAClosedProjectInNoWindow(t *testing.T) {
	c, rt, view, projects := closedDemo(t)

	placed := placeTab(t, c, projects, unshown)
	if len(rt.Opened) != 1 || len(rt.Tabs) != 1 {
		t.Fatalf("opened %d workspaces and %d tabs, want one of each", len(rt.Opened), len(rt.Tabs))
	}
	if want := core.Address("demo", "home", rt.Tabs[0].Panel); placed.Address != want || placed.Started != "demo:home" {
		t.Errorf("placed = %+v, want the address %s and demo:home started", placed, want)
	}
	if len(view.windows) != 0 || len(view.wm.Focuses) != 0 || len(view.wm.Opened) != 0 {
		t.Errorf("windows %v, focuses %v, opened %v; want none", view.windows, view.wm.Focuses, view.wm.Opened)
	}
	st := c.Ledger.State()
	if st.Current != "other" || st.ShutDown == nil || st.Bound["demo"]["home"] != rt.Tabs[0].Ref {
		t.Errorf("state = %+v, want other current, the shutdown kept and home bound", st)
	}
	if events := c.Ledger.(*hosttest.FakeLedger).Recorded(); len(events) != 1 || events[0].Kind != revier.EventAgentNew {
		t.Errorf("events = %+v, want the new agent alone: nobody pressed the project", events)
	}

	if again := placeTab(t, c, projects, unshown); again.Started != "" || len(rt.Opened) != 1 || len(rt.Tabs) != 2 {
		t.Errorf("a second agent: placed %+v, %d workspaces, %d tabs; want one more tab alone", again, len(rt.Opened), len(rt.Tabs))
	}
}

// reaches is each way the person reaches the workspace demo that runs in the
// instance ref.
var reaches = map[string]func(*testing.T, *core.Core, revier.TargetRef, revier.PanelID, []core.Project) error{
	"a press": func(t *testing.T, c *core.Core, _ revier.TargetRef, _ revier.PanelID, projects []core.Project) error {
		_, err := press(t.Context(), c, projects[0], "home")
		return err
	},
	"a focus of the agent": func(t *testing.T, c *core.Core, ref revier.TargetRef, panel revier.PanelID, _ []core.Project) error {
		return c.GoAgent(t.Context(), "demo", revier.AgentView{Ref: ref, Panel: panel})
	},
	"a new agent": func(t *testing.T, c *core.Core, _ revier.TargetRef, _ revier.PanelID, projects []core.Project) error {
		_, err := c.PlaceTab(t.Context(), projects, core.TabRequest{Kind: revier.PanelAgent, Project: "demo"})
		return err
	},
	"a new shell": func(t *testing.T, c *core.Core, _ revier.TargetRef, _ revier.PanelID, projects []core.Project) error {
		_, err := c.PlaceTab(t.Context(), projects, core.TabRequest{Kind: revier.PanelShell, Project: "demo"})
		return err
	},
}

// endOnRecord puts a full shutdown and an end set aside in c's state.
func endOnRecord(c *core.Core) {
	c.Ledger.Update(func(st *state.State) bool {
		st.MarkShutDown(time.Now(), "s1")
		st.Unclean = &state.Unclean{At: time.Now(), Session: "s0"}
		return true
	})
}

// However the person first reaches the workspace, it shows in one window over
// the running terminals. It is an open, so it ends the shutdown on record and
// an end set aside.
func TestThePersonsFirstOpenAfterAnUnshownStartShowsItAndEndsTheShutdown(t *testing.T) {
	for name, reach := range reaches {
		t.Run(name, func(t *testing.T) {
			c, rt, view, projects := closedDemo(t)
			placeTab(t, c, projects, unshown)
			endOnRecord(c)

			if err := reach(t, c, rt.Tabs[0].Ref, rt.Tabs[0].Panel, projects); err != nil {
				t.Fatal(err)
			}
			if len(rt.Opened) != 1 || len(view.windows) != 1 {
				t.Errorf("%d workspaces, %d windows; want the running one in one window", len(rt.Opened), len(view.windows))
			}
			if st := c.Ledger.State(); st.Current != "demo" || st.ShutDown != nil || st.Unclean != nil {
				t.Errorf("current %q, shutdown %+v, end set aside %+v; want demo and none", st.Current, st.ShutDown, st.Unclean)
			}
		})
	}
}

// A workspace the person reached already, which a shutdown can leave open,
// opens nothing when they reach it again: the restore of the others is still
// offered.
func TestReachingAWorkspaceAgainKeepsTheShutdownOnRecord(t *testing.T) {
	for name, reach := range reaches {
		t.Run(name, func(t *testing.T) {
			c, rt, _, projects := closedDemo(t)
			placeTab(t, c, projects, unshown)
			if _, err := press(t.Context(), c, projects[0], "home"); err != nil {
				t.Fatal(err)
			}
			endOnRecord(c)

			if err := reach(t, c, rt.Tabs[0].Ref, rt.Tabs[0].Panel, projects); err != nil {
				t.Fatal(err)
			}
			if st := c.Ledger.State(); st.Current != "demo" || st.ShutDown == nil || st.Unclean == nil {
				t.Errorf("current %q, shutdown %+v, end set aside %+v; want demo and both kept", st.Current, st.ShutDown, st.Unclean)
			}
		})
	}
}

// After an end with no shutdown, a workspace an agent started since holds none
// of the conversations that were open, so the end lost them. One the surface saw
// after the agent started it lost nothing.
func TestAWorkspaceAnAgentStartedSinceTheEndIsLost(t *testing.T) {
	c, _, _, projects := closedDemo(t)
	seen := session.Session{At: time.Now().Add(-time.Minute), Projects: []session.Project{{Name: "demo", Targets: []session.Target{{Name: "home"}}}}}
	placeTab(t, c, projects, unshown)

	report := survey(t, c, projects)
	if !c.Lost(seen, report) {
		t.Error("Lost = false with the workspace started since, want true")
	}
	seen.At = time.Now().Add(time.Minute)
	if c.Lost(seen, report) {
		t.Error("Lost = true with the started workspace seen running, want false")
	}
}

// Calls at once, each a process of its own, make one workspace and one agent
// each.
func TestUnshownStartsAtOnceMakeOneWorkspace(t *testing.T) {
	rt, root := hosttest.NewRuntime("hc"), t.TempDir()
	projects := []core.Project{placeProject(t, "demo")}
	rt.OnOpen = func(revier.Realization) { time.Sleep(50 * time.Millisecond) }

	var calls sync.WaitGroup
	placed, errs := make([]core.PlacedTab, 4), make([]error, 4)
	for i := range placed {
		calls.Go(func() {
			c := &core.Core{Runtime: rt, Ledger: ledger.File{Root: root}}
			placed[i], errs[i] = c.PlaceTab(t.Context(), projects, unshown)
		})
	}
	calls.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	addresses, started := map[string]bool{}, 0
	for _, p := range placed {
		addresses[p.Address] = true
		if p.Started != "" {
			started++
		}
	}
	if len(rt.Opened) != 1 || len(rt.Tabs) != 4 || len(addresses) != 4 || started != 1 {
		t.Errorf("%d workspaces, %d tabs, addresses %v, %d said they started it; want 1, 4, 4 and 1", len(rt.Opened), len(rt.Tabs), addresses, started)
	}
}

// What refuses the agent refuses it before anything starts.
func TestARefusedAgentStartsNoClosedProject(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	missing := func(url string) func(*revier.Project) {
		return func(p *revier.Project) { p.Path, p.GitURL = gone, url }
	}
	for name, tc := range map[string]struct {
		req  core.TabRequest
		edit func(*revier.Project)
		want string
	}{
		"an unknown agent":            {req: core.TabRequest{Resume: core.Resume{Agent: "nobody"}}, want: "no agent named \"nobody\""},
		"a conversation that is gone": {req: core.TabRequest{Resume: core.Resume{Session: "pruned"}}, want: "pruned cannot be resumed"},
		"a directory that is gone":    {req: core.TabRequest{Dir: gone}, want: "--dir " + gone + ": not a directory"},
		"a checkout to clone":         {edit: missing("https://example.invalid/demo"), want: "its checkout " + gone + " is missing"},
		"a checkout with no git_url":  {edit: missing(""), want: "its checkout " + gone + " is missing, and the project file records no git_url"},
		"a home that is a window": {req: core.TabRequest{Target: "home"}, edit: func(p *revier.Project) {
			p.Targets[0].Window = &revier.Realization{Launch: []string{"code"}, Match: revier.Match{Class: "^code$"}}
		}, want: core.ErrNoTabsToOpen.Error()},
		"a target with no agent": {req: core.TabRequest{Target: "side"}, want: core.ErrNoAgent.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			c, rt, view, _ := closedDemo(t)
			probe := resumable()
			probe.Gone = []revier.SessionID{"pruned"}
			c.Probes = []revier.AgentProbe{probe}
			raw := placeProject(t, "demo").Project
			raw.Targets = append(raw.Targets, revier.Target{Name: "side", Runtime: &revier.Realization{
				Name: "side", Launch: []string{"less"}, Match: revier.Match{Title: "^side$"}}})
			if tc.edit != nil {
				tc.edit(&raw)
			}
			req := tc.req
			req.Kind, req.Project, req.NoFocus = unshown.Kind, unshown.Project, true

			placed, err := c.PlaceTab(t.Context(), []core.Project{prepared(t, raw)}, req)
			if err == nil || !strings.Contains(err.Error(), tc.want) || placed != (core.PlacedTab{}) {
				t.Errorf("placed %+v, err = %v; want %q", placed, err, tc.want)
			}
			if len(rt.Opened)+len(view.wm.Opened) != 0 {
				t.Errorf("opened %v and %v, want nothing", rt.Opened, view.wm.Opened)
			}
		})
	}
}

// A missing checkout is the caller's to clone, and only once nothing else
// refuses the agent.
func TestAMissingCheckoutIsToCloneOnlyWhenNothingElseRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		req    core.TabRequest
		gitURL string
		clone  bool
		dir    string // --dir, below the missing checkout
	}{
		"a directory in the checkout": {gitURL: "https://example.invalid/demo", clone: true, dir: "sub"},
		"the same with no git_url":    {dir: "sub"},
		"a directory beside it":       {gitURL: "https://example.invalid/demo", dir: "../sub"},
		"an agent that can start":     {gitURL: "https://example.invalid/demo", clone: true},
		"no git_url":                  {},
		"an unknown agent":            {req: core.TabRequest{Resume: core.Resume{Agent: "nobody"}}, gitURL: "https://example.invalid/demo"},
		"a conversation that is gone": {req: core.TabRequest{Resume: core.Resume{Session: "pruned"}}, gitURL: "https://example.invalid/demo"},
		"the focus":                   {req: core.TabRequest{Target: "home"}, gitURL: "https://example.invalid/demo"},
	} {
		t.Run(name, func(t *testing.T) {
			c, rt, _, _ := closedDemo(t)
			probe := resumable()
			probe.Gone = []revier.SessionID{"pruned"}
			c.Probes = []revier.AgentProbe{probe}
			raw := placeProject(t, "demo").Project
			raw.Path, raw.GitURL = filepath.Join(t.TempDir(), "gone"), tc.gitURL
			req := tc.req
			req.Kind, req.Project, req.NoFocus = unshown.Kind, unshown.Project, name != "the focus"
			if tc.dir != "" {
				req.Dir = filepath.Join(raw.Path, tc.dir)
			}

			_, err := c.PlaceTab(t.Context(), []core.Project{prepared(t, raw)}, req)
			missing, ok := errors.AsType[core.MissingCheckout](err)
			if err == nil || ok != tc.clone || ok && missing.Project.GitURL != tc.gitURL {
				t.Errorf("err = %v, asks for a clone = %v; want %v", err, ok, tc.clone)
			}
			if len(rt.Opened) != 0 {
				t.Errorf("opened %v, want nothing", rt.Opened)
			}
		})
	}
}

// Nothing starts in a checkout that a clone of another revier still fills. A
// workspace that is open is raised all the same.
func TestNothingStartsInACheckoutBeingCloned(t *testing.T) {
	c, rt, _, projects := closedDemo(t)
	l := c.Ledger.(*hosttest.FakeLedger)
	l.Filling = projects[0].Path
	command := hosttest.Prepare([]revier.Project{{Name: "demo", Path: projects[0].Path, Targets: []revier.Target{
		{Name: "build", Command: &revier.Command{Run: []string{"make"}}}}}})[0]
	c.Run = func(context.Context, []string, string) error { t.Error("the command ran in the checkout"); return nil }
	starts := map[string]func() error{
		"a command": func() error { _, err := press(t.Context(), c, command, "build"); return err },
		"a press":   func() error { _, err := press(t.Context(), c, projects[0], "home"); return err },
		"an agent": func() error {
			req := unshown
			req.Dir = filepath.Join(projects[0].Path, "not-yet-there")
			_, err := c.PlaceTab(t.Context(), projects, req)
			return err
		},
	}
	for name, start := range starts {
		if missing, ok := errors.AsType[core.MissingCheckout](start()); !ok || !missing.Filling {
			t.Errorf("%s: err = %v, want the clone named", name, start())
		}
	}
	if len(rt.Opened) != 0 {
		t.Fatalf("opened %v, want nothing", rt.Opened)
	}
	l.Filling = ""
	placeTab(t, c, projects, unshown)
	l.Filling = projects[0].Path
	if err := starts["a press"](); err != nil {
		t.Errorf("a press on the open workspace: %v", err)
	}
}

// Nothing starts in what a clone that did not finish left. Once the checkout is
// complete, or another directory is in its place, a start needs nothing more:
// the mark of the clone stays.
func TestNothingStartsInAHalfClonedCheckout(t *testing.T) {
	c, rt, _, projects := closedDemo(t)
	dir := projects[0].Path
	c.Ledger.(*hosttest.FakeLedger).HalfCloned = dir
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, start := range map[string]func() error{
		"a press":  func() error { _, err := press(t.Context(), c, projects[0], "home"); return err },
		"an agent": func() error { _, err := c.PlaceTab(t.Context(), projects, unshown); return err },
		"an agent in a directory the clone did not reach": func() error {
			req := unshown
			req.Dir = filepath.Join(dir, "not-yet-there")
			_, err := c.PlaceTab(t.Context(), projects, req)
			return err
		},
	} {
		if err := start(); err == nil || !strings.Contains(err.Error(), "did not finish") {
			t.Errorf("%s: err = %v, want the unfinished clone named", name, err)
		}
	}
	if len(rt.Opened) != 0 {
		t.Fatalf("opened %v, want nothing", rt.Opened)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "index"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	placeTab(t, c, projects, unshown)
}

// A directory with no repository is not what a clone left.
func TestAStartIgnoresTheMarkOfACloneWhoseDirectoryIsReplaced(t *testing.T) {
	c, _, _, projects := closedDemo(t)
	c.Ledger.(*hosttest.FakeLedger).HalfCloned = projects[0].Path
	placeTab(t, c, projects, unshown)
}

// With the focus, a project that is not open is refused as before.
func TestAnAgentWithTheFocusNeedsTheWorkspaceOpen(t *testing.T) {
	c, rt, _, projects := closedDemo(t)
	_, err := c.PlaceTab(t.Context(), projects, core.TabRequest{Kind: revier.PanelAgent, Project: "demo"})
	if !errors.Is(err, core.ErrNotOpen) || len(rt.Opened) != 0 {
		t.Errorf("err = %v with %d opened, want ErrNotOpen and none", err, len(rt.Opened))
	}
}

// A start that fails is in the state record. One that ran and whose tab then
// failed says that the workspace runs.
func TestAFailedUnshownStartIsRecorded(t *testing.T) {
	c, rt, _, projects := closedDemo(t)
	rt.OpenErr = errRuntimeGone
	placed, err := c.PlaceTab(t.Context(), projects, unshown)
	if !errors.Is(err, errRuntimeGone) || placed.Started != "" {
		t.Errorf("placed %+v, err = %v; want the failure and nothing started", placed, err)
	}
	if notes := c.Ledger.(*hosttest.FakeLedger).Noted(record.KindAgentNew); len(notes) != 1 || notes[0].Err == "" {
		t.Errorf("noted %+v, want the failed agent new", notes)
	}
	rt.OpenErr, rt.OpenTabErr = nil, errRuntimeGone
	if placed, err = c.PlaceTab(t.Context(), projects, unshown); !errors.Is(err, errRuntimeGone) || placed.Started != "demo:home" {
		t.Errorf("placed %+v, err = %v; want the tab's failure and demo:home started", placed, err)
	}
}

// savedAgents is a session of the agent project's home with these agents.
func savedAgents(agents ...session.Agent) session.Session {
	return session.Session{Projects: []session.Project{{Name: "revier", Targets: []session.Target{{Name: "home", Agents: agents}}}}}
}

// A restore of a workspace that runs already resumes nothing in it, and names
// each conversation no agent holds: not one that runs, one that was never
// filed, or an agent with none.
func TestARestoreNamesTheConversationsOfARunningProjectItDidNotResume(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", agent("1", "runs", ""))
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}}
	projects := []core.Project{prepared(t, agentProject())}
	s := savedAgents(
		session.Agent{Harness: "claude", Session: "lost-1"}, session.Agent{Harness: "claude", Session: "runs"},
		session.Agent{Harness: "claude", Session: "never", Unfiled: true}, session.Agent{Harness: "claude"},
		session.Agent{Harness: "claude", Session: "lost-2"},
	)
	report := survey(t, c, projects)
	restored, _ := c.Restore(t.Context(), s, report, projects, core.RestoreOpts{})
	for what, out := range map[string]core.Restored{"preview": c.RestorePreview(s, report, projects), "restore": restored} {
		if got, want := out[0].Note(), "running, 2 conversations not resumed: lost-1, lost-2"; got != want {
			t.Errorf("%s: note = %q, want %q", what, got, want)
		}
		if _, agents := out.Skipped(); agents != 2 {
			t.Errorf("%s: %d agents skipped, want 2", what, agents)
		}
	}
	if len(rt.Opened)+len(rt.Tabs) != 0 {
		t.Errorf("opened %v, tabs %v; want nothing", rt.Opened, rt.Tabs)
	}
}

// A workspace something else started after the restore made its plan is raised
// as it stands, and its conversations are named too, but not one that an agent
// started there holds.
func TestARestoreNamesTheConversationsOfAProjectStartedMeanwhile(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}}
	projects := []core.Project{prepared(t, agentProject())}
	report := survey(t, c, projects)
	rt.Add("session:revier", "kitty", agent("1", "runs", ""))

	saved := savedAgents(session.Agent{Harness: "claude", Session: "lost"}, session.Agent{Harness: "claude", Session: "runs"})
	out, _ := c.Restore(t.Context(), saved, report, projects, core.RestoreOpts{})
	if got, want := out[0].Note(), "running, 1 conversation not resumed: lost"; got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
	if opened, _, _ := out.Counts(); opened != 0 || !slices.Equal(out[0].Agents, []core.AgentOutcome{core.AgentNotResumed, 0}) {
		t.Errorf("opened %d, agents %v; want none opened and only the lost one not resumed", opened, out[0].Agents)
	}
}

// An agent whose conversation the survey could not read may hold a recorded
// one, so the restore does not say that it was not resumed.
func TestARestoreSaysWhereItCannotTellIfAConversationRuns(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", agent("1", "runs", ""), agent("2", "", ""))
	claude := resumable()
	claude.State.Harness = "claude"
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{claude}}
	projects := []core.Project{prepared(t, agentProject())}
	s := savedAgents(session.Agent{Harness: "claude", Session: "runs"}, session.Agent{Harness: "claude", Session: "abc-123"})

	report := survey(t, c, projects)
	restored, _ := c.Restore(t.Context(), s, report, projects, core.RestoreOpts{})
	for what, out := range map[string]core.Restored{"preview": c.RestorePreview(s, report, projects), "restore": restored} {
		if got, want := out[0].Note(), "running, unknown whether an agent holds 1 conversation: abc-123"; got != want {
			t.Errorf("%s: note = %q, want %q", what, got, want)
		}
	}
}

// An agent of another harness cannot hold the conversation, so its unknown one
// leaves no doubt.
func TestAnUnreadAgentOfAnotherHarnessLeavesNoDoubt(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	other := agent("1", "", "")
	other.Title = "opencode"
	rt.Add("session:revier", "kitty", other)
	opencode := &hosttest.FakeProbe{Harness: "opencode", Marker: "opencode", State: revier.AgentState{Harness: "opencode"}}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable(), opencode}}
	projects := []core.Project{prepared(t, agentProject())}

	out := c.RestorePreview(savedAgents(session.Agent{Harness: "claude", Session: "abc-123"}), survey(t, c, projects), projects)
	if got, want := out[0].Note(), "running, 1 conversation not resumed: abc-123"; got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
}

// A restore that shows the person a workspace an agent started is their first
// reach of it: an end set aside later is not ended by a second one.
func TestARestoreThatShowsAStartedWorkspaceIsTheFirstReach(t *testing.T) {
	c, _, view, projects := closedDemo(t)
	placeTab(t, c, projects, unshown)
	saved := session.Session{Projects: []session.Project{{Name: "demo", Targets: []session.Target{{Name: "home"}}}}}
	if _, back := c.Restore(t.Context(), saved, survey(t, c, projects), projects, core.RestoreOpts{}); back != nil || len(view.windows) != 1 {
		t.Fatalf("back = %v, windows = %v; want the workspace shown", back, view.windows)
	}
	endOnRecord(c)

	if _, err := press(t.Context(), c, projects[0], "home"); err != nil {
		t.Fatal(err)
	}
	if st := c.Ledger.State(); st.ShutDown == nil || st.Unclean == nil {
		t.Errorf("shutdown %+v, end set aside %+v; want both kept", st.ShutDown, st.Unclean)
	}
}
