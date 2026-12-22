package tui

import "charm.land/bubbles/v2/list"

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
	// The list's width changes with the screen in view, not only with the
	// terminal: a screen with no pane is wider than the list it stands over,
	// and a dialog opened from the pane of a narrow terminal takes the place
	// the pane had.
	m.body.SetWidth(m.listWidth())
	_, h := m.inner()
	m.body.SetHeight(h)
	m.bodyMore = false
	// A screen with no list rows draws its own text in the body.
	switch m.dialog {
	case dialogNew:
		text, at := m.create.screen(m.surface())
		m.body.SetContent(text)
		if at >= 0 {
			m.body.SetYOffset(0)
			m.follow(at, 1)
		}
		return
	case dialogLink:
		if m.link.list() == nil {
			m.body.SetContent(m.link.nameScreen(m.surface()))
			m.body.SetYOffset(0)
			return
		}
	case dialogSessions:
		if m.sessions.naming {
			m.body.SetContent(m.sessions.nameScreen(m.surface()))
			m.body.SetYOffset(0)
			return
		}
	case dialogShutdown:
		// With no pane, the plan under its choices can be longer than the
		// body. The offset is the reader's once a wheel or a page key moved
		// it, as on the pause confirm; until then the cursor's row is in view,
		// with a line under it for the mark.
		offset := m.body.YOffset()
		text, at := m.shutdownScreen()
		m.body.SetContent(text)
		if !m.shut.reading {
			offset = max(at+2-h, 0)
		}
		m.body.SetYOffset(offset)
		m.markMore()
		return
	case dialogResume:
		m.body.SetContent(m.resumeScreenRows())
		m.body.SetYOffset(0)
		return
	case dialogPause:
		// With no pane, the plan under its choices can be longer than the
		// body, and scrolls as the help does: a survey arriving under the
		// reader must not move it.
		offset := m.body.YOffset()
		m.body.SetContent(m.pauseScreenRows())
		m.body.SetYOffset(offset)
		return
	case dialogRestore:
		m.body.SetContent(m.restoreScreenRows())
		m.body.SetYOffset(0)
		return
	case dialogConfig:
		m.body.SetWidth(m.listWidth())
		text, top, at := m.config.screen(m.surface(), m.hoveredSetting())
		m.body.SetContent(text)
		m.scrollConfig(top, at)
		return
	case dialogProject:
		m.body.SetWidth(m.listWidth())
		text, at := m.proj.screen(m.surface(), m.hoveredSetting())
		m.body.SetContent(text)
		m.follow(at, 1)
		return
	case dialogFilter:
		// The screen fits its body: the value column scrolls inside it, so
		// the keys beside it stay.
		m.body.SetContent(m.filterBody(m.listWidth(), h))
		m.body.SetYOffset(0)
		return
	}
	// The help screen and a log line read in full scroll themselves: the
	// offset is the reader's, and a survey arriving under it must not move
	// it.
	if m.dialog == dialogHelp || m.dialog == dialogLogs && m.logs.reading {
		// Neither has a pane beside it, so each is wider than the list it
		// stands over.
		m.body.SetWidth(m.listWidth())
		offset := m.body.YOffset()
		if m.dialog == dialogHelp {
			m.body.SetContent(m.helpScreen())
		} else {
			m.body.SetContent(m.logs.full(m.surface()))
		}
		m.body.SetYOffset(offset)
		return
	}
	// The delegate renders the rows and is handed nothing but the row, so
	// the hovered one is set on it before the list draws.
	row := -1
	if m.over.kind == hoverRow {
		row = m.over.index
	}
	// The project column is measured against the width the rows are drawn
	// in, so each table has it before it is measured. The body takes it
	// back too from a screen with no pane, which was wider.
	m.body.SetWidth(m.listWidth())
	m.plist.SetWidth(m.listWidth())
	m.link.remote.SetWidth(m.listWidth())
	m.plist.SetDelegate(projectDelegate{theme: m.spun(), hover: row, rest: m.focus != focusList}.measured(m.plist))
	m.link.light(m.spun(), row)
	m.agents.list.SetDelegate(agentDelegate{theme: m.spun(), hover: row})
	l, itemHeight := m.bodyList(), m.itemHeight()

	n := len(l.VisibleItems())
	if n < 1 {
		m.body.SetContent(m.empty())
		if !m.scrolled() {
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
	m.body.SetHeight(max(h/itemHeight, 1) * itemHeight)
	m.body.SetContent(l.View())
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

// bodyList is the list the body scrolls: the rows of the remote, sessions
// or logs screen while it is up, and otherwise the list the surface shows, the projects or the agents.
// It is a pointer because the cursor moves on it.
func (m *Model) bodyList() *list.Model {
	switch m.dialog {
	case dialogLink:
		return m.link.list()
	case dialogSessions:
		return &m.sessions.list
	case dialogLogs:
		return &m.logs.list
	}
	if m.agents.shown {
		return &m.agents.list
	}
	return &m.plist
}

// itemHeight is how many lines one row of the list takes.
func (m Model) itemHeight() int {
	switch {
	case m.dialog == dialogSessions, m.dialog == dialogLogs, m.dialog == dialogLink && m.link.oneLine():
		return 1 // a host is one line, a session one line of counts, a log line one line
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
// and cannot see is worse than no context at all.
func (m *Model) place(top, height int) {
	m.body.SetYOffset(rowUp(max(top-startContext*height, top+height-m.body.Height(), 0), height))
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
