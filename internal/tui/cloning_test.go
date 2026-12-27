package tui_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
)

// Nothing starts in the folder of a project whose clone runs, whichever way it
// is asked for: git fills that folder, and a target would start in a checkout
// that is half there. The footer says why.
func TestNothingStartsInTheFolderACloneFills(t *testing.T) {
	presses := map[string]func(t *testing.T, root string) (*hosttest.FakeRuntime, *hosttest.Fake, tui.Model){
		"a target key": func(t *testing.T, root string) (*hosttest.FakeRuntime, *hosttest.Fake, tui.Model) {
			rt, wm, m := cloningWorld(t, root)
			m, cmd := send(m, tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl | tea.ModShift})
			runAll(cmd)
			return rt, wm, m
		},
		"a double click on a target row": func(t *testing.T, root string) (*hosttest.FakeRuntime, *hosttest.Fake, tui.Model) {
			rt, wm, m := cloningWorld(t, root)
			x, y := paneCell(t, m, "editor")
			m, cmd := clickCell(m, x, y)
			runAll(cmd)
			m, cmd = clickCell(m, x, y)
			runAll(cmd)
			return rt, wm, m
		},
		"a restore": func(t *testing.T, root string) (*hosttest.FakeRuntime, *hosttest.Fake, tui.Model) {
			saved(t, root, "work", 10, homeOf("cloneable"))
			rt, wm, m := cloningWorld(t, root)
			m, _ = press(m, "alt+s")
			m, cmd := press(m, "enter")
			if cmd != nil {
				t.Error("Enter on the session returned a command, want the restore refused")
			}
			return rt, wm, m
		},
	}
	for what, ask := range presses {
		t.Run(what, func(t *testing.T) {
			rt, wm, m := ask(t, emptyState(t))
			if len(rt.Opened) != 0 || len(wm.Opened) != 0 {
				t.Errorf("runtime opened %v, window host opened %v during the clone, want nothing", rt.Opened, wm.Opened)
			}
			if foot := footer(m); !strings.Contains(foot, "cloneable is still cloning") {
				t.Errorf("footer = %q, want the press refused for the clone", foot)
			}
		})
	}
}

// The file of a project whose clone runs keeps its place and its path: a
// delete, a rename or a new path would leave git filling a folder that no
// project file names. The footer says why.
func TestTheFileOfACloningProjectStaysAsItIs(t *testing.T) {
	edits := map[string]func(m tui.Model) tui.Model{
		"a delete": func(m tui.Model) tui.Model {
			m, _ = press(m, "alt+delete")
			return m
		},
		"a rename": func(m tui.Model) tui.Model {
			m, _ = press(m, "alt+e")
			m, _ = press(m, "enter")
			m = typeInto(clearField(m), "renamed")
			m, _ = press(m, "enter")
			return m
		},
		"a new path": func(m tui.Model) tui.Model {
			m, _ = press(m, "alt+e")
			m = downs(m, 1)
			m, _ = press(m, "enter")
			m = typeInto(clearField(m), "/srv/elsewhere")
			m, _ = press(m, "enter")
			return m
		},
	}
	for what, edit := range edits {
		t.Run(what, func(t *testing.T) {
			testenv.NoTools(t)
			path := filepath.Join(t.TempDir(), "cloneable")
			projects, dir := onDisk(t, []string{"cloneable"}, map[string]string{"cloneable": path},
				map[string]string{"cloneable": "/srv/git/a.git"})
			file := filepath.Join(dir, "cloneable.toml")
			before := fileText(t, file)
			rt := hosttest.NewRuntime("rt")
			m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t)), 150, 30)
			m, _ = press(m, "enter")

			m = edit(m)
			if foot := footer(m); !strings.Contains(foot, "cloneable is still cloning") {
				t.Errorf("footer = %q, want the change refused for the clone", foot)
			}
			if _, err := os.Stat(file); err != nil {
				t.Fatalf("project file: %v, want it where it was", err)
			}
			if got := fileText(t, file); got != before {
				t.Errorf("project file =\n%s\nwant it as it was:\n%s", got, before)
			}
		})
	}
}

// A del that cancelled a clone git had already finished leaves the clone
// done and opens nothing: the user asked for nothing to open. The footer
// says the clone is done, and Enter opens it.
func TestACloneCancelledAfterGitWasDoneOpensNothing(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	for i := range projects {
		projects[i].Path = t.TempDir()
	}
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m, cmd := m.ClonedAfterCancel(projects[0], nil)
	runAll(cmd)
	if len(rt.Opened) != 0 || len(wm.Opened) != 0 {
		t.Errorf("runtime opened %v, window host opened %v after a cancelled clone, want nothing", rt.Opened, wm.Opened)
	}
	if foot := footer(m); !strings.Contains(foot, "project-00 is cloned; Enter opens it") {
		t.Errorf("footer = %q, want the clone said done", foot)
	}
}

