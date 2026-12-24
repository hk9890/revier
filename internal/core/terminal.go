package core

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/hk9890/revier/pkg/revier"
)

// terminal is the runtime and the view that shows it, as the one host a
// runtime realization resolves to. The runtime lists and
// starts; the view focuses and reports the focus. With no view nothing is
// focused and nothing reports the focus, so a press raises nothing and a
// second press does not go home.
type terminal struct {
	revier.Runtime
	view revier.View
}

func (t terminal) Focus(ctx context.Context, ref revier.TargetRef) error {
	if t.view == nil {
		return nil
	}
	return t.view.Focus(ctx, ref)
}

func (t terminal) Focused(ctx context.Context) (revier.TargetRef, error) {
	if t.view == nil {
		return revier.TargetRef{}, nil
	}
	return t.view.Focused(ctx)
}

// terminal is the configured runtime with its view as a host, and nil with no
// runtime.
func (c *Core) terminal() revier.Host {
	if c.Runtime == nil {
		return nil
	}
	return terminal{Runtime: c.Runtime, view: c.View}
}

// osWindows reports that the view gives each runtime instance an OS window of
// the title the window host lists.
func (c *Core) osWindows() bool {
	return c.View != nil && c.View.Capabilities().OSWindows
}

// tabs is the runtime's tabs as the view shows them: it opens a tab in the
// runtime and focuses a panel, or the tab that holds it, in the view. With a
// view that cannot focus a panel, a tab opens and stays where it is, and no
// panel is current.
// A view that opens its own windows draws a tab that opened in an instance
// it shows already; one it does not show it leaves alone, so a script's tab
// opens no window. A tab of an instance being opened is
// drawn by nothing: the launch draws the instance once every tab runs. Until
// then no panel of it is current, and the launch makes its active tab current
// after.
type tabs struct {
	c         *Core
	launching bool
}

func (t tabs) OpenTab(ctx context.Context, ref revier.TargetRef, r revier.Realization, vars map[string]string) (revier.PanelID, error) {
	panel, err := t.c.Runtime.OpenTab(ctx, ref, r, vars)
	if err != nil || t.launching {
		return panel, err
	}
	t.draw(ctx, ref)
	return panel, nil
}

// SplitPanel is the runtime's, drawn as OpenTab's tab is. A runtime without
// the capability is ErrNoSplit.
func (t tabs) SplitPanel(ctx context.Context, ref revier.TargetRef, beside revier.PanelID, spec revier.PanelSpec, vars map[string]string) (revier.PanelID, error) {
	splitter, ok := t.c.Runtime.(revier.PanelSplitter)
	if !ok {
		return "", ErrNoSplit
	}
	panel, err := splitter.SplitPanel(ctx, ref, beside, spec, vars)
	if err != nil {
		return "", err
	}
	t.draw(ctx, ref)
	return panel, nil
}

// draw has the view draw what the runtime just started in the instance.
func (t tabs) draw(ctx context.Context, ref revier.TargetRef) {
	// When the view cannot draw a new tab or a new split, it logs a WARN "show
	// the new tab" with view, ref and err. The panel runs, and the next press
	// that shows the instance draws it.
	if _, err := t.c.show(ctx, ref, false); err != nil {
		slog.Warn("show the new tab", "view", t.c.View.Name(), "ref", ref, "err", err)
	}
}

func (t tabs) FocusPanel(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	f, ok := t.c.View.(revier.PanelFocuser)
	if !ok {
		return nil
	}
	return f.FocusPanel(ctx, ref, panel)
}

// FocusTab makes the tab that holds the panel current, on the panel the view
// kept current in it, or with a view that keeps none on the panel itself.
func (t tabs) FocusTab(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	if f, ok := t.c.View.(revier.TabFocuser); ok {
		return f.FocusTab(ctx, ref, panel)
	}
	return t.FocusPanel(ctx, ref, panel)
}

func (t tabs) FocusedPanel(ctx context.Context, ref revier.TargetRef) (revier.PanelID, error) {
	f, ok := t.c.View.(revier.PanelFocuser)
	if !ok {
		return "", nil
	}
	if _, draws := t.c.shower(ref); draws && t.launching {
		return "", nil
	}
	return f.FocusedPanel(ctx, ref)
}

// tabsOf is the runtime's tabs when host is the runtime. launching is for the
// launch of an instance, whose tabs the view draws only once they all run.
func (c *Core) tabsOf(host revier.Host, launching bool) (tabs, bool) {
	if host == nil || c.Runtime == nil || host.Name() != c.Runtime.Name() {
		return tabs{}, false
	}
	return tabs{c: c, launching: launching}, true
}

// show has a view that opens windows of its own draw the runtime instance
// ref names, from a listing of the runtime alone, and reports whether it
// opened a window now. With open it opens one where none shows the
// instance: a press, which raises it. Every other view shows every instance
// it is the runtime of, and nothing is done.
func (c *Core) show(ctx context.Context, ref revier.TargetRef, open bool) (bool, error) {
	shower, ok := c.shower(ref)
	if !ok {
		return false, nil
	}
	instances, err := c.Runtime.Instances(ctx)
	if err != nil {
		return false, fmt.Errorf("%s: instances: %w", c.Runtime.Name(), err)
	}
	inst, ok := instanceIn(instances, ref)
	if !ok {
		return false, fmt.Errorf("%s: %s is not listed to show", c.Runtime.Name(), ref.ID)
	}
	return shower.Show(ctx, inst, open)
}

