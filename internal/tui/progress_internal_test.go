package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
)

// A cancel during the wait after the last close ends the wait, not a step:
// the line says so rather than naming a step that runs.
func TestACancelledWaitSaysTheWaitEnds(t *testing.T) {
	w := walk{cancelled: true, last: core.Progress{Phase: core.PhaseWait}}
	if line := w.line("", "quits", 80); !strings.Contains(line, "no longer waiting") || !strings.Contains(line, "ctrl+c again quits") {
		t.Errorf("line = %q, want the wait ended and the way out said", line)
	}
	w.last = core.Progress{Phase: core.PhaseClose, N: 1, Of: 2, Label: "editor"}
	if line := w.line("", "quits", 80); !strings.Contains(line, "once the step that runs is done") {
		t.Errorf("line = %q, want the step that runs to finish", line)
	}
}

// A walk line too long for the footer cuts what the walk does, and marks the
// cut, before it cuts the key that stops it: at 40 columns the footer lost the
// cancel key mid-word.
func TestANarrowWalkLineKeepsItsKeyWhole(t *testing.T) {
	w := walk{cancelled: true, last: core.Progress{Phase: core.PhaseClose, N: 1, Of: 2, Label: "editor"}}
	line := w.line("", "quits", 39)
	if !strings.HasSuffix(line, "… ctrl+c again quits") || len([]rune(line)) > 39 {
		t.Errorf("line = %q, want the text cut with a mark and the key whole in 39 cells", line)
	}
	w = walk{last: core.Progress{Phase: core.PhaseLaunch, N: 8, Of: 8, Label: "a-very-long-target-name"}}
	line = w.line("restoring big: ", "quits", 60)
	if !strings.HasPrefix(line, "restoring big: opening 8 of 8") || !strings.HasSuffix(line, "… ctrl+c cancels") {
		t.Errorf("line = %q, want the step's name cut first and the key whole", line)
	}
}

// A close names its project beside its target: every project's first target is
// its home, so the target alone named no step.
func TestARunningCloseNamesItsProject(t *testing.T) {
	w := walk{last: core.Progress{Phase: core.PhaseClose, N: 1, Of: 25, Label: "home",
		Closed: core.CloseResult{CloseStep: core.CloseStep{Project: "shop", Target: "home"}}}}
	if got := w.now(); got != "closing 1 of 25: shop home" {
		t.Errorf("now = %q, want the project before the target", got)
	}
}

// A walk line one cell too long for the footer, whose step fills what the key
// leaves exactly, still parts the step from the key: with no cut to mark,
// "closing 6 of 20: viewer ctrl+c cancels" read the key as part of the step.
func TestAWalkLineThatFitsExactlyKeepsItsSeparator(t *testing.T) {
	w := walk{last: core.Progress{Phase: core.PhaseClose, N: 6, Of: 20, Label: "viewer"}}
	does := "closing 6 of 20: viewer"
	for _, width := range []int{len(does + " ctrl+c cancels"), len(does + "… ctrl+c cancels"), 30, 39, 59, 79, 119} {
		line := w.line("", "quits", width)
		if !strings.Contains(line, "… ctrl+c cancels") || len([]rune(line)) > width {
			t.Errorf("line at %d = %q, want the step parted from the key by the mark, in %d cells", width, line, width)
		}
	}
}

// The wait of a walk whose closes all failed lists what is still open, which a
// silent host can hold for seconds: the line says so. With a close that did not
// fail, it waits for that one.
func TestTheWaitAfterFailedClosesSaysWhatItChecks(t *testing.T) {
	failed := core.CloseResult{CloseStep: core.CloseStep{Project: "shop", Target: "home"}, Err: errors.New("no answer in 8s")}
	w := walk{closed: core.Closed{failed}, last: core.Progress{Phase: core.PhaseWait}}
	if got := w.line("", "quits", 80); got != "checking what is still open… ctrl+c cancels" {
		t.Errorf("line = %q, want what the wait checks", got)
	}
	w.closed = append(w.closed, core.CloseResult{CloseStep: core.CloseStep{Project: "docs", Target: "home"}})
	if got := w.now(); got != "waiting for 1 to close" {
		t.Errorf("now = %q, want the one close it waits for", got)
	}
}
