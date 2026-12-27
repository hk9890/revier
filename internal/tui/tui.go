// Package tui is the one surface: every project with its agent state, sorted
// so the ones needing attention come first, and beside it a pane with the
// project's targets and agents, and the terminal of one of
// its agents, mirrored. Tab moves the cursor between the projects and the
// agents, and alt+t to the targets. Enter activates. It is the picker and the
// monitor at once. The key that opens it puts a
// second list in the first one's place: every agent of every project, with
// the terminal of the one under the cursor mirrored beside it as the project
// pane mirrors it.
//
// The dialogs are here too, the config screen among them: each is a struct
// that implements the screen interface (screen.go) and stands over the
// surface in the list's place. So is the curtain's screen, a model of its own
// that NewCurtain builds: it runs in a window of its own on each monitor while
// a full shutdown or a restore from the popup runs.
//
// Every project, target and agent it draws comes from core.Survey,
// refreshed on a timer that never overlaps itself and that slows down while the
// terminal has no focus, and every action goes through the same core paths the
// CLI commands use. The three reads outside that path are core.Details, when an
// agent spoke last and what it said, which the surface asks for on its own and
// no survey carries, core.Screen, the mirror's, and the [[status]] commands,
// which it runs on a timer of their own.
//
// It is also where a window that opens after its launch's wait is bound to its
// target, because it is the one long-lived process: successive surveys are
// diffed, and the new window is claimed within two refresh intervals. State is
// re-read on every refresh, because the launch that starts the clock is written
// by another process.
package tui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/popupswitch"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// focus is the section the cursor is in: the project list, or the target or
// agent rows of the pane beside it. The pane is the same content either way;
// focus decides what typing filters and what up, down and Enter act on
// (sections.go).
type focus int

const (
	focusList focus = iota
	focusTargets
	focusAgents
)

// hasRows reports a screen whose body is list rows: what a click selects and
// the wheel moves through. Every other screen stands over the project list
// with text of its own, and a press must not reach a row nobody can see.
func (m Model) hasRows() bool {
	return m.screen == nil || m.shape().list != nil
}

// Model is the bubbletea model. Construct it with New.
type Model struct {
	core       *core.Core
	projects   []core.Project
	assistant  core.Project // the built-in project alt+a raises, kept over a reload; zero when the surface was given none
	stateRoot  string
	configRoot string           // where config.toml, tags.md and the project files are
	shared     []map[string]any // every [[target]] of config.toml, refused ones included, as the config screen edits them
	named      []map[string]any // every [[agent]] of config.toml, which no screen edits
	newFaults  newFaults        // why the config.toml that shared and named are of makes no new project
	usable     config.Inherited // shared and agents without the ones config.toml's rules refuse, as a project file gets them
	sched      schedule         // when the surface surveys next (schedule.go)
	status     statuses
	now        func() time.Time     // the clock the double-click window and a launch's claim are measured on; a test sets it
	closeWait  time.Duration        // how long a shutdown waits for what it closed to go; a test shortens it
	mirrorGap  time.Duration        // how often the mirror reads the panel with the focus; a test shortens it
	spinGap    time.Duration        // how long the spinner shows one frame; a test shortens it
	quits      bool                 // the user quit while a pause or a save runs: the surface goes once it has ended (quitOnceDone)
	theme      *theme.Theme         // the palette and glyphs, held by pointer as the large screens are
	profile    colorprofile.Profile // the colours the terminal shows, which the theme is drawn in
	frame      int                  // the spinner frame a working agent shows
	spinning   bool                 // whether a spin tick is out, so a survey starts no second one

	views    []revier.ProjectView                 // the ones that wait for the user first, then config order
	surveyed bool                                 // whether a survey has answered: the counts are real
	writes   int                                  // the times the projects changed, by a write of the surface or a read of the files: a read, or a survey, that began before the last one is out of date
	bound    map[revier.ProjectName]core.Bindings // where targets last landed, from state
	pending  *state.Launch                        // the launch still coming up, from state
	late     []state.Launch                       // the late launches still awaiting a window, from state
	// Two failures, because they end differently. err is what a key or an
	// activation ran into, and it stays until the next key: a refusal that
	// the next refresh wiped would be on screen for under a second.
	// surveyErr is the last refresh's, worded for the footer, and the next
	// refresh replaces it. A key press hides it, and it stays hidden while each
	// refresh fails in the same way.
	err         error
	errAt       time.Time // when err was set: the logs screen opens on the newest line this process wrote at or before it
	restoreErr  error     // what the last restore that did not go well said, which the next start dialog drops
	restoreRan  bool      // that restore started its walk
	errUnlogged bool      // err is an outcome the log has at INFO at most, which the logs screen does not show
	surveyErr   error
	surveyErrAt time.Time             // when the newest of the failures in surveyErr began: the logs screen opens on its line
	outages     map[string]hostOutage // the hosts that do not answer, each until it does
	focus       focus
	tcursor     int                // the target row the pane's cursor is on
	tlines      []int              // the pane line each target row is on, for the cursor and a click
	acursor     int                // the agent row the pane's cursor is on
	aorderAt    time.Time          // the moment the pane last ordered its agent rows at: a press acts on the rows as drawn, not as a cache gone cold since reorders them
	afilter     string             // the query over the agent rows
	ainput      textinput.Model    // the agent query, with its own cursor
	alines      []lineSpan         // the pane lines each agent row takes, for the cursor and a click
	afield      int                // the pane line the agent query is on, -1 with no Agents section
	actionsAt   int                // the agent list's pane line its Actions stand on, -1 with none
	copyAt      []copySpot         // the copy buttons of the agent list's pane
	tagspan     lineSpan           // the pane lines of the tags row while a click on it opens or closes it, empty otherwise
	tagsOpen    bool               // the tags row shows every tag, one to a line
	before      revier.ProjectName // the project the cursor was on when the query began, for when it is cleared
	confirm     revier.ProjectName // the project a delete is waiting on an answer for
	ctarget     revier.TargetName  // the target of confirm whose entry the delete removes, empty for the file
	screen      screen             // the dialog standing over the surface; nil is the surface itself, where it is nearly always
	width       int
	height      int

	// The project list. Cursor, paging and filtering are the component's;
	// the order of the rows a query leaves is ranked's, and what a row looks
	// like is the delegate's.
	plist        list.Model
	filter       string // the query, held here so a refresh can re-apply it
	keys         keyMap
	help         help.Model
	detail       viewport.Model
	detailRead   bool                              // the wheel scrolled the project pane: it stays where the user put it until the next key, or a click that moves its cursor
	detailMore   bool                              // the project pane holds more below than it shows, and its last line says so
	bodyUnder    string                            // the text under the rows (shape.under), with the blank line over it; "" for none
	bodyMore     bool                              // the text the reader scrolls in the rows' place holds more below than the body shows, and its last line says so
	shown        revier.ProjectName                // the project the pane holds, so a new one starts at its top
	tkeys        map[core.Chord]revier.TargetName  // press to target name, over every project
	unfolds      bool                              // the terminal reports key disambiguation, so a target key binds its chord as pressed
	consoleF     bool                              // the Linux console's start of F1 to F5 came, so the next press is the key's letter
	start        revier.ProjectName                // the project to open on, from the working directory
	placing      bool                              // the cursor was put on the starting project; the next body sync places the list around it
	popup        bool                              // the surface is the popup: Esc or the desktop hides it, and the next press raises it
	nextPress    func() (core.PopupMessage, error) // waits for the next press of a desktop key over the popup; nil for none
	machine      string                            // what this machine is called, "" with no list of machines
	others       bool                              // the list has another machine
	reach        Reach                             // shows another machine in this surface's place, nil for none
	leaves       func()                            // on another machine's desktop: the surface is about to end for its list of machines
	redial       string                            // the machine that the next raise tries again: its line was lost, or this desktop could not begin the visit
	pick         popupPick                         // what `revier popup` asked the popup to open on, until it shows it (popuppick.go)
	raisedOver   revier.ProjectName                // the project of the window the key that raises the hidden popup was pressed over, until the raise opens on it
	raiseWaits   revier.ProjectName                // the project a raise was pressed over that the files read before the hide do not name, until the files are read again
	raisedOn     revier.ProjectName                // the project the last raise opened on, listed whatever the filter says until a raise opens on another or the filter changes
	resized      resizedView                       // the list's view as a run of resizes began, and as the last one left it
	resizing     bool                              // the terminal took another size since the rows were drawn
	shifted      bool                              // a reload moved the cursor's row; the next body sync places the list around it if the row left the view
	endHung      func()                            // ends the host command of a step that hangs, as the second ctrl+c quits; nil to leave it
	curtain      curtainArgv                       // the launch of a curtain a full shutdown or a restore runs under; nil for none
	curtainLift  time.Duration                     // how long the curtains show a walk that went well; a test shortens it
	signHold     time.Duration                     // how long the sign of a go that ended waits for a survey at most; a test shortens it
	quitWait     time.Duration                     // how long the result of a full shutdown stays before the surface quits; a test shortens it
	errands      int                               // the raises, presses, pastes, clicks and wheel turns so far; a go hides the popup only when none came since its own press
	moves        int                               // the clicks so far, and the presses that typed into no field: each can leave the field the cursor is in, and a paste of the clipboard lands only when none came since its ctrl+v
	raisedAt     int                               // errands at the last press of the popup's key, a raise or a switch; a go pressed before it brings the popup back when it lands
	acts         int                               // the presses, pastes, clicks, wheel turns and picks so far; a close asks its question only when none came since its own press
	closeAsks    []closeAsk                        // the closes whose surveys are out, the last one last
	underWait    bool                              // the wait of a close stood in the footer at the last act, over a failed survey
	raises       int                               // the times the popup was raised; a close a del planned before the last raise asks nothing
	report       core.Report                       // the last survey
	cloneFailed  map[revier.ProjectName]cloneFail  // the last clone of each project that failed, until one succeeds
	cloning      revier.ProjectName                // the project a clone runs for, which the footer names until it ends
	stopClone    context.CancelFunc                // ends the clone that runs; nil once del asked it to end, while git cleans up
	cloneErrands int                               // errands at the Enter that started the clone; the go after the clone carries it, as a go carries its press's
	goes         []going                           // the goes to a target that run, each until its answer, and its sign until a survey after it
	lastGo       int                               // the id of the last go
	quitWarned   quitWarning                       // the last quit held back because it would cancel the clone
	quitAgain    bool                              // the warning of that stood in the footer at the last act
	life         context.Context                   // ends when the surface does, and the clone that runs with it
	seen         session.Session                   // what the surface last wrote as what it saw (seen.go)
	shrink       session.Session                   // a survey that holds less than seen, written when the next survey agrees
	checking     bool                              // the check for an end with no shutdown is out
	recovered    bool                              // that check has answered, so what the surface sees is written
	uncleanOffer *resumeScreen                     // the dialog that check offers, until the surface is plain to show it
	onRecord     bool                              // a full shutdown, or an end with no shutdown set aside, is on record, from state: what is seen is not written
	input        textinput.Model                   // the filter query, with its own cursor
	over         hovered                           // what the pointer is on
	cell         *pointerCell                      // where the pointer last was, nil before it moved
	body         viewport.Model                    // the scrolling window over the list
	last         click                             // the last click on a row, for telling a double click
	pclick       paneClick                         // the last click on a pane row, the same for the pane's targets and agents
	sclick       surfaceClick                      // the last click on a button or a pane target
	pane         agentPane                         // the agent pane's asks, answers and choice (agentpane.go)
	mirror       mirror                            // the screen of the agent the pane shows, beside either list (mirror.go)
	barTurn      int                               // the page of the bar in view, where a narrow terminal splits its buttons into pages
	press        *press                            // where the left button went down, while it is down
	sel          selection                         // the box a drag is selecting
	copied       int                               // the characters the last selection or copy button copied, shown until the next press
	said         string                            // what the last close del asked for came to, the project a delete removed, a clone that opened nothing being done, a clone being cancelled, the session a save made, that the default filter was saved, or what the desktop needs for a changed key; shown until the next press
	closeNote    heldNote                          // a close's note, held until a survey that started after the close answers
	// tdeclared is every chord a target of any project declares as itself.
	// It comes from targetKeys with the vocabulary, because the footer asks
	// it for every target of every row it draws.
	tdeclared map[core.Chord]bool

	// heard is what each host said of each project at its last answer (recall).
	heard map[revier.ProjectName]revier.ProjectView

	targets []revier.Target // the shared targets, typed, as config.toml holds them

	tagFilter core.Filter // what the lists are narrowed by: [filter] default at the start, until the filter screen changes it
	// kept is the projects the project list shows whatever tagFilter says,
	// until it changes: the ones the surface wrote, the one it starts on, and
	// the ones a pick opened on or a restore ended on. raisedOn is listed
	// beside them.
	kept      []revier.ProjectName
	tagDoc    core.TagDoc // tags.md as it was read last
	tagDocErr error       // why tags.md did not read; nil where it did, or where there is none

	// The dialogs, and the agent list. Each is a struct of its own
	// (screen.go), and the one in the screen field is up: the root routes a
	// press to it and applies the outcome it hands back. The help screen
	// holds nothing, so it has no field. The large ones are held by pointer:
	// Model is copied on every message, and past 64 KB each copy is a heap
	// allocation rather than a copy on the stack.
	machines *machinesScreen // the machines screen (machines.go)
	visit    *visit          // the other machine in this surface's place (visit.go)
	create   *createScreen   // the new-project screen (newproject.go)
	sessions *sessionsScreen // the sessions screen, and its save or restore (sessions.go)
	config   *configScreen   // the config screen (configscreen.go)
	proj     *projectScreen  // the project screen (projectscreen.go)
	logs     *logsScreen     // the logs screen (logs.go)
	agents   *agentList      // the agent list, the surface's second list (agentlist.go)
	fscreen  *filterScreen   // the filter screen (filter.go)

	// The confirms and the start dialog. An answer or a state read lands on
	// one also once it has gone, or under the logs screen, and the pointer
	// says which dialog is up, so each pointer here and above stays the one
	// New made: a new visit writes the contents and never puts another struct
	// in its place.
	shut       *shutdown       // the shutdown and close confirm, and the close that runs (shutdown.go)
	pause      *pauseScreen    // the pause confirm (pause.go)
	resume     *resumeScreen   // the start dialog (resume.go)
	restoreAsk *restoreConfirm // the restore confirm (restoreconfirm.go)
}

