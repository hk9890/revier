package revier

import (
	"context"
	"errors"
	"strings"
)

// Host provides instances of targets, as a compositor does its OS windows. The core
// asks a terminal, its Runtime and its View together, the same questions it
// asks a Host, which is why run-or-raise is one mechanism rather than two.
//
// An adapter holds no policy. Matching, template rendering, choosing between
// realizations, and toggle-back all live in the core, so two adapters cannot
// disagree about what a match means.
type Host interface {
	Name() string

	// Probe reports whether this host is usable in the current environment,
	// returning nil when it is. Selection depends on it being honest: an
	// adapter that probes successfully will be used.
	Probe(ctx context.Context) error

	// Instances lists everything this host currently holds.
	//
	// This is the hot path. The TUI calls it on every refresh, so an
	// implementation issues one bulk query - `kitten @ ls`, hc's
	// `terminal.list`, `wctl list --json` - never one call per project.
	Instances(ctx context.Context) ([]Instance, error)

	// Open creates an instance from an already-rendered realization.
	Open(ctx context.Context, r Realization) (TargetRef, error)

	Focus(ctx context.Context, ref TargetRef) error

	// Focused reports this host's current instance. It is authoritative only
	// for the host that owns OS focus, so the core prefers a
	// WindowController's answer when one is configured.
	Focused(ctx context.Context) (TargetRef, error)
}

// Runtime runs a terminal's programs: its instances, their panels, and the
// panels an AgentProbe reads. It is the only port whose instances carry
// panels. It starts and lists instances, opens tabs, and types into, reads
// and closes panels, and shows nothing: focusing an instance or a tab is the
// View's.
type Runtime interface {
	Name() string

	// Probe reports whether this runtime is usable in the current
	// environment, as Host.Probe does.
	Probe(ctx context.Context) error

	// Instances lists every instance the runtime runs, each with its panels.
	// It is the hot path, as Host.Instances is.
	Instances(ctx context.Context) ([]Instance, error)

	// Open starts an instance from an already-rendered realization.
	Open(ctx context.Context, r Realization) (TargetRef, error)

	// OpenTab opens a new tab of the instance, after the ones it holds, and
	// returns its first panel. It is how a target declared inside another is
	// reached. The tab runs r.Launch, or holds r.Panels with
	// every later panel split into the first, each panel started in its Dir,
	// and r.Launch in r.Dir. vars are set on every panel of the tab, so the
	// tab is found while any of them is open. An OpenTab that fails closes
	// what it opened, so no half-built tab runs an agent the core names as
	// not added. It is a tab target's tab, the agent tab
	// of `revier agent new` and a restore, and each tab after the
	// first of a target that lists its tabs.
	//
	// Which tab belongs to which target is the core's decision. The runtime
	// only sets vars on the panels it opens and reports them back in
	// Panel.Vars. The keyboard focus stays where it was: going to the tab is
	// the view's FocusPanel, and a tab a script opens is gone to by nobody.
	OpenTab(ctx context.Context, ref TargetRef, r Realization, vars map[string]string) (PanelID, error)

	// SendText types into a panel, which is how `revier agent prompt` and
	// `revier agent send-keys` reach an agent. It delivers text to the
	// panel's input as given, as if typed: no escape is interpreted and no
	// key is added, so a submit is a "\r" of its own. Whether a panel may be
	// typed into is the core's decision. ref names the instance holding the
	// panel, because on some runtimes a panel id means nothing without it: a
	// kitty window id is scoped to its kitty process.
	SendText(ctx context.Context, ref TargetRef, panel PanelID, text string) error

	// ReadPanel is what a panel shows, which is how a pane mirrors the agent
	// under its cursor and what `revier agent read --screen` prints: the
	// panel's screen as text, a line per row, with the colour and style of
	// each run as SGR sequences and nothing else of the terminal's.
	// scrollback asks for the lines above the screen too, and for the end of
	// them wherever the user scrolled to. A prompt reads the panel as well,
	// for text the user has not sent (Composer): it types nothing when that
	// read fails, and without the colours it finds none. Once it typed, it
	// reads the panel again and again until the text shows, needs no colours
	// for that, and takes a read that fails for a text not shown yet. What is drawn
	// is the surface's decision; the runtime hands it over as the terminal
	// holds it. A runtime that can tell a panel that is no longer open may
	// return an error that wraps ErrPanelGone for it; any other error stays a
	// failure.
	ReadPanel(ctx context.Context, ref TargetRef, panel PanelID, scrollback bool) (string, error)

	// ClosePanel closes one panel of an instance and leaves the rest, which
	// is how a shutdown of the agents alone ends an agent without its
	// workspace, and how a whole tab ends: the core closes each panel of the
	// tab, and the tab goes with the last of them. ref names the instance,
	// because a panel id can be one runtime process's.
	ClosePanel(ctx context.Context, ref TargetRef, panel PanelID) error
}

