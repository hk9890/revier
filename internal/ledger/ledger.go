// Package ledger is the state file, the event file, the state record, the press
// locks, one per project and one of the popup, the tab close locks and the clone
// locks, as the core uses them: the one implementation of core.Ledger outside a test.
//
// It is the one caller of state.Load and state.Update outside a test, so
// every state write takes the state lock in File.Update, and File.Update
// writes each selection, run and binding that write changed as a line of the
// state record (changes).
package ledger

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/hk9890/revier/internal/events"
	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// File is the ledger under one state root. Every read is of the file as it
// is now, and every write is made under its lock, because another process
// writes launches to it - a desktop key while the surface runs - and a press
// must find them.
//
// Losing the state costs bindings and a shutdown on record, not the operation.
// A file that cannot be read is the state this process read from it last, and
// an empty state before the first read: a surface reads the file every refresh,
// and one failed read must not take its bindings. A file that does not parse is
// discarded: it is an empty state, and the next write replaces it. A failure is
// logged once for each cause, a discarded file as a failure to load.
//
// The state record and the event file are the ones under Root, and each line
// of the state record is stamped with Cmd. With no Root the ledger writes
// neither of the two.
type File struct {
	Root string
	// Cmd is the command as the log names it, which every line of the state
	// record carries.
	Cmd string
	// Failed, when set, is told why a write did not reach the file.
	Failed func(error)
}

// popupHidden is the file whose presence is the mark of a raise of the
// minimized popup (core.PopupMarks). It is no part of state.json: it lives
// from one press to the focus the press gives, and state.json's save waits
// for the disk, milliseconds on the raise's path.
const popupHidden = "popup-hidden"

// MarkPopupHidden leaves the mark of a raise of the minimized popup.
// The root is there: the surface of the popup to raise writes to it.
func (f File) MarkPopupHidden() error {
	return os.WriteFile(filepath.Join(f.Root, popupHidden), nil, 0o644)
}

// TakePopupHidden reports whether the mark was there, and removes it: one
// call, so two focuses never both take one raise.
func (f File) TakePopupHidden() bool {
	return os.Remove(filepath.Join(f.Root, popupHidden)) == nil
}

// opened is the state record of each root and command, and the event file of
// each root, made at their first use. Every File of one root and command
// shares the record, so a surface's surveys are diffed against its own last
// one. Every File of one root shares the event file, whose lines name no
// command, so a conversation is one event a day, whichever value of File
// records it.
var opened = struct {
	sync.Mutex
	records map[recordKey]*record.Writer
	events  map[string]*events.Writer
}{records: map[recordKey]*record.Writer{}, events: map[string]*events.Writer{}}

// recordKey is a root and a command.
type recordKey struct{ root, cmd string }

// stateRecord is the state record of the root and command.
func (f File) stateRecord() *record.Writer {
	opened.Lock()
	defer opened.Unlock()
	key := recordKey{f.Root, f.Cmd}
	w := opened.records[key]
	if w == nil {
		w = record.NewWriter(f.Root, f.Cmd)
		opened.records[key] = w
	}
	return w
}

// eventFile is the event file of the root.
func (f File) eventFile() *events.Writer {
	opened.Lock()
	defer opened.Unlock()
	w := opened.events[f.Root]
	if w == nil {
		w = events.NewWriter(f.Root)
		opened.events[f.Root] = w
	}
	return w
}

// read is the state each root held when this process last read or wrote it.
var read = struct {
	sync.Mutex
	last map[string]*state.State
}{last: map[string]*state.State{}}

// keep records st as the state of the root, in a copy: the caller changes
// its own.
func (f File) keep(st *state.State) {
	read.Lock()
	defer read.Unlock()
	read.last[f.Root] = st.Clone()
}

// kept is the state of the root as last recorded, or an empty one.
func (f File) kept() *state.State {
	read.Lock()
	defer read.Unlock()
	if st := read.last[f.Root]; st != nil {
		return st.Clone()
	}
	return &state.State{}
}

// State is the state on disk, or the one read last. A read that fails writes
// "state load" with root and err, through logging.Repeat, and State goes on
// with the state it read last, or an empty one when it read none. A file
// that does not parse is read as an empty state, and its "state load" err
// says so. The bindings and a shutdown on record are then lost. The next
// write that changes the state replaces the file. The first read that
// succeeds after a failure writes "state load: recovered".
func (f File) State() *state.State {
	st, err := state.Load(f.Root)
	logging.Repeat("state load", "state load", err, "root", f.Root)
	if st == nil {
		return f.kept()
	}
	f.keep(st)
	return st
}

