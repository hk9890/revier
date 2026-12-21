// Package kitty implements a Runtime and the View that shows it over kitty's
// remote control: the same kitty processes run the programs and draw them, so
// a kitty window id names a runtime panel directly.
// It also implements the View of a runtime that draws nothing, hc, in
// view.go: kitty windows that attach that runtime's panels.
//
// kitty is the terminal this machine actually uses; hc is the runtime that
// headless tests run on. An instance is a kitty OS window, and the
// kitty windows inside it, across all of its tabs, are the panels a probe
// reads.
//
// Four facts about kitty shape this adapter, verified on kitty 0.48 unless a
// bullet says otherwise:
//
//   - `kitten @ ls` reports no OS window title. The identity revier gives an OS
//     window is therefore its WM instance name (`--os-window-name`, read back
//     as `wm_name`), and the same value is set as the OS window title so a
//     window host sees it too. A window kitty opened from a session file
//     carries the default name "kitty" and is not recognisable to revier.
//   - Each kitty process listens on its own socket. With
//     `listen_on unix:${XDG_RUNTIME_DIR}/kitty` that socket is the file
//     `$XDG_RUNTIME_DIR/kitty-<pid>` (read from kitty 0.49's kitty.conf
//     manual; not run against a live kitty). The abstract `@kitty-<pid>` of
//     `listen_on unix:@kitty` is not looked for, also not when KITTY_LISTEN_ON
//     names it: it has no permissions, so any user of the machine can bind the
//     name and answer in kitty's place. The
//     windows revier cares about may
//     span several processes - every kitty started from a session file is a
//     process of its own - so Instances queries every such socket,
//     concurrently. That is one call per kitty process, which does not grow
//     with the project count. A new OS window opens in one of them only: the
//     workspace kitty this host starts, on `$XDG_RUNTIME_DIR/revier-kitty-<pid>`.
//   - `--start-as=hidden` starts kitty with one OS window it never shows, not
//     with none. Its `platform_window_id` is null, but so is every window's
//     on Wayland (verified on kitty 0.49.2), so the workspace kitty is told
//     apart by the name it gives that window.
//   - `kitten @ focus-window` focuses inside kitty but does not raise the OS
//     window under GNOME on Wayland: the compositor refuses a focus request
//     that did not come from user input. Raising is the window host's job,
//     which the core arranges because the view's Capabilities report OSWindows.
//
// Layout is built with `kitten @ launch` sequences, never `kitty --session`:
// a session file handed to a running kitty starts a new process, not a new
// window.
package kitty

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hk9890/revier/internal/adapter/proc"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/internal/userunit"
	"github.com/hk9890/revier/pkg/revier"
)

// socketFile is the name of a control socket in the runtime directory, which
// only the user can enter: the one kitty creates for
// `listen_on unix:${XDG_RUNTIME_DIR}/kitty`, the one the popup's kitty is
// started on, and, with `revier-` before it, the workspace kitty's.
var socketFile = regexp.MustCompile(`^(?:revier-)?kitty-(\d+)$`)

// workspaceSocket is the socket of the workspace kitty: the one kitty process
// this host starts, and opens every new OS window in. A kitty option is its
// whole process's, so no OS window opens in a kitty the user or the popup
// started: that kitty's options would reach it. One kitty
// serves every workspace: a kitty per workspace costs its memory for each.
var workspaceSocket = regexp.MustCompile(`/revier-kitty-\d+$`)

// workspaceName is the workspace kitty's own name for an OS window: the one
// of the window it hides, and of any window opened in it without a name, as
// one opened by hand. kitty takes a process's `--name` for those, and a
// workspace's name would make that window a second copy of the workspace.
// No such window is listed: none is a workspace, and pairing them in the
// core would cost core work for a terminal the user has elsewhere.
const workspaceName = "revier-kitty"

// openVar is the user var every window an Open or an OpenTab launches carries,
// set to a value no other Open or OpenTab uses, so that the windows of a step
// that failed can be told apart, also one whose launch was not answered. It
// is no panel variable, and a listing leaves it out.
const openVar = "REVIER_KITTY_OPEN"

// runtimeDir is the directory that is the user's alone, and "" when the
// environment names none. A relative path names none: kitty resolves one
// under the temporary directory, which every user can enter.
func runtimeDir() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(dir) {
		return ""
	}
	return filepath.Clean(dir)
}

// ListenOn is the `--listen-on` address of the popup's kitty: a socket file in
// the runtime directory, with `{kitty_pid}` for kitty to expand. It is ""
// when there is no runtime directory.
func ListenOn() string {
	return listenOn("kitty-{kitty_pid}")
}

// workspaceListenOn is the `--listen-on` address of the workspace kitty.
func workspaceListenOn() string {
	return listenOn("revier-kitty-{kitty_pid}")
}

func listenOn(file string) string {
	dir := runtimeDir()
	if dir == "" {
		return ""
	}
	return "unix:" + filepath.Join(dir, file)
}

