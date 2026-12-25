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
// Code 2.1.353 in one state of its composer, as hc reads it: without its
// styles.
func screen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "composer-2.1.353", name+".ansi"))
	if err != nil {
		t.Fatal(err)
	}
	return ansi.Strip(string(b))
}

// A prompt revier typed stands in the composer whole, over more than one line,
// or behind the mark of a paste where it is long. A part of it, and what stands
// there without it, is no reason for the Enter: an empty composer or a sent
// prompt above it. Without its colour a hint cannot be told from the prompt, nor
// the user's own words behind it.
func TestShowsOnARecordedScreen(t *testing.T) {
	const line = "paste is a line that asks for a short answer about the state of things here. "
	prompt := strings.Repeat(line, 3)[:186] + " end"
	long := strings.Repeat(line, 12)
	typed, pasted := screen(t, "prompt-typed"), screen(t, "prompt-pasted")
	for _, tc := range []struct {
		name, screen, text string
		want               revier.TextShown
	}{
		{"whole", typed, prompt, revier.TextShownWhole},
		{"another prompt", typed, "another prompt of more than one or two words", revier.TextUnseen},
		{"more to come", typed, prompt + " and the rest of it", revier.TextUnseen},
		{"more to come of one that repeats", typed, strings.Repeat(prompt+" ", 3), revier.TextUnseen},
		{"the user's words behind it", typed, prompt[:100], revier.TextShownWhole},
		{"a mark alone", pasted, long, revier.TextHidden},
		{"a mark and the end", strings.Replace(pasted, "#1]", "#1]the state of things here.", 1), long, revier.TextShownWhole},
		{"a mark and the user's words", strings.Replace(pasted, "#1]", "#1] wait do not", 1), long, revier.TextUnseen},
		{"characters of no width", strings.Replace(typed, "paste is", "1\ufe0f\u20e3 pru\u0308fe is", 1), "1\ufe0f\u20e3 pru\u0308fe" + prompt[5:], revier.TextShownWhole},
		{"no width at its end", strings.Replace(typed, " end", " 2\ufe0f\u20e3 end", 1), strings.Replace(prompt, " end", " 2\ufe0f\u20e3 end", 1), revier.TextShownWhole},
		{"an accent drawn in one with its letter", strings.Replace(typed, "paste is", "pr\u00fcfe is", 1), "pru\u0308fe" + prompt[5:], revier.TextShownWhole},
		{"a mark and a part", strings.Replace(pasted, "#1]", "#1]asks for a short", 1), long, revier.TextUnseen},
		{"empty", screen(t, "empty"), prompt, revier.TextUnseen},
		{"empty, one letter", screen(t, "empty"), "y", revier.TextUnseen},
		{"the same as a hint", screen(t, "hint"), "Press up to edit queued messages", revier.TextShownWhole},
		{"under a history", screen(t, "empty-under-history"), prompt, revier.TextUnseen},
		{"another text that scrolls", screen(t, "scrolled"), prompt, revier.TextUnseen},
		{"another text in a small panel", screen(t, "cut-off-scrolled"), prompt, revier.TextUnseen},
		{"no composer", "", prompt, revier.TextUnseen},
	} {
		if got, holds := (&claude.Probe{}).Shows(tc.screen, tc.text); got != tc.want {
			t.Errorf("%s: Shows = %v of %q, want %v", tc.name, got, holds, tc.want)
		}
	}
}

// What stands under the composer is no part of it, whatever it looks like: a
// status line of the user's can start as a composer, or as a rule.
func TestShowsPastAStatusLineUnderTheComposer(t *testing.T) {
	for _, line := range []string{"❯ main", "! main", "── main ──"} {
		for name, want := range map[string]revier.TextShown{"empty": revier.TextUnseen, "two-lines": revier.TextShownWhole} {
			s := strings.TrimRight(screen(t, name), "\n") + "\n" + line + "\n"
			if got, holds := (&claude.Probe{}).Shows(s, "first second"); got != want {
				t.Errorf("%s over %q: Shows = %v of %q, want %v", name, line, got, holds, want)
			}
		}
	}
}

// A line of the text that looks like a rule does not end the composer: typed
// lines are indented.
func TestShowsATextWithARuleInIt(t *testing.T) {
	s := strings.Replace(screen(t, "two-lines"), "  second", "  ──────", 1)
	if got, holds := (&claude.Probe{}).Shows(s, "first ──────"); got != revier.TextShownWhole {
		t.Errorf("Shows = %v of %q, want the text whole", got, holds)
	}
}
