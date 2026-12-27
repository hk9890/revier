package tui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/curtain"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// The shutdown confirm: where alt+q was pressed is what it shuts down, and it
// offers nothing wider. The sessions screen, whose bar has its button, shuts
// down every project; a project row that project, all of it, only its agents
// or only its targets with no agent; an agent row closes that agent, through
// the close del runs (close.go), and always asks. The pane shows the plan of
// the row under the cursor. The run saves the session when it changed and
// closes what the plan names, through app.Close, as `revier shutdown` does. A
// project's shutdown leaves the surface up to say what came of it, and so does a
// full one that left something open. One that did not says it briefly and quits,
// the popup included, so the next start offers the restore.

// shutdownBarKey opens the confirm.
const shutdownBarKey = "alt+q"

// quitAfterShutdown is how long the result of a full shutdown stays on the
// screen before the surface quits. Any key quits sooner.
const quitAfterShutdown = 1500 * time.Millisecond

// shutQuitMsg is the end of that wait.
type shutQuitMsg struct{}

type shutStep int

const (
	shutConfirm shutStep = iota
	shutDone
)

// projectParts are what of a project its shutdown closes, in the order of the
// confirm's rows.
var projectParts = []core.ShutdownScope{core.ShutdownAll, core.ShutdownAgents, core.ShutdownTargets}

// shutdown is the confirm while it is up.
type shutdown struct {
	step shutStep
	row  int
	list choiceList
	choiceView
	// whole is a shutdown of every project, all of each: the one the state
	// records. A del never sets it. Neither whole nor one is the shutdown of
	// project, whose rows are its parts.
	whole   bool
	project revier.ProjectName
	scope   core.ShutdownScope
	// planned is whether the plan's survey has answered, and plan is what it
	// found, over the projects it covered - the ones the recheck inside the
	// close surveys again. A project's shutdown keeps the plan of each part
	// in plans, and plan is the one of the row under the cursor.
	planned  bool
	planAt   time.Time // when the plan was made: a survey asked for before it is older
	projects []core.Project
	plan     []core.CloseStep
	plans    [][]core.CloseStep
	silent   string // silentOver of the plan's survey: with it, no step is not nothing open
	// pauses is what alt+p pauses when the plan ends an agent in a turn: the
	// confirm's own scope, offered only while its pause asks an agent
	// (offersPause). nil offers no pause: a target's close has no scope of
	// its own to pause.
	pauses  *core.PauseScope
	running bool
	walk    walk                // what the close that runs has reported, and its cancel
	record  *app.ShutdownRecord // the record of the close that runs, which app.Close writes only for a whole shutdown
	saved   string              // what the save before the close came to
	closed  core.Closed
	// waitEnded is a cancel that came after the last step was walked: it
	// ended only the wait, so what was still listed open may yet close.
	waitEnded bool
	quitting  bool   // a full shutdown is done: the surface quits on the next key or the wait
	waitsKey  bool   // that quit has no wait: the result says what stayed open
	back      screen // the screen the confirm was opened from, which Esc returns to; the surface for a close (one)

	// one is a close del, alt+del or alt+q on an agent row asked for
	// (close.go): of the project, or of its row when pick is set. It starts at
	// the confirm step, or runs with no step at all, and leaves the surface as
	// it was. drop deletes what the configuration holds of it once it is
	// closed. agent is alt+q's, which always asks.
	one   bool
	pick  core.CloseRow
	label string
	drop  bool
	agent bool
	// window is a close of one application's window, which can ask about
	// unsaved text and stay.
	window bool
}

// parts reports a project's shutdown, whose rows are its parts.
func (s *shutdown) parts() bool {
	return !s.whole && !s.one
}

// saves reports a close that saves the session first: alt+q's on the
// sessions screen and on a project, and del on a project. One row closed is
// no change of the session worth recording, and a project about to be
// deleted is no project a session can restore.
func (s *shutdown) saves() bool {
	return !s.one || (s.pick == core.CloseRow{} && !s.drop)
}

// plannedMsg is the plan of each row the confirm shows, for the shutdown it
// was asked for.
type plannedMsg struct {
	whole   bool
	project revier.ProjectName
	plans   [][]core.CloseStep
	silent  string // silentOver of the survey they come from
}

// shutdownMsg is a shutdown's answer. recheck is set instead when an agent
// of the plan turned busy after the plan was shown: the plan with its agents
// as they are now, and nothing closed. recorded is a full shutdown the state
// now records, which the surface quits after.
type shutdownMsg struct {
	saved    string
	closed   core.Closed
	recheck  []core.CloseStep
	err      error
	recorded bool
}

// openShutdown is the sessions screen's "shutdown" button, and alt+q there:
// every project.
func (m Model) openShutdown() (tea.Model, tea.Cmd) {
	return m.openShut(shutdown{whole: true, scope: core.ShutdownAll, pauses: &core.PauseScope{}})
}

// shutdownHere is alt+q on the surface: the agent of the agent row under the
// cursor, in the agent list or in the pane's Agents section, else the
// project under the cursor.
func (m Model) shutdownHere() (tea.Model, tea.Cmd) {
	if m.agents.shown {
		it, ok := m.agents.selected()
		if !ok {
			return m, nil
		}
		return m.planClose(agentClose(it, true))
	}
	v, ok := m.selected()
	if !ok {
		return m, nil
	}
	if m.focus == focusAgents {
		rows := m.agentRows()
		if m.acursor >= len(rows) {
			return m, nil
		}
		return m.planClose(agentClose(rows[m.acursor].agentItem, true))
	}
	name := v.Project.Name
	return m.openShut(shutdown{project: name, scope: core.ShutdownAll, pauses: &core.PauseScope{Project: name}})
}

// openShut puts up the confirm of s over the screen it is opened from, which
// Esc goes back to, and surveys for its plan.
func (m Model) openShut(s shutdown) (tea.Model, tea.Cmd) {
	if m.err = m.refuseSave(); m.err != nil {
		return m, nil
	}
	m.toList()
	s.back = m.screen
	*m.shut = s
	m.screen = m.shut
	m.body.SetYOffset(0)
	return m, m.shut.survey(m.core, m.projects)
}