// New builds the surface over prepared projects. c carries the ledger the
// surface reads and writes state through. stateRoot is where revier's state
// lives: the saved sessions are under it. configRoot is where the
// configuration lives: every screen reads and writes config.toml, tags.md and
// the project files under it.
func New(c *core.Core, projects []core.Project, stateRoot, configRoot string, cfg *config.Config, refresh time.Duration, th theme.Theme, start revier.ProjectName) Model {
	m := Model{
		core: c, stateRoot: stateRoot, configRoot: configRoot,
		life: context.Background(), sched: newSchedule(refresh), now: time.Now, closeWait: core.CloseWait, mirrorGap: mirrorInterval, spinGap: spinInterval, curtainLift: curtainLift, signHold: signHold, quitWait: quitAfterShutdown,
		theme: &th, width: 80, height: 24,
		plist:    newProjectList(th),
		visit:    &visit{},
		machines: new(newMachinesScreen(th, configRoot)), sessions: new(newSessionsScreen(th)),
		keys: newKeyMap(), help: newHelp(th), detail: newDetail(th),
		start: start, input: newPrompt(th, projectPlaceholder),
		ainput: newPrompt(th, agentPlaceholder), afield: -1, actionsAt: -1,
		agents:  new(newAgentScreen(th)),
		create:  new(newCreateScreen(th)),
		body:    viewport.New(),
		config:  new(newConfigScreen(th, cfg, configRoot)),
		status:  newStatuses(cfg.Statuses()),
		proj:    new(newProjectScreen(th)),
		logs:    new(newLogsScreen(th)),
		fscreen: new(newFilterScreen(th)),
		shut:    &shutdown{}, pause: &pauseScreen{}, resume: &resumeScreen{}, restoreAsk: &restoreConfirm{},
	}
	// The files go in through the one function that reads them, so what is
	// derived from them is derived once and the first frame holds the same
	// thing a reload leaves behind.
	m.setFiles(cfg.Targets, cfg.Agents, projects)
	m.tagFilter = cfg.DefaultFilter()
	m.tagDoc, m.tagDocErr = readTagDoc(configRoot)
	// Init starts the statuses' beat on a copy of the model, so the beat is
	// marked out here, where the mark is kept.
	m.status.beating = m.anyStatus()
	// The first survey matches through the bindings too. Left to the survey's
	// own answer to fill in, they reach only the second one, a refresh later.
	// After a full shutdown the first screen offers the restore, which keep
	// puts up.
	st := c.Ledger.State()
	if st.Unclean != nil && st.ShutDown == nil {
		m.uncleanOffer = new(m.setAside(*st.Unclean))
	}
	m.keep(st)
	// The project field has the cursor from the start: the surface filters as
	// you type, so it is where a keystroke lands. Init focuses it again for
	// the blink command; this is what makes it accept keys at all.
	_ = m.input.Focus()
	m.layout()
	// The first frame lists every project from its file, before any host
	// has answered: the survey lists every host here, and the names are
	// what the surface is opened for. The first survey lays
	// the marks and the counts over the same rows.
	m.views = c.Unsurveyed(projects)
	if start != "" {
		m.keepListed(start)
	}
	m.reload()
	return m
}

// WithAssistant gives the surface the built-in assistant alt+a raises. The
// files do not hold it, so every read of them takes it back into the list,
// and a read with a file of its name in its place leaves it out.
func (m Model) WithAssistant(p core.Project) Model {
	m.assistant = p
	m.setFiles(m.shared, m.named, m.projects)
	m.reloadViews()
	return m
}

// WithPopup makes the surface the popup: Esc on the list and a go hide its
// window instead of exiting, nothing surveys while it is hidden unless a
// launch is coming up, and the raise surveys once and resumes. A hide by the
// desktop is Esc's hide.
func (m Model) WithPopup() Model {
	m.popup = true
	return m
}

// WithSwitchSocket gives the popup the socket it listens on for the second
// press of the desktop's key, which the desktop takes before the popup's
// terminal sees it. A press there is the switch key
// pressed in the surface. The caller closes ln once the surface has ended.
func (m Model) WithSwitchSocket(ln net.Listener) Model {
	return m.WithPresses(func() (core.PopupMessage, error) {
		msg, err := popupswitch.Await(ln)
		if err != nil && !errors.Is(err, net.ErrClosed) {
			// The next press finds no surface on it, and raises the popup.
			_ = ln.Close()
		}
		return msg, err
	})
}

// WithPresses gives the popup what waits for the next press of a desktop key
// over it. Its error ends the wait: net.ErrClosed where no press can come.
func (m Model) WithPresses(next func() (core.PopupMessage, error)) Model {
	m.nextPress = next
	return m
}

// WithLife ties the clone that runs to ctx: the caller cancels it once the
// surface ends, on any quit or signal, and calls procgroup.KillAll before the
// process ends, so git and its helpers end with the surface rather than clone
// on into a directory nothing records.
func (m Model) WithLife(ctx context.Context) Model {
	m.life = ctx
	return m
}

// WithHungEnd sets what the second ctrl+c runs before the surface quits on a
// step that hangs: the end of that step's host command, which runs in a
// process group of its own and would outlive the surface. No other quit runs
// it: the caller ends what still runs once the surface has ended (WithLife).
func (m Model) WithHungEnd(end func()) Model {
	m.endHung = end
	return m
}

// startMsg is the lookup's answer.
type startMsg struct {
	name revier.ProjectName
	ok   bool
}

// hiddenMsg follows the hide of the popup's window, after Esc or after a go.
// went is a hide after a go. focuses is schedule.focuses when the hide started.
type hiddenMsg struct {
	err     error
	went    bool
	focuses int
}

// reloadedMsg is the project files read again: on the raise of the popup,
// what `revier new` or an edit changed while it was hidden, after
// the assistant, what it wrote, and after a write that found config.toml
// changed, what changed it (filesChanged).
type reloadedMsg struct {
	shared   []map[string]any
	agents   []map[string]any
	statuses []core.Status
	projects []core.Project
	refused  []error // why each shared target cannot be used, for the config screen
	tagDoc   core.TagDoc
	tagErr   error // tags.md's, which costs the doc alone
	err      error
	assisted bool // read after the assistant, whose user is back to read the result
	writes   int  // Model.writes as the read began
}

// reloadFiles reads the configuration again. A popup that hides must read it
// on the raise, or a project added from a terminal is missing until it quits.
func (m Model) reloadFiles() tea.Cmd {
	return m.readFiles(false)
}

func (m Model) readFiles(assisted bool) tea.Cmd {
	root, writes := m.configRoot, m.writes
	return func() tea.Msg {
		msg := readFiles(root)
		msg.assisted, msg.writes = assisted, writes
		return msg
	}
}

// readFiles is one read of config.toml and every project file under root.
func readFiles(root string) reloadedMsg {
	var msg reloadedMsg
	msg.tagDoc, msg.tagErr = readTagDoc(root)
	cfg, projects, err := config.Load(root)
	if err != nil {
		msg.err = err
		return msg
	}
	msg.shared, msg.agents, msg.statuses, msg.projects = cfg.Targets, cfg.Agents, cfg.Statuses(), projects
	msg.refused = config.SharedRefusals(projects, cfg.Targets, cfg.Inherited())
	return msg
}

