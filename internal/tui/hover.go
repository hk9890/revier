package tui

import "charm.land/lipgloss/v2"

// What the pointer is on. The surface lights it, a step below the selection,
// so a row or a button says it can be clicked before it is.
//
// Two things can be lit at once: the row the keys act on, and the row the
// pointer is over. They must not look alike, which is why hover has its own
// mark, a background, or an underline in 16 colours and in none, and never the
// selection's.
type hoverKind int

const (
	hoverNone         hoverKind = iota
	hoverBar                    // a button on the action bar
	hoverRow                    // a row of the list
	hoverTarget                 // a target row in the pane
	hoverAgent                  // an agent row in the pane
	hoverField                  // a section's query field; index is its focus
	hoverName                   // the project's name at the top of the pane
	hoverTags                   // the pane's tags row, while a click opens or closes it
	hoverFooter                 // the error in the footer
	hoverFilter                 // the filter button at the end of the query line
	hoverTagRow                 // a value row of the filter screen; index is the row
	hoverTagKey                 // an entry of the filter screen's key column; index is the entry
	hoverFilterButton           // the edit or the clear button of the filter screen; index is the button
	hoverSetting                // a row of the config or the project screen; index is the row
	hoverFormRow                // a row of an open target form, or a field of the panel form open in it; index is the row or the field
	hoverChoice                 // a choice of a confirm, of the start dialog or of the new-project screen; index is the row
	hoverAction                 // a button of the agent list's pane; index is the button
	hoverCopy                   // a copy button of the agent list's pane; index is the button
)

type hovered struct {
	kind  hoverKind
	index int
	step  int // on a hoverSetting, the way the arrow under the pointer steps the row's value: -1, 1, or 0 beside the arrows
}

// pointerCell is the terminal cell the pointer is on.
type pointerCell struct{ x, y int }

func (h hovered) is(k hoverKind, index int) bool {
	return h.kind == k && h.index == index
}

// at is the index of what the pointer is on where that is of kind k, else -1.
func (h hovered) at(k hoverKind) int {
	if h.kind != k {
		return -1
	}
	return h.index
}

// hoverAt is what a terminal cell is over. The bar is asked first: it is the
// one thing above the rows, and a button is small.
func (m Model) hoverAt(x, y int) hovered {
	if i := m.barAt(x, y); i >= 0 {
		return hovered{kind: hoverBar, index: i}
	}
	if m.footerAt(x, y) {
		return hovered{kind: hoverFooter}
	}
	if m.overFilterButton(x, y) {
		return hovered{kind: hoverFilter}
	}
	if at := m.shape().at; at != nil {
		// The line that says more is below stands over a line of the text,
		// which nobody sees.
		if line, ok := m.bodyLine(y); ok && (!m.bodyMore || line < m.body.Height()) {
			_, mc := m.margins()
			return at(x-mc, line+m.body.YOffset())
		}
		return hovered{}
	}
	// The project query is over the list's column, or, where the pane stands
	// in the list's place, over the whole width the pane then covers.
	if mr, _ := m.margins(); m.screen == nil && y == mr+queryRow && (m.paneWidth() == 0 || !m.overPane(x)) {
		return hovered{kind: hoverField, index: int(focusList)}
	}
	if m.overPane(x) {
		return m.paneAt(x, y)
	}
	if i, ok := m.rowAt(x, y); ok {
		return hovered{kind: hoverRow, index: i}
	}
	return hovered{}
}

// paneLine is the line of the pane's view a terminal row is on. Beside the
// list the pane starts on the query line; in the list's place, where the list
// starts. The line that says more is below is none of them.
func (m Model) paneLine(y int) (int, bool) {
	mr, _ := m.margins()
	top := mr + queryRow
	if m.paneWidth() == 0 {
		top = mr + chromeHeight - 1
	}
	if y < top || y >= top+m.detail.Height() {
		return 0, false
	}
	return y - top, true
}

// paneAt is what of the pane is on a terminal cell: the name button, the tags
// row, a section's query field, a target row or an agent row, or a button of
// the agent list's pane, if one is there.
func (m Model) paneAt(x, y int) hovered {
	line, ok := m.paneLine(y)
	v, selected := m.selected()
	// The agent list's pane holds no row: its buttons alone are clicked.
	if m.screen == nil && m.agents.shown && ok {
		if line == m.actionsAt {
			return m.actionAt(x)
		}
		return m.copyButtonAt(x, line)
	}
	if m.screen != nil || m.agents.shown || !ok || !selected {
		return hovered{}
	}
	line += m.detail.YOffset()
	// The pane's content starts past its border and padding.
	_, mc := m.margins()
	// A wide pane sets the mirror beside the facts, on the same lines as the
	// rows: a cell right of the facts is the mirror, and runs nothing. The
	// name button is cut where the facts end, so a cell there is not it
	// either.
	if m.besideFacts() && m.overMirror(x) {
		return hovered{}
	}
	if cx := x - mc - m.listWidth() - paneChrome - nameButtonStart; line == 0 && cx >= 0 && cx < m.nameButtonWidth(v.Project.Name, m.factsWidth()) {
		return hovered{kind: hoverName}
	}
	if line >= m.tagspan.start && line < m.tagspan.end {
		return hovered{kind: hoverTags}
	}
	if line == m.afield {
		return hovered{kind: hoverField, index: int(focusAgents)}
	}
	for i, at := range m.tlines {
		if at == line {
			return hovered{kind: hoverTarget, index: i}
		}
	}
	for i, span := range m.alines {
		if line >= span.start && line < span.end {
			return hovered{kind: hoverAgent, index: i}
		}
	}
	return hovered{}
}

// footerAt reports whether a terminal cell is on the footer's error. On the
// logs screen the error opens nothing: the screen is up.
func (m Model) footerAt(x, y int) bool {
	if _, err := m.footerErr(); err == nil || m.screen == m.logs {
		return false
	}
	mr, mc := m.margins()
	w, h := m.inner()
	return y == mr+chromeHeight-1+h && x >= mc && x < mc+min(lipgloss.Width(m.footer()), w)
}
