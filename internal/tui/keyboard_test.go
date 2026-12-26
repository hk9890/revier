package tui_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// disambiguating is the model once the terminal answered that it reports key
// disambiguation, as kitty answers the query bubbletea sends at start.
func disambiguating(m tui.Model) tui.Model {
	m, _ = update(m, tea.KeyboardEnhancementsMsg{Flags: ansi.KittyDisambiguateEscapeCodes})
	return m
}

// Each chord as kitty reports it with key disambiguation on. A terminal
// without it reports the same press folded (core.Chord.Terminal).
var kittyChords = []struct {
	chord core.Chord
	msg   tea.KeyPressMsg
	// legacy is whether the target bound to the chord runs where the terminal
	// does not disambiguate: the chord folds to a key the surface keeps.
	legacy bool
}{
	{"ctrl+shift+o", tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl | tea.ModShift}, true},
	{"ctrl+alt+shift+o", tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl | tea.ModAlt | tea.ModShift}, true},
	{"ctrl+shift+i", tea.KeyPressMsg{Code: 'i', Mod: tea.ModCtrl | tea.ModShift}, false}, // tab
	{"ctrl+i", tea.KeyPressMsg{Code: 'i', Mod: tea.ModCtrl}, false},                      // tab
	{"ctrl+m", tea.KeyPressMsg{Code: 'm', Mod: tea.ModCtrl}, false},                      // enter
	{"ctrl+alt+o", tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl | tea.ModAlt}, true},
	{"alt+shift+o", tea.KeyPressMsg{Code: 'o', Mod: tea.ModAlt | tea.ModShift}, true},
	{"ctrl+shift+up", tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModCtrl | tea.ModShift}, true},
	{"ctrl+o", tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl}, true},
	// A legacy terminal sends no key the surface reads for these.
	{"ctrl+f5", tea.KeyPressMsg{Code: tea.KeyF5, Mod: tea.ModCtrl}, false},
	{"ctrl+shift+1", tea.KeyPressMsg{Code: '1', Mod: tea.ModCtrl | tea.ModShift}, false},
}

// webOn is one project whose web target, a window, carries key.
func webOn(t *testing.T, key core.Chord) (*hosttest.Fake, tui.Model) {
	t.Helper()
	raw := []revier.Project{{Name: "solo", Path: "/p/solo", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Launch: []string{"x"}, Match: revier.Match{Title: "^session:solo$"}}},
		{Name: "web", Key: string(key), Window: &revier.Realization{
			Launch: []string{"chrome"}, Match: revier.Match{Class: "^chrome$"}}},
	}}}
	wm := hosttest.New("wm")
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm}
	return wm, refreshed(t, c, hosttest.Prepare(raw), emptyState(t))
}

// A target key reaches the surface as pressed where the terminal reports key
// disambiguation, so every chord runs its target there. Elsewhere it reaches
// it as the folded key, and runs its target only where the surface does not
// keep that key for itself.
func TestATargetKeyRunsAsTheTerminalReportsIt(t *testing.T) {
	for _, tc := range kittyChords {
		for _, unfolds := range []bool{false, true} {
			wm, m := webOn(t, tc.chord)
			if unfolds {
				m = disambiguating(m)
			}
			_, cmd := send(m, tc.msg)
			runAll(cmd)
			want := 0
			if unfolds || tc.legacy {
				want = 1
			}
			if got := len(wm.Opened); got != want {
				t.Errorf("%s, disambiguation %v: the web window opened %d times, want %d", tc.chord, unfolds, got, want)
			}
		}
	}
}

// A ctrl+shift chord that no target binds does what ctrl and its letter do,
// with key disambiguation or without: ctrl+shift+w deletes a word of the
// query as ctrl+w does, and ctrl+shift+n moves down as ctrl+n does.
func TestAnUnboundCtrlShiftChordDoesWhatCtrlDoes(t *testing.T) {
	_, _, c, projects := world(t, 3)
	for _, unfolds := range []bool{false, true} {
		m := refreshed(t, c, projects, emptyState(t))
		if unfolds {
			m = disambiguating(m)
		}
		for _, letter := range []rune{'w', 'n'} {
			start, _ := press(m, "project")
			if letter == 'n' {
				start = m
			}
			want, _ := send(start, tea.KeyPressMsg{Code: letter, Mod: tea.ModCtrl})
			got, _ := send(start, tea.KeyPressMsg{Code: letter, Mod: tea.ModCtrl | tea.ModShift})
			if drawn(got) != drawn(want) {
				t.Errorf("disambiguation %v: ctrl+shift+%c draws\n%s\nwant what ctrl+%c draws\n%s", unfolds, letter, screen(got), letter, screen(want))
			}
		}
	}
}

