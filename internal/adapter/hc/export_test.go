package hc

import (
	"context"
	"io"
	"os"
	"testing"
	"time"

	"github.com/hk9890/revier/pkg/revier"
)

// SocketPath is socketPath, for the tests outside the package.
var SocketPath = socketPath

// CoreEnv is coreEnv, for the tests outside the package.
var CoreEnv = coreEnv

// CoreUnit is coreUnit, for the live tests of the core's start.
var CoreUnit = coreUnit

// SetHelloWait replaces helloWait for one test.
func SetHelloWait(t *testing.T, d time.Duration) {
	was := helloWait
	helloWait = d
	t.Cleanup(func() { helloWait = was })
}

// SetProcRoot replaces /proc.
func (h *Host) SetProcRoot(root string) { h.procRoot = root }

// Request is one call on a session of its own, for a live test that arranges
// or ends the core through hc's API, for what the host does not do.
func (h *Host) Request(ctx context.Context, method string, params, out any) error {
	s, err := h.dial(ctx, false)
	if err != nil {
		return err
	}
	defer s.close()
	return s.call(method, params, out)
}

// CorePID is the pid of the core that answers, for a live test that reads
// the core's own environment.
func (h *Host) CorePID(ctx context.Context) (int, error) {
	s, err := h.dial(ctx, false)
	if err != nil {
		return 0, err
	}
	defer s.close()
	return s.pid, nil
}

// Hold is hold of the terminal as the core answers it now, whose output the
// window does not have.
func (h *Host) Hold(ctx context.Context, panel revier.PanelID, in *os.File, out io.Writer) error {
	t, err := h.ask(ctx, panel)
	if err != nil {
		return err
	}
	return h.hold(ctx, t, panel, false, in, out)
}

// HoldShown is Hold in a window that has the output.
func (h *Host) HoldShown(ctx context.Context, panel revier.PanelID, in *os.File, out io.Writer) error {
	t, err := h.ask(ctx, panel)
	if err != nil {
		return err
	}
	return h.hold(ctx, t, panel, true, in, out)
}

// UntilAnswered is untilAnswered, and reports the terminal's state.
func (h *Host) UntilAnswered(ctx context.Context, panel revier.PanelID, in *os.File, out io.Writer) (string, bool) {
	t, answered := h.untilAnswered(ctx, panel, in, out)
	return t.State, answered
}

// Title is title, for the tests of a window's title.
func (h *Host) Title(ctx context.Context, panel revier.PanelID, out io.Writer) {
	h.title(ctx, panel, out)
}

// Sweep is sweep on a session of its own, at now.
func (h *Host) Sweep(ctx context.Context, now time.Time) error {
	s, err := h.dial(ctx, false)
	if err != nil {
		return err
	}
	defer s.close()
	s.sweep(now)
	return nil
}
