package tui_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
)

// alt+c opens the screen: every setting with its value, and the window
// host as information. Esc goes back to the surface.
func TestAltCOpensTheConfigScreen(t *testing.T) {
	configRoot(t, "")
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+c")
	if head := barLine(m); !strings.Contains(head, "Configuration") {
		t.Fatalf("top line = %q, want the config screen", head)
	}
	for _, want := range []string{"catppuccin-mocha", "nerd", "alt+space", "wm", "detected at start"} {
		if !strings.Contains(screen(m), want) {
			t.Errorf("config screen does not say %q:\n%s", want, screen(m))
		}
	}
	m, _ = press(m, "esc")
	if r := ruleLine(m); !strings.Contains(r, " 2 ") {
		t.Errorf("rule = %q after esc, want the surface back", r)
	}
}

// The screen takes the pane's width while it is up, and Esc or a second alt+c
// gives the list its own width back: the surface renders as it did before the
// screen.
func TestLeavingTheConfigScreenRestoresTheListWidth(t *testing.T) {
	for _, leave := range []string{"esc", "alt+c"} {
		configRoot(t, "")
		_, _, c, projects := world(t, 2)
		m := resize(refreshed(t, c, projects, emptyState(t)), 140, 30)
		before := drawn(m)

		m, _ = press(m, "alt+c")
		m, _ = press(m, leave)
		if got := drawn(m); got != before {
			t.Errorf("surface after the config screen and %s =\n%s\nwant\n%s", leave, got, before)
		}
	}
}

// alt+c closes the screen only from its rows: a field and a form keep what is
// typed, and a delete question takes it as any other key.
func TestAltCOverAnOpenFieldKeepsTheConfigScreen(t *testing.T) {
	for name, row := range map[string]int{"field": -1, "form": 3} {
		m, _ := targetsSurface(t)
		m, _ = press(onTargetRow(m, row), "enter")
		m, _ = press(typeInto(clearField(m), "typed"), "alt+c")
		if !strings.Contains(cursorOn(m), "typed") {
			t.Errorf("alt+c in an open %s loses its text:\n%s", name, screen(m))
		}
	}
	m, _ := targetsSurface(t)
	m, _ = press(onTargetRow(m, 1), "alt+d")
	m, _ = press(m, "alt+c")
	if !strings.Contains(barLine(m), "Configuration") || strings.Contains(footer(m), "delete target") {
		t.Errorf("alt+c over the delete question =\n%s\nwant the question dropped and the screen kept", screen(m))
	}
}

// The surface writes config.toml under the configuration root it was built
// with, not under the one REVIER_CONFIG_HOME names.
func TestTheSurfaceWritesConfigUnderTheRootItWasGiven(t *testing.T) {
	given, named := t.TempDir(), t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", named)
	if err := os.WriteFile(config.File(given), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, c, projects := world(t, 1)
	m := resize(tui.NewWithoutWaits(c, projects, emptyState(t), given, &config.Config{}, time.Second, theme.Default(), ""), 120, 20)

	m, _ = press(m, "alt+c")
	press(m, "right")
	if got := fileText(t, config.File(given)); !strings.Contains(got, "[ui]\ntheme = ") {
		t.Errorf("config.toml under the given root = %q, want the new theme", got)
	}
	if _, err := os.Stat(config.File(named)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("config.toml under REVIER_CONFIG_HOME: %v, want none written", err)
	}
}

// A new theme is written at once, the file's comments kept, and the screen
// shows it without a restart.
func TestTheConfigScreenWritesTheThemeAndKeepsComments(t *testing.T) {
	root := configRoot(t, "# mine\n[ui]\ntheme = \"catppuccin-mocha\" # dark\n")
	_, _, c, projects := world(t, 1)
	cfg := &config.Config{UI: config.UI{Theme: "catppuccin-mocha"}}
	m := resize(tui.NewWithoutWaits(c, projects, emptyState(t), configHome(), cfg, time.Second, theme.Default(), ""), 120, 20)

	m, _ = press(m, "alt+c")
	m, _ = press(m, "left")
	if got, want := fileText(t, config.File(root)), "# mine\n[ui]\ntheme = \"catppuccin-macchiato\" # dark\n"; got != want {
		t.Errorf("config.toml = %q, want %q", got, want)
	}
	if !strings.Contains(screen(m), "catppuccin-macchiato") {
		t.Errorf("config screen does not show the new theme:\n%s", screen(m))
	}

	m, _ = press(m, "down")
	m, _ = press(m, "right")
	if got := fileText(t, config.File(root)); !strings.Contains(got, `glyphs = "unicode"`) {
		t.Errorf("config.toml = %q, want the next glyph set written", got)
	}
	if !strings.Contains(screen(m), "unicode") {
		t.Errorf("config screen does not show the new glyph set:\n%s", screen(m))
	}
}

// A click on a row of the config screen puts the cursor on it, and a second
// click on the same row acts as Enter: on the glyph set, the next one.
func TestAClickSelectsAConfigRowAndASecondActsAsEnter(t *testing.T) {
	root := configRoot(t, "")
	_, _, c, projects := world(t, 1)
	m, _ := clocked(resize(refreshed(t, c, projects, emptyState(t)), 120, 30))
	m, _ = press(m, "alt+c")

	x, y := cellOf(t, m, "Glyphs")
	m = clickAt(m, x, y)
	if line := cursorOn(m); !strings.Contains(line, "Glyphs") {
		t.Fatalf("cursor on %q after a click on Glyphs, want the Glyphs row", line)
	}
	if got := fileText(t, config.File(root)); strings.Contains(got, "glyphs") {
		t.Errorf("config.toml = %q after one click, want nothing written", got)
	}
	m = clickAt(m, x, y)
	if got := fileText(t, config.File(root)); !strings.Contains(got, `glyphs = "unicode"`) {
		t.Errorf("config.toml = %q after a double click, want the next glyph set written", got)
	}

	x, y = cellOf(t, m, "add a target")
	m = clickAt(m, x, y)
	m = clickAt(m, x, y)
	if !strings.Contains(screen(m), "match title") {
		t.Errorf("a double click on add a target did not open its form:\n%s", screen(m))
	}
}

// A theme config.toml names and revier does not have is drawn as the
// default, and the screen says why over its rows. The theme chosen there
// mends the file, and the problem goes with it.
func TestTheConfigScreenNamesAProblemOfConfigTomlUntilItIsMended(t *testing.T) {
	root := configRoot(t, "[ui]\ntheme = \"dracula\"\n")
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 30)

	m, _ = press(m, "alt+c")
	if !strings.Contains(screen(m), `ui.theme: unknown theme "dracula"`) {
		t.Fatalf("config screen does not name the unknown theme:\n%s", screen(m))
	}
	m, _ = press(m, "left")
	if got := fileText(t, config.File(root)); strings.Contains(got, "dracula") {
		t.Fatalf("config.toml = %q, want the theme chosen written over it", got)
	}
	if strings.Contains(screen(m), "unknown theme") {
		t.Errorf("config screen still names the mended theme:\n%s", screen(m))
	}
}

