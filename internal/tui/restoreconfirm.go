package tui

import (
	"fmt"
	"log/slog"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/theme"
)

// The restore confirm stands before a restore while a workspace is open here, or
// can be, as the runtime did not answer: Enter on a session, a double click on one,
// and the start dialog's "Restore this session" ask first then, and restore at
// once while none is. A restore closes nothing, so the confirm says so,
// and the pane shows the restore plan of the sessions screen.

// restoreConfirm is the confirm while it is up: the cursor, and the screen it
// was opened from, which Cancel and Esc go back to. The session is the one
// under the sessions screen's cursor, read there and not copied: a save that
// lands under the confirm moves it.
type restoreConfirm struct {
	choiceView
	row      int
	choices  choiceList
	back     screen
	sessions *sessionsScreen
}

// restoreCancelRow is the confirm's second row, Cancel.
const restoreCancelRow = 1

// restoreHere restores the session under the sessions screen's cursor at
// once when the last survey of this machine found no workspace open, and else
// asks first. What is open is not known before the first survey, nor
// while the runtime does not answer, so it asks then too.
func (m Model) restoreHere(back screen) (tea.Model, tea.Cmd) {
	if _, ok := m.sessions.list.SelectedItem().(sessionItem); !ok {
		return m, nil
	}
	if open, unknown := openNow(m.core, m.report); m.surveyed && open+unknown == 0 {
		return m.runRestore(back)
	}
	m.err = nil
	*m.restoreAsk = restoreConfirm{back: back, sessions: m.sessions}
	m.screen = m.restoreAsk
	m.body.SetYOffset(0)
	return m, nil
}

// runRestore is the restore of the session under the sessions screen's
// cursor, on that screen, which shows the walk as it goes. from is the screen
// the restore was asked from. Under the walk stands the project list with no
// query, from its start: an agent list that a pick opens meanwhile stays.
func (m Model) runRestore(from screen) (tea.Model, tea.Cmd) {
	if from == m.resume {
		// One "start dialog: restore" as a restore the start dialog asked
		// for starts, after the restore confirm when one stood before it,
		// with id, the session it restores, and unclean (resumeScreen.said).
		slog.Info("start dialog: restore", append([]any{"id", m.resume.session.ID}, m.resume.said()...)...)
	}
	m.screen = m.sessions
	var cmd tea.Cmd
	cmd, m.err = m.sessions.restore(m.surface())
	if cmd != nil {
		m.agents.shown, m.agents.keep = false, nil
		m.toList()
		m.endSearch()
	}
	return m, cmd
}

// openNow counts the projects with a workspace or another target of the runtime
// open at the last survey, and those of which the runtime could not tell. A
// window is none of either: no restore opens or closes one (decisions/0214).
func openNow(c *core.Core, r core.Report) (open, unknown int) {
	for _, v := range r.Views {
		switch {
		case c.RuntimeHolds(v):
			open++
		case c.RuntimeUnsaid(v):
			unknown++
		}
	}
	return open, unknown
}

// restores is the restore the confirm asks before. from is the screen it was
// asked from.
type restores struct{ from screen }

func (r restores) apply(m *Model) tea.Cmd { return m.becomes(m.runRestore(r.from)) }

// key is every press on the confirm.
func (r *restoreConfirm) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	var res outcome
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back):
		res.then = goes{to: r.back}
	case key.Matches(msg, sf.keys.Up):
		r.row, r.choiceView = max(r.row-1, 0), choiceView{}
	case key.Matches(msg, sf.keys.Down):
		r.row, r.choiceView = min(r.row+1, restoreCancelRow), choiceView{}
	case key.Matches(msg, sf.keys.Enter):
		if !choiceShown(r.text(sf), sf.offset, r.row, sf.room) {
			r.choiceView = choiceView{}
			return res, nil
		}
		res.then = restores{from: r.back}
		if r.row == restoreCancelRow {
			res.then = goes{to: r.back}
		}
	default:
		r.reading = true
		res.scroll, _ = sf.keys.move(msg, func(int) int { return sf.page })
	}
	return res, nil
}

