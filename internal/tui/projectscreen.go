package tui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The project screen, alt+e or the name at the top of the pane: the project
// file of the highlighted project, as the config screen is config.toml
// (decisions/0081). Its name, path and git_url are typed in place, its
// targets are listed as the project has them, config.toml's among them, each
// with the form the config screen uses, and its tags are typed in place too.
// A change is written as it is made, to the project file alone, and the
// surface takes the project as it now loads.
//
// A name is the file's name, so a new one moves the file.

// projectField is a row of the screen's first section.
type projectField int

const (
	projName projectField = iota
	projPath
	projGitURL
)

// projectFields are the first section's rows.
var projectFields = []projectField{projName, projPath, projGitURL}

// projectFieldKeys are the file's keys for the fields a value is written to.
var projectFieldKeys = map[projectField]string{projPath: "path", projGitURL: "git_url"}

// newFieldInput is a field on a row: no prompt, and no placeholder, which would
// read as a value. What goes in the field is its row's note.
func newFieldInput(th theme.Theme) textinput.Model {
	in := textinput.New()
	styleField(&in, th)
	in.Prompt = ""
	return in
}

// projectScreen is the project screen while it is up.
type projectScreen struct {
	name     revier.ProjectName // the project the screen edits
	text     config.ProjectText // its file as written
	row      int                // the row the cursor is on
	edit     textinput.Model    // a field's value, while it is typed
	opened   string             // what edit held as it opened, which Enter does not write: the file can hold another value by then
	tform    targetForm         // the target being added or changed, while its form is up
	formAt   int                // the target the form changes, or one past the last for a new one
	dropping bool               // whether the tag or target under the cursor waits on a y to be deleted
	hints    map[string]string  // what each tag edit suggests means, as tags.md says it
	settingsScroll
}

func newProjectScreen(th theme.Theme) projectScreen {
	return projectScreen{edit: newFieldInput(th)}
}

// projectWritten is a change the screen wrote to the project file: the
// surface takes the project as its file now loads, under a new name after a
// rename. was is the name it had.
type projectWritten struct {
	was     revier.ProjectName
	project core.Project
}

func (w projectWritten) apply(m *Model) tea.Cmd {
	if w.project.Name != w.was {
		// A rename moved what state holds under the old name.
		m.takeState()
	}
	m.replaceProject(w.was, w.project)
	return nil
}

// openProject is alt+e and a click on the pane's name.
func (m Model) openProject() (tea.Model, tea.Cmd) {
	p, ok := m.highlighted()
	if !ok {
		return m, nil
	}
	if p.File == "" {
		m.err = m.inNoFile(p.Name)
		return m, nil
	}
	if err := m.proj.open(p, m.usable); err != nil {
		m.err = failOn("edit", p, err)
		return m, nil
	}
	m.err = nil
	m.toList()
	m.body.SetYOffset(0)
	m.screen = m.proj
	return m, nil
}

// open reads the project's file for a new visit.
func (ps *projectScreen) open(p core.Project, usable config.Inherited) error {
	text, err := config.ReadProject(p.File, usable)
	if err != nil {
		return err
	}
	ps.name, ps.text, ps.row = p.Name, text, 0
	ps.edit.Blur()
	ps.tform = targetForm{}
	ps.dropping = false
	ps.moved()
	return nil
}

// reread takes the project's file as it is now, for a file changed elsewhere
// while the screen is up. The cursor and an open form stay on what they were
// on, and a value typed stays as typed; a field or a delete question whose row
// is gone closes. A file that does not read leaves the screen as it was. It is
// false where no file declares the project any more, and nothing is left to edit;
// the built-in can have its name then.
func (ps *projectScreen) reread(projects []core.Project, usable config.Inherited) bool {
	p, _ := core.ProjectNamed(projects, ps.name)
	if p.File == "" {
		return false
	}
	text, err := config.ReadProject(p.File, usable)
	if err != nil {
		return true
	}
	on, form := ps.rowID(ps.row), ""
	if ps.tform.open {
		form = ps.rowID(len(projectFields) + ps.formAt)
	}
	ps.text = text
	if row, ok := ps.rowOf(on); ok {
		ps.row = row
	} else {
		ps.row = min(ps.row, ps.addTagRow())
		ps.edit.Blur()
		ps.dropping = false
	}
	if ps.tform.open {
		row, ok := ps.rowOf(form)
		if !ok {
			row = ps.addTargetRow()
		}
		ps.formAt = row - len(projectFields)
	}
	return true
}

