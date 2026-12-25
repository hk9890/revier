package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// failingOpenRuntime is a runtime whose every Open fails with err.
type failingOpenRuntime struct {
	*hosttest.FakeRuntime
	err error
}

func (r failingOpenRuntime) Open(context.Context, revier.Realization) (revier.TargetRef, error) {
	return revier.TargetRef{}, r.err
}

// An open that fails after it created the project keeps the file and names
// it, and the cause stays readable for the exit status. A project that was
// already there gets no such words: this call did not create it.
func TestAFailedOpenNamesTheFileOnlyWhenItCreatedIt(t *testing.T) {
	testenv.NoTools(t)
	root := configRoot(t, "", nil)
	t.Chdir(t.TempDir())
	cause := errors.New("the panel did not start")
	rt := failingOpenRuntime{FakeRuntime: hosttest.NewRuntime("hc"), err: cause}
	a := withState(t, &app{out: io.Discard, cfg: &config.Config{}, cfgRoot: root, stateRoot: t.TempDir(), core: &core.Core{Runtime: rt, View: rt}}, &state.State{})

	err := cmdOpen(t.Context(), a, []string{"typo-name"})
	file := filepath.Join(config.ProjectsDir(root), "typo-name.toml")
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), "stays") {
		t.Fatalf("err = %v, want the cause, the file %s and that it stays", err, file)
	}
	if _, statErr := os.Stat(file); statErr != nil {
		t.Errorf("the project file is gone: %v", statErr)
	}

	err = cmdOpen(t.Context(), a, []string{"typo-name"})
	if !errors.Is(err, cause) || strings.Contains(err.Error(), "stays") {
		t.Errorf("second open: err = %v, want the cause alone", err)
	}
}

// A name of the form <project>@<host> asks for a project of another machine,
// so an open makes no project of it here and says how to reach that one. A
// project file that has such a name opens as any other.
func TestOpenCreatesNoProjectNamedForAnotherMachine(t *testing.T) {
	testenv.NoTools(t)
	root := configRoot(t, "", map[string]string{"near@desk.toml": fmt.Sprintf(eachProjectTOML, t.TempDir())})
	t.Chdir(t.TempDir())
	cfg, projects, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	rt := hosttest.NewRuntime("hc")
	a := withState(t, &app{out: io.Discard, cfg: cfg, cfgRoot: root, projects: projects, stateRoot: t.TempDir(), core: &core.Core{Runtime: rt, View: rt}}, &state.State{})

	err = cmdOpen(t.Context(), a, []string{"far@buildbox"})
	if err == nil || !strings.Contains(err.Error(), "revier --on buildbox open far") {
		t.Errorf("open far@buildbox: err = %v, want the command that opens it there", err)
	}
	if _, err := os.Stat(config.ProjectFile(root, "far@buildbox")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the project file: %v, want none created", err)
	}
	if len(rt.Opened) != 0 {
		t.Errorf("opened %v, want nothing", rt.Opened)
	}

	if err := cmdOpen(t.Context(), a, []string{"near@desk"}); err != nil {
		t.Fatalf("open near@desk: %v", err)
	}
	if len(rt.Opened) != 1 {
		t.Errorf("opened %v, want the workspace of near@desk", rt.Opened)
	}
}

// openAttach runs `revier open demo --attach` against rt, with the exec
// recorded instead of done, and returns the argv exec'd.
func openAttach(t *testing.T, rt *hosttest.FakeRuntime) []string {
	t.Helper()
	rt.Add("home", "")
	a := withState(t, &app{cfg: &config.Config{}, projects: []core.Project{demoProject(t)}, stateRoot: t.TempDir(), core: &core.Core{Runtime: rt, View: rt}}, &state.State{})
	var execd []string
	saved := execve
	execve = func(_ string, argv, _ []string) error {
		execd = argv
		return nil
	}
	t.Cleanup(func() { execve = saved })
	output(t, a, func() error { return cmdOpen(context.Background(), a, []string{"demo", "--attach"}) })
	return execd
}

// The terminal becomes the runtime's attach.
func TestOpenAttachExecsTheAttach(t *testing.T) {
	argv := []string{"sh", "-c", "attach"}
	rt := hosttest.NewRuntime("hc")
	rt.Attach = argv
	if execd := openAttach(t, rt); !slices.Equal(execd, argv) {
		t.Errorf("exec'd %q, want %q", execd, argv)
	}
}

// An empty name is a name given, so it is refused: resolved as no name, it
// would open the project last focused, which the caller never named.
func TestOpenRefusesAnEmptyName(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	a := withState(t, &app{cfg: &config.Config{}, projects: []core.Project{demoProject(t)}, stateRoot: t.TempDir(), core: &core.Core{Runtime: rt, View: rt}}, &state.State{Current: "demo"})
	err := cmdOpen(t.Context(), a, []string{""})
	if err == nil || err.Error() != "the project name is empty" {
		t.Errorf("err = %v, want the project name is empty", err)
	}
	if len(rt.Opened) != 0 {
		t.Errorf("opened %v, want nothing", rt.Opened)
	}
}

// A command names the instance it landed on by its host and id apart: an hc id
// holds a slash, and one more between the two read as one path.
func TestDescribeSetsTheHostApartFromItsID(t *testing.T) {
	ref := revier.TargetRef{Host: "hc", ID: "290492ec/0a1b2c3d", Title: "session:teacher"}
	if got, want := describe(ref), "session:teacher (hc 290492ec/0a1b2c3d)"; got != want {
		t.Errorf("describe = %q, want %q", got, want)
	}
}
