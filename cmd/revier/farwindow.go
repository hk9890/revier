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
	"strconv"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/adapter/relay"
	"github.com/hk9890/revier/internal/adapter/ssh"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/pkg/revier"
)

// windowCmd is what a kitty window here runs to show a terminal of another
// machine, and terminalCmd what that runs there.
const (
	windowCmd   = "_window"
	terminalCmd = "_terminal"
)

// terminalEnded is the status terminalCmd ends with once the terminal is over
// or the person detached it. The window closes on it alone: every other end
// is a lost line, so no accident takes a window away from a program that runs.
const terminalEnded = 90

// The wait before the window tries the machine again: the first, doubled on
// each failure up to the last. A machine that let the window in starts over.
const (
	firstRetry = 250 * time.Millisecond
	lastRetry  = 30 * time.Second
)

// answeredPoll is how often a window that waits looks whether the machine
// answered another window or command, and spread how far apart the windows
// that see it try: sshd refuses some of many connections at once.
const (
	answeredPoll = 200 * time.Millisecond
	spread       = 500 * time.Millisecond
)

// reattach is how long after a new connection began its attach may still not
// have passed on what the terminal reported: ssh, the login shell there and
// hc's attach come first.
const reattach = 10 * time.Second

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
	w := farWindow{machine: args[0], answered: answered, in: os.Stdin, out: os.Stdout, reason: remote.Reason, connect: func() *exec.Cmd {
		return remote.Window(answered, "revier", terminalCmd, strconv.Itoa(relay.Version), args[1], args[2])
	}}
	return w.show()
}

// farWindow is one window, with what a test puts in place of ssh. answered is
// the file whose time says when the machine last let one of its windows or a
// command in.
type farWindow struct {
	machine  string
	answered string
	in, out  *os.File
	connect  func() *exec.Cmd
	reason   func(stderr string, err error) (error, bool)
}

func (w farWindow) show() error {
	saved, err := term.GetState(int(w.in.Fd()))
	if err != nil {
		return err
	}
	wait := firstRetry
	for first := true; ; first = false {
		if !first {
			hc.MarkAttached(w.out, time.Now().Add(reattach))
		}
		before := w.answeredAt()
		var said bytes.Buffer
		c := w.connect()
		c.Stdin, c.Stdout, c.Stderr = w.in, w.out, &said
		err := procgroup.Spec{Place: procgroup.RevierGroup, End: syscall.SIGTERM}.Run(c)
		_ = term.Restore(int(w.in.Fd()), saved)
		if code, ended := ssh.Ended(err); ended && code == terminalEnded {
			return nil
		}
		hc.MarkAttached(w.out, time.Time{})
		if w.answeredAt().After(before) {
			wait = firstRetry
		}
		why, refused := w.reason(said.String(), err)
		if err := w.await(why, refused, wait); err != nil {
			_ = term.Restore(int(w.in.Fd()), saved)
			return err
		}
		_ = term.Restore(int(w.in.Fd()), saved)
		wait = min(2*wait, lastRetry)
	}
}

// await says that the line is lost and why, and waits before the next try:
// about wait, or with refused until the person asks for it. Enter, and a
// machine that just answered another command, end the wait at once. It returns
// an error once the window has no terminal left.
func (w farWindow) await(why error, refused bool, wait time.Duration) error {
	if _, err := term.MakeRaw(int(w.in.Fd())); err != nil {
		return err
	}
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
	return unix.IoctlSetInt(int(w.in.Fd()), unix.TCFLSH, unix.TCIFLUSH)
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
// when its state was wiped.
func cmdTerminal(args []string) error {
	if len(args) != 3 {
		return fmt.Errorf("usage: revier %s <version> <terminal> <instance>", terminalCmd)
	}
	if args[0] != strconv.Itoa(relay.Version) {
		return errors.New("the reviers do not match; update the older one")
	}
	bin, err := hc.Program()
	if err == nil {
		bin, err = exec.LookPath(bin)
	}
	if err != nil {
		return err
	}
	if err := (&hc.Host{}).Attach(context.Background(), bin, revier.PanelID(args[1]), args[2], os.Stdin, os.Stdout); err != nil {
		return err
	}
	return farEnd(terminalEnded)
}
