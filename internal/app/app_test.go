// Layer L2: each use case against real files under a temporary root and a
// ledger in memory. No process is started and no surface is built. The origin
// a checkout records and the trust of its mise configuration need git and
// mise, and are layer L4's, in cmd/revier.
package app_test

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
	"time"

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// created is a configuration root with one project in it, for a directory
// that is there.
func created(t *testing.T, name revier.ProjectName) (root string, p core.Project) {
	t.Helper()
	testenv.NoTools(t)
	root = t.TempDir()
	p, err := app.CreateProject(t.Context(), root, &hosttest.FakeLedger{}, nil, name, t.TempDir(), "", io.Discard)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	return root, p
}

func TestCreateProjectNamesTheProjectAfterItsDirectory(t *testing.T) {
	testenv.NoTools(t)
	root := t.TempDir()
	dir := filepath.Join(t.TempDir(), "my project")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	p, err := app.CreateProject(t.Context(), root, &hosttest.FakeLedger{}, nil, "", dir, "", io.Discard)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if p.Name != "my_project" || p.Path != dir || p.File != config.ProjectFile(root, "my_project") {
		t.Errorf("project %q at %s in %s; want my_project at %s in its own file", p.Name, p.Path, p.File, dir)
	}
}

// A directory that is not there is the caller's to clone: the project records
// the repository it was given. One that is there records its own origin, and
// a directory that is no checkout has none.
func TestCreateProjectRecordsTheRepositoryOnlyOfAMissingDirectory(t *testing.T) {
	const url = "git@github.com:hk9890/demo.git"
	testenv.NoTools(t)
	root := t.TempDir()

	missing, err := app.CreateProject(t.Context(), root, &hosttest.FakeLedger{}, nil, "", filepath.Join(t.TempDir(), "demo"), url, io.Discard)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if missing.GitURL != url {
		t.Errorf("git_url = %q, want the repository given for a directory that is not there", missing.GitURL)
	}
	there, err := app.CreateProject(t.Context(), root, &hosttest.FakeLedger{}, []core.Project{missing}, "there", t.TempDir(), url, io.Discard)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if there.GitURL != "" {
		t.Errorf("git_url = %q, want none: the directory is there and has no origin", there.GitURL)
	}
}

func TestCreateProjectRefusesWhatCanCreateRefuses(t *testing.T) {
	root, p := created(t, "demo")

	_, err := app.CreateProject(t.Context(), root, &hosttest.FakeLedger{}, []core.Project{p}, "other", p.Path, "", io.Discard)
	if err == nil || !strings.Contains(err.Error(), `already project "demo"`) {
		t.Errorf("err = %v, want the directory refused as demo's", err)
	}
	if _, err := os.Stat(config.ProjectFile(root, "other")); !os.IsNotExist(err) {
		t.Errorf("project file: %v, want none written", err)
	}
}

func TestLinkProjectTakesTheProjectsNameWhenNoneIsGiven(t *testing.T) {
	root := t.TempDir()
	on := revier.Project{Name: "far", Path: "/srv/far"}

	p, err := app.LinkProject(root, &hosttest.FakeLedger{}, "", "buildbox", on)
	if err != nil {
		t.Fatalf("LinkProject: %v", err)
	}
	if p.Name != "far" || p.Remote == nil || p.Remote.Host != "buildbox" {
		t.Errorf("link = %+v, want far on buildbox", p.Project)
	}
	if _, err := app.LinkProject(root, &hosttest.FakeLedger{}, "far", "buildbox", on); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("err = %v, want the taken name refused", err)
	}
	named, err := app.LinkProject(root, &hosttest.FakeLedger{}, "build", "buildbox", on)
	if err != nil || named.Name != "build" {
		t.Errorf("LinkProject = %q, %v; want a second link under the name given", named.Name, err)
	}
}

