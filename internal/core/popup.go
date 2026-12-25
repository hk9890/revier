package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// PopupClass is the class the popup's terminal is launched with. A press
// finds the popup already open by it, and a compositor rule can name it.
const PopupClass = "revier-popup"

// PopupEnv is the variable the popup's terminal starts the surface with, so
// the surface knows it is the popup and hides on Esc instead of exiting. A
// surface started in any other terminal has none.
const PopupEnv = "REVIER_POPUP"

// PopupAgentEnv is the variable the popup's terminal starts the surface with
// when the press that launched it picked an agent (PopupPick.Agent). It is
// set only then; the project a pick names goes in PopupEnv.
const PopupAgentEnv = "REVIER_POPUP_AGENT"

// PopupPick is what a press opens the popup on, beyond the key's own press:
// one agent, by the session its harness names its conversation or by its
// address, or one project. The zero pick is the key's own press. A caller
// such as a link in an agent's status line names the agent it stands for,
// which the focused window does not say.
type PopupPick struct {
	Agent   string             // a session id, or <project>:<target>:<panel>
	Project revier.ProjectName // a project, for the project list
}

// IsZero reports the key's own press, which picks nothing.
func (p PopupPick) IsZero() bool { return p == PopupPick{} }

// maxSessionLen bounds a session id a pick names. The id is opaque, so no
// harness's form is checked, but one this long is no id.
const maxSessionLen = 256

// CheckPick refuses a pick that can name nothing, before any window opens:
// an unknown project, an address whose project or target the files do not
// declare, or a session id with a character no harness's id has. Whether an
// agent holds the session or the address is the surface's to find, on its
// own survey. projects are the files' projects.
func CheckPick(projects []Project, pick PopupPick) error {
	switch {
	case pick.Agent != "" && pick.Project != "":
		return errors.New("a pick is an agent or a project, not both")
	case pick.Project != "":
		if _, ok := ProjectNamed(projects, pick.Project); !ok {
			return fmt.Errorf("no project named %q", pick.Project)
		}
		return nil
	case pick.Agent == "":
		return nil
	}
	if strings.IndexFunc(pick.Agent, unicode.IsControl) >= 0 {
		return fmt.Errorf("%q holds a control character", pick.Agent)
	}
	name, addr, isAddress := strings.Cut(pick.Agent, ":")
	if !isAddress {
		return checkSession(pick.Agent)
	}
	p, ok := ProjectNamed(projects, revier.ProjectName(name))
	if !ok {
		return fmt.Errorf("%s: no project named %q", pick.Agent, name)
	}
	a, err := parseAddress(p, addr)
	if err != nil {
		return err
	}
	if !a.byPanel || a.panel == "" {
		return fmt.Errorf("%s names no panel: an agent's address is <project>:<target>:<panel>", pick.Agent)
	}
	return nil
}

// checkSession refuses a session id with a character outside letters,
// digits, '.', '_' and '-', or past maxSessionLen: every harness's id is of
// those, and the id travels in a link a click opens.
func checkSession(id string) error {
	if len(id) > maxSessionLen {
		return fmt.Errorf("session id of %d characters is too long", len(id))
	}
	if strings.IndexFunc(id, notInSession) >= 0 {
		return fmt.Errorf("%q is neither an agent's address nor a session id", id)
	}
	return nil
}

// notInSession reports a rune no session id holds.
func notInSession(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
		return false
	}
	return true
}

// PickProject is the project a pick opens the surface on: the one it names,
// or the one its agent's address names. A session names none.
func (p PopupPick) PickProject() revier.ProjectName {
	if p.Project != "" {
		return p.Project
	}
	name, _, isAddress := strings.Cut(p.Agent, ":")
	if !isAddress {
		return ""
	}
	return revier.ProjectName(name)
}

// Picks reports whether the pick names agent a of project: the session the
// agent holds, or its address. An agent no target holds has no address, and
// only its session names it.
func (p PopupPick) Picks(project revier.ProjectName, a revier.AgentView) bool {
	if p.Agent == "" {
		return false
	}
	if a.State.Session != "" && string(a.State.Session) == p.Agent {
		return true
	}
	return a.Target != "" && Address(project, a.Target, a.Panel) == p.Agent
}

