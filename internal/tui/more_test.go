package tui_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/tui"
)

// manyTags is a project with more rows than a short terminal has lines.
func manyTags(t *testing.T) tui.Model {
	t.Helper()
	var tags strings.Builder
	for i := range 12 {
		fmt.Fprintf(&tags, "tag%02d = \"v\"\n", i)
	}
	m, _, _ := projectSurface(t, demoProject+"\n[tags]\n"+tags.String(), hosttest.NewRuntime("rt"))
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
		walk := func(m tui.Model, key string) (tui.Model, []string) {
			out := []string{cursorOn(m)}
			for range 60 {
				m, _ = press(m, key)
				out = append(out, cursorOn(m))
			}
			return m, out
		}
		for _, h := range []int{6, 7, 8, 9, 12, 24} {
			tall, short := resize(open(), 80, 200), resize(open(), 80, h)
			for _, key := range []string{"down", "up"} {
				var want, got []string
				tall, want = walk(tall, key)
				short, got = walk(short, key)
				for i := range want {
					if got[i] != want[i] {
						t.Errorf("%s at 80x%d, press %d of %s: the cursor's line is %q, want %q", name, h, i, key, got[i], want[i])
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

// A page of the cursor on a settings screen shows each row on the way.
func TestAPageOfTheCursorLeavesNoRowOut(t *testing.T) {
	m, _ := press(manyTags(t), "alt+e")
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

// The vars under the project screen's last row, which no row leads to, are in
// view with the cursor on it, so the screen says more only of what is reached.
func TestTheLastRowShowsTheVarsUnderIt(t *testing.T) {
	m, _, _ := projectSurface(t, demoProject+"\n[vars]\nport = \"8080\"\nstage = \"dev\"\n", hosttest.NewRuntime("rt"))
	m, _ = press(resize(m, 80, 14), "alt+e")
	m, _ = press(m, "end")
	if s := screen(m); saysMore(m) || !strings.Contains(s, "8080") || !strings.Contains(s, "stage") || !strings.Contains(cursorOn(m), "add a tag") {
		t.Errorf("the vars are not in view with the last row:\n%s", s)
	}
}
