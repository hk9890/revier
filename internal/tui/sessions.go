package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The sessions screen: the saved sets of open projects, newest first, as
// `revier session list` prints them. The pane says what restoring the one
// under the cursor would do here now, Enter restores it, after its
// confirm where one is due (restoreconfirm.go), the save button records what is
// open now under an optional name, and the shutdown button opens the shutdown
// confirm of every project (shutdown.go). They go through the core paths
// `revier session save`, `revier session restore` and `revier shutdown` use.

// sessionsBarKey opens the screen from the surface, and on the screen saves.
// A second press is the name step, never a save on its own.
const sessionsBarKey = "alt+s"

// sessionActions are the screen's own buttons.
var sessionActions = []paneButton{
	{label: "save", press: pressOf('s', tea.ModAlt)},
	{label: "pause", press: pressOf('p', tea.ModAlt)},
	{label: "shut down", press: pressOf('q', tea.ModAlt)},
}

// saveWait bounds a save: one survey, and one ask of each agent probe.
const saveWait = 30 * time.Second

// sessionItem is one row of the screen.
type sessionItem struct{ session session.Session }

func (i sessionItem) FilterValue() string { return i.session.ID }

// sessionDelegate draws a row as columns, the id, the name and why the
// session was saved, and what it holds where the row has room. The id is as wide
// as the widest on the screen, since two saves in one second have ids of two
// widths, and so is the name, up to what the others leave it (nameRoom).
// reasonWidth is the widest reason, and holdsWidth the widest count, which a name longer than its room leaves to the
// other rows; both are zero for a session alone on the screen.
// hover is the row the pointer is on, or -1.
type sessionDelegate struct {
	theme       theme.Theme
	hover       int
	idWidth     int
	nameWidth   int
	reasonWidth int
	holdsWidth  int
}

// minSessionName is the fewest cells the name column keeps for a name longer
// than that, whatever the other columns want.
const minSessionName = 10

// nameRoom is the width of the name column in room cells, which hold the name,
// the reason and what the session holds: the widest name, or what the reasons
// and a cell of air at the row's end leave of the room, and the counts too
// where a name still fits beside them.
func (d sessionDelegate) nameRoom(room int) int {
	left := room
	if d.reasonWidth > 0 {
		left -= d.reasonWidth + 1
	}
	if d.holdsWidth > 0 && left-d.holdsWidth-sessionHoldsGap >= minSessionName {
		left -= d.holdsWidth + sessionHoldsGap
	}
	return max(min(d.nameWidth, max(left, minSessionName), room), 0)
}

// sessionHoldsGap parts what a session holds from the text before it and from
// the row's end.
const sessionHoldsGap = 3

// sessionHolds is what a session holds, as its row says it.
func sessionHolds(s session.Session) string {
	return core.Count(len(s.Projects), "project") + " · " + core.Count(s.Agents(), "agent")
}

func (d sessionDelegate) Height() int                         { return 1 }
func (d sessionDelegate) Spacing() int                        { return 0 }
func (d sessionDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }

// Render draws the id, the name, and why the session was saved in a dim
// style. The reason stands in its own column on every row, so a session with
// no name leaves the name column empty and does not read as named after its
// reason.
func (d sessionDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	it, ok := item.(sessionItem)
	if !ok {
		return
	}
	th, s := d.theme, it.session
	sel := index == m.Index()
	style := rowStyle(th, sel, index == d.hover)
	cell := func(text string, width int, st lipgloss.Style) string {
		return style(st).Render(pad(ellipsis(text, width), width+2))
	}
	lead := rowCursor(th, sel, index == d.hover) + cell(s.ID, d.idWidth, th.Path)
	// A list too narrow for the name column cuts the name with a mark, not
	// the row at the list's edge.
	nameWidth := d.nameRoom(m.Width() - lipgloss.Width(lead) - 2)
	row := lead + cell(s.Name, nameWidth, th.ProjectName)
	// With room, the reason follows the name, and what the session holds
	// stands at the row's right end, a column in; a named session's reason
	// gives way first, and stands where the counts have no room anyway. A session with no name has its reason as its one
	// label, so it keeps it.
	holds := sessionHolds(s)
	need := lipgloss.Width(holds) + sessionHoldsGap
	left, reason := m.Width()-lipgloss.Width(row), s.Reason.Text()
	if w := lipgloss.Width(reason); s.Name == "" || w+need <= left || (need > left && w < left) {
		row += style(th.NameDim).Render(ellipsis(reason, left))
	}
	if gap := m.Width() - lipgloss.Width(row) - lipgloss.Width(holds) - 1; gap >= 2 {
		row += style(th.Count).Render(strings.Repeat(" ", gap) + holds)
	}
	_, _ = fmt.Fprint(w, fill(clipTo(row, m.Width()), m.Width(), style))
}

func sessionCounts(s session.Session) string {
	return core.Count(len(s.Projects), "project") + " · " + core.Count(s.Targets(), "target") +
		" · " + core.Count(s.Agents(), "agent")
}

// sessionOutcome is what the last save on the screen came to, for the pane
// of the session it saved. What a restore came to is the footer's: the
// restore ends on the project list.
type sessionOutcome struct {
	id    string
	saved bool
	gaps  core.SessionGaps // what the save could not record
}

// gapRows is the lines of a pane that has room for what a save left out, below
// the session's own.
const gapRows = 14

// savedMsg is a save's answer.
type savedMsg struct {
	stored session.Session
	gaps   core.SessionGaps
	err    error
	silent string // runtimeSilent of the save's survey, for a save that failed
}

// restoredMsg is a restore's answer.
type restoredMsg struct {
	id         string
	name       string               // the session's name, empty for none
	current    revier.ProjectName   // the project the session was left on
	holds      []revier.ProjectName // the projects the session holds, in its order
	restored   core.Restored
	notReached int
	returned   bool // the return home opened or raised current
	back       error
	err        error // why the restore started nothing
}

// opened reports a project the restore opened or found running.
func (msg restoredMsg) opened(name revier.ProjectName) bool {
	return msg.returned && name == msg.current || slices.ContainsFunc(msg.restored, func(r core.RestoreResult) bool {
		return r.Project == name && r.Err == nil && (r.Action == core.RestoreLaunch || r.Action == core.RestoreRunning)
	})
}

// endsOn is the project the cursor ends on after a restore: the one the
// session was left on, else the first one it holds, of those that are open,
// and of all it holds when none is. One that ran before a cancel is in no
// step of the restore, so the last survey says that it is open.
func (m Model) endsOn(msg restoredMsg) (revier.ProjectName, bool) {
	names := slices.DeleteFunc(append([]revier.ProjectName{msg.current}, msg.holds...), func(name revier.ProjectName) bool {
		_, ok := m.project(name)
		return !ok
	})
	open := func(name revier.ProjectName) bool {
		return msg.opened(name) || slices.ContainsFunc(m.views, func(v revier.ProjectView) bool {
			return v.Project.Name == name && m.core.RuntimeHolds(v)
		})
	}
	if len(names) == 0 {
		return "", false
	}
	return names[max(slices.IndexFunc(names, open), 0)], true
}

