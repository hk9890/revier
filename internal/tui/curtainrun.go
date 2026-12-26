package tui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/curtain"
	"github.com/hk9890/revier/pkg/revier"
)

// A full shutdown or a restore that the popup runs runs under a curtain on
// every monitor, which shows the walk's progress alone.
// The walk opens the curtains before its first step, sends them each report,
// and takes back what the user pressed on them as the surface's own keys. A
// walk that went well lifts its curtains a moment after its end; any other
// keeps them up with a summary until the user closes them. A curtain that does
// not open never holds the walk: the walk runs without it.

// curtainLift is how long the curtains show a walk that went well before they
// lift.
const curtainLift = 1500 * time.Millisecond

// curtainDrawWait bounds how much longer the curtains wait for the survey that
// shows what a restore opened: a survey can hang. A test sets it.
var curtainDrawWait = 2 * time.Second

// curtainDraw is how long the terminal has to take what the surface drew, before
// the raise and again before the lift.
const curtainDraw = 100 * time.Millisecond

// curtainRaiseWait bounds the wait for that raise: a curtain of a walk that went
// well takes no key, so a window host that hangs must not hold it up.
const curtainRaiseWait = time.Second

// curtainOpenWait bounds the opening of the curtains: the walk waits for them,
// and never longer than this. A test shortens it.
var curtainOpenWait = 3 * time.Second

// curtainArgv is the launch of the curtain on monitor m, which reads the
// walk at socket; main is the curtain that lists the steps.
type curtainArgv func(m revier.Monitor, socket string, main bool) []string

// WithCurtain gives the surface the launch of a curtain, so a full shutdown
// or a restore runs under one on every monitor. Without
// it no curtain opens.
func (m Model) WithCurtain(argv curtainArgv) Model {
	m.curtain = argv
	return m
}

// curtainRun is the curtains of one walk: the socket they read and the state
// it sends. The walk's goroutine writes the reports and the update loop the
// rest, so every field after mu is under it.
type curtainRun struct {
	opened   chan struct{}          // closed once the open has answered
	commands <-chan curtain.Command // the curtains' presses, set before opened closes; nil with no curtain
	shade    sync.Mutex             // held over a hide or a show, so that the two never interleave

	mu      sync.Mutex
	srv     *curtain.Server // nil before the open, after one that failed, and once closed
	state   curtain.State
	steps   []stepKey // the step of each row, in the order of state.Rows
	shown   walk      // the walk's reports, for the line the curtain says
	after   tea.Cmd   // what runs at the curtains' end (finish)
	hidden  bool      // the user put the curtains away while the walk runs, until the popup's key brings them back
	hiding  bool      // that hide still runs, and can give the main curtain the focus on its way
	insight bool      // the surface got the focus back while the curtains are up, so it is in sight
	drawnAt time.Time
	drawn   chan struct{} // closed once a survey that started at drawnAt or later is on the surface; nil for no wait
}

// newCurtain is the curtain run of a walk of that mode over those steps, or
// nil on a surface with no curtain to launch.
func newCurtain(argv curtainArgv, mode string, rows []curtain.Row, steps []stepKey) *curtainRun {
	if argv == nil {
		return nil
	}
	return &curtainRun{opened: make(chan struct{}), state: curtain.State{Mode: mode, Rows: rows, Of: len(rows)}, steps: steps}
}

// open listens on the curtains' socket, opens a curtain on each monitor, and
// waits until each curtain connected. A curtain that never connected never
// goes either, and its socket would stay open past the walk: an open that
// fails, or whose curtains do not all connect, is logged and closed, and the
// walk goes on without it.
func (r *curtainRun) open(c *core.Core, argv curtainArgv) {
	if r == nil {
		return
	}
	defer close(r.opened)
	srv, err := curtain.Listen()
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), curtainOpenWait)
		var refs []revier.TargetRef
		refs, err = c.OpenCurtains(ctx, func(m revier.Monitor) []string { return argv(m, srv.Path(), m.Primary) })
		switch {
		case err == nil && len(refs) == 0:
			err = errors.New("curtain: no monitor to cover")
		case err == nil:
			err = srv.AwaitJoined(ctx, len(refs))
		}
		cancel()
		if err != nil {
			srv.Close()
		}
	}
	// Logs "curtain: the walk runs without it" at Warn with mode and err: the
	// socket or the open failed, the open found no monitor to cover, or a
	// curtain did not connect. The walk runs with no curtain.
	if err != nil {
		slog.Warn("curtain: the walk runs without it", "mode", r.state.Mode, "err", err)
		return
	}
	r.commands = srv.Commands()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.srv = srv
	srv.Send(r.state)
}