// PopupSurface is the surface of the open popup, as a press reaches it from
// another process.
type PopupSurface interface {
	// Tell hands the surface one message, and fails when no surface takes it.
	Tell(ctx context.Context, msg PopupMessage) error
	// Listening fails when no surface would take a message now.
	Listening(ctx context.Context) error
}

// PopupMessage is what a press tells the open popup: a PopupSwitch, a
// PopupPick, a PopupFocused or a PopupGo.
type PopupMessage interface{ popupMessage() }

// PopupSwitch tells the popup to switch its list.
type PopupSwitch struct{}

// PopupFocused tells the hidden popup the project of the window the key that
// raises it was pressed over, before the raise.
type PopupFocused struct{ Project revier.ProjectName }

// PopupGo tells the popup to run a target for the row under its cursor.
type PopupGo struct{ Target revier.TargetName }

func (PopupSwitch) popupMessage()  {}
func (PopupPick) popupMessage()    {}
func (PopupFocused) popupMessage() {}
func (PopupGo) popupMessage()      {}

// ErrNoPopupHost means the window host cannot do what the popup needs: list
// windows, launch one, and measure and place it. It is a normal outcome on a
// machine without one, and the caller names the tools that are missing.
var ErrNoPopupHost = errors.New("no window host that can place the popup")

const (
	// popupPoll is how often the popup's launch asks for its window. Faster
	// than BindPoll, because the wait is between a keypress and a window that
	// moves into place as soon as it is found.
	popupPoll = 20 * time.Millisecond
	// popupListenWait is how long a launch waits for its surface to listen. A
	// surface that found no runtime directory never does.
	popupListenWait = 3 * time.Second
)

// PopupHoldWait is how long a press waits for the one before it. A launch whose
// window never comes takes BindWait to give up, and the key must not be dead
// that long: past this wait the press runs beside it. A variable so a test does
// not wait it out.
var PopupHoldWait = 5 * time.Second

// Popup switches the list of the popup when the popup is the focused window:
// the second press of the key. Otherwise it raises the
// popup when it is open, or launches what argv returns, which must start a
// terminal of class PopupClass running the surface, then raises the new
// window and places it. A revier the user runs in a terminal of their
// own is no popup: the key raises or opens the popup over it. The size is
// decided before the launch, so a launch places the window once and never
// measures it to place it again. Where the window host's rules for the popup
// are current, they placed it before its first frame, by the monitor it
// opened on, and the launch does not place it. The raise of a hidden popup
// places it again when the workarea's size changed. argv is a function,
// asked only for a launch: what it carries - the project the surface opens
// on - costs a listing the raise must not pay. While a curtain is open the
// press shows it again. It does nothing else.
//
// One press runs at a time. A press that comes while another launches or raises
// the popup waits, and then finds that popup on the screen: without the wait
// two quick presses launch two popups, or both raise it and none switches. Two
// popups share one socket, so a switch reaches the wrong one, and Esc in one
// can hide the other.
func (c *Core) Popup(ctx context.Context, argv func(context.Context) []string) (revier.TargetRef, error) {
	return c.PopupOn(ctx, PopupPick{}, nil, argv)
}

