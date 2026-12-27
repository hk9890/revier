package tui_test

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// manyTags is a project with more rows than a short terminal has lines.
func manyTags(t *testing.T, more ...string) tui.Model {
	t.Helper()
	var tags strings.Builder
	for i := range 12 {
		fmt.Fprintf(&tags, "tag%02d = \"v\"\n", i)
	}
	m, _, _ := projectSurface(t, demoProject+"\n[tags]\n"+tags.String()+strings.Join(more, ""), hosttest.NewRuntime("rt"))
	return m
}

// A text that goes on under the screen's last line says so there, until it is
// scrolled to its end: one that ends mid-sentence reads as one that ends there.
func TestATextThatGoesOnSaysSo(t *testing.T) {
	_, _, c, projects := world(t, 1)
	long := refreshed(t, c, projects, emptyState(t))
	for name, open := range map[string]func() tui.Model{
		"help":    func() tui.Model { m, _ := press(long, "alt+h"); return m },
		"config":  func() tui.Model { m, _ := taggedWorld(t, ""); m, _ = press(m, "alt+c"); return m },
		"project": func() tui.Model { m, _ := press(manyTags(t), "alt+e"); return m },
	} {
		for _, size := range [][2]int{{80, 24}, {60, 14}, {40, 12}} {
			m := resize(open(), size[0], size[1])
			if !saysMore(m) {
				t.Errorf("%s at %v does not say that it goes on:\n%s", name, size, screen(m))
			}
			if m, _ = press(m, "end"); saysMore(m) {
				t.Errorf("%s at %v says more at its end:\n%s", name, size, screen(m))
			}
		}
		if m := resize(open(), 140, 300); saysMore(m) {
			t.Errorf("%s says more on a terminal that shows all of it:\n%s", name, screen(m))
		}
	}
}

// The mark that says more is below stands over no row the cursor is on: each
// press of down from the first row, and of up from the last, shows the row it
// went to, on a short terminal as on a tall one.
func TestTheCursorsRowIsInViewOverTheMark(t *testing.T) {
	for name, open := range map[string]func() tui.Model{
		"config":  func() tui.Model { m, _ := taggedWorld(t, ""); m, _ = press(m, "alt+c"); return m },
		"project": func() tui.Model { m, _ := press(manyTags(t), "alt+e"); return m },
	} {
		// The tall terminal shows every row, so one walk over it says where
		// each press goes at every height: to the last row, and once past it.
		tall := resize(open(), 80, 60)
		if saysMore(tall) {
			t.Fatalf("%s at 80x60 does not show every row:\n%s", name, screen(tall))
		}
		want := map[string][]string{}
		for _, key := range []string{"down", "up"} {
			want[key] = []string{cursorOn(tall)}
			for last := ""; last != cursorOn(tall); {
				last = cursorOn(tall)
				tall, _ = press(tall, key)
				want[key] = append(want[key], cursorOn(tall))
			}
		}
		for _, h := range []int{6, 7, 8, 9, 12, 24} {
			short := resize(open(), 80, h)
			for _, key := range []string{"down", "up"} {
				got := []string{cursorOn(short)}
				for range len(want[key]) - 1 {
					short, _ = press(short, key)
					got = append(got, cursorOn(short))
				}
				for i, line := range want[key] {
					if got[i] != line {
						t.Errorf("%s at 80x%d, press %d of %s: the cursor's line is %q, want %q", name, h, i, key, got[i], line)
						break
					}
				}
				if key == "down" && saysMore(short) {
					t.Errorf("%s at 80x%d says more with its last row in view:\n%s", name, h, screen(short))
				}
			}
		}
	}
}

// Each page of a text shows the lines that follow the ones before it: the line
// the mark stands over is on the next page, down to the end and back up.
func TestAPageLeavesNoLineOut(t *testing.T) {
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 80, 24)
	m, _ = press(m, "alt+h")
	tall := lines(resize(m, 80, 300))
	for _, key := range []string{"pgdown", "pgup"} {
		seen := map[string]bool{}
		for range 30 {
			for _, line := range lines(m) {
				seen[line] = true
			}
			m, _ = press(m, key)
		}
		for _, line := range tall[:len(tall)-1] {
			if !seen[line] {
				t.Errorf("%s never shows %q", key, line)
			}
		}
	}
}

// A page of the cursor on a settings screen shows each row on the way, also with
// vars under the last row.
func TestAPageOfTheCursorLeavesNoRowOut(t *testing.T) {
	m, _ := press(manyTags(t, "\n[vars]\na = \"1\"\nb = \"2\"\nc = \"3\"\nd = \"4\"\n"), "alt+e")
	m = resize(m, 80, 14)
	for _, key := range []string{"pgdown", "pgup"} {
		seen := ""
		for range 10 {
			seen += screen(m)
			m, _ = press(m, key)
		}
		for i := range 12 {
			if tag := fmt.Sprintf("tag%02d", i); !strings.Contains(seen, tag) {
				t.Errorf("%s never shows %s", key, tag)
			}
		}
	}
}