// plan sets the steps of a walk whose plan was made after the curtains
// opened: a restore's comes from the survey that follows the open.
func (r *curtainRun) plan(rows []curtain.Row, steps []stepKey) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state.Rows, r.steps = rows, steps
	r.count()
	r.send()
}

// take is one report of the walk.
func (r *curtainRun) take(p core.Progress) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.shown.take(p)
	r.state.Line = r.shown.now()
	switch p.Phase {
	case core.PhaseClose:
		r.mark(closeKey(p.Closed.CloseStep), p.Closed.Name(), p.Done, closeRow(p.Closed))
	case core.PhaseLaunch:
		r.mark(restoreKey(p.Restored.RestoreStep), string(p.Restored.Target), p.Done, restoreRow(p.Restored))
	}
	r.count()
	r.send()
}

// mark sets the row of a step: running before it, done as it came to after.
// The walk orders its steps itself, and the recheck can rename one, so a step
// is found by what it closes or opens, and keeps the label the plan gave it.
// One not in the plan gets a row of its own.
func (r *curtainRun) mark(step stepKey, label string, done bool, came curtain.Row) {
	row := curtain.Row{Project: string(step.project), Label: label, State: curtain.RowRunning}
	if done {
		row.State, row.Note = came.State, came.Note
	}
	for i, at := range r.state.Rows {
		if r.steps[i] == step && (at.State == curtain.RowWaiting || at.State == curtain.RowRunning) {
			row.Label = at.Label
			r.state.Rows[i] = row
			return
		}
	}
	r.state.Rows = append(r.state.Rows, row)
	r.steps = append(r.steps, step)
}

// settle marks each close step as the shutdown's end found it: the wait
// after the closes finds a step still open that its report called closed, and
// an instance that no step closes, which gets a row of its own.
func (r *curtainRun) settle(closed core.Closed) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, res := range closed {
		came, step := closeRow(res), closeKey(res.CloseStep)
		if i := slices.Index(r.steps, step); i >= 0 {
			r.state.Rows[i].State, r.state.Rows[i].Note = came.State, came.Note
			continue
		}
		came.Project, came.Label = string(res.Project), res.Name()
		r.state.Rows, r.steps = append(r.state.Rows, came), append(r.steps, step)
	}
}

// count is the bar: the steps walked of the steps there are.
func (r *curtainRun) count() {
	r.state.N, r.state.Of = 0, len(r.state.Rows)
	for _, row := range r.state.Rows {
		if row.State != curtain.RowWaiting && row.State != curtain.RowRunning {
			r.state.N++
		}
	}
}

// cancelling says the cancel was taken: the walk stops after its step.
func (r *curtainRun) cancelling() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state.Cancelling = true
	r.send()
}

// refocus gives the keyboard back to the main curtain after a step that took
// it, unless the user hid the curtains.
func (r *curtainRun) refocus(c *core.Core) {
	if !r.up() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), hostWait)
	defer cancel()
	_ = c.FocusCurtain(ctx)
}

// up reports curtains that opened and are not closed.
func (r *curtainRun) up() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.srv != nil
}

// coming reports curtains that cover the screen or are still opening, on a
// surface that launches them.
func (r *curtainRun) coming() bool {
	if r == nil {
		return false
	}
	select {
	case <-r.opened:
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.srv != nil && !r.hidden && !r.insight
	default:
		return true
	}
}

// away is the user's Esc: the curtains go off the screen, and the surface can be
// in sight.
func (r *curtainRun) away() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hidden, r.hiding = true, true
}

// backUp is the main curtain with the focus. While a hide runs, that is on its
// way off the screen: the desktop gives it the focus as another curtain goes.
func (r *curtainRun) backUp() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.hiding {
		r.hidden = false
	}
}

