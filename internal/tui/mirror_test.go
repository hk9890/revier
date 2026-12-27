package tui_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// Under its head the pane shows what the agent's panel shows, and follows it.
func TestThePaneMirrorsTheAgentsPanel(t *testing.T) {
	m, rt, _ := listedWorld(t, 160, 30,
		listed{project: "alpha", status: revier.StatusWorking, on: "one", screen: "first screen\nsecond line\n\n\n"},
		listed{project: "alpha", status: revier.StatusWorking, on: "two", screen: "the other panel"})
	body := pane(m)
	if !strings.Contains(body, "first screen") || !strings.Contains(body, "second line") || strings.Contains(body, "the other panel") {
		t.Fatalf("pane does not mirror the panel of the agent under the cursor:\n%s", body)
	}
	rt.Screens["1"] = "the screen moved on"
	m = m.Mirrored()
	if body := pane(m); !strings.Contains(body, "the screen moved on") || strings.Contains(body, "first screen") {
		t.Errorf("pane does not follow the panel:\n%s", body)
	}
	m, _ = press(m, "down")
	m = m.Mirrored()
	if body := pane(m); !strings.Contains(body, "the other panel") {
		t.Errorf("pane does not mirror the agent the cursor moved to:\n%s", body)
	}
}

// An agent that comes under the cursor is drawn with its own screen pending,
// and not over the screen of the agent the cursor left.
func TestTheScreenOfTheAgentTheCursorLeftIsNotShownUnderTheNext(t *testing.T) {
	m, _, _ := listedWorld(t, 160, 30,
		listed{project: "alpha", status: revier.StatusWorking, on: "one", screen: "first screen"},
		listed{project: "alpha", status: revier.StatusWorking, on: "two", screen: "the other panel"})
	m, _ = press(m, "down")
	body := pane(m)
	if !strings.Contains(body, "Agent    two") || strings.Contains(body, "first screen") || !strings.Contains(body, "reading…") {
		t.Errorf("pane shows another agent's screen under this one's head:\n%s", body)
	}
}

// A mirror that comes back into view holds a screen read before it left: it
// is read again at once, and not a tick later.
func TestTheMirrorIsReadAgainWhenItComesBackIntoView(t *testing.T) {
	m, _, _ := listedWorld(t, 160, 30,
		listed{project: "alpha", status: revier.StatusWorking, on: "one", screen: "first screen"})
	m, _ = press(m, "alt+h")
	m = m.MirrorTicked()
	asked := m.MirrorAsked()
	m, _ = press(m, "esc")
	if got := m.MirrorAsked(); got != asked+1 {
		t.Errorf("reads asked for = %d after the screen over the mirror left, want %d", got, asked+1)
	}
}

// A raise reads no panel before its survey answers, a wheel over the mirror
// included: the survey from before the hide still lists a panel that closed
// while the popup was hidden.
func TestTheRaiseReadsThePanelOnceItsSurveyAnswers(t *testing.T) {
	m, _, _ := listedWorld(t, 160, 30,
		listed{project: "alpha", status: revier.StatusWorking, on: "one", screen: "first screen"})
	asked := m.MirrorAsked()
	m = m.Raised()
	next, _ := m.Update(tea.MouseWheelMsg{X: paneBorder(t, m) + 4, Y: 12, Button: tea.MouseWheelUp})
	m = next.(tui.Model)
	if got := m.MirrorAsked(); got != asked {
		t.Errorf("reads asked for = %d after the raise and a wheel, want %d: none before its survey", got, asked)
	}
	m = survey(m)
	if got := m.MirrorAsked(); got != asked+1 {
		t.Errorf("reads asked for = %d after the raise's survey, want %d", got, asked+1)
	}
}

// The agent list's pane with no row left for the terminal reads it no more, and
// reads it again once it has one.
func TestTheAgentPaneWithNoRowForTheMirrorReadsNothing(t *testing.T) {
	m, _, _ := listedWorld(t, 160, 30,
		listed{project: "alpha", status: revier.StatusWorking, on: "one", screen: "first screen"})
	m = resize(m, 160, 14)
	if body := pane(m); strings.Contains(body, "Screen") {
		t.Fatalf("the pane has a row for the mirror:\n%s", body)
	}
	asked := m.MirrorAsked()
	m = m.MirrorTicked().MirrorTicked()
	if got := m.MirrorAsked(); got != asked {
		t.Errorf("reads asked for = %d with no row for the mirror, want %d", got, asked)
	}
	m = resize(m, 160, 30)
	if got := m.MirrorAsked(); got != asked+1 {
		t.Errorf("reads asked for = %d once the mirror has its rows back, want %d", got, asked+1)
	}
}