// refuseSave refuses a close that saves the session first while a save runs.
// A restore or another close that runs holds every press (lockedKey), so
// none of them gets here.
func (m Model) refuseSave() error {
	if m.sessions.saving {
		return errors.New("a save is still running; shut down once it is done")
	}
	return nil
}

// choices are the confirm's rows, the last one Cancel. A row whose plan ends
// an agent in a turn says it closes anyway.
func (s *shutdown) choices() []string {
	var rows []string
	switch {
	case s.one:
		rows = []string{s.verb()}
	case s.whole:
		rows = []string{"Shut down every project"}
	default:
		rows = []string{"Shut down " + string(s.project), "Only its agents", "Only targets with no agent"}
	}
	for i := range rows {
		if len(core.Busy(s.planOf(i))) > 0 {
			rows[i] += " anyway"
		}
	}
	return append(rows, "Cancel")
}

// planOf is the plan of the confirm's row i.
func (s *shutdown) planOf(i int) []core.CloseStep {
	if s.parts() && i < len(s.plans) {
		return s.plans[i]
	}
	return s.plan
}

// cancelRow is the row of Cancel, under the rows that close something: the
// parts of a project, or the one of any other close.
func (s *shutdown) cancelRow() int {
	if s.parts() {
		return len(projectParts)
	}
	return 1
}

// startRow is the row the confirm's cursor starts on: Cancel when the plan
// ends an agent in a turn, as after the recheck, so that a quick Enter keeps
// it; else the first.
func (s *shutdown) startRow() int {
	if len(core.Busy(s.plan)) > 0 {
		return s.cancelRow()
	}
	return 0
}

// rows is how many rows the confirm offers.
func (s *shutdown) rows() int {
	if s.step == shutConfirm && s.planned && len(s.planOf(0)) > 0 {
		return s.cancelRow() + 1
	}
	return 0
}

// move moves the cursor by, and the plan in view follows it to a
// project's part. Cancel keeps the plan last shown, and so does every step
// but the confirm's choice: the result shows the plan that ran. A scrolled
// body goes back to the cursor, and stays where it is with no row to choose.
func (s *shutdown) move(by int) {
	if s.rows() == 0 {
		return
	}
	s.choiceView = choiceView{}
	s.row = min(max(s.row+by, 0), max(s.rows()-1, 0))
	if s.step == shutConfirm && !s.running && s.parts() && s.row < len(s.plans) {
		s.plan, s.scope = s.plans[s.row], projectParts[s.row]
	}
}

// offersPause reports a confirm with a plan that ends an agent in a turn and a
// scope to pause first, whose pause asks at least one agent: agents a pause
// skips, it cannot ask.
func (s *shutdown) offersPause(sf surface, plan []core.CloseStep) bool {
	return s.pauses != nil && s.step == shutConfirm && s.planned && !s.running && len(core.Busy(plan)) > 0 &&
		sf.settled.Surveyed && pauseAsks(sf.core.PausePlan(sf.report, *s.pauses)) > 0
}

// help is the confirm's footer: its rows' keys, and alt+p while it
// offers the pause, and the page keys while the body is longer than the
// screen. They stand behind esc, so a footer too narrow for all of them drops
// the page keys and keeps the way back. A part with nothing to close offers no
// Enter. With no row to choose, as on its result or with nothing to close, only
// the way back and the page keys, and after a full shutdown the quit, which any
// key is.
func (s *shutdown) help(sf surface) []key.Binding {
	if s.quitting {
		return []key.Binding{helpKey("any key", sf.keys.Quit.Help().Desc)}
	}
	var keys []key.Binding
	if s.rows() > 0 {
		enter := "shut down"
		switch {
		case s.row == s.cancelRow():
			enter = "back"
		case s.one:
			enter = strings.ToLower(s.verb())
		}
		keys = append(keys, helpKey("↑↓", "choose"))
		if s.row == s.cancelRow() || len(s.plan) > 0 {
			keys = append(keys, helpKey("enter", enter))
		}
	}
	if s.offersPause(sf, s.plan) {
		keys = append(keys, helpKey(pauseKey, "pause first"))
	}
	keys = append(keys, helpKey("esc", "back"))
	if sf.scrolls {
		keys = append(keys, helpKey("pgup/pgdown", "scroll"))
	}
	return append(keys, sf.keys.Quit)
}

// pausesFirst is alt+p on a confirm that offers it: the confirm goes, and
// the pause confirm of the same scope stands over the screen it was opened
// from.
type pausesFirst struct {
	scope core.PauseScope
	label string // shutdown.label, which names the agent of a close of one
	to    screen
}

func (p pausesFirst) apply(m *Model) tea.Cmd {
	m.screen = p.to
	return m.becomes(m.openPause(p.scope, p.label))
}

// shutLeft is the confirm left, back to the screen it was opened from. The
// sessions screen is read again: the shutdown may have saved one.
type shutLeft struct{ to screen }

func (l shutLeft) apply(m *Model) tea.Cmd {
	m.screen = l.to
	if l.to == m.sessions {
		m.err = m.sessions.open(m.stateRoot, *m.theme, "")
	}
	return nil
}

// quits ends the surface as Model.quit does, the curtains with it.
type quits struct{}

func (quits) apply(m *Model) tea.Cmd { return m.quit() }

