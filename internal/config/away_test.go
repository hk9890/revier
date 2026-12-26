package config_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/pkg/revier"
)

const awayConfig = `
[[target]]
name = "home"
home = true
  [target.runtime]
  name = "session:{{.Name}}"
  match = { title = "^session:{{.Name}}$" }
  launch = ["sh"]
  [target.remote.runtime]

[[target]]
name = "editor"
  [target.window]
  launch = ["idea", "{{.Path}}"]
  match = { class = "^idea$" }
  [target.remote.runtime]
  name = "editor:{{.Name}}"
  match = { title = "^editor:{{.Name}}$" }
  launch = ["nvim", "."]

[[target]]
name = "code"
  [target.window]
  launch = ["code", "{{.Path}}"]
  match = { class = "^Code$" }
  [target.remote.window]
  launch = ["code", "--remote", "ssh-remote+{{.Remote.Host}}", "{{.Path}}"]
  match = { title = "SSH: {{.Remote.Host}}" }

[[target]]
name = "page"
  [target.window]
  launch = ["page"]
  match = { class = "^Page$" }
  [target.remote.window]
  dir = "{{.GitURL}}"
  launch = ["page", "{{.Name}}"]
  match = { class = "^Page$" }

[[target]]
name = "web"
  [target.command]
  run = ["open-page", "{{.GitURL}}", "{{.Name}}"]
  timeout = "20s"

[[target]]
name = "tree"
  [target.command]
  run = ["open-tree", "{{.Path}}"]

[[target]]
name = "board"
  [target.command]
  run = ["open-page", "{{.Vars.board}}"]

[[target]]
name = "diff"
  [target.window]
  launch = ["meld", "{{.Path}}"]
  match = { class = "^meld$" }
`

// loadAway is the project demo as this machine loads it, and as it loads it for
// the desktop of another one.
func loadAway(t *testing.T) (cfg *config.Config, here, away map[revier.TargetName]revier.Target) {
	t.Helper()
	root := projectsRoot(t, awayConfig, map[string]string{"demo.toml": "path = \"/home/user/demo\"\ngit_url = \"https://example.com/demo.git\"\n[vars]\nboard = \"b\"\n"})
	load := func() map[revier.TargetName]revier.Target {
		c, projects, err := config.Load(root)
		if err != nil || len(projects) != 1 {
			t.Fatalf("Load = %d projects, %v", len(projects), err)
		}
		if probs := config.Problems(projects[0]); len(probs) > 0 {
			t.Fatalf("problems: %v", probs)
		}
		cfg = c
		out := map[revier.TargetName]revier.Target{}
		for _, target := range projects[0].Targets {
			out[target.Name] = target
		}
		return out
	}
	here = load()
	config.WorkForDesktop()
	t.Cleanup(config.WorkForThisMachine)
	return cfg, here, load()
}

// One configuration serves both ends: at the project's machine a target is as it
// was, and for a desktop elsewhere it is its remote part, or the desktop's.
func TestATargetIsWhatThePersonLooksAtItFrom(t *testing.T) {
	_, here, away := loadAway(t)
	if e := here["editor"]; e.Window == nil || e.Runtime != nil || e.Window.Launch[0] != "idea" {
		t.Errorf("editor here = %+v, want the window alone", e)
	}
	if e := away["editor"]; e.Window != nil || e.Runtime == nil || e.Runtime.Launch[0] != "nvim" || e.Runtime.Name != "editor:demo" {
		t.Errorf("editor from away = %+v, want nvim in the runtime alone", e)
	}
	if h := away["home"]; h.Runtime == nil || h.Runtime.Name != "session:demo" || !h.Home {
		t.Errorf("home from away = %+v, want no difference for an empty remote part", h)
	}
	if d := away["diff"]; d.Window == nil || d.Command != nil {
		t.Errorf("diff from away = %+v, want the window of this machine, which no desktop there shows", d)
	}
	for _, name := range []revier.TargetName{"web", "code", "tree"} {
		target := away[name]
		if target.Command == nil || target.Window != nil {
			t.Fatalf("%s from away = %+v, want it asked of the desktop", name, target)
		}
		if got, p, ok := config.DesktopFacts(target.Command.Run); !ok || got != name || p.Name != "demo" || p.GitURL != "https://example.com/demo.git" {
			t.Errorf("%s asks for %q of %+v, %v", name, got, p, ok)
		}
	}
	if got := away["web"].Command.Timeout; got != "20s" {
		t.Errorf("timeout = %q, want the target's own", got)
	}
	if _, _, ok := config.DesktopFacts(here["web"].Command.Run); ok {
		t.Error("web here is asked of a desktop")
	}
}