// While a clone runs the pane's status says so, before and after a survey finds
// the folder git made: "stopped" says that Enter opens the project, and Enter is
// refused. Once the cancelled clone took its folder away, the directory is
// missing again.
func TestThePaneSaysThatAProjectIsCloning(t *testing.T) {
	status := func(m tui.Model) string {
		for _, line := range strings.Split(pane(m), "\n") {
			if rest, ok := strings.CutPrefix(line, "Status"); ok {
				return strings.TrimSpace(rest)
			}
		}
		return ""
	}
	testenv.NoTools(t)
	rt := hosttest.NewRuntime("rt")
	path := filepath.Join(t.TempDir(), "cloneable")
	projects, _ := onDisk(t, []string{"cloneable"}, map[string]string{"cloneable": path}, map[string]string{"cloneable": "/srv/git/a.git"})
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t)), 150, 30)
	m, clone := press(m, "enter")
	if got := status(m); got != "cloning" {
		t.Errorf("status = %q as the clone starts, want cloning", got)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	m = survey(m)
	if got := status(m); got != "cloning" {
		t.Errorf("status = %q once a survey found the folder, want cloning", got)
	}
	if got := status(silence(m, rt)); got != "cloning" {
		t.Errorf("status = %q while the runtime does not answer, want cloning", got)
	}
	m, _ = press(m, "delete")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	m, _ = deliver(m, clone)
	if got := status(survey(m)); got != "not available" {
		t.Errorf("status = %q after the clone is cancelled, want not available", got)
	}
}

// A target in a checkout that another revier still clones opens nothing, and
// the footer says that this clone is why.
func TestAnotherReviersCloneIsNamedInTheFooter(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	projects[0].Path = t.TempDir()
	c.Ledger = &hosttest.FakeLedger{Filling: projects[0].Path}
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m = downs(m, 1)
	wantSelected(t, m, "project-00", "it is the one that is cloned")

	m, cmd := press(m, "enter")
	m = run(m, cmd)
	if len(rt.Opened) != 0 || len(wm.Opened) != 0 {
		t.Errorf("runtime opened %v, window host opened %v, want nothing", rt.Opened, wm.Opened)
	}
	if f := footer(m); !strings.Contains(f, "project-00: another revier is still cloning") {
		t.Errorf("footer = %q, want the clone named", f)
	}
	// The refusal stands over a survey, and a second press gives it again.
	m, cmd = press(survey(m), "enter")
	m = run(m, cmd)
	if f := footer(m); !strings.Contains(f, "project-00: another revier is still cloning") {
		t.Errorf("footer = %q after a second Enter, want the clone named", f)
	}
}

// While a clone runs, the mark of its project's row is the spinner, which
// moves with no agent at work, also through a survey that fails, a resize and
// del. The end of the clone, however it ends, gives the mark back.
func TestTheRowOfACloneSpins(t *testing.T) {
	stopped := theme.Default().Glyphs.Stopped
	row := func(m tui.Model) string { return rows(m)[0] }
	_, _, m := cloningWorld(t, emptyState(t))
	rt := m.Core().Runtime.(*hosttest.FakeRuntime)
	project := m.Projects()[0]

	cancelled, _ := press(m, "delete")
	for state, m := range map[string]tui.Model{
		"as it runs": m, "while the runtime does not answer": silence(m, rt), "after a survey that answers again": survey(silence(m, rt)),
		"in a narrow terminal": resize(m, 60, 20), "while git cleans up": cancelled,
	} {
		if strings.Contains(row(m), stopped) {
			t.Errorf("%s: row = %q, want no stopped mark", state, row(m))
		}
		turned, next := update(m, tui.Spin())
		if row(turned) == row(m) || next == nil {
			t.Errorf("%s: row = %q after a spin, next spin %v; want the mark turned and the spinner kept", state, row(turned), next != nil)
		}
	}

	failed, _ := m.Cloned(project, errors.New("boom"))
	ended, _ := m.ClonedAfterCancel(project, errors.New("killed"))
	for how, m := range map[string]tui.Model{"failed": failed, "was cancelled": ended} {
		if !strings.Contains(row(m), stopped) {
			t.Errorf("row = %q once the clone %s, want the stopped mark", row(m), how)
		}
		if _, next := update(m, tui.Spin()); next != nil {
			t.Errorf("the spinner goes on once the clone %s", how)
		}
	}
}

// The spinner starts with the clone, and not with the next survey that finds an
// agent at work.
func TestTheSpinnerStartsWithTheClone(t *testing.T) {
	testenv.NoTools(t)
	projects, _ := onDisk(t, []string{"cloneable"}, map[string]string{"cloneable": filepath.Join(t.TempDir(), "gone")}, map[string]string{"cloneable": "/srv/git/a.git"})
	rt := hosttest.NewRuntime("rt")
	m := refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t))
	_, clone := press(m, "enter")
	spins := 0
	each(clone, func(msg tea.Msg) {
		if msg == tui.Spin() {
			spins++
		}
	})
	if spins != 1 {
		t.Errorf("Enter on a project to clone started %d spinners, want 1", spins)
	}
}
