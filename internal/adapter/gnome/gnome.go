// Package gnome implements a WindowController over wctl, the CLI of the
// gnome-window-control GNOME Shell extension. It also holds GNOME's key
// binder, the popup's window rules, and revier's own GNOME Shell extension
// (extension/, embedded): its files, its entry in the shell's settings, and
// what gnome-extensions says of it.
//
// GNOME is the hardest of the compositors to support and the reason wctl
// exists: it exposes no window list to an outside process, so the extension
// supplies one.
//
// wctl reports no events, so the core finds the late window of a launch by
// comparing successive Instances calls, on the refresh the TUI already runs.
// `wctl wait` is no event either: it answers once, with the first window that
// matches, open or new.
package gnome

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/hk9890/revier/pkg/revier"
)

// Host is a GNOME WindowController.
type Host struct {
	// run runs wctl with the arguments and returns its standard output, also
	// beside the error of a wctl that exits non-zero. Tests replace it;
	// production leaves it nil and runs the wctl on PATH.
	run func(ctx context.Context, args ...string) ([]byte, error)

	// quietHide and quietFocus are whether the extension the shell has loaded
	// minimizes and activates without the animation, as Probe read it. A host
	// that was never probed asks for the animation.
	quietHide, quietFocus bool
	// version is what Probe read, for the Rules it gives.
	version versionDoc
}

// minWctl is the oldest wctl this host drives.
var minWctl = [3]int{0, 23, 0}

// versionDoc is what `wctl version --json` prints, on every outcome.
type versionDoc struct {
	Wctl string `json:"wctl"`
	// Extension is the version the shell has loaded, nil when no extension
	// answers.
	Extension    *string  `json:"extension"`
	Capabilities []string `json:"capabilities"`
	Message      string   `json:"message"`
}

func (h *Host) Name() string { return "gnome" }

// window is wctl's JSON shape. Only the fields revier uses are decoded; wctl
// reports geometry and state flags that a project switcher has no use for.
type window struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	WMClass     string `json:"wm_class"`
	PID         int    `json:"pid"`
	IsHidden    bool   `json:"is_hidden"`
	IsMinimized bool   `json:"is_minimized"`
	// Type is mutter's window type: "normal" for an application's main
	// window, else a dialog, a splash or a menu.
	Type string `json:"window_type_name"`
	// Workspace is -1 for a window on no workspace, and for one on all of
	// them; nil only from a wctl that does not report it.
	Workspace *int `json:"workspace_index"`
	Monitor   int  `json:"monitor_index"`
}

// unmapped reports whether a window is hidden for the one reason activate
// cannot undo: mutter has created it and not yet shown it. A minimized window
// and a window on another workspace are hidden too, and activate restores the
// first and switches to the second, so both are windows revier can raise.
// wctl reads an unmapped window the same way, as hidden while unminimized on
// the active workspace; active is asked only for such a window.
//
// A window whose workspace cannot be told from the active one is kept. Kept,
// an unshown window can be placed before mutter places it, for the moment it
// takes to show; dropped, a window on another workspace is not found, and its
// key fails.
func (w window) unmapped(active func() (int, bool)) bool {
	if !w.IsHidden || w.IsMinimized {
		return false
	}
	if w.Workspace == nil || *w.Workspace < 0 {
		return true
	}
	at, ok := active()
	return ok && *w.Workspace == at
}

// shownWorkspace is the active workspace as the listing itself shows it: every
// shown window on one workspace is on the active one. A sticky window reports
// -1 and says nothing.
func shownWorkspace(windows []window) (int, bool) {
	for _, w := range windows {
		if !w.IsHidden && w.Workspace != nil && *w.Workspace >= 0 {
			return *w.Workspace, true
		}
	}
	return 0, false
}

// Probe reports GNOME usable when wctl is on PATH, is minWctl or later, and
// names the extension the shell has loaded. It also checks the desktop, so
// that a wctl left on PATH after a session change does not make this host
// claim a compositor it cannot drive. What the extension can do without the
// animation is read here, once a process.
//
// wctl exits non-zero when the loaded extension is outside the versions it
// was built for, and prints the same document. That stack still works: an
// upgrade the shell has not reloaded yet is one. So the exit decides nothing
// while the document names an extension.
func (h *Host) Probe(ctx context.Context) error {
	if _, err := exec.LookPath("wctl"); err != nil {
		return fmt.Errorf("wctl not on PATH: %w", err)
	}
	if d := os.Getenv("XDG_CURRENT_DESKTOP"); d != "" && !strings.Contains(strings.ToUpper(d), "GNOME") {
		return fmt.Errorf("XDG_CURRENT_DESKTOP is %q, not GNOME", d)
	}
	doc, err := wctlVersion(ctx, h.wctl)
	if err != nil {
		return err
	}
	if doc.Extension == nil {
		return fmt.Errorf("wctl is present but no extension answers: %s", doc.Message)
	}
	h.version = doc
	h.quietHide = slices.Contains(doc.Capabilities, "no-animation")
	h.quietFocus = slices.Contains(doc.Capabilities, "activate-no-animation")
	return nil
}

