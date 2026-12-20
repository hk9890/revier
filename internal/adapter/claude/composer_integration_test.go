//go:build integration

package claude_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/adapter/claude"
	"github.com/hk9890/revier/pkg/revier"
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

// A prompt revier typed stands in the composer whole, over more than one line,
// or behind the mark of a paste where it is long. A part of it, and what stands
// there without it, is no reason for the Enter: an empty composer, a hint that
// reads as the prompt does, a sent prompt above it, or the user's own words
// behind it. hc's screen has no colours, so there a hint and the user's words
// cannot be told from the prompt.
func TestShowsOnARecordedScreen(t *testing.T) {
	const line = "paste is a line that asks for a short answer about the state of things here. "
	prompt := strings.Repeat(line, 3)[:186] + " end"
	long := strings.Repeat(line, 12)
	typed, pasted := screen(t, "prompt-typed"), screen(t, "prompt-pasted")
	for _, tc := range []struct {
		name, screen, text string
		coloured, plain    revier.TextShown
	}{
		{"whole", typed, prompt, revier.TextShownWhole, revier.TextShownWhole},
		{"another prompt", typed, "another prompt of more than one or two words", revier.TextUnseen, revier.TextUnseen},
		{"more to come", typed, prompt + " and the rest of it", revier.TextUnseen, revier.TextUnseen},
		{"more to come of one that repeats", typed, strings.Repeat(prompt+" ", 3), revier.TextUnseen, revier.TextUnseen},
		{"the user's words behind it", typed, prompt[:100], revier.TextMixed, revier.TextShownWhole},
		{"a mark alone", pasted, long, revier.TextHidden, revier.TextHidden},
		{"a mark and the end", strings.Replace(pasted, "#1]", "#1]the state of things here.", 1), long, revier.TextShownWhole, revier.TextShownWhole},
		{"a mark and the user's words", strings.Replace(pasted, "#1]", "#1] wait do not", 1), long, revier.TextMixed, revier.TextUnseen},
		{"characters of no width", strings.Replace(typed, "paste is", "1\ufe0f\u20e3 pru\u0308fe is", 1), "1\ufe0f\u20e3 pru\u0308fe" + prompt[5:], revier.TextShownWhole, revier.TextShownWhole},
		{"no width at its end", strings.Replace(typed, " end", " 2\ufe0f\u20e3 end", 1), strings.Replace(prompt, " end", " 2\ufe0f\u20e3 end", 1), revier.TextShownWhole, revier.TextShownWhole},
		{"an accent drawn in one with its letter", strings.Replace(typed, "paste is", "pr\u00fcfe is", 1), "pru\u0308fe" + prompt[5:], revier.TextShownWhole, revier.TextShownWhole},
		{"a mark and a part", strings.Replace(pasted, "#1]", "#1]asks for a short", 1), long, revier.TextUnseen, revier.TextUnseen},
		{"empty", screen(t, "empty"), prompt, revier.TextUnseen, revier.TextUnseen},
		{"empty, one letter", screen(t, "empty"), "y", revier.TextUnseen, revier.TextUnseen},
		{"the same as a hint", screen(t, "hint"), "Press up to edit queued messages", revier.TextUnseen, revier.TextShownWhole},
		{"under a history", screen(t, "empty-under-history"), prompt, revier.TextUnseen, revier.TextUnseen},
		{"another text that scrolls", screen(t, "scrolled"), prompt, revier.TextUnseen, revier.TextUnseen},
		{"another text in a small panel", screen(t, "cut-off-scrolled"), prompt, revier.TextUnseen, revier.TextUnseen},
		{"no composer", "", prompt, revier.TextUnseen, revier.TextUnseen},
	} {
		for colours, s := range map[bool]string{true: tc.screen, false: ansi.Strip(tc.screen)} {
			want := tc.plain
			if colours {
				want = tc.coloured
			}
			if got, holds := (&claude.Probe{}).Shows(s, tc.text); got != want {
				t.Errorf("%s, colours %v: Shows = %v of %q, want %v", tc.name, colours, got, holds, want)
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
