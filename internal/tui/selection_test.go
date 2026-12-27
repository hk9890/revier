package tui_test

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// A drag stands over the screen as it was when the drag began: a change
// underneath, here a resize, reaches the screen only after the release.
func TestADragFreezesTheScreenUntilRelease(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	top := rowTop(m)
	plain := ansi.Strip(drawn(m))

	m = dragged(m, 4, top, 12, top+1)
	m = resize(m, 100, 30)
	if got := ansi.Strip(drawn(m)); got != plain {
		t.Errorf("the screen changed during a drag:\n%s\nwant:\n%s", got, plain)
	}

	m, cmd := mouseAt(m, 12, top+1, leftRelease)
	if cmd == nil {
		t.Error("the release copied nothing")
	}
	if got := ansi.Strip(drawn(m)); got == plain {
		t.Error("the screen is still the frozen one after the release")
	}
}

// The copy is the box between the two corners, not whole lines, and the
// footer says how much was copied until the next press.
func TestAReleaseCopiesTheBoxAndSaysSo(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	top := rowTop(m)
	screen := strings.Split(ansi.Strip(drawn(m)), "\n")
	var want []string
	for _, line := range screen[top : top+2] {
		want = append(want, strings.TrimRight(ansi.Cut(line, 4, 13), " "))
	}
	text := strings.Join(want, "\n")
	if strings.TrimSpace(text) == "" {
		t.Fatalf("the box over rows %d-%d holds no text:\n%s", top, top+1, strings.Join(screen, "\n"))
	}

	m = dragged(m, 12, top+1, 4, top) // corners either way round
	m, _ = mouseAt(m, 4, top, leftRelease)
	chars := len([]rune(strings.ReplaceAll(text, "\n", "")))
	if got, want := footer(m), fmt.Sprintf("Copied %d characters.", chars); !strings.Contains(got, want) {
		t.Errorf("footer = %q after copying %q, want %q", got, text, want)
	}
	m, _ = press(m, "down")
	if got := footer(m); strings.Contains(got, "Copied") {
		t.Errorf("footer = %q after the next key, want the legend back", got)
	}
}

// The box is drawn over the frozen screen without moving anything beside it,
// and a line's colours resume after the box.
func TestTheBoxLeavesEveryLineItsWidthAndColour(t *testing.T) {
	inColour(t)

	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	top := rowTop(m)
	before := strings.Split(drawn(m), "\n")

	after := strings.Split(drawn(dragged(m, 4, top, 30, top+2)), "\n")
	if len(after) != len(before) {
		t.Fatalf("the frozen screen has %d lines, want %d", len(after), len(before))
	}
	for i := range before {
		if a, b := ansi.Strip(after[i]), ansi.Strip(before[i]); a != b {
			t.Errorf("line %d reads %q with the box, want %q", i, a, b)
		}
	}
	line := after[top]
	start := strings.Index(line, "\x1b[0;7m")
	if start < 0 {
		t.Fatalf("line %d = %q, want the box in reverse video", top, line)
	}
	_, rest, _ := strings.Cut(line[start:], "\x1b[0m")
	if !strings.Contains(rest, "\x1b[") {
		t.Errorf("line %d after the box = %q, want its colours kept", top, rest)
	}
}

// A hand that shifts a cell during a click is still clicking: the button runs
// and nothing is copied.
func TestAClickThatMovesACellStillRuns(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	x, y := barCell(t, m)

	m = dragged(m, x, y, x+1, y)
	m, _ = mouseAt(m, x+1, y, leftRelease)
	if strings.Contains(footer(m), "Copied") {
		t.Errorf("footer = %q after a click, want nothing copied", footer(m))
	}
	if head := barLine(m); !strings.Contains(head, "Add a project") {
		t.Errorf("top line = %q after a click on the new button, want the new-project screen", head)
	}
}

