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

// The shutdown wizard: a full shutdown or one project's, for a project what of
// it, then the plan to confirm. The run saves the session when it changed and
// closes what the plan names, through app.Close, as `revier shutdown` does. It
// belongs to the sessions screen, whose bar has its button; its key opens it
// from the surface too. A project's shutdown leaves the surface up to say what
// came of it. A full one says it briefly and quits, the popup included, so the
// next start offers the restore.

// shutdownBarKey opens the wizard.
const shutdownBarKey = "alt+q"

// quitAfterShutdown is how long the result of a full shutdown stays on the
// screen before the surface quits. Any key quits sooner.
const quitAfterShutdown = 1500 * time.Millisecond

// shutQuitMsg is the end of that wait.
type shutQuitMsg struct{}

// shutdownWait bounds the survey a plan is made from. The close keeps none
// of it: the recheck, the save, the closes and the wait after them each run
// on a budget of their own, core.RecheckBudget, core.SaveBudget,
// core.CloseBudget and the wait with core.CloseListBudget, counted from where
// each starts.
const shutdownWait = 30 * time.Second

type shutStep int

const (
	shutKind shutStep = iota
	shutProject
	shutScope
	shutConfirm
	shutDone
)

// shutdown is the wizard while it is up.
type shutdown struct {
	step shutStep
	row  int
	// whole is a shutdown of every project, all of each: the one the state
	// records. A del never sets it.
	whole   bool
	project revier.ProjectName
	scope   core.ShutdownScope
	// planned is whether the plan's survey has answered, and plan is what it
	// found, over the projects it covered - the ones the recheck inside the
	// close surveys again.
	planned  bool
	projects []core.Project
	plan     []core.CloseStep
	running  bool
	walk     walk                // what the close that runs has reported, and its cancel
	record   *app.ShutdownRecord // the record of the close that runs, which app.Close writes only for a whole shutdown
	saved    string              // what the save before the close came to
	closed   core.Closed
	// waitEnded is a cancel that came after the last step was walked: it
	// ended only the wait, so what was still listed open may yet close.
	waitEnded bool
	quitting  bool   // a full shutdown is done: the surface quits on the next key or the wait
	back      dialog // the screen the wizard was opened from, which Esc returns to

	// one is a close del or alt+del asked for (close.go): of the project,
	// or of its row when pick is set. It starts at the confirm step, or runs
	// with no step at all, and leaves the surface as it was. drop deletes
	// what the configuration holds of it once it is closed.
	one   bool
	pick  core.CloseRow
	label string
	drop  bool
}

// saves reports a close that saves the session first: the wizard's, and del
// on a project. One row closed is no change of the session worth recording,
// and a project about to be deleted is no project a session can restore.
func (s shutdown) saves() bool {
	return !s.one || (s.pick == core.CloseRow{} && !s.drop)
}