// newSessionNameInput is the field a session's name is typed in.
func newSessionNameInput(th theme.Theme) textinput.Model {
	in := textinput.New()
	in.Prompt = promptMark
	styleField(&in, th)
	in.Placeholder = "a name, or none"
	in.CharLimit = 128
	return in
}

// sessionsScreen is the sessions screen, and the save or the restore it
// started, which outlives the visit.
type sessionsScreen struct {
	back      screen          // the start dialog, while Esc goes back to its offer; nil for the project list
	naming    bool            // the step that asks a new session's name
	list      list.Model      // the saved sessions
	rows      sessionDelegate // what draws them, with its columns measured (load)
	name      textinput.Model // the name field of a session being saved
	saving    bool            // whether a save is out
	restoring string          // the id of the session a restore is walking, while it is
	walked    string          // the title of that session
	walk      walk            // what that restore has reported, and its cancel
	outcome   sessionOutcome  // what the last save came to
	plan      core.Restored   // the restore plan the pane showed last
	framed    bool            // the pane is drawn for a spinner frame alone: with plan as it is, since making one reads the disk
}

func newSessionsScreen(th theme.Theme) sessionsScreen {
	d := sessionDelegate{theme: th}
	return sessionsScreen{list: plainList(d), rows: d, name: newSessionNameInput(th)}
}

// asksShutdown is the shut down button: the confirm of every project.
type asksShutdown struct{}

func (asksShutdown) apply(m *Model) tea.Cmd { return m.becomes(m.openShutdown()) }

// asksPause is the pause button: the confirm of every agent of this machine.
type asksPause struct{}

func (asksPause) apply(m *Model) tea.Cmd { return m.becomes(m.openPause(core.PauseScope{})) }

// asksRestore is Enter on a session: the restore of the one under the cursor,
// after its confirm where one is due (restoreconfirm.go). from is the screen it is asked
// from.
type asksRestore struct{ from screen }

func (a asksRestore) apply(m *Model) tea.Cmd { return m.becomes(m.restoreHere(a.from)) }

// openSessions is the "sessions" button and alt+s. The cursor comes back to
// the list first, so the surface the screen stands over is the one it is left
// on.
func (m Model) openSessions() (tea.Model, tea.Cmd) {
	m.toList()
	m.screen, m.sessions.back = m.sessions, nil
	m.err = m.sessions.open(m.stateRoot, *m.theme, "")
	return m, nil
}

// saved takes a save's answer, and the footer says the session it made, and that
// the save has gaps where no pane says it. A
// start dialog goes once the save is made, one held back and one that Esc went
// back to while the save ran: it would offer an older session than the one just
// saved, which a start does not.
func (m Model) saved(msg savedMsg) (tea.Model, tea.Cmd) {
	if err := m.sessions.saved(m.stateRoot, *m.theme, msg); err != nil {
		m.err = err
	}
	if msg.err == nil {
		m.uncleanOffer = nil
		// A dialog of a shutdown newer than the save offers the newer session.
		if msg.stored.At.After(m.resume.at) {
			// An Enter on its way for the dialog must open no project.
			m.dropOffer(m.sessions)
		}
		m.said = "saved as session " + sessionTitle(msg.stored)
		if shown := m.screen == m.sessions && m.paneWidth() > 0 && m.detail.Height() >= gapRows; !shown && len(msg.gaps.Notes(0)) > 0 {
			m.said = "saved, but not every conversation: " + sessionTitle(msg.stored)
		}
		return m, m.ended()
	}
	// A quit that waited for the save is taken back: the session is not
	// written, and the footer says why.
	m.quits = false
	return m, nil
}

// restored takes a restore's answer, and ends on the list runRestore left up
// whatever it came to, with the project list's cursor on the project endsOn
// says, listed whatever the filter says, and what did not open in the footer.
// Then it raises the surface: each window the restore opened came up over it,
// so it comes back once, at the end. The raise follows the result rather than coming before it, so a slow host
// holds neither the result nor the input. A dialog after an end with no
// shutdown still held back goes: the user has acted on the sessions, and the
// plain surface the restore ends on must not offer it after the fact. After a
// restore that started nothing it stays.
func (m Model) restored(msg restoredMsg) (tea.Model, tea.Cmd) {
	if err := m.sessions.restored(msg); err != nil {
		m.err, m.restoreErr, m.restoreRan = err, err, msg.err == nil
	}
	m.screen = nil
	if msg.err == nil {
		m.uncleanOffer = nil
	}
	m.sched.restoreEnded()
	w := m.sessions.walk
	if name, ok := m.endsOn(msg); ok {
		m.keepListed(name)
		m.openOn(name)
	}
	end := restoreEnd(msg, w.cancelled)
	var survey tea.Cmd
	if end.OK && w.curtain.up() {
		w.curtain.awaitSurvey()
		if m.sched.owe() {
			survey = m.Survey()
		}
	}
	return m, tea.Batch(survey, w.curtain.finish(m.core, end, m.curtainLift, raiseSelf(m.core, m.popup)))
}

// raiseSelf brings the surface's own terminal to the front: the popup by its
// class, any other surface by its panel. A raise that fails leaves it where
// it is, which is where it was.
func raiseSelf(c *core.Core, popup bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), hostWait)
		defer cancel()
		if popup {
			_ = c.RaisePopup(ctx)
		} else {
			_ = c.RaiseSelf(ctx)
		}
		return nil
	}
}

// open is a new visit: it drops the outcome of the last save and loads the
// sessions. What the last save came to is about the visit before, and the
// plan is what a new visit is for.
func (sc *sessionsScreen) open(root string, th theme.Theme, id string) error {
	sc.naming = false
	sc.outcome = sessionOutcome{}
	return sc.load(root, th, id)
}

// load reads the saved sessions under root into the screen's rows, with the
// cursor on the session of that id, or on the one a plain restore opens, so
// Enter there is `revier session restore`. With none of the whole set it is
// on the newest.
func (sc *sessionsScreen) load(root string, th theme.Theme, id string) error {
	all, err := session.List(root)
	if s, ok := session.Newest(all); id == "" && ok {
		id = s.ID
	}
	items := make([]list.Item, 0, len(all))
	at := 0
	for i, s := range all {
		items = append(items, sessionItem{session: s})
		if s.ID == id {
			at = i
		}
	}
	d := sessionDelegate{theme: th}
	for _, s := range all {
		d.idWidth = max(d.idWidth, len(s.ID))
		d.nameWidth = max(d.nameWidth, lipgloss.Width(s.Name))
		if len(all) == 1 {
			break
		}
		d.holdsWidth = max(d.holdsWidth, lipgloss.Width(sessionHolds(s)))
		d.reasonWidth = max(d.reasonWidth, lipgloss.Width(s.Reason.Text()))
	}
	sc.rows = d
	sc.list.SetDelegate(d)
	_ = sc.list.SetItems(items)
	sc.list.Select(at)
	return err
}