// key is every press on the confirm. A shutdown that runs never gets here:
// the surface holds every press but its cancel (lockedKey). The page keys
// scroll a body longer than the screen, as the plan under the choices is on a
// terminal with no pane.
func (s *shutdown) key(sf surface, msg keyPress) (outcome, tea.Cmd) {
	if s.quitting {
		return outcome{err: sf.err, then: quits{}}, nil
	}
	var res outcome
	switch {
	case key.Matches(msg, sf.keys.Quit):
		s.declined()
		res.then = quits{}
	case key.Matches(msg, sf.keys.Back):
		res.then = s.leave()
	case key.Matches(msg, sf.keys.Up):
		s.move(-1)
	case key.Matches(msg, sf.keys.Down):
		s.move(1)
	case key.Matches(msg, sf.keys.Enter):
		if text, at := s.text(sf); s.rows() > 0 && !choiceShown(text, sf.offset, at, sf.room) {
			s.choiceView = choiceView{}
			return res, nil
		}
		return s.enter(sf), nil
	case key.Matches(msg, sf.keys.Pause) && s.offersPause(sf, s.plan):
		s.declined()
		res.then = pausesFirst{scope: *s.pauses, label: s.label, to: s.back}
		*s = shutdown{}
	default:
		s.reading = true
		res.scroll, _ = sf.keys.move(msg, func(int) int { return sf.page })
	}
	return res, nil
}

// declined writes the closing line of a close left at its confirm unrun, by
// Esc, its Cancel row, a raise of the popup, a quit, or alt+p, which leaves it
// for the pause confirm: its survey wrote one, and nothing else ends it. It
// is written for every close that asks: a shutdown, a project's close, a
// close a del picked, and alt+q's close of one agent. project is empty for a
// full shutdown. planned false is a survey that had not answered, whose line
// comes after this one; target is the target row a del picked, empty for a
// project and for an agent; steps counts the plan.
func (s *shutdown) declined() {
	if s.step != shutConfirm || s.running {
		return
	}
	slog.Info("shutdown declined", "project", s.project, "target", s.pick.Target, "planned", s.planned, "steps", len(s.plan))
}

// leave is Esc: back to the screen the confirm was opened from.
func (s *shutdown) leave() effect {
	s.declined()
	left := shutLeft{to: s.back}
	if s.one {
		*s = shutdown{}
	}
	return left
}

// enter takes the row under the cursor: Cancel goes back, and a row with a
// plan runs it.
func (s *shutdown) enter(sf surface) outcome {
	switch {
	case s.step != shutConfirm || s.rows() == 0:
		return outcome{}
	case s.row == s.cancelRow():
		return outcome{then: s.leave()}
	case len(s.plan) == 0:
		return outcome{}
	}
	return outcome{then: s.run(sf, true)}
}

// survey surveys what is open now, and makes the plan of each of the
// confirm's rows from it. The close keeps none of the survey's time: each of
// its phases runs on a budget of its own, counted from where it starts. The surface's own surveys make them again (refresh).
func (s *shutdown) survey(c *core.Core, projects []core.Project) tea.Cmd {
	s.projects = projects
	of := *s
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), hostWait)
		defer cancel()
		r := c.Survey(ctx, projects)
		return plannedMsg{whole: of.whole, project: of.project, plans: of.plansOf(c, r), silent: silentOver(c, r, of.project)}
	}
}

// plansOf is the plan of each of the confirm's rows that closes something, as
// a survey finds it.
func (s *shutdown) plansOf(c *core.Core, r core.Report) [][]core.CloseStep {
	switch {
	case s.parts():
		var plans [][]core.CloseStep
		for _, scope := range projectParts {
			plans = append(plans, c.ShutdownPlan(r, s.project, scope))
		}
		return plans
	case s.pick != core.CloseRow{}:
		return [][]core.CloseStep{c.ClosePlan(r, s.project, s.pick)}
	}
	return [][]core.CloseStep{c.ShutdownPlan(r, s.project, core.ShutdownAll)}
}

// refresh makes the plan again from the surface's survey, which was asked for
// at asked over projects, so that the question, the choices and the pane say
// what the agents do now. The cursor keeps its row, and goes to Cancel when the
// plan now ends an agent in a turn that it did not before: an Enter on its way
// was for the plan without it.
//
// A plan keeps standing over a survey asked for before it was made, and over
// one in which a host of its steps did not answer: such a host is unknown, not
// empty (decisions/0206). So does the plan of a delete whose project closed
// meanwhile: there is nothing left to close, and the delete still runs.
func (s *shutdown) refresh(c *core.Core, r core.Report, asked time.Time, projects []core.Project) {
	if s.step != shutConfirm || !s.planned || s.running || asked.Before(s.planAt) {
		return
	}
	for _, step := range s.planOf(0) {
		if r.Failed[step.Ref.Host] != nil {
			return
		}
	}
	plans := s.plansOf(c, r)
	if s.drop && len(plans[0]) == 0 {
		return
	}
	had, before := s.rows() > 0, busyAgents(s.plan)
	if (s.pick == core.CloseRow{}) {
		s.projects = projects
	}
	s.planAt, s.plans, s.plan, s.silent = asked, plans, plans[0], silentOver(c, r, s.project)
	if i := slices.Index(projectParts, s.scope); s.parts() {
		s.plan = plans[i]
	}
	turned := false
	for agent := range busyAgents(s.plan) {
		turned = turned || !before[agent]
	}
	switch {
	case !had:
		s.row = s.startRow()
	case turned:
		s.row, s.choiceView = s.cancelRow(), choiceView{}
	}
}

// works reports a confirm whose plan in view ends an agent in a turn.
func (s *shutdown) works() bool {
	return s.step == shutConfirm && slices.ContainsFunc(s.plan, func(step core.CloseStep) bool {
		return slices.ContainsFunc(step.Agents, func(a revier.AgentView) bool { return a.State.Status == revier.StatusWorking })
	})
}

// busyAgents are the agents a plan ends in a turn, each by its panel.
func busyAgents(plan []core.CloseStep) map[stepKey]bool {
	busy := map[stepKey]bool{}
	for _, step := range plan {
		for _, a := range step.BusyAgents() {
			busy[stepKey{host: a.Ref.Host, id: a.Ref.ID, panel: a.Panel}] = true
		}
	}
	return busy
}

