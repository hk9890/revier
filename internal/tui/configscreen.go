package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The config screen, alt+c: one row per key of config.toml it can change.
// A change is written the moment it is made, with the file's comments kept
// (config.Set), and applied the moment it is written: the theme and the
// glyphs repaint the surface, and a runtime host is swapped in for the next
// survey. The window host is shown and not offered: which one a machine has
// is its desktop's, not a choice. The Tags section is configtags.go's.

// configRow is a row of the screen the cursor can be on.
type configRow int

const (
	rowTheme configRow = iota
	rowGlyphs
	rowTrigger
	rowRuntime
	configRows
)

// autoRuntime is the runtime choice that writes no host: startup searches the
// compiled-in hosts in their default order.
const autoRuntime = "auto"

// RuntimeSelector picks the runtime for a configured preference list, and the
// view that shows it, probing as startup does. An empty list is the default
// search.
type RuntimeSelector func(ctx context.Context, want []string) (revier.Runtime, revier.View, error)

// runtimeMsg is a runtime choice probed: the host it selected, or why none.
type runtimeMsg struct {
	want    []string
	runtime revier.Runtime
	view    revier.View
	err     error
}

// configScreen is the config screen: where its cursor is, the forms it has
// open, and the keys of config.toml it changes itself.
type configScreen struct {
	root      string          // the configuration root config.toml and tags.md are under
	ui        config.UI       // [ui] as Load resolved it: an unknown theme or glyph set is empty
	problems  []error         // what config.toml declares that nothing can use, read at the open, after each write and with the files
	runtime   []string        // [hosts] runtime as config.toml holds it
	runtimes  []string        // the runtime hosts the screen offers besides auto
	pick      RuntimeSelector // probes a runtime choice, as startup does
	switching string          // the runtime choice being probed
	refused   string          // the last runtime choice that did not probe, stepped from next
	row       int             // the row the cursor is on
	chord     textinput.Model // the trigger key, while it is typed
	aform     actionForm      // the action being added or changed, while its form is up
	tform     targetForm      // the shared target being added or changed, while its form is up
	drop      dropQuestion    // the target or action the delete question waits on a y for
	filter    string          // [filter] default as config.toml holds it
	text      textinput.Model // the default filter or a tag's description, while it is typed
	described *catalogRow     // the tag whose description text holds; nil for the default filter
	lines     map[int]int     // the row drawn on each body line, for a click
	headings  map[int]bool    // the body lines a section's heading is drawn on
	placeForm bool            // a form was opened, and has not been drawn since
	reading   bool            // the wheel, or Up on the first row, scrolled the body: it stays where the user put it until the cursor moves
}

// dropQuestion is the shared target or action a delete question was asked
// for. It keeps the entry, not its place: the files read again at the focus
// can replace the lists while it waits.
type dropQuestion struct {
	open   bool
	target *revier.Target // the shared target asked for; nil for an action
	action config.Action
}

func newConfigScreen(th theme.Theme, cfg *config.Config, root string) configScreen {
	text := newFieldInput(th)
	text.CharLimit = 0
	return configScreen{root: root, ui: cfg.UI, runtime: cfg.Hosts.Runtime, chord: newChordInput(th), filter: cfg.Filter.Default, text: text}
}

// configWritten is a change the screen wrote to config.toml or to tags.md,
// applied the moment it is written: the surface takes what the file now
// holds.
type configWritten struct {
	theme   *theme.Theme           // [ui] changed: the theme to repaint in
	actions *[]config.Action       // the actions changed: the ones to bind
	targets *config.TargetsWritten // the shared targets changed: they, and the projects loaded with them
	tags    bool                   // tags.md written: the surface reads it again
}

func (w configWritten) apply(m *Model) tea.Cmd {
	switch {
	case w.theme != nil:
		m.applyTheme(*w.theme)
	case w.actions != nil:
		m.setActions(*w.actions)
	case w.targets != nil:
		m.setFiles(w.targets.Shared, m.named, w.targets.Projects)
	case w.tags:
		m.tagDoc, m.tagDocErr = readTagDoc(m.configRoot)
	}
	return nil
}