// finish sends the walk's end. A walk that went well lifts the curtains a moment
// later; any other brings a hidden curtain back for its summary, and the
// curtains stay until the user closes them, every curtain has gone, or the
// surface quits. after runs once they are gone. After a walk that went well it
// is the raise of the surface, or nil, and comes before the lift, once the surface
// drew what a restore opened (awaitSurvey): the window of a popup shows what it
// drew last until it draws again. With no curtain up, after runs at once.
func (r *curtainRun) finish(c *core.Core, end curtain.End, lift time.Duration, after tea.Cmd) tea.Cmd {
	if !r.up() {
		return after
	}
	r.mu.Lock()
	// The bar keeps the steps walked: a step not reached is no step walked.
	r.count()
	for i, row := range r.state.Rows {
		if row.State == curtain.RowWaiting || row.State == curtain.RowRunning {
			r.state.Rows[i].State, r.state.Rows[i].Note = curtain.RowSkipped, "not reached"
		}
	}
	r.state.End, r.state.Line, r.after = &end, "", after
	drawn := r.drawn
	r.send()
	r.mu.Unlock()
	if end.OK {
		drawWait := curtainDrawWait // the tick can outlive the test that set it
		return tea.Tick(lift, func(time.Time) tea.Msg {
			if drawn != nil {
				select {
				case <-drawn:
				case <-time.After(drawWait):
				}
				time.Sleep(curtainDraw)
			}
			r.mu.Lock()
			raise := r.takeAfter()
			r.mu.Unlock()
			if raise != nil {
				raised := make(chan struct{})
				go func() { raise(); close(raised) }()
				select {
				case <-raised:
					time.Sleep(curtainDraw)
				case <-time.After(curtainRaiseWait):
				}
			}
			r.lift()
			return liftedMsg{}
		})
	}
	return r.show(c)
}

// liftedMsg follows curtains that lifted by themselves: the surface draws again,
// also where no survey came in time.
type liftedMsg struct{}

// lift ends the curtains, each exits once its socket ends, and hands back
// what runs once they are gone. The lift of a walk that went well, the
// summary's Close and the last curtain gone can each come; only the first
// gets the after.
func (r *curtainRun) lift() tea.Cmd {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.srv != nil {
		r.srv.Close()
		r.srv = nil
	}
	return r.takeAfter()
}

// takeAfter is what runs after the curtains, taken so that no lift hands it back
// again. No survey is waited for from then on. The caller holds mu.
func (r *curtainRun) takeAfter() tea.Cmd {
	after := r.after
	r.after, r.drawn = nil, nil
	return after
}

// awaitSurvey has the end of a walk that went well wait for a survey that starts
// from now on.
func (r *curtainRun) awaitSurvey() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drawnAt, r.drawn = time.Now(), make(chan struct{})
}

// awaits reports curtains that wait for a survey.
func (r *curtainRun) awaits() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.drawn != nil
}

// surveyed says that a survey which started at asked is on the surface.
func (r *curtainRun) surveyed(asked time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.drawn != nil && !asked.Before(r.drawnAt) {
		close(r.drawn)
		r.drawn = nil
	}
}

// curtains are the curtains of the last shutdown and of the last restore.
func (m Model) curtains() []*curtainRun {
	return slices.DeleteFunc([]*curtainRun{m.shut.walk.curtain, m.sessions.walk.curtain}, func(r *curtainRun) bool { return r == nil })
}

// inSight tells the curtains whether the surface has the focus: with it, the
// surface is over them.
func (m Model) inSight(focused bool) {
	for _, r := range m.curtains() {
		r.mu.Lock()
		r.insight = focused
		r.mu.Unlock()
	}
}

// quit ends the curtains of both walks, so that no socket file outlives the
// surface, and quits.
func (m Model) quit() tea.Cmd {
	for _, r := range m.curtains() {
		r.lift()
	}
	return tea.Quit
}

// back is the raise of the surface once its curtains are gone: they took the
// focus from the popup, whose overlay rule hid it then. With no curtain up
// the surface was never covered, and back is nil.
func (r *curtainRun) back(c *core.Core, popup bool) tea.Cmd {
	if !r.up() {
		return nil
	}
	return raiseSelf(c, popup)
}

