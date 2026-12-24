package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// TestMain keeps every test off the user's own revier files (testenv.Run). Run
// as the revier of another machine or as a window's, which a live test's
// stand-in ssh does, the binary is revier.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && slices.Contains([]string{thereCmd, windowCmd, terminalCmd, connectedCmd}, os.Args[1]) {
		main()
		os.Exit(0)
	}
	// doctor reads no top-bar button: the user's shell answers otherwise,
	// whatever XDG_DATA_HOME says. A test that wants one sets a fake.
	doctorPanel = func(context.Context) revier.ShellPanel { return nil }
	// Nor does a command ask the user's kitty which window is another machine's.
	awayFinder = func() revier.AwayFinder { return nil }
	os.Exit(testenv.Run(m))
}

// stderrOf runs f and returns what it wrote on stderr, and its error.
func stderrOf(t *testing.T, f func() error) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = stderr }()
	err = f()
	_ = w.Close()
	printed, _ := io.ReadAll(r)
	_ = r.Close()
	return string(printed), err
}

// output runs f with the app's output captured, and returns what it printed.
func output(t *testing.T, a *app, f func() error) string {
	t.Helper()
	var b bytes.Buffer
	a.out = &b
	if err := f(); err != nil {
		t.Fatalf("%v\n%s", err, b.String())
	}
	return b.String()
}

// demoProject is a workspace and a diff pane on the runtime, and an editor
// window.
func demoProject(t *testing.T) core.Project {
	t.Helper()
	p := core.PrepareProject(revier.Project{Name: "demo", Path: t.TempDir(), Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "home", Launch: []string{"x"}, Match: revier.Match{Title: "^home$"}}},
		{Name: "diff", Key: "ctrl-shift-d", Runtime: &revier.Realization{
			Name: "diff", Launch: []string{"x"}, Match: revier.Match{Title: "^diff$"}}},
		{Name: "editor", Key: "ctrl-shift-o", Window: &revier.Realization{
			Launch: []string{"code"}, Match: revier.Match{Class: "^code$"}}},
	}})
	return p
}

// remoteProject is a project on buildbox, as a link's file loads: its home
// target here lists the tab agent, whose two panels are the ssh onto the
// workspace there.
func remoteProject(t *testing.T) core.Project {
	t.Helper()
	p := core.PrepareProject(revier.Project{Name: "far", Path: "~/dev/far", Remote: &revier.Link{Host: "buildbox", Project: "far"}, Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "far", Match: revier.Match{Title: "^far$"}, Tabs: []revier.TargetName{"agent"}}},
		{Name: "agent", Runtime: &revier.Realization{
			Inside: "home", Panels: []revier.PanelSpec{{Kind: revier.PanelAgent}, {Kind: revier.PanelShell}}}},
	}})
	return p
}

