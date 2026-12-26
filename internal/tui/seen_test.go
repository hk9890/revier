package tui_test

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/pkg/revier"
)

// A check that cannot read what the end before left writes nothing over it:
// what that end left is the one copy of what it had open.
func TestAFailedCheckLeavesWhatTheEndBeforeLeft(t *testing.T) {
	root := t.TempDir()
	left := []byte("not a session")
	if err := os.WriteFile(session.SeenPath(root), left, 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ := seenWorld(t, root)
	for range 3 {
		m = seenSurvey(m)
	}
	if got, err := os.ReadFile(session.SeenPath(root)); err != nil || string(got) != string(left) {
		t.Errorf("seen.toml = %q, %v, want it left as the end before wrote it", got, err)
	}
}

// A survey that finds the same as the last one written writes nothing; one
// that finds a target opened writes again.
func TestTheSurfaceWritesWhatItSawOnlyWhenItChanges(t *testing.T) {
	root := t.TempDir()
	m, rt := seenWorld(t, root)
	m = seenSurvey(seenSurvey(m))
	s, ok := seenOnDisk(t, root)
	if !ok || len(s.Projects) != 1 || s.Projects[0].Name != "project-01" {
		t.Fatalf("seen = %+v, %v, want project-01's home", s, ok)
	}

	kept := []byte("# kept\n")
	if err := os.WriteFile(session.SeenPath(root), kept, 0o600); err != nil {
		t.Fatal(err)
	}
	m = seenSurvey(m)
	if got, err := os.ReadFile(session.SeenPath(root)); err != nil || string(got) != string(kept) {
		t.Errorf("seen.toml = %q, %v after the same survey, want nothing written", got, err)
	}

	rt.Add("session:project-00", "kitty")
	seenSurvey(m)
	if s, ok := seenOnDisk(t, root); !ok || len(s.Projects) != 2 {
		t.Errorf("seen = %+v, %v, want both projects once project-00 opened", s, ok)
	}
}

// Nothing open is never written, and neither is a survey in which a host
// here could not list.
func TestTheSurfaceWritesNothingEmptyOrWhileAHostCannotList(t *testing.T) {
	root := t.TempDir()
	m, rt := seenWorld(t, root)
	rt.Remove(revier.TargetRef{Host: "rt", ID: "2"})
	m = seenSurvey(seenSurvey(m))
	if s, ok := seenOnDisk(t, root); ok {
		t.Errorf("seen = %+v with nothing open, want nothing written", s)
	}

	rt.Add("session:project-01", "kitty")
	m = seenSurvey(m)
	forget(t, root)
	rt.Add("session:project-00", "kitty")
	rt.SetInstancesErr(errors.New("went away"))
	seenSurvey(m)
	if s, ok := seenOnDisk(t, root); ok {
		t.Errorf("seen = %+v while rt cannot list, want nothing written", s)
	}
}

// Nothing is written before the check for an end with no shutdown has run,
// which waits for a survey in which every host here listed, and nothing
// while a walk runs.
func TestTheSurfaceWritesNothingBeforeItsRecoveryCheckOrDuringAWalk(t *testing.T) {
	root := t.TempDir()
	m, rt := seenWorld(t, root)
	rt.SetInstancesErr(errors.New("went away"))
	m = seenSurvey(seenSurvey(m))
	rt.SetInstancesErr(nil)
	m = seenSurvey(m)
	if s, ok := seenOnDisk(t, root); ok {
		t.Errorf("seen = %+v on the survey the check ran on, want nothing written yet", s)
	}
	m = seenSurvey(m)
	if _, ok := seenOnDisk(t, root); !ok {
		t.Fatal("nothing written once the check ran, want what the survey saw")
	}

	forget(t, root)
	m, _ = press(m, "alt+s")
	m, cmd := press(m, "alt+q")
	m = run(m, cmd)
	m, _ = press(m, "enter")
	rt.Add("session:project-00", "kitty")
	seenSurvey(m)
	if s, ok := seenOnDisk(t, root); ok {
		t.Errorf("seen = %+v while the shutdown runs, want nothing written", s)
	}
}

// A survey that holds less than the last one written waits for the next
// survey to agree: a terminal killed before the surface lists as closed.
func TestAShrinkIsWrittenOnlyWhenTheNextSurveyAgrees(t *testing.T) {
	root := t.TempDir()
	m, rt := seenWorld(t, root)
	zero := rt.Add("session:project-00", "kitty")
	m = seenSurvey(seenSurvey(m))
	if s, _ := seenOnDisk(t, root); len(s.Projects) != 2 {
		t.Fatalf("seen = %+v, want both projects", s)
	}

	rt.Remove(zero)
	m = seenSurvey(m)
	if s, _ := seenOnDisk(t, root); len(s.Projects) != 2 {
		t.Errorf("seen = %+v after one survey without project-00, want both still", s)
	}
	seenSurvey(m)
	if s, _ := seenOnDisk(t, root); len(s.Projects) != 1 {
		t.Errorf("seen = %+v after two, want project-01 alone", s)
	}
}

// A `revier shutdown` run elsewhere takes what was last seen off the disk.
// Once the user starts fresh and opens the same set again, the surface writes
// it again: a kill then still leaves a restore point.
func TestTheSurfaceWritesTheSameSetAgainAfterAShutdownElsewhere(t *testing.T) {
	root := t.TempDir()
	m, _ := seenWorld(t, root)
	m = seenSurvey(seenSurvey(m))
	if _, ok := seenOnDisk(t, root); !ok {
		t.Fatal("nothing written, want project-01's home")
	}

	shutDownAt(t, root, time.Now(), "")
	forget(t, root)
	m = seenSurvey(m)
	if sub := lines(m)[2]; !strings.Contains(sub, "revier was shut down") {
		t.Fatalf("subtitle = %q, want the dialog of the shutdown", sub)
	}
	m, _ = press(m, "down")
	m, _ = press(m, "enter")
	seenSurvey(m)
	if s, ok := seenOnDisk(t, root); !ok || len(s.Projects) != 1 {
		t.Errorf("seen = %+v, %v after Start fresh, want project-01's home written again", s, ok)
	}
}

// A full shutdown takes what was last seen off the disk before its first close.
// One that then left everything open, here or in another process, does not leave
// the surface without it: the same set is written again.
func TestWhatWasSeenIsWrittenAgainAfterAShutdownThatClosedNothing(t *testing.T) {
	root := emptyState(t)
	m, rt := seenWorld(t, root)
	m = seenSurvey(seenSurvey(m))
	if _, ok := seenOnDisk(t, root); !ok {
		t.Fatal("nothing seen on disk before the shutdown")
	}
	rt.CloseErr = errors.New("hc: timeout")
	m, _ = press(m, "alt+s")
	m = run(press(m, "alt+q"))
	m = run(press(toFirstChoice(m), "enter"))
	if _, ok := seenOnDisk(t, root); ok {
		t.Fatal("the shutdown left what was seen on disk")
	}
	seenSurvey(m)
	if s, ok := seenOnDisk(t, root); !ok || len(s.Projects) != 1 {
		t.Errorf("seen on disk = %+v, %v; want project-01 again", s, ok)
	}
}