// hide uncovers the desktop while the walk runs. Once the walk ended it does
// nothing: the summary stays up, as the show of the end brings it back.
func (r *curtainRun) hide(c *core.Core) tea.Cmd {
	return func() tea.Msg {
		r.shade.Lock()
		defer r.shade.Unlock()
		if r.ended() {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), hostWait)
		defer cancel()
		_ = c.HideCurtains(ctx)
		r.mu.Lock()
		r.hiding = false
		r.mu.Unlock()
		return nil
	}
}

// show brings a hidden curtain back for the summary.
func (r *curtainRun) show(c *core.Core) tea.Cmd {
	return func() tea.Msg {
		r.shade.Lock()
		defer r.shade.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), hostWait)
		defer cancel()
		_ = c.ShowCurtains(ctx)
		return nil
	}
}

// ended reports a walk whose end the curtains were sent.
func (r *curtainRun) ended() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state.End != nil
}

// send hands the state to the curtains, when they are up. The caller holds
// mu.
func (r *curtainRun) send() {
	if r.srv != nil {
		r.srv.Send(r.state)
	}
}

// curtainMsg is one press on a curtain of that run; ok is false once its
// socket is closed.
type curtainMsg struct {
	cmd  curtain.Command
	from *curtainRun
	ok   bool
}

// waitCurtain delivers the next press on the run's curtains to the update
// loop, once they opened.
func waitCurtain(r *curtainRun) tea.Cmd {
	if r == nil {
		return nil
	}
	return func() tea.Msg {
		<-r.opened
		if r.commands == nil {
			return nil
		}
		cmd, ok := <-r.commands
		return curtainMsg{cmd: cmd, from: r, ok: ok}
	}
}

// curtained takes a press on a curtain as the surface's own: cancel is the
// first ctrl+c, quit the second. Esc on a curtain hides
// the curtains and leaves the walk running. The summary's Close ends them, as
// does the last curtain gone some other way, closed by the window manager or
// crashed: a run with no curtain left keeps no socket open.
func (m Model) curtained(msg curtainMsg) (tea.Model, tea.Cmd) {
	if !msg.ok {
		return m, nil
	}
	next := waitCurtain(msg.from)
	w := m.runningWalk()
	ours := w != nil && w.curtain == msg.from
	switch msg.cmd {
	case curtain.Cancel:
		if ours && !w.cancelled {
			m.cancelWalk()
		}
	case curtain.Quit:
		if ours {
			return m.quitWalk()
		}
	case curtain.Hide:
		msg.from.away()
		return m, tea.Batch(next, msg.from.hide(m.core))
	case curtain.Shown:
		msg.from.backUp()
	case curtain.Close, curtain.Gone:
		return m, msg.from.lift()
	}
	return m, next
}

// closeRows are a shutdown's steps, none walked yet, and the step of each.
func closeRows(plan []core.CloseStep) ([]curtain.Row, []stepKey) {
	rows, steps := make([]curtain.Row, 0, len(plan)), make([]stepKey, 0, len(plan))
	for _, s := range plan {
		rows = append(rows, curtain.Row{Project: string(s.Project), Label: s.Name(), State: curtain.RowWaiting})
		steps = append(steps, closeKey(s))
	}
	return rows, steps
}

// restoreRows are a restore's steps, none walked yet, and the step of each.
func restoreRows(plan []core.RestoreStep) ([]curtain.Row, []stepKey) {
	rows, steps := make([]curtain.Row, 0, len(plan)), make([]stepKey, 0, len(plan))
	for _, s := range plan {
		rows = append(rows, curtain.Row{Project: string(s.Project), Label: string(s.Target), State: curtain.RowWaiting})
		steps = append(steps, restoreKey(s))
	}
	return rows, steps
}

// restoreKey is a restore step as the curtain finds it: a target of a
// project.
func restoreKey(s core.RestoreStep) stepKey {
	return stepKey{project: s.Project, target: s.Target}
}

// closeRow is what a close step came to: one left open is skipped, with why.
func closeRow(r core.CloseResult) curtain.Row {
	switch {
	case r.Err != nil:
		return curtain.Row{State: curtain.RowFailed, Note: r.Note()}
	case r.Open || r.Action.Leaves():
		return curtain.Row{State: curtain.RowSkipped, Note: r.Note()}
	}
	return curtain.Row{State: curtain.RowDone}
}