// openUnsaid is what an empty plan comes to where silent, a host that did not
// answer, is why: what is open is unknown, and not nothing (decisions/0206).
func openUnsaid(silent string) string { return silent + ", so what is open is unknown" }

// planned takes the plan's survey. An answer for a confirm that has gone, or
// for another shutdown than the one it shows, is dropped. A confirm under the
// logs screen has not gone.
func (m Model) planned(msg plannedMsg) (tea.Model, tea.Cmd) {
	s := m.shut
	if m.under() != m.shut || s.step != shutConfirm || s.planned || s.one ||
		msg.whole != s.whole || msg.project != s.project {
		return m, nil
	}
	s.takePlans(msg.plans)
	s.silent = msg.silent
	return m, nil
}

// takePlans is the survey's plan of each of the confirm's rows, with the
// cursor on the row it starts on.
func (s *shutdown) takePlans(plans [][]core.CloseStep) {
	s.planned, s.planAt, s.plans, s.plan, s.scope = true, time.Now(), plans, plans[0], core.ShutdownAll
	s.row = s.startRow()
}

// run saves the session when it changed and closes what the plan names.
// Confirming a plan that already names a busy agent is the TUI's --force; every
// other close is refused by app.Close when one of the plan's agents turned busy
// since the plan was drawn, and the confirm shows the plan again with the agents
// that refused it.
//
// Only the plan the confirm drew goes in. Every close, the forced one too,
// reads the agents again inside app.Close, and the order and the session
// it saves come off that reading rather than off the listing the plan was
// drawn from.
func (s *shutdown) run(sf surface, confirmed bool) effect {
	s.running = true
	plan := s.plan
	// The recheck, the save, a report before and after each step, and the
	// wait.
	w, progress, cancelled := startWalk(core.PhaseRecheck, 3+2*len(plan))
	// Only a full shutdown runs under the curtains.
	if s.whole {
		rows, steps := closeRows(plan)
		w.curtain = newCurtain(sf.curtain, "shutdown", rows, steps)
	}
	if s.window {
		w.window, w.clock = plan[0].Name(), sf.now
	}
	s.walk = w
	c, run, argv := sf.core, w.curtain, sf.curtain
	// The confirm holds the record to abandon it on the second ctrl+c;
	// app.Close decides whether it is written.
	s.record = app.NewShutdownRecord(c, sf.stateRoot)
	req := app.CloseRequest{
		Core: c, StateRoot: sf.stateRoot, Plan: plan, Projects: s.projects,
		Project: s.project, Scope: s.scope, Force: confirmed && len(core.Busy(plan)) > 0,
		Save: s.saves(), Wait: sf.closeWait, Record: s.record,
		Progress: func(p core.Progress) {
			run.take(p)
			progress <- p
		},
	}
	closing := func() tea.Msg {
		defer close(progress)
		defer w.cancel()
		run.open(c, argv)
		// No deadline over the close: each phase bounds its own, and once a
		// deadline laid over the cancel passed, a ctrl+c would no longer
		// reach the walk.
		res, err := app.Close(cancelled, req)
		answer := closeAnswer(res, err)
		if answer.err == nil && answer.recheck == nil && req.Save {
			answer.saved = savedNote(res.Save)
		}
		return answer
	}
	return closes{closing: closing, walk: w}
}

// closes is the close that runs, and beside it the spinner and the wait on
// what its walk reports.
type closes struct {
	closing tea.Cmd
	walk    walk
}

func (c closes) apply(m *Model) tea.Cmd {
	// The close goes first in the batch: run in order, as the tests run a
	// batch, the wait would otherwise block on a channel nothing writes yet.
	return tea.Batch(c.closing, m.startSpin(), waitProgress(c.walk.progress), waitCurtain(c.walk.curtain))
}

// closeAnswer is what a close came to, as the confirm reads it: the refusal
// carries the rechecked plan, so the surface shows it rather than an error
// alone.
func closeAnswer(res app.CloseResult, err error) shutdownMsg {
	switch {
	case res.Refused != nil:
		return shutdownMsg{recheck: res.Refused}
	case err != nil:
		return shutdownMsg{err: fmt.Errorf("%w; nothing closed", err)}
	}
	return shutdownMsg{closed: res.Closed, recorded: res.Recorded}
}

// complete is the result of a shutdown that closed all it planned, under the
// line that names the project (outcome). Only a shutdown of every project leaves
// nothing open, so only it says that it is safe to leave.
func (s *shutdown) complete() string {
	if s.whole {
		return "Shutdown complete: closed " + s.closed.Closes() + ". It is safe to leave."
	}
	return "Closed " + s.closed.Closes() + "."
}

// outcome is how the shutdown ended, in width cells: a project's name gives way
// from its middle, so that what came of it stays whole.
func (s *shutdown) outcome(width int) string {
	_, open, failed := s.closed.Counts()
	switch {
	case s.walk.cancelled:
		return "Shutdown cancelled"
	case open+failed > 0:
		return "Shutdown finished with problems"
	case s.whole:
		return "Every project is shut down"
	}
	said := " is shut down"
	switch s.scope {
	case core.ShutdownAgents:
		said = ": agents closed"
	case core.ShutdownTargets:
		said = ": targets with no agent closed"
	}
	return elide(string(s.project), max(width-lipgloss.Width(said), minTitleName)) + said
}

// savedNote is what the save before a close came to, as the result says it.
// The save is skipped when the recheck left nothing to close, so the result
// says why rather than showing a blank line.
func savedNote(s *app.Saved) string {
	switch {
	case s == nil:
		return "nothing closed, so nothing was saved"
	case s.New:
		return "saved as session " + sessionTitle(s.Session)
	case s.Session.ID != "":
		return "session " + sessionTitle(s.Session) + " already holds what was open"
	}
	return "nothing open to save"
}