// PanelSplitter is an optional capability of a Runtime, detected by type
// assertion. A runtime that draws nothing gets a split from its view's own key
// as a window it does not run, so the core asks the runtime for the panel
// instead. A runtime that is its own view, as kitty, lists the split its own
// key makes, and needs none.
type PanelSplitter interface {
	// SplitPanel starts spec in its Dir as one more panel of the tab that
	// holds panel, after the panels that tab holds, with vars set on it, and
	// returns it. A panel the instance no longer holds is ErrPanelGone. A
	// SplitPanel that fails leaves the tab as it was. The focus stays where it
	// was, as OpenTab leaves it.
	SplitPanel(ctx context.Context, ref TargetRef, panel PanelID, spec PanelSpec, vars map[string]string) (PanelID, error)
}

// View shows a Runtime's instances: it focuses one and reports which one has
// the focus. Every call takes and returns the runtime's refs and panel ids, so
// no id of the view's own reaches the core. A runtime that
// draws its own instances, as kitty does, is its own view.
type View interface {
	Name() string

	// Probe reports whether this view is usable in the current environment,
	// as Host.Probe does.
	Probe(ctx context.Context) error

	// Capabilities says what the view's windows are.
	Capabilities() Capabilities

	// Focus makes the runtime instance ref names the view's current one.
	Focus(ctx context.Context, ref TargetRef) error

	// Focused reports the runtime instance the view shows current. It is
	// authoritative only for a view that owns OS focus, so the core prefers
	// a WindowController's answer when one is configured.
	Focused(ctx context.Context) (TargetRef, error)
}

// WindowController hosts foreign OS windows. It adds nothing to Host; the named
// type exists so the wiring states which role an adapter fills.
type WindowController interface {
	Host
}

// Capabilities describes what a view's windows are.
type Capabilities struct {
	// OSWindows reports that every instance the view shows is an OS window,
	// and that the view gives it the same title a WindowController reports
	// for it. The core then treats the two listings as one window seen from
	// two sides: it raises the OS window through the window host, which a
	// terminal on Wayland cannot do for itself, and it judges toggle-back for
	// a runtime target by OS focus. A multiplexer inside
	// a terminal cannot claim this.
	OSWindows bool
}

// Instance is one live thing a host holds: a kitty OS window, the hc
// terminals of one workspace, a Meld window. Panels is populated by runtime
// hosts only. Minimized is set only by a window host that can tell a
// minimized window apart; any other host leaves it false.
type Instance struct {
	Ref       TargetRef `json:"ref"`
	Title     string    `json:"title"`
	Class     string    `json:"class,omitempty"`
	PID       int       `json:"pid,omitempty"`
	Panels    []Panel   `json:"panels,omitempty"`
	Minimized bool      `json:"minimized,omitempty"`
	// Monitor is the index of the monitor a window is on.
	Monitor int `json:"monitor,omitempty"`
}

// TargetRef points at a live instance. Host names which host produced it, so
// the core routes Focus back without tracking the association separately.
type TargetRef struct {
	Host  string `json:"host"`
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
}

// IsZero reports whether the ref points at nothing.
func (r TargetRef) IsZero() bool { return r.Host == "" && r.ID == "" }

// away starts the id of an instance that runs on another machine, before the
// machine's name: "@box/<id there>". No runtime's own id starts so.
const away = "@"

// OnMachine is the ref as the desktop of another machine knows it, where a
// window shows the instance: machine is what that desktop calls this one.
func (r TargetRef) OnMachine(machine string) TargetRef {
	r.ID = away + machine + "/" + r.ID
	return r
}