// PopupOn is Popup for a press that picks an agent or a project. The pick
// replaces the switch: a press that picks over the focused popup raises it as
// any other does. An open popup is told the pick over its socket before the
// raise, so the surface has it at the focus. A launch carries it
// in what argv returns, which the caller builds from the same pick. While a
// curtain is open the pick is dropped with the press. A pick no surface took
// fails the press once the raise is done: the popup is up, and the caller
// learns that it shows what it showed.
//
// A press that picks nothing and raises the hidden popup tells it the
// project of the window the key was pressed over (PopupFocused), the one of
// projects whose targets match that window, else the one whose binding or
// attachment holds it, so the raise opens on it as a launch does. The window is in the listing the press made already, so the
// raise pays for no other.
func (c *Core) PopupOn(ctx context.Context, pick PopupPick, projects []Project, argv func(context.Context) []string) (revier.TargetRef, error) {
	if c.Window == nil {
		return revier.TargetRef{}, ErrNoPopupHost
	}
	area, ok := c.Window.(revier.WorkareaReader)
	if _, placer := c.Window.(revier.WindowPlacer); !ok || !placer {
		return revier.TargetRef{}, fmt.Errorf("%s: %w", c.Window.Name(), ErrNoPopupHost)
	}
	if c.Ledger != nil {
		release, err := c.holdPopup(ctx)
		if err != nil {
			return revier.TargetRef{}, err
		}
		defer release()
	}
	before, err := c.Window.Instances(ctx)
	if err != nil {
		return revier.TargetRef{}, err
	}
	// While a run shows its curtain the surface takes no key, and the press
	// brings back a curtain Esc hid.
	if curtains := curtainWindows(before); len(curtains) > 0 {
		main := curtains[len(curtains)-1].Ref
		// Logs "popup: show the curtain" with ref, the main curtain, and
		// curtains, their count: the press shows the curtain and raises no
		// popup.
		slog.Info("popup: show the curtain", "ref", main, "curtains", len(curtains))
		return main, c.ShowCurtains(ctx)
	}
	workarea := c.readWorkarea(ctx, area, before)
	// The window the key was pressed over decides a switch, and is in a
	// launch's line by its id alone, as its title is the user's: a launch with
	// no window focused is what a popup that went away while it had the focus
	// leaves behind.
	over, err := c.Window.Focused(ctx)
	if err != nil {
		// Logs "popup: focused window" at Warn with err. The press goes on
		// with no window over it, so it switches nothing.
		slog.Warn("popup: focused window", "err", err)
	}
	if pick.IsZero() && c.switchPopup(ctx, before, over) {
		// Logs "popup: switch" with ref, the popup the key was pressed over.
		slog.Info("popup: switch", "ref", over)
		return over, nil
	}
	if w, ok := popupWindow(before); ok {
		focused := c.raisedOver(projects, pick, before, over, w)
		// Logs "popup: raise" with ref, minimized and project: the press
		// raises the open popup. minimized is true after a hide by Esc or a
		// go too, as gnome's Hide minimizes the window. project is the one
		// the popup is told to open on, of the window the key was pressed
		// over, and empty when it is told none.
		slog.Info("popup: raise", "ref", w.Ref, "minimized", w.Minimized, "project", focused)
		picked := c.pickPopup(ctx, pick)
		c.tellFocused(ctx, focused)
		// Before the focus, so the window does not move on the screen.
		c.placeAgain(ctx, w, workarea)
		// The surface reads it at the focus the raise gives it, so it is on
		// record first. A key typed in at the raise costs
		// two kitty round trips, and a look after the blur leaves a gap.
		marked := c.Ledger != nil && w.Minimized
		if marked {
			if err := c.Ledger.MarkPopupHidden(); err != nil {
				// Logs "popup: mark the raise" at Warn with err. The raise
				// goes on.
				slog.Warn("popup: mark the raise", "err", err)
			}
		}
		err := c.Window.Focus(ctx, w.Ref)
		if err != nil && marked {
			// No focus comes to take it, and a later one must not.
			c.Ledger.TakePopupHidden()
		}
		return w.Ref, errors.Join(err, picked)
	}
	// A mark left by a popup that went away is no raise of the new one.
	c.TakePopupHidden()
	size, err := area.WorkareaSize(ctx)
	if err != nil {
		return revier.TargetRef{}, fmt.Errorf("%s: workarea: %w", c.Window.Name(), err)
	}
	placedByRules := c.readPopupRules(ctx)
	if _, err := c.Window.Open(ctx, revier.Realization{
		Launch: argv(ctx),
		Match:  revier.Match{Class: "^" + PopupClass + "$"},
	}); err != nil {
		return revier.TargetRef{}, err
	}
	w, _, err := c.awaitNew(ctx, before, BindWait, popupPoll, func(fresh []revier.Instance) (revier.Instance, bool, bool) {
		w, ok := popupWindow(fresh)
		return w, ok, false
	})
	if errors.Is(err, errNoNewWindow) {
		return revier.TargetRef{}, fmt.Errorf("popup: no window of class %s appeared in %s", PopupClass, BindWait)
	}
	if err != nil {
		return revier.TargetRef{}, err
	}
	ref := w.Ref
	geometry := popupGeometry(size.Width)
	byRules := placedByRules()
	// Logs "popup: launched" with ref, over, workarea_width, place and
	// by_rules. place is the geometry revier puts the window at when by_rules
	// is false; by_rules true is a window the rules placed.
	slog.Info("popup: launched", "ref", ref, "over", over.ID, "workarea_width", size.Width, "place", geometry, "by_rules", byRules)
	// The raise goes first, so the keyboard reaches the window before it moves.
	if err := c.Window.Focus(ctx, ref); err != nil {
		return ref, err
	}
	if !byRules {
		c.place(ctx, revier.Realization{Place: geometry}, ref)
	}
	if size := c.popupWorkarea(ctx, area, w); size != (revier.Size{}) {
		c.keepPopupArea(ref, size)
	}
	c.awaitListening(ctx)
	return ref, nil
}