// socketPID is the kitty process id a control socket carries in its name, and
// whether the name is one discovery looks for. dir is the runtime directory.
// A socket file is taken by the path it was bound to, as written, and never
// by what that path cleans to: the kernel table holds the paths of every
// user, and one with a `..` behind a symbolic link cleans to the runtime
// directory and is a file somewhere else. Only the slash before the file name
// may repeat: `${XDG_RUNTIME_DIR}/kitty` has two when the variable ends in
// one.
func socketPID(dir, name string) (int, bool) {
	file, ok := strings.CutPrefix(name, dir)
	if dir == "" || !ok || !strings.HasPrefix(file, "/") {
		return 0, false
	}
	m := socketFile.FindStringSubmatch(strings.TrimLeft(file, "/"))
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	return n, true
}

// Host is a kitty Runtime. The zero value uses the real kitten binary and
// discovers sockets; tests inject recorders through export_test.go.
type Host struct {
	run       func(ctx context.Context, socket, stdin string, args ...string) ([]byte, error)
	sockets   func() []string
	start     func(ctx context.Context, args ...string) error
	ownSocket func() string
	parent    func(pid int) (int, bool)
	mark      func() string
}

func (h *Host) Name() string { return "kitty" }

func (h *Host) Capabilities() revier.Capabilities {
	return revier.Capabilities{OSWindows: true}
}

// The subset of `kitten @ ls` this host reads.
type osWindow struct {
	ID        int    `json:"id"`
	WMName    string `json:"wm_name"`
	WMClass   string `json:"wm_class"`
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
	Title      string            `json:"title"`
	IsActive   bool              `json:"is_active"`
	UserVars   map[string]string `json:"user_vars"`
	CWD        string            `json:"cwd"`
	Foreground []process         `json:"foreground_processes"`
	// Created is when kitty made the window, in ns since the epoch; 0 from a
	// kitty that does not say.
	Created int64 `json:"created_at"`
	// Status is the window's OSC 7501 records, decoded one by one in
	// programStatusOf: a record in a shape this host does not read must not
	// fail the listing of every window.
	Status json.RawMessage `json:"program_status"`
}

// programStatus is one of a window's OSC 7501 records, as kitty reports them
// from 0.50, its app inherited. kitty sends null for no kind and for no
// progress, and "" for no msg and no title (verified on kitty 0.51.1). The host passes
// them on unread, and the program-status probe reads the records of agent
// apps (decisions/0226).
type programStatus struct {
	ID       string `json:"id"`
	State    string `json:"state"`
	Kind     string `json:"kind"`
	Progress *int   `json:"progress"`
	App      string `json:"app"`
	Title    string `json:"title"`
	Msg      string `json:"msg"`
}

type process struct {
	PID     int      `json:"pid"`
	Cmdline []string `json:"cmdline"`
	CWD     string   `json:"cwd"`
}

// listing is one socket's answer to ls.
type listing struct {
	socket  string
	windows []osWindow
}

// Probe reports kitty usable when kitty and kitten can be found: Open starts
// the workspace kitty when none answers, and needs no other kitty. A kitty of
// the user's whose socket does not answer, as one that asks a password,
// costs only its own windows.
func (h *Host) Probe(context.Context) error {
	if _, err := kittenPath(); err != nil {
		return err
	}
	if _, err := exec.LookPath("kitty"); err != nil {
		return fmt.Errorf("kitty not on PATH: %w", err)
	}
	return nil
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

func (h *Host) kitten(ctx context.Context, socket string, args ...string) ([]byte, error) {
	return h.kittenIn(ctx, socket, "", args...)
}

// kittenIn is kitten with stdin, for the one command that reads it.
func (h *Host) kittenIn(ctx context.Context, socket, stdin string, args ...string) ([]byte, error) {
	if h.run != nil {
		return h.run(ctx, socket, stdin, args...)
	}
	bin, err := kittenPath()
	if err != nil {
		return nil, err
	}
	var out, errb bytes.Buffer
	c := exec.CommandContext(ctx, bin, append([]string{"@", "--to", socket}, args...)...)
	c.Stdout, c.Stderr = &out, &errb
	if stdin != "" {
		c.Stdin = strings.NewReader(stdin)
	}
	if err := procgroup.Run(c); err != nil {
		return nil, fmt.Errorf("kitten @ --to %s %s: %w", socket, strings.Join(args, " "), procgroup.Failed(err, errb.Bytes()))
	}
	return out.Bytes(), nil
}

// ls lists one socket's OS windows.
func (h *Host) ls(ctx context.Context, socket string) ([]osWindow, error) {
	raw, err := h.kitten(ctx, socket, "ls")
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
func (h *Host) launch(ctx context.Context, socket string, args ...string) (int, error) {
	out, err := h.kitten(ctx, socket, append([]string{"launch"}, args...)...)
	if err != nil {
		return 0, err
	}
	id, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, fmt.Errorf("kitty: launch reported %q, not a window id", strings.TrimSpace(string(out)))
	}
	return id, nil
}

// FindPanel reports the OS window that holds a kitty window id, and the id,
// which is the runtime's own: the same kitty runs and draws. A window id is
// one kitty process's, and KITTY_LISTEN_ON names the kitty a command runs in:
// a window's environment carries it, and a key's background launch gets it
// with --copy-env (verified on kitty 0.48; without it the variable is empty).
// A command started outside kitty, or from a kitty that has exited, names no
// process that answers; then the id must be held in exactly one kitty.
func (h *Host) FindPanel(_ context.Context, instances []revier.Instance, panel revier.PanelID) (revier.TargetRef, revier.PanelID, error) {
	own := "unix:" + strings.TrimPrefix(h.here(), "unix:")
	var mine []revier.Instance
	for _, inst := range instances {
		if socket, _, err := parseRef(inst.Ref.ID); err == nil && socket == own {
			mine = append(mine, inst)
		}
	}
	if len(mine) > 0 {
		instances = mine
	}
	var found []revier.TargetRef
	for _, inst := range instances {
		for _, p := range inst.Panels {
			if p.ID == panel {
				found = append(found, inst.Ref)
			}
		}
	}
	switch len(found) {
	case 0:
		return revier.TargetRef{}, panel, nil
	case 1:
		return found[0], panel, nil
	}
	return revier.TargetRef{}, panel, fmt.Errorf("kitty: window %s is in %d kitty processes; run the command from inside the kitty you mean", panel, len(found))
}

// here is the control socket of the kitty this process was started from.
func (h *Host) here() string {
	if h.ownSocket != nil {
		return h.ownSocket()
	}
	return os.Getenv("KITTY_LISTEN_ON")
}

func (h *Host) socketList() []string {
	if h.sockets != nil {
		return h.sockets()
	}
	return discover()
}

// discover lists the control sockets to query: the one this process was
// started inside, first, then every kitty socket the kernel knows about.
func discover() []string {
	b, _ := os.ReadFile("/proc/net/unix")
	return candidates(os.Getenv("KITTY_LISTEN_ON"), string(b))
}

// candidates orders the control sockets of one kernel socket table. The table
// holds a socket file by its path, and only while a process is bound to it: a
// kitty that crashed leaves a file and no entry. own, the kitty a command
// runs in, comes first, unless it is abstract: once that kitty has exited,
// any user can bind its name.
func candidates(own, table string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, "unix:"+name)
	}
	if own := strings.TrimPrefix(own, "unix:"); !strings.HasPrefix(own, "@") {
		add(own)
	}

	dir := runtimeDir()
	var found []string
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		if len(f) < 8 {
			continue
		}
		name := f[len(f)-1]
		if _, ok := socketPID(dir, name); ok && !seen[name] {
			found = append(found, name)
		}
	}
	sort.Strings(found)
	for _, name := range found {
		add(name)
	}
	return out
}

