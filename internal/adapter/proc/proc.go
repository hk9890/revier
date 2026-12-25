// Package proc reads the processes of this machine from /proc: a process's
// parent, children, environment and peer, for the kitty and hc hosts and the
// order of a shutdown.
package proc

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/hk9890/revier/pkg/revier"
)

// AgentSessionVars name what Claude Code sets in the environment of each
// program it runs, to tie that program to its own session. A server started
// from inside such a session hands them to every program it starts, and a
// Claude Code started there takes itself for that session's child: it saves
// no transcript, lists no session of its own, and holds the parent's
// messaging socket and token. TRACEPARENT, set when the session traces, ties
// a program's spans to that session's trace. Claude Code's configuration,
// such as CLAUDE_CONFIG_DIR, CLAUDE_CODE_USE_BEDROCK or ANTHROPIC_API_KEY, is
// the user's, and is not here.
var AgentSessionVars = []string{
	"AI_AGENT", "CLAUDECODE", "CLAUDE_CODE_BRIDGE_SESSION_ID", "CLAUDE_CODE_CHILD_SESSION",
	"CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_EXECPATH", "CLAUDE_CODE_INVOKED_SKILLS",
	"CLAUDE_CODE_MESSAGING_SOCKET", "CLAUDE_CODE_MESSAGING_TOKEN", "CLAUDE_CODE_SESSION_ATTENDED",
	"CLAUDE_CODE_SESSION_ID", "CLAUDE_EFFORT", "CLAUDE_PID", "TRACEPARENT",
}

// WithoutAgentSession is env, the environment a server is started with,
// without AgentSessionVars and without GIT_EDITOR=true. Claude Code sets
// GIT_EDITOR=true in each program it runs, so that git opens no editor; a
// server that kept it would give every shell a git commit that aborts on its
// empty message. Any other GIT_EDITOR is the user's and is kept, and no pane
// sets GIT_EDITOR empty: git runs an empty GIT_EDITOR as an editor, and fails.
// env itself is left as it was.
func WithoutAgentSession(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(AgentSessionVars, name) || kv == "GIT_EDITOR=true"
	})
}

// TerminalVars name what a terminal or a multiplexer sets in each program it
// runs. A server started inside one hands them to every program it starts,
// which then acts on a kitty window, a tmux pane, a herdr pane or an hc
// terminal that is not its own: revier may itself run inside any of them.
// hc's are here too: hc sets its own in each of its terminals over the env a
// run gives.
var TerminalVars = []string{
	"KITTY_WINDOW_ID", "KITTY_LISTEN_ON", "KITTY_PID", "KITTY_PUBLIC_KEY", "KITTY_INSTALLATION_DIR",
	"KITTY_SHELL_INTEGRATION", "WINDOWID",
	"TMUX", "TMUX_PANE",
	"ZELLIJ", "ZELLIJ_SESSION_NAME", "ZELLIJ_PANE_ID",
	"STY", "WEZTERM_PANE",
	"HERDR_ENV", "HERDR_SESSION", "HERDR_SOCKET_PATH", "HERDR_WORKSPACE_ID", "HERDR_TAB_ID", "HERDR_PANE_ID",
	"HC_TERMINAL_ID", "HC_TERMINAL_SOCKET", "HC_SCOPE",
}

// Without is env without the variables names name. env itself is left as it
// was.
func Without(env, names []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, name)
	})
}

type process struct {
	pgrp    int
	cmdline []string
}

