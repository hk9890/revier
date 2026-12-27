package tui

import (
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The targets section of the config screen: the shared targets of
// config.toml (decisions/0059), one row each, and a row that adds one.
// Enter opens a target's form (rows), with the panels of a tab as a list with
// a form of their own. alt+d deletes a target after a y.
// A change is written as it is saved
// (config.AddTarget, ReplaceTarget, RemoveTarget), and the projects are
// loaded again with it, so the surface has the new targets at once. The
// project screen opens the same form on a project's targets
// (projectscreen.go).

// The text fields of a target form.
const (
	tfName = iota
	tfKey
	tfRuntimeName
	tfRuntimeCommand
	tfRuntimeTitle
	tfRuntimeClass
	tfRuntimePlace
	tfRuntimeInside
	tfRuntimeTabs
	tfRuntimeActive
	tfWindowName
	tfWindowCommand
	tfWindowTitle
	tfWindowClass
	tfWindowPlace
	tfCommandRun
	tfCommandTimeout
	targetFields
)

// formRowKind is what a row of the target form holds.
type formRowKind int

const (
	rowField    formRowKind = iota // a text field
	rowHome                        // the home flag
	rowPanel                       // one panel of the runtime
	rowAddPanel                    // the row that adds a panel
)

// formRow is one row of the target form. section names the heading that
// stands above it, when it is the first row of one.
type formRow struct {
	kind    formRowKind
	field   int // the text field, for rowField; the panel, for rowPanel
	label   string
	note    string
	section string
}

// panelDraft is a panel as the form holds it, and the index it has in the
// file, or -1 for a new one.
type panelDraft struct {
	spec revier.PanelSpec
	from int
}

// targetForm is a target being added or changed: a shared one on the config
// screen, or a project's on the project screen.
type targetForm struct {
	open   bool
	adds   bool          // whether the form adds a target
	base   revier.Target // the target as read, for the values the form does not show
	at     sharedPlace   // on the config screen: which shared target it is
	cursor int           // the row the cursor is on
	home   bool
	fields [targetFields]textinput.Model
	panels []panelDraft
	panel  panelForm
	top    int   // the body line of the form's first line
	drawn  []int // the row a click on each of its lines reaches, -1 for none; while a panel form is open, that one's field

	// On the project screen: the name the project file has the target
	// under, empty for none, and the shared target it is or overrides.
	was    revier.TargetName
	shared *targetValues
}

// targetValues is a target as the form's rows show it.
type targetValues struct {
	home   bool
	fields [targetFields]string
	panels []revier.PanelSpec
}

func valuesOf(t revier.Target) targetValues {
	v := targetValues{home: t.Home}
	v.fields[tfName], v.fields[tfKey] = string(t.Name), t.Key
	fill := func(r *revier.Realization, name, command, title, class, place int) {
		if r == nil {
			return
		}
		v.fields[name] = r.Name
		v.fields[command] = joinCommand(r.Launch)
		v.fields[title] = r.Match.Title
		v.fields[class] = r.Match.Class
		v.fields[place] = r.Place
	}
	fill(t.Runtime, tfRuntimeName, tfRuntimeCommand, tfRuntimeTitle, tfRuntimeClass, tfRuntimePlace)
	fill(t.Window, tfWindowName, tfWindowCommand, tfWindowTitle, tfWindowClass, tfWindowPlace)
	if t.Runtime != nil {
		v.fields[tfRuntimeInside] = string(t.Runtime.Inside)
		v.fields[tfRuntimeTabs] = joinTabs(t.Runtime.Tabs)
		v.fields[tfRuntimeActive] = string(t.Runtime.Active)
		v.panels = t.Runtime.Panels
	}
	if c := t.Command; c != nil {
		v.fields[tfCommandRun] = joinCommand(c.Run)
		v.fields[tfCommandTimeout] = c.Timeout
	}
	return v
}

// joinTabs is a list of tabs as the form and a target's row show it.
func joinTabs(tabs []revier.TargetName) string {
	names := make([]string, len(tabs))
	for i, tab := range tabs {
		names[i] = string(tab)
	}
	return strings.Join(names, ", ")
}

// splitTabs is the list of tabs a field holds: names with a comma or a space
// between them.
func splitTabs(s string) []revier.TargetName {
	var tabs []revier.TargetName
	for _, name := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		tabs = append(tabs, revier.TargetName(name))
	}
	return tabs
}

// The fields of the panel form.
const (
	pfKind = iota
	pfTitle
	pfCommand
	pfAgent
	panelFields
)