// Machine is the machine an OnMachine ref names, and the ref there. It is ""
// for an instance of this machine.
func (r TargetRef) Machine() (machine string, there TargetRef) {
	rest, ok := strings.CutPrefix(r.ID, away)
	if !ok {
		return "", r
	}
	machine, r.ID, _ = strings.Cut(rest, "/")
	return machine, r
}

// ErrNoRevier is a machine that answers and has no revier to run: what a call
// to another machine wraps where the shell there could not find it.
var ErrNoRevier = errors.New("no revier there")

// WindowPlacer is an optional capability, detected by type assertion. A host
// that implements it can position a window it did not open, which is how a
// launched workspace lands where the user expects rather than where the
// compositor put it. A host that does not implement it
// ignores every declared placement.
//
// Geometry is four tokens - x, y, width, height - in the host's own
// vocabulary of pixels and workarea-relative words.
type WindowPlacer interface {
	Place(ctx context.Context, ref TargetRef, geometry []string) error
}

// WorkareaReader is an optional capability, detected by type assertion. A
// host that implements it reports the size of the usable area of the primary
// monitor, which is how the popup decides before its launch whether a centred
// window is wide enough for the detail pane, and that of one monitor, which is
// how a raise knows that the popup's changed since it was placed.
type WorkareaReader interface {
	WorkareaSize(ctx context.Context) (Size, error)
	MonitorWorkarea(ctx context.Context, monitor int) (Size, error)
}

// Size is a width and a height in pixels.
type Size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// ErrPanelGone means the panel ReadPanel was asked for is no longer open: a
// normal outcome when a read crosses the panel's close, which the mirror
// logs once per panel as INFO and not as a failure.
var ErrPanelGone = errors.New("the panel is not open")

// PanelFocuser is an optional capability of a View, detected by type
// assertion. A view that implements it can make one panel of an instance
// current and say which one is, which is how a press reaches a tab. A view
// that does not leaves the tab where it is, and a second press on a tab does
// not go home.
type PanelFocuser interface {
	// FocusPanel makes the panel current inside its instance, switching tab
	// when it has to. Raising the OS window is not part of it.
	FocusPanel(ctx context.Context, ref TargetRef, panel PanelID) error

	// FocusedPanel reports the panel that is current inside the instance.
	FocusedPanel(ctx context.Context, ref TargetRef) (PanelID, error)
}

// TabFocuser is an optional capability of a View, detected by type
// assertion. FocusTab makes current the tab that holds the panel, on the
// panel that was current in that tab, so a press that returns to a tab lands
// where the person left it. Raising the OS window is not part of it. A view
// without it lands such a press on the panel it is given, through
// PanelFocuser.
type TabFocuser interface {
	FocusTab(ctx context.Context, ref TargetRef, panel PanelID) error
}

// PanelFinder is an optional capability of a View, detected by type
// assertion. FindPanel reports which of the instances the runtime just listed
// holds a panel id as the calling process names it, and the runtime's id of
// that panel, or a zero ref when none does. It exists because the id a
// terminal key passes is the view's: a kitty window id is one kitty
// process's, and means a window of the kitty the key was pressed in, which
// only the view can tell from the environment it started the command with;
// under hc that window attaches a terminal, whose address is the panel. It is
// handed the runtime's listing rather than taking its own, so a key press lists
// the runtime once. A view whose ids are the runtime's, and unique, needs no
// finder.
//
// An id that is no window of the view's, as a runtime's own id a script
// passes or one a command outside the view passes, is no failure: FindPanel
// returns an error that wraps ErrNoViewPanel, and the core looks the id up
// among the runtime's panels, as it does with no finder.
type PanelFinder interface {
	FindPanel(ctx context.Context, instances []Instance, panel PanelID) (TargetRef, PanelID, error)
}

// ErrNoViewPanel means the panel id FindPanel was handed names no window of
// the view's, so it is the runtime's to look up.
var ErrNoViewPanel = errors.New("no window of the view has this id")

