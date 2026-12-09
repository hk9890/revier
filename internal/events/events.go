// Package events writes and reads revier's event file: one JSON line per
// thing revier did in a project, appended to events.jsonl under the state root
// and never pruned (decisions/0112). The log beside it is for diagnosis and
// is gone after two weeks; this file is what `revier events` prints, and what
// a count of how a project was used is made from.
//
// A Writer appends to the file under one state root. The ledger keeps one for
// each root and command: its Record writes the operation that did the thing,
// and its Sessions the conversations a surface's survey saw.
package events

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/pkg/revier"
)

// Path is where the file is.
func Path(stateRoot string) string { return filepath.Join(stateRoot, "events.jsonl") }

var now = time.Now

// Writer appends events to the file under one state root. It is safe for
// concurrent use. A Writer with no root writes nothing.
type Writer struct {
	mu   sync.Mutex
	file string
	// seen is the conversations recorded on day. It starts empty on each new
	// day, so a surface left open for months holds one day of them.
	day  string
	seen map[sighting]bool
}

// NewWriter is a writer to the file under stateRoot. With no root it writes
// nothing.
func NewWriter(stateRoot string) *Writer {
	w := &Writer{seen: map[sighting]bool{}}
	if stateRoot != "" {
		w.file = Path(stateRoot)
	}
	return w
}

// Record appends one event, stamped with the time when it carries none. An
// event that cannot be written costs the record, not the operation it is of.
func (w *Writer) Record(e revier.Event) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.record(e)
}

func (w *Writer) record(e revier.Event) {
	if w.file == "" {
		return
	}
	if e.Time.IsZero() {
		e.Time = now()
	}
	if err := fsutil.AppendJSONLine(w.file, e); err != nil {
		// Logs "event" at WARN with event, project and err, one line for
		// each event that cannot be appended.
		slog.Warn("event", "event", e.Kind, "project", e.Project, "err", err)
	}
}

// sighting is one conversation seen in one project.
type sighting struct {
	project revier.ProjectName
	session revier.SessionID
}

// Sessions records the conversation each surveyed agent holds, as an
// EventAgentSession: once per writer when it is first seen, and once more on
// each later day it is seen again, so a read of the last days finds every
// conversation that was alive in them. It is called every refresh, and writes
// only for what is new.
//
// The directory is the agent's own, else the project's: a view names an
// agent's directory only when it is not the project's.
func (w *Writer) Sessions(views []revier.ProjectView) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == "" {
		return
	}
	at := now()
	if today := at.Format(time.DateOnly); today != w.day {
		w.day, w.seen = today, map[sighting]bool{}
	}
	for _, v := range views {
		for _, a := range v.Agents {
			if a.State.Session == "" {
				continue
			}
			key := sighting{project: v.Project.Name, session: a.State.Session}
			if w.seen[key] {
				continue
			}
			w.seen[key] = true
			dir := a.State.Dir
			if dir == "" && v.Project.Remote == nil {
				dir = v.Project.Path
			}
			w.record(revier.Event{
				Time: at, Kind: revier.EventAgentSession, Project: v.Project.Name,
				Agent: a.State.Harness, Session: a.State.Session, Dir: dir,
			})
		}
	}
}

// Read returns the events recorded at since or later, in the order they were
// written. No file is no events. A line that is not an event, of whatever
// length, is skipped and logged: the file is appended to by every process,
// for years, and one bad line must not cost the rest.
func Read(stateRoot string, since time.Time) ([]revier.Event, error) {
	var out []revier.Event
	err := fsutil.ReadJSONLines(Path(stateRoot), func(e revier.Event, _ []byte) {
		if !e.Time.Before(since) {
			out = append(out, e)
		}
	}, func(n int, err error) {
		// Logs "event line skipped" at WARN, one line for each line of the
		// file that is not blank and is not an event, with line, its number
		// from 1, and err.
		slog.Warn("event line skipped", "line", n, "err", err)
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return out, err
}
