package main

import (
	"bytes"
	"errors"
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
	"github.com/charmbracelet/x/ansi"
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
// own, keys, and writes to the page, which has the real one: until the
// machine's surface draws, Esc and ctrl+c leave, every other key is dropped, and
// so is what a login shell there prints. From then on each key goes to ssh.
type connecting struct {
	in      *os.File
	out     io.Writer
	machine string
	cooked  *term.State // nil for no terminal
	keys    *os.File    // what ssh reads, nil for no terminal
	master  *os.File    // the other end of keys
	resized chan os.Signal
	left    atomic.Bool // the person left
	greeted atomic.Bool // the machine's revier answered
	drawing sync.Mutex  // held over a write to out that shown decides
	shown   bool        // the machine's surface has the terminal
	drew    bool        // the machine's surface came up, and not the words of a failure in its place
	last    []byte      // the end of the write before, which can hold the start of a sequence
	over    chan struct{}
	ends    *os.File // closed as the visit is over, which wakes the wait for a key
	watched sync.WaitGroup
}

// showConnecting draws the page and takes the keys. leave ends the visit.
func showConnecting(in *os.File, out io.Writer, machine string, leave func()) (*connecting, error) {
	c := &connecting{in: in, out: out, machine: machine, resized: make(chan os.Signal, 1), over: make(chan struct{})}
	if terminal(in, out) {
		var err error
		if c.master, c.keys, err = openTerminal(); err != nil {
			return nil, err
		}
		if c.cooked, err = term.MakeRaw(int(in.Fd())); err != nil {
			return nil, err
		}
		signal.Notify(c.resized, syscall.SIGWINCH)
		c.resize()
	}
	_, _ = io.WriteString(out, alternateScreen+"\x1b[?25l")
	c.draw()
	if c.cooked != nil {
		ended, ends, err := os.Pipe()
		if err != nil {
			c.end()
			return nil, err
		}
		c.ends = ends
		c.watched.Go(c.follow)
		c.watched.Go(func() {
			defer func() { _ = ended.Close() }()
			c.watch(ended, leave)
		})
	}
	return c, nil
}

// terminal reports whether in and out are a terminal.
func terminal(in *os.File, out io.Writer) bool {
	shown, ok := out.(*os.File)
	return ok && term.IsTerminal(int(in.Fd())) && term.IsTerminal(int(shown.Fd()))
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
	is, err := unix.IoctlGetWinsize(int(c.in.Fd()), unix.TIOCGWINSZ)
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
		if cols, rows, err := term.GetSize(int(c.in.Fd())); err == nil {
			w, h = cols, rows
		}
	}
	colours := colorprofile.Ascii
	if !noColour(os.Getenv) {
		colours = colorprofile.Detect(c.out, os.Environ())
	}
	th := configuredTheme().In(colours)
	if th.Ground != nil {
		_, _ = io.WriteString(c.out, ansi.SetForegroundColor(hexOf(th.Text))+ansi.SetBackgroundColor(hexOf(th.Ground)))
	}
	page := strings.ReplaceAll(tui.Connecting(th, c.machine, w, h), "\n", "\r\n")
	_, _ = io.WriteString(c.out, "\x1b[2J\x1b[H")
	_, _ = io.WriteString(&colorprofile.Writer{Forward: c.out, Profile: colours}, page)
}

// follow keeps the size of ssh's terminal, and the page while it shows, to that
// of the real one until the visit is over.
func (c *connecting) follow() {
	for {
		select {
		case <-c.over:
			return
		case <-c.resized:
			if c.resize() {
				// The signal reached ssh too, maybe before the size did.
				_ = syscall.Kill(0, syscall.SIGWINCH)
			}
			c.redraw()
		}
	}
}

// redraw draws the page again, unless the machine's surface stands there.
func (c *connecting) redraw() {
	c.drawing.Lock()
	defer c.drawing.Unlock()
	if !c.shown {
		c.draw()
	}
}

