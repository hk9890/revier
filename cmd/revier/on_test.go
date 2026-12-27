package main

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/relay"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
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

// A visit whose surface came up says so with its status, whatever ended it, and
// the end the person asked for keeps its own.
func TestTheEndOfAVisitSaysWhetherTheMachineCameUp(t *testing.T) {
	boom := errors.New("box: boom")
	for _, tc := range []struct {
		err            error
		before, cameUp int
		says           bool // the surface that waits reads the reason, once it came up
	}{
		{failedThere{boom}, tui.FailedThere, tui.FailedOnceUp, true},
		{boom, 1, tui.LostThere, true},
		{farEnd(143), 143, tui.LostThere, true},
		{farEnd(tui.LeftForMachines), tui.LeftForMachines, tui.LeftForMachines, false},
	} {
		if status, _ := outcome(endOfVisit(tc.err, false)); status != tc.before {
			t.Errorf("%v: status %d, want %d", tc.err, status, tc.before)
		}
		err := endOfVisit(tc.err, true)
		if status, say := outcome(err); status != tc.cameUp || say != tc.says || err.Error() != tc.err.Error() {
			t.Errorf("%v, came up: status %d, say %v, %v; want %d, %v and its own words", tc.err, status, say, err, tc.cameUp, tc.says)
		}
	}
	if err := endOfVisit(nil, true); err != nil {
		t.Errorf("a visit the person left = %v, want no error", err)
	}
}

// A desktop with no ssh asked no machine either.
func TestAVisitWithNoSshBlamesNoMachine(t *testing.T) {
	real := desktopFor
	t.Cleanup(func() { desktopFor = real })
	desktopFor = func(_ context.Context, host string) (*relay.Desktop, error) {
		return &relay.Desktop{Machine: host, View: hosttest.NewView("kitty")}, nil
	}
	t.Setenv("XDG_RUNTIME_DIR", testenv.SocketDir(t))
	testenv.NoTools(t)
	err := cmdVisit(io.Discard, []string{"box", "terminal"}, strings.NewReader(""))
	if status, say := outcome(err); status != tui.FailedHere || !say || !strings.Contains(err.Error(), "no ssh on this machine") {
		t.Errorf("status %d, say %v, %v; want %d and the reason", status, say, err, tui.FailedHere)
	}
}

// The desktop tells the machine whether a surface here comes back once its command
// ends: after a visit, and not after `revier --on` from a shell.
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
	for _, tc := range []struct {
		name    string
		run     func() error
		returns bool
	}{
		{"a visit in a terminal", func() error {
			return cmdVisit(io.Discard, []string{"box", "terminal"}, strings.NewReader(""))
		}, true},
		{"a visit in the popup", func() error {
			return cmdVisit(io.Discard, []string{"box", visitPopup}, strings.NewReader(""))
		}, true},
		{"a shell", func() error { return cmdOn(io.Discard, []string{"box"}) }, false},
	} {
		desktop = nil
		if err := tc.run(); err == nil || desktop == nil || desktop.Visit != tc.returns {
			t.Errorf("%s: %v, desktop %+v; want no connection, and Visit %v", tc.name, err, desktop, tc.returns)
		}
	}
}

// Two reviers that do not match name the machine to update, seen from the
// desktop, where the reason is read.
func TestTheVersionReasonNamesTheMachineToUpdate(t *testing.T) {
	for desktop, want := range map[int]string{
		relay.Version - 1: "the revier there is newer than the desktop's; update revier on the desktop",
		relay.Version + 1: "the revier there is older than the desktop's; update revier there",
	} {
		version := []string{strconv.Itoa(desktop)}
		for what, err := range map[string]error{"the machine": cmdThere(io.Discard, version), "a window": cmdTerminal(version)} {
			if err == nil || err.Error() != want {
				t.Errorf("%s, asked by a desktop of version %d: %v, want %q", what, desktop, err, want)
			}
		}
	}
}
