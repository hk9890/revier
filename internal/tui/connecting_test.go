package tui_test

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
)

// The page while a machine is connected to is a screen as every other: the
// machine at the top, the key to go back on the last line, and no line wider
// than the terminal.
func TestTheConnectingPageNamesTheMachineAndTheKeyBack(t *testing.T) {
	long := "workstation-in-the-office-of-the-platform-team.internal.example.com"
	for _, size := range []struct{ w, h int }{{50, 14}, {80, 24}, {140, 40}} {
		for _, machine := range []string{"workstation", long} {
			page := tui.Connecting(theme.Default(), machine, size.w, size.h)
			l := strings.Split(ansi.Strip(page), "\n")
			if len(l) != size.h {
				t.Errorf("%dx%d: %d lines", size.w, size.h, len(l))
				continue
			}
			margin := 0
			if size.w >= 100 {
				margin = 1
			}
			if !strings.Contains(l[margin], "workstation") || !strings.Contains(strings.Join(l, "\n"), "connecting…") || !strings.Contains(l[size.h-1-margin], "esc back") {
				t.Errorf("%dx%d: page =\n%s\nwant the machine, connecting… and esc back", size.w, size.h, strings.Join(l, "\n"))
			}
			if w := lipgloss.Width(page); w > size.w {
				t.Errorf("%dx%d: the page is %d wide", size.w, size.h, w)
			}
		}
	}
}