// The problems are read again with the files when the focus is back, as the
// rows are: the assistant beside the surface mends config.toml while the
// screen is up.
func TestTheConfigScreenReadsTheProblemsAgainAtTheFocus(t *testing.T) {
	root := configRoot(t, "[ui]\ntheme = \"dracula\"\n")
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+c")
	m = rewritten(t, m, root, "[ui]\ntheme = \"catppuccin-latte\"\n")
	if strings.Contains(screen(m), "unknown theme") {
		t.Errorf("config screen still names the theme mended while it was away:\n%s", screen(m))
	}
}

// The default filter is read again with the problems: the row shows what the
// file holds now, and Enter on it writes that back. A filter being typed stays
// as typed.
func TestTheConfigScreenReadsTheDefaultFilterAgainAtTheFocus(t *testing.T) {
	root := configRoot(t, "")
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+c")
	m = configOn(t, m, "Filter")
	m = rewritten(t, m, root, "[filter]\ndefault = \"type=work\"\n")
	if row := selectedRow(t, m); !strings.Contains(row, "type=work") {
		t.Errorf("Filter row = %q, want the filter written while the surface was away", row)
	}
	m, _ = press(m, "enter")
	m, _ = press(m, "enter")
	if got := fileText(t, config.File(root)); !strings.Contains(got, `default = "type=work"`) {
		t.Errorf("config.toml = %q after Enter twice, want the filter it held", got)
	}

	m, _ = press(m, "enter")
	m = typeInto(clearField(m), "lang=go")
	m = rewritten(t, m, root, "[filter]\ndefault = \"type=private\"\n")
	if row := selectedRow(t, m); !strings.Contains(row, "lang=go") {
		t.Errorf("Filter row = %q, want the text being typed kept", row)
	}
	m = rewritten(t, m, root, "[filter]\ndefault = \"type=private\"\n"+sharedTargets)
	if row := selectedRow(t, m); !strings.Contains(row, "lang=go") {
		t.Errorf("selected row = %q once targets came in above, want the filter typed", row)
	}
	m, _ = press(m, "esc")
	if row := selectedRow(t, m); !strings.Contains(row, "type=private") {
		t.Errorf("Filter row = %q after Esc, want what the file holds now", row)
	}

	// The files as they were read before the screen wrote a filter.
	m, _ = update(m, tea.BlurMsg{})
	m, read := update(m, tea.FocusMsg{})
	var late []tea.Msg
	each(read, func(msg tea.Msg) { late = append(late, msg) })
	m, _ = press(m, "enter")
	m, _ = press(typeInto(clearField(m), "lang=rust"), "enter")
	for _, msg := range late {
		m, _ = update(m, msg)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "lang=rust") {
		t.Errorf("Filter row = %q after a read from before the write, want the filter written", row)
	}
}