// shape is a text with the sessions screen's pane, which holds the restore
// plan of the session.
func (r *restoreConfirm) shape() shape {
	return shape{pane: r.sessions.detail, at: r.choices.at}
}

func (r *restoreConfirm) header(sf surface) header {
	return header{title: "Restore", subtitle: " " + sf.theme.Meta.Render(r.question(sf))}
}

// question names the session, and says what is open now.
func (r *restoreConfirm) question(sf surface) string {
	name, rest := r.name(sf)
	return restoreAsks + name + rest
}

const restoreAsks = "Restore "

// name is the session's name as the question has it, and what the question says
// after it. A name too long for the line is cut: what is open is why the confirm
// asks, and the pane, or the body where there is none, has the name whole.
func (r *restoreConfirm) name(sf surface) (name, rest string) {
	rest = "?" + r.openNow(sf)
	// The line has a space at its start, and ends a column short of the pane.
	room := sf.list - 2 - lipgloss.Width(restoreAsks+rest)
	return ellipsis(sessionTitle(r.session()), max(room, minTitleName)), rest
}

// session is the one under the sessions screen's cursor.
func (r *restoreConfirm) session() session.Session {
	it, _ := r.sessions.list.SelectedItem().(sessionItem)
	return it.session
}

// openNow is how many projects are open now, as far as the last survey could
// tell, and empty before the first one and once none is.
func (r *restoreConfirm) openNow(sf surface) string {
	open, unknown := openNow(sf.core, sf.report)
	if !sf.settled.Surveyed || open+unknown == 0 {
		return ""
	}
	if open == 0 {
		return " What is open now is unknown."
	}
	are := " are"
	if open == 1 {
		are = " is"
	}
	said := " " + core.Count(open, "project") + are + " open now"
	if unknown > 0 {
		said += fmt.Sprintf(", %d unknown", unknown)
	}
	return said + "."
}

// body is the choices, that nothing closes, and the session's name where the
// question cut it and no pane has it. The name comes last: a short terminal cuts
// it first, and scrolls to it. Until the reader scrolls, the cursor's row is in
// view.
func (r *restoreConfirm) body(sf surface) bodyText {
	text := r.text(sf)
	return bodyText{text: text, offset: r.offset(sf, text, r.row), more: true}
}

// text is the whole of the body.
func (r *restoreConfirm) text(sf surface) string {
	th, w := sf.theme, sf.list
	text := r.choices.draw(sf, "", []string{"Restore", "Cancel"}, r.row, -1) + "\n\n" +
		sayIn(th.Meta, "Nothing closes: the projects open now that the session does not hold stay open.", w)
	if name, _ := r.name(sf); sf.pane <= 0 && name != sessionTitle(r.session()) {
		text += "\n\n" + sessionTitleIn(th, r.session(), w)
	}
	return text
}

// sessionTitleIn is the session's title whole on the lines of a body, a name in
// the style of names and an ID in its own.
func sessionTitleIn(th theme.Theme, s session.Session, w int) string {
	if s.Name == "" {
		return sayIn(th.Path, sessionTitle(s), w)
	}
	return sayIn(th.ProjectName, sessionTitle(s), w)
}

// mouse is a click on a choice, which puts the cursor on it, and the second one
// of a double click, which is Enter.
func (r *restoreConfirm) mouse(sf surface, p pointing) (outcome, tea.Cmd) {
	if p.over.kind != hoverChoice {
		r.reading = true
		return outcome{err: sf.err, scroll: p.wheel}, nil
	}
	r.choiceView = heldChoice
	r.row = p.over.index
	if !p.twice {
		return outcome{err: sf.err}, nil
	}
	return r.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
}

// help is the confirm's footer.
func (r *restoreConfirm) help(sf surface) []key.Binding {
	enter := "restore"
	if r.row == restoreCancelRow {
		enter = "back"
	}
	keys := []key.Binding{helpKey("↑↓", "choose"), helpKey("enter", enter), helpKey("esc", "back")}
	if sf.scrolls {
		keys = append(keys, helpKey("pgup/pgdown", "scroll"))
	}
	return append(keys, sf.keys.Quit)
}
