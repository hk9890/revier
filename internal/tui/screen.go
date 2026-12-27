package tui

import (
	"context"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// A dialog standing over the surface is a struct of its own: its fields, its
// keys and what it draws. It reads the surface through a surface value and
// writes nothing of it: what a press came to goes back as an outcome, and the
// root model applies it (take). A dialog is therefore built and driven with
// no root model, which is how its tests run it.
//
// The root asks the one that is up (Model.screen) through the screen
// interface, and which one it is only for a few rules of its own, such as
// that the logs open over any dialog and go back to it (Model.under). An
// answer goes to the dialog it was asked for, whether that is up or not.

// screen is a dialog standing over the surface: a struct of its own that holds
// its own state. Every method is mandatory, so a dialog that misses one does
// not compile. What only some dialogs have is a zero field of a returned
// struct.
type screen interface {
	// shape is what the root must know before it can build a surface. It
	// takes no surface: the widths in one depend on it.
	shape() shape
	key(sf surface, msg keyPress) (outcome, tea.Cmd)
	// mouse is what the pointer did that the root does not do itself (see
	// pointing).
	mouse(sf surface, p pointing) (outcome, tea.Cmd)
	// header is the lines over the body, and the question in the footer. It
	// is cheap: hit tests ask it too.
	header(sf surface) header
	// body is the text in the list's place. The root asks it on every sync,
	// before it draws the rows. The text is used only where shape has no list,
	// or the list has no visible row.
	body(sf surface) bodyText
	// help is the footer's keys. It is apart from header, because the
	// new-project screen reads the disk for them.
	help(sf surface) []key.Binding
}

type shape struct {
	pane   func(surface) string      // the pane's text; nil gives the screen the whole width
	list   *list.Model               // the rows the body is, also while there are none; nil for text
	height int                       // the lines of one of list's rows
	under  func(surface) []string    // the lines under list's rows on a terminal with no room for the pane; nil where no row has any
	opens  bool                      // one click on a row is Enter; otherwise two are
	at     func(x, line int) hovered // what of a text body a click reaches; line counts from the text's top; nil for nothing
}

type header struct {
	title    string       // the first line, unstyled
	buttons  []paneButton // the screen's own bar, which title then leads; a click presses the button's key
	subtitle string       // the line over the rule, drawn, its leading space included
	count    string       // what the rule says of the rows, unstyled; empty for none
	unruled  bool         // no rule under the subtitle: the body's headings have their own
	asks     string       // a question that waits for its answer, drawn, in the footer's place; no error hides it
}

type bodyText struct {
	text   string
	offset int  // the first line in view; sf.offset leaves the body where it is
	more   bool // the last line says that more is below
}

// pointing is what the pointer did over a screen: the zero value is a press
// of a button. A click on what shape.at found comes on the release. The root
// handles rows itself: the wheel over a visible list, a click and a double
// click.
type pointing struct {
	wheel int     // -1 up, 1 down
	over  hovered // the click's target
	twice bool    // the second click of a double click on it
}

// followed is the first line in view of a text body that keeps line at on the
// screen, scrolled from offset by the least that does it. room is the lines
// the body shows.
func followed(text string, offset, at, room int) int {
	offset = min(offset, lastOffset(text, room))
	switch {
	case at < offset:
		return at
	case at >= offset+room:
		return at + 1 - room
	}
	return offset
}

// inViewOverMore is the first line in view of a text body whose last line says
// that more is below (markMore), scrolled from offset by the least that keeps
// the lines top to at in view and off that mark. Lines more than the body
// holds show from top.
func inViewOverMore(text string, offset, top, at, room int) int {
	last := lastOffset(text, room)
	offset = min(offset, last)
	switch {
	case top < offset, at-top+1 > room-1:
		offset = top
	case at >= offset+room-1:
		offset = at + 2 - room
	}
	return min(offset, last)
}

// choiceShown reports line at of a text body scrolled to offset in view, off the
// last line where that says more is below. Enter runs no choice out of view: a
// press on one shows it.
func choiceShown(text string, offset, at, room int) bool {
	last := lastOffset(text, room)
	if offset < last {
		room--
	}
	return room <= 0 || min(offset, last) <= at && at < min(offset, last)+room
}

// choiceView is which lines of a body of choices are in view.
type choiceView struct {
	// reading is a body the reader scrolled, which stays where they left it
	// until the cursor moves.
	reading bool
	// held is a cursor that a click put on its choice: the body stays while it
	// shows that one, so the second click finds the row the first one did.
	held bool
}

// heldChoice is the view after a click on a choice.
var heldChoice = choiceView{held: true}

// offset is the first line in view with the cursor on line at: where the reader
// or a click left it, else the first from the top that shows the cursor's line.
func (v choiceView) offset(sf surface, text string, at int) int {
	last := lastOffset(text, sf.room)
	if v.reading || v.held && choiceShown(text, sf.offset, at, sf.room) {
		return min(sf.offset, last)
	}
	if choiceShown(text, 0, at, sf.room) {
		return 0
	}
	return min(max(at+2-sf.room, 0), last)
}

// lastOffset is the first line in view of a text body scrolled to its end.
func lastOffset(text string, room int) int {
	return max(strings.Count(text, "\n")+1-room, 0)
}

// outcome is what a press left for the surface. take applies the fields in
// this order.
type outcome struct {
	err    error  // the footer's from now on; sf.err leaves the one that stands
	said   string // the footer's note, empty to leave the one there
	scroll int    // the lines the body moves; -allRows is its top
	then   effect // what the surface does next, nil for nothing
	spins  bool   // a save or a pause of this screen runs: the spinner starts
}

// effect is one thing a screen asks of the surface: a plain value declared
// beside the screen that returns it, so a test reads what was asked with no
// root model. apply runs in the same Update as the press.
type effect interface{ apply(m *Model) tea.Cmd }

// goes shows another screen, nil for the surface. layout sizes the surface
// again, for a screen that took the pane's width. said is the footer's note,
// empty to leave the one there.
type goes struct {
	to     screen
	layout bool
	said   string
}

func (g goes) apply(m *Model) tea.Cmd {
	m.screen = g.to
	if g.said != "" {
		m.said = g.said
	}
	if g.layout {
		m.layout()
	}
	return nil
}

// take applies what a press on a screen left.
func (m Model) take(o outcome, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	m.err = o.err
	if o.said != "" {
		m.said = o.said
	}
	if o.scroll != 0 {
		m.body.SetYOffset(m.body.YOffset() + o.scroll)
	}
	if o.then != nil {
		cmd = tea.Batch(cmd, o.then.apply(&m))
	}
	if o.spins {
		cmd = tea.Batch(cmd, m.startSpin())
	}
	return m, cmd
}

// becomes takes what an opener of the surface returned into the model, for
// an effect that opens a screen.
func (m *Model) becomes(next tea.Model, cmd tea.Cmd) tea.Cmd {
	*m = next.(Model)
	return cmd
}

// surface is what a screen reads of the surface it stands over.
type surface struct {
	theme      theme.Theme
	here       string      // Model.here
	spun       theme.Theme // theme with the working glyph at the spinner's frame
	keys       keyMap
	core       *core.Core
	stateRoot  string
	configRoot string               // Model.configRoot, where every screen reads and writes the configuration
	views      []revier.ProjectView // the last survey's
	report     core.Report          // the last survey
	settled    core.Settled         // whether a survey has answered, and what runs here beside the views
	projects   []core.Project
	shared     []map[string]any                 // every [[target]] of config.toml, as the config screen edits them
	tkeys      map[core.Chord]revier.TargetName // press to target name, over every project
	targets    []revier.Target                  // the shared targets, as config.toml holds them
	usable     config.Inherited                 // what config.toml gives a project file
	named      []map[string]any                 // every [[agent]] of config.toml
	newFaults  newFaults                        // why config.toml makes no new project
	err        error                            // what the footer shows now, for a press that leaves it
	errands    int                              // Model.errands, which a go carries to its answer
	moves      int                              // Model.moves, which a ctrl+v carries to its answer
	typed      *bool                            // set by a press that types into a field (typeIn); nil where nobody asks
	list       int                              // the columns the list has
	pane       int                              // the columns the pane's text has, zero or less with no pane
	rows       int                              // the lines the pane shows at once, zero where it is not on screen
	page       int                              // the list rows on the screen at once
	curtain    curtainArgv                      // Model.curtain, which a restore runs under
	tagDoc     core.TagDoc                      // tags.md as it was read last
	tagDocErr  error                            // why tags.md did not read
	cloning    revier.ProjectName               // Model.cloning, whose folder and file a screen leaves alone (stillCloning)
	life       context.Context                  // Model.life, which a git or mise that a screen starts ends with
	over       hovered                          // what the pointer is on
	foot       int                              // the columns the footer has
	room       int                              // the lines the body has
	offset     int                              // the first line of the body in view
	scrolls    bool                             // the body holds more text than it shows
	now        func() time.Time                 // Model.now
	ui         config.UI                        // [ui] of config.toml as it is now
	popup      bool                             // the surface is the popup, which Esc hides
	closeWait  time.Duration                    // Model.closeWait
	tagFilter  core.Filter                      // what the lists are narrowed by
	kept       []revier.ProjectName             // the projects listed whatever tagFilter says (listedAnyway)
}

func (m Model) surface() surface {
	_, room := m.inner()
	return surface{
		theme: *m.theme, here: m.here(), spun: m.spun(), keys: m.keys, core: m.core, stateRoot: m.stateRoot, configRoot: m.configRoot,
		views: m.views, report: m.report, settled: m.settled(), projects: m.projects, targets: m.targets, usable: m.usable, named: m.named, newFaults: m.newFaults,
		shared: m.shared, tkeys: m.tkeys, err: m.err, errands: m.errands, moves: m.moves,
		list: m.listWidth(), pane: m.paneCols() - paneChrome, rows: m.detail.Height(), page: m.listPage(),
		curtain: m.curtain, tagDoc: m.tagDoc, tagDocErr: m.tagDocErr, cloning: m.cloning,
		life: m.life, over: m.over, foot: m.help.Width(), room: room, offset: m.body.YOffset(), scrolls: m.bodyScrolls(),
		now: m.now, ui: m.config.ui, popup: m.popup, closeWait: m.closeWait, tagFilter: m.tagFilter, kept: m.listedAnyway(),
	}
}

// runtimeSilent says why the last survey holds no agent when the runtime could
// not list, as "hc does not answer", and is empty when it could. No agent shows
// then, and none is known to be gone. A runtime of a version revier does not
// work with can run agents too.
func runtimeSilent(c *core.Core, r core.Report) string {
	if c.Runtime == nil {
		return ""
	}
	name := c.Runtime.Name()
	if err := r.Failed[name]; err != nil {
		return core.HostSilent(name, err)
	}
	return ""
}

// shape is the shape of the screen in view, the zero one with none.
func (m Model) shape() shape {
	if s := m.screen; s != nil {
		return s.shape()
	}
	return shape{}
}

// header is the header of the screen in view, the zero one with none.
func (m Model) header() header {
	if s := m.screen; s != nil {
		return s.header(m.surface())
	}
	return header{}
}