// A wheel up over a screen with nothing above the pane has no line to hold: the
// mirror goes on to follow the end.
func TestAWheelWithNothingAboveThePaneLeavesTheMirrorFollowing(t *testing.T) {
	m, rt, _ := listedWorld(t, 160, 30,
		listed{project: "alpha", status: revier.StatusWorking, on: "one", screen: "only line"})
	m = wheel(m, paneBorder(t, m)+4, tea.MouseWheelUp)
	if body := pane(m); strings.Contains(body, "↓ more") || !strings.Contains(body, "only line") {
		t.Errorf("pane marks more under a screen it shows whole:\n%s", body)
	}
	rt.Screens["1"] = strings.Join(numbered("row", 80), "\n")
	m = m.Mirrored()
	if body := pane(m); !strings.Contains(body, "row 79") {
		t.Errorf("pane does not follow the end of the screen:\n%s", body)
	}
}

// A screen longer than the pane shows its end; the wheel scrolls up over it, and
// stays on the lines it shows as more are written under them.
func TestTheWheelScrollsTheMirrorOverTheScreen(t *testing.T) {
	screen := numbered("row", 90)
	m, rt, _ := listedWorld(t, 160, 30,
		listed{project: "alpha", status: revier.StatusWorking, on: "one", screen: strings.Join(screen[:80], "\n")})
	if body := pane(m); !strings.Contains(body, "row 79") || strings.Contains(body, "row 10") {
		t.Fatalf("pane does not show the end of the screen:\n%s", body)
	}
	m = wheel(m, paneBorder(t, m)+4, tea.MouseWheelUp)
	scrolled := func(when string) {
		t.Helper()
		if body := pane(m); strings.Contains(body, "row 76") || !strings.HasSuffix(body, "row 75\n↓ more") {
			t.Errorf("pane is not scrolled up by a notch, with more marked in its last line, %s:\n%s", when, body)
		}
	}
	scrolled("at the wheel")
	rt.Screens["1"] = strings.Join(screen, "\n")
	m = m.Mirrored()
	scrolled("once more is written")

	for range 5 {
		m = wheel(m, paneBorder(t, m)+4, tea.MouseWheelDown)
	}
	if body := pane(m); strings.Contains(body, "↓ more") || !strings.HasSuffix(body, "row 88\nrow 89") {
		t.Errorf("pane scrolled back to the end does not show it whole:\n%s", body)
	}
}

// A panel whose first read fails leaves the mirror a note, and the head stands.
func TestAPanelThatCannotBeReadLeavesANote(t *testing.T) {
	m, rt, _ := listedSurface(t, 160, 30, listed{project: "alpha", status: revier.StatusIdle, on: "one"})
	rt.ScreenErr = errors.New("hc timed out")
	m = switched(m).Said().Mirrored()
	body := pane(m)
	if !strings.Contains(body, "could not be read") || !strings.Contains(body, "Agent    one") {
		t.Errorf("pane = %q, want the head and a note in the mirror's place", body)
	}
}

// A read that crosses its panel's close is no failure: the mirror logs no
// WARN for it, and one INFO line however often it is read, which still
// shows a panel that stays unmatched.
func TestAReadOfAPanelThatClosedIsLoggedOnceAsInfo(t *testing.T) {
	m, rt, _ := listedWorld(t, 160, 30,
		listed{project: "alpha", status: revier.StatusIdle, on: "one", screen: "never shown"})
	rt.ScreenErr = fmt.Errorf("%w: no matching window", revier.ErrPanelGone)
	logged := testenv.CaptureLog(t)

	m, _ = press(m, "down")
	m = switched(switched(m)).Mirrored()
	_ = m.Mirrored()
	if strings.Contains(logged.String(), `"msg":"mirror"`) || strings.Count(logged.String(), `"msg":"mirror: panel gone"`) != 1 {
		t.Errorf("log = %s, want one mirror: panel gone line and no mirror WARN", logged.String())
	}
}

// The mirror draws text alone: whatever escape or control character a screen
// carries is dropped, and a line too long continues on the next.
func TestScreenLinesKeepTextAndNothingElse(t *testing.T) {
	got := tui.ScreenLines("\x1b[31mabcdef\x1b[39m\n"+
		"\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\ \x1b[2Jcleared\x1b[>4;2m\r\n"+
		"a\tb\n\n\n", 5)
	want := []string{"abcde", "f", "link", "clear", "ed", "a", "b"}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q\nwant    %q", got, want)
	}
}

// A character is as wide as the terminal draws it with what joins it: an
// emoji and its variation selector take two cells together, and the line is
// cut for two.
func TestScreenLinesMeasureACharacterWithWhatJoinsIt(t *testing.T) {
	got := tui.ScreenLines("⚠️ab", 3)
	want := []string{"⚠️a", "b"}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// A row too long breaks at a space, never inside a word that fits a line, and
// continues under its first word: past its indent and past the mark of a
// list item.
func TestScreenLinesBreakAtAWordUnderTheFirstWord(t *testing.T) {
	got := tui.ScreenLines("  - a wrong value type refuses\n"+
		"● Item one is done\n"+
		"12. the twelfth step\n"+
		"plain text runs on", 16)
	want := []string{
		"  - a wrong",
		"    value type",
		"    refuses",
		"● Item one is",
		"  done",
		"12. the twelfth",
		"    step",
		"plain text runs",
		"on",
	}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q\nwant    %q", got, want)
	}
}