// list queries every socket concurrently. A socket that does not answer is a
// kitty that is exiting, or a stale kernel entry, and holds nothing revier can
// reach, so it is skipped; only every socket failing is reported, and only
// where a workspace kitty's is among them.
func (h *Host) list(ctx context.Context) ([]listing, error) {
	socks := h.socketList()
	results := make([]listing, len(socks))
	errs := make([]error, len(socks))
	var wg sync.WaitGroup
	for i, s := range socks {
		wg.Add(1)
		go func(i int, s string) {
			defer wg.Done()
			windows, err := h.ls(ctx, s)
			if err != nil {
				errs[i] = err
				return
			}
			results[i] = listing{socket: s, windows: windows}
		}(i, s)
	}
	wg.Wait()

	out := make([]listing, 0, len(socks))
	var failed []error
	workspace := false
	for i, s := range socks {
		if errs[i] != nil {
			failed = append(failed, errs[i])
			workspace = workspace || workspaceSocket.MatchString(s)
			continue
		}
		out = append(out, results[i])
	}
	// Only kitties of the user's that do not answer, as one whose socket asks
	// a password, are no failure: no workspace is in them that a survey would
	// lose, and the next open starts the workspace kitty.
	if len(out) == 0 && workspace {
		return nil, errors.Join(failed...)
	}
	return out, nil
}

// Instances lists every OS window of every kitty process, panels included.
func (h *Host) Instances(ctx context.Context) ([]revier.Instance, error) {
	listings, err := h.list(ctx)
	if err != nil {
		return nil, err
	}
	var out []revier.Instance
	for _, l := range listings {
		out = append(out, h.decode(l)...)
	}
	return out, nil
}

// decode turns one socket's listing into instances. The instance id carries
// the socket, because OS window ids are per process and Focus must find its
// way back.
func (h *Host) decode(l listing) []revier.Instance {
	pid := pidOf(l.socket)
	parent := h.parents()
	out := make([]revier.Instance, 0, len(l.windows))
	for _, w := range l.windows {
		if w.WMName == workspaceName {
			continue
		}
		// An OS window kitty opened for itself carries the default instance
		// name, which identifies nothing: every such window has it. Reporting
		// it as no title at all is the fact the core needs to know that this
		// window has to be identified some other way.
		name := w.WMName
		if name == defaultWMName {
			name = ""
		}
		inst := revier.Instance{
			Ref:   revier.TargetRef{Host: "kitty", ID: refID(l.socket, w.ID), Title: name},
			Title: name,
			Class: w.WMClass,
			PID:   pid,
		}
		for _, t := range w.Tabs {
			// A tab the listing gives no id names no tab. Reporting "0" for
			// each of them would make the whole OS window one tab, so a tab
			// target's close would hold every agent in the window and never
			// count as closed.
			tab := ""
			if t.ID != 0 {
				tab = strconv.Itoa(t.ID)
			}
			for _, win := range t.Windows {
				panel := panelOf(win, parent)
				panel.Tab = tab
				inst.Panels = append(inst.Panels, panel)
			}
		}
		out = append(out, inst)
	}
	return out
}