// panelForm is one panel being added or changed, inside a target form.
type panelForm struct {
	open    bool
	index   int // the panel changed, or len(panels) for a new one
	field   int
	kind    revier.PanelKind
	title   textinput.Model
	command textinput.Model
	agent   textinput.Model
}

var panelKinds = []string{string(revier.PanelAgent), string(revier.PanelShell), string(revier.PanelTool)}

// targetRow is the shared target the config screen's cursor is on, if any.
func (cs *configScreen) targetRow(sf surface) (int, bool) {
	i := cs.row - int(configRows)
	return i, i >= 0 && i < len(sf.targets)
}

// addTargetRow is the row that adds a shared target.
func (cs *configScreen) addTargetRow(sf surface) int { return int(configRows) + len(sf.targets) }

// openTargetForm opens the form for shared target i, or for a new one when i
// is past the last.
func (cs *configScreen) openTargetForm(sf surface, i int) tea.Cmd {
	var t *revier.Target
	if i < len(sf.targets) {
		t = &sf.targets[i]
	}
	cs.tform = newTargetForm(sf.theme, t)
	if t != nil {
		cs.tform.at = placeOf(sf.shared, i)
	}
	cs.placeForm = true
	return cs.tform.focus()
}

// sharedAt is where the shared target the form changes is in targets now:
// past the last for a new one. A target that is gone, or no longer as the
// form read it, is false, and past the last too, where the screen shows its
// form. The form keeps the target, not its place: the files read again at
// the focus can replace the list while the form is open, and its panels
// point into the target as read.
func (f targetForm) sharedAt(shared []map[string]any) (int, bool) {
	if f.adds {
		return len(shared), true
	}
	i, ok := f.at.in(shared)
	if !ok {
		return len(shared), false
	}
	return i, true
}

// sharedPlace is a [[target]] table of config.toml, and which one it is of those
// that hold the same. It is the table and not the target read from it, which
// lacks what is wrong with it: two broken targets of one name can read the same.
type sharedPlace struct {
	table    map[string]any
	nth, all int
}

func placeOf(shared []map[string]any, i int) sharedPlace {
	same := equalTables(shared, shared[i])
	return sharedPlace{table: shared[i], nth: slices.Index(same, i), all: len(same)}
}

// in is where the table is in shared now. It is false where the table is not
// there as it was, or where more or fewer hold the same: nothing says which of
// them it is.
func (p sharedPlace) in(shared []map[string]any) (int, bool) {
	same := equalTables(shared, p.table)
	if len(same) == 0 || len(same) != p.all {
		return 0, false
	}
	return same[p.nth], true
}

// equalTables is the indices of the tables of shared that hold what table does.
func equalTables(shared []map[string]any, table map[string]any) []int {
	var out []int
	for i, have := range shared {
		if reflect.DeepEqual(have, table) {
			out = append(out, i)
		}
	}
	return out
}

// filesChanged is a press that found config.toml changed since the surface read
// it, as a write refused for it: the files are read again, so the next try is
// over what they hold.
type filesChanged struct{}

func (filesChanged) apply(m *Model) tea.Cmd { return m.reloadFiles() }

// targetsRefused is a write of the shared targets that failed with err. changed
// is what the footer says where the file changed since it was read.
func targetsRefused(err error, changed string) outcome {
	if errors.Is(err, config.ErrTargetsChanged) {
		return outcome{err: errors.New(changed), then: filesChanged{}}
	}
	return outcome{err: err}
}

// changedUnderForm is what to do about a config.toml that changed while the
// form was open: the edit is kept where its target is still as the form read it.
func (cs *configScreen) changedUnderForm() string {
	if cfg, err := config.Read(cs.root); err == nil {
		if _, ok := cs.tform.sharedAt(cfg.Targets); ok {
			return "config.toml changed elsewhere; " + saveFormKey + " tries again"
		}
	}
	return "config.toml changed; Esc and open the form again"
}

// saveTarget writes the form's target, and hands back the shared targets and
// the projects loaded again with it. A target changed that left config.toml
// is not written, and the form stays.
func (cs *configScreen) saveTarget(sf surface, edit config.TargetEdit) outcome {
	i, ok := cs.tform.sharedAt(sf.shared)
	if !ok {
		return outcome{err: fmt.Errorf("target %q is no longer in config.toml as the form read it; Esc and open it again", cs.tform.base.Name)}
	}
	t := edit.Target
	for j, other := range sf.targets {
		if j != i && other.Name == t.Name {
			return outcome{err: fmt.Errorf("a shared target named %q exists already", t.Name)}
		}
	}
	var written config.TargetsWritten
	err := cs.write(func(root string) (err error) {
		if cs.tform.adds {
			written, err = config.AddTarget(root, sf.shared, t)
			return err
		}
		written, err = config.ReplaceTarget(root, i, sf.shared, edit)
		return err
	})
	if err != nil {
		return targetsRefused(err, cs.changedUnderForm())
	}
	said := rekeyed(sf, cs.tform.base, t)
	cs.tform = targetForm{}
	cs.row = int(configRows) + i
	return outcome{said: said, then: configWritten{targets: &written}}
}

