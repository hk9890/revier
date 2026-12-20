//go:build integration

package claude_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/adapter/claude"
)

// screen is what `kitten @ get-text --ansi` of kitty 0.51.1 printed of Claude
// Code 2.1.353 in one state of its composer.
func screen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "composer-2.1.353", name+".ansi"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A hint Claude Code draws in an empty composer is no draft, and neither is a
// sent prompt above it; a single character under the cursor is one.
func TestHoldsDraftOnARecordedScreen(t *testing.T) {
	for name, want := range map[string]bool{
		"empty":               false,
		"empty-unfocused":     false,
		"empty-under-history": false,
		"hint":                false,
		"hint-unfocused":      false,
		"typed":               true,
		"cursor-on-first":     true,
		"one-character":       true,
		"two-lines":           true,
		"slash-command":       true,
		"shell-mode":          true,
		"draft-while-working": true,
		// A panel of few lines: the draft scrolls in the composer, or the
		// composer runs past the end of the screen.
		"scrolled":                  true,
		"scrolled-cursor-on-first":  true,
		"scrolled-cursor-in-middle": true,
		"cut-off":                   true,
		"cut-off-scrolled":          true,
		"empty-small-panel":         false,
		"menu-small-panel":          false,
		"scrolled-named":            true,
		"cut-off-scrolled-named":    true,
		"history-search":            true,
		"empty-with-help":           false,
	} {
		t.Run(name, func(t *testing.T) {
			if got := (&claude.Probe{}).HoldsDraft(screen(t, name)); got != want {
				t.Errorf("HoldsDraft = %v, want %v", got, want)
			}
		})
	}
}

// A prompt revier typed stands in the composer as it is, over more than one
// line, or as the mark of a paste where it is long. Neither needs the colours,
// which hc's screen does not have. An empty composer, a hint in it, and a sent
// prompt above it show no text.
func TestShowsOnARecordedScreen(t *testing.T) {
	const line = "paste is a line that asks for a short answer about the state of things here. "
	prompt := strings.Repeat(line, 3)[:186] + " end"
	for _, tc := range []struct {
		screen, text string
		want         bool
	}{
		{"prompt-typed", prompt, true},
		{"prompt-typed", "another prompt of more than one or two words", false},
		{"prompt-typed", "paste", true},
		{"prompt-pasted", strings.Repeat(line, 12), true},
		{"scrolled", prompt, true},
		{"empty", prompt, false},
		{"empty", "y", false},
		{"hint", "up", false},
		{"empty-under-history", prompt, false},
	} {
		for name, s := range map[string]string{"colours": screen(t, tc.screen), "no colours": ansi.Strip(screen(t, tc.screen))} {
			if got := (&claude.Probe{}).Shows(s, tc.text); got != tc.want {
				t.Errorf("%s, %s: Shows(%.20q) = %v, want %v", tc.screen, name, tc.text, got, tc.want)
			}
		}
	}
}

// Where the screen does not tell, there is no draft: hc reads the screen
// without its colours, where a hint reads as typed text, and a panel can show
// no composer at all.
func TestHoldsDraftWhereTheScreenDoesNotTell(t *testing.T) {
	typed := screen(t, "typed")
	for name, s := range map[string]string{
		"nothing":            "",
		"no colours":         ansi.Strip(typed),
		"no rules":           strings.ReplaceAll(typed, "─", ""),
		"another prompt":     strings.ReplaceAll(typed, "❯", ">"),
		"rules side by side": "\x1b[m────\n\x1b[m────\n",
	} {
		if (&claude.Probe{}).HoldsDraft(s) {
			t.Errorf("%s: HoldsDraft = true, want false", name)
		}
	}
}

// What stands under the composer is no part of it, whatever it looks like: a
// status line of the user's can start as a composer, or as a rule.
func TestHoldsDraftPastAStatusLineUnderTheComposer(t *testing.T) {
	for _, line := range []string{"❯ main", "\x1b[2m❯ main\x1b[m", "! main", "── main ──"} {
		for name, want := range map[string]bool{"empty": false, "typed": true, "two-lines": true, "scrolled": true} {
			s := strings.TrimRight(screen(t, name), "\n") + "\n" + line + "\n"
			if got := (&claude.Probe{}).HoldsDraft(s); got != want {
				t.Errorf("%s over %q: HoldsDraft = %v, want %v", name, line, got, want)
			}
		}
	}
}

// A line of a draft that looks like a rule does not end the composer: typed
// lines are indented.
func TestHoldsDraftOfADraftWithARuleInIt(t *testing.T) {
	s := strings.Replace(screen(t, "two-lines"), "  second", "  ──────", 1)
	if !(&claude.Probe{}).HoldsDraft(s) {
		t.Error("HoldsDraft = false, want true")
	}
}
