package main

import (
	"context"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/hk9890/revier/internal/adapter/relay"
	"github.com/hk9890/revier/internal/adapter/ssh"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/popupswitch"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// cmdTUI runs the surface. Without a terminal on its output - `revier | grep`,
// or a writer that is no file at all - it prints the table instead, so a
// script sees what it always saw. The table is bounded by ctx, the bound
// `revier list` has; the surface runs until the user ends it, so it ignores
// ctx.
func cmdTUI(ctx context.Context, a *app) error {
	if f, ok := a.out.(*os.File); !ok || !term.IsTerminal(int(f.Fd())) {
		return cmdList(ctx, a, nil)
	}
	th, err := a.cfg.Theme()
	if err != nil {
		return err
	}
	start, popup, pick := tuiStart(a)
	life, end := context.WithCancel(context.WithoutCancel(ctx))
	// What the surface started ends with it, a clone and git's helpers above
	// all. The cancel alone signals from a goroutine, which the end of the
	// process can outrun.
	defer func() {
		end()
		procgroup.KillAll()
	}()
	// The surface owns the terminal, so a state write that fails is in the
	// log and not on stderr.
	m := tui.New(a.core.WithLedger(ledger.File{Root: a.stateRoot, Cmd: invoked}), a.projects, a.stateRoot, a.cfgRoot, a.cfg, time.Second, th, start).
		WithAssistant(a.assistant).
		WithLife(life).
		WithHungEnd(procgroup.KillAll)
	if relayed != nil {
		return surfaceThere(m, relayed)
	}
	m = m.WithMachines(a.cfg.OwnName(), len(a.cfg.MachineHosts()) > 0, reachFrom(popup), versionOn)
	if popup {
		m = m.WithPopup().WithPick(pick)
		// A full shutdown or a restore from the popup runs under a curtain
		// on every monitor. Without its own path the
		// popup runs them with none.
		if self, err := os.Executable(); err == nil {
			m = m.WithCurtain(func(mon revier.Monitor, socket string, isMain bool) []string {
				return curtainArgv(self, mon, socket, isMain)
			})
		} else {
			// A popup with no path to its own binary logs a WARN
			// "popup: no curtain" with err at start.
			slog.Warn("popup: no curtain", "err", err)
		}
		if ln := listenForSwitch(); ln != nil {
			defer func() { _ = ln.Close() }()
			m = m.WithSwitchSocket(ln)
		}
	}
	return runSurface(m, colourOf(os.Getenv)...)
}

// versionOn asks the revier on host for its version.
func versionOn(ctx context.Context, host string) (string, error) { return ssh.New(host).Version(ctx) }

// surfaceThere runs the surface for another machine's desktop. It is the popup
// where its terminal is that desktop's, with neither a socket nor a curtain:
// both are the desktop's. It ends with tui.LeftForMachines when the person asks
// for the list of machines, which is the desktop's too.
func surfaceThere(m tui.Model, view *relay.View) error {
	leaves := false
	m = m.WithDesktop(view.Machine(), func() { leaves = true })
	if from := view.Visit(); from != "" {
		m = m.WithReturn(from)
	}
	if view.InPopup() {
		m = m.WithPopup().WithPresses(func() (core.PopupMessage, error) {
			for {
				select {
				case line := <-view.Presses():
					if msg, ok := popupswitch.Parse(line); ok {
						return msg, nil
					}
				case <-view.Lost():
					return nil, net.ErrClosed
				}
			}
		})
	}
	if err := runSurface(m, colourOf(os.Getenv)...); err != nil || !leaves {
		return err
	}
	return farEnd(tui.LeftForMachines)
}

// listenForSwitch is the socket the popup's surface takes the second press
// of the desktop's key on, and nil when it cannot have
// one: that press then raises the popup and does not switch its list. A
// socket it cannot listen on logs a WARN "popup: no switch socket" with err.
// Closing the socket removes its file.
func listenForSwitch() net.Listener {
	path, err := popupswitch.Path()
	if err == nil {
		ln, listenErr := popupswitch.Listen(path)
		if listenErr == nil {
			return ln
		}
		err = listenErr
	}
	slog.Warn("popup: no switch socket", "err", err)
	return nil
}

// colourOf is the colour the environment allows the surface. Any NO_COLOR
// that is not empty turns colour off, as no-color.org says; bold and reverse
// video stay.
func colourOf(getenv func(string) string) []tea.ProgramOption {
	if !noColour(getenv) {
		return nil
	}
	return []tea.ProgramOption{tea.WithColorProfile(colorprofile.Ascii)}
}

func noColour(getenv func(string) string) bool { return getenv("NO_COLOR") != "" }

// signalEnd is the surface ended by a signal: its terminal closed, or
// something stopped the process. It is a normal outcome, with the status a
// shell gives a command a signal ended.
type signalEnd struct{ sig syscall.Signal }

func (e signalEnd) Error() string { return "ended by signal: " + e.sig.String() }

// quitWait is how long a surface that a signal ended waits for its program
// to quit and give the terminal back, before it looks at who holds the
// terminal.
const quitWait = time.Second

// runSurface runs the surface until it quits or a signal ends it, and names
// the signal. The program runs without bubbletea's own handler, which does
// not catch a hangup and turns a termination into a quit that names no
// signal: a surface whose terminal closed ended with no line in the log.
//
// An interrupt ends nothing. The surface reads ctrl+c as a key, so the
// terminal sends an interrupt only while a command holds it (tui.Held), and
// that one is for the command.
//
// A signal quits the program through its event loop. Kill, from this
// goroutine, races with the event loop giving the terminal to a command or
// taking it back, and a command that ends on the same signal takes the
// terminal back into raw mode after Kill restored it. A command that holds
// the terminal and outlives the signal would hold the surface with it, so
// the surface ends with the terminal still released to that command. Only a
// program that holds the terminal itself and has not quit after a second
// wait is killed.
func runSurface(m tea.Model, opts ...tea.ProgramOption) error {
	defer expandTabs(os.Stdout)()
	p := tea.NewProgram(m, append(opts, tea.WithoutSignalHandler())...)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(signals)
	quit := make(chan error, 1)
	go func() {
		_, err := p.Run()
		quit <- err
	}()
	for {
		select {
		case err := <-quit:
			return err
		case sig := <-signals:
			if sig == syscall.SIGINT {
				continue
			}
			// Send blocks while a command holds the terminal.
			go p.Send(tea.Quit())
			endOnSignal(p, quit)
			return signalEnd{sig.(syscall.Signal)}
		}
	}
}

// expandTabs marks the terminal as one that expands tabs, until undo. The
// renderer then moves the cursor with no tab character: kitty puts a tab in the
// cell it starts on, and draws an icon two cells wide only where a space follows
// it, so a tab after an icon halved the icon. In raw mode the terminal expands
// nothing; a command that holds it meanwhile has its tabs shown as spaces.
func expandTabs(tty *os.File) (undo func()) {
	fd := int(tty.Fd())
	modes, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return func() {} // no terminal
	}
	was := modes.Oflag & unix.TABDLY
	setTabs(fd, unix.TAB3)
	return func() { setTabs(fd, was) }
}