// holdPopup takes the popup's press lock, and waits PopupHoldWait at most for
// the press that holds it.
func (c *Core) holdPopup(ctx context.Context) (release func(), err error) {
	waiting, cancel := context.WithTimeout(ctx, PopupHoldWait)
	defer cancel()
	release, err = c.Ledger.HoldPopup(waiting)
	if err != nil && ctx.Err() == nil {
		// Logs "popup: press beside another" at Warn with err: the press
		// before this one still held the lock after PopupHoldWait.
		slog.Warn("popup: press beside another", "err", err)
		return func() {}, nil
	}
	return release, err
}

// awaitListening waits for the surface of a popup just launched to listen, so
// that the press that waits for this one can tell it a switch or a pick.
func (c *Core) awaitListening(ctx context.Context) {
	if c.PopupSurface == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, popupListenWait)
	defer cancel()
	for c.PopupSurface.Listening(ctx) != nil {
		select {
		case <-ctx.Done():
			return
		case <-time.After(popupPoll):
		}
	}
}

// popupWorkarea is the size of the workarea of the monitor the popup's window
// w is on, zero where it cannot be read or no ledger would keep it.
func (c *Core) popupWorkarea(ctx context.Context, area revier.WorkareaReader, w revier.Instance) revier.Size {
	if c.Ledger == nil {
		return revier.Size{}
	}
	size, err := area.MonitorWorkarea(ctx, w.Monitor)
	if err != nil {
		// Logs "popup: workarea" at Warn with err and monitor, at a launch or
		// the raise of a hidden popup. The press goes on: a launch puts no
		// size on record, and a raise leaves the popup where it is.
		slog.Warn("popup: workarea", "err", err, "monitor", w.Monitor)
		return revier.Size{}
	}
	return size
}

// readWorkarea starts popupWorkarea where the press raises a hidden popup, and returns the wait for the answer: it runs beside the
// press's other questions, so the raise waits for the slower of the two. Any
// other press reads nothing, and its answer is the zero size, as one of a read
// that fails is.
func (c *Core) readWorkarea(ctx context.Context, area revier.WorkareaReader, windows []revier.Instance) func() revier.Size {
	w, ok := popupWindow(windows)
	if !ok || !w.Minimized {
		return func() revier.Size { return revier.Size{} }
	}
	answer := make(chan revier.Size, 1)
	go func() { answer <- c.popupWorkarea(ctx, area, w) }()
	return func() revier.Size { return <-answer }
}

// placeAgain places the hidden popup w where the workarea of its monitor has
// another size than the one it was placed for: the window host's rules place a
// window only as it opens. With the same size it does nothing, so a popup the
// user moved stays there. The size can have changed while the popup was on the
// screen, and the next raise still places it, once. A popup with no size on
// record gets one, and is not moved.
func (c *Core) placeAgain(ctx context.Context, w revier.Instance, workarea func() revier.Size) {
	size := workarea()
	if size == (revier.Size{}) {
		return
	}
	kept := c.state().Popup
	if kept == nil || kept.Window != w.Ref.ID {
		c.keepPopupArea(w.Ref, size)
		return
	}
	if kept.Workarea == size {
		return
	}
	geometry := c.popupPlace(ctx, size.Width)
	var err error
	if geometry != "" {
		err = c.Window.(revier.WindowPlacer).Place(ctx, w.Ref, strings.Fields(geometry))
	}
	// Logs "popup: place again" with ref, workarea_width, workarea_height and
	// place, the geometry the popup gets on a workarea of another size than it
	// was placed for, empty where a rule of the user's that revier cannot read
	// decides it and revier moves nothing; at Warn with err when the window
	// host refused, and the next raise tries again.
	attrs := []any{"ref", w.Ref, "workarea_width", size.Width, "workarea_height", size.Height, "place", geometry}
	if err != nil {
		slog.Warn("popup: place again", append(attrs, "err", err)...)
		return
	}
	slog.Info("popup: place again", attrs...)
	c.keepPopupArea(w.Ref, size)
}

