package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/adapter/relay"
	"github.com/hk9890/revier/internal/adapter/ssh"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/pkg/revier"
)

// windowCmd is what a kitty window here runs to show a terminal of another
// machine, terminalCmd what that runs there, and connectedCmd what its ssh
// runs here once the machine let it in.
const (
	windowCmd    = "_window"
	terminalCmd  = "_terminal"
	connectedCmd = "_connected"
)

// terminalEnded is the status terminalCmd ends with once the terminal is over
// or the person detached it. The window closes on it alone: every other end
// is a lost line, so no accident takes a window away from a program that runs.
const terminalEnded = 90

// The wait before the window tries the machine again: the first, doubled on
// each failure up to the last. A connection that holds for steady after the
// machine let it in starts over: the revier there runs, and did not end at
// once.
const (
	firstRetry = 250 * time.Millisecond
	lastRetry  = 30 * time.Second
	steady     = 2 * time.Second
)

// answeredPoll is how often a window that waits looks whether the machine
// answered another window or command, and spread how far apart the windows
// that see it try: sshd refuses some of many connections at once.
const (
	answeredPoll = 200 * time.Millisecond
	spread       = 500 * time.Millisecond
)

// clocksAgree is the most two clocks differ that are taken for one.
const clocksAgree = 5 * time.Second

// restoreTerminal undoes what the far program set in this terminal, when the
// line was cut before its attach could: any sequence that was cut, the
// alternate screen, the keyboard, the mouse and the paste modes, the scroll
// region, the cursor and the colours.
const restoreTerminal = "\x18\x1b[?2026l\x1b[=0;1u\x1b[?1049l\x1b[=0;1u\x1b[>4;0m\x1b[?1l\x1b[?6l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1004l\x1b[?1006l\x1b[?2004l\x1b[?2031l\x1b[?2048l\x1b[?7h\x1b[?25h\x1b[r\x1b[0 q\x1b(B\x1b[0m\x1b]104\x1b\\\x1b]110\x1b\\\x1b]111\x1b\\\x1b]112\x1b\\"

// cmdWindow shows a terminal of another machine until it ends there. A line
// that is lost is made again, however long that takes: the program runs on
// without it. What is typed while there is no line is dropped, and the window
// says so.
func cmdWindow(args []string) error {
	if len(args) != 3 {
		return fmt.Errorf("usage: revier %s <machine> <terminal> <instance>", windowCmd)
	}
	remote, err := remoteMachine(args[0])
	if err != nil {
		return err
	}
	answered, err := answeredPath(args[0])
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	w := farWindow{machine: args[0], answered: answered, in: os.Stdin, out: os.Stdout, reason: remote.Reason, connect: func() *exec.Cmd {
		return remote.Window([]string{self, connectedCmd, strconv.Itoa(os.Getpid())},
			"revier", terminalCmd, strconv.Itoa(relay.Version), args[1], args[2], strconv.FormatInt(time.Now().UnixNano(), 10))
	}}
	return w.show()
}

// cmdConnected tells the window that its ssh is let in, and drops what was
// typed until then: ssh passes on every key it finds.
func cmdConnected(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: revier %s <pid>", connectedCmd)
	}
	pid, err := strconv.Atoi(args[0])
	if err != nil {
		return err
	}
	hc.DropTyped(os.Stdin)
	return syscall.Kill(pid, syscall.SIGUSR1)
}

// farWindow is one window, with what a test puts in place of ssh. answered is
// the file whose time says when the machine last answered a command here, or
// held a window's connection.
type farWindow struct {
	machine  string
	answered string
	in, out  *os.File
	connect  func() *exec.Cmd
	reason   func(stderr string, err error) (error, bool)
}