// Rules reads the rules through this host's wctl, with what Probe read of
// the extension, so that CanAdd asks wctl nothing again.
func (h *Host) Rules() *WindowRules {
	return &WindowRules{run: h.run, version: h.version, noDropins: rulesWctl(h.version) != nil}
}

// wctlVersion reads `wctl version --json` and refuses a wctl older than
// minWctl. What it says of the extension is the caller's to read.
func wctlVersion(ctx context.Context, run func(context.Context, ...string) ([]byte, error)) (versionDoc, error) {
	raw, err := run(ctx, "version", "--json")
	var doc versionDoc
	if json.Unmarshal(bytes.TrimSpace(raw), &doc) != nil || doc.Wctl == "" {
		if err != nil {
			return doc, fmt.Errorf("wctl is present but not answering: %w", err)
		}
		return doc, fmt.Errorf("wctl version --json names no version: revier needs wctl %s or later", versionText(minWctl))
	}
	if !atLeast(doc.Wctl, minWctl) {
		return doc, fmt.Errorf("wctl %s is older than %s, the oldest revier drives", doc.Wctl, versionText(minWctl))
	}
	return doc, nil
}

func versionText(v [3]int) string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// atLeast reports whether a version such as "0.16.0" is oldest or later. A
// pre-release or build suffix is ignored, and a version that does not parse
// is not.
func atLeast(version string, oldest [3]int) bool {
	core, _, _ := strings.Cut(strings.SplitN(version, "+", 2)[0], "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return false
	}
	var v [3]int
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return false
		}
		v[i] = n
	}
	return slices.Compare(v[:], oldest[:]) >= 0
}

func (h *Host) wctl(ctx context.Context, args ...string) ([]byte, error) {
	if h.run != nil {
		return h.run(ctx, args...)
	}
	return execRun(ctx, "wctl", args...)
}

// Instances lists every window in one call. The active workspace comes from
// that listing, and a second call asks for it only when no shown window says,
// so a refresh costs one invocation in nearly every case and at most two,
// regardless of how many projects exist.
func (h *Host) Instances(ctx context.Context) ([]revier.Instance, error) {
	raw, err := h.wctl(ctx, "list", "--json")
	if err != nil {
		return nil, err
	}
	return h.decode(raw, h.activeWorkspace(ctx))
}

// activeWorkspace asks wctl for the active workspace once, the first time it
// is needed: a desktop with a hidden window and no shown one to read it from.
func (h *Host) activeWorkspace(ctx context.Context) func() (int, bool) {
	var at int
	var ok, asked bool
	return func() (int, bool) {
		if asked {
			return at, ok
		}
		asked = true
		raw, err := h.wctl(ctx, "workspaces", "--json")
		if err != nil {
			return 0, false
		}
		var spaces []struct {
			Index    int  `json:"index"`
			IsActive bool `json:"is_active"`
		}
		if json.Unmarshal(raw, &spaces) != nil {
			return 0, false
		}
		for _, s := range spaces {
			if s.IsActive {
				at, ok = s.Index, true
			}
		}
		return at, ok
	}
}

func (h *Host) decode(raw []byte, active func() (int, bool)) ([]revier.Instance, error) {
	var windows []window
	if err := json.Unmarshal(raw, &windows); err != nil {
		return nil, fmt.Errorf("wctl list --json: %w", err)
	}
	if at, ok := shownWorkspace(windows); ok {
		active = func() (int, bool) { return at, true }
	}
	out := make([]revier.Instance, 0, len(windows))
	for _, w := range windows {
		if w.unmapped(active) {
			// Not shown yet, so not placed: a match would place it before
			// mutter does, and mutter's own placement would then win.
			continue
		}
		if w.Type != "" && w.Type != "normal" {
			// A splash or a dialog shares its application's class, and a
			// launch would bind it in place of the window it waits for.
			continue
		}
		out = append(out, revier.Instance{
			Ref:       revier.TargetRef{Host: h.Name(), ID: strconv.FormatInt(w.ID, 10), Title: w.Title},
			Title:     w.Title,
			Class:     w.WMClass,
			PID:       w.PID,
			Minimized: w.IsMinimized,
			Monitor:   w.Monitor,
		})
	}
	return out, nil
}

