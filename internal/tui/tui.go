// Package tui is the one surface: every project with its agent state, sorted
// so the ones needing attention come first, and beside it a pane with the
// project's targets, attached instances and agents, and the terminal of one of
// its agents, mirrored. Tab moves the cursor between the projects and the
// agents, and alt+t to the targets. Enter activates. It is the picker and the
// monitor at once. The key that opens it puts a
// second list in the first one's place: every agent of every project, with
// the terminal of the one under the cursor mirrored beside it as the project
// pane mirrors it.
//
// The dialogs are here too: the screens that stand over the surface, which
// the dialog type lists, the config screen among them. So is the curtain's
// screen, a model of its own that NewCurtain builds: it runs in a window of
// its own on each monitor while a full shutdown or a restore from the popup
// runs.
//
// Every project, target and agent it draws comes from core.SurveyLocal,
// refreshed on a timer that never overlaps itself and that slows down while
// the terminal has no focus, with what core.PollRemotes last brought
// from the linked hosts laid over it, and every action goes through
// the same core paths the CLI commands use. The three reads outside that path
// are core.Details, when an agent spoke last and what it said, which
// the surface asks for on its own and no survey carries, core.Screen, the
// mirror's, and the [[status]] commands, which it runs on a timer of their
// own.
//
// It is also where claim-on-appear runs, because it is the one long-lived
// process: successive surveys are diffed, and a window that opens shortly
// after a launch is claimed within two refresh intervals. State is re-read on
// every refresh, because the launch that starts the clock is written by
// another process.
package tui

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net"
	"os/exec"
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

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/logging"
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

// dialog is a screen standing over the surface: the remote screen, the
// new-project field, the sessions screen, the config screen, the help screen,
// the shutdown confirm, the project screen, the start dialog after a full
// shutdown, or the logs screen, which stands over any of them. A screen's
// step is the screen's own. dialogNone is the surface itself, which is where
// it is nearly always.
type dialog int

const (
	dialogNone dialog = iota
	dialogLink
	dialogNew
	dialogConfig
	dialogHelp
	dialogSessions
	dialogShutdown
	dialogProject
	dialogResume
	dialogLogs
	dialogFilter
	dialogPause
	dialogRestore
)

// hasRows reports a screen whose body is list rows: what a click selects and
// the wheel moves through. Every other screen stands over the project list
// with text of its own, and a press must not reach a row nobody can see.
func (m Model) hasRows() bool {
	switch m.dialog {
	case dialogNone:
		return true
	case dialogSessions:
		return !m.sessions.naming
	case dialogLink:
		return m.link.list() != nil
	case dialogLogs:
		return !m.logs.reading
	}
	return false
}

// hasPane reports a screen with the detail pane beside it. The help, config,
// logs, new and filter screens are about no project, and the project screen
// is the project's own, so they take the whole width: a new project's pane
// had nothing to show, and the split cut its sentences.
func (d dialog) hasPane() bool {
	return d != dialogHelp && d != dialogConfig && d != dialogProject && d != dialogLogs && d != dialogNew && d != dialogFilter
}

