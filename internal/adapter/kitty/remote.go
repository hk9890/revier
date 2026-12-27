// Package kitty implements the View of hc over kitty's remote control: kitty
// windows that attach hc's terminals, one OS window per instance. It runs no
// program of a workspace: hc does. It also holds the keys kitty's
// configuration carries for revier (termkeys.go), and finds the windows that
// show another machine's projects (away.go).
//
// Four facts about kitty shape this adapter, verified on kitty 0.48 unless a
// bullet says otherwise:
//
//   - `kitten @ ls` reports no OS window title. The identity revier gives an OS
//     window is therefore its WM instance name (`--os-window-name`, read back
//     as `wm_name`), and the same value is set as the OS window title so a
//     window host sees it too.
//   - Each kitty process listens on its own socket, and a kitty option is its
//     whole process's. So the view opens its windows in a kitty of its own, the
//     workspace kitty, and never in one the user started: that kitty's options
//     would reach them. A key pressed in any kitty names that kitty's socket in
//     KITTY_LISTEN_ON.
//   - `--start-as=hidden` starts kitty with one OS window it never shows, not
//     with none. Its `platform_window_id` is null, but so is every window's
//     on Wayland (verified on kitty 0.49.2), so the hidden window is told
//     apart by the name it has.
//   - `kitten @ focus-window` focuses inside kitty but does not raise the OS
//     window under GNOME on Wayland: the compositor refuses a focus request
//     that did not come from user input. Raising is the window host's job,
//     which the core arranges because the view's Capabilities report OSWindows.
//
// Windows are opened with `kitten @ launch`, never `kitty --session`:
// a session file handed to a running kitty starts a new process, not a new
// window.
package kitty

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/hk9890/revier/internal/adapter/proc"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/pkg/revier"
)

// remote is kitty's remote control. The zero value uses the real kitten binary
// and discovers sockets; tests inject recorders through export_test.go.
type remote struct {
	run       func(ctx context.Context, socket string, args ...string) ([]byte, error)
	sockets   func() []string
	start     func(ctx context.Context, args ...string) error
	ownSocket func() string
	parent    func(pid int) (int, bool)
}

// The subset of `kitten @ ls` the view reads.
type osWindow struct {
	WMName    string `json:"wm_name"`
	IsFocused bool   `json:"is_focused"`
	// LastFocused marks the OS window of this kitty process that had the
	// keyboard last, which it stays while another program has it; false
	// from a kitty that does not say.
	LastFocused bool  `json:"last_focused"`
	Tabs        []tab `json:"tabs"`
}

type tab struct {
	ID       int      `json:"id"`
	IsActive bool     `json:"is_active"`
	Windows  []window `json:"windows"`
}

type window struct {
	ID         int               `json:"id"`
	PID        int               `json:"pid"`
	IsActive   bool              `json:"is_active"`
	UserVars   map[string]string `json:"user_vars"`
	CWD        string            `json:"cwd"`
	Foreground []process         `json:"foreground_processes"`
	// Created is when kitty made the window, in ns since the epoch; 0 from a
	// kitty that does not say.
	Created int64 `json:"created_at"`
	// Status is the window's OSC 7501 records, which kitty keeps from 0.50.
	// They are decoded one by one in recordsOf: a record in a shape revier does
	// not read must not fail the listing of every window.
	Status json.RawMessage `json:"program_status"`
}

type process struct {
	PID     int      `json:"pid"`
	Cmdline []string `json:"cmdline"`
	CWD     string   `json:"cwd"`
}

// kittenPath finds the kitten binary. Since kitty 0.44 it is not always on
// PATH, but it always sits next to kitty.
func kittenPath() (string, error) {
	if p, err := exec.LookPath("kitten"); err == nil {
		return p, nil
	}
	kitty, err := exec.LookPath("kitty")
	if err != nil {
		return "", fmt.Errorf("kitten not on PATH and kitty not on PATH: %w", err)
	}
	if real, err := filepath.EvalSymlinks(kitty); err == nil {
		kitty = real
	}
	p := filepath.Join(filepath.Dir(kitty), "kitten")
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("kitten not on PATH and not beside kitty at %s", p)
	}
	return p, nil
}

