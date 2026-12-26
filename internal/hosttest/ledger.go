package hosttest

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// FakeLedger is an in-memory core.Ledger: the state of one test, and every
// launch, landing, event and line written to it, in order. It hands out
// clones, as the state file does, so a state read earlier is not changed by a
// later write, and a change to a state read is not stored. The zero value is
// an empty ledger.
type FakeLedger struct {
	mu    sync.Mutex
	popup sync.Mutex // the popup's press lock

	// Stored is the state the ledger holds. A test sets it before the core
	// runs and reads it after.
	Stored state.State
	// Writes records each launch and each landing an Update stored, as
	// "launched <project>/<target>" and "landed <project>/<target>".
	Writes []string
	// Events records every event, as it was recorded.
	Events []revier.Event
	// Notes records every line noted, stamped and attributed as Note says.
	Notes []record.Line
	// Seen records every scope a survey saw, in the order Saw was told.
	Seen []record.Seen
	// Surveyed records the views of each call of Sessions.
	Surveyed [][]revier.ProjectView
	// PopupHidden is the mark MarkPopupHidden sets and TakePopupHidden takes.
	PopupHidden bool
	// Waited makes HoldPress report a press that waited for another.
	Waited bool
	// Filling is the path Cloning reports a clone of.
	Filling string
	// HalfCloned is the path Unfinished reports a clone of.
	HalfCloned string
	// HoldErr makes HoldPress fail, as a press whose context ends while
	// another press holds the lock.
	HoldErr error
}

// State is a clone of Stored.
func (l *FakeLedger) State() *state.State {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Stored.Clone()
}

// Update applies the change to a clone of Stored, and stores it when apply
// reports a change.
func (l *FakeLedger) Update(apply func(*state.State) bool) *state.State {
	l.mu.Lock()
	defer l.mu.Unlock()
	if st := l.Stored.Clone(); apply(st) {
		if st.Launch != nil && (l.Stored.Launch == nil || *st.Launch != *l.Stored.Launch) {
			l.Writes = append(l.Writes, fmt.Sprintf("launched %s/%s", st.Launch.Project, st.Launch.Target))
		}
		var landed []string
		for p, targets := range st.Bound {
			for t, ref := range targets {
				if l.Stored.Bound[p][t] != ref {
					landed = append(landed, fmt.Sprintf("landed %s/%s", p, t))
				}
			}
		}
		// Sorted: the maps hold no order, and Writes promises one.
		slices.Sort(landed)
		l.Writes = append(l.Writes, landed...)
		l.Stored = *st
	}
	return l.Stored.Clone()
}

// HoldPress takes no lock, and reports Waited, or fails with HoldErr.
func (l *FakeLedger) HoldPress(context.Context, revier.ProjectName) (func(), bool, error) {
	if l.HoldErr != nil {
		return nil, l.Waited, l.HoldErr
	}
	return func() {}, l.Waited, nil
}

// HoldPopup waits for the press that holds the popup's lock, or for the end of
// ctx, as the file's does.
func (l *FakeLedger) HoldPopup(ctx context.Context) (func(), error) {
	for !l.popup.TryLock() {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Millisecond):
		}
	}
	return l.popup.Unlock, nil
}

// TryTabClose takes no lock.
func (l *FakeLedger) TryTabClose(revier.ProjectName) (func(), bool) {
	return func() {}, true
}

// HoldClone takes no lock.
func (l *FakeLedger) HoldClone(context.Context, string) (func(bool), bool, error) {
	return func(bool) {}, false, nil
}

// Cloning reports Filling.
func (l *FakeLedger) Cloning(path string) bool {
	return l.Filling != "" && path == l.Filling
}

// Unfinished reports HalfCloned.
func (l *FakeLedger) Unfinished(path string) bool {
	return l.HalfCloned != "" && path == l.HalfCloned
}

func (l *FakeLedger) Record(e revier.Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.Events = append(l.Events, e)
}

// Recorded is every event recorded so far, each with no time, so a test
// compares what happened and not when.
func (l *FakeLedger) Recorded() []revier.Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := slices.Clone(l.Events)
	for i := range out {
		out[i].Time = time.Time{}
	}
	return out
}

// Note stamps a line with no time with now, and a line with no By as one an
// operation did.
func (l *FakeLedger) Note(n record.Line) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n.Time.IsZero() {
		n.Time = time.Now()
	}
	if n.By == "" {
		n.By = record.ByDid
	}
	l.Notes = append(l.Notes, n)
}

func (l *FakeLedger) Saw(seen record.Seen) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.Seen = append(l.Seen, seen)
}

func (l *FakeLedger) Sessions(views []revier.ProjectView) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.Surveyed = append(l.Surveyed, views)
}

// Noted is every line noted so far, of the kinds given or of every kind.
func (l *FakeLedger) Noted(kinds ...string) []record.Line {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []record.Line
	for _, n := range l.Notes {
		if len(kinds) == 0 || slices.Contains(kinds, n.Kind) {
			out = append(out, n)
		}
	}
	return out
}

func (l *FakeLedger) MarkPopupHidden() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.PopupHidden = true
	return nil
}

func (l *FakeLedger) TakePopupHidden() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	was := l.PopupHidden
	l.PopupHidden = false
	return was
}