// HoldPress takes the project's press lock, a flock on one file per project
// under the root, so a crash releases it. It waits for another press to
// release it, reports whether it had to, and returns an error only when ctx
// ends first.
//
// A lock file that cannot be opened or locked must not cost the press, so
// the press runs unguarded. That writes "press lock" with root, project and
// err through logging.Repeat, once per project. The first lock taken for that
// project after it writes "press lock: recovered" with root and project.
func (f File) HoldPress(ctx context.Context, p revier.ProjectName) (release func(), waited bool, err error) {
	key := "press lock:" + string(p)
	lock, waited, err := fsutil.Lock(ctx, filepath.Join(f.Root, "press-locks", string(p)+".lock"), 0o644)
	switch cause := ctx.Err(); {
	case err == nil:
		logging.Repeat(key, "press lock", nil, "root", f.Root, "project", p)
		return func() { fsutil.Unlock(lock) }, waited, nil
	case cause != nil && errors.Is(err, cause):
		err := fmt.Errorf("%s: another press holds its lock: %w", p, cause)
		// Written when a press gave up waiting for the lock, so it ran
		// nothing and wrote no "go" line. It carries project and err.
		slog.Error("press lock: gave up waiting", "project", p, "err", err)
		return nil, waited, err
	default:
		logging.Repeat(key, "press lock", err, "root", f.Root, "project", p)
		return func() {}, waited, nil
	}
}

// HoldPopup takes the popup's press lock, a flock on one file under the root,
// so a crash releases it. It waits for another press to release it, and
// returns an error only when ctx ends first.
//
// A lock file that cannot be opened or locked must not cost the press, so
// the press runs unguarded. That writes "popup lock" with root and err through
// logging.Repeat, and the first lock taken after it "popup lock: recovered".
func (f File) HoldPopup(ctx context.Context) (release func(), err error) {
	lock, _, err := fsutil.Lock(ctx, filepath.Join(f.Root, "popup.lock"), 0o644)
	if cause := ctx.Err(); cause != nil && errors.Is(err, cause) {
		return nil, fmt.Errorf("popup: another press holds its lock: %w", cause)
	}
	logging.Repeat("popup lock", "popup lock", err, "root", f.Root)
	if err != nil {
		return func() {}, nil
	}
	return func() { fsutil.Unlock(lock) }, nil
}

// TryTabClose takes the project's tab close lock, a flock on one file per
// project under the root, so a crash releases it. It does not wait, and
// reports false when another process holds it.
//
// A lock file that cannot be opened or locked must not cost the close, so the
// close runs unguarded. That writes "tab close lock" with root, project and
// err through logging.Repeat, once per project.
func (f File) TryTabClose(p revier.ProjectName) (release func(), ok bool) {
	noWait, cancel := context.WithCancel(context.Background())
	cancel()
	lock, _, err := fsutil.Lock(noWait, filepath.Join(f.Root, "tab-close-locks", string(p)+".lock"), 0o644)
	if errors.Is(err, context.Canceled) {
		return nil, false
	}
	logging.Repeat("tab close lock:"+string(p), "tab close lock", err, "root", f.Root, "project", p)
	if err != nil {
		return func() {}, true
	}
	return func() { fsutil.Unlock(lock) }, true
}

// HoldClone takes the lock of a clone into path, a flock on one file per path
// under the root, so a crash releases it. It waits for another clone to release
// it, and returns an error only when ctx ends first.
//
// The file has text from here to a release that is done, so the next holder
// finds it after a clone that failed, and after a revier that ended while its
// git still ran.
//
// A lock file that cannot be opened or locked must not cost the clone, so the
// clone runs unguarded. One that cannot be written still locks, and the next
// holder is not told. Both write "clone lock" with root, path and err through
// logging.Repeat, once per path, and the first lock that is whole after it writes
// "clone lock: recovered" with root and path.
func (f File) HoldClone(ctx context.Context, path string) (release func(done bool), unfinished bool, err error) {
	lock, _, err := fsutil.Lock(ctx, f.cloneLock(path), 0o644)
	if cause := ctx.Err(); cause != nil && errors.Is(err, cause) {
		return nil, false, fmt.Errorf("%s: another clone holds its lock: %w", path, cause)
	}
	if err != nil {
		logging.Repeat("clone lock:"+path, "clone lock", err, "root", f.Root, "path", path)
		return func(bool) {}, false, nil
	}
	if info, err := lock.Stat(); err == nil {
		unfinished = info.Size() > 0
	}
	_, err = lock.WriteAt([]byte("unfinished\n"), 0)
	logging.Repeat("clone lock:"+path, "clone lock", err, "root", f.Root, "path", path)
	return func(done bool) {
		if done {
			_ = lock.Truncate(0)
		}
		fsutil.Unlock(lock)
	}, unfinished, nil
}

// Cloning reports whether a clone holds path's lock. One that runs unguarded is
// not seen.
func (f File) Cloning(path string) bool { return fsutil.Locked(f.cloneLock(path)) }

// Unfinished reports whether the last holder of path's clone lock was not done
// with path, or holds it still. A clone that ran unguarded is not seen.
func (f File) Unfinished(path string) bool {
	info, err := os.Stat(f.cloneLock(path))
	return err == nil && info.Size() > 0
}

