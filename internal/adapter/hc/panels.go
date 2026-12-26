package hc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/hk9890/revier/pkg/revier"
)

// Close ends every terminal of the instance, live or finished, and removes
// its record: hc has no group to close. The kill is the only close hc
// offers, so an agent gets about a second to save.
func (h *Host) Close(ctx context.Context, r revier.TargetRef) error {
	ref, err := h.parse(r)
	if err != nil {
		return err
	}
	if !ref.byHand() {
		// It checks on each connection that the ref's core answers.
		return h.closeLabelled(ctx, ref.core, map[string]string{instanceLabel: ref.key})
	}
	s, _, err := h.session(ctx, r, false)
	if err != nil {
		return err
	}
	defer s.close()
	return s.end(ref.key)
}

// ClosePanel ends one terminal of the instance and removes its record, as
// Close does each. A terminal of another instance is refused. A terminal hc
// no longer holds is closed already, as Close takes one.
func (h *Host) ClosePanel(ctx context.Context, r revier.TargetRef, panel revier.PanelID) error {
	s, ref, err := h.session(ctx, r, false)
	if err != nil {
		return err
	}
	defer s.close()
	err = s.holds(ref, r, panel)
	switch {
	case errors.Is(err, revier.ErrPanelGone):
		return nil
	case err != nil:
		return err
	}
	return s.end(panel.String())
}

// holds refuses a panel that is not a terminal of the ref's instance, live or
// finished. A terminal hc no longer holds, as one a close, a window or a sweep
// removed, or a shell that exited, is a panel that is gone: the error wraps
// revier.ErrPanelGone, which a read reports as such, a close takes as done,
// and a send fails on. One of another instance is errNotInInstance.
func (s *session) holds(ref ref, r revier.TargetRef, panel revier.PanelID) error {
	address := panel.String()
	if ref.byHand() {
		if address == ref.key {
			return nil
		}
		return fmt.Errorf("hc: panel %s: %w %s", address, errNotInInstance, r.ID)
	}
	var t terminal
	err := s.call("terminal.get", map[string]string{"terminal": address}, &t)
	if isNotFound(err) {
		return fmt.Errorf("%w: %w", revier.ErrPanelGone, err)
	}
	if err != nil {
		return err
	}
	if t.Labels[instanceLabel] != ref.key {
		return fmt.Errorf("hc: panel %s: %w %s", address, errNotInInstance, r.ID)
	}
	return nil
}

// errNotInInstance refuses a terminal of another instance. A close must not
// take it as done, so it is no revier.ErrPanelGone.
var errNotInInstance = errors.New("not in the instance")

// SendText types text into the terminal as given, with no key added: a
// submit is a "\r" of its own. hc's send adds Enter and its keys refuse
// many characters, so the bytes go as a viewer's automatic input instead:
// an attach that takes no size, carries them, and closes. Automatic input is
// not a person typing, so hc neither waits for a quiet moment nor holds a
// later send of its own back for it. A terminal of another instance is
// refused.
//
// The terminal's output is read and credited while the text goes: a core
// that streams output to a viewer that does not read it stops reading that
// viewer's input, and a long text into a busy terminal would wait forever.
func (h *Host) SendText(ctx context.Context, r revier.TargetRef, panel revier.PanelID, text string) error {
	s, ref, err := h.session(ctx, r, true)
	if err != nil {
		return err
	}
	defer s.close()
	if err := s.holds(ref, r, panel); err != nil {
		return err
	}
	var attached struct {
		Channel        uint32 `json:"channel"`
		AutomaticInput bool   `json:"automatic_input"`
	}
	params := map[string]any{"terminal": panel.String(), "cols": 0, "rows": 0, "resumed": true}
	if err := s.callFramed("terminal.attach", params, &attached); err != nil {
		return err
	}
	if !attached.AutomaticInput {
		return errors.New("hc: the attach to " + panel.String() + " takes no automatic input, which revier types with")
	}
	// The deferred close ends the read when a write fails. A CLOSE of the
	// core's before this one's own fails the send: the text was not all
	// taken.
	st := s.watch(attached.Channel)
	for b := []byte(text); len(b) > 0; {
		n := min(len(b), typedChunk)
		if err := st.open(); err != nil {
			return s.fail("terminal.attach", err)
		}
		if err := s.pay(st); err != nil {
			return s.fail("terminal.attach", err)
		}
		if err := s.writeFrame(attached.Channel, frameAutomatic, b[:n]); err != nil {
			return s.fail("terminal.attach", err)
		}
		b = b[n:]
	}
	if err := st.open(); err != nil {
		return s.fail("terminal.attach", err)
	}
	// The core's own CLOSE answers once the bytes before it are taken.
	if err := s.writeFrame(attached.Channel, frameClose, nil); err != nil {
		return s.fail("terminal.attach", err)
	}
	if err := s.untilClosed(st); err != nil {
		return s.fail("terminal.attach", err)
	}
	return nil
}

