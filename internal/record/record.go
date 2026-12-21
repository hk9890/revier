// Package record writes and reads revier's state record: what revier did and
// what a surface saw, one JSON line each, appended to a file per day under
// $STATE/record and never pruned. `revier state` replays
// it to say what was open at a moment.
//
// It is kept apart from the event file (decisions/0151): a reader counts
// those lines as uses, and a failure or a closed window is no use of a
// project. An operation records what it did, failed or not. A surface records
// what it saw, as the difference between two of its own surveys, and a save
// that app.store makes records a snapshot of the survey it was made from.
//
// A Writer appends to the record under one state root. The ledger keeps one
// for each root and command, so every write of a process to one root shares
// one Observer.
package record

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/pkg/revier"
)

// By says whose a line is: an operation of the writing process did it, or a
// survey saw it, a surface's or the one a save was made from.
const (
	ByDid = "did"
	BySaw = "saw"
)

// The kinds a survey writes, as "saw" lines. A surface's surveys write them
// through Saw; a save that app.store makes writes a snapshot of its own. With
// no surface running, only such a save writes a "saw" line.
//
// A hidden popup writes the lines of a survey or a round already out at the
// hide, then none, KindSurvey included, until its next raise. A launch coming
// up keeps this machine's survey going, but starts no round to a linked host.
// A change made meanwhile carries the time of the next survey of its scope
// after the raise. With no other surface surveying the scope, a replay calls
// it stale in between.
const (
	// KindSnapshot is a whole survey of one scope, Machine, in Seen: at the
	// first survey a surface makes of it, the first of a day, and one that
	// sees another project list (Observer.Saw), and at each save app.store
	// makes, with Saved. A last-seen save, and a save that failed, write none.
	// Every other kind of this block but KindSurvey is one change since the
	// surface's last survey of the scope.
	KindSnapshot       = "snapshot"
	KindInstanceOpened = "instance opened"
	KindInstanceClosed = "instance closed"
	KindTargetOpened   = "target opened"
	KindTargetClosed   = "target closed"
	KindAgentOpened    = "agent opened"
	KindAgentClosed    = "agent closed"
	// KindAgentSession is an agent in the same panel whose harness,
	// conversation, directory or named agent changed. It is not the event
	// file's "agent session".
	KindAgentSession = "agent session"
	// KindHostUnreachable is a host of the scope that stopped listing (host),
	// a linked host that stopped answering, or a link it stopped answering
	// for (project), with err; KindHostBack is one that answers again. Until
	// then a replay keeps what was last seen of it, marked unknown (carry).
	KindHostUnreachable = "host unreachable"
	KindHostBack        = "host back"
	// KindSurvey is a survey that saw no change, written once a scope went a
	// Beat, five minutes, with no line. A replay calls a scope with no line
	// for Stale, six minutes, unknown.
	KindSurvey = "survey"
)

// The kinds an operation writes, as "did" lines, each with err when it
// failed.
const (
	KindGo       = "go"
	KindGoAgent  = "go agent"
	KindAgentNew = "agent new"
	KindShellNew = "shell new"
	KindAction   = "action"
	KindAttach   = "attach"
	KindClone    = "clone"
	// KindCloneCancelled is a clone its caller, or revier's end, cancelled
	// before git was done, with project and dir, and no err: it did not fail, and git
	// removed what it had cloned. A clone git was done with before the
	// cancel is a KindClone.
	KindCloneCancelled  = "clone cancelled"
	KindClose           = "close"
	KindShutdown        = "shutdown"
	KindShutdownRefused = "shutdown refused"
	KindRestoreStep     = "restore step"
	KindSessionRestored = "session restored"
	KindSessionSaved    = "session saved"
	KindProjectCreated  = "project created"
	KindProjectLinked   = "project linked"
	KindProjectRenamed  = "project renamed"
	KindProjectDeleted  = "project deleted"
	// KindProjectSelected is a change of the current project, with project
	// and from, the one before. A write records it whenever the current
	// project differs from the one the state file held: a press, a run of a
	// command target, a tab opened with the focus, a focus of an agent, a
	// restore, or a rename or delete of the current project sets it.
	KindProjectSelected = "project selected"
	KindBound           = "bound"
	KindUnbound         = "unbound"
	KindAttached        = "attached"
	KindDetached        = "detached"
	// KindRan is a run of a command target that moved the focus, with
	// project, target, and the host and ref the focus moved to. A write
	// records it only when it differs from the run the state file held. It
	// opens nothing: a replay lists it among what was done since this
	// machine's last survey, and holds no target open for it.
	KindRan = "ran"
)