// key is every press on the screen: Enter, the pause and the shutdown are
// asked of the surface, the movement keys walk the sessions, the save key names a
// new one, and Esc leaves.
func (sc *sessionsScreen) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	var res outcome
	var cmd tea.Cmd
	switch {
	case sc.naming:
		res, cmd = sc.nameKey(sf, msg)
	case key.Matches(msg, sf.keys.Shutdown):
		return outcome{err: sf.err, then: asksShutdown{}}, nil
	case key.Matches(msg, sf.keys.Pause):
		return outcome{err: sf.err, then: asksPause{}}, nil
	case key.Matches(msg, sf.keys.Enter):
		return outcome{err: sf.err, then: asksRestore{from: sc}}, nil
	default:
		res, cmd = sc.listKey(sf, msg)
	}
	res.spins = sc.saving
	return res, cmd
}

// listKey is a press on the sessions that asks nothing of the surface.
func (sc *sessionsScreen) listKey(sf surface, msg keyPress) (outcome, tea.Cmd) {
	var res outcome
	var cmd tea.Cmd
	by, moves := sf.keys.move(msg, func(int) int { return sf.page })
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back):
		res.then = goes{to: sc.back}
	case moves:
		moveRow(&sc.list, by)
	case msg.String() == sessionsBarKey:
		cmd, res.err = sc.openName()
	}
	return res, cmd
}

// openName is the save button: the step that asks for a name.
func (sc *sessionsScreen) openName() (tea.Cmd, error) {
	if sc.saving {
		return nil, errors.New("a save is still running")
	}
	sc.name.SetValue("")
	sc.naming = true
	return sc.name.Focus(), nil
}

// nameKey is every press while the name is typed. Enter saves, Esc goes back
// to the sessions, and everything else is the field's.
func (sc *sessionsScreen) nameKey(sf surface, msg keyPress) (outcome, tea.Cmd) {
	var res outcome
	switch {
	case key.Matches(msg, sf.keys.Quit):
		return res, tea.Quit
	case key.Matches(msg, sf.keys.Back):
		sc.naming = false
		sc.name.Blur()
		return res, nil
	case key.Matches(msg, sf.keys.Enter):
		return res, sc.save(sf)
	}
	if altRune(msg) {
		return res, nil
	}
	in, cmd := typeIn(sc.name, msg, sf)
	sc.name = in
	return res, cmd
}

// save records every project open now, as `revier session save` does, off
// the terminal: the save asks each agent probe for its conversations.
func (sc *sessionsScreen) save(sf surface) tea.Cmd {
	name := strings.TrimSpace(sc.name.Value())
	sc.naming = false
	sc.name.Blur()
	sc.saving = true
	c, projects, root := sf.core, sf.projects, sf.stateRoot
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), saveWait)
		defer cancel()
		report := c.Survey(ctx, projects)
		stored, _, gaps, err := app.SaveSession(ctx, c, root, report, name, time.Now())
		if err != nil {
			return savedMsg{err: err, silent: runtimeSilent(c, report)}
		}
		return savedMsg{stored: stored, gaps: gaps}
	}
}

// saved takes a save's answer: the new session is a row, under the cursor,
// and its pane says what the save could not record.
func (sc *sessionsScreen) saved(root string, th theme.Theme, msg savedMsg) error {
	sc.saving = false
	switch {
	case errors.Is(msg.err, app.ErrNothingOpen):
		// A normal outcome, as the CLI prints it, and not a failure.
		slog.Info("session save: nothing open")
		return msg.err
	case msg.err != nil:
		// A save from this screen whose survey or write failed is an ERROR
		// "session save" with err.
		slog.Error("session save", "err", msg.err)
		if msg.silent != "" {
			return failSaid(errors.New("no session saved: " + msg.silent))
		}
		return fail("session save", "", msg.err)
	}
	err := sc.load(root, th, msg.stored.ID)
	sc.outcome = sessionOutcome{id: msg.stored.ID, saved: true, gaps: msg.gaps}
	return err
}

// restore is the restore of the session under the cursor, at once or from
// the restore confirm (restoreHere): it opens what the session recorded, as
// `revier session restore` does, off the terminal. The restore walks one
// target at a time and waits for each window, so it can take a while; the
// surface holds every press but ctrl+c, its cancel, until it is done. A
// session that holds the project whose clone runs is refused whole
// (stillCloning).
func (sc *sessionsScreen) restore(sf surface) (tea.Cmd, error) {
	it, ok := sc.list.SelectedItem().(sessionItem)
	if !ok {
		return nil, nil
	}
	for _, p := range it.session.Projects {
		if err := stillCloning(sf.cloning, p.Name); err != nil {
			return nil, err
		}
	}
	sc.restoring, sc.walked = it.session.ID, sessionTitle(it.session)
	projects, s := sf.projects, it.session
	written := make(chan struct{}, 1)
	// The surface's ledger, told of each write the restore makes.
	c := sf.core.WithLedger(toldLedger{Ledger: sf.core.Ledger, written: written})
	// A report before and after each step, and the return home. The survey
	// before the walk is the restore's first phase until the walk reports.
	w, progress, cancelled := startWalk(core.PhaseSurvey, 1+2*s.Targets())
	// The steps are known once the survey answers, and the curtain says until then
	// what it waits for.
	w.curtain = newCurtain(sf.curtain, "restore", nil, nil)
	if w.curtain != nil {
		w.curtain.state.Line = w.now()
	}
	sc.walk = w
	run, argv := w.curtain, sf.curtain
	returning := false
	req := app.RestoreRequest{
		Core: c, Session: s, Projects: projects, SurveyWait: hostWait,
		Planned: func(plan []core.RestoreStep) { run.plan(restoreRows(plan)) },
		Progress: func(p core.Progress) {
			returning = returning || p.Phase == core.PhaseHome
			run.take(p)
			progress <- p
		},
	}
	restoring := func() tea.Msg {
		defer close(written)
		defer close(progress)
		defer w.cancel()
		run.open(c, argv)
		res := app.Restore(cancelled, req)
		// The return home took the keyboard from the curtain.
		run.refocus(c)
		holds := make([]revier.ProjectName, len(s.Projects))
		for i, p := range s.Projects {
			holds[i] = p.Name
		}
		return restoredMsg{id: s.ID, name: s.Name, current: s.LeftOn(), holds: holds, restored: res.Restored, notReached: res.NotReached, returned: returning && res.Back == nil, back: res.Back, err: res.Err}
	}
	return tea.Batch(restoring, waitLedger(written), waitProgress(progress), waitCurtain(run)), nil
}

// sessionTitle names a session by its name on one line where it has one, else by
// its id.
func sessionTitle(s session.Session) string {
	return cmp.Or(strings.TrimSpace(plain.Line(strings.ReplaceAll(s.Name, "\n", " "))), s.ID)
}