// readProcess reads one process from the /proc tree at root. One that ended
// and that its parent has not waited for yet has no command, and is not read.
func readProcess(root string, pid int) (process, bool) {
	dir := filepath.Join(root, strconv.Itoa(pid))
	cmdline, err := os.ReadFile(filepath.Join(dir, "cmdline"))
	if err != nil || len(cmdline) == 0 {
		return process{}, false
	}
	stat, err := os.ReadFile(filepath.Join(dir, "stat"))
	if err != nil {
		return process{}, false
	}
	// state, ppid, pgrp.
	fields := statFields(stat)
	if len(fields) < 3 {
		return process{}, false
	}
	pgrp, err := strconv.Atoi(fields[2])
	if err != nil {
		return process{}, false
	}
	return process{pgrp: pgrp, cmdline: strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")}, true
}

func isShell(cmdline []string) bool {
	if len(cmdline) == 0 {
		return true
	}
	return revier.IsShell(cmdline[0])
}

// statFields is the fields of a /proc stat line after the command name. The
// name is in parentheses and may hold spaces and parentheses of its own, so
// the fields are counted from its last closing one: state, then ppid.
func statFields(stat []byte) []string {
	return strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
}

// Program is a program that runs in a terminal.
type Program struct {
	PID  int
	Argv []string
	// Dir is its working directory, empty when it cannot be read.
	Dir string
}

// ProgramUnder is the program a script runs without exec, from the /proc tree
// at root: the nearest below the process shell that is no shell, shares the
// process group shell leads, and reads from and writes to the terminal.
//
// A shell at its prompt gives each job a group of its own, so it has none. The
// group alone does not say so: a command substitution in a prompt and the tee
// of an `exec > >(tee log)` share the shell's group, and so does a script's
// background helper, which starts before the agent does. Each of them has a
// pipe or /dev/null in place of the terminal.
func ProgramUnder(root string, shell int) (Program, bool) {
	for level := children(root, shell); len(level) > 0; {
		var below []int
		for _, pid := range level {
			p, ok := readProcess(root, pid)
			if !ok || p.pgrp != shell {
				continue
			}
			if !isShell(p.cmdline) {
				if !onTerminal(root, pid) {
					continue
				}
				dir, _ := os.Readlink(filepath.Join(root, strconv.Itoa(pid), "cwd"))
				return Program{PID: pid, Argv: p.cmdline, Dir: dir}, true
			}
			below = append(below, children(root, pid)...)
		}
		level = below
	}
	return Program{}, false
}

// onTerminal reports a process whose stdin and stdout are both a terminal.
func onTerminal(root string, pid int) bool {
	for _, fd := range []string{"0", "1"} {
		file, err := os.Readlink(filepath.Join(root, strconv.Itoa(pid), "fd", fd))
		if err != nil || !strings.HasPrefix(file, "/dev/pts/") {
			return false
		}
	}
	return true
}

// children is the pids of the processes pid's main thread started, in the
// order it started them. A shell starts every one of its from that thread.
func children(root string, pid int) []int {
	id := strconv.Itoa(pid)
	list, _ := os.ReadFile(filepath.Join(root, id, "task", id, "children"))
	var out []int
	for _, f := range strings.Fields(string(list)) {
		if child, err := strconv.Atoi(f); err == nil {
			out = append(out, child)
		}
	}
	return out
}

// Parent reads a process's parent from this machine's /proc.
func Parent(pid int) (int, bool) {
	stat, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0, false
	}
	fields := statFields(stat)
	if len(fields) < 2 {
		return 0, false
	}
	ppid, err := strconv.Atoi(fields[1])
	return ppid, err == nil
}

// EnvIn is the value of the variable name in the environment of process pid,
// from the /proc tree at root, which a test replaces. It is false when the
// environment cannot be read or does not set name.
func EnvIn(root string, pid int, name string) (string, bool) {
	env, err := os.ReadFile(filepath.Join(root, strconv.Itoa(pid), "environ"))
	if err != nil {
		return "", false
	}
	for kv := range strings.SplitSeq(string(env), "\x00") {
		if value, ok := strings.CutPrefix(kv, name+"="); ok {
			return value, true
		}
	}
	return "", false
}

// Cleared is the env that keeps names from a program the server pid starts,
// from the /proc tree at root: each of names that the server's own
// environment holds, set empty. A server's env sets a variable and cannot
// remove one, and a tool that tests a variable for being set, not for a
// value, takes an empty one as set, so a name the server does not hold is
// left out. When the environment cannot be read, only the names among
// AgentSessionVars are set empty: Claude Code reads an empty one as unset, and
// a terminal's variable set empty would read as set.
func Cleared(root string, pid int, names []string) map[string]string {
	cleared := map[string]string{}
	env, err := os.ReadFile(filepath.Join(root, strconv.Itoa(pid), "environ"))
	held := strings.Split(string(env), "\x00")
	for _, name := range names {
		holds := slices.ContainsFunc(held, func(kv string) bool { return strings.HasPrefix(kv, name+"=") })
		if err == nil && holds || err != nil && slices.Contains(AgentSessionVars, name) {
			cleared[name] = ""
		}
	}
	return cleared
}

// ServerPATH is the PATH the server with process pid starts a program with:
// its own, from the /proc tree at root, which a test replaces. With an
// environment that cannot be read or holds no PATH, it is this process's.
func ServerPATH(root string, pid int) string {
	if path, ok := EnvIn(root, pid, "PATH"); ok {
		return path
	}
	return os.Getenv("PATH")
}

// PeerPID is the pid of the process at the other end of a Unix socket, as
// the kernel reports it.
func PeerPID(conn *net.UnixConn) (int, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, err
	}
	var cred *syscall.Ucred
	var credErr error
	if err := raw.Control(func(fd uintptr) {
		cred, credErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil {
		return 0, err
	}
	if credErr != nil {
		return 0, credErr
	}
	return int(cred.Pid), nil
}

// RunsUnder reports a panel the calling process runs under: the panel's
// process is this process or one of its ancestors. The ancestors are read on
// the first ask, so a command that closes nothing reads none.
func RunsUnder() func(revier.Panel) bool {
	ancestors := sync.OnceValue(func() map[int]bool {
		mine := map[int]bool{}
		for pid := os.Getpid(); pid > 1 && !mine[pid]; {
			mine[pid] = true
			ppid, ok := Parent(pid)
			if !ok {
				break
			}
			pid = ppid
		}
		return mine
	})
	return func(p revier.Panel) bool { return p.PID > 0 && ancestors()[p.PID] }
}