// rowID names what a row is about, whatever place the row has.
func (ps *projectScreen) rowID(row int) string {
	switch targets := row - len(projectFields); {
	case targets < 0:
		return fmt.Sprintf("field %d", row)
	case row < ps.addTargetRow():
		return "target " + string(ps.text.Targets[targets].Target.Name)
	case row == ps.addTargetRow():
		return "add a target"
	case row == ps.addTagRow():
		return "add a tag"
	}
	return "tag " + ps.tagKeys()[row-ps.addTargetRow()-1]
}

// rowOf is the row with that rowID, if there is one.
func (ps *projectScreen) rowOf(id string) (int, bool) {
	for row := range ps.addTagRow() + 1 {
		if ps.rowID(row) == id {
			return row, true
		}
	}
	return 0, false
}

// targetRow is the target the cursor is on, if any.
func (ps *projectScreen) targetRow() (int, bool) {
	i := ps.row - len(projectFields)
	return i, i >= 0 && i < len(ps.text.Targets)
}

// addTargetRow is the row that adds a target.
func (ps *projectScreen) addTargetRow() int {
	return len(projectFields) + len(ps.text.Targets)
}

// tagKeys are the tags' keys in the order the screen lists them.
func (ps *projectScreen) tagKeys() []string {
	return slices.Sorted(maps.Keys(ps.text.Tags))
}

// tagRow is the key of the tag the cursor is on, if any. The tags follow
// the row that adds a target.
func (ps *projectScreen) tagRow() (string, bool) {
	keys := ps.tagKeys()
	i := ps.row - ps.addTargetRow() - 1
	if i < 0 || i >= len(keys) {
		return "", false
	}
	return keys[i], true
}

// addTagRow is the row that adds a tag, the screen's last.
func (ps *projectScreen) addTagRow() int {
	return ps.addTargetRow() + 1 + len(ps.text.Tags)
}

// value is a field as the file has it.
func (ps *projectScreen) value(f projectField) string {
	switch f {
	case projPath:
		return ps.text.Path
	case projGitURL:
		return ps.text.GitURL
	}
	return string(ps.name)
}

// key is every press on the project screen.
func (ps *projectScreen) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	ps.moved()
	switch {
	case ps.edit.Focused():
		return ps.editKey(sf, msg)
	case ps.tform.open:
		form, cmd := ps.tform.key(sf, msg)
		if form.save != nil {
			return ps.saveTarget(sf, *form.save), cmd
		}
		return outcome{err: form.err}, cmd
	case ps.dropping && key.Matches(msg, sf.keys.Quit):
		return outcome{err: sf.err}, tea.Quit
	case ps.dropping:
		return ps.drop(sf, msg), nil
	}
	var res outcome
	i, onTarget := ps.targetRow()
	tag, onTag := ps.tagRow()
	by, moves := sf.keys.move(msg, rowsOnPage(ps.lines, ps.row, sf.page))
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back, sf.keys.Edit):
		res.then = goes{layout: true}
	case moves && by > 0 && ps.row == ps.addTagRow():
		if ps.readsOn(+1) {
			res.scroll = by
		}
	case moves:
		ps.row = clampRow(ps.row+by, ps.addTagRow()+1)
	case onTag && key.Matches(msg, sf.keys.Delete):
		ps.dropping = true
	case onTag && key.Matches(msg, sf.keys.Enter):
		cmd := ps.startEdit(sf, ps.text.Tags[tag])
		// The input turns a tab and a newline into a space, so writing what
		// it holds would lose them.
		if ps.edit.Value() != ps.text.Tags[tag] {
			ps.edit.Blur()
			res.err = fmt.Errorf("tag %q holds a tab or a newline; change it with revier tag", tag)
			return res, nil
		}
		return res, cmd
	case ps.row == ps.addTagRow() && key.Matches(msg, sf.keys.Enter):
		return res, ps.startEdit(sf, "")
	case onTarget && key.Matches(msg, sf.keys.Delete):
		pt := ps.text.Targets[i]
		if pt.Source == config.FromShared {
			res.err = fmt.Errorf("target %q is not in the project file; there is nothing to delete", pt.Target.Name)
			return res, nil
		}
		ps.dropping = true
	case onTarget && key.Matches(msg, sf.keys.Enter):
		return res, ps.openTargetForm(sf.theme, i)
	case ps.row == ps.addTargetRow() && key.Matches(msg, sf.keys.Enter):
		return res, ps.openTargetForm(sf.theme, len(ps.text.Targets))
	case key.Matches(msg, sf.keys.Enter):
		return res, ps.startEdit(sf, ps.value(projectFields[ps.row]))
	}
	return res, nil
}

