package tui

import (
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

// filterRow is the row of the default filter, after the actions.
func (cs *configScreen) filterRow(sf surface) int { return cs.addRow(sf) + 1 }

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
	cs.text.SetWidth(max(sf.list-lipgloss.Width(cursor(sf.theme, true))-configLabelWidth-1, 8))
	cs.text.SetValue(value)
	cs.text.CursorEnd()
	return cs.text.Focus()
}

// textKey is a press while the default filter or a description is typed.
// Enter writes it, and a refusal keeps it typed with its reason in the
// footer; Esc leaves it as it was.
func (cs *configScreen) textKey(sf surface, msg keyPress) (configResult, tea.Cmd) {
	res := configResult{err: sf.err}
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back):
		res.err = nil
		cs.text.Blur()
		return res, nil
	case key.Matches(msg, sf.keys.Enter):
		typed := strings.TrimSpace(cs.text.Value())
		if r := cs.described; r != nil {
			var value *string
			if r.isValue {
				value = &r.value
			}
			res.err = withConfigRoot(func(root string) error {
				_, err := config.DescribeTag(root, r.key, value, typed)
				return err
			})
			res.tags = res.err == nil
		} else {
			res.err = cs.set("filter", "default", typed)
		}
		if res.err == nil {
			cs.text.Blur()
		}
		return res, nil
	case altRune(msg):
		return res, nil
	}
	in, cmd := cs.text.Update(msg.input())
	cs.text = in
	return res, cmd
}

// tagsScreen is the Tags section, drawn with row as the screen's other
// sections are.
func (cs *configScreen) tagsScreen(sf surface, b *strings.Builder, row func(r int, label, value, note string, isKey bool)) {
	th, w := sf.theme, sf.list
	b.WriteString(screenHeading(th, "Tags", w))
	typed := func(r int, value string) string {
		if cs.text.Focused() && cs.row == r {
			return inputView(cs.text)
		}
		return value
	}
	row(cs.filterRow(sf), "Filter", typed(cs.filterRow(sf), plain.Line(cs.filter)), "the tag filter revier starts with", false)
	if sf.tagDocErr != nil {
		b.WriteString(hang("  ", sf.tagDocErr.Error(), w, th.Attention) + "\n")
		return
	}
	for i, r := range sf.catalog() {
		at := cs.filterRow(sf) + 1 + i
		label := plain.Line(r.key)
		if r.isValue {
			label = "  " + plain.Line(r.value)
		}
		row(at, ellipsis(label, configLabelWidth-1), typed(at, plain.Line(r.description)), core.Count(r.count, "project"), false)
	}
}
