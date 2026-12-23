package kitty

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// The user vars of a kitty window the view opens: the runtime panel it
// attaches, and the runtime instance that panel is in. They map a key's kitty
// window id to the panel behind it, and a runtime ref to the windows that
// show it.
const (
	viewPanelVar    = "REVIER_VIEW_PANEL"
	viewInstanceVar = "REVIER_VIEW_INSTANCE"
)

// focusWatcher is the kitty watcher each window the view opens loads: on
// each window that gains the focus, it moves that window's panel to the front
// of its instance's list in focusFile, which lies beside it in revier's state
// directory. LastFocused reads that list.
//
//go:embed focuswatcher.py
var focusWatcher []byte

// The files of focusWatcher under revier's state directory.
const (
	focusWatcherName = "kitty-view-watcher.py"
	focusFile        = "kitty-view-focus.json"
)

// Attachable is a runtime whose panels a kitty window shows by running a
// command: hc, whose attach shows one terminal.
type Attachable interface {
	Name() string
	AttachPanel(ref revier.TargetRef, panel revier.PanelID) ([]string, error)
}

// View is the kitty View of a Runtime that is not kitty: hc, which draws
// nothing. It opens one kitty OS window per runtime
// instance in the workspace kitty, titled as the instance, one kitty tab per
// tab of it, and one kitty window per panel, which runs the runtime's attach
// of that panel, carries the panel's vars and the panel and the instance in
// user vars, and loads focusWatcher. Every
// call takes and returns the runtime's refs and panel ids, read back from
// those vars.
//
// A window only attaches, so closing one ends no program, and the runtime
// lists the instance on. The window runs what the runtime's
// AttachPanel gives, which ends with its panel, and the window with it: hc's
// holds a command that ended until Enter, and attaches again after a restart
// of the core.
type View struct {
	Runtime Attachable

	kitty Host
}

func (v *View) Name() string { return "kitty" }

// Probe reports the view usable where kitty is and a display is to show it
// on: over ssh or with no display, the runtime runs unshown.
func (v *View) Probe(ctx context.Context) error {
	if err := v.kitty.Probe(ctx); err != nil {
		return err
	}
	if os.Getenv("WAYLAND_DISPLAY") == "" && os.Getenv("DISPLAY") == "" {
		return errors.New("kitty: no display to show a window on: neither WAYLAND_DISPLAY nor DISPLAY is set")
	}
	return nil
}

// Capabilities says each instance is an OS window of the instance's title,
// which the window host raises.
func (v *View) Capabilities() revier.Capabilities {
	return revier.Capabilities{OSWindows: true}
}

// shown is the windows of the workspace kitties that show a runtime
// instance: the socket of the first that does, its OS window, the kitty
// window of each panel shown, across every OS window that shows one, and
// whether an OS window of that kitty has the keyboard. left is an OS window of
// the instance's title that shows no instance, on leftSocket, as one the view
// opened whose attach windows are gone while a window of kitty's own keeps it
// open. waiting is, by socket, a match of each window under the instance's title
// that shows another instance and has no attach (revier.AttachedVar): the
// workspace as it was before its runtime stopped, waiting to hear what became
// of it.
type shown struct {
	socket     string
	window     *osWindow
	panels     map[revier.PanelID]int
	focused    bool
	left       *osWindow
	leftSocket string
	waiting    map[string][]string
}

// windowsOf finds what shows the instance ref names in the workspace kitties
// that answer. A kitty that does not answer shows nothing, and failed is
// why each did not.
func (v *View) windowsOf(ctx context.Context, ref revier.TargetRef) (found shown, failed error) {
	found = shown{panels: map[revier.PanelID]int{}, waiting: map[string][]string{}}
	for _, socket := range v.workspaces() {
		windows, err := v.kitty.ls(ctx, socket)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		focused := slices.ContainsFunc(windows, func(w osWindow) bool { return w.IsFocused })
		for i := range windows {
			if found.left == nil && windows[i].WMName == ref.Title && instanceIn(windows[i]) == "" {
				found.left, found.leftSocket = &windows[i], socket
			}
			for _, t := range windows[i].Tabs {
				for _, win := range t.Windows {
					if of := win.UserVars[viewInstanceVar]; of != ref.ID {
						if of != "" && windows[i].WMName == ref.Title && win.UserVars[revier.AttachedVar] == "0" {
							found.waiting[socket] = append(found.waiting[socket], "id:"+strconv.Itoa(win.ID))
						}
						continue
					}
					if found.window == nil {
						found.socket, found.window, found.focused = socket, &windows[i], focused
					}
					if found.socket == socket {
						found.panels[revier.PanelID(win.UserVars[viewPanelVar])] = win.ID
					}
				}
			}
		}
	}
	return found, failed
}

