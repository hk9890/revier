package ledger_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/events"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// The ledger reads and writes the state on disk: a launch written through it
// is pending to the next read, and a landing is bound.
func TestFileReadsAndWritesTheStateFile(t *testing.T) {
	root := t.TempDir()
	l := ledger.File{Root: root}

	if st := l.State(); st.Pending("work", "home", time.Now()) || len(st.Bound) != 0 {
		t.Fatal("a fresh root has nothing pending and nothing bound")
	}
	after := l.Update(func(st *state.State) bool {
		st.Launched("work", "home", "", time.Now())
		return true
	})
	if !after.Pending("work", "home", time.Now()) || !l.State().Pending("work", "home", time.Now()) {
		t.Error("the launch just written is not pending, in what Update returned or on disk")
	}
	ref := revier.TargetRef{Host: "rt", ID: "1"}
	l.Update(func(st *state.State) bool {
		st.Landed("work", "home", ref)
		return true
	})
	// Another ledger on the same root is another process: it reads the same.
	st := ledger.File{Root: root}.State()
	if st.Bound["work"]["home"] != ref || st.Launch != nil || st.Current != "work" {
		t.Errorf("state = %+v; want the landing bound, the launch consumed and the project current", st)
	}
}

// A change apply reports as none is not saved.
func TestFileSavesNothingForAnUpdateThatChangedNothing(t *testing.T) {
	root := t.TempDir()
	ledger.File{Root: root}.Update(func(st *state.State) bool {
		st.Current = "work"
		return false
	})
	if st := (ledger.File{Root: root}).State(); st.Current != "" {
		t.Errorf("current = %q, want nothing saved", st.Current)
	}
}