// setFiles takes the project files as read again: the shared targets for the
// config screen, the named agents, and every project loaded with them, for
// the surface.
//
// The two shared lists are both derived here, once. The config screen edits
// config.toml as it is and needs every entry; a project file gets only the
// entries config.toml's rules do not refuse, and deriving those costs a TOML
// round trip per target, which is not a thing to do while drawing a frame.
func (m *Model) setFiles(shared, agents []map[string]any, projects []core.Project) {
	m.shared, m.named = shared, agents
	m.usable = config.Inherited{Targets: config.Usable(shared), Agents: config.UsableAgents(agents)}
	m.targets = config.ListTargets(shared)
	m.newFaults = newFaultsOf(shared, m.usable)
	m.projects = projects
	// The files do not hold the assistant, so it is added to every read of
	// them.
	if m.assistant.Name != "" {
		m.projects = config.WithBuiltin(projects, m.assistant)
	}
	m.report.Views = slices.Clone(m.report.Views)
	for i, v := range m.report.Views {
		if p, ok := m.project(v.Project.Name); ok {
			m.report.Views[i] = surveyedAs(v, p)
		}
	}
	m.setKeys()
}

// reloadViews puts the projects as read again on the screen before the
// survey answers, as the first frame does: a project removed goes, one
// added gets the row its file alone gives, and the cursor stays on its
// project by name. A row that stayed keeps what the last survey found of the
// targets its file still declares until the next one answers.
func (m *Model) reloadViews() {
	have := make(map[revier.ProjectName]bool, len(m.views))
	for _, v := range m.views {
		have[v.Project.Name] = true
	}
	var added []core.Project
	for _, p := range m.projects {
		if !have[p.Name] {
			added = append(added, p)
		}
	}
	for _, p := range added {
		m.report.Views = withoutView(m.report.Views, p.Name)
	}
	kept := m.known(m.views)
	for i, v := range kept {
		p, _ := m.project(v.Project.Name)
		kept[i] = m.provisional(v, p)
	}
	m.views = m.sorted(append(kept, m.core.Unsurveyed(added)...))
	m.reload()
}

// surveyMsg is one survey's answer.
type surveyMsg struct {
	report core.Report
	look   int       // schedule.look when the survey started
	asked  time.Time // when the survey started
	writes int       // Model.writes when the survey started
}

// heldNote is a footer note that waits for a survey that started after since,
// so that it is not said while a row still shows what it says has ended.
type heldNote struct {
	text  string
	since time.Time
}

// tickMsg starts the next refresh. chain is the number of the tick: a focus
// regained surveys at once and drops the tick that was out, so one chain
// runs.
type tickMsg struct{ chain int }

// spinMsg advances the working spinner. It runs on its own timer, because
// the survey's is seconds long and a spinner that fast does not read as one.
type spinMsg struct{}

// spinInterval is how long the spinner shows one frame.
const spinInterval = 120 * time.Millisecond

func (m Model) spin() tea.Cmd {
	return tea.Tick(m.spinGap, func(time.Time) tea.Msg { return spinMsg{} })
}

// actedMsg follows a press that brought a target or an agent to the front, or
// failed to; the next survey shows the result. An activation wrote what it
// learned through the ledger, and the surface takes state in on the update
// loop. errands is Model.errands at the press. id is the go's (going), zero for
// one to an agent.
type actedMsg struct {
	err     error
	errands int
	id      int
	opened  bool // the go started something, which no survey has seen
}

// going is a go to a target that runs, or that started something no survey has
// seen yet. since is when it started, and zero for one
// that goes on with what was at work before it.
type going struct {
	id      int
	project revier.ProjectName
	target  revier.TargetName
	since   time.Time
	ended   time.Time // when it ended well after it ran long enough to show, zero while it runs
	runs    bool      // the last survey that says found the target running: a sign would take its state back from running to opening
}

// surveyed is the go once views say whether its target runs. A host that did not
// answer says nothing of it.
func (g going) surveyed(views []revier.ProjectView) going {
	if target, ok := targetView(views, g.project, g.target); ok && target.Unknown == "" {
		g.runs = !target.Ref.IsZero()
	}
	return g
}

// goGoneMsg ends the sign of the go id where no survey has.
type goGoneMsg struct{ id int }

// signHold is the longest the sign of a go that ended waits for a survey.
const signHold = 3 * time.Second

// goShows is how long a go runs before the surface shows it: one that only
// raises a window is done by then, and would flash.
const goShows = 300 * time.Millisecond

// Init surveys immediately; the timer starts once the first survey answers.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.Survey(), m.input.Focus(), m.lookupStart(), m.firstBeat(), m.awaitSwitch())
}

// switchMsg is a press of the desktop's key on the focused popup, come over
// its socket.
type switchMsg struct{}

// awaitSwitch waits for the next press on the popup's socket: the switch, or
// a pick (pickMsg). Nil with no socket; nothing comes once the socket is
// closed. A press over another machine goes there, while this surface waits.
func (m Model) awaitSwitch() tea.Cmd {
	next, visit := m.nextPress, m.visit
	if next == nil {
		return nil
	}
	return func() tea.Msg {
		for {
			msg, err := next()
			if err != nil {
				if !errors.Is(err, net.ErrClosed) {
					// Logs "popup: switch socket" at Warn with err.
					slog.Warn("popup: switch socket", "err", err)
				}
				return nil
			}
			if !visit.takes(msg) {
				return socketMsg(msg)
			}
		}
	}
}

// lookupStart asks the core where to open, when the working directory did
// not say: the project of the focused window, else of the workspace focused
// last, else the one remembered. It lists every host, so it runs after the first frame, not before it. Its
// answer moves the cursor only while the user has not: a cursor that jumps
// under a keystroke is worse than one that starts on the top row. Nil with a
// start already, and in the popup, whose focused window is the popup itself,
// so the project the popup was raised for stands.
func (m Model) lookupStart() tea.Cmd {
	if m.popup || m.start != "" {
		return nil
	}
	c, projects := m.core, m.projects
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		p, err := c.ProjectFor(ctx, projects, core.Ask{Away: true})
		return startMsg{name: p.Name, ok: err == nil}
	}
}

// hide takes the popup's window off the screen, after Esc or after a go.
func (m Model) hide(went bool) tea.Cmd {
	c, focuses := m.core, m.sched.focuses
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return hiddenMsg{err: c.HidePopup(ctx), went: went, focuses: focuses}
	}
}

// raiseAgain brings the popup back to the front over the window a go
// brought up after the user raised the popup again with its key.
func (m Model) raiseAgain() tea.Cmd {
	c := m.core
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = c.RaisePopup(ctx)
		return nil
	}
}

// takesHide reports a popup that takes a hide by the desktop as Esc's: one
// in a state Esc hides from, which the surface has not hidden itself. A popup
// that asks a question or shows a screen does not, as Esc's raise would drop
// the question, or the offer or the question the screen holds, and both wait
// for the user; nor does one that walks a restore or a shutdown, which Esc
// cannot hide either.
func (m Model) takesHide() bool {
	return m.popup && !m.sched.hidden && m.screen == nil && m.confirm == "" && !m.shut.one && !m.walking()
}

// clearForRaise leaves what Esc leaves before it hides: no query and no
// note, and the cursor on the project list. Esc clears them on its way out,
// a go and the desktop do not, so the raise clears them for all three. An error
// stays, to be read: a go may fail once its window took the focus and the
// desktop hid the popup.
func (m *Model) clearForRaise() {
	m.copied, m.said, m.closeNote = 0, "", heldNote{}
	m.hushOutages(false)
	if m.afilter != "" {
		m.query(focusAgents, "")
	}
	if m.filter != "" {
		m.query(focusList, "")
	}
	if m.agents.filter != "" {
		m.agents.setFilter("")
	}
	m.toList()
}

// hiddenByDesktop takes the desktop's hide of the popup as Esc's, and the
// next raise as Esc's raise.
//
// The desktop hides the popup by its overlay rule, when another window takes
// the focus. hiddenByDesktop logs "popup: hidden by the desktop", with no
// field of its own, at the focus a press gives the popup it raised from
// minimized, at a switch over the socket that comes before that focus is
// reported, or at a survey, listed since the last blur or focus, that lists
// the popup minimized while it has no focus. Until then the popup surveys
// every blurredRefresh, ten seconds, unless a launch is coming up, and records
// what it saw. A popup that does not takesHide logs no such line.
func (m *Model) hiddenByDesktop() {
	slog.Info("popup: hidden by the desktop")
	m.sched.hide()
}

// focused is the focus on the surface. pressed is a raise of the popup from
// minimized by its key, which raises it as after Esc, whatever hid it: wctl
// tells of no hide.
func (m Model) focused(pressed bool) (tea.Model, tea.Cmd) {
	if pressed && m.takesHide() {
		m.hiddenByDesktop()
	}
	// Who comes back does not remember the warning they went away from.
	m.quitWarned = quitWarning{}
	over := m.raisedOver
	m.raisedOver = ""
	raised, aged := m.sched.focus()
	// The popup stays on the machine it showed until the person leaves it.
	if m.popup && (raised || pressed) && m.keepsRedial() {
		return m, m.goTo(m.redial)
	}
	// A raise, also of a popup still on the screen, is the next errand.
	// A raise by the key, of a hidden popup or one the press found
	// minimized, is the user asking for the popup back.
	m.errands++
	if raised || pressed {
		m.raisedAt = m.errands
	}
	// The raise: the files again, then one survey, then the chain as
	// before. A chain still running while hidden goes on by itself.
	if raised {
		// The surface opens on the projects, a raise included: the press
		// that raises it is the one that opened it, on the project of the
		// window it was pressed over. A press that picked
		// an agent or a project opens on it, below (takePick). A
		// delete, or a close a del planned, still asked from before the
		// hide is not asked again, nor once a plan still out lands.
		m.agents.shown = false
		m.clearForRaise()
		m.raises++
		m.closeAsks = nil
		m.confirm, m.ctarget = "", ""
		if m.shut.one && !m.shut.running {
			m.shut.leave().apply(&m)
		}
		m.offerResume()
		m.mirror.restart()
		m.mirror.held = true
		// The project a raise opens on is listed whatever the filter
		// says until a raise opens on another, so a popup kept open
		// all day lists no more than one such project.
		// One the files read before the hide do not name can be newer than
		// they are: it waits for the files read again (reloadedMsg).
		m.raiseWaits = ""
		if m.pick.IsZero() && !m.openRaised(over) {
			m.raiseWaits = over
		}
		// A pick the press told the popup before the raise is shown over
		// what the raise cleared.
		return m, tea.Batch(m.reloadFiles(), m.takePick())
	}
	if !aged {
		return m, nil
	}
	// The focus is back on a surface that refreshed slowly: it surveys
	// again at once, and the mirror with it, so nobody reads rows that aged
	// while nobody looked. The files are read again first, as on the raise: the
	// assistant beside the surface writes them while it is away, so the
	// survey runs on what they say now, and a config.toml it left that
	// does not load is said here, as after the hand-over.
	m.mirror.restart()
	// A pick that came while the focus was away is shown now.
	return m, tea.Batch(m.reloadAssisted(), m.takePick())
}