func (r *remote) kitten(ctx context.Context, socket string, args ...string) ([]byte, error) {
	if r.run != nil {
		return r.run(ctx, socket, args...)
	}
	bin, err := kittenPath()
	if err != nil {
		return nil, err
	}
	var out, errb bytes.Buffer
	c := procgroup.CommandContext(ctx, bin, append([]string{"@", "--to", socket}, args...)...)
	c.Stdout, c.Stderr = &out, &errb
	if err := procgroup.Run(c); err != nil {
		// The reason stands before the whole command, as a surface with one line
		// cuts the end.
		return nil, fmt.Errorf("kitten @ %s: %w (kitten @ --to %s %s)", args[0], procgroup.Failed(err, errb.Bytes()), socket, strings.Join(args, " "))
	}
	return out.Bytes(), nil
}

// ls lists one socket's OS windows.
func (r *remote) ls(ctx context.Context, socket string) ([]osWindow, error) {
	raw, err := r.kitten(ctx, socket, "ls")
	if err != nil {
		return nil, err
	}
	var windows []osWindow
	if err := json.Unmarshal(raw, &windows); err != nil {
		return nil, fmt.Errorf("kitten @ --to %s ls: %w", socket, err)
	}
	return windows, nil
}

// launch runs `kitten @ launch` and returns the id of the window it made.
func (r *remote) launch(ctx context.Context, socket string, args ...string) (int, error) {
	out, err := r.kitten(ctx, socket, append([]string{"launch"}, args...)...)
	if err != nil {
		return 0, err
	}
	id, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, fmt.Errorf("kitty: launch reported %q, not a window id", strings.TrimSpace(string(out)))
	}
	return id, nil
}

// here is the control socket of the kitty this process was started from. A
// window's environment names it, and a key's background launch gets it with
// --copy-env (verified on kitty 0.48; without it the variable is empty).
func (r *remote) here() string {
	if r.ownSocket != nil {
		return r.ownSocket()
	}
	return os.Getenv("KITTY_LISTEN_ON")
}

// recordsOf is the window's OSC 7501 records, and none when kitty reports
// none. A record that does not decode is left out, and the others stay.
func recordsOf(w window) []revier.ProgramStatus {
	var raw []json.RawMessage
	if json.Unmarshal(w.Status, &raw) != nil {
		return nil
	}
	var out []revier.ProgramStatus
	for _, one := range raw {
		var r revier.ProgramStatus
		if json.Unmarshal(one, &r) == nil {
			out = append(out, r)
		}
	}
	return out
}

// dirOf is the directory of the program the window runs, as --cwd=current
// takes it from the foreground. The window's own cwd is not always that
// program's: up to kitty 0.49 it is the window's first process's, which a
// `kitten run-shell` wrapper keeps where the window started. From kitty 0.50 it
// is the directory of the program the wrapper runs (verified on kitty 0.50.0).
func dirOf(w window, parent func(pid int) (int, bool)) string {
	pid := programOf(w.Foreground, w.PID, parent)
	for _, p := range w.Foreground {
		if p.PID == pid && p.CWD != "" {
			return p.CWD
		}
	}
	return w.CWD
}

// programOf is the process a window runs, among its foreground process group,
// whose own process is root: the one nearest root that is neither kitty's
// `run-shell` wrapper nor a shell. A `--hold` window wraps its command in both,
// and a program stays the window's while it runs a tool of its own. With nothing
// but wrappers and shells it is the last of them, and 0 with none.
//
// Up to kitty 0.49 the wrapper is root (verified on kitty 0.48). From kitty
// 0.50 `ls` reports the program the wrapper runs as the window's process, so
// that program is root, and the wrapper, its parent, is outside root's tree
// and dropped as any detached process is (verified on kitty 0.50.0). Once
// that program ends, the wrapper becomes the held shell in place, which is
// root under both.
//
// Nearness is by parent, not by kitty's order. kitty lists the group by pid,
// and a pid says nothing about who started whom once pids wrap. A process
// that has left root's tree is not the window's at all: `wl-copy`, which Claude
// Code starts to hold the clipboard, forks, lets its parent exit, and stays in
// the group, often with a lower pid than the agent. A process whose parents
// cannot be read - gone between the listing and the read - keeps kitty's order,
// after the ones placed in the tree.
func programOf(fg []process, root int, parent func(pid int) (int, bool)) int {
	last, best, bestRank := 0, 0, 0
	for _, p := range fg {
		r := rank(p.PID, root, parent)
		if r == detached {
			continue
		}
		last = p.PID
		if len(p.Cmdline) == 0 || isRunShell(p.Cmdline) || revier.IsShell(p.Cmdline[0]) {
			continue
		}
		if best == 0 || r < bestRank {
			best, bestRank = p.PID, r
		}
	}
	return cmp.Or(best, last)
}