// attachTime is the time an attach has to start in a new window and to pass
// on the reports the runtime holds.
const attachTime = 2 * time.Second

// KeptRecords lists the OSC 7501 records each window of the workspace kitties
// keeps of the runtime panel it attaches: the runtime's attach passes the
// reports on, and kitty drops a done record once the window gets the focus. A
// kitty before 0.50 keeps none and says so by leaving the field out, and a
// kitty that does not answer shows nothing; neither gives an entry. Nor does a
// window whose attach is younger than attachTime, or one with no attach: the
// attach may not have passed the reports on yet, and a window that never had
// one dropped none.
func (v *View) KeptRecords(ctx context.Context) ([]revier.KeptRecords, error) {
	var out []revier.KeptRecords
	var failed error
	settled := time.Now().Add(-attachTime).UnixNano()
	for _, socket := range v.workspaces() {
		windows, err := v.kitty.ls(ctx, socket)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		for _, w := range windows {
			for _, t := range w.Tabs {
				for _, win := range t.Windows {
					ref, panel := win.UserVars[viewInstanceVar], win.UserVars[viewPanelVar]
					if ref == "" || panel == "" || win.Status == nil || !attachedBefore(win, settled) {
						continue
					}
					out = append(out, revier.KeptRecords{
						Ref: revier.TargetRef{Host: v.Runtime.Name(), ID: ref}, Panel: revier.PanelID(panel), Records: programStatusOf(win.Status),
					})
				}
			}
		}
	}
	return out, failed
}

// attachedBefore reports whether the attach the window runs started before at,
// in ns since the epoch: with the window, or later as revier.AttachedVar says.
func attachedBefore(win window, at int64) bool {
	since, again := win.UserVars[revier.AttachedVar]
	if !again {
		return win.Created <= at
	}
	started, err := strconv.ParseInt(since, 10, 64)
	return err == nil && started != 0 && started <= at
}

// workspaces is the sockets of the workspace kitties: the one kitty the view
// opens its windows in, and any that ran before it.
func (v *View) workspaces() []string {
	return slices.DeleteFunc(v.kitty.socketList(), func(s string) bool { return !workspaceSocket.MatchString(s) })
}

