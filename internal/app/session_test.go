package app_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// A save with nothing open is refused with a normal outcome, not written: an
// empty session would become the newest, the one a plain restore opens. With
// something open, the save is written, stamped as asked, and its current
// project is the ledger's.
func TestSaveSessionRefusesAnEmptySave(t *testing.T) {
	root := t.TempDir()
	empty := &core.Core{Runtime: hosttest.NewRuntime("rt")}
	_, _, _, projects := desktop(t)
	if _, _, _, err := app.SaveSession(context.Background(), empty, root, surveyed(t, empty, projects), "before", time.Now()); !errors.Is(err, app.ErrNothingOpen) {
		t.Errorf("save = %v, want ErrNothingOpen", err)
	}
	if all, _ := session.List(root); len(all) != 0 {
		t.Errorf("sessions = %+v, want none written", all)
	}

	c, _, report, _ := desktop(t)
	at := time.Date(2026, 9, 15, 18, 0, 0, 0, time.UTC)
	stored, path, _, err := app.SaveSession(context.Background(), c, root, report, "before", at)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if stored.Name != "before" || !stored.At.Equal(at) || stored.Current != "demo" || len(stored.Projects) == 0 {
		t.Errorf("stored = %+v, want the name, the moment and the ledger's current project", stored)
	}
	if stored.Reason != session.ReasonSaved {
		t.Errorf("reason = %q, want a save by hand", stored.Reason)
	}
	if stored.Conversations() != 1 {
		t.Errorf("conversations = %d, want the agent's recorded", stored.Conversations())
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("path %s: %v, want the file written", path, err)
	}
}

// A save ends an end with no shutdown that the start dialog set aside: the
// save is newer word on what is open, as it is for an end not yet offered.
func TestASaveEndsAnEndSetAside(t *testing.T) {
	c, _, report, _ := desktop(t)
	app.SetUncleanAside(c, time.Now(), "s0")
	if _, _, _, err := app.SaveSession(t.Context(), c, t.TempDir(), report, "after", time.Now()); err != nil {
		t.Fatal(err)
	}
	if u := c.Ledger.State().Unclean; u != nil {
		t.Errorf("end set aside = %+v after a save, want none", u)
	}
}

