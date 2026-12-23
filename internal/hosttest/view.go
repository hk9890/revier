package hosttest

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/hk9890/revier/pkg/revier"
)

// FakeView is an in-memory View that draws a runtime it is not, in windows of
// its own, as kitty draws hc: an instance is shown once
// Show opened a window for it, and a window closed by hand is gone while the
// runtime runs on. It focuses only what it shows, reports the focus, recalls
// each panel that had it, also after its window closed, maps a
// key's window id to a runtime panel, and opens a tab beside a window of its
// own. Its windows are no OS windows a window host lists. Construct it with
// NewView.
type FakeView struct {
	mu sync.Mutex

	name    string
	windows map[string][]revier.Panel // runtime ref id -> the panels shown, in order
	focused revier.TargetRef
	last    revier.TargetRef
	current map[string]revier.PanelID
	recall  map[string][]revier.PanelID // runtime ref id -> the panels that had the focus, the most recent first

	// Keys maps a window id a key passes to the runtime panel behind it.
	// An id it lacks is a window of the view's that shows no panel.
	Keys map[revier.PanelID]revier.PanelID

	// Opened is every instance Show opened a window for, in order.
	Opened []revier.TargetRef
	// Shows counts the calls of Show.
	Shows int
	// Beside is every tab OpenBeside opened, with the window it opened by.
	Beside []BesideTab

	// Rest maps a window id a key passes to its tab, when the tab holds a
	// window of the view's own too.
	Rest map[revier.PanelID]string
	// RestClosed is the tab of each CloseTabRest, in order.
	RestClosed []string

	// Hidden is every panel HidePanels hid, in order, and HideErr fails it.
	Hidden  []revier.PanelID
	HideErr error

	// LastFocusedErr fails LastFocusedInstance.
	LastFocusedErr error

	// Kept is what KeptRecords answers, with KeptErr.
	Kept    []revier.KeptRecords
	KeptErr error
	// KeptReads counts the calls of KeptRecords.
	KeptReads int
}

// BesideTab is one tab FakeView.OpenBeside opened.
type BesideTab struct {
	Panel revier.PanelID
	Spec  revier.PanelSpec
}

// NewView is a view with no window.
func NewView(name string) *FakeView {
	return &FakeView{name: name, windows: map[string][]revier.Panel{}, current: map[string]revier.PanelID{}, recall: map[string][]revier.PanelID{}}
}

func (v *FakeView) Name() string { return v.name }

func (v *FakeView) Probe(context.Context) error { return nil }

func (v *FakeView) Capabilities() revier.Capabilities { return revier.Capabilities{} }

// Show opens a window for the instance when open says it may and none shows
// it, and draws in its window every panel not shown yet. In a new window the
// last panel drawn is current, and each drawn had the focus, as each window
// kitty launches takes the keyboard.
func (v *FakeView) Show(_ context.Context, inst revier.Instance, open bool) (bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.Shows++
	shown, ok := v.windows[inst.Ref.ID]
	if !ok && !open {
		return false, nil
	}
	for _, p := range inst.Panels {
		if !slices.ContainsFunc(shown, func(s revier.Panel) bool { return s.ID == p.ID }) {
			shown = append(shown, p)
		}
	}
	v.windows[inst.Ref.ID] = shown
	if !ok {
		v.Opened = append(v.Opened, inst.Ref)
		for _, p := range shown {
			v.current[inst.Ref.ID] = p.ID
			v.front(inst.Ref, p.ID)
		}
	}
	return !ok, nil
}

// CloseWindow closes the window that shows the instance, as a user closes a
// kitty window: the runtime's instance runs on.
func (v *FakeView) CloseWindow(ref revier.TargetRef) {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.windows, ref.ID)
	delete(v.current, ref.ID)
	if v.focused.ID == ref.ID {
		v.focused = revier.TargetRef{}
	}
}

// Showing reports the panels the instance's window shows, and whether a
// window shows it.
func (v *FakeView) Showing(ref revier.TargetRef) ([]revier.PanelID, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	shown, ok := v.windows[ref.ID]
	var ids []revier.PanelID
	for _, p := range shown {
		ids = append(ids, p.ID)
	}
	return ids, ok
}

// Focus focuses the window of an instance it shows, and fails for one it
// does not.
func (v *FakeView) Focus(_ context.Context, ref revier.TargetRef) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, ok := v.windows[ref.ID]; !ok {
		return fmt.Errorf("%s: no window shows %s", v.name, ref.ID)
	}
	v.focused, v.last = ref, ref
	return nil
}

// Blur gives the keyboard to a window of another program, as a person does
// by the window manager: no window of the view has it, and the one that had
// it last stays on record.
func (v *FakeView) Blur() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.focused = revier.TargetRef{}
}

// LastFocusedInstance reports the instance whose window had the keyboard
// last, while a window shows it, or fails with LastFocusedErr.
func (v *FakeView) LastFocusedInstance(context.Context) (revier.TargetRef, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.LastFocusedErr != nil {
		return revier.TargetRef{}, v.LastFocusedErr
	}
	if _, ok := v.windows[v.last.ID]; !ok {
		return revier.TargetRef{}, nil
	}
	return v.last, nil
}

