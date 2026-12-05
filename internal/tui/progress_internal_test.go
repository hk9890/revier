package tui

import (
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
)

// A cancel during the wait after the last close ends the wait, not a step:
// the line says so rather than naming a step that runs.
func TestACancelledWaitSaysTheWaitEnds(t *testing.T) {
	w := walk{cancelled: true, last: core.Progress{Phase: core.PhaseWait}}
	if line := w.line("", 80); !strings.Contains(line, "no longer waiting") || !strings.Contains(line, "ctrl+c again quits") {
		t.Errorf("line = %q, want the wait ended and the way out said", line)
	}
	w.last = core.Progress{Phase: core.PhaseClose, N: 1, Of: 2, Label: "editor"}
	if line := w.line("", 80); !strings.Contains(line, "once the step that runs is done") {
		t.Errorf("line = %q, want the step that runs to finish", line)
	}
}

// A walk line too long for the footer cuts what the walk does, and marks the
// cut, before it cuts the key that stops it: at 40 columns the footer lost the
// cancel key mid-word.
func TestANarrowWalkLineKeepsItsKeyWhole(t *testing.T) {
	w := walk{cancelled: true, last: core.Progress{Phase: core.PhaseClose, N: 1, Of: 2, Label: "editor"}}
	line := w.line("", 39)
	if !strings.HasSuffix(line, "… ctrl+c again quits") || len([]rune(line)) > 39 {
		t.Errorf("line = %q, want the text cut with a mark and the key whole in 39 cells", line)
	}
	w = walk{last: core.Progress{Phase: core.PhaseLaunch, N: 8, Of: 8, Label: "a-very-long-target-name"}}
	line = w.line("restoring big: ", 60)
	if !strings.HasPrefix(line, "restoring big: opening 8 of 8") || !strings.HasSuffix(line, "… ctrl+c cancels") {
		t.Errorf("line = %q, want the step's name cut first and the key whole", line)
	}
}