// cloneLock names path's lock file by a digest: a path can be longer than a
// file name.
func (f File) cloneLock(path string) string {
	return filepath.Join(f.Root, "clone-locks", fmt.Sprintf("%x.lock", sha256.Sum256([]byte(filepath.Clean(path)))))
}

// Update applies a change to the state on disk and returns the state after
// it. apply reports whether it changed anything; it runs under the lock, so
// it does no I/O. A change that could not be started changed nothing, and
// the state after it is the one on disk: a caller that keeps what Update
// returns must not lose its bindings to a lock it could not take.
//
// A failed update writes "state update" with root and err, through
// logging.Repeat. A save that failed returns the changed state, which the
// root does not hold. The first update that succeeds after a failure writes
// "state update: recovered". A file that does not parse logs "state load",
// as State describes, and the change applies to an empty state.
func (f File) Update(apply func(*state.State) bool) *state.State {
	changed := false
	var before *state.ShutDown
	var was *state.State
	st, err := state.Update(f.Root, func(st *state.State) bool {
		before, was = st.ShutDown, st.Clone()
		changed = apply(st)
		return changed
	})
	if errors.Is(err, state.ErrCorrupt) {
		logging.Repeat("state load", "state load", err, "root", f.Root)
		err = nil
	}
	logging.Repeat("state update", "state update", err, "root", f.Root)
	if err != nil && f.Failed != nil {
		f.Failed(err)
	}
	if st == nil {
		return f.State()
	}
	// Only a state that was saved is what the root holds: what apply did to
	// one it reported as unchanged is not in the file.
	if changed && err == nil {
		f.keep(st)
		logShutDown(before, st.ShutDown)
		f.stateRecord().Write(changes(was, st)...)
	}
	return st
}

// logShutDown says when a write set or ended the full shutdown on record.
// Every write goes through here, so one line covers the shutdown that sets
// it, a second one that sets it over the first, and each open that ends it.
//
// "shutdown state set" carries at and the session the shutdown saved, empty
// when it made no save; a full shutdown writes the record after its save, and
// none when it keeps an earlier one (app.Close).
// "shutdown state cleared" carries set_at, the at of the record that ended:
// something opened, the person reached a workspace an agent had started, a
// restore started, the start dialog started fresh, or a
// cancel or a second ctrl+c took the record back because its shutdown left a
// step not reached.
func logShutDown(before, after *state.ShutDown) {
	switch {
	case after != nil && after != before:
		slog.Info("shutdown state set", "at", after.At, "session", after.Session)
	case before != nil && after == nil:
		slog.Info("shutdown state cleared", "set_at", before.At)
	}
}

// changes is what a write did, as lines of the state record (decisions/0151):
// the project it selected, the run of a command target it recorded, and each
// target it bound or unbound. Every write goes through here, so one place covers
// a landing, a claim, a run, a rename and a prune, in every process that writes
// the state.
func changes(was, is *state.State) []record.Line {
	var out []record.Line
	if is.Current != was.Current {
		out = append(out, record.Line{Kind: record.KindProjectSelected, Project: is.Current, From: string(was.Current)})
	}
	if run := is.LastRun; run != nil && (was.LastRun == nil || *run != *was.LastRun) {
		out = append(out, record.Line{Kind: record.KindRan, Project: run.Project, Target: run.Target, Host: run.Focused.Host, Ref: run.Focused.ID})
	}
	for _, p := range record.SortedKeys(was.Bound, is.Bound) {
		for _, t := range record.SortedKeys(was.Bound[p], is.Bound[p]) {
			from, bound := was.Bound[p][t]
			to, binds := is.Bound[p][t]
			moved := !sameRef(from, to)
			if bound && (!binds || moved) {
				out = append(out, record.Line{Kind: record.KindUnbound, Project: p, Target: t, Host: from.Host, Ref: from.ID})
			}
			if binds && (!bound || moved) {
				out = append(out, record.Line{Kind: record.KindBound, Project: p, Target: t, Host: to.Host, Ref: to.ID})
			}
		}
	}
	for i := range out {
		out[i].By = record.ByDid
	}
	return out
}

// sameRef reports two refs to one instance: a title it had then is no other
// instance.
func sameRef(a, b revier.TargetRef) bool { return a.Host == b.Host && a.ID == b.ID }

// Record appends one event to the event file under the root.
func (f File) Record(e revier.Event) { f.eventFile().Record(e) }

// Note appends one line to the state record under the root, as one an
// operation did when it says nothing else.
func (f File) Note(l record.Line) {
	if l.By == "" {
		l.By = record.ByDid
	}
	f.stateRecord().Write(l)
}

// Saw appends what a surface's survey saw to the state record under the root
// (record.Writer.Saw).
func (f File) Saw(seen record.Seen) { f.stateRecord().Saw(seen) }

// Sessions records the conversation each surveyed agent holds, as events in
// the file under the root (events.Writer.Sessions).
func (f File) Sessions(views []revier.ProjectView) { f.eventFile().Sessions(views) }