// restored takes a restore's answer: a runtime that cannot be used, a cancel
// that left targets, a target that did not open, what was skipped (skipsOf), or
// a failure to return to the saved project is the footer's. After such a cancel
// it says first how many targets were not reached, and then what the steps before
// it came to. The footer names a session by
// its name where it has one, and the targets that did not open as
// project:target, the logs screen holding why.
func (sc *sessionsScreen) restored(msg restoredMsg) error {
	sc.restoring = ""
	name := msg.id
	if msg.name != "" {
		name = msg.name
	}
	if msg.err != nil {
		return failSaid(fmt.Errorf("the restore of %s: %w", name, msg.err))
	}
	var failed, said []string
	for _, r := range msg.restored {
		if r.Err != nil {
			failed = append(failed, string(r.Project)+":"+string(r.Target))
		}
	}
	if len(failed) > 0 {
		said = append(said, namedFew(failed, 2)+" did not open")
	}
	said = append(said, skipsOf(msg.restored)...)
	// The logs screen holds why a target or the return failed. Why
	// something was skipped is said here whole.
	says := func(err error) error { return err }
	if len(failed) > 0 {
		says = failSaid
	}
	if msg.notReached > 0 {
		said = append([]string{core.Count(msg.notReached, "target") + " not reached"}, said...)
		return says(fmt.Errorf("the restore of %s was cancelled: %s", name, strings.Join(said, "; ")))
	}
	if len(said) > 0 {
		switch {
		case msg.back == nil:
		case sc.walk.cancelled:
			said = append(said, msg.back.Error())
		default:
			said, says = append(said, "return home failed: "+string(msg.current)), failSaid
		}
		return says(fmt.Errorf("the restore of %s: %s", name, strings.Join(said, "; ")))
	}
	// A return home the user cancelled did not fail, and says so itself.
	if sc.walk.cancelled {
		return msg.back
	}
	// Every target opened or was kept: what failed is the return to the
	// project the session was left on.
	return fail("return home", msg.current, msg.back)
}

// skipsOf says what a restore left out, a part for each reason in the order
// the restore met them: the targets by name, a project whose file is gone by
// its own, the agents by their count and their projects, and then how many
// conversations may run.
func skipsOf(restored core.Restored) []string {
	var reasons, agentReasons []string
	names, agents, of := map[string][]string{}, map[string]int{}, map[string][]string{}
	inDoubt := 0
	for _, r := range restored {
		if r.Action.Skips() {
			name, why := string(r.Project)+":"+string(r.Target), r.Action.String()
			if r.Action == core.RestoreNoProject {
				name = string(r.Project)
			}
			if len(names[why]) == 0 {
				reasons = append(reasons, why)
			}
			if !slices.Contains(names[why], name) {
				names[why] = append(names[why], name)
			}
		}
		for i, o := range r.Agents {
			if mayRun(r, i) {
				inDoubt++
			}
			if !o.Skips() {
				continue
			}
			why := agentSkip(r, i)
			if agents[why] == 0 {
				agentReasons = append(agentReasons, why)
			}
			agents[why]++
			if !slices.Contains(of[why], string(r.Project)) {
				of[why] = append(of[why], string(r.Project))
			}
		}
	}
	var said []string
	for _, why := range reasons {
		said = append(said, fmt.Sprintf("%s skipped (%s)", namedFew(names[why], 2), why))
	}
	for _, why := range agentReasons {
		said = append(said, fmt.Sprintf("%s of %s skipped (%s)", core.Count(agents[why], "agent"), namedFew(of[why], 2), why))
	}
	if inDoubt > 0 {
		said = append(said, "unknown whether an agent holds "+core.Count(inDoubt, "conversation"))
	}
	return said
}

// namedFew names up to n of names, and counts the rest: the footer is one
// line.
func namedFew(names []string, n int) string {
	if len(names) <= n+1 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:n], ", "), len(names)-n)
}

// help is the footer of the step in view. With no session saved, Enter has
// nothing to restore.
func (sc *sessionsScreen) help(sf surface) []key.Binding {
	k := sf.keys
	if sc.naming {
		return []key.Binding{helpKey("enter", "save"), helpKey("esc", "back"), k.Quit}
	}
	var keys []key.Binding
	if len(sc.list.Items()) > 0 {
		keys = append(keys, helpKey("enter", "restore"))
	}
	// Save, pause and shutdown are buttons on the bar too, but a narrow bar
	// folds them behind its burger. The footer names what the last two act
	// on: every project.
	return append(keys, helpKey(sessionsBarKey, "save"), helpKey(pauseKey, "pause all"), helpKey(shutdownBarKey, "shut down all"), helpKey("esc", "back"), k.Quit)
}

// shape is the sessions, or the text of the name step, with the pane beside
// them.
func (sc *sessionsScreen) shape() shape {
	if sc.naming {
		return shape{pane: sc.detail}
	}
	return shape{pane: sc.detail, list: &sc.list, height: 1}
}

func (sc *sessionsScreen) header(sf surface) header {
	if sc.naming {
		return header{title: "Save the projects open now", subtitle: sc.subtitle(sf)}
	}
	return header{title: "Sessions", buttons: sessionActions, subtitle: sc.subtitle(sf), count: core.Count(len(sc.list.Items()), "session")}
}

// body is the text of the name step, or the one in the rows' place where there
// is no session. Over the rows, it lights the one under the pointer.
func (sc *sessionsScreen) body(sf surface) bodyText {
	sc.rows.hover = sf.over.at(hoverRow)
	sc.list.SetDelegate(sc.rows)
	switch {
	case sc.naming:
		return bodyText{text: sc.nameScreen(sf)}
	case sc.saving:
		// A save reads what is open first: until it
		// answers, the screen says it saves rather than that nothing is saved.
		return bodyText{text: sayIn(sf.theme.Meta, sf.spun.Glyphs.Working+" saving the projects open now…", sf.list)}
	}
	return bodyText{text: sayIn(sf.theme.NameDim, "No saved sessions. "+sessionsBarKey+" saves the projects open now.", sf.list)}
}

func (sc *sessionsScreen) mouse(sf surface, _ pointing) (outcome, tea.Cmd) {
	return outcome{err: sf.err}, nil
}

// subtitle is the line over the rule: where the sessions are, or the name
// field.
func (sc *sessionsScreen) subtitle(sf surface) string {
	if sc.naming {
		return " " + inputView(sc.name)
	}
	return pathNote(sf.theme, "saved in ", config.ContractHome(session.Dir(sf.stateRoot)), ", newest first", sf.list-1)
}

// toldLedger is a ledger that tells written of each write, so the surface
// takes a restore's state into itself before its next survey does.
type toldLedger struct {
	core.Ledger
	written chan<- struct{}
}

func (l toldLedger) Update(apply func(*state.State) bool) *state.State {
	st := l.Ledger.Update(apply)
	// A write still waiting to be read already stands for this one: the
	// reader takes the whole state again.
	select {
	case l.written <- struct{}{}:
	default:
	}
	return st
}