// Open launches the argv and returns a zero ref: the window does not exist yet
// when the process starts, and correlating a launch to the window it produces
// is the core's job, not Open's. The core's next Instances call finds
// the window through the realization's match, which is exactly why Open owes
// Match a recognisable window - a browser needs its --class, an editor needs a
// title carrying the project name.
func (h *Host) Open(ctx context.Context, r revier.Realization) (revier.TargetRef, error) {
	if len(r.Launch) == 0 {
		return revier.TargetRef{}, errors.New("gnome: realization has no launch argv")
	}
	// Detach: the launched application outlives the revier process that
	// started it, and must not die when a keypress-sized process exits. So no
	// context, which would kill it when the keypress ends, and a session of
	// its own, so the hangup of the terminal revier runs in does not reach it.
	c := exec.Command(r.Launch[0], r.Launch[1:]...)
	c.Dir = r.Dir
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return revier.TargetRef{}, fmt.Errorf("gnome: launch %s: %w", r.Launch[0], err)
	}
	go func() { _ = c.Wait() }() // reap, so the child does not linger as a zombie
	return revier.TargetRef{}, nil
}

// Focus activates the window, raising it. wctl also has `focus`, which sets
// keyboard focus without raising; revier wants the window in front, so this
// uses activate.
//
// --no-animation restores a minimized window without the shell's animation,
// in the same call, so a hidden popup comes back in place. It is sent where
// the loaded extension reports 'activate-no-animation'.
func (h *Host) Focus(ctx context.Context, ref revier.TargetRef) error {
	if ref.ID == "" {
		return errors.New("gnome: cannot focus a zero ref")
	}
	return h.onWindow(ctx, "activate", ref.ID, h.quietFocus)
}

// Close asks the window to close, as its close button does: an application
// with unsaved work may keep it open to ask.
func (h *Host) Close(ctx context.Context, ref revier.TargetRef) error {
	if ref.ID == "" {
		return errors.New("gnome: cannot close a zero ref")
	}
	_, err := h.wctl(ctx, "close", ref.ID)
	return err
}

// Hide minimizes the window without the shell's minimize animation, so it
// leaves in place instead of shrinking into a corner. activate restores a
// minimized window, so Focus brings it back. --no-animation is sent where the
// loaded extension reports 'no-animation'; elsewhere the window minimizes
// with the animation.
func (h *Host) Hide(ctx context.Context, ref revier.TargetRef) error {
	if ref.ID == "" {
		return errors.New("gnome: cannot hide a zero ref")
	}
	return h.onWindow(ctx, "minimize", ref.ID, h.quietHide)
}

// onWindow runs a wctl command on a window, with --no-animation when quiet.
func (h *Host) onWindow(ctx context.Context, command, id string, quiet bool) error {
	args := []string{command, id}
	if quiet {
		args = append(args, "--no-animation")
	}
	_, err := h.wctl(ctx, args...)
	return err
}

// Place positions a window through the extension and returns once the move
// is applied, without waiting for the frame to come to rest. The window is
// one mutter has shown, as decode drops one it has not, unless decode cannot
// tell the active workspace and keeps an unshown window (see unmapped), which
// mutter may then place over the move. An application
// that resizes its window after the move, as kitty snaps to its cell grid,
// has the last word either way: waiting for the frame moves nothing back.
//
// A refusal is not an error the caller should act on: a window pinned by
// maximize, fullscreen or tiling keeps its geometry, and the launch it
// followed succeeded either way.
func (h *Host) Place(ctx context.Context, ref revier.TargetRef, geometry []string) error {
	if ref.ID == "" {
		return errors.New("gnome: cannot place a zero ref")
	}
	if len(geometry) != 4 {
		return fmt.Errorf("gnome: place needs four tokens, got %d", len(geometry))
	}
	out, err := h.wctl(ctx, append([]string{"place", ref.ID}, geometry...)...)
	// wctl writes why the shell refused a placement to its standard output.
	if said := bytes.TrimSpace(out); err != nil && len(said) > 0 {
		return fmt.Errorf("%w: %s", err, said)
	}
	return err
}

