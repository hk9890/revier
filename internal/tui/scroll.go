package tui

import (
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/viewport"
)

// The list component pages: its cursor walks to the bottom of a page and the
// next press replaces every row on the screen. With ninety projects reached by
// a held-down arrow key that is the normal way through the list, so the rows
// flicker through unrelated names on the way to a neighbour.
//
// The list keeps what it is good at - the filter, which item is
// selected - and is given room for every row it holds, so it renders one page.
// A viewport clips that page to the screen and scrolls it by one line at a
// time.
//
// The cost is that the delegate renders every visible item on every frame
// rather than one screen of them: ninety projects is a hundred and eighty
// lines, which is a rounding error next to the survey that produced them.
func (m *Model) syncBody() {
	// The new-project and config screens have no list rows: the body is
	// their own text.
	switch m.dialog {
	case dialogNew:
		// It has no pane beside it, so it is wider than the list it
		// stands over.
		m.body.SetWidth(m.listWidth())
		text, at := m.create.screen(m.surface())
		m.body.SetContent(text)
		m.body.SetYOffset(0)
		m.follow(at, 1)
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
		m.body.SetContent(m.shutdownScreen())
		m.body.SetYOffset(0)
		return
	case dialogResume:
		m.body.SetContent(m.resumeScreenRows())
		m.body.SetYOffset(0)
		return
	case dialogConfig:
		m.body.SetWidth(m.listWidth())
		text, at := m.config.screen(m.surface())
		m.body.SetContent(text)
		m.follow(at, 1)
		return
	case dialogProject:
		m.body.SetWidth(m.listWidth())
		text, at := m.proj.screen(m.surface())
		m.body.SetContent(text)
		m.follow(at, 1)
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
		m.body.SetYOffset(0)
		return
	}
	l.SetSize(m.listWidth(), n*itemHeight)
	if l == &m.plist && m.onlyAssistant() {
		m.body.SetContent(l.View() + "\n\n" + m.noProjects())
	} else {
		m.body.SetContent(l.View())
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
	m.follow(l.Index()*itemHeight, itemHeight)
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
	case m.dialog == dialogNone && m.agents.shown:
		return agentDelegate{}.Height()
	case m.dialog == dialogLink:
		return projectDelegate{theme: *m.theme}.measured(m.link.remote).Height()
	}
	return projectDelegate{theme: *m.theme}.measured(m.plist).Height()
}

// follow keeps the selected row on the screen, scrolling by the least that
// does it. Centring instead would move the whole list under a cursor that only
// stepped one row.
func (m *Model) follow(top, height int) {
	bottom := top + height
	switch {
	case top < m.body.YOffset():
		m.body.SetYOffset(top)
	case bottom > m.body.YOffset()+m.body.Height():
		m.body.SetYOffset(bottom - m.body.Height())
	}
}

// startContext is how many rows above the one the surface opens on it keeps
// in view.
const startContext = 10

// place positions the list around the row the surface opens on, which follow
// cannot do: the least scroll that reaches a row far down the list leaves it
// alone on the last line. The row keeps startContext rows above it, fewer
// when the list is shorter than that or the screen has no room for them - and
// then the row is the last one in view, because a row the user was taken to
// and cannot see is worse than no context at all.
func (m *Model) place(top, height int) {
	m.body.SetYOffset(max(top-startContext*height, top+height-m.body.Height(), 0))
}

func newBody() viewport.Model { return viewport.New() }

// listWidth is the room the list has once the detail pane has taken its
// share: none, while the pane stands in the list's place.
func (m Model) listWidth() int {
	w, _ := m.inner()
	return w - m.paneCols()
}
