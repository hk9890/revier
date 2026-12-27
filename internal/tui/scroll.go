package tui

import (
	"strings"

	"charm.land/bubbles/v2/list"
)

// The list component pages: its cursor walks to the bottom of a page and the
// next press replaces every row on the screen. With ninety projects reached by
// a held-down arrow key that is the normal way through the list, so the rows
// flicker through unrelated names on the way to a neighbour.
//
// The list keeps what it is good at - the filter, which item is
// selected - and is given room for every row it holds, so it renders one page.
// A viewport clips that page to the screen and scrolls it by whole rows, so
// the first line in view is always the first line of a row.
//
// The cost is that the delegate renders every visible item on every frame
// rather than one screen of them: ninety projects is a hundred and eighty
// lines, which is a rounding error next to the survey that produced them.
func (m *Model) syncBody() {
	resizing := m.resizing
	m.resizing = false
	// The list's width changes with the screen in view, not only with the
	// terminal: a screen with no pane is wider than the list it stands over,
	// and a dialog opened from the pane of a narrow terminal takes the place
	// the pane had.
	m.body.SetWidth(m.listWidth())
	_, h := m.inner()
	m.body.SetHeight(h)
	m.bodyMore, m.bodyUnder = false, ""
	// A screen with no list rows draws its own text in the body.
	if s := m.screen; s != nil {
		body := s.body(m.surface())
		if rows := s.shape().list; rows == nil || len(rows.VisibleItems()) == 0 {
			m.body.SetContent(body.text)
			m.body.SetYOffset(body.offset)
			if body.more {
				m.markMore()
			}
			return
		}
	}
	// The delegate renders the rows and is handed nothing but the row, so
	// the hovered one is set on it before the list draws.
	row := m.over.at(hoverRow)
	// The project column is measured against the width the rows are drawn
	// in, so each table has it before it is measured. The body takes it
	// back too from a screen with no pane, which was wider.
	m.body.SetWidth(m.listWidth())
	m.plist.SetWidth(m.listWidth())
	m.plist.SetDelegate(projectDelegate{theme: m.spun(), hover: row, rest: m.focus != focusList, busy: m.busy()}.measured(m.plist))
	m.agents.list.SetDelegate(agentDelegate{theme: m.spun(), hover: row})
	l, itemHeight := m.bodyList(), m.itemHeight()

	n := len(l.VisibleItems())
	if n < 1 {
		m.body.SetContent(m.empty())
		if !m.hint() {
			m.body.SetYOffset(0)
			return
		}
		m.markMore()
		return
	}
	l.SetSize(m.listWidth(), n*itemHeight)
	if l == &m.plist && m.onlyAssistant() {
		// The one row is the top line, and the hint under it is the
		// reader's to scroll.
		m.body.SetContent(l.View() + "\n\n" + m.noProjects())
		m.placing = false
		m.markMore()
		return
	}
	// The rows are shown in a height of whole rows, so the last line in view
	// is the last line of a row at every terminal height: a row cut at the
	// bottom shows a name with no path under it. bodyView gives the lines
	// left over back as blank ones.
	m.bodyUnder, h = m.underRows(n*itemHeight, h)
	m.body.SetHeight(max(h/itemHeight, 1) * itemHeight)
	m.body.SetContent(l.View())
	if back := m.agents.back; l == &m.agents.list && back != nil {
		m.agents.back = nil
		m.body.SetYOffset(back.offset)
	}
	if resizing {
		m.body.SetYOffset(m.resized.offsetAt(m.body.Height()))
		defer func() {
			m.resized.left, m.resized.agents, m.resized.cursor = m.body.YOffset(), m.agents.shown, l.Index()
		}()
	}
	// Each list places itself around a row it chose. A dialog's rows
	// standing over a list are neither placed nor allowed to spend its
	// placement.
	placing := &m.placing
	if l == &m.agents.list {
		placing = &m.agents.place
	}
	if *placing && (l == &m.plist || l == &m.agents.list) {
		*placing = false
		m.place(l.Index()*itemHeight, itemHeight)
		return
	}
	// A row a reload moved out of view is placed as the start is: the least
	// scroll that reaches it would hide every row above it, though nobody
	// scrolled.
	top := l.Index() * itemHeight
	if l == &m.plist && m.shifted {
		m.shifted = false
		if offset := m.body.YOffset(); top < offset || top+itemHeight > offset+m.body.Height() {
			m.place(top, itemHeight)
			return
		}
	}
	m.follow(top, itemHeight)
}