// dropTarget takes the key that answers the delete question for a shared
// target. Only y deletes, and a delete a project would not load without is
// refused and named; ctrl+c quits before it gets here. A target that left
// config.toml, or changed, while the question waited is not deleted, nor is
// the one now in its place.
func (cs *configScreen) dropTarget(sf surface, msg keyPress) outcome {
	res := outcome{err: sf.err}
	asked := *cs.drop
	cs.drop = nil
	if msg.String() != "y" {
		return res
	}
	i, ok := asked.place.in(sf.shared)
	if !ok {
		res.err = fmt.Errorf("target %q is no longer in config.toml as the question read it; nothing is deleted", asked.name)
		return res
	}
	var written config.TargetsWritten
	err := cs.write(func(root string) (err error) {
		written, err = config.RemoveTarget(root, i, sf.shared)
		return err
	})
	if err != nil {
		return targetsRefused(err, "config.toml changed; nothing is deleted")
	}
	res.said = rekeyedBy(sf, sf.projects, written.Projects)
	res.then = configWritten{targets: &written}
	return res
}

// rows is the target form's rows, in the order the cursor walks them.
func (f targetForm) rows() []formRow {
	named := "letters, digits, '.', '_' and '-'"
	if f.adds {
		named = "such as editor; " + named
	}
	out := []formRow{
		{kind: rowField, field: tfName, label: "name", note: named},
		{kind: rowField, field: tfKey, label: "key", note: "a desktop key; empty for none"},
		{kind: rowHome, label: "home", note: "the target Enter opens and toggle-back returns to"},
		{kind: rowField, field: tfRuntimeName, label: "name", section: "runtime", note: "the window or tab title it opens with"},
		{kind: rowField, field: tfRuntimeCommand, label: "command", note: "empty when tabs or panels are what starts"},
		{kind: rowField, field: tfRuntimeTitle, label: "match title", note: "a regexp"},
		{kind: rowField, field: tfRuntimeClass, label: "match class", note: "a regexp"},
		{kind: rowField, field: tfRuntimePlace, label: "place", note: "x y width height"},
		{kind: rowField, field: tfRuntimeInside, label: "inside", note: "the target it is a tab of, which is what has panels; empty for none"},
		{kind: rowField, field: tfRuntimeTabs, label: "tabs", note: "the tabs it opens with, in order: names with a comma between"},
		{kind: rowField, field: tfRuntimeActive, label: "active", note: "the tab that has the focus; empty for the first"},
	}
	for i := range f.panels {
		out = append(out, formRow{kind: rowPanel, field: i, label: "panel"})
	}
	out = append(out,
		formRow{kind: rowAddPanel, label: "+"},
		formRow{kind: rowField, field: tfWindowName, label: "name", section: "window", note: "the class a browser is started with"},
		formRow{kind: rowField, field: tfWindowCommand, label: "command", note: "the program and its arguments"},
		formRow{kind: rowField, field: tfWindowTitle, label: "match title", note: "a regexp"},
		formRow{kind: rowField, field: tfWindowClass, label: "match class", note: "a regexp"},
		formRow{kind: rowField, field: tfWindowPlace, label: "place", note: "x y width height"},
		formRow{kind: rowField, field: tfCommandRun, label: "run", section: "command",
			note: "run in the project's directory in place of a runtime and a window"},
		formRow{kind: rowField, field: tfCommandTimeout, label: "timeout", note: "how long a run may take, as \"10s\"; empty for " + core.RunWait.String()},
	)
	return out
}

// newTargetForm is the form for t, or for a new target when t is nil.
func newTargetForm(th theme.Theme, t *revier.Target) targetForm {
	f := targetForm{open: true, adds: t == nil}
	for j := range f.fields {
		f.fields[j] = newFieldInput(th)
	}
	if t == nil {
		return f
	}
	f.base = *t
	v := valuesOf(*t)
	f.home = v.home
	for j, value := range v.fields {
		f.fields[j].SetValue(value)
	}
	for j, p := range v.panels {
		f.panels = append(f.panels, panelDraft{spec: p, from: j})
	}
	return f
}

