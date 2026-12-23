package core_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

var errRuntimeGone = errors.New("the runtime went away")

// prepared is the form Go and Survey take: rendered and compiled once, as
// config.Load does for a real project file.
func prepared(t *testing.T, p revier.Project) core.Project {
	t.Helper()
	return core.PrepareProject(p)
}

// bareRuntime is a runtime with no optional capability, bareView a
// view with none, and bareWindow a window host with none: the port interface
// alone is embedded, so the fake's optional methods are not promoted. A test
// that needs a host without one capability - no Closer, no PanelFocuser, no
// WindowPlacer - wraps the fake in one of these.
type bareRuntime struct{ revier.Runtime }

type bareView struct{ revier.View }

type bareWindow struct{ revier.WindowController }

// otherProject is a second project, whose home workspace is "session:other".
func otherProject() revier.Project {
	return revier.Project{
		Name: "other",
		Path: "/home/user/dev/github/other",
		Targets: []revier.Target{{
			Name: "home", Home: true,
			Runtime: &revier.Realization{Launch: []string{"kitty"}, Match: revier.Match{Title: "^session:other$"}},
		}},
	}
}

// editor is a window-realized target; diff has both realizations; home is the
// project's workspace on the runtime.
func project() revier.Project {
	return revier.Project{
		Name: "revier",
		Path: "/home/user/dev/github/revier",
		Targets: []revier.Target{
			{
				Name: "home", Home: true,
				Runtime: &revier.Realization{
					Launch: []string{"kitty"},
					Match:  revier.Match{Title: "^session:revier$"},
				},
			},
			{
				Name: "editor", Key: "ctrl-o",
				Window: &revier.Realization{
					Launch: []string{"code", "/home/user/dev/github/revier"},
					Match:  revier.Match{Class: "^code$"},
				},
			},
			{
				Name: "diff", Key: "ctrl-shift-d",
				Window: &revier.Realization{
					Launch: []string{"meld"}, Match: revier.Match{Class: "^meld$"},
				},
				Runtime: &revier.Realization{
					Launch: []string{"nvim", "-d"}, Match: revier.Match{Title: "^diff:revier$"},
				},
			},
		},
	}
}

// osWindowHosts builds a runtime, its own view reporting OSWindows, and a
// window host that sees the same two windows, and returns the window host's
// refs for them.
func osWindowHosts() (*hosttest.FakeRuntime, *hosttest.Fake, revier.TargetRef, revier.TargetRef) {
	rt := hosttest.NewRuntime("kitty")
	rt.SetCapabilities(revier.Capabilities{OSWindows: true})
	wm := hosttest.New("wm")
	rt.Add("session:revier", "kitty")
	rt.Add("diff:revier", "kitty")
	// The window host reports the pid the runtime reports (hosttest assigns
	// 1000+id), because every OS window of one kitty process shares it.
	homeWm := wm.AddInstance(revier.Instance{Title: "session:revier", Class: "kitty", PID: 1001})
	diffWm := wm.AddInstance(revier.Instance{Title: "diff:revier", Class: "kitty", PID: 1002})
	wm.AddInstance(revier.Instance{Title: "Some Editor", Class: "code", PID: 4242})
	return rt, wm, homeWm, diffWm
}

// bindings is a ledger that holds where a project's targets last landed.
func bindings(p revier.ProjectName, b core.Bindings) *hosttest.FakeLedger {
	l := &hosttest.FakeLedger{}
	for t, ref := range b {
		l.Stored.Bind(p, t, ref)
	}
	return l
}

// pendingLaunch is a ledger with a launch of the project's target on record now,
// its window still to come.
func pendingLaunch(p revier.ProjectName, t revier.TargetName) *hosttest.FakeLedger {
	return &hosttest.FakeLedger{Stored: state.State{Launch: &state.Launch{Project: p, Target: t, At: time.Now()}}}
}

// attachments is a ledger that holds what was attached to each project.
func attachments(attached map[revier.ProjectName][]revier.TargetRef) *hosttest.FakeLedger {
	return &hosttest.FakeLedger{Stored: state.State{Attached: attached}}
}

// press is one press of a target, as every surface makes it.
func press(ctx context.Context, c *core.Core, p core.Project, name revier.TargetName) (core.Result, error) {
	_, res, err := c.ActivateWaiting(ctx, p, name, nil)
	return res, err
}

