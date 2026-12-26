package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
)

// The config screen's Tags section: the filter revier starts with, written to
// config.toml, and every tag the projects carry or tags.md describes, each
// with what it means, written to tags.md. The descriptions are edited on this
// screen, not in an editor (decisions/0081). A tags.md that does not parse is
// said there, and nothing is written to it from the screen until it is
// mended.

// filterRow is the row of the default filter, after the targets.
func (cs *configScreen) filterRow(sf surface) int { return cs.addTargetRow(sf) + 1 }

// tagRow is the catalog row the cursor is on, if any.
func (cs *configScreen) tagRow(sf surface) (catalogRow, bool) {
	if sf.tagDocErr != nil {
		return catalogRow{}, false
	}
	rows := sf.catalog()
	i := cs.row - cs.filterRow(sf) - 1
	if i < 0 || i >= len(rows) {
		return catalogRow{}, false
	}
	return rows[i], true
}

// tagIndex is the row of a tag, or -1 where the screen lists it no more.
func (cs *configScreen) tagIndex(sf surface, tag catalogRow) int {
	if sf.tagDocErr != nil {
		return -1
	}
	i := slices.IndexFunc(sf.catalog(), func(r catalogRow) bool {
		return r.key == tag.key && r.value == tag.value && r.isValue == tag.isValue
	})
	if i < 0 {
		return -1
	}
	return cs.filterRow(sf) + 1 + i
}

// lastRow is the screen's last row: the last tag, or the default filter.
func (cs *configScreen) lastRow(sf surface) int {
	if sf.tagDocErr != nil {
		return cs.filterRow(sf)
	}
	return cs.filterRow(sf) + len(sf.catalog())
}

// startText types the default filter, or the description of the tag
// described, in place on the cursor's row.
func (cs *configScreen) startText(sf surface, value string, described *catalogRow) tea.Cmd {
	cs.described = described
	cs.text.SetValue(value)
	cs.opened = cs.text.Value()
	cs.text.CursorEnd()
	return cs.text.Focus()
}

// endText closes the field. A description whose tag was gone had a row of its
// own, and the cursor goes to the last one left.
func (cs *configScreen) endText(sf surface) {
	cs.text.Blur()
	cs.row = min(cs.row, cs.lastRow(sf))
}

// textKey is a press while the default filter or a description is typed.
// Enter writes it, and a refusal keeps it typed with its reason in the
// footer; Esc leaves it as it was.
func (cs *configScreen) textKey(sf surface, msg keyPress) (outcome, tea.Cmd) {
	var res outcome
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back),
		key.Matches(msg, sf.keys.Enter) && cs.text.Value() == cs.opened:
		cs.endText(sf)
		return res, nil
	case key.Matches(msg, sf.keys.Enter) && sf.tagDocErr == nil && cs.row > cs.lastRow(sf):
		res.err = fmt.Errorf("%s is gone; Esc drops the text", cs.described.word())
		return res, nil
	case key.Matches(msg, sf.keys.Enter):
		typed := strings.TrimSpace(cs.text.Value())
		if r := cs.described; r != nil {
			var value *string
			if r.isValue {
				value = &r.value
			}
			if _, err := config.DescribeTag(cs.root, r.key, value, typed); err != nil {
				res.err = &unwritten{err: err, files: []string{config.TagDocFile(cs.root)}, named: "tags.md: "}
			} else {
				res.then = configWritten{tags: true}
			}
		} else {
			res.err = cs.setFilter(typed)
		}
		if res.err == nil {
			cs.text.Blur()
		}
		return res, nil
	case altRune(msg):
		return res, nil
	}
	in, cmd := typeIn(cs.text, msg, sf)
	cs.text = in
	return res, cmd
}

// setFilter writes the default filter, once it parses. One that does not is
// refused here, where its place in what was typed can be said as the row
// names it, rather than under config.toml's key with the parser's own words
// in front.
func (cs *configScreen) setFilter(typed string) error {
	if err := filterProblemNote(typed); err != nil {
		return fmt.Errorf("default filter: %w", err)
	}
	return cs.set("filter", "default", typed)
}

// filterProblemNote is why typed does not parse, said as the row names it:
// its place in what was typed, and the parser's reason. Nil where it parses.
func filterProblemNote(typed string) error {
	_, err := core.ParseFilter(typed)
	if fe, ok := errors.AsType[*core.FilterError](err); ok {
		return errors.New(fe.Problem())
	}
	return err
}