// WithRuntimes gives the config screen the runtime hosts it offers and the
// selector that probes them. The adapters are wired in cmd/revier alone, so
// the surface is handed both rather than naming a host itself.
func (m Model) WithRuntimes(choices []string, pick RuntimeSelector) Model {
	m.config.runtimes, m.config.pick = choices, pick
	return m
}

func newChordInput(th theme.Theme) textinput.Model {
	in := newFieldInput(th)
	in.Placeholder = config.DefaultTriggerKey
	in.CharLimit = 64
	return in
}

// openConfig is the "config" button and alt+c.
func (m Model) openConfig() (tea.Model, tea.Cmd) {
	m.err = nil
	m.toList()
	m.config.open()
	m.body.SetYOffset(0)
	m.dialog = dialogConfig
	return m, nil
}

// runtimeSwitched takes a probed choice: the core is swapped for one over
// the host it selected. The next survey reads the new host.
func (m Model) runtimeSwitched(msg runtimeMsg) (tea.Model, tea.Cmd) {
	if err := m.config.switched(msg); err != nil {
		m.err = err
		return m, nil
	}
	m.core = m.core.WithRuntime(msg.runtime, msg.view)
	// Logs "runtime switched" with want, the runtime asked for, empty for
	// auto, and runtime and view, the hosts the core uses now, none for no host.
	slog.Info("runtime switched", "want", msg.want, "runtime", hostName(msg.runtime), "view", hostName(msg.view))
	return m, nil
}

// applyTheme repaints every part of the surface that was built with a theme,
// in the colours the terminal shows. The lists keep their items and cursors;
// only their styles change.
func (m *Model) applyTheme(th theme.Theme) {
	th = th.In(m.profile)
	m.theme = &th
	m.link.restyle(th)
	m.help = newHelp(th)
	m.detail.Style = newDetail(th).Style
	for _, in := range []*textinput.Model{&m.input, &m.ainput, &m.agents.query, &m.create.path, &m.sessions.name, &m.config.chord, &m.config.text, &m.proj.edit, &m.fscreen.search, &m.fscreen.text} {
		styleField(in, th)
	}
	m.layout()
}

// open is a new visit: the cursor on the first row, no form, and the
// problems of config.toml as it is now.
func (cs *configScreen) open() {
	cs.row = int(rowTheme)
	cs.refused = ""
	cs.aform = actionForm{}
	cs.tform = targetForm{}
	cs.drop = dropQuestion{}
	cs.reading = false
	cs.readProblems()
}

// key is every press on the config screen. Left and right change the row's
// value; Enter does the same, or opens the trigger key for typing. Up on the
// first row scrolls the body a line up, into the problems over it.
func (cs *configScreen) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	cs.reading = false
	switch {
	case cs.chord.Focused():
		return cs.chordKey(sf, msg)
	case cs.text.Focused():
		return cs.textKey(sf, msg)
	case cs.aform.open:
		return cs.actionFormKey(sf, msg)
	case cs.tform.open:
		form, cmd := cs.tform.key(sf, msg)
		if form.save != nil {
			return cs.saveTarget(sf, *form.save), cmd
		}
		return outcome{err: form.err}, cmd
	case cs.drop.open && key.Matches(msg, sf.keys.Quit):
		return outcome{err: sf.err}, tea.Quit
	case cs.drop.open && cs.drop.target != nil:
		return cs.dropTarget(sf, msg), nil
	case cs.drop.open:
		return cs.dropAction(sf, msg), nil
	}
	var res outcome
	a, onAction := cs.actionRow(sf)
	t, onTarget := cs.targetRow(sf)
	tag, onTag := cs.tagRow(sf)
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back):
		// The screen took the pane's width; the list gets its own back.
		res.then = goes{layout: true}
	case cs.row == int(rowTheme) && key.Matches(msg, sf.keys.Up):
		cs.reading = true
		res.scroll = -1
	case key.Matches(msg, sf.keys.Up):
		cs.row = max(cs.row-1, 0)
	case key.Matches(msg, sf.keys.Down):
		cs.row = min(cs.row+1, cs.lastRow(sf))
	case cs.row == cs.filterRow(sf) && key.Matches(msg, sf.keys.Enter):
		return res, cs.startText(sf, cs.filter, nil)
	case onTag && key.Matches(msg, sf.keys.Enter):
		cmd := cs.startText(sf, tag.description, &tag)
		// The input turns a newline into a space, so writing what it holds
		// would lose them.
		if cs.text.Value() != tag.description {
			cs.text.Blur()
			res.err = fmt.Errorf("the description of %s holds a newline or a tab; change it in tags.md", tag.word())
			return res, nil
		}
		return res, cmd
	case onAction && key.Matches(msg, sf.keys.Delete):
		cs.drop = dropQuestion{open: true, action: sf.actions[a]}
	case onTarget && key.Matches(msg, sf.keys.Delete):
		target := sf.targets[t]
		cs.drop = dropQuestion{open: true, target: &target}
	case onTarget && key.Matches(msg, sf.keys.Enter), cs.row == cs.addTargetRow(sf) && key.Matches(msg, sf.keys.Enter):
		return res, cs.openTargetForm(sf, cs.row-int(configRows))
	case onAction && key.Matches(msg, sf.keys.Enter), cs.row == cs.addRow(sf) && key.Matches(msg, sf.keys.Enter):
		return res, cs.openActionForm(sf, cs.row-cs.actionBase(sf))
	case configRow(cs.row) == rowTrigger && key.Matches(msg, sf.keys.Enter):
		cs.chord.SetValue(cs.ui.TriggerKey)
		cs.chord.CursorEnd()
		return res, cs.chord.Focus()
	case msg.bare(tea.KeyLeft):
		return cs.change(-1)
	case msg.bare(tea.KeyRight), key.Matches(msg, sf.keys.Enter):
		return cs.change(+1)
	}
	return res, nil
}

