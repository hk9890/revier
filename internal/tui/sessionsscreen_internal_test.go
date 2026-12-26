package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/theme"
)

// The sessions screen runs with no root model: it lists what is saved, the
// save key opens the name step, and a save that is running refuses a second.
func TestTheSessionsScreenListsAndNamesWithNoRootModel(t *testing.T) {
	root := t.TempDir()
	stored, _, err := session.Save(root, session.Session{
		Name: "before-reboot", At: time.Date(2026, 9, 15, 18, 10, 0, 0, time.Local),
		Projects: []session.Project{{Name: "work", Targets: []session.Target{{Name: "home"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(), stateRoot: root, list: 60, pane: 40}
	sc := newSessionsScreen(th)
	if err := sc.open(root, th, ""); err != nil {
		t.Fatal(err)
	}
	if it, ok := sc.list.SelectedItem().(sessionItem); !ok || it.session.ID != stored.ID {
		t.Fatalf("selected = %+v, want the saved session", sc.list.SelectedItem())
	}
	if pane := sc.detail(sf); !strings.Contains(pane, "before-reboot") || !strings.Contains(pane, "surveying") {
		t.Errorf("pane = %q, want the session, and its plan pending before a survey", pane)
	}

	save := pressedKey(tea.KeyPressMsg{Code: 's', Mod: tea.ModAlt})
	if res, _ := sc.key(sf, save); res.err != nil || !sc.naming {
		t.Fatalf("naming = %v, err = %v, want the name step", sc.naming, res.err)
	}
	if res, _ := sc.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEscape})); res.then != nil || sc.naming {
		t.Fatalf("naming = %v, asked %v, want Esc back on the sessions", sc.naming, res.then)
	}

	sc.saving = true
	if res, _ := sc.key(sf, save); res.err == nil || sc.naming {
		t.Errorf("err = %v, want a second save refused while one runs", res.err)
	}
	if res, _ := sc.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEscape})); res.then != (goes{}) {
		t.Errorf("result = %+v, want Esc on the sessions to close the screen", res)
	}
}

// The pane's title wraps a session name too long for one line: the row in the
// list cuts it, so the pane is where it is read whole.
func TestTheSessionsPaneHasALongNameWhole(t *testing.T) {
	root := t.TempDir()
	if _, _, err := session.Save(root, session.Session{Name: "a-rather-long-session-name-for-checking-the-title", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(), stateRoot: root, list: 60, pane: 20}
	sc := newSessionsScreen(th)
	if err := sc.open(root, th, ""); err != nil {
		t.Fatal(err)
	}
	title, _, _ := strings.Cut(ansi.Strip(sc.detail(sf)), "Saved")
	if got := strings.Join(strings.Fields(title), ""); got != "a-rather-long-session-name-for-checking-the-title" || strings.Count(title, "\n") < 3 {
		t.Errorf("title = %q, want the whole name on lines of its own", title)
	}
}

// What a save could not record stands under a heading that says so, as a
// warning: the save worked. A save that recorded all says it under Saved.
func TestThePaneOfASaveSaysWhatWasNotRecorded(t *testing.T) {
	root := t.TempDir()
	stored, _, err := session.Save(root, session.Session{At: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(), stateRoot: root, list: 60, pane: 60}
	sc := newSessionsScreen(th)
	if err := sc.open(root, th, ""); err != nil {
		t.Fatal(err)
	}
	const note = "2 agents without a conversation id"
	saved, notRecorded := heading(th, "Saved", sf.pane), heading(th, "Not recorded", sf.pane)
	sc.outcome = sessionOutcome{id: stored.ID, saved: true, notes: []string{note}}
	if pane := sc.detail(sf); !strings.Contains(pane, notRecorded+th.Warning.Render(note)) || strings.Contains(pane, saved) {
		t.Errorf("pane = %q, want the note as a warning under Not recorded", pane)
	}
	sc.outcome.notes = nil
	if pane := sc.detail(sf); !strings.Contains(pane, saved) || strings.Contains(pane, notRecorded) {
		t.Errorf("pane = %q, want the section Saved alone", pane)
	}
}
