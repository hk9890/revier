package tui

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/popupswitch"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// Another machine in this surface's place: its own revier draws on this
// terminal, and this surface waits until it ends (decisions/0231). A press of
// a desktop key over the popup is then that machine's, and nothing the person
// presses there is kept for a project here.

// LeftForMachines is the status that machine's surface ends with when the
// person asks for the list of machines there: this one opens it.
const LeftForMachines = 91

// FailedThere is the status of a visit that the machine's own revier refused: the
// machine answers.
const FailedThere = 92

// NoRevierThere is the status of a visit to a machine that answers and has no
// revier.
const NoRevierThere = 93

// LeftConnecting is the status of a visit the person left before the machine
// answered.
const LeftConnecting = 94

// FailedHere is the status of a visit that this desktop could not begin: it says
// nothing of the machine, which was not asked.
const FailedHere = 95

// FailedOnceUp is the status of a visit whose surface came up there and failed:
// the machine answers.
const FailedOnceUp = 96

// LostThere is the status of a visit whose surface came up there and ended since,
// with its line or by itself.
const LostThere = 97

// Reach is the command that shows the machine called host on this terminal,
// and where each press of a desktop key over it is written, one line each.
// The end of ctx ends it.
type Reach func(ctx context.Context, host string) (*exec.Cmd, io.WriteCloser, error)

// Version asks the machine called host for the version of its revier, and is
// revier.ErrNoRevier where the machine answers and has none.
type Version func(ctx context.Context, host string) (string, error)

// WithMachines lets the surface show another machine in its place, and the
// list of machines say what each one's revier answers. name is what this one
// is called, which the bar says where the list has others.
func (m Model) WithMachines(name string, others bool, reach Reach, version Version) Model {
	m.machine, m.others, m.reach, m.machines.version = name, others, reach, version
	return m
}

// WithDesktop makes the surface that of a machine called name on another
// one's desktop. Its key for the machines ends it, with leave called: the list
// is the desktop's. No window host is used there, whatever [hosts] names.
func (m Model) WithDesktop(name string, leave func()) Model {
	m.machine, m.leaves = name, leave
	m.config.windowSet = false
	return m
}

// WithReturn says that the surface of machine, which showed this one, waits, and
// comes back once this one ends: what quits another surface goes back there.
func (m Model) WithReturn(machine string) Model {
	m.keys = m.keys.returning(machine)
	return m
}

// visit is the other machine this surface shows, if any. The surface and the
// wait for the next desktop key share it.
type visit struct {
	mu      sync.Mutex
	on      bool
	presses io.WriteCloser
	end     func()
	left    bool // this surface ended it, for a press meant for this machine
}

func (v *visit) start(presses io.WriteCloser, end func()) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.on, v.presses, v.end = true, presses, end
}

// stop is the end of the visit, and reports whether this surface ended it.
func (v *visit) stop() (left bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.presses != nil {
		_ = v.presses.Close()
	}
	left = v.left
	v.on, v.presses, v.end, v.left = false, nil, nil, false
	return left
}

func (v *visit) is() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.on
}

// takes hands a press to the machine shown, and reports false with none. A
// press that picks an agent or a project names one of this machine: it ends
// the visit, and this surface takes it. The project of the window a raise was
// pressed over is this machine's too, and says nothing there.
func (v *visit) takes(msg core.PopupMessage) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.on {
		return false
	}
	switch msg.(type) {
	case core.PopupPick:
		v.left = true
		v.end()
		return false
	case core.PopupFocused:
		return true
	}
	line, err := popupswitch.Line(msg)
	if err == nil {
		_, err = io.WriteString(v.presses, line+"\n")
	}
	if err != nil {
		// Logs "machine: press" at Warn with err: a desktop key pressed over
		// the machine shown did not reach it, and does nothing.
		slog.Warn("machine: press", "err", err)
	}
	return true
}

// shows is Enter on a machine of the list, or the way out of it: the surface as
// it is for this one, another in its place.
type shows struct {
	host string
	here bool
}