// chordKey is a press while the trigger key is typed. Enter writes it, Esc
// leaves it as it was.
func (cs *configScreen) chordKey(sf surface, msg keyPress) (outcome, tea.Cmd) {
	res := outcome{err: sf.err}
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back):
		res.err = nil
		cs.chord.Blur()
		return res, nil
	case key.Matches(msg, sf.keys.Enter):
		raw := strings.TrimSpace(cs.chord.Value())
		if _, res.err = core.ParseChord(raw); res.err != nil {
			return res, nil
		}
		if res.err = cs.set("ui", "trigger_key", raw); res.err != nil {
			return res, nil
		}
		cs.ui.TriggerKey = raw
		cs.chord.Blur()
		return res, nil
	case altRune(msg):
		return res, nil
	}
	in, cmd := cs.chord.Update(msg.input())
	cs.chord = in
	return res, cmd
}

// change steps the value of the row under the cursor.
func (cs *configScreen) change(step int) (outcome, tea.Cmd) {
	ui := cs.ui
	switch configRow(cs.row) {
	case rowTheme:
		ui.Theme = cycle(theme.Themes(), cmp.Or(ui.Theme, theme.DefaultTheme), step)
		return cs.setUI(ui, "theme", ui.Theme), nil
	case rowGlyphs:
		ui.Glyphs = cycle(theme.GlyphSets(), cmp.Or(ui.Glyphs, theme.DefaultGlyphs), step)
		return cs.setUI(ui, "glyphs", ui.Glyphs), nil
	case rowRuntime:
		cmd, err := cs.switchRuntime(step)
		return outcome{err: err}, cmd
	}
	return outcome{}, nil
}

// setUI writes one key of [ui], and hands back the theme the surface is
// repainted in.
func (cs *configScreen) setUI(ui config.UI, key, value string) outcome {
	th, err := theme.Lookup(ui.Theme, ui.Glyphs)
	if err != nil {
		return outcome{err: err}
	}
	if err := cs.set("ui", key, value); err != nil {
		return outcome{err: err}
	}
	cs.ui = ui
	return outcome{then: configWritten{theme: &th}}
}

