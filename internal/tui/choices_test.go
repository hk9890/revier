package tui_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
)

// choiceScreens are the screens whose body is choices: how each is opened on a
// terminal of a size with the cursor on its first choice, a choice under that
// one, and what the screen no longer says once that choice is taken.
var choiceScreens = []struct {
	name   string
	open   func(t *testing.T, w, h int) tui.Model
	choice string
	gone   string
}{
	{"shutdown", func(t *testing.T, w, h int) tui.Model {
		return toFirstChoice(run(press(sessionWorld(t, w, h), "alt+q")))
	}, "Cancel", "Shut down project-01"},
	{"close", func(t *testing.T, w, h int) tui.Model {
		return toFirstChoice(run(press(sessionWorld(t, w, h), "delete")))
	}, "Cancel", "Close project-01"},
	{"pause", func(t *testing.T, w, h int) tui.Model {
		m, _ := pauseWorld(t)
		m, _ = press(resize(m, w, h), "alt+p")
		return m
	}, "Cancel", "Pause demo?"},
	{"restore", func(t *testing.T, w, h int) tui.Model {
		m, _ := press(sessionWorld(t, w, h), "alt+s")
		m, _ = press(m, "enter")
		return m
	}, "Cancel", "Restore work?"},
	{"start dialog", func(t *testing.T, w, h int) tui.Model {
		m, _, _, _ := shutDownWorld(t)
		return resize(m, w, h)
	}, "Start fresh", "Welcome back"},
}

// choiceCell is a cell of a choice in the list's column.
func choiceCell(t *testing.T, m tui.Model, choice string) (x, y int) {
	t.Helper()
	mr, _ := margins(m)
	for i, line := range lines(m) {
		list, _, _ := strings.Cut(line, "│")
		if strings.Trim(list, " ▌") == choice {
			return column(line, choice) + 1, mr + i
		}
	}
	t.Fatalf("no choice %q:\n%s", choice, screen(m))
	return 0, 0
}

// On each screen of choices a choice is a row like any other: the pointer lights
// it, a click puts the cursor on it, and the second click of a double click is
// Enter. A click right of the list, on the pane, does nothing.
func TestAChoiceTakesAClick(t *testing.T) {
	for _, size := range [][2]int{{140, 40}, {80, 24}, {60, 20}} {
		for _, tc := range choiceScreens {
			t.Run(fmt.Sprintf("%s %dx%d", tc.name, size[0], size[1]), func(t *testing.T) {
				m := tc.open(t, size[0], size[1])
				first := cursorOn(m)
				x, y := choiceCell(t, m, tc.choice)
				if size[0] == 140 {
					if out := clickAt(m, 100, y); cursorOn(out) != first {
						t.Errorf("cursor on %q after a click on the pane, want it left on %q", cursorOn(out), first)
					}
				}
				m = clickAt(m, x, y)
				if at := cursorOn(m); !strings.Contains(at, tc.choice) {
					t.Fatalf("cursor on %q after a click, want %q", at, tc.choice)
				}
				x, y = choiceCell(t, m, tc.choice)
				if m = clickAt(m, x, y); strings.Contains(screen(m), tc.gone) {
					t.Errorf("screen after a double click:\n%s\nwant %q gone", screen(m), tc.gone)
				}
			})
		}
	}
}

// The choice under the pointer is lit.
func TestAChoiceUnderThePointerIsLit(t *testing.T) {
	th := theme.Default()
	for _, tc := range choiceScreens {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.open(t, 140, 40)
			x, y := choiceCell(t, m, tc.choice)
			inColour(t)
			lit := th.OnHover(th.ProjectName).Render(tc.choice)
			if strings.Contains(drawn(m), lit) || !strings.Contains(drawn(motion(m, x, y)), lit) {
				t.Errorf("want %q lit under the pointer alone:\n%s", tc.choice, drawn(m))
			}
		})
	}
}

// Every part of a project's shutdown keeps its line as the cursor moves, so a
// double click lands on one choice: the part that ends no agent took the line
// that counts them away, and the second click fell on the row under it.
func TestTheChoicesOfAShutdownKeepTheirLines(t *testing.T) {
	for _, w := range []int{60, 80, 140} {
		m, rt := pauseWorld(t)
		rt.Add("notes:demo", "")
		m = toFirstChoice(run(press(resize(m, w, 40), "alt+q")))
		for _, choice := range []string{"Only its agents anyway", "Only targets with no agent", "Cancel"} {
			_, want := choiceCell(t, m, choice)
			m, _ = press(m, "down")
			if _, y := choiceCell(t, m, choice); y != want {
				t.Errorf("at %d columns %q moved from line %d to %d under the cursor", w, choice, want, y)
			}
		}
	}
}