func (s shows) apply(m *Model) tea.Cmd {
	if s.here {
		m.screen, m.redial = nil, ""
		return nil
	}
	return m.goTo(s.host)
}

// goTo gives the terminal to the machine's own surface until it ends.
func (m *Model) goTo(host string) tea.Cmd {
	m.redial, m.err = "", nil
	if m.reach == nil {
		return nil
	}
	ctx, end := context.WithCancel(context.Background())
	c, presses, err := m.reach(ctx, host)
	if err != nil {
		end()
		m.err = fail("machine", "", err)
		return nil
	}
	m.machines.last = host
	var said bytes.Buffer
	c.Stderr = &said
	m.visit.start(presses, end)
	return Exec(visited{process{c}}, func(err error) tea.Msg {
		end()
		return backMsg{host: host, err: err, said: said.String()}
	})
}

// visited is the process that shows another machine. Once it ended, what was
// typed for that machine and nobody read is dropped: it must not act here. The
// terminal is as it was before, also when the process was killed: this surface
// gives the shell back what it finds here.
type visited struct{ process }

func (v visited) Run() error {
	in, ok := v.Stdin.(*os.File)
	if !ok {
		return v.process.Run()
	}
	was, stateErr := term.GetState(int(in.Fd()))
	err := v.process.Run()
	if stateErr == nil {
		_ = term.Restore(int(in.Fd()), was)
	}
	_ = unix.IoctlSetInt(int(in.Fd()), unix.TCFLSH, unix.TCIFLUSH)
	return err
}

// backMsg is the end of another machine's surface: err as its process ended,
// and what it wrote to stderr.
type backMsg struct {
	host string
	err  error
	said string
}

// back is this machine again. The person asked for the list of machines there,
// or left it, or left while it was connected to, or the line was lost: then the
// list says why on its row, and the next raise tries the machine again first,
// since the popup stays on a machine until the person leaves it. A visit that
// this desktop could not begin is tried again too, but the footer says why: the
// machine's row is not to blame.
func (m Model) back(msg backMsg) (tea.Model, tea.Cmd) {
	left := m.visit.stop()
	// The marks of the raises over that machine are none for this surface.
	m.core.TakePopupHidden()
	m.errands++
	m.raisedOver = ""
	files := m.reloadAssisted()
	if msg.err == nil || left {
		m.screen = nil
		return m, files
	}
	status := 0
	if exit, ok := errors.AsType[interface {
		error
		ExitCode() int
	}](msg.err); ok {
		status = exit.ExitCode()
	}
	why := lastSaid(msg.said)
	if why == nil {
		why = msg.err
	}
	if status == FailedHere {
		// The list is as the person left it: no machine was asked.
		if !strings.Contains(why.Error(), msg.host) {
			why = fmt.Errorf("cannot show %s: %w", msg.host, why)
		}
		m.err, m.redial = failSaid(why), msg.host
		return m, tea.Batch(files, m.offScreen())
	}
	from := m.machines.from
	next, list := m.openMachines()
	m = next.(Model)
	// The list stands again for a machine that did not come up: Esc still leads to
	// the one it was opened from, where that is another. One that came up is where
	// the person was last.
	if from != msg.host && status != LostThere && status != FailedOnceUp {
		m.machines.from = from
	}
	switch status {
	case LeftForMachines:
		m.machines.hosts.Select(0)
		m.machines.from = msg.host
		return m, tea.Batch(files, list)
	case LeftConnecting:
		return m, tea.Batch(files, list)
	}
	if status == NoRevierThere {
		why = noRevier{why}
	}
	// Logs "machine: lost" at Warn with machine and err: the surface of
	// another machine ended by itself, or never came up. A visit that this desktop
	// could not begin writes the "tui" error of the footer in its place.
	slog.Warn("machine: lost", "machine", msg.host, "err", why)
	m.machines.lost(msg.host, why, status == FailedThere || status == FailedOnceUp)
	m.redial = msg.host
	return m, tea.Batch(files, list, m.offScreen())
}