// openRaised opens the raise on the project of the window its key was pressed
// over, and reports whether the files read last name that project.
func (m *Model) openRaised(over revier.ProjectName) bool {
	_, ok := m.project(over)
	if ok {
		m.raisedOn = over
		m.openOn(over)
	}
	return ok
}

// leave is Esc on the list with no query: the popup hides, any other
// surface quits.
func (m *Model) leave() tea.Cmd {
	if m.popup {
		return m.hide(false)
	}
	if m.holdsQuit(m.keys.Back) {
		return nil
	}
	return m.quitOnceDone()
}

// quitWarning is a press of a key that would have quit, held back: the key, and
// Model.acts and Model.screen at the press.
type quitWarning struct {
	key    string
	acts   int
	screen screen
}

// holdsQuit holds back a press of quit while a clone runs, which the end of the
// surface would cancel, and warns in the footer in place of a delete question
// that stood there, which is dropped. A press that comes while the warning shows quits, by either key
// that does. After a full shutdown the surface quits by itself, and nothing is
// held back.
func (m *Model) holdsQuit(quit key.Binding) bool {
	if m.stopClone == nil || m.quitAgain || m.shut.quitting {
		return false
	}
	m.quitWarned = quitWarning{key: quit.Help().Key, acts: m.acts, screen: m.screen}
	m.err, m.confirm, m.ctarget = nil, "", ""
	m.config.drop, m.proj.dropping = nil, false
	m.sel, m.press = selection{}, nil
	return true
}

// quitWarningLine is the warning of holdsQuit, until the next act, the end of
// the clone, or an error or another screen that came since, and "" without one. The name is last, as the cut takes the end.
func (m Model) quitWarningLine() string {
	w := m.quitWarned
	if m.stopClone == nil || w.key == "" || m.acts != w.acts || m.screen != w.screen || m.err != nil {
		return ""
	}
	return w.key + " again " + m.keys.quits() + " and cancels the clone of " + string(m.cloning)
}

// ending reports a pause or a save that runs, which the surface's end would cut
// off: a message typed and unsent in an agent that has not shown it yet, or a
// session never written.
func (m Model) ending() bool { return m.pause.asking || m.sessions.saving }

// quitOnceDone is a quit that waits for a pause or a save that runs. The
// footer says so in place of a question that stood there, and until the end
// the surface takes nothing but a second ctrl+c, which does not wait (keyIn).
func (m *Model) quitOnceDone() tea.Cmd {
	if !m.ending() {
		return m.quit()
	}
	m.quits, m.err = true, nil
	m.confirm, m.ctarget = "", ""
	m.sel, m.press = selection{}, nil
	return nil
}

// ended is the end of a pause or a save: the quit that waited for it, once
// neither runs.
func (m Model) ended() tea.Cmd {
	if !m.quits || m.ending() {
		return nil
	}
	return m.quit()
}

// escLeaves is what Esc does on the project list in the footer's one word,
// where Esc leaves the surface now - nothing is left to clear or step back
// from, as the Back key's cases in Update order them - and empty otherwise.
func (m Model) escLeaves() string {
	if m.focus != focusList || m.barTurned() || (m.field() != nil && m.field().Value() != "") {
		return ""
	}
	if m.popup {
		return "hide"
	}
	return m.keys.leaves()
}

// agentsEsc is what Esc does on the agent list, in the footer's one word: it
// turns the top line back or clears the query first, then hides the popup, or
// ends the surface.
func (m Model) agentsEsc() string {
	switch {
	case m.barTurned() || m.agents.filter != "":
		return "clear"
	case m.popup:
		return "hide"
	}
	return m.keys.leaves()
}

// hostWait bounds one round of host calls - a survey or one focus - so a hung
// wctl, hc or kitty socket costs one refresh and not the surface.
const hostWait = 10 * time.Second

// Survey is one refresh: one bulk listing per host, matched locally. It
// is a command so the terminal stays responsive while hosts answer, and it
// schedules nothing itself, so two surveys never run at once. A close painted
// from its own result is no substitute: every other row still waits.
func (m Model) Survey() tea.Cmd {
	c, projects, look, writes := m.core, m.projects, m.sched.look, m.writes
	return func() tea.Msg {
		asked := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), hostWait)
		defer cancel()
		report := c.Survey(ctx, projects)
		// The surface is the one caller of the ledger's Sessions, so no
		// "agent session" event is written while none runs, or while a
		// hidden popup surveys nothing.
		c.Ledger.Sessions(report.Views)
		return surveyMsg{report: report, look: look, asked: asked, writes: writes}
	}
}

// hostOutage is a host that fails each survey in one way: how (failureKind),
// since when, which is when its line was logged, and whether a key press hid it.
type hostOutage struct {
	kind   string
	since  time.Time
	hushed bool
}

// takeSurveyFailure holds for the footer what the survey failed over, without
// the hosts whose failure a key press has hidden already: hc that is not
// installed fails every refresh, and would take the keys away after each.
func (m *Model) takeSurveyFailure(r core.Report) {
	outages, said := map[string]hostOutage{}, map[string]error{}
	m.surveyErrAt = time.Time{}
	for host, err := range r.Failed {
		out, had := m.outages[host]
		if kind := failureKind(err); !had || out.kind != kind {
			out = hostOutage{kind: kind, since: m.now()}
		}
		outages[host] = out
		if out.hushed {
			continue
		}
		said[host] = err
		if out.since.After(m.surveyErrAt) {
			m.surveyErrAt = out.since
		}
	}
	m.outages, m.surveyErr = outages, surveyFailure(m.core, said)
}

// hush hides the failed survey the footer shows, until a host of it answers and
// fails again, or fails in another way. One it does not show, as under a
// question, a screen or the frame a selection holds still, nobody has read.
func (m *Model) hush() {
	if _, shown := m.footerErr(); shown == nil || m.err != nil || m.sel.active || m.underWait {
		return
	}
	m.hushOutages(true)
	m.surveyErr, m.surveyErrAt = nil, time.Time{}
}

// hushOutages marks each outage hidden or not, for the surveys to come. The map
// is a new one, as copies of the model share the old.
func (m *Model) hushOutages(hushed bool) {
	outages := map[string]hostOutage{}
	for host, out := range m.outages {
		out.hushed = hushed
		outages[host] = out
	}
	m.outages = outages
}

// show puts the last survey on the screen.
func (m *Model) show() {
	views := m.known(m.uncovered(m.report.Views))
	heard := make(map[revier.ProjectName]revier.ProjectView, len(views))
	for _, v := range views {
		heard[v.Project.Name] = m.recall(v)
	}
	m.heard = heard
	m.views = m.sorted(views)
	m.reload()
}

func tick(d time.Duration, chain int) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return tickMsg{chain: chain} })
}

// claiming reports a launch whose window the next surveys may claim, the
// launch on record or a late one. A launch past its window is not: one for a
// project this surface does not hold is never settled, and would keep the
// refresh for good. Nor is a late launch of a target this surface does not
// hold as a window: no survey here can bind it.
func (m *Model) claiming() bool {
	now := m.now()
	return m.pending.Pending(now) || slices.ContainsFunc(m.late, func(l state.Launch) bool {
		return l.Kept(now) && core.Bindable(m.projects, l)
	})
}

// surveyNow surveys at once, unless a survey is out (schedule.surveyNow).
func (m *Model) surveyNow() tea.Cmd {
	if !m.sched.surveyNow() {
		return nil
	}
	return m.Survey()
}

// mouseMode is the pointer reports the surface asks the terminal for. With
// the focus, every motion with no button held, for the hover, as well as the
// wheel and clicks; it takes plain drag-to-select from the terminal, and
// shift-drag still selects in kitty and most others. Without the focus, a
// moving pointer would rebuild the surface for each cell it crosses, so only
// presses, the wheel and drags are reported until the focus is back.
func (m Model) mouseMode() tea.MouseMode {
	if m.sched.blurred {
		return tea.MouseModeCellMotion
	}
	return tea.MouseModeAllMotion
}