// restoreRow is what a restore step came to: a target that runs is done, with a
// note on each agent the restore did not start in it, and one that is not up is
// skipped, with why.
func restoreRow(r core.RestoreResult) curtain.Row {
	switch {
	case r.Err != nil:
		return curtain.Row{State: curtain.RowFailed, Note: openReason(r)}
	case r.Action != core.RestoreRunning && (r.Action != core.RestoreLaunch || r.Ref.IsZero()):
		return curtain.Row{State: curtain.RowSkipped, Note: r.Note()}
	}
	var skipped []string
	for i, o := range r.Agents {
		if o.Skips() {
			agent := strings.TrimSpace(recordedHarness(r.Resumes[i].Harness) + " " + string(r.Resumes[i].Session))
			skipped = append(skipped, fmt.Sprintf("%s skipped (%s)", agent, agentSkip(r, i)))
		}
	}
	return curtain.Row{State: curtain.RowDone, Note: strings.Join(skipped, "; ")}
}

// openReason is why a restore step failed, on a row that names its target: the
// host's own reason where the error is the open of that target.
func openReason(r core.RestoreResult) string {
	var open *core.OpenError
	if errors.As(r.Err, &open) && open.Target == r.Target {
		return open.Err.Error()
	}
	return r.Err.Error()
}

// shutdownEnd is the curtain's end of a full shutdown: closed is what it
// closed, unreached what a cancel left.
func shutdownEnd(closed core.Closed, unreached int, cancelled bool) curtain.End {
	_, open, failed := closed.Counts()
	summary := closed.Summary(unreached)
	switch {
	case cancelled:
		return curtain.End{Title: "Shutdown cancelled", Summary: summary}
	case open > 0 || failed > 0:
		return curtain.End{Title: "Shutdown finished with problems", Summary: summary}
	}
	return curtain.End{OK: true, Title: "Shutdown done", Summary: summary}
}

// restoreEnd is the curtain's end of a restore. back is the return home's
// failure; one the cancel stopped is the cancel's. An agent left out of a
// workspace that ran already is no problem: the restore leaves such a workspace
// as it is (decisions/0234). The summary stays up all the same, to be read.
func restoreEnd(msg restoredMsg, cancelled bool) curtain.End {
	opened, pending, failed := msg.restored.Counts()
	skipped, agents := msg.restored.Skipped()
	agentsSkipped := "agents skipped"
	if agents == 1 {
		agentsSkipped = "agent skipped"
	}
	summary := summarize(fmt.Sprintf("%d opened", opened), tally{pending, "not up yet"}, tally{failed, "failed"},
		tally{skipped, "skipped"}, tally{agents, agentsSkipped}, tally{msg.notReached, "not reached"})
	switch {
	case msg.err != nil:
		return curtain.End{Title: "Restore failed", Summary: msg.err.Error()}
	case cancelled:
		return curtain.End{Title: "Restore cancelled", Summary: summary}
	case failed > 0:
		return curtain.End{Title: "Restore finished with problems", Summary: summary}
	case msg.back != nil:
		return curtain.End{Title: "Restore finished with problems", Summary: summary + " · " + msg.back.Error()}
	case pending > 0 || skipped > 0 || agents > notResumed(msg.restored):
		return curtain.End{Title: "Restore finished with problems", Summary: summary}
	case agents > 0:
		return curtain.End{Title: "Restore done", Summary: summary}
	}
	return curtain.End{OK: true, Title: "Restore done", Summary: summary}
}

// notResumed counts the agents a restore left out because their workspace ran
// already.
func notResumed(restored core.Restored) int {
	n := 0
	for _, r := range restored {
		for _, o := range r.Agents {
			if o == core.AgentNotResumed {
				n++
			}
		}
	}
	return n
}

// failedEnd is the end of a shutdown that stopped on an error before its steps.
func failedEnd(cancelled bool, err error) curtain.End {
	if cancelled {
		return curtain.End{Title: "Shutdown cancelled", Summary: err.Error()}
	}
	return curtain.End{Title: "Shutdown failed", Summary: err.Error()}
}

// tally is a count of a restore's steps or agents and what came of them.
type tally struct {
	n    int
	word string
}

// summarize is first, then each tally that is not zero.
func summarize(first string, more ...tally) string {
	parts := []string{first}
	for _, t := range more {
		if t.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", t.n, t.word))
		}
	}
	return strings.Join(parts, " · ")
}
