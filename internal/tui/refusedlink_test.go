package tui_test

import (
	"os"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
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

// A link whose workspace was open at the update still has it bound in state,
// and names no target that could be closed. alt+del deletes its file all the
// same, and leaves the workspace.
func TestARefusedLinkWithItsWorkspaceOpenCanBeDeleted(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	home := rt.Add("session:demo", "kitty")
	m, file, root := projectSurface(t, "[remote]\nhost = \"buildbox\"\n", rt)
	bound := map[revier.ProjectName]map[revier.TargetName]revier.TargetRef{"demo": {"home": home}}
	if err := (&state.State{Bound: bound}).Save(root); err != nil {
		t.Fatal(err)
	}
	m = survey(m)

	m = step(m, "alt+delete")
	if f := footer(m); !strings.Contains(f, "delete demo?") {
		t.Fatalf("footer = %q, want the question", f)
	}
	m, _ = press(m, "y")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v; footer = %q", err, footer(m))
	}
	if len(rt.Closed) != 0 {
		t.Errorf("closed %v, want the workspace left open", rt.Closed)
	}
	if st, err := state.Load(root); err != nil || len(st.Bound["demo"]) != 0 {
		t.Errorf("bound = %v, %v; want nothing left of demo", st.Bound, err)
	}
}
