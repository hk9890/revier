package core_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// placed is a project at path whose editor window has the class code-<name>,
// so a focused window can name it.
func placed(name revier.ProjectName, path string) core.Project {
	return core.PrepareProject(revier.Project{Name: name, Path: path, Targets: []revier.Target{
		{Name: "editor", Window: &revier.Realization{
			Launch: []string{"code"}, Match: revier.Match{Class: "^code-" + string(name) + "$"}}},
	}})
}

// resolving is a core over two projects, demo and other, with the window of
// other focused and other remembered as the last project.
func resolving(t *testing.T) (*core.Core, *hosttest.Fake, []core.Project) {
	t.Helper()
	wm := hosttest.New("wm")
	wm.SetFocus(wm.Add("README.md", "code-other"))
	c := &core.Core{Window: wm, Ledger: &hosttest.FakeLedger{Stored: state.State{Current: "other"}}}
	return c, wm, []core.Project{placed("demo", t.TempDir()), placed("other", t.TempDir())}
}

// A named project is the only step: neither the directory, the focused
// window nor the last project stands in for a name that is no project's.
func TestProjectForTakesTheNamedProjectAlone(t *testing.T) {
	c, _, projects := resolving(t)
	ctx := t.Context()
	demo := projects[0]

	p, err := c.ProjectFor(ctx, projects, core.Ask{Name: "demo", Dir: projects[1].Path, Away: true})
	if err != nil || p.Name != "demo" {
		t.Errorf("ProjectFor(-p demo) = %q, %v; want demo", p.Name, err)
	}
	_, err = c.ProjectFor(ctx, projects, core.Ask{Name: "gone", Dir: demo.Path, Away: true})
	if err == nil || !strings.Contains(err.Error(), `"gone"`) {
		t.Errorf("ProjectFor(-p gone) err = %v; want it refused by name", err)
	}
}

// The directory a command runs in says what it means before the window in
// front of the user does.
func TestProjectForTakesTheDirectoryBeforeTheFocusedWindow(t *testing.T) {
	c, _, projects := resolving(t)
	p, err := c.ProjectFor(t.Context(), projects, core.Ask{Dir: filepath.Join(projects[0].Path, "sub"), Away: true})
	if err != nil || p.Name != "demo" {
		t.Errorf("ProjectFor = %q, %v; want demo, the project of the directory", p.Name, err)
	}
}

// Away from every project, the project the user is looking at beats the one
// revier last acted on.
func TestProjectForAwayTakesTheFocusedWindowBeforeTheLastProject(t *testing.T) {
	c, wm, projects := resolving(t)
	wm.SetFocus(wm.Add("README.md", "code-demo"))
	p, err := c.ProjectFor(t.Context(), projects, core.Ask{Dir: t.TempDir(), Away: true})
	if err != nil || p.Name != "demo" {
		t.Errorf("ProjectFor = %q, %v; want demo, the project of the focused window", p.Name, err)
	}
}

// A focused window that no project claims leaves the last project, and a
// last project that no longer names a configured one leaves nothing.
func TestProjectForAwayFallsBackToTheLastProject(t *testing.T) {
	c, wm, projects := resolving(t)
	ctx := t.Context()
	wm.SetFocus(wm.Add("Mozilla Firefox", "firefox"))

	p, err := c.ProjectFor(ctx, projects, core.Ask{Away: true})
	if err != nil || p.Name != "other" {
		t.Errorf("ProjectFor = %q, %v; want other, the last project", p.Name, err)
	}
	c.Ledger = &hosttest.FakeLedger{Stored: state.State{Current: "removed"}}
	if _, err := c.ProjectFor(ctx, projects, core.Ask{Away: true}); !errors.Is(err, core.ErrNoProject) {
		t.Errorf("ProjectFor with a last project that is gone: err = %v; want core.ErrNoProject", err)
	}
}

// A desktop key has no useful working directory, so the project comes from
// the window in front of the user. The rules a project already declares are
// the mapping.
func TestProjectForAwayUsesTheDeclaredRules(t *testing.T) {
	wm := hosttest.New("wm")
	other := wm.Add("something else", "firefox")
	editor := wm.Add("revier - README.md", "code")
	c := &core.Core{Window: wm}
	projects := []core.Project{prepared(t, project())}

	wm.SetFocus(editor)
	if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true}); err != nil || p.Name != "revier" {
		t.Errorf("ProjectFor = %q, %v; want revier, the project of the editor window", p.Name, err)
	}

	wm.SetFocus(other)
	if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true}); !errors.Is(err, core.ErrNoProject) {
		t.Errorf("ProjectFor = %q, %v; want core.ErrNoProject for a window no rule claims", p.Name, err)
	}
}