// switchRuntime probes the next runtime choice, off the update loop: a probe
// runs the host's own tool. The choice is written only once a host answers,
// because a configured host that probes badly is a startup error, and the
// next start must not be refused over a choice made here.
func (cs *configScreen) switchRuntime(step int) (tea.Cmd, error) {
	if cs.pick == nil {
		return nil, errors.New("this surface has no runtime hosts to choose from")
	}
	if cs.switching != "" {
		return nil, nil
	}
	// A choice that did not probe is stepped from, not the configured one:
	// stepping from the configured one would offer the refused choice again,
	// and a direction with a broken host in it would go nowhere.
	from := cs.runtimeChoice()
	if cs.refused != "" {
		from = cs.refused
	}
	next := cycle(append([]string{autoRuntime}, cs.runtimes...), from, step)
	want := []string{}
	if next != autoRuntime {
		want = []string{next}
	}
	cs.switching = next
	pick := cs.pick
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), localHostWait)
		defer cancel()
		rt, view, err := pick(ctx, want)
		return runtimeMsg{want: want, runtime: rt, view: view, err: err}
	}, nil
}

// switched takes a probed choice, and writes it when a host answered.
func (cs *configScreen) switched(msg runtimeMsg) error {
	tried := cs.switching
	cs.switching = ""
	if msg.err != nil {
		cs.refused = tried
		return msg.err
	}
	cs.refused = ""
	if err := cs.set("hosts", "runtime", msg.want); err != nil {
		return err
	}
	cs.runtime = msg.want
	return nil
}

// runtimeChoice is the configured runtime preference as the screen names it:
// auto for none, the host for one it offers, and the list as written for
// anything else.
func (cs *configScreen) runtimeChoice() string {
	switch {
	case len(cs.runtime) == 0:
		return autoRuntime
	case len(cs.runtime) == 1 && slices.Contains(cs.runtimes, cs.runtime[0]):
		return cs.runtime[0]
	}
	return strings.Join(cs.runtime, ", ")
}

// helpKind is what the cursor is on, which decides the footer.
func (cs *configScreen) helpKind(sf surface) configHelp {
	_, onAction := cs.actionRow(sf)
	_, onTarget := cs.targetRow(sf)
	_, onTag := cs.tagRow(sf)
	switch {
	case cs.chord.Focused(), cs.text.Focused():
		return configTyping
	case onTag, cs.row == cs.filterRow(sf):
		return configOnText
	case cs.aform.open:
		return configInForm
	case cs.tform.open:
		return cs.tform.helpKind()
	case onAction, onTarget:
		return configOnAction
	case cs.row == cs.addRow(sf), cs.row == cs.addTargetRow(sf):
		return configOnAdd
	case configRow(cs.row) == rowTrigger:
		return configOnText
	}
	return configOnSetting
}

func (cs *configScreen) set(table, key string, value any) error {
	return cs.write(func(root string) error { return config.Set(root, table, key, value) })
}

// write is every write the screen makes to config.toml. The problems are read
// again after it, as a write can mend one: a theme chosen in place of an
// unknown one.
//
// A refusal says the reason without the path of config.toml in front of it:
// the subtitle names the file, and the footer's line is too short for both.
func (cs *configScreen) write(write func(root string) error) error {
	if err := write(cs.root); err != nil {
		return errors.New(strings.TrimPrefix(err.Error(), config.File(cs.root)+": "))
	}
	cs.readProblems()
	return nil
}

// readProblems takes the problems of config.toml as the file holds it now,
// and its default filter.
// A file that does not decode has that as its one problem.
func (cs *configScreen) readProblems() {
	cfg, err := config.Read(cs.root)
	if err != nil {
		cs.problems = []error{err}
		return
	}
	cs.problems = cfg.Problems
	cs.filter = cfg.Filter.Default
}

// cycle is the value step places after current, wrapping at both ends. A
// current value not among them steps onto the first, or the last.
func cycle(values []string, current string, step int) string {
	i := slices.Index(values, current)
	switch {
	case i >= 0:
		return values[(i+step+len(values))%len(values)]
	case step < 0:
		return values[len(values)-1]
	}
	return values[0]
}

// configLabelWidth is the column the values start in.
const configLabelWidth = 14

// shape is text over the whole width: the screen is about no project.
func (cs *configScreen) shape() shape { return shape{at: overSetting(cs.rowAt)} }

// overSetting is what the pointer is over on a settings screen: the row drawn
// on the line, where rowAt has one that takes a click.
func overSetting(rowAt func(line int) (int, bool)) func(x, line int) hovered {
	return func(_, line int) hovered {
		row, ok := rowAt(line)
		if !ok {
			return hovered{}
		}
		return hovered{kind: hoverSetting, index: row}
	}
}