// Model is the bubbletea model. Construct it with New.
type Model struct {
	core       *core.Core
	projects   []core.Project
	assistant  core.Project // the built-in project alt+a raises, kept over a reload; zero when the surface was given none
	stateRoot  string
	configRoot string // where config.toml, tags.md and the project files are
	actions    []config.Action
	shared     []map[string]any // every [[target]] of config.toml, refused ones included, as the config screen edits them
	named      []map[string]any // every [[agent]] of config.toml, which no screen edits
	usable     config.Inherited // shared and agents without the ones config.toml's rules refuse, as a project file gets them
	refresh    time.Duration
	status     statuses
	now        func() time.Time     // the clock the double-click window, a host's gap and a launch's claim are measured on; a test sets it
	closeWait  time.Duration        // how long a shutdown waits for what it closed to go; a test shortens it
	mirrorGap  time.Duration        // how often the mirror reads the panel with the focus; a test shortens it
	theme      *theme.Theme         // the palette and glyphs, held by pointer as the large screens are
	profile    colorprofile.Profile // the colours the terminal shows, which the theme is drawn in
	frame      int                  // the spinner frame a working agent shows
	spinning   bool                 // whether a spin tick is out, so a survey starts no second one

	views    []revier.ProjectView // the ones that wait for the user first, then config order
	surveyed bool                 // whether a survey has answered: the counts are real
	attached map[revier.ProjectName][]revier.TargetRef
	bound    map[revier.ProjectName]core.Bindings // where targets last landed, from state
	pending  *state.Launch                        // the launch still coming up, from state
	late     []state.Launch                       // the late launches still awaiting a window, from state
	// Two failures, because they end differently. err is what a key or an
	// activation ran into, and it stays until the next key: a refusal that
	// the next refresh wiped would be on screen for under a second.
	// surveyErr is the last refresh's, and the next refresh replaces it.
	err        error
	errAt      time.Time // when err was set: the logs screen opens on the newest line this process wrote at or before it
	surveyErr  error
	focus      focus
	tcursor    int                // the target row the pane's cursor is on
	tlines     []int              // the pane line each target row is on, for the cursor and a click
	acursor    int                // the agent row the pane's cursor is on
	aorderAt   time.Time          // the moment the pane last ordered its agent rows at: a press acts on the rows as drawn, not as a cache gone cold since reorders them
	afilter    string             // the query over the agent rows
	ainput     textinput.Model    // the agent query, with its own cursor
	alines     []lineSpan         // the pane lines each agent row takes, for the cursor and a click
	afield     int                // the pane line the agent query is on, -1 with no Agents section
	actionsAt  int                // the agent list's pane line its Actions stand on, -1 with none
	copyAt     []copySpot         // the copy buttons of the agent list's pane
	tagspan    lineSpan           // the pane lines of the tags row while a click on it opens or closes it, empty otherwise
	tagsOpen   bool               // the tags row shows every tag, one to a line
	before     revier.ProjectName // the project the cursor was on when the query began, for when it is cleared
	confirm    revier.ProjectName // the project a delete is waiting on an answer for
	ctarget    revier.TargetName  // the target of confirm whose entry the delete removes, empty for the file
	dialog     dialog             // the screen standing over the surface
	shut       shutdown           // the shutdown confirm, while it is up
	pause      pauseScreen        // the pause confirm, while it is up
	restoreAsk restoreConfirm     // the restore confirm, while it is up
	resume     resumeScreen       // the start dialog, while it is up (resume.go)
	width      int
	height     int

	// The project list. Cursor, paging and filtering are the component's;
	// the order of the rows a query leaves is ranked's, and what a row looks
	// like is the delegate's.
	plist        list.Model
	filter       string // the query, held here so a refresh can re-apply it
	keys         keyMap
	help         help.Model
	detail       viewport.Model
	detailMore   bool                             // the project pane holds more below than it shows, and its last line says so
	bodyMore     bool                             // the text the reader scrolls in the rows' place holds more below than the body shows, and its last line says so
	shown        revier.ProjectName               // the project the pane holds, so a new one starts at its top
	tkeys        map[core.Chord]revier.TargetName // press to target name, over every project
	unfolds      bool                             // the terminal reports key disambiguation, so a target key binds its chord as pressed
	consoleF     bool                             // the Linux console's start of F1 to F5 came, so the next press is the key's letter
	start        revier.ProjectName               // the project to open on, from the working directory
	placing      bool                             // the cursor was put on the starting project; the next body sync places the list around it
	popup        bool                             // the surface is the popup: Esc or the desktop hides it, and the next press raises it
	switchSocket net.Listener                     // the popup's socket, where the second press of the desktop's key arrives; nil for none
	pick         popupPick                        // what `revier popup` asked the popup to open on, until it shows it (popuppick.go)
	raisedOver   revier.ProjectName               // the project of the window the key that raises the hidden popup was pressed over, until the raise opens on it
	raisedOn     revier.ProjectName               // the project the last raise opened on, listed whatever the filter says until a raise opens on another or the filter changes
	shifted      bool                             // a reload moved the cursor's row; the next body sync places the list around it if the row left the view
	endHung      func()                           // ends the host command of a step that hangs, as the second ctrl+c quits; nil to leave it
	curtain      curtainArgv                      // the launch of a curtain a full shutdown or a restore runs under; nil for none
	curtainLift  time.Duration                    // how long the curtains show a walk that went well; a test shortens it
	hidden       bool                             // the popup is off the screen; nothing surveys until it is raised, unless a launch is coming up
	errands      int                              // the raises, presses, pastes, clicks and wheel turns so far; a go hides the popup only when none came since its own press
	raisedAt     int                              // errands at the last press of the popup's key, a raise or a switch; a go pressed before it brings the popup back when it lands
	raises       int                              // the times the popup was raised; a close a del planned before the last raise asks nothing
	idle         bool                             // a survey waits for the files read again: the chain ended while hidden, or a raise or a focus regained dropped its tick
	blurred      bool                             // the terminal said its window lost the focus; the surface refreshes slowly until it is back
	look         int                              // the blurs, focuses, hides and restores ended so far; a survey listed before the last says nothing of a hide by the desktop
	surveying    bool                             // a survey is out, so a focus regained starts no second one
	chain        int                              // the number of the refresh tick that is out; an older one is dropped
	local        core.Report                      // the last survey of this machine, with no host's answer laid over
	answers      core.RemoteAnswers               // what the linked hosts said last
	polling      []string                         // the linked hosts that are being asked
	rounds       map[string]time.Time             // when each linked host was last asked; one not in it is asked at the next survey
	failed       map[string]int                   // the rounds in a row each linked host gave no answer to
	cloneFailed  map[revier.ProjectName]cloneFail // the last clone of each project that failed, until one succeeds
	cloning      revier.ProjectName               // the project a clone runs for, which the footer names until it ends
	stopClone    context.CancelFunc               // ends the clone that runs; nil once del asked it to end, while git cleans up
	cloneErrands int                              // errands at the Enter that started the clone; the go after the clone carries it, as a go carries its press's
	life         context.Context                  // ends when the surface does, and the clone that runs with it
	onTop        bool                             // the cursor is on the top row by nobody's choice, and stays on it until every linked host has answered
	seen         session.Session                  // what the surface last wrote as what it saw (seen.go)
	shrink       session.Session                  // a survey that holds less than seen, written when the next survey agrees
	checking     bool                             // the check for an end with no shutdown is out
	recovered    bool                             // that check has answered, so what the surface sees is written
	uncleanOffer *resumeScreen                    // the dialog that check offers, until the surface is plain to show it
	onRecord     bool                             // a full shutdown, or an end with no shutdown set aside, is on record, from state: what is seen is not written
	input        textinput.Model                  // the filter query, with its own cursor
	over         hovered                          // what the pointer is on
	cell         *pointerCell                     // where the pointer last was, nil before it moved
	body         viewport.Model                   // the scrolling window over the list
	last         click                            // the last click on a row, for telling a double click
	pclick       paneClick                        // the last click on a pane row, the same for the pane's targets and agents
	pane         agentPane                        // the agent pane's asks, answers and choice (agentpane.go)
	mirror       mirror                           // the screen of the agent the pane shows, beside either list (mirror.go)
	barTurn      int                              // the page of the bar in view, where a narrow terminal splits its buttons into pages
	press        *press                           // where the left button went down, while it is down
	sel          selection                        // the box a drag is selecting
	copied       int                              // the characters the last selection or copy button copied, shown until the next press
	said         string                           // what the last close del asked for came to, the file a delete removed, a clone that opened nothing being done, a clone being cancelled, or the session a save made; shown until the next press
	closeNote    heldNote                         // a close's note, held until a survey that started after the close answers
	// tdeclared is every chord a target of any project declares as itself.
	// It comes from targetKeys with the vocabulary, because the footer asks
	// it for every target of every row it draws.
	tdeclared map[core.Chord]bool

	targets []revier.Target // the shared targets, typed, as config.toml holds them

	tagFilter core.Filter // what the lists are narrowed by: [filter] default at the start, until the filter screen changes it
	// kept is the projects the project list shows whatever tagFilter says,
	// until it changes: the ones the surface wrote, the one it starts on, and
	// the ones a pick opened on. raisedOn is listed beside them.
	kept      []revier.ProjectName
	tagDoc    core.TagDoc // tags.md as it was read last
	tagDocErr error       // why tags.md did not read; nil where it did, or where there is none

	// The screens. Each is a struct of its own (screen.go): the root routes a
	// press to the one that is up and applies the outcome it hands back. The
	// large ones are held by pointer: Model is copied on every message, and
	// past 64 KB each copy is a heap allocation rather than a copy on the
	// stack.
	link     *linkScreen     // the remote screen (link.go)
	create   *createScreen   // the new-project screen (newproject.go)
	sessions *sessionsScreen // the sessions screen, and its save or restore (sessions.go)
	config   *configScreen   // the config screen (configscreen.go)
	proj     *projectScreen  // the project screen (projectscreen.go)
	logs     *logsScreen     // the logs screen (logs.go)
	agents   *agentList      // the agent list, the surface's second list (agentlist.go)
	fscreen  *filterScreen   // the filter screen (filter.go)
}