// startEdit types a value in place on the cursor's row: a field's, a tag's,
// or the key=value of a new tag.
func (ps *projectScreen) startEdit(sf surface, value string) tea.Cmd {
	ps.edit.SetValue(value)
	ps.opened = ps.edit.Value()
	ps.edit.CursorEnd()
	ps.suggest(sf)
	return ps.edit.Focus()
}

// suggest offers the tags the projects carry and tags.md describes while a
// tag is typed: the values of its key on a tag's row, and each key= and
// key=value on the row that adds one. The input shows the first that starts
// with what is typed, up and down step through the others, and tab takes
// it. A field's row offers none.
func (ps *projectScreen) suggest(sf surface) {
	tag, onTag := ps.tagRow()
	adding := ps.row == ps.addTagRow()
	ps.hints = map[string]string{}
	var words []string
	offer := func(word, meaning string) {
		words = append(words, word)
		ps.hints[word] = meaning
	}
	if onTag || adding {
		for _, k := range core.TagCatalog(sf.projects, sf.tagDoc) {
			if adding {
				offer(k.Key+"=", k.Description)
			}
			for _, v := range k.Values {
				switch {
				case adding:
					offer(k.Key+"="+v.Value, cmp.Or(v.Description, k.Description))
				case k.Key == tag:
					offer(v.Value, cmp.Or(v.Description, k.Description))
				}
			}
		}
	}
	// The input keeps the words it matched before while it shows none.
	ps.edit.ShowSuggestions = true
	ps.edit.SetSuggestions(words)
	ps.edit.ShowSuggestions = len(words) > 0
}

// suggestion is the line under a tag typed: the tag tab takes, what it
// means, and whether up and down offer others.
func (ps *projectScreen) suggestion(th theme.Theme, w int) string {
	word := ps.edit.CurrentSuggestion()
	if word == "" {
		return ""
	}
	hints := []keyHint{{"tab", plain.Line(word)}}
	if n := len(ps.edit.MatchedSuggestions()); n > 1 {
		hints = append(hints, keyHint{"↑↓", core.Count(n-1, "other")})
	}
	line := strings.Repeat(" ", 2+configLabelWidth) + keyHints(th, hints...)
	if meaning := ps.hints[word]; meaning != "" {
		line += th.Meta.Render("  " + plain.Line(meaning))
	}
	return ellipsis(line, w) + "\n"
}

// editKey is a press while a field is typed. Enter writes it, Esc leaves it
// as it was.
func (ps *projectScreen) editKey(sf surface, msg keyPress) (outcome, tea.Cmd) {
	var res outcome
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back):
		ps.edit.Blur()
		return res, nil
	case key.Matches(msg, sf.keys.Enter) && ps.edit.Value() == ps.opened && ps.row != ps.addTagRow():
		ps.edit.Blur()
		return res, nil
	case key.Matches(msg, sf.keys.Enter):
		res = ps.saveEdit(sf, ps.edit.Value())
		if res.err == nil {
			ps.edit.Blur()
		}
		return res, nil
	case altRune(msg):
		return res, nil
	}
	in, cmd := typeIn(ps.edit, msg, sf)
	ps.edit = in
	return res, cmd
}