// Update handles the message and then rebuilds the detail pane, so the pane
// is a function of the state after the message rather than something every
// branch has to remember to refresh.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// What the person did as another machine took this surface's place was
	// meant for that machine.
	if m.visit.is() {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseWheelMsg, tea.PasteMsg, clipboardMsg, tea.FocusMsg, tea.BlurMsg:
			return m, nil
		case switchMsg, goMsg, focusedMsg:
			return m, m.awaitSwitch()
		}
	}
	// A press on the popup's socket is the switch key, pressed: it means in
	// every screen what that key means there, and the wait goes on.
	// It is also the user asking for the popup, as a raise by the key is: a
	// go pressed before it brings the popup back when it lands.
	if _, ok := msg.(switchMsg); ok {
		// Over the list that says why a machine is lost, the press asks for
		// that machine, as a raise does.
		if m.keepsRedial() {
			return m, tea.Batch(m.goTo(m.redial), m.awaitSwitch())
		}
		// The mark of a raise is still there when the press comes before the
		// focus of that raise is reported. The raise comes first: after the
		// switch, it would put the project list back.
		var raise tea.Cmd
		if m.popup && m.core.TakePopupHidden() {
			var raised tea.Model
			raised, raise = m.focused(true)
			m = raised.(Model)
		}
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModAlt})
		switched := next.(Model)
		switched.raisedAt = switched.errands
		return switched, tea.Batch(raise, cmd, m.awaitSwitch())
	}
	// A press of the user's drops a pick still waiting, and a project the raise
	// waits to open on: the cursor is theirs.
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg:
		m.pick, m.raiseWaits = popupPick{}, ""
	case tea.MouseWheelMsg, tea.PasteMsg:
		m.raiseWaits = ""
	}
	if csi, ok := msg.(uv.UnknownCsiEvent); ok {
		m.consoleF = csi == consoleF
		return m, nil
	}
	// A press is folded before anything reads it, a component included. The
	// chord as it was pressed goes with it for a target key that binds it so,
	// also where a legacy terminal sends the press as no key; any other such
	// press changes nothing.
	if press, ok := msg.(tea.KeyPressMsg); ok {
		if m.consoleF {
			m.consoleF = false
			press = consoleKey(press)
		}
		folded, ok := legacyKey(press)
		exact := m.unfolded(press, folded)
		if !ok && exact == "" {
			return m, nil
		}
		msg = keyPress{KeyPressMsg: folded, exact: exact}
	}
	// The agent list's flag is read before the update changes it: the screen
	// is held by pointer, so m and the model after share it.
	up, agents := m.screen, m.agents.shown
	next, cmd := m.update(msg)
	mm, ok := next.(Model)
	if !ok {
		return next, cmd
	}
	// Another screen or list has other buttons: a page turned on one is no
	// page of the next.
	if mm.screen != up || mm.agents.shown != agents {
		mm.barTurn = 0
	}
	if follow := mm.followSelection(); follow != nil {
		cmd = tea.Batch(cmd, follow)
	}
	// A new error is logged before its time is kept, so the line it is
	// logged as is at or before that time: the logs screen opens on it.
	if mm.err != nil && !sameError(mm.err, m.err) {
		if !loggedAlready(msg) {
			logFailure(mm.err)
		}
		mm.errAt = mm.now()
		mm.errUnlogged = isOutcome(msg)
	}
	// The pointer moving within one row, or over nothing, changes nothing on
	// the screen, and a terminal reports every cell it crosses.
	if _, ok := msg.(tea.MouseMotionMsg); ok && mm.over == m.over {
		return mm, cmd
	}
	// The screen is frozen under a selection: nothing drawn now is shown, and
	// the release that ends it redraws everything.
	if mm.sel.active {
		return mm, cmd
	}
	switch msg.(type) {
	case spinMsg:
		mm.redrawSpin()
		return mm, cmd
	case tickMsg:
		// A tick only starts the survey; its answer is what changes the rows.
		return mm, cmd
	case statusBeatMsg:
		// A beat only starts the commands; their answers are what change the
		// screen.
		return mm, cmd
	case mirrorTickMsg:
		// A tick only starts the read; the screen it reads is drawn when it
		// answers.
		key, a, ok := mm.mirroring()
		if !ok {
			return mm, cmd
		}
		return mm, tea.Batch(cmd, mm.mirror.ask(mm.core, key, a, msg, mm.mirrorEvery()))
	case mirroredMsg:
		// A screen read is the pane's alone.
		mm.syncDetail()
		return mm, cmd
	}
	mm.syncDetail()
	mm.syncBody()
	// The mirror is asked for once the pane is drawn: beside the project list
	// the pane chooses the agent as it is drawn (chooseAgent), and only a
	// drawn pane says whether it has room for the mirror.
	var read tea.Cmd
	if key, a, ok := mm.mirroring(); ok {
		read = mm.mirror.ask(mm.core, key, a, msg, mm.mirrorEvery())
	}
	cmd = tea.Batch(cmd, mm.askDetails(msg), read)
	// A key press puts the pointer out of play until it moves: one band says
	// where the keys act, and a pointer resting over the window lit a second
	// row the keys know nothing of.
	if _, ok := msg.(keyPress); ok && mm.cell != nil {
		mm.cell, mm.over = nil, hovered{}
		mm.syncDetail()
		mm.syncBody()
	}
	// A survey or a screen change can move what is under a pointer that
	// stayed where it was, so what it is over is asked again.
	if mm.cell != nil {
		if over := mm.hoverAt(mm.cell.x, mm.cell.y); over != mm.over {
			mm.over = over
			mm.syncDetail()
			mm.syncBody()
		}
	}
	return mm, cmd
}

// logFailure logs an error the footer shows that no operation logged. An
// operation that failed is named as the footer names it, "open failed",
// "edit failed", "config load failed", "assist failed" or "machine failed",
// with its error in err, the project it was on, if any, in project, and that one's
// file, where the error starts with it (withoutFile), in file. Any other error, such as a form
// refused, has the msg "tui" and err alone.
func logFailure(err error) {
	f, ok := errors.AsType[*failed](err)
	if !ok || f.what == "" {
		slog.Error("tui", "err", err)
		return
	}
	attrs := []any{"err", err}
	if f.project != "" {
		attrs = append(attrs, "project", f.project)
		if withoutFile(f.Error(), f.file) != f.Error() {
			attrs = append(attrs, "file", f.file)
		}
	}
	slog.Error(f.what+" failed", attrs...)
}

// loggedAlready reports a message whose error the operation behind it has
// logged: a press, a bind, a focus, a clone, or a close that found nothing to
// close. Every other error set on m.err - a form refused, a file
// that did not load - is logged by Update. A host that failed a survey is
// shown from m.surveyErr.
func loggedAlready(msg tea.Msg) bool {
	switch msg.(type) {
	case actedMsg, restoredMsg, savedMsg, shutdownMsg, clonedMsg, closePlannedMsg:
		return true
	}
	return false
}