// A word wider than the line is cut, and the spaces a row ends in start no
// line of their own.
func TestScreenLinesCutOnlyAWordWiderThanTheLine(t *testing.T) {
	got := tui.ScreenLines("abcdefghij end      ", 4)
	want := []string{"abcd", "efgh", "ij", "end"}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
	// An indent that would leave no room for a wide character is dropped.
	got = tui.ScreenLines(" 中中", 2)
	want = []string{"中", "中"}
	if !slices.Equal(got, want) {
		t.Errorf("narrow lines = %q, want %q", got, want)
	}
}

// A word a harness centred past the line's end shows on a line of its own,
// with no line of its indent above it.
func TestScreenLinesDropAnIndentWiderThanTheLine(t *testing.T) {
	got := tui.ScreenLines(strings.Repeat(" ", 20)+"1234 tokens", 16)
	want := []string{"1234 tokens"}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// A box wider than the line stays a box: the spaces in front of its right border
// give way as its rules do, so the border keeps the column of the corners.
func TestScreenLinesShortenABox(t *testing.T) {
	box := func(w int, text ...string) string {
		out := "┌" + strings.Repeat("─", w-2) + "┐\n"
		for _, l := range text {
			out += "│ " + l + strings.Repeat(" ", w-3-len(l)) + "│\n"
		}
		return out + "└" + strings.Repeat("─", w-2) + "┘"
	}
	text := []string{"box row one", "", "run a command?"}
	if got := tui.ScreenLines(box(40, text...), 20); !slices.Equal(got, strings.Split(box(20, text...), "\n")) {
		t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), box(20, text...))
	}
	if got := tui.ScreenLines(box(20, text...), 20); !slices.Equal(got, strings.Split(box(20, text...), "\n")) {
		t.Errorf("a box that fits =\n%s\nwant it as it is", strings.Join(got, "\n"))
	}
}

// A box keeps its form behind an indent, with blank columns after it, and with
// another box in it.
func TestScreenLinesShortenABoxInItsPlace(t *testing.T) {
	got := tui.ScreenLines("  ┌────────────────────────┐    \n"+
		"  │ hello                  │    \n"+
		"  └────────────────────────┘    \n"+
		"┌────────────────────────────┐\n"+
		"│ ┌────────────────────────┐ │\n"+
		"│ │ hello                  │ │\n"+
		"│ └────────────────────────┘ │\n"+
		"└────────────────────────────┘", 20)
	want := []string{
		"  ┌────────────────┐",
		"  │ hello          │",
		"  └────────────────┘",
		"┌──────────────────┐",
		"│ ┌──────────────┐ │",
		"│ │ hello        │ │",
		"│ └──────────────┘ │",
		"└──────────────────┘",
	}
	if !slices.Equal(got, want) {
		t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The columns of a box stand: each row gives way in the last one, whose rule and
// whose blank rows have the room.
func TestScreenLinesKeepTheColumnsOfABox(t *testing.T) {
	got := tui.ScreenLines("│ left            │ right        │\n"+
		"│                 │              │\n"+
		"│ ~/dev           │              │", 28)
	want := []string{
		"│ left            │ right  │",
		"│                 │        │",
		"│ ~/dev           │        │",
	}
	if !slices.Equal(got, want) {
		t.Errorf("lines =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The text of a box is never cut: a row whose text leaves no space in front of
// the border continues on the next line, as any row does.
func TestScreenLinesKeepTheTextOfABox(t *testing.T) {
	got := tui.ScreenLines("│ a text as wide as the box is │\n"+
		"│ fourteen cells  │\n"+
		"┃ seventeen cells   ┃\n"+
		"║ seventeen cells  ║", 18)
	want := []string{
		"│ a text as wide",
		"  as the box is │",
		"│ fourteen cells │",
		"┃ seventeen cells",
		"  ┃",
		"║ seventeen cells",
		"  ║",
	}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q\nwant    %q", got, want)
	}
}

// A rule wider than the line is shortened to fit, with the label it carries,
// and is never continued on a second line.
func TestScreenLinesShortenARule(t *testing.T) {
	got := tui.ScreenLines(strings.Repeat("─", 30)+"\n"+
		strings.Repeat("─", 20)+" ultracode ─", 16)
	want := []string{
		strings.Repeat("─", 16),
		strings.Repeat("─", 4) + " ultracode ─",
	}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q\nwant    %q", got, want)
	}
}