// saveEdit writes what was typed on the cursor's row: a tag's new value, as
// typed, a new tag as key=value, or a field's value. The cursor follows a tag
// by its key, since the file read back can hold others.
func (ps *projectScreen) saveEdit(sf surface, typed string) outcome {
	tag, onTag := ps.tagRow()
	t := core.Tag{Key: tag, Value: typed}
	if !onTag {
		typed = strings.TrimSpace(typed)
		if ps.row != ps.addTagRow() {
			return ps.saveField(sf, projectFields[ps.row], typed)
		}
		var err error
		if t, err = core.ParseTag(typed); err != nil {
			return outcome{err: err}
		}
		if was, ok := ps.text.Tags[t.Key]; ok {
			return outcome{err: fmt.Errorf("tag %q is already %q; change it on its own row", t.Key, was)}
		}
	}
	res := ps.writeTags(sf, []core.Tag{t}, nil)
	if i := slices.Index(ps.tagKeys(), t.Key); res.err == nil && i >= 0 {
		ps.row = ps.addTargetRow() + 1 + i
	}
	return res
}

// writeTags sets and removes tags in the project file, as revier tag does.
func (ps *projectScreen) writeTags(sf surface, set []core.Tag, remove []string) outcome {
	p, _ := core.ProjectNamed(sf.projects, ps.name)
	written, err := config.WriteTags(p.File, set, remove, sf.usable)
	if err != nil {
		return outcome{err: notWritten(err, p.File)}
	}
	return ps.took(sf, written)
}

// saveField writes a field's value to the project file. The name is the
// file's own, so a new one moves the file. A new name or path is refused
// while the project's clone runs (stillCloning).
func (ps *projectScreen) saveField(sf surface, f projectField, value string) outcome {
	if value == ps.value(f) {
		return outcome{}
	}
	if f != projGitURL {
		if err := stillCloning(sf.cloning, ps.name); err != nil {
			return outcome{err: err}
		}
	}
	if f == projName {
		return ps.rename(sf, revier.ProjectName(value))
	}
	p, _ := core.ProjectNamed(sf.projects, ps.name)
	written, err := config.SetProjectValue(p.File, projectFieldKeys[f], value, sf.usable)
	if err != nil {
		return outcome{err: notWritten(err, p.File)}
	}
	return ps.took(sf, written)
}

// rename moves the project file, and what state and the saved sessions hold
// under the old name with it. app.RenameProject refuses it while the project
// runs here, by the last survey's view of it and what the surface settled.
func (ps *projectScreen) rename(sf surface, to revier.ProjectName) outcome {
	from := ps.name
	if to == from {
		return outcome{}
	}
	p, ok := core.ProjectNamed(sf.projects, from)
	if !ok {
		return outcome{err: fmt.Errorf("no project named %q to rename", from)}
	}
	v := revier.ProjectView{Project: p.Project}
	for _, sv := range sf.views {
		if sv.Project.Name == from {
			v = sv
		}
	}
	written, err := app.RenameProject(sf.core, sf.configRoot, sf.stateRoot, v, settledFor(sf.settled, sf.report, v), to, sf.usable)
	if err != nil {
		return outcome{err: notWritten(err, p.File, config.ProjectFile(sf.configRoot, to))}
	}
	return ps.took(sf, written)
}

// took takes what a write to the project file left: the file as written for
// the screen, and the project for the surface.
func (ps *projectScreen) took(sf surface, p core.Project) outcome {
	res := outcome{then: projectWritten{was: ps.name, project: p}}
	ps.name = p.Name
	text, err := config.ReadProject(p.File, sf.usable)
	if err != nil {
		res.err = err
		return res
	}
	ps.text = text
	return res
}

// openTargetForm opens the form for the project's target i, or for a new one
// when i is past the last.
func (ps *projectScreen) openTargetForm(th theme.Theme, i int) tea.Cmd {
	f := newTargetForm(th, nil)
	if i < len(ps.text.Targets) {
		pt := ps.text.Targets[i]
		f = newTargetForm(th, &pt.Target)
		f.was = pt.Target.Name
		if pt.Shared != nil {
			v := valuesOf(*pt.Shared)
			f.shared = &v
		}
	}
	ps.tform, ps.formAt, ps.placeForm = f, i, true
	return ps.tform.focus()
}

