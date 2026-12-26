package hc

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/pkg/revier"
)

// AttachCmd is the revier command a view's window runs, as AttachPanel gives
// it: it is no command a user types.
const AttachCmd = "_hc-attach"

// heldLabel marks a finished terminal a window holds. Instances lists it, so
// the workspace stays the one instance a press raises.
const heldLabel = "revier.held"

// heldLines is how much of a finished terminal's history a held window
// shows above its screen.
const heldLines = 1000

// heldWait bounds each call to the core once the attach has ended: the
// window waits for a person, not for the core.
const heldWait = 5 * time.Second

// titleWait bounds the call that titles a window: the attach waits for it.
const titleWait = 300 * time.Millisecond

// heldPoll is how often a held window asks whether revier removed its
// terminal, as a close or a shutdown does.
const heldPoll = 500 * time.Millisecond

// lostNotice is how long a window without its core stays silent: a restart of
// the core is over sooner.
const lostNotice = time.Second

// lostPoll is how often a window without its core asks for it.
const lostPoll = 250 * time.Millisecond

// An attach that ends within briefAttach of its start did not work: the next
// one waits, lostPoll first and at most slowestAttach.
const (
	briefAttach   = time.Second
	slowestAttach = 5 * time.Second
)

// Attach titles the window, see title, and runs hc's attach of panel on the
// terminal in and out are, again and again while the program lives: a restart
// of the core, as an update of hc makes, a lost connection and hc's own detach
// key all end an attach and no program. It ends when the core says that the
// terminal ended, after the hold where that is revier's to hold, see holdable,
// and when the person closes a window whose core does not answer.
//
// ref is the instance the panel is in, by its ref's id, which says that the
// address still names the same terminal; "" checks nothing. The window's
// terminal is raw: a key typed while no attach runs, meant for the program, is
// dropped and sends this process no signal. The window carries
// revier.AttachedVar, since a window without an attach hears nothing of its
// program. Beside the attach, Attach never starts a core: it dials the socket
// alone.
func (h *Host) Attach(ctx context.Context, bin string, panel revier.PanelID, ref string, in, out *os.File) error {
	cooked, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		return fmt.Errorf("hc: the window has no terminal: %w", err)
	}
	defer func() { _ = term.Restore(int(in.Fd()), cooked) }()
	pause := lostPoll
	for first := true; ; first = false {
		if t, answered := h.title(ctx, panel, out); answered && !t.is(ref) {
			return nil
		}
		// A window's first attach comes with the window, but over a line that
		// takes its time.
		if !first || h.Now != nil {
			MarkAttached(out, h.now())
		}
		began := time.Now()
		// The first attach brings what the program printed before it. A window
		// over a line is attached anew each time the line is made again, on a
		// scrollback that has that.
		history := first && h.Now == nil
		argv := []string{"attach", panel.String()}
		if history {
			argv = []string{"attach", "--history", strconv.Itoa(heldLines), panel.String()}
		}
		attach := exec.CommandContext(ctx, bin, argv...)
		attach.Stdin, attach.Stdout, attach.Stderr = in, out, out
		// An attach that outlived this process would take the keys typed for
		// what the window runs next.
		err := procgroup.Spec{Place: procgroup.RevierGroup, End: syscall.SIGTERM}.Run(attach)
		over := time.Now().UnixMilli()
		MarkAttached(out, time.Time{})
		t, answered := h.untilAnswered(ctx, panel, in, out)
		if !answered || !t.is(ref) {
			return nil
		}
		if t.State == "finished" {
			// An attach that lost its core, or that the person detached, ends well
			// too, and before the program does.
			shown := history && err == nil && t.FinishedMS > 0 && t.FinishedMS <= over
			return h.hold(ctx, t, panel, shown, in, out)
		}
		if time.Since(began) > briefAttach {
			pause = lostPoll
		} else {
			time.Sleep(pause)
			pause = min(2*pause, slowestAttach)
		}
		DropTyped(in)
	}
}

// answeredTerminal is a terminal as a core answered it: with no State for one
// that is gone.
type answeredTerminal struct {
	terminal
	core string // the permanent id of the core that answered
}

