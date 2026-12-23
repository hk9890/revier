package main

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// The close of a window's panel ends the working agent in it, leaves the
// shell beside it and prints nothing: a kitty key runs it.
func TestPanelCloseEndsThePanelAndPrintsNothing(t *testing.T) {
	a, rt := viewedDesktop(t, revier.StatusWorking)
	var out strings.Builder
	a.out = &out
	if err := a.closePanel(t.Context(), "7"); err != nil || out.Len() != 0 {
		t.Fatalf("closePanel = %v, printed %q; want neither", err, out.String())
	}
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"2"}) {
		t.Errorf("panels closed = %v, want the agent's 2 alone", rt.ClosedPanels)
	}
}

// A window no workspace holds, and a panel the runtime does not close, fail,
// so the key's fallback closes kitty's window.
func TestPanelCloseThatClosesNothingFails(t *testing.T) {
	a, rt := viewedDesktop(t, revier.StatusIdle)
	if err := a.closePanel(t.Context(), "8"); !errors.Is(err, core.ErrNoWorkspace) || !strings.Contains(err.Error(), "nothing closed") {
		t.Errorf("err = %v, want ErrNoWorkspace and nothing closed said", err)
	}
	rt.CloseErr = errors.New("terminal.kill refused")
	if err := a.closePanel(t.Context(), "7"); err == nil || !strings.Contains(err.Error(), "terminal.kill refused") {
		t.Errorf("err = %v, want the runtime's refusal", err)
	}
}

func TestPanelCloseAndASplitNeedAPanel(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"panel", "close"}, "usage: revier panel close --panel <id>"},
		{[]string{"panel", "close", "--panel", "7", "extra"}, "usage: revier panel close --panel <id>"},
		{[]string{"shell", "new", "--split"}, "usage: revier shell new"},
		{[]string{"shell", "new", "--split", "-p", "demo"}, "usage: revier shell new"},
	} {
		if err := run(io.Discard, tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: err = %v, want the usage", tc.args, err)
		}
	}
}