// A terminal a few columns wide draws every part of a shutdown: the sentence of
// the part that ends no agent wraps to more lines there than the count of the
// others.
func TestAShutdownIsDrawnAtEveryWidth(t *testing.T) {
	_, _, c, projects := world(t, 2)
	wide := run(press(resize(refreshed(t, c, projects, emptyState(t)), 150, 30), "alt+q"))
	for w := 4; w <= 60; w++ {
		m := resize(wide, w, 30)
		for _, k := range []string{"down", "down", "down", "up", "up", "up"} {
			m, _ = press(m, k)
			_ = drawn(m)
		}
	}
}

// A click on the pause of a plan that asks no agent leaves the cursor on
// Cancel, as ↑ does, and the dim choice is not lit.
func TestAPauseThatAsksNothingTakesNoClick(t *testing.T) {
	m, rt := pauseWorld(t)
	rt.Retitle("1", "agent idle")
	m, _ = press(survey(m), "alt+p")
	x, y := choiceCell(t, m, "Pause demo")
	before := drawn(m)
	if drawn(motion(m, x, y)) != before {
		t.Error("the pointer lit a pause that asks nothing")
	}
	m = clickAt(clickAt(m, x, y), x, y)
	if at := cursorOn(m); !strings.Contains(at, "Cancel") || len(rt.Sent) != 0 {
		t.Errorf("cursor on %q, sent %+v; want Cancel and nothing sent", at, rt.Sent)
	}
}

// An agent that starts a turn between the two clicks of a double click takes the
// cursor to Cancel, and the second click only chooses: the person has not read
// the plan it would run.
func TestADoubleClickOverAPlanThatTurnedBusyRunsNothing(t *testing.T) {
	m, rt := pauseWorld(t, "agent idle")
	m = toFirstChoice(run(press(m, "alt+q")))
	x, y := choiceCell(t, m, "Shut down demo anyway")
	m = clickAt(m, x, y)
	rt.Retitle("2", "agent busy")
	m = survey(m)
	m, cmd := clickCell(m, x, y)
	if cmd != nil || len(rt.Closed) != 0 || !strings.Contains(cursorOn(m), "Shut down demo") {
		t.Errorf("closed %v, cursor on %q; want nothing closed and the choice taken", rt.Closed, cursorOn(m))
	}
}

// The line that says more is below hides a choice on a short terminal: a click
// there chooses nothing the person cannot see.
func TestTheMoreLineOverAChoiceTakesNoClick(t *testing.T) {
	m, _ := pauseWorld(t)
	for h := 8; h <= 12; h++ {
		m = toFirstChoice(run(press(resize(m, 80, h), "alt+q")))
		for i, line := range lines(m) {
			if !strings.Contains(line, "↓ more") {
				continue
			}
			mr, _ := margins(m)
			if at := cursorOn(clickAt(m, 6, mr+i)); at != cursorOn(m) {
				t.Errorf("height %d: cursor on %q after a click on the mark, want it left on %q", h, at, cursorOn(m))
			}
		}
		m, _ = press(m, "esc")
	}
}

// The choice that Enter runs is in view: a clicked one stays so on a terminal made
// shorter, and where the reader scrolled it away the first Enter shows it and runs
// nothing.
func TestEnterRunsNoChoiceOutOfView(t *testing.T) {
	shown := func(m tui.Model) bool { return strings.Contains(screen(m), "▌") }
	for _, tc := range choiceScreens {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.open(t, 80, 20)
			last := tc.choice
			if tc.name == "start dialog" {
				last = "Not now"
			}
			x, y := choiceCell(t, m, last)
			m = clickAt(m, x, y)
			for h := 19; h >= 7; h-- {
				if m = resize(m, 80, h); !shown(m) || !strings.Contains(cursorOn(m), last) {
					t.Fatalf("at 80x%d the clicked choice is out of view:\n%s", h, screen(m))
				}
			}

			m = resize(tc.open(t, 80, 8), 80, 8)
			for range 4 {
				m, _ = press(m, "pgdown")
			}
			if shown(m) {
				return // every line of the screen is a choice's
			}
			m, cmd := press(m, "enter")
			if cmd != nil || !shown(m) {
				t.Errorf("Enter on a choice out of view ran something, or left it out of view:\n%s", screen(m))
			}
		})
	}
}

// A key that moves the cursor shows the lines over the choices again where they
// fit: the count of the agents that a shutdown ends stands there.
func TestAMoveOnAShortConfirmShowsTheLinesOverTheChoices(t *testing.T) {
	m, _ := pauseWorld(t)
	m = run(press(resize(m, 80, 10), "alt+q"))
	for _, k := range []string{"up", "up", "up"} {
		m, _ = press(m, k)
	}
	if s := screen(m); !strings.Contains(s, "1 working") || !strings.Contains(cursorOn(m), "Shut down demo") {
		t.Errorf("screen:\n%s\nwant the count over the first choice", s)
	}
}