// saveTarget writes the form's target to the project file.
func (ps *projectScreen) saveTarget(sf surface, edit config.TargetEdit) outcome {
	p, _ := core.ProjectNamed(sf.projects, ps.name)
	written, err := config.SaveProjectTarget(p.File, ps.tform.was, edit, sf.usable)
	if err != nil {
		return outcome{err: notWritten(err, p.File)}
	}
	res := ps.took(sf, written)
	if res.err != nil {
		return res
	}
	res.said = rekeyed(sf, ps.tform.base, edit.Target)
	ps.tform = targetForm{}
	for i, pt := range ps.text.Targets {
		if pt.Target.Name == edit.Target.Name {
			ps.row = len(projectFields) + i
		}
	}
	return res
}

// drop takes the key that answers the delete question. Only y deletes: the
// tag under the cursor, or the file's entry of its target. A target of the
// project's own goes, and an override leaves config.toml's target as it is
// there. ctrl+c quits before it gets here.
func (ps *projectScreen) drop(sf surface, msg keyPress) outcome {
	ps.dropping = false
	if msg.String() != "y" {
		return outcome{err: sf.err}
	}
	if tag, ok := ps.tagRow(); ok {
		res := ps.writeTags(sf, nil, []string{tag})
		ps.row = min(ps.row, ps.addTagRow())
		return res
	}
	i, ok := ps.targetRow()
	if !ok {
		return outcome{err: sf.err}
	}
	was := ps.text.Targets[i].Target
	p, _ := core.ProjectNamed(sf.projects, ps.name)
	written, err := config.RemoveProjectTarget(p.File, was.Name, sf.usable)
	if err != nil {
		return outcome{err: notWritten(err, p.File)}
	}
	res := ps.took(sf, written)
	if res.err != nil {
		return res
	}
	res.err = sf.err
	// An override that is gone leaves config.toml's target with its own key.
	var is revier.Target
	for _, pt := range ps.text.Targets {
		if pt.Target.Name == was.Name {
			is = pt.Target
		}
	}
	res.said = rekeyed(sf, was, is)
	ps.row = min(ps.row, ps.addTargetRow())
	return res
}

// dropPrompt is the delete question for the tag or target under the cursor,
// w columns wide.
func (ps *projectScreen) dropPrompt(th theme.Theme, w int) string {
	if i, ok := ps.targetRow(); ok {
		pt := ps.text.Targets[i]
		if pt.Source == config.Overridden {
			return dropLine(th, string(pt.Target.Name), w, "drop this project's changes to target %q?", "drop the changes to %q?", "reset %q?")
		}
		return dropLine(th, string(pt.Target.Name), w, "delete target %q?", "delete %q?")
	}
	tag, _ := ps.tagRow()
	return dropLine(th, tag, w, "delete tag %q?", "delete %q?")
}

// help is the footer on the project screen.
func (ps *projectScreen) help(sf surface) []key.Binding {
	k := sf.keys
	i, onTarget := ps.targetRow()
	_, onTag := ps.tagRow()
	switch {
	case ps.edit.Focused():
		return k.helpForConfig(configTyping)
	case ps.tform.open:
		return k.helpForConfig(ps.tform.helpKind())
	case onTarget && ps.text.Targets[i].Source == config.FromShared:
		// The file has nothing of it to delete.
		return k.helpForConfig(configOnText)
	case onTarget, onTag:
		return k.helpForConfig(configOnTarget)
	case ps.row == ps.addTargetRow(), ps.row == ps.addTagRow():
		return k.helpForConfig(configOnAdd)
	}
	return []key.Binding{helpKey("↑↓", "move"), helpKey("enter", "edit"), helpKey("esc", "back"), k.Quit}
}

// sourceNote says where a target comes from.
func sourceNote(s config.Source) string {
	switch s {
	case config.FromShared:
		return "config.toml"
	case config.Overridden:
		return "config.toml, changed here"
	}
	return "this project"
}

// shape is text over the whole width: the screen is the project's own, so no
// pane stands beside it.
// An open form's rows take the clicks in place of the screen's.
func (ps *projectScreen) shape() shape {
	if ps.tform.open {
		return shape{at: ps.tform.rowAt}
	}
	return shape{at: overSetting(ps.rowAt)}
}