// shutDown takes a shutdown's answer: the result is the pane's and the
// result screen's, a step that did not close included. The timer's next survey shows what
// closed; starting one here would add a second survey-tick chain that never
// ends, as it would for actedMsg.
func (m Model) shutDown(msg shutdownMsg) (tea.Model, tea.Cmd) {
	s := m.shut
	s.running = false
	// A cancel before the first close fails the save on the context it
	// ended; the user's word for that is the cancel. Any other failure is
	// said as it came.
	cancelled := s.walk.cancelled && errors.Is(msg.err, context.Canceled)
	if cancelled {
		msg.err = errors.New("cancelled; nothing closed")
	}
	if msg.recheck != nil {
		m.err = errors.New("an agent turned busy since the plan was shown; nothing closed")
		s.asksAgain(msg.recheck)
		m.screen = m.shut
		m.body.SetYOffset(0)
		return m, s.walk.curtain.finish(m.core, curtain.End{Title: "Shutdown stopped", Summary: m.err.Error()}, m.curtainLift, s.walk.curtain.back(m.core, m.popup))
	}
	if s.one {
		return m.closed(msg, cancelled)
	}
	if msg.err != nil {
		m.err = msg.err
		if !cancelled {
			m.err = fail("shutdown", "", msg.err)
		}
		return m, s.walk.curtain.finish(m.core, failedEnd(cancelled, msg.err), m.curtainLift, s.walk.curtain.back(m.core, m.popup))
	}
	s.step, s.row, s.choiceView, s.saved, s.closed = shutDone, 0, choiceView{}, msg.saved, msg.closed
	m.sessions.back = nil
	// A cancel that came after the last step was walked left no step
	// unreached: it can only have ended the wait, so the result is that of a
	// shutdown nobody cancelled, with what was still listed open, and a full
	// one quits.
	if s.walk.cancelled && len(s.unreached()) == 0 {
		s.walk.cancelled, s.waitEnded = false, true
	}
	// A full shutdown leaves nothing to come back to: the surface says what
	// it did and quits, the popup too, so the next start is a cold one that
	// offers the restore.
	var quit tea.Cmd
	if msg.recorded && !s.walk.cancelled {
		s.quitting = true
		quit = tea.Tick(m.quitWait, func(time.Time) tea.Msg { return shutQuitMsg{} })
	}
	// The wait after the closes marks a step still open after its report.
	s.walk.curtain.settle(s.closed)
	end := shutdownEnd(s.closed, len(s.unreached()), s.walk.cancelled)
	switch {
	case quit == nil:
		return m, s.walk.curtain.finish(m.core, end, m.curtainLift, s.walk.curtain.back(m.core, m.popup))
	case end.OK:
		// The quit counts from the end, beside the curtains' lift: it ends
		// them too.
		return m, tea.Batch(quit, s.walk.curtain.finish(m.core, end, m.curtainLift, nil))
	case !s.walk.curtain.up():
		// An agent's workspace stayed open: the result says so until a key, which
		// quits.
		s.waitsKey = true
		return m, nil
	}
	// The summary of what went wrong stays until the user closed it, and the
	// quit counts from then.
	return m, s.walk.curtain.finish(m.core, end, m.curtainLift, quit)
}

// asksAgain puts the confirm's question again over the plan a close refused.
// The cursor lands on Cancel: the close it refused is one keypress away, and
// that press is the force, not a second Enter nobody aimed. A del that closed
// at once asks here instead, so its second press is the force too. That force
// surveys again like any other close, so it carries no listing from here.
func (s *shutdown) asksAgain(plan []core.CloseStep) {
	s.plan, s.planAt, s.step = plan, time.Now(), shutConfirm
	if i := slices.Index(projectParts, s.scope); s.parts() && i < len(s.plans) {
		s.plans[i] = plan
	}
	s.row = s.cancelRow()
	s.choiceView = choiceView{}
}

// shutQuit is the end of the wait after a full shutdown.
func (m Model) shutQuit() (tea.Model, tea.Cmd) {
	if !m.shut.quitting {
		return m, nil
	}
	return m, m.quit()
}

// notReached says how much of a cancelled close was left open.
func (s *shutdown) notReached() string {
	return "cancelled: " + core.Count(len(s.unreached()), "step") + " not reached"
}

// unreached are the steps of the plan a close never walked, which a cancel
// leaves open. The close walks the steps in an order of its own, so a step
// is found by what it closes, not by its place.
func (s *shutdown) unreached() []core.CloseStep {
	walked := make(map[stepKey]bool, len(s.closed))
	for _, r := range s.closed {
		walked[closeKey(r.CloseStep)] = true
	}
	var out []core.CloseStep
	for _, step := range s.plan {
		if !walked[closeKey(step)] {
			out = append(out, step)
		}
	}
	return out
}

// stepKey is a step of a walk by what it closes or opens. Its place and its
// name can change between the plan and the walk: the recheck renames an agent
// panel whose agent exited or could not be read.
type stepKey struct {
	project revier.ProjectName
	target  revier.TargetName
	host    string
	id      string
	panel   revier.PanelID
}

// closeKey is a close step by what it closes.
func closeKey(c core.CloseStep) stepKey {
	return stepKey{c.Project, c.Target, c.Ref.Host, c.Ref.ID, c.Panel}
}

// shape is a text with the plan in the pane.
func (s *shutdown) shape() shape {
	return shape{pane: s.detail, at: s.list.at}
}

func (s *shutdown) header(sf surface) header {
	title := "Shutdown"
	if s.one {
		title = "Close"
	}
	return header{title: title, subtitle: " " + sf.theme.Meta.Render(s.question(sf.list-2))}
}

// body is the choices. With no pane, the plan under them can be longer than
// the body. The offset is the reader's once a wheel or a page key moved it, as
// on the pause confirm; until then the cursor's row is in view, with a line
// under it for the mark.
func (s *shutdown) body(sf surface) bodyText {
	text, at := s.text(sf)
	return bodyText{text: text, offset: s.offset(sf, text, at), more: true}
}

