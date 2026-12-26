package tui

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/theme"
)

const tagGap = "  "

// tagsRow is a project's tags beside their label, by key. Closed, it is one
// line: the tags that fit, then how many more there are. Open, it is one tag
// to a line, a long one wrapped, each over what doc says its value means, or
// else its key. It reports whether a click on it does anything: it opens a
// row that left a tag out or cut one, and closes an open one.
//
// Under the pointer the row is one band, w wide on every line, the label and
// the indent under it included, as a hovered row of the list is.
func tagsRow(th theme.Theme, tags []core.Tag, doc core.TagDoc, w int, open, hover bool) (string, bool) {
	style, meta, label := th.Path, th.Meta, th.Label
	band := func(s lipgloss.Style) lipgloss.Style { return s }
	if hover {
		style, meta, label, band = th.OnHover(style), th.OnHover(meta), th.OnHover(label), th.OnHover
	}
	line := func(s string) string {
		if !hover {
			return s
		}
		return fill(s, w, band)
	}
	head := label.Render(pad("Tags", detailLabelWidth))
	room := w - detailLabelWidth
	indent := band(lipgloss.NewStyle()).Render(strings.Repeat(" ", detailLabelWidth))
	if open {
		var lines []string
		for _, t := range tags {
			for _, part := range wrap(tagText(t), room) {
				lines = append(lines, style.Render(part))
			}
			meaning := tagMeaning(doc, t.Key, t.Value)
			if meaning == "" {
				continue
			}
			for _, part := range wrap(plain.Line(meaning), room-len(tagGap)) {
				lines = append(lines, meta.Render(tagGap+part))
			}
		}
		for i := range lines {
			lead := indent
			if i == 0 {
				lead = head
			}
			lines[i] = line(lead + lines[i])
		}
		return strings.Join(lines, "\n") + "\n", true
	}
	shown, n, cut := closedTags(tags, room)
	value := style.Render(shown)
	switch {
	case n == 0:
		value = meta.Render(clipTo(more(len(tags)), room))
	case n < len(tags):
		value += meta.Render(tagGap + more(len(tags)-n))
	}
	return line(head+value) + "\n", n < len(tags) || cut
}

// closedTags is as many tags as fit in room, how many that is, and whether
// the one shown was cut. All of them when they fit; else the room a
// "+N more" after them needs is kept free. The first tag is shown cut rather
// than not at all, where room is left for any of it.
func closedTags(tags []core.Tag, room int) (string, int, bool) {
	texts := make([]string, len(tags))
	for i, t := range tags {
		texts[i] = tagText(t)
	}
	if all := strings.Join(texts, tagGap); lipgloss.Width(all) <= room {
		return all, len(tags), false
	}
	var b strings.Builder
	for i, text := range texts {
		next := text
		if i > 0 {
			next = tagGap + next
		}
		reserve := 0
		if left := len(tags) - i - 1; left > 0 {
			reserve = len(tagGap) + len(more(left))
		}
		if lipgloss.Width(b.String())+lipgloss.Width(next)+reserve <= room {
			b.WriteString(next)
			continue
		}
		if i > 0 {
			return b.String(), i, false
		}
		if room-reserve < 1 {
			return "", 0, false
		}
		return ellipsis(next, room-reserve), 1, true
	}
	return b.String(), len(tags), false
}

// tagText is a tag as the pane draws it: a value from a file is the user's
// text, and a control character in it would break the frame.
func tagText(t core.Tag) string { return plain.Line(t.String()) }

// valueText is a tag's value as a list of values names it. An empty one is
// written as an expression writes it: a blank reads as a fault of the drawing.
func valueText(value string) string {
	if value == "" {
		return `""`
	}
	return plain.Line(value)
}

func more(n int) string { return "+" + strconv.Itoa(n) + " more" }

// tagMeaning is what doc says a tag means: its value's description, or else
// its key's.
func tagMeaning(doc core.TagDoc, key, value string) string {
	k, _ := doc.Key(key)
	if d := k.Value(value); d != "" {
		return d
	}
	return k.Description
}

// catalogRow is one row of a tag catalog: a key, or one value of the key above
// it, with its description and the projects that carry it.
type catalogRow struct {
	key         string
	value       string
	isValue     bool
	description string
	count       int
}

// catalogRows is a catalog as rows: each key, then each of its values.
func catalogRows(catalog []core.TagKeyInfo) []catalogRow {
	var out []catalogRow
	for _, k := range catalog {
		n := 0
		for _, v := range k.Values {
			n += len(v.Projects)
		}
		out = append(out, catalogRow{key: k.Key, description: k.Description, count: n})
		for _, v := range k.Values {
			out = append(out, catalogRow{key: k.Key, value: v.Value, isValue: true, description: v.Description, count: len(v.Projects)})
		}
	}
	return out
}

// word is the row as a filter expression writes it: the key alone holds for
// every project that has it, key=value for those with that value.
func (r catalogRow) word() string {
	if !r.isValue {
		return core.QuoteFilterWord(r.key)
	}
	return core.QuoteFilterWord(r.key) + "=" + core.QuoteFilterWord(r.value)
}
