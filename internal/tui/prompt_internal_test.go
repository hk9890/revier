package tui

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/theme"
)

// A focused empty field shows its placeholder in the room its text and cursor
// take, and cuts it where the same field unfocused cuts it: focusing the query
// must not shorten what it says.
func TestAFocusedPlaceholderIsCutWhereAnUnfocusedOneIs(t *testing.T) {
	in := newPrompt(theme.Default(), projectPlaceholder)
	in.Focus()
	for _, width := range []int{4, 10, 14, 30} {
		in.SetWidth(width)
		room := lipgloss.Width(promptMark) + width + 1
		got := ansi.Strip(inputView(in))
		if want := ellipsis(promptMark+projectPlaceholder, room); strings.TrimRight(got, " ") != want {
			t.Errorf("width %d: %q, want %q", width, got, want)
		}
		if w := lipgloss.Width(got); w != room {
			t.Errorf("width %d: %q is %d cells, want %d", width, got, w, room)
		}
	}
}

// A field with no width shows its placeholder whole, however short.
func TestAPlaceholderInAFieldWithNoWidthIsWhole(t *testing.T) {
	for _, placeholder := range []string{"a", "ab", "abc", projectPlaceholder} {
		in := newPrompt(theme.Default(), placeholder)
		in.Focus()
		if got, want := ansi.Strip(inputView(in)), promptMark+placeholder; got != want {
			t.Errorf("placeholder %q: %q, want %q", placeholder, got, want)
		}
	}
}

// The footer says why the clipboard was not read in the words of the tool that
// read it.
func TestAClipboardToolsOwnWordsAreSaid(t *testing.T) {
	for stderr, want := range map[string]string{
		"Error: Can't open display: :9\nmore\n": "Error: Can't open display: :9",
		"\x1b[0m\n":                             "the clipboard holds no text",
		"":                                      "the clipboard holds no text",
	} {
		if got := clipboardFault(&exec.ExitError{Stderr: []byte(stderr)}); got.Error() != want {
			t.Errorf("clipboardFault(%q) = %q, want %q", stderr, got, want)
		}
	}
	if err := errors.New("no tool"); clipboardFault(err) != err {
		t.Error("a fault of no tool is not said as it is")
	}
}

// The bytes of an image, which a tool can print too, are no text to paste.
func TestTheClipboardsBytesAreNoText(t *testing.T) {
	for _, read := range []string{"", "\n", "\x89PNG\r\n", "a\x00b", "caf\xe9"} {
		if text, err := clipboardText(read); err == nil || text != "" {
			t.Errorf("clipboardText(%q) = %q, %v, want it refused", read, text, err)
		}
	}
	if text, err := clipboardText("~/dev/ü\n"); err != nil || text != "~/dev/ü\n" {
		t.Errorf("clipboardText = %q, %v, want the text", text, err)
	}
}