// State is a convenience: a root that cannot be written costs the write, says
// so, and still hands back a state to go on with.
func TestFileSaysWhenAWriteDidNotReachTheFile(t *testing.T) {
	// The state root is a file, so no state directory can be made under it.
	root := filepath.Join(t.TempDir(), "taken")
	if err := os.WriteFile(root, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var failed error
	l := ledger.File{Root: root, Failed: func(err error) { failed = err }}

	st := l.Update(func(st *state.State) bool {
		st.Current = "work"
		return true
	})
	if failed == nil {
		t.Error("the failed write was not told")
	}
	if st == nil || l.State() == nil {
		t.Error("a ledger that cannot be read or written must still hand back a state")
	}
}

// A write that cannot take the lock changed nothing, so what it hands back is
// the state on disk: a surface keeps what Update returns, and must not lose
// its bindings to a write that failed.
func TestFileHandsBackTheStateOnDiskWhenAWriteCouldNotStart(t *testing.T) {
	root := t.TempDir()
	ref := revier.TargetRef{Host: "rt", ID: "1"}
	ledger.File{Root: root}.Update(func(st *state.State) bool {
		st.Landed("work", "home", ref)
		return true
	})
	// The lock is a directory, so it cannot be opened to be locked.
	lock := filepath.Join(root, "state.lock")
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	var failed error
	l := ledger.File{Root: root, Failed: func(err error) { failed = err }}

	st := l.Update(func(st *state.State) bool {
		st.Current = "other"
		return true
	})
	if failed == nil {
		t.Fatal("the failed write was not told")
	}
	if st.Bound["work"]["home"] != ref || st.Current != "work" {
		t.Errorf("state = %+v, want the one on disk", st)
	}
}

// A state file that cannot be read is the state read last: a surface reads it
// every refresh, and one failed read must not take its bindings off the
// screen, or the launch that stops a second press from launching again. What
// a caller did to a state it was handed is not in it, and neither is a change
// that was not saved.
func TestFileHandsBackTheStateReadLastWhenTheFileCannotBeRead(t *testing.T) {
	root := t.TempDir()
	ref := revier.TargetRef{Host: "rt", ID: "1"}
	own := revier.TargetRef{Host: "rt", ID: "the caller's own"}
	now := time.Now()
	l := ledger.File{Root: root}
	l.Update(func(st *state.State) bool {
		st.Landed("work", "home", ref)
		st.Launched("work", "editor", "", now)
		return true
	})
	l.State().Bound["work"]["home"] = own
	l.Update(func(st *state.State) bool {
		st.Current = "never saved"
		return false
	})

	// The file is a directory, so it is there and cannot be read.
	file := filepath.Join(root, "state.json")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0o700); err != nil {
		t.Fatal(err)
	}

	readLast := func(st *state.State) bool {
		return st.Bound["work"]["home"] == ref && st.Current == "work" && st.Pending("work", "editor", now)
	}
	// Another ledger on the same root in this process read the same file.
	st := ledger.File{Root: root}.State()
	if !readLast(st) {
		t.Errorf("state = %+v, launch = %+v, want the one read last", st, st.Launch)
	}
	// A survey settles the state it is handed in place, on every refresh.
	st.Bound["work"]["home"], st.Launch.Target = own, "home"
	if st := (ledger.File{Root: root}).State(); !readLast(st) {
		t.Errorf("state = %+v, launch = %+v, want the one read last, not what its caller made of it", st, st.Launch)
	}
	// A root this process never read has nothing to hand back.
	other := t.TempDir()
	if err := os.Mkdir(filepath.Join(other, "state.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if st := (ledger.File{Root: other}).State(); st == nil || st.Current != "" || len(st.Bound) != 0 {
		t.Errorf("state = %+v, want an empty one", st)
	}
}

// A write records in the state record what it changed: a landing selects
// the project and binds the target, a prune unbinds it, a run of a command
// target that moved focus is a run, once, and a write that changes nothing
// writes nothing.
func TestAWriteRecordsWhatItChanged(t *testing.T) {
	root := t.TempDir()
	l := ledger.File{Root: root, Cmd: "go"}
	ref := revier.TargetRef{Host: "rt", ID: "1", Title: "work"}

	l.Update(func(st *state.State) bool {
		st.Landed("work", "home", ref)
		return true
	})
	for range 2 {
		l.Update(func(st *state.State) bool {
			st.RanCommand("work", "web", revier.TargetRef{Host: "wm", ID: "0x3"})
			return true
		})
	}
	l.Update(func(st *state.State) bool {
		retitled := ref
		retitled.Title = "work - edited"
		st.Bind("work", "home", retitled)
		return true
	})
	l.Update(func(st *state.State) bool {
		return len(st.Prune([]string{"rt"}, nil, st.Clone())) > 0
	})
	l.Update(func(st *state.State) bool {
		st.Current = "other"
		return false
	})

	lines, err := record.Read(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range lines {
		if n.By != record.ByDid {
			t.Errorf("line %+v is not one an operation did", n)
		}
		got = append(got, fmt.Sprintf("%s %s:%s %s %s", n.Kind, n.Project, n.Target, n.Host, n.Ref))
	}
	want := []string{
		"project selected work:  ",
		"bound work:home rt 1",
		"ran work:web wm 0x3",
		"unbound work:home rt 1",
	}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// An event recorded through the ledger is in the event file under its root.
func TestFileRecordsAnEvent(t *testing.T) {
	root := t.TempDir()

	ledger.File{Root: root}.Record(revier.Event{Kind: revier.EventGo, Project: "work", Target: "home"})

	got, err := events.Read(root, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Kind != revier.EventGo || got[0].Project != "work" {
		t.Errorf("events = %+v, want the one go", got)
	}
}

// Each ledger records under its own root: two roots in one process each hold
// their own state record and event file, and nothing of the other's.
func TestEachRootRecordsUnderItself(t *testing.T) {
	roots := map[revier.ProjectName]string{"a": t.TempDir(), "b": t.TempDir()}
	for name, root := range roots {
		recordAll(ledger.File{Root: root, Cmd: "tui"}, name)
	}

	for name, root := range roots {
		lines, err := record.Read(root, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		var kinds []string
		for _, l := range lines {
			kinds = append(kinds, l.Kind)
			of := l.Project
			if l.Seen != nil {
				of = l.Seen.Current
			}
			if of != name {
				t.Errorf("root %s: line %+v, want lines of %s alone", name, l, name)
			}
		}
		if want := []string{record.KindProjectSelected, record.KindGo, record.KindSnapshot}; !slices.Equal(kinds, want) {
			t.Errorf("root %s: kinds = %q, want %q", name, kinds, want)
		}
		got, err := events.Read(root, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0].Project != name || got[1].Project != name || got[1].Kind != revier.EventAgentSession {
			t.Errorf("root %s: events = %+v, want a go and a session of %s", name, got, name)
		}
	}
}

// A note keeps the origin its caller gave, and is one an operation did only
// when the caller gave none: a snapshot a surface saw must not replay as one
// an operation did.
func TestANoteKeepsTheOriginItsCallerGave(t *testing.T) {
	root := t.TempDir()
	l := ledger.File{Root: root, Cmd: "tui"}

	l.Note(record.Line{Kind: record.KindSnapshot, By: record.BySaw, Seen: &record.Seen{Current: "a"}})
	l.Note(record.Line{Kind: record.KindGo, Project: "a"})

	lines, err := record.Read(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var by []string
	for _, line := range lines {
		by = append(by, line.By)
	}
	if want := []string{record.BySaw, record.ByDid}; !slices.Equal(by, want) {
		t.Errorf("origins = %q, want %q", by, want)
	}
}

// A conversation is one event a day under a root, whichever command records
// it: event lines name no command.
func TestAConversationIsOneEventWhicheverCommandRecordsIt(t *testing.T) {
	root := t.TempDir()

	ledger.File{Root: root, Cmd: "tui"}.Sessions(sessionOf("a"))
	ledger.File{Root: root, Cmd: "list"}.Sessions(sessionOf("a"))

	got, err := events.Read(root, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Kind != revier.EventAgentSession {
		t.Errorf("events = %+v, want the one session", got)
	}
}

// A ledger with no root records nothing, and writes no file where the
// process runs.
func TestALedgerWithNoRootRecordsNothing(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	l := ledger.File{}

	l.Note(record.Line{Kind: record.KindGo, Project: "a"})
	l.Record(revier.Event{Kind: revier.EventGo, Project: "a"})
	l.Saw(record.Seen{Current: "a", Projects: []revier.ProjectName{"a"}})
	l.Sessions(sessionOf("a"))

	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("wrote %v (%v), want nothing", entries, err)
	}
}

// recordAll records through l once with each of its writes, each of the
// project name.
func recordAll(l ledger.File, name revier.ProjectName) {
	l.Update(func(st *state.State) bool {
		st.Current = name
		return true
	})
	l.Note(record.Line{Kind: record.KindGo, Project: name})
	l.Record(revier.Event{Kind: revier.EventGo, Project: name})
	l.Saw(record.Seen{Current: name, Projects: []revier.ProjectName{name}})
	l.Sessions(sessionOf(name))
}

// sessionOf is a survey of one agent of the project, in a conversation of its
// name.
func sessionOf(name revier.ProjectName) []revier.ProjectView {
	return []revier.ProjectView{{
		Project: revier.Project{Name: name, Path: "/src/" + string(name)},
		Agents:  []revier.AgentView{{Panel: "1", State: revier.AgentState{Harness: "claude", Session: revier.SessionID(name)}}},
	}}
}

// A corrupt state file is discarded, and the loss is in the log: a read hands
// back an empty state, and a write starts from it and replaces the file, each
// with a "state load" line that names the file, so bindings and a shutdown on
// record do not vanish without a word.
func TestACorruptStateFileIsLogged(t *testing.T) {
	logged := testenv.CaptureLog(t)
	corrupt := func(t *testing.T) string {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "state.json"), []byte("{not json"), 0o644); err != nil {
			t.Fatal(err)
		}
		return root
	}
	loggedLoss := func(root string) bool {
		for line := range strings.Lines(logged.String()) {
			if strings.Contains(line, `"msg":"state load"`) && strings.Contains(line, `"level":"WARN"`) &&
				strings.Contains(line, filepath.Join(root, "state.json")) {
				return true
			}
		}
		return false
	}

	t.Run("read", func(t *testing.T) {
		root := corrupt(t)
		if st := (ledger.File{Root: root}).State(); st == nil || st.Current != "" || len(st.Bound) != 0 {
			t.Errorf("state = %+v, want an empty one", st)
		}
		if !loggedLoss(root) {
			t.Errorf("log = %s, want a state load warning naming the file", logged.String())
		}
	})
	t.Run("write", func(t *testing.T) {
		root := corrupt(t)
		ledger.File{Root: root}.Update(func(st *state.State) bool {
			st.Current = "work"
			return true
		})
		if !loggedLoss(root) {
			t.Errorf("log = %s, want a state load warning naming the file", logged.String())
		}
		if st, err := state.Load(root); err != nil || st.Current != "work" {
			t.Errorf("state = %+v, %v; want the write saved over the corrupt file", st, err)
		}
	})
}

// One clone holds a path's lock at a time, however the path is written, and
// Cloning sees it without taking it. A wait ends with its context.
func TestHoldCloneHoldsOnePath(t *testing.T) {
	f := ledger.File{Root: t.TempDir()}
	if f.Cloning("/src/demo") || f.Unfinished("/src/demo") {
		t.Error("a clone is seen before any")
	}
	release, unfinished, err := f.HoldClone(t.Context(), "/src/demo")
	if err != nil || unfinished {
		t.Fatalf("unfinished = %v, err = %v; want a first clone", unfinished, err)
	}
	if !f.Cloning("/src/demo/") || f.Cloning("/src/other") {
		t.Errorf("Cloning = %v, and %v of another path; want true and false", f.Cloning("/src/demo/"), f.Cloning("/src/other"))
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := f.HoldClone(ended, "/src/demo"); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the wait to end with its context", err)
	}
	release(false)
	if f.Cloning("/src/demo") {
		t.Error("Cloning = true after the release")
	}
	for _, want := range []bool{true, false} {
		if got := f.Unfinished("/src/demo/"); got != want {
			t.Errorf("Unfinished = %v, want %v", got, want)
		}
		release, unfinished, err := f.HoldClone(t.Context(), "/src/demo")
		if err != nil || unfinished != want {
			t.Errorf("unfinished = %v, err = %v; want %v", unfinished, err, want)
		}
		release(true)
	}
}

// A lock file on a full disk still locks.
func TestHoldCloneLocksAFileItCannotWrite(t *testing.T) {
	f := ledger.File{Root: t.TempDir()}
	release, _, err := f.HoldClone(t.Context(), "/src/demo")
	if err != nil {
		t.Fatal(err)
	}
	release(true)
	files, err := filepath.Glob(filepath.Join(f.Root, "clone-locks", "*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("lock files = %v, %v; want one", files, err)
	}
	if err := os.Remove(files[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/full", files[0]); err != nil {
		t.Fatal(err)
	}
	release, _, err = f.HoldClone(t.Context(), "/src/demo")
	if err != nil {
		t.Fatal(err)
	}
	defer release(true)
	if !f.Cloning("/src/demo") {
		t.Error("Cloning = false while the lock is held")
	}
}

// One press holds a project's lock at a time. A wait ends with its context,
// another project is not held back, and a release frees the lock.
func TestHoldPressHoldsOneProject(t *testing.T) {
	f := ledger.File{Root: t.TempDir()}
	release, _, err := f.HoldPress(t.Context(), "work")
	if err != nil {
		t.Fatal(err)
	}
	waited, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
	defer cancel()
	if _, _, err := f.HoldPress(waited, "work"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the wait to end with its context", err)
	}
	other, _, err := f.HoldPress(t.Context(), "other")
	if err != nil {
		t.Fatalf("another project: %v", err)
	}
	other()
	release()
	again, _, err := f.HoldPress(t.Context(), "work")
	if err != nil {
		t.Fatalf("after the release: %v", err)
	}
	again()
}

// A lock file that cannot be made does not cost the press.
func TestHoldPressWithNoLockFileLetsThePressRun(t *testing.T) {
	root := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(root, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	release, _, err := ledger.File{Root: root}.HoldPress(t.Context(), "work")
	if err != nil {
		t.Fatalf("err = %v, want the press to run unguarded", err)
	}
	release()
}

// One press of the popup's key runs at a time: the next waits for it.
func TestHoldPopupHoldsOnePress(t *testing.T) {
	f := ledger.File{Root: t.TempDir()}
	release, err := f.HoldPopup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	waited, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
	defer cancel()
	if _, err := f.HoldPopup(waited); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the wait to end with its context", err)
	}
	release()
	again, err := f.HoldPopup(t.Context())
	if err != nil {
		t.Fatalf("after the release: %v", err)
	}
	again()
}

// A popup lock file that cannot be made does not cost the press.
func TestHoldPopupWithNoLockFileLetsThePressRun(t *testing.T) {
	root := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(root, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	release, err := ledger.File{Root: root}.HoldPopup(t.Context())
	if err != nil {
		t.Fatalf("err = %v, want the press to run unguarded", err)
	}
	release()
}

// One close of a tab of a project runs at a time, and the next does not wait.
// Another project's runs beside it, and a lock file that cannot be made does
// not cost the close.
func TestTryTabCloseHoldsOneProject(t *testing.T) {
	f := ledger.File{Root: t.TempDir()}
	release, ok := f.TryTabClose("work")
	if !ok {
		t.Fatal("the free lock was not taken")
	}
	if _, ok := f.TryTabClose("work"); ok {
		t.Error("the held lock was taken twice")
	}
	if other, ok := f.TryTabClose("other"); !ok {
		t.Error("another project's lock is held")
	} else {
		other()
	}
	release()
	if again, ok := f.TryTabClose("work"); !ok {
		t.Error("the released lock is still held")
	} else {
		again()
	}
	root := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(root, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	unguarded, ok := ledger.File{Root: root}.TryTabClose("work")
	if !ok {
		t.Fatal("no lock file: want the close to run")
	}
	unguarded()
}

// The mark of a raise of the minimized popup is taken once, and leaves the
// state file as it was: it is no part of the state.
func TestFileTakesThePopupMarkOnce(t *testing.T) {
	root := t.TempDir()
	f := ledger.File{Root: root}
	if f.TakePopupHidden() {
		t.Error("a root with no mark took one")
	}
	if err := f.MarkPopupHidden(); err != nil {
		t.Fatalf("MarkPopupHidden: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "state.json")); !os.IsNotExist(err) {
		t.Errorf("state.json after the mark: err = %v, want none written", err)
	}
	if !f.TakePopupHidden() || f.TakePopupHidden() {
		t.Error("the mark was not taken exactly once")
	}
}

// A press lock that fails for one project is that project's: a lock taken for
// another project is no recovery of it, and the project's own next lock is.
func TestAPressLockRecoversPerProject(t *testing.T) {
	logged := testenv.CaptureLog(t)
	root := t.TempDir()
	blocked := filepath.Join(root, "press-locks", "recovers-a.lock")
	if err := os.MkdirAll(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	f := ledger.File{Root: root}
	take := func(p revier.ProjectName) {
		t.Helper()
		release, _, err := f.HoldPress(t.Context(), p)
		if err != nil {
			t.Fatalf("HoldPress(%s): %v", p, err)
		}
		release()
	}

	take("recovers-a")
	take("recovers-b")
	if strings.Contains(logged.String(), `"msg":"press lock: recovered"`) {
		t.Fatalf("log = %q, want no recovery from another project's lock", logged.String())
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	take("recovers-a")
	if !strings.Contains(logged.String(), `"msg":"press lock: recovered"`) {
		t.Errorf("log = %q, want the project's own lock to recover it", logged.String())
	}
}

// A press says whether it had to wait for the lock: one that found it free did
// not, and one that found it held did.
func TestHoldPressReportsAWait(t *testing.T) {
	f := ledger.File{Root: t.TempDir()}
	first, waited, err := f.HoldPress(t.Context(), "work")
	if err != nil || waited {
		t.Fatalf("the free lock: waited %v, err %v; want no wait", waited, err)
	}
	time.AfterFunc(200*time.Millisecond, first)
	second, waited, err := f.HoldPress(t.Context(), "work")
	if err != nil || !waited {
		t.Fatalf("the held lock: waited %v, err %v; want a wait", waited, err)
	}
	second()
}