// plannedMsg is the plan the confirm step shows, for the choice it was asked
// for.
type plannedMsg struct {
	whole   bool
	project revier.ProjectName
	scope   core.ShutdownScope
	plan    []core.CloseStep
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

var kindRows = []string{"Full shutdown: every project", "Project shutdown: one project"}

// scopeRows are the choices of what of a project a shutdown closes. ask is
// the confirm's question about it, with the project's name in place of %s:
// the label spliced into a sentence read as "Shut down Only agents of alpha?".
var scopeRows = []struct {
	label string
	ask   string
	scope core.ShutdownScope
}{
	{"All: its targets and agents", "Shut down everything of %s?", core.ShutdownAll},
	{"Only agents", "Close the agents of %s?", core.ShutdownAgents},
	{"Only targets: what holds no agent", "Close the targets of %s that hold no agent?", core.ShutdownTargets},
}

// openShutdown is the sessions screen's "shutdown" button, and alt+q there
// and on the surface. Esc from its first step goes back to where it was
// opened.
func (m Model) openShutdown() (tea.Model, tea.Cmd) {
	if m.err = m.refuseSave(); m.err != nil {
		return m, nil
	}
	m.toList()
	m.shut = shutdown{back: m.dialog}
	m.dialog = dialogShutdown
	return m, nil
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

// openProjects are the projects with something open, in the surface's order:
// what a project shutdown can close.
func (m Model) openProjects() []revier.ProjectName {
	var out []revier.ProjectName
	for _, v := range m.views {
		if anyOpen(v.Targets) {
			out = append(out, v.Project.Name)
		}
	}
	return out
}

// anyOpen reports a target among them that is open.
func anyOpen(targets []revier.TargetView) bool {
	for _, tv := range targets {
		if !tv.Ref.IsZero() {
			return true
		}
	}
	return false
}

// shutRows is how many rows the step offers.
func (m Model) shutRows() int {
	switch m.shut.step {
	case shutKind:
		return len(kindRows)
	case shutProject:
		return len(m.openProjects())
	case shutScope:
		return len(scopeRows)
	case shutConfirm:
		if m.shut.planned && len(m.shut.plan) > 0 {
			return 2
		}
	}
	return 0
}

// shutdownKey is every press in the wizard. A shutdown that runs never gets
// here: the surface holds every press but its cancel (lockedKey).
func (m Model) shutdownKey(msg keyPress) (tea.Model, tea.Cmd) {
	s := &m.shut
	if s.quitting {
		return m, m.quit()
	}
	m.err = nil
	switch {
	case key.Matches(msg, m.keys.Quit):
		m.declined()
		return m, m.quit()
	case key.Matches(msg, m.keys.Back):
		m.shutBack()
	case key.Matches(msg, m.keys.Up):
		s.row = max(s.row-1, 0)
	case key.Matches(msg, m.keys.Down):
		s.row = min(s.row+1, max(m.shutRows()-1, 0))
	case key.Matches(msg, m.keys.Enter):
		return m.shutEnter()
	}
	return m, nil
}

// declined writes the closing line of a close left at its confirm unrun, by
// Esc, No, a raise of the popup or a quit: its survey wrote one, and nothing
// else ends it. project is empty for a full shutdown. planned false is a
// survey that had not answered, whose line comes after this one; target is
// the row a del picked, empty for its project; steps counts the plan.
func (m *Model) declined() {
	s := &m.shut
	if s.step != shutConfirm || s.running {
		return
	}
	slog.Info("shutdown declined", "project", s.project, "target", s.pick.Target, "planned", s.planned, "steps", len(s.plan))
}

// shutBack is Esc: one step back, and from the first step or the result back
// to the screen the wizard was opened from. The sessions screen is read
// again: the shutdown may have saved one.
func (m *Model) shutBack() {
	s := &m.shut
	m.declined()
	if s.one {
		m.dialog, *s = dialogNone, shutdown{}
		return
	}
	switch s.step {
	case shutKind, shutDone:
		m.dialog = s.back
		if m.dialog == dialogSessions {
			m.err = m.sessions.open(m.stateRoot, *m.theme, "")
		}
	case shutProject:
		*s = shutdown{step: shutKind, row: 1, back: s.back}
	case shutScope:
		s.step, s.row = shutProject, max(slices.Index(m.openProjects(), s.project), 0)
	case shutConfirm:
		if s.whole {
			*s = shutdown{step: shutKind, back: s.back}
			return
		}
		s.step, s.row, s.planned, s.plan = shutScope, int(s.scope), false, nil
	}
}

// shutEnter takes the row under the cursor.
func (m Model) shutEnter() (tea.Model, tea.Cmd) {
	s := &m.shut
	switch s.step {
	case shutKind:
		if s.row == 0 {
			s.whole, s.scope = true, core.ShutdownAll
			return m.shutPlan()
		}
		s.step, s.row = shutProject, 0
	case shutProject:
		// A survey since the last press may have closed a project and shortened
		// the rows under the cursor.
		names := m.openProjects()
		if s.row >= len(names) {
			s.row = max(len(names)-1, 0)
			return m, nil
		}
		s.project, s.step, s.row = names[s.row], shutScope, 0
	case shutScope:
		s.scope = scopeRows[s.row].scope
		return m.shutPlan()
	case shutConfirm:
		if m.shutRows() == 0 {
			return m, nil
		}
		if s.row == 1 {
			m.shutBack()
			return m, nil
		}
		return m.shutRun(true)
	}
	return m, nil
}

// shutPlan is the confirm step: a survey of what is open now, attachments
// included, and the plan made from it.
func (m Model) shutPlan() (tea.Model, tea.Cmd) {
	s := &m.shut
	s.step, s.row, s.planned, s.plan = shutConfirm, 0, false, nil
	c, projects := m.core, m.projects
	s.projects = projects
	asked := plannedMsg{whole: s.whole, project: s.project, scope: s.scope}
	return m, func() tea.Msg {
		asked.plan = surveyPlan(c, projects, asked.project, func(r core.Report) []core.CloseStep {
			return c.ShutdownPlan(r, asked.project, asked.scope)
		})
		return asked
	}
}

// surveyPlan surveys what is open now, attachments included, and makes the
// plan from what it found. Of the linked hosts it waits only for the ones the
// close is about (core.SurveyToClose). It runs off the update loop.
func surveyPlan(c *core.Core, projects []core.Project, only revier.ProjectName, plan func(core.Report) []core.CloseStep) []core.CloseStep {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownWait)
	defer cancel()
	return plan(c.SurveyToClose(ctx, projects, only))
}

// planned takes the plan's survey. An answer for a wizard that has left the
// confirm step, or for a choice made before the one it shows, is dropped. A
// wizard under the logs screen has not left it.
func (m Model) planned(msg plannedMsg) (tea.Model, tea.Cmd) {
	s := m.shut
	if m.under() != dialogShutdown || s.step != shutConfirm || s.planned ||
		msg.whole != s.whole || msg.project != s.project || msg.scope != s.scope {
		return m, nil
	}
	m.shut.planned, m.shut.plan, m.shut.row = true, msg.plan, confirmRow(msg.plan)
	return m, nil
}

// confirmRow is the row the confirm step's cursor starts on: Cancel when the
// plan ends an agent in a turn, as after the recheck, so that a quick Enter
// keeps the agent; else the close.
func confirmRow(plan []core.CloseStep) int {
	if len(core.Busy(plan)) > 0 {
		return 1
	}
	return 0
}

// shutRun saves the session when it changed and closes what the plan names.
// Confirming a plan that already names a busy agent is the TUI's --force; every
// other close is refused by app.Close when one of the plan's agents turned busy
// since the plan was drawn, and the wizard shows the plan again with the agents
// that refused it.
//
// Only the plan the wizard drew goes in. Every close, the forced one too,
// reads the agents again inside app.Close, and the order and the session
// it saves come off that reading rather than off the listing the plan was
// drawn from.
func (m Model) shutRun(confirmed bool) (tea.Model, tea.Cmd) {
	s := &m.shut
	s.running = true
	plan := s.plan
	// The recheck, the save, a report before and after each step, and the
	// wait.
	w, progress, cancelled := startWalk(core.PhaseRecheck, 3+2*len(plan))
	// Only a full shutdown runs under the curtains.
	if s.whole {
		rows, steps := closeRows(plan)
		w.curtain = newCurtain(m.curtain, "shutdown", rows, steps)
	}
	s.walk = w
	run, argv := w.curtain, m.curtain
	// The wizard holds the record to abandon it on the second ctrl+c;
	// app.Close decides whether it is written.
	s.record = app.NewShutdownRecord(m.core, m.stateRoot)
	req := app.CloseRequest{
		Core: m.core, StateRoot: m.stateRoot, Plan: plan, Projects: s.projects,
		Project: s.project, Scope: s.scope, Force: confirmed && len(core.Busy(plan)) > 0,
		Save: s.saves(), Wait: m.closeWait, Record: s.record,
		Progress: func(p core.Progress) {
			run.take(p)
			progress <- p
		},
	}
	closing := func() tea.Msg {
		defer close(progress)
		defer w.cancel()
		run.open(m.core, argv)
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
	// The close goes first in the batch: run in order, as the tests run a
	// batch, the wait would otherwise block on a channel nothing writes yet.
	spin := m.startSpin()
	return m, tea.Batch(closing, spin, waitProgress(progress), waitCurtain(run))
}

// closeAnswer is what a close came to, as the wizard reads it: the refusal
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

// savedNote is what the save before a close came to, as the result says it.
// The save is skipped when the recheck left nothing to close, so the result
// says why rather than showing a blank line.
func savedNote(s *app.Saved) string {
	switch {
	case s == nil:
		return "nothing closed, so nothing was saved"
	case s.New:
		return "saved as session " + s.Session.ID
	case s.Session.ID != "":
		return "session " + s.Session.ID + " already holds what was open"
	}
	return "nothing open to save"
}

// shutDown takes a shutdown's answer: the result is the pane's and the
// result screen's, a step that did not close included. The timer's next survey shows what
// closed; starting one here would add a second survey-tick chain that never
// ends, as it would for actedMsg.
func (m Model) shutDown(msg shutdownMsg) (tea.Model, tea.Cmd) {
	s := &m.shut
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
		// The cursor lands on Cancel: the close it refused is one keypress
		// away, and that press is the force, not a second Enter nobody aimed.
		// A del that closed at once asks here instead, so its second press
		// is the force too. That force surveys again like any other close,
		// so it carries no listing from here.
		s.plan, s.row, s.step = msg.recheck, 1, shutConfirm
		m.dialog = dialogShutdown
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
	s.step, s.row, s.saved, s.closed = shutDone, 0, msg.saved, msg.closed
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
		quit = tea.Tick(quitAfterShutdown, func(time.Time) tea.Msg { return shutQuitMsg{} })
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
	}
	// The summary of what went wrong stays until the user closed it, and the
	// quit counts from then.
	return m, s.walk.curtain.finish(m.core, end, m.curtainLift, quit)
}

// shutQuit is the end of the wait after a full shutdown.
func (m Model) shutQuit() (tea.Model, tea.Cmd) {
	if !m.shut.quitting {
		return m, nil
	}
	return m, m.quit()
}

// notReached says how much of a cancelled close was left open.
func (s shutdown) notReached() string {
	return "cancelled: " + core.Count(len(s.unreached()), "step") + " not reached"
}

// unreached are the steps of the plan a close never walked, which a cancel
// leaves open. The close walks the steps in an order of its own, so a step
// is found by what it closes, not by its place.
func (s shutdown) unreached() []core.CloseStep {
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

// shutdownTitle is the question the step asks, on the line over the rule.
func (m Model) shutdownTitle() string {
	s := m.shut
	switch {
	case s.running && s.one:
		return "Closing " + s.title() + ": wait until it ends"
	case s.running:
		return "Shutting down: wait until it ends"
	case s.one:
		return m.closeTitle()
	}
	switch s.step {
	case shutKind:
		return "What to shut down?"
	case shutProject:
		return "Which project?"
	case shutScope:
		return "What of " + string(s.project) + "?"
	case shutDone:
		return "Shut down"
	}
	if s.whole {
		return "Shut down every project?"
	}
	return fmt.Sprintf(scopeRows[s.scope].ask, s.project)
}

// shutdownScreen is the wizard's rows, in the list's place.
func (m Model) shutdownScreen() string {
	th, s, w := *m.theme, m.shut, m.listWidth()
	say := func(st lipgloss.Style, text string) string {
		return sayIn(st, text, w)
	}
	var rows []string
	switch s.step {
	case shutKind:
		rows = kindRows
	case shutProject:
		for _, n := range m.openProjects() {
			rows = append(rows, string(n))
		}
		if len(rows) == 0 {
			return say(th.NameDim, "No project has anything open.")
		}
	case shutScope:
		for _, r := range scopeRows {
			rows = append(rows, r.label)
		}
	case shutConfirm:
		switch {
		case s.running:
			// The footer says how to stop it.
			return say(th.Meta, s.walk.now())
		case !s.planned:
			return say(th.Meta, "surveying")
		case len(s.plan) == 0:
			return say(th.NameDim, "Nothing to close.")
		}
		run := "Shut down"
		if s.one {
			run = m.closeVerb()
		}
		// The agents a close ends are said on a line of their own over the
		// choices, where it wraps: in the choice's label a narrow list cut
		// the count before its last words.
		choices := []string{run, "Cancel"}
		ask := ""
		if busy := core.Busy(s.plan); len(busy) > 0 {
			choices[0] += " anyway"
			ask = say(th.Attention, busyAgents(busy)) + "\n"
		}
		ask += choiceRows(th, choices, s.row, w)
		// With no pane beside the list, the plan the pane would show goes
		// under the choices, a line a project.
		if m.paneCols() == 0 {
			ask += "\n\n" + shortPlan(th, s.plan, w)
		}
		return ask
	case shutDone:
		n, open, failed := s.closed.Counts()
		if s.walk.cancelled {
			open += len(s.unreached())
		}
		result, style := fmt.Sprintf("closed %d, %d still open", n, open), th.Attention
		if open == 0 && failed == 0 {
			result, style = fmt.Sprintf("Shutdown complete: closed %d. It is safe to leave.", n), th.Running
		}
		done := say(style, result)
		if s.waitEnded && open > 0 {
			done += "\n" + say(th.Meta, "cancelled while waiting; they may still close")
		}
		done += "\n" + say(th.Meta, s.saved)
		// What did not close, and what a cancel left, are said on the
		// result's own rows, so the footer keeps the result's keys.
		if failed > 0 {
			done += "\n" + say(th.Attention, core.Count(failed, "step")+" did not close")
		}
		if s.walk.cancelled {
			done += "\n" + say(th.Attention, s.notReached())
		}
		if s.quitting {
			done += "\n\n" + say(th.NameDim, "revier quits; the next start offers the restore")
		}
		return done
	}
	return choiceRows(th, rows, s.row, w)
}

// shortPlan is the plan on a terminal too narrow for the pane: a line a
// project, its name and the steps that close, and under it each agent the
// close ends in a turn, by its state.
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
		lines = append(lines, " "+hang(th.ProjectName.Render(string(project)+": "), strings.Join(names, ", "), w-1, th.Path))
		for _, a := range busy {
			lines = append(lines, "   "+th.ProjectName.Render(a.State.Harness)+" "+statusStyle(th, a.State.Status).Render(statusLabel(th, a.State.Status)))
		}
	}
	return strings.Join(lines, "\n")
}

