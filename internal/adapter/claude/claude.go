// Package claude implements the AgentProbe for Claude Code, and holds the
// command line that starts it as revier's assistant (Assist).
//
// The state is Claude Code's own word, read from `claude agents --json`: every
// live session with the pid of its process and its status. A panel is matched
// to its session by pid and nothing else.
// No SessionStart hook supplies the id: the listing needs no install, names
// agents already running, and tells two agents in one repository apart.
//
// The listing costs a process, and a survey runs every second. So the probe
// keeps the last answer and runs the command again only when an answer may
// have changed: when a file under the sessions directory was written, added or
// removed since the last run, or when the answer is MaxAge old. Claude Code
// rewrites its session file on every status change. Only the files' times are
// read; their content is not an interface, and a Claude Code that stops
// touching them costs the state, and the conversation a save records, MaxAge
// of delay and nothing else. Running is the exception and runs the command
// each time: it is asked once for a resume, and a kept answer can miss an agent
// started since.
//
// An OSC 7501 record that Claude Code sends to its terminal, which the
// runtime keeps on the panel, gives the status over the listing's in any
// panel: Claude Code's own record, and no other program's, as terraform's in
// the same shell tab (decisions/0228).
//
// The record's text is the agent's message, the line in which Claude Code says
// what a turn came to. Each report replaces its record whole, so the text is of
// the status beside it: a working record carries the step the agent is on, or
// none.
//
// The pane title supplies the activity line only: the listing names a session
// but carries no summary of the turn. The title is no state signal: it does
// not always reach revier, and an agent at a permission prompt then shows idle.
package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/pkg/revier"
)

const (
	// glyphAtRest is U+2733, the marker Claude shows while it is not working.
	glyphAtRest = '✳'

	// DefaultTitle is what Claude titles its pane before it has a summary of
	// the session to show, and what the built-in assistant's panel is titled
	// before Claude titles it. It names the tool, not what the tool is doing.
	DefaultTitle = "Claude Code"

	// App is the app Claude Code names itself by in its OSC 7501 records.
	App = "claude-code"
)

// MaxAge is the longest a listing is used without running the command again,
// for a change the sessions directory did not show.
const MaxAge = 10 * time.Second

// Probe reads Claude Code panels. The zero value is ready to use; it holds the
// last listing, so it is shared by pointer.
type Probe struct {
	// clock is replaced by tests to pin the listing's age. Nil
	// means time.Now.
	clock func() time.Time

	// agents returns what `claude agents --json` prints. Tests replace it to
	// answer without Claude Code installed. Nil runs the command.
	agents func(ctx context.Context) ([]byte, error)

	// SessionsDir is where Claude Code keeps a file per live session. Empty
	// means $CLAUDE_CONFIG_DIR/sessions, or ~/.claude/sessions without it.
	SessionsDir string

	// mu is held while the command runs. Detail does not take it, so a read of
	// what the agents said never waits for a listing.
	mu    sync.Mutex
	at    time.Time
	stamp map[string]time.Time // the sessions directory at the last run

	kept atomic.Pointer[keptListing] // the last run that ended, nil before one did

	readsMu sync.Mutex
	reads   map[string]read  // the last read of a session's transcript, by session
	found   map[string]sweep // what the look for a transcript not under its cwd came to, by session
}

// keptListing is what the last run of the command that ended answered.
type keptListing struct {
	sessions map[int]listedSession // by pid
	err      error
}

// listedSession is one entry of `claude agents --json`. A background session
// has no pid, and no pane to be in.
type listedSession struct {
	PID       int    `json:"pid"`
	SessionID string `json:"sessionId"`
	Status    string `json:"status"`
	Cwd       string `json:"cwd"`
	// Name is the session's name, the one Claude Code's peer messages
	// address it by.
	Name string `json:"name"`
}

func (p *Probe) Name() string { return "claude" }

// ReadsPromptWhileWorking is true: Claude Code queues a prompt submitted
// during a turn and reads it after the tool call it is in (revier.Steerable).
func (p *Probe) ReadsPromptWhileWorking() bool { return true }

// Match recognises a Claude pane by its foreground command.
func (p *Probe) Match(panel revier.Panel) bool {
	return panel.Runs("claude") || panel.Runs("claude-code")
}

