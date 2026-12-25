package config_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
)

// A file with a [remote] table was a link to a project on another machine. It
// is refused as one project, which stays listed with its tags and with what to
// do about it, and holds nothing that could act here: its path is a directory
// of that machine.
func TestAFileWithARemoteTableIsRefusedWhole(t *testing.T) {
	const rest = `
[tags]
type = "work"
[[agent]]
name = "mine"
command = ["mine"]
[[target]]
name = "home"
home = true
  [target.runtime]
  name = "home"
  match = { title = "^home$" }
  launch = ["sh"]
`
	for name, tc := range map[string]struct{ remote, want string }{
		"a host":         {"[remote]\nhost = \"buildbox\"\n", "`revier --on buildbox`"},
		"dotted keys":    {"remote.host = \"me@buildbox\"\n", "`revier --on me@buildbox`"},
		"an empty table": {"[remote]\n", "`revier --on <machine>`"},
		"a bad host":     {"[remote]\nhost = \"-oProxyCommand=x\"\n", "`revier --on <machine>`"},
		"no table":       {"remote = true\n", "`revier --on <machine>`"},
	} {
		t.Run(name, func(t *testing.T) {
			_, p := loadOne(t, sharedConfig, "path = \"/home/user/demo\"\ngit_url = \"https://example.com/demo.git\"\n"+tc.remote+rest)
			if p.Invalid == nil {
				t.Fatal("the project loaded, want it refused")
			}
			for _, want := range []string{"links are gone", "delete the file", "alt+r", tc.want} {
				if !strings.Contains(p.Invalid.Error(), want) {
					t.Errorf("Invalid = %v, want %q in it", p.Invalid, want)
				}
			}
			if p.Name != "demo" || p.File == "" || p.Tags["type"] != "work" {
				t.Errorf("project = %q in %q tagged %v, want it listed as the file says", p.Name, p.File, p.Tags)
			}
			if p.Path != "" || p.GitURL != "" || p.Remote != nil || len(p.Targets) != 0 || len(p.Agents) != 0 {
				t.Errorf("project = %+v, want nothing that acts here", p)
			}
		})
	}
}

// No writer changes a refused link, and none makes it a project: the file is
// there to be deleted.
func TestNoWriterTouchesARefusedLink(t *testing.T) {
	const body = "path = \"/srv/far\"\n" + link
	root := projectsRoot(t, "", map[string]string{"far.toml": body})
	file := config.ProjectFile(root, "far")
	_, read1 := config.ReadProject(file, config.Inherited{})
	_, set := config.SetProjectValue(file, "path", "/srv/near", config.Inherited{})
	_, renamed := config.Rename(root, "far", "near", config.Inherited{})
	for name, err := range map[string]error{"ReadProject": read1, "SetProjectValue": set, "Rename": renamed} {
		if err == nil || !strings.Contains(err.Error(), "links are gone") {
			t.Errorf("%s = %v, want the link refused", name, err)
		}
	}
	if got := read(t, file); got != body {
		t.Errorf("file =\n%s\nwant it unchanged", got)
	}
	if _, err := os.Stat(config.ProjectFile(root, "near")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the renamed file: %v, want none", err)
	}
}

// A remote part would never be read from a project file, so the target that
// writes one is refused, and costs itself alone (decisions/0085).
func TestAProjectFileWritesNoRemotePart(t *testing.T) {
	_, p := loadOne(t, "", valid+`
[[target]]
name = "pages"
  [target.remote.window]
  launch = ["code"]
  match = { class = "^Code$" }
`)
	if err := refusalOf(p, "pages"); err == nil || !strings.Contains(err.Error(), "[target.remote] goes in config.toml") {
		t.Errorf("err = %v, want [target.remote] refused in a project file", err)
	}
	if p.Invalid != nil || refusalOf(p, "home") != nil {
		t.Errorf("Invalid = %v, home refused = %v; want the project and its home whole", p.Invalid, refusalOf(p, "home"))
	}
}

// A project takes the local part of a shared target, and does not get one that
// has a remote part alone: it would have nothing to open.
func TestAProjectTakesTheLocalPartOfASharedTarget(t *testing.T) {
	_, p := loadOne(t, sharedConfig+`
[[target]]
name = "code"
  [target.window]
  launch = ["idea", "{{.Path}}"]
  match = { class = "^jetbrains-idea" }
  [target.remote.window]
  launch = ["code", "--remote", "ssh-remote+{{.Remote.Host}}", "{{.Path}}"]
  match = { class = "^Code$" }
[[target]]
name = "shell"
  [target.remote.runtime]
  name = "far"
  launch = ["ssh", "buildbox"]
  match = { title = "^far$" }
`, "path = \"/srv/near\"\n")
	if probs := config.Problems(p); len(probs) > 0 {
		t.Fatalf("Problems = %v, want none", probs)
	}
	if code := target(t, p, "code"); code.Window.Launch[0] != "idea" {
		t.Errorf("launch = %q, want the local part", code.Window.Launch)
	}
	if _, ok := p.Target("shell"); ok {
		t.Error("the project has a target with no local part")
	}
}

// [target.remote] holds a realization each and nothing else: nothing reads a
// key beside them, and a command is the target's own.
func TestARemoteTableHoldsOnlyRealizations(t *testing.T) {
	for body, want := range map[string]string{
		"  [target.remote]\n  name = \"renamed\"\n":    "[target.remote] holds a window and a runtime",
		"  [target.remote.command]\n  run = [\"x\"]\n": "[target.remote] holds no command",
	} {
		cfg, err := config.Read(writeConfig(t, `
[[target]]
name = "editor"
  [target.window]
  launch = ["idea"]
  match = { class = "^idea$" }
`+body))
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if len(cfg.Problems) != 1 || !strings.Contains(cfg.Problems[0].Error(), want) {
			t.Errorf("problems = %v, want %q", cfg.Problems, want)
		}
	}
}