// formLine is a row of a form: lead, the cursor, the label, the value and
// the note, lit across the width while the cursor is on it. A text field the
// cursor is in is typed in place, as wide as the row leaves it; the note
// gives way when what is typed needs the room. Another field shows its text, or
// value when it is empty, with its note two columns after it, or in its place
// when there is neither. A note the row would cut to a fragment is left out. The
// row under the pointer (over) is lit a step below the cursor's.
func formLine(th theme.Theme, lead string, sel, over bool, label string, in *textinput.Model, value, note string, w int) string {
	style := rowStyle(th, sel, over)
	labelStyle := th.Label
	if sel {
		labelStyle = th.Header
	}
	head := lead + rowCursor(th, sel, over) + style(labelStyle).Render(pad(label, configLabelWidth))
	if in != nil {
		switch {
		case in.Focused():
			room := w - lipgloss.Width(head)
			width, keep := typedWidth(room, note)
			width = fitted(*in, width)
			if in.Value() == "" {
				keep = !fragment(note, room-width-lipgloss.Width(typedGap))
			}
			if !keep {
				note = ""
			}
			value = typedView(*in, width, style)
		case in.Value() != "":
			value = style(th.ProjectName).Render(plain.Line(in.Value()))
		}
	}
	line := head + value
	if note != "" && (in == nil || !in.Focused()) && fragment(note, w-lipgloss.Width(line)-2) {
		note = ""
	}
	if note != "" {
		switch {
		case in != nil && in.Focused():
			line += style(th.Path).Render(typedGap)
		case lipgloss.Width(value) > 0:
			line += style(th.Path).Render("  ")
		}
		line += style(th.Path).Render(note)
	}
	return fill(ellipsis(line, w), w, style)
}

// formResult is what a press in the target form leaves for the screen it is
// on.
type formResult struct {
	err  error              // the footer's
	save *config.TargetEdit // the target to write, which the screen does
}

// saveFormKey saves the target from every row of its form: on a panel's row and
// on the one that adds a panel, Enter opens the panel form.
const saveFormKey = "alt+s"

// key is a press while the target form is up. Esc closes it; Enter in a field
// and saveFormKey hand the target to the screen, which writes it and closes the
// form.
func (f *targetForm) key(sf surface, msg keyPress) (formResult, tea.Cmd) {
	if f.panel.open {
		return f.panelKey(sf, msg)
	}
	var res formResult
	rows := f.rows()
	row := rows[f.cursor]
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back):
		*f = targetForm{}
		return formResult{}, nil
	case key.Matches(msg, sf.keys.Next, sf.keys.Down):
		return res, f.move(+1)
	case msg.shiftTab(), key.Matches(msg, sf.keys.Up):
		return res, f.move(-1)
	case row.kind == rowPanel && key.Matches(msg, sf.keys.Delete):
		f.panels = slices.Delete(slices.Clone(f.panels), row.field, row.field+1)
	case row.kind == rowPanel && key.Matches(msg, sf.keys.Enter):
		f.openPanel(sf.theme, row.field)
	case row.kind == rowAddPanel && key.Matches(msg, sf.keys.Enter):
		f.openPanel(sf.theme, len(f.panels))
	case key.Matches(msg, sf.keys.Enter), msg.String() == saveFormKey:
		t, from, err := f.target(sf.ui)
		if err != nil {
			res.err = err
			return res, nil
		}
		res.save = &config.TargetEdit{Target: t, PanelFrom: from}
	case row.kind == rowHome && (msg.bare(tea.KeyLeft) || msg.bare(tea.KeyRight) || msg.space()):
		f.home = !f.home
	case row.kind == rowField && !f.locked(row) && !altRune(msg):
		in, cmd := typeIn(f.fields[row.field], msg, sf)
		f.fields[row.field] = in
		return res, cmd
	}
	return res, nil
}

// move moves the form's cursor a row, round at both ends as in the panel form,
// and the typing with it.
func (f *targetForm) move(step int) tea.Cmd {
	n := len(f.rows())
	return f.to((f.cursor + step + n) % n)
}

// to puts the form's cursor on a row, and the typing with it.
func (f *targetForm) to(row int) tea.Cmd {
	if r := f.rows()[f.cursor]; r.kind == rowField {
		f.fields[r.field].Blur()
	}
	f.cursor = row
	return f.focus()
}

// rowAt is the form's row under the pointer. A section's name takes no click, and
// while a panel form is open its fields alone do.
func (f *targetForm) rowAt(_, line int) hovered {
	if i := line - f.top; i >= 0 && i < len(f.drawn) && f.drawn[i] >= 0 {
		return hovered{kind: hoverFormRow, index: f.drawn[i]}
	}
	return hovered{}
}

