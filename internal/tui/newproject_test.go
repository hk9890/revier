package tui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/tui"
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

// newScreenAt is the new-project screen of a width by height terminal over one
// project at each of paths, with typed in the field.
func newScreenAt(t *testing.T, typed string, width, height int, paths ...string) tui.Model {
	t.Helper()
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	testenv.NoTools(t)
	_, _, c, projects := world(t, len(paths))
	for i := range projects {
		projects[i].Path = paths[i]
	}
	inFiles(projects)
	m := resize(refreshed(t, c, projects, emptyState(t)), width, height)
	return typeInto(step(m, "alt+n"), typed)
}

// folderStep is that screen on its folder step for name, with a project in
// each of parents.
func folderStep(t *testing.T, name string, width, height int, parents ...string) tui.Model {
	t.Helper()
	paths := make([]string, len(parents))
	for i, parent := range parents {
		paths[i] = filepath.Join(parent, fmt.Sprintf("project-%02d", i))
	}
	return step(newScreenAt(t, name, width, height, paths...), "enter")
}

// folderRows is the rows of the folder step: what stands between the blank
// line under its text and the one after them.
func folderRows(m tui.Model) []string {
	var out []string
	_, listed, _ := strings.Cut(strings.Join(rows(m), "\n"), "\n\n")
	for _, line := range strings.Split(listed, "\n") {
		if line == "" {
			break
		}
		out = append(out, strings.TrimLeft(line, " ▌"))
	}
	return out
}

// The rows of the folder step differ in the folder chosen, so a name too long
// for them is cut and not the folder: no two rows read the same, also where the
// folders are too long themselves. A row that fits is whole.
func TestTheFolderRowsShowWhereEachGoes(t *testing.T) {
	name := "some-repository-" + strings.Repeat("name-", 6) + "end!"
	for _, parents := range [][]string{
		{"/srv/work/dev", "/srv/work/other"},
		{"/srv/a-long-folder-for-work/dev-and-more-things/checkouts", "/srv/a-long-folder-for-home/dev-and-more-things/checkouts"},
	} {
		for _, width := range []int{40, 60, 80} {
			m := folderStep(t, name, width, 40, parents...)
			got := folderRows(m)
			seen := map[string]bool{}
			for _, row := range got {
				seen[row] = true
				if !strings.Contains(row, "/some-re") {
					t.Errorf("at %d, row %q does not say what goes in the folder", width, row)
				}
			}
			if len(got) != 3 || len(seen) != 3 {
				t.Errorf("at %d, rows = %q, want one for each folder, all different:\n%s", width, got, screen(m))
			}
			fits(t, m, width)
		}
	}
	got := folderRows(folderStep(t, name, 60, 40, "/srv/work/dev", "/srv/work/other"))
	if len(got) != 3 || !strings.HasPrefix(got[0], "/srv/work/dev/some-") || !strings.HasPrefix(got[1], "/srv/work/other/some-") {
		t.Errorf("rows = %q, want each folder whole", got)
	}
	got = folderRows(folderStep(t, name, 120, 40, "/srv/work/dev", "/srv/work/other"))
	if len(got) != 3 || got[0] != "/srv/work/dev/"+name || got[1] != "/srv/work/other/"+name || got[2] != "~/"+name {
		t.Errorf("rows = %q, want each path whole where it fits", got)
	}
}