// popupPlace is where the popup goes on a workarea this wide: where the
// window host's rules would open it, and by popupGeometry where they cannot
// be read. It is empty where they leave that to the user.
func (c *Core) popupPlace(ctx context.Context, width int) string {
	if c.WindowRules == nil {
		return popupGeometry(width)
	}
	report, err := c.PopupRuleReport(ctx)
	if err != nil {
		// Logs "popup: window rules" at Warn with err, at a raise after the
		// workarea changed. The raise goes on, and revier places the popup
		// by popupGeometry.
		slog.Warn("popup: window rules", "err", err)
		return popupGeometry(width)
	}
	return report.placeOn(width)
}

// keepPopupArea puts the workarea the popup's window was placed for on
// record.
func (c *Core) keepPopupArea(ref revier.TargetRef, size revier.Size) {
	c.update(func(s *state.State) { s.Popup = &state.Popup{Window: ref.ID, Workarea: size} })
}

// readPopupRules starts the read of whether the window host's rules place
// the popup - PopupRuleReport.PlacesPopup - and returns the wait for
// the answer. The read runs while the terminal starts, off the key's path. A
// read that fails leaves the place to revier.
func (c *Core) readPopupRules(ctx context.Context) func() bool {
	if c.WindowRules == nil {
		return func() bool { return false }
	}
	answer := make(chan bool, 1)
	go func() {
		report, err := c.PopupRuleReport(ctx)
		if err != nil {
			// Logs "popup: window rules" at Warn with err, at a launch. The
			// launch goes on, and revier places the popup.
			slog.Warn("popup: window rules", "err", err)
		}
		answer <- err == nil && report.PlacesPopup()
	}()
	return func() bool { return <-answer }
}

// tellPopup hands the popup's surface msg, and reports whether it took it. It
// is the one place that decides what a popup that cannot be reached means,
// with no PopupSurface (ErrNoPopupSocket) and with one that fails alike: the
// message is lost, and it fails the press only where the popup alone can carry
// the message out, as a pick and a go. Any other message only betters a press
// that raises the popup anyway, and that press goes on.
//
// The log line is line with attrs. For a pick and a go it is written each
// time, with duration_ms, and at Error with err when the message was lost. For
// any other message it is a Warn with err when a PopupSurface failed, and not
// written with none wired, where nothing failed.
func (c *Core) tellPopup(ctx context.Context, msg PopupMessage, line string, attrs ...any) (told bool, err error) {
	start := time.Now()
	err = ErrNoPopupSocket
	if c.PopupSurface != nil {
		err = c.PopupSurface.Tell(ctx, msg)
	}
	switch msg.(type) {
	case PopupPick, PopupGo:
		logging.Op(line, start, err, attrs...)
		return err == nil, err
	}
	if err != nil && c.PopupSurface != nil {
		slog.Warn(line, append(attrs, "err", err)...)
	}
	return err == nil, nil
}

// pickPopup tells the open popup what the press picked, and is nil for the
// key's own press.
func (c *Core) pickPopup(ctx context.Context, pick PopupPick) error {
	if pick.IsZero() {
		return nil
	}
	// Logs "popup: pick" with agent and project, what the press picked, and
	// duration_ms; at Error with err when the open popup could not be told,
	// which the press then returns once the popup is raised.
	if _, err := c.tellPopup(ctx, pick, "popup: pick", "agent", pick.Agent, "project", pick.Project); err != nil {
		return fmt.Errorf("popup: the open popup was not told the pick: %w", err)
	}
	return nil
}

// raisedOver is the project the hidden popup w opens on at a raise: the one
// of the window over, the focused window, as windows lists it. It is empty
// for a press that picks, which opens on its pick, for a popup on the
// screen, whose cursor is the user's, and for a window that no project's
// target matches and no binding or attachment holds, where the popup shows
// what it showed.
func (c *Core) raisedOver(projects []Project, pick PopupPick, windows []revier.Instance, over revier.TargetRef, w revier.Instance) revier.ProjectName {
	if !pick.IsZero() || !w.Minimized || over.IsZero() {
		return ""
	}
	i := slices.IndexFunc(windows, func(w revier.Instance) bool { return w.Ref.ID == over.ID })
	if i < 0 || c.isPopup(windows[i]) {
		return ""
	}
	p, ok := c.projectOf(projects, windows[i])
	if !ok {
		p, _ = c.projectHolding(projects, windows[i].Ref)
	}
	return p.Name
}

