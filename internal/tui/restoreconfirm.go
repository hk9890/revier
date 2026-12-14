package tui

import (
	"log/slog"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
)

// The restore confirm stands before a restore while anything is open here:
// Enter on a session, a double click on one, and the start dialog's "Restore
// this session" ask first then, and restore at once while nothing is open. A
// restore closes nothing, so the confirm says so, and the pane shows the
// restore plan of the sessions screen.

// restoreConfirm is the confirm while it is up: the cursor, and the screen it
// was opened from, which Cancel and Esc go back to. The session is the one
// under the sessions screen's cursor.
type restoreConfirm struct {
	row  int
	back dialog
}

// restoreCancelRow is the confirm's second row, Cancel.
const restoreCancelRow = 1

// restoreHere restores the session under the sessions screen's cursor at
// once when the last survey of this machine found nothing open, and else
// asks first. Before the first survey what is open is not known, so it asks.
func (m Model) restoreHere(back dialog) (tea.Model, tea.Cmd) {
	if _, ok := m.sessions.list.SelectedItem().(sessionItem); !ok {
		return m, nil
	}
	if m.surveyed && m.openNow() == 0 {
		return m.runRestore(back)
	}
	m.err = nil
	m.restoreAsk = restoreConfirm{back: back}
	m.dialog = dialogRestore
	return m, nil
}

// runRestore is the restore of the session under the sessions screen's
// cursor, on that screen, which shows the walk as it goes. from is the screen
// the restore was asked from.
func (m Model) runRestore(from dialog) (tea.Model, tea.Cmd) {
	if from == dialogResume {
		// One "start dialog: restore" as a restore the start dialog asked
		// for starts, after the restore confirm when one stood before it,
		// with id, the session it restores, and unclean (resumeScreen.said).
		slog.Info("start dialog: restore", append([]any{"id", m.resume.session.ID}, m.resume.said()...)...)
	}
	m.dialog = dialogSessions
	var cmd tea.Cmd
	cmd, m.err = m.sessions.restore(m.surface())
	return m, cmd
}

// openNow counts the projects of this machine with anything open at the last
// survey.
func (m Model) openNow() int {
	n := 0
	for _, v := range m.local.Views {
		if v.Project.Remote == nil && heldHere(m.attached, v) {
			n++
		}
	}
	return n
}

// restoreKey is every press on the confirm.
func (m Model) restoreKey(msg keyPress) (tea.Model, tea.Cmd) {
	r := &m.restoreAsk
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Back):
		m.dialog = r.back
	case key.Matches(msg, m.keys.Up):
		r.row = max(r.row-1, 0)
	case key.Matches(msg, m.keys.Down):
		r.row = min(r.row+1, restoreCancelRow)
	case key.Matches(msg, m.keys.Enter):
		if r.row == restoreCancelRow {
			m.dialog = r.back
			return m, nil
		}
		return m.runRestore(r.back)
	}
	return m, nil
}

// restoreQuestion is the subtitle: the session, and how many projects are
// open now.
func (m Model) restoreQuestion() string {
	it, _ := m.sessions.list.SelectedItem().(sessionItem)
	name := it.session.ID
	if it.session.Name != "" {
		name = it.session.Name
	}
	q := "Restore " + name + "?"
	if !m.surveyed {
		return q
	}
	are := " are"
	if m.openNow() == 1 {
		are = " is"
	}
	return q + " " + core.Count(m.openNow(), "project") + are + " open now."
}

// restoreScreenRows is the body: the choices, and that nothing closes.
func (m Model) restoreScreenRows() string {
	th, w := *m.theme, m.listWidth()
	return choiceRows(th, []string{"Restore", "Cancel"}, m.restoreAsk.row, w) + "\n\n" +
		sayIn(th.Meta, "Nothing closes: the projects open now that the session does not hold stay open.", w)
}

// restoreDetail is the pane: the sessions screen's, with the restore plan of
// the session.
func (m Model) restoreDetail() string {
	return m.sessions.detail(m.surface())
}

// restoreHelp is the confirm's footer.
func (m Model) restoreHelp() []key.Binding {
	enter := "restore"
	if m.restoreAsk.row == restoreCancelRow {
		enter = "back"
	}
	return []key.Binding{helpKey("↑↓", "choose"), helpKey("enter", enter), helpKey("esc", "back"), m.keys.Quit}
}