// ledgerMsg says a restore wrote a launch or a landing to state, on the
// channel it came on, so the next wait reads the same restore's writes. ok is
// false once the restore has ended.
type ledgerMsg struct {
	written <-chan struct{}
	ok      bool
}

// waitLedger delivers the next write of a restore to the update loop, which
// takes state from disk into the surface at once: a press on a target the
// restore is launching must find the launch before the next survey does, or
// it launches a second copy.
func waitLedger(written <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		_, ok := <-written
		return ledgerMsg{written: written, ok: ok}
	}
}

// ledgerWritten takes a restore's write into the surface, and waits for the
// next.
func (m Model) ledgerWritten(msg ledgerMsg) (tea.Model, tea.Cmd) {
	if !msg.ok {
		return m, nil
	}
	m.takeState()
	return m, waitLedger(msg.written)
}

// nameScreen is what stands in the list's place while the name is typed:
// what Enter records.
func (sc *sessionsScreen) nameScreen(sf surface) string {
	th := sf.theme
	w := sf.list
	say := func(s lipgloss.Style, text string) string {
		return sayIn(s, text, w)
	}
	saves, unknown := toSave(sf)
	found := core.Count(len(saves), "project") + " open at the last survey"
	switch {
	case len(saves) == 0:
		found = noneToSave(sf, unknown)
	case unknown > 0:
		found += fmt.Sprintf(", %d unknown", unknown)
	}
	return say(th.NameDim, "Enter saves the projects open now") + "\n" +
		say(th.Meta, found) + "\n" +
		say(th.Meta, "A restore finds the session by its name too")
}

// toSave is the projects a save records, those the runtime held at the last
// survey, and how many more it could hold, as it did not answer for them.
func toSave(sf surface) (saves []revier.ProjectName, unknown int) {
	for _, v := range sf.views {
		switch {
		case sf.core.RuntimeHolds(v):
			saves = append(saves, v.Project.Name)
		case sf.core.RuntimeUnsaid(v):
			unknown++
		}
	}
	return saves, unknown
}

// noneToSave is what the name step says with no project seen open to save, and
// unknown of them that could be.
func noneToSave(sf surface, unknown int) string {
	switch {
	case !sf.settled.Surveyed:
		return "Surveying what is open now"
	case unknown > 0:
		return "What is open now is unknown"
	}
	return "Nothing is open to save"
}

// detail is the pane on the screen: what the session under the cursor
// holds, what the save that wrote it could not record, and what restoring it
// would do here now, or the restore of it that runs. While the name is typed
// the list of sessions is out of view, and the pane names the projects Enter
// saves instead.
func (sc *sessionsScreen) detail(sf surface) string {
	if sc.naming {
		return sc.savePlan(sf)
	}
	it, ok := sc.list.SelectedItem().(sessionItem)
	if !ok {
		return ""
	}
	th, s := sf.theme, it.session
	w := sf.pane
	var b strings.Builder
	line := func(label, value string, style lipgloss.Style) {
		b.WriteString(hang(th.Label.Render(pad(label, detailLabelWidth)), value, w, style) + "\n")
	}
	say := func(style lipgloss.Style, text string) {
		b.WriteString(hang("", text, w, style) + "\n")
	}
	title := s.ID
	if s.Name != "" {
		title = s.Name
	}
	b.WriteString(hang("", title, w, th.Header) + "\n")
	line("Saved", s.At.Local().Format("2006-01-02 15:04"), th.Path)
	line("ID", s.ID, th.Path)
	if on := s.LeftOn(); on != "" {
		line("Ends on", string(on), th.ProjectName)
	}
	b.WriteString(pathLine(th, "File", config.ContractHome(filepath.Join(session.Dir(sf.stateRoot), s.ID+".toml")), w, th.Path))
	line("Holds", sessionCounts(s), th.Path)

	out := sc.outcome
	if out.id == s.ID && out.saved {
		// A list of every agent would push the restore plan out of the pane.
		notes := out.gaps.Notes(max(sf.rows/5, 2))
		if len(notes) == 0 {
			b.WriteString(heading(th, "Saved", w))
			say(th.Running, "every open target and agent conversation was recorded")
		} else {
			b.WriteString(heading(th, "Not recorded", w))
		}
		for _, note := range notes {
			say(th.Warning, note)
		}
	}
	switch {
	case sc.restoring == s.ID:
		// The targets walked, then what runs now: a launch that hangs is the
		// line left on the screen, so a cut takes the first projects. How to
		// stop it is the footer's.
		b.WriteString(heading(th, "Restoring", w))
		blocks := restoreSteps(sf, s, sc.walk.restored, w, false)
		tail := hang("", "\n"+sc.walk.now(), w, th.Meta) + "\n"
		b.WriteString(fitPlan(th, blocks, planRoom(sf, b.String(), tail), w, true) + tail)
	case !sf.settled.Surveyed:
		b.WriteString(heading(th, "Restore plan", w))
		say(th.Meta, "surveying")
	default:
		b.WriteString(heading(th, "Restore plan", w))
		if !sc.framed {
			sc.plan = sf.core.RestorePreview(s, core.Report{Views: sf.views}, sf.projects)
		}
		blocks := restoreSteps(sf, s, sc.plan, w, true)
		b.WriteString(fitPlan(th, blocks, planRoom(sf, b.String(), ""), w, false))
	}
	return b.String()
}

// works reports a restore plan in the pane that shows an agent in a turn. The
// name step shows none, and a restore that runs claims no state.
func (sc *sessionsScreen) works(views []revier.ProjectView) bool {
	it, ok := sc.list.SelectedItem().(sessionItem)
	if !ok || sc.naming || sc.restoring != "" {
		return false
	}
	return slices.ContainsFunc(views, func(v revier.ProjectView) bool {
		return slices.ContainsFunc(it.session.Projects, func(p session.Project) bool { return p.Name == v.Project.Name }) &&
			slices.ContainsFunc(v.Agents, func(a revier.AgentView) bool { return a.State.Status == revier.StatusWorking })
	})
}

// planBlock is one project of a plan or a walk: its rows, and the one line it
// folds to when its rows say nothing more than that line.
type planBlock struct {
	rows   string
	folded string   // empty for a project with a step worth reading
	must   []string // a word for each thing the reader must see here, which a cut keeps longest and counts; empty for none
}

// The words of planBlock.must, in the order a count says them.
const (
	mustWorking = "working"
	mustAnswer  = "needs you"
	mustFailed  = "failed"
	mustOpen    = "still open"
	mustSkip    = "skipped"
	mustMayRun  = "unknown"
	mustRunning = "closing"
)