// typedChunk is the most bytes of text one frame carries: the output's
// credit goes back between two frames, so a long text does not stall the
// terminal's output while it goes.
const typedChunk = 64 << 10

// ReadPanel is the terminal's screen as plain text, a "\n" between two
// lines: hc reads no colour.
//
// It reads no history: to read the history of a
// full-screen program, such as an agent's TUI on the alternate screen, hc
// scrolls the program with wheel input, which a person attached to it sees,
// and hc's terminal record does not say which program is full-screen.
//
// A terminal hc says not_found of is a panel that is gone: the read wraps
// revier.ErrPanelGone, and so is one of another instance or of another core: the
// core answered, and the instance holds no such panel. hc reads a finished
// terminal it still holds as it was left.
func (h *Host) ReadPanel(ctx context.Context, r revier.TargetRef, panel revier.PanelID) (string, error) {
	s, ref, err := h.session(ctx, r, false)
	if err != nil {
		return "", err
	}
	defer s.close()
	err = s.holds(ref, r, panel)
	if errors.Is(err, errNotInInstance) {
		return "", fmt.Errorf("%w: %w", revier.ErrPanelGone, err)
	}
	if err != nil {
		return "", err
	}
	params := map[string]any{"terminal": panel.String(), "lines": 0}
	var read struct {
		Text string `json:"text"`
	}
	err = s.call("terminal.read", params, &read)
	if isNotFound(err) {
		return "", fmt.Errorf("%w: %w", revier.ErrPanelGone, err)
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(read.Text, "\n"), nil
}

// session is a session with the core that made the ref, and the ref taken
// apart.
func (h *Host) session(ctx context.Context, r revier.TargetRef, framed bool) (*session, ref, error) {
	ref, err := h.parse(r)
	if err != nil {
		return nil, ref, err
	}
	s, err := h.dial(ctx, framed)
	if errors.Is(err, errNoServer) {
		if _, missing := Program(); missing != nil {
			err = missing
		}
	}
	if err != nil {
		return nil, ref, err
	}
	if err := ref.current(s); err != nil {
		s.close()
		return nil, ref, err
	}
	return s, ref, nil
}

// AttachCommand is the argv that puts the calling terminal on the instance's
// first terminal, by its name: hc attaches one terminal, not a group. Once
// that terminal is closed, the attach fails, as AttachCommand has no context
// to list the instance with. From inside that terminal hc refuses the attach
// and says so; from any other terminal of the core it attaches. A private
// socket is carried along. The caller execs it; nothing here takes over a
// terminal.
func (h *Host) AttachCommand(r revier.TargetRef) ([]string, error) {
	ref, err := h.parse(r)
	if err != nil {
		return nil, err
	}
	bin, err := Program()
	if err != nil {
		return nil, err
	}
	target := ref.key
	if !ref.byHand() {
		target = terminalName(ref.key, 0)
	}
	argv := []string{bin, "attach", target}
	if h.Socket != "" {
		argv = append([]string{"env", "HC_SOCKET=" + h.Socket}, argv...)
	}
	return argv, nil
}

// AttachPanel is the argv a view's window runs to show one terminal of ref: hc's
// attach of its address, through revier's Attach, which titles the window,
// attaches again after a restart of the core, and holds the window once the
// terminal's program ends. The window
// starts in the view's own environment, not this process's, so the argv
// names hc and revier by their paths and the core by its socket, even when
// none was set here.
func (h *Host) AttachPanel(ref revier.TargetRef, panel revier.PanelID) ([]string, error) {
	bin, err := Program()
	if err != nil {
		return nil, err
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return nil, fmt.Errorf("hc: %w", err)
	}
	argv := []string{"env", "HC_SOCKET=" + h.socket()}
	// env reads a word with "=" in it as one more variable to set.
	if strings.Contains(h.Revier, "=") {
		return nil, fmt.Errorf("hc: the revier binary's path %s has a \"=\" in it, which env cannot run", h.Revier)
	}
	// A revier binary an upgrade removed under a running revier is no
	// window's: the window shows the terminal untitled and unheld, and ends
	// with the core.
	if _, err := os.Stat(h.Revier); h.Revier == "" || err != nil {
		return append(argv, path, "attach", panel.String()), nil
	}
	return append(argv, h.Revier, AttachCmd, path, panel.String(), ref.ID), nil
}
