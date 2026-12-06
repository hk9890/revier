package tui_test

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/tui"
)

// A field of a form typed past the row's end scrolls under its cursor: what
// is typed shows, at the end of the row, and no line runs past the screen.
func TestAFormFieldTypedPastTheRowScrolls(t *testing.T) {
	configRoot(t, "")
	long := syncAction
	long.Name = "a very long action name that goes on and on past the row"
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), []config.Action{long}), 60, 20)
	m, _ = press(onActionRow(m, 0), "enter")
	m = typeInto(m, "XYZ")
	if !strings.Contains(screen(m), "past the rowXYZ") {
		t.Errorf("the typed letters are not in view:\n%s", screen(m))
	}
	fits(t, m, 60)
}

// A form opened shows all of its lines, where the screen has room: the least
// scroll to its first field left the others under the screen.
func TestAnOpenedFormIsInViewWhole(t *testing.T) {
	configRoot(t, syncConfig)
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), []config.Action{syncAction}), 60, 20)
	m, _ = press(onActionRow(m, 0), "enter")
	s := screen(m)
	for _, want := range []string{"name", "command", "key           ctrl+g"} {
		if !strings.Contains(s, want) {
			t.Errorf("the opened form does not show %q:\n%s", want, s)
		}
	}
}

// The footer of every form names the same keys, moving first.
func TestEveryFormSaysItsKeysAlike(t *testing.T) {
	m, _ := targetsSurface(t)
	m, _ = press(onTargetRow(m, 0), "enter")
	if f := footer(m); !strings.HasPrefix(strings.TrimSpace(f), "tab/↑↓ move · enter save · esc cancel") {
		t.Errorf("target form footer = %q", f)
	}
	m, _ = press(m, "esc")
	m, _ = press(m, "esc")
	m, _ = press(m, "alt+c")
	if f := footer(m); !strings.Contains(f, "←→/enter change") {
		t.Errorf("theme row footer = %q, want Enter to change it", f)
	}
	m = downs(m, 2)
	if f := footer(m); !strings.Contains(f, "enter edit") || strings.Contains(f, "←→") {
		t.Errorf("trigger row footer = %q, want Enter to edit it and no arrows", f)
	}
}

// A problem over the first row stays in reach on a short screen: the cursor's
// row is in view on open, and Up on the first row and the wheel scroll up to
// the problem, also after the cursor left the first row and came back. The
// next key brings the cursor's row back.
func TestTheConfigScreenKeepsItsProblemsInReach(t *testing.T) {
	configRoot(t, "[ui]\ntheme = \"nope\"\n")
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 40, 10)
	m, _ = press(m, "alt+c")
	problem := func(m tui.Model) bool { return strings.Contains(screen(m), "unknown theme") }
	cursorInView := func(m tui.Model) bool { return strings.Contains(cursorOn(m), "Theme") }
	if !cursorInView(m) {
		t.Fatalf("the cursor's row is not in view on open:\n%s", screen(m))
	}
	upToProblem := func(m tui.Model, how string) tui.Model {
		for range 6 {
			if problem(m) {
				return m
			}
			m, _ = press(m, "up")
		}
		t.Errorf("Up on the first row does not reach the problem %s:\n%s", how, screen(m))
		return m
	}
	m = upToProblem(m, "on open")
	m = downs(m, 4)
	if cursorOn(m) == "" {
		t.Errorf("the next key does not bring the cursor back:\n%s", screen(m))
	}
	for range 4 {
		m, _ = press(m, "up")
	}
	upToProblem(m, "back on the first row")

	m, _ = press(m, "alt+c")
	m, _ = press(m, "alt+c")
	for range 6 {
		m = wheel(m, 5, tea.MouseWheelUp)
	}
	if !problem(m) {
		t.Errorf("the wheel does not reach the problem:\n%s", screen(m))
	}
}