// Show draws the instance in the workspace kitty, starting that kitty when
// none answers: an OS window for it where none shows it and open says it may,
// a kitty tab for each of its tabs, and a kitty window for each panel, in the
// runtime's order. Each kitty window starts in its panel's directory, so what
// kitty itself opens beside it, as a split of the user's own key, starts there
// too. A panel shown already is left as it is, so a window
// closed by hand comes back over the live panels and starts nothing. A tab
// of which no panel is shown opens last; a panel of a tab shown splits into
// that tab.
//
// The keyboard stays where it is while a window of the kitty has it, as
// OpenTab of the kitty runtime leaves it; the core focuses what a press asks
// for. A new OS window takes the keyboard as kitty gives it one, and ends on
// its first tab. In each of its tabs the panel current is the one that had
// the focus last there, as LastFocused reports it from before the Show, else
// the tab's first: kitty makes the window it launched last current, and the
// tab would show the title of its last panel, not of its agent. Each window
// loads focusWatcher, which records the focus for LastFocused, and carries
// its panel's vars as user vars, as a window of the kitty runtime does: a
// kitty watcher of the user's can read revier.PanelKindVar there.
//
// Two windows of one title make every later raise of the instance fail. So an
// OS window of that title that a tab of kitty's own keeps open, after every
// window that attached a panel is gone, takes the instance's tabs after its
// own and counts as opened. And
// one Show runs at a time across revier's processes, under a lock in
// revier's state directory, and lists the kitties once it holds it: two
// presses at once open one window. A workspace kitty that does not answer
// may show the instance, so with no window found the Show fails rather than
// opening one more.
func (v *View) Show(ctx context.Context, inst revier.Instance, open bool) (bool, error) {
	if inst.Title == "" {
		return false, fmt.Errorf("kitty: %s has no title to give its window", inst.Ref.ID)
	}
	unlock, err := showLock(ctx)
	if err != nil {
		return false, fmt.Errorf("kitty: show %s: %w", inst.Ref.ID, err)
	}
	defer unlock()
	at, failed := v.windowsOf(ctx, inst.Ref)
	if at.window == nil && open && v.closeWaiting(ctx, at.waiting) {
		at, failed = v.windowsOf(ctx, inst.Ref)
	}
	socket, anchor := at.socket, 0
	if at.window != nil {
		anchor, _ = activeWindow(*at.window)
	} else {
		if failed != nil {
			return false, fmt.Errorf("kitty: show %s: a workspace kitty did not answer, and may show it: %w", inst.Ref.ID, failed)
		}
		if !open {
			return false, nil
		}
		if at.left != nil {
			socket = at.leftSocket
			anchor, _ = activeWindow(*at.left)
		} else if socket, err = v.kitty.workspaceKitty(ctx); err != nil {
			return false, err
		}
	}
	watcher, err := writeWatcher()
	if err != nil {
		return false, fmt.Errorf("kitty: show %s: %w", inst.Ref.ID, err)
	}
	recalled := v.LastFocused(ctx, inst.Ref)
	opened := false
	// added holds the first window of each tab of more than one panel that
	// this Show opened whole in a window that was there.
	var added []int
	tabs := tabsOf(inst.Panels)
	for _, tab := range tabs {
		in := 0
		for _, p := range tab {
			if id, ok := at.panels[p.ID]; ok {
				in = id
				break
			}
		}
		whole := in == 0 && anchor != 0 && len(tab) > 1
		for _, p := range tab {
			if _, ok := at.panels[p.ID]; ok {
				continue
			}
			var args []string
			switch {
			case anchor == 0:
				args = []string{"--type=os-window", "--os-window-name", inst.Title, "--os-window-title", inst.Title}
			case in == 0:
				args = []string{"--type=tab", "--location=last", "--match", "window_id:" + strconv.Itoa(anchor)}
			default:
				args = []string{"--type=window", "--match", "window_id:" + strconv.Itoa(in)}
			}
			if anchor != 0 && at.focused {
				args = append(args, "--keep-focus")
			}
			if p.Dir != "" {
				args = append(args, "--cwd", p.Dir)
			}
			attach, err := v.Runtime.AttachPanel(inst.Ref, p.ID)
			if err != nil {
				return opened, err
			}
			args = slices.Concat(args, []string{"--watcher", watcher}, varArgs(p.Vars), []string{"--var", viewPanelVar + "=" + p.ID.String(), "--var", viewInstanceVar + "=" + inst.Ref.ID}, attach)
			id, err := v.kitty.launch(ctx, socket, args...)
			if err != nil {
				return opened, err
			}
			if anchor == 0 {
				anchor = id
			}
			opened = at.window == nil
			if in == 0 {
				in = id
			}
			at.panels[p.ID] = id
		}
		if whole {
			added = append(added, at.panels[tab[0].ID])
		}
	}
	if !opened {
		// A tab added to a window that was there ends on its first panel,
		// as the kitty runtime's OpenTab leaves one: kitty made its last
		// current, and titles the tab after it. The action runs in that tab
		// alone, so the keyboard stays where it is.
		for _, first := range added {
			v.kitty.firstCurrent(ctx, socket, first)
		}
		return false, nil
	}
	// Each window launched took the keyboard, so in each tab the last is
	// current, and the last tab: the tabs are walked from the last, so the
	// window ends on its first, as a workspace the kitty runtime opens.
	for i := len(tabs) - 1; i >= 0; i-- {
		if len(tabs[i]) == 1 && (i > 0 || len(tabs) == 1) {
			continue
		}
		win := at.panels[currentIn(tabs[i], recalled)]
		if _, err := v.kitty.kitten(ctx, socket, "focus-window", "--match", "id:"+strconv.Itoa(win)); err != nil {
			return true, err
		}
	}
	return true, nil
}