// isOutcome reports a message whose plain error is what a walk or a save came to,
// such as a target a restore skipped or a cancel: a normal end, at INFO in the
// log. One that failed is a *failed, and is in the log as a warning or an error.
func isOutcome(msg tea.Msg) bool {
	switch msg.(type) {
	case restoredMsg, savedMsg, shutdownMsg:
		return true
	}
	return false
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.noteView()
		m.resizing = m.screen == nil
		m.width, m.height = msg.Width, msg.Height
		// Another width splits the buttons into other pages.
		m.barTurn = 0
		m.layout()
		return m, nil
	case detailsMsg:
		m.took(msg)
		return m, nil
	case mirroredMsg:
		m.mirror.take(msg)
		return m, nil
	case mirrorTickMsg:
		// A tick that a focus regained replaced is dropped. The tick ends with
		// the mirror off the screen, and the mirror's ask starts it again when
		// the mirror comes back; the read it is for is the ask's too.
		if msg.gen != m.mirror.gen {
			return m, nil
		}
		if _, _, ok := m.mirroring(); !ok {
			m.mirror.ticking = false
			return m, nil
		}
		return m, mirrorTick(m.mirrorEvery(), m.mirror.gen)
	case surveyMsg:
		// The projects changed since the survey began, and it can hold one as it was:
		// the next survey says what is true of it now.
		if msg.writes != m.writes {
			return m, m.Survey()
		}
		m.mirror.held = false
		// A host that could not list degraded the survey rather than
		// failing it: the view stands, and the footer says which host.
		m.takeSurveyFailure(msg.report)
		// What the survey settles in state - prune, claim, expire - is
		// the core's, on the state on disk: the launch may have been
		// written by another process.
		m.keep(m.core.Settle(msg.report, m.projects, m.now()))
		m.report, m.surveyed = msg.report, true
		m.goes = slices.DeleteFunc(slices.Clone(m.goes), func(g going) bool { return !g.ended.IsZero() && !msg.asked.Before(g.ended) })
		for i, g := range m.goes {
			m.goes[i] = g.surveyed(msg.report.Views)
		}
		if !m.pick.IsZero() && !msg.asked.Before(m.pick.at) {
			m.pick.surveyed = true
		}
		was := m.fscreen.place(m.surface())
		m.show()
		m.fscreen.stay(m.surface(), was)
		// The curtain hid the popup, and not the desktop.
		curtained := m.sessions.walk.curtain.awaits()
		for _, r := range m.curtains() {
			r.surveyed(msg.asked)
		}
		picked := m.takePick()
		if m.closeNote.text != "" && !msg.asked.Before(m.closeNote.since) {
			m.said, m.closeNote = m.closeNote.text, heldNote{}
		}
		switch m.under() {
		case m.pause:
			m.planPause()
		case m.shut:
			m.shut.refresh(m.core, msg.report, msg.asked, m.projects)
		}
		seen := m.observe()
		// The desktop hid the popup while it had no focus: it stops
		// surveying, as after Esc.
		if !curtained && m.sched.tellsOfHide(msg.look) && m.takesHide() && msg.report.PopupMinimized() {
			m.hiddenByDesktop()
		}
		after, again := m.sched.surveyAnswered(m.claiming())
		if !again {
			return m, seen
		}
		return m, tea.Batch(seen, picked, m.startSpin(), tick(after, m.sched.chain))
	case recoveredMsg:
		m.takeRecovered(msg)
		return m, nil
	case spinMsg:
		// The spinner stops when nothing works, so an idle surface does not
		// redraw, and while hidden or without the focus, where nobody watches
		// it; the next survey that finds a working agent where somebody
		// watches, or the next close walk, clone or go, starts it again.
		if m.sched.hidden || m.sched.blurred || !m.anySpins() {
			m.spinning = false
			return m, nil
		}
		m.frame++
		return m, m.spin()
	case tickMsg:
		if !m.sched.ticked(msg.chain, m.claiming()) {
			return m, nil
		}
		return m, m.Survey()
	case startMsg:
		// The user's own cursor wins: a keystroke, a query or a dialog in
		// the time the lookup took means they are already somewhere.
		if msg.ok && m.start == "" && m.filter == "" && m.screen == nil && m.focus == focusList && m.plist.Index() == 0 {
			m.start = msg.name
			m.keepListed(msg.name)
			m.reload()
			m.placing = m.selectName(msg.name)
		}
		return m, nil
	case focusedMsg:
		// A press is about to raise the hidden popup: the raise opens on the
		// project of the window the key was pressed over. One that comes once
		// the popup is up again is late, and the cursor stays the user's.
		if m.sched.hidden || m.sched.blurred {
			m.raisedOver = msg.project
		}
		return m, m.awaitSwitch()
	case goMsg:
		// On another desktop a key can come before the first rows do, and the
		// person has seen no row for it.
		if m.leaves != nil && !m.surveyed {
			return m, m.awaitSwitch()
		}
		// A target key the desktop took over the popup is a press of the
		// user's, as the key on the surface is.
		m.acted()
		m.pick, m.raiseWaits = popupPick{}, ""
		next, cmd := m.goPressed(msg.target)
		return next, tea.Batch(cmd, m.awaitSwitch())
	case pickMsg:
		m.redial = ""
		// A pick replaces any pick before it. A popup on the screen shows it
		// at once, or once a survey holds it; a hidden one at its raise. The
		// wait for the next press goes on.
		m = m.WithPick(msg.pick)
		m.acts++
		m.raiseWaits = ""
		cmd := m.takePick()
		return m, tea.Batch(cmd, m.awaitSwitch())
	case hiddenMsg:
		if msg.err != nil && msg.went {
			// The go landed; the popup stays where it is, with its query and
			// cursor, as it did before a go hid it. Logs "popup hide after go"
			// at Warn with err.
			slog.Warn("popup hide after go", "err", msg.err)
			return m, nil
		}
		if msg.err != nil {
			// The popup cannot leave the screen, so it quits, after a pause or
			// a save that runs, as a quit by its key does. Logs
			// "popup hide, quitting instead" at Warn with err.
			slog.Warn("popup hide, quitting instead", "err", msg.err)
			cmd := m.quitOnceDone()
			return m, cmd
		}
		// The user raised the popup before its hide answered: it is on the
		// screen again.
		if msg.focuses != m.sched.focuses {
			return m, nil
		}
		m.sched.hide()
		return m, nil
	case tea.BlurMsg:
		// The window lost the focus: the surface refreshes slowly, and the
		// spinner and the hover stop, until the focus is back.
		m.sched.blur()
		m.inSight(false)
		return m, nil
	case tea.FocusMsg:
		m.inSight(true)
		return m.focused(m.popup && m.core.TakePopupHidden())
	case reloadedMsg:
		// The projects changed since the read began, and the read can lack that: one
		// just added or renamed would leave the list.
		if msg.writes != m.writes {
			return m, m.readFiles(msg.assisted)
		}
		// The statuses run on whatever was read last: a failed read keeps
		// the old ones running, as it keeps the old list.
		statuses := m.status.config
		onConfig, onFilter := m.config.place(m.surface()), m.fscreen.place(m.surface())
		m.tagDoc, m.tagDocErr = msg.tagDoc, msg.tagErr
		switch {
		case msg.err == nil:
			// The rows of the config and project screens are the files read
			// again, so the rest they hold of the files is too. config.toml
			// is read here once more: a screen can have written it since
			// the read this message answers.
			m.setFiles(msg.shared, msg.agents, msg.projects)
			m.writes++
			m.config.refused = msg.refused
			m.config.readProblems()
			if m.under() == m.proj && !m.proj.reread(m.projects, m.usable) {
				m.setUnder(nil)
				m.moves++ // a paste still to come was meant for the screen
				m.layout()
				m.err = fmt.Errorf("%s: its project file is gone", m.proj.name)
			}
			m.reloadViews()
			statuses = msg.statuses
		case msg.assisted:
			// The old list stands here too, with the failure under it and
			// its reason on the logs screen: the user is back to read what
			// the assistant wrote, and a config.toml that no longer loads is
			// the first thing to know.
			m.err = &failed{what: "config load", file: config.File(m.configRoot), err: msg.err}
		default:
			// The old list stands: a file broken while hidden must not
			// empty the popup. Logs "reload on raise" at Warn with err: the
			// read of config.toml and the project files failed, on the raise or
			// the focus, or after a write that found config.toml changed.
			slog.Warn("reload on raise", "err", msg.err)
		}
		m.config.follow(m.surface(), onConfig)
		m.fscreen.stay(m.surface(), onFilter)
		status := m.retakeStatuses(statuses)
		// A read that failed is a read too: neither the raise nor the pick
		// waits for another.
		m.openRaised(m.raiseWaits)
		m.raiseWaits = ""
		m.pick.read = !m.pick.IsZero()
		picked := m.takePick()
		var survey tea.Cmd
		if m.sched.filesRead() {
			survey = m.Survey()
		}
		return m, tea.Batch(survey, status, picked)
	case statusBeatMsg:
		return m, m.beat()
	case statusMsg:
		m.takeStatus(msg)
		// A place runs once at a time, so a cursor that moved on while it ran
		// has its project run now, not a beat later.
		if msg.key.at.OfProject() && msg.key.project != m.status.selected {
			return m, m.runDue()
		}
		return m, nil
	case assistedMsg:
		if msg.err != nil {
			m.err = fail("assist", "", msg.err)
		}
		return m, m.reloadAssisted()
	case actedMsg:
		// The next survey shows the result. An activation wrote where it landed
		// through the ledger, so the surface takes state in.
		// One that ended well says nothing of another press's failure, which
		// stays until the next key.
		if msg.err != nil {
			m.err = msg.err
		}
		// What opened reads as stopped until a survey has seen it, so the sign of a
		// go that ran long enough for one stands until a survey that starts from now
		// on has. The popup asks
		// for none: it is on its way off the screen, and a survey between its hide
		// and its raise would take the desktop for what hid it.
		var follow tea.Cmd
		surveys := msg.err == nil && !m.popup
		if surveys && m.sched.owe() {
			follow = m.Survey()
		}
		at := slices.IndexFunc(m.goes, func(g going) bool { return g.id == msg.id })
		if surveys && msg.opened && at >= 0 && m.lasts(m.goes[at]) {
			m.goes = slices.Clone(m.goes)
			m.goes[at].ended = time.Now() // the clock of surveyMsg.asked
			follow = tea.Batch(follow, tea.Tick(m.signHold, func(time.Time) tea.Msg { return goGoneMsg{msg.id} }))
		} else {
			m.goGone(msg.id)
		}
		m.takeState()
		// A press that brought a target or an agent to the front is done
		// with the popup: it leaves the screen, and with it the refresh. A
		// failure stays on the screen to be read, and a raise, a press, a click
		// or a wheel turn since the go is the user's next errand: a delete
		// asked after it keeps the popup up to be answered. A press of the key
		// since the go, a raise or a switch, asked for the popup back, so the
		// popup is raised again
		// over the window the go brought up, and the keys typed next reach
		// the popup. After any other errand the user may have moved to
		// another window on purpose, so the popup is left where it is.
		if msg.err == nil && m.popup && !m.sched.hidden {
			switch {
			case msg.errands == m.errands:
				return m, m.hide(true)
			case m.raisedAt > msg.errands:
				return m, m.raiseAgain()
			}
		}
		return m, follow
	case goGoneMsg:
		m.goGone(msg.id)
		return m, nil
	case backMsg:
		return m.back(msg)
	case checkedMsg:
		return m.checked(msg)
	case pausedMsg:
		return m.pausedAnswer(msg)
	case savedMsg:
		return m.saved(msg)
	case restoredMsg:
		return m.restored(msg)
	case plannedMsg:
		return m.planned(msg)
	case shutdownMsg:
		return m.shutDown(msg)
	case asksMsg, liftedMsg:
		return m, nil
	case shutQuitMsg:
		return m.shutQuit()
	case closePlannedMsg:
		return m.closePlanned(msg)
	case ledgerMsg:
		return m.ledgerWritten(msg)
	case progressMsg:
		return m.progressed(msg)
	case curtainMsg:
		return m.curtained(msg)
	case clonedMsg:
		return m.cloned(msg)
	case keyPress:
		m.acted()
		return m.keyIn(msg)
	case tea.ColorProfileMsg:
		m.profile = msg.Profile
		m.applyTheme(*m.theme)
		return m, nil
	case tea.KeyboardEnhancementsMsg:
		m.unfolds = msg.SupportsKeyDisambiguation()
		m.setKeys()
		return m, nil
	case tea.PasteMsg:
		m.acted()
		return m.keyIn(pastedText(msg.Content))
	case clipboardMsg:
		// The cursor can be in another field since then, or the screen closed:
		// the text was meant for the field it was asked in.
		if m.moves != msg.moves {
			return m, nil
		}
		if msg.err != nil {
			m.err = fmt.Errorf("paste: %w", msg.err)
			return m, nil
		}
		paste := pastedText(msg.text)
		paste.after = &msg.after
		return m.keyIn(paste)
	case tea.MouseMsg:
		switch msg.(type) {
		case tea.MouseClickMsg:
			m.acted()
			m.moves++
			// The first click of a double click on Not now, which confirms it.
			// A click on the row the cursor is on changes nothing.
			if at := msg.Mouse(); m.quitAgain && m.screen == m.resume && m.hoverAt(at.X, at.Y).is(hoverChoice, m.resume.row) {
				m.quitWarned.acts = m.acts
			}
		case tea.MouseWheelMsg:
			m.acted()
		}
		if m.walking() || m.quits {
			m.press, m.sel = nil, selection{}
			return m, nil
		}
		return m.mouse(msg)
	}
	// A blink is a field's own timer message; the field it is not for
	// ignores it.
	var cmds [3]tea.Cmd
	m.input, cmds[0] = m.input.Update(msg)
	m.ainput, cmds[1] = m.ainput.Update(msg)
	m.agents.query, cmds[2] = m.agents.query.Update(msg)
	return m, tea.Batch(cmds[:]...)
}

// acted counts a press, a paste, a click or a wheel turn: an errand that the
// person meant for this surface.
func (m *Model) acted() {
	m.underWait, m.quitAgain = m.waitShown(), m.quitWarningLine() != ""
	m.errands++
	m.acts++
}

// keyIn is a press or a paste, which a drag in progress holds back.
func (m Model) keyIn(msg keyPress) (tea.Model, tea.Cmd) {
	m.copied, m.said, m.closeNote = 0, "", heldNote{}
	away := m.rowAway()
	m.detailRead = false
	// The logs key opens the logs on what the footer shows, and hides it there.
	if !key.Matches(msg, m.keys.Logs) {
		m.hush()
	}
	if m.walking() {
		return m.lockedKey(msg)
	}
	if key.Matches(msg, m.keys.Quit) && !m.quits && m.holdsQuit(m.keys.Quit) {
		return m, nil
	}
	switch {
	case m.ending() && key.Matches(msg, m.keys.Quit):
		if m.quits {
			return m, m.quit()
		}
		cmd := m.quitOnceDone()
		return m, cmd
	case m.quits:
		return m, nil
	case m.sel.active:
		return m.selectingKey(msg)
	case away && key.Matches(msg, m.keys.Enter, m.keys.Close):
		return m, nil
	}
	return m.key(msg)
}

// keep holds the parts of state the surface reads between refreshes. The
// surface writes no state itself: the core and internal/app write it through
// the ledger. A state file that cannot be read is the state the ledger read
// last, and one that cannot be written costs the next keypress a fallback,
// not the surface, so the ledger logs it and nothing is shown.
//
// The start dialog goes once its shutdown is no longer on record: something
// opened since, and a restore over it is what the dialog must never offer. It
// comes up for a shutdown this surface has not offered yet - the first state it
// reads, or a `revier shutdown` run elsewhere while it stays on the screen -
// but only over the plain surface: a screen, a query, a question or a walk the
// user is in is left alone, and the next state read after it offers the dialog.
// A shutdown already offered is not offered again, so a user whose restore of it
// could not start is not asked twice. A dialog up for an older
// shutdown is put up again for the newer one, so it never offers a session no
// shutdown on record saved. A dialog under the logs screen is the dialog: Esc
// goes back to what it became. Esc on the sessions screen the dialog opened goes
// back to it only while its offer stands. The dialog after an end with no
// shutdown has no record to go with, so only a choice takes it down; held back
// from a surface that is not plain, it too comes up at the next state read that finds the
// surface plain, unless a shutdown recorded since, or a restore or a save made
// since, has taken its place. One on record goes, up or held, once its record ends,
// as the shutdown's dialog does. It comes up at a start and at a raise of the popup
// alone: another surface can put it on record, and a surface that runs then keeps
// its list under the person's hands.
func (m *Model) keep(st *state.State) {
	m.bound, m.pending, m.late = st.Bound, st.Launch, st.Late
	m.onRecord = st.ShutDown != nil || st.Unclean != nil
	if m.onRecord {
		// The shutdown took what was last seen off the disk, so the next
		// survey after it ends writes again, also when it sees the same set.
		m.seen, m.shrink = session.Session{}, session.Session{}
	}
	if sd := st.ShutDown; sd != nil && m.uncleanOffer != nil && sd.At.After(m.uncleanOffer.at) {
		m.uncleanOffer = nil
	}
	if sd := st.ShutDown; sd != nil && !sd.At.Equal(m.resume.at) && (m.plain() || m.under() == m.resume) {
		logs := m.screen == m.logs
		m.openResume(*sd, false)
		if logs {
			m.screen = m.logs
		}
	}
	// The offer ends with its record, wherever its dialog stands. One that a newer
	// shutdown replaced comes up as a new one does, on the plain surface.
	if sd := st.ShutDown; m.resume.ended(st) || sd == nil && !m.resume.unclean || sd != nil && !sd.At.Equal(m.resume.at) {
		if m.under() == m.restoreAsk && m.restoreAsk.back == m.resume {
			m.said = "the offer to restore ended: something else was opened or shut down"
		}
		m.dropOffer(nil)
	}
	if m.uncleanOffer != nil && m.uncleanOffer.ended(st) {
		m.uncleanOffer = nil
	}
	m.offerUnclean()
}