// A problem wider than the screen is wrapped, not cut: a file that does not
// decode is named by its path before the reason.
func TestTheConfigScreenWrapsALongProblem(t *testing.T) {
	configRoot(t, "[ui]\nglyphs = 3\n")
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 80, 30)

	m, _ = press(m, "alt+c")
	if got := strings.Join(strings.Fields(screen(m)), " "); !strings.Contains(got, "destination has type string") {
		t.Errorf("config screen cuts the reason config.toml does not decode:\n%s", screen(m))
	}
}

// The lines that continue a problem stand two columns in from its first, so each
// problem reads as one item.
func TestTheConfigScreenSetsItsProblemsApart(t *testing.T) {
	configRoot(t, "[ui]\ntheme = \"dracula\"\nglyphs = \"emoji\"\npanel_position = \"top\"\ntrigger_key = \"alt-foo-bar\"\n")
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 60, 40)
	m, _ = press(m, "alt+c")

	first := column(lineOf(m, "ui.theme"), "ui.theme")
	problems := 0
	for _, l := range lines(m) {
		if strings.Contains(l, "Appearance") {
			break
		}
		at := len(l) - len(strings.TrimLeft(l, " "))
		switch {
		case strings.Contains(l, " ui."):
			problems++
			if at != first {
				t.Errorf("problem %q starts in column %d, want %d", l, at, first)
			}
		case problems > 0 && l != "" && at != first+2:
			t.Errorf("line %q continues a problem in column %d, want %d", l, at, first+2)
		}
	}
	if trigger := `ui.trigger_key: key "alt-foo-bar": unknown modifier "foo"`; problems != 4 || !strings.Contains(screen(m), trigger) {
		t.Errorf("%d problems, want 4, and the one that fits a line on one line:\n%s", problems, screen(m))
	}
	fits(t, m, 60)
}

// The trigger key is typed and written on Enter. A key that does not parse is
// named in the footer and nothing is written.
func TestTheConfigScreenWritesTheTriggerKey(t *testing.T) {
	root := configRoot(t, "")
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+c")
	m, _ = press(m, "down")
	m, _ = press(m, "down")
	m, _ = press(m, "enter")
	m = typeInto(m, "frob-q")
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, "frob") {
		t.Errorf("footer = %q, want the bad key refused", f)
	}
	if got := fileText(t, config.File(root)); got != "" {
		t.Errorf("config.toml = %q after a refused key, want it untouched", got)
	}

	for range "frob-q" {
		m, _ = press(m, "backspace")
	}
	m = typeInto(m, "alt-j")
	m, _ = press(m, "enter")
	if got, want := fileText(t, config.File(root)), "[ui]\ntrigger_key = \"alt-j\"\n"; got != want {
		t.Errorf("config.toml = %q, want %q", got, want)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "alt+j") {
		t.Errorf("Trigger key row = %q, want the new key as every key is spelled", row)
	}
	m, _ = press(m, "enter")
	if row := selectedRow(t, m); !strings.Contains(row, "alt-j") {
		t.Errorf("Trigger key field = %q, want the text of the file", row)
	}
}

// A key with no modifier that every program reads is refused as the trigger key,
// with the field open and nothing written. A key no program reads as text needs
// no modifier.
func TestTheTriggerKeyTakesNoPlainKey(t *testing.T) {
	for typed, refused := range map[string]bool{"x": true, "shift+x": true, "enter": true, "esc": true, "alt+space": false, "super+x": false, "f12": false, "print": false} {
		root := configRoot(t, "[ui]\ntrigger_key = \"alt-j\"\n")
		_, _, c, projects := world(t, 1)
		m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
		m, _ = press(m, "alt+c")
		m = configOn(t, m, "Trigger key")
		m, _ = press(m, "enter")
		m, _ = press(typeInto(clearField(m), typed), "enter")
		if written := strings.Contains(fileText(t, config.File(root)), typed); written == refused {
			t.Errorf("config.toml holds %q: %v, want refused: %v", typed, written, refused)
		}
		if said := strings.Contains(footer(m), " "+typed+" alone would take the key from every program; add ctrl, alt or super"); said != refused {
			t.Errorf("footer after %q = %q, want refused: %v", typed, footer(m), refused)
		}
		if refused && !strings.Contains(cursorOn(m), "Trigger key   "+typed) {
			t.Errorf("the row after %q = %q, want the field open with what was typed", typed, cursorOn(m))
		}
	}
}

// The desktop holds the old trigger key until revier setup install runs, so a
// change of it says so until the next press. The same key, however it is
// spelled, is no change.
func TestAChangedTriggerKeyNamesTheInstall(t *testing.T) {
	for _, tc := range []struct {
		had, typed string
		says       bool
	}{{"", "alt-j", true}, {"alt-j", "", true}, {"alt-j", "alt-j", false}, {"alt-j", "alt+j", false}, {"alt-space", "", false}} {
		configRoot(t, "[ui]\ntrigger_key = \""+tc.had+"\"\n")
		_, _, c, projects := world(t, 1)
		m := resize(refreshed(t, c, projects, emptyState(t)), 60, 20)
		m, _ = press(m, "alt+c")
		m = configOn(t, m, "Trigger key")
		m, _ = press(m, "enter")
		m, _ = press(typeInto(clearField(m), tc.typed), "enter")
		if f := strings.TrimSpace(footer(m)); (f == setupNote) != tc.says {
			t.Errorf("footer after %q became %q = %q, want the install named: %v", tc.had, tc.typed, f, tc.says)
		}
		if m, _ = press(m, "up"); strings.Contains(footer(m), "setup install") {
			t.Errorf("footer = %q after the next press, want its keys", footer(m))
		}
	}
}