// mouse is the wheel, which scrolls the body, and a click on a choice, which
// puts the cursor on it. The second one of a double click is Enter, unless a
// survey took the cursor off the choice since the first. Each holds the body
// where it is, so the second click finds the row the first one did.
func (s *shutdown) mouse(sf surface, p pointing) (outcome, tea.Cmd) {
	if p.over.kind != hoverChoice {
		s.reading = true
		return outcome{err: sf.err, scroll: p.wheel}, nil
	}
	enter := p.twice && s.row == p.over.index
	s.move(p.over.index - s.row)
	s.choiceView = heldChoice
	if enter {
		return s.enter(sf), nil
	}
	return outcome{err: sf.err}, nil
}

// question is what the confirm asks, or how the shutdown ended, on the line over
// the rule, which has width cells for it.
func (s *shutdown) question(width int) string {
	switch {
	case s.running && s.one:
		return "Closing " + s.title() + ": wait until it ends"
	case s.running:
		return "Shutting down: wait until it ends"
	case s.one:
		return s.closeTitle()
	}
	switch {
	case s.step == shutDone:
		return s.outcome(width)
	case s.whole:
		return "Shut down every project?"
	}
	return "Shut down " + string(s.project) + "?"
}

// text is the confirm's rows, in the list's place, and the line the cursor is
// on, 0 where there is no cursor.
func (s *shutdown) text(sf surface) (string, int) {
	th, w := sf.theme, sf.list
	say := func(st lipgloss.Style, text string) string {
		return sayIn(st, text, w)
	}
	s.list = choiceList{}
	switch s.step {
	case shutConfirm:
		switch {
		case s.running:
			// The footer says how to stop it.
			return say(th.Meta, s.walk.now()), 0
		case !s.planned:
			return say(th.Meta, "surveying"), 0
		case s.rows() == 0 && s.silent != "":
			return say(th.NameDim, openUnsaid(s.silent)+"."), 0
		case s.rows() == 0:
			return say(th.NameDim, "Nothing to close."), 0
		}
		ask := s.ends(sf)
		at := lineCount(ask) + s.row
		ask = s.list.draw(sf, ask, s.choices(), s.row, -1)
		// With no pane beside the list, the plan the pane would show goes
		// under the choices, a line a project.
		if sf.pane <= 0 {
			ask += "\n\n" + shortPlan(sf.spun, s.plan, w)
		}
		return ask, at
	case shutDone:
		_, open, failed := s.closed.Counts()
		var unreached []core.CloseStep
		if s.walk.cancelled {
			unreached = s.unreached()
		}
		result, style := s.closed.Summary(len(unreached)), th.Attention
		if open+failed+len(unreached) == 0 {
			result, style = s.complete(), th.Running
		}
		done := say(style, result)
		if s.waitEnded && open > 0 {
			done += "\n" + say(th.Meta, "cancelled while waiting; they may still close")
		}
		done += "\n" + say(th.Meta, s.saved)
		if pending := s.closed.Pending(); s.walk.cancelled && pending > 0 {
			done += "\n" + say(th.Meta, core.Count(pending, "step")+" asked to close may still close")
		}
		if s.quitting {
			quits := "revier " + sf.keys.quits()
			if s.waitsKey {
				quits = "press any key to quit"
				if sf.keys.returns != "" {
					quits = "press any key to go back"
				}
			}
			done += "\n\n" + say(th.NameDim, quits+"; the next start offers the restore")
		}
		// With no pane beside the result, the steps the pane would show open
		// go under it.
		if left := s.shortLeft(th, w); sf.pane <= 0 && left != "" {
			done += "\n\n" + left
		}
		return done, 0
	}
	return "", 0
}

// ends is the lines over the choices, which count the agents that the plan in
// view ends in a turn: in the choice's label a narrow list cut the count before
// its last words. They are none while no row ends one. Otherwise they are as
// many for every row, so that no choice moves as the cursor does.
func (s *shutdown) ends(sf surface) string {
	of := func(plan []core.CloseStep) string {
		busy := core.Busy(plan)
		if len(busy) == 0 {
			return ""
		}
		line := styledWords(sf.theme.Attention, busyLine(busy))
		if s.offersPause(sf, plan) {
			line += " " + styledWords(sf.theme.Help, "· "+pauseKey+" pause first")
		}
		return sayIn(sf.theme.Attention, line, sf.list) + "\n"
	}
	none := sayIn(sf.theme.Meta, "ends no agent in a turn", sf.list) + "\n"
	tallest, busy := 0, false
	for i := range s.cancelRow() {
		said := of(s.planOf(i))
		busy = busy || said != ""
		if said == "" {
			said = none
		}
		tallest = max(tallest, lineCount(said))
	}
	if !busy {
		return ""
	}
	said := of(s.plan)
	if said == "" {
		said = none
	}
	return said + strings.Repeat("\n", tallest-lineCount(said))
}

// shortPlan is the plan on a terminal too narrow for the pane: a line a
// project, its name and the steps that close (shortRow), and under it each agent
// the close ends in a turn, by its state.
func shortPlan(th theme.Theme, plan []core.CloseStep, w int) string {
	var lines []string
	for i := 0; i < len(plan); {
		project := plan[i].Project
		var names []string
		var busy []revier.AgentView
		for ; i < len(plan) && plan[i].Project == project; i++ {
			names = append(names, plan[i].Name())
			busy = append(busy, plan[i].BusyAgents()...)
		}
		lines = append(lines, shortRow(th, project, strings.Join(names, ", "), w, th.Path))
		for _, a := range busy {
			lines = append(lines, "   "+th.ProjectName.Render(a.State.Harness)+" "+statusStyle(th, a.State.Status).Render(statusLabel(th, a.State.Status)))
		}
	}
	return strings.Join(lines, "\n")
}