// Inspect reports the status of the panel's leading record of Claude Code,
// else the one the listing gives the panel's process. A panel with neither is
// unknown: Claude is running there, but revier cannot see what it does. The
// message is that record's, and for an idle agent with none, that of the
// result the person has seen (revier.SeenResult).
func (p *Probe) Inspect(ctx context.Context, panel revier.Panel) (revier.AgentState, error) {
	listed, _, err := p.load(ctx)
	if err != nil {
		return revier.AgentState{}, err
	}
	state := revier.AgentState{Harness: "claude", Activity: Activity(panel.Title)}
	if s, ok := listed[panel.PID]; ok {
		state.Status, state.Dir, state.Session, state.Name = Status(s.Status), s.Cwd, revier.SessionID(s.SessionID), s.Name
		state.Mention = Mention(s.Name)
		logStatus(panel, s, state.Status)
	}
	own := func(r revier.ProgramStatus) bool { return r.App == App }
	if r, ok := revier.Leading(panel.ProgramStatus, own); ok {
		state.Status, _ = r.Status()
		state.Message = plain.OneLine(r.Msg)
	}
	if state.Status == revier.StatusIdle && state.Message == "" {
		state.Message = plain.OneLine(revier.SeenResult(panel, own).Msg)
	}
	return state, nil
}

// Mention is how a prompt to another Claude Code session names this one to
// send it a message: `@` and the name, in double quotes when it holds a
// character other than an ASCII letter or digit, a dot, a dash or an
// underscore, as a name with a space does. Claude Code's documentation names
// no exact set, and a quoted name is read whole. An empty name has none, and
// so has a name with a double quote in it: the documentation gives no escape,
// and the quote would end the mention early.
func Mention(name string) string {
	if name == "" || strings.ContainsRune(name, '"') {
		return ""
	}
	if strings.IndexFunc(name, func(r rune) bool {
		return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-", r)
	}) < 0 {
		return "@" + name
	}
	return `@"` + name + `"`
}

// maxLoggedStatus is how many characters of a quoted status a log line keeps.
const maxLoggedStatus = 48

// logStatus writes a Warn "probe" for a listed status revier does not know,
// once per session and different err, with probe, panel, agent_pid, the
// agent's process, and err, which holds the status quoted and cut. The
// session's next known status writes "probe: recovered", so a status that
// comes and goes writes both each time. A session that ends first writes no
// "probe: recovered". Each `revier list` process has its own memory, so a
// script that runs it again and again writes a Warn each time. The key holds
// the session because the system can reuse a pid.
// Inspect still returns no error, so the state keeps the session's directory,
// id and name.
//
// A session with no status yet is unknown and writes nothing, neither a Warn
// nor a "probe: recovered": Claude Code lists a session as it starts and
// gives it a status about a second later, so every agent a restore or
// `revier agent new` starts passes through it. The Warn is for a status name
// Claude Code adds, which an empty one is not, and the session is not known
// again until it has a status.
func logStatus(panel revier.Panel, s listedSession, status revier.Status) {
	if s.Status == "" {
		return
	}
	var err error
	if status == revier.StatusUnknown {
		quoted := []rune(strconv.Quote(s.Status))
		err = fmt.Errorf("claude agents --json: unrecognised status %s", string(quoted[:min(len(quoted), maxLoggedStatus)]))
	}
	key := "probe\x00claude\x00status\x00" + strconv.Itoa(s.PID) + "\x00" + s.SessionID
	logging.Repeat(key, "probe", err, "probe", "claude", "panel", panel.ID, "agent_pid", s.PID)
}

// Status maps a listed status. A value Claude Code adds later is unknown, not
// idle: a new status is more likely a new way to wait than a new way to rest.
func Status(listed string) revier.Status {
	switch listed {
	case "busy":
		return revier.StatusWorking
	case "waiting":
		return revier.StatusBlocked
	case "idle":
		return revier.StatusIdle
	}
	return revier.StatusUnknown
}

// load returns the last listing, running the command again when the
// sessions directory changed or the listing is MaxAge old. The directory is
// read before the command runs, so a change made while it runs is seen by the
// next call.
//
// A run the caller's context cut short is not kept: it says the caller ran
// out of time, not what Claude Code answers, and kept it would blank every
// agent until MaxAge. Its error wraps the context's, so the caller can tell
// a run it cut from a run that failed: the command killed at the deadline
// says only "signal: killed".
//
// ran says whether the answer comes from a run this call made rather than
// from the last one kept.
func (p *Probe) load(ctx context.Context) (listed map[int]listedSession, ran bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	stamp := p.readStamp()
	if k := p.kept.Load(); k != nil && p.now().Sub(p.at) < MaxAge && sameStamp(stamp, p.stamp) {
		return k.sessions, false, k.err
	}
	listed, err = p.list(ctx)
	if err != nil && ctx.Err() != nil {
		if !errors.Is(err, ctx.Err()) {
			err = fmt.Errorf("%w: %w", ctx.Err(), err)
		}
		return nil, true, err
	}
	p.kept.Store(&keptListing{sessions: listed, err: err})
	p.at, p.stamp = p.now(), stamp
	if err == nil {
		p.forget(listed)
	}
	return listed, true, err
}

