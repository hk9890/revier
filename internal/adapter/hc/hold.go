package hc

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/pkg/revier"
)

// AttachCmd is the revier command a view's window runs, as AttachPanel gives
// it: it is no command a user types.
const AttachCmd = "_hc-attach"

// heldLabel marks a finished terminal a window holds. Instances lists it, so
// the workspace stays the one instance a press raises, as a held kitty
// window does.
const heldLabel = "revier.held"

// heldLines is how much of a finished terminal's history a held window
// shows above its screen.
const heldLines = 1000

// heldWait bounds each call to the core once the attach has ended: the
// window waits for a person, not for the core.
const heldWait = 5 * time.Second

// titleWait bounds the call that titles a window: the attach waits for it,
// and until it runs the window echoes what is typed.
const titleWait = 300 * time.Millisecond

// heldPoll is how often a held window asks whether revier removed its
// terminal, as a close or a shutdown does.
const heldPoll = 500 * time.Millisecond

// lostNotice is how long a window without its core stays silent: a restart of
// the core is over sooner.
const lostNotice = time.Second

// lostPoll is how often a window without its core asks for it.
const lostPoll = 250 * time.Millisecond

// Attach titles the window, see title, and runs hc's attach of panel on the
// terminal in and out are, as long as the terminal lives: an attach that
// ended because the core restarted, as an update of hc does, runs again once
// the core answers. It ends when the core says the terminal ended, after the
// hold where that is revier's to hold, see hold; when hc's own key detached
// the window; and when the person closes a window whose core does not answer.
// Input typed while no attach runs is dropped, so a key meant for the program
// does not close the window. The window carries revier.AttachedVar, since a
// window without an attach hears nothing of its program. Beside the attach,
// Attach never starts a core: it dials the socket alone.
func (h *Host) Attach(ctx context.Context, bin string, panel revier.PanelID, in, out *os.File) error {
	shown := h.title(ctx, panel, out)
	for {
		attach := exec.CommandContext(ctx, bin, "attach", panel.String())
		attach.Stdin, attach.Stdout, attach.Stderr = in, out, out
		attachErr := attach.Run()
		markAttached(out, time.Time{})
		dropTyped(in)
		now, answered := h.untilAnswered(ctx, panel, in, out)
		if !answered {
			return nil
		}
		if !now.lives() || now.instance() != cmp.Or(shown.instance(), now.instance()) {
			held, err := h.hold(ctx, now, panel, in, out)
			if err != nil || held {
				return err
			}
			return attachErr
		}
		// The same core answers, so the attach did not lose it: the person
		// detached, or hc refused the attach.
		if now.core == shown.core {
			return attachErr
		}
		dropTyped(in)
		shown = h.title(ctx, panel, out)
		markAttached(out, time.Now())
	}
}

// shownTerminal is a terminal as one core answered it: zero for a terminal
// that is gone.
type shownTerminal struct {
	terminal
	core int // the pid of the core that answered
}

func (t shownTerminal) lives() bool { return t.State != "" && t.State != "finished" }

func (t shownTerminal) instance() string { return t.Labels[instanceLabel] }

// ask reads the terminal in a session of its own.
func (h *Host) ask(ctx context.Context, panel revier.PanelID) (shownTerminal, error) {
	s, err := h.dial(ctx, false)
	if err != nil {
		return shownTerminal{}, err
	}
	defer s.close()
	t := shownTerminal{core: s.pid}
	if err := s.call("terminal.get", map[string]any{"terminal": panel.String()}, &t.terminal); err != nil && !isNotFound(err) {
		return shownTerminal{}, err
	}
	return t, nil
}

