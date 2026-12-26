package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// A directory is refused for the project that has it, and for a name a project
// already holds. A refused link has no path here, so it holds no directory. The
// home directory is refused whatever the projects are.
func TestCanCreateRefusesOnlyWhatAProjectHolds(t *testing.T) {
	dir := t.TempDir()
	local := core.PrepareProject(revier.Project{Name: "app", Path: dir})
	local.File = "/cfg/projects/app.toml"
	far := config.LoadProject(write(t, t.TempDir(), "far.toml", "path = \""+dir+"\"\n"+link), config.Inherited{})
	projects := []core.Project{local, far}

	if err := config.CanCreate(projects, "other", dir); err == nil || !strings.Contains(err.Error(), `already project "app"`) {
		t.Errorf("a local project's directory: err = %v, want it refused", err)
	}
	if err := config.CanCreate(projects, "app", filepath.Join(dir, "sub")); err == nil || !strings.Contains(err.Error(), `project "app" already exists`) {
		t.Errorf("a taken name: err = %v, want it refused", err)
	}
	if err := config.CanCreate([]core.Project{far}, "other", dir); err != nil {
		t.Errorf("a link's path: err = %v, want the directory free", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	if err := config.CanCreate(nil, "home", filepath.Clean(home)); err == nil || !strings.Contains(err.Error(), "the home directory cannot be a project; make a folder in it the project") {
		t.Errorf("the home directory: err = %v, want it refused, and what to give", err)
	}
}

// A refusal writes the directory and the file under the home directory with
// ~, as every other path on the screens is written.
func TestCanCreateWritesTheHomeAsTilde(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "dev", "app")
	local := core.PrepareProject(revier.Project{Name: "app", Path: dir})
	local.File = filepath.Join(home, "cfg", "app.toml")

	if err := config.CanCreate([]core.Project{local}, "other", dir); err == nil || !strings.Contains(err.Error(), `~/dev/app is already project "app"`) {
		t.Errorf("a local project's directory: err = %v, want it under ~", err)
	}
	if err := config.CanCreate([]core.Project{local}, "app", filepath.Join(home, "x")); err == nil || !strings.Contains(err.Error(), "~/cfg/app.toml") {
		t.Errorf("a taken name: err = %v, want its file under ~", err)
	}
}

// The file `revier new`, `revier open` and the TUI write has its panels on a tab target, the one place
// a file has them: home lists the tab, whose first entry
// has the focus with no active line.
func TestCreateWritesThePanelsOnATabOfHome(t *testing.T) {
	root := t.TempDir()
	p, err := config.Create(root, "demo", "/srv/demo", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	const want = "# demo: written by revier.\n" + `path = "/srv/demo"

[[target]]
name = "home"
home = true
  [target.runtime]
  name = "session:{{.Name}}"
  match = { title = "^session:{{.Name}}$" }
  tabs = ["agent"]

[[target]]
name = "agent"
  [target.runtime]
  inside = "home"
    [[target.runtime.panels]]
    kind = "agent"
    title = "claude"
    command = ["claude"]
    [[target.runtime.panels]]
    kind = "shell"
    title = "shell"

[[target]]
name = "editor"
  [target.window]
  launch = ["snap", "run", "intellij-idea", "{{.Path}}"]
  match = { class = "^jetbrains-idea", title = "^{{.Name}}( |$)" }
`
	if got := read(t, p.File); got != want {
		t.Errorf("file =\n%s\nwant\n%s", got, want)
	}
	if probs := config.Problems(p); len(probs) > 0 {
		t.Errorf("Problems = %v, want none", probs)
	}
}

// A path may hold a quote and a backslash: the file escapes each, and loads
// back with the path as it is on disk.
func TestCreateEscapesAPath(t *testing.T) {
	const dir = "/srv/\"quoted\" back\\slash"
	p, err := config.Create(t.TempDir(), "demo", dir, "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if p.Path != dir {
		t.Errorf("path = %q, want %q", p.Path, dir)
	}
	const want = `path = "/srv/\"quoted\" back\\slash"` + "\n"
	if got := read(t, p.File); !strings.Contains(got, want) {
		t.Errorf("file =\n%s\nwant the line %s", got, want)
	}
}

// A path with a control character would break the row that shows it, so no
// writer takes it: not a new project, not an edit.
func TestNoWriterTakesAPathWithAControlCharacter(t *testing.T) {
	const dir = "/srv/line\nbreak"
	const want = `path "/srv/line\nbreak" contains a control character`
	root := t.TempDir()
	_, created := config.Create(root, "demo", dir, "")
	p, err := config.Create(root, "good", "/srv/good", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	_, edited := config.SetProjectValue(p.File, "path", dir, config.Inherited{})
	for name, err := range map[string]error{"Create": created, "SetProjectValue": edited} {
		if err == nil || !strings.HasSuffix(err.Error(), want) {
			t.Errorf("%s = %v, want %s", name, err, want)
		}
	}
	if got := read(t, p.File); strings.Contains(got, "break") {
		t.Errorf("file =\n%s\nwant the path as it was", got)
	}
}

// The tab of a new project has the name agent. A shared target of that name
// that is no tab would merge with it, so the project is refused before a file
// is written, with the name as the reason. A shared home leaves the file with
// no tab, and a shared target of the name that starts nothing is the tab.
func TestCreateRefusesASharedTargetWithTheNameOfTheAgentTab(t *testing.T) {
	const window = `
[[target]]
name = "agent"
  [target.window]
  launch = ["code"]
  match = { class = "^Code$" }
`
	root := projectsRoot(t, window, nil)
	const want = `config.toml has a shared target named "agent" that is no tab, and a new project gives that name to the tab of its agent; rename the shared target`
	if _, err := config.Create(root, "demo", "/tmp/demo", ""); err == nil || err.Error() != want {
		t.Errorf("err = %v\nwant %s", err, want)
	}
	if _, err := os.Stat(config.ProjectFile(root, "demo")); err == nil {
		t.Error("a refused project left a file behind")
	}

	const command = `
[[target]]
name = "agent"
  [target.command]
  run = ["echo"]
`
	const commandHome = `
[[target]]
name = "build"
home = true
  [target.command]
  run = ["make"]
`
	for name, shared := range map[string]string{"command": command, "command beside a command home": command + commandHome} {
		root = projectsRoot(t, shared, nil)
		if _, err := config.Create(root, "demo", "/tmp/demo", ""); err == nil || err.Error() != want {
			t.Errorf("%s: err = %v\nwant %s", name, err, want)
		}
	}

	const home = `
[[target]]
name = "home"
home = true
  [target.runtime]
  name = "home"
  launch = ["zsh"]
  match = { title = "^home$" }
`
	root = projectsRoot(t, window+home, nil)
	if _, err := config.Create(root, "demo", "/tmp/demo", ""); err != nil {
		t.Errorf("Create beside a shared home: %v", err)
	}

	const startsNothing = `
[[target]]
name = "agent"
key = "ctrl-shift-a"
  [target.runtime]
  dir = "/tmp/elsewhere"
`
	root = projectsRoot(t, startsNothing, nil)
	p, err := config.Create(root, "demo", "/tmp/demo", "")
	if err != nil {
		t.Fatalf("Create beside a shared target that starts nothing: %v", err)
	}
	if tab := target(t, p, "agent"); tab.Key != "ctrl-shift-a" || tab.Runtime.Inside != "home" || tab.Runtime.Dir != "/tmp/elsewhere" {
		t.Errorf("agent = %+v, want the tab with the shared key and directory", tab)
	}
}

// Every path under the home in a text is written from ~, wherever it stands,
// and a path that only starts as the home does is left as it is.
func TestContractHomesWritesEveryPathUnderTheHomeFromTilde(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	text := home + "/p/broken.toml: toml: bad; see " + home + "/q and " + home + "x/r"
	want := "~/p/broken.toml: toml: bad; see ~/q and " + home + "x/r"
	if got := config.ContractHomes(text); got != want {
		t.Errorf("ContractHomes = %q, want %q", got, want)
	}
}

// A path is contracted where it starts a word: after a blank, a quote, an
// equals sign or a colon. The home inside a URL or deeper in another path
// is no path under the home, and stays as it is.
func TestContractHomesLeavesTheHomeInsideAURLOrAnotherPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	text := `clone file://` + home + `/repo.git into "` + home + `/a" path=` + home + `/b open ` + home + `/c:` + home + `/d moved /mnt/old` + home + `/x`
	want := `clone file://` + home + `/repo.git into "~/a" path=~/b open ~/c:~/d moved /mnt/old` + home + `/x`
	if got := config.ContractHomes(text); got != want {
		t.Errorf("ContractHomes = %q, want %q", got, want)
	}
}

// Shared targets that no project can load as config.toml has them make no new
// project: the reason names config.toml, the file to repair, and none is
// written.
func TestCreateNamesConfigTomlForSharedTargetsNoProjectLoads(t *testing.T) {
	const home = `
[[target]]
name = "home"
home = true
  [target.runtime]
  name = "{{.Name}}"
  match = { title = "^{{.Name}}$" }
  tabs = ["agent"]
`
	const agent = `
[[target]]
name = "agent"
  [target.runtime]
  inside = "home"
    [[target.runtime.panels]]
    kind = "shell"
`
	const lost = `
[[target]]
name = "logs"
  [target.runtime]
  inside = "work"
  launch = ["less"]
`
	for shared, want := range map[string]string{
		home:                `config.toml's target "home" lists the tab "agent", which config.toml does not declare; declare it there`,
		home + agent + lost: `config.toml: target "logs"`,
		lost:                `config.toml: target "logs"`,
		home + "\n[[target]]\nname = \"agent\"\nkey = 5\n":                                   `config.toml's target "home" lists the tab "agent", which cannot be used: target "agent": key "key": incompatible types`,
		home + "\n[[target]]\nname = \"agent\"\n[target.remote.runtime]\nlaunch = [\"x\"]\n": `config.toml's target "home" lists the tab "agent", which has no [target.runtime] there; give it one`,
		"\n[[target]]\nname = \"home\"\nhome = true\n[target.command]\nrun = [\"x\"]\n":      `config.toml: target "home"`,
	} {
		root := projectsRoot(t, shared, nil)
		if _, err := config.Create(root, "demo", "/tmp/demo", ""); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("err = %v\nwant %s", err, want)
		}
		if _, err := os.Stat(config.ProjectFile(root, "demo")); err == nil {
			t.Error("a refused project left a file behind")
		}
	}

	root := projectsRoot(t, home+agent, nil)
	p, err := config.Create(root, "demo", "/tmp/demo", "")
	if err != nil {
		t.Fatalf("Create with the tab declared in config.toml: %v", err)
	}
	if tab := target(t, p, "agent"); tab.Runtime.Inside != "home" {
		t.Errorf("agent = %+v, want the shared tab", tab)
	}
}

// A shared target that needs the project's git URL is good in a new project that
// has one, and is refused in one that has none.
func TestCreateAsksTheSharedTargetsWithTheProjectsURL(t *testing.T) {
	const web = `
[[target]]
name = "web"
  [target.command]
  run = ["repo-web", "{{.GitURL}}"]
`
	root := projectsRoot(t, web, nil)
	p, err := config.Create(root, "demo", "/tmp/demo", "git@github.com:o/demo.git")
	if err != nil {
		t.Fatalf("Create with a git URL: %v", err)
	}
	if run := target(t, p, "web").Command.Run; run[1] != "git@github.com:o/demo.git" {
		t.Errorf("run = %q, want the project's URL", run)
	}
	if _, err := config.Create(root, "bare", "/tmp/bare", ""); err == nil || !strings.Contains(err.Error(), "{{.GitURL}}") {
		t.Errorf("err = %v with no git URL, want the target that needs one", err)
	}
}