// The state record has each create, link, rename and delete, a refused one
// with why.
func TestCreateLinkRenameDeleteAreRecorded(t *testing.T) {
	testenv.NoTools(t)
	root := t.TempDir()
	l := &hosttest.FakeLedger{}
	dir := t.TempDir()
	p, err := app.CreateProject(t.Context(), root, l, nil, "demo", dir, "", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateProject(t.Context(), root, l, []core.Project{p}, "other", dir, "", io.Discard); err == nil {
		t.Fatal("a second project for one directory was not refused")
	}
	if _, err := app.LinkProject(root, l, "far", "buildbox", revier.Project{Name: "far", Path: "/srv/far"}); err != nil {
		t.Fatal(err)
	}
	renamed, err := renameIdle(l, root, t.TempDir(), "demo", "dm")
	if err != nil {
		t.Fatal(err)
	}
	editor := revier.TargetRef{Host: "gnome", ID: "7"}
	l.Update(func(st *state.State) bool { st.Landed("dm", "editor", editor); st.Attach("dm", editor); return true })
	if err := app.DeleteProject(l, renamed); err != nil {
		t.Fatal(err)
	}
	// The editor window the delete left open is no binding or attachment of
	// a project made later under the same name (decisions/0214).
	if st := l.State(); st.Bound["dm"] != nil || st.Attached["dm"] != nil {
		t.Errorf("state after the delete = bound %v, attached %v; want nothing of dm", st.Bound, st.Attached)
	}
	if _, err := os.Stat(renamed.File); !os.IsNotExist(err) {
		t.Errorf("project file: %v, want it removed", err)
	}

	var got []string
	for _, n := range l.Notes {
		got = append(got, strings.TrimSpace(fmt.Sprintf("%s %s %s %s", n.Kind, n.Project, n.From, n.Machine)))
	}
	want := []string{"project created demo", "project created other", "project linked far  buildbox", "project renamed dm demo", "project deleted dm"}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
	if l.Notes[0].Err != "" || !strings.Contains(l.Notes[1].Err, `already project "demo"`) {
		t.Errorf("errors = %q, %q; want the refused create's alone", l.Notes[0].Err, l.Notes[1].Err)
	}
}

// A rename moves the project in the file, in the state and in every saved
// session.
func TestRenameProjectMovesTheNameInAllThreeStores(t *testing.T) {
	root, _ := created(t, "revier")
	stateRoot := t.TempDir()
	ref := revier.TargetRef{Host: "rt", ID: "1"}
	l := &hosttest.FakeLedger{Stored: state.State{Current: "revier", Bound: map[revier.ProjectName]map[revier.TargetName]revier.TargetRef{"revier": {"home": ref}}}}
	saved := session.Session{Name: "before", At: time.Date(2026, 9, 12, 14, 0, 0, 0, time.UTC), Current: "revier", Projects: []session.Project{{Name: "revier"}}}
	if _, _, err := session.Save(stateRoot, saved); err != nil {
		t.Fatal(err)
	}

	p, err := renameIdle(l, root, stateRoot, "revier", "rv")
	if err != nil {
		t.Fatalf("RenameProject: %v", err)
	}
	if p.Name != "rv" || p.File != config.ProjectFile(root, "rv") {
		t.Errorf("project %q in %s, want rv in its own file", p.Name, p.File)
	}
	if l.Stored.Current != "rv" || l.Stored.Bound["rv"]["home"] != ref || len(l.Stored.Bound["revier"]) != 0 {
		t.Errorf("state = %+v, want the current project and the binding under rv", l.Stored)
	}
	if got, err := session.Load(stateRoot, "before"); err != nil || got.Current != "rv" || got.Projects[0].Name != "rv" {
		t.Errorf("session = %+v, %v; want rv", got, err)
	}
}

// The saved sessions cannot fail a rename: the file and the state are moved,
// and the project comes back renamed.
func TestRenameProjectIsDoneWhenTheSessionStoreFails(t *testing.T) {
	root, _ := created(t, "revier")
	stateRoot := t.TempDir()
	// A file where the directory of the sessions belongs: it cannot be listed.
	if err := os.WriteFile(session.Dir(stateRoot), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := session.Rename(stateRoot, "revier", "rv"); err == nil {
		t.Fatal("the session store did not fail; the test proves nothing")
	}
	l := &hosttest.FakeLedger{Stored: state.State{Current: "revier"}}

	p, err := renameIdle(l, root, stateRoot, "revier", "rv")
	if err != nil {
		t.Fatalf("RenameProject: %v", err)
	}
	if p.Name != "rv" {
		t.Errorf("project = %q, want rv", p.Name)
	}
	if _, err := os.Stat(config.ProjectFile(root, "revier")); !os.IsNotExist(err) {
		t.Errorf("old file: %v, want it gone", err)
	}
	if _, err := os.Stat(config.ProjectFile(root, "rv")); err != nil {
		t.Errorf("new file: %v", err)
	}
	if l.Stored.Current != "rv" {
		t.Errorf("current = %q, want rv", l.Stored.Current)
	}
}

// A file that cannot be moved changes no store.
func TestRenameProjectChangesNothingWhenTheFileIsRefused(t *testing.T) {
	root, _ := created(t, "revier")
	l := &hosttest.FakeLedger{Stored: state.State{Current: "revier"}}

	if _, err := renameIdle(l, root, t.TempDir(), "revier", "a b"); err == nil {
		t.Fatal("a name with a space was not refused")
	}
	if l.Stored.Current != "revier" {
		t.Errorf("current = %q, want the state left as it was", l.Stored.Current)
	}
}

// A rename is refused while the project runs here, or before a survey says
// what of it runs: the file stays, no store changes, and the state record has
// the refusal.
func TestRenameProjectIsRefusedWhileTheProjectRuns(t *testing.T) {
	idle := revier.ProjectView{Project: revier.Project{Name: "revier"}}
	held := idle
	held.Targets = []revier.TargetView{{Name: "home", Ref: revier.TargetRef{Host: "hc", ID: "1"}}}
	bound := map[revier.ProjectName]map[revier.TargetName]revier.TargetRef{"revier": {"home": {Host: "hc", ID: "1"}}}
	for name, tc := range map[string]struct {
		view    revier.ProjectView
		settled core.Settled
	}{
		"a target held":         {held, core.Settled{Surveyed: true}},
		"a binding on its host": {idle, core.Settled{Surveyed: true, Bound: bound}},
		"no survey yet":         {idle, core.Settled{}},
	} {
		root, _ := created(t, "revier")
		stateRoot := t.TempDir()
		saved := session.Session{Name: "before", At: time.Date(2026, 9, 12, 14, 0, 0, 0, time.UTC), Current: "revier", Projects: []session.Project{{Name: "revier"}}}
		if _, _, err := session.Save(stateRoot, saved); err != nil {
			t.Fatal(err)
		}
		l := &hosttest.FakeLedger{Stored: state.State{Current: "revier"}}
		c := &core.Core{Runtime: hosttest.NewRuntime("hc"), Ledger: l}

		if _, err := app.RenameProject(c, root, stateRoot, tc.view, tc.settled, "rv", config.Inherited{}); err == nil {
			t.Errorf("%s: the rename was not refused", name)
		}
		if _, err := os.Stat(config.ProjectFile(root, "revier")); err != nil {
			t.Errorf("%s: old file: %v, want it kept", name, err)
		}
		if got, err := session.Load(stateRoot, "before"); err != nil || got.Current != "revier" {
			t.Errorf("%s: session = %+v, %v; want it under revier", name, got, err)
		}
		if l.Stored.Current != "revier" {
			t.Errorf("%s: current = %q, want the state left as it was", name, l.Stored.Current)
		}
		if n := len(l.Notes); n != 1 || l.Notes[0].Kind != record.KindProjectRenamed || l.Notes[0].Err == "" {
			t.Errorf("%s: lines = %+v, want one failed project rename", name, l.Notes)
		}
	}
}

// renameIdle renames a project nothing of which runs, through a core over l
// with no host of its own.
func renameIdle(l *hosttest.FakeLedger, cfgRoot, stateRoot string, from, to revier.ProjectName) (core.Project, error) {
	v := revier.ProjectView{Project: revier.Project{Name: from}}
	return app.RenameProject(&core.Core{Ledger: l}, cfgRoot, stateRoot, v, core.Settled{Surveyed: true}, to, config.Inherited{})
}

// An action of a project on this machine is one launch, written before the
// command runs, and one event once it has succeeded, both stamped with the
// moment of the plan.
func TestAnActionIsOneLaunchAndOneEventStampedWithItsStart(t *testing.T) {
	l := &hosttest.FakeLedger{}
	c := &core.Core{Ledger: l}
	p := core.Project{Project: revier.Project{Name: "demo", Path: "/src/demo"}}
	before := time.Now()

	act, err := app.PlanAction(c, p, "sync", []string{"git", "-C", "{{.Path}}", "pull"})
	if err != nil {
		t.Fatalf("PlanAction: %v", err)
	}
	if strings.Join(act.Argv, " ") != "git -C /src/demo pull" || act.Dir != "/src/demo" {
		t.Errorf("command = %q in %q, want the action rendered in the checkout", act.Argv, act.Dir)
	}
	launch := l.Stored.Launch
	if launch == nil || launch.Project != "demo" || launch.Target != "" || launch.At.Before(before) {
		t.Fatalf("launch = %+v, want the action's launch written by the plan", launch)
	}
	if l.Stored.Current != "demo" {
		t.Errorf("current = %q, want the action's project", l.Stored.Current)
	}
	if len(l.Events) != 0 {
		t.Fatalf("events = %+v, want none before the command has ended", l.Events)
	}

	act.Done(nil)

	want := revier.Event{Time: launch.At, Kind: revier.EventAction, Project: "demo", Action: "sync"}
	if len(l.Events) != 1 || l.Events[0] != want {
		t.Errorf("events = %+v, want %+v", l.Events, want)
	}
	if *l.Stored.Launch != *launch {
		t.Errorf("launch = %+v, want the one launch %+v", l.Stored.Launch, launch)
	}
}

func TestAnActionThatFailedIsNoEvent(t *testing.T) {
	l := &hosttest.FakeLedger{}
	p := core.Project{Project: revier.Project{Name: "demo", Path: "/src/demo"}}
	act, err := app.PlanAction(&core.Core{Ledger: l}, p, "sync", []string{"false"})
	if err != nil {
		t.Fatalf("PlanAction: %v", err)
	}

	act.Done(errors.New("exit status 1"))

	if len(l.Events) != 0 {
		t.Errorf("events = %+v, want none", l.Events)
	}
}

// A link's action runs on its host: it opens no window here, so it writes no
// launch, and it is the event of the revier there, so it is none here.
func TestALinksActionIsNoLaunchAndNoEventHere(t *testing.T) {
	remote := hosttest.NewRemote("buildbox")
	remote.RunArgv = []string{"ssh", "buildbox", "revier", "run", "sync", "-p", "far"}
	l := &hosttest.FakeLedger{}
	c := &core.Core{Ledger: l, Remotes: map[string]revier.Remote{"buildbox": remote}}
	p := core.PrepareProject(revier.Project{Name: "far", Remote: &revier.Link{Host: "buildbox", Project: "far"}})

	act, err := app.PlanAction(c, p, "sync", nil)
	if err != nil {
		t.Fatalf("PlanAction: %v", err)
	}
	act.Done(nil)

	if strings.Join(act.Argv, " ") != strings.Join(remote.RunArgv, " ") || act.Dir != "" {
		t.Errorf("command = %q in %q, want the host's in no directory", act.Argv, act.Dir)
	}
	if l.Stored.Launch != nil || len(l.Events) != 0 {
		t.Errorf("launch = %+v, events = %+v; want neither", l.Stored.Launch, l.Events)
	}
}

// An action that cannot be planned writes nothing.
func TestAnActionThatRunsNothingWritesNoLaunch(t *testing.T) {
	l := &hosttest.FakeLedger{}
	p := core.Project{Project: revier.Project{Name: "demo", Path: "/src/demo"}}

	if _, err := app.PlanAction(&core.Core{Ledger: l}, p, "sync", nil); err == nil {
		t.Fatal("an action that runs nothing was planned")
	}
	if l.Stored.Launch != nil {
		t.Errorf("launch = %+v, want none", l.Stored.Launch)
	}
}

// A clone that cannot run is in the state record with its error, and a
// directory that is there clones nothing and records nothing.
func TestCloneRecordsWhatItDidNot(t *testing.T) {
	l := &hosttest.FakeLedger{}
	missing := revier.Project{Name: "gone", Path: filepath.Join(t.TempDir(), "gone")}
	_, err := app.Clone(t.Context(), l, missing, io.Discard)
	if err == nil {
		t.Fatal("a clone with no git_url succeeded")
	}
	if len(l.Notes) != 1 || l.Notes[0].Kind != record.KindClone || l.Notes[0].Project != "gone" || l.Notes[0].Err != err.Error() {
		t.Errorf("notes = %+v, want one clone line with the error", l.Notes)
	}

	l = &hosttest.FakeLedger{}
	if cloned, err := app.Clone(t.Context(), l, revier.Project{Name: "here", Path: t.TempDir()}, io.Discard); cloned || err != nil || len(l.Notes) != 0 {
		t.Errorf("Clone of a directory that is there = %v, %v, notes %+v; want nothing done", cloned, err, l.Notes)
	}
}

// A clone its caller cancelled is in the state record as a cancel, with no
// error: it did not fail.
func TestCloneRecordsACancelAsACancel(t *testing.T) {
	testenv.NoTools(t)
	l := &hosttest.FakeLedger{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p := revier.Project{Name: "demo", Path: filepath.Join(t.TempDir(), "demo"), GitURL: "/srv/git/demo.git"}
	if _, err := app.Clone(ctx, l, p, io.Discard); err == nil {
		t.Fatal("a cancelled clone reported no error")
	}
	if len(l.Notes) != 1 || l.Notes[0].Kind != record.KindCloneCancelled || l.Notes[0].Project != "demo" || l.Notes[0].Err != "" {
		t.Errorf("notes = %+v, want one clone cancelled line with no error", l.Notes)
	}
}
