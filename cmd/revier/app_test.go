package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// press is one keypress process: an app over the state as it is on disk, as
// a desktop binding starts one, running goTarget once.
func press(t *testing.T, c *core.Core, p core.Project, root string, name revier.TargetName) revier.TargetRef {
	t.Helper()
	st, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	a := withState(t, &app{cfg: &config.Config{}, projects: []core.Project{p}, stateRoot: root, core: c}, st)
	ref, _, err := a.goTarget(context.Background(), p, name)
	if err != nil {
		t.Fatalf("goTarget %s: %v", name, err)
	}
	return ref
}

// The press that toggles back goes home, and pins home. Pinned to diff, the
// home window would be where the diff key lands from then on: every later
// press would find home through the binding and toggle back to it again.
func TestAToggleBackPinsHomeNotThePressedTarget(t *testing.T) {
	rt := hosttest.NewRuntime("hc")
	homeRef := rt.Add("home", "")
	diffRef := rt.Add("diff", "")
	c := &core.Core{Runtime: rt, View: rt}
	p, root := demoProject(t), t.TempDir()

	rt.SetFocus(diffRef)
	if got := press(t, c, p, root, "diff"); got != homeRef {
		t.Fatalf("second press = %v, want home %v", got, homeRef)
	}
	if got := press(t, c, p, root, "diff"); got != diffRef {
		t.Errorf("third press = %v, want diff %v: the key must still reach its target", got, diffRef)
	}
}

// A window the launch made and could not focus is pinned with the failure, so
// the next press raises it instead of launching a second.
func TestAWindowThatCouldNotBeFocusedIsStillPinned(t *testing.T) {
	wm := hosttest.New("gnome")
	wm.FocusErr = errors.New("no such window")
	c := &core.Core{Runtime: hosttest.NewRuntime("hc"), Window: wm}
	p, root := demoProject(t), t.TempDir()
	st, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	a := withState(t, &app{cfg: &config.Config{}, projects: []core.Project{p}, stateRoot: root, core: c}, st)

	if _, _, err := a.goTarget(context.Background(), p, "editor"); !errors.Is(err, wm.FocusErr) {
		t.Fatalf("err = %v, want the focus failure", err)
	}
	got, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got.Bound["demo"]["editor"].IsZero() {
		t.Errorf("bound = %v, want the launched editor pinned", got.Bound)
	}
}

// A press while the target's launch is still coming up reports it rather than
// launching a second copy - also when state still holds a binding from a
// window of that target that has since closed, which is what made this
// launch necessary.
func TestASecondPressDuringALaunchReportsItComingUp(t *testing.T) {
	wm := hosttest.NewLateWindows("gnome")
	c := &core.Core{Runtime: hosttest.NewRuntime("hc"), Window: wm}
	p, root := demoProject(t), t.TempDir()
	st := &state.State{Launch: &state.Launch{Project: "demo", Target: "editor", At: time.Now().Add(-3 * time.Second)}}
	st.Bind("demo", "editor", revier.TargetRef{Host: "gnome", ID: "99"}) // a window closed since
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}

	if ref := press(t, c, p, root, "editor"); !ref.IsZero() {
		t.Errorf("ref = %v, want none: the target is still coming up", ref)
	}
	if len(wm.Opened) != 0 {
		t.Errorf("the editor was launched %d more times, want none", len(wm.Opened))
	}
}

// `revier list` drops refs to windows that are gone, and the drop reaches the
// file: the state saved is the state pruned, not a fresh copy from disk.
func TestListSavesItsPrune(t *testing.T) {
	wm := hosttest.New("gnome")
	c := &core.Core{Runtime: hosttest.NewRuntime("hc"), Window: wm}
	p, root := demoProject(t), t.TempDir()
	gone := revier.TargetRef{Host: "gnome", ID: "99"}
	st := &state.State{}
	st.Attach("demo", gone)
	st.Bind("demo", "editor", gone)
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
	loaded, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	a := withState(t, &app{cfg: &config.Config{}, projects: []core.Project{p}, stateRoot: root, core: c}, loaded)

	// The listing itself is not what is under test.
	output(t, a, func() error { return cmdList(context.Background(), a, []string{"--json"}) })
	got, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Attached) != 0 || len(got.Bound) != 0 {
		t.Errorf("state on disk = attached %v, bound %v; want both pruned", got.Attached, got.Bound)
	}
}