// defaultWMName is what kitty calls an OS window that was given no name of
// its own: `kitty`, the same as its class. Verified with `kitten @ ls` against
// a window kitty opened from a session file.
const defaultWMName = "kitty"

func refID(socket string, id int) string {
	return strings.TrimPrefix(socket, "unix:") + "/" + strconv.Itoa(id)
}

// parseRef splits an instance id back into its socket and OS window id.
func parseRef(id string) (string, int, error) {
	i := strings.LastIndex(id, "/")
	if i < 0 {
		return "", 0, fmt.Errorf("kitty: malformed ref %q", id)
	}
	n, err := strconv.Atoi(id[i+1:])
	if err != nil {
		return "", 0, fmt.Errorf("kitty: malformed ref %q", id)
	}
	return "unix:" + id[:i], n, nil
}

// pidOf reads the kitty process id out of its socket name, which is the only
// place ls does not report it. A window host reports the same pid for every OS
// window of that process; it is a filter, not an identity.
func pidOf(socket string) int {
	n, _ := socketPID(runtimeDir(), strings.TrimPrefix(socket, "unix:"))
	return n
}

func panelOf(w window, parent func(pid int) (int, bool)) revier.Panel {
	kind, cmd, pid := classify(w.Foreground, w.PID, parent)
	if pid == 0 {
		pid = w.PID
	}
	vars := maps.Clone(w.UserVars)
	delete(vars, openVar)
	return revier.Panel{
		ID:            revier.PanelID(strconv.Itoa(w.ID)),
		Kind:          kind,
		Title:         w.Title,
		Vars:          vars,
		PID:           pid,
		Command:       cmd,
		Dir:           dirOf(w, pid),
		ProgramStatus: programStatusOf(w.Status),
	}
}

// programStatusOf is the window's records as the panel carries them, and
// none when kitty reports none: a kitty before 0.50 has no such field. A
// record that does not decode is left out, and the others stay.
func programStatusOf(raw json.RawMessage) []revier.ProgramStatus {
	var records []json.RawMessage
	if json.Unmarshal(raw, &records) != nil {
		return nil
	}
	var out []revier.ProgramStatus
	for _, one := range records {
		var r programStatus
		if json.Unmarshal(one, &r) != nil {
			continue
		}
		// kitty 0.50.0's docs gave -1 for no progress, as later ones give
		// null.
		if r.Progress != nil && *r.Progress < 0 {
			r.Progress = nil
		}
		out = append(out, revier.ProgramStatus{
			ID: r.ID, State: r.State, Kind: r.Kind, Progress: r.Progress, App: r.App, Title: r.Title, Msg: r.Msg,
		})
	}
	return out
}

// dirOf is the directory of the panel's process, as --cwd=current takes it
// from the foreground. The window's own cwd is not always that process's:
// up to kitty 0.49 it is the window's first process's, which a `kitten
// run-shell` wrapper keeps where the panel started. From kitty 0.50 it is the
// directory of the program the wrapper runs (verified on kitty 0.50.0).
func dirOf(w window, pid int) string {
	for _, p := range w.Foreground {
		if p.PID == pid && p.CWD != "" {
			return p.CWD
		}
	}
	return w.CWD
}

