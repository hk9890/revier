package tui

import (
	"log/slog"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
)

// The start dialog: the first screen after a full shutdown, while the state
// records one. It offers the session the shutdown saved,
// the sessions screen, the surface as it is, or not now: the surface closes,
// and its next start offers the same again. It is a screen like the
// others, not a second surface. It is also the first screen after an end with
// no shutdown that lost something, offering what the surface last saw.

// resumeScreen is the start dialog: when revier was shut down, and the
// session to offer, which is zero when none is saved. unclean is the dialog
// after an end with no shutdown, and at is then when what was last seen last
// changed. setAside is such a dialog built from the end that Not now set
// aside, which goes when that record ends.
type resumeScreen struct {
	at       time.Time
	session  session.Session
	row      int
	unclean  bool
	setAside bool
}

// said is what a choice's log line adds after an end with no shutdown:
// unclean true. Each choice on the start dialog writes one line:
// "start dialog: restore", with the id of the session it restores,
// "start dialog: pick another session", "start dialog: start fresh" or
// "start dialog: not now".
func (r resumeScreen) said() []any {
	if r.unclean {
		return []any{"unclean", true}
	}
	return nil
}

// resumeRow is one choice of the dialog.
type resumeRow struct {
	label string
	run   func(Model) (tea.Model, tea.Cmd)
}

// openResume puts the dialog up over the surface for the shutdown on record.
// The session it names comes first, whatever its reason: it is what that
// shutdown closed. One deleted since gives way to the newest save of the
// whole set. A shutdown that saved none offers none.
func (m *Model) openResume(sd state.ShutDown) {
	var s session.Session
	if sd.Session != "" {
		var err error
		if s, err = session.Load(m.stateRoot, sd.Session); err != nil {
			s, _ = session.Load(m.stateRoot, "")
		}
	}
	m.resume = resumeScreen{at: sd.At, session: s}
	m.dialog = dialogResume
}

// resumeRows are the dialog's choices. With no session saved there is
// nothing to restore, and the row is left out.
func (m Model) resumeRows() []resumeRow {
	var rows []resumeRow
	if m.resume.session.ID != "" {
		rows = append(rows, resumeRow{"Restore this session", Model.resumeRestore})
	}
	return append(rows,
		resumeRow{"Pick another session", Model.resumePick},
		resumeRow{"Start fresh", Model.startFresh},
		resumeRow{"Not now", Model.notNow})
}

// setAside is the dialog for the end with no shutdown that Not now set
// aside. A session deleted since leaves nothing to restore.
func (m Model) setAside(u state.Unclean) resumeScreen {
	r := resumeScreen{at: u.At, unclean: true, setAside: true}
	if u.Session != "" {
		if s, err := session.Load(m.stateRoot, u.Session); err == nil {
			r.session = s
		}
	}
	return r
}

// ended reports a dialog built from an end set aside whose record has
// ended: something opened, a restore or a save was made, or another surface
// chose.
func (r resumeScreen) ended(st *state.State) bool {
	return r.setAside && (st.Unclean == nil || !st.Unclean.At.Equal(r.at))
}

// resumeKey is every press on the dialog. Esc is Not now.
func (m Model) resumeKey(msg keyPress) (tea.Model, tea.Cmd) {
	m.err = nil
	r := &m.resume
	rows := m.resumeRows()
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Back):
		return m.notNow()
	case key.Matches(msg, m.keys.Up):
		r.row = max(r.row-1, 0)
	case key.Matches(msg, m.keys.Down):
		r.row = min(r.row+1, len(rows)-1)
	case key.Matches(msg, m.keys.Enter):
		return rows[r.row].run(m)
	}
	return m, nil
}

// resumeRestore restores the session the dialog offers, on the sessions
// screen, which shows the walk as it goes. The restore ends the shutdown on
// record as it starts.
func (m Model) resumeRestore() (tea.Model, tea.Cmd) {
	slog.Info("start dialog: restore", append([]any{"id", m.resume.session.ID}, m.resume.said()...)...)
	m.dialog = dialogSessions
	if m.err = m.sessions.open(m.stateRoot, *m.theme, m.resume.session.ID); m.err != nil {
		return m, nil
	}
	var cmd tea.Cmd
	cmd, m.err = m.sessions.restore(m.surface())
	return m, cmd
}