// An action's form opens under the action's row, which stays and says which
// action the form changes, with its fields indented as a target form's are.
// The add row stays over the form it opens too.
func TestAnActionsFormOpensUnderItsRow(t *testing.T) {
	configRoot(t, syncConfig)
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), []config.Action{syncAction}), 80, 30)
	for i, row := range []string{"ctrl+g", "add an action"} {
		m, _ = press(onActionRow(m, i), "enter")
		l := lines(m)
		at := -1
		for j, line := range l {
			if strings.Contains(line, row) && !strings.Contains(line, "key ") {
				at = j
			}
		}
		if at < 0 || at+1 >= len(l) {
			t.Fatalf("the row %q is not over its form:\n%s", row, screen(m))
		}
		if !strings.Contains(l[at+1], "name") {
			t.Errorf("the line under %q = %q, want the form's first field:\n%s", row, l[at+1], screen(m))
		}
		label := column(l[at], strings.TrimLeft(strings.Fields(l[at])[0], "▌"))
		if got := column(l[at+1], "name"); got != label+2 {
			t.Errorf("the name field stands in column %d, want %d, indented under the row", got, label+2)
		}
		if strings.Contains(l[at], "▌") {
			t.Errorf("the row %q carries the cursor while its form is open", row)
		}
		m, _ = press(m, "esc")
		m, _ = press(m, "esc")
	}
}

// A section's first row brings its heading into view with it: alone, it
// read as a row of the section above.
func TestASectionsFirstRowKeepsItsHeading(t *testing.T) {
	m, _ := targetsSurface(t)
	m = resize(m, 60, 12)
	m, _ = press(m, "alt+c")
	m = downs(m, 9)
	for range 5 { // up to the first target, the fifth row
		m, _ = press(m, "up")
	}
	if s := screen(m); !strings.Contains(s, "Targets ─") {
		t.Errorf("the first target's heading is not in view:\n%s", s)
	}
}

// A tag's description is cut before its count, which is kept whole.
func TestATagRowKeepsItsCount(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m = resize(m, 50, 60)
	m, _ = press(m, "alt+c")
	found := false
	for _, l := range lines(m) {
		if strings.HasPrefix(strings.TrimSpace(l), "lang ") {
			found = true
			if !strings.HasSuffix(l, "…  2 projects") {
				t.Errorf("tag row %q does not end in a cut description and its whole count", l)
			}
		}
	}
	if !found {
		t.Fatalf("no lang row:\n%s", screen(m))
	}
	fits(t, m, 50)
}

// An expression that does not parse is said under it in full, wrapped, and
// the catalog under it does not move while it is typed.
func TestTheFilterScreensCatalogStaysWhileAProblemIsSaid(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m = resize(filterScreen(m), 40, 30)
	heading := func(m tui.Model) int {
		for i, l := range lines(m) {
			if strings.Contains(l, "Tags ─") {
				return i
			}
		}
		return -1
	}
	valid := heading(m)
	m = typeInto(m, "type=")
	if got := heading(m); got != valid {
		t.Errorf("the catalog's heading moved from line %d to %d:\n%s", valid, got, screen(m))
	}
	if s := strings.Join(strings.Fields(screen(m)), " "); !strings.Contains(s, `expected a value after "=", found the end`) {
		t.Errorf("the problem is not said in full:\n%s", screen(m))
	}
	fits(t, m, 40)
}

// The filter button stays in its column whichever section has the focus.
func TestTheFilterButtonDoesNotMoveWithTheFocus(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m = resize(m, 120, 40)
	x, _ := filterButtonCell(t, m)
	m, _ = press(m, "alt+t")
	if got, _ := filterButtonCell(t, m); got != x {
		t.Errorf("the button stands in column %d with the targets focused, %d with the list", got, x)
	}
}

// The help screen goes to its end and back to its top by key.
func TestTheHelpScreenGoesToItsEnds(t *testing.T) {
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), 40, 10)
	m, _ = press(m, "alt+h")
	m, _ = press(m, "end")
	if !strings.Contains(screen(m), "open revier") {
		t.Errorf("end does not show the last section:\n%s", screen(m))
	}
	m, _ = press(m, "home")
	if !strings.Contains(screen(m), "Projects ─") {
		t.Errorf("home does not show the first section:\n%s", screen(m))
	}
	m, _ = press(m, "pgdown")
	if strings.Contains(screen(m), "Projects ─") {
		t.Errorf("pgdown does not leave the first section:\n%s", screen(m))
	}
}