// is reports whether the terminal is there and in the instance of ref, the id
// of a revier.TargetRef: on another core, or in another instance, the address
// names a terminal that is not the window's. Every terminal is in "".
func (t answeredTerminal) is(ref string) bool {
	if t.State == "" {
		return false
	}
	core, key, ok := strings.Cut(ref, "/")
	if !ok {
		return true
	}
	return t.core == core && cmp.Or(t.Labels[instanceLabel], t.Address) == key
}

// ask reads the terminal in a session of its own.
func (h *Host) ask(ctx context.Context, panel revier.PanelID) (answeredTerminal, error) {
	s, err := h.dial(ctx, false)
	if err != nil {
		return answeredTerminal{}, err
	}
	defer s.close()
	t := answeredTerminal{core: s.hello.Core.ID}
	if err := s.call("terminal.get", map[string]any{"terminal": panel.String()}, &t.terminal); err != nil && !isNotFound(err) {
		return answeredTerminal{}, err
	}
	return t, nil
}

// untilAnswered asks the core for the terminal until it answers. After
// lostNotice it says on out why it waits, and from then on Enter ends the
// wait: it reports false then, and when in ended.
func (h *Host) untilAnswered(ctx context.Context, panel revier.PanelID, in *os.File, out io.Writer) (answeredTerminal, bool) {
	DropTyped(in)
	lost, said := time.Now(), false
	for {
		calls, cancel := context.WithTimeout(ctx, heldWait)
		t, err := h.ask(calls, panel)
		cancel()
		if err == nil {
			return t, true
		}
		if !said && time.Since(lost) > lostNotice {
			DropTyped(in)
			_, _ = fmt.Fprintf(out, "\r\n[%s; this window attaches again once hc answers; press Enter to close it]\r\n", oneLine(err.Error()))
			said = true
		}
		enter, ended := EnterWithin(in, lostPoll)
		if ended || said && enter || ctx.Err() != nil {
			return answeredTerminal{}, false
		}
	}
}

// EnterWithin waits up to d for input on in, takes it, and reports whether it
// is an Enter alone, which a pasted text that holds one is not, and whether in
// has ended.
func EnterWithin(in *os.File, d time.Duration) (enter, ended bool) {
	fds := []unix.PollFd{{Fd: int32(in.Fd()), Events: unix.POLLIN}}
	if n, err := unix.Poll(fds, int(d.Milliseconds())); n < 1 || err != nil {
		return false, false
	}
	b := make([]byte, 256)
	n, err := in.Read(b)
	return n == 1 && (b[0] == '\r' || b[0] == '\n'), err != nil
}

// DropTyped drops the input in holds that nothing read.
func DropTyped(in *os.File) {
	_ = unix.IoctlSetInt(int(in.Fd()), unix.TCFLSH, unix.TCIFLUSH)
}