// The state record has a save with what it holds and what it could not
// record, and the survey it was made from as snapshots of the save.
func TestASaveRecordsItsSessionAndItsSurvey(t *testing.T) {
	c, _, report, _ := desktop(t)
	stored, _, _, err := app.SaveSession(context.Background(), c, t.TempDir(), report, "before", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	notes := c.Ledger.(*hosttest.FakeLedger).Notes
	if len(notes) != 2 {
		t.Fatalf("lines = %+v, want the save and one snapshot", notes)
	}
	saved, snapshot := notes[0], notes[1]
	if saved.Kind != record.KindSessionSaved || saved.Saved != stored.ID || saved.Reason != session.ReasonSaved ||
		saved.Counts["targets"] != 2 || saved.Counts["conversations"] != 1 || saved.Counts["unnamed"] != 0 {
		t.Errorf("save line = %+v, want %s with its reason, two targets and one conversation", saved, stored.ID)
	}
	if len(saved.Projects) != 1 || saved.Projects[0].Name != "demo" || len(saved.Projects[0].Targets) != 2 {
		t.Errorf("projects = %+v, want demo with both targets", saved.Projects)
	}
	if snapshot.Kind != record.KindSnapshot || snapshot.By != record.BySaw || snapshot.Saved != stored.ID ||
		snapshot.Seen == nil || len(snapshot.Seen.Targets) != 2 || len(snapshot.Seen.Agents) != 1 {
		t.Errorf("snapshot = %+v, want what the survey saw, of the save", snapshot)
	}
}

// The record and the log of a save count the agents with no conversation id;
// their addresses are for the person who saves.
func TestASaveCountsItsUnnamedAgents(t *testing.T) {
	c, _, _, projects := desktop(t)
	c.Probes = []revier.AgentProbe{&hosttest.FakeProbe{Harness: "claude", Marker: "claude"}}
	log := testenv.CaptureLog(t)
	_, _, gaps, err := app.SaveSession(t.Context(), c, t.TempDir(), surveyed(t, c, projects), "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gaps.Unnamed, []string{"demo:home:1"}) {
		t.Errorf("Unnamed = %v, want the agent's address", gaps.Unnamed)
	}
	if n := c.Ledger.(*hosttest.FakeLedger).Noted(record.KindSessionSaved)[0].Counts["unnamed"]; n != 1 {
		t.Errorf("record: unnamed = %d, want 1", n)
	}
	if !strings.Contains(log.String(), `"unnamed_agents":1,`) {
		t.Errorf("log = %s, want the count of unnamed agents", log)
	}
}

// A shutdown saves what is open, once: a second close of the same desktop
// finds the newest session already holds it, whatever its reason. Each
// session written carries the reason its caller gave.
func TestSaveChangedSavesOnlyWhatChanged(t *testing.T) {
	c, rt, report, projects := desktop(t)
	root := t.TempDir()
	at := time.Date(2026, 9, 15, 18, 0, 0, 0, time.UTC)

	first, saved, _, err := app.SaveChanged(context.Background(), c, root, report, session.ReasonShutdown, at)
	if err != nil || !saved {
		t.Fatalf("first save = %v, %v; want a save", saved, err)
	}
	if first.Reason != session.ReasonShutdown {
		t.Errorf("first reason = %q, want shutdown", first.Reason)
	}
	if _, saved, _, _ := app.SaveChanged(context.Background(), c, root, surveyed(t, c, projects), session.ReasonProjectClosed, at.Add(time.Minute)); saved {
		t.Error("second save wrote a session, want the same desktop left unsaved")
	}
	rt.Remove(report.Views[0].Targets[1].Ref)
	second, saved, _, err := app.SaveChanged(context.Background(), c, root, surveyed(t, c, projects), session.ReasonProjectClosed, at.Add(2*time.Minute))
	if err != nil || !saved || second.ID == first.ID {
		t.Errorf("save after a change = %v, %v, id %q; want a new session", saved, err, second.ID)
	}
	if second.Reason != session.ReasonProjectClosed {
		t.Errorf("second reason = %q, want project closed", second.Reason)
	}
	if all, _ := session.List(root); len(all) != 2 {
		t.Errorf("sessions = %d, want 2", len(all))
	}
}

// A full shutdown compares with the save a plain restore opens, not with the
// newest: when a close saved the same set last, the shutdown still writes its
// own, so the shutdown on record and a plain restore name one session.
func TestSaveChangedComparesWithTheSaveARestoreOpens(t *testing.T) {
	c, rt, report, projects := desktop(t)
	root := t.TempDir()
	at := time.Date(2026, 9, 15, 18, 0, 0, 0, time.UTC)
	if _, saved, _, err := app.SaveChanged(context.Background(), c, root, report, session.ReasonShutdown, at); err != nil || !saved {
		t.Fatalf("first shutdown = %v, %v; want a save", saved, err)
	}
	rt.Remove(report.Views[0].Targets[1].Ref)
	closed := surveyed(t, c, projects)
	if _, saved, _, err := app.SaveChanged(context.Background(), c, root, closed, session.ReasonProjectClosed, at.Add(time.Minute)); err != nil || !saved {
		t.Fatalf("close = %v, %v; want a save", saved, err)
	}

	shut, saved, _, err := app.SaveChanged(context.Background(), c, root, closed, session.ReasonShutdown, at.Add(2*time.Minute))
	if err != nil || !saved || shut.Reason != session.ReasonShutdown {
		t.Fatalf("second shutdown = %+v, %v, %v; want a shutdown save", shut, saved, err)
	}
	if got, err := session.Load(root, ""); err != nil || got.ID != shut.ID {
		t.Errorf("Load(\"\") = %s, %v; want the second shutdown %s", got.ID, err, shut.ID)
	}
}

// A close whose set the save a plain restore opens already holds writes
// nothing, though a newer close saved less, and it returns that save.
func TestSaveChangedOfACloseWritesNothingWhenTheWholeSaveHoldsIt(t *testing.T) {
	c, _, report, _ := desktop(t)
	root := t.TempDir()
	at := time.Date(2026, 9, 15, 18, 0, 0, 0, time.UTC)
	shut, saved, _, err := app.SaveChanged(context.Background(), c, root, report, session.ReasonShutdown, at)
	if err != nil || !saved {
		t.Fatalf("shutdown = %v, %v; want a save", saved, err)
	}
	if _, _, err := session.Save(root, session.Session{Reason: session.ReasonProjectClosed, At: at.Add(time.Minute), Projects: []session.Project{{Name: "other", Targets: []session.Target{{Name: "home"}}}}}); err != nil {
		t.Fatal(err)
	}

	got, saved, _, err := app.SaveChanged(context.Background(), c, root, report, session.ReasonProjectClosed, at.Add(2*time.Minute))
	if err != nil || saved || got.ID != shut.ID {
		t.Errorf("close = %s, %v, %v; want the shutdown %s and nothing written", got.ID, saved, err, shut.ID)
	}
}

// A shutdown that marks an agent never prompted unfiled is saved, though the
// save a plain restore opens holds the same agent: that save is what a surface
// last saw, promoted after an unclean end, and carries no mark. Without the
// new save, the restore says the conversation is gone.
func TestSaveChangedWritesTheUnfiledMarkThatTheNewestSaveLacks(t *testing.T) {
	c, _, report, _ := desktop(t)
	c.Probes[0].(*hosttest.FakeResumableProbe).Gone = []revier.SessionID{"abc-123"}
	root := t.TempDir()
	at := time.Date(2026, 9, 15, 18, 0, 0, 0, time.UTC)
	promoted, _ := c.Session(context.Background(), report)
	promoted.Projects[0].Targets[0].Agents[0].Unfiled = false
	promoted.Reason, promoted.At = session.ReasonLastSeen, at
	if _, _, err := session.Save(root, promoted); err != nil {
		t.Fatal(err)
	}

	shut, saved, _, err := app.SaveChanged(context.Background(), c, root, report, session.ReasonShutdown, at.Add(time.Minute))
	if err != nil || !saved {
		t.Fatalf("shutdown = %v, %v; want a save", saved, err)
	}
	if !shut.Projects[0].Targets[0].Agents[0].Unfiled {
		t.Errorf("agents = %+v, want the agent marked unfiled", shut.Projects[0].Targets[0].Agents)
	}
}

// Nothing open is nothing to save, and no failure.
func TestSaveChangedSavesNothingWhenNothingIsOpen(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("rt")}
	_, _, _, projects := desktop(t)
	if _, saved, _, err := app.SaveChanged(context.Background(), c, t.TempDir(), surveyed(t, c, projects), session.ReasonShutdown, time.Now()); saved || err != nil {
		t.Errorf("save = %v, %v; want none", saved, err)
	}
}