// The focused window is reported by the window host while the target it
// matches may be realized by the runtime. Requiring the two hosts to agree
// would answer nothing, so the rule is matched wherever the window came from.
func TestProjectForAwayMatchesARuntimeRuleOnAWindow(t *testing.T) {
	wm := hosttest.New("wm")
	session := wm.AddInstance(revier.Instance{
		Title: "session:revier", Class: "kitty", PID: 4242,
	})
	wm.SetFocus(session)
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm}

	if p, err := c.ProjectFor(t.Context(), []core.Project{prepared(t, project())}, core.Ask{Away: true}); err != nil || p.Name != "revier" {
		t.Errorf("ProjectFor = %q, %v; want revier: home's rule matches the session window", p.Name, err)
	}
}

// With no host that can report focus there is nothing to ask, and no failure
// to log.
func TestProjectForAwayWithNoHostIsQuiet(t *testing.T) {
	logged := testenv.CaptureLog(t)
	if _, err := (&core.Core{}).ProjectFor(t.Context(), nil, core.Ask{Away: true}); !errors.Is(err, core.ErrNoProject) || logged.String() != "" {
		t.Errorf("err = %v, log = %s; want core.ErrNoProject and nothing logged", err, logged)
	}
}

// workspace is a project whose home is a workspace titled session:<name>.
func workspace(name revier.ProjectName) core.Project {
	title := "session:" + string(name)
	return core.PrepareProject(revier.Project{Name: name, Path: "/" + string(name), Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: title, Match: revier.Match{Title: "^" + title + "$"}, Launch: []string{"sh"}}},
	}})
}

// leftForABrowser is a core over the workspaces demo and other in a runtime
// the view draws: other pressed open, then demo, then a browser focused by
// the window manager, which revier does not see. other is the last project.
// It returns demo's instance.
func leftForABrowser(t *testing.T) (*core.Core, *hosttest.FakeView, []core.Project, revier.TargetRef) {
	t.Helper()
	view := hosttest.NewView("kitty")
	wm := hosttest.New("wm")
	c := &core.Core{Runtime: hosttest.NewRuntime("hc"), View: view, Window: wm, Ledger: &hosttest.FakeLedger{}}
	projects := []core.Project{workspace("demo"), workspace("other")}
	var demo revier.TargetRef
	for _, p := range []core.Project{projects[1], projects[0]} {
		res, err := press(t.Context(), c, p, "home")
		if err != nil {
			t.Fatalf("press home of %s: %v", p.Name, err)
		}
		demo = res.Ref
	}
	view.Blur()
	wm.SetFocus(wm.Add("Mozilla Firefox", "firefox"))
	c.Ledger = &hosttest.FakeLedger{Stored: state.State{Current: "other"}}
	return c, view, projects, demo
}

// Away from every project, the workspace the user was in last beats the
// project revier last acted on: the user went from it to the browser by the
// window manager.
func TestProjectForAwayTakesTheLastFocusedWorkspaceBeforeTheLastProject(t *testing.T) {
	logged := testenv.CaptureLog(t)
	c, _, projects, _ := leftForABrowser(t)
	p, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true})
	if err != nil || p.Name != "demo" {
		t.Errorf("ProjectFor = %q, %v; want demo, the workspace focused last", p.Name, err)
	}
	if !strings.Contains(logged.String(), `"by":"last focused workspace"`) {
		t.Errorf("log = %s; want the resolve by the last focused workspace", logged)
	}
}

// A view that cannot say which workspace had the focus last costs that step
// alone, and so does one whose window is gone: the last project answers.
func TestProjectForAwayFallsBackToTheLastProjectWhenTheViewCannotTell(t *testing.T) {
	logged := testenv.CaptureLog(t)
	c, view, projects, _ := leftForABrowser(t)
	view.LastFocusedErr = errors.New("kitty does not answer")
	if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true}); err != nil || p.Name != "other" {
		t.Errorf("ProjectFor with a view that fails = %q, %v; want other, the last project", p.Name, err)
	}
	if !strings.Contains(logged.String(), `"msg":"resolve: last focused workspace"`) {
		t.Errorf("log = %s; want the failure of the view logged", logged)
	}

	c, view, projects, demo := leftForABrowser(t)
	view.CloseWindow(demo)
	if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true}); err != nil || p.Name != "other" {
		t.Errorf("ProjectFor with demo's window closed = %q, %v; want other, the last project", p.Name, err)
	}
}