// The desktop builds what it runs from its own configuration, and takes from the
// machine only facts that a project file could hold.
func TestTheDesktopsTargetIsItsOwnWithTheMachinesFacts(t *testing.T) {
	cfg, _, _ := loadAway(t)
	on := revier.Project{Name: "demo", Path: "/home/user/demo", GitURL: "https://example.com/demo.git"}
	web, err := cfg.DesktopTarget("box", "web", on)
	if err != nil || strings.Join(web.Targets[0].Command.Run, " ") != "open-page https://example.com/demo.git demo" || web.Name != "@box:demo" || web.Path != "" {
		t.Errorf("web = %+v named %s in %q, %v; want it run in no directory of box", web.Targets, web.Name, web.Path, err)
	}
	code, err := cfg.DesktopTarget("box", "code", on)
	if err != nil || strings.Join(code.Targets[0].Window.Launch, " ") != "code --remote ssh-remote+box /home/user/demo" {
		t.Errorf("code = %+v, %v; want the remote window", code.Targets, err)
	}
	if dir := code.Targets[0].Window.Dir; dir != "" {
		t.Errorf("code starts in %q, a directory of box; want none", dir)
	}
	bare := on
	bare.GitURL = ""
	page, err := cfg.DesktopTarget("box", "page", bare)
	if err != nil {
		t.Fatalf("page: %v", err)
	}
	if dir := page.Targets[0].Window.Dir; dir != "" {
		t.Errorf("page, whose dir renders to nothing, starts in %q, a directory of box; want none", dir)
	}
	spaced := on
	spaced.Path = "/home/user/My Project (old)"
	if _, err := cfg.DesktopTarget("box", "web", spaced); err != nil {
		t.Errorf("web of a project in a directory it does not read: %v", err)
	}
	for name, tc := range map[string]struct {
		target revier.TargetName
		on     revier.Project
		want   string
	}{
		"a directory of the machine":   {"tree", on, "a directory on box"},
		"a target the machine shows":   {"editor", on, "no [target.command]"},
		"a target there is none of":    {"nope", on, "no [target.command]"},
		"a name that is a path":        {"web", revier.Project{Name: "../x"}, "contains"},
		"a name with an address in it": {"web", revier.Project{Name: "a:b"}, "separates"},
		"a repository with a command":  {"web", revier.Project{Name: "demo", GitURL: "https://x/$(reboot)"}, "metacharacter"},
		"a path that is an option":     {"code", revier.Project{Name: "demo", Path: "--exec=x"}, "not absolute"},
		"a path with an escape":        {"code", revier.Project{Name: "demo", Path: "/x\x1b[2J"}, "control character"},
	} {
		if _, err := cfg.DesktopTarget("box", tc.target, tc.on); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

// loadedAway is the one project of the configuration as a desktop elsewhere sees
// it, with its problems.
func loadedAway(t *testing.T, cfg, project string) (map[revier.TargetName]revier.Target, string) {
	t.Helper()
	root := projectsRoot(t, cfg, map[string]string{"demo.toml": project})
	config.WorkForDesktop()
	t.Cleanup(config.WorkForThisMachine)
	_, projects, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	out := map[revier.TargetName]revier.Target{}
	for _, target := range projects[0].Targets {
		out[target.Name] = target
	}
	return out, errors.Join(config.Problems(projects[0])...).Error()
}

// What a remote part says must not take the workspace apart: a
// tab of the workspace stays one, and the home stays a workspace. A preference
// between hosts goes with the hosts.
func TestARemotePartLeavesTheWorkspaceWhole(t *testing.T) {
	const cfg = `
[[target]]
name = "home"
home = true
  [target.runtime]
  name = "session"
  match = { title = "^session$" }
  tabs = ["notes", "log"]
  [target.remote.runtime]
  name = "h"
  match = { title = "^h$" }
  launch = ["ssh", "{{.Remote.Host}}"]
[[target]]
name = "notes"
  [target.runtime]
  inside = "home"
  launch = ["vi"]
  [target.remote.runtime]
  name = "n"
  match = { title = "^n$" }
  launch = ["ssh", "{{.Remote.Host}}", "vi"]
[[target]]
name = "code"
prefer = "window"
  [target.window]
  launch = ["code"]
  match = { class = "^Code$" }
  [target.remote.window]
  launch = ["code", "{{.Remote.Host}}"]
  match = { title = "x" }
[[target]]
name = "web"
  [target.command]
  run = ["shared"]
[[target]]
name = "edit"
  [target.command]
  run = ["shared"]
  [target.remote.runtime]
  name = "e"
  match = { title = "^e$" }
  launch = ["nvim"]
[[target]]
name = "log"
  [target.runtime]
  inside = "home"
  launch = ["less"]
  [target.remote.window]
  launch = ["code", "{{.Remote.Host}}"]
  match = { title = "x" }
`
	const own = "[[target]]\nname = \"%s\"\n  [target.command]\n  run = [\"own\"]\n"
	targets, problems := loadedAway(t, cfg, "path = \"/home/user/demo\"\n"+fmt.Sprintf(own, "web")+fmt.Sprintf(own, "edit"))
	if l := targets["log"]; l.Runtime == nil || l.Command != nil {
		t.Errorf("log = %+v, want the tab of the workspace", l)
	}
	if e := targets["edit"]; e.Runtime == nil || strings.Contains(problems, `"edit"`) {
		t.Errorf("edit = %+v, problems %q; want nvim, which no command stands in for", e, problems)
	}
	if h := targets["home"]; h.Runtime == nil || h.Command != nil {
		t.Errorf("home = %+v, want the workspace", h)
	}
	if n := targets["notes"]; n.Runtime == nil || n.Runtime.Launch[0] != "vi" {
		t.Errorf("notes = %+v, want the tab of the workspace", n)
	}
	if c := targets["code"]; c.Command == nil || c.Command.Timeout != "30s" {
		t.Errorf("code = %+v, want it asked of the desktop, for as long as a window takes", c)
	}
	// The desktop would run the shared command in place of the project's own.
	if !strings.Contains(problems, "is in the project file") || strings.Contains(problems, "code") || strings.Contains(problems, "home") {
		t.Errorf("problems = %q, want the project's own command alone", problems)
	}
}

// An edit made on the surface that another desktop shows works on the file as it
// is written, and gives back the project as that surface runs it.
func TestAnEditFromAwaySeesWhatTheFileSays(t *testing.T) {
	loadAway(t)
	root := projectsRoot(t, awayConfig, map[string]string{"demo.toml": "path = \"/home/user/demo\"\n"})
	cfg, projects, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	text, err := config.ReadProject(projects[0].File, cfg.Inherited())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(text.Targets, func(target config.ProjectTarget) bool { return target.Target.Name == "web" })
	if i < 0 || text.Targets[i].Target.Command == nil || text.Targets[i].Target.Command.Run[0] != "open-page" {
		t.Errorf("the project screen shows %+v, want the command as the file has it", text.Targets)
	}
	p, err := config.SetProjectValue(projects[0].File, "git_url", "https://example.com/x.git", cfg.Inherited())
	if err != nil {
		t.Fatal(err)
	}
	if web, _ := p.Target("web"); web.Command == nil || web.Command.Run[0] != config.DesktopRun {
		t.Errorf("web after the edit = %+v, want it asked of the desktop still", web)
	}
}

// The shared targets an edit wrote are given back as this process runs them.
func TestAnEditOfTheSharedTargetsKeepsTheViewFromAway(t *testing.T) {
	loadAway(t)
	root := projectsRoot(t, awayConfig, map[string]string{"demo.toml": "path = \"/home/user/demo\"\n"})
	cfg, _, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(cfg.Targets, func(target map[string]any) bool { return target["name"] == "diff" })
	written, err := config.RemoveTarget(root, i, cfg.Targets)
	if err != nil {
		t.Fatal(err)
	}
	if web, _ := written.Projects[0].Target("web"); web.Command == nil || web.Command.Run[0] != config.DesktopRun {
		t.Errorf("web after the edit = %+v, want it asked of the desktop still", web)
	}
}

// A target refused only for a desktop elsewhere is refused on the screens too,
// which that desktop shows: the project's own command, and a shared remote part.
func TestARefusalFromAwayReachesTheScreens(t *testing.T) {
	const cfg = sharedConfig + "\n[[target]]\nname = \"far\"\n  [target.remote.runtime]\n  launch = [\"sh\"]\n"
	root := projectsRoot(t, cfg, map[string]string{"demo.toml": "path = \"/tmp/demo\"\n\n[[target]]\nname = \"mine\"\n  [target.command]\n  run = [\"true\"]\n"})
	config.WorkForDesktop()
	t.Cleanup(config.WorkForThisMachine)
	c, projects, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	text, err := config.ReadProject(config.ProjectFile(root, "demo"), c.Inherited())
	if err != nil {
		t.Fatal(err)
	}
	for _, pt := range text.Targets {
		if refused := pt.Refused != nil; refused != (pt.Target.Name == "mine") {
			t.Errorf("%s: refused = %v, want mine alone refused", pt.Target.Name, pt.Refused)
		}
	}
	refused := config.SharedRefusals(projects, c.Targets, c.Inherited())
	if n := len(refused); refused[n-1] == nil || refused[0] != nil {
		t.Errorf("shared refusals = %v, want far, the last, alone", refused)
	}
}