// click puts the cursor on what rowAt found. A second click does no more: Enter in
// a field would save the whole target.
func (f *targetForm) click(row int) tea.Cmd {
	if f.panel.open {
		return f.panel.to(row)
	}
	return f.to(row)
}

// focus puts the text cursor in the field the form's cursor is on, where it
// is on one that can be typed in.
func (f *targetForm) focus() tea.Cmd {
	r := f.rows()[f.cursor]
	if r.kind != rowField || f.locked(r) {
		return nil
	}
	return f.fields[r.field].Focus()
}

// locked reports a row that cannot be changed: the name of a shared target,
// which is found by it. Renamed, it would be another.
func (f targetForm) locked(row formRow) bool {
	return f.shared != nil && row.kind == rowField && row.field == tfName
}

// helpKind is what the form's cursor is on, which decides the footer.
func (f targetForm) helpKind() configHelp {
	if f.panel.open {
		return configInPanelForm
	}
	switch f.rows()[f.cursor].kind {
	case rowPanel:
		return configOnFormPanel
	case rowAddPanel:
		return configOnFormAdd
	case rowHome:
		return configOnFormHome
	}
	return configInTargetForm
}

// target is the target the form holds, built on the one it was opened with,
// and where each of its panels came from.
func (f targetForm) target(ui config.UI) (revier.Target, []int, error) {
	t := f.base
	t.Name = revier.TargetName(strings.TrimSpace(f.fields[tfName].Value()))
	t.Key = strings.TrimSpace(f.fields[tfKey].Value())
	t.Home = f.home
	if t.Name == "" {
		return t, nil, errors.New("a target needs a name")
	}
	// The write judges a shared target by the projects that take it, and none
	// takes a key that each of them overrides. A key that a file holds already, a
	// project's target's or config.toml's, is no new one.
	held := t.Key == strings.TrimSpace(f.base.Key) || f.shared != nil && t.Key == strings.TrimSpace(f.shared.fields[tfKey])
	if t.Key != "" && !held {
		if err := cmp.Or(typedDesktopKey(t.Key), ui.SharesTrigger(t)); err != nil {
			return t, nil, err
		}
	}
	var panels []revier.PanelSpec
	var from []int
	for _, p := range f.panels {
		panels = append(panels, p.spec)
		from = append(from, p.from)
	}
	inside := revier.TargetName(strings.TrimSpace(f.fields[tfRuntimeInside].Value()))
	tabs := splitTabs(f.fields[tfRuntimeTabs].Value())
	active := revier.TargetName(strings.TrimSpace(f.fields[tfRuntimeActive].Value()))
	var err error
	if t.Runtime, err = f.realization(f.base.Runtime, tfRuntimeName, inside != "" || len(tabs) > 0 || active != "", panels); err != nil {
		return t, nil, fmt.Errorf("runtime: %w", err)
	}
	if t.Runtime != nil {
		t.Runtime.Inside, t.Runtime.Tabs, t.Runtime.Active = inside, tabs, active
	}
	if t.Window, err = f.realization(f.base.Window, tfWindowName, false, nil); err != nil {
		return t, nil, fmt.Errorf("window: %w", err)
	}
	if t.Command, err = f.command(); err != nil {
		return t, nil, err
	}
	switch {
	case t.Command != nil && (t.Runtime != nil || t.Window != nil):
		return t, nil, errors.New("a target runs a command or opens a runtime or a window, not both: empty the fields of one")
	case t.Command != nil && t.Home:
		return t, nil, errors.New("a target that runs a command is no home: set home to no")
	case t.Command != nil:
		// A command needs no host, and the form does not show prefer: a
		// target made a command here would be refused for the one it kept.
		t.Prefer = ""
	case t.Runtime == nil && t.Window == nil:
		return t, nil, errors.New("a target needs a runtime, a window or a command")
	}
	return t, from, nil
}

// command is the command the form holds: none when both its fields are
// empty.
func (f targetForm) command() (*revier.Command, error) {
	run, err := splitCommand(f.fields[tfCommandRun].Value())
	if err != nil {
		return nil, fmt.Errorf("command: %w", err)
	}
	c := revier.Command{Run: run, Timeout: strings.TrimSpace(f.fields[tfCommandTimeout].Value())}
	if len(c.Run) == 0 && c.Timeout == "" {
		return nil, nil
	}
	if _, err := core.RunTimeout(c); err != nil {
		return nil, err
	}
	return &c, nil
}

