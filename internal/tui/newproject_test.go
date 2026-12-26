package tui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
)

// What the new-project screen says Enter does is what Enter does, and its rows
// answer the pointer as the rows of every other screen.

// A config.toml that makes no new project is said as soon as the field holds
// what Enter would take, with the file to repair: no other path or name helps.
// Once it is mended, the same field is taken.
func TestTheNewScreenNamesConfigTomlWhenItMakesNoProject(t *testing.T) {
	testenv.NoTools(t)
	home, agent, _ := strings.Cut(sharedTargets, "\n[[target]]\nname = \"editor\"")
	_, agent, _ = strings.Cut(agent, "\n[[target]]\n")
	agent = "\n[[target]]\n" + agent
	m, file, _ := projectSurfaceOver(t, home, demoProject+"  [target.command]\n  run = [\"x\"]\n"+agent, hosttest.NewRuntime("rt"))
	m = step(resize(m, 100, 30), "alt+n")
	for _, typed := range []string{filepath.Join(t.TempDir(), "zz"), "zz", "https://example.com/owner/zz.git"} {
		m = typeInto(clearField(m), typed)
		for range 2 {
			s := oneLine(m)
			if !strings.Contains(s, `config.toml's target "home" lists the tab "agent", which config.toml does not declare`) ||
				!strings.Contains(s, "Enter writes nothing until config.toml changes") {
				t.Errorf("%s: the screen does not name config.toml:\n%s", typed, screen(m))
			}
			m, _ = press(m, "enter")
		}
		if f := footer(m); strings.Contains(f, "enter") {
			t.Errorf("%s: footer = %q, want no enter", typed, f)
		}
	}
	root := filepath.Dir(filepath.Dir(file))
	m = typeInto(rewritten(t, m, root, home+agent), "x")
	if s := oneLine(m); strings.Contains(s, "writes nothing") || !strings.Contains(footer(m), "enter") {
		t.Errorf("the screen still refuses once config.toml is mended:\n%s", screen(m))
	}
}

// The screen promises a file only where Enter writes one: a path that is no
// full path, that is a file or whose name is no project name is refused before
// Enter, with the reason, and Enter gives the same one.
func TestTheNewScreenPromisesOnlyWhatEnterDoes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "passwd")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for typed, reason := range map[string]string{
		"~root/x":     "~root/x is not a full path",
		file:          "passwd is not a folder",
		file + "/sub": "not a directory",
		"/":           `project name "/" contains`,
	} {
		m := typeInto(newScreen(t, 1, 100), typed)
		if s := oneLine(m); !strings.Contains(s, reason) || !strings.Contains(s, "Enter writes nothing until the field changes") {
			t.Errorf("%s: the screen does not refuse it with %q:\n%s", typed, reason, screen(m))
		}
		if f := footer(m); strings.Contains(f, "enter") {
			t.Errorf("%s: footer = %q, want no enter", typed, f)
		}
		m, _ = press(m, "enter")
		if f := footer(m); !strings.Contains(f, reason) {
			t.Errorf("%s: Enter says %q, want %q", typed, f, reason)
		}
	}
	for _, typed := range []string{t.TempDir(), filepath.Join(t.TempDir(), "new")} {
		m := typeInto(newScreen(t, 1, 100), typed)
		if s := screen(m); !strings.Contains(s, "Enter writes") || strings.Contains(s, "nothing") || !strings.Contains(footer(m), "enter") {
			t.Errorf("%s: the screen does not promise its file:\n%s", typed, s)
		}
	}
}
