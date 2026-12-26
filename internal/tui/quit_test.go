package tui_test

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/tui"
)

// saving is the surface with a named save out, and the command the save runs
// in, which the test has not run yet.
func saving(t *testing.T) (m tui.Model, save tea.Cmd, root string) {
	t.Helper()
	_, _, c, projects := world(t, 2)
	inFiles(projects)
	root = emptyState(t)
	m = resize(refreshed(t, c, projects, root), 120, 30)
	m, _ = press(m, "alt+s")
	m, _ = press(m, "alt+s")
	m = typeInto(m, "two")
	m, save = press(m, "enter")
	return m, save, root
}

// A quit while a save runs waits for it and says so, from every screen, from a
// question and by Esc where Esc quits: the surface's end would lose the session.
// The surface quits once the session is written.
func TestAQuitWhileASaveRunsWaitsForIt(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
	}{
		{"ctrl+c on the sessions", nil},
		{"ctrl+c after a second save was refused", []string{"alt+s"}},
		{"ctrl+c on a delete question", []string{"esc", "down", "alt+delete"}},
		{"ctrl+c on the help", []string{"alt+h"}},
		{"ctrl+c on the config screen", []string{"esc", "alt+c"}},
		{"ctrl+c on the project list", []string{"esc"}},
		{"ctrl+c on the agent list", []string{"esc", "alt+ "}},
		{"esc on the project list", []string{"esc", "esc"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, save, root := saving(t)
			var cmd tea.Cmd
			for _, k := range tc.keys {
				m, cmd = press(m, k)
			}
			if !strings.HasPrefix(tc.name, "esc") {
				m, cmd = send(m, ctrlC)
			}
			if quits(cmd) || !strings.Contains(footer(m), "saving, then quitting; ctrl+c quits now") {
				t.Fatalf("quits = %v, footer = %q; want the quit held and said", quits(cmd), footer(m))
			}
			if next, _ := press(m, "alt+c"); screen(next) != screen(m) {
				t.Errorf("alt+c opened a screen the quit would close:\n%s", screen(next))
			}
			if _, now := send(m, ctrlC); !quits(now) {
				t.Error("a second ctrl+c did not quit")
			}
			_, done := deliver(m, save)
			if !quits(done) {
				t.Error("the end of the save did not quit")
			}
			if all, _ := session.List(root); len(all) != 1 || all[0].Name != "two" {
				t.Errorf("sessions = %+v, want the one named two", all)
			}
		})
	}
}

// A close whose plan answers after the quit does not start: the end of the save
// would cut it off in the middle.
func TestAQuitThatWaitsStartsNoClose(t *testing.T) {
	m, save, _ := saving(t)
	m, _ = press(m, "esc")
	m, _ = press(m, "tab")
	m, plan := press(m, "delete")
	m, _ = send(m, ctrlC)
	m = run(m, plan)
	if !strings.Contains(footer(m), "then quitting") || strings.Contains(screen(m), "Close claude") {
		t.Errorf("screen = %q, want the close dropped and the quit still waiting", screen(m))
	}
	if _, done := deliver(m, save); !quits(done) {
		t.Error("the end of the save did not quit")
	}
}

// A save that fails after the quit keeps the surface up with the error, and
// takes keys again.
func TestAFailedSaveTakesBackTheQuit(t *testing.T) {
	m, _, _ := saving(t)
	m, _ = send(m, ctrlC)
	m, cmd := update(m, tui.SaveFailed(errors.New("disk full")))
	if quits(cmd) || !strings.Contains(footer(m), "session save failed") {
		t.Fatalf("quits = %v, footer = %q; want the surface up with the error", quits(cmd), footer(m))
	}
	if _, cmd := send(m, ctrlC); !quits(cmd) {
		t.Error("ctrl+c after the failed save did not quit")
	}
}

// Esc in the popup hides it and the save goes on: nothing is lost, so nothing
// waits.
func TestEscInThePopupHidesWhileASaveRuns(t *testing.T) {
	m, _, _ := saving(t)
	m, _ = press(m.WithPopup(), "esc")
	m, cmd := press(m, "esc")
	if cmd == nil || strings.Contains(footer(m), "then quitting") {
		t.Errorf("command %v, footer = %q; want the hide and no quit", cmd != nil, footer(m))
	}
}