// realization is one realization as the form holds it, from its five fields
// starting at first: none when every field is empty, it has no panels, and
// more says nothing else is set on it.
func (f targetForm) realization(old *revier.Realization, first int, more bool, panels []revier.PanelSpec) (*revier.Realization, error) {
	value := func(field int) string { return strings.TrimSpace(f.fields[first+field].Value()) }
	command, err := splitCommand(value(1))
	if err != nil {
		return nil, err
	}
	if value(0) == "" && len(command) == 0 && value(2) == "" && value(3) == "" && value(4) == "" && len(panels) == 0 && !more {
		return nil, nil
	}
	r := revier.Realization{}
	if old != nil {
		r = *old
	}
	r.Name, r.Launch, r.Place, r.Panels = value(0), command, value(4), panels
	r.Match.Title, r.Match.Class = value(2), value(3)
	return &r, nil
}

// openPanel opens the form for panel i of the target form, or for a new
// panel when i is past the last.
func (f *targetForm) openPanel(th theme.Theme, i int) {
	p := panelForm{open: true, index: i, kind: revier.PanelShell, title: newFieldInput(th), command: newFieldInput(th), agent: newFieldInput(th)}
	if i < len(f.panels) {
		spec := f.panels[i].spec
		p.kind = spec.Kind
		p.title.SetValue(spec.Title)
		p.command.SetValue(joinCommand(spec.Command))
		p.agent.SetValue(spec.Agent)
	}
	f.panel = p
}

// panelKey is a press while a panel is edited. Enter keeps the panel in the
// target form, which is written when the target is saved.
func (f *targetForm) panelKey(sf surface, msg keyPress) (formResult, tea.Cmd) {
	var res formResult
	p := &f.panel
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back):
		f.panel = panelForm{}
		return formResult{}, nil
	case key.Matches(msg, sf.keys.Next, sf.keys.Down), msg.shiftTab(), key.Matches(msg, sf.keys.Up):
		step := 1
		if msg.shiftTab() || key.Matches(msg, sf.keys.Up) {
			step = -1
		}
		return res, p.to((p.field + step + panelFields) % panelFields)
	case key.Matches(msg, sf.keys.Enter):
		command, err := splitCommand(p.command.Value())
		if err != nil {
			return formResult{err: err}, nil
		}
		spec := revier.PanelSpec{Kind: p.kind, Title: strings.TrimSpace(p.title.Value()), Command: command, Agent: strings.TrimSpace(p.agent.Value())}
		panels := slices.Clone(f.panels)
		if p.index < len(panels) {
			panels[p.index].spec = spec
		} else {
			panels = append(panels, panelDraft{spec: spec, from: -1})
		}
		f.panels = panels
		f.panel = panelForm{}
		return formResult{}, nil
	case p.field == pfKind && (msg.bare(tea.KeyLeft) || msg.space()):
		p.kind = revier.PanelKind(cycle(panelKinds, string(p.kind), -1))
	case p.field == pfKind && msg.bare(tea.KeyRight):
		p.kind = revier.PanelKind(cycle(panelKinds, string(p.kind), +1))
	case altRune(msg):
	case p.field == pfTitle:
		var cmd tea.Cmd
		p.title, cmd = typeIn(p.title, msg, sf)
		return res, cmd
	case p.field == pfCommand:
		var cmd tea.Cmd
		p.command, cmd = typeIn(p.command, msg, sf)
		return res, cmd
	case p.field == pfAgent:
		var cmd tea.Cmd
		p.agent, cmd = typeIn(p.agent, msg, sf)
		return res, cmd
	}
	return res, nil
}

// to puts the panel form's cursor on a field, and the typing with it.
func (p *panelForm) to(field int) tea.Cmd {
	p.title.Blur()
	p.command.Blur()
	p.agent.Blur()
	p.field = field
	switch field {
	case pfTitle:
		return p.title.Focus()
	case pfCommand:
		return p.command.Focus()
	case pfAgent:
		return p.agent.Focus()
	}
	return nil
}

// keyColumn is the columns the keys of targets take on their rows, w wide, on
// either screen: the label column, or where a key is wider, the widest key and
// a blank after it. Half of the row is the most, as a key that is no chord can
// be any text: ctrl+shift+space fits at 40 columns.
func keyColumn(targets []revier.Target, w int) int {
	width := configLabelWidth
	for _, t := range targets {
		width = max(width, lipgloss.Width(keyLabel(t.Key))+1)
	}
	return max(min(width, w/2), configLabelWidth)
}

// keyCell is a key, or the "+" of the add row, in a column that wide.
func keyCell(key string, column int) string { return pad(ellipsis(key, column-1), column) }