// shortRow is a project's line where there is no pane: its name, and beside it
// what is said of it. A name that leaves that less than half of the line has it
// on lines of its own, or its words broke in a column a few cells wide.
func shortRow(th theme.Theme, project revier.ProjectName, said string, w int, style lipgloss.Style) string {
	name := string(project) + ": "
	if lipgloss.Width(name) <= w/2 || lipgloss.Width(name+said) < w {
		return hang(" "+th.ProjectName.Render(name), said, w, style)
	}
	return " " + th.ProjectName.Render(elide(string(project), w-3)+":") + "\n" + hang(strings.Repeat(" ", planRestIndent), said, w-1, style)
}

// shortLeft is what the shutdown left open, on a terminal too narrow for the
// pane: a line a project, with the steps that did not close and why.
func (s *shutdown) shortLeft(th theme.Theme, w int) string {
	type reason struct {
		why   string
		steps []string
	}
	var order []revier.ProjectName
	left := map[revier.ProjectName][]reason{}
	add := func(step core.CloseStep, why string) {
		reasons, named := left[step.Project]
		if !named {
			order = append(order, step.Project)
		}
		i := slices.IndexFunc(reasons, func(r reason) bool { return r.why == why })
		if i < 0 {
			i, reasons = len(reasons), append(reasons, reason{why: why})
		}
		reasons[i].steps = append(reasons[i].steps, step.Name())
		left[step.Project] = reasons
	}
	for _, r := range s.closed {
		if r.Err != nil || r.Open || r.Action.Leaves() {
			add(r.CloseStep, r.Note())
		}
	}
	if s.walk.cancelled {
		for _, step := range s.unreached() {
			add(step, "not reached")
		}
	}
	var lines []string
	for _, project := range order {
		var said []string
		for _, r := range left[project] {
			said = append(said, fmt.Sprintf("%s (%s)", strings.Join(r.steps, ", "), r.why))
		}
		lines = append(lines, shortRow(th, project, strings.Join(said, "; "), w, th.PathMissing))
	}
	return strings.Join(lines, "\n")
}

// styledWords is text with each word drawn in st on its own, so that a line
// of words in two styles still wraps between words.
func styledWords(st lipgloss.Style, text string) string {
	words := strings.Fields(text)
	for i, w := range words {
		words[i] = st.Render(w)
	}
	return strings.Join(words, " ")
}

// busyLine counts the agents a close would end, as "3 working · 1 needs you":
// an agent blocked on an answer is one that needs you, as the top bar says.
func busyLine(steps []core.CloseStep) string {
	var words []string
	for _, s := range steps {
		words = append(words, busyWords(s)...)
	}
	return countWords(words)
}

// busyWords is a word for each agent a step ends in a turn.
func busyWords(s core.CloseStep) []string {
	var words []string
	for _, a := range s.BusyAgents() {
		word := mustAnswer
		if a.State.Status == revier.StatusWorking {
			word = mustWorking
		}
		words = append(words, word)
	}
	return words
}

// detail is the pane: the plan to confirm, or what the shutdown came
// to, one row a step, grouped by project. A plan or a walk taller than the
// pane folds and counts its projects to fit, as a restore's does (fitPlan),
// so what runs now, and the note under a plan, stay in view.
func (s *shutdown) detail(sf surface) string {
	th, w := sf.spun, sf.pane
	var b strings.Builder
	// fit writes the projects in the lines the pane has left over tail.
	fit := func(blocks []planBlock, tail string, fromEnd bool) {
		b.WriteString(fitPlan(th, blocks, planRoom(sf, b.String(), tail), w, fromEnd) + tail)
	}
	// A walk's rows carry no state, so every step's name shares the column.
	names := make([]string, len(s.plan))
	for i, step := range s.plan {
		names[i] = step.Name()
	}
	walked := planColumn(names, w)
	// Until the wait after the closes has confirmed them, a step the walk
	// asked to close is waited for, not closed.
	closedRows := func(blocks *stepBlocks, closed core.Closed, confirmed bool) {
		for _, r := range closed {
			op, rest := doneOp(th, "closed"), ""
			var must []string
			switch {
			case r.Err != nil:
				op, rest, must = skipOp(th, "open"), r.Note(), []string{mustFailed}
			case r.Open || r.Action.Leaves():
				op, rest, must = skipOp(th, "open"), r.Note(), []string{mustOpen}
			case !confirmed:
				op = runOp(th, "waiting")
			}
			blocks.add(r.Project, r.Name(), op, planRow(th, op, r.Name(), "", rest, th.PathMissing, walked, w), rest == "", must...)
		}
	}
	switch {
	case s.running:
		// The steps done, then the one that runs: a host that hangs on a
		// close is the step left on the screen, so a cut takes the first
		// projects.
		b.WriteString(paneHeading(th, "Closing", w))
		blocks := newPlanBlocks(th, s.plan, w)
		closedRows(blocks, s.walk.closed, false)
		left := len(s.plan) - len(s.walk.closed)
		p := s.walk.last
		if p.Phase == core.PhaseClose && !p.Done {
			op := runOp(th, "closing")
			blocks.add(p.Closed.Project, p.Label, op, planRow(th, op, p.Label, "", "", th.Path, walked, w), false, mustRunning)
			left--
		}
		tail := ""
		switch {
		case p.Phase == core.PhaseWait:
			tail = hang("", "\n"+s.walk.waiting(), w, th.Meta) + "\n"
		case left > 0:
			tail = hang("", "\n"+core.Count(left, "step")+" to go", w, th.Meta) + "\n"
		}
		fit(blocks.done(), tail, true)
	case s.step == shutDone:
		b.WriteString(paneHeading(th, "Result", w))
		blocks := newPlanBlocks(th, s.plan, w)
		closedRows(blocks, s.closed, true)
		if s.walk.cancelled {
			for _, step := range s.unreached() {
				op := skipOp(th, "open")
				blocks.add(step.Project, step.Name()+" not reached", op, planRow(th, op, step.Name(), "", "not reached", th.PathMissing, walked, w), true)
			}
		}
		fit(blocks.done(), "", false)
	case s.step == shutConfirm && s.planned && s.rows() == 0 && s.silent == "":
		// The list's place says that there is nothing to close.
	case s.step == shutConfirm && s.planned:
		header := "Shutdown plan"
		if s.one {
			header = "Close plan"
		}
		b.WriteString(paneHeading(th, header, w))
		if len(s.plan) == 0 {
			none := "nothing to close"
			if s.silent != "" {
				none = openUnsaid(s.silent)
			}
			b.WriteString(hang("", none, w, th.Meta) + "\n")
		}
		// A path goes on lines of its own, broken after its slashes: inside
		// the sentence it broke at a hyphen in a directory's name.
		note := func(text, path string) string {
			return hang("", "\n"+text, w, th.Meta) + "\n" + hangLines("", wrapPath(path, w), th.Path) + "\n"
		}
		tail := ""
		switch {
		case len(s.plan) == 0:
		case s.saves():
			tail = note("the session is saved first when it changed, in", config.ContractHome(session.Dir(sf.stateRoot)))
		case s.drop:
			verb, file := dropNote(sf.projects, s.project, s.pick.Target)
			tail = note("then "+verb, file)
		}
		fit(s.planBlocks(th, w), tail, false)
	default:
		b.WriteString(hang("", "Saves the session when it changed, then closes what the plan names.", w, th.Meta) + "\n")
	}
	return b.String()
}