// untilAnswered asks the core for the terminal until it answers. After
// lostNotice it says on out why it waits, and from then on Enter ends the
// wait: it reports false then, and when in ended.
func (h *Host) untilAnswered(ctx context.Context, panel revier.PanelID, in *os.File, out io.Writer) (shownTerminal, bool) {
	lost, said := time.Now(), false
	for {
		calls, cancel := context.WithTimeout(ctx, heldWait)
		t, err := h.ask(calls, panel)
		cancel()
		if err == nil {
			return t, true
		}
		if !said && time.Since(lost) > lostNotice {
			dropTyped(in)
			_, _ = fmt.Fprintf(out, "\r\n[%s; this window attaches again once hc answers; press Enter to close it]\r\n", oneLine(err.Error()))
			said = true
		}
		enter, ended := enterWithin(in, lostPoll)
		if ended || said && enter || ctx.Err() != nil {
			return shownTerminal{}, false
		}
	}
}

// enterWithin waits up to d for input on in, takes it, and reports whether it
// holds an Enter, and whether in has ended.
func enterWithin(in *os.File, d time.Duration) (enter, ended bool) {
	fds := []unix.PollFd{{Fd: int32(in.Fd()), Events: unix.POLLIN}}
	if n, err := unix.Poll(fds, int(d.Milliseconds())); n < 1 || err != nil {
		return false, false
	}
	b := make([]byte, 256)
	n, err := in.Read(b)
	return bytes.ContainsAny(b[:n], "\r\n"), err != nil
}

// dropTyped drops the input in holds that nothing read.
func dropTyped(in *os.File) {
	_ = unix.IoctlSetInt(int(in.Fd()), unix.TCFLSH, unix.TCIFLUSH)
}

// markAttached sets revier.AttachedVar on the window, zero for no attach.
func markAttached(out io.Writer, since time.Time) {
	value := "0"
	if !since.IsZero() {
		value = strconv.FormatInt(since.UnixNano(), 10)
	}
	_, _ = fmt.Fprintf(out, "\x1b]1337;SetUserVar=%s=%s\x07", revier.AttachedVar, base64.StdEncoding.EncodeToString([]byte(value)))
}

// title gives the window the panel's title, or the name of the program hc
// started in it, until the program sets one of its own: a terminal names a
// window with no title after the command it started, here the attach. hc's
// attach sends the title a program set already, which replaces this one. It
// is written to the window alone, never to hc's terminal, whose title a probe
// reads. A core that does not answer leaves the window untitled, as the attach
// is what matters. It returns the terminal, zero from a core that does not
// answer.
func (h *Host) title(ctx context.Context, panel revier.PanelID, out io.Writer) shownTerminal {
	calls, cancel := context.WithTimeout(ctx, titleWait)
	defer cancel()
	t, err := h.ask(calls, panel)
	if err != nil || t.State == "" {
		return t
	}
	_, _ = fmt.Fprintf(out, "\x1b]2;%s\x1b\\", cmp.Or(oneLine(t.Labels[titleLabel]), oneLine(programOf(t.terminal))))
	return t
}

// oneLine is s as one line of plain text: a control character would end the
// sequence that carries it.
func oneLine(s string) string {
	return strings.Join(strings.Fields(plain.Text(s)), " ")
}

// hold shows what t, a finished terminal of revier's, left on out, with how
// its program ended, and waits for Enter on in, then removes the terminal. A
// terminal revier removes meanwhile, as a close or a shutdown does, ends the
// hold too. The terminal carries heldLabel while held. It reports whether it
// held: a live terminal, one that is gone, one a kill ended and one started by
// hand are not held.
func (h *Host) hold(ctx context.Context, t shownTerminal, panel revier.PanelID, in io.Reader, out io.Writer) (bool, error) {
	if t.State != "finished" || t.Reason != "exited" || !isInstanceID(t.instance()) {
		return false, nil
	}
	calls, cancel := context.WithTimeout(ctx, heldWait)
	defer cancel()
	s, err := h.dial(calls, false)
	if err != nil {
		return false, err
	}
	defer s.close()
	if err := s.call("terminal.label", map[string]any{"terminal": panel.String(), "labels": map[string]string{heldLabel: "1"}}, nil); isNotFound(err) {
		return false, nil
	}
	text := "(revier could not read what it left)"
	var read struct {
		Text string `json:"text"`
	}
	if err := s.call("terminal.read", map[string]any{"terminal": panel.String(), "lines": heldLines}, &read); err == nil {
		text = strings.TrimSuffix(read.Text, "\n")
	}
	s.close()
	_, _ = fmt.Fprintf(out, "%s\n[%s %s; press Enter to close]", text, programOf(t.terminal), endOf(t.terminal))

	if h.waitForEnter(ctx, panel, in) {
		h.remove(ctx, panel)
	}
	return true, nil
}