// targetNames is each target's name as its row on either screen shows it, w
// wide, before its note, and the mark after the name: the target a tab opens
// inside, since the screens list the targets in the file's order and a tab
// is not under its container there. The name and its mark are padded to the
// widest of them and of the add row, whose note is addNote and whose text is
// add, so the notes after them stand in one column. Where that pad would
// cut the note of a shorter one, the pad stops at a third of what the key
// column leaves: one long name padded every short one's note off a narrow
// row, and a name wider than that, on a row under 50 cells the add row's too,
// puts its own note after it. The name of a
// target that is refused is cut, as the pane cuts one, where the row would lose
// the word that says so.
func targetNames(th theme.Theme, targets []revier.Target, notes []string, addNote string, w int) (names, marks []string, add string) {
	names, marks = make([]string, len(targets)), make([]string, len(targets))
	keys := keyColumn(targets, w)
	room := w - lipgloss.Width(cursor(th, false)) - keys - 2
	add = "add a target"
	width := lipgloss.Width(add)
	for i, t := range targets {
		names[i] = string(t.Name)
	}
	// elide has no cut under four cells.
	const least = 4
	refused := room - lipgloss.Width(invalid+"…")
	column := columnOf(names, refused)
	for i, t := range targets {
		if r := t.Runtime; r != nil && r.Inside != "" {
			marks[i] = " in " + string(r.Inside)
		}
		if strings.HasPrefix(notes[i], invalid) {
			names[i] = column.cut(names[i], max(refused-lipgloss.Width(marks[i]), least))
		}
		width = max(width, lipgloss.Width(names[i]+marks[i]))
	}
	if slices.ContainsFunc(notes, func(n string) bool { return strings.HasPrefix(n, invalid) }) {
		width = min(width, refused)
	}
	cuts := func(name, note string) bool {
		return lipgloss.Width(name) < width && width+lipgloss.Width(note) > room
	}
	short := cuts(add, addNote)
	for i := range targets {
		short = short || cuts(names[i]+marks[i], notes[i])
	}
	if short {
		width = min(width, (w-keys)/3)
	}
	for i := range targets {
		marks[i] = pad(names[i]+marks[i], width)[len(names[i]):]
	}
	return names, marks, pad(add, width)
}

// invalid starts the note of a target the configuration refuses.
const invalid = "invalid"

// targetNote is a target's row note, on either screen, and its style: note, or
// for a target the configuration refuses the first reason, without the name in
// front of it that the row has already, and without the place in a template
// that its package puts in front of what the template reads.
func targetNote(th theme.Theme, t revier.Target, refused error, note string) (string, lipgloss.Style) {
	if refused == nil {
		return note, th.Path
	}
	reason, _, _ := strings.Cut(refused.Error(), "\n")
	reason = strings.TrimLeft(strings.TrimPrefix(reason, fmt.Sprintf("target %q", t.Name)), ": ")
	if where, rest, ok := strings.Cut(reason, "template: "); ok {
		if _, read, ok := strings.Cut(rest, " at <"); ok {
			reason = where + "<" + read
		}
	}
	return invalid + ": " + reason, th.PathMissing
}

// describeTarget is where a target opens, for its row note. A
// tab says the target it opens inside, and a target that lists its tabs says
// them in the place of what it starts.
func describeTarget(t revier.Target) string {
	var parts []string
	starts := func(where string, argv []string) string {
		if len(argv) == 0 {
			return where
		}
		return where + ": " + joinCommand(argv)
	}
	if r := t.Runtime; r != nil {
		where := "runtime"
		if r.Inside != "" {
			where = "tab of " + string(r.Inside)
		}
		switch {
		case len(r.Tabs) > 0:
			parts = append(parts, where+", tabs: "+joinTabs(r.Tabs))
		case len(r.Panels) == 1:
			parts = append(parts, where+", 1 panel")
		case len(r.Panels) > 1:
			parts = append(parts, fmt.Sprintf("%s, %d panels", where, len(r.Panels)))
		default:
			parts = append(parts, starts(where, r.Launch))
		}
	}
	if r := t.Window; r != nil {
		parts = append(parts, starts("window", r.Launch))
	}
	if c := t.Command; c != nil {
		parts = append(parts, starts("command", c.Run))
	}
	if t.Home {
		parts = append(parts, "home")
	}
	return strings.Join(parts, " · ")
}