func (v *FakeView) Focused(context.Context) (revier.TargetRef, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.focused, nil
}

// FocusPanel makes a panel its window shows current, and fails for one it
// does not show.
func (v *FakeView) FocusPanel(_ context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !slices.ContainsFunc(v.windows[ref.ID], func(p revier.Panel) bool { return p.ID == panel }) {
		return fmt.Errorf("%s: no window shows panel %s of %s", v.name, panel, ref.ID)
	}
	v.current[ref.ID] = panel
	v.front(ref, panel)
	return nil
}

// FocusTab makes current the panel that had the focus last in the tab that
// holds panel, or panel itself when none of that tab had it, as kitty's tab
// focus does.
func (v *FakeView) FocusTab(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	v.mu.Lock()
	landed, shown := panel, v.windows[ref.ID]
	tabOf := func(id revier.PanelID) string {
		if i := slices.IndexFunc(shown, func(p revier.Panel) bool { return p.ID == id }); i >= 0 {
			return shown[i].Tab
		}
		return ""
	}
	if tab := tabOf(panel); tab != "" {
		if i := slices.IndexFunc(v.recall[ref.ID], func(p revier.PanelID) bool { return tabOf(p) == tab }); i >= 0 {
			landed = v.recall[ref.ID][i]
		}
	}
	v.mu.Unlock()
	return v.FocusPanel(ctx, ref, landed)
}

// Click makes a panel its window shows current, as a person does by a click
// or a key of the view's own, which no call of the core sees.
func (v *FakeView) Click(ref revier.TargetRef, panel revier.PanelID) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.current[ref.ID] = panel
	v.front(ref, panel)
}

// front records that panel had the focus last. Its caller holds mu.
func (v *FakeView) front(ref revier.TargetRef, panel revier.PanelID) {
	v.recall[ref.ID] = append([]revier.PanelID{panel}, slices.DeleteFunc(v.recall[ref.ID], func(p revier.PanelID) bool { return p == panel })...)
}

// LastFocused reports the panels of the instance that had the focus, the
// most recent first, also after its window closed.
func (v *FakeView) LastFocused(_ context.Context, ref revier.TargetRef) []revier.PanelID {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.recall[ref.ID])
}

// FocusedPanel reports the current panel of the instance's window, and
// fails for an instance no window shows, as kitty does.
func (v *FakeView) FocusedPanel(_ context.Context, ref revier.TargetRef) (revier.PanelID, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, ok := v.windows[ref.ID]; !ok {
		return "", fmt.Errorf("%s: no window shows %s", v.name, ref.ID)
	}
	return v.current[ref.ID], nil
}

// FindPanel maps a key's window id through Keys to the instance that holds
// the runtime panel behind it. A runtime's own panel id is no window id of
// the view's, as an hc address is none of kitty's.
func (v *FakeView) FindPanel(_ context.Context, instances []revier.Instance, panel revier.PanelID) (revier.TargetRef, revier.PanelID, error) {
	v.mu.Lock()
	own, ok := v.Keys[panel]
	v.mu.Unlock()
	if !ok {
		for _, in := range instances {
			if slices.ContainsFunc(in.Panels, func(p revier.Panel) bool { return p.ID == panel }) {
				return revier.TargetRef{}, "", fmt.Errorf("%s: %s is the runtime's: %w", v.name, panel, revier.ErrNoViewPanel)
			}
		}
		return revier.TargetRef{}, "", nil
	}
	for _, in := range instances {
		if slices.ContainsFunc(in.Panels, func(p revier.Panel) bool { return p.ID == own }) {
			return in.Ref, own, nil
		}
	}
	return revier.TargetRef{}, "", nil
}

// KeptRecords answers Kept and KeptErr.
func (v *FakeView) KeptRecords(context.Context) ([]revier.KeptRecords, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.KeptReads++
	return v.Kept, v.KeptErr
}

// TabRest answers Rest.
func (v *FakeView) TabRest(ctx context.Context, panel revier.PanelID) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.Rest[panel], ctx.Err()
}

// CloseTabRest records the tab, and fails on a context that ended.
func (v *FakeView) CloseTabRest(ctx context.Context, tab string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	v.RestClosed = append(v.RestClosed, tab)
	return nil
}

// HidePanels records the panels, or fails with HideErr or on a context that
// ended.
func (v *FakeView) HidePanels(ctx context.Context, _ revier.TargetRef, panels []revier.PanelID) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := cmp.Or(v.HideErr, ctx.Err()); err != nil {
		return err
	}
	v.Hidden = append(v.Hidden, panels...)
	return nil
}

// OpenBeside records the tab.
func (v *FakeView) OpenBeside(_ context.Context, panel revier.PanelID, spec revier.PanelSpec) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.Beside = append(v.Beside, BesideTab{Panel: panel, Spec: spec})
	return nil
}