func (ps *projectScreen) header(sf surface) header {
	file := ""
	if p, ok := core.ProjectNamed(sf.projects, ps.name); ok {
		file = config.ContractHome(p.File)
	}
	h := header{
		title:    "Project " + string(ps.name),
		subtitle: pathNote(sf.theme, "written to ", file, " as it changes", sf.list-1),
		unruled:  true,
	}
	if ps.dropping {
		h.asks = ps.dropPrompt(sf.theme, sf.foot)
	}
	return h
}

func (ps *projectScreen) body(sf surface) bodyText {
	text, top, at := ps.screen(sf)
	return bodyText{text: text, offset: ps.offset(sf, text, top, at), more: true}
}

// mouse is the wheel and a click on a row. The wheel scrolls the body past the
// cursor, which stays until the next key. A click puts the cursor on its row,
// where it is, and a second one runs the row as Enter does. In an open form a
// click goes to the field.
func (ps *projectScreen) mouse(sf surface, p pointing) (outcome, tea.Cmd) {
	if p.wheel != 0 {
		ps.wheeled()
		return outcome{err: sf.err, scroll: p.wheel}, nil
	}
	if p.over.kind == hoverFormRow {
		ps.chosen()
		return outcome{}, ps.tform.click(p.over.index)
	}
	if p.over.kind != hoverSetting {
		return outcome{err: sf.err}, nil
	}
	ps.row = p.over.index
	ps.chosen()
	if !p.twice {
		return outcome{}, nil
	}
	sf.err = nil
	return ps.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
}

