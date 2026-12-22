// Package proc implements a Host over /proc: the agents and shells that
// `revier agent exec` started on this machine for a terminal on another one
// (decisions/0084).
//
// Such a process runs under sshd and in no terminal this machine has, so no
// runtime lists it. It carries variables in its environment instead: the
// workspace it was started for, the tag the terminal that started it knows it
// by, the kind of panel it was started as, and the named agent it runs, if
// any. One instance is reported per workspace, with one panel per tag, marked
// as an agent's when it was started as one, and with its named agent.
//
// The host lists and does nothing else. What it lists is shown in a terminal
// elsewhere, so there is nothing here to open or to focus.
//
// The package is also the one reader of a process's parent, children,
// environment and peer on this machine, for the kitty and hc hosts and the
// order of a shutdown.
package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/hk9890/revier/pkg/revier"
)

const (
	// TagVar names a panel: the terminal that started the process chose it.
	TagVar = "REVIER_TAG"

	// WorkspaceVar names the instance: the realization the process was
	// started for, which is what that realization's Match finds.
	WorkspaceVar = "REVIER_WORKSPACE"

	// AgentVar names the named agent the process runs. The default agent
	// and a shell carry it empty, so a name inherited from the environment
	// `revier agent exec` ran in does not mark them.
	AgentVar = "REVIER_AGENT"

	// KindVar names the kind of panel the process was started as: an
	// agent's for `revier agent exec`, a shell's for `revier shell exec`.
	// The shell carries its own, so a kind inherited from the environment
	// `revier shell exec` ran in does not mark it an agent's.
	KindVar = "REVIER_KIND"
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

// CommandVars name what a revier command sets in what it starts. A server
// started under one hands them to every program it starts, and this host
// then lists that program under a tag that is not its own.
var CommandVars = []string{TagVar, WorkspaceVar, AgentVar, KindVar}

// Without is env without the variables names name. env itself is left as it
// was.
func Without(env, names []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, name)
	})
}

// ErrListsOnly refuses an Open or a Focus.
var ErrListsOnly = errors.New("proc: lists what `revier agent exec` started and opens nothing")

// Host lists tagged processes. The zero value reads /proc.
type Host struct {
	// Root replaces /proc in tests.
	Root string
}

func (h *Host) Name() string { return "proc" }

func (h *Host) root() string {
	if h.Root != "" {
		return h.Root
	}
	return "/proc"
}

// Probe needs a /proc that lists this process with its environment.
func (h *Host) Probe(context.Context) error {
	if h.Root != "" {
		return nil
	}
	if _, err := os.ReadFile(filepath.Join(h.root(), "self", "environ")); err != nil {
		return fmt.Errorf("proc: %w", err)
	}
	return nil
}

type process struct {
	pid, ppid, pgrp, tty, tpgid int
	tag, workspace, agent, kind string
	cmdline                     []string
}