// An empty trigger key is the default, which the empty field shows.
func TestAnEmptyTriggerKeyIsTheDefault(t *testing.T) {
	root := configRoot(t, "[ui]\ntrigger_key = \"alt-j\"\n")
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)

	m, _ = press(m, "alt+c")
	m = configOn(t, m, "Trigger key")
	m, _ = press(m, "enter")
	m, _ = press(clearField(m), "enter")
	if row := selectedRow(t, m); !strings.Contains(row, "alt+space") {
		t.Errorf("Trigger key row = %q, want the default key", row)
	}
	if f := footer(m); !strings.Contains(f, setupNote) {
		t.Errorf("footer = %q, want the field closed with no error", f)
	}
	cfg, err := config.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Problems) > 0 {
		t.Errorf("config.toml = %q has the problems %v, want none", fileText(t, config.File(root)), cfg.Problems)
	}
}

// A trigger key that is no key is shown as it is written.
func TestATriggerKeyThatIsNoKeyIsShownAsWritten(t *testing.T) {
	configRoot(t, "[ui]\ntrigger_key = \"alt-foo-bar\"\n")
	_, _, c, projects := world(t, 1)
	m, _ := press(resize(refreshed(t, c, projects, emptyState(t)), 120, 20), "alt+c")
	if row := selectedRow(t, configOn(t, m, "Trigger key")); !strings.Contains(row, "alt-foo-bar") {
		t.Errorf("Trigger key row = %q, want the text of the file", row)
	}
}

// A window host that [hosts] names was not detected: the note says which file
// set it, as config.toml was when revier started.
func TestTheWindowHostSaysWhereItComesFrom(t *testing.T) {
	root := configRoot(t, "")
	_, _, c, projects := world(t, 1)
	c.Window = nil
	cfg := &config.Config{Hosts: config.Hosts{Window: []string{"none"}}}
	m := resize(tui.NewWithoutWaits(c, projects, emptyState(t), root, cfg, time.Second, theme.Default(), ""), 120, 20)
	m, _ = press(m, "alt+c")
	if s := oneLine(m); !strings.Contains(s, "Window none from [hosts] in config.toml") || strings.Contains(s, "detected at start") {
		t.Errorf("config screen does not say that config.toml sets the window host:\n%s", screen(m))
	}
	if s := screen(resize(m, 40, 20)); !strings.Contains(s, "from [hosts] in c…") {
		t.Errorf("the note is cut with no mark at 40 columns:\n%s", s)
	}
	there, _ := press(resize(tui.NewWithoutWaits(c, projects, emptyState(t), root, cfg, time.Second, theme.Default(), "").WithDesktop("buildbox", func() {}), 120, 20), "alt+c")
	if s := oneLine(there); strings.Contains(s, "from [hosts]") {
		t.Errorf("on another machine's desktop, which reads no [hosts], the screen names it:\n%s", screen(there))
	}
}

// A write the file system refuses is named in the footer, and the trigger
// key stays open with what was typed: Enter again, once config.toml can be
// written, writes it.
func TestTheConfigScreenKeepsTheTypedKeyWhenTheWriteFails(t *testing.T) {
	root := configRoot(t, "")
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 300, 20)

	m, _ = press(m, "alt+c")
	m, _ = press(m, "down")
	m, _ = press(m, "down")
	m, _ = press(m, "enter")
	m = typeInto(m, "alt-j")

	// The configuration root is a regular file, so no config.toml can be
	// read or written there.
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(root, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, "not a directory") {
		t.Errorf("footer = %q, want the failed write named", f)
	}
	if !strings.Contains(screen(m), "alt-j") {
		t.Errorf("config screen lost the typed key:\n%s", screen(m))
	}

	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	press(m, "enter")
	if got, want := fileText(t, config.File(root)), "[ui]\ntrigger_key = \"alt-j\"\n"; got != want {
		t.Errorf("config.toml = %q, want the kept key written on the next Enter", got)
	}
}

// An error ends at the next key while the trigger key or the default filter is
// typed, as everywhere on the surface.
func TestTheNextKeyEndsARefusalOnTheConfigScreen(t *testing.T) {
	for _, tc := range []struct{ row, typed, refusal string }{
		{"Trigger key", "frob-q", "frob"},
		{"Filter", "type=work and", "default filter: at 14"},
	} {
		m, _ := targetsSurface(t)
		m, _ = press(m, "alt+c")
		m = configOn(t, m, tc.row)
		m, _ = press(m, "enter")
		m = typeInto(clearField(m), tc.typed)
		m, _ = press(m, "enter")
		if f := footer(m); !strings.Contains(f, tc.refusal) {
			t.Fatalf("footer = %q, want %q on the row %s", f, tc.refusal, tc.row)
		}
		if f := footer(typeInto(m, "a")); !strings.Contains(f, "enter save") {
			t.Errorf("footer = %q after one more character on the row %s, want the refusal gone", f, tc.row)
		}
	}
}