// tellFocused tells the popup the project it opens on at the raise, when
// there is one. A popup not told stays on the row the hide left.
func (c *Core) tellFocused(ctx context.Context, project revier.ProjectName) {
	if project == "" {
		return
	}
	// Logs "popup: tell the focused project" at Warn with project and err,
	// when the popup could not be told: it opens on the row the hide left.
	_, _ = c.tellPopup(ctx, PopupFocused{Project: project}, "popup: tell the focused project", "project", project)
}

// isPopup reports whether inst is the popup's window, as the window host
// lists it.
func (c *Core) isPopup(inst revier.Instance) bool {
	return c.Window != nil && inst.Ref.Host == c.Window.Name() && inst.Class == PopupClass
}

// GoInPopup hands a target key the desktop took over the focused popup
// (ErrOverPopup) to the popup's surface, which runs the target for the row
// under its cursor, as the key does when the surface reads it. A popup with
// no surface that listens fails the press: no other project is the one the
// user looks at.
func (c *Core) GoInPopup(ctx context.Context, target revier.TargetName) error {
	// Logs "popup: go" with target and duration_ms; at Error with err when
	// the popup could not be told, which the press then returns.
	if _, err := c.tellPopup(ctx, PopupGo{Target: target}, "popup: go", "target", target); err != nil {
		return fmt.Errorf("popup: the focused popup was not told to go to %s: %w", target, err)
	}
	return nil
}

// ErrNoPopupSocket means nothing can tell the open popup a message.
var ErrNoPopupSocket = errors.New("no socket to the popup")

// switchPopup tells the popup to switch its list when it is the focused
// window, and reports whether it did. focused is the window host's focused
// window, zero for none, and windows its listing: the popup is found by its
// class alone, so no runtime is asked and the switch works under every
// runtime. A switch the popup does not take leaves the press what it was before
// the surface had a second list: the popup, raised.
func (c *Core) switchPopup(ctx context.Context, windows []revier.Instance, focused revier.TargetRef) bool {
	if focused.IsZero() {
		return false
	}
	if !slices.ContainsFunc(windows, func(w revier.Instance) bool { return w.Ref.ID == focused.ID && w.Class == PopupClass }) {
		return false
	}
	// Logs "popup: switch" at Warn with ref and err, when the popup could not
	// be told. Popup then raises the popup.
	told, _ := c.tellPopup(ctx, PopupSwitch{}, "popup: switch", "ref", focused)
	return told
}

// RaiseSelf brings the terminal this process runs in back to the front: its
// panel current, and its window raised, as a press on an agent brings that
// agent's. The surface calls it once a restore has ended, because each
// window the restore opened came up over it and hid the result. The terminal
// is the runtime's panel that c.Self names. A surface in a terminal no
// runtime here lists - or with no Self - is left where it is, and so is one
// whose window the window host cannot pair with it: raising a guess would
// raise somebody else's window. The popup is raised by RaisePopup instead.
//
// The raise logs "surface raise" with ref, the terminal, panel, the panel
// it makes current, and duration_ms; at Error with err when the raise
// failed. A runtime listing that failed writes the line at Error with err
// and duration_ms alone. A surface that no runtime here lists, or with no
// Self, writes no line. One whose window the view did not open and the window
// host cannot pair with it writes the line at Error, with err. A window the
// view opened that the host never lists writes the Warn of placeShown, then
// the line at Info: nothing is raised.
func (c *Core) RaiseSelf(ctx context.Context) error {
	if c.Self == nil || c.Runtime == nil {
		return nil
	}
	start := time.Now()
	snap, failed := c.listing(ctx)
	if err := failed[c.Runtime.Name()]; err != nil {
		logging.Op("surface raise", start, err)
		return err
	}
	for _, inst := range snap[c.Runtime.Name()] {
		for _, p := range inst.Panels {
			if c.Self(p) {
				err := c.focusPanel(ctx, snap, failed, inst.Ref, p.ID, "revier")
				logging.Op("surface raise", start, err, "ref", inst.Ref, "panel", p.ID)
				return err
			}
		}
	}
	return nil
}