// A pointer two cells from the press is dragging, along a line or across
// lines: the release copies the box, and the button under the press does not
// run. The cell the press stands on is in the box, so the box holds text
// either way.
func TestAMoveOfTwoCellsBeginsASelection(t *testing.T) {
	for name, by := range map[string]struct{ x, y int }{
		"along the line": {x: 2},
		"across lines":   {y: 2},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, c, projects := world(t, 2)
			m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
			x, y := barCell(t, m)

			m = dragged(m, x, y, x+by.x, y+by.y)
			m, cmd := mouseAt(m, x+by.x, y+by.y, leftRelease)
			if cmd == nil {
				t.Error("the release copied nothing")
			}
			if !strings.Contains(footer(m), "Copied") {
				t.Errorf("footer = %q after a drag of two cells, want the copy said", footer(m))
			}
			if head := barLine(m); strings.Contains(head, "Add a project") {
				t.Errorf("top line = %q after a drag from the new button, want the bar", head)
			}
		})
	}
}

// A release that went to another window, as after a double click opens one,
// leaves no press behind: the pointer coming back with no button held selects
// nothing.
func TestAPointerBackWithNoButtonSelectsNothing(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	top := rowTop(m)

	m, _ = mouseAt(m, 4, top, leftPress)
	m = motion(m, 30, top+2)
	if strings.Contains(m.View().Content, "\x1b[0;7m") {
		t.Error("the pointer moving with no button held drew a box")
	}
	m, _ = mouseAt(m, 30, top+2, leftMotion)
	if _, cmd := mouseAt(m, 30, top+2, leftRelease); cmd != nil {
		t.Error("a release with no press behind it copied")
	}
}

// A box over blank cells copies nothing: an empty copy would clear the
// clipboard.
func TestABlankBoxCopiesNothing(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	top := rowTop(m)

	m = dragged(m, 0, top, 1, top+3) // the margin
	m, cmd := mouseAt(m, 1, top+3, leftRelease)
	if cmd != nil {
		t.Error("a blank box was copied")
	}
	if strings.Contains(footer(m), "Copied") {
		t.Errorf("footer = %q, want nothing copied", footer(m))
	}
}

// Only the left button ends a drag: another button's release or a wheel
// during it leaves the selection standing.
func TestOtherButtonsLeaveADragStanding(t *testing.T) {
	// The box is the reverse video, so only the colours show it.
	inColour(t)

	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	top := rowTop(m)

	m = dragged(m, 4, top, 12, top+1)
	frozen := drawn(m)
	for _, msg := range []tea.MouseMsg{
		tea.MouseReleaseMsg{X: 12, Y: top + 1, Button: tea.MouseRight},
		tea.MouseWheelMsg{X: 12, Y: top + 1, Button: tea.MouseWheelDown},
	} {
		var cmd tea.Cmd
		m, cmd = update(m, msg)
		if cmd != nil || drawn(m) != frozen {
			t.Errorf("%v during a drag changed it", msg)
		}
	}
	if _, cmd := mouseAt(m, 12, top+1, leftRelease); cmd == nil {
		t.Error("the left release after them copied nothing")
	}
}

// A drag that begins on a button selects and runs nothing: a button runs on a
// release where it was pressed.
func TestADragFromAButtonRunsNothing(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	x, y := barCell(t, m)

	m = dragged(m, x, y, x+6, y)
	m, _ = mouseAt(m, x+6, y, leftRelease)
	if head := barLine(m); strings.Contains(head, "Add a project") {
		t.Errorf("top line = %q after a drag from the new button, want the bar", head)
	}
}

// Esc drops a selection mid-drag, and the release after it copies nothing.
func TestEscDropsTheSelection(t *testing.T) {
	// The box is the reverse video, so only the colours show it.
	inColour(t)

	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	top := rowTop(m)
	plain := drawn(m)

	m = dragged(m, 4, top, 12, top+1)
	m, _ = press(m, "esc")
	if drawn(m) != plain {
		t.Error("the box is still drawn after esc")
	}
	m, cmd := mouseAt(m, 12, top+1, leftRelease)
	if cmd != nil {
		t.Error("the release after esc copied")
	}
	if strings.Contains(footer(m), "Copied") {
		t.Errorf("footer = %q, want nothing copied", footer(m))
	}
}