// `revier list --json` carries what was attached to a project, marked so, as
// the TUI lists it under the project.
func TestListJSONCarriesAttachments(t *testing.T) {
	wm := hosttest.New("gnome")
	stray := wm.Add("Pull requests", "chromium")
	c := &core.Core{Runtime: hosttest.NewRuntime("hc"), Window: wm}
	p, root := demoProject(t), t.TempDir()
	st := &state.State{}
	st.Attach("demo", stray)
	a := withState(t, &app{cfg: &config.Config{}, projects: []core.Project{p}, stateRoot: root, core: c}, st)

	out := output(t, a, func() error { return cmdList(context.Background(), a, []string{"--json"}) })
	var views []revier.ProjectView
	if err := json.Unmarshal([]byte(out), &views); err != nil {
		t.Fatal(err)
	}
	var attached []revier.TargetView
	for _, tv := range views[0].Targets {
		if tv.Attached {
			attached = append(attached, tv)
		}
	}
	if len(attached) != 1 || attached[0].Ref != stray {
		t.Errorf("attached targets = %+v, want the stray window %v", attached, stray)
	}
}

// On a machine with no hc every command that needs it fails with the one error
// that says what is missing and where to get it. A listing degrades, and so does
// the surface, which opens over the same app and shows the same error: the files
// are still there to read.
func TestWithNoHcACommandSaysWhereToGetItAndAListingStands(t *testing.T) {
	testenv.NoTools(t)
	root := configRoot(t, "[hosts]\nview = [\"none\"]\nwindow = [\"none\"]\n", map[string]string{"demo.toml": soundAt(t.TempDir())})
	t.Setenv("REVIER_STATE_HOME", filepath.Join(root, "state"))
	const missing = "hc is not installed: herdr-core not found on PATH; install hc " + hc.Version + " from https://github.com/herdrdev/herdr-core"

	// What a surface saw last is newer than the save, and with no hc nothing says
	// whether it was lost.
	held := []session.Project{{Name: "demo", Targets: []session.Target{{Name: "home"}}}}
	at := time.Date(2026, 10, 16, 22, 0, 0, 0, time.UTC)
	saved, _, err := session.Save(filepath.Join(root, "state"), session.Session{Reason: session.ReasonShutdown, At: at, Projects: held})
	if err != nil {
		t.Fatal(err)
	}
	if err := session.SaveSeen(filepath.Join(root, "state"), session.Session{At: at.Add(time.Hour), Projects: held}); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())

	for _, args := range [][]string{
		{"open", "demo"},
		{"open", "demo", "--attach"},
		{"go", "home", "-p", "demo"},
		{"agent", "new", "-p", "demo:home"},
		{"agent", "focus", "demo"},
		{"agent", "prompt", "demo", "hello"},
		{"shell", "new", "-p", "demo"},
		{"tab", "close", "--panel", "t1"},
		{"panel", "close", "--panel", "t1"},
		{"session", "save"},
		{"shutdown"},
		{"pause"},
		{"session", "restore"},
		{"session", "restore", "-n"},
		{"session", "restore", saved.ID},
		{"session", "restore", saved.ID, "-n"},
		{"session", "list"},
		{"open", "fresh"},
	} {
		if err := run(io.Discard, args); err == nil || strings.Count(err.Error(), missing) != 1 {
			t.Errorf("revier %s: err = %v, want %q once", strings.Join(args, " "), err, missing)
		}
	}

	if _, err := os.Stat(config.ProjectFile(root, "fresh")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file of the project that did not open: %v, want none written", err)
	}

	var out strings.Builder
	if err := run(&out, []string{"status", "-p", "demo"}); err != nil || !strings.Contains(out.String(), "runtime   - ("+missing+")") {
		t.Errorf("status = %v, printed %q; want no runtime, and %q", err, out.String(), missing)
	}

	out.Reset()
	said, err := stderrOf(t, func() error { return run(&out, []string{"list"}) })
	if err != nil || !strings.Contains(out.String(), "demo") || strings.Count(said, missing) != 1 {
		t.Errorf("list = %v, printed %q and said %q; want demo listed and %q once", err, out.String(), said, missing)
	}

	a, err := newApp(t.Context(), io.Discard)
	if err != nil {
		t.Fatalf("newApp = %v, want the surface to open", err)
	}
	if err := a.core.SurveyDeclared(t.Context(), a.projects).HostErr(); err == nil || strings.Count(err.Error(), missing) != 1 {
		t.Errorf("the surface's survey failed with %v, want %q", err, missing)
	}
}