// pressResuming is press with the conversations a restore starts the agents
// of a launch on.
func pressResuming(ctx context.Context, c *core.Core, p core.Project, name revier.TargetName, resumes []core.Resume) (core.Result, error) {
	_, res, err := c.ActivateWaiting(ctx, p, name, resumes)
	return res, err
}

// landed is where the ledger says the project revier's target last landed,
// or zero.
func landed(t *testing.T, c *core.Core, name revier.TargetName) revier.TargetRef {
	t.Helper()
	return c.Ledger.State().Bound["revier"][name]
}

// shortBindWait makes the wait for a detached launch's window short, for a
// test whose window never comes.
func shortBindWait(t *testing.T) {
	t.Helper()
	was := core.BindWait
	core.BindWait = 20 * time.Millisecond
	t.Cleanup(func() { core.BindWait = was })
}

// longBindWait makes a press that waits for a window wait an hour, so a
// press that returns at once is shown to wait for none.
func longBindWait(t *testing.T) {
	t.Helper()
	was := core.BindWait
	core.BindWait = time.Hour
	t.Cleanup(func() { core.BindWait = was })
}

// attachedAfterAction is what the project has attached once an action of it
// launched and one window appeared on wm, the core's window host: a first
// settle of the windows there before, then one with the new window.
func attachedAfterAction(t *testing.T, c *core.Core, wm *hosttest.Fake, p core.Project, appear revier.Instance) []revier.TargetRef {
	t.Helper()
	now := time.Now()
	projects := []core.Project{p}
	c.Ledger = &hosttest.FakeLedger{Stored: state.State{Launch: &state.Launch{Project: p.Name, At: now}}}
	for range 2 {
		r := c.Survey(context.Background(), projects)
		c.Settle(r, projects, now)
		if appear.Class != "" {
			wm.AddInstance(appear)
			appear = revier.Instance{}
		}
	}
	return c.Ledger.State().Attached[p.Name]
}

// agentProject is a workspace whose home lists one tab, agent, that holds an
// agent beside a shell, which is the layout a resume has to find its way back
// into.
func agentProject() revier.Project {
	return revier.Project{
		Name: "revier",
		Path: "/home/user/dev/github/revier",
		Targets: []revier.Target{
			{
				Name: "home", Home: true,
				Runtime: &revier.Realization{
					Name:  "session:revier",
					Match: revier.Match{Title: "^session:revier$"},
					Tabs:  []revier.TargetName{"agent"},
				},
			},
			{
				Name: "notes",
				Runtime: &revier.Realization{
					Name: "notes:revier", Launch: []string{"less"},
					Match: revier.Match{Title: "^notes:revier$"},
				},
			},
			{
				Name: "editor",
				Window: &revier.Realization{
					Launch: []string{"code"}, Match: revier.Match{Class: "^code$"},
				},
			},
			{
				Name: "agent",
				Runtime: &revier.Realization{
					Inside: "home",
					Panels: []revier.PanelSpec{
						{Kind: revier.PanelShell, Command: []string{"zsh"}},
						{Kind: revier.PanelAgent, Title: "Claude Code", Command: []string{"claude", "--model", "opus"}},
					},
				},
			},
		},
	}
}

func resumable() *hosttest.FakeResumableProbe { return hosttest.NewResumableProbe("claude", "claude") }

// agent is a live panel the fake probe claims, holding a conversation when id
// is not empty, in dir when dir is not empty.
func agent(panel revier.PanelID, id, dir string) revier.Panel {
	vars := map[string]string{}
	if id != "" {
		vars["session"] = id
	}
	if dir != "" {
		vars["dir"] = dir
	}
	return revier.Panel{ID: panel, Kind: revier.PanelTool, Title: "claude", Vars: vars}
}

// launched restores one target from a recording and returns the panels the
// host was asked to open.
func launched(t *testing.T, c *core.Core, proj revier.Project, resumes []core.Resume) []revier.PanelSpec {
	t.Helper()
	return restored(t, c, proj, resumes).Opened[0].Panels
}

