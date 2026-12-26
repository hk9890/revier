package main

import (
	"bytes"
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
// terminal. Until then it takes the keys: Esc and ctrl+c leave, and no other
// one shows or reaches a surface. It stands on the alternate screen, on which
// the machine's surface then draws, so the shell's screen is as it was after
// the visit.
type connecting struct {
	out     io.Writer
	machine string
	cooked  *term.State // nil for no terminal
	left    atomic.Bool // the person left
	over    chan struct{}
	once    sync.Once
	watched sync.WaitGroup
}

// keyPoll is how often the page looks whether it is over.
const keyPoll = 50 * time.Millisecond

// showConnecting draws the page and takes the keys. leave ends the visit.
func showConnecting(out io.Writer, machine string, leave func()) *connecting {
	c := &connecting{out: out, machine: machine, over: make(chan struct{})}
	if terminal(out) {
		c.cooked, _ = term.MakeRaw(int(os.Stdin.Fd()))
	}
	_, _ = io.WriteString(out, "\x1b[?1049h\x1b[?25l")
	c.draw()
	if c.cooked != nil {
		c.watched.Go(func() { c.watch(leave) })
	}
	return c
}

// terminal reports whether a command here has a terminal: its input is one, and
// its output out.
func terminal(out io.Writer) bool {
	shown, ok := out.(*os.File)
	return ok && term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(shown.Fd()))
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

// watch reads the keys and follows the size of the terminal until the page is
// over. ssh reads the same terminal once the machine let it in, so a key can be
// gone by the time it is read here: this end reads through an open file of its
// own, which does not block, and never takes what the machine's surface asks the
// terminal for.
func (c *connecting) watch(leave func()) {
	keys, err := unix.Open("/dev/tty", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	defer func() { _ = unix.Close(keys) }()
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)
	b := make([]byte, 256)
	for {
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(keys), Events: unix.POLLIN}}, int(keyPoll.Milliseconds()))
		typed := err == nil && n > 0
		select {
		case <-c.over:
			return
		case <-resized:
			c.draw()
		default:
		}
		if !typed {
			continue
		}
		if n, _ := unix.Read(keys, b); n > 0 && leavesConnecting(b[:n]) {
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

// stop leaves the terminal to the machine's surface.
func (c *connecting) stop() { c.once.Do(func() { close(c.over) }) }

// end gives the terminal back as it was.
func (c *connecting) end() {
	c.stop()
	c.watched.Wait()
	_, _ = io.WriteString(c.out, "\x1b[?25h\x1b[?1049l")
	if c.cooked != nil {
		_ = term.Restore(int(os.Stdin.Fd()), c.cooked)
	}
}
