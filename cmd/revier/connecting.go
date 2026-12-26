package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/charmbracelet/colorprofile"
	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/hk9890/revier/internal/tui"
)

// connecting is the page a visit shows until the machine's own surface has the
// terminal. It stands on the alternate screen, on which that surface then
// draws, so the shell's screen is as it was after the visit.
//
// ssh passes on every key it finds once the machine let it in, long before a
// slow login shell there comes to its revier. So ssh reads a terminal of its
// own, keys, and the page reads the real one: until the machine's surface is
// there Esc and ctrl+c leave and every other key is dropped, and from then on
// each one goes to ssh.
type connecting struct {
	out     io.Writer
	machine string
	cooked  *term.State // nil for no terminal
	keys    *os.File    // what ssh reads, nil for no terminal
	master  *os.File    // the other end of keys
	left    atomic.Bool // the person left
	shown   atomic.Bool // the machine's surface has the terminal
	over    chan struct{}
	watched sync.WaitGroup
}

// keyPoll is how often the page looks whether the visit is over.
const keyPoll = 50 * time.Millisecond

// showConnecting draws the page and takes the keys. leave ends the visit.
func showConnecting(out io.Writer, machine string, leave func()) (*connecting, error) {
	c := &connecting{out: out, machine: machine, over: make(chan struct{})}
	if terminal(out) {
		var err error
		if c.master, c.keys, err = openTerminal(); err != nil {
			return nil, err
		}
		if c.cooked, err = term.MakeRaw(int(os.Stdin.Fd())); err != nil {
			return nil, err
		}
		c.resize()
	}
	_, _ = io.WriteString(out, "\x1b[?1049h\x1b[?25l")
	c.draw()
	if c.cooked != nil {
		c.watched.Go(func() { c.watch(leave) })
	}
	return c, nil
}

// terminal reports whether a command here has a terminal: its input is one, and
// its output out.
func terminal(out io.Writer) bool {
	shown, ok := out.(*os.File)
	return ok && term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(shown.Fd()))
}

// openTerminal is a new terminal: what is written to master is typed on tty.
func openTerminal() (master, tty *os.File, err error) {
	fd, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open a terminal: %w", err)
	}
	master = os.NewFile(uintptr(fd), "/dev/ptmx")
	if err = unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err == nil {
		var n uint32
		if n, err = unix.IoctlGetUint32(fd, unix.TIOCGPTN); err == nil {
			tty, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
		}
	}
	if err != nil {
		_ = master.Close()
		return nil, nil, fmt.Errorf("open a terminal: %w", err)
	}
	return master, tty, nil
}

// resize gives ssh's terminal the size of the real one, and reports whether it
// had another.
func (c *connecting) resize() bool {
	is, err := unix.IoctlGetWinsize(int(os.Stdin.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return false
	}
	was, err := unix.IoctlGetWinsize(int(c.master.Fd()), unix.TIOCGWINSZ)
	if err != nil || *was == *is {
		return false
	}
	return unix.IoctlSetWinsize(int(c.master.Fd()), unix.TIOCSWINSZ, is) == nil
}

func (c *connecting) draw() {
	w, h := 80, 24
	if c.cooked != nil {
		if cols, rows, err := term.GetSize(int(os.Stdin.Fd())); err == nil {
			w, h = cols, rows
		}
	}
	page := strings.ReplaceAll(tui.Connecting(configuredTheme(), c.machine, w, h), "\n", "\r\n")
	_, _ = io.WriteString(c.out, "\x1b[2J\x1b[H")
	_, _ = io.WriteString(colorprofile.NewWriter(c.out, os.Environ()), page)
}

// watch reads the keys and follows the size of the terminal until the visit is
// over.
func (c *connecting) watch(leave func()) {
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)
	in := int(os.Stdin.Fd())
	b := make([]byte, 4096)
	for {
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(in), Events: unix.POLLIN}}, int(keyPoll.Milliseconds()))
		select {
		case <-c.over:
			return
		case <-resized:
			if c.resize() {
				// The signal reached ssh too, maybe before the size did.
				_ = syscall.Kill(0, syscall.SIGWINCH)
			}
			if !c.shown.Load() {
				c.draw()
			}
		default:
		}
		if err != nil || n < 1 {
			continue
		}
		if n, err = unix.Read(in, b); err != nil || n < 1 {
			continue
		}
		switch {
		case c.shown.Load():
			_, _ = c.master.Write(b[:n])
		case leavesConnecting(b[:n]):
			c.left.Store(true)
			leave()
			return
		}
	}
}

// leavesConnecting reports whether keys, as one read gave them, hold ctrl+c or
// are Esc alone: a key such as ↑ starts with the byte of Esc.
func leavesConnecting(keys []byte) bool {
	return bytes.ContainsRune(keys, '\x03') || len(keys) > 0 && len(bytes.Trim(keys, "\x1b")) == 0
}

// give leaves the terminal to the machine's surface.
func (c *connecting) give() { c.shown.Store(true) }

// end gives the terminal back as it was.
func (c *connecting) end() {
	close(c.over)
	if c.cooked != nil {
		// A key that waits for ssh to read it waits no longer.
		_ = c.keys.Close()
	}
	c.watched.Wait()
	_, _ = io.WriteString(c.out, "\x1b[?25h\x1b[?1049l")
	if c.cooked != nil {
		_ = c.master.Close()
		_ = term.Restore(int(os.Stdin.Fd()), c.cooked)
	}
}