// planBlocks is the plan to confirm, a block a project: each step, and each
// agent it ends with its state. An agent at rest needs no reading, and one the
// close ends in a turn must be read.
func (s *shutdown) planBlocks(th theme.Theme, w int) []planBlock {
	// Only the rows with a state share the column. A target's step has none,
	// and its name runs on.
	var stated []string
	for _, step := range s.plan {
		if ownAgent(step) != nil {
			stated = append(stated, step.Name())
			continue
		}
		for _, a := range step.Agents {
			stated = append(stated, a.State.Harness)
		}
	}
	column := planColumn(stated, w)
	blocks := newPlanBlocks(th, s.plan, w)
	for _, step := range s.plan {
		op := planOp(th, "close")
		state := func(a revier.AgentView) string {
			return statusStyle(th, a.State.Status).Render(statusLabel(th, a.State.Status))
		}
		atRest := !slices.ContainsFunc(step.Agents, func(a revier.AgentView) bool {
			switch a.State.Status {
			case revier.StatusIdle, revier.StatusDone, revier.StatusUnknown:
				return false
			}
			return true
		})
		var rows string
		// A step that closes one agent's own panel is that agent: its state
		// goes on the step's row, which named it once already.
		if own := ownAgent(step); own != nil {
			rows = planRow(th, op, step.Name(), state(*own), own.State.Activity, th.Path, column, w)
		} else {
			rows = planRow(th, op, step.Name(), "", "", th.PathMissing, column, w)
			for _, a := range step.Agents {
				rows += "\n" + planRow(th, "", a.State.Harness, state(a), a.State.Activity, th.Path, column, w)
			}
		}
		blocks.add(step.Project, step.Name(), op, rows, atRest, busyWords(step)...)
	}
	return blocks.done()
}

// stepBlocks groups the rows of a close's steps into a block per project, for
// fitPlan. A project whose steps all carry the same operation and nothing
// more to read, such as a busy agent or why a step stayed open, folds to
// one line: its operation, its name and the names of its steps.
type stepBlocks struct {
	th      theme.Theme
	w       int
	column  nameColumn // of the folded projects
	blocks  []planBlock
	project revier.ProjectName
	rows    strings.Builder
	op      string
	names   []string
	plain   bool
	must    []string
}

// newStepBlocks is the blocks of a plan of steps, by the name and the project of
// each, in order.
func newStepBlocks(th theme.Theme, projects, names []string, w int) *stepBlocks {
	var holds []string
	for i, name := range names {
		if i > 0 && projects[i] == projects[i-1] {
			holds[len(holds)-1] += ", " + name
			continue
		}
		holds = append(holds, name)
	}
	return &stepBlocks{th: th, w: w, column: foldedColumn(projects, holds, w)}
}

// add writes a step's rows under its project's name. plain is a step with
// nothing to read past its operation and its name, and must what the reader
// must see of it (planBlock.must).
func (s *stepBlocks) add(project revier.ProjectName, name, op, rows string, plain bool, must ...string) {
	if project != s.project || len(s.names) == 0 {
		s.end()
		s.project, s.op, s.plain = project, op, true
		s.rows.WriteString(s.th.ProjectName.Bold(true).Render(ellipsis(string(project), s.w)) + "\n")
	}
	s.rows.WriteString(rows + "\n")
	s.names = append(s.names, name)
	s.must = append(s.must, must...)
	s.plain = s.plain && plain && op == s.op
}

// end closes the block of the project written last.
func (s *stepBlocks) end() {
	if len(s.names) == 0 {
		return
	}
	p := planBlock{rows: s.rows.String(), must: s.must}
	if s.plain {
		p.folded = foldedRow(s.th, s.op, s.project, strings.Join(s.names, ", "), s.column, s.w)
	}
	s.blocks = append(s.blocks, p)
	s.rows.Reset()
	s.project, s.names, s.must = "", nil, nil
}

// done is every block, the last one closed.
func (s *stepBlocks) done() []planBlock {
	s.end()
	return s.blocks
}

// newPlanBlocks is the blocks of the steps of a close.
func newPlanBlocks(th theme.Theme, plan []core.CloseStep, w int) *stepBlocks {
	projects, names := make([]string, len(plan)), make([]string, len(plan))
	for i, step := range plan {
		projects[i], names[i] = string(step.Project), step.Name()
	}
	return newStepBlocks(th, projects, names, w)
}

// ownAgent is the agent whose own panel a step closes, nil for a step that
// closes more than one agent's panel.
func ownAgent(step core.CloseStep) *revier.AgentView {
	if step.Panel == "" || len(step.Agents) != 1 || step.Agents[0].Panel != step.Panel {
		return nil
	}
	return &step.Agents[0]
}