// countWords counts what must be read, as "3 working · 1 needs you".
func countWords(words []string) string {
	var says []string
	for _, word := range []string{mustWorking, mustAnswer, mustFailed, mustOpen, mustSkip, mustMayRun, mustRunning} {
		n := 0
		for _, w := range words {
			if w == word {
				n++
			}
		}
		if word == mustAnswer && n > 1 {
			word = "need you"
		}
		if n > 0 {
			says = append(says, fmt.Sprintf("%d %s", n, word))
		}
	}
	return strings.Join(says, " · ")
}

// fitPlan writes the projects in room lines, with room zero or less for a
// pane of no known height. Where they do not fit, the projects with nothing to
// read past their line fold to it, and then projects are cut, with a line that
// counts them. A cut takes the last ones first, or the first ones while a walk
// runs (fromEnd), since what runs now is under them, and it takes a project
// that must be read only once no other is left.
func fitPlan(th theme.Theme, blocks []planBlock, room, w int, fromEnd bool) string {
	join := func(blocks []planBlock, fold bool) string {
		var b strings.Builder
		wasFull := false
		for i, p := range blocks {
			full := !fold || p.folded == ""
			if i > 0 && (full || wasFull) {
				b.WriteString("\n")
			}
			if full {
				b.WriteString(p.rows)
			} else {
				b.WriteString(p.folded)
			}
			wasFull = full
		}
		return b.String()
	}
	out := join(blocks, false)
	if room <= 0 || lineCount(out) <= room {
		return out
	}
	out = join(blocks, true)
	if lineCount(out) <= room {
		return out
	}
	kept, cut := slices.Clone(blocks), []string{}
	for {
		// The next to go: the last one, or the first with fromEnd, of those
		// that need no reading, else of all.
		at := -1
		for i, p := range kept {
			if len(p.must) == 0 && (at < 0 || !fromEnd) {
				at = i
			}
		}
		if at < 0 && !fromEnd {
			at = len(kept) - 1
		}
		at = max(at, 0)
		cut = append(cut, kept[at].must...)
		kept = slices.Delete(kept, at, at+1)
		out = join(kept, true)
		if lineCount(out)+1 > room && len(kept) > 0 {
			continue
		}
		more := "… " + core.Count(len(blocks)-len(kept), "more project")
		if len(cut) > 0 {
			more += " · " + countWords(cut)
		}
		more = th.NameDim.Render(ellipsis(more, w)) + "\n"
		if fromEnd {
			return more + out
		}
		return out + more
	}
}

// planRoom is the lines a plan has in the pane between head and tail: at least
// one, which counts the projects a pane this short cuts, and zero for a pane of
// no known height.
func planRoom(sf surface, head, tail string) int {
	if sf.rows <= 0 {
		return 0
	}
	return max(sf.rows-lineCount(head)-lineCount(tail), 1)
}

// lineCount is the lines of text that ends each of them in a line break.
func lineCount(s string) int {
	return strings.Count(s, "\n")
}

// savePlan is the pane of the name step: the projects Enter saves.
func (sc *sessionsScreen) savePlan(sf surface) string {
	th, w := sf.theme, sf.pane
	var b strings.Builder
	b.WriteString(th.Header.Render(ellipsis("New session", w)) + "\n")
	b.WriteString(heading(th, "Saves", w))
	saves, unknown := toSave(sf)
	if len(saves) == 0 {
		b.WriteString(hang("", noneToSave(sf, unknown), w, th.Meta) + "\n")
	}
	for _, name := range saves {
		b.WriteString(hang("", ellipsis(string(name), w), w, th.ProjectName) + "\n")
	}
	b.WriteString(hang("", "\nEnter: save", w, th.Meta) + "\n")
	return b.String()
}

// restoreSteps writes the plan, or what a restore did, grouped by project, on
// the pane's grid: each recorded target as the Targets section draws it, and
// under it each agent it held as the Agents section draws it, each behind the
// operation the restore makes of it - start it, keep the one open, or skip it.
// surveyed is whether the survey on the screen is newer than the steps: while
// a restore runs it is not, so no row claims a state, and the operation alone
// says what the step did. The name column is measured over all that the session
// s holds, so it stands still while the restore reaches one step after another.
func restoreSteps(sf surface, s session.Session, steps core.Restored, w int, surveyed bool) []planBlock {
	th := sf.spun
	var names, projects, holds []string
	for _, p := range s.Projects {
		projects, holds = append(projects, string(p.Name)), append(holds, core.Count(len(p.Targets), "target"))
		for _, t := range p.Targets {
			names = append(names, string(t.Name))
			for _, a := range t.Agents {
				names = append(names, recordedHarness(a.Harness))
			}
		}
	}
	column, folded := planColumn(names, w), foldedColumn(projects, holds, w)
	var blocks []planBlock
	var b strings.Builder
	var project revier.ProjectName
	// fine is whether every step of the project so far keeps or opens what it
	// names, kept whether every one keeps it, unknown whether a host did not
	// answer for one, and must what of it must be read.
	fine, kept, unknown, targets := true, true, false, 0
	var must []string
	end := func() {
		if project == "" {
			return
		}
		p := planBlock{rows: b.String(), must: must}
		if fine {
			tense := planTense(steps[0])
			op := startOp(th, tense("open", "opened"))
			if kept {
				op = keepOp(th, tense("keep", "kept"))
			}
			holds := core.Count(targets, "target")
			if unknown {
				holds = "unknown"
			}
			p.folded = foldedRow(th, op, project, holds, folded, w)
		}
		blocks = append(blocks, p)
		b.Reset()
		fine, kept, unknown, targets, must = true, true, false, 0, nil
	}
	for _, r := range steps {
		if r.Project != project {
			end()
			project = r.Project
			b.WriteString(th.ProjectName.Bold(true).Render(ellipsis(string(project), w)) + "\n")
		}
		targets++
		opens := r.Action == core.RestoreLaunch && (r.Planned() || r.Err == nil && !r.Ref.IsZero())
		fine = fine && (r.Action == core.RestoreRunning || opens)
		switch {
		case r.Err != nil:
			must = append(must, mustFailed)
		case r.Action.Skips():
			must = append(must, mustSkip)
		}
		kept = kept && r.Action == core.RestoreRunning
		var tv revier.TargetView
		if surveyed {
			tv, _ = targetView(sf.views, r.Project, r.Target)
		}
		unknown = unknown || tv.Unknown != ""
		// down is the state of what does not run: unknown where the host did
		// not answer the survey, and none with no survey to say it.
		down := ""
		if surveyed {
			down = th.Count.Render(th.Glyphs.Stopped + " stopped")
			if tv.Unknown != "" {
				down = th.NameDim.Render(strings.Repeat(" ", lipgloss.Width(th.Glyphs.Stopped)) + " unknown")
			}
		}
		state := down
		switch {
		case !tv.Ref.IsZero():
			state = th.Open.Render(th.Glyphs.Running + " running")
		case r.Action == core.RestoreNoHost:
			state = th.Count.Render("no host here")
		case r.Action == core.RestoreRefused:
			state = th.Count.Render("refused")
		case r.Action == core.RestoreCommand:
			state = th.Count.Render("command")
		}
		op, reason := targetOp(th, r)
		b.WriteString(planRow(th, op, string(r.Target), state,
			reason, th.PathMissing, column, w) + "\n")
		fine = fine && reason == ""
		var live []revier.AgentView
		if surveyed {
			live = liveAgents(sf.views, r.Project, tv.Ref)
		}
		running := pairAgents(r, live)
		for i, a := range r.Resumes {
			row, ok, skips := planAgent(sf.projects, th, r, i, a, running[i], column, w, down)
			b.WriteString(row + "\n")
			fine = fine && ok
			switch {
			case skips:
				must = append(must, mustSkip)
			case mayRun(r, i):
				must = append(must, mustMayRun)
			}
		}
	}
	end()
	return blocks
}

