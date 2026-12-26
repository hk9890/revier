package main

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/relay"
	"github.com/hk9890/revier/internal/tui"
)

// A visit that this desktop cannot begin ends with a status of its own, and not
// with the one of a machine that ssh does not reach: no machine was asked.
func TestAVisitThisDesktopCannotBeginBlamesNoMachine(t *testing.T) {
	real := desktopFor
	t.Cleanup(func() { desktopFor = real })
	desktopFor = func(context.Context, string) (*relay.Desktop, error) {
		return nil, errors.New("this desktop cannot show the windows of box")
	}
	err := cmdVisit(io.Discard, []string{"box", visitPopup}, strings.NewReader(""))
	if status, say := outcome(err); status != tui.FailedHere || !say || !strings.Contains(err.Error(), "this desktop cannot show the windows of box") {
		t.Errorf("status %d, say %v, %v; want %d and the reason", status, say, err, tui.FailedHere)
	}
}

// The desktop tells the machine what the surface that comes back once its command
// ends is of: this machine, after a visit, and not after `revier --on` from a shell.
func TestTheDesktopSaysWhetherASurfaceComesBack(t *testing.T) {
	real := desktopFor
	t.Cleanup(func() { desktopFor = real })
	var desktop *relay.Desktop
	desktopFor = func(_ context.Context, host string) (*relay.Desktop, error) {
		desktop = &relay.Desktop{Machine: host}
		return desktop, nil
	}
	// With no directory for its socket, a run ends before it reaches ssh.
	t.Setenv("XDG_RUNTIME_DIR", "")
	here, err := os.Hostname()
	if err != nil {
		t.Skip("no hostname:", err)
	}
	for _, tc := range []struct {
		name    string
		run     func() error
		returns string
	}{
		{"a visit in a terminal", func() error {
			return cmdVisit(io.Discard, []string{"box", "terminal"}, strings.NewReader(""))
		}, here},
		{"a visit in the popup", func() error {
			return cmdVisit(io.Discard, []string{"box", visitPopup}, strings.NewReader(""))
		}, here},
		{"a shell", func() error { return cmdOn(io.Discard, []string{"box"}) }, ""},
	} {
		desktop = nil
		if err := tc.run(); err == nil || desktop == nil || desktop.Visit != tc.returns {
			t.Errorf("%s: %v, desktop %+v; want no connection, and Visit %q", tc.name, err, desktop, tc.returns)
		}
	}
}
