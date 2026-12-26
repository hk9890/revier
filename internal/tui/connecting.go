package tui

import (
	"strings"

	"charm.land/bubbles/v2/key"

	"github.com/hk9890/revier/internal/theme"
)

// Connecting is the page between Enter on a machine and that machine's own
// surface, on a terminal of width by height cells, with the chrome every screen
// has. No model draws it: the terminal is given to the way to the machine by
// then.
func Connecting(th theme.Theme, machine string, width, height int) string {
	mr, mc := marginsOf(width, height)
	w, h := max(width-2*mc, 1), max(height-2*mr, 1)
	foot := newHelp(th)
	foot.SetWidth(w - 1)
	lines := []string{
		withVersion(th, " "+remoteName(th, machine), w),
		" " + th.Border.Render(strings.Repeat("─", w-1)),
		" " + th.Meta.Render("connecting…"),
	}
	lines = append(lines[:min(len(lines), h-1)], make([]string, max(h-1-len(lines), 0))...)
	lines = append(lines, " "+foot.ShortHelpView([]key.Binding{helpKey("esc", "back")}))
	return th.Frame.Margin(mr, mc).Width(w).Render(strings.Join(lines, "\n"))
}