// Instances reads /proc once. A process of another user refuses the read of
// its environment and is passed over, as is one that ended meanwhile.
func (h *Host) Instances(context.Context) ([]revier.Instance, error) {
	scanned, err := scan(h.root(), TagVar, WorkspaceVar, AgentVar, KindVar)
	if err != nil {
		return nil, fmt.Errorf("proc: %w", err)
	}
	byTag := map[string][]process{}
	for pid, vars := range scanned {
		if p, ok := h.read(pid, vars); ok {
			byTag[p.tag] = append(byTag[p.tag], p)
		}
	}

	panels := map[string][]revier.Panel{}
	for tag, tagged := range byTag {
		p, ok := nearest(tagged)
		if !ok {
			continue
		}
		panel := revier.Panel{ID: revier.PanelID(tag), Kind: kindOf(p.cmdline), PID: p.pid, Command: p.cmdline, Vars: marks(p)}
		panels[p.workspace] = append(panels[p.workspace], panel)
	}
	out := make([]revier.Instance, 0, len(panels))
	for workspace, ps := range panels {
		sort.Slice(ps, func(i, j int) bool { return ps[i].PID < ps[j].PID })
		out = append(out, revier.Instance{
			Ref:    revier.TargetRef{Host: h.Name(), ID: workspace, Title: workspace},
			Title:  workspace,
			Panels: ps,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ref.ID < out[j].Ref.ID })
	return out, nil
}

func (h *Host) read(pid int, vars map[string]string) (process, bool) {
	if vars[WorkspaceVar] == "" {
		return process{}, false
	}
	p, ok := readProcess(h.root(), pid)
	p.tag, p.workspace, p.agent, p.kind = vars[TagVar], vars[WorkspaceVar], vars[AgentVar], vars[KindVar]
	return p, ok
}

// marks is the panel variables of a served process, as a runtime sets them on
// a panel it opened: the agent's kind on a panel started as an agent's, which
// makes a program in it that is no shell an agent (decisions/0228), and the
// name of the named agent it runs. A shell's panel, and the default agent's
// name, carry none.
func marks(p process) map[string]string {
	vars := map[string]string{}
	if p.kind == string(revier.PanelAgent) {
		vars[revier.PanelKindVar] = string(revier.PanelAgent)
	}
	if p.agent != "" {
		vars[revier.PanelAgentVar] = p.agent
	}
	if len(vars) == 0 {
		return nil
	}
	return vars
}

// readProcess reads one process from the /proc tree at root. One that ended
// and that its parent has not waited for yet has no command, and is not read.
func readProcess(root string, pid int) (process, bool) {
	p := process{pid: pid}
	dir := filepath.Join(root, strconv.Itoa(pid))
	cmdline, err := os.ReadFile(filepath.Join(dir, "cmdline"))
	if err != nil || len(cmdline) == 0 {
		return process{}, false
	}
	p.cmdline = strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
	stat, err := os.ReadFile(filepath.Join(dir, "stat"))
	if err != nil {
		return process{}, false
	}
	// state, ppid, pgrp, session, tty, tpgid.
	fields := statFields(stat)
	if len(fields) < 6 {
		return process{}, false
	}
	for _, f := range []struct {
		into *int
		at   int
	}{{&p.ppid, 1}, {&p.pgrp, 2}, {&p.tty, 4}, {&p.tpgid, 5}} {
		if *f.into, err = strconv.Atoi(fields[f.at]); err != nil {
			return process{}, false
		}
	}
	return p, true
}

// nearest is the panel's process among those that carry one tag: the program
// in the foreground of the panel's terminal nearest the one `revier agent
// exec` became that is not a shell, as the kitty host reads a window's
// foreground. Everything the program starts inherits the tag - a tool, or a
// second agent run with `claude -p`, which Claude Code lists as a session of
// its own - and is deeper. With shells alone in the foreground, the panel is
// the first of them.
//
// The terminal is the one the tagged process nearest the top of the tree
// runs on, the pty sshd gave it, and only its foreground process group is the
// panel's: a helper a shell's profile started is in the background or on a pty
// of its own, a daemon has no terminal, and a process that outlived the
// terminal - the ssh ended, the pty hung up - is in no foreground group. A tag
// with nothing in the foreground has no panel.
func nearest(tagged []process) (process, bool) {
	byPID := make(map[int]process, len(tagged))
	for _, p := range tagged {
		byPID[p.pid] = p
	}
	depth := func(p process) int {
		d := 0
		for {
			parent, ok := byPID[p.ppid]
			if !ok || d > len(tagged) {
				return d
			}
			p, d = parent, d+1
		}
	}
	sort.Slice(tagged, func(i, j int) bool {
		if di, dj := depth(tagged[i]), depth(tagged[j]); di != dj {
			return di < dj
		}
		return tagged[i].pid < tagged[j].pid
	})
	tty := 0
	for _, p := range tagged {
		if p.tty != 0 {
			tty = p.tty
			break
		}
	}
	var foreground []process
	for _, p := range tagged {
		if tty != 0 && p.tty == tty && p.pgrp == p.tpgid {
			foreground = append(foreground, p)
		}
	}
	for _, p := range foreground {
		if !isShell(p.cmdline) {
			return p, true
		}
	}
	if len(foreground) == 0 {
		return process{}, false
	}
	return foreground[0], true
}

func kindOf(cmdline []string) revier.PanelKind {
	if isShell(cmdline) {
		return revier.PanelShell
	}
	return revier.PanelTool
}

func isShell(cmdline []string) bool {
	if len(cmdline) == 0 {
		return true
	}
	return revier.IsShell(cmdline[0])
}

func (h *Host) Open(context.Context, revier.Realization) (revier.TargetRef, error) {
	return revier.TargetRef{}, ErrListsOnly
}

func (h *Host) Focus(context.Context, revier.TargetRef) error { return ErrListsOnly }

// Focused is never one of these: focus is in a terminal on another machine.
func (h *Host) Focused(context.Context) (revier.TargetRef, error) { return revier.TargetRef{}, nil }

// statFields is the fields of a /proc stat line after the command name. The
// name is in parentheses and may hold spaces and parentheses of its own, so
// the fields are counted from its last closing one: state, then ppid.
func statFields(stat []byte) []string {
	return strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
}

// scan reads the environment of every process in the /proc tree at root once,
// and returns by pid each process whose environment sets key to a value, with
// key and those of more that it sets.
// A process of another user refuses the read of its environment and is passed
// over, as is one that ended meanwhile.
func scan(root, key string, more ...string) (map[int]map[string]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	setsKey := []byte(key + "=")
	out := map[int]map[string]string{}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		env, err := os.ReadFile(filepath.Join(root, e.Name(), "environ"))
		if err != nil || !bytes.Contains(env, setsKey) {
			continue
		}
		vars := map[string]string{}
		for _, kv := range strings.Split(string(env), "\x00") {
			name, value, _ := strings.Cut(kv, "=")
			if name == key || slices.Contains(more, name) {
				vars[name] = value
			}
		}
		if vars[key] != "" {
			out[pid] = vars
		}
	}
	return out, nil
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
// AgentSessionVars and CommandVars are set empty: Claude Code and revier read
// an empty one as unset, and a terminal's variable set empty would read as
// set.
func Cleared(root string, pid int, names []string) map[string]string {
	cleared := map[string]string{}
	env, err := os.ReadFile(filepath.Join(root, strconv.Itoa(pid), "environ"))
	held := strings.Split(string(env), "\x00")
	for _, name := range names {
		holds := slices.ContainsFunc(held, func(kv string) bool { return strings.HasPrefix(kv, name+"=") })
		if err == nil && holds || err != nil && (slices.Contains(AgentSessionVars, name) || slices.Contains(CommandVars, name)) {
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
