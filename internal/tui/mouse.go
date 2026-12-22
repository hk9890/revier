package tui

import (
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/pkg/revier"
)

// doubleClick is how close two clicks on one row are to count as a double
// click. The desktop's own is between 400 and 500 ms.
const doubleClick = 400 * time.Millisecond

// click is the last press of the left button: the row it landed on, what that
// row showed, and when, so the next press can tell a double click from a
// second choice. A double click needs the same place and the same row in it:
// a refresh between the two presses can sort another project or agent into
// that place, or the one clicked into another place.
type click struct {
	index int
	row   any
	at    time.Time
}

// clicked is what a list row shows: the agent and the project of an agent's
// row, because an agent that two projects hold is a row under each, and the
// name every other row filters on.
func clicked(it list.Item) any {
	if a, ok := it.(agentItem); ok {
		return a.key()
	}
	return it.FilterValue()
}

// mouse is the wheel, the pointer and the left button. The wheel over the
// detail pane scrolls the pane, the one place with more to read than the
// screen holds; anywhere else it moves the selection, one row a notch, the
// way the arrow keys do.
//
// A row of the list or of the pane is chosen with one click and opened with a
// second, as a row of a file manager is: choosing it costs nothing and opening
// it opens a window. The project's name over the pane, its tags row, the
// footer's error, a button on the bar and one of the agent list's pane are
// not rows but things to do, and one click does them, on release, so a drag
// that begins on one runs nothing.
//
// Whatever the pointer is over is lit, so each of them says it can be clicked
// before it is, until a key is pressed (Update). A drag selects text instead
// (selection.go).
func (m Model) mouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	// A delete or a remove waiting for its answer holds the screen still:
	// the question names one project or machine, and a wheel moving the
	// highlight to another would leave the user answering about a row they
	// are no longer looking at. A second click would be Enter, the answer.
	if m.confirm != "" || m.dialog == dialogLink && m.link.removing != "" {
		return m, nil
	}
	mouse := msg.Mouse()
	m.cell = &pointerCell{x: mouse.X, y: mouse.Y}
	m.over = m.hoverAt(mouse.X, mouse.Y)
	if m.press != nil {
		next, done := m.held(msg)
		if done {
			return next, nil
		}
		m = next
	}
	switch msg.(type) {
	case tea.MouseReleaseMsg:
		return m.release()
	case tea.MouseMotionMsg:
		return m, nil
	}
	// A press or a turn of the wheel is the user's: the agent list's cursor
	// is theirs from here (switchList).
	m.copied, m.said, m.closeNote, m.agents.top = 0, "", heldNote{}, false
	if mouse.Button == tea.MouseLeft {
		m.press = &press{at: *m.cell, over: m.over}
		if m.over.kind == hoverCopy {
			m.press.copy = m.copyAt[m.over.index].text
		}
	}
	// The help screen, a log line read in full and the pause and shutdown
	// confirms, their plan under the choices on a terminal with no pane, have
	// more lines than a short terminal holds, and no list rows: the wheel
	// scrolls them, and a click does nothing there. So does a step of the new-project
	// screen with no rows. The filter screen's clicks choose a value, open a
	// key or press a button (clickAction).
	// The config screen's wheel scrolls its body past the cursor, which
	// stays: the problems over its first row are read so on a short
	// terminal. The next key or click brings the cursor's row back.
	if m.dialog == dialogConfig && (mouse.Button == tea.MouseWheelUp || mouse.Button == tea.MouseWheelDown) {
		m.config.reading = true
		if mouse.Button == tea.MouseWheelUp {
			m.body.ScrollUp(1)
		} else {
			m.body.ScrollDown(1)
		}
		return m, nil
	}
	// The filter screen's wheel scrolls its values, and its keys stay.
	if m.dialog == dialogFilter {
		rows := len(m.fscreen.rows(m.tagEntries()))
		switch mouse.Button {
		case tea.MouseWheelUp:
			m.fscreen.scroll(-1, rows)
		case tea.MouseWheelDown:
			m.fscreen.scroll(1, rows)
		}
		return m, nil
	}
	if m.dialog == dialogHelp || m.dialog == dialogPause || m.dialog == dialogShutdown || m.dialog == dialogLogs && m.logs.reading || m.dialog == dialogNew && !m.create.choosing() {
		if m.dialog == dialogShutdown {
			m.shut.reading = true
		}
		switch mouse.Button {
		case tea.MouseWheelUp:
			m.body.ScrollUp(1)
		case tea.MouseWheelDown:
			m.body.ScrollDown(1)
		}
		return m, nil
	}
	if !m.hasRows() {
		return m, nil
	}
	if mouse.Button == tea.MouseLeft && m.over.kind != hoverRow && m.over.kind != hoverNone {
		return m, nil
	}
	if m.overPane(mouse.X) {
		// The wheel over a pane that mirrors an agent scrolls the mirror
		// through the panel's scrollback, and what stands over it stays. A
		// pane too short for the mirror scrolls as a whole, and so does one
		// with the mirror beside the facts while the pointer is on the facts.
		if _, a, ok := m.mirroring(); ok && m.overMirror(mouse.X) {
			switch mouse.Button {
			case tea.MouseWheelUp:
				return m, m.mirror.scroll(m.core, a, mirrorNotch)
			case tea.MouseWheelDown:
				return m, m.mirror.scroll(m.core, a, -mirrorNotch)
			}
			return m, nil
		}
		m.detail, _ = m.detail.Update(msg)
		return m, nil
	}
	switch mouse.Button {
	case tea.MouseWheelUp:
		if m.scrolled() {
			m.body.ScrollUp(1)
		} else {
			m.bodyList().CursorUp()
		}
	case tea.MouseWheelDown:
		if m.scrolled() {
			m.body.ScrollDown(1)
		} else {
			m.bodyList().CursorDown()
		}
	case tea.MouseLeft:
		index, ok := m.rowAt(mouse.X, mouse.Y)
		if !ok {
			return m, nil
		}
		m.err = nil
		if m.dialog == dialogNone {
			m.toList()
		}
		m.bodyList().Select(index)
		// A log line opens at one click: it runs nothing.
		if m.dialog == dialogLogs {
			m.logs.reading = true
			m.body.SetYOffset(0)
			return m, nil
		}
		last := m.last
		m.last = click{index: index, row: clicked(m.bodyList().SelectedItem()), at: m.now()}
		if last.index == index && last.row == m.last.row && m.last.at.Sub(last.at) < doubleClick {
			m.last = click{}
			// A second click on a screen's row is its Enter.
			if m.dialog != dialogNone {
				return m.key(pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
			}
			return m.enter()
		}
	}
	return m, nil
}