func (cs *configScreen) header(sf surface) header {
	h := header{
		title:    "Configuration",
		subtitle: pathNote(sf.theme, "written to ", config.ContractHome(config.File(sf.configRoot)), " as it changes", sf.list-1),
		unruled:  true,
	}
	if cs.drop.open {
		h.asks = cs.dropPrompt(sf, sf.foot)
	}
	return h
}

func (cs *configScreen) body(sf surface) bodyText {
	text, top, at := cs.screen(sf)
	return bodyText{text: text, offset: cs.offset(sf, text, top, at)}
}

// mouse is the wheel and a click on a row. The wheel scrolls the body past
// the cursor, which stays: the problems over the first row are read so on a
// short terminal, and the next key or click brings the cursor's row back. A
// click puts the cursor on its row, and a second one runs it as Enter does.
func (cs *configScreen) mouse(sf surface, p pointing) (outcome, tea.Cmd) {
	if p.wheel != 0 {
		cs.reading = true
		return outcome{err: sf.err, scroll: p.wheel}, nil
	}
	if p.over.kind != hoverSetting {
		return outcome{err: sf.err}, nil
	}
	cs.row, cs.reading = p.over.index, false
	if !p.twice {
		return outcome{}, nil
	}
	sf.err = nil
	return cs.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
}

func (cs *configScreen) help(sf surface) []key.Binding {
	return sf.keys.helpForConfig(cs.helpKind(sf))
}

// screen stands in the list's place while the screen is up, and the lines
// the body keeps in view, from top to at, the line the cursor is on.
//
// The lines kept are more than the cursor's where the cursor alone would
// leave something out of reach: a section's first row keeps its heading, and
// a form just opened keeps all of its lines. The problems over the first row
// are reached by Up on it and by the wheel, not kept: on a short terminal
// they would push the cursor out of view.
func (cs *configScreen) screen(sf surface) (text string, top, at int) {
	th := sf.theme
	w, hover := sf.list, sf.over.at(hoverSetting)
	var b strings.Builder
	cs.lines = map[int]int{}
	cs.headings = map[int]bool{}
	// headAt is the line of the last heading drawn, while no row stands
	// under it yet.
	headAt := -1
	heading := func(h string) {
		b.WriteString(h)
		headAt = strings.Count(b.String(), "\n") - 1
		cs.headings[headAt] = true
	}
	marked := func(r int, label, value, mark, note string, isKey bool) {
		// While a form is open its own cursor is the one on screen.
		sel := cs.row == r && !cs.tform.open && !cs.aform.open
		line := strings.Count(b.String(), "\n")
		cs.lines[line] = r
		if sel {
			top, at = line, line
			if headAt >= 0 {
				top = headAt
			}
		}
		headAt = -1
		b.WriteString(markedLine(th, sel, r == hover, label, value, mark, note, w, isKey) + "\n")
	}
	row := func(r int, label, value, note string, isKey bool) { marked(r, label, value, "", note, isKey) }
	// form draws a form's lines, and keeps its cursor's line in view, or
	// every line of it the first time it is drawn.
	form := func(lines []string, cursor int) {
		start := strings.Count(b.String(), "\n")
		top, at = start+cursor, start+cursor
		if cs.placeForm {
			cs.placeForm = false
			top, at = start, start+len(lines)-1
		}
		headAt = -1
		b.WriteString(strings.Join(lines, "\n") + "\n")
	}
	info := func(label, value, note string) {
		line := th.Path.Render("  ") + th.Label.Render(pad(label, configLabelWidth)) + th.NameDim.Render(value) + th.Path.Render("  "+note)
		b.WriteString(clipTo(line, w) + "\n")
	}

	// The problems stand over the rows: a theme the file names and the
	// screen cannot draw is shown here as the default, and only this says
	// why (decisions/0085). Each is wrapped, not cut: a file that does not
	// decode is named by its path before the reason.
	for _, err := range cs.problems {
		b.WriteString(hang("  ", err.Error(), w, th.Attention) + "\n")
	}
	// The first section's air is the blank line over the screen.
	first := screenHeading(th, "Appearance", w)
	if len(cs.problems) == 0 {
		first = strings.TrimPrefix(first, "\n")
	}
	heading(first)
	row(int(rowTheme), "Theme", "‹ "+cmp.Or(cs.ui.Theme, theme.DefaultTheme)+" ›", "", false)
	row(int(rowGlyphs), "Glyphs", "‹ "+cmp.Or(cs.ui.Glyphs, theme.DefaultGlyphs)+" ›", "", false)
	trigger, triggerNote := cmp.Or(cs.ui.TriggerKey, config.DefaultTriggerKey), "the desktop key that opens revier"
	if cs.chord.Focused() {
		trigger, triggerNote = typedSetting(th, cs.chord, triggerNote, w)
	}
	row(int(rowTrigger), "Trigger key", trigger, triggerNote, false)

	heading(screenHeading(th, "Hosts", w))
	note := "in use: " + hostName(sf.core.Runtime)
	if cs.switching != "" {
		note = "checking " + cs.switching + "…"
	}
	row(int(rowRuntime), "Runtime", "‹ "+cs.runtimeChoice()+" ›", note, false)
	info("Window", hostName(sf.core.Window), "detected at start")

	heading(screenHeading(th, "Targets", w))
	tform := func() { form(cs.tform.lines(th, w)) }
	// Where a form stands is found only while one is open: each render
	// would otherwise compare every shared target for a form that is not
	// there.
	tat := -1
	if cs.tform.open {
		tat, _ = cs.tform.sharedAt(sf.targets)
	}
	notes := make([]string, len(sf.targets))
	for i, t := range sf.targets {
		notes[i] = describeTarget(t)
	}
	names, marks := targetNames(th, sf.targets, notes, w)
	for i, t := range sf.targets {
		marked(int(configRows)+i, keyLabel(t.Key), names[i], marks[i], notes[i], true)
		if tat == i {
			tform()
		}
	}
	row(cs.addTargetRow(sf), "+", "add a target", "every project has it", true)
	if tat == len(sf.targets) {
		tform()
	}

	heading(screenHeading(th, "Actions", w))
	aform := func() { form(cs.aform.lines(th, w)) }
	aat := -1
	if cs.aform.open {
		aat, _ = cs.aform.at(sf.actions)
	}
	for i, act := range sf.actions {
		row(cs.actionBase(sf)+i, keyLabel(act.Key), act.Name, joinCommand(act.Run), true)
		if aat == i {
			aform()
		}
	}
	row(cs.addRow(sf), "+", "add an action", "run in the selected project, bound to a key", true)
	if aat == len(sf.actions) {
		aform()
	}
	cs.tagsScreen(sf, &b, heading, row, hover)
	return b.String(), top, at
}