// closeWaiting closes the kitty windows that shown.waiting names, and reports
// whether it closed one. Left open, one would be raised and placed in place of
// the window Show opens, and would end just after.
func (v *View) closeWaiting(ctx context.Context, waiting map[string][]string) bool {
	closed := false
	for socket, match := range waiting {
		if _, err := v.kitty.kitten(ctx, socket, "close-window", "--match", strings.Join(match, " or ")); err == nil {
			closed = true
		}
	}
	return closed
}

// currentIn is the panel of tab that comes first in recalled, else the tab's
// first.
func currentIn(tab []revier.Panel, recalled []revier.PanelID) revier.PanelID {
	for _, id := range recalled {
		if slices.ContainsFunc(tab, func(p revier.Panel) bool { return p.ID == id }) {
			return id
		}
	}
	return tab[0].ID
}

// LastFocusedInstance reports the runtime instance that the workspace OS
// window that had the keyboard last shows, as the kitty Host finds that
// window, by the vars of its kitty windows; a zero ref when that window shows
// none.
func (v *View) LastFocusedInstance(ctx context.Context) (revier.TargetRef, error) {
	_, w, err := v.kitty.lastFocused(ctx)
	if err != nil || w == nil {
		return revier.TargetRef{}, err
	}
	if id := instanceIn(*w); id != "" {
		return revier.TargetRef{Host: v.Runtime.Name(), ID: id, Title: w.WMName}, nil
	}
	return revier.TargetRef{}, nil
}

// LastFocused reports the panels of the instance ref names that held the
// focus in a window of the view, the most recent first, as focusWatcher
// recorded them, also after those windows closed. A file that is missing or
// cannot be read records none.
func (v *View) LastFocused(_ context.Context, ref revier.TargetRef) []revier.PanelID {
	root, err := state.Root()
	if err != nil {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(root, focusFile))
	if err != nil {
		return nil
	}
	var seen map[string][]revier.PanelID
	if json.Unmarshal(raw, &seen) != nil {
		return nil
	}
	return seen[ref.ID]
}