// configRoot writes a configuration root and points revier at it: cfg as
// config.toml, when it is not empty, and each of files in the projects
// directory, keyed by file name.
func configRoot(t *testing.T, cfg string, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	dir := config.ProjectsDir(root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(file, body string) {
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if cfg != "" {
		write(config.File(root), cfg)
	}
	for name, body := range files {
		write(filepath.Join(dir, name), body)
	}
	t.Setenv("REVIER_CONFIG_HOME", root)
	return root
}

// withState is the app on the state file under its state root, which holds
// st: what a command finds there when it starts.
func withState(t *testing.T, a *app, st *state.State) *app {
	t.Helper()
	if err := st.Save(a.stateRoot); err != nil {
		t.Fatal(err)
	}
	a.core.Ledger = ledger.File{Root: a.stateRoot}
	return a
}

// cwd is the working directory with symlinks resolved, so it compares with a
// temporary directory whatever the platform links /tmp to.
func cwd(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return resolved(t, dir)
}

func resolved(t *testing.T, dir string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// tuiApp is an app that knows one local project, at dir.
func tuiApp(dir string) *app {
	return &app{core: &core.Core{}, cfg: &config.Config{}, projects: []core.Project{
		core.PrepareProject(revier.Project{Name: "demo", Path: dir}),
	}}
}

// eachScratch points revier at a scratch config holding one project per entry,
// name to directory, and at a scratch state root, which it returns. A
// directory is created only when create names it, so the others are missing.
func eachScratch(t *testing.T, dirs map[string]string, create ...string) string {
	t.Helper()
	files := map[string]string{}
	for name, dir := range dirs {
		files[name+".toml"] = fmt.Sprintf(eachProjectTOML, dir)
	}
	root := configRoot(t, "", files)
	for _, name := range create {
		if err := os.MkdirAll(dirs[name], 0o755); err != nil {
			t.Fatal(err)
		}
	}
	state := filepath.Join(root, "state")
	t.Setenv("REVIER_STATE_HOME", state)
	return state
}

// tagScratch is a configuration with the projects alpha and beta, each in a
// directory of its own that exists, and returns alpha's directory.
func tagScratch(t *testing.T) string {
	t.Helper()
	work := t.TempDir()
	alpha := filepath.Join(work, "alpha")
	eachScratch(t, map[string]string{"alpha": alpha, "beta": filepath.Join(work, "beta")}, "alpha", "beta")
	return alpha
}

// recordingTo makes root the state root of this process, as it is for a real
// one.
func recordingTo(t *testing.T, root string) {
	t.Helper()
	t.Setenv("REVIER_STATE_HOME", root)
}

const eachProjectTOML = `path = %q
[[target]]
name = "home"
home = true
  [target.runtime]
  name = "home"
  launch = ["true"]
  match = { title = "^home$" }
`

// sound is a project file with one valid home target: nothing in it is a
// problem.
const sound = `
path = "/tmp/sound"

[[target]]
name = "home"
home = true
  [target.runtime]
  name = "home"
  launch = ["sh"]
  match = { title = "^home$" }
`

// demoDesktop is the demo project with the targets named open on the
// runtime, and the app over state st.
func demoDesktop(t *testing.T, st *state.State, open ...string) (*app, *hosttest.FakeRuntime) {
	t.Helper()
	rt := hosttest.NewRuntime("hc")
	for _, title := range open {
		rt.Add(title, "")
	}
	a := withState(t, &app{cfg: &config.Config{}, projects: []core.Project{demoProject(t)}, stateRoot: t.TempDir(), core: &core.Core{Runtime: rt, View: rt}}, st)
	return a, rt
}

// agentTabApp is the app over a demo project whose home is open on the
// runtime and opens an agent tab, with an empty state under stateRoot.
func agentTabApp(t *testing.T, stateRoot string) *app {
	t.Helper()
	rt := hosttest.NewRuntime("hc")
	rt.Add("home", "", revier.Panel{ID: "%1", Kind: revier.PanelTool})
	p := core.PrepareProject(revier.Project{Name: "demo", Path: t.TempDir(), Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "home", Match: revier.Match{Title: "^home$"}, Tabs: []revier.TargetName{"agent"}}},
		{Name: "agent", Runtime: &revier.Realization{Inside: "home", Panels: []revier.PanelSpec{{Kind: revier.PanelAgent}}}},
	}})
	return withState(t, &app{cfg: &config.Config{}, projects: []core.Project{p}, stateRoot: stateRoot, core: &core.Core{Runtime: rt, View: rt}}, &state.State{})
}

// termApp is an app over a config.toml of text, its kitty directory a fresh
// one that holds kittyConf.
func termApp(t *testing.T, text, kittyConf string) (*app, string) {
	t.Helper()
	root := t.TempDir()
	path := config.File(root)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "kitty")
	t.Setenv("KITTY_CONFIG_DIRECTORY", dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kitty.conf"), []byte(kittyConf), 0o644); err != nil {
		t.Fatal(err)
	}
	return &app{cfg: cfg, core: &core.Core{}, out: &bytes.Buffer{}, stores: fakeStores()}, dir
}

