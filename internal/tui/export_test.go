package tui

import (
	"testing"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// AwaitSwitch is the wait for the next press on the popup's socket.
func (m Model) AwaitSwitch() tea.Cmd { return m.awaitSwitch() }

// SwitchPressed is a press of the desktop's key on the focused popup, as it
// comes over the popup's socket.
func SwitchPressed() tea.Msg { return switchMsg{} }

// NewWithoutWaits is New with no close wait, no mirror gap, no spinner gap, no
// curtain lift, no hold of a sign and no wait before the quit of a full shutdown,
// the model every test builds: a shutdown whose host keeps a closed instance listed does not
// wait out core.CloseWait, and the ticks of the mirror and the spinner fire at
// once.
// TestASurfaceWaits builds with New, so the real ones stay pinned. A core with
// no ledger keeps its state under stateRoot.
func NewWithoutWaits(c *core.Core, projects []core.Project, stateRoot, configRoot string, cfg *config.Config, refresh time.Duration, th theme.Theme, start revier.ProjectName) Model {
	if c.Ledger == nil {
		c.Ledger = ledger.File{Root: stateRoot}
	}
	m := New(c, projects, stateRoot, configRoot, cfg, refresh, th, start)
	m.closeWait = 0
	m.mirrorGap = 0
	m.spinGap = 0
	m.curtainLift = 0
	m.quitWait = 0
	m.signHold = 0
	return m
}

// WithRefresh sets how long the surface waits between two refreshes.
func (m Model) WithRefresh(refresh time.Duration) Model {
	m.sched.refresh = refresh
	return m
}

// WithSpinner turns the spinner as fast as the program does, for a test that
// runs its ticks beside the model: with no wait between them, they would keep
// the loop busy.
func (m Model) WithSpinner() Model {
	m.spinGap = spinInterval
	return m
}

// LookupStart exposes the command Init runs for the starting project, so a
// test delivers its answer at a moment of its choosing.
func (m Model) LookupStart() tea.Cmd { return m.lookupStart() }

// Started is the lookup's answer that the surface starts on the project
// called name.
func Started(name revier.ProjectName) tea.Msg { return startMsg{name: name, ok: true} }

// Spin is one tick of the working spinner.
func Spin() tea.Msg { return spinMsg{} }

// Interval is how long the surface waits now for its next refresh.
func (m Model) Interval() time.Duration { return m.sched.interval(m.claiming()) }

// Ticked is the refresh tick that is out, as it arrives: a test delivers it
// without waiting it out.
func (m Model) Ticked() tea.Msg { return tickMsg{chain: m.sched.chain} }

// Hidden reports whether the popup takes itself as off the screen.
func (m Model) Hidden() bool { return m.sched.hidden }

// WithErr is the surface with err in its footer, as a failed press leaves it.
func (m Model) WithErr(err error) Model {
	m.err = err
	return m
}

// WithTheme is the surface repainted with th.
func (m Model) WithTheme(th theme.Theme) Model {
	m.applyTheme(th)
	next, _ := m.Update(nil)
	return next.(Model)
}

// RestoreCancelled is the answer of a restore of the session called name that was
// cancelled with left targets not reached.
func RestoreCancelled(name string, left int) tea.Msg {
	return restoredMsg{name: name, notReached: left}
}

// Saved is the answer of a save that went well, which leaves a note.
func Saved() tea.Msg { return savedMsg{} }

// SaveFailed is the answer of a save that failed.
func SaveFailed(err error) tea.Msg { return savedMsg{err: err} }

// ShutQuit is the end of the wait after a full shutdown, as it arrives: a
// test delivers it without waiting it out.
func ShutQuit() tea.Msg { return shutQuitMsg{} }

// WithClock replaces the clock the double-click window and a launch's claim are
// measured on, so a test decides how far apart two clicks were, and how old a
// launch is.
func (m Model) WithClock(now func() time.Time) Model {
	m.now = now
	return m
}

// CloseWait is how long a shutdown on the model waits for what it closed to
// go.
func (m Model) CloseWait() time.Duration { return m.closeWait }

// MirrorGap is how often the mirror on the model reads the panel with the
// focus.
func (m Model) MirrorGap() time.Duration { return m.mirrorGap }

// SpinGap is how long the spinner of the model shows one frame.
func (m Model) SpinGap() time.Duration { return m.spinGap }

// CurtainLift is how long the curtains of the model show a walk that went
// well, and QuitWait how long the result of a full shutdown stays.
func (m Model) CurtainLift() time.Duration { return m.curtainLift }

// WithCurtainLift is the model whose curtains lift after wait: a socket that
// closes at once can end before it wrote the walk's end.
func (m Model) WithCurtainLift(wait time.Duration) Model {
	m.curtainLift = wait
	return m
}

func (m Model) QuitWait() time.Duration { return m.quitWait }

// SignHold is how long the sign of a go that ended waits for a survey at most.
func (m Model) SignHold() time.Duration { return m.signHold }

// MirrorInterval, SpinInterval, CurtainLift, QuitAfterShutdown and SignHold are those
// waits of a surface that runs.
const (
	MirrorInterval    = mirrorInterval
	SpinInterval      = spinInterval
	CurtainLift       = curtainLift
	QuitAfterShutdown = quitAfterShutdown
	SignHold          = signHold
)

// Walking reports a shutdown or a restore that runs.
func (m Model) Walking() bool { return m.walking() }

// CurtainDrawWait makes curtains wait at most wait for the raised surface to
// draw, for the rest of the test.
func CurtainDrawWait(t *testing.T, wait time.Duration) {
	was := curtainDrawWait
	curtainDrawWait = wait
	t.Cleanup(func() { curtainDrawWait = was })
}

// ShortCurtainOpen makes a walk give up on its curtains after wait, for the
// rest of the test.
func ShortCurtainOpen(t *testing.T, wait time.Duration) {
	was := curtainOpenWait
	curtainOpenWait = wait
	t.Cleanup(func() { curtainOpenWait = was })
}

// Said is the model once the pane's ask for what the agents of the project
// under the cursor said has been answered, as the command it sends would
// answer it: at once, on this goroutine.
func (m Model) Said() Model {
	m.pane.asked = ""
	cmd := m.askDetails(nil)
	if cmd == nil {
		return m
	}
	next, _ := m.Update(cmd())
	return next.(Model)
}

// Mirrored is the model once the mirror's read of the agent the pane mirrors
// has answered, as the command its tick sends would answer it: at once, on
// this goroutine.
func (m Model) Mirrored() Model {
	next, _ := m.Update(mirrorTickMsg{gen: m.mirror.gen})
	m = next.(Model)
	_, a, ok := m.mirroring()
	if !ok {
		return m
	}
	next, _ = m.Update(m.mirror.readScreen(m.core, a)())
	return next.(Model)
}

// MirrorTicked is the model after one tick of the mirror's timer.
func (m Model) MirrorTicked() Model {
	next, _ := m.Update(mirrorTickMsg{gen: m.mirror.gen})
	return next.(Model)
}

// MirrorAsked is how many reads of a panel the mirror has sent for.
func (m Model) MirrorAsked() int { return m.mirror.seq }

// ScreenLines exposes the mirror's setting of a panel's screen.
func ScreenLines(text string, w int) []string { return screenLines(text, w) }

// Raised is the popup hidden and raised again, without the window host.
func (m Model) Raised() Model {
	m.popup = true
	next, _ := m.Update(hiddenMsg{focuses: m.sched.focuses})
	next, _ = next.Update(tea.FocusMsg{})
	return next.(Model)
}

// StaticCursors stops every text field's cursor from blinking. A blink is a
// command that sleeps half a second before it answers, and a test that runs
// the command a focus returns would otherwise wait it out.
func (m Model) StaticCursors() Model {
	for _, in := range []*textinput.Model{&m.input, &m.ainput, &m.agents.query, &m.create.path, &m.sessions.name, &m.config.chord, &m.config.text, &m.proj.edit, &m.fscreen.search, &m.fscreen.text} {
		st := in.Styles()
		st.Cursor.Blink = false
		in.SetStyles(st)
	}
	return m
}

// AssistArgs is `revier assist` as the surface runs it, after the binary's
// own path.
func (m Model) AssistArgs() []string { return m.assistArgs() }

// Assisted is the model once the assistant the surface handed the terminal to
// has exited with err, and the command that follows.
func (m Model) Assisted(err error) (Model, tea.Cmd) {
	next, cmd := m.Update(assistedMsg{err: err})
	return next.(Model), cmd
}

// Cloned is the model once the clone of p has ended with err, and the
// command that follows.
func (m Model) Cloned(p core.Project, err error) (Model, tea.Cmd) {
	next, cmd := m.Update(clonedMsg{project: p, err: err})
	return next.(Model), cmd
}

// ClonedAfterCancel is Cloned for a clone that del cancelled.
func (m Model) ClonedAfterCancel(p core.Project, err error) (Model, tea.Cmd) {
	next, cmd := m.Update(clonedMsg{project: p, err: err, cancelled: true})
	return next.(Model), cmd
}

// Selected is the text the selection a drag stands over would copy.
func (m Model) Selected() string { return m.sel.text() }

// GoAgentRow exposes what Enter on, or a click of, row i of the Agents
// section runs, so a test can name a row that is no longer there: a press
// that raced a refresh which removed agents.
func (m Model) GoAgentRow(i int) tea.Cmd { return m.goAgentRow(i) }

// Picked is the press of `revier popup` that picks, come over the popup's
// socket.
func Picked(pick core.PopupPick) tea.Msg { return pickMsg{pick: pick} }

// FocusedOn is the press's word, over the popup's socket, that the key that
// raises the hidden popup was pressed over a window of project.
func FocusedOn(project revier.ProjectName) tea.Msg { return focusedMsg{project: project} }

// GoPressed is a target key the desktop took over the popup, come over its
// socket.
func GoPressed(target revier.TargetName) tea.Msg { return goMsg{target: target} }

// HiddenByEsc is the popup after its hide, not yet raised.
func (m Model) HiddenByEsc() Model {
	m.popup = true
	next, _ := m.Update(hiddenMsg{focuses: m.sched.focuses})
	return next.(Model)
}

// Core is the core the surface runs on.
func (m Model) Core() *core.Core { return m.core }

// Projects is the projects the surface holds.
func (m Model) Projects() []core.Project { return m.projects }

// Clipboard is the answer of the clipboard to a ctrl+v that was the last press,
// with after in front of the cursor: its text, or why it could not be read.
func (m Model) Clipboard(after, text string, err error) tea.Msg {
	return clipboardMsg{moves: m.moves, after: after, text: text, err: err}
}

// FooterErrAt is when the error in the footer was set, which the logs screen
// opens on.
func (m Model) FooterErrAt() time.Time {
	at, _ := m.footerErr()
	return at
}
