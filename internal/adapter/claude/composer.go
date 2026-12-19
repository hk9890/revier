package claude

import (
	"regexp"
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
// A draft too long for the panel scrolls in the composer, and the rule it
// scrolled past says how many lines it hides, such as "─── ↑ 3 more ───". The
// first line shown then need not have the "❯". Only a draft is that long, so
// such a rule alone tells there is one. In a panel of few lines the composer
// runs past the end of the screen, and its lower rule with it.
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
	lines, scrolled := composerLines(strings.Split(screen, "\n"))
	if scrolled {
		return true
	}
	if len(lines) == 0 {
		return false
	}
	if strings.HasPrefix(plainLine(lines[0]), "!") {
		return true
	}
	return typed(strings.Replace(strings.Join(lines, "\n"), "❯", "", 1))
}

// scrolledRule is a rule of a composer whose draft is longer than it shows.
var scrolledRule = regexp.MustCompile(`^─+ [↑↓] \d+ more ─+$`)

// composerLines is the lines of the composer, from the one with its "❯" or
// "!" on, none where the screen shows no composer. scrolled says that a rule
// of it hides a part of the draft. A rule starts in the first column, and a
// line of typed text that looks like one is indented.
func composerLines(lines []string) (composer []string, scrolled bool) {
	end := len(lines)
	for i := len(lines) - 1; i >= 0; i-- {
		rule := strings.TrimRight(ansi.Strip(lines[i]), " ")
		if !strings.HasPrefix(rule, "──") {
			continue
		}
		if scrolledRule.MatchString(rule) {
			return nil, true
		}
		if inside := lines[i+1 : end]; len(inside) > 0 {
			if first := plainLine(inside[0]); strings.HasPrefix(first, "❯") || strings.HasPrefix(first, "!") {
				return inside, false
			}
		}
		// The last rule with no composer under it is its lower one.
		if end < len(lines) || strings.Trim(rule, "─") != "" {
			return nil, false
		}
		end = i
	}
	return nil, false
}

// plainLine is the line's text, without its styles and the blanks around it.
func plainLine(line string) string { return strings.TrimSpace(ansi.Strip(line)) }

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