// runSetup runs `revier setup` with args on a and returns what it wrote.
func runSetup(t *testing.T, a *app, args ...string) (string, error) {
	t.Helper()
	var b bytes.Buffer
	a.out = &b
	err := cmdSetup(t.Context(), a, args)
	return b.String(), err
}

// fakeStores gives `revier setup` the kitty configuration a test points
// KITTY_CONFIG_DIRECTORY at, and a fake desktop, fake window rules and a
// fake shell that keep what each run wrote, so no test reaches the user's
// desktop and an install skips no part.
func fakeStores() func(context.Context, bool) setupStores {
	keys := hosttest.NewKeyWriter("gnome")
	rules := hosttest.NewWindowRuleWriter()
	panel := hosttest.NewShellPanelWriter()
	return func(_ context.Context, write bool) setupStores {
		if write {
			return setupStores{keys: keys, term: termKeyWriter(), rules: rules, panel: panel}
		}
		return setupStores{keys: keys.FakeKeys, term: termKeys(), rules: rules.FakeWindowRules, panel: panel.FakeShellPanel}
	}
}

// kittyOnPath makes a kitty and a kitten, which are never run, the only tools
// on PATH, and sets a display or none: what the kitty view probes for.
func kittyOnPath(t *testing.T, display bool) {
	t.Helper()
	testenv.NoTools(t)
	testenv.Tool(t, "kitty", "exit 1")
	testenv.Tool(t, "kitten", "exit 1")
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	if display {
		t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	}
}

// attachingRuntime is a runtime that attaches with argv.
type attachingRuntime struct {
	*hosttest.FakeRuntime
	argv []string
}

func (r attachingRuntime) AttachCommand(revier.TargetRef) ([]string, error) { return r.argv, nil }

// listApp is the demo project, open with an agent at work on Dtop, and tm,
// a closed project in task-manager whose repository is taskmgr.
func listApp(t *testing.T) *app {
	t.Helper()
	rt := hosttest.NewRuntime("hc")
	rt.Add("home", "", revier.Panel{ID: "7", Title: "claude busy Dtop authentication options"})
	tm := core.PrepareProject(revier.Project{Name: "tm", Path: "/x/task-manager", GitURL: "git@github.com:o/taskmgr.git"})
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "claude"}}}
	return withState(t, &app{cfg: &config.Config{}, projects: []core.Project{demoProject(t), tm}, stateRoot: t.TempDir(), core: c}, &state.State{})
}

// terraformBlocked is a panel that runs terraform, which is no agent, blocked
// on the yes its apply asks for, as its OSC 7501 record says.
var terraformBlocked = revier.Panel{ID: "9", Kind: revier.PanelTool, Title: "terraform", Command: []string{"terraform", "apply"},
	ProgramStatus: []revier.ProgramStatus{{State: "blocked", App: "terraform", Msg: "apply?"}}}