// planAgent is one recorded agent of a step: its operation, then the harness,
// state and activity of live, the agent now running in its place, or, where
// that is nil, what the restore said about it or the conversation it holds. down is
// the state it then shows, empty with no survey newer than the step. ok is an
// agent kept or started as recorded, with nothing to say about it, and skips
// one the restore does not start.
func planAgent(projects []core.Project, th theme.Theme, r core.RestoreResult, i int, a core.Resume, live *revier.AgentView, column nameColumn, w int, down string) (row string, ok, skips bool) {
	op, reason := agentOp(th, r, i)
	skips = i < len(r.Agents) && r.Agents[i].Skips()
	if mayRun(r, i) {
		state := down
		if down != "" {
			state = statusStyle(th, revier.StatusUnknown).Render(statusLabel(th, revier.StatusUnknown))
		}
		return planRow(th, op, recordedHarness(a.Harness), state, string(a.Session)+" "+reason, th.PathMissing, column, w), false, false
	}
	if r.Action == core.RestoreRunning && skips {
		return planRow(th, op, recordedHarness(a.Harness), down, string(a.Session)+" "+reason, th.PathMissing, column, w), false, true
	}
	if live != nil {
		s := live.State
		return planRow(th, op, recordedHarness(a.Harness),
			statusStyle(th, s.Status).Render(statusLabel(th, s.Status)), s.Activity, th.Path, column, w), reason == "", skips
	}
	// A restore keeps a running target as it is, so an agent that no longer
	// runs in it is not started.
	if down != "" && r.Action == core.RestoreRunning {
		op, reason = skipOp(th, planTense(r)("skip", "skipped")), "not running, and its target is kept as it is"
		skips = true
	}
	ok = reason == ""
	text, style := reason, th.PathMissing
	if text == "" {
		text, style = string(a.Session), th.Path
		if text == "" {
			text = "no conversation recorded"
		}
		if p, ok := core.ProjectNamed(projects, r.Project); ok && a.Dir != "" && a.Dir != p.Path {
			text += " in " + config.ContractHome(a.Dir)
		}
	}
	return planRow(th, op, recordedHarness(a.Harness), down, text, style, column, w), ok, skips
}

// pairAgents is the live agent of each recorded agent of the step, or nil: the
// one that holds its conversation, and then, in order, one that no recorded
// agent holds. A conversation the restore did not resume, or that may run, has
// no other agent in its place.
func pairAgents(r core.RestoreResult, live []revier.AgentView) []*revier.AgentView {
	paired := make([]*revier.AgentView, len(r.Resumes))
	free := slices.Clone(live)
	take := func(i, j int) {
		a := free[j]
		paired[i], free = &a, slices.Delete(free, j, j+1)
	}
	for i, a := range r.Resumes {
		if j := slices.IndexFunc(free, func(v revier.AgentView) bool { return v.State.Session == a.Session }); a.Session != "" && j >= 0 {
			take(i, j)
		}
	}
	for i := range r.Resumes {
		left := mayRun(r, i) || i < len(r.Agents) && r.Agents[i] == core.AgentNotResumed
		if paired[i] == nil && !left && len(free) > 0 {
			take(i, 0)
		}
	}
	return paired
}

// mayRun reports a recorded agent whose conversation an agent of its running
// target may hold.
func mayRun(r core.RestoreResult, i int) bool {
	return i < len(r.Agents) && r.Agents[i] == core.AgentMayRun
}

// recordedHarness names a recorded agent on its row: its harness, or "agent"
// for a session that records none.
func recordedHarness(harness string) string { return cmp.Or(harness, "agent") }

// planColumn is the name column of a plan's rows, over the names that share
// it.
func planColumn(names []string, w int) nameColumn {
	return columnOf(names, w-1-planOpWidth-detailStateWidth)
}

// planRow is a row of the Targets or Agents section behind an operation: the
// operation, the name, the state, and the rest. A row with no state, as every
// row of a walk that runs has, keeps no column for it, and a name longer than
// the name column runs on over it. A rest too long for what the row leaves goes on lines of its own under the operation's word, at
// the pane's width: in the column right of the name a reason wrapped a few
// words a line and pushed the rows after it off the pane.
func planRow(th theme.Theme, op, name, state, rest string, restStyle lipgloss.Style, column nameColumn, w int) string {
	space := lipgloss.NewStyle()
	head := " " + gridCell(op, planOpWidth, space)
	switch {
	case state != "":
		head += column.cell(name, th.ProjectName, space) + gridCell(state, detailStateWidth, space)
	case lipgloss.Width(name) < column.width:
		head += column.cell(name, th.ProjectName, space)
	default:
		head += th.ProjectName.Render(column.cut(name, w-lipgloss.Width(head))) + " "
	}
	head = clipTo(head, w)
	if rest == "" {
		return head
	}
	if lipgloss.Width(rest) <= w-lipgloss.Width(head) {
		return head + restStyle.Render(rest)
	}
	indent := strings.Repeat(" ", planRestIndent)
	parts := wrap(rest, w-planRestIndent)
	for i := range parts {
		parts[i] = indent + restStyle.Render(parts[i])
	}
	head = truncate(head, lipgloss.Width(strings.TrimRight(ansi.Strip(head), " ")), "")
	return head + "\n" + strings.Join(parts, "\n")
}

// foldedRow is a project folded to one line: the operation, the project's name
// in column, which every folded project of the plan shares, and what it holds.
// What does not fit right of the column takes the free cells of a shorter name,
// and is cut where they end.
func foldedRow(th theme.Theme, op string, project revier.ProjectName, holds string, column nameColumn, w int) string {
	space := lipgloss.NewStyle()
	head, name := " "+gridCell(op, planOpWidth, space), column.shown(string(project))
	width := min(column.width, max(lipgloss.Width(name)+1, w-lipgloss.Width(head)-lipgloss.Width(holds)))
	head += gridCell(th.ProjectName.Bold(true).Render(name), width, space)
	return head + th.NameDim.Render(ellipsis(holds, w-lipgloss.Width(head))) + "\n"
}

// foldedHoldsWidth is the least a folded row keeps for what its project holds,
// where that is as long: "12 targets" fits it.
const foldedHoldsWidth = 10