// restored restores one target from a recording and returns the runtime, for
// the panels it opened and the agent tabs it added after.
func restored(t *testing.T, c *core.Core, proj revier.Project, resumes []core.Resume) *hosttest.FakeRuntime {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	c.Runtime = rt
	c.View = rt
	if _, err := pressResuming(context.Background(), c, prepared(t, proj), "home", resumes); err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	if len(rt.Opened) != 1 {
		t.Fatalf("Opened = %+v, want one launch", rt.Opened)
	}
	return rt
}

// samePanels reports every difference between two panel lists.
func samePanels(t *testing.T, what string, got, want []revier.PanelSpec) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %+v, want %d panels", what, got, len(want))
	}
	for i := range want {
		if !slices.Equal(got[i].Command, want[i].Command) || got[i].Dir != want[i].Dir ||
			got[i].Kind != want[i].Kind || got[i].Title != want[i].Title {
			t.Errorf("%s panel %d = %+v, want %+v", what, i, got[i], want[i])
		}
	}
}

// agentPanel is a panel hosttest.TitleProbe claims for the harness "agent",
// in the state its title names.
func agentPanel(id, title string) revier.Panel {
	return revier.Panel{ID: revier.PanelID(id), Kind: revier.PanelTool, Title: title, Command: []string{"agent"}}
}

func shellPanel(id string) revier.Panel {
	return revier.Panel{ID: revier.PanelID(id), Kind: revier.PanelShell, Title: "zsh", Command: []string{"zsh"}}
}

// agentCore is a runtime holding the project's home workspace with the given
// panels, and the core reading it with hosttest.TitleProbe.
func agentCore(panels ...revier.Panel) (*core.Core, *hosttest.FakeRuntime) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", panels...)
	return &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "agent"}}}, rt
}

// agentsOf is the agents a survey reports for the one project.
func agentsOf(t *testing.T, c *core.Core, p core.Project) []revier.AgentView {
	t.Helper()
	return survey(t, c, []core.Project{p}, nil).Views[0].Agents
}

// openWorkspace is agentProject with its home open on a fresh runtime.
func openWorkspace(t *testing.T) (*core.Core, *hosttest.FakeRuntime, core.Project, revier.TargetRef) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{resumable()}}
	ref := rt.Add("session:revier", "")
	return c, rt, prepared(t, agentProject()), ref
}

// newAgent is `revier agent new -p <project>:<target>`: the workspace found,
// then the tab opened in it.
func newAgent(t *testing.T, c *core.Core, p core.Project, target revier.TargetName, r core.Resume) (core.AgentOutcome, error) {
	t.Helper()
	w, err := c.AgentWorkspace(context.Background(), p, target)
	if err != nil {
		t.Fatalf("AgentWorkspace: %v", err)
	}
	return c.NewAgent(context.Background(), w, r)
}

// linkProject is a link to far on buildbox, as a link's file loads: its home
// lists the tab agent, whose panels are the agent and the shell on the host by
// kind alone, so the core gives each the ssh that reaches it. logs is a window
// of its own on this machine.
func linkProject(t *testing.T) core.Project {
	t.Helper()
	return prepared(t, revier.Project{Name: "far", Remote: &revier.Link{Host: "buildbox", Project: "far-there"}, Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{Name: "far", Match: revier.Match{Title: "^far$"},
			Tabs: []revier.TargetName{"agent"}}},
		{Name: "logs", Runtime: &revier.Realization{Name: "far-logs", Match: revier.Match{Title: "^far-logs$"},
			Launch: []string{"zsh"}}},
		{Name: "agent", Runtime: &revier.Realization{Inside: "home",
			Panels: []revier.PanelSpec{{Kind: revier.PanelAgent}, {Kind: revier.PanelShell}}}},
	}})
}

// sshArgv is the argv hosttest.FakeRemote gives a panel of linkProject, with
// what the core appended to it.
func sshArgv(kind revier.PanelKind, appended ...string) []string {
	return append([]string{"ssh", "buildbox", "revier", string(kind), "exec", "-p", "far-there"}, appended...)
}

// hostAgent is one agent as a link's host reports it: under the tag its panel
// on the other machine gave it, in the instance of the served processes.
func hostAgent(tag string, status revier.Status) revier.AgentView {
	return revier.AgentView{
		Panel: revier.PanelID(tag),
		Ref:   revier.TargetRef{Host: "proc", ID: "session:far-there"},
		State: revier.AgentState{Harness: "claude", Status: status},
	}
}

