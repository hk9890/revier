//go:build live

// Layer L4 for the tool that reads the clipboard: real scripts in its place,
// with no limit on how long they take to start.
package tui

import (
	"errors"
	"testing"

	"github.com/hk9890/revier/internal/testenv"
)

// The clipboard is read with wl-paste on Wayland, else with xclip, else with
// xsel, each with the arguments that print the clipboard, and with none there
// is no answer.
func TestTheClipboardIsReadWithTheToolThatIsHere(t *testing.T) {
	for _, tc := range []struct {
		wayland string
		tools   []string
		want    string
		err     error
	}{
		{"wayland-0", []string{"wl-paste", "xclip", "xsel"}, "wl-paste --no-newline\n", nil},
		{"", []string{"wl-paste", "xclip", "xsel"}, "xclip -out -selection clipboard\n", nil},
		{"wayland-0", []string{"xclip", "xsel"}, "xclip -out -selection clipboard\n", nil},
		{"", []string{"xsel"}, "xsel --output --clipboard\n", nil},
		{"", []string{"wl-paste"}, "", errNoClipboardTool},
	} {
		testenv.NoTools(t)
		t.Setenv("WAYLAND_DISPLAY", tc.wayland)
		for _, tool := range tc.tools {
			testenv.Tool(t, tool, "echo "+tool+` "$*"`)
		}
		if got, err := clipboard(t.Context()); got != tc.want || !errors.Is(err, tc.err) {
			t.Errorf("WAYLAND_DISPLAY=%q with %v: clipboard = %q, %v; want %q, %v", tc.wayland, tc.tools, got, err, tc.want, tc.err)
		}
	}
}

// A tool that fails says why in its own words.
func TestAClipboardToolThatFailsSaysWhy(t *testing.T) {
	testenv.NoTools(t)
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	testenv.Tool(t, "wl-paste", "echo 'Nothing is copied' >&2; exit 1")
	if got, err := clipboard(t.Context()); got != "" || err == nil || err.Error() != "Nothing is copied" {
		t.Errorf("clipboard = %q, %v; want the tool's own words", got, err)
	}
}