// WorkareaSize reports the size of the primary monitor's usable area.
func (h *Host) WorkareaSize(ctx context.Context) (revier.Size, error) {
	raw, err := h.wctl(ctx, "workarea", "--json")
	if err != nil {
		return revier.Size{}, err
	}
	return decodeWorkareaSize(raw)
}

// MonitorWorkarea reports the size of one monitor's usable area, the rectangle
// wctl resolves the percentages of a placement on that monitor against.
func (h *Host) MonitorWorkarea(ctx context.Context, monitor int) (revier.Size, error) {
	raw, err := h.wctl(ctx, "workarea", strconv.Itoa(monitor), "--json")
	if err != nil {
		return revier.Size{}, err
	}
	return decodeWorkareaSize(raw)
}

func decodeWorkareaSize(raw []byte) (revier.Size, error) {
	var area revier.Size
	if err := json.Unmarshal(raw, &area); err != nil {
		return revier.Size{}, fmt.Errorf("wctl workarea --json: %w", err)
	}
	if area.Width <= 0 || area.Height <= 0 {
		return revier.Size{}, fmt.Errorf("wctl workarea --json: no size in %s", bytes.TrimSpace(raw))
	}
	return area, nil
}

// Focused reports the focused window.
func (h *Host) Focused(ctx context.Context) (revier.TargetRef, error) {
	raw, err := h.wctl(ctx, "focused", "--json")
	if err != nil {
		return revier.TargetRef{}, err
	}
	return h.decodeFocused(raw)
}

func (h *Host) decodeFocused(raw []byte) (revier.TargetRef, error) {
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("null")) {
		// Nothing focused is a normal desktop state, not a failure.
		return revier.TargetRef{}, nil
	}
	var w window
	if err := json.Unmarshal(trimmed, &w); err != nil {
		return revier.TargetRef{}, fmt.Errorf("wctl focused --json: %w: %s", err, trimmed)
	}
	if w.ID == 0 {
		return revier.TargetRef{}, fmt.Errorf("wctl focused --json: no window id in %s", trimmed)
	}
	return revier.TargetRef{
		Host: h.Name(), ID: strconv.FormatInt(w.ID, 10), Title: w.Title,
	}, nil
}

// Monitors lists the monitors, by the index wctl moves a window to.
func (h *Host) Monitors(ctx context.Context) ([]revier.Monitor, error) {
	raw, err := h.wctl(ctx, "monitors", "--json")
	if err != nil {
		return nil, err
	}
	return decodeMonitors(raw)
}

func decodeMonitors(raw []byte) ([]revier.Monitor, error) {
	var monitors []struct {
		Index     int  `json:"index"`
		IsPrimary bool `json:"is_primary"`
	}
	if err := json.Unmarshal(raw, &monitors); err != nil {
		return nil, fmt.Errorf("wctl monitors --json: %w", err)
	}
	if len(monitors) == 0 {
		return nil, fmt.Errorf("wctl monitors --json: no monitor in %s", bytes.TrimSpace(raw))
	}
	out := make([]revier.Monitor, 0, len(monitors))
	for _, m := range monitors {
		out = append(out, revier.Monitor{Index: m.Index, Primary: m.IsPrimary})
	}
	return out, nil
}

// Cover moves the window to the monitor, unmaximizes it, then makes it
// fullscreen, above and sticky, in that order, and stops at the first command
// that fails. A window that is above and not maximized is in mutter's top
// layer, over a fullscreen window, and mutter may map a window maximized;
// fullscreen covers one monitor only.
func (h *Host) Cover(ctx context.Context, ref revier.TargetRef, monitor int) error {
	if ref.ID == "" {
		return errors.New("gnome: cannot cover with a zero ref")
	}
	for _, args := range [][]string{
		{"move-to-monitor", ref.ID, strconv.Itoa(monitor)},
		{"unmaximize", ref.ID},
		{"fullscreen", ref.ID},
		{"above", ref.ID, "on"},
		{"sticky", ref.ID, "on"},
	} {
		if _, err := h.wctl(ctx, args...); err != nil {
			return err
		}
	}
	return nil
}

// Above keeps the window over every other window, or lets other windows over
// it again. A minimized window that is still above keeps the focus from every
// window that maps under it, so a hide turns it off first.
func (h *Host) Above(ctx context.Context, ref revier.TargetRef, on bool) error {
	if ref.ID == "" {
		return errors.New("gnome: cannot set above on a zero ref")
	}
	state := "off"
	if on {
		state = "on"
	}
	_, err := h.wctl(ctx, "above", ref.ID, state)
	return err
}