// waitForEnter waits for Enter on in, '\r' or '\n' as the terminal's mode
// gives it, and reports true; or for the terminal to be gone, and reports
// false.
func (h *Host) waitForEnter(ctx context.Context, panel revier.PanelID, in io.Reader) bool {
	entered := make(chan struct{})
	go func() {
		b := make([]byte, 1)
		for {
			n, err := in.Read(b)
			if err != nil || (n == 1 && (b[0] == '\r' || b[0] == '\n')) {
				close(entered)
				return
			}
		}
	}()
	tick := time.NewTicker(heldPoll)
	defer tick.Stop()
	for {
		select {
		case <-entered:
			return true
		case <-ctx.Done():
			return false
		case <-tick.C:
			if !h.stillHeld(ctx, panel) {
				return false
			}
		}
	}
}

// stillHeld reports whether the core still holds the terminal. One that does not
// answer, as while it restarts, still holds it: the window keeps what it
// shows.
func (h *Host) stillHeld(ctx context.Context, panel revier.PanelID) bool {
	calls, cancel := context.WithTimeout(ctx, heldWait)
	defer cancel()
	t, err := h.ask(calls, panel)
	return err != nil || t.State != ""
}

// remove removes the terminal; one the sweep or a close removed is gone
// already.
func (h *Host) remove(ctx context.Context, panel revier.PanelID) {
	calls, cancel := context.WithTimeout(ctx, heldWait)
	defer cancel()
	s, err := h.dial(calls, false)
	if err != nil {
		return
	}
	defer s.close()
	_ = s.call("terminal.rm", map[string]any{"terminal": panel.String()}, nil)
}

// programOf is the name of the program a terminal ran.
func programOf(t terminal) string {
	if len(t.Argv) == 0 {
		return "the program"
	}
	return filepath.Base(t.Argv[0])
}

// endOf says how a finished terminal's program ended.
func endOf(t terminal) string {
	switch {
	case t.ExitCode != nil:
		return fmt.Sprintf("exited with code %d", *t.ExitCode)
	case t.Signal != nil:
		return fmt.Sprintf("ended on signal %d", *t.Signal)
	}
	return "ended"
}

// sweepAfter is how long a terminal whose program ended waits for a window
// to take it: a window that shows it holds it at once.
const sweepAfter = time.Minute

// sweep removes every finished terminal of revier's on this machine that
// ended over sweepAfter before now and that no window holds: one no window
// showed, as with no view or with kitty closed. A
// terminal on a machine hc added is that machine's revier's. It is one
// listing and one removal each, and a failure is left for the next sweep, as
// nothing waits on it.
func (s *session) sweep(now time.Time) {
	var list listResult
	if err := s.call("terminal.list", map[string]any{"all": true}, &list); err != nil {
		return
	}
	for _, t := range list.Terminals {
		if t.State != "finished" || t.FinishedMS == 0 || t.Labels[heldLabel] != "" ||
			strings.Contains(t.Address, "/") || !isInstanceID(t.Labels[instanceLabel]) {
			continue
		}
		if now.Sub(time.UnixMilli(t.FinishedMS)) > sweepAfter {
			_ = s.call("terminal.rm", map[string]string{"terminal": t.Address}, nil)
		}
	}
}