// foldedColumn is the name column of a plan's folded rows, over the projects of
// the whole plan and what each holds, so it stands still as a walk reaches one
// after another.
func foldedColumn(projects, holds []string, w int) nameColumn {
	widest := 0
	for _, h := range holds {
		widest = max(widest, lipgloss.Width(h))
	}
	return columnOf(projects, w-1-planOpWidth-min(widest, foldedHoldsWidth))
}

// planRestIndent puts a rest on its own lines under the operation's word,
// past the glyph's column, so the glyphs stay a column of their own.
const planRestIndent = 3

// planOpWidth fits a glyph, a space, the longest operation word, "launched",
// and a gap. A Nerd Font glyph can draw two cells wide, so one more.
const planOpWidth = 12

// targetOp is what a restore does, or did, with a recorded target, and why it
// is skipped when it is.
func targetOp(th theme.Theme, r core.RestoreResult) (op, reason string) {
	tense := planTense(r)
	switch {
	case r.Action == core.RestoreRunning:
		return keepOp(th, tense("keep", "kept")), ""
	case r.Action != core.RestoreLaunch:
		return skipOp(th, tense("skip", "skipped")), r.Action.String()
	case r.Planned():
		return startOp(th, "open"), ""
	case r.Err != nil:
		return skipOp(th, "failed"), openReason(r)
	case r.Ref.IsZero():
		return startOp(th, "launched"), "not up yet"
	}
	return startOp(th, "opened"), ""
}

// agentOp is what a restore does, or did, with a step's i-th recorded agent,
// and what is worth saying about it where it does not start as recorded.
func agentOp(th theme.Theme, r core.RestoreResult, i int) (op, reason string) {
	tense := planTense(r)
	switch {
	case r.Action == core.RestoreRunning && i < len(r.Agents) && r.Agents[i].Skips():
		return skipOp(th, tense("skip", "skipped")), agentSkip(r, i)
	case mayRun(r, i):
		return keepOp(th, tense("keep", "kept")), "unknown whether an agent holds it"
	case r.Action == core.RestoreRunning:
		return keepOp(th, tense("keep", "kept")), ""
	case r.Action != core.RestoreLaunch, i >= len(r.Agents):
		return skipOp(th, tense("skip", "skipped")), "its target is not opened"
	}
	if r.Agents[i].Skips() {
		return skipOp(th, tense("skip", "skipped")), agentSkip(r, i)
	}
	switch r.Agents[i] {
	case core.AgentResumed:
		return startOp(th, tense("resume", "resumed")), ""
	case core.AgentEmpty:
		if r.Resumes[i].Session != "" {
			return startOp(th, tense("start", "started")), "empty: it never got a prompt"
		}
		return startOp(th, tense("start", "started")), ""
	case core.AgentDirGone:
		return startOp(th, tense("start", "started")), "empty: its directory is gone"
	case core.AgentConversationGone:
		return startOp(th, tense("start", "started")), "empty: its conversation is gone"
	case core.AgentUnresumable:
		return startOp(th, tense("start", "started")), "empty: its harness cannot resume here"
	case core.AgentInTab:
		return startOp(th, tense("start", "started")), "without its conversation: it ran in a tab"
	}
	return skipOp(th, tense("skip", "skipped")), r.Agents[i].String()
}

// agentSkip is why a restore does not start a step's i-th recorded agent.
func agentSkip(r core.RestoreResult, i int) string {
	switch o := r.Agents[i]; {
	case o == core.AgentDropped:
		return "no agent panel to start in"
	case o == core.AgentUnknown && r.Resumes[i].Agent == "":
		return fmt.Sprintf("no agent of its project runs %q", r.Resumes[i].Harness)
	case o == core.AgentUnknown:
		return fmt.Sprintf("its project no longer declares the agent %q", r.Resumes[i].Agent)
	case o == core.AgentNotAdded && r.AgentErr != nil:
		return "its tab did not open: " + r.AgentErr.Error()
	case o == core.AgentNotResumed:
		return "not resumed: its workspace ran already"
	default:
		return o.String()
	}
}

// planTense picks the word for a planned step or for one a restore walked.
func planTense(r core.RestoreResult) func(planned, done string) string {
	return func(planned, done string) string {
		if r.Planned() {
			return planned
		}
		return done
	}
}

// doneOp is a close a walk made and the wait confirmed, in the check a kept
// target has on the restore plan: done, nothing left to do.
func doneOp(th theme.Theme, word string) string {
	return th.Running.Render(th.Glyphs.Keep + " " + word)
}

// runOp is a close the walk runs or waits for, in the spinner's frame: not
// done yet, so neither the check nor the start a plan draws.
func runOp(th theme.Theme, word string) string {
	return th.NameDim.Render(th.Glyphs.Working + " " + word)
}

func startOp(th theme.Theme, word string) string {
	return th.Running.Render(th.Glyphs.Start + " " + word)
}
func keepOp(th theme.Theme, word string) string {
	return th.NameDim.Render(th.Glyphs.Keep + " " + word)
}
func skipOp(th theme.Theme, word string) string {
	return th.PathMissing.Render(th.Glyphs.Skip + " " + word)
}

// planOp is a close a plan holds: the step the user asked for, in the grey of
// a step not taken yet. In the yellow of skipOp a plan read as a list of
// warnings, and the one close that will not happen did not stand out.
func planOp(th theme.Theme, word string) string {
	return th.NameDim.Render(th.Glyphs.Close + " " + word)
}

// targetView is the survey's view of one target of a project.
func targetView(views []revier.ProjectView, project revier.ProjectName, target revier.TargetName) (revier.TargetView, bool) {
	for _, v := range views {
		if v.Project.Name != project {
			continue
		}
		for _, tv := range v.Targets {
			if tv.Name == target {
				return tv, true
			}
		}
	}
	return revier.TargetView{}, false
}

// liveAgents are the agents running in an instance of a project now, in the
// order the runtime lists them, which is the order a session records them in.
func liveAgents(views []revier.ProjectView, project revier.ProjectName, ref revier.TargetRef) []revier.AgentView {
	if ref.IsZero() {
		return nil
	}
	var out []revier.AgentView
	for _, v := range views {
		if v.Project.Name != project {
			continue
		}
		for _, a := range v.Agents {
			if a.Ref.Host == ref.Host && a.Ref.ID == ref.ID {
				out = append(out, a)
			}
		}
	}
	return out
}

// progressLine is the footer while a save or a restore runs, width wide. quits is
// keyMap.quits.
func (sc *sessionsScreen) progressLine(th theme.Theme, quits string, width int) string {
	if sc.restoring != "" {
		// A name has a third of the line, and no less than the id would take.
		title := ellipsis(sc.walked, max(width/3, lipgloss.Width(sc.restoring)))
		return th.Meta.Render(" " + sc.walk.line("restoring "+title+": ", quits, width-1))
	}
	return th.Meta.Render(" " + th.Glyphs.Working + " saving the projects open now…")
}