// busyAgents counts the agents a close would end in the pane's state words,
// as "1 agent working, 2 agents waiting for you".
func busyAgents(steps []core.CloseStep) string {
	working, waiting := 0, 0
	for _, s := range steps {
		for _, a := range s.BusyAgents() {
			if a.State.Status == revier.StatusWorking {
				working++
			} else {
				waiting++
			}
		}
	}
	var says []string
	if working > 0 {
		says = append(says, core.Count(working, "agent")+" working")
	}
	if waiting > 0 {
		says = append(says, core.Count(waiting, "agent")+" waiting for you")
	}
	return strings.Join(says, ", ")
}

// shutdownDetail is the pane: the plan to confirm, or what the shutdown came
// to, one row a step, grouped by project. A plan or a walk taller than the
// pane folds and counts its projects to fit, as a restore's does (fitPlan),
// so what runs now, and the note under a plan, stay in view.
func (m Model) shutdownDetail() string {
	th, s := m.spun(), m.shut
	w := m.paneCols() - paneChrome
	var b strings.Builder
	// fit writes the projects in the lines the pane has left over tail.
	fit := func(blocks *stepBlocks, tail string, fromEnd bool) {
		room := m.detail.Height() - lineCount(b.String()) - lineCount(tail)
		b.WriteString(fitPlan(th, blocks.done(), room, w, fromEnd))
		b.WriteString(tail)
	}
	// Until the wait after the closes has confirmed them, a step the walk
	// asked to close is waited for, not closed.
	closedRows := func(blocks *stepBlocks, closed core.Closed, confirmed bool) {
		for _, r := range closed {
			op, rest := doneOp(th, "closed"), ""
			switch {
			case r.Err != nil || r.Open || r.Action.Leaves():
				op, rest = skipOp(th, "open"), r.Note()
			case !confirmed:
				op = runOp(th, "waiting")
			}
			blocks.add(r.Project, r.Name(), op, planRow(op, th.ProjectName.Render(r.Name()), "", rest, th.PathMissing, w), rest == "")
		}
	}
	switch {
	case s.running:
		// The steps done, then the one that runs: a host that hangs on a
		// close is the step left on the screen, so a cut takes the first
		// projects.
		b.WriteString(paneHeading(th, "Closing", w))
		blocks := newStepBlocks(th, w)
		closedRows(blocks, s.walk.closed, false)
		left := len(s.plan) - len(s.walk.closed)
		p := s.walk.last
		if p.Phase == core.PhaseClose && !p.Done {
			op := runOp(th, "closing")
			blocks.add(p.Closed.Project, p.Label, op, planRow(op, th.ProjectName.Render(p.Label), "", "", th.Path, w), false)
			left--
		}
		tail := ""
		switch {
		case p.Phase == core.PhaseWait:
			tail = hang("", "\n"+s.walk.waiting(), w, th.Meta) + "\n"
		case left > 0:
			tail = hang("", "\n"+core.Count(left, "step")+" to go", w, th.Meta) + "\n"
		}
		fit(blocks, tail, true)
	case s.step == shutDone:
		b.WriteString(paneHeading(th, "Closed", w))
		blocks := newStepBlocks(th, w)
		closedRows(blocks, s.closed, true)
		if s.walk.cancelled {
			for _, step := range s.unreached() {
				op := skipOp(th, "open")
				blocks.add(step.Project, step.Name(), op, planRow(op, th.ProjectName.Render(step.Name()), "", "not reached", th.PathMissing, w), false)
			}
		}
		fit(blocks, "", false)
	case s.step == shutConfirm && s.planned:
		header := "Shutdown plan"
		if s.one {
			header = "Close plan"
		}
		b.WriteString(paneHeading(th, header, w))
		if len(s.plan) == 0 {
			b.WriteString(hang("", "nothing is open", w, th.Meta) + "\n")
		}
		blocks := newStepBlocks(th, w)
		for _, step := range s.plan {
			op, rest := planOp(th, "close"), ""
			// A plan the busy guard handed back carries the steps its survey
			// could not read, and those close nothing: the row says so rather
			// than promising a close.
			switch {
			case step.Unread != "":
				op, rest = keepOp(th, "keep"), step.Unread
			case step.Action == core.CloseUnsupported:
				op, rest = keepOp(th, "keep"), "its host cannot close it"
			}
			state := func(a revier.AgentView) string {
				return statusStyle(th, a.State.Status).Render(statusLabel(th, a.State.Status))
			}
			// A step that closes one agent's own panel is that agent: its
			// state goes on the step's row, which named it once already.
			if own := ownAgent(step); own != nil && rest == "" {
				blocks.add(step.Project, step.Name(), op, planRow(op, th.ProjectName.Render(step.Name()), state(*own), own.State.Activity, th.Path, w), false)
				continue
			}
			rows := planRow(op, th.ProjectName.Render(step.Name()), "", rest, th.PathMissing, w)
			for _, a := range step.Agents {
				rows += "\n" + planRow("", th.ProjectName.Render(a.State.Harness), state(a), a.State.Activity, th.Path, w)
			}
			blocks.add(step.Project, step.Name(), op, rows, rest == "" && len(step.Agents) == 0)
		}
		// A path goes on lines of its own, broken after its slashes: inside
		// the sentence it broke at a hyphen in a directory's name.
		note := func(text, path, tail string) string {
			out := hang("", "\n"+text, w, th.Meta) + "\n" + hangLines("", wrapPath(path, w), th.Path) + "\n"
			if tail != "" {
				out += hang("", tail, w, th.Meta) + "\n"
			}
			return out
		}
		tail := ""
		switch {
		case s.saves():
			tail = note("the session is saved first when it changed, in", config.ContractHome(session.Dir(m.stateRoot)), "")
		case s.drop:
			verb, file, rest := m.dropNote(s.project, s.pick.Target)
			tail = note("then "+verb, file, rest)
		}
		fit(blocks, tail, false)
	default:
		b.WriteString(hang("", "Saves the session when it changed, then closes what you choose. Esc goes back a step.", w, th.Meta) + "\n")
	}
	return b.String()
}

