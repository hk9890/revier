package tui

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/core"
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
// changed. setAside is such a dialog whose end is on record, which goes when that
// record ends.
type resumeScreen struct {
	choiceView
	at       time.Time
	session  session.Session
	row      int
	choices  choiceList
	unclean  bool
	setAside bool
}

// said is what a choice's log line adds after an end with no shutdown:
// unclean true. Each choice on the start dialog writes one line:
// "start dialog: restore", with the id of the session it restores, as the
// restore starts (runRestore), so none when the restore confirm is
// cancelled; "start dialog: pick another session"; "start dialog: start
// fresh"; or "start dialog: not now", as the surface closes or hides, so none
// for a press that a running clone holds back (holdsQuit).
func (r *resumeScreen) said() []any {
	if r.unclean {
		return []any{"unclean", true}
	}
	return nil
}

// resumeRow is one choice of the dialog, the footer's word for it, and what it
// asks of the surface.
type resumeRow struct {
	label string
	does  string
	then  effect
}

// openResume puts the dialog up over the surface for the shutdown on record.
// The session it names comes first, whatever its reason: it is what that
// shutdown closed. One deleted since gives way to the newest save of the
// whole set. A shutdown that saved none offers none.
func (m *Model) openResume(sd state.ShutDown, raised bool) {
	var s session.Session
	if sd.Session != "" {
		var err error
		if s, err = session.Load(m.stateRoot, sd.Session); err != nil {
			s, _ = session.Load(m.stateRoot, "")
		}
	}
	m.showResume(resumeScreen{at: sd.At, session: s}, raised)
}

// showResume puts the dialog r up over the surface, at a raise or at a refresh.
// The error of an earlier restore goes: in the dialog's footer it reads as the
// dialog's own. At a refresh, that of a restore which started nothing stays when
// the end that r is for came before it: the restore held the dialog back, and
// nobody has read the reason yet. Another error stays, as a press can fail just
// before a refresh puts the dialog up.
func (m *Model) showResume(r resumeScreen, raised bool) {
	*m.resume, m.screen = r, m.resume
	m.body.SetYOffset(0)
	heldBack := !raised && !m.restoreRan && r.at.Before(m.errAt)
	if sameError(m.err, m.restoreErr) && !heldBack {
		m.err = nil
	}
}

// rows are the dialog's choices. With no session saved there is
// nothing to restore, and the row is left out.
func (r *resumeScreen) rows() []resumeRow {
	var rows []resumeRow
	if r.session.ID != "" {
		rows = append(rows, resumeRow{"Restore this session", "restore", resumeRestore{}})
	}
	return append(rows,
		resumeRow{"Pick another session", "pick", resumePick{}},
		resumeRow{"Start fresh", "start fresh", startFresh{}},
		resumeRow{"Not now", "not now", notNow{}})
}

// setAside is the dialog for the end with no shutdown on record. A session deleted
// since leaves nothing to restore.
func (m Model) setAside(u state.Unclean) resumeScreen {
	r := resumeScreen{at: u.At, unclean: true, setAside: true}
	if u.Session != "" {
		if s, err := session.Load(m.stateRoot, u.Session); err == nil {
			r.session = s
		}
	}
	return r
}

// onRecord puts the end with no shutdown that the dialog offers on record while
// another screen takes the dialog's place: what is opened, saved or shut down since
// ends the offer then, as it ends that of a shutdown.
func (r *resumeScreen) onRecord(c *core.Core) {
	if r.unclean && !r.setAside {
		app.SetUncleanAside(c, r.at, r.session.ID)
		// A state that cannot be written has no record to end with.
		u := c.Ledger.State().Unclean
		r.setAside = u != nil && u.At.Equal(r.at)
	}
}

// ended reports a dialog of an end with no shutdown whose record has
// ended: something opened, a restore or a save was made, or another surface
// chose.
func (r *resumeScreen) ended(st *state.State) bool {
	return r.setAside && (st.Unclean == nil || !st.Unclean.At.Equal(r.at))
}

