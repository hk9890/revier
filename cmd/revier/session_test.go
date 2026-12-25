package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// AGENTS counts every agent the session records, not only the ones with a
// conversation to resume: an agent with none still restores, empty. REASON
// says why the session was saved. The last line names the save a plain
// restore opens.
func TestSessionListCountsEveryAgent(t *testing.T) {
	root := t.TempDir()
	_, _, err := session.Save(root, session.Session{
		Name: "t1", Reason: session.ReasonShutdown, At: time.Date(2026, 10, 16, 0, 0, 0, 0, time.UTC),
		Projects: []session.Project{{Name: "demo", Targets: []session.Target{{Name: "home", Agents: []session.Agent{
			{Harness: "claude"}, {Harness: "claude"}, {Harness: "claude", Session: "abc"},
		}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := cmdSessionList(t.Context(), &app{stateRoot: root, out: &out}, nil); err != nil {
		t.Fatalf("session list: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("list printed %q, want a header, one session and what a restore opens", out.String())
	}
	if fields := strings.Fields(lines[1]); fields[len(fields)-1] != "3" {
		t.Errorf("row = %q, want AGENTS 3", lines[1])
	}
	if !strings.Contains(lines[0], "REASON") || !strings.Contains(lines[1], "shutdown") {
		t.Errorf("list printed %q, want a REASON column that says shutdown", out.String())
	}
}

// saveAt writes a session of demo's targets, saved for reason at the given
// hour of 2026-10-16, and returns its id.
func saveAt(t *testing.T, root string, hour int, reason session.Reason, targets ...revier.TargetName) string {
	t.Helper()
	var ts []session.Target
	for _, name := range targets {
		ts = append(ts, session.Target{Name: name})
	}
	s, _, err := session.Save(root, session.Session{Reason: reason, At: time.Date(2026, 10, 16, hour, 0, 0, 0, time.UTC), Projects: []session.Project{{Name: "demo", Targets: ts}}})
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
}

// restoreApp is an app over demo with nothing open, whose sessions are under
// root.
func restoreApp(t *testing.T, root string) *app {
	t.Helper()
	return withState(t, &app{cfg: &config.Config{}, projects: []core.Project{demoProject(t)}, stateRoot: root, core: &core.Core{Runtime: hosttest.NewRuntime("rt")}}, &state.State{})
}

// A plain restore opens the full shutdown's save, not the close saved after
// it, which holds less.
func TestSessionRestoreWithoutRefSkipsAProjectClose(t *testing.T) {
	root := t.TempDir()
	saveAt(t, root, 22, session.ReasonShutdown, "home", "diff")
	saveAt(t, root, 23, session.ReasonProjectClosed, "home")
	a := restoreApp(t, root)

	out := output(t, a, func() error { return cmdSessionRestore(context.Background(), a, []string{"--dry-run"}) })
	if !strings.Contains(out, "diff") {
		t.Errorf("dry run printed %q, want the targets of the shutdown's save", out)
	}
}

// hostWith is an app whose only host, buildbox, has the named projects.
func hostWith(t *testing.T, names ...string) (*app, *hosttest.FakeRemote) {
	t.Helper()
	var views []revier.ProjectView
	for _, n := range names {
		views = append(views, revier.ProjectView{Project: revier.Project{Name: revier.ProjectName(n), Path: "/home/user/dev/" + n}, PathExists: true})
	}
	remote := hosttest.NewRemote("buildbox", views...)
	c := &core.Core{Runtime: hosttest.NewRuntime("hc"), NewRemote: func(string) revier.Remote { return remote }}
	a := withState(t, &app{cfg: &config.Config{}, cfgRoot: t.TempDir(), stateRoot: t.TempDir(), core: c}, &state.State{})
	return a, remote
}

// A plain restore plans from the survey that found its session, and a restore
// by name makes its own: each asks a recorded link's host once.
func TestARestoreAsksTheHostOfALinkOnce(t *testing.T) {
	for _, args := range [][]string{nil, {"work"}} {
		a, remote := hostWith(t, "far")
		a.projects = []core.Project{remoteProject(t)}
		a.core.Runtime.(*hosttest.FakeRuntime).Add("far", "")
		if _, _, err := session.Save(a.stateRoot, session.Session{Name: "work", At: time.Now(), Projects: []session.Project{
			{Name: "far", Targets: []session.Target{{Name: "home"}}},
		}}); err != nil {
			t.Fatal(err)
		}

		output(t, a, func() error { return cmdSessionRestore(t.Context(), a, args) })
		if len(remote.Asked) != 1 {
			t.Errorf("restore %v asked the host %d times, want once", args, len(remote.Asked))
		}
	}
}

// With only closes saved, a plain restore opens none of them and says where
// they are, as an empty store does: no failure.
func TestSessionRestoreWhenOnlyClosesWereSaved(t *testing.T) {
	root := t.TempDir()
	saveAt(t, root, 23, session.ReasonProjectClosed, "home")
	a := restoreApp(t, root)

	out := output(t, a, func() error { return cmdSessionRestore(context.Background(), a, nil) })
	if !strings.Contains(out, "no saved session holds every open project") {
		t.Errorf("restore printed %q, want it to say no save holds every open project", out)
	}
}

// A save says that it saved, and names the session by its id and its name;
// a name an older session carries too is said, since a restore by that name
// opens the newest alone.
func TestSessionSaveNamesTheSessionAndAnOlderOneOfTheSameName(t *testing.T) {
	a, _ := demoDesktop(t, &state.State{}, "home")
	older := session.Session{Name: "x", At: time.Date(2026, 10, 16, 22, 0, 0, 0, time.UTC), Projects: []session.Project{{Name: "demo", Targets: []session.Target{{Name: "home"}}}}}
	if _, _, err := session.Save(a.stateRoot, older); err != nil {
		t.Fatal(err)
	}

	out := output(t, a, func() error { return cmdSessionSave(t.Context(), a, []string{"--name", "x"}) })
	first, rest, _ := strings.Cut(out, "\n")
	if !strings.HasPrefix(first, "session ") || !strings.HasSuffix(first, " (x) saved: 1 project, 1 target") {
		t.Errorf("first line = %q, want the session named with its name, and saved", first)
	}
	if !strings.Contains(rest, "an older session is named x too") {
		t.Errorf("output = %q, want the older session of the same name said", out)
	}
}

// The newest row is a close; the list's last line names the save a plain
// restore opens instead.
func TestSessionListNamesWhatARestoreOpens(t *testing.T) {
	root := t.TempDir()
	shut := saveAt(t, root, 22, session.ReasonShutdown, "home", "diff")
	saveAt(t, root, 23, session.ReasonProjectClosed, "home")
	a := &app{stateRoot: root}

	out := output(t, a, func() error { return cmdSessionList(t.Context(), a, nil) })
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if last := lines[len(lines)-1]; last != "revier session restore opens "+shut {
		t.Errorf("last line = %q, want it to name %s", last, shut)
	}
}

// After an end with no shutdown, session list names what the TUI last saw
// as what a plain restore opens, since the restore saves it first, and not
// the older save that holds less.
func TestSessionListNamesWhatWasLastSeenWhenARestoreSavesIt(t *testing.T) {
	root := t.TempDir()
	saveAt(t, root, 22, session.ReasonShutdown, "home")
	seen := session.Session{At: time.Date(2026, 10, 16, 23, 0, 0, 0, time.UTC), Projects: []session.Project{{Name: "demo", Targets: []session.Target{{Name: "home"}, {Name: "diff"}}}}}
	if err := session.SaveSeen(root, seen); err != nil {
		t.Fatal(err)
	}
	a := restoreApp(t, root)

	out := output(t, a, func() error { return cmdSessionList(t.Context(), a, nil) })
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if last, want := lines[len(lines)-1], savesLastSeen(seen); last != want {
		t.Errorf("last line = %q, want %q", last, want)
	}
}

// After an end with no shutdown, a plain restore saves what the TUI last saw
// and opens it, over an older save that holds less; its dry run says so and
// saves nothing.
func TestAPlainRestoreAfterAnUncleanEndOpensWhatWasLastSeen(t *testing.T) {
	root := t.TempDir()
	saveAt(t, root, 22, session.ReasonShutdown, "home")
	seen := session.Session{At: time.Date(2026, 10, 16, 23, 0, 0, 0, time.UTC), Projects: []session.Project{{Name: "demo", Targets: []session.Target{{Name: "home"}, {Name: "diff"}}}}}
	if err := session.SaveSeen(root, seen); err != nil {
		t.Fatal(err)
	}
	a := restoreApp(t, root)
	rt := a.core.Runtime.(*hosttest.FakeRuntime)

	out := output(t, a, func() error { return cmdSessionRestore(context.Background(), a, []string{"--dry-run"}) })
	if !strings.Contains(out, "revier session restore saves what revier last saw") || !strings.Contains(out, "diff") {
		t.Errorf("dry run printed %q, want what was last seen, diff with it", out)
	}
	if all, _ := session.List(root); len(all) != 1 {
		t.Errorf("sessions = %d after the dry run, want the one save", len(all))
	}

	out = output(t, a, func() error { return cmdSessionRestore(context.Background(), a, nil) })
	if !strings.Contains(out, "2026-10-16T23-00-00: opened 2") {
		t.Errorf("restore printed %q, want what was last seen opened", out)
	}
	// Only a restore that ctrl+c stopped says it was cancelled.
	if strings.Contains(out, "cancelled") {
		t.Errorf("restore printed %q, want no cancel said for a restore that reached every target", out)
	}
	if len(rt.Opened) != 2 {
		t.Errorf("opened = %+v, want home and diff", rt.Opened)
	}
}