// show keeps the window's terminal raw throughout: a key that a cooked one
// makes a signal of would end the window while it connects.
func (w farWindow) show() error {
	cooked, err := term.MakeRaw(int(w.in.Fd()))
	if err != nil {
		return err
	}
	defer func() { _ = term.Restore(int(w.in.Fd()), cooked) }()
	connected := make(chan os.Signal, 1)
	signal.Notify(connected, syscall.SIGUSR1)
	defer signal.Stop(connected)
	wait := firstRetry
	for {
		// Until the attach there marks the window, it hears nothing.
		hc.MarkAttached(w.out, time.Time{})
		var said bytes.Buffer
		c := w.connect()
		c.Stdin, c.Stdout, c.Stderr = w.in, w.out, &said
		done := make(chan error, 1)
		go func() { done <- procgroup.Spec{Place: procgroup.RevierGroup, End: syscall.SIGTERM}.Run(c) }()
		held, err := w.watch(connected, done)
		if held {
			wait = firstRetry
		}
		if code, ended := ssh.Ended(err); ended && code == terminalEnded {
			return nil
		}
		hc.MarkAttached(w.out, time.Time{})
		why, refused := w.reason(said.String(), err)
		if err := w.await(why, refused, wait); err != nil {
			return err
		}
		wait = min(2*wait, lastRetry)
	}
}

// watch waits for the ssh to end, and reports whether its connection held. One
// that does marks the machine as answering, for the windows that wait.
func (w farWindow) watch(connected <-chan os.Signal, done <-chan error) (held bool, err error) {
	var settled <-chan time.Time
	for {
		select {
		case err := <-done:
			return held, err
		case <-connected:
			settled = time.After(steady)
		case <-settled:
			held = true
			markAnswered(w.machine)
		}
	}
}

// await says that the line is lost and why, and waits before the next try:
// about wait, or with refused until the person asks for it. Enter, and a
// machine that just answered another command, end the wait at once. It returns
// an error once the window has no terminal left.
func (w farWindow) await(why error, refused bool, wait time.Duration) error {
	next := "connecting again"
	if refused {
		next = "press Enter to try again"
	}
	_, _ = fmt.Fprintf(w.out, "%s\r\n\x1b[7m %s \x1b[0m\r\n%s\r\nWhat you type here is dropped; %s.\r\n", restoreTerminal,
		"The connection to "+w.machine+" is lost. The program there runs on.", ansi.Strip(why.Error()), next)
	// Windows that lost one machine together do not all come back at once.
	until := time.Now().Add(wait/2 + rand.N(wait))
	since := w.answeredAt()
	for refused || time.Now().Before(until) {
		enter, ended := hc.EnterWithin(w.in, answeredPoll)
		if ended {
			return io.EOF
		}
		if enter {
			break
		}
		if w.answeredAt().After(since) {
			time.Sleep(rand.N(spread))
			break
		}
	}
	return nil
}

func (w farWindow) answeredAt() time.Time {
	info, err := os.Stat(w.answered)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// cmdTerminal shows a terminal of this machine to a window on another one, and
// ends with terminalEnded once hc says that it is over. The instance it was in
// says that it is the same terminal: hc gives an address to another one only
// when its state was wiped. The desktop reads the window's marks by its own
// clock, so it sends its time.
func cmdTerminal(args []string) error {
	if len(args) == 0 || args[0] != strconv.Itoa(relay.Version) {
		return errors.New("the reviers do not match; update the older one")
	}
	if len(args) != 4 {
		return fmt.Errorf("usage: revier %s <version> <terminal> <instance> <time>", terminalCmd)
	}
	desktop, err := strconv.ParseInt(args[3], 10, 64)
	if err != nil {
		return fmt.Errorf("%q is no time", args[3])
	}
	// The time was read before the connection was made, so a small difference
	// is the line's and not the clocks'.
	ahead := time.Until(time.Unix(0, desktop))
	if ahead.Abs() < clocksAgree {
		ahead = 0
	}
	bin, err := hc.Program()
	if err == nil {
		bin, err = exec.LookPath(bin)
	}
	if err != nil {
		return err
	}
	h := &hc.Host{Now: func() time.Time { return time.Now().Add(ahead) }}
	if err := h.Attach(context.Background(), bin, revier.PanelID(args[1]), args[2], os.Stdin, os.Stdout); err != nil {
		return err
	}
	return farEnd(terminalEnded)
}