// resizedView is the list's view as a run of resizes began. Every size of the run
// is drawn from it, and not from the size before: a terminal back at its first
// size shows the first rows again, whichever sizes were between.
type resizedView struct {
	offset, height int
	// The offset, the list and its cursor as the last resize left them: another
	// one is a move of the user's since, which ends the run.
	left   int
	agents bool
	cursor int
}

// noteView notes the list's view, which a resize starts from. A screen over the
// lists has a scroll of its own, so the note stands under it.
func (m *Model) noteView() {
	switch {
	case m.screen != nil:
	case m.resized.agents != m.agents.shown || m.resized.left != m.body.YOffset() || m.resized.cursor != m.bodyList().Index():
		m.resized = resizedView{offset: m.body.YOffset(), height: m.body.Height()}
	}
}

// offsetAt is the first line in view with a body of height lines: the lines a
// terminal gains show above the rows it had, since following the cursor alone
// lowers no scroll and leaves the rows a small terminal scrolled away hidden.
func (v resizedView) offsetAt(height int) int {
	return max(v.offset-max(height-v.height, 0), 0)
}

// underMost is the lines the text under a screen's rows has, where the body is
// too short for it and all rows, up to half of the body.
const underMost = 6

// underRows is the text the screen in view puts under its rows, each of its lines
// after a line break, and the lines the rows keep, for a body of h lines whose
// rows take rows. What the rows keep does not depend on the text: they stand
// still under a cursor that moves, and under the second click of a double click.
// A text too long for the rest is cut with an ellipsis.
func (m Model) underRows(rows, h int) (text string, keep int) {
	s := m.shape()
	if s.under == nil || m.paneWidth() > 0 {
		return "", h
	}
	lines := s.under(m.surface())
	if lines == nil {
		return "", h
	}
	keep = min(rows, h-1-min(underMost, h/2))
	if room := h - 1 - keep; len(lines) > room {
		if room < 1 {
			return "", keep
		}
		lines = append(lines[:room-1], clipTo(lines[room-1], m.listWidth()-2)+"…")
	}
	if len(lines) == 0 {
		return "", keep
	}
	return "\n\n " + strings.Join(lines, "\n "), keep
}

// bodyList is the list the body scrolls: the rows of the screen in view, and
// otherwise the list the surface shows, the projects or the agents.
// It is a pointer because the cursor moves on it.
func (m *Model) bodyList() *list.Model {
	if rows := m.shape().list; rows != nil {
		return rows
	}
	if m.agents.shown {
		return &m.agents.list
	}
	return &m.plist
}

// itemHeight is how many lines one row of the body takes: one in a screen of
// text.
func (m Model) itemHeight() int {
	if m.screen != nil {
		return max(m.shape().height, 1)
	}
	return projectDelegate{}.Height()
}

// rowUp is a line offset rounded up to the start of the next row.
func rowUp(offset, rowHeight int) int {
	return (offset + rowHeight - 1) / rowHeight * rowHeight
}

// follow keeps the selected row on the screen, scrolling by the least that
// does it, in whole rows. Centring instead would move the whole list under a
// cursor that only stepped one row.
func (m *Model) follow(top, height int) {
	offset := m.body.YOffset()
	switch {
	case top < offset:
		offset = top
	case top+height > offset+m.body.Height():
		offset = top + height - m.body.Height()
	}
	m.body.SetYOffset(rowUp(offset, height))
}

// startContext is how many rows above the one the surface opens on it keeps
// in view, and above a row a reload moved out of view.
const startContext = 10

// place positions the list around the row the surface opens on, which follow
// cannot do: the least scroll that reaches a row far down the list leaves it
// alone on the last line. The row keeps startContext rows above it, fewer
// when the list is shorter than that or the screen has no room for them - and
// then the row is the last one in view, because a row the user was taken to
// and cannot see is worse than no context at all. The next resize starts from
// the placed view, also where the list was placed as it was resized.
func (m *Model) place(top, height int) {
	m.body.SetYOffset(rowUp(max(top-startContext*height, top+height-m.body.Height(), 0), height))
	m.resized.offset, m.resized.height = m.body.YOffset(), m.body.Height()
}

// listWidth is the room the list has once the detail pane has taken its
// share: none, while the pane stands in the list's place.
func (m Model) listWidth() int {
	w, _ := m.inner()
	return w - m.paneCols()
}

// markMore gives the last line of the body to the mark that says more is
// below, while the text the reader scrolls holds more than the body shows: a
// body that ends mid-sentence reads as a sentence that ends there. Scrolled to
// its end, the text has the whole body again.
func (m *Model) markMore() {
	if m.body.AtBottom() {
		return
	}
	m.bodyMore = true
	m.body.SetHeight(m.body.Height() - 1)
}