// linked is the link's workspace open here with one ssh panel on pid 4242, and
// the host answering with the agents given.
func linked(t *testing.T, agents ...revier.AgentView) (*core.Core, *hosttest.FakeRuntime, *hosttest.FakeRemote, revier.TargetRef) {
	t.Helper()
	remote := hosttest.NewRemote("buildbox", revier.ProjectView{Project: revier.Project{Name: "far-there"}, PathExists: true, Agents: agents})
	rt := hosttest.NewRuntime("rt")
	pane := rt.Add("far", "",
		revier.Panel{ID: "9", Kind: revier.PanelTool, PID: 4242, Title: "fixing the build", Command: []string{"ssh", "-t", "buildbox"}},
		revier.Panel{ID: "10", Kind: revier.PanelTool, PID: 4250, Command: []string{"ssh", "-t", "buildbox"}})
	c := &core.Core{Runtime: rt, View: rt, Machine: "box", Remotes: map[string]revier.Remote{"buildbox": remote}}
	return c, rt, remote, pane
}

func stepFor(plan []core.CloseStep, ref revier.TargetRef) (core.CloseStep, bool) {
	i := slices.IndexFunc(plan, func(s core.CloseStep) bool { return s.Ref == ref })
	if i < 0 {
		return core.CloseStep{}, false
	}
	return plan[i], true
}

// openDesktop is agentProject with every target open: the workspace holds a
// shell and an agent in the given status, notes runs on its own, and the editor
// is a window.
func openDesktop(t *testing.T, status revier.Status) (*core.Core, *hosttest.FakeRuntime, *hosttest.Fake, []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty",
		revier.Panel{ID: "1", Kind: revier.PanelShell, Title: "zsh"},
		agent("2", "abc-123", ""),
	)
	rt.Add("notes:revier", "kitty", revier.Panel{ID: "3", Kind: revier.PanelTool, Title: "less"})
	wm := hosttest.New("wm")
	wm.Add("revier - code", "code")
	probe := &hosttest.FakeProbe{Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: status}}
	c := &core.Core{Runtime: rt, View: rt, Window: wm, Probes: []revier.AgentProbe{probe}}
	return c, rt, wm, []core.Project{prepared(t, agentProject())}
}

// reading is the close every test asks for that is not about the busy guard:
// the normal path, whose recheck reads these projects again before it closes
// anything.
func reading(projects []core.Project) core.ShutdownOpts {
	return core.ShutdownOpts{Projects: projects}
}

func survey(t *testing.T, c *core.Core, projects []core.Project, attached map[revier.ProjectName][]revier.TargetRef) core.Report {
	t.Helper()
	if attached != nil {
		c.Ledger = attachments(attached)
	}
	return c.Survey(context.Background(), projects)
}

// tabProject has a workspace that lists its agent tab, and a ticket viewer
// declared as a tab of it that it does not list.
func tabProject() revier.Project {
	return revier.Project{Name: "revier", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:revier", Match: revier.Match{Title: "^session:revier$"},
			Tabs: []revier.TargetName{"agent"}}},
		{Name: "tickets", Key: "ctrl-shift-t", Runtime: &revier.Realization{
			Inside: "home", Launch: []string{"taskmgr-ui"}}},
		{Name: "agent", Runtime: &revier.Realization{
			Inside: "home", Panels: []revier.PanelSpec{{Kind: revier.PanelAgent, Command: []string{"claude"}}}}},
	}}
}

// tabHosts is a kitty-like runtime holding the workspace, and a window host
// that lists its OS window.
func tabHosts(t *testing.T) (*hosttest.FakeRuntime, *hosttest.Fake, revier.TargetRef) {
	t.Helper()
	rt := hosttest.NewRuntime("kitty")
	rt.SetCapabilities(revier.Capabilities{OSWindows: true})
	rt.Add("session:revier", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool})
	wm := hosttest.New("wm")
	osw := wm.AddInstance(revier.Instance{Title: "session:revier", Class: "kitty", PID: 1001})
	return rt, wm, osw
}

// placeAt is where a target of these tests puts a window it starts.
var placeAt = []string{"right", "top", "75%", "100%"}

