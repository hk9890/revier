package claude_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/claude"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

func TestMatch(t *testing.T) {
	p := &claude.Probe{}
	cases := []struct {
		name  string
		panel revier.Panel
		want  bool
	}{
		{"foreground command", revier.Panel{Command: []string{"claude"}}, true},
		{"the old marker variable alone claims nothing", revier.Panel{Command: []string{"zsh"}, Vars: map[string]string{"CS_TAB": "1"}}, false},
		{"absolute path command", revier.Panel{Command: []string{"/home/user/.local/bin/claude"}}, true},
		{"an npm install, under node", revier.Panel{Command: []string{"node", "/home/user/.npm-global/bin/claude"}}, true},
		{"a file called claude in an editor", revier.Panel{Command: []string{"nvim", "internal/adapter/claude"}}, false},
		{"a shell is not an agent", revier.Panel{Command: []string{"zsh"}}, false},
		{"empty panel", revier.Panel{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.Match(tc.panel); got != tc.want {
				t.Errorf("Match = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestStatus(t *testing.T) {
	cases := map[string]revier.Status{
		"busy":    revier.StatusWorking,
		"waiting": revier.StatusBlocked,
		"idle":    revier.StatusIdle,
		"":        revier.StatusUnknown,
		"shell":   revier.StatusUnknown,
		"paused":  revier.StatusUnknown,
	}
	for in, want := range cases {
		if got := claude.Status(in); got != want {
			t.Errorf("Status(%q) = %v, want %v", in, got, want)
		}
	}
}

// statusJSON lists one interactive session per status, by pid, beside a
// background session, which has none.
const statusJSON = `[
  {"id": "22e0eb3a", "kind": "background", "sessionId": "22e0eb3a-0c4c", "state": "blocked"},
  {"pid": 101, "kind": "interactive", "sessionId": "a", "status": "busy"},
  {"pid": 102, "kind": "interactive", "sessionId": "b", "status": "waiting", "waitingFor": "permission prompt"},
  {"pid": 103, "kind": "interactive", "sessionId": "c", "status": "idle"}
]`

// The state is the listing's, found by pid. The title says nothing about it:
// a spinner on an idle session and a rest glyph on a busy one both read as the
// listing says. A pane Claude does not list is unknown, not idle.
func TestInspectReadsTheListing(t *testing.T) {
	p := &claude.Probe{SessionsDir: t.TempDir()}
	p.SetAgents(agents(statusJSON, nil))
	cases := []struct {
		name  string
		panel revier.Panel
		want  revier.Status
	}{
		{"busy is working", revier.Panel{PID: 101, Title: "✳ Ready"}, revier.StatusWorking},
		{"waiting is blocked", revier.Panel{PID: 102, Title: "✳ Ready"}, revier.StatusBlocked},
		{"idle is idle", revier.Panel{PID: 103, Title: "⠧ Working"}, revier.StatusIdle},
		{"a pid not listed is unknown", revier.Panel{PID: 999}, revier.StatusUnknown},
		{"no pid is unknown", revier.Panel{}, revier.StatusUnknown},
		{"the old hook variable is not read", revier.Panel{PID: 103, Vars: map[string]string{"CS_STATE": "attn"}}, revier.StatusIdle},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := p.Inspect(context.Background(), tc.panel)
			if err != nil {
				t.Fatalf("Inspect: %v", err)
			}
			if got.Status != tc.want {
				t.Errorf("Status = %v, want %v", got.Status, tc.want)
			}
			if got.Harness != "claude" {
				t.Errorf("Harness = %q", got.Harness)
			}
		})
	}
}

// Claude Code's own OSC 7501 record gives the status over the listing's, in
// any panel. A record of another program, as terraform's in the same shell
// tab, leaves the listing's status, and so does a record in a word the
// protocol does not know.
func TestInspectReadsClaudeCodesRecord(t *testing.T) {
	p := &claude.Probe{SessionsDir: t.TempDir()}
	p.SetAgents(agents(statusJSON, nil))
	shellTab := func(records ...revier.ProgramStatus) revier.Panel {
		return revier.Panel{PID: 103, Kind: revier.PanelTool, Command: []string{"claude"}, ProgramStatus: records}
	}
	cases := []struct {
		name  string
		panel revier.Panel
		want  revier.Status
	}{
		{"a working record of terraform", shellTab(revier.ProgramStatus{State: "working", App: "terraform"}), revier.StatusIdle},
		{"a blocked record of Claude Code", shellTab(revier.ProgramStatus{State: "blocked", App: claude.App}), revier.StatusBlocked},
		{"Claude Code's record beside terraform's", shellTab(
			revier.ProgramStatus{ID: "plan", State: "error", App: "terraform"},
			revier.ProgramStatus{State: "working", App: claude.App}), revier.StatusWorking},
		{"a part that failed does not hide a main record that works", shellTab(
			revier.ProgramStatus{State: "working", App: claude.App},
			revier.ProgramStatus{ID: "agent/1", State: "error", App: claude.App}), revier.StatusWorking},
		{"a word the protocol does not know", shellTab(revier.ProgramStatus{State: "thinking", App: claude.App}), revier.StatusIdle},
		{"a record of a pane the listing does not hold", revier.Panel{PID: 999, ProgramStatus: []revier.ProgramStatus{{State: "done", App: claude.App}}}, revier.StatusDone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := p.Inspect(t.Context(), tc.panel)
			if err != nil {
				t.Fatalf("Inspect: %v", err)
			}
			if got.Status != tc.want {
				t.Errorf("Status = %v, want %v", got.Status, tc.want)
			}
		})
	}
}

// The message is the text of the record that gives the status. A result the
// person has seen keeps its line while the listing says the session is at rest,
// and in no other status.
func TestInspectGivesTheMessageOfTheStatus(t *testing.T) {
	p := &claude.Probe{SessionsDir: t.TempDir()}
	p.SetAgents(agents(statusJSON, nil))
	record := func(state, msg string) []revier.ProgramStatus {
		return []revier.ProgramStatus{{State: state, App: claude.App, Msg: msg}}
	}
	seen := record("done", "PR 12 open; merge it?")
	for name, tc := range map[string]struct {
		panel  revier.Panel
		status revier.Status
		want   string
	}{
		"done":                               {revier.Panel{PID: 103, ProgramStatus: record("done", "\x1b[1mPR 12\x1b[0m open;\nmerge it?")}, revier.StatusDone, "PR 12 open; merge it?"},
		"working, with a text":               {revier.Panel{PID: 101, ProgramStatus: record("working", "Reading the tests")}, revier.StatusWorking, "Reading the tests"},
		"working, with none":                 {revier.Panel{PID: 101, ProgramStatus: record("working", "")}, revier.StatusWorking, ""},
		"no record":                          {revier.Panel{PID: 103}, revier.StatusIdle, ""},
		"seen, at rest":                      {revier.Panel{PID: 103, Seen: seen}, revier.StatusIdle, "PR 12 open; merge it?"},
		"seen, and listed as busy":           {revier.Panel{PID: 101, Seen: seen}, revier.StatusWorking, ""},
		"seen, and listed as waiting":        {revier.Panel{PID: 102, Seen: seen}, revier.StatusBlocked, ""},
		"seen, and works again":              {revier.Panel{PID: 103, Seen: seen, ProgramStatus: record("working", "")}, revier.StatusWorking, ""},
		"seen, beside a part at rest":        {revier.Panel{PID: 103, Seen: seen, ProgramStatus: []revier.ProgramStatus{{ID: "task/1", State: "idle", App: claude.App}}}, revier.StatusIdle, "PR 12 open; merge it?"},
		"a seen part, beside a root at rest": {revier.Panel{PID: 103, Seen: []revier.ProgramStatus{{ID: "task/1", State: "done", App: claude.App, Msg: "part done"}}, ProgramStatus: record("idle", "")}, revier.StatusIdle, ""},
		"another program's, and seen":        {revier.Panel{PID: 103, Seen: []revier.ProgramStatus{{State: "done", App: "terraform", Msg: "applied"}}}, revier.StatusIdle, ""},
	} {
		got, err := p.Inspect(t.Context(), tc.panel)
		if err != nil || got.Status != tc.status || got.Message != tc.want {
			t.Errorf("%s: Inspect = %+v, %v; want %s with the message %q", name, got, err, tc.status, tc.want)
		}
	}
}

// The directory is the one the listing gives the session, which is the
// agent's and not its panel's: an agent that entered a worktree works there.
// A panel the listing does not hold has none.
func TestInspectReportsTheDirectoryTheAgentWorksIn(t *testing.T) {
	p := &claude.Probe{SessionsDir: t.TempDir()}
	p.SetAgents(agents(`[{"pid": 101, "sessionId": "a", "status": "idle", "cwd": "/p/demo/.claude/worktrees/fix"}]`, nil))
	got, err := p.Inspect(context.Background(), revier.Panel{PID: 101})
	if err != nil || got.Dir != "/p/demo/.claude/worktrees/fix" {
		t.Errorf("Dir = %q, %v; want the session's working directory", got.Dir, err)
	}
	if got, _ := p.Inspect(context.Background(), revier.Panel{PID: 999}); got.Dir != "" {
		t.Errorf("Dir = %q for a panel Claude does not list, want none", got.Dir)
	}
}

// The conversation costs a survey nothing: it is in the listing the status
// came from. It is what the event file records an agent by.
func TestInspectNamesTheConversationTheListingGives(t *testing.T) {
	p := &claude.Probe{SessionsDir: t.TempDir()}
	p.SetAgents(agents(statusJSON, nil))
	got, err := p.Inspect(context.Background(), revier.Panel{PID: 102})
	if err != nil || got.Session != "b" {
		t.Errorf("Session = %q, %v; want b", got.Session, err)
	}
	if got, _ := p.Inspect(context.Background(), revier.Panel{PID: 999}); got.Session != "" {
		t.Errorf("Session = %q for a panel Claude does not list, want none", got.Session)
	}
}

// The name is the one Claude Code's peer messages address the session by,
// and the listing the status came from carries it too.
func TestInspectNamesTheSessionAsTheListingDoes(t *testing.T) {
	p := &claude.Probe{SessionsDir: t.TempDir()}
	p.SetAgents(agents(`[{"pid": 101, "sessionId": "a", "name": "revier-a0", "status": "idle"}]`, nil))
	got, err := p.Inspect(context.Background(), revier.Panel{PID: 101})
	if err != nil || got.Name != "revier-a0" {
		t.Errorf("Name = %q, %v; want revier-a0", got.Name, err)
	}
	if got, _ := p.Inspect(context.Background(), revier.Panel{PID: 999}); got.Name != "" {
		t.Errorf("Name = %q for a panel Claude does not list, want none", got.Name)
	}
}

// The mention is the name as a prompt writes it: bare when it is one word of
// plain characters, in double quotes when a space or any other character
// could end it early.
func TestInspectGivesTheMentionAPromptWrites(t *testing.T) {
	cases := map[string]string{
		"revier-a0":      "@revier-a0",
		"v1.2_fix":       "@v1.2_fix",
		"release notes":  `@"release notes"`,
		"Österreich":     `@"Österreich"`,
		"tasks:review":   `@"tasks:review"`,
		`fix "auth" bug`: "",
		"":               "",
	}
	for name, want := range cases {
		p := &claude.Probe{SessionsDir: t.TempDir()}
		listed, err := json.Marshal([]map[string]any{{"pid": 101, "sessionId": "a", "name": name, "status": "idle"}})
		if err != nil {
			t.Fatal(err)
		}
		p.SetAgents(agents(string(listed), nil))
		if got, err := p.Inspect(t.Context(), revier.Panel{PID: 101}); err != nil || got.Mention != want {
			t.Errorf("Mention of %q = %q, %v; want %q", name, got.Mention, err, want)
		}
	}
}

func TestInspectKeepsTheTitleAsActivity(t *testing.T) {
	p := &claude.Probe{SessionsDir: t.TempDir()}
	p.SetAgents(agents(statusJSON, nil))
	got, err := p.Inspect(context.Background(), revier.Panel{PID: 101, Title: "⠧ Investigating setup"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Activity != "Investigating setup" {
		t.Errorf("Activity = %q", got.Activity)
	}
}

// A listing that cannot be had is the probe's error; the core turns it into
// unknown for the panel.
func TestInspectReportsWhatItCannotRead(t *testing.T) {
	p := &claude.Probe{SessionsDir: t.TempDir()}
	p.SetAgents(agents("", errors.New("exec: claude: not found")))
	if _, err := p.Inspect(context.Background(), revier.Panel{PID: 101}); err == nil {
		t.Error("Inspect returned no error")
	}
}

// clock is a time the test moves by hand.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// touch creates the file if it is missing and sets its modification time.
func touch(t *testing.T, path string, at time.Time) {
	t.Helper()
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func inspect(t *testing.T, p *claude.Probe, pid int) revier.Status {
	t.Helper()
	got, err := p.Inspect(context.Background(), revier.Panel{PID: pid})
	if err != nil {
		t.Fatal(err)
	}
	return got.Status
}

// The command runs again only when an answer may have changed: a session file
// written, added or removed, or the listing MaxAge old. Every survey of a
// quiet desktop reuses the last answer.
func TestInspectRunsTheListingOnlyWhenASessionChanged(t *testing.T) {
	dir := t.TempDir()
	start := time.Unix(1_800_000_000, 0)
	file := filepath.Join(dir, "101.json")
	touch(t, file, start)
	src := &counted{out: `[{"pid": 101, "status": "idle"}]`}
	clk := &clock{t: start}
	p := &claude.Probe{SessionsDir: dir}
	p.SetAgents(src.agents)
	p.SetNow(clk.now)

	if got := inspect(t, p, 101); got != revier.StatusIdle || src.runs != 1 {
		t.Fatalf("first read: %v after %d runs, want idle after 1", got, src.runs)
	}

	// Nothing written: the next surveys reuse the answer, even a stale one.
	src.out = `[{"pid": 101, "status": "busy"}]`
	clk.t = start.Add(time.Second)
	inspect(t, p, 101)
	clk.t = start.Add(2 * time.Second)
	if got := inspect(t, p, 101); got != revier.StatusIdle || src.runs != 1 {
		t.Fatalf("quiet directory: %v after %d runs, want the cached idle after 1", got, src.runs)
	}

	// Claude Code rewrites its file on a status change.
	touch(t, file, start.Add(2*time.Second))
	if got := inspect(t, p, 101); got != revier.StatusWorking || src.runs != 2 {
		t.Fatalf("file rewritten: %v after %d runs, want running after 2", got, src.runs)
	}

	// A session that starts adds a file.
	src.out = `[{"pid": 101, "status": "busy"}, {"pid": 102, "status": "waiting"}]`
	touch(t, filepath.Join(dir, "102.json"), start)
	if got := inspect(t, p, 102); got != revier.StatusBlocked || src.runs != 3 {
		t.Fatalf("file added: %v after %d runs, want blocked after 3", got, src.runs)
	}

	// A session that ends removes one.
	src.out = `[{"pid": 101, "status": "busy"}]`
	if err := os.Remove(filepath.Join(dir, "102.json")); err != nil {
		t.Fatal(err)
	}
	if got := inspect(t, p, 102); got != revier.StatusUnknown || src.runs != 4 {
		t.Fatalf("file removed: %v after %d runs, want unknown after 4", got, src.runs)
	}
}

// A run the caller's deadline cut short is not kept: the next caller with
// time left runs the command again rather than read the timeout for MaxAge.
func TestInspectDoesNotKeepARunItsCallerCancelled(t *testing.T) {
	start := time.Unix(1_800_000_000, 0)
	runs := 0
	run := func(ctx context.Context) ([]byte, error) {
		runs++
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return []byte(`[{"pid": 101, "status": "idle"}]`), nil
	}
	p := &claude.Probe{SessionsDir: filepath.Join(t.TempDir(), "absent")}
	p.SetAgents(run)
	p.SetNow((&clock{t: start}).now)

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Inspect(cancelled, revier.Panel{PID: 101}); err == nil {
		t.Fatal("Inspect on a cancelled context returned no error")
	}
	if got := inspect(t, p, 101); got != revier.StatusIdle || runs != 2 {
		t.Errorf("after a cancelled run: %v after %d runs, want idle after 2", got, runs)
	}
}

// Detail reads the listing Inspect keeps and never runs the command: with
// none kept it says so, and a second read takes the kept answer without a
// second run.
func TestDetailReadsTheKeptListingAndRunsNone(t *testing.T) {
	root := t.TempDir()
	src := &counted{out: `[{"pid": 101, "sessionId": "s1", "status": "idle"}]`}
	p := &claude.Probe{SessionsDir: filepath.Join(root, "sessions")}
	p.SetAgents(src.agents)
	writeTranscript(t, root, "-demo", "s1", said("the last word"))

	if _, err := p.Detail(t.Context(), revier.Panel{PID: 101}); !errors.Is(err, revier.ErrDetailPending) {
		t.Fatalf("Detail with no listing kept = %v, want revier.ErrDetailPending", err)
	}
	if src.runs != 0 {
		t.Fatalf("Detail ran the listing %d times, want none", src.runs)
	}
	inspect(t, p, 101)
	for range 2 {
		if d, err := p.Detail(t.Context(), revier.Panel{PID: 101}); err != nil || d.Message != "the last word" {
			t.Fatalf("Detail = %+v, %v; want the message", d, err)
		}
	}
	if src.runs != 1 {
		t.Errorf("the listing ran %d times, want Inspect's one", src.runs)
	}
}

// A listing that outlasts any detail read's bound still ends and is kept, and
// a read while it runs neither waits for it nor takes the lock Inspect holds.
func TestDetailDoesNotWaitForTheListingARunningInspectHolds(t *testing.T) {
	root := t.TempDir()
	started, release := make(chan struct{}), make(chan struct{})
	p := &claude.Probe{SessionsDir: filepath.Join(root, "sessions")}
	p.SetAgents(func(context.Context) ([]byte, error) {
		close(started)
		<-release
		return []byte(`[{"pid": 101, "sessionId": "s1", "status": "idle"}]`), nil
	})
	writeTranscript(t, root, "-demo", "s1", said("the last word"))
	inspected := make(chan error, 1)
	go func() {
		_, err := p.Inspect(t.Context(), revier.Panel{PID: 101})
		inspected <- err
	}()
	<-started

	read := make(chan error, 1)
	go func() {
		_, err := p.Detail(t.Context(), revier.Panel{PID: 101})
		read <- err
	}()
	select {
	case err := <-read:
		if !errors.Is(err, revier.ErrDetailPending) {
			t.Errorf("Detail during the listing = %v, want revier.ErrDetailPending", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("Detail waited for the listing Inspect is running")
	}
	close(release)
	if err := <-inspected; err != nil {
		t.Fatal(err)
	}
	if d, err := p.Detail(t.Context(), revier.Panel{PID: 101}); err != nil || d.Message != "the last word" {
		t.Errorf("Detail after the listing = %+v, %v; want the message", d, err)
	}
}

// A listing that failed is kept as failed: Detail names its error, so `revier
// agent read` still says why, and is pending rather than a broken transcript.
func TestDetailOfAFailedListingIsPendingWithItsError(t *testing.T) {
	p := &claude.Probe{SessionsDir: filepath.Join(t.TempDir(), "absent")}
	p.SetAgents(agents("", errors.New("exec: claude: not found")))
	if _, err := p.Inspect(t.Context(), revier.Panel{PID: 101}); err == nil {
		t.Fatal("Inspect returned no error")
	}
	_, err := p.Detail(t.Context(), revier.Panel{PID: 101})
	if !errors.Is(err, revier.ErrDetailPending) || !strings.Contains(err.Error(), "claude: not found") {
		t.Errorf("Detail = %v, want pending with the listing's error", err)
	}
}

// A change the directory does not show is still seen, MaxAge late.
func TestInspectRunsTheListingAtLeastEveryMaxAge(t *testing.T) {
	start := time.Unix(1_800_000_000, 0)
	src := &counted{out: `[{"pid": 101, "status": "idle"}]`}
	clk := &clock{t: start}
	p := &claude.Probe{SessionsDir: filepath.Join(t.TempDir(), "absent")}
	p.SetAgents(src.agents)
	p.SetNow(clk.now)

	inspect(t, p, 101)
	src.out = `[{"pid": 101, "status": "waiting"}]`
	clk.t = start.Add(claude.MaxAge - time.Millisecond)
	if got := inspect(t, p, 101); got != revier.StatusIdle || src.runs != 1 {
		t.Fatalf("before MaxAge: %v after %d runs, want the cached idle after 1", got, src.runs)
	}
	clk.t = start.Add(claude.MaxAge)
	if got := inspect(t, p, 101); got != revier.StatusBlocked || src.runs != 2 {
		t.Fatalf("at MaxAge: %v after %d runs, want blocked after 2", got, src.runs)
	}
}

// The sessions directory follows Claude Code's own configuration home.
func TestInspectWatchesClaudeConfigDir(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	start := time.Unix(1_800_000_000, 0)
	src := &counted{out: `[{"pid": 101, "status": "idle"}]`}
	p := &claude.Probe{}
	p.SetAgents(src.agents)
	p.SetNow((&clock{t: start}).now)

	inspect(t, p, 101)
	touch(t, filepath.Join(home, "sessions", "101.json"), start)
	inspect(t, p, 101)
	if src.runs != 2 {
		t.Errorf("a file under $CLAUDE_CONFIG_DIR/sessions ran the listing %d times, want 2", src.runs)
	}
}

func TestActivityStripsTheGlyph(t *testing.T) {
	cases := map[string]string{
		"⠧ Investigating setup": "Investigating setup",
		"✳ Ready":               "Ready",
		"✳Ready":                "Ready",
		"no glyph here":         "no glyph here",
		"":                      "",
		// Claude's default title is no summary, with or without the glyph.
		"✳ Claude Code":             "",
		"Claude Code":               "",
		"⠧ Claude Code refactoring": "Claude Code refactoring",
	}
	for in, want := range cases {
		if got := claude.Activity(in); got != want {
			t.Errorf("Activity(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSpinnerRanges(t *testing.T) {
	for _, r := range []rune{0x2800, 0x28FF, 0x25D0, 0x25D3} {
		if !claude.IsSpinner(r) {
			t.Errorf("IsSpinner(%U) = false, want true", r)
		}
	}
	for _, r := range []rune{0x27FF, 0x2900, 0x25CF, 0x25D4, 0x2733} {
		if claude.IsSpinner(r) {
			t.Errorf("IsSpinner(%U) = true, want false", r)
		}
	}
}

// The probe is Resumable, a Holder and a RunningFinder. The core finds each by
// type assertion, so the compiler checks them nowhere else.
var (
	_ revier.Resumable     = (*claude.Probe)(nil)
	_ revier.Holder        = (*claude.Probe)(nil)
	_ revier.RunningFinder = (*claude.Probe)(nil)
)

// agentsJSON is `claude agents --json` as Claude Code 2.1 prints it: a
// background session with no pid, and interactive sessions with the pid of
// their process.
const agentsJSON = `[
  {"id": "22e0eb3a", "cwd": "/w", "kind": "background", "startedAt": 1786802305922,
   "sessionId": "22e0eb3a-0c4c-4857-ba01-5503c5ccee83", "name": "review", "state": "blocked"},
  {"pid": 583601, "cwd": "/a", "kind": "interactive", "startedAt": 1789118141564,
   "sessionId": "39120ccd-8abd-434a-92c7-83ecac81fc32", "name": "a", "status": "idle"},
  {"pid": 610851, "cwd": "/a", "kind": "interactive", "startedAt": 1789118532755,
   "sessionId": "b8f365f0-07ae-4464-867f-f8ac02c2f467", "name": "b", "status": "waiting"},
  {"pid": 720044, "cwd": "/a/sub", "kind": "interactive", "startedAt": 1789118600000,
   "name": "c", "status": "idle"}
]`

func agents(out string, err error) func(context.Context) ([]byte, error) {
	return func(context.Context) ([]byte, error) { return []byte(out), err }
}

// A pane is matched to its conversation by the pid of its process and nothing
// else, so two agents in one directory are told apart. The conversations come
// back in the panels' order, each with the directory Claude lists it in, and
// zero where nothing matched. A session listed with no id still gives its
// directory, so its agent restores empty where it worked.
func TestSessions(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	p := &claude.Probe{}
	p.SetAgents(agents(agentsJSON, nil))
	panels := []revier.Panel{
		{ID: "1", PID: 610851},
		{ID: "2", PID: 999999}, // a pid Claude does not list: claude typed into a shell
		{ID: "3", PID: 583601}, // same directory as the first, a different conversation
		{ID: "4"},              // no pid: never given the background session's conversation
		{ID: "5", PID: 720044}, // listed with a cwd and no sessionId
	}
	got, err := p.Sessions(context.Background(), panels)
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	want := []revier.Conversation{
		{ID: "b8f365f0-07ae-4464-867f-f8ac02c2f467", Dir: "/a"},
		{},
		{ID: "39120ccd-8abd-434a-92c7-83ecac81fc32", Dir: "/a"},
		{},
		{Dir: "/a/sub"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Sessions = %+v, want %+v", got, want)
	}
}

// Sessions reads the listing Inspect read, so a save after a survey runs the
// command once. A session file written after that listing runs it again: the
// save records the conversation the session holds now.
func TestSessionsReusesTheListingUntilASessionChanged(t *testing.T) {
	dir := t.TempDir()
	start := time.Unix(1_800_000_000, 0)
	file := filepath.Join(dir, "101.json")
	touch(t, file, start)
	src := &counted{out: `[{"pid": 101, "status": "idle", "sessionId": "first", "cwd": "/a"}]`}
	clk := &clock{t: start}
	p := &claude.Probe{SessionsDir: dir}
	p.SetAgents(src.agents)
	p.SetNow(clk.now)
	panels := []revier.Panel{{ID: "1", PID: 101}}

	inspect(t, p, 101)
	got, err := p.Sessions(t.Context(), panels)
	if err != nil {
		t.Fatal(err)
	}
	if want := (revier.Conversation{ID: "first", Dir: "/a"}); got[0] != want || src.runs != 1 {
		t.Fatalf("after Inspect: %+v after %d runs, want %+v after 1", got[0], src.runs, want)
	}

	src.out = `[{"pid": 101, "status": "idle", "sessionId": "second", "cwd": "/a"}]`
	touch(t, file, start.Add(time.Second))
	got, err = p.Sessions(t.Context(), panels)
	if err != nil {
		t.Fatal(err)
	}
	if want := (revier.Conversation{ID: "second", Dir: "/a"}); got[0] != want || src.runs != 2 {
		t.Fatalf("file rewritten: %+v after %d runs, want %+v after 2", got[0], src.runs, want)
	}
}

// scripted answers each run with the next of its results, and counts the
// runs.
type scripted struct {
	results []error
	out     string
	runs    int
}

func (s *scripted) agents(context.Context) ([]byte, error) {
	err := s.results[s.runs]
	s.runs++
	if err != nil {
		return nil, err
	}
	return []byte(s.out), nil
}

// A save does not take the failure the survey's listing kept: Sessions runs
// the command again, and the agents keep their conversations.
func TestSessionsRunsAgainAfterAKeptFailure(t *testing.T) {
	src := &scripted{
		results: []error{errors.New("claude agents --json: signal: killed"), nil},
		out:     `[{"pid": 101, "status": "idle", "sessionId": "s1", "cwd": "/a"}]`,
	}
	p := &claude.Probe{SessionsDir: t.TempDir()}
	p.SetAgents(src.agents)
	if _, err := p.Inspect(t.Context(), revier.Panel{PID: 101}); err == nil {
		t.Fatal("Inspect returned no error")
	}
	got, err := p.Sessions(t.Context(), []revier.Panel{{ID: "1", PID: 101}})
	if err != nil {
		t.Fatalf("Sessions after a kept failure: %v", err)
	}
	if want := (revier.Conversation{ID: "s1", Dir: "/a"}); got[0] != want || src.runs != 2 {
		t.Errorf("Sessions = %+v after %d runs, want %+v after 2", got[0], src.runs, want)
	}
}

// A run of Sessions' own that fails is not run again: a listing that timed
// out would wait its bound a second time.
func TestSessionsDoesNotRunAgainAfterItsOwnRunFailed(t *testing.T) {
	src := &scripted{results: []error{errors.New("claude agents --json: signal: killed"), nil}}
	p := &claude.Probe{SessionsDir: t.TempDir()}
	p.SetAgents(src.agents)
	if _, err := p.Sessions(t.Context(), []revier.Panel{{ID: "1", PID: 101}}); err == nil {
		t.Error("Sessions returned no error")
	}
	if src.runs != 1 {
		t.Errorf("Sessions ran the listing %d times, want 1", src.runs)
	}
}

// A restore resumes only a conversation Claude Code still keeps: one filed
// under the directory the agent worked in, or under any other.
func TestHolds(t *testing.T) {
	p, root := transcripts(t)
	writeTranscript(t, root, "-home-user-dev-demo", "under-its-dir", said("here"))
	writeTranscript(t, root, "-home-user-dev-demo--claude-worktrees-x", "elsewhere", said("there"))
	cases := map[revier.SessionID]bool{"under-its-dir": true, "elsewhere": true, "never-filed": false}
	for id, want := range cases {
		if got := p.Holds(id, "/home/user/dev/demo"); got != want {
			t.Errorf("Holds(%s) = %v, want %v", id, got, want)
		}
	}
}

// A projects directory that cannot be read cannot say a conversation is gone,
// so the restore resumes it.
func TestAConversationThatCannotBeLookedForIsHeld(t *testing.T) {
	p, root := transcriptsIn(t, t.TempDir(), "/home/user/dev/demo")
	if err := os.WriteFile(filepath.Join(root, "projects"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if !p.Holds("s1", "/home/user/dev/demo") {
		t.Error("Holds = false, want true for a conversation that could not be looked for")
	}
}

// Claude Code missing, or printing something else, is the probe's error to
// return; the core turns it into agents that restore empty.
func TestSessionsReportsWhatItCannotRead(t *testing.T) {
	for name, run := range map[string]func(context.Context) ([]byte, error){
		"the command failed": agents("", errors.New("exec: claude: not found")),
		"not json":           agents("Usage: claude agents [options]", nil),
	} {
		t.Run(name, func(t *testing.T) {
			p := &claude.Probe{SessionsDir: t.TempDir()}
			p.SetAgents(run)
			if _, err := p.Sessions(context.Background(), []revier.Panel{{PID: 583601}}); err == nil {
				t.Error("Sessions returned no error")
			}
		})
	}
}

// The configured arguments are kept: a project that runs its agent with a
// model flag keeps the flag across a restore.
func TestResumeCommand(t *testing.T) {
	p := &claude.Probe{}
	cases := []struct {
		name string
		spec revier.PanelSpec
		want []string
	}{
		{"the bare harness", revier.PanelSpec{}, []string{"claude", "--resume", "abc-123"}},
		{
			"the project's own flags",
			revier.PanelSpec{Command: []string{"claude", "--model", "opus"}},
			[]string{"claude", "--model", "opus", "--resume", "abc-123"},
		},
		{
			"an npm install, under node",
			revier.PanelSpec{Command: []string{"node", "/home/user/.npm-global/bin/claude"}},
			[]string{"node", "/home/user/.npm-global/bin/claude", "--resume", "abc-123"},
		},
		{
			"a continue flag, dropped",
			revier.PanelSpec{Command: []string{"claude", "--continue", "--model", "opus", "-c"}},
			[]string{"claude", "--model", "opus", "--resume", "abc-123"},
		},
		{
			"a resume of its own, with and without a value",
			revier.PanelSpec{Command: []string{"claude", "-r", "old", "--resume", "--model", "opus", "--resume=older"}},
			[]string{"claude", "--model", "opus", "--resume", "abc-123"},
		},
		{
			"a session id of its own",
			revier.PanelSpec{Command: []string{"claude", "--session-id", "0000", "--session-id=1111"}},
			[]string{"claude", "--resume", "abc-123"},
		},
		{
			"a wrapper's own flags, kept",
			revier.PanelSpec{Command: []string{"bash", "-c", "exec -a claude bash \"$0\" \"$@\"", "/tmp/agent.sh", "-c"}},
			[]string{"bash", "-c", "exec -a claude bash \"$0\" \"$@\"", "/tmp/agent.sh", "-c", "--resume", "abc-123"},
		},
		{
			"flags after claude under node, dropped",
			revier.PanelSpec{Command: []string{"node", "-r", "tsx", "/opt/bin/claude", "-c"}},
			[]string{"node", "-r", "tsx", "/opt/bin/claude", "--resume", "abc-123"},
		},
		{
			"revier's own assistant, which takes the flag to pass on",
			revier.PanelSpec{Command: []string{"/bin/revier", "assist", "--exec"}},
			[]string{"/bin/revier", "assist", "--exec", "--resume", "abc-123"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := p.ResumeCommand(tc.spec, "abc-123"); !slices.Equal(got, tc.want) {
				t.Errorf("ResumeCommand = %v, want %v", got, tc.want)
			}
		})
	}
}

// The spec's own slice must survive: it is the project's, read again on every
// later keypress.
func TestResumeCommandDoesNotEditTheSpec(t *testing.T) {
	spec := revier.PanelSpec{Command: []string{"claude", "--continue", "--model", "opus"}}
	want := slices.Clone(spec.Command)
	(&claude.Probe{}).ResumeCommand(spec, "abc-123")
	if !slices.Equal(spec.Command, want) {
		t.Errorf("the spec now reads %v, want it untouched", spec.Command)
	}
}

// The brief is added to Claude Code's own system prompt, never put in its
// place, and every directory is allowed by a flag of its own.
func TestAssistArgv(t *testing.T) {
	got := claude.Assist{Brief: "the brief", Subject: "user's", Dirs: []string{"/cfg", "/more"}}.Argv()
	if len(got) != 9 || got[3] != "--settings" {
		t.Fatalf("Argv = %q, want the settings after the brief", got)
	}
	want := []string{"claude", "--append-system-prompt", "the brief", "--settings", got[4], "--add-dir", "/cfg", "--add-dir", "/more"}
	if !slices.Equal(got, want) {
		t.Errorf("Argv = %q, want %q", got, want)
	}
	// Claude Code refuses --continue where no conversation was held, so the
	// flag is there only when it is asked for.
	if resumed := (claude.Assist{Brief: "the brief", Resume: true}).Argv(); !slices.Contains(resumed, "--continue") || slices.Contains(got, "--continue") {
		t.Errorf("Argv = %q with Resume and %q without, want --continue on the first alone", resumed, got)
	}
	// The surface is off the screen during the hand-over, so the session
	// itself says how to return to it.
	var settings struct {
		StatusLine struct{ Type, Command string }
	}
	if err := json.Unmarshal([]byte(got[4]), &settings); err != nil {
		t.Fatal(err)
	}
	if s := settings.StatusLine; s.Type != "command" || !strings.Contains(s.Command, "returns to revier") {
		t.Errorf("status line = %+v, want a command that says how to return", s)
	}
	// A shell runs the command, so the project's name is one word of it
	// whatever it holds.
	if s := settings.StatusLine.Command; !strings.Contains(s, `user'\''s`) {
		t.Errorf("status line command = %q, want the subject quoted for the shell", s)
	}
}

// The assistant beside the surface is framed by its window, not by a status
// line, and a conversation a restore names wins over the newest one.
func TestAssistArgvBeside(t *testing.T) {
	got := claude.Assist{Brief: "the brief", Beside: true, Resume: true, Session: "abc-123"}.Argv()
	if !slices.Contains(got, "abc-123") || slices.Contains(got, "--continue") {
		t.Errorf("Argv = %q, want --resume abc-123 and no --continue", got)
	}
	if slices.Contains(got, "--settings") {
		t.Errorf("Argv = %q, want no settings: the user's own status line stays beside the surface", got)
	}
}

// A conversation is one Claude Code filed for the directory, under the name
// it gives that directory, with a turn of the user's in it: Claude Code
// refuses to continue a session that was opened and left.
func TestHasConversation(t *testing.T) {
	// Claude Code's directory is a path and not a pattern, whatever
	// characters it holds.
	home := filepath.Join(t.TempDir(), "claude[1]")
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	dir := "/state/revier/assist"

	if claude.HasConversation(dir) {
		t.Fatal("a directory nothing was filed for has a conversation")
	}
	filed := filepath.Join(home, "projects", "-state-revier-assist")
	if err := os.MkdirAll(filed, 0o755); err != nil {
		t.Fatal(err)
	}
	left := `{"type":"file-history-snapshot","messageId":"m1"}` + "\n"
	if err := os.WriteFile(filepath.Join(filed, "abc.jsonl"), []byte(left), 0o644); err != nil {
		t.Fatal(err)
	}
	if claude.HasConversation(dir) {
		t.Error("a session opened and left is a conversation; Claude Code refuses to continue it")
	}
	caveat := left + `{"type":"user","isMeta":true,"message":{"role":"user","content":"<local-command-caveat>"}}` + "\n"
	if err := os.WriteFile(filepath.Join(filed, "abc.jsonl"), []byte(caveat), 0o644); err != nil {
		t.Fatal(err)
	}
	if claude.HasConversation(dir) {
		t.Error("a line Claude Code marks meta is a turn of the user's")
	}
	held := left + `{"type":"user","message":{"role":"user","content":"add a project"}}` + "\n"
	if err := os.WriteFile(filepath.Join(filed, "def.jsonl"), []byte(held), 0o644); err != nil {
		t.Fatal(err)
	}
	soon := time.Now().Add(30 * time.Second)
	if err := os.Chtimes(filepath.Join(filed, "def.jsonl"), soon, soon); err != nil {
		t.Fatal(err)
	}
	if !claude.HasConversation(dir) {
		t.Error("the conversation filed for the directory was not found")
	}
	// --continue opens the newest: one opened and left after the
	// conversation is what it would refuse.
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(filed, "abc.jsonl"), later, later); err != nil {
		t.Fatal(err)
	}
	if claude.HasConversation(dir) {
		t.Error("an older conversation counts while the newest transcript holds no turn of the user's")
	}
}

// A status revier does not know is one WARN, its text cut, and the session's
// next known status is one recovered line.
func TestInspectLogsAnUnknownStatusOnce(t *testing.T) {
	for i, status := range []string{"weird", strings.Repeat("x", 3000)} {
		out := testenv.CaptureLog(t)

		pid := 9100 + i
		listing := func(s string) func(context.Context) ([]byte, error) {
			line, err := json.Marshal([]map[string]any{{"pid": pid, "sessionId": fmt.Sprintf("unknown-%d", i), "status": s}})
			return agents(string(line), err)
		}
		now := time.Now()
		p := &claude.Probe{SessionsDir: t.TempDir()}
		p.SetNow(func() time.Time { return now })
		p.SetAgents(listing(status))
		panel := revier.Panel{ID: "1", PID: pid}
		for range 2 {
			if st, err := p.Inspect(t.Context(), panel); err != nil || st.Status != revier.StatusUnknown || st.Session == "" {
				t.Fatalf("Inspect = %+v, %v; want unknown with its session", st, err)
			}
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if len(lines) != 1 {
			t.Fatalf("status %.10q: %d lines, want one: %s", status, len(lines), out.String())
		}
		var line struct {
			Level, Msg, Err string
			AgentPID        int `json:"agent_pid"`
		}
		if err := json.Unmarshal([]byte(lines[0]), &line); err != nil {
			t.Fatal(err)
		}
		quoted := fmt.Sprintf("%q", status)
		if line.Level != "WARN" || line.Msg != "probe" || line.AgentPID != pid || !strings.Contains(line.Err, quoted[:min(len(quoted), 40)]) || len(line.Err) >= 100 {
			t.Errorf("line = %+v, want a WARN probe line with the status, under 100 characters", line)
		}

		out.Reset()
		now = now.Add(claude.MaxAge + time.Second)
		p.SetAgents(listing("busy"))
		if _, err := p.Inspect(t.Context(), panel); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "probe: recovered") || strings.Count(out.String(), "\n") != 1 {
			t.Errorf("after a known status: %s, want one recovered line", out.String())
		}
	}
}

// A session whose unknown status turns empty has not recovered: it is still
// unknown, and only its next known status writes the recovered line.
func TestAnEmptyStatusAfterAnUnknownOneIsNoRecovery(t *testing.T) {
	out := testenv.CaptureLog(t)

	now := time.Now()
	p := &claude.Probe{SessionsDir: t.TempDir()}
	p.SetNow(func() time.Time { return now })
	panel := revier.Panel{ID: "1", PID: 9300}
	for _, status := range []string{"weird", "", "idle"} {
		p.SetAgents(agents(fmt.Sprintf(`[{"pid":9300,"sessionId":"turning","status":%q}]`, status), nil))
		if _, err := p.Inspect(t.Context(), panel); err != nil {
			t.Fatal(err)
		}
		now = now.Add(claude.MaxAge + time.Second)
		if status == "" && strings.Contains(out.String(), "recovered") {
			t.Fatalf("an empty status after an unknown one wrote: %s", out.String())
		}
	}
	if !strings.Contains(out.String(), "probe: recovered") {
		t.Errorf("a known status after the unknown one wrote no recovered line: %s", out.String())
	}
}

// A session Claude Code lists before it gives it a status, with an empty
// status or none, is unknown and logs nothing, nor does its first status: it
// is how every agent starts, not a status revier does not know.
func TestInspectOfASessionWithNoStatusYetLogsNothing(t *testing.T) {
	for i, entry := range []map[string]any{
		{"status": ""},
		{},
	} {
		out := testenv.CaptureLog(t)

		pid := 9200 + i
		entry["pid"], entry["sessionId"] = pid, fmt.Sprintf("starting-%d", i)
		line, err := json.Marshal([]map[string]any{entry})
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		p := &claude.Probe{SessionsDir: t.TempDir()}
		p.SetNow(func() time.Time { return now })
		p.SetAgents(agents(string(line), nil))
		panel := revier.Panel{ID: "1", PID: pid}
		if st, err := p.Inspect(t.Context(), panel); err != nil || st.Status != revier.StatusUnknown || st.Session == "" {
			t.Fatalf("Inspect of %s = %+v, %v; want unknown with its session", line, st, err)
		}

		now = now.Add(claude.MaxAge + time.Second)
		p.SetAgents(agents(fmt.Sprintf(`[{"pid":%d,"sessionId":"starting-%d","status":"idle"}]`, pid, i), nil))
		if st, err := p.Inspect(t.Context(), panel); err != nil || st.Status != revier.StatusIdle {
			t.Fatalf("Inspect once it has a status = %+v, %v; want idle", st, err)
		}
		if out.Len() != 0 {
			t.Errorf("a session with no status yet, then idle, logged: %s", out.String())
		}
	}
}

// A conversation is running while Claude Code lists it, also in the background
// where it has no pid, and the command is asked each time.
func TestRunningFindsAListedConversation(t *testing.T) {
	src := &counted{out: `[{"pid": 101, "sessionId": "panel", "cwd": "/a"}, {"sessionId": "background", "cwd": "/b"}]`}
	p := &claude.Probe{}
	p.SetAgents(src.agents)
	for id, want := range map[revier.SessionID]string{"panel": "/a", "background": "/b", "ended": ""} {
		dir, running, err := p.Running(t.Context(), id)
		if err != nil || dir != want || running != (want != "") {
			t.Errorf("Running(%s) = %q, %v, %v; want %q", id, dir, running, err, want)
		}
	}
	if src.runs != 3 {
		t.Errorf("the command ran %d times, want 3", src.runs)
	}
	p.SetAgents(agents("", errors.New("no claude")))
	if _, _, err := p.Running(t.Context(), "panel"); err == nil {
		t.Error("a listing that failed: no error")
	}
	p.SetAgents(agents("", fmt.Errorf("claude agents --json: %w", exec.ErrNotFound)))
	if _, running, err := p.Running(t.Context(), "panel"); err != nil || running {
		t.Errorf("with no claude on PATH: running %v, %v; want not running and no error", running, err)
	}
}