// In a focused text field, ctrl+i is tab, ctrl+m is enter and ctrl+[ is esc,
// as a terminal without key disambiguation sends them, also in one that
// reports them apart. The fields are the query and the new project's path.
func TestAControlKeyInATextFieldIsItsLegacyKey(t *testing.T) {
	pairs := []struct {
		name          string
		press, legacy tea.KeyPressMsg
	}{
		{"tab", tea.KeyPressMsg{Code: tea.KeyTab}, tea.KeyPressMsg{Code: tea.KeyTab}},
		{"enter", tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: tea.KeyEnter}},
		{"esc", tea.KeyPressMsg{Code: tea.KeyEscape}, tea.KeyPressMsg{Code: tea.KeyEscape}},
		{"ctrl+i", tea.KeyPressMsg{Code: 'i', Mod: tea.ModCtrl}, tea.KeyPressMsg{Code: tea.KeyTab}},
		{"ctrl+m", tea.KeyPressMsg{Code: 'm', Mod: tea.ModCtrl}, tea.KeyPressMsg{Code: tea.KeyEnter}},
		{"ctrl+[", tea.KeyPressMsg{Code: '[', Mod: tea.ModCtrl}, tea.KeyPressMsg{Code: tea.KeyEscape}},
	}
	fields := map[string]string{"the query": "project-01", "the path": "/nowhere/x"}
	// focused is a new surface with the field focused and text in it. Each
	// press gets its own: the screens are held by pointer, and an enter on
	// the path writes a project file. The roots are emptied, not made anew:
	// the path screen prints the file it would write, and two roots of
	// different names would draw two screens.
	roots := t.TempDir()
	focused := func(field string, unfolds bool) tui.Model {
		for _, env := range []string{"REVIER_CONFIG_HOME", "REVIER_STATE_HOME"} {
			root := filepath.Join(roots, env)
			if err := os.RemoveAll(root); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(root, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv(env, root)
		}
		_, _, c, projects := world(t, 2)
		m := resize(refreshed(t, c, projects, emptyState(t)), 120, 30)
		if unfolds {
			m = disambiguating(m)
		}
		if field == "the path" {
			m, _ = press(m, "alt+n")
		}
		m, _ = press(m, fields[field])
		return m
	}
	for field := range fields {
		for _, unfolds := range []bool{false, true} {
			for _, p := range pairs {
				want, wantCmd := send(focused(field, unfolds), p.legacy)
				got, gotCmd := send(focused(field, unfolds), p.press)
				if drawn(got) != drawn(want) || (gotCmd == nil) != (wantCmd == nil) {
					t.Errorf("%s, disambiguation %v: %s draws\n%s\nwant what %s draws\n%s", field, unfolds, p.name, screen(got), p.legacy, screen(want))
				}
			}
		}
	}
}

// ctrl+o is the page's, and ctrl+shift+o the editor's. Where the terminal
// reports key disambiguation, each press means its own; elsewhere ctrl+shift+o
// reaches the surface as ctrl+o and goes to the page, as it did before the
// terminal could tell the two apart.
func TestACtrlShiftTargetKeyRunsOnlyWhereTheTerminalTellsItApart(t *testing.T) {
	window := func(name revier.TargetName, key string) revier.Target {
		return revier.Target{Name: name, Key: key, Window: &revier.Realization{
			Launch: []string{string(name)}, Match: revier.Match{Class: "^" + string(name) + "$"}}}
	}
	projects := hosttest.Prepare([]revier.Project{{Name: "solo", Path: "/p/solo", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Launch: []string{"x"}, Match: revier.Match{Title: "^session:solo$"}}},
		window("page", "ctrl-o"), window("editor", "ctrl-shift-o"),
	}}})
	for _, tc := range []struct {
		mod     tea.KeyMod
		unfolds bool
		want    string
	}{
		{tea.ModCtrl, false, "page"},
		{tea.ModCtrl, true, "page"},
		{tea.ModCtrl | tea.ModShift, false, "page"},
		{tea.ModCtrl | tea.ModShift, true, "editor"},
	} {
		wm := hosttest.New("wm")
		m := refreshed(t, &core.Core{Runtime: hosttest.NewRuntime("rt"), Window: wm}, projects, emptyState(t))
		if tc.unfolds {
			m = disambiguating(m)
		}
		_, cmd := send(m, tea.KeyPressMsg{Code: 'o', Mod: tc.mod})
		runAll(cmd)
		if len(wm.Opened) != 1 || wm.Opened[0].Launch[0] != tc.want {
			t.Errorf("%v+o, disambiguation %v: opened %v, want the %s alone", tc.mod, tc.unfolds, wm.Opened, tc.want)
		}
	}
}

// With key disambiguation, ctrl+shift+u reaches the surface, so the footer
// of a terminal too narrow for the pane names home's key, which it leaves out
// where the query takes ctrl+u
// (TestFooterNamesTheHighlightedProjectsTargetKeys).
func TestTheFooterNamesACtrlShiftKeyTheTerminalTellsApart(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := disambiguating(resize(refreshed(t, c, projects, emptyState(t)), 99, 20))
	if f := footer(m); !strings.Contains(f, "ctrl+shift+u home") {
		t.Errorf("footer = %q, want home's key", f)
	}
}