func popupArgv(context.Context) []string {
	return []string{"kitty", "--class", core.PopupClass, "-e", "revier"}
}

// remoteProject is a project on buildbox: its home target here is the ssh
// pane onto the workspace there.
func remoteProject(name string) revier.Project {
	return revier.Project{
		Name:   revier.ProjectName(name),
		Path:   "~/dev/" + name,
		Remote: &revier.Link{Host: "buildbox", Project: revier.ProjectName(name)},
		Targets: []revier.Target{{
			Name: "home", Home: true,
			Runtime: &revier.Realization{
				Name:   "session:" + name,
				Launch: []string{"ssh", "-t", "buildbox", "revier", "open", name, "--attach"},
				Match:  revier.Match{Title: "^session:" + name + "$"},
			},
		}},
	}
}

// restoreOf surveys the agent project and restores s over it.
func restoreOf(t *testing.T, c *core.Core, s session.Session) (core.Restored, *hosttest.FakeLedger, error) {
	t.Helper()
	projects := []core.Project{prepared(t, agentProject())}
	report := survey(t, c, projects, nil)
	l := &hosttest.FakeLedger{}
	c.Ledger = l
	out, back := c.Restore(context.Background(), s, report, projects, core.RestoreOpts{})
	return out, l, back
}

// keyProject is a project with a home target and an editor target, each on a
// chord that another program's shortcut holds in these tests.
func keyProject(t *testing.T, name revier.ProjectName) core.Project {
	t.Helper()
	return prepared(t, revier.Project{
		Name: name,
		Path: "/home/user/dev/github/" + string(name),
		Targets: []revier.Target{
			{
				Name: "home", Home: true, Key: "ctrl-shift-u",
				Runtime: &revier.Realization{
					Launch: []string{"kitty"},
					Match:  revier.Match{Title: "^session:" + string(name) + "$"},
				},
			},
			{
				Name: "editor", Key: "ctrl-shift-o",
				Window: &revier.Realization{
					Launch: []string{"code"}, Match: revier.Match{Class: "^code$"},
				},
			},
		},
	})
}

// editorWanting is a project whose one target, an editor window, wants the
// key given.
func editorWanting(t *testing.T, name revier.ProjectName, key string) core.Project {
	t.Helper()
	return prepared(t, revier.Project{Name: name, Path: "/home/user/" + string(name), Targets: []revier.Target{
		{Name: "editor", Key: key, Window: &revier.Realization{Launch: []string{"code"}, Match: revier.Match{Class: "^code$"}}},
	}})
}

// theShellTool is a desktop before revier installs a key: three custom
// shortcuts another program wrote, none of them revier's.
func theShellTool() *hosttest.FakeKeyWriter {
	return hosttest.NewKeyWriter("gnome",
		hosttest.Custom("<Alt>space", sessionSelector, "start-session-selector"),
		hosttest.Custom("<Shift><Control>u", sessionTerminal, "to-session-terminal"),
		hosttest.Custom("<Shift><Control>o", sessionEditor, "to-editor-window"),
	)
}

const (
	sessionSelector = `sh -lc "$HOME/setup/scripts/sessions/os-fzf-popup.sh"`
	sessionTerminal = `sh -lc "$HOME/setup/scripts/sessions/os-to-session.sh"`
	sessionEditor   = `sh -lc "$HOME/setup/scripts/sessions/os-to-editor.sh"`
)

func benchProjects(n int) []revier.Project {
	out := make([]revier.Project, n)
	for i := range out {
		out[i] = benchProject(i)
	}
	return out
}