// A tag typed keeps its row in view with its suggestion under it, over the
// mark, on a terminal as short as three lines of the project screen.
func TestATagTypedIsInViewOverTheMark(t *testing.T) {
	for _, h := range []int{7, 8, 12} {
		m, _ := press(manyTags(t), "alt+e")
		m = resize(m, 80, h)
		for range 40 {
			if strings.Contains(cursorOn(m), "tag03") {
				break
			}
			m, _ = press(m, "down")
		}
		if m, _ = press(m, "enter"); !strings.Contains(cursorOn(m), "tag03") {
			t.Errorf("at 80x%d the tag typed is not in view:\n%s", h, screen(m))
		}
	}
}

// No row leads to the vars under the project screen's last row: down on that row
// scrolls to them, and up brings the cursor's row back.
func TestDownOnTheLastRowReadsTheVarsUnderIt(t *testing.T) {
	m, _ := press(manyTags(t, "\n[vars]\nport = \"8080\"\nstage = \"dev\"\n"), "alt+e")
	m = resize(m, 80, 14)
	m, _ = press(m, "end")
	if !saysMore(m) || !strings.Contains(cursorOn(m), "add a tag") {
		t.Fatalf("the last row is not over the mark:\n%s", screen(m))
	}
	for range 4 {
		m, _ = press(m, "down")
	}
	if s := screen(m); saysMore(m) || !strings.Contains(s, "8080") || !strings.Contains(s, "stage") {
		t.Errorf("down does not read on to the vars:\n%s", s)
	}
	if m, _ = press(m, "up"); !strings.Contains(cursorOn(m), "tag11") {
		t.Errorf("up leaves the cursor's row out of view:\n%s", screen(m))
	}
}

// A click on the last row leaves it under the pointer, so the second click of a
// double click opens it.
func TestADoubleClickOpensTheRowOverTheVars(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject+"\n[vars]\na = \"1\"\nb = \"2\"\nc = \"3\"\nd = \"4\"\ne = \"5\"\nf = \"6\"\n", hosttest.NewRuntime("rt"))
	m, _ = press(m, "alt+e")
	_, row := cellOf(t, resize(m, 80, 200), "add a tag")
	m = resize(m, 80, row+4) // the row, a line, the mark and the footer
	x, y := cellOf(t, m, "add a tag")
	m = clickAt(clickAt(m, x, y), x, y)
	if !strings.Contains(footer(m), "enter save") {
		t.Errorf("the double click did not open the row:\n%s", screen(m))
	}
}

// The reason why the filter typed does not parse is in view under its row on a
// short terminal: the section's heading gives way to it.
func TestTheFiltersProblemIsInViewOverTheMark(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m, _ = press(resize(m, 80, 8), "alt+c")
	m, _ = press(configOn(t, m, "Filter"), "enter")
	m = typeInto(m, "type=work and")
	if s := screen(m); !strings.Contains(cursorOn(m), "type=work and") || !strings.Contains(s, "at 1") {
		t.Errorf("the row and its problem are not both in view:\n%s", s)
	}
}

// The mark that says more is below stands over a row of the pane which nobody
// sees: on a terminal with no split, as beside the list, the pointer hits
// nothing there, wherever the wheel left the pane.
func TestTheMarkOfThePaneInTheListsPlaceHitsNothing(t *testing.T) {
	inColour(t)
	marks := 0
	for h := 8; h <= 23; h++ {
		m, _, _ := listedSurface(t, 80, h,
			listed{project: "work", status: revier.StatusWorking, on: longActivity},
			listed{project: "work", status: revier.StatusWorking, on: longActivity},
			listed{project: "work", status: revier.StatusWorking, on: longActivity})
		m, _ = press(m, "alt+t")
		for notch := range 8 {
			y := len(lines(m)) - 2
			if strings.Contains(lines(m)[y], "↓ more") {
				marks++
				m = motion(m, 5, y+1) // off the row the wheel turned over
				if lit := motion(m, 5, y); drawn(lit) != drawn(m) {
					t.Errorf("80x%d, %d notches down: the pointer on the mark lights a row:\n%s", h, notch, screen(lit))
				}
				once, first := clickCell(m, 5, y)
				twice, second := clickCell(once, 5, y)
				if first != nil || second != nil || screen(twice) != screen(m) {
					t.Errorf("80x%d, %d notches down: a click on the mark acts:\n%s\nwant it as before:\n%s", h, notch, screen(twice), screen(m))
				}
			}
			m = wheel(m, 5, tea.MouseWheelDown)
		}
	}
	if marks == 0 {
		t.Error("no pane says that it goes on")
	}
}