// key is every press on the dialog. Esc is Not now.
func (r *resumeScreen) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	var res outcome
	rows := r.rows()
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back):
		res.then = notNow{esc: true}
	case key.Matches(msg, sf.keys.Up):
		r.row, r.choiceView = max(r.row-1, 0), choiceView{}
	case key.Matches(msg, sf.keys.Down):
		r.row, r.choiceView = min(r.row+1, len(rows)-1), choiceView{}
	case key.Matches(msg, sf.keys.Enter):
		res.then = rows[r.row].then
	}
	return res, nil
}

// resumeRestore restores the session the dialog offers, on the sessions
// screen, which shows the walk as it goes, after the restore confirm where
// one is due (restoreconfirm.go). The restore ends the shutdown on record, unless the runtime
// cannot be used.
type resumeRestore struct{}

func (resumeRestore) apply(m *Model) tea.Cmd {
	m.sessions.back = m.resume
	m.resume.onRecord(m.core)
	if m.err = m.sessions.open(m.stateRoot, *m.theme, m.resume.session.ID); m.err != nil {
		m.screen = m.sessions
		return nil
	}
	return m.becomes(m.restoreHere(m.resume))
}

// resumePick is the sessions screen, with the cursor on the session the
// dialog offered. The shutdown stays on record until something opens, and Esc
// there comes back to the dialog.
type resumePick struct{}

func (resumePick) apply(m *Model) tea.Cmd {
	slog.Info("start dialog: pick another session", m.resume.said()...)
	m.resume.onRecord(m.core)
	m.screen, m.sessions.back = m.sessions, m.resume
	m.err = m.sessions.open(m.stateRoot, *m.theme, m.resume.session.ID)
	return nil
}

// startFresh is the surface as it is. It ends the shutdown on record, when
// one is; it deletes no session.
type startFresh struct{}

func (startFresh) apply(m *Model) tea.Cmd {
	slog.Info("start dialog: start fresh", m.resume.said()...)
	app.ClearShutDown(m.core)
	m.screen = nil
	return nil
}

// notNow closes the surface and changes nothing: the popup hides, and any
// other surface quits. The shutdown on record stays, so the next start, or
// the next raise, offers the dialog again. An end with no shutdown is set
// aside in the state, since its offer took what was last seen off the disk.
type notNow struct {
	esc bool // by Esc, and not by Enter or a double click on its row
}

func (n notNow) apply(m *Model) tea.Cmd {
	pressed := m.keys.Enter
	if n.esc {
		pressed = m.keys.Back
	}
	// Held back, the dialog stays: on the list an Enter pressed again would open
	// a project.
	if !m.popup && m.holdsQuit(pressed) {
		return nil
	}
	slog.Info("start dialog: not now", m.resume.said()...)
	if r := m.resume; r.unclean {
		app.SetUncleanAside(m.core, r.at, r.session.ID)
	}
	m.screen = nil
	return m.leave()
}

// shape is a text with the session the dialog offers in the pane.
func (r *resumeScreen) shape() shape {
	return shape{pane: r.detail, at: r.choices.at}
}

func (r *resumeScreen) header(sf surface) header {
	title := "Welcome back"
	if r.unclean {
		title = "revier ended unexpectedly"
	}
	return header{title: title, subtitle: " " + sf.theme.Meta.Render(r.when(sf))}
}

// body is the dialog's choices, with the cursor's in view on a short terminal.
// With no pane beside them, what the session holds goes under them.
func (r *resumeScreen) body(sf surface) bodyText {
	var labels []string
	for _, row := range r.rows() {
		labels = append(labels, row.label)
	}
	text := r.choices.draw(sf, "", labels, r.row, -1)
	if sf.pane <= 0 && r.session.ID != "" {
		text = r.withSession(sf, text)
	}
	return bodyText{text: text, offset: r.offset(sf, text, r.row), more: true}
}

// withSession is the choices with the session's title, what it holds and its
// projects under them, as far as the body has lines: a short terminal cuts the
// projects first, and never a choice.
func (r *resumeScreen) withSession(sf surface, choices string) string {
	th, s, w := sf.theme, r.session, sf.list
	head := choices + "\n\n" + sessionTitleIn(th, s, w) + "\n" + sayIn(th.Path, sessionCounts(s), w) + "\n"
	lines := strings.Split(head+sayIn(th.Path, projectNames(s, w-2, max(sf.room-lineCount(head), 1)), w), "\n")
	return strings.Join(lines[:min(len(lines), max(sf.room, lineCount(choices)+1))], "\n")
}