// lines is the target form, one line a row with a heading above each
// section, and the line the cursor is on. over is the row the pointer is on, or
// -1. It records what a click on each line reaches (rowAt).
func (f *targetForm) lines(th theme.Theme, w, over int) ([]string, int) {
	var out []string
	f.drawn = nil
	at := 0
	for r, row := range f.rows() {
		if row.section != "" {
			f.drawn = append(f.drawn, -1)
			out = append(out, th.Path.Render("  ")+th.Heading.Render(row.section))
		}
		sel := r == f.cursor
		if sel {
			at = len(out)
		}
		if row.kind == rowPanel && f.panel.open && f.panel.index == row.field ||
			row.kind == rowAddPanel && f.panel.open && f.panel.index == len(f.panels) {
			lines, field := f.panel.lines(th, w, over)
			at = len(out) + field
			out = append(out, lines...)
			f.drawn = append(f.drawn, pfKind, pfTitle, pfCommand, pfAgent)
			continue
		}
		lit := r == over
		if f.panel.open {
			sel, lit = false, false
			f.drawn = append(f.drawn, -1)
		} else {
			f.drawn = append(f.drawn, r)
		}
		style := rowStyle(th, sel, lit)
		var value string
		var in *textinput.Model
		switch row.kind {
		case rowField:
			in = &f.fields[row.field]
			if f.shared != nil && in.Value() == "" && f.shared.fields[row.field] == "" {
				value = style(th.NameDim).Render(unset)
			}
		case rowHome:
			value = style(th.ProjectName).Render("‹ no ›")
			if f.home {
				value = style(th.ProjectName).Render("‹ yes ›")
			}
		case rowPanel:
			p := f.panels[row.field].spec
			// Two columns between the parts, as between a value and its note;
			// a panel with no title has nothing between its kind and command.
			kind := string(p.Kind)
			if p.Title != "" {
				kind += "  " + p.Title
			}
			value = style(th.ProjectName).Render(plain.Line(kind))
			if p.Agent != "" {
				value += style(th.Path).Render("  agent " + plain.Line(p.Agent))
			}
			if len(p.Command) > 0 {
				value += style(th.Path).Render("  " + onOneLine(joinCommand(p.Command)))
			}
		case rowAddPanel:
			value = style(th.ProjectName).Render("add a panel")
		}
		out = append(out, formLine(th, "  ", sel, lit, row.label, in, value, onOneLine(f.note(row)), w))
	}
	return out, at
}

// onOneLine is a value of the file on a row of the form, a newline a space, as a
// text field shows it: each row is one line, which rowAt counts on.
func onOneLine(s string) string { return plain.Line(strings.ReplaceAll(s, "\n", " ")) }

// note is what a row says beside its value. Where the target is config.toml's,
// that is config.toml's value: that it is the one in use, or what it would be
// without the project's. A field neither has a value for says none in the
// value's place, and in the note while it is typed into.
func (f targetForm) note(row formRow) string {
	if f.shared == nil {
		if row.kind == rowPanel {
			return ""
		}
		return row.note
	}
	var same bool
	var value string
	switch row.kind {
	case rowField:
		value = f.shared.fields[row.field]
		same = strings.TrimSpace(f.fields[row.field].Value()) == value
	case rowHome:
		value, same = "no", f.home == f.shared.home
		if f.shared.home {
			value = "yes"
		}
	case rowAddPanel:
		panels := make([]revier.PanelSpec, len(f.panels))
		for j, p := range f.panels {
			panels[j] = p.spec
		}
		same = slices.EqualFunc(panels, f.shared.panels, func(a, b revier.PanelSpec) bool {
			return a.Kind == b.Kind && a.Title == b.Title && slices.Equal(a.Command, b.Command) && a.Agent == b.Agent
		})
		value = core.Count(len(f.shared.panels), "panel")
	default:
		return ""
	}
	switch {
	case f.locked(row):
		return "config.toml's; a shared target keeps its name"
	case value == "" && (!same || row.kind == rowField && f.fields[row.field].Focused()):
		return "config.toml: none"
	case same:
		return "from config.toml"
	}
	return "config.toml: " + value
}

// lines is the panel form, and the line the cursor is on. The notes say what
// goes in each field for the kind chosen. over is the field the pointer is on,
// or -1.
func (p panelForm) lines(th theme.Theme, w, over int) ([]string, int) {
	command, agent := "the program and its arguments", "only for the kind agent"
	switch p.kind {
	case revier.PanelShell:
		command = "empty for your shell"
	case revier.PanelAgent:
		agent = "a named agent, in place of the command"
	}
	kind := rowStyle(th, p.field == pfKind, over == pfKind)(th.ProjectName).Render("‹ " + string(p.kind) + " ›")
	out := []string{
		formLine(th, "    ", p.field == pfKind, over == pfKind, "kind", nil, kind, "", w),
		formLine(th, "    ", p.field == pfTitle, over == pfTitle, "title", &p.title, "", "the panel's first title", w),
		formLine(th, "    ", p.field == pfCommand, over == pfCommand, "command", &p.command, "", command, w),
		formLine(th, "    ", p.field == pfAgent, over == pfAgent, "agent", &p.agent, "", agent, w),
	}
	return out, p.field
}