// clickAction runs the button or pane target a click was released on, when
// it is still the one the press landed on: a survey between the two can move
// another target under the pointer. The footer's error opens the logs screen
// from any screen, one with no rows too.
func (m Model) clickAction(p press) (tea.Model, tea.Cmd) {
	if m.over != p.over {
		return m, nil
	}
	switch m.over.kind {
	case hoverFooter:
		return m.openLogs()
	case hoverTagRow, hoverTagKey, hoverFilterButton:
		return m.clickFilter(m.over)
	case hoverSetting:
		return m.clickSetting(m.over.index)
	}
	if !m.hasRows() {
		return m, nil
	}
	switch m.over.kind {
	case hoverBar:
		m.err = nil
		cells := m.barCells()
		if m.over.index >= len(cells) {
			return m, nil
		}
		// A button of a later page of the bar runs from it, and the bar it
		// leaves behind is the first again.
		action := cells[m.over.index].action
		if action.label != burgerLabel {
			m.barTurn = 0
		}
		return action.run(m)
	// A pane row is a project row's equal: one click puts the cursor on it,
	// and a second runs it as Enter does.
	case hoverTarget:
		m.err = nil
		m = m.focusOn(focusTargets)
		m.tcursor = m.over.index
		if !m.twice() {
			return m, nil
		}
		if next, refused := m.cloneRefused(); refused {
			return next, nil
		}
		return opened(m, m.goRow(m.over.index))
	case hoverAgent:
		m.err = nil
		m = m.focusOn(focusAgents)
		m.pickAgent(m.over.index)
		if !m.twice() {
			return m, nil
		}
		return opened(m, m.goAgentRow(m.over.index))
	case hoverField:
		return m.focusOn(focus(m.over.index)), nil
	case hoverName:
		return m.openProject()
	case hoverAction:
		return m.key(pressedKey(agentButtons[m.over.index].press))
	case hoverCopy:
		// A refresh between the press and the release can put another
		// agent, or another value, under the same button: copy only what
		// was pressed.
		if m.copyAt[m.over.index].text != p.copy {
			return m, nil
		}
		m.copied = len([]rune(p.copy))
		return m, copyText(p.copy)
	case hoverFilter:
		return m.openFilter()
	case hoverTags:
		m.tagsOpen = !m.tagsOpen
		return m, nil
	}
	return m, nil
}