// classify reads the foreground process group of a window whose own process
// is root. The panel's command is the program nearest root that is neither
// kitty's `run-shell` wrapper nor a shell: a `--hold` window wraps its command
// in both, and a program the panel runs stays the command while it runs a
// tool of its own. Whether that program is an agent is the probes' to say, so
// no harness is named here - a probe declared in config is for one this
// adapter was not written with. With nothing but wrappers and shells, the
// panel is a shell.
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
// that has left root's tree is not the panel's at all: `wl-copy`, which Claude
// Code starts to hold the clipboard, forks, lets its parent exit, and stays in
// the group, often with a lower pid than the agent. Taken as the command, it
// hid the agent from every probe. A process whose parents cannot be read -
// gone between the listing and the read - keeps kitty's order, after the ones
// placed in the tree.
func classify(fg []process, root int, parent func(pid int) (int, bool)) (revier.PanelKind, []string, int) {
	var own []process
	best, bestRank := -1, 0
	for _, p := range fg {
		r := rank(p.PID, root, parent)
		if r == detached {
			continue
		}
		own = append(own, p)
		if len(p.Cmdline) == 0 || isRunShell(p.Cmdline) || revier.IsShell(p.Cmdline[0]) {
			continue
		}
		if best < 0 || r < bestRank {
			best, bestRank = len(own)-1, r
		}
	}
	if best >= 0 {
		return revier.PanelTool, own[best].Cmdline, own[best].PID
	}
	if len(own) == 0 {
		return revier.PanelShell, nil, 0
	}
	last := own[len(own)-1]
	return revier.PanelShell, last.Cmdline, last.PID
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

// parents is parentOf remembered for one listing. Every foreground process of
// every window is walked up to its window's root, or to init when it is not
// in root's tree, and the shells, wrappers and kitty itself those walks share
// would otherwise be read from /proc again for each one.
func (h *Host) parents() func(pid int) (int, bool) {
	type answer struct {
		ppid int
		ok   bool
	}
	seen := map[int]answer{}
	return func(pid int) (int, bool) {
		if a, ok := seen[pid]; ok {
			return a.ppid, a.ok
		}
		ppid, ok := h.parentOf(pid)
		seen[pid] = answer{ppid, ok}
		return ppid, ok
	}
}

// parentOf is a process's parent. kitty is a host on this machine, so its
// pids are this machine's and /proc here answers.
func (h *Host) parentOf(pid int) (int, bool) {
	if h.parent != nil {
		return h.parent(pid)
	}
	return proc.Parent(pid)
}

func base(arg string) string { return arg[strings.LastIndex(arg, "/")+1:] }

func isRunShell(cmdline []string) bool {
	return base(cmdline[0]) == "kitten" && len(cmdline) > 1 && cmdline[1] == "run-shell"
}

// Open creates an OS window named r.Name holding r.Panels, or r.Launch alone
// when there are no panels, as a `kitten @ launch` sequence: the first panel
// opens the OS window and every later one splits into its first tab, which
// is left with the first current in it. With no
// kitty answering it starts one, on a socket that discovery finds again.
// r.Vars become user vars of every window it opens, which ls reports back as
// the panel's Vars, as OpenTab's do for a tab.
//
// A launch's --match selects a tab, so the OS window is named by the first
// panel's window as window_id; id would be a tab id, which equals the window
// id only in a kitty that has opened nothing else.
//
// A step that fails closes the OS window Open opened, every window in it:
// left running, it carries r.Name and would be matched, as an agent with no
// shell beside it. It is the OS window that holds a window with Open's mark: a
// launch that failed may have made its window all the same, when the end of
// ctx ended kitten before kitty answered, and another Open of the same
// realization can make an OS window of the same name meanwhile. A window
// opened in it by hand goes with it.
func (h *Host) Open(ctx context.Context, r revier.Realization) (revier.TargetRef, error) {
	if r.Name == "" {
		return revier.TargetRef{}, fmt.Errorf("kitty: realization has no name to give the OS window")
	}
	socket, err := h.workspaceKitty(ctx)
	if err != nil {
		return revier.TargetRef{}, err
	}
	mark := h.newMark()
	ref, err := h.build(ctx, socket, r, mark)
	if err != nil {
		// Best effort: the error that failed the OS window is the one worth
		// reporting.
		h.closeMarked(ctx, socket, mark, true)
		return revier.TargetRef{}, err
	}
	return ref, nil
}

// closeMarked closes every window that carries mark in openVar, and with
// whole every other window of an OS window that holds one too. Where the
// listing fails, the marked windows still close. The close has a bound of its
// own: the end of ctx may be what failed the step.
func (h *Host) closeMarked(ctx context.Context, socket, mark string, whole bool) {
	closing, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	match := []string{"var:" + openVar + "=^" + mark + "$"}
	if whole {
		windows, _ := h.ls(closing, socket)
		for _, w := range windows {
			if holdsMark(w, mark) {
				match = append(match, windowMatches(w)...)
			}
		}
	}
	_, _ = h.kitten(closing, socket, "close-window", "--match", strings.Join(match, " or "))
}

// holdsMark says whether a window of the OS window carries mark in openVar.
func holdsMark(w osWindow, mark string) bool {
	for _, t := range w.Tabs {
		for _, win := range t.Windows {
			if win.UserVars[openVar] == mark {
				return true
			}
		}
	}
	return false
}

// newMark is a value for openVar that no other Open or OpenTab uses.
func (h *Host) newMark() string {
	if h.mark != nil {
		return h.mark()
	}
	return rand.Text()
}

// markArgs are the launch options that give a new window the mark of the Open
// or OpenTab that launches it.
func markArgs(mark string) []string { return []string{"--var", openVar + "=" + mark} }

// build opens the OS window with its first panel, titles that panel's window,
// launches every later panel into the OS window, and returns the OS window.
func (h *Host) build(ctx context.Context, socket string, r revier.Realization, mark string) (revier.TargetRef, error) {
	first := 0
	for i, p := range r.PanelSpecs() {
		args := []string{"--type=os-window", "--os-window-name", r.Name, "--os-window-title", r.Name}
		if i > 0 {
			args = []string{"--type=window", "--match", "window_id:" + strconv.Itoa(first)}
		}
		args = slices.Concat(args, holdArgs(p), varArgs(p.PanelVars(r.Vars)), markArgs(mark))
		if p.Dir != "" {
			args = append(args, "--cwd", p.Dir)
		}
		args = append(args, p.Command...)
		id, err := h.launch(ctx, socket, args...)
		if err != nil {
			return revier.TargetRef{}, err
		}
		if err := h.title(ctx, socket, id, p.Title); err != nil {
			return revier.TargetRef{}, err
		}
		if i == 0 {
			first = id
		}
	}
	if len(r.PanelSpecs()) > 1 {
		h.firstCurrent(ctx, socket, first)
	}
	// The launch reports a window id; the instance is the OS window around it.
	windows, err := h.ls(ctx, socket)
	if err != nil {
		return revier.TargetRef{}, err
	}
	for _, w := range windows {
		for _, t := range w.Tabs {
			for _, win := range t.Windows {
				if win.ID == first {
					return revier.TargetRef{Host: h.Name(), ID: refID(socket, w.ID), Title: r.Name}, nil
				}
			}
		}
	}
	return revier.TargetRef{}, fmt.Errorf("kitty: launched window %d is not in any OS window", first)
}

// holdArgs keeps a panel's window open after its command ends, so the output
// stays readable. A panel with no command is kitty's own shell, and its
// window closes when the shell exits; --hold would start a new shell at a
// prompt in it instead (kitty 0.42 and later).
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

// title gives a new window its panel title without taking the title away from
// the program inside. `launch --title` pins a title for good, and a pinned
// title is exactly what the Claude probe must not see: it reads the live title
// the agent keeps repainting.
func (h *Host) title(ctx context.Context, socket string, id int, title string) error {
	if title == "" {
		return nil
	}
	_, err := h.kitten(ctx, socket, "set-window-title", "--temporary", "--match", "id:"+strconv.Itoa(id), title)
	return err
}

// workspaceKitty is the socket of the workspace kitty, started when none
// answers.
func (h *Host) workspaceKitty(ctx context.Context) (string, error) {
	if s, ok := h.answering(ctx); ok {
		return s, nil
	}
	return h.startKitty(ctx)
}

// answering is the first workspace kitty socket that answers. The kernel
// lists a socket until its kitty has exited, so one that is listed can be one
// a launch would fail on.
func (h *Host) answering(ctx context.Context) (string, bool) {
	for _, s := range h.socketList() {
		if !workspaceSocket.MatchString(s) {
			continue
		}
		if _, err := h.kitten(ctx, s, "ls"); err == nil {
			return s, true
		}
	}
	return "", false
}

// startKitty starts the workspace kitty and waits for its control socket. It
// starts hidden, with no workspace in it, so every workspace opens the same
// way, and its hidden window keeps it running when the last workspace
// closes. That window runs sleep: a shell's startup files can start anything.
// `{kitty_pid}` is expanded by kitty, so the socket matches the name
// discovery looks for. With no runtime directory there is no place that is
// the user's alone, and no kitty is started: a socket anywhere else is one
// another user can connect to.
func (h *Host) startKitty(ctx context.Context) (string, error) {
	listenOn := workspaceListenOn()
	if listenOn == "" {
		return "", errors.New("kitty: XDG_RUNTIME_DIR is not set to an absolute path, so a new kitty has no private directory for its control socket")
	}
	if err := h.startProcess(ctx, "--listen-on", listenOn,
		"-o", "allow_remote_control=socket-only",
		"--name", workspaceName, "--start-as=hidden", "sleep", "infinity"); err != nil {
		return "", err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if s, ok := h.answering(ctx); ok {
			return s, nil
		}
		if !time.Now().Before(deadline) {
			// kitty refuses --start-as=hidden before 0.42 and exits at once,
			// and under the service manager it says so in the journal alone.
			return "", fmt.Errorf("kitty: started the workspace kitty, but no control socket answered within 5s; it needs kitty %s or later, and `journalctl --user -u %s` has what it said", minKitty, workspaceUnit)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// workspaceUnit is the service the user's service manager runs the workspace
// kitty as. One name for it makes a second start while it runs fail, so two
// presses at once start one kitty, and names it to stop or restart.
const workspaceUnit = "revier-kitty"

// minKitty is the first kitty that starts hidden.
const minKitty = "0.42"

// startProcess starts the workspace kitty as a service of the user's service
// manager, so it has the session's login environment whatever process asked
// first: started from a shell, it would hand that shell's environment to
// every workspace after. Where there is none, kitty is
// started detached from this process.
func (h *Host) startProcess(ctx context.Context, args ...string) error {
	if h.start != nil {
		return h.start(ctx, args...)
	}
	kitty, err := exec.LookPath("kitty")
	if err != nil {
		return fmt.Errorf("kitty: start: %w", err)
	}
	err = userunit.Start(ctx, userunit.Unit{Name: workspaceUnit}, append([]string{kitty}, args...), func(ctx context.Context) error {
		return userunit.Run(ctx, kitty, append([]string{"--detach"}, args...)...)
	})
	if err != nil {
		return fmt.Errorf("kitty: start: %w", err)
	}
	return nil
}

// Focus makes the OS window's active window current inside kitty. Under GNOME
// on Wayland this does not raise the OS window; the core raises it through the
// window host.
func (h *Host) Focus(ctx context.Context, ref revier.TargetRef) error {
	socket, win, _, err := h.active(ctx, ref)
	if err != nil {
		return err
	}
	_, err = h.kitten(ctx, socket, "focus-window", "--match", "id:"+strconv.Itoa(win))
	return err
}

// active finds the socket an instance lives on and the window current in it,
// and reports whether an OS window of that kitty process holds the keyboard.
func (h *Host) active(ctx context.Context, ref revier.TargetRef) (socket string, win int, focused bool, err error) {
	socket, id, err := parseRef(ref.ID)
	if err != nil {
		return "", 0, false, err
	}
	windows, err := h.ls(ctx, socket)
	if err != nil {
		return "", 0, false, err
	}
	for _, w := range windows {
		focused = focused || w.IsFocused
	}
	for _, w := range windows {
		if w.ID != id {
			continue
		}
		win, ok := activeWindow(w)
		if !ok {
			return "", 0, false, fmt.Errorf("kitty: os window %s has no windows", ref.ID)
		}
		return socket, win, focused, nil
	}
	return "", 0, false, fmt.Errorf("kitty: os window %s not found", ref.ID)
}

// OpenTab opens a new last tab of the OS window: r.Launch alone, or r.Panels
// with the first as the tab and every later one split into it, the first
// left current in the tab. `launch
// --match` names the OS window through the window current in it, and the tab
// goes last so the panels keep their order in the listing a save records
// agents by. The vars become user vars of every window of the tab, which ls
// reports back as the panel's Vars.
//
// The keyboard stays where it is, which is what revier.Runtime.OpenTab asks.
// While an OS window of this kitty holds it, every launch carries
// --keep-focus: kitty would otherwise put the keyboard in the new window when
// the tab opens in the focused OS window. While none does, a launch moves no
// keyboard, and --keep-focus is left off: kitty answers it by asking the
// desktop to focus its last OS window, which is the request to avoid (read
// from kitty 0.49's launch; not run against a live kitty). Either way the OS
// window the tab opens in shows the new tab, where it is not the focused one:
// kitty has no command that puts a tab back without asking for the focus.
//
// A launch or a title that fails closes the windows the tab opened, found by
// their mark as Open's are: the core names the agent of a failed tab as not
// added, and it must not be running in a tab without its shell.
func (h *Host) OpenTab(ctx context.Context, ref revier.TargetRef, r revier.Realization, vars map[string]string) (revier.PanelID, error) {
	socket, win, focused, err := h.active(ctx, ref)
	if err != nil {
		return "", err
	}
	mark := h.newMark()
	panel, err := h.openTab(ctx, socket, win, focused, r, vars, mark)
	if err != nil {
		// Best effort: the launch error is the one worth reporting.
		h.closeMarked(ctx, socket, mark, false)
		return "", err
	}
	return panel, nil
}

// openTab is OpenTab's launches into the OS window whose current window is
// win, each window marked with mark. keepFocus says kitty holds the keyboard,
// and has to be told to leave it where it is.
func (h *Host) openTab(ctx context.Context, socket string, win int, keepFocus bool, r revier.Realization, vars map[string]string, mark string) (revier.PanelID, error) {
	panels := r.PanelSpecs()

	first := 0
	for i, p := range panels {
		args := []string{"--type=tab", "--location=last", "--match", "window_id:" + strconv.Itoa(win)}
		if i > 0 {
			args = []string{"--type=window", "--match", "window_id:" + strconv.Itoa(first)}
		}
		args = slices.Concat(args, holdArgs(p), varArgs(p.PanelVars(vars)), markArgs(mark))
		if keepFocus {
			args = append(args, "--keep-focus")
		}
		if p.Dir != "" {
			args = append(args, "--cwd", p.Dir)
		}
		args = append(args, p.Command...)
		id, err := h.launch(ctx, socket, args...)
		if err != nil {
			return "", err
		}
		if err := h.title(ctx, socket, id, p.Title); err != nil {
			return "", err
		}
		if i == 0 {
			first = id
		}
	}
	if len(panels) > 1 {
		h.firstCurrent(ctx, socket, first)
	}
	return revier.PanelID(strconv.Itoa(first)), nil
}

// firstCurrent makes the first window of a tab of several the one current in
// its tab again: each later launch took that from it. kitty titles a tab after
// its current window, and a switch to the tab lands on it, so without this an
// agent's tab reads and lands as its shell. The action runs in the window's
// own tab, which moves neither the keyboard nor the OS window's focus. A
// failure leaves the tab on its last window, which runs as well as the first,
// so it fails nothing that started.
func (h *Host) firstCurrent(ctx context.Context, socket string, first int) {
	if _, err := h.kitten(ctx, socket, "action", "--match", "id:"+strconv.Itoa(first), "first_window"); err != nil {
		// Logs "kitty: first window current" at Warn with window, the kitty
		// window id of the tab's first window, and err: the tab was
		// opened, and is left on its last window.
		slog.Warn("kitty: first window current", "window", first, "err", err)
	}
}

// FocusPanel makes one kitty window current, switching to its tab. Under GNOME
// on Wayland this does not raise the OS window; the core raises it.
func (h *Host) FocusPanel(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	socket, _, err := parseRef(ref.ID)
	if err != nil {
		return err
	}
	_, err = h.kitten(ctx, socket, "focus-window", "--match", "id:"+panel.String())
	return err
}

// FocusTab makes the tab that holds the kitty window current, on the window
// kitty keeps current in that tab. Under GNOME on Wayland this does not raise
// the OS window; the core raises it.
func (h *Host) FocusTab(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	socket, _, err := parseRef(ref.ID)
	if err != nil {
		return err
	}
	_, err = h.kitten(ctx, socket, "focus-tab", "--match", "window_id:"+panel.String())
	return err
}

// FocusedPanel reports the window current in the OS window: the active window
// of its active tab.
func (h *Host) FocusedPanel(ctx context.Context, ref revier.TargetRef) (revier.PanelID, error) {
	_, win, _, err := h.active(ctx, ref)
	if err != nil {
		return "", err
	}
	return revier.PanelID(strconv.Itoa(win)), nil
}

// SendText types text into one kitty window, on the socket of the process the
// instance lives in. It goes through stdin because kitty reads an argument
// for Python escapes, which would mangle a backslash, and sends stdin as it
// is. kitty reports success even when --match finds nothing, so success here
// means delivered, not received.
func (h *Host) SendText(ctx context.Context, ref revier.TargetRef, panel revier.PanelID, text string) error {
	socket, _, err := parseRef(ref.ID)
	if err != nil {
		return err
	}
	_, err = h.kittenIn(ctx, socket, text, "send-text", "--match", "id:"+panel.String(), "--stdin")
	return err
}

// ReadPanel is what one kitty window shows, with its colours (--ansi), and
// with its scrollback when asked, on the socket of the process the instance
// lives in. kitty writes a hyperlink as an OSC 8 beside the SGR sequences;
// what of that is drawn is the surface's to decide (revier.Runtime.ReadPanel).
func (h *Host) ReadPanel(ctx context.Context, ref revier.TargetRef, panel revier.PanelID, scrollback bool) (string, error) {
	socket, _, err := parseRef(ref.ID)
	if err != nil {
		return "", err
	}
	extent := "screen"
	if scrollback {
		extent = "all"
	}
	out, err := h.kitten(ctx, socket, "get-text", "--match", "id:"+panel.String(), "--ansi", "--extent", extent)
	if err != nil && strings.Contains(err.Error(), noMatch) {
		return "", fmt.Errorf("%w: %w", revier.ErrPanelGone, err)
	}
	return string(out), err
}

// noMatch is what kitten says of a --match no window of the socket answers:
// the window closed.
const noMatch = "No matching windows"

// Close closes every kitty window of the OS window, across its tabs, in one
// call; kitty closes an OS window whose last window closed. kitten has no
// command that names an OS window, so its windows are read from ls first.
func (h *Host) Close(ctx context.Context, ref revier.TargetRef) error {
	socket, id, err := parseRef(ref.ID)
	if err != nil {
		return err
	}
	windows, err := h.ls(ctx, socket)
	if err != nil {
		return err
	}
	var match []string
	for _, w := range windows {
		if w.ID == id {
			match = windowMatches(w)
		}
	}
	if len(match) == 0 {
		return fmt.Errorf("kitty: os window %s not found", ref.ID)
	}
	_, err = h.kitten(ctx, socket, "close-window", "--match", strings.Join(match, " or "))
	return err
}

// windowMatches are the --match terms of every kitty window of the OS window,
// across its tabs.
func windowMatches(w osWindow) []string {
	var match []string
	for _, t := range w.Tabs {
		for _, win := range t.Windows {
			match = append(match, "id:"+strconv.Itoa(win.ID))
		}
	}
	return match
}

// ClosePanel closes one kitty window, on the socket of the process the
// instance lives in. A tab left with no window goes with it, which is how a
// tab target closes whole.
func (h *Host) ClosePanel(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	socket, _, err := parseRef(ref.ID)
	if err != nil {
		return err
	}
	_, err = h.kitten(ctx, socket, "close-window", "--match", "id:"+panel.String())
	return err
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

// Focused reports the OS window that holds keyboard focus, across every kitty
// process. kitty tracks OS focus from the compositor, so a zero ref means no
// kitty window is focused, which is the answer the core needs to be able to
// trust.
func (h *Host) Focused(ctx context.Context) (revier.TargetRef, error) {
	listings, err := h.list(ctx)
	if err != nil {
		return revier.TargetRef{}, err
	}
	for _, l := range listings {
		for _, w := range l.windows {
			if w.IsFocused {
				return revier.TargetRef{Host: h.Name(), ID: refID(l.socket, w.ID), Title: w.WMName}, nil
			}
		}
	}
	return revier.TargetRef{}, nil
}

// LastFocusedInstance reports the workspace OS window that had the keyboard
// last, as lastFocused finds it.
func (h *Host) LastFocusedInstance(ctx context.Context) (revier.TargetRef, error) {
	socket, w, err := h.lastFocused(ctx)
	if err != nil || w == nil {
		return revier.TargetRef{}, err
	}
	return revier.TargetRef{Host: h.Name(), ID: refID(socket, w.ID), Title: w.WMName}, nil
}

// lastFocused finds the OS window of the workspace kitties that had the
// keyboard last: the one its kitty marks last_focused. Each kitty marks one
// of its own, and nothing orders two kitties, so a mark in more than one
// finds none. So does a mark on the hidden window, which shows no workspace.
// A workspace kitty that does not answer may hold the mark, so it fails the
// search.
func (h *Host) lastFocused(ctx context.Context) (string, *osWindow, error) {
	var (
		socket string
		found  *osWindow
		marks  int
		failed error
	)
	for _, s := range h.socketList() {
		if !workspaceSocket.MatchString(s) {
			continue
		}
		windows, err := h.ls(ctx, s)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		for i := range windows {
			if windows[i].LastFocused {
				socket, found = s, &windows[i]
				marks++
			}
		}
	}
	if failed != nil {
		return "", nil, failed
	}
	if marks != 1 || found.WMName == workspaceName {
		return "", nil, nil
	}
	return socket, found, nil
}