// The page keys, home and end move the cursor as on every list. A page is the
// rows the body shows, not its lines: the headings are no rows.
func TestThePageKeysMoveTheConfigScreensCursor(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m = resize(m, 80, 15)
	m, _ = press(m, "alt+c")
	for _, tc := range []struct{ key, row string }{
		{"end", "For the employer."}, {"home", "Theme"}, {"pgdown", "editor"}, {"pgdown", "Who the work is for."}, {"pgup", "editor"}, {"pgup", "Theme"}, {"pgup", "Theme"},
	} {
		m, _ = press(m, tc.key)
		if row := cursorOn(m); !strings.Contains(row, tc.row) {
			t.Errorf("cursor on %q after %s, want the row %s:\n%s", row, tc.key, tc.row, screen(m))
		}
	}
}

// Home goes to the first row. Up on it still scrolls to the problems over it.
func TestUpOnTheFirstRowScrollsToTheProblems(t *testing.T) {
	configRoot(t, "[ui]\ntheme = \"dracula\"\nglyphs = \"none\"\n")
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 80, 12)
	m, _ = press(m, "alt+c")
	m, _ = press(m, "end")
	m, _ = press(m, "home")
	if strings.Contains(screen(m), "dracula") {
		t.Fatalf("the problems are in view on the first row already:\n%s", screen(m))
	}
	for range 5 {
		m, _ = press(m, "up")
	}
	if !strings.Contains(screen(m), "dracula") {
		t.Errorf("up on the first row does not reach the problems:\n%s", screen(m))
	}
}

// Enter on the trigger key or the default filter with nothing typed writes
// nothing: config.toml can hold another value since the field opened.
func TestEnterOnAnUntouchedSettingKeepsWhatConfigTomlHolds(t *testing.T) {
	const text = "[ui]\ntrigger_key = \"%s\"\n[filter]\ndefault = \"%s\"\n"
	for _, row := range []string{"Trigger key", "Filter"} {
		root := configRoot(t, fmt.Sprintf(text, "alt-x", "type=old"))
		_, _, c, projects := world(t, 1)
		m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
		m, _ = press(m, "alt+c")
		m = configOn(t, m, row)
		m, _ = press(m, "enter")
		now := fmt.Sprintf(text, "alt-r", "type=new")
		m = rewritten(t, m, root, now)
		m, _ = press(m, "enter")
		if got := fileText(t, config.File(root)); got != now {
			t.Errorf("config.toml after Enter on the row %s =\n%s\nwant it as it was written elsewhere", row, got)
		}
		if f := footer(m); strings.Contains(f, "enter save") {
			t.Errorf("footer = %q, want the field of %s closed", f, row)
		}
	}
}

// A key that the desktop has no name for is refused in the footer, and nothing
// is written: the trigger key, a shared target's and a project target's.
func TestAMisspelledKeyIsRefusedAndNotWritten(t *testing.T) {
	for _, tc := range []struct {
		screen, row string
		down        int // the rows from the first of the form to its key
		typed, word string
	}{
		{"alt+c", "Trigger key", 0, "alt-spcae", "spcae"},
		{"alt+c", "editor", 1, "ctrl-shift-nope", "nope"},
		{"alt+e", "editor", 1, "ctrl-shift-nope", "nope"},
	} {
		m, file, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
		m = resize(m, 200, 60)
		m, _ = press(m, tc.screen)
		m, _ = press(configOn(t, m, tc.row), "enter")
		m, _ = press(typeInto(clearField(downs(m, tc.down)), tc.typed), "enter")
		if f := footer(m); !strings.Contains(f, fmt.Sprintf("%q is no key name", tc.word)) {
			t.Errorf("footer = %q after %s on the row %s, want %q refused", f, tc.typed, tc.row, tc.word)
		}
		root := filepath.Dir(filepath.Dir(file))
		if got := fileText(t, config.File(root)) + fileText(t, file); strings.Contains(got, tc.word) {
			t.Errorf("the files hold %q:\n%s", tc.word, got)
		}
	}
}