// clickSetting puts the cursor of the config or the project screen on a
// row, and a second click on the same row runs it as Enter does.
func (m Model) clickSetting(row int) (tea.Model, tea.Cmd) {
	m.err = nil
	if m.dialog == dialogConfig {
		m.config.row, m.config.reading = row, false
	} else {
		m.proj.row = row
	}
	last := m.last
	m.last = click{index: row, row: m.dialog, at: m.now()}
	if last.index != row || last.row != m.last.row || m.last.at.Sub(last.at) >= doubleClick {
		return m, nil
	}
	m.last = click{}
	return m.key(pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
}

// settingAt is the row of the config or the project screen drawn on a body
// line, if one is and it takes a click.
func (m Model) settingAt(line int) (int, bool) {
	if m.dialog == dialogConfig {
		return m.config.rowAt(line)
	}
	return m.proj.rowAt(line)
}

// hoveredSetting is the row of the config or the project screen under the
// pointer, -1 for none.
func (m Model) hoveredSetting() int {
	if m.over.kind != hoverSetting {
		return -1
	}
	return m.over.index
}

// paneClick is the last click on a pane row, for telling a double click: the
// row and what it showed, as click holds them for a list row.
type paneClick struct {
	over hovered
	row  any
	at   time.Time
}

// paneRow is what the pane row under the pointer shows: the agent, the
// instance attached by hand, or the target.
func (m Model) paneRow() any {
	if m.over.kind == hoverAgent {
		return keyOf(m.agentRows()[m.over.index].agent)
	}
	row := m.targetRows()[m.over.index]
	if !row.attached.IsZero() {
		return revier.TargetRef{Host: row.attached.Host, ID: row.attached.ID}
	}
	return row.target.Name
}

// twice records a click on the pane row under the pointer and reports whether
// it is the second of a double click on that row.
func (m *Model) twice() bool {
	last := m.pclick
	m.pclick = paneClick{over: m.over, row: m.paneRow(), at: m.now()}
	if last.over != m.pclick.over || last.row != m.pclick.row || m.pclick.at.Sub(last.at) >= doubleClick {
		return false
	}
	m.pclick = paneClick{}
	return true
}

// rowAt is the list row under a terminal cell, if a row is there: the cell is
// inside the list, and not on the header, the footer or the space below the
// last row.
func (m Model) rowAt(x, y int) (int, bool) {
	if !m.hasRows() {
		return 0, false
	}
	_, mc := m.margins()
	if x < mc || x >= mc+m.listWidth() {
		return 0, false
	}
	line, ok := m.bodyLine(y)
	if !ok {
		return 0, false
	}
	index := (line + m.body.YOffset()) / m.itemHeight()
	if index >= len(m.bodyList().VisibleItems()) {
		return 0, false
	}
	return index, true
}

// bodyLine is the line of the body a terminal row is on: below the action
// bar, the line under it, the query line and the rule, and above the footer.
func (m Model) bodyLine(y int) (int, bool) {
	mr, _ := m.margins()
	top := mr + chromeHeight - 1
	_, h := m.inner()
	if y < top || y >= top+h {
		return 0, false
	}
	return y - top, true
}

// overMirror reports whether a column of the pane is the mirror's: every one
// where the mirror stands under the facts, and those right of the facts where
// it stands beside them.
func (m Model) overMirror(x int) bool {
	if !m.besideFacts() {
		return true
	}
	_, mc := m.margins()
	return x >= mc+m.listWidth()+paneChrome+maxFactsWidth
}

// overPane reports whether a column is inside the detail pane: right of the
// margin and the list.
func (m Model) overPane(x int) bool {
	if m.paneCols() == 0 {
		return false
	}
	_, mc := m.margins()
	return x >= mc+m.listWidth()
}