// Shower is an optional capability of a View, detected by type assertion. A
// view that implements it draws a runtime's instances in windows it opens
// itself, which the runtime outlives: kitty over hc. Its
// windows are opened from the runtime's listing, not by the runtime's Open.
// A view that is the runtime, as kitty over kitty, has a window for every
// instance it lists, and needs none.
type Shower interface {
	// Show draws the instance in the view: a window for it, a tab for each
	// of its tabs, a pane for each panel, in the runtime's order. A panel
	// shown already stays as it is, and only what is missing is added, so a
	// view closed by hand opens again over the live panels and starts
	// nothing. Without open, only a window that shows
	// the instance already gets what is missing, and none is opened. opened
	// says no window showed the instance and one does now: a new one, which
	// the window host lists only after a wait, or one that was left with the
	// view's own windows alone.
	Show(ctx context.Context, inst Instance, open bool) (opened bool, err error)
}

// FocusRecaller is an optional capability of a View, detected by type
// assertion. LastFocused reports the panels of an instance that held the
// focus in the view's windows, the most recent first, also after the windows
// that showed them closed. A view that draws a runtime it outlives, as a
// Shower does, opens a window again over a live instance, and the core makes
// current there the panel the person left it on. A view that does not know
// reports none.
type FocusRecaller interface {
	LastFocused(ctx context.Context, ref TargetRef) []PanelID
}

// InstanceRecaller is an optional capability of a View, detected by type
// assertion. LastFocusedInstance reports the runtime instance whose window
// had the keyboard last among the view's windows, also while a window of
// another program has it now, as a browser does. It is a zero ref when the
// view cannot tell: none of its windows had the keyboard, or more than one of
// the terminal processes it draws in says one of its own did, and their
// order is unknown. A view without it leaves the core to the project revier
// acted on last.
type InstanceRecaller interface {
	LastFocusedInstance(ctx context.Context) (TargetRef, error)
}

// RecordKeeper is an optional capability of a View, detected by type
// assertion. A view that keeps the status records of the programs it shows
// (ProgramStatus) drops one the person has seen, as kitty drops a done record
// once its window gets the focus, while a runtime that draws nothing keeps
// every record as it was sent. KeptRecords is what the view still keeps, so
// the core can tell a finished agent that was seen from one that was not. A
// view that is the runtime needs none: its panels carry what it keeps.
type RecordKeeper interface {
	// KeptRecords lists every runtime panel a window of the view shows and
	// keeps records for, one entry per window, at a cost that does not grow
	// with the panels. A panel no window shows, one of a view too old to keep
	// records, and one whose window does not receive the panel's records, or
	// only just started to, has no entry: nothing says whether it was seen.
	KeptRecords(ctx context.Context) ([]KeptRecords, error)
}

// KeptRecords is the records one window of a view keeps of the runtime panel
// it shows, empty when it keeps none of them any more.
type KeptRecords struct {
	Ref     TargetRef
	Panel   PanelID
	Records []ProgramStatus
}

// BesideOpener is an optional capability of a View, detected by type
// assertion. OpenBeside opens a tab of the view's own beside the window
// panel, a view's id that no runtime instance holds, running spec, which is
// how a terminal key pressed outside a workspace gives a plain tab under a
// runtime that is not the view: such a tab is in no instance, so no survey
// lists it. Without it the key does what the runtime's
// tab outside a workspace does.
type BesideOpener interface {
	OpenBeside(ctx context.Context, panel PanelID, spec PanelSpec) error
}

// TabRestCloser is an optional capability of a View, detected by type
// assertion. A tab of the view can hold windows of the view's own beside the
// runtime's panels, as a split the person opened with the terminal's own key.
// The runtime ends its panels and cannot reach those, so the close of a tab
// reads them before it and closes them after it.
type TabRestCloser interface {
	// TabRest is the view's id of the tab that holds the view's window panel,
	// when a window there shows no runtime panel; "" when none does, and for
	// an id that is no window of the view's.
	TabRest(ctx context.Context, panel PanelID) (tab string, err error)
	// CloseTabRest closes that tab as the terminal's own key does, which asks
	// first where the person set it to. It does nothing when the tab is gone.
	CloseTabRest(ctx context.Context, tab string) error
}