// The rows of [ui] are read again with the files, so a value chosen there is
// the one after what the file holds now, and Enter twice on the trigger key
// writes nothing over a change made elsewhere.
func TestTheConfigScreenReadsTheUISettingsAgainAtTheFocus(t *testing.T) {
	const text = "[ui]\ntheme = \"%s\"\nglyphs = \"%s\"\ntrigger_key = \"%s\"\n"
	root := configRoot(t, fmt.Sprintf(text, "catppuccin-mocha", "nerd", "alt-x"))
	_, _, c, projects := world(t, 1)
	cfg, err := config.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	m := resize(tui.NewWithoutWaits(c, projects, emptyState(t), root, cfg, time.Second, theme.Default(), ""), 120, 20)

	m, _ = press(m, "alt+c")
	now := fmt.Sprintf(text, "catppuccin-latte", "ascii", "alt-r")
	m = rewritten(t, m, root, now)
	for _, want := range []string{"catppuccin-latte", "ascii", "alt+r"} {
		if !strings.Contains(screen(m), want) {
			t.Errorf("config screen does not show %q, which config.toml holds now:\n%s", want, screen(m))
		}
	}
	m = configOn(t, m, "Trigger key")
	m, _ = press(m, "enter")
	m, _ = press(m, "enter")
	if got := fileText(t, config.File(root)); got != now {
		t.Errorf("config.toml = %q after Enter twice, want it as it was", got)
	}
	m = configOn(t, m, "Trigger key")
	m, _ = press(m, "up")
	press(m, "right")
	if got, want := fileText(t, config.File(root)), fmt.Sprintf(text, "catppuccin-latte", "nerd", "alt-r"); got != want {
		t.Errorf("config.toml = %q after the next glyph set, want %q", got, want)
	}
}

