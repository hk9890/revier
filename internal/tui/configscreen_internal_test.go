package tui

import (
	"errors"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
)

// The config screen runs with no root model: a step on the theme row writes
// config.toml and hands back the theme to repaint in, and an action saved in
// its form comes back as the actions to bind.
func TestTheConfigScreenWritesAndHandsBackWithNoRootModel(t *testing.T) {
	root := t.TempDir()

	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(nil), list: 80}
	enter := pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	cs := newConfigScreen(th, &config.Config{}, root)
	cs.open()

	res, _ := cs.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyRight}))
	if w, _ := res.then.(configWritten); res.err != nil || w.theme == nil || cs.ui.Theme == "" {
		t.Fatalf("result = %+v, ui = %+v, want a theme to repaint in", res, cs.ui)
	}
	written, err := os.ReadFile(config.File(root))
	if err != nil || !strings.Contains(string(written), cs.ui.Theme) {
		t.Errorf("config.toml = %q, %v, want the theme %q written", written, err, cs.ui.Theme)
	}

	// With no target and no action the row that adds an action is the last.
	cs.row = cs.addRow(sf)
	if res, _ := cs.key(sf, enter); res.err != nil || !cs.aform.open {
		t.Fatalf("form open = %v, err = %v, want the action form", cs.aform.open, res.err)
	}
	cs.aform.fields[fieldName].SetValue("sync")
	cs.aform.fields[fieldCommand].SetValue("git pull")
	cs.aform.fields[fieldKey].SetValue("ctrl+g")
	res, _ = cs.key(sf, enter)
	bound, _ := res.then.(configWritten)
	if res.err != nil || bound.actions == nil || cs.aform.open {
		t.Fatalf("result = %+v, want the action saved and the form closed", res)
	}
	if got := *bound.actions; len(got) != 1 || got[0].Name != "sync" || got[0].Key != "ctrl+g" {
		t.Errorf("actions = %+v, want the one saved", got)
	}

	if res, _ := cs.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEscape})); res.then != (goes{layout: true}) {
		t.Errorf("result = %+v, want Esc on the rows to close the screen", res)
	}
}

// The pointer drives the config screen with no root model: the wheel scrolls
// and leaves the cursor, a click puts it on its row, and the second click of
// a double click runs the row as Enter does.
func TestThePointerOnTheConfigScreenWithNoRootModel(t *testing.T) {
	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(nil), core: &core.Core{}, list: 80, room: 20, err: errors.New("boom")}
	cs := newConfigScreen(th, &config.Config{}, t.TempDir())
	cs.open()

	if res, _ := cs.mouse(sf, pointing{wheel: 1}); res.scroll != 1 || res.err == nil || cs.row != int(rowTheme) {
		t.Errorf("result = %+v, row = %d, want the body scrolled and the cursor and the error left", res, cs.row)
	}
	cs.body(sf)
	line := -1
	for l, r := range cs.lines {
		if r == int(rowTrigger) {
			line = l
		}
	}
	over := cs.shape().at(3, line)
	if over != (hovered{kind: hoverSetting, index: int(rowTrigger)}) {
		t.Fatalf("over = %+v on line %d, want the trigger key's row", over, line)
	}
	if res, _ := cs.mouse(sf, pointing{over: over}); res.err != nil || cs.row != int(rowTrigger) || cs.chord.Focused() {
		t.Errorf("result = %+v, row = %d, want the cursor on the row and nothing run", res, cs.row)
	}
	cs.mouse(sf, pointing{over: over, twice: true})
	if !cs.chord.Focused() || !strings.Contains(cs.body(sf).text, "Trigger key") {
		t.Error("the second click did not open the trigger key for typing")
	}
}
