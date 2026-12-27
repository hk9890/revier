package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The config screen, alt+c: one row per key of config.toml it can change.
// A change is written the moment it is made, with the file's comments kept
// (config.Set), and applied the moment it is written: the theme and the
// glyphs repaint the surface. The window host is shown and not offered: which one a
// machine has is its desktop's, not a choice. The Tags section is configtags.go's.

// configKey opens the config screen, and closes it from its rows.
const configKey = "alt+c"

// configRow is a row of the screen the cursor can be on.
type configRow int

const (
	rowTheme configRow = iota
	rowGlyphs
	rowTrigger
	configRows
)

// configScreen is the config screen: where its cursor is, the forms it has
// open, and the keys of config.toml it changes itself.
type configScreen struct {
	root      string          // the configuration root config.toml and tags.md are under
	windowSet bool            // config.toml named the window host when revier started, the one time [hosts] is read
	ui        config.UI       // [ui] as config.toml holds it, read with problems: an unknown theme or glyph set is empty
	problems  []error         // what config.toml declares that nothing can use, read at the open, after each write and with the files
	refused   []error         // why each shared target cannot be used, parallel to them and read with them (config.SharedRefusals)
	row       int             // the row the cursor is on
	chord     textinput.Model // the trigger key, while it is typed
	tform     targetForm      // the shared target being added or changed, while its form is up
	drop      *dropQuestion   // the shared target the delete question waits on a y for, nil for none
	filter    string          // [filter] default as config.toml holds it
	text      textinput.Model // the default filter or a tag's description, while it is typed
	opened    string          // what chord or text held as it opened, which Enter does not write: the file can hold another value by then
	described *catalogRow     // the tag whose description text holds; nil for the default filter
	settingsScroll
}

func newConfigScreen(th theme.Theme, cfg *config.Config, root string) configScreen {
	text := newFieldInput(th)
	text.CharLimit = 0
	return configScreen{root: root, windowSet: len(cfg.Hosts.Window) > 0, ui: cfg.UI, chord: newChordInput(th), filter: cfg.Filter.Default, text: text}
}

// configWritten is a change the screen wrote to config.toml or to tags.md,
// applied the moment it is written: the surface takes what the file now
// holds.
type configWritten struct {
	theme   *theme.Theme           // [ui] changed: the theme to repaint in
	targets *config.TargetsWritten // the shared targets changed: they, and the projects loaded with them
	tags    bool                   // tags.md written: the surface reads it again
}

func (w configWritten) apply(m *Model) tea.Cmd {
	switch {
	case w.theme != nil:
		m.applyTheme(*w.theme)
	case w.targets != nil:
		m.setFiles(w.targets.Shared, m.named, w.targets.Projects)
		m.writes++
		m.reloadViews()
		m.config.refused = config.SharedRefusals(m.projects, m.shared, m.usable)
	case w.tags:
		was := m.config.place(m.surface())
		m.tagDoc, m.tagDocErr = readTagDoc(m.configRoot)
		m.config.follow(m.surface(), was)
	}
	return nil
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
	m.config.refused = config.SharedRefusals(m.projects, m.shared, m.usable)
	m.body.SetYOffset(0)
	m.screen = m.config
	return m, nil
}

// applyTheme repaints every part of the surface that was built with a theme,
// in the colours the terminal shows. The lists keep their items and cursors;
// only their styles change.
func (m *Model) applyTheme(th theme.Theme) {
	th = th.In(m.profile)
	m.theme = &th
	m.machines.restyle(th)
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
	cs.tform = targetForm{}
	cs.drop = nil
	cs.moved()
	cs.readProblems()
}