// New builds the surface over prepared projects. c carries the ledger the
// surface reads and writes state through. stateRoot is where revier's state
// lives: the saved sessions are under it. configRoot is where the
// configuration lives: every screen reads and writes config.toml, tags.md and
// the project files under it.
func New(c *core.Core, projects []core.Project, stateRoot, configRoot string, cfg *config.Config, refresh time.Duration, th theme.Theme, start revier.ProjectName) Model {
	actions := cfg.Actions
	keys := newKeyMap(actions)
	m := Model{
		core: c, stateRoot: stateRoot, configRoot: configRoot, actions: actions,
		life: context.Background(), refresh: refresh, now: time.Now, closeWait: core.CloseWait, mirrorGap: mirrorInterval, curtainLift: curtainLift,
		theme: &th, width: 80, height: 24,
		plist: newProjectList(th),
		link:  new(newLinkScreen(th, configRoot)), sessions: new(newSessionsScreen(th)),
		keys: keys, help: newHelp(th), detail: newDetail(th),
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
		// Init surveys.
		surveying: true,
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
	m.keep(c.Ledger.State())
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
	m.switchSocket = ln
	return m
}

// WithLife ties the clone that runs to ctx: the caller cancels it once the
// surface ends, on any quit or signal, and git ends with it rather than
// clone on into a directory nothing records.
func (m Model) WithLife(ctx context.Context) Model {
	m.life = ctx
	return m
}

// WithHungEnd sets what the second ctrl+c runs before the surface quits on a
// step that hangs: the end of that step's host command, which runs in a
// process group of its own and would outlive the surface. No other quit runs
// it, so a go or an open still running when the user quits completes.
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
// went is a hide after a go.
type hiddenMsg struct {
	err  error
	went bool
}

// reloadedMsg is the project files read again: on the raise of the popup,
// what `revier new`, a link or an edit changed while it was hidden, and after
// the assistant, what it wrote.
type reloadedMsg struct {
	shared   []map[string]any
	agents   []map[string]any
	actions  []config.Action
	statuses []core.Status
	projects []core.Project
	problems []error // config.toml's, for the config screen
	tagDoc   core.TagDoc
	tagErr   error // tags.md's, which costs the doc alone
	err      error
	assisted bool // read after the assistant, whose user is back to read the result
}

// reloadFiles reads the configuration again. A popup that hides must read it
// on the raise, or a project added from a terminal is missing until it quits.
func (m Model) reloadFiles() tea.Cmd {
	root := m.configRoot
	return func() tea.Msg { return readFiles(root) }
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
	msg.shared, msg.agents, msg.actions, msg.statuses, msg.projects = cfg.Targets, cfg.Agents, cfg.Actions, cfg.Statuses(), projects
	msg.problems = cfg.Problems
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
	m.projects = projects
	// The files do not hold the assistant, so it is added to every read of
	// them.
	if m.assistant.Name != "" {
		m.projects = config.WithBuiltin(projects, m.assistant)
	}
	m.setKeys()
}

// reloadViews puts the projects as read again on the screen before the
// survey answers, as the first frame does: a project removed goes, one
// added gets the row its file alone gives, and the cursor stays on its
// project by name. A row that stayed keeps what the last survey found until
// the next one answers.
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
	m.views = m.sorted(append(m.known(m.views), m.core.Unsurveyed(added)...))
	m.reload()
}

// surveyMsg is one survey's answer.
type surveyMsg struct {
	report core.Report
	look   int       // Model.look when the survey started
	asked  time.Time // when the survey started
}

// heldNote is a footer note that waits for a survey that started after since,
// so that it is not said while a row still shows what it says has ended.
type heldNote struct {
	text  string
	since time.Time
}

// remotesMsg is what the hosts asked said, each about its projects.
type remotesMsg struct {
	hosts   []string
	answers core.RemoteAnswers
}

// tickMsg starts the next refresh. chain is the number of the tick: a focus
// regained surveys at once and drops the tick that was out, so one chain
// runs.
type tickMsg struct{ chain int }

// blurredRefresh is how often a surface whose window has no focus refreshes:
// nobody reads it closely, and each refresh costs every linked host a survey
// of its own. It slows and does not stop: a full stop
// leaves rows of any age on a second screen.
const blurredRefresh = 10 * time.Second

// spinMsg advances the working spinner. It runs on its own timer, because
// the survey's is seconds long and a spinner that fast does not read as one.
type spinMsg struct{}

const spinInterval = 120 * time.Millisecond

func spin() tea.Cmd {
	return tea.Tick(spinInterval, func(time.Time) tea.Msg { return spinMsg{} })
}

// actedMsg follows a press, a focus, or an action; the next survey shows the
// result. An activation wrote what it learned through the ledger, and the
// surface takes state in on the update loop. went is a press that brought a
// target or an agent to the front, not an action that had the terminal.
// errands is Model.errands at the press.
type actedMsg struct {
	err     error
	went    bool
	errands int
}

// Init surveys immediately; the timer starts once the first survey answers.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.Survey(), m.input.Focus(), m.lookupStart(), m.firstBeat(), m.awaitSwitch())
}

// switchMsg is a press of the desktop's key on the focused popup, come over
// its socket.
type switchMsg struct{}

// awaitSwitch waits for the next press on the popup's socket: the switch, or
// a pick (pickMsg). Nil with no socket; nothing comes once the socket is
// closed. A socket that fails is closed, so the next press finds no surface
// on it and raises the popup.
func (m Model) awaitSwitch() tea.Cmd {
	ln := m.switchSocket
	if ln == nil {
		return nil
	}
	return func() tea.Msg {
		msg, err := popupswitch.Await(ln)
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				// Logs "popup: switch socket" at Warn with err.
				slog.Warn("popup: switch socket", "err", err)
				_ = ln.Close()
			}
			return nil
		}
		return socketMsg(msg)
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
	c := m.core
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return hiddenMsg{err: c.HidePopup(ctx), went: went}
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
	return m.popup && !m.hidden && m.dialog == dialogNone && m.confirm == "" && !m.shut.one && !m.walking()
}

// hideTaken is the popup's state once its window is off the screen, by Esc,
// a go or the desktop: the raise that follows is one, whichever hid it.
func (m *Model) hideTaken() {
	m.hidden = true
}

// clearForRaise leaves what Esc leaves before it hides: no query and no
// note, and the cursor on the project list. Esc clears them on its way out,
// a go and the desktop do not, so the raise clears them for all three. An error
// stays, to be read: a go may fail once its window took the focus and the
// desktop hid the popup.
func (m *Model) clearForRaise() {
	m.copied, m.said, m.closeNote = 0, "", heldNote{}
	if m.afilter != "" {
		m.query(focusAgents, "")
	}
	if m.filter != "" {
		m.query(focusList, "")
	}
	if m.agents.filter != "" {
		m.agents.endSearch()
	}
	m.toList()
}

// hiddenByDesktop takes the desktop's hide of the popup as Esc's, and the
// next raise as Esc's raise.
//
// The desktop hides the popup by its overlay rule, when another window takes
// the focus. hiddenByDesktop logs "popup: hidden by the desktop", with no
// field of its own, at the focus a press gives the popup it raised from
// minimized, or at a survey, listed since the last blur or focus, that lists
// the popup minimized while it has no focus. Until then the popup surveys
// every blurredRefresh, ten seconds, unless a launch is coming up, and records
// what it saw. A popup that does not takesHide logs no such line.
func (m *Model) hiddenByDesktop() {
	slog.Info("popup: hidden by the desktop")
	m.hideTaken()
}

