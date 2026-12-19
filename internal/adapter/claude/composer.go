package claude

import (
	"strings"
	"unicode"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// HoldsDraft finds text in Claude Code's composer, as 2.1.353 draws it
// (revier.Composer). The composer lies between the last two rules of the
// screen; the upper one can carry the session's name. Its first line starts
// with "❯", or with "!" in shell mode, where Claude Code runs the next text as
// a command: the user typed that "!", so it counts as text. A sent prompt in
// the history starts with "❯" too, and lies above both rules.
//
// Claude Code also draws hints in an empty composer, such as "Press up to
// edit queued messages". A hint is dim, but for its first character under the
// cursor, which is inverse. The cursor over typed text is inverse as well, so
// an inverse character is typed text only where no dim text follows it. A
// screen with no escape sequence cannot tell the two apart.
func (p *Probe) HoldsDraft(screen string) bool {
	if !strings.Contains(screen, "\x1b[") {
		return false
	}
	lines := composerLines(strings.Split(screen, "\n"))
	if len(lines) == 0 {
		return false
	}
	first := strings.TrimSpace(ansi.Strip(lines[0]))
	if strings.HasPrefix(first, "!") {
		return true
	}
	if !strings.HasPrefix(first, "❯") {
		return false
	}
	return typed(strings.Replace(strings.Join(lines, "\n"), "❯", "", 1))
}

// composerLines is the lines between the last two rules, none where the
// screen has no two. A rule starts in the first column, and a line of typed
// text that looks like one is indented.
func composerLines(lines []string) []string {
	bottom := -1
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimRight(ansi.Strip(lines[i]), " ")
		switch {
		case !strings.HasPrefix(line, "──"):
		case bottom >= 0:
			return lines[i+1 : bottom]
		case strings.Trim(line, "─") == "":
			bottom = i
		}
	}
	return nil
}

// typed reports whether s draws a character that is neither dim nor under the
// cursor, or one under the cursor with no dim text beside it.
func typed(s string) bool {
	var style uv.Style
	var state byte
	var dim, cursor bool
	parser := ansi.NewParser()
	for len(s) > 0 {
		seq, width, n, next := ansi.DecodeSequence(s, state, parser)
		s, state = s[n:], next
		if width == 0 {
			if ansi.Cmd(parser.Command()).Final() == 'm' && strings.HasPrefix(seq, "\x1b[") {
				uv.ReadStyle(parser.Params(), &style)
			}
			continue
		}
		switch {
		case strings.TrimFunc(seq, unicode.IsSpace) == "":
		case style.Attrs&uv.AttrFaint != 0:
			dim = true
		case style.Attrs&uv.AttrReverse != 0:
			cursor = true
		default:
			return true
		}
	}
	return cursor && !dim
}