// withTerraform adds terraformBlocked to the instance of a's runtime called
// home, and returns that instance.
func withTerraform(t *testing.T, a *app) revier.TargetRef {
	t.Helper()
	rt := a.core.Runtime.(*hosttest.FakeRuntime)
	insts, err := rt.Instances(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(insts, func(inst revier.Instance) bool { return inst.Title == "home" })
	if i < 0 {
		t.Fatalf("no instance called home in %+v", insts)
	}
	rt.AddPanel(insts[i].Ref, terraformBlocked)
	return insts[i].Ref
}

// appendFile adds text to the end of a project's file in the configuration
// root the test set.
func appendFile(t *testing.T, project, text string) {
	t.Helper()
	root, err := config.Root()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(config.ProjectsDir(root), project+".toml")
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

// testPoll is how often the core of shellTab and pauseDesktop reads an agent
// again.
const testPoll = 10 * time.Millisecond

// hostWith is an app whose only host, buildbox, has the named projects.
func hostWith(t *testing.T, names ...string) (*app, *hosttest.FakeRemote) {
	t.Helper()
	var views []revier.ProjectView
	for _, n := range names {
		views = append(views, revier.ProjectView{Project: revier.Project{Name: revier.ProjectName(n), Path: "/home/user/dev/" + n}, PathExists: true})
	}
	remote := hosttest.NewRemote("buildbox", views...)
	c := &core.Core{Runtime: hosttest.NewRuntime("hc"), NewRemote: func(string) revier.Remote { return remote }}
	a := withState(t, &app{cfg: &config.Config{}, cfgRoot: t.TempDir(), stateRoot: t.TempDir(), core: c}, &state.State{})
	return a, remote
}

// sh is the argv that runs script with sh, its arguments after it.
func sh(script string, args ...string) []string {
	return append([]string{"sh", "-c", script, "sh"}, args...)
}

const projectTOML = `
path = "%PATH%"

[[target]]
name = "home"
home = true
  [target.runtime]
  name = "home"
  launch = ["sh", "-c", "sleep 300"]
  match = { title = "^home$" }

[[target]]
name = "notes"
key = "ctrl-n"
  [target.runtime]
  name = "notes"
  launch = ["sh", "-c", "sleep 300"]
  match = { title = "^notes$" }

[[target]]
name = "editor"
key = "ctrl-o"
  [target.window]
  launch = ["true"]
  match = { class = "^definitely-not-running$" }
`

// listen is a Unix socket of the test's own that hands every connection it
// accepts to accepted, which keeps it or closes it.
func listen(t *testing.T, accepted func(net.Conn)) string {
	t.Helper()
	sock := filepath.Join(testenv.SocketDir(t), "s.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			accepted(conn)
		}
	}()
	return sock
}

// agentDesktop is the demo workspace open on the runtime: its own tab holds
// a shell and the declared agent, panels 1 and 2, and the tab `revier agent
// new` added holds an agent and the shell beside it, panels 3 and 4. Every
// agent reports status.
func agentDesktop(t *testing.T, status revier.Status) (*app, *hosttest.FakeRuntime) {
	t.Helper()
	p := core.PrepareProject(revier.Project{Name: "demo", Path: t.TempDir(), Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "home", Match: revier.Match{Title: "^home$"}, Tabs: []revier.TargetName{"agent"}}},
		{Name: "agent", Runtime: &revier.Realization{
			Inside: "home", Panels: []revier.PanelSpec{{Kind: revier.PanelAgent}, {Kind: revier.PanelShell}}}},
	}})
	rt := hosttest.NewRuntime("hc")
	rt.Add("home", "",
		revier.Panel{ID: "1", Kind: revier.PanelShell, Title: "zsh", Tab: "t1"},
		revier.Panel{ID: "2", Kind: revier.PanelAgent, Title: "claude", Tab: "t1"},
		revier.Panel{ID: "3", Kind: revier.PanelAgent, Title: "claude", Tab: "t2"},
		revier.Panel{ID: "4", Kind: revier.PanelShell, Title: "zsh", Tab: "t2"},
	)
	probe := &hosttest.FakeProbe{Harness: "claude", Marker: "claude", State: revier.AgentState{Harness: "claude", Status: status}}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}
	a := withState(t, &app{cfg: &config.Config{}, projects: []core.Project{p}, stateRoot: t.TempDir(), core: c}, &state.State{})
	return a, rt
}

// viewedDesktop is agentDesktop drawn by a view of its own, as kitty draws
// hc: window 7 shows the declared agent, panel 2.
func viewedDesktop(t *testing.T, status revier.Status) (*app, *hosttest.FakeRuntime) {
	t.Helper()
	a, rt := agentDesktop(t, status)
	view := hosttest.NewView("kitty")
	view.Keys = map[revier.PanelID]revier.PanelID{"7": "2"}
	a.core.View = view
	return a, rt
}