// screen stands in the list's place while the screen is up, and the lines the
// body keeps in view, from top to at, the line the cursor is on, or the line
// under it that belongs to it. A section's first row keeps its heading, and a
// form just opened keeps all of its lines, as on the config screen.
func (ps *projectScreen) screen(sf surface) (text string, top, at int) {
	th := sf.theme
	w, hover := sf.list, sf.over.at(hoverSetting)
	var b strings.Builder
	ps.lines = map[int]int{}
	ps.headings = map[int]bool{}
	// headAt is the line of the last heading drawn, while no row stands
	// under it yet.
	headAt := -1
	heading := func(h string) {
		b.WriteString(h)
		headAt = strings.Count(b.String(), "\n") - 1
		ps.headings[headAt] = true
	}
	marked := func(r int, label, value, mark, note string, noteStyle lipgloss.Style, isKey bool) {
		// While a form is open its own cursor is the one on screen.
		sel := ps.row == r && !ps.tform.open
		line := strings.Count(b.String(), "\n")
		ps.lines[line] = r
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
	info := func(label, value string) {
		b.WriteString(ellipsis(th.Path.Render("  ")+th.Label.Render(pad(label, configLabelWidth))+th.NameDim.Render(value), w) + "\n")
	}

	// The first section's air is the blank line over the screen.
	heading(strings.TrimPrefix(screenHeading(th, "Project", w), "\n"))
	labels := map[projectField]string{projName: "Name", projPath: "Path", projGitURL: "Git URL"}
	notes := map[projectField]string{
		projName:   "the file's name; renaming moves the file",
		projPath:   "the directory",
		projGitURL: "where Enter clones a missing directory from",
	}
	for r, f := range projectFields {
		value, note := ps.value(f), notes[f]
		switch {
		case ps.edit.Focused() && ps.row == r:
			value, note = typedSetting(th, ps.edit, note, w)
		case f == projPath:
			value, note = pathSetting(th, value, note, w)
		}
		row(r, labels[f], value, note, false)
	}

	heading(screenHeading(th, "Targets", w))
	base := len(projectFields)
	form := func() {
		lines, line := ps.tform.lines(th, w, sf.over.at(hoverFormRow))
		start := strings.Count(b.String(), "\n")
		ps.tform.top = start
		top, at = start+line, start+line
		if ps.placeForm {
			ps.placeForm = false
			top, at = start, start+len(lines)-1
		}
		b.WriteString(strings.Join(lines, "\n") + "\n")
	}
	targets := make([]revier.Target, len(ps.text.Targets))
	targetNotes := make([]string, len(ps.text.Targets))
	noteStyles := make([]lipgloss.Style, len(ps.text.Targets))
	for i, pt := range ps.text.Targets {
		targets[i] = pt.Target
		targetNotes[i], noteStyles[i] = targetNote(th, pt.Target, pt.Refused, sourceNote(pt.Source)+" · "+describeTarget(pt.Target))
	}
	const addNote = "this project only"
	names, marks, add := targetNames(th, targets, targetNotes, addNote, w)
	keys := keyColumn(targets, w)
	for i, pt := range ps.text.Targets {
		marked(base+i, keyCell(keyLabel(pt.Target.Key), keys), names[i], marks[i], targetNotes[i], noteStyles[i], true)
		if ps.tform.open && ps.formAt == i {
			form()
			b.WriteString("\n")
		}
	}
	row(ps.addTargetRow(), keyCell("+", keys), add, addNote, true)
	if ps.tform.open && ps.formAt == len(ps.text.Targets) {
		form()
	}

	heading(screenHeading(th, "Tags", w))
	typed := func(r int, value, note string) (string, string) {
		if ps.edit.Focused() && ps.row == r {
			return typedSetting(th, ps.edit, note, w)
		}
		return value, note
	}
	// The line under a tag typed is kept in view with the row, so the row's
	// suggestion is not drawn under the screen's last line.
	suggested := func(r int) {
		if ps.edit.Focused() && ps.row == r {
			if line := ps.suggestion(th, w); line != "" {
				at = strings.Count(b.String(), "\n")
				b.WriteString(line)
			}
		}
	}
	for i, tag := range ps.tagKeys() {
		r := ps.addTargetRow() + 1 + i
		value, note := typed(r, plain.Line(ps.text.Tags[tag]), "")
		// A key as wide as the label column would run into its value.
		row(r, ellipsis(plain.Line(tag), configLabelWidth-1), value, note, false)
		suggested(r)
	}
	value, note := typed(ps.addTagRow(), "add a tag", "type key=value")
	row(ps.addTagRow(), "+", value, note, true)
	suggested(ps.addTagRow())

	if len(ps.text.Vars) > 0 {
		heading(screenHeading(th, "Vars", w))
		for _, name := range slices.Sorted(maps.Keys(ps.text.Vars)) {
			info(name, ps.text.Vars[name])
		}
	}
	return strings.TrimSuffix(b.String(), "\n"), top, at
}

// rowAt is the row drawn on a body line. A value being typed and a delete
// question hold the screen, so no row takes a click while one is up.
func (ps *projectScreen) rowAt(line int) (int, bool) {
	if ps.edit.Focused() || ps.dropping {
		return 0, false
	}
	r, ok := ps.lines[line]
	return r, ok
}

// unset is what a settings row with an empty value shows.
const unset = "none"

// markedLine is one row of a settings screen: the cursor, the label, the
// value and a note, lit across the width when the cursor is on it, and a step
// below that when the pointer is (over). mark is a quiet mark after the
// value, as the container after a tab's name, and empty on a row without one.
// isKey is a label column that holds a key or the "+" of an add row rather
// than a name, which is drawn as every key hint is. An empty value says none, so the
// note after it does not read as the value; a row with no note, a tag, shows
// its value as it is, since a tag's value can be the word none. A note the
// row would cut to a fragment is left out. noteStyle draws the note.
func markedLine(th theme.Theme, sel, over bool, label, value, mark, note string, noteStyle lipgloss.Style, w int, isKey bool) string {
	style := rowStyle(th, sel, over)
	labelStyle := th.Label
	if isKey {
		labelStyle = th.Help
	}
	if sel {
		labelStyle = th.Header
	}
	valueText := style(th.ProjectName).Render(value)
	if value == "" && note != "" {
		valueText = style(th.NameDim).Render(unset)
	}
	if mark != "" {
		valueText += style(th.Count).Render(mark)
	}
	line := rowCursor(th, sel, over) + style(labelStyle).Render(pad(label, configLabelWidth)) + valueText
	if note != "" && !fragment(note, w-lipgloss.Width(line)-2) {
		line += style(noteStyle).Render("  " + note)
	}
	return fill(ellipsis(line, w), w, style)
}

// minNote is the fewest cells of a cut note a row shows, its ellipsis
// included.
const minNote = 6

// fragment reports a note that room cells would cut to fewer than minNote: a
// letter or two of it names nothing, so the row drops it.
func fragment(note string, room int) bool {
	return room < min(lipgloss.Width(note), minNote)
}

// pathSetting is the value and note of a settings row that shows a path:
// the path with the home folded and its middle cut, as the list shows it,
// and its note only when the note fits whole beside it.
func pathSetting(th theme.Theme, path, note string, w int) (string, string) {
	room := w - lipgloss.Width(cursor(th, true)) - configLabelWidth
	path = elide(config.ContractHome(path), room)
	if lipgloss.Width(path)+2+lipgloss.Width(note) > room {
		note = ""
	}
	return path, note
}

// typedSetting is the value of a settings row typed in place, with the note
// that keeps its place beside it after typedGap: none when the value needs
// the room. The note is in the value, so markedLine adds no gap of its own.
func typedSetting(th theme.Theme, in textinput.Model, note string, w int) (string, string) {
	return typedSettingNote(th, in, note, th.Path, w)
}

// typedSettingNote is typedSetting with the note drawn in noteStyle: a
// problem with what is typed is said in the note's place.
func typedSettingNote(th theme.Theme, in textinput.Model, note string, noteStyle lipgloss.Style, w int) (string, string) {
	width, keep := typedWidth(w-lipgloss.Width(cursor(th, true))-configLabelWidth, note)
	style := rowStyle(th, true, false)
	value := typedView(in, fitted(in, width), style)
	if keep {
		value += style(noteStyle).Render(typedGap + note)
	}
	return value, ""
}

// nameButton is the project's name at the top of the pane, drawn as a bar
// button: it opens the project screen, and carries the key that does too, where
// a status leaves it room (nameButtonText).
// The line is a row like the ones under it, "Project" in the label column,
// and the key hint says what it does, as every bar button's does.
func (m Model) nameButton(name revier.ProjectName, w int) string {
	th := *m.theme
	label, keys := th.Header, th.Help
	if m.over.kind == hoverName {
		label, keys = th.OnHover(label), th.OnHover(keys)
	}
	text, hint := m.nameButtonText(name, w)
	return clipTo(th.Label.Render(pad("Project", nameButtonStart))+label.Render(text)+keys.Render(hint), w)
}

// nameButtonText is the button's two runs, the name and the key hint after
// it, in a line w wide. A name too long for the line is cut and marked, so
// the hint keeps its place: a name cut with no mark reads as the whole name.
// The width the pointer is matched against is read off the same text, so the
// two cannot disagree. The built-in has no file to edit, and a file that did
// not parse cannot be opened: each says so where the key would stand. The key
// gives way to a project-line status that has room only without it: the help
// names the key too.
func (m Model) nameButtonText(name revier.ProjectName, w int) (text, hint string) {
	edit := m.keys.Edit.Help()
	key := edit.Desc + " " + edit.Key + " "
	hint = key
	if m.isAssistant(name) {
		hint = "built in, in no file "
	}
	if p, _ := m.project(name); p.Unparsed {
		hint = "does not load "
	}
	named := func(hint string) string {
		room := w - nameButtonStart - lipgloss.Width(hint) - 2 // the spaces around the name
		return " " + ellipsis(string(name), room) + " "
	}
	status := m.statusAt(core.StatusProjectLine, name)
	shown := func(hint string) bool {
		return status.fit(*m.theme, w-nameButtonStart-lipgloss.Width(named(hint)+hint)-gridGap) != ""
	}
	if hint == key && !shown(hint) && shown("") {
		hint = ""
	}
	return named(hint), hint
}

// nameButtonStart is the column the button starts on: the label column less
// the button's own leading space, so the name stands level with the values
// under it.
const nameButtonStart = detailLabelWidth - 1

// nameButtonWidth is the columns the button takes in a line w wide.
func (m Model) nameButtonWidth(name revier.ProjectName, w int) int {
	text, hint := m.nameButtonText(name, w)
	return lipgloss.Width(text + hint)
}