// What an agent's mirror shows is the agent's text, and a copy keeps it as it
// is: a table's borders and a rule line too. Only the surface's own frame is
// left behind.
func TestACopyOfTheMirrorKeepsTheAgentsRulesAndBorders(t *testing.T) {
	table := "table\n┌───┬───┐\n│ a │ b │\n└───┴───┘\n──────────"
	m, _, _ := listedWorld(t, 160, 30, listed{project: "alpha", status: revier.StatusWorking, on: "one", screen: table})
	x, y := cellOf(t, m, "table")
	m = dragged(m, x, y, x+30, y+4)
	if got := m.Selected(); got != table {
		t.Errorf("copied %q, want the agent's text whole %q", got, table)
	}
}

// The line that says more is below a mirror scrolled up is the surface's, and
// no text of the agent: a copy leaves it out.
func TestACopyOfAScrolledMirrorLeavesItsMarkOut(t *testing.T) {
	m, _, _ := listedWorld(t, 160, 30, listed{project: "alpha", status: revier.StatusWorking, on: "one", screen: strings.Join(numbered("row", 80), "\n")})
	m = wheel(m, paneBorder(t, m)+4, tea.MouseWheelUp)
	x, y := cellOf(t, m, "row 74")
	m = dragged(m, x, y, x+30, y+2)
	if got := m.Selected(); got != "row 74\nrow 75" {
		t.Errorf("copied %q, want the agent's two lines alone", got)
	}
}

// A box whose edge falls inside a wide character takes the character whole, in
// what it highlights and in what it copies, and moves nothing beside it.
func TestABoxTakesAWideCharacterWhole(t *testing.T) {
	inColour(t)
	m, _, _ := listedSurface(t, 120, 36, listed{project: "alpha", status: revier.StatusWorking, on: "日本語 labels stay aligned \ue001"})
	x, y := paneCell(t, m, "日本語")
	before := strings.Split(ansi.Strip(drawn(m)), "\n")[y]
	for _, tc := range []struct {
		name     string
		from, to int
		want     string
	}{
		{"from the second cell", x + 1, x + 4, "日本語"},
		{"to the first cell", x + 7, x + 2, "本語 l"},
		{"within one character on another line", x + 3, x + 3, "本"},
		{"over an icon of the private use area", x + 24, x + 27, "ed \ue001"},
	} {
		fromY := y
		if tc.from == tc.to {
			fromY = y - 2
		}
		on := dragged(m, tc.from, fromY, tc.to, y)
		if got := ansi.Strip(strings.Split(drawn(on), "\n")[y]); got != before {
			t.Errorf("%s: line = %q under the box, want %q", tc.name, got, before)
		}
		copied := strings.Split(on.Selected(), "\n")
		if got := copied[len(copied)-1]; got != tc.want {
			t.Errorf("%s: copied %q, want %q", tc.name, got, tc.want)
		}
		_, box, _ := strings.Cut(strings.Split(drawn(on), "\n")[y], "\x1b[0;7m")
		if box, _, _ = strings.Cut(box, "\x1b[0m"); box != tc.want {
			t.Errorf("%s: highlighted %q, want what is copied, %q", tc.name, box, tc.want)
		}
	}
}

// The pane's border is the surface's and not text: a drag from it copies what one
// from the column after it does, and one from the list into the pane leaves it
// out of the middle of each line. The same holds beside the pane of a screen.
func TestACopyLeavesThePanesBorderOut(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 140, 40)
	shutdown := run(press(m, "alt+q"))
	for name, m := range map[string]tui.Model{"list": m, "shutdown": shutdown} {
		x, y := paneBorder(t, m), rowTop(m)
		right := dragged(m, x+1, y, x+40, y+3).Selected()
		if got := dragged(m, x, y, x+40, y+3).Selected(); got != right || strings.TrimSpace(got) == "" {
			t.Errorf("%s: copied %q from the border, want %q as from the column after it", name, got, right)
		}
		if got := dragged(m, 2, y, x+40, y+3).Selected(); strings.Contains(got, "│") {
			t.Errorf("%s: copied %q from the list into the pane, want no border", name, got)
		}
	}
}