// Line is one line of the record. Machine is the linked host a line is
// about, empty for this machine; Host is the revier host (kitty, gnome, hc)
// and Ref the instance on it. Pid and Cmd are the log's, so a line
// joins with the log of the process that wrote it.
type Line struct {
	Time     time.Time          `json:"time"`
	Kind     string             `json:"kind"`
	By       string             `json:"by"`
	Pid      int                `json:"pid,omitempty"`
	Cmd      string             `json:"cmd,omitempty"`
	Machine  string             `json:"machine,omitempty"`
	Host     string             `json:"host,omitempty"`
	Ref      string             `json:"ref,omitempty"`
	Title    string             `json:"title,omitempty"`
	Project  revier.ProjectName `json:"project,omitempty"`
	Target   revier.TargetName  `json:"target,omitempty"`
	Attached bool               `json:"attached,omitempty"`
	Tab      bool               `json:"tab,omitempty"`
	Window   bool               `json:"window,omitempty"`
	Panel    revier.PanelID     `json:"panel,omitempty"`
	Harness  string             `json:"harness,omitempty"`
	Session  revier.SessionID   `json:"session,omitempty"`
	Dir      string             `json:"dir,omitempty"`
	Agent    string             `json:"agent,omitempty"`
	Launched bool               `json:"launched,omitempty"`
	Action   string             `json:"action,omitempty"`
	// From is the name a rename or a selection left.
	From string `json:"from,omitempty"`
	// Saved is the session a save wrote or a restore opened. A save's own
	// snapshot carries it too.
	Saved    string            `json:"saved,omitempty"`
	Reason   session.Reason    `json:"reason,omitempty"`
	Err      string            `json:"err,omitempty"`
	Counts   map[string]int    `json:"counts,omitempty"`
	Agents   []Outcome         `json:"agents,omitempty"`
	Projects []session.Project `json:"projects,omitempty"`
	Seen     *Seen             `json:"seen,omitempty"`
}

// Failed is the line with why its operation failed, or the line as it is
// when err is nil.
func (l Line) Failed(err error) Line {
	if err != nil {
		l.Err = err.Error()
	}
	return l
}

// Outcome is what a restore step did with one agent.
type Outcome struct {
	Harness string           `json:"harness,omitempty"`
	Session revier.SessionID `json:"session,omitempty"`
	Dir     string           `json:"dir,omitempty"`
	Agent   string           `json:"agent,omitempty"`
	// As is the named agent a restore chose for an agent recorded with none.
	As      string `json:"as,omitempty"`
	Outcome string `json:"outcome,omitempty"`
}

// Seen is what one survey saw of one scope: this machine when Machine is
// empty, else one linked host. Projects is every project loaded here, or for
// a linked host the links to it. Hosts is the hosts that listed; Unlisted
// says why each other one did not, Unreachable why the linked host gave no
// answer, and Unknown why it gave none for a link. What they hold is not in
// the survey, and is not gone.
type Seen struct {
	Machine string `json:"machine,omitempty"`
	// Current is the project selected here, so a replay that starts at a
	// snapshot knows it without the line that selected it.
	Current     revier.ProjectName            `json:"current,omitempty"`
	Projects    []revier.ProjectName          `json:"projects,omitempty"`
	Hosts       []string                      `json:"hosts,omitempty"`
	Unlisted    map[string]string             `json:"unlisted,omitempty"`
	Unreachable string                        `json:"unreachable,omitempty"`
	Unknown     map[revier.ProjectName]string `json:"unknown,omitempty"`
	Instances   []Instance                    `json:"instances,omitempty"`
	Targets     []Target                      `json:"targets,omitempty"`
	Agents      []Agent                       `json:"agents,omitempty"`
}

// Instance is one window, terminal or session a host listed.
type Instance struct {
	Host  string `json:"host"`
	Ref   string `json:"ref"`
	Title string `json:"title,omitempty"`
}

// Target is a target open on an instance, or an instance attached to a
// project by hand, which has no target name. Tab is a tab target that comes
// back with the instance that holds it, so a save records no step for it.
// Window is an instance of a host other than the runtime, which a save
// records no step for either (decisions/0214).
type Target struct {
	Project  revier.ProjectName `json:"project,omitempty"`
	Target   revier.TargetName  `json:"target,omitempty"`
	Host     string             `json:"host"`
	Ref      string             `json:"ref"`
	Attached bool               `json:"attached,omitempty"`
	Tab      bool               `json:"tab,omitempty"`
	Window   bool               `json:"window,omitempty"`
}