// config.toml can change while the screen keeps the focus. A step on one row
// of [ui] leaves the other rows at what the file holds.
func TestAStepOnOneSettingShowsTheOthersAsTheFileHoldsThem(t *testing.T) {
	root := configRoot(t, "[ui]\nglyphs = \"nerd\"\n")
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	m, _ = press(m, "alt+c")
	if err := os.WriteFile(config.File(root), []byte("[ui]\nglyphs = \"ascii\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ = press(m, "right")
	if !strings.Contains(screen(m), "ascii") {
		t.Errorf("config screen does not show the glyph set of the file it wrote:\n%s", screen(m))
	}
}

// The line under the title names the file that a change of the cursor's row is
// written to: tags.md for a tag, also while its description is typed, and
// config.toml for every other row.
func TestTheConfigScreenNamesTheFileItWrites(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m, _ = press(m, "alt+c")
	names := func(m tui.Model, want string) {
		t.Helper()
		if l := lines(m)[2]; !strings.Contains(l, "/"+want+" as it changes") {
			t.Errorf("line = %q on the row %q, want it to name %s", l, selectedRow(t, m), want)
		}
	}
	names(m, "config.toml")
	for _, row := range []string{"editor", "Filter"} {
		m = configOn(t, m, row)
		names(m, "config.toml")
	}
	for _, row := range []string{"Who the work is for.", "For the employer."} {
		m = configOn(t, m, row)
		names(m, "tags.md")
	}
	m, _ = press(m, "enter")
	names(m, "tags.md")
}

// taggedLong is a project with tag values that share their start, over a
// config screen.
func taggedLong(t *testing.T, w, h int) tui.Model {
	t.Helper()
	m, _, _ := projectSurface(t, "path = \"/tmp/demo\"\n[tags]\nteam = \"platform-and-reliability\"\nunit = \"platform-and-security\"\n", hosttest.NewRuntime("rt"))
	m, _ = press(resize(m, w, h), "alt+c")
	return m
}

// The label column of the Tags section is as wide as its widest label, up to a
// third of the line: the name of the tag a row describes is read there and
// nowhere else. What stands after it starts in one column, typed or not.
func TestTheConfigScreenShowsALongTagValueWhole(t *testing.T) {
	m := taggedLong(t, 120, 40)
	for _, want := range []string{"platform-and-reliability", "platform-and-security"} {
		if !strings.Contains(screen(m), "  "+want+" ") {
			t.Errorf("config screen cuts %s at 120 columns:\n%s", want, screen(m))
		}
	}
	m = configOn(t, m, "platform-and-reliability")
	m, _ = press(m, "enter")
	m = typeInto(m, "Keeps it up.")
	_, section, _ := strings.Cut(screen(m), " Tags ")
	var starts []int
	for _, l := range strings.Split(section, "\n") {
		if at := max(column(l, "none  "), column(l, "no description  "), column(l, "Keeps it up.")); at >= 0 {
			starts = append(starts, at)
		}
	}
	if len(starts) != 5 || slices.Min(starts) != slices.Max(starts) {
		t.Errorf("the values of the Tags section start in columns %v, want one:\n%s", starts, screen(m))
	}
	if row := selectedRow(t, m); !strings.HasSuffix(row, "Keeps it up.  1 project") {
		t.Errorf("row = %q, want the count after the text typed", row)
	}
}

// On a narrow line the label is cut with a mark, so that two values stay apart,
// and the count stays.
func TestTheConfigScreenCutsATagValueOnANarrowLine(t *testing.T) {
	m := taggedLong(t, 60, 30)
	fits(t, m, 60)
	seen := map[string]bool{}
	for _, l := range lines(m) {
		if strings.Contains(l, "…") && strings.Contains(l, "no description  1 project") {
			seen[strings.Fields(l)[0]] = true
		}
	}
	if len(seen) != 2 {
		t.Errorf("the two cut values read %v, want them apart, each with its count:\n%s", seen, screen(m))
	}
}

// An arrow beside a value is a button: each click steps the way it points, a
// fast second one too, and both arrows stay where they are when the value under
// them gets longer. A double click beside them is Enter still.
func TestAClickOnAnArrowStepsTheSetting(t *testing.T) {
	root := configRoot(t, "[ui]\ntheme = \"catppuccin-macchiato\"\nglyphs = \"nerd\"\n")
	_, _, c, projects := world(t, 1)
	cfg, err := config.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	m, now := clocked(resize(tui.NewWithoutWaits(c, projects, emptyState(t), root, cfg, time.Second, theme.Default(), ""), 120, 30))
	m, _ = press(m, "alt+c")
	click := func(row, text string, beside int) {
		t.Helper()
		_, y := cellOf(t, m, row)
		m = clickAt(m, column(lineOf(m, row), text)+beside, y)
	}
	holds := func(why, theme, glyphs string) {
		t.Helper()
		if got, want := fileText(t, config.File(root)), fmt.Sprintf("[ui]\ntheme = %q\nglyphs = %q\n", theme, glyphs); got != want {
			t.Errorf("config.toml = %q after %s, want %q", got, why, want)
		}
	}
	wait := func() { *now = now.Add(time.Second) }

	click("Theme", "›", 0)
	holds("a click on ›", "catppuccin-mocha", "nerd")
	wait()
	click("Theme", "‹", 0)
	holds("a click on ‹", "catppuccin-macchiato", "nerd")
	wait()
	click("Theme", "‹", 0)
	click("Theme", "‹", 0)
	holds("a double click on ‹", "catppuccin-frappe", "nerd")
	wait()
	x, y := cellOf(t, m, "›")
	m = clickAt(m, x, y)
	m = clickAt(m, x, y)
	m = clickAt(m, x, y)
	holds("three clicks on one cell of ›", "catppuccin-mocha", "nerd")
	click("Glyphs", "‹", 0)
	holds("a click on ‹ of Glyphs", "catppuccin-mocha", "ascii")
	click("Glyphs", "›", 0)
	holds("a fast click on › after ‹", "catppuccin-mocha", "nerd")
	click("Glyphs", "nerd", 0)
	holds("a fast click on the value after an arrow", "catppuccin-mocha", "nerd")
	wait()
	click("Theme", "Theme", 0)
	holds("a click on the label", "catppuccin-mocha", "nerd")
	click("Theme", "Theme", 0)
	holds("a double click on the label", "catppuccin-frappe", "nerd")
	wait()
	click("Theme", "›", 3)
	holds("a click right of ›", "catppuccin-frappe", "nerd")
}

// lineOf is the first line of the surface that holds text.
func lineOf(m tui.Model, text string) string {
	for _, l := range lines(m) {
		if strings.Contains(l, text) {
			return l
		}
	}
	return ""
}

// The field of a description stays on its tag when the files are read again
// with more rows over it, and with the tag gone or tags.md broken: the text is
// written to the tag the row shows, or to none.
func TestTheDescriptionFieldStaysOnItsTag(t *testing.T) {
	m, root := taggedWorld(t, "")
	m, _ = press(m, "alt+c")
	m, _ = press(configOn(t, m, "  rust"), "enter")
	m = typeInto(m, "MINE")
	holds := func(why, label string) {
		t.Helper()
		if row := selectedRow(t, m); !strings.Contains(row, "MINE") || !strings.Contains(row, label) {
			t.Fatalf("row = %q %s, want the field on rust:\n%s", row, why, screen(m))
		}
	}
	added := strings.Replace(taggedDoc, "---\n", firstTag, 1)
	m = docWritten(t, m, root, added)
	holds("with a key added over it", "rust")
	m = rewritten(t, m, root, notesTarget+sharedTargets)
	holds("with a target added over it", "rust")
	m = docWritten(t, m, root, "---\ntype: [\n---\n")
	holds("with tags.md broken", "lang=rust")
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, "tags.md") {
		t.Errorf("footer = %q, want the broken tags.md named", f)
	}
	m = docWritten(t, m, root, added)
	holds("with tags.md mended", "rust")

	beta := filepath.Join(config.ProjectsDir(root), "beta.toml")
	was := fileText(t, beta)
	if err := os.WriteFile(beta, []byte(strings.Replace(was, "rust", "zig", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	m = docWritten(t, m, root, added)
	holds("with the tag gone", "lang=rust")
	m, _ = press(m, "enter")
	if f := footer(m); !strings.Contains(f, "lang=rust is gone") {
		t.Errorf("footer = %q, want it to say the tag is gone", f)
	}
	if got := fileText(t, config.TagDocFile(root)); got != added {
		t.Errorf("tags.md =\n%s\nwant it untouched", got)
	}
	gone, _ := press(m, "esc")
	if row := selectedRow(t, gone); strings.Contains(row, "MINE") {
		t.Errorf("row = %q after Esc, want the cursor on a row that is left", row)
	}
}

// The text typed for a tag that has moved is written to that tag.
func TestTheDescriptionIsWrittenToItsTagAfterAReload(t *testing.T) {
	m, root := taggedWorld(t, "")
	m, _ = press(m, "alt+c")
	m, _ = press(configOn(t, m, "For the employer."), "enter")
	m = typeInto(clearField(m), "MINE")
	m = docWritten(t, m, root, strings.Replace(taggedDoc, "---\n", firstTag, 1))
	m, _ = press(m, "enter")
	if row := selectedRow(t, m); !strings.Contains(row, "work") || !strings.Contains(row, "MINE") {
		t.Errorf("row = %q, want work with its new description", row)
	}
	if got := fileText(t, config.TagDocFile(root)); !strings.Contains(got, "work: MINE") {
		t.Errorf("tags.md =\n%s\nwant work described", got)
	}
}

// With no field open the cursor stays on its row too, whatever the files read
// again put over it or take away.
func TestTheConfigCursorStaysOnItsRow(t *testing.T) {
	without := strings.Replace(sharedTargets, editorTarget, "", 1)
	changed := strings.Replace(sharedTargets, `"idea", `, `"zed", `, 1)
	for _, tc := range []struct{ on, config, row string }{
		{"For the employer.", notesTarget + sharedTargets, "For the employer."},
		{"  rust", without, "  rust"},
		{"Filter", notesTarget + sharedTargets, "Filter"},
		{"add a target", notesTarget + sharedTargets, "add a target"},
		{"editor", notesTarget + sharedTargets, "editor"},
		{"editor", notesTarget + changed, "editor"},
		{"editor", without, "agent"},
		{"Trigger key", notesTarget + sharedTargets, "Trigger key"},
	} {
		m, root := taggedWorld(t, "")
		m, _ = press(m, "alt+c")
		m = configOn(t, m, tc.on)
		m = rewritten(t, m, root, tc.config)
		if row := selectedRow(t, m); !strings.Contains(row, tc.row) {
			t.Errorf("cursor on %q after a reload from the row %q, want %q", row, tc.on, tc.row)
		}
	}
	m, root := taggedWorld(t, "")
	m, _ = press(m, "alt+c")
	m = configOn(t, m, "  rust")
	m = docWritten(t, m, root, "---\ntype: [\n---\n")
	if row := selectedRow(t, m); !strings.Contains(row, "Filter") {
		t.Errorf("cursor on %q with tags.md broken, want the last row left", row)
	}
}

// A description written once tags.md is mended leaves the cursor on its tag, for
// which the screen had no row while the file was broken.
func TestTheCursorStaysOnATagDescribedInAMendedFile(t *testing.T) {
	m, root := taggedWorld(t, "")
	m, _ = press(m, "alt+c")
	m, _ = press(configOn(t, m, "  rust"), "enter")
	m = typeInto(m, "MINE")
	m = docWritten(t, m, root, "---\ntype: [\n---\n")
	if err := os.WriteFile(config.TagDocFile(root), []byte(taggedDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ = press(m, "enter")
	if row := selectedRow(t, m); !strings.Contains(row, "rust") || !strings.Contains(row, "MINE") {
		t.Errorf("cursor on %q, want it on rust with its description", row)
	}
}

// The popup's switch button names the trigger key that config.toml holds after a
// raise: revier setup install puts that one on the desktop, and the popup runs
// on for days.
func TestThePopupNamesTheTriggerKeyOfTheFile(t *testing.T) {
	const text = "[ui]\ntrigger_key = \"super+%s\"\n"
	root := configRoot(t, fmt.Sprintf(text, "space"))
	_, _, c, projects := world(t, 1)
	cfg, err := config.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := clocked(tui.NewWithoutWaits(c, projects, emptyState(t), root, cfg, time.Second, theme.Default(), "").WithPopup().StaticCursors())
	m = resize(survey(m), 140, 20)
	m = rewritten(t, m, root, fmt.Sprintf(text, "j"))
	if bar := barLine(m); !strings.Contains(bar, "agents super+j") {
		t.Errorf("bar = %q, want the key of the file", bar)
	}
}

// A tag that tags.md does not describe says so in words that do not read as a
// count of none, and keeps its count where the words are cut.
func TestATagWithNoDescriptionSaysSo(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m, _ = press(resize(m, 120, 60), "alt+c")
	if row := selectedRow(t, configOn(t, m, "Filter")); !strings.Contains(row, "none") {
		t.Errorf("Filter row = %q, want none for no filter", row)
	}
	if row := selectedRow(t, configOn(t, m, "rust")); !strings.Contains(row, "no description  1 project") {
		t.Errorf("row = %q, want it to say that rust has no description", row)
	}
	m = resize(m, 40, 60)
	if row := selectedRow(t, configOn(t, m, "rust")); !strings.Contains(row, "…  1 project") {
		t.Errorf("row = %q at 40 columns, want the words cut and the count whole", row)
	}
}