// benchProject mirrors the real shape: templated names, matches and launch
// argv, five targets a key reaches, and the tab of two panels home lists.
func benchProject(i int) revier.Project {
	name := revier.ProjectName(fmt.Sprintf("project-%03d", i))
	return revier.Project{
		Name: name,
		Path: "/home/user/dev/" + string(name),
		Vars: map[string]string{"url": "https://example.invalid/" + string(name)},
		Targets: []revier.Target{
			{Name: "home", Home: true, Key: "ctrl-shift-h", Runtime: &revier.Realization{
				Name: "{{.Name}}", Match: revier.Match{Title: "^{{.Name}}$"},
				Tabs: []revier.TargetName{"agent"},
			}},
			{Name: "editor", Key: "ctrl-o", Window: &revier.Realization{
				Launch: []string{"code", "{{.Path}}"},
				Match:  revier.Match{Class: "^code$", Title: "{{.Name}}"},
			}},
			{Name: "pulls", Key: "ctrl-g", Window: &revier.Realization{
				Launch: []string{"chrome", "--app={{.Vars.url}}", "--class=revier-{{.Name}}"},
				Match:  revier.Match{Class: "^revier-{{.Name}}$"},
			}},
			{Name: "tickets", Key: "ctrl-t", Runtime: &revier.Realization{
				Name: "tickets-{{.Name}}", Launch: []string{"taskmgr-ui"},
				Match: revier.Match{Title: "^tickets-{{.Name}}$"},
			}},
			{Name: "diff", Key: "ctrl-shift-d", Runtime: &revier.Realization{
				Name: "diff-{{.Name}}", Launch: []string{"nvim", "-d"},
				Match: revier.Match{Title: "^diff-{{.Name}}$"},
			}},
			{Name: "agent", Runtime: &revier.Realization{
				Inside: "home",
				Panels: []revier.PanelSpec{
					{Kind: revier.PanelAgent, Command: []string{"claude"}},
					{Kind: revier.PanelShell},
				},
			}},
		},
	}
}

// listedTabsProject is a workspace that is only the window: tickets is its
// first tab, and the agent and the shell are its second.
func listedTabsProject(active revier.TargetName) revier.Project {
	return revier.Project{Name: "revier", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:revier", Match: revier.Match{Title: "^session:revier$"},
			Tabs: []revier.TargetName{"tickets", "agent"}, Active: active}},
		{Name: "tickets", Key: "ctrl-shift-t", Runtime: &revier.Realization{
			Inside: "home", Launch: []string{"taskmgr-ui"}, Dir: "/p/tickets"}},
		{Name: "agent", Runtime: &revier.Realization{
			Inside: "home", Panels: []revier.PanelSpec{
				{Kind: revier.PanelAgent, Command: []string{"claude"}},
				{Kind: revier.PanelShell},
			}}},
	}}
}

func keysOf(t *testing.T, binder revier.KeyBinder, projects ...core.Project) core.KeyReport {
	t.Helper()
	c := &core.Core{KeyBinder: binder}
	report, err := c.KeyReport(context.Background(), projects, "alt+space")
	if err != nil {
		t.Fatalf("Keys: %v", err)
	}
	return report
}

func row(t *testing.T, report core.KeyReport, chord core.Chord) core.KeyRow {
	t.Helper()
	for _, r := range report.Rows {
		if r.Chord == chord {
			return r
		}
	}
	t.Fatalf("no row for %q in %+v", chord, report.Rows)
	return core.KeyRow{}
}

// degraded is a runtime holding home, a window host holding the editor, and
// a served host, with the named one failing to list.
func degraded(t *testing.T, failing string) (*core.Core, []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty")
	wm := hosttest.New("wm")
	wm.Add("Visual Studio Code", "code")
	served := hosttest.New("served")
	fail := errors.New("went away")
	for _, h := range []*hosttest.Fake{rt.Fake, wm, served} {
		if h.Name() == failing {
			h.InstancesErr = fail
		}
	}
	return &core.Core{Runtime: rt, View: rt, Window: wm, Served: served}, []core.Project{prepared(t, project())}
}

// osWindowProject is a workspace and a runtime-only diff target, as a kitty
// user has them: both are OS windows a window host also lists.
func osWindowProject() revier.Project {
	return revier.Project{Name: "revier", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:revier", Launch: []string{"x"}, Match: revier.Match{Title: "^session:revier$"}}},
		{Name: "diff", Key: "ctrl-shift-d", Runtime: &revier.Realization{
			Name: "diff:revier", Launch: []string{"x"}, Match: revier.Match{Title: "^diff:revier$"}}},
	}}
}

// marked is the panel in a tab of the instance, under the mark of the tab
// target it was opened for.
func marked(panel revier.Panel, tab string, target revier.TargetName) revier.Panel {
	panel.Tab = tab
	if panel.Vars == nil {
		panel.Vars = map[string]string{}
	}
	panel.Vars[core.PanelTargetVar] = string(target)
	return panel
}