// showListed is show for an instance a listing of this press holds already,
// so the runtime is not listed again.
func (c *Core) showListed(ctx context.Context, inst revier.Instance, open bool) (bool, error) {
	shower, ok := c.shower(inst.Ref)
	if !ok {
		return false, nil
	}
	return shower.Show(ctx, inst, open)
}

// shower is the view that opens windows of its own, when ref is an
// instance of the runtime it shows.
func (c *Core) shower(ref revier.TargetRef) (revier.Shower, bool) {
	shower, ok := c.View.(revier.Shower)
	if !ok || c.Runtime == nil || ref.Host != c.Runtime.Name() {
		return nil, false
	}
	return shower, true
}

// raisableShown is raisable for a press on an instance that is open: a view
// that opens its own windows first opens one where none shows it, and the OS
// window is then the new one, which the window host lists only after a
// wait. A new window it never lists is not raised, as a launch's is not
// (raiseNew). place is where the instance's target puts a window it starts,
// "" for none: the window opened now is one revier starts, so it goes there
// as a launch's does.
//
// A new window can leave the last tab it drew current, as kitty's does, so
// shownAgain makes current in it the panel the window had the focus on last,
// as the view recalls it from before the show. A press that goes to a panel
// makes that one current after.
func (c *Core) raisableShown(ctx context.Context, snap snapshot, failed hostErrs, inst revier.Instance, name revier.TargetName, place string) (revier.TargetRef, error) {
	recalled := c.recalled(ctx, inst.Ref)
	opened, err := c.showListed(ctx, inst, true)
	if err != nil {
		return revier.TargetRef{}, fmt.Errorf("%s: show %s: %w", c.View.Name(), name, err)
	}
	if !opened {
		return c.raisable(snap, failed, inst, name)
	}
	return c.shownAgain(ctx, inst, name, place, recalled)
}

// recalled is the panels of the instance that held the focus in the view's
// windows, the most recent first, or none when the view does not recall
// them. It is read before a show, whose windows take the focus as they are
// drawn.
func (c *Core) recalled(ctx context.Context, ref revier.TargetRef) []revier.PanelID {
	recaller, ok := c.View.(revier.FocusRecaller)
	if !ok {
		return nil
	}
	return recaller.LastFocused(ctx, ref)
}

// landing is the panel a window opened again over inst makes current: of
// recalled, the most recent that inst still holds, as the person left the
// window, else the first panel of the instance's own tab, where a return
// home lands and a launch leaves the window.
func landing(inst revier.Instance, recalled []revier.PanelID) (revier.PanelID, bool) {
	for _, id := range recalled {
		if slices.ContainsFunc(inst.Panels, func(p revier.Panel) bool { return p.ID == id }) {
			return id, true
		}
	}
	return ownPanel(inst)
}

// shownAgain sets up the OS window a view opened again over the live
// instance inst, as raisableShown says, and returns it: zero when the window
// host never lists it, or cannot pair it with inst. It makes current the
// panel landing gives for recalled, which the caller read before the show.
//
// It logs "view opened again over a live instance" at Info with view, ref,
// target and panel, the one it makes current, "" for none. The view opened a
// window over an instance that no window of the view showed. The instance's
// target places that window once, as a launch. A press of a target or of a
// tab, a restore, and an agent or shell tab opened with the focus pass that
// place. An agent focus, a focus of a ref and a
// surface raise (RaiseSelf) pass none, and nothing is placed. The window host
// must then list the window within PlaceWait (placeShown).
func (c *Core) shownAgain(ctx context.Context, inst revier.Instance, name revier.TargetName, place string, recalled []revier.PanelID) (revier.TargetRef, error) {
	panel, _ := landing(inst, recalled)
	slog.Info("view opened again over a live instance", "view", c.View.Name(), "ref", inst.Ref, "target", name, "panel", panel)
	if opener, ok := c.tabsOf(c.terminal(), false); ok && panel != "" {
		if err := opener.FocusPanel(ctx, inst.Ref, panel); err != nil {
			return revier.TargetRef{}, fmt.Errorf("%s: focus panel %s of %s: %w", c.View.Name(), panel, name, err)
		}
	}
	if _, ok := c.raiser(inst.Ref); ok {
		return titled(inst), nil
	}
	if !c.bridged(inst) {
		return revier.TargetRef{}, nil
	}
	return c.placeShown(ctx, inst.Ref, name, place), nil
}

// placeShown waits for the OS window a view opened again over the live instance
// ref, puts it where place says, and returns it: zero when the window host
// never lists it. A window the host never lists within PlaceWait logs a WARN
// "raise: the window host never listed the new window" with ref and target: it
// is not placed and not raised.
func (c *Core) placeShown(ctx context.Context, ref revier.TargetRef, name revier.TargetName, place string) revier.TargetRef {
	osw, ok := c.windowOfNew(ctx, ref)
	if !ok {
		slog.Warn("raise: the window host never listed the new window", "ref", ref, "target", name)
		return osw
	}
	if placer, can := c.Window.(revier.WindowPlacer); can && place != "" {
		c.placeOn(ctx, placer, osw, place)
	}
	return osw
}

// placeOf is where the project's target name puts a window it starts, and ""
// when it names no place or does not resolve.
func (c *Core) placeOf(p Project, name revier.TargetName) string {
	i, ok := p.index(name)
	if !ok {
		return ""
	}
	_, real, _, err := c.resolveAt(p, i)
	if err != nil {
		return ""
	}
	return real.Place
}