// writeWatcher puts focusWatcher in revier's state directory, unless it is
// there already, and returns its path.
func writeWatcher() (string, error) {
	root, err := state.Root()
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, focusWatcherName)
	if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, focusWatcher) {
		return path, nil
	}
	if err := fsutil.WriteFile(path, focusWatcher, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// showLockName is the file under revier's state directory whose lock one
// Show holds at a time. It is one file for every instance: a Show is a few
// launches, and a file per instance would stay behind for each.
const showLockName = "kitty-view.lock"

// showLock takes the lock Show runs under, waiting for a Show of another
// process to end, or for ctx to end, and returns its release.
func showLock(ctx context.Context) (func(), error) {
	root, err := state.Root()
	if err != nil {
		return nil, err
	}
	f, _, err := fsutil.Lock(ctx, filepath.Join(root, showLockName), 0o600)
	if err != nil {
		return nil, err
	}
	return func() { fsutil.Unlock(f) }, nil
}

// tabsOf is the panels of an instance by tab, in the order of the first
// panel of each, which is the runtime's order.
func tabsOf(panels []revier.Panel) [][]revier.Panel {
	var order []string
	tabs := map[string][]revier.Panel{}
	for _, p := range panels {
		if _, ok := tabs[p.Tab]; !ok {
			order = append(order, p.Tab)
		}
		tabs[p.Tab] = append(tabs[p.Tab], p)
	}
	out := make([][]revier.Panel, 0, len(order))
	for _, tab := range order {
		out = append(out, tabs[tab])
	}
	return out
}

// errNotShown is a runtime instance no kitty window shows.
var errNotShown = errors.New("no kitty window shows it")

// Focus makes the active kitty window of the instance's OS window current.
// Under GNOME on Wayland this does not raise the OS window; the core raises
// it through the window host.
func (v *View) Focus(ctx context.Context, ref revier.TargetRef) error {
	at, _ := v.windowsOf(ctx, ref)
	if at.window == nil {
		return fmt.Errorf("kitty: %s: %w", ref.ID, errNotShown)
	}
	win, ok := activeWindow(*at.window)
	if !ok {
		return fmt.Errorf("kitty: %s: %w", ref.ID, errNotShown)
	}
	_, err := v.kitty.kitten(ctx, at.socket, "focus-window", "--match", "id:"+strconv.Itoa(win))
	return err
}

// Focused reports the runtime instance whose OS window holds the keyboard,
// across the workspace kitties, by the var its kitty windows carry; zero when
// none does.
func (v *View) Focused(ctx context.Context) (revier.TargetRef, error) {
	for _, socket := range v.workspaces() {
		windows, err := v.kitty.ls(ctx, socket)
		if err != nil {
			continue
		}
		for _, w := range windows {
			if id := instanceIn(w); w.IsFocused && id != "" {
				return revier.TargetRef{Host: v.Runtime.Name(), ID: id, Title: w.WMName}, nil
			}
		}
	}
	return revier.TargetRef{}, nil
}

// instanceIn is the runtime instance an OS window shows, by the var of its
// first kitty window that carries one; "" for a window that shows none.
func instanceIn(w osWindow) string {
	for _, t := range w.Tabs {
		for _, win := range t.Windows {
			if id := win.UserVars[viewInstanceVar]; id != "" {
				return id
			}
		}
	}
	return ""
}

// FocusPanel makes the kitty window that shows the panel current, switching
// to its tab. The OS window is raised by the core.
func (v *View) FocusPanel(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	at, _ := v.windowsOf(ctx, ref)
	win, ok := at.panels[panel]
	if !ok {
		return fmt.Errorf("kitty: panel %s of %s: %w", panel, ref.ID, errNotShown)
	}
	_, err := v.kitty.kitten(ctx, at.socket, "focus-window", "--match", "id:"+strconv.Itoa(win))
	return err
}

// FocusTab makes the tab whose kitty window shows the panel current, on the
// window kitty keeps current in that tab. The OS window is raised by the
// core.
func (v *View) FocusTab(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	at, _ := v.windowsOf(ctx, ref)
	win, ok := at.panels[panel]
	if !ok {
		return fmt.Errorf("kitty: panel %s of %s: %w", panel, ref.ID, errNotShown)
	}
	_, err := v.kitty.kitten(ctx, at.socket, "focus-tab", "--match", "window_id:"+strconv.Itoa(win))
	return err
}

// FocusedPanel reports the panel that the current kitty window of the
// instance's OS window shows.
func (v *View) FocusedPanel(ctx context.Context, ref revier.TargetRef) (revier.PanelID, error) {
	at, _ := v.windowsOf(ctx, ref)
	if at.window == nil {
		return "", fmt.Errorf("kitty: %s: %w", ref.ID, errNotShown)
	}
	win, _ := activeWindow(*at.window)
	for _, t := range at.window.Tabs {
		for _, w := range t.Windows {
			if w.ID == win {
				return revier.PanelID(w.UserVars[viewPanelVar]), nil
			}
		}
	}
	return "", nil
}

// FindPanel maps the kitty window id a key passes, in the kitty the key was
// pressed in, which KITTY_LISTEN_ON names, to the runtime panel that window
// attaches, and to the instance of instances that holds it. A window that
// attaches no panel, as kitty's own, is a zero ref: a tab outside a
// workspace opens beside it. One that shows an instance of another machine is
// that instance's, which no listing here holds (revier.TargetRef.Machine). An
// id that is no window of
// that kitty, one passed from no kitty, and one from a kitty that does not
// answer, are the runtime's to look up, as an hc address a script passes is
// (revier.ErrNoViewPanel).
func (v *View) FindPanel(ctx context.Context, instances []revier.Instance, panel revier.PanelID) (revier.TargetRef, revier.PanelID, error) {
	socket := v.kitty.here()
	if socket == "" {
		return revier.TargetRef{}, "", fmt.Errorf("kitty: the command runs in no kitty, as KITTY_LISTEN_ON is not set: %w", revier.ErrNoViewPanel)
	}
	windows, err := v.kitty.ls(ctx, socket)
	if err != nil {
		return revier.TargetRef{}, "", fmt.Errorf("kitty: %s does not answer: %w: %w", socket, err, revier.ErrNoViewPanel)
	}
	for _, w := range windows {
		for _, t := range w.Tabs {
			for _, win := range t.Windows {
				if strconv.Itoa(win.ID) != panel.String() {
					continue
				}
				own := revier.PanelID(win.UserVars[viewPanelVar])
				for _, in := range instances {
					if in.Ref.ID == win.UserVars[viewInstanceVar] && slices.ContainsFunc(in.Panels, func(p revier.Panel) bool { return p.ID == own }) {
						return in.Ref, own, nil
					}
				}
				ref := revier.TargetRef{Host: v.Runtime.Name(), ID: win.UserVars[viewInstanceVar], Title: w.WMName}
				if machine, _ := ref.Machine(); machine != "" {
					return ref, own, nil
				}
				return revier.TargetRef{}, "", nil
			}
		}
	}
	return revier.TargetRef{}, "", fmt.Errorf("kitty: window %s is none of %s: %w", panel, socket, revier.ErrNoViewPanel)
}

// Tell shows text over the kitty window that shows the panel, or with none over
// the active window of the instance, until Enter. It is for a key pressed there
// that did nothing: the key has no terminal to say so in.
func (v *View) Tell(ctx context.Context, ref revier.TargetRef, panel revier.PanelID, text string) error {
	at, _ := v.windowsOf(ctx, ref)
	if at.window == nil {
		return fmt.Errorf("kitty: %s: %w", ref.ID, errNotShown)
	}
	win, ok := at.panels[panel]
	if !ok {
		win, _ = activeWindow(*at.window)
	}
	_, err := v.kitty.launch(ctx, at.socket, "--type=overlay", "--match", "window_id:"+strconv.Itoa(win),
		"sh", "-c", `printf '\n %s\n\n Press Enter.' "$1"; read -r _`, "sh", text)
	return err
}

// OpenBeside opens a kitty tab beside the window panel, in the kitty the key
// was pressed in, running spec: kitty's own shell, or the agent spec runs,
// held as the kitty runtime holds a panel's command. It is kitty's alone, so
// the runtime lists no instance for it. Without spec.Dir
// it starts in the window's directory, read as the kitty runtime reads a
// panel's, while it is a directory: the runtime lists no such window, so the
// core cannot read it.
func (v *View) OpenBeside(ctx context.Context, panel revier.PanelID, spec revier.PanelSpec) error {
	socket := v.kitty.here()
	if socket == "" {
		return errors.New("kitty: the command runs in no kitty: KITTY_LISTEN_ON is not set")
	}
	dir := spec.Dir
	if dir == "" {
		var err error
		if dir, err = v.windowDir(ctx, socket, panel); err != nil {
			return err
		}
	}
	args := slices.Concat([]string{"--type=tab", "--match", "window_id:" + panel.String()}, holdArgs(spec), varArgs(spec.PanelVars(nil)))
	if dir != "" {
		args = append(args, "--cwd", dir)
	}
	_, err := v.kitty.launch(ctx, socket, append(args, spec.Command...)...)
	return err
}

// hideWait is how long HidePanels waits for a Show that runs. A Show can hold
// the lock for as long as a kitty that hangs, and the programs of the tab end
// only after the hide.
const hideWait = 500 * time.Millisecond

// HidePanels closes the kitty windows that attach the panels, in one command,
// so the tab goes whole. It lists the kitty the key was pressed in alone, so
// another that does not answer costs the press nothing. It takes Show's lock:
// Show opens each window by one it listed.
func (v *View) HidePanels(ctx context.Context, ref revier.TargetRef, panels []revier.PanelID) error {
	socket := v.kitty.here()
	if socket == "" {
		return nil
	}
	locking, cancel := context.WithTimeout(ctx, hideWait)
	defer cancel()
	unlock, err := showLock(locking)
	if err != nil {
		return fmt.Errorf("kitty: hide panels of %s: %w", ref.ID, err)
	}
	defer unlock()
	windows, err := v.kitty.ls(ctx, socket)
	if err != nil {
		return err
	}
	var match []string
	for _, w := range windows {
		for _, t := range w.Tabs {
			for _, win := range t.Windows {
				if win.UserVars[viewInstanceVar] == ref.ID && slices.Contains(panels, revier.PanelID(win.UserVars[viewPanelVar])) {
					match = append(match, "id:"+strconv.Itoa(win.ID))
				}
			}
		}
	}
	if len(match) == 0 {
		return nil
	}
	_, err = v.kitty.kitten(ctx, socket, "close-window", "--match", strings.Join(match, " or "))
	return err
}

// TabRest is the id of the kitty tab that holds the window panel, in the kitty
// the key was pressed in, when a window there attaches no runtime panel.
func (v *View) TabRest(ctx context.Context, panel revier.PanelID) (string, error) {
	socket := v.kitty.here()
	if socket == "" {
		return "", nil
	}
	t, err := v.tabWhere(ctx, socket, func(t tab) bool {
		return slices.ContainsFunc(t.Windows, func(w window) bool { return strconv.Itoa(w.ID) == panel.String() })
	})
	if _, ok := ownWindow(t); err != nil || !ok {
		return "", err
	}
	return strconv.Itoa(t.ID), nil
}

// restWait is the time the windows of ended panels have to leave their tab.
const restWait = time.Second

// CloseTabRest runs kitty's own close_tab on the tab, so kitty asks where
// confirm_os_window_close says to. It waits for the windows of the panels
// that just ended to go first: kitty would count each as a running program
// and ask about it. A window that attaches a panel of another tab, moved
// there by hand, stays, and is closed with the tab. The tab is found by its
// own id and not by a window of it: kitty moves a window docked to the OS
// window into the next tab when its tab ends.
func (v *View) CloseTabRest(ctx context.Context, id string) error {
	socket := v.kitty.here()
	if socket == "" {
		return nil
	}
	for deadline := time.Now().Add(restWait); ; {
		t, err := v.tabWhere(ctx, socket, func(t tab) bool { return strconv.Itoa(t.ID) == id })
		own, ok := ownWindow(t)
		if err != nil || !ok {
			return err
		}
		attached := slices.ContainsFunc(t.Windows, func(w window) bool { return w.UserVars[viewPanelVar] != "" })
		if !attached || time.Now().After(deadline) {
			return v.closeTabOf(ctx, socket, own)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// closeTabOf runs kitty's close_tab on the tab of win. A kitty before 0.50
// runs every action on its active window, whatever --match says, so there
// win is made active first. Such a kitty lists no program status.
func (v *View) closeTabOf(ctx context.Context, socket string, win window) error {
	match := "id:" + strconv.Itoa(win.ID)
	if win.Status == nil {
		if _, err := v.kitty.kitten(ctx, socket, "focus-window", "--match", match); err != nil {
			return err
		}
	}
	_, err := v.kitty.kitten(ctx, socket, "action", "--match", match, "close_tab")
	return err
}

// tabWhere is the first tab on socket that is holds for, or a zero tab.
func (v *View) tabWhere(ctx context.Context, socket string, is func(tab) bool) (tab, error) {
	windows, err := v.kitty.ls(ctx, socket)
	if err != nil {
		return tab{}, err
	}
	for _, w := range windows {
		if i := slices.IndexFunc(w.Tabs, is); i >= 0 {
			return w.Tabs[i], nil
		}
	}
	return tab{}, nil
}

// ownWindow is the first window of the tab that attaches no runtime panel.
func ownWindow(t tab) (window, bool) {
	i := slices.IndexFunc(t.Windows, func(w window) bool { return w.UserVars[viewPanelVar] == "" })
	if i < 0 {
		return window{}, false
	}
	return t.Windows[i], true
}

// windowDir is the directory of the kitty window panel on socket, or "" when
// it is no directory now, as one removed since.
func (v *View) windowDir(ctx context.Context, socket string, panel revier.PanelID) (string, error) {
	windows, err := v.kitty.ls(ctx, socket)
	if err != nil {
		return "", err
	}
	parent := v.kitty.parents()
	for _, w := range windows {
		for _, t := range w.Tabs {
			for _, win := range t.Windows {
				if strconv.Itoa(win.ID) != panel.String() {
					continue
				}
				dir := panelOf(win, parent).Dir
				if info, err := os.Stat(dir); dir == "" || err != nil || !info.IsDir() {
					return "", nil
				}
				return dir, nil
			}
		}
	}
	return "", nil
}