// lastPanelFocus is the panel the runtime was last asked to make current.
func lastPanelFocus(t *testing.T, rt *hosttest.FakeRuntime) revier.PanelID {
	t.Helper()
	if len(rt.PanelFocuses) == 0 {
		t.Fatal("no panel was focused")
	}
	return rt.PanelFocuses[len(rt.PanelFocuses)-1]
}

// viewedProject is a workspace home of the tabs tickets and agent, with agent
// active, as the user's config.toml describes one: a tickets tab running a
// tool, and an agent tab of an agent and a shell.
func viewedProject() revier.Project {
	return revier.Project{Name: "revier", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:revier", Match: revier.Match{Title: "^session:revier$"},
			Tabs: []revier.TargetName{"tickets", "agent"}, Active: "agent"}},
		{Name: "tickets", Runtime: &revier.Realization{Inside: "home", Launch: []string{"taskmgr-ui"}}},
		{Name: "agent", Runtime: &revier.Realization{Inside: "home", Panels: []revier.PanelSpec{
			{Kind: revier.PanelAgent, Command: []string{"claude"}}, {Kind: revier.PanelShell},
		}}},
	}}
}

// osWindowView is FakeView whose windows are OS windows the window host wm
// lists by the instance's title, as the kitty view's are under GNOME.
type osWindowView struct {
	*hosttest.FakeView
	wm      *hosttest.Fake
	windows map[string]revier.TargetRef
}

func (v *osWindowView) Capabilities() revier.Capabilities {
	return revier.Capabilities{OSWindows: true}
}

func (v *osWindowView) Show(ctx context.Context, inst revier.Instance, open bool) (bool, error) {
	opened, err := v.FakeView.Show(ctx, inst, open)
	if opened {
		v.windows[inst.Ref.ID] = v.wm.AddInstance(revier.Instance{Title: inst.Title, Class: "kitty"})
	}
	return opened, err
}

func (v *osWindowView) closeWindow(ref revier.TargetRef) {
	v.CloseWindow(ref)
	v.wm.Remove(v.windows[ref.ID])
	delete(v.windows, ref.ID)
}

// wrapped is the agentProject as a machine that wraps every command in a
// login shell declares it: the default agent panel runs the named agent
// claude, and both named agents are zsh wrappers, which no probe reads.
func wrapped(t *testing.T) core.Project {
	t.Helper()
	proj := agentProject()
	proj.Targets[3].Runtime.Panels[1] = revier.PanelSpec{
		Kind: revier.PanelAgent, Title: "Claude Code", Agent: "claude",
		Command: []string{"zsh", "-ilc", `exec agent.sh "$@"`, "zsh"},
	}
	p := prepared(t, proj)
	p.Agents = []core.NamedAgent{
		{Name: "claude", Command: []string{"zsh", "-ilc", `exec agent.sh "$@"`, "zsh"}},
		{Name: "dtop", Command: []string{"zsh", "-ilc", `exec dtop "$@"`, "zsh"}},
	}
	return p
}

// placeProject is a project in a directory of its own whose home workspace,
// the runtime instance titled with its name, lists the tab agent: an agent
// panel beside a shell.
func placeProject(t *testing.T, name revier.ProjectName) core.Project {
	t.Helper()
	return prepared(t, revier.Project{Name: name, Path: t.TempDir(), Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: string(name), Match: revier.Match{Title: "^" + string(name) + "$"}, Tabs: []revier.TargetName{"agent"}}},
		{Name: "agent", Runtime: &revier.Realization{
			Inside: "home", Panels: []revier.PanelSpec{{Kind: revier.PanelAgent}, {Kind: revier.PanelShell}}}},
	}})
}

// settleAt surveys the projects and settles the survey at now.
func settleAt(t *testing.T, c *core.Core, projects []core.Project, now time.Time) *state.State {
	t.Helper()
	r := c.Survey(t.Context(), projects)
	return c.Settle(r, projects, now)
}

// settling is a core on a ledger, and a function that surveys and settles
// once at now and returns the state after it.
func settling(t *testing.T, c *core.Core, l *hosttest.FakeLedger, now time.Time) func() *state.State {
	t.Helper()
	c.Ledger = l
	projects := []core.Project{prepared(t, project())}
	return func() *state.State {
		t.Helper()
		return settleAt(t, c, projects, now)
	}
}