// key is every press on the config screen. Left and right change the row's
// value; Enter does the same, or opens the trigger key for typing. Up on the
// first row scrolls the body a line up, into the problems over it, if any.
func (cs *configScreen) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	cs.moved()
	switch {
	case cs.chord.Focused():
		return cs.chordKey(sf, msg)
	case cs.text.Focused():
		return cs.textKey(sf, msg)
	case cs.tform.open:
		form, cmd := cs.tform.key(sf, msg)
		if form.save != nil {
			return cs.saveTarget(sf, *form.save), cmd
		}
		return outcome{err: form.err}, cmd
	case cs.drop != nil && key.Matches(msg, sf.keys.Quit):
		return outcome{err: sf.err}, tea.Quit
	case cs.drop != nil:
		return cs.dropTarget(sf, msg), nil
	}
	var res outcome
	t, onTarget := cs.targetRow(sf)
	tag, onTag := cs.tagRow(sf)
	by, moves := sf.keys.move(msg, rowsOnPage(cs.lines, cs.row, sf.page))
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back), msg.String() == configKey:
		// The screen took the pane's width; the list gets its own back.
		res.then = goes{layout: true}
	case cs.row == int(rowTheme) && len(cs.problems) > 0 && key.Matches(msg, sf.keys.Up):
		if cs.readsOn(-1) {
			res.scroll = -1
		}
	case moves:
		cs.row = clampRow(cs.row+by, cs.lastRow(sf)+1)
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
	case onTarget && key.Matches(msg, sf.keys.Delete):
		cs.drop = &dropQuestion{name: sf.targets[t].Name, place: placeOf(sf.shared, t)}
	case onTarget && key.Matches(msg, sf.keys.Enter), cs.row == cs.addTargetRow(sf) && key.Matches(msg, sf.keys.Enter):
		return res, cs.openTargetForm(sf, cs.row-int(configRows))
	case configRow(cs.row) == rowTrigger && key.Matches(msg, sf.keys.Enter):
		cs.chord.SetValue(cs.ui.TriggerKey)
		cs.opened = cs.chord.Value()
		cs.chord.CursorEnd()
		return res, cs.chord.Focus()
	case msg.bare(tea.KeyLeft):
		return cs.change(-1), nil
	case msg.bare(tea.KeyRight), key.Matches(msg, sf.keys.Enter):
		return cs.change(+1), nil
	}
	return res, nil
}

// chordKey is a press while the trigger key is typed. Enter writes it, an empty
// one for the default that the empty field shows; Esc leaves it as it was.
func (cs *configScreen) chordKey(sf surface, msg keyPress) (outcome, tea.Cmd) {
	var res outcome
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back):
		cs.chord.Blur()
		return res, nil
	case key.Matches(msg, sf.keys.Enter):
		raw := strings.TrimSpace(cs.chord.Value())
		if raw == cs.opened {
			// The file can hold another key by now, which nobody asked to lose.
			cs.chord.Blur()
			return res, nil
		}
		if raw != "" {
			if res.err = typedDesktopKey(raw); res.err != nil {
				return res, nil
			}
		}
		if res.err = triggerTaken(sf, raw); res.err != nil {
			return res, nil
		}
		if res.err = cs.set("ui", "trigger_key", raw); res.err != nil {
			return res, nil
		}
		res.said = rekeyed(sf, revier.Target{Key: cmp.Or(cs.opened, config.DefaultTriggerKey)}, revier.Target{Key: cmp.Or(raw, config.DefaultTriggerKey)})
		cs.chord.Blur()
		return res, nil
	case altRune(msg):
		return res, nil
	}
	in, cmd := typeIn(cs.chord, msg, sf)
	cs.chord = in
	return res, cmd
}

// triggerTaken is why typed cannot be the trigger key, nil where it can: a target
// of config.toml has it, or one of a project, which it names.
func triggerTaken(sf surface, typed string) error {
	ui := config.UI{TriggerKey: typed}
	for _, t := range sf.targets {
		if err := ui.SharesTrigger(t); err != nil {
			return err
		}
	}
	for _, p := range sf.projects {
		for _, t := range p.Targets {
			if err := ui.SharesTrigger(t); err != nil {
				return fmt.Errorf("%s: %w", p.Name, err)
			}
		}
	}
	return nil
}

// change steps the value of the row under the cursor.
func (cs *configScreen) change(step int) outcome {
	switch configRow(cs.row) {
	case rowTheme:
		return cs.setUI("theme", cycle(theme.Themes(), cmp.Or(cs.ui.Theme, theme.DefaultTheme), step))
	case rowGlyphs:
		return cs.setUI("glyphs", cycle(theme.GlyphSets(), cmp.Or(cs.ui.Glyphs, theme.DefaultGlyphs), step))
	}
	return outcome{}
}

// setUI writes one key of [ui], and hands back the theme the surface is
// repainted in.
func (cs *configScreen) setUI(key, value string) outcome {
	if err := cs.set("ui", key, value); err != nil {
		return outcome{err: err}
	}
	th, err := theme.Lookup(cs.ui.Theme, cs.ui.Glyphs)
	if err != nil {
		return outcome{err: err}
	}
	return outcome{then: configWritten{theme: &th}}
}