// stepBlocks groups the rows of a close's steps into a block per project, for
// fitPlan. A project whose steps all carry the same operation and nothing
// more to read, such as an agent's state or why a step stayed open, folds to
// one line: its operation, its name and the names of its steps.
type stepBlocks struct {
	th      theme.Theme
	w       int
	blocks  []planBlock
	project revier.ProjectName
	rows    strings.Builder
	op      string
	names   []string
	plain   bool
}

func newStepBlocks(th theme.Theme, w int) *stepBlocks {
	return &stepBlocks{th: th, w: w}
}

// add writes a step's rows under its project's name. plain is a step with
// nothing to read past its operation and its name.
func (s *stepBlocks) add(project revier.ProjectName, name, op, rows string, plain bool) {
	if project != s.project || len(s.names) == 0 {
		s.end()
		s.project, s.op, s.plain = project, op, true
		s.rows.WriteString(s.th.ProjectName.Bold(true).Render(ellipsis(string(project), s.w)) + "\n")
	}
	s.rows.WriteString(rows + "\n")
	s.names = append(s.names, name)
	s.plain = s.plain && plain && op == s.op
}

// end closes the block of the project written last.
func (s *stepBlocks) end() {
	if len(s.names) == 0 {
		return
	}
	p := planBlock{rows: s.rows.String()}
	if s.plain {
		p.folded = foldedRow(s.th, s.op, s.project, strings.Join(s.names, ", "), s.w)
	}
	s.blocks = append(s.blocks, p)
	s.rows.Reset()
	s.project, s.names = "", nil
}

// done is every block, the last one closed.
func (s *stepBlocks) done() []planBlock {
	s.end()
	return s.blocks
}

// ownAgent is the agent whose own panel a step closes, nil for a step that
// closes more than one agent's panel.
func ownAgent(step core.CloseStep) *revier.AgentView {
	if step.Panel == "" || len(step.Agents) != 1 || step.Agents[0].Panel != step.Panel {
		return nil
	}
	return &step.Agents[0]
}