// A tag typed on the screen's last row shows what tab takes under it: the
// line under the row is kept in view.
func TestATagSuggestionUnderTheLastRowIsInView(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject+"\n[tags]\ntype = \"work\"\n", hosttest.NewRuntime("rt"))
	m = resize(m, 60, 20)
	m, _ = press(m, "alt+e")
	m = downs(m, 50)
	m, _ = press(m, "enter")
	m = typeInto(m, "ty")
	if !strings.Contains(screen(m), "tab type=") {
		t.Errorf("the suggestion is not in view:\n%s", screen(m))
	}
	// type= and type=work start with ty: one other is offered, said in the
	// singular.
	if s := screen(m); !strings.Contains(s, "↑↓ 1 other") || strings.Contains(s, "1 others") {
		t.Errorf("the suggestion does not count the one other in the singular:\n%s", s)
	}
}

// The project screen's target rows pad each name to the widest, so the notes
// after them stand in one column: home's note stood a column left of agent's.
func TestTheProjectScreensTargetNotesLineUp(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	file := regexp.MustCompile(`\S+\.toml`)
	at := map[int]bool{}
	for _, line := range strings.Split(screen(m), "\n") {
		loc := file.FindStringIndex(line)
		if loc == nil || !strings.Contains(line, " · ") {
			continue
		}
		at[lipgloss.Width(line[:loc[0]])] = true
	}
	if len(at) != 1 {
		t.Errorf("the target notes start at columns %v, want one:\n%s", at, screen(m))
	}
}

// A tag with no description keeps its count whole as a described one does:
// its none is cut to the room a description has.
func TestAnUndescribedTagRowKeepsItsCount(t *testing.T) {
	for _, width := range []int{30, 40, 60, 80, 120} {
		m, _ := taggedWorld(t, "")
		m = resize(m, width, 60)
		m, _ = press(m, "alt+c")
		found := false
		for _, l := range lines(m) {
			if strings.HasPrefix(strings.TrimSpace(l), "go ") {
				found = true
				if !strings.HasSuffix(l, "1 project") {
					t.Errorf("at %d, tag row %q does not end in its whole count", width, l)
				}
			}
		}
		if !found {
			t.Fatalf("at %d, no go row:\n%s", width, screen(m))
		}
		fits(t, m, width)
	}
}

// A long target name pads the short ones only as far as a third of the row
// where the whole pad would cut a short one's note, so a short name keeps its
// note on a narrow row; where every row has room for the pad the notes line
// up, a name longer than a third of the row included.
func TestALongTargetNameLeavesTheShortOnesTheirNote(t *testing.T) {
	const shared = `[[target]]
name = "w"
  [target.command]
  run = ["true"]

[[target]]
name = "web-of-the-shop-pulls-and-merges"
  [target.command]
  run = ["true"]
`
	for _, width := range []int{40, 60, 80, 120} {
		m, _ := targetsSurfaceOver(t, shared)
		m = resize(m, width, 40)
		m, _ = press(m, "alt+c")
		at := map[int]bool{}
		for _, l := range lines(m) {
			name := strings.Fields(l)
			if len(name) == 0 || name[0] != "w" && name[0] != "web-of-the-shop-pulls-and-merges" {
				continue
			}
			if name[0] == "w" && !strings.HasSuffix(l, "command: true") {
				t.Errorf("at %d, row %q lost its note", width, l)
			}
			at[strings.Index(l, "command")] = true
		}
		if len(at) == 0 {
			t.Fatalf("at %d, no target rows:\n%s", width, screen(m))
		}
		if width >= 80 && len(at) != 1 {
			t.Errorf("at %d, the target notes start at columns %v, want one:\n%s", width, at, screen(m))
		}
		fits(t, m, width)
	}
}