// helpKind is what the cursor is on, which decides the footer.
func (cs *configScreen) helpKind(sf surface) configHelp {
	_, onTarget := cs.targetRow(sf)
	_, onTag := cs.tagRow(sf)
	switch {
	case cs.chord.Focused(), cs.text.Focused():
		return configTyping
	case onTag, cs.row == cs.filterRow(sf):
		return configOnText
	case cs.tform.open:
		return cs.tform.helpKind()
	case onTarget:
		return configOnTarget
	case cs.row == cs.addTargetRow(sf):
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
func (cs *configScreen) write(write func(root string) error) error {
	if err := write(cs.root); err != nil {
		return notWritten(err, config.File(cs.root))
	}
	cs.readProblems()
	return nil
}

// dropQuestion is the shared target the delete question is about.
type dropQuestion struct {
	name  revier.TargetName
	place sharedPlace
}

// configPlace is what the cursor is on: the rows under it can be more or fewer
// once the files are read again.
type configPlace struct {
	row    int               // its index
	filter int               // the index of the default filter's row then
	target *sharedPlace      // the shared target of the row, nil for none
	name   revier.TargetName // its name
	nth    int               // how many targets of its name stand over it
	tag    *catalogRow       // its tag, nil for none
}

func (cs *configScreen) place(sf surface) configPlace {
	p := configPlace{row: cs.row, filter: cs.filterRow(sf)}
	if i, ok := cs.targetRow(sf); ok {
		target := placeOf(sf.shared, i)
		p.target, p.name = &target, sf.targets[i].Name
		p.nth = len(sameName(sf.targets[:i], p.name))
	}
	if tag, ok := cs.tagRow(sf); ok {
		p.tag = &tag
	}
	// A description just written, too: its tag can have had a row past the last.
	if cs.described != nil && (cs.text.Focused() || cs.row > cs.lastRow(sf)) {
		p.tag = cs.described
	}
	return p
}

// follow puts the cursor back on what it was on. What is gone leaves it on the
// row now in its place, but a description being typed keeps a row of its own,
// past the last.
func (cs *configScreen) follow(sf surface, was configPlace) {
	last := cs.lastRow(sf)
	switch {
	case was.tag != nil:
		if i := cs.tagIndex(sf, *was.tag); i >= 0 {
			cs.row = i
			return
		}
		if cs.text.Focused() {
			cs.row = last + 1
			return
		}
	case was.target != nil:
		// config.toml can hold a name twice, which revier refuses on the second:
		// a target that changed is then the one in its place among them.
		if i, ok := was.target.in(sf.shared); ok {
			cs.row = int(configRows) + i
			return
		}
		if same := sameName(sf.targets, was.name); len(same) > 0 {
			cs.row = int(configRows) + same[min(was.nth, len(same)-1)]
			return
		}
		cs.row = min(cs.row, last)
		return
	case was.row < int(configRows):
		return
	}
	cs.row = min(max(cs.filterRow(sf)+was.row-was.filter, cs.addTargetRow(sf)), last)
}

// sameName is the indices of the targets called name.
func sameName(targets []revier.Target, name revier.TargetName) []int {
	var out []int
	for i, t := range targets {
		if t.Name == name {
			out = append(out, i)
		}
	}
	return out
}

// readProblems takes the problems of config.toml as the file holds it now,
// its [ui] and its default filter. The surface keeps the theme it is drawn in
// until one is chosen here.
// A file that does not decode has that as its one problem.
func (cs *configScreen) readProblems() {
	cfg, err := config.Read(cs.root)
	if err != nil {
		cs.problems = []error{err}
		return
	}
	cs.problems = cfg.Problems
	cs.ui = cfg.UI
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
// An open form's rows take the clicks in place of the screen's.
func (cs *configScreen) shape() shape {
	if cs.tform.open {
		return shape{at: cs.tform.rowAt}
	}
	return shape{at: cs.settingAt}
}

// settingAt is the row under the pointer, and the arrow of its value.
func (cs *configScreen) settingAt(x, line int) hovered {
	over := overSetting(cs.rowAt)(x, line)
	if over.kind != hoverSetting {
		return over
	}
	switch at, width := x-2-configLabelWidth, lipgloss.Width(cs.stepped(configRow(over.index))); {
	case at < 0 || at >= width:
	case at < lipgloss.Width(stepBack):
		over.step = -1
	case at >= width-lipgloss.Width(stepOn):
		over.step = 1
	}
	return over
}

// The arrows around a value that steps, each a button with the blank beside it.
const (
	stepBack = "‹ "
	stepOn   = " ›"
)

// stepped is the value of a row whose arrows step it, empty for another row.
// The value stands in the middle of the widest one's room, so an arrow stays
// under the pointer that clicks it again.
func (cs *configScreen) stepped(r configRow) string {
	var value string
	var values []string
	switch r {
	case rowTheme:
		value, values = cmp.Or(cs.ui.Theme, theme.DefaultTheme), theme.Themes()
	case rowGlyphs:
		value, values = cmp.Or(cs.ui.Glyphs, theme.DefaultGlyphs), theme.GlyphSets()
	default:
		return ""
	}
	width := 0
	for _, v := range values {
		width = max(width, lipgloss.Width(v))
	}
	left := (width - lipgloss.Width(value)) / 2
	return stepBack + pad(strings.Repeat(" ", left)+value, width) + stepOn
}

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

// rowsOnPage is a page of a settings screen for keyMap.move: how many rows
// after the cursor's row, or before it, are drawn in the next room lines. The
// headings, a form and wrapped text between the rows are lines and no rows.
func rowsOnPage(lines map[int]int, row, room int) func(dir int) int {
	return func(dir int) int {
		at := 0
		for line, r := range lines {
			if r == row {
				at = line
			}
		}
		page := 1
		for line, r := range lines {
			if away := (line - at) * dir; away > 0 && away <= room {
				page = max(page, (r-row)*dir)
			}
		}
		return page
	}
}

func (cs *configScreen) header(sf surface) header {
	file := config.File(sf.configRoot)
	if cs.row > cs.filterRow(sf) {
		file = config.TagDocFile(sf.configRoot)
	}
	h := header{
		title:    "Configuration",
		subtitle: pathNote(sf.theme, "written to ", config.ContractHome(file), " as it changes", sf.list-1),
		unruled:  true,
	}
	if cs.drop != nil {
		h.asks = dropLine(sf.theme, string(cs.drop.name), sf.foot, "delete target %q from every project?", "delete %q from every project?", "delete %q everywhere?", "delete %q?")
	}
	return h
}

func (cs *configScreen) body(sf surface) bodyText {
	text, top, at := cs.screen(sf)
	return bodyText{text: text, offset: cs.offset(sf, text, top, at), more: true}
}

// mouse is the wheel and a click on a row. The wheel scrolls the body past
// the cursor, which stays: the problems over the first row are read so on a
// short terminal, and the next key brings the cursor's row back. A click puts
// the cursor on its row, where it is, and a second one runs it as Enter does. A
// click on an arrow of the row's value steps it, each time. In an open form a
// click goes to the field.
func (cs *configScreen) mouse(sf surface, p pointing) (outcome, tea.Cmd) {
	if p.wheel != 0 {
		cs.wheeled()
		return outcome{err: sf.err, scroll: p.wheel}, nil
	}
	if p.over.kind == hoverFormRow {
		cs.chosen()
		return outcome{}, cs.tform.click(p.over.index)
	}
	if p.over.kind != hoverSetting {
		return outcome{err: sf.err}, nil
	}
	cs.row = p.over.index
	cs.chosen()
	if p.over.step != 0 {
		return cs.change(p.over.step), nil
	}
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
	marked := func(r int, label, value, mark, note string, noteStyle lipgloss.Style, isKey bool) {
		// While a form is open its own cursor is the one on screen.
		sel := cs.row == r && !cs.tform.open
		line := strings.Count(b.String(), "\n")
		cs.lines[line] = r
		if sel {
			top, at = line, line
			if headAt >= 0 {
				top = headAt
			}
		}
		headAt = -1
		b.WriteString(markedLine(th, sel, r == hover, label, value, mark, note, noteStyle, w, isKey) + "\n")
	}
	row := func(r int, label, value, note string, isKey bool) { marked(r, label, value, "", note, th.Path, isKey) }
	// tform draws the target form's lines, and keeps its cursor's line in
	// view, or every line of it the first time it is drawn.
	tform := func() {
		lines, cursor := cs.tform.lines(th, w, sf.over.at(hoverFormRow))
		start := strings.Count(b.String(), "\n")
		cs.tform.top = start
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
		b.WriteString(ellipsis(line, w) + "\n")
	}

	// The problems stand over the rows: a theme the file names and the
	// screen cannot draw is shown here as the default, and only this says
	// why (decisions/0085). Each is wrapped, not cut: a file that does not
	// decode is named by its path before the reason. The lines after a problem's
	// first stand further in, so the next problem is told from them.
	for _, err := range cs.problems {
		indent, lines := "  ", wrap(err.Error(), w-2)
		if len(lines) > 1 {
			lines = wrap(err.Error(), w-4)
		}
		for _, line := range lines {
			b.WriteString(indent + th.Attention.Render(line) + "\n")
			indent = "    "
		}
	}
	// The first section's air is the blank line over the screen.
	first := screenHeading(th, "Appearance", w)
	if len(cs.problems) == 0 {
		first = strings.TrimPrefix(first, "\n")
	}
	heading(first)
	row(int(rowTheme), "Theme", cs.stepped(rowTheme), "", false)
	row(int(rowGlyphs), "Glyphs", cs.stepped(rowGlyphs), "", false)
	trigger, triggerNote := keyLabel(cmp.Or(cs.ui.TriggerKey, config.DefaultTriggerKey)), "the desktop key that opens revier"
	if cs.chord.Focused() {
		trigger, triggerNote = typedSetting(th, cs.chord, triggerNote, w)
	}
	row(int(rowTrigger), "Trigger key", trigger, triggerNote, false)

	heading(screenHeading(th, "Hosts", w))
	windowNote := "detected at start"
	if cs.windowSet {
		windowNote = "from [hosts] in config.toml"
	}
	info("Window", hostName(sf.core.Window), windowNote)

	heading(screenHeading(th, "Targets", w))
	// Where a form stands is found only while one is open: each render
	// would otherwise compare every shared target for a form that is not
	// there.
	tat := -1
	if cs.tform.open {
		tat, _ = cs.tform.sharedAt(sf.shared)
	}
	notes, noteStyles := make([]string, len(sf.targets)), make([]lipgloss.Style, len(sf.targets))
	for i, t := range sf.targets {
		notes[i], noteStyles[i] = targetNote(th, t, cs.refused[i], describeTarget(t))
	}
	const addNote = "every project has it"
	names, marks, add := targetNames(th, sf.targets, notes, addNote, w)
	keys := keyColumn(sf.targets, w)
	for i, t := range sf.targets {
		marked(int(configRows)+i, keyCell(keyLabel(t.Key), keys), names[i], marks[i], notes[i], noteStyles[i], true)
		if tat == i {
			tform()
			b.WriteString("\n")
		}
	}
	row(cs.addTargetRow(sf), keyCell("+", keys), add, addNote, true)
	if tat == len(sf.targets) {
		tform()
	}

	under := func(lines string) {
		b.WriteString(lines + "\n")
		at = strings.Count(b.String(), "\n") - 1
	}
	cs.tagsScreen(sf, &b, heading, under, row, hover)
	return strings.TrimSuffix(b.String(), "\n"), top, at
}

// rowAt is the row drawn on a body line. A value being typed and a delete
// question hold the screen, so no row takes a click while one is up.
func (cs *configScreen) rowAt(line int) (int, bool) {
	if cs.chord.Focused() || cs.text.Focused() || cs.drop != nil {
		return 0, false
	}
	r, ok := cs.lines[line]
	return r, ok
}

// dropLine is a delete question in the footer that y answers, w columns wide,
// and its answers. asks is the question in its forms, the longest first, each
// with a %q for the name it asks about. The answers are never cut, as the y is
// the one key that acts. Where the name has no room, the answers are said short,
// then the question takes a shorter form, and only the shortest cuts the name.
func dropLine(th theme.Theme, name string, w int, asks ...string) string {
	hints := []keyHint{{"y", "delete"}, {"any other key", "keep"}}
	room := func() int { return w - 3 - lipgloss.Width(keyHints(th, hints...)) }
	fits := func(ask string) bool { return lipgloss.Width(fmt.Sprintf(ask, name)) <= room() }
	if !fits(asks[0]) {
		hints = []keyHint{{"y", "delete"}, {"other", "keep"}}
	}
	for len(asks) > 1 && !fits(asks[0]) {
		asks = asks[1:]
	}
	fixed := lipgloss.Width(fmt.Sprintf(asks[0], ""))
	question := ellipsis(fmt.Sprintf(asks[0], ellipsis(name, max(room()-fixed, 1))), room())
	return th.Attention.Render(" "+question+"  ") + keyHints(th, hints...)
}

// hostName is a host's name, or "none" for no host.
func hostName(h interface{ Name() string }) string {
	if h == nil {
		return "none"
	}
	return h.Name()
}
