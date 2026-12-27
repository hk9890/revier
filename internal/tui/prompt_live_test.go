//go:build live

// Layer L4 for the clipboard a ctrl+v reads: real scripts in the place of the
// tools.
package tui_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/tui"
)

// pasted is the screen m after a ctrl+v read the clipboard.
func pasted(t *testing.T, m tui.Model) tui.Model {
	t.Helper()
	m, read := send(m, tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if read == nil {
		t.Fatal("ctrl+v reads no clipboard")
	}
	return run(m, read)
}

// A tool that never answers, as wl-paste does where GNOME gives its window no
// focus, is ended with what it started, and the footer says what to press.
func TestAClipboardThatDoesNotAnswerIsGivenUp(t *testing.T) {
	m := newScreen(t, 1, 120)
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	pids := filepath.Join(t.TempDir(), "pids")
	testenv.Tool(t, "wl-paste", "PATH=/usr/bin:/bin\nsleep 600 &\necho $$ $! > '"+pids+"'\nwait")

	if f := strings.TrimSpace(footer(pasted(t, m))); f != "paste: the clipboard did not answer; ctrl+shift+v pastes" {
		t.Errorf("footer = %q, want the clipboard's silence and the terminal's key", f)
	}
	// A machine too slow to start the script has nothing to end.
	started, _ := os.ReadFile(pids)
	for _, word := range strings.Fields(string(started)) {
		pid, err := strconv.Atoi(word)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
		testenv.Eventually(t, "the end of the tool", func() bool {
			stat, err := os.ReadFile("/proc/" + word + "/stat")
			return err != nil || strings.Contains(string(stat), ") Z")
		})
	}
}