func tagged(name string, tags map[string]string) core.Project {
	return core.Project{Project: revier.Project{Name: revier.ProjectName(name), Tags: tags}}
}

// panelIDs is the ids of the instance's panels, in the runtime's order.
func panelIDs(t *testing.T, rt *hosttest.FakeRuntime, ref revier.TargetRef) []revier.PanelID {
	t.Helper()
	instances, err := rt.Instances(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range instances {
		if in.Ref == ref {
			var ids []revier.PanelID
			for _, p := range in.Panels {
				ids = append(ids, p.ID)
			}
			return ids
		}
	}
	t.Fatalf("no instance %v", ref)
	return nil
}

// addedTab is a workspace whose declared layout - a shell and an agent - is
// its own tab, with the tab `revier agent new` opened beside it: an agent and
// a shell of its own, neither carrying a target mark.
func addedTab(t *testing.T) (*core.Core, *hosttest.FakeRuntime, []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	shell := revier.Panel{ID: "1", Kind: revier.PanelShell, Title: "zsh", Tab: "t1"}
	declared := agent("2", "", "")
	declared.Tab = "t1"
	added := agent("3", "", "")
	added.Tab = "t2"
	beside := revier.Panel{ID: "4", Kind: revier.PanelShell, Title: "zsh", Tab: "t2"}
	rt.Add("session:revier", "kitty", shell, declared, added, beside)
	probe := &hosttest.FakeProbe{Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle}}
	return &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}, rt, []core.Project{prepared(t, agentProject())}
}

// agentOn is the agent view of a panel.
func agentOn(t *testing.T, r core.Report, panel revier.PanelID) revier.AgentView {
	t.Helper()
	for _, a := range r.Views[0].Agents {
		if a.Panel == panel {
			return a
		}
	}
	t.Fatalf("no agent in panel %s: %+v", panel, r.Views[0].Agents)
	return revier.AgentView{}
}

// mkdir is a new directory at path.
func mkdir(t *testing.T, path string) string {
	t.Helper()
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// placeTab runs PlaceTab and fails the test on an error.
func placeTab(t *testing.T, c *core.Core, projects []core.Project, req core.TabRequest) core.PlacedTab {
	t.Helper()
	placed, err := c.PlaceTab(t.Context(), projects, req)
	if err != nil {
		t.Fatalf("PlaceTab(%+v): %v", req, err)
	}
	return placed
}

// viewedTabs is addedTab's workspace drawn by a view of its own, as kitty
// draws hc, with its agents working: window w1 shows panel 1, w2 panel 2,
// and w3 panel 3.
func viewedTabs(t *testing.T) (*core.Core, *hosttest.FakeRuntime, []core.Project) {
	t.Helper()
	c, rt, projects := addedTab(t)
	c.Probes[0].(*hosttest.FakeProbe).State.Status = revier.StatusWorking
	view := hosttest.NewView("kitty")
	view.Keys = map[revier.PanelID]revier.PanelID{"w1": "1", "w2": "2", "w3": "3"}
	c.View = view
	return c, rt, projects
}

// diffProject is a home and a diff on the runtime, each found by its name.
func diffProject() revier.Project {
	real := func(name string) *revier.Realization {
		return &revier.Realization{Name: name, Launch: []string{"x"}, Match: revier.Match{Title: "^" + name + "$"}}
	}
	return revier.Project{Name: "revier", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: real("home")}, {Name: "diff", Runtime: real("diff")},
	}}
}

// splitProject is a workspace home and a target beside it, both on the
// runtime, and a tab inside home.
func splitProject() revier.Project {
	return revier.Project{Name: "revier", Path: "/p", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "home", Launch: []string{"x"}, Match: revier.Match{Title: "^session:revier$"}}},
		{Name: "diff", Key: "ctrl-shift-d", Runtime: &revier.Realization{
			Name: "diff", Launch: []string{"x"}, Match: revier.Match{Title: "^diff:revier$"}}},
		{Name: "tickets", Runtime: &revier.Realization{Inside: "home", Launch: []string{"taskmgr-ui"}}},
	}}
}
