package tui_test

import (
	"os"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/hosttest"
)

// A file that was a link to a project on another machine stays a row, whose
// pane says what to do. Nothing opens it or edits it, and alt+del deletes its
// file.
func TestARefusedLinkSaysWhatToDoAndCanBeDeleted(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	const body = "path = \"/srv/demo\"\n[remote]\nhost = \"buildbox\"\n"
	m, file, _ := projectSurface(t, body, rt)
	if row := selectedRow(t, m); !strings.Contains(row, "demo") {
		t.Errorf("selected %q, want the refused file listed", row)
	}
	said := strings.Join(strings.Fields(pane(m)), " ")
	for _, want := range []string{"links are gone", "delete the file", "alt+r", "revier --on buildbox"} {
		if !strings.Contains(said, want) {
			t.Errorf("pane = %q, want %q in it", said, want)
		}
	}
	if strings.Contains(said, "/srv/demo") || strings.Contains(said, "clone") {
		t.Errorf("pane = %q, want nothing of a directory of buildbox", said)
	}

	m = step(m, "enter")
	if len(rt.Opened) != 0 || !strings.Contains(footer(m), "demo") {
		t.Errorf("opened %v, footer = %q; want the refusal and nothing opened", rt.Opened, footer(m))
	}
	if m, _ = press(m, "alt+e"); !strings.Contains(footer(m), "demo") {
		t.Errorf("footer = %q, want the edit refused", footer(m))
	}

	m, _ = press(m, "alt+delete")
	if f := footer(m); !strings.Contains(f, "delete demo?") {
		t.Fatalf("footer = %q, want the question", f)
	}
	press(m, "y")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
}
