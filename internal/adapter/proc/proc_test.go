package proc_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/proc"
)

// fake writes one process of the process group pgrp under root, as /proc shows
// it.
func fake(t *testing.T, root string, pid, ppid, pgrp int, cmdline []string, env ...string) {
	t.Helper()
	dir := filepath.Join(root, strconv.Itoa(pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"environ": strings.Join(env, "\x00") + "\x00",
		"cmdline": strings.Join(cmdline, "\x00") + "\x00",
		"stat":    fmt.Sprintf("%d (a (odd) name) S %d %d 1", pid, ppid, pgrp),
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A variable is read whole, an '=' in its value included, and one that a
// longer name only starts with is not it.
func TestEnvInReadsOneVariable(t *testing.T) {
	root := t.TempDir()
	fake(t, root, 30, 1, 30, []string{"server"}, "PATHS=no", "PATH=/a:/b=c")
	if got, ok := proc.EnvIn(root, 30, "PATH"); !ok || got != "/a:/b=c" {
		t.Errorf("EnvIn(PATH) = %q, %v; want /a:/b=c", got, ok)
	}
	if got, ok := proc.EnvIn(root, 30, "HOME"); ok {
		t.Errorf("EnvIn(HOME) = %q, want unset", got)
	}
	if got, ok := proc.EnvIn(root, 31, "PATH"); ok {
		t.Errorf("EnvIn of a process that is gone = %q, want unset", got)
	}
}

// A server is started without the agent session and without the
// GIT_EDITOR=true of a Claude Code session, and keeps the rest: Claude
// Code's configuration, the user's own GIT_EDITOR, and a variable whose name
// only starts like one of the list's.
func TestWithoutAgentSessionKeepsTheUsersConfiguration(t *testing.T) {
	kept := []string{
		"PATH=/bin", "CLAUDE_CONFIG_DIR=/c", "CLAUDE_CODE_USE_BEDROCK=1", "ANTHROPIC_MODEL=m",
		"GIT_EDITOR=vim", "CLAUDE_PIDS=1", "TRACEPARENTS=x",
	}
	env := []string{"GIT_EDITOR=true"}
	for _, name := range proc.AgentSessionVars {
		env = append(env, name+"=x")
	}
	env = append(env, kept...)
	given := slices.Clone(env)
	if got := proc.WithoutAgentSession(env); !slices.Equal(got, kept) {
		t.Errorf("WithoutAgentSession = %q, want %q", got, kept)
	}
	if !slices.Equal(env, given) {
		t.Errorf("WithoutAgentSession changed its input to %q", env)
	}
}

// Without drops each variable named, and keeps one whose name only starts
// like one of them. The environment given is left as it was.
func TestWithoutDropsTheNamedVariablesAlone(t *testing.T) {
	env := []string{"TMUX=/t,1,0", "PATH=/bin", "STY=outer", "TMUXX=1"}
	given := slices.Clone(env)
	if got, want := proc.Without(env, []string{"TMUX", "STY"}), []string{"PATH=/bin", "TMUXX=1"}; !slices.Equal(got, want) {
		t.Errorf("Without = %q, want %q", got, want)
	}
	if !slices.Equal(env, given) {
		t.Errorf("Without changed its input to %q", env)
	}
}

// Only a name the server's environment holds is set empty: one it does not
// hold is left out, a pane given it empty would take it as set. A name that
// a held one only starts with is not held. An environment that cannot be
// read sets the agent session's names empty alone: Claude Code reads an empty
// one as unset, and a terminal's empty one reads as set.
func TestClearedSetsEmptyOnlyTheNamesTheServerHolds(t *testing.T) {
	root := t.TempDir()
	fake(t, root, 30, 1, 30, []string{"server"}, "TMUX_PANE=%1", "AI_AGENT=claude", "CLAUDECODE=")
	names := []string{"TMUX", "TMUX_PANE", "AI_AGENT", "CLAUDECODE", "CLAUDE_PID"}
	if got, want := proc.Cleared(root, 30, names), map[string]string{"TMUX_PANE": "", "AI_AGENT": "", "CLAUDECODE": ""}; !maps.Equal(got, want) {
		t.Errorf("Cleared = %v, want %v", got, want)
	}
	if got, want := proc.Cleared(root, 31, names), map[string]string{"AI_AGENT": "", "CLAUDECODE": "", "CLAUDE_PID": ""}; !maps.Equal(got, want) {
		t.Errorf("Cleared of a server whose environment cannot be read = %v, want %v", got, want)
	}
}

// A server's PATH is its own; one whose environment cannot be read, or holds
// no PATH, starts a program with this process's.
func TestServerPATHIsTheServersOwn(t *testing.T) {
	root := t.TempDir()
	fake(t, root, 30, 1, 30, []string{"server"}, "PATH=/server/bin")
	fake(t, root, 32, 1, 32, []string{"server"}, "HOME=/h")
	t.Setenv("PATH", "/mine")
	for pid, want := range map[int]string{30: "/server/bin", 31: "/mine", 32: "/mine"} {
		if got := proc.ServerPATH(root, pid); got != want {
			t.Errorf("ServerPATH(%d) = %q, want %q", pid, got, want)
		}
	}
}

// below records which processes pid started, as /proc lists them.
func below(t *testing.T, root string, pid int, pids ...int) {
	t.Helper()
	id := strconv.Itoa(pid)
	dir := filepath.Join(root, id, "task", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "children"), []byte(strings.Trim(fmt.Sprint(pids), "[]")+" "), 0o644); err != nil {
		t.Fatal(err)
	}
}

// stdio records what a process reads from and writes to.
func stdio(t *testing.T, root string, pid int, stdin, stdout string) {
	t.Helper()
	dir := filepath.Join(root, strconv.Itoa(pid), "fd")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for fd, file := range map[string]string{"0": stdin, "1": stdout} {
		if err := os.Symlink(file, filepath.Join(dir, fd)); err != nil {
			t.Fatal(err)
		}
	}
}

// pts is the panel's terminal as a process's stdin and stdout name it.
const pts = "/dev/pts/5"

// A script that does not exec keeps what it runs in its own process group,
// however many shells are between the two. What that program runs in turn is
// not the panel's, and neither is a background helper, started first, whose
// stdin is no terminal.
func TestProgramUnderAScriptIsTheNearestThatIsNoShell(t *testing.T) {
	root := t.TempDir()
	fake(t, root, 700, 1, 700, []string{"/bin/sh", "/x/agent.sh"})
	fake(t, root, 701, 700, 700, []string{"bash", "-c", "claude; true"})
	fake(t, root, 702, 701, 700, []string{"claude", "--resume", "abc"})
	fake(t, root, 703, 702, 700, []string{"rg", "x"})
	fake(t, root, 699, 700, 700, []string{"watcher"})
	stdio(t, root, 699, "/dev/null", pts)
	stdio(t, root, 702, pts, pts)
	stdio(t, root, 703, pts, pts)
	below(t, root, 700, 699, 701)
	below(t, root, 701, 702)
	below(t, root, 702, 703)
	if err := os.Symlink("/p/sub", filepath.Join(root, "702", "cwd")); err != nil {
		t.Fatal(err)
	}

	got, ok := proc.ProgramUnder(root, 700)
	if !ok || got.PID != 702 || !slices.Equal(got.Argv, []string{"claude", "--resume", "abc"}) || got.Dir != "/p/sub" {
		t.Errorf("ProgramUnder = %+v, %v; want claude on pid 702 in /p/sub", got, ok)
	}
}

// A shell at its prompt has no program under it: a job is in a process group
// of its own, a child that ended and was not waited for has no command, and
// the tee its rc file logs through and a command its prompt substitutes are
// each on a pipe.
func TestAShellAtItsPromptHasNoProgramUnderIt(t *testing.T) {
	root := t.TempDir()
	fake(t, root, 800, 1, 800, []string{"-zsh"})
	fake(t, root, 801, 800, 801, []string{"sleep", "100"})
	fake(t, root, 802, 800, 800, nil)
	if err := os.WriteFile(filepath.Join(root, "802", "cmdline"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	fake(t, root, 803, 800, 800, []string{"tee", "log"})
	fake(t, root, 804, 800, 800, []string{"git", "status"})
	stdio(t, root, 801, pts, pts)
	stdio(t, root, 802, pts, pts)
	stdio(t, root, 803, "pipe:[1]", pts)
	stdio(t, root, 804, pts, "pipe:[2]")
	below(t, root, 800, 801, 802, 803, 804)

	if got, ok := proc.ProgramUnder(root, 800); ok {
		t.Errorf("ProgramUnder = %+v, want none", got)
	}
}