// undescribed is what a tag with no description shows before its count, which
// a bare none reads as a count of.
const undescribed = "no description"

// tagsScreen is the Tags section, drawn with row as the screen's other
// sections are. under draws lines that belong to the row before them, and
// keeps them in view with it. hover is the row under the pointer.
func (cs *configScreen) tagsScreen(sf surface, b *strings.Builder, heading, under func(string), row func(r int, label, value, note string, isKey bool), hover int) {
	th, w := sf.theme, sf.list
	heading(screenHeading(th, "Tags", w))
	var tags []catalogRow
	if sf.tagDocErr == nil {
		tags = sf.catalog()
	}
	labels, column := tagLabels(tags, w)
	// The tag described is not listed: its field stands under the list, with the
	// tag's whole name.
	gone := ""
	if cs.text.Focused() && cs.row > cs.lastRow(sf) {
		gone = plain.Line(cs.described.word())
		column = max(column, min(lipgloss.Width(gone)+2, w/3))
	}
	// What a settings row leaves its value, less what the label column of this
	// section takes over the others'.
	typedW := w - (column - configLabelWidth)
	typed := func(r int, value, note string) (string, string) {
		if cs.text.Focused() && cs.row == r {
			return typedSetting(th, cs.text, note, typedW)
		}
		return value, note
	}
	value, note := typed(cs.filterRow(sf), plain.Line(cs.filter), "the tag filter revier starts with")
	// While the filter is typed, what does not parse is said on each key, as
	// the filter screen says it, not only on Enter: in the note's place, or
	// under the row where that has no room for it.
	problem := ""
	if cs.text.Focused() && cs.row == cs.filterRow(sf) {
		if err := filterProblemNote(cs.text.Value()); err != nil {
			problem = err.Error()
		}
	}
	valueAt := lipgloss.Width(cursor(th, true)) + column
	_, beside := typedWidth(w-valueAt, problem)
	if beside {
		value, note = typedSettingNote(th, cs.text, problem, th.Attention, typedW)
	}
	row(cs.filterRow(sf), pad("Filter", column), value, note, false)
	if problem != "" && !beside {
		under(hang(strings.Repeat(" ", valueAt), problem, w, th.Attention))
	}
	if sf.tagDocErr != nil {
		b.WriteString(hang("  ", sf.tagDocErr.Error(), w, th.Attention) + "\n")
	}
	for i, r := range tags {
		at := cs.filterRow(sf) + 1 + i
		// The description is cut and not the count: a row's count is what
		// tells it from the next, and a cut description says it goes on.
		// The words of a row with no description are cut to the same room.
		count := core.Count(r.count, "project")
		room := w - valueAt - lipgloss.Width(count) - 2
		described := ellipsis(plain.Line(r.description), room)
		if r.description == "" {
			style := rowStyle(th, cs.row == at && !cs.tform.open, at == hover)
			described = style(th.NameDim).Render(ellipsis(undescribed, room))
		}
		value, note := typed(at, described, count)
		row(at, pad(labels[i], column), value, note, false)
	}
	if gone != "" {
		value, note := typed(cs.row, "", "")
		row(cs.row, pad(ellipsis(gone, column-2), column), value, note, false)
	}
}

// tagLabels is the label of each tag, a value set in under its key, and the
// width of their column on a line w wide: that of the widest, up to a third of
// the line. A label too long for it is cut so that two of them stay apart.
func tagLabels(tags []catalogRow, w int) ([]string, int) {
	const indent, gap = "  ", 2
	names := make([]string, len(tags))
	column := configLabelWidth
	for i, r := range tags {
		names[i] = plain.Line(r.key)
		if r.isValue {
			names[i] = valueText(r.value)
		}
		column = max(column, len(indent)+lipgloss.Width(names[i])+gap)
	}
	column = max(min(column, w/3), configLabelWidth)
	cuts := cutApart(names, column-len(indent)-gap)
	labels := make([]string, len(tags))
	for i, r := range tags {
		labels[i] = cuts[names[i]]
		if r.isValue {
			labels[i] = indent + labels[i]
		}
	}
	return labels, column
}