// resumePick is the sessions screen, with the cursor on the session the
// dialog offered. The shutdown stays on record until something opens.
func (m Model) resumePick() (tea.Model, tea.Cmd) {
	slog.Info("start dialog: pick another session", m.resume.said()...)
	m.dialog = dialogSessions
	m.err = m.sessions.open(m.stateRoot, *m.theme, m.resume.session.ID)
	return m, nil
}

// startFresh is the surface as it is. It ends the shutdown on record, when
// one is, and the pause, whose agents no restore brings back; it deletes no
// session.
func (m Model) startFresh() (tea.Model, tea.Cmd) {
	slog.Info("start dialog: start fresh", m.resume.said()...)
	app.ClearShutDown(m.core)
	m.core.CancelPause()
	m.paused = false
	m.dialog = dialogNone
	return m, nil
}

// resumeTitle is the line over the rule: when revier was shut down, or when
// what was last seen of an end with no shutdown last changed. What the
// session holds is the pane's, which wraps; this line is one line in the
// list's column.
func (m Model) resumeTitle() string {
	r := m.resume
	at := r.at.Local()
	when := at.Format("15:04")
	if now := m.now().Local(); at.YearDay() != now.YearDay() || at.Year() != now.Year() {
		when = at.Format("2006-01-02 15:04")
	}
	long, short := "revier was shut down at "+when+".", "Shut down at "+when
	if r.unclean {
		long, short = "revier ended without a shutdown; last changed "+when+".", "Ended without shutdown · "+when
	}
	// A narrow list cuts the line's end, which is the time: the short form
	// keeps it.
	if lipgloss.Width(long) > m.listWidth()-1 {
		return short
	}
	return long
}

// resumeScreenRows is the dialog's choices, in the list's place.
func (m Model) resumeScreenRows() string {
	var labels []string
	for _, r := range m.resumeRows() {
		labels = append(labels, r.label)
	}
	return choiceRows(*m.theme, labels, m.resume.row, m.listWidth())
}

// resumeDetail is the pane: the session the dialog offers, and what each
// choice does.
func (m Model) resumeDetail() string {
	th, s := *m.theme, m.resume.session
	w := m.paneCols() - paneChrome
	var b strings.Builder
	say := func(style lipgloss.Style, text string) {
		b.WriteString(hang("", text, w, style) + "\n")
	}
	// The session offered is the pane's title, as on the sessions screen;
	// when and how revier ended is the title line's.
	title := "Shut down"
	switch {
	case s.Name != "":
		title = s.Name
	case s.ID != "":
		title = s.ID
	case m.resume.unclean:
		title = "Ended"
	}
	b.WriteString(th.Header.Render(ellipsis(title, w)) + "\n")
	if s.ID != "" {
		// Label rows, as the sessions screen's pane writes them: in one
		// sentence the counts wrapped and left a word alone on a line.
		for _, row := range [][2]string{{"ID", s.ID}, {"Holds", sessionCounts(s)}} {
			b.WriteString(hang(th.Label.Render(pad(row[0], detailLabelWidth)), row[1], w, th.Path) + "\n")
		}
		if m.resume.unclean {
			say(th.Meta, "\nIt holds what revier last saw open, and some of that is not open now.")
		}
		say(th.Meta, "\nRestore opens what it recorded, and shows each step as it goes.")
	} else {
		say(th.Path, "No session was saved.")
	}
	say(th.Meta, "Pick another session lists every saved session.")
	say(th.Meta, "Start fresh opens nothing, deletes no session and ends a pause, so no agent is asked to continue.")
	closes, again := "quits", "start"
	if m.popup {
		closes, again = "hides the popup", "raise"
	}
	say(th.Meta, "Not now "+closes+" and changes nothing: the next "+again+" shows this dialog again. Esc does the same.")
	return b.String()
}

// notNow closes the surface and changes nothing: the popup hides, and any
// other surface quits. The shutdown on record and the pause stay, so the
// next start, or the next raise, offers the dialog again. An end with no
// shutdown is set aside in the state, since its offer took what was last
// seen off the disk.
func (m Model) notNow() (tea.Model, tea.Cmd) {
	slog.Info("start dialog: not now", m.resume.said()...)
	if r := m.resume; r.unclean {
		app.SetUncleanAside(m.core, r.at, r.session.ID)
	}
	m.dialog = dialogNone
	return m, m.leave()
}