// readStamp is the modification time of every file in the sessions directory.
// A directory that cannot be read is empty, which leaves MaxAge to notice.
func (p *Probe) readStamp() map[string]time.Time {
	entries, err := os.ReadDir(p.sessionsDir())
	if err != nil {
		return nil
	}
	stamp := make(map[string]time.Time, len(entries))
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			stamp[e.Name()] = info.ModTime()
		}
	}
	return stamp
}

func sameStamp(a, b map[string]time.Time) bool {
	if len(a) != len(b) {
		return false
	}
	for name, t := range a {
		if u, ok := b[name]; !ok || !u.Equal(t) {
			return false
		}
	}
	return true
}

func (p *Probe) sessionsDir() string {
	if p.SessionsDir != "" {
		return p.SessionsDir
	}
	if dir := configDir(); dir != "" {
		return filepath.Join(dir, "sessions")
	}
	return ""
}

// configDir is the directory Claude Code keeps its own files in:
// $CLAUDE_CONFIG_DIR, or ~/.claude without it. It is empty where no home
// directory is known.
func configDir() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude")
}

func (p *Probe) now() time.Time {
	if p.clock != nil {
		return p.clock()
	}
	return time.Now()
}

// listing runs the command once.
func (p *Probe) listing(ctx context.Context) ([]listedSession, error) {
	run := p.agents
	if run == nil {
		run = claudeAgents
	}
	out, err := run(ctx)
	if err != nil {
		return nil, err
	}
	var listed []listedSession
	if err := json.Unmarshal(out, &listed); err != nil {
		return nil, fmt.Errorf("claude agents --json: %w", err)
	}
	return listed, nil
}

// Running reports whether Claude Code lists the conversation as live, a
// background session included, which has no pid. The command runs again: a
// listing kept from before can miss an agent started since. With no claude on
// revier's PATH nothing is known to run: an agent panel can find it through a
// login shell, and a resume there is not refused for that.
func (p *Probe) Running(ctx context.Context, id revier.SessionID) (string, bool, error) {
	listed, err := p.listing(ctx)
	if errors.Is(err, exec.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	for _, s := range listed {
		if s.SessionID == string(id) {
			return s.Cwd, true, nil
		}
	}
	return "", false, nil
}

// list is the listing indexed by pid.
func (p *Probe) list(ctx context.Context) (map[int]listedSession, error) {
	listed, err := p.listing(ctx)
	if err != nil {
		return nil, err
	}
	byPID := make(map[int]listedSession, len(listed))
	for _, s := range listed {
		if s.PID != 0 {
			byPID[s.PID] = s
		}
	}
	return byPID, nil
}

// Sessions names the conversation each pane holds, by pid, from the listing
// Inspect reads: a guess from the newest transcript under ~/.claude/projects
// would mix up two agents in one repository.
//
// The pid is the Claude process itself. hc reports the foreground process,
// which is Claude when it is the panel's command - as revier launches it.
//
// The directory is the session's cwd as the listing gives it, which is where
// Claude works and not where its pane was opened: an agent that entered a
// worktree is listed in the worktree. A session listed with no sessionId
// still gives its directory, so the agent restores empty where it worked.
//
// A session not yet prompted is recorded too, though Claude Code files its
// transcript only at the first prompt: it may be prompted after the save, and
// the restore asks Holds whether there is a conversation to resume.
//
// The listing is run again by the rule in the package doc. The session
// file holds the sessionId and the cwd the listing gives, so a save records
// what holds now, or what held MaxAge ago where Claude Code did not rewrite
// the file.
//
// A failure kept from an earlier run is not the save's: the command runs
// again, once. A run that fails here is not run again, which would double
// the wait of a listing that timed out.
func (p *Probe) Sessions(ctx context.Context, panels []revier.Panel) ([]revier.Conversation, error) {
	listed, ran, err := p.load(ctx)
	if err != nil && !ran {
		listed, err = p.list(ctx)
	}
	if err != nil {
		return nil, err
	}
	out := make([]revier.Conversation, len(panels))
	for i, panel := range panels {
		if s, ok := listed[panel.PID]; ok {
			out[i] = revier.Conversation{ID: revier.SessionID(s.SessionID), Dir: s.Cwd}
		}
	}
	return out, nil
}

// Holds reports whether Claude Code keeps a transcript of the conversation:
// one never prompted has none, and Claude Code prunes one older than its
// cleanupPeriodDays. Claude Code refuses to resume a conversation it does not
// keep, and ends at once. It looks as Detail does, with the same kept sweep.
// It is asked once for each agent a restore or a resume starts, and for each
// agent with a conversation that a save records. A transcript that cannot be
// looked for is held.
func (p *Probe) Holds(id revier.SessionID, dir string) bool {
	_, _, err := p.transcript(listedSession{SessionID: string(id), Cwd: dir})
	return !errors.Is(err, revier.ErrNoDetail)
}

const (
	// listWait bounds one run of the listing, which answers in well under
	// a second. A caller's own deadline can be a minute - a CLI command's -
	// and one hung claude must not hold `revier list` that long.
	listWait = 5 * time.Second

	// waitDelay is how long the listing's output is waited for once its
	// context is done. Without it a child of claude that keeps stdout open
	// holds the command past its deadline, and the probe's lock with it.
	waitDelay = time.Second
)

func claudeAgents(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, listWait)
	defer cancel()
	cmd := procgroup.CommandContext(ctx, "claude", "agents", "--json")
	cmd.WaitDelay = waitDelay
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := procgroup.Run(cmd); err != nil {
		return nil, fmt.Errorf("claude agents --json: %w", procgroup.Failed(err, stderr.Bytes()))
	}
	return out.Bytes(), nil
}