// leave is Esc on the list with no query: the popup hides, any other
// surface quits.
func (m Model) leave() tea.Cmd {
	if m.popup {
		return m.hide(false)
	}
	return m.quit()
}

// leaveWord names what leave does, for the help.
func (m Model) leaveWord() string {
	if m.popup {
		return "hide the popup"
	}
	return "quit"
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
	return "quit"
}

// agentsEsc is what Esc does on the agent list, in the footer's one word: it
// turns the top line back or clears the query first, then hides the popup or
// quits.
func (m Model) agentsEsc() string {
	switch {
	case m.barTurned() || m.agents.filter != "":
		return "clear"
	case m.popup:
		return "hide"
	}
	return "quit"
}

// localHostWait bounds one round of host calls - a survey, one focus, or the
// probe of a runtime host - so a hung wctl or kitty socket costs one refresh
// and not the surface.
const localHostWait = 10 * time.Second

// Survey is one refresh of what this machine answers by itself: one bulk
// listing per host here, matched locally. The linked hosts are AskRemotes's,
// so a host that is slow or gone holds no row here up. It
// is a command so the terminal stays responsive while hosts answer, and it
// schedules nothing itself, so two surveys never run at once. A close painted
// from its own result is no substitute: every other row still waits.
func (m Model) Survey() tea.Cmd {
	c, projects, look := m.core, m.projects, m.look
	return func() tea.Msg {
		asked := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), localHostWait)
		defer cancel()
		report := c.SurveyLocal(ctx, projects)
		// The agents here. A link's are recorded when its host answers.
		// The surface is the one caller of the ledger's Sessions, so no
		// "agent session" event is written while none runs, or while a
		// hidden popup surveys nothing.
		c.Ledger.Sessions(report.Views)
		return surveyMsg{report: report, look: look, asked: asked}
	}
}

// AskRemotes asks the hosts named about their projects, or every linked host
// when none is named. The surface asks each host by itself, one round at a
// time: the survey that answers while a host has no round running and its gap
// has passed starts its next (due), so a host is asked at most once a gap,
// and a host that is slow holds no other host's rows up.
func (m Model) AskRemotes(hosts ...string) tea.Cmd {
	if len(hosts) == 0 {
		hosts = m.linkedHosts()
	}
	var links []core.Project
	for _, p := range m.projects {
		if p.Remote != nil && slices.Contains(hosts, p.Remote.Host) {
			links = append(links, p)
		}
	}
	c, local := m.core, m.local
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), localHostWait)
		defer cancel()
		answers := c.PollRemotes(ctx, links)
		c.Ledger.Sessions(c.Lay(local, answers).Views)
		return remotesMsg{hosts: hosts, answers: answers}
	}
}

// remoteGap is the least time between the starts of two rounds to one linked
// host. Each round is a whole survey on that machine, and a surface with the
// focus refreshes every second; the rows of this machine keep that refresh. The
// timing is the surface's and not the core's: the surface is the one caller
// that asks the hosts again and again, and core.PollRemotes asks each host once
// per call, also one that gave no answer a moment ago.
const remoteGap = 5 * time.Second

// remoteGapMost bounds the gap of a host that gave no answer: each round in a
// row it fails to answer doubles the gap, up to this.
const remoteGapMost = time.Minute

// due reports a linked host whose next round may start now.
func (m *Model) due(host string, now time.Time) bool {
	at, ok := m.rounds[host]
	if !ok {
		return true
	}
	gap := remoteGap << min(m.failed[host], 4)
	return now.Sub(at) >= min(gap, remoteGapMost)
}

// startRound records at as the start of host's round, the time its gap counts
// from, in a new map, as the model's maps are copied on write.
func (m *Model) startRound(host string, at time.Time) {
	m.rounds = maps.Clone(m.rounds)
	if m.rounds == nil {
		m.rounds = map[string]time.Time{}
	}
	m.rounds[host] = at
}

// askAgain lets the next survey ask each linked host that answered its last
// round, whatever its gap. A host that gave no answer keeps its gap, so a
// press or a refocus does not wait on it again.
func (m *Model) askAgain() {
	m.rounds = maps.Clone(m.rounds)
	maps.DeleteFunc(m.rounds, func(host string, _ time.Time) bool { return m.failed[host] == 0 })
}

// linkedHosts is every host a project lives on, each once, in the projects'
// order.
func (m Model) linkedHosts() []string {
	var hosts []string
	for _, p := range m.projects {
		if p.Remote != nil && !slices.Contains(hosts, p.Remote.Host) {
			hosts = append(hosts, p.Remote.Host)
		}
	}
	return hosts
}

// answered reports a view that says all a survey can say of its project: a
// link's is the files' alone in what its host owns - the checkout and the
// agents - until that host has been asked.
func (m Model) answered(v revier.ProjectView) bool {
	return v.Project.Remote == nil || m.answers.Has(v.Project)
}

// show puts the last local survey on the screen with the hosts' last answers
// laid over it. Either half arrives by itself, and the rows are always both.
func (m *Model) show() {
	views := m.core.Lay(m.local, m.answers).Views
	m.views = m.sorted(m.known(m.uncovered(m.core.Shown(views))))
	m.reload()
}

func tick(d time.Duration, chain int) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return tickMsg{chain: chain} })
}