// Ranks of a process that is not placed by its depth under the window's root.
const (
	unknown  = 1 << 20 // its parents could not be read: after every placed one
	detached = -1      // its parents lead somewhere else: not the panel's
)

// rank is how many parents up from pid the window's root is, unknown when a
// parent cannot be read, and detached when the chain reaches init without
// passing root.
func rank(pid, root int, parent func(int) (int, bool)) int {
	for depth := 0; depth < 64; depth++ {
		if pid == root {
			return depth
		}
		next, ok := parent(pid)
		if !ok {
			return unknown
		}
		if next <= 1 {
			return detached
		}
		pid = next
	}
	return detached
}

// parentOf is a process's parent. kitty runs on this machine, so its
// pids are this machine's and /proc here answers.
func (r *remote) parentOf(pid int) (int, bool) {
	if r.parent != nil {
		return r.parent(pid)
	}
	return proc.Parent(pid)
}

func isRunShell(cmdline []string) bool {
	return filepath.Base(cmdline[0]) == "kitten" && len(cmdline) > 1 && cmdline[1] == "run-shell"
}

// holdArgs keeps a window open after its command ends, so the output stays
// readable. A window with no command is kitty's own shell, and closes when the
// shell exits; --hold would start a new shell at a prompt in it instead (kitty
// 0.42 and later).
func holdArgs(p revier.PanelSpec) []string {
	if len(p.Command) == 0 {
		return nil
	}
	return []string{"--hold"}
}

// varArgs are the launch options that give a new window its user vars, in name
// order, so a launch's arguments are the same from one run to the next.
func varArgs(vars map[string]string) []string {
	var args []string
	for _, name := range slices.Sorted(maps.Keys(vars)) {
		args = append(args, "--var", name+"="+vars[name])
	}
	return args
}

// firstCurrent makes the first window of a tab of several the one current in
// its tab again: each later launch took that from it. kitty titles a tab after
// its current window, and a switch to the tab lands on it, so without this an
// agent's tab reads and lands as its shell. The action runs in the window's
// own tab, which moves neither the keyboard nor the OS window's focus. A
// failure leaves the tab on its last window, which runs as well as the first,
// so it fails nothing that started.
func (r *remote) firstCurrent(ctx context.Context, socket string, first int) {
	if _, err := r.kitten(ctx, socket, "action", "--match", "id:"+strconv.Itoa(first), "first_window"); err != nil {
		// Logs "kitty: first window current" at Warn with window, the kitty
		// window id of the tab's first window, and err: the tab was
		// opened, and is left on its last window.
		slog.Warn("kitty: first window current", "window", first, "err", err)
	}
}

// activeWindow is the window of the active tab that has the tab's focus, or
// the first window at all when kitty marks none.
func activeWindow(w osWindow) (int, bool) {
	for _, t := range w.Tabs {
		if !t.IsActive {
			continue
		}
		for _, win := range t.Windows {
			if win.IsActive {
				return win.ID, true
			}
		}
	}
	for _, t := range w.Tabs {
		if len(t.Windows) > 0 {
			return t.Windows[0].ID, true
		}
	}
	return 0, false
}

// lastFocused finds the OS window of the workspace kitties that had the
// keyboard last: the one its kitty marks last_focused. Each kitty marks one
// of its own, and nothing orders two kitties, so a mark in more than one
// finds none. So does a mark on the hidden window, which shows no workspace.
// A workspace kitty that does not answer may hold the mark, so it fails the
// search.
func (r *remote) lastFocused(ctx context.Context) (*osWindow, error) {
	var (
		found  *osWindow
		marks  int
		failed error
	)
	for _, s := range r.workspaces() {
		windows, err := r.ls(ctx, s)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		for i := range windows {
			if windows[i].LastFocused {
				found = &windows[i]
				marks++
			}
		}
	}
	if failed != nil {
		return nil, failed
	}
	if marks != 1 || found.WMName == workspaceName {
		return nil, nil
	}
	return found, nil
}