// ResumeCommand folds --resume into the panel as it is configured now, so a
// project that runs its agent with a model flag keeps the flag. A spec with no
// command of its own is the bare harness, which is what the launcher runs.
//
// A flag that picks the conversation itself - --continue, --resume, or
// --session-id - is dropped first: it contradicts the recorded conversation,
// and Claude Code either refuses the pair or opens the other one.
func (p *Probe) ResumeCommand(spec revier.PanelSpec, id revier.SessionID) []string {
	cmd := spec.Command
	if len(cmd) == 0 {
		cmd = []string{"claude"}
	}
	return append(withoutConversation(cmd), "--resume", string(id))
}

// withoutConversation is a copy of argv without the flags that choose a
// conversation. Only the words after claude itself are Claude Code's flags:
// the -c of a `bash -c` wrapper is the shell's. A command that does not name
// claude is a wrapper that cannot be read, and is kept whole. --resume takes
// an optional value, so the word after it is its value unless it is a flag.
func withoutConversation(argv []string) []string {
	at := slices.IndexFunc(argv, func(a string) bool {
		base := filepath.Base(a)
		return base == "claude" || base == "claude-code"
	})
	if at < 0 {
		return slices.Clone(argv)
	}
	out := slices.Clone(argv[:at+1])
	for i := at + 1; i < len(argv); i++ {
		switch a := argv[i]; {
		case a == "-c" || a == "--continue":
		case a == "-r" || a == "--resume":
			if i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "-") {
				i++
			}
		case a == "--session-id":
			i++
		case strings.HasPrefix(a, "--resume=") || strings.HasPrefix(a, "--session-id="):
		default:
			out = append(out, a)
		}
	}
	return out
}

// IsSpinner reports the glyphs Claude shows only while it is working: the
// braille-pattern block, and the half-filled circles U+25D0..U+25D3.
func IsSpinner(r rune) bool {
	return (r >= 0x2800 && r <= 0x28FF) || (r >= 0x25D0 && r <= 0x25D3)
}

// Activity strips a leading state glyph and the space after it, leaving the
// summary Claude wrote. The glyph is rendered separately, so leaving it in
// would show the state twice. Claude's default title is no summary at all,
// and reads as none: shown, it put "Claude Code" on every idle agent's row.
func Activity(title string) string {
	if r, size := utf8.DecodeRuneInString(title); IsSpinner(r) || r == glyphAtRest {
		title = strings.TrimLeft(title[size:], " ")
	}
	if title == DefaultTitle {
		return ""
	}
	return title
}