// setTabs sets what the terminal does with a tab, and leaves its other modes as
// they are now.
func setTabs(fd int, tabs uint32) {
	if modes, err := unix.IoctlGetTermios(fd, unix.TCGETS); err == nil {
		modes.Oflag = modes.Oflag&^unix.TABDLY | tabs
		_ = unix.IoctlSetTermios(fd, unix.TCSETS, modes)
	}
}

// endOnSignal waits for a program sent a quit to end, and returns once it has
// or once a command holds the terminal past quitWait.
func endOnSignal(p *tea.Program, quit <-chan error) {
	select {
	case <-quit:
		return
	case <-time.After(quitWait):
	}
	if tui.Held() {
		return
	}
	select {
	case <-quit:
	case <-time.After(quitWait):
		p.Kill()
	}
}

// tuiStart reads what the surface needs from where it was started - the
// project it opens on, whether it is the popup, and the agent the popup was
// launched for - and then leaves.
//
// The popup's terminal says so in the environment, which is read and dropped
// here: what the surface launches must not take it for the popup. The value
// is the project `revier popup` resolved at the keypress, when the focused
// window was still the user's, or the one its pick named. The agent a pick
// named comes beside it, and is dropped the same way.
//
// The project of the working directory is read from the files, before the
// first frame. The one of the focused window lists every host, so the surface
// asks for it once it shows; in the popup it would find the popup itself, so
// the popup's answer stands. Neither is an error to miss: the TUI opens on
// the first row instead.
func tuiStart(a *app) (start revier.ProjectName, popup bool, pick core.PopupPick) {
	mark, popup := os.LookupEnv(core.PopupEnv)
	_ = os.Unsetenv(core.PopupEnv)
	agent := os.Getenv(core.PopupAgentEnv)
	_ = os.Unsetenv(core.PopupAgentEnv)
	if popup {
		pick.Agent = agent
	}
	if popup {
		if p, ok := a.project(revier.ProjectName(mark)); ok {
			start = p.Name
		}
	} else if p, err := a.core.ProjectFor(context.Background(), a.projects, core.Ask{Dir: workingDir()}); err == nil {
		start = p.Name
	}
	leaveStartDir()
	return start, popup, pick
}
