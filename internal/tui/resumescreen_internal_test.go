package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/theme"
)

// The start dialog runs with no root model: each row asks its own thing of
// the surface, Esc is Not now, and with no session saved there is none to
// restore.
func TestTheStartDialogAsksWithNoRootModel(t *testing.T) {
	at := time.Date(2026, 12, 5, 16, 1, 0, 0, time.Local)
	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(), list: 80, pane: 60, now: func() time.Time { return at }, popup: true, err: errors.New("boom")}
	down, enter := pressedKey(tea.KeyPressMsg{Code: tea.KeyDown}), pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	r := &resumeScreen{at: at, session: session.Session{ID: "work"}}
	if h := r.header(sf); h.title != "Welcome back" || !strings.Contains(ansi.Strip(h.subtitle), "revier was shut down at 16:01.") {
		t.Errorf("header = %+v, want the shutdown and its time", h)
	}
	if pane := strings.Join(strings.Fields(ansi.Strip(r.detail(sf))), " "); !strings.Contains(pane, "Not now hides the popup") {
		t.Errorf("pane = %q, want what Not now does to the popup", pane)
	}
	for i, want := range []effect{resumeRestore{}, resumePick{}, startFresh{}, notNow{}, notNow{}} {
		if res, _ := r.key(sf, enter); res.then != want || res.err != nil {
			t.Errorf("Enter after %d steps down = %+v, want %T and no error", i, res, want)
		}
		r.key(sf, down)
	}
	if res, _ := r.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEscape})); res.then != (notNow{esc: true}) {
		t.Errorf("Esc = %+v, want Not now", res)
	}

	none := &resumeScreen{at: at}
	if res, _ := none.key(sf, enter); res.then != (resumePick{}) {
		t.Errorf("Enter with no session = %+v, want the saved sessions", res)
	}
}

// The restore confirm runs with no root model: it names the session under the
// cursor of the sessions screen as it is now, and Cancel and Esc go back to
// where the restore was asked from.
func TestTheRestoreConfirmAsksWithNoRootModel(t *testing.T) {
	sf, _ := agentSurface(t, "agent idle")
	sf.err = errors.New("boom")
	for _, name := range []string{"first", "second"} {
		if _, _, err := session.Save(sf.stateRoot, session.Session{Name: name, At: time.Now(),
			Projects: []session.Project{{Name: "work", Targets: []session.Target{{Name: "home"}}}}}); err != nil {
			t.Fatal(err)
		}
	}
	sc := newSessionsScreen(sf.theme)
	if err := sc.open(sf.stateRoot, sf.theme, ""); err != nil {
		t.Fatal(err)
	}
	start := &resumeScreen{}
	r := &restoreConfirm{back: start, sessions: &sc}
	for range 2 {
		name := sessionTitle(sc.list.SelectedItem().(sessionItem).session)
		if got, want := r.question(sf), "Restore "+name+"? 1 project is open now."; got != want {
			t.Errorf("question = %q, want %q", got, want)
		}
		sc.list.CursorDown()
	}

	enter, esc := pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter}), pressedKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if res, _ := r.key(sf, enter); res.then != (restores{from: start}) || res.err != nil {
		t.Errorf("Enter = %+v, want the restore, asked from the start dialog, and no error left", res)
	}
	if res, _ := r.key(sf, esc); res.then != (goes{to: start}) {
		t.Errorf("Esc = %+v, want the start dialog back", res)
	}
	r.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyDown}))
	if res, _ := r.key(sf, enter); res.then != (goes{to: start}) {
		t.Errorf("Enter on Cancel = %+v, want the start dialog back", res)
	}
}

// The footer of the start dialog names what Enter does on the row it is on.
func TestTheStartDialogsFooterNamesItsRow(t *testing.T) {
	sf := surface{keys: newKeyMap()}
	r := &resumeScreen{session: session.Session{ID: "work"}}
	for i, want := range []string{"restore", "pick", "start fresh", "not now"} {
		r.row = i
		if got := r.help(sf)[1].Help(); got.Key != "enter" || got.Desc != want {
			t.Errorf("row %d: footer says %s %s, want enter %s", i, got.Key, got.Desc, want)
		}
	}
}