// A save its caller cancelled writes nothing and fails with the cancel: what
// the cancel cut short would be the newest session, the one a plain restore
// opens. A shutdown takes the failure as its own and closes nothing.
func TestSaveChangedSavesNothingWhenTheCallerCancels(t *testing.T) {
	c, _, report, _ := desktop(t)
	root := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, saved, _, err := app.SaveChanged(ctx, c, root, report, session.ReasonShutdown, time.Now())
	if !errors.Is(err, context.Canceled) || saved {
		t.Errorf("save = %v, %v; want the cancel and nothing saved", saved, err)
	}
	if all, _ := session.List(root); len(all) != 0 {
		t.Errorf("sessions = %+v, want none written", all)
	}
}

// A store that cannot be read is the save's failure, which a shutdown takes
// as its own and closes nothing; it is not taken as no session at all.
func TestSaveChangedFailsWhenTheStoreCannotBeRead(t *testing.T) {
	c, _, report, _ := desktop(t)
	root := t.TempDir()
	if err := os.WriteFile(session.Dir(root), []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, saved, _, err := app.SaveChanged(context.Background(), c, root, report, session.ReasonShutdown, time.Now())
	if err == nil || errors.Is(err, session.ErrNoSession) || saved {
		t.Errorf("save = %v, %v; want the read error and nothing saved", saved, err)
	}
}

// A runtime that did not answer has not said that nothing is open: the save
// fails and names it, where nothing open is a normal outcome.
func TestASaveFailsWhileTheRuntimeIsSilent(t *testing.T) {
	c, rt, _, projects := desktop(t)
	root := t.TempDir()
	rt.SetInstancesErr(errors.New("timed out"))
	_, _, _, err := app.SaveSession(t.Context(), c, root, surveyed(t, c, projects), "before", time.Now())
	if err == nil || errors.Is(err, app.ErrNothingOpen) || !strings.Contains(err.Error(), rt.Name()+" does not answer") {
		t.Errorf("save = %v, want that %s does not answer", err, rt.Name())
	}
	if all, _ := session.List(root); len(all) != 0 {
		t.Errorf("sessions = %+v, want none written", all)
	}
}