// dropOffer puts the screen to in the place of the start dialog, and takes the
// dialog out of the way back from the sessions screen. A restore confirm that the
// dialog opened gives its place to the sessions screen: on the project list an
// Enter on its way would open a project, and an Esc quit.
func (m *Model) dropOffer(to screen) {
	m.sessions.back = nil
	switch up := m.under(); {
	case up == m.resume:
		m.setUnder(to)
	case up == m.restoreAsk && m.restoreAsk.back == m.resume:
		m.setUnder(m.sessions)
	}
}

// under is the screen the user is on, or the one the logs screen stands
// over: an answer for that screen is still its own.
func (m Model) under() screen {
	if m.screen == m.logs {
		return m.logs.from
	}
	return m.screen
}

// setUnder replaces the screen the user is on, or the one the logs screen
// stands over, which Esc then goes back to.
func (m *Model) setUnder(s screen) {
	if m.screen == m.logs {
		m.logs.from = s
		return
	}
	m.screen = s
}

// plain reports the surface itself, with nothing the user is in the middle
// of: no screen over it, no query on either list or on the pane's agents, no
// question, and no walk.
func (m *Model) plain() bool {
	agentQuery := m.afilter != "" || (m.agents.shown && m.agents.filter != "")
	return m.screen == nil && m.filter == "" && !agentQuery && m.confirm == "" && !m.walking()
}

// offerResume puts the start dialog up on the raise of the popup when a full
// shutdown is on record, or an end with no shutdown.
// `revier shutdown` records one
// while the popup is hidden: the popup outlives that shutdown. The raise is a
// new errand, so it offers the dialog at once and over any screen, also a
// shutdown the popup offered before; a refresh offers only one it has not
// (keep). A walk that runs keeps its screen, and so does a pause: a second one
// opened from the dialog would end with the first one's answer.
func (m *Model) offerResume() {
	if m.walking() || m.pause.asking {
		return
	}
	switch st := m.core.Ledger.State(); {
	case st.ShutDown != nil:
		m.openResume(*st.ShutDown, true)
	case st.Unclean != nil:
		m.showResume(m.setAside(*st.Unclean), true)
		m.uncleanOffer = nil
	}
}

// takeState takes the ledger's state into the surface: what an activation
// wrote, before the next survey would.
func (m *Model) takeState() {
	m.keep(m.core.Ledger.State())
}

// sorted puts projects whose agents wait for the user first, then the
// running ones, and otherwise keeps config order, so rows move only when a
// project starts, stops or an agent's state changes. Running above stopped is the picker's order
// (os_list_json.py sorts on it too): with ninety projects the handful that are
// open are what a search is almost always for. A project keeps its place while
// a host of it does not answer (recall).
func (m Model) sorted(views []revier.ProjectView) []revier.ProjectView {
	type row struct {
		view revier.ProjectView
		need int
	}
	rows := make([]row, len(views))
	for i, v := range views {
		rows[i] = row{v, need(m.recall(v))}
	}
	slices.SortStableFunc(rows, func(a, b row) int { return a.need - b.need })
	out := make([]revier.ProjectView, len(rows))
	for i, r := range rows {
		out[i] = r.view
	}
	return out
}

// need is the group sorted puts a project in, the one that needs the user
// most first: the groups of waits, then the projects held here, then the
// rest. A query keeps its rows in these groups too (ranked).
func need(v revier.ProjectView) int {
	if w, ok := waitGroup(v); ok {
		return w
	}
	if v.Held() {
		return len(waitOrder)
	}
	return len(waitOrder) + 1
}

// waitOrder is the states that wait for the user, the most urgent first.
var waitOrder = []revier.Status{revier.StatusBlocked, revier.StatusError, revier.StatusDone}

// waitGroup is the place in waitOrder of the most urgent state among the
// project's agents, and false when none of them waits for the user.
func waitGroup(v revier.ProjectView) (int, bool) {
	worst, _ := core.Worst(v.Agents)
	i := slices.Index(waitOrder, worst.Status)
	return i, i >= 0
}

// key routes a press. Everything the surface owns is matched here, and only
// what is left over reaches the list - which is why every printable rune is a
// filter character and never a list command: the surface filters as you type,
// so no letter can be a shortcut.
func (m Model) key(msg keyPress) (tea.Model, tea.Cmd) {
	if m.confirm != "" {
		return m.confirmDelete(msg)
	}
	// After a full shutdown any key quits at once; a screen opened then
	// would close with the surface a moment later.
	if key.Matches(msg, m.keys.Logs) && m.screen != m.logs && !m.shut.quitting {
		m.moves++
		return m.openLogs()
	}
	if s := m.screen; s != nil {
		sf, typed := m.surface(), false
		sf.typed = &typed
		res, cmd := s.key(sf, msg)
		if !typed {
			m.moves++
		}
		return m.take(res, cmd)
	}
	if key.Matches(msg, m.keys.Filter) {
		return m.openFilter()
	}
	if m.agents.shown {
		return m.agentsKey(msg)
	}
	m.err = nil
	// A key of a target that the terminal delivers as pressed comes before
	// every meaning of the key it folds to.
	if msg.exact != "" {
		return m.goChord(msg.exact)
	}
	if by, ok := m.keys.move(msg, m.page); ok {
		m.moveCursor(by)
		return m, nil
	}
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, m.quit()
	case switches(msg):
		return m.switchList()
	case key.Matches(msg, m.keys.Back):
		switch {
		case m.barTurned():
			m.barTurn = 0
		case m.field() != nil && m.field().Value() != "":
			m.query(m.focus, "")
		case m.focus != focusList:
			m.toList()
		default:
			cmd := m.leave()
			return m, cmd
		}
		return m, nil
	case key.Matches(msg, m.keys.Enter):
		return m.enter()
	case key.Matches(msg, m.keys.Next):
		return m.step(1)
	case key.Matches(msg, m.keys.Prev):
		return m.step(-1)
	case key.Matches(msg, m.keys.Edit):
		return m.openProject()
	case key.Matches(msg, m.keys.Close) && atEnd(m.field()) && m.onClone():
		return m.cancelClone(), nil
	case key.Matches(msg, m.keys.Close) && atEnd(m.field()):
		return m.askClose()
	case key.Matches(msg, m.keys.Delete):
		return m.askDelete()
	case key.Matches(msg, m.keys.Targets):
		if len(m.targetRows()) > 0 {
			return m.focusOn(focusTargets), nil
		}
		return m, nil
	}
	if next, cmd, ok := m.barKey(msg); ok {
		return next, cmd
	}
	// A target key names a target of the highlighted project wherever the
	// cursor is; it does not read the pane's cursor.
	if next, cmd, ok := m.targetKey(msg); ok {
		return next, cmd
	}
	// The targets have no query: a letter typed there filters nothing.
	if m.focus != focusTargets && promptKey(msg) {
		return m.edit(msg)
	}
	return m, nil
}

// selected is the project under the cursor.
func (m Model) selected() (revier.ProjectView, bool) {
	it, ok := m.plist.SelectedItem().(projectItem)
	if !ok {
		return revier.ProjectView{}, false
	}
	return it.view, true
}

func (m Model) project(name revier.ProjectName) (core.Project, bool) {
	return core.ProjectNamed(m.projects, name)
}

// targetRow is one row of the pane's Targets section. A tab is last when it
// ends its container's branch.
type targetRow struct {
	target     revier.TargetView
	kind       targetKind
	last       bool
	unsurveyed bool // no survey has looked for it (Model.lookedFor)
	opening    bool // a go to it runs, long enough to show (Model.opening)
}

// allRows is a move past either end of any section, which the cursor stops
// at: what home and end move by.
const allRows = 1 << 30

// move is how many rows a movement key moves a cursor. page is how many rows
// of the section are on the screen from the cursor's, down for 1 and up for
// -1, and is asked only for a page key.
func (k keyMap) move(msg keyPress, page func(dir int) int) (int, bool) {
	switch {
	case key.Matches(msg, k.Up):
		return -1, true
	case key.Matches(msg, k.Down):
		return 1, true
	case key.Matches(msg, k.PageUp):
		return -page(-1), true
	case key.Matches(msg, k.PageDown):
		return page(1), true
	case key.Matches(msg, k.Home):
		return -allRows, true
	case key.Matches(msg, k.End):
		return allRows, true
	}
	return 0, false
}

// moveCursor moves the cursor of the section it is in by rows.
func (m *Model) moveCursor(by int) {
	switch m.focus {
	case focusTargets:
		m.tcursor = clampRow(m.tcursor+by, len(m.targetRows()))
	case focusAgents:
		m.pickAgent(m.acursor + by)
	case focusList:
		if m.hint() {
			m.body.SetYOffset(m.body.YOffset() + by)
			return
		}
		moveRow(&m.plist, by)
	}
}

// moveRow moves a list's cursor by rows.
func moveRow(l *list.Model, by int) {
	l.Select(clampRow(l.Index()+by, len(l.VisibleItems())))
}

// clampRow keeps a cursor on one of n rows, stopping at the first and the
// last.
func clampRow(i, n int) int {
	return min(max(i, 0), max(n-1, 0))
}

// page is how many rows of the section the cursor is in are on the screen
// at once, down for 1 and up for -1: what page up and page down move by.
func (m Model) page(dir int) int {
	switch m.focus {
	case focusTargets:
		return max(m.detail.Height(), 1) // a target is one line
	case focusAgents:
		return m.agentsOnPage(dir)
	}
	return m.listPage()
}

// listPage is how many rows of the list in view the body shows at once. A text
// longer than the body has a line less, also at its end: the page before the
// end has the mark that says more is below on its last line.
func (m Model) listPage() int {
	if m.screen != nil && m.shape().list == nil && m.bodyScrolls() {
		_, h := m.inner()
		return h - 1
	}
	return max(m.body.Height()/m.itemHeight(), 1)
}