// RaisePopup brings the popup back to the front once a restore has ended, as
// RaiseSelf does for any other surface, and over the window a go brought up
// after the user raised the popup again with its key. The popup is found by its class
// through the window host, as the press that raises it is: no runtime is
// asked, so it is raised under every runtime. It is
// ErrNoPopupHost with no window host.
func (c *Core) RaisePopup(ctx context.Context) error {
	if host, ok := c.View.(revier.PopupHost); ok {
		return host.RaisePopup(ctx)
	}
	if c.Window == nil {
		return ErrNoPopupHost
	}
	start := time.Now()
	windows, err := c.Window.Instances(ctx)
	if err == nil {
		w, ok := popupWindow(windows)
		if !ok {
			err = fmt.Errorf("popup: no window of class %s to raise", PopupClass)
		} else {
			err = c.Window.Focus(ctx, w.Ref)
		}
	}
	// Logs "surface raise" with popup true and duration_ms; at Error with err
	// when the window host could not list, no popup is open, or the raise
	// failed.
	logging.Op("surface raise", start, err, "popup", true)
	return err
}

// HidePopup takes the open popup off the screen and keeps it, for the next
// press to raise with everything it holds. It is
// ErrNoPopupHost where the window host cannot hide, and an error when no
// popup is open; the surface exits on either.
func (c *Core) HidePopup(ctx context.Context) error {
	if host, ok := c.View.(revier.PopupHost); ok {
		return host.HidePopup(ctx)
	}
	hider, ok := c.Window.(revier.Hider)
	if !ok {
		return ErrNoPopupHost
	}
	windows, err := c.Window.Instances(ctx)
	if err != nil {
		return err
	}
	w, ok := popupWindow(windows)
	if !ok {
		return fmt.Errorf("popup: no window of class %s to hide", PopupClass)
	}
	// Logs "popup: hide" with ref: Esc, or a go, hides the popup.
	slog.Info("popup: hide", "ref", w.Ref)
	return hider.Hide(ctx, w.Ref)
}

// PopupHidden reports whether the popup is off the screen now.
func (c *Core) PopupHidden(ctx context.Context) (bool, error) {
	if c.Window == nil {
		return false, ErrNoPopupHost
	}
	windows, err := c.Window.Instances(ctx)
	if err != nil {
		return false, err
	}
	return Report{Windows: windows}.PopupMinimized(), nil
}

// TakePopupHidden reports whether the press that raised the popup found it
// minimized, and takes it off the record: the surface asks at each focus, so
// the next focus, with no press, finds none.
func (c *Core) TakePopupHidden() bool {
	return c.Ledger != nil && c.Ledger.TakePopupHidden()
}

// PopupMinimized reports whether the survey listed the popup's window
// minimized: a popup without the focus finds the desktop's hide in it, and
// stops surveying.
func (r Report) PopupMinimized() bool {
	w, ok := popupWindow(r.Windows)
	return ok && w.Minimized
}

// popupWindow is the popup among the windows listed: the first of its class.
func popupWindow(windows []revier.Instance) (revier.Instance, bool) {
	for _, w := range windows {
		if w.Class == PopupClass {
			return w, true
		}
	}
	return revier.Instance{}, false
}

// popupTier is one size of the popup: the place it gets on a screen at
// least minWidth logical pixels wide.
type popupTier struct {
	minWidth int
	place    string
}

// popupTiers are the popup's sizes, widest screen first; the last holds on
// any screen. The height is always 100%. On a very wide screen the width is
// fixed, so that the popup stays one spot to read, and it holds the detail
// pane's 100 columns. On a 29 inch wide screen it is most of the screen, and
// on a laptop all of it.
//
// revier writes them as the window host's rules, which place the popup
// against its monitor before its first frame. Where
// those rules are not current, revier places the popup it launched by them
// itself, against the primary monitor's workarea, and it places the popup it
// raises after the workarea of the popup's monitor changed.
var popupTiers = []popupTier{
	{minWidth: 3400, place: "center top 1800 100%"},
	{minWidth: 2200, place: "center top 75% 100%"},
	{minWidth: 0, place: "left top 100% 100%"},
}

// popupGeometry is the place of the first tier the workarea is wide enough
// for. The last tier holds on any screen.
func popupGeometry(workareaWidth int) string {
	last := len(popupTiers) - 1
	for _, t := range popupTiers[:last] {
		if workareaWidth >= t.minWidth {
			return t.place
		}
	}
	return popupTiers[last].place
}