// Agent is an agent in a panel of an instance. Agent is the named agent the
// panel runs.
type Agent struct {
	Project revier.ProjectName `json:"project"`
	Host    string             `json:"host,omitempty"`
	Ref     string             `json:"ref,omitempty"`
	Panel   revier.PanelID     `json:"panel,omitempty"`
	Harness string             `json:"harness,omitempty"`
	Session revier.SessionID   `json:"session,omitempty"`
	Dir     string             `json:"dir,omitempty"`
	Agent   string             `json:"agent,omitempty"`
}

// Dir is where the day files are under the state root.
func Dir(stateRoot string) string { return filepath.Join(stateRoot, "record") }

// day is the name of the file a line at t goes to: the date where t was
// taken, so a line and the file it is in agree on the day.
func day(t time.Time) string { return t.Format(time.DateOnly) }

var now = time.Now

// Writer appends lines to the record under one state root, each stamped with
// this process and the command it was made for. It is safe for concurrent
// use. A Writer with no root writes nothing.
type Writer struct {
	mu       sync.Mutex
	dir      string
	pid      int
	cmd      string
	observer *Observer
}

// NewWriter is a writer to the record under stateRoot, with cmd as the log
// names the process. With no root it writes nothing.
func NewWriter(stateRoot, cmd string) *Writer {
	w := &Writer{pid: os.Getpid(), cmd: cmd, observer: NewObserver()}
	if stateRoot != "" {
		w.dir = Dir(stateRoot)
	}
	return w
}

// Write appends the lines, each stamped with this process and with the time
// when it carries none. A line that cannot be written costs that line, not
// the operation it is of.
func (w *Writer) Write(lines ...Line) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.write(lines)
}

// Saw records what a surface's survey saw of each scope: the difference from
// the writer's last survey of that scope, a snapshot, or nothing
// (Observer.Saw).
func (w *Writer) Saw(seen ...Seen) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.dir == "" {
		return
	}
	at := now()
	for _, s := range seen {
		w.write(w.observer.Saw(s, at))
	}
}

func (w *Writer) write(lines []Line) {
	if w.dir == "" {
		return
	}
	for _, l := range lines {
		if l.Time.IsZero() {
			l.Time = now()
		}
		l.Pid, l.Cmd = w.pid, w.cmd
		// A line that cannot be appended logs "record" at WARN with kind and err,
		// once per distinct err of a run of failures, and the next append that
		// succeeds logs "record: recovered" at INFO (logging.Repeat). The
		// operation goes on.
		logging.Repeat("record", "record", fsutil.AppendJSONLine(filepath.Join(w.dir, day(l.Time)+".jsonl"), l), "kind", l.Kind)
	}
}

// Read returns what a replay at at needs, sorted by time: the lines of at's
// day file, and of each earlier one back to the first that holds a snapshot
// of this machine at or before at. With none, it reads every file. No
// directory is no lines. A line that is not one is skipped and logged: the
// files are appended to by every process, and one bad line must not cost the
// rest.
func Read(stateRoot string, at time.Time) ([]Line, error) {
	entries, err := os.ReadDir(Dir(stateRoot))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var days []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".jsonl")
		if ok && !e.IsDir() && name <= day(at) {
			days = append(days, name)
		}
	}
	slices.Sort(days)
	var out []Line
	for i := len(days) - 1; i >= 0; i-- {
		lines, err := readDay(filepath.Join(Dir(stateRoot), days[i]+".jsonl"))
		if err != nil {
			return nil, err
		}
		out = append(lines, out...)
		if slices.ContainsFunc(lines, func(l Line) bool { return snapshotHere(l) && !l.Time.After(at) }) {
			break
		}
	}
	slices.SortStableFunc(out, func(a, b Line) int { return a.Time.Compare(b.Time) })
	return out, nil
}

func snapshotHere(l Line) bool { return l.Kind == KindSnapshot && l.Machine == "" }

func readDay(path string) ([]Line, error) {
	var out []Line
	err := fsutil.ReadJSONLines(path, func(l Line, _ []byte) {
		out = append(out, l)
	}, func(n int, err error) {
		// A line that does not decode is skipped with one WARN
		// "record line skipped": file, the base name of the day file, line, its
		// number from 1, and err. A blank line is skipped and writes nothing.
		slog.Warn("record line skipped", "file", filepath.Base(path), "line", n, "err", err)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