// agentsOnPage is how many agent rows past the cursor fit on the pane, below
// it for 1 and above it for -1. An agent's row is as tall as what it is on
// needs, and a line under that where it works in a worktree or has a name, so
// rows are not lines.
func (m Model) agentsOnPage(dir int) int {
	n, room := 0, m.detail.Height()
	for i := m.acursor + dir; i >= 0 && i < len(m.alines); i += dir {
		room -= m.alines[i].end - m.alines[i].start
		if room < 0 {
			break
		}
		n++
	}
	return max(n, 1)
}

// targetRows is the pane's Targets section: every target, each tab under the
// target it is inside.
func (m Model) targetRows() []targetRow {
	v, ok := m.selected()
	if !ok {
		return nil
	}
	p, _ := m.project(v.Project.Name)
	rows, opening := treeRows(v.Targets, p.Targets), m.opening(v.Project.Name)
	for i := range rows {
		rows[i].opening = slices.Contains(opening, rows[i].target.Name)
		rows[i].unsurveyed = !m.lookedFor(v.Project.Name, rows[i].target.Name)
	}
	return rows
}

// enter acts on the row under the cursor, by key or by double click.
func (m Model) enter() (Model, tea.Cmd) {
	if m.agents.shown {
		cmd := m.agents.goSelected(m.surface())
		return m, cmd
	}
	return opened(m.act())
}

// opened ends the search once a press has something to run: Enter, a double
// click, a click on a pane row or a target key. The query was the way to what
// now opens, so the surface comes back with empty fields. The search ends also
// when the run fails later; the failure is said in the footer.
func opened(m Model, cmd tea.Cmd) (Model, tea.Cmd) {
	if cmd != nil {
		m.endSearch()
	}
	return m, cmd
}

// act on the list opens the project: its home target, the same
// run-or-raise `revier go home` does. Searching for a project is almost always
// to get to it, so the targets are the detour and get the other key. A
// project with no home target has nothing to open, so Enter moves the cursor
// to its targets instead. In the pane, Enter runs the target under the
// cursor, or brings the agent under it to the front.
//
// A project whose directory is not on this machine is cloned first, when its
// file says from where, as `revier open` does. Nothing of a project whose
// clone runs opens (stillCloning).
func (m Model) act() (Model, tea.Cmd) {
	if next, refused := m.cloneRefused(); refused {
		return next, nil
	}
	switch m.focus {
	case focusTargets:
		cmd := m.goRow(m.tcursor)
		return m, cmd
	case focusAgents:
		return m, m.goAgentRow(m.acursor)
	}
	v, ok := m.selected()
	if !ok {
		return m, nil
	}
	p, ok := m.project(v.Project.Name)
	if !ok {
		return m, nil
	}
	// What Enter does is the core's decision, the one `revier open` makes; the
	// surface renders it. A project with no home has nothing to open, so the
	// cursor goes to what it does have, with the reason in the footer.
	home, _ := p.Home()
	open, err := core.Open(p, func() (bool, error) {
		// The last survey's word. A home its host could not list is
		// neither running nor stopped, and the refusal says why.
		for _, tv := range v.Targets {
			if tv.Name == home.Name && tv.Unknown != "" {
				return false, errors.New(tv.Unknown)
			}
		}
		return v.Running, nil
	})
	if err != nil {
		m.err = err
		// The file's refusal starts with its whole path, which failOn drops.
		if p.Invalid != nil && errors.Is(err, p.Invalid) {
			m.err = failOn("open", p, err)
		}
		if errors.Is(err, core.ErrNoHome) {
			return m.focusOn(focusTargets), nil
		}
		return m, nil
	}
	if open == core.OpenClone {
		return m.clone(p)
	}
	cmd := m.goTarget(p, home.Name)
	return m, cmd
}

// goRow run-or-raises the target of one row of the pane.
func (m *Model) goRow(i int) tea.Cmd {
	rows := m.targetRows()
	if i < 0 || i >= len(rows) {
		return nil
	}
	v, _ := m.selected()
	p, ok := m.project(v.Project.Name)
	if !ok {
		return nil
	}
	return m.goTarget(p, rows[i].target.Name)
}

// goTarget is one activation, the whole run-or-raise as core.ActivateWaiting
// walks it against the state on disk: the launch is written before the wait
// for its window, so a second press - here or on a desktop key - finds it
// and does not launch again, and the ref it lands on is written after. A
// command target's run is written after it ends, for the second press's
// toggle. The wait runs in the command, off the update loop, so the surface stays live.
// Enter on a row of the pane and a target key on the list are the same
// operation, so they are the same command.
func (m *Model) goTarget(p core.Project, name revier.TargetName) tea.Cmd {
	return m.goTargetPressed(p, name, m.errands, m.now())
}

// goTargetPressed is goTarget for a go pressed when Model.errands was
// errands. since is when what it goes on with was at work first (going).
func (m *Model) goTargetPressed(p core.Project, name revier.TargetName, errands int, since time.Time) tea.Cmd {
	m.lastGo++
	c, id := m.core, m.lastGo
	m.goes = append(slices.Clone(m.goes), going{id: id, project: p.Name, target: name, since: since}.surveyed(m.views))
	return tea.Batch(m.startSpin(), func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*core.BindWait)
		defer cancel()
		_, res, err := c.ActivateWaiting(ctx, p, name, nil)
		if !refused(p, err) {
			what := "go to " + string(name)
			if home, ok := p.Home(); ok && home.Name == name {
				what = "open"
			}
			err = failOn(what, p, err)
		}
		return actedMsg{err: err, errands: errands, id: id, opened: res.Launched || res.ComingUp}
	})
}

// openingHome reports a project whose workspace a go shown opens: one to its home
// or to a tab inside it.
func (m Model) openingHome(project revier.ProjectName) bool {
	p, _ := m.project(project)
	home, ok := p.Home()
	opening := m.opening(project)
	return ok && slices.ContainsFunc(p.Targets, func(t revier.Target) bool {
		return slices.Contains(opening, t.Name) && (t.Name == home.Name || t.Runtime != nil && t.Runtime.Inside == home.Name)
	})
}

// goGone takes the go id out.
func (m *Model) goGone(id int) {
	m.goes = slices.DeleteFunc(slices.Clone(m.goes), func(g going) bool { return g.id == id })
}

// shownGoes is the goes that have run long enough to show, to a target not known to
// run.
func (m Model) shownGoes() []going {
	return slices.DeleteFunc(slices.Clone(m.goes), func(g going) bool { return g.runs || !m.lasts(g) })
}

// lasts reports a go that has run long enough to show.
func (m Model) lasts(g going) bool { return m.now().Sub(g.since) >= goShows }

// opening is the targets of a project that a go shown opens.
func (m Model) opening(project revier.ProjectName) []revier.TargetName {
	var out []revier.TargetName
	for _, g := range m.shownGoes() {
		if g.project == project {
			out = append(out, g.target)
		}
	}
	return out
}

// busy is the projects revier is at work on, whose rows show the spinner in
// place of the mark: the one a clone runs for, and those of the goes shown.
func (m Model) busy() map[revier.ProjectName]bool {
	busy := map[revier.ProjectName]bool{}
	if m.cloning != "" {
		busy[m.cloning] = true
	}
	for _, g := range m.shownGoes() {
		busy[g.project] = true
	}
	return busy
}

// anySpins reports a spinner on the surface: an agent in a turn anywhere,
// which every row that counts one draws, and so does the pane, a program at
// work, which the pane draws on its row among the Programs, or a close
// walk that runs, whose pane draws it on the step it runs or waits for, or a
// save from the sessions screen, whose footer and empty list draw it, or a pause
// that runs, whose plan keeps the agents it asks as they were, or a clone or a go,
// which its project's row draws. A go too young to show counts: the frames are
// what shows it in time.
// A walk ends no survey, so without it a walk where no agent works stood on
// one frame from its first step to its last.
func (m Model) anySpins() bool {
	if m.shut.running || m.ending() || m.cloning != "" || len(m.goes) > 0 {
		return true
	}
	for _, v := range m.views {
		if working(v) {
			return true
		}
	}
	return false
}

// working reports an agent of the project in a turn, or a program of it at
// work.
func working(v revier.ProjectView) bool {
	for _, a := range v.Agents {
		if a.State.Status == revier.StatusWorking {
			return true
		}
	}
	for _, p := range v.Programs {
		if status, _ := p.Status.Status(); status == revier.StatusWorking {
			return true
		}
	}
	return false
}

// redrawSpin redraws what a spinner frame changes, and nothing else: the
// rows while one on the screen has a working agent or program or is busy, the pane
// while its project has one or a target that opens, the shutdown pane alone while a close walk runs,
// and the plan of a pause, a close or a restore that holds a working agent. A
// frame comes eight times a second, and a working agent behind the filter or a
// dialog would otherwise rebuild the whole surface for no glyph.
func (m *Model) redrawSpin() {
	if m.shut.running && m.screen == m.shut {
		m.syncDetail()
		return
	}
	if m.screen == m.pause && m.pause.works() || m.screen == m.shut && m.shut.works() {
		// The plan is in the pane, or under the choices where there is none.
		if m.paneCols() > 0 {
			m.syncDetail()
		} else {
			m.syncBody()
		}
		return
	}
	if m.screen == m.sessions || m.screen == m.restoreAsk {
		if m.sessions.works(m.views) {
			m.sessions.framed = true
			m.syncDetail()
			m.sessions.framed = false
		}
		return
	}
	// Every working agent on the agent list is a row with the spinner, and
	// the pane's head carries it for the one under the cursor.
	if m.agents.shown && m.screen == nil {
		for _, item := range m.agents.list.VisibleItems() {
			if it, ok := item.(agentItem); ok && it.agent.State.Status == revier.StatusWorking {
				m.syncBody()
				break
			}
		}
		if it, ok := m.agents.selected(); ok && it.agent.State.Status == revier.StatusWorking {
			m.syncDetail()
		}
		return
	}
	if m.hasRows() {
		busy := m.busy()
		for _, item := range m.bodyList().VisibleItems() {
			if row, ok := item.(projectItem); ok && (working(row.view) || busy[row.view.Project.Name]) {
				m.syncBody()
				break
			}
		}
	}
	if v, ok := m.selected(); ok && m.screen == nil && (working(v) || len(m.opening(v.Project.Name)) > 0) {
		m.syncDetail()
	}
}

// startSpin starts the spinner when something spins (anySpins), where somebody
// watches.
func (m *Model) startSpin() tea.Cmd {
	if m.spinning || m.sched.hidden || m.sched.blurred || !m.anySpins() {
		return nil
	}
	m.spinning = true
	return m.spin()
}

// spun is the theme with the working glyph at the current spinner frame, for
// the rows and the pane. Without the focus the spinner stands, and a working
// agent shows the theme's own glyph.
func (m Model) spun() theme.Theme {
	th := *m.theme
	if len(th.Spinner) > 0 && !m.sched.blurred {
		th.Glyphs.Working = th.Spinner[m.frame%len(th.Spinner)]
	}
	return th
}