// ctrl+v in a text field of a screen puts the clipboard's text into that
// field, as a paste by the terminal does, and leaves the query of the list
// under the screen as it is.
func TestCtrlVPastesIntoTheFieldWithTheCursor(t *testing.T) {
	ctrlV := tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl}
	form := func(m tui.Model) tui.Model {
		m, _ = press(configOn(t, m, "add a target"), "enter")
		return m
	}
	for name, open := range map[string]func(tui.Model) tui.Model{
		"a new project's field": func(m tui.Model) tui.Model { return step(m, "alt+n") },
		"the project's path": func(m tui.Model) tui.Model {
			m, _ = press(m, "alt+e")
			m, _ = press(configOn(t, m, "Path"), "enter")
			return m
		},
		"a target's name on the project screen": func(m tui.Model) tui.Model {
			m, _ = press(m, "alt+e")
			return form(m)
		},
		"the trigger key": func(m tui.Model) tui.Model {
			m, _ = press(m, "alt+c")
			m, _ = press(configOn(t, m, "Trigger key"), "enter")
			return m
		},
		"the default filter": func(m tui.Model) tui.Model {
			m, _ = press(m, "alt+c")
			m, _ = press(configOn(t, m, "Filter"), "enter")
			return m
		},
		"the search of the filter screen": func(m tui.Model) tui.Model {
			m, _ = press(m, "alt+f")
			return m
		},
		"a panel's title on the config screen": func(m tui.Model) tui.Model {
			m, _ = press(m, "alt+c")
			m, _ = press(downs(form(m), 11), "enter")
			return downs(m, 1)
		},
	} {
		m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
		m = typeInto(clearField(open(m)), "a")
		m, cmd := send(m, ctrlV)
		if cmd == nil {
			t.Errorf("%s: ctrl+v reads no clipboard", name)
		}
		// A tool that reads the clipboard can take the focus for a moment.
		answer := m.Clipboard("a", "pasted\n", nil)
		m, _ = update(m, tea.BlurMsg{})
		m, _ = update(m, tea.FocusMsg{})
		m, _ = press(m, "x") // typed into the same field before the answer
		m, _ = update(m, answer)
		if s := screen(m); !strings.Contains(s, "apastedx") {
			t.Errorf("%s: the text is not in the field where it was asked for:\n%s", name, s)
		}
		for range 3 {
			m, _ = press(m, "esc")
			if strings.Contains(barLine(m), "agents") {
				break
			}
		}
		if q := query(m); strings.Contains(q, "pasted") {
			t.Errorf("%s: the project query = %q, want it as it was", name, q)
		}
	}
}

// ctrl+v pastes only into a text field: a question that any other key answers
// takes it as one.
func TestCtrlVAnswersAQuestion(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	m, _ = press(configOn(t, m, "editor"), "alt+d")
	if f := footer(m); !strings.Contains(f, "any other key") {
		t.Fatalf("footer = %q, want the delete question", f)
	}
	m, _ = send(m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if f := footer(m); strings.Contains(f, "any other key") {
		t.Errorf("footer = %q after ctrl+v, want the question answered", f)
	}
}

// A clipboard that answers after its field was left goes nowhere, and one that
// cannot be read says so.
func TestAClipboardThatAnswersLateOrNotAtAll(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	form, _ := press(m, "alt+e")
	form, _ = press(configOn(t, form, "add a target"), "enter")
	late := form.Clipboard("", "pasted", nil)
	form, _ = update(downs(form, 1), late)
	if s := screen(form); strings.Contains(s, "pasted") {
		t.Errorf("the text lands in the next field:\n%s", s)
	}

	m = step(m, "alt+n")
	answer := m.Clipboard("", "pasted", nil)
	m, _ = press(m, "esc")
	m, _ = update(m, answer)
	if q := query(m); strings.Contains(q, "pasted") {
		t.Errorf("query = %q after the screen closed, want nothing pasted", q)
	}
	m = step(m, "alt+n")
	m, _ = update(m, answer)
	if q := query(m); strings.Contains(q, "pasted") {
		t.Errorf("field = %q on the next visit, want nothing pasted", q)
	}
	m, _ = update(m, m.Clipboard("", "", errors.New("no clipboard tool")))
	if f := footer(m); !strings.Contains(f, "no clipboard tool") {
		t.Errorf("footer = %q, want why nothing was pasted", f)
	}
}

// Tab after a paste into a tag field takes no suggestion of the text before the
// paste, which is shorter than what the field holds then.
func TestTabAfterAPasteTakesNoStaleSuggestion(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject+"\n[tags]\ntype = \"work\"\n", hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	m, _ = press(configOn(t, m, "add a tag"), "enter")
	m = typeInto(m, "ty")
	m, _ = update(m, tea.PasteMsg{Content: "-some-long-key=with-a-value"})
	m, _ = press(m, "tab")
	if line := cursorOn(m); !strings.Contains(line, "ty-some-long-key=with-a-value") {
		t.Errorf("the field = %q, want what was pasted", line)
	}
}