// MarkAttached sets revier.AttachedVar on the window: when its attach started,
// zero for no attach.
func MarkAttached(out io.Writer, since time.Time) {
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
// is what matters. It returns the terminal, where a core answered.
func (h *Host) title(ctx context.Context, panel revier.PanelID, out io.Writer) (answeredTerminal, bool) {
	calls, cancel := context.WithTimeout(ctx, titleWait)
	defer cancel()
	t, err := h.ask(calls, panel)
	if err != nil || t.State == "" {
		return t, err == nil
	}
	_, _ = fmt.Fprintf(out, "\x1b]2;%s\x1b\\", cmp.Or(oneLine(t.Labels[titleLabel]), oneLine(programOf(t.terminal))))
	return t, true
}

// oneLine is s as one line of plain text: a control character would end the
// sequence that carries it.
func oneLine(s string) string {
	return strings.Join(strings.Fields(plain.Text(s)), " ")
}

// holdable reports a finished terminal that its window holds until Enter: one
// of revier's whose program ended on its own. One a kill ended and one started
// by hand are not held.
func (t answeredTerminal) holdable() bool {
	return t.State == "finished" && t.Reason == "exited" && isInstanceID(t.Labels[instanceLabel])
}

// clearWindow empties the window, its scrollback too, with the cursor at the top
// left. clearLine empties the line above the cursor, with the cursor at its
// start: hc's own word for the end, after its attach. A program can leave text
// under it. pushScreen moves the screen into kitty's scrollback, with the cursor
// at the top left.
const (
	clearWindow = "\x1b[H\x1b[2J\x1b[3J"
	clearLine   = "\x1b[A\r\x1b[2K"
	pushScreen  = "\x1b[22J\x1b[H"
)

// hold shows how the program of t, a finished terminal, ended, in place of
// hc's own word for it. Where shown says that the window's attach showed all that
// the program printed, that stays, with its colours. What a program left on the
// full screen went with the attach, so where t can have ended there, its text
// takes the screen and what the window has goes into the scrollback. A window
// with no such attach shows what t left as plain text, which is all hc gives of
// it, in place of what it has; text that cannot be read stays as it is. It waits for Enter on in, then removes the
// terminal. A terminal revier removes meanwhile, as a close or a shutdown does,
// ends the hold too. The terminal carries heldLabel while held. Input typed
// before the hold is dropped, so a key meant for the program does not close the
// window. A core that goes away takes no window with it: the hold waits for the
// next one, to read what the program left, and to remove the terminal.
func (h *Host) hold(ctx context.Context, t answeredTerminal, panel revier.PanelID, shown bool, in *os.File, out io.Writer) error {
	if !t.holdable() {
		return nil
	}
	left, held := h.whileAnswered(ctx, panel, in, out, func(s *session) (string, error) {
		if err := s.call("terminal.label", map[string]any{"terminal": panel.String(), "labels": map[string]string{heldLabel: "1"}}, nil); err != nil {
			return "", err
		}
		text, whole, err := s.left(panel, heldLines)
		switch {
		case shown && (whole || refused(err)):
			return clearLine, nil
		case refused(err):
			return "\n(revier could not read what it left)\n", nil
		case err != nil:
			return "", err
		case !shown:
			return clearWindow + text + "\n", nil
		}
		// The full screen has no lines above it. A terminal that has some ended
		// off it, and hc only misses older ones.
		screen, _, err := s.left(panel, 0)
		if err != nil && !refused(err) {
			return "", err
		}
		if err != nil || strings.TrimSpace(screen) != strings.TrimSpace(text) {
			return clearLine, nil
		}
		return clearLine + pushScreen + text + "\n", nil
	})
	if !held {
		return nil
	}
	left += fmt.Sprintf("[%s %s; press Enter to close]", programOf(t.terminal), endOf(t.terminal))
	// Dropped before the window asks for Enter, so an Enter that answers it
	// counts.
	DropTyped(in)
	// The terminal is raw, so a newline alone returns to no margin.
	_, _ = io.WriteString(out, strings.ReplaceAll(left, "\n", "\r\n")+"\x1b[K")
	for {
		enter, ended := EnterWithin(in, heldPoll)
		switch {
		case ended || ctx.Err() != nil:
			return nil
		case enter:
			h.whileAnswered(ctx, panel, in, out, func(s *session) (string, error) {
				return "", s.call("terminal.rm", map[string]any{"terminal": panel.String()}, nil)
			})
			return nil
		case !h.stillHeld(ctx, panel):
			return nil
		}
	}
}

// left is the text a terminal left, with lines of history above its screen.
// whole is false where hc misses some of it, and for a terminal that was full
// screen at any time.
func (s *session) left(panel revier.PanelID, lines int) (text string, whole bool, err error) {
	var read struct {
		Text     string `json:"text"`
		Complete bool   `json:"complete"`
	}
	err = s.call("terminal.read", map[string]any{"terminal": panel.String(), "lines": lines}, &read)
	return strings.TrimSuffix(read.Text, "\n"), read.Complete, err
}

// refused reports an error the core answered with, unlike one of a core that
// went away.
func refused(err error) bool {
	return errors.As(err, new(*apiError))
}

// whileAnswered runs calls on a session, again on the next core's when the one
// it runs on goes away. It reports false once the core refuses a call, as it
// does for a terminal that is gone, and once the person ends the wait for a
// core.
func (h *Host) whileAnswered(ctx context.Context, panel revier.PanelID, in *os.File, out io.Writer, calls func(*session) (string, error)) (string, bool) {
	for {
		bounded, cancel := context.WithTimeout(ctx, heldWait)
		s, err := h.dial(bounded, false)
		var got string
		if err == nil {
			got, err = calls(s)
			s.close()
		}
		cancel()
		if err == nil {
			return got, true
		}
		if refused(err) {
			return "", false
		}
		if _, answered := h.untilAnswered(ctx, panel, in, out); !answered {
			return "", false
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
