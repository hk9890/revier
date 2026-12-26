package main

import (
	"context"
	"errors"
	"io"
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
