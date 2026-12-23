package config_test

import (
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
name = "web"
  [target.command]
  run = ["open-page", "{{.GitURL}}", "{{.Name}}"]
  timeout = "20s"

[[target]]
name = "tree"
  [target.command]
  run = ["open-tree", "{{.Path}}"]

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
	root := projectsRoot(t, awayConfig, map[string]string{"demo.toml": "path = \"/home/user/demo\"\ngit_url = \"https://example.com/demo.git\"\n"})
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