// watch reads the keys until the visit is over, which ends ended.
func (c *connecting) watch(ended *os.File, leave func()) {
	in := int(c.in.Fd())
	b := make([]byte, 4096)
	for {
		wait := []unix.PollFd{{Fd: int32(in), Events: unix.POLLIN}, {Fd: int32(ended.Fd()), Events: unix.POLLIN}}
		if _, err := unix.Poll(wait, -1); err != nil {
			continue
		}
		if wait[1].Revents != 0 {
			return
		}
		n, err := unix.Read(in, b)
		// The key is for what the person saw as it was typed.
		shown := c.surfaceShown()
		if !shown && n > 0 && escAlone(b[:n]) && moreWithin(in, escWait) {
			rest, _ := unix.Read(in, b[n:])
			if rest = max(rest, 0); c.surfaceShown() {
				// The surface came up since: this is typed at it, or what it
				// asked the terminal for.
				_, _ = c.master.Write(b[n : n+rest])
			} else {
				n += rest
			}
		}
		switch {
		case errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN):
		case err != nil || n < 1:
			// The terminal is gone, and ssh does not see that.
			leave()
			return
		case c.typed(b[:n], shown):
			leave()
			return
		}
	}
}

// surfaceShown reports whether the machine's surface has the terminal.
func (c *connecting) surfaceShown() bool {
	c.drawing.Lock()
	defer c.drawing.Unlock()
	return c.shown
}

// moreWithin reports whether in has more to read within d.
func moreWithin(in int, d time.Duration) bool {
	for until := time.Now().Add(d); ; {
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(in), Events: unix.POLLIN}}, int(max(time.Until(until), 0).Milliseconds()))
		if !errors.Is(err, unix.EINTR) {
			return n > 0
		}
	}
}

// typed takes whole keys, typed at the machine's surface or, with shown false,
// at the page, and reports whether the person left with them.
func (c *connecting) typed(keys []byte, shown bool) (left bool) {
	switch {
	case shown:
		_, _ = c.master.Write(keys)
	case leavesConnecting(keys):
		c.left.Store(true)
		return true
	}
	return false
}

// leavesConnecting reports whether keys hold ctrl+c or are Esc alone.
func leavesConnecting(keys []byte) bool {
	return bytes.ContainsRune(keys, '\x03') || escAlone(keys)
}

// escAlone reports keys that are Esc and nothing more: a key such as ↑ starts
// with the byte of Esc.
func escAlone(keys []byte) bool { return len(keys) > 0 && len(bytes.Trim(keys, "\x1b")) == 0 }

// escWait is how long the rest of a key can take after its Esc byte, as over a
// slow line. A variable, so a test does not race with it.
var escWait = 50 * time.Millisecond

// Write is what ssh writes. The first of it after the greeting is the machine's
// surface, which has the terminal from then on: what it asks the terminal for is
// answered on in.
func (c *connecting) Write(p []byte) (int, error) {
	if !c.greeted.Load() {
		return len(p), nil
	}
	c.drawing.Lock()
	defer c.drawing.Unlock()
	if !c.shown {
		_, _ = io.WriteString(c.out, ownColours)
	}
	c.shown = true
	seen := append(c.last, p...)
	c.drew = c.drew || bytes.Contains(seen, []byte(alternateScreen))
	c.last = seen[max(len(seen)-len(alternateScreen), 0):]
	return c.out.Write(p)
}

// alternateScreen is what a surface writes before it draws.
const alternateScreen = "\x1b[?1049h"

// cameUp reports whether the person saw the machine's surface.
func (c *connecting) cameUp() bool {
	c.drawing.Lock()
	defer c.drawing.Unlock()
	return c.drew
}

// ownColours gives the terminal its own text and background colour back, which
// a light theme set: this page's, or the machine's surface's that did not end by
// itself.
const ownColours = "\x1b]110\x1b\\\x1b]111\x1b\\"

// end gives the terminal back as it was.
func (c *connecting) end() {
	close(c.over)
	if c.ends != nil {
		_ = c.ends.Close()
	}
	if c.cooked != nil {
		// A key that waits for ssh to read it waits no longer.
		_ = c.keys.Close()
	}
	c.watched.Wait()
	_, _ = io.WriteString(c.out, ownColours+"\x1b[?25h\x1b[?1049l")
	if c.cooked != nil {
		signal.Stop(c.resized)
		_ = c.master.Close()
		_ = term.Restore(int(c.in.Fd()), c.cooked)
	}
}