// noRevier is why a machine that answers and has no revier could not be shown, in
// the words of the visit's process.
type noRevier struct{ error }

func (noRevier) Unwrap() error { return revier.ErrNoRevier }

// offScreen asks whether the popup is hidden: the machine's surface hid it, and
// this one did not see that. It answers as this surface's own hide does.
func (m Model) offScreen() tea.Cmd {
	if !m.popup {
		return nil
	}
	c, focuses := m.core, m.sched.focuses
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if hidden, err := c.PopupHidden(ctx); err != nil || !hidden {
			return nil
		}
		return hiddenMsg{focuses: focuses}
	}
}

// keepsRedial reports whether the machine to try again is still what the list in view
// is about: once the person is on another screen, or took the machine off the
// list, nothing goes back to it.
func (m Model) keepsRedial() bool {
	return m.redial != "" && m.screen == m.machines && !m.machines.adds && m.machines.has(m.redial)
}

// lastSaid is the last line revier wrote about a failure, nil for none.
func lastSaid(stderr string) error {
	var why error
	for l := range strings.Lines(stderr) {
		if said, ok := strings.CutPrefix(strings.TrimSpace(l), "revier: "); ok && !strings.HasPrefix(said, "warning: ") {
			why = errors.New(said)
		}
	}
	return why
}

// lost puts on the machine's row why it could not be shown, in place of the
// ask the screen just sent.
func (s *machinesScreen) lost(host string, why error, failed bool) {
	for i, item := range s.hosts.Items() {
		if it, ok := item.(hostItem); ok && it.host == host && !it.check.self {
			s.asks++
			c := machineCheck{ask: s.asks, answered: true, err: why, failed: failed}
			s.checks[host] = c
			s.hosts.SetItem(i, hostItem{host: host, check: &c})
			s.hosts.Select(i)
		}
	}
}

func (s *machinesScreen) has(host string) bool {
	_, ok := s.checks[host]
	return ok
}

func remoteName(th theme.Theme, machine string) string {
	return th.Remote.Render(th.Glyphs.Remote + " " + machine)
}

// thisMachine is what a text calls the machine it stands on.
const thisMachine = "this machine"

// here is what the texts of the surface call the machine it runs on: by its
// name on another one's desktop, where the list of machines calls that desktop
// this machine.
func (m Model) here() string {
	if m.leaves != nil {
		return m.machine
	}
	return thisMachine
}

// machineLead names the machine at the start of the top line, once there is
// another one to take it for: on the lists, and on another one's desktop on
// every screen. A long name is cut to a third of the line, and further where
// the title and the widest button after it, with the burger, need the room.
func (m Model) machineLead() string {
	w, _ := m.inner()
	room := max(w/3, minLeadName)
	if buttons := m.buttons(); len(buttons) > 0 {
		beside := lipgloss.Width("  "+m.theme.Glyphs.Remote+"  ") + lipgloss.Width(m.barModifier())
		if title := m.header().title; title != "" {
			beside += lipgloss.Width(title + "  ")
		}
		widest := 0
		for _, b := range buttons {
			widest = max(widest, barWidth([]barAction{b, {label: burgerLabel}}, m.barModifier()))
		}
		room = min(room, max(w-beside-widest, 1))
	}
	name := ellipsis(m.machine, room)
	switch {
	case m.machine == "":
		return ""
	case m.leaves != nil:
		return " " + remoteName(*m.theme, name) + "  "
	case !m.others || m.screen != nil:
		return ""
	}
	return " " + m.theme.NameDim.Render(name) + "  "
}

// minLeadName is the columns a machine's name keeps on a narrow terminal.
const minLeadName = 12

// titled is the title of the screen in view after the machine's name, where it
// has one there.
func (m Model) titled() string {
	return cmp.Or(m.machineLead(), " ") + m.theme.Header.Render(m.header().title)
}