// mouse is a click on a choice, which puts the cursor on it, and the second one
// of a double click, which is Enter.
func (r *resumeScreen) mouse(sf surface, p pointing) (outcome, tea.Cmd) {
	if p.over.kind != hoverChoice {
		return outcome{err: sf.err}, nil
	}
	r.row, r.choiceView = p.over.index, heldChoice
	if !p.twice {
		return outcome{err: sf.err}, nil
	}
	return r.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter}))
}

func (r *resumeScreen) help(sf surface) []key.Binding {
	return []key.Binding{helpKey("↑↓", "choose"), helpKey("enter", r.rows()[r.row].does), helpKey("esc", "not now"), sf.keys.Quit}
}

// when is the line over the rule: when revier was shut down, or when
// what was last seen of an end with no shutdown last changed. What the
// session holds is the pane's, or the body's with no pane, and wraps; this line
// is one line in the list's column.
func (r *resumeScreen) when(sf surface) string {
	at := r.at.Local()
	when := at.Format("15:04")
	if now := sf.now().Local(); at.YearDay() != now.YearDay() || at.Year() != now.Year() {
		when = at.Format("2006-01-02 15:04")
	}
	long, short := "revier was shut down at "+when+".", "Shut down at "+when
	if r.unclean {
		long, short = "What was open last changed at "+when+".", "Ended without shutdown · "+when
	}
	// A narrow list cuts the line's end, which is the time: the short form
	// keeps it.
	if lipgloss.Width(long) > sf.list-1 {
		return short
	}
	return long
}

// detail is the pane: the session the dialog offers, what each choice does,
// and the projects the session holds.
func (r *resumeScreen) detail(sf surface) string {
	th, s, w := sf.theme, r.session, sf.pane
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
	case r.unclean:
		title = "Ended"
	}
	b.WriteString(hang("", title, w, th.Header) + "\n")
	if s.ID != "" {
		// Label rows, as the sessions screen's pane writes them: in one
		// sentence the counts wrapped and left a word alone on a line.
		row := func(label, value string) {
			b.WriteString(hang(th.Label.Render(pad(label, detailLabelWidth)), value, w, th.Path) + "\n")
		}
		if s.Name != "" {
			row("ID", s.ID)
		}
		row("Holds", sessionCounts(s))
		if r.unclean {
			say(th.Meta, "\nIt holds what revier last saw open, and some of that is not open now.")
		}
		say(th.Meta, "\nRestore opens what it recorded, and shows each step as it goes.")
	} else {
		say(th.Path, "No session was saved.")
	}
	say(th.Meta, "Pick another session lists every saved session.")
	say(th.Meta, "Start fresh opens nothing and deletes no session.")
	closes, again := sf.keys.quits(), "start"
	if sf.popup {
		closes, again = "hides the popup", "raise"
	}
	say(th.Meta, "Not now "+closes+" and changes nothing: the next "+again+" shows this dialog again. Esc does the same.")
	projects := heading(th, "Projects", w)
	if fits := sf.rows <= 0 || lineCount(b.String()+projects) < sf.rows; len(s.Projects) > 0 && fits {
		b.WriteString(projects)
		say(th.Path, projectNames(s, w, planRoom(sf, b.String(), "")))
	}
	return b.String()
}

// projectNames is the names of the session's projects in its order, in lines of
// w cells, a name wider than its line cut in its middle. Those that room lines
// do not hold are left out, and the last line ends with their count; room zero is
// no bound.
func projectNames(s session.Session, w, room int) string {
	var names []string
	for _, p := range s.Projects {
		names = append(names, elide(string(p.Name), w-lipgloss.Width(", ")))
	}
	lines := wrapAfter(strings.Join(names, ", "), ", ", w)
	for kept := len(names) - 1; room > 0 && len(lines) > room && kept >= 0; kept-- {
		rest := fmt.Sprintf("… %d more", len(names)-kept)
		lines = wrapAfter(strings.Join(append(names[:kept:kept], rest), ", "), ", ", w)
	}
	return strings.Join(lines, "\n")
}
