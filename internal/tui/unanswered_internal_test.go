package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/pkg/revier"
)

// A del on a link whose host did not answer asks first, says why its agents
// could not be read, and starts on Cancel: closing it is a close the guard
// would refuse, so Enter on the first row closes it anyway. With no confirm
// the close left the window open and said only that a step was.
func TestADelOnALinkWhoseHostDidNotAnswerAsksAndSaysWhy(t *testing.T) {
	m := onTerminal(t, nil, t.TempDir(), 120, 40)
	step := core.CloseStep{Project: "demo", Target: "home", Ref: revier.TargetRef{Host: "rt", ID: "1"},
		Unread: "demo did not answer: box: hostname does not resolve", Action: core.CloseUnread}
	next, _ := m.closePlanned(closePlannedMsg{project: "demo", row: core.CloseRow{Target: "home"}, label: "home",
		plan: []core.CloseStep{step}, raises: m.raises})
	m = next.(Model)
	if m.dialog != dialogShutdown {
		t.Fatalf("dialog = %v, want the confirm", m.dialog)
	}
	if m.shut.row != m.shut.cancelRow() {
		t.Errorf("row = %d, want the cursor on Cancel", m.shut.row)
	}
	if got := m.shut.choices(m.projects)[0]; !strings.HasSuffix(got, " anyway") {
		t.Errorf("first choice = %q, want it to say it closes anyway", got)
	}
	if screen := ansi.Strip(shutRowsText(m)); !strings.Contains(strings.Join(strings.Fields(screen), " "), "hostname does not resolve; its agents are not read") {
		t.Errorf("screen = %q, want why the agents could not be read", screen)
	}
}

// While a save runs, the sessions screen says it saves rather than that no
// session is saved, and the footer names the session the save made.
func TestTheSessionsScreenSaysASaveRunsAndWhatItMade(t *testing.T) {
	m := onTerminal(t, nil, t.TempDir(), 120, 40)
	m.dialog, m.sessions.saving = dialogSessions, true
	if empty := ansi.Strip(m.sessions.body(m.surface()).text); !strings.Contains(empty, "saving the projects open now") || strings.Contains(empty, "No saved sessions") {
		t.Errorf("empty list = %q, want the save said", empty)
	}
	if !m.anySpins() {
		t.Error("a running save draws no spinner")
	}

	next, _ := m.saved(savedMsg{stored: session.Session{ID: "2026-12-17T08-00-00"}})
	if said := next.(Model).said; said != "saved as session 2026-12-17T08-00-00" {
		t.Errorf("said = %q, want the session the save made", said)
	}
}