// offset is the first line in view of text, the screen as drawn, that keeps
// the lines top to at in view, at the least scroll that does it. Lines more than the body holds show from top.
// A heading left alone on the last line, its rows under the screen, reads
// as an empty section, so the body scrolls on a line to show its first row
// when that keeps top in view.
func (cs *configScreen) offset(sf surface, text string, top, at int) int {
	if cs.reading {
		return sf.offset
	}
	h, last := sf.room, lastOffset(text, sf.room)
	offset := min(sf.offset, last)
	switch {
	case at-top+1 > h, top < offset:
		offset = top
	case at >= offset+h:
		offset = at + 1 - h
	}
	if cs.headings[offset+h-1] && top > offset {
		offset++
	}
	// A heading's blank line on the first line stands under the subtitle's
	// own: two empty lines of a short body. The heading takes its place when
	// that keeps top in view.
	if cs.headings[offset+1] && top > offset && offset < last {
		offset++
	}
	return offset
}

// rowAt is the row drawn on a body line. A form, a value being typed and a
// delete question hold the screen, so no row takes a click while one is up.
func (cs *configScreen) rowAt(line int) (int, bool) {
	if cs.chord.Focused() || cs.text.Focused() || cs.aform.open || cs.tform.open || cs.drop.open {
		return 0, false
	}
	r, ok := cs.lines[line]
	return r, ok
}

// hostName is a host's name, or "none" for no host.
func hostName(h interface{ Name() string }) string {
	if h == nil {
		return "none"
	}
	return h.Name()
}