// Raiser is an optional capability of a View, detected by type assertion. A
// view whose OS windows no window host of this machine lists, as one that draws
// on another machine's desktop, raises them itself. Raise brings the window
// that shows the instance to the front; it waits for one that Show just opened.
// It is apart from Focus, since a restore focuses each window it opens and
// raises the last alone. ref carries the instance's title.
type Raiser interface {
	Raise(ctx context.Context, ref TargetRef) error
}

// AwayFinder finds the windows on this desktop that show a project of another
// machine, whatever runtime and view this machine's own projects use: another
// revier than theirs opened them. Every ref names its machine
// (TargetRef.Machine).
type AwayFinder interface {
	// AwayFocused is the instance of the window with the keyboard, and of the
	// one of the terminal's windows that had it last; each zero for a window
	// that shows a project of this machine, or none.
	AwayFocused(ctx context.Context) (now, last TargetRef, err error)
	// AwayPanel is the instance and the panel behind the window whose id a key
	// passes, zero for any other window. What stands over such a window is part
	// of it.
	AwayPanel(ctx context.Context, panel PanelID) (TargetRef, PanelID, error)
}

// PopupHost is an optional capability of a View, detected by type assertion. A
// view that draws on another machine's desktop can be in the popup of that
// desktop, whose window only that desktop hides and raises.
type PopupHost interface {
	HidePopup(ctx context.Context) error
	RaisePopup(ctx context.Context) error
}

// PanelHider is an optional capability of a View, detected by type assertion.
// The runtime can take a while to end a program, and a window of the view goes
// with its program, so the close of a tab hides the tab's panels first.
type PanelHider interface {
	// HidePanels closes the view's windows that show these panels of the
	// instance, and a tab left with none goes with them. It ends no program: a
	// panel that still runs is drawn again by the next Show. A panel no window
	// shows is hidden already.
	HidePanels(ctx context.Context, ref TargetRef, panels []PanelID) error
}

// Closer is an optional capability of a Host or a Runtime, detected by type
// assertion. A host that implements it can close an instance it holds: a
// runtime's is how a shutdown or a project's close ends a workspace, and a
// window host's is how the close of a window's own row ends that window. A
// host that does not leaves its instances open, and the close names them.
//
// A close is the polite one the tool offers: an application may keep its
// window open to ask about unsaved work. Whether it is gone is read from the
// next listing, not from Close.
type Closer interface {
	Close(ctx context.Context, ref TargetRef) error
}

// Hider is an optional capability of a WindowController, detected by type
// assertion. Hide takes a window off the screen without closing it, and
// Focus brings it back as it was. It is how the popup leaves on Esc and is
// raised again by the next press with its state and its surveys in hand,
// instead of being started over. Where the host cannot
// hide, the popup exits.
type Hider interface {
	Hide(ctx context.Context, ref TargetRef) error
}

// Monitor is one monitor of the window host.
type Monitor struct {
	Index   int  `json:"index"`
	Primary bool `json:"primary"`
}

// Coverer is an optional capability of a WindowController, detected by type
// assertion. It is how a full shutdown or a restore from the popup shows its
// progress on a curtain that covers every monitor, over the windows the run
// opens and closes. Where the host cannot cover, the run
// goes on with no curtain.
type Coverer interface {
	// Monitors lists the monitors.
	Monitors(ctx context.Context) ([]Monitor, error)
	// Cover moves the window to the monitor and makes it cover that monitor
	// over every other window, on every workspace: fullscreen, above,
	// sticky. Not maximized: a maximized window is under a fullscreen one.
	Cover(ctx context.Context, ref TargetRef, monitor int) error
	// Above keeps the window over every other window, or lets other windows
	// over it again.
	Above(ctx context.Context, ref TargetRef, on bool) error
}

// Attacher is an optional capability of a Runtime, detected by type
// assertion. A runtime that implements it can put the calling terminal onto
// one of its instances, which is how `revier open --attach` ends: an hc
// terminal is attached to. A runtime whose instances are OS windows of their
// own has nothing to attach to, and does not implement it.
//
// AttachCommand returns the argv that does it, for the caller to exec in the
// terminal it holds; the runtime never takes over a terminal itself.
type Attacher interface {
	AttachCommand(ref TargetRef) ([]string, error)
}