// An agent reached by its panel makes its project the last project, as a
// press does; one that is gone leaves the last project as it was.
func TestAFocusedAgentMakesItsProjectTheLastProject(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	ref := rt.Add("session:revier", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool})
	l := &hosttest.FakeLedger{Stored: state.State{Current: "other"}}
	c := &core.Core{Runtime: rt, View: rt, Ledger: l}

	if err := c.FocusAgent(t.Context(), "teacher", revier.AgentView{Ref: ref, Panel: "9"}); !errors.Is(err, core.ErrAgentGone) {
		t.Fatalf("FocusAgent(9) err = %v; want ErrAgentGone", err)
	}
	if l.Stored.Current != "other" {
		t.Errorf("last project after a failed focus = %q; want other", l.Stored.Current)
	}
	if err := c.FocusAgent(t.Context(), "revier", revier.AgentView{Ref: ref, Panel: "1"}); err != nil {
		t.Fatalf("FocusAgent: %v", err)
	}
	if l.Stored.Current != "revier" {
		t.Errorf("last project = %q; want revier, the agent's", l.Stored.Current)
	}
}

// A focused window that a project's binding holds is that project's, also when
// its title no longer matches the target's rule: the workspace focused last does
// not stand in for it.
func TestProjectForAwayTakesABoundFocusedWindow(t *testing.T) {
	c, wm, projects := resolving(t)
	page := wm.Add("Pull requests", "firefox")
	wm.SetFocus(page)
	c.Ledger = &hosttest.FakeLedger{Stored: state.State{Current: "other", Bound: map[revier.ProjectName]map[revier.TargetName]revier.TargetRef{"demo": {"editor": page}}}}
	if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true}); err != nil || p.Name != "demo" {
		t.Errorf("ProjectFor over a bound window = %q, %v; want demo, the binding's", p.Name, err)
	}
}

// A window host that cannot say what is focused costs that step alone.
func TestProjectForAwayGoesOnWhenFocusedFails(t *testing.T) {
	c, wm, projects := resolving(t)
	wm.FocusedErr = errors.New("no compositor")
	p, err := c.ProjectFor(t.Context(), projects, core.Ask{Away: true})
	if err != nil || p.Name != "other" {
		t.Errorf("ProjectFor = %q, %v; want other, the last project", p.Name, err)
	}
}

// Without Away, a directory in no project fails with the no-project status
// and says which directory and what to give instead; the focused window and
// the last project are not asked.
func TestProjectForADirectoryInNoProjectFailsWithoutAway(t *testing.T) {
	c, _, projects := resolving(t)
	nowhere := t.TempDir()
	_, err := c.ProjectFor(t.Context(), projects, core.Ask{Dir: nowhere})
	if !errors.Is(err, core.ErrNoProject) {
		t.Fatalf("ProjectFor(%s) err = %v; want core.ErrNoProject", nowhere, err)
	}
	if msg := err.Error(); !strings.Contains(msg, nowhere) || !strings.Contains(msg, "-p <project>") {
		t.Errorf("err = %q; want it to name %s and -p", msg, nowhere)
	}
}

// A directory is in the project whose path differs from it only by a
// symlink, on either side: a shell keeps the path through the link, a
// program started in it reads the directory behind it.
func TestProjectForADirectoryIsInAProjectThroughASymlink(t *testing.T) {
	behind := t.TempDir()
	sub := filepath.Join(behind, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(behind, link); err != nil {
		t.Fatal(err)
	}
	c := &core.Core{}
	for _, d := range []struct{ path, dir string }{
		{path: link, dir: behind},
		{path: link, dir: sub},
		{path: behind, dir: link},
		{path: behind, dir: filepath.Join(link, "sub")},
	} {
		projects := []core.Project{placed("demo", d.path)}
		if p, err := c.ProjectFor(t.Context(), projects, core.Ask{Dir: d.dir}); err != nil || p.Name != "demo" {
			t.Errorf("project of %s with path %s = %q, %v; want demo", d.dir, d.path, p.Name, err)
		}
	}
}

// A project nested in another through a symlink still wins over the outer
// project that holds the directory as text: the longest match wins.
func TestProjectForANestedProjectReachedThroughASymlinkWins(t *testing.T) {
	mono := t.TempDir()
	nested := filepath.Join(mono, "nested")
	if err := os.Mkdir(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(nested, link); err != nil {
		t.Fatal(err)
	}
	projects := []core.Project{placed("mono", mono), placed("nested", link)}
	if p, err := (&core.Core{}).ProjectFor(t.Context(), projects, core.Ask{Dir: nested}); err != nil || p.Name != "nested" {
		t.Errorf("project of %s = %q, %v; want nested", nested, p.Name, err)
	}
}

// A directory that does not exist yet is still placed, by its path as text.
func TestProjectForPlacesADirectoryThatDoesNotExistYet(t *testing.T) {
	root := filepath.Join(t.TempDir(), "not-yet")
	projects := []core.Project{placed("demo", root)}
	p, err := (&core.Core{}).ProjectFor(t.Context(), projects, core.Ask{Dir: filepath.Join(root, "sub")})
	if err != nil || p.Name != "demo" {
		t.Errorf("ProjectFor = %q, %v; want demo", p.Name, err)
	}
}