// interval is how long the surface waits for its next refresh: the refresh
// with the focus, longer without it. A launch still coming up keeps the
// refresh, because the survey is what claims its window.
func (m *Model) interval() time.Duration {
	if m.blurred && !m.claiming() {
		return blurredRefresh
	}
	return m.refresh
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

// nextTick starts the tick of the next refresh, and drops any that is out.
func (m *Model) nextTick() tea.Cmd {
	m.chain++
	return tick(m.interval(), m.chain)
}

// surveyNow surveys at once, for a focus regained or a raise: the rows aged
// while nobody looked. A survey that is out answers soon enough, and its answer
// starts the next tick.
func (m *Model) surveyNow() tea.Cmd {
	if m.surveying {
		return nil
	}
	m.chain++
	m.surveying = true
	return m.Survey()
}

// mouseMode is the pointer reports the surface asks the terminal for. With
// the focus, every motion with no button held, for the hover, as well as the
// wheel and clicks; it takes plain drag-to-select from the terminal, and
// shift-drag still selects in kitty and most others. Without the focus, a
// moving pointer would rebuild the surface for each cell it crosses, so only
// presses, the wheel and drags are reported until the focus is back.
func (m Model) mouseMode() tea.MouseMode {
	if m.blurred {
		return tea.MouseModeCellMotion
	}
	return tea.MouseModeAllMotion
}

// Update handles the message and then rebuilds the detail pane, so the pane
// is a function of the state after the message rather than something every
// branch has to remember to refresh.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// A press on the popup's socket is the switch key, pressed: it means in
	// every screen what that key means there, and the wait goes on.
	// It is also the user asking for the popup, as a raise by the key is: a
	// go pressed before it brings the popup back when it lands.
	if _, ok := msg.(switchMsg); ok {
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModAlt})
		switched := next.(Model)
		switched.raisedAt = switched.errands
		return switched, tea.Batch(cmd, m.awaitSwitch())
	}
	// A press of the user's drops a pick still waiting: the cursor is theirs.
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseClickMsg:
		m.pick = popupPick{}
	}
	if csi, ok := msg.(uv.UnknownCsiEvent); ok {
		m.consoleF = csi == consoleF
		return m, nil
	}
	// A press is folded before anything reads it, a component included. The
	// chord as it was pressed goes with it for a target key or an action that binds it so,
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
	dialog, agents := m.dialog, m.agents.shown
	next, cmd := m.update(msg)
	mm, ok := next.(Model)
	if !ok {
		return next, cmd
	}
	// Another screen or list has other buttons: a page turned on one is no
	// page of the next.
	if mm.dialog != dialog || mm.agents.shown != agents {
		mm.barTurn = 0
	}
	if follow := mm.followSelection(); follow != nil {
		cmd = tea.Batch(cmd, follow)
	}
	// A new error is logged before its time is kept, so the line it is
	// logged as is at or before that time: the logs screen opens on it.
	if mm.err != nil && mm.err != m.err {
		if !loggedAlready(msg) {
			slog.Error("tui", "err", mm.err)
		}
		mm.errAt = mm.now()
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
	// drawn pane says whether it has a row for the mirror.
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

// loggedAlready reports a message whose error the operation behind it has
// logged: a press, a bind, a focus, an action, a clone, or a close that found
// nothing to close. Every other error set on m.err - a form refused, a file
// that did not load - is logged by Update. A host that failed a survey is
// shown from m.surveyErr.
func loggedAlready(msg tea.Msg) bool {
	switch msg.(type) {
	case actedMsg, restoredMsg, savedMsg, shutdownMsg, clonedMsg, closePlannedMsg:
		return true
	}
	return false
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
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
		m.surveying, m.mirror.held = false, false
		// A host that could not list degraded the survey rather than
		// failing it: the view stands, and the footer says which host.
		m.surveyErr = msg.report.HostErr()
		// What the survey settles in state - prune, claim, expire - is
		// the core's, on the state on disk: the launch may have been
		// written by another process.
		m.keep(m.core.Settle(msg.report, m.projects, m.now()))
		m.local, m.surveyed = msg.report, true
		if !m.pick.IsZero() && !msg.asked.Before(m.pick.at) {
			m.pick.surveyed = true
		}
		m.show()
		picked := m.takePick()
		if m.closeNote.text != "" && !msg.asked.Before(m.closeNote.since) {
			m.said, m.closeNote = m.closeNote.text, heldNote{}
		}
		if m.under() == dialogPause {
			m.planPause()
		}
		seen := m.observe(nil)
		// The desktop hid the popup while it had no focus: it stops
		// surveying, as after Esc.
		if msg.look == m.look && m.blurred && m.takesHide() && msg.report.PopupMinimized() {
			m.hiddenByDesktop()
		}
		// Hidden, nobody reads the answer, and the chain ends here, and with
		// it the rounds of the linked hosts that a survey starts: a round
		// trip to each of them a second is for nothing. A launch still coming
		// up keeps the chain until its window is claimed or the launch
		// expires, since the survey is what claims it. A failure that
		// recovers while the popup is hidden writes its "<msg>: recovered"
		// line (logging.Repeat) at the next call that succeeds. A round or a
		// survey already out at the hide can write it while hidden; once the
		// chain ended, the next comes at the raise.
		if m.hidden {
			if !m.claiming() {
				m.idle = true
				return m, seen
			}
			return m, tea.Batch(seen, m.nextTick())
		}
		cmds := []tea.Cmd{seen, picked}
		now := m.now()
		for _, host := range m.linkedHosts() {
			if !slices.Contains(m.polling, host) && m.due(host, now) {
				// A new slice: the rounds that run hold the old one.
				m.polling = append(slices.Clone(m.polling), host)
				m.startRound(host, now)
				cmds = append(cmds, m.AskRemotes(host))
			}
		}
		return m, tea.Batch(append(cmds, m.startSpin(), m.nextTick())...)
	case remotesMsg:
		m.polling = slices.DeleteFunc(slices.Clone(m.polling), func(host string) bool { return slices.Contains(msg.hosts, host) })
		m.failed = maps.Clone(m.failed)
		for _, host := range msg.hosts {
			if msg.answers.Failed() {
				if m.failed == nil {
					m.failed = map[string]int{}
				}
				m.failed[host]++
				// A press or a refocus while the round ran forgot when it
				// started. A host that gave no answer still waits its gap,
				// counted here from the failure.
				if _, ok := m.rounds[host]; !ok {
					m.startRound(host, m.now())
				}
			} else {
				delete(m.failed, host)
			}
		}
		m.answers = m.answers.With(msg.hosts, msg.answers)
		if !m.surveyed {
			return m, nil
		}
		m.show()
		return m, tea.Batch(m.observe(&msg.answers), m.startSpin(), m.takePick())
	case recoveredMsg:
		m.takeRecovered(msg)
		return m, nil
	case spinMsg:
		// The spinner stops when nothing works, so an idle surface does not
		// redraw, and while hidden or without the focus, where nobody watches
		// it; the next survey that finds a working agent where somebody
		// watches, or the next close walk, starts it again.
		if m.hidden || m.blurred || !m.anySpins() {
			m.spinning = false
			return m, nil
		}
		m.frame++
		return m, spin()
	case tickMsg:
		if msg.chain != m.chain {
			return m, nil
		}
		if m.hidden && !m.claiming() {
			m.idle = true
			return m, nil
		}
		m.surveying = true
		return m, m.Survey()
	case startMsg:
		// The user's own cursor wins: a keystroke, a query or a dialog in
		// the time the lookup took means they are already somewhere.
		if msg.ok && m.start == "" && m.filter == "" && m.dialog == dialogNone && m.focus == focusList && m.plist.Index() == 0 {
			m.start, m.onTop = msg.name, false
			m.keepListed(msg.name)
			m.reload()
			m.placing = m.selectName(msg.name)
		}
		return m, nil
	case focusedMsg:
		// A press is about to raise the hidden popup: the raise opens on the
		// project of the window the key was pressed over. One that comes once
		// the popup is up again is late, and the cursor stays the user's.
		if m.hidden || m.blurred {
			m.raisedOver = msg.project
		}
		return m, m.awaitSwitch()
	case goMsg:
		// A target key the desktop took over the popup is a press of the
		// user's, as the key on the surface is.
		m.errands++
		m.pick = popupPick{}
		next, cmd := m.goPressed(msg.target)
		return next, tea.Batch(cmd, m.awaitSwitch())
	case pickMsg:
		// A pick replaces any pick before it. A popup on the screen shows it
		// at once, or once a survey holds it; a hidden one at its raise. The
		// wait for the next press goes on.
		m = m.WithPick(msg.pick)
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
			// The popup cannot leave the screen, so it quits. Logs
			// "popup hide, quitting instead" at Warn with err.
			slog.Warn("popup hide, quitting instead", "err", msg.err)
			return m, m.quit()
		}
		m.hideTaken()
		return m, nil
	case tea.BlurMsg:
		// The window lost the focus: the surface refreshes slowly, and the
		// spinner and the hover stop, until the focus is back.
		m.blurred = true
		m.look++
		return m, nil
	case tea.FocusMsg:
		// A press that raised the popup from minimized raises it as after
		// Esc, whatever hid it: wctl tells of no hide.
		pressed := m.popup && m.core.TakePopupHidden()
		if pressed && m.takesHide() {
			m.hiddenByDesktop()
		}
		over := m.raisedOver
		m.raisedOver = ""
		refocused := m.blurred
		m.blurred = false
		m.look++
		// A raise, also of a popup still on the screen, is the next errand.
		// A raise by the key, of a hidden popup or one the press found
		// minimized, is the user asking for the popup back.
		m.errands++
		if m.hidden || pressed {
			m.raisedAt = m.errands
		}
		// The raise: the files again, then one survey, then the chain as
		// before. A chain still running while hidden goes on by itself.
		if m.hidden {
			// The surface opens on the projects, a raise included: the press
			// that raises it is the one that opened it, on the project of the
			// window it was pressed over. A press that picked
			// an agent or a project opens on it, below (takePick). A
			// delete, or a close a del planned, still asked from before the
			// hide is not asked again, nor once a plan still out lands.
			m.hidden, m.agents.shown = false, false
			m.clearForRaise()
			m.raises++
			m.confirm, m.ctarget = "", ""
			if m.shut.one && !m.shut.running {
				m.shutBack()
			}
			m.offerResume()
			m.askAgain()
			m.mirror.restart()
			m.mirror.held = true
			// A tick still out was set while nobody looked, up to the slow
			// refresh away: it is dropped, and the reload surveys instead.
			if !m.surveying {
				m.chain++
				m.idle = true
			}
			// The project a raise opens on is listed whatever the filter
			// says until a raise opens on another, so a popup kept open
			// all day lists no more than one such project.
			if _, ok := m.project(over); ok && m.pick.IsZero() {
				m.raisedOn = over
				m.openOn(over)
			}
			// A pick the press told the popup before the raise is shown over
			// what the raise cleared.
			return m, tea.Batch(m.reloadFiles(), m.takePick())
		}
		if !refocused {
			return m, nil
		}
		// The focus is back on a surface that refreshed slowly: it surveys
		// again at once, the linked hosts that answered their last round and
		// the mirror with it, so nobody reads rows that aged while nobody
		// looked. The files are read again first, as on the raise: the
		// assistant beside the surface writes them while it is away, so the
		// survey runs on what they say now, and a config.toml it left that
		// does not load is said here, as after the hand-over.
		m.mirror.restart()
		m.askAgain()
		if !m.surveying {
			m.chain++
			m.idle = true
		}
		// A pick that came while the focus was away is shown now.
		return m, tea.Batch(m.reloadAssisted(), m.takePick())
	case reloadedMsg:
		// The statuses run on whatever was read last: a failed read keeps
		// the old ones running, as it keeps the old list.
		statuses := m.status.config
		m.tagDoc, m.tagDocErr = msg.tagDoc, msg.tagErr
		switch {
		case msg.err == nil:
			m.setFiles(msg.shared, msg.agents, msg.projects)
			m.setActions(msg.actions)
			// The config screen's rows are the files read again, so its
			// problems are too.
			m.config.problems = msg.problems
			m.reloadViews()
			statuses = msg.statuses
		case msg.assisted:
			// The old list stands here too, with the failure under it and
			// its reason on the logs screen: the user is back to read what
			// the assistant wrote, and a config.toml that no longer loads is
			// the first thing to know.
			m.err = fail("config load", "", msg.err)
		default:
			// The old list stands: a file broken while hidden must not
			// empty the popup. Logs "reload on raise" at Warn with err: the
			// read of config.toml and the project files on the raise failed.
			slog.Warn("reload on raise", "err", msg.err)
		}
		status := m.retakeStatuses(statuses)
		// A read that failed is a read too: the pick waits for no other.
		m.pick.read = !m.pick.IsZero()
		picked := m.takePick()
		if m.idle {
			m.idle = false
			return m, tea.Batch(m.surveyNow(), status, picked)
		}
		return m, tea.Batch(status, picked)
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
		m.err = fail("assist", "", msg.err)
		return m, m.reloadAssisted()
	case actedMsg:
		// The timer's next survey shows the result. Starting one here would
		// add a second survey-tick chain that never ends. An activation wrote
		// where it landed through the ledger, so the surface takes state in.
		m.err = msg.err
		m.takeState()
		// What a press changed on a linked host is asked for at the next
		// survey, not at the end of the host's gap.
		m.askAgain()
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
		if msg.went && msg.err == nil && m.popup && !m.hidden {
			switch {
			case msg.errands == m.errands:
				return m, m.hide(true)
			case m.raisedAt > msg.errands:
				return m, m.raiseAgain()
			}
		}
		return m, nil
	case askedMsg:
		return m.asked(msg)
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
	case runtimeMsg:
		return m.runtimeSwitched(msg)
	case clonedMsg:
		return m.cloned(msg)
	case keyPress:
		m.errands++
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
		m.errands++
		return m.keyIn(pastedText(msg.Content))
	case tea.MouseMsg:
		switch msg.(type) {
		case tea.MouseClickMsg, tea.MouseWheelMsg:
			m.errands++
		}
		if m.walking() {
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

// keyIn is a press or a paste, which a drag in progress holds back.
func (m Model) keyIn(msg keyPress) (tea.Model, tea.Cmd) {
	m.copied, m.said, m.closeNote = 0, "", heldNote{}
	if m.walking() {
		return m.lockedKey(msg)
	}
	if m.sel.active {
		return m.selectingKey(msg)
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
// A shutdown already offered is not offered again, so a user who went on to
// pick a session and came back is not asked twice. A dialog up for an older
// shutdown is put up again for the newer one, so it never offers a session no
// shutdown on record saved. A dialog under the logs screen is the dialog: Esc
// goes back to what it became. The dialog after an end with no shutdown has no
// record to go with, so only a choice takes it down; held back from a surface
// that is not plain, it too comes up at the next state read that finds the
// surface plain, unless a shutdown recorded since, or a restore or a save made
// since, has taken its place. One that Not now set aside is on record: it
// comes up as a held one does, once for each surface that has not offered it,
// and goes, up or held, once its record ends, as the shutdown's dialog does.
func (m *Model) keep(st *state.State) {
	m.attached, m.bound, m.pending, m.late = st.Attached, st.Bound, st.Launch, st.Late
	m.onRecord = st.ShutDown != nil || st.Unclean != nil
	if m.onRecord {
		// The shutdown took what was last seen off the disk, so the next
		// survey after it ends writes again, also when it sees the same set.
		m.seen, m.shrink = session.Session{}, session.Session{}
	}
	if sd := st.ShutDown; sd != nil && m.uncleanOffer != nil && sd.At.After(m.uncleanOffer.at) {
		m.uncleanOffer = nil
	}
	switch sd := st.ShutDown; {
	case m.under() == dialogResume && !m.resume.unclean && sd == nil:
		m.setUnder(dialogNone)
	case sd != nil && !sd.At.Equal(m.resume.at) && (m.plain() || m.under() == dialogResume):
		logs := m.dialog == dialogLogs
		m.openResume(*sd)
		if logs {
			m.dialog = dialogLogs
		}
	}
	switch {
	case m.under() == dialogResume && m.resume.ended(st):
		m.setUnder(dialogNone)
	case m.uncleanOffer != nil && m.uncleanOffer.ended(st):
		m.uncleanOffer = nil
	}
	if u := st.Unclean; u != nil && st.ShutDown == nil && m.uncleanOffer == nil {
		if offered := m.resume.unclean && u.At.Equal(m.resume.at); !offered {
			again := m.setAside(*u)
			m.uncleanOffer = &again
		}
	}
	m.offerUnclean()
}

// under is the screen the user is on, or the one the logs screen stands
// over: an answer for that screen is still its own.
func (m Model) under() dialog {
	if m.dialog == dialogLogs {
		return m.logs.from
	}
	return m.dialog
}

// setUnder replaces the screen the user is on, or the one the logs screen
// stands over, which Esc then goes back to.
func (m *Model) setUnder(d dialog) {
	if m.dialog == dialogLogs {
		m.logs.from = d
		return
	}
	m.dialog = d
}

// plain reports the surface itself, with nothing the user is in the middle
// of: no screen over it, no query on either list or on the pane's agents, no
// question, and no walk.
func (m *Model) plain() bool {
	agentQuery := m.afilter != "" || (m.agents.shown && m.agents.filter != "")
	return m.dialog == dialogNone && m.filter == "" && !agentQuery && m.confirm == "" && !m.walking()
}

// offerResume puts the start dialog up on the raise of the popup when a full
// shutdown is on record, or an end with no shutdown that Not now set aside.
// `revier shutdown` records one
// while the popup is hidden: the popup outlives that shutdown. The raise is a
// new errand, so it offers the dialog at once and over any screen, also a
// shutdown the popup offered before; a refresh offers only one it has not
// (keep). A walk that runs keeps its screen.
func (m *Model) offerResume() {
	if m.walking() {
		return
	}
	switch st := m.core.Ledger.State(); {
	case st.ShutDown != nil:
		m.openResume(*st.ShutDown)
	case st.Unclean != nil:
		m.resume, m.dialog = m.setAside(*st.Unclean), dialogResume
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
// open are what a search is almost always for.
func (m *Model) sorted(views []revier.ProjectView) []revier.ProjectView {
	type row struct {
		view revier.ProjectView
		need int
	}
	rows := make([]row, len(views))
	for i, v := range views {
		rows[i] = row{v, m.need(v)}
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
func (m *Model) need(v revier.ProjectView) int {
	if w, ok := waitGroup(v); ok {
		return w
	}
	if m.heldHere(v) {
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
	// The logs open over a pause that runs, and a quit waits for it there too.
	if m.pause.asking && key.Matches(msg, m.keys.Quit) {
		return m.quitPause()
	}
	// After a full shutdown any key quits at once; a screen opened then
	// would close with the surface a moment later.
	if key.Matches(msg, m.keys.Logs) && m.dialog != dialogLogs && !m.shut.quitting {
		return m.openLogs()
	}
	switch m.dialog {
	case dialogNew:
		return m.take(m.create.key(m.surface(), msg))
	case dialogLink:
		return m.take(m.link.key(m.surface(), msg))
	case dialogConfig:
		return m.take(m.config.key(m.surface(), msg))
	case dialogProject:
		return m.take(m.proj.key(m.surface(), msg))
	case dialogHelp:
		return m.helpScreenKey(msg)
	case dialogSessions:
		return m.take(m.sessions.key(m.surface(), msg))
	case dialogShutdown:
		return m.shutdownKey(msg)
	case dialogPause:
		return m.pauseKeyPress(msg)
	case dialogRestore:
		return m.restoreKey(msg)
	case dialogResume:
		return m.resumeKey(msg)
	case dialogLogs:
		return m.take(m.logs.key(m.surface(), msg))
	case dialogFilter:
		return m.filterKey(msg)
	}
	if key.Matches(msg, m.keys.Filter) {
		return m.openFilter()
	}
	if m.agents.shown {
		return m.agentsKey(msg)
	}
	m.err = nil
	// A key of an action or a target that the terminal delivers as pressed
	// comes before every meaning of the key it folds to.
	if msg.exact != "" {
		if cmd, ok := m.action(msg.exact); ok {
			return opened(m, cmd)
		}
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
			return m, m.leave()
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
	if c, ok := pressed(msg); ok {
		if cmd, ok := m.action(c); ok {
			return opened(m, cmd)
		}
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

// targetRow is one row of the pane's Targets section: a declared target, or an
// attached instance, which has a ref and no name. A tab is last when it ends
// its container's branch.
type targetRow struct {
	target   revier.TargetView
	attached revier.TargetRef
	kind     targetKind
	last     bool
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

// listPage is how many rows of the list in view the body shows at once.
func (m Model) listPage() int {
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

// heldHere reports anything on this machine holding the project, as every surface
// over this machine's projects draws it. It is ProjectView.Held plus the
// instances attached by hand: the survey lists their agents and no row of
// them, because the surface reads the rows from state, where a claim writes one
// between surveys so a claimed window shows at once rather than a refresh
// later.
func (m *Model) heldHere(v revier.ProjectView) bool {
	return heldHere(m.attached, v)
}

func heldHere(attached map[revier.ProjectName][]revier.TargetRef, v revier.ProjectView) bool {
	return v.Held() || len(attached[v.Project.Name]) > 0
}

// targetRows is the pane's Targets section: every target, each tab under the
// target it is inside, then every attached instance.
func (m Model) targetRows() []targetRow {
	v, ok := m.selected()
	if !ok {
		return nil
	}
	p, _ := m.project(v.Project.Name)
	all := treeRows(v.Targets, p.Targets)
	for _, ref := range m.core.AttachedRows(m.local, m.attached[v.Project.Name]) {
		all = append(all, targetRow{attached: ref})
	}
	return all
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
// click, a click on a pane row, a target key or an action. The query was the
// way to what now opens, so the surface comes back with empty fields. The
// search ends also when the run fails later; the failure is said in the
// footer.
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
		return m, m.goRow(m.tcursor)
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
			if !tv.Attached && tv.Name == home.Name && tv.Unknown != "" {
				return false, errors.New(tv.Unknown)
			}
		}
		return v.Running, nil
	})
	if err != nil {
		m.err = err
		// The file's refusal starts with its whole path: the pane says why.
		if p.Invalid != nil && errors.Is(err, p.Invalid) {
			m.err = fail("open", p.Name, err)
		}
		if errors.Is(err, core.ErrNoHome) {
			return m.focusOn(focusTargets), nil
		}
		return m, nil
	}
	if open == core.OpenClone {
		return m.clone(p)
	}
	return m, m.goTarget(p, home.Name)
}

// goRow activates one row of the pane: an attached instance is focused
// through the host that produced it, a target is run-or-raised.
func (m Model) goRow(i int) tea.Cmd {
	rows := m.targetRows()
	if i < 0 || i >= len(rows) {
		return nil
	}
	row := rows[i]
	v, _ := m.selected()
	if ref := row.attached; !ref.IsZero() {
		c, errands, project := m.core, m.errands, v.Project.Name
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), localHostWait)
			defer cancel()
			start := time.Now()
			err := c.Focus(ctx, ref)
			// Logs "focus attached" with ref and duration_ms, at Error with
			// err when the focus failed.
			logging.Op("focus attached", start, err, "ref", ref)
			return actedMsg{err: fail("focus", project, err), went: true, errands: errands}
		}
	}
	p, ok := m.project(v.Project.Name)
	if !ok {
		return nil
	}
	return m.goTarget(p, row.target.Name)
}

// goTarget is one activation, the whole run-or-raise as core.ActivateWaiting
// walks it against the state on disk: the launch is written before the wait
// for its window, so a second press - here or on a desktop key - finds it
// and does not launch again, and the ref it lands on is written after. A
// command target's run is written after it ends, for the second press's
// toggle. The wait runs in the command, off the update loop, so the surface stays live.
// Enter on a row of the pane and a target key on the list are the same
// operation, so they are the same command.
func (m Model) goTarget(p core.Project, name revier.TargetName) tea.Cmd {
	return m.goTargetPressed(p, name, m.errands)
}

// goTargetPressed is goTarget for a go pressed when Model.errands was
// errands.
func (m Model) goTargetPressed(p core.Project, name revier.TargetName, errands int) tea.Cmd {
	c := m.core
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*core.BindWait)
		defer cancel()
		_, _, err := c.ActivateWaiting(ctx, p, name, nil)
		if !refused(p, err) {
			err = fail("go", p.Name, err)
		}
		return actedMsg{err: err, went: true, errands: errands}
	}
}

// actionBound reports whether a press of the key runs an action.
func (m Model) actionBound(c core.Chord) bool {
	return slices.ContainsFunc(m.actions, func(act config.Action) bool { return act.Bound() && actionChord(act) == c })
}

// action runs the configured action bound to the key, if any, against the
// selected project. The terminal is handed to the command while it runs, and
// the command is resolved by the same rules `revier run` uses.
func (m Model) action(c core.Chord) (tea.Cmd, bool) {
	for _, act := range m.actions {
		if !act.Bound() || actionChord(act) != c {
			continue
		}
		v, ok := m.selected()
		if !ok {
			return nil, true
		}
		p, ok := m.project(v.Project.Name)
		if !ok {
			return nil, true
		}
		// An action runs in the project's folder.
		if err := stillCloning(m.cloning, p.Name); err != nil {
			return func() tea.Msg { return actedMsg{err: err} }, true
		}
		// The plan writes the action's launch, which makes its project the
		// current one, as a command makes it: a desktop key pressed next on a
		// window no rule names falls back to it.
		// A plan that fails is a refusal: the project or the action leaves
		// nothing to run, and its own text says why in the footer.
		run, err := app.PlanAction(m.core, p, act.Name, act.Run)
		if err != nil {
			// Logs "action" at Error with project, action and err: the
			// plan failed, so the line has no argv or duration_ms, unlike
			// the one app.Action.Done writes.
			slog.Error("action", "project", p.Name, "action", act.Name, "err", err)
			return func() tea.Msg { return actedMsg{err: err} }, true
		}
		cmd := exec.Command(run.Argv[0], run.Argv[1:]...)
		cmd.Dir = run.Dir
		return execProcess(cmd, func(err error) tea.Msg {
			run.Done(err)
			return actedMsg{err: fail("action "+act.Name, p.Name, err)}
		}), true
	}
	return nil, false
}

// anySpins reports a spinner on the surface: an agent in a turn anywhere,
// which every row that counts one draws, and so does the pane, a program at
// work, which the pane draws on its row among the Programs, or a close
// walk that runs, whose pane draws it on the step it runs or waits for, or a
// save from the sessions screen, whose footer and empty list draw it.
// A walk ends no survey, so without it a walk where no agent works stood on
// one frame from its first step to its last.
func (m Model) anySpins() bool {
	if m.shut.running || m.sessions.saving {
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
// rows while one on the screen has a working agent or program, the pane
// while its project has one, and the shutdown pane alone while a close walk
// runs. A frame comes eight times a second, and a working agent behind the
// filter or a dialog would otherwise rebuild the whole surface for no glyph.
func (m *Model) redrawSpin() {
	if m.shut.running && m.dialog == dialogShutdown {
		m.syncDetail()
		return
	}
	// Every working agent on the agent list is a row with the spinner, and
	// the pane's head carries it for the one under the cursor.
	if m.agents.shown && m.dialog == dialogNone {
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
		for _, item := range m.bodyList().VisibleItems() {
			if row, ok := item.(tableRow); ok && working(row.rowView()) {
				m.syncBody()
				break
			}
		}
	}
	if v, ok := m.selected(); ok && m.dialog == dialogNone && working(v) {
		m.syncDetail()
	}
}

// startSpin starts the spinner when an agent works, or a close walk runs,
// where somebody watches.
func (m *Model) startSpin() tea.Cmd {
	if m.spinning || m.hidden || m.blurred || !m.anySpins() {
		return nil
	}
	m.spinning = true
	return spin()
}

// spun is the theme with the working glyph at the current spinner frame, for
// the rows and the pane. Without the focus the spinner stands, and a working
// agent shows the theme's own glyph.
func (m Model) spun() theme.Theme {
	th := *m.theme
	if len(th.Spinner) > 0 && !m.blurred {
		th.Glyphs.Working = th.Spinner[m.frame%len(th.Spinner)]
	}
	return th
}
