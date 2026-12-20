package claude

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// HoldsDraft finds text in Claude Code's composer, as 2.1.353 draws it
// (revier.Composer). The composer lies between the last two rules of the
// screen; the upper one can carry the session's name. Help and a status line
// of the user's stand under them, and any text can be in those. Its first line starts
// with "❯", or with "!" in shell mode, where Claude Code runs the next text as
// a command: the user typed that "!", so it counts as text. A sent prompt in
// the history starts with "❯" too, and lies above both rules.
//
// A draft too long for the panel scrolls in the composer, and the rule it
// scrolled past says how many lines it hides, such as "─── ↑ 3 more ───". The
// first line shown then need not have the "❯". Only a draft is that long, so
// such a rule alone tells there is one. In a panel of few lines the composer
// runs past the end of the screen, and its lower rule with it: it is then what
// follows the last rule.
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

// pastedMark is what the composer shows in place of a long text that reached
// Claude Code at once, such as "[Pasted text #1]".
const pastedMark = "[Pastedtext#"

// shownTail is how many characters of the end of a typed text tell that the
// composer shows it. A long text scrolls, and the cursor stands at its end.
const shownTail = 24

// Shows finds the end of text, or the mark of a paste, in the composer. A
// shorter text is the start of what the composer holds, so that a hint it draws
// while it is empty does not pass for one. A composer that scrolls holds text,
// and it held none before. The composer breaks a line anywhere, so blanks do
// not count.
func (p *Probe) Shows(screen, text string) bool {
	lines, scrolled := composerLines(strings.Split(screen, "\n"))
	input := strings.TrimPrefix(noBlanks(ansi.Strip(strings.Join(lines, "\n"))), "❯")
	if scrolled || strings.Contains(input, pastedMark) {
		return true
	}
	all := []rune(noBlanks(text))
	if len(all) <= shownTail {
		return strings.HasPrefix(input, string(all))
	}
	return strings.Contains(input, string(all[len(all)-shownTail:]))
}

// noBlanks is s without its white space.
func noBlanks(s string) string { return strings.Join(strings.Fields(s), "") }

// scrolledRule is a rule of a composer whose draft is longer than it shows.
// The session's name can follow.
var scrolledRule = regexp.MustCompile(`^─+ [↑↓] \d+ more ─`)

// composerLines is the lines of the composer, from the one with its "❯" or
// "!" on, none where the screen shows no composer. scrolled says that a rule
// of it hides a part of the draft. A rule starts in the first column, and a
// line of typed text that looks like one is indented.
func composerLines(lines []string) (composer []string, scrolled bool) {
	// Each rule of the screen, the last first, by its line and its text.
	var at []int
	var rules []string
	for i := len(lines) - 1; i >= 0; i-- {
		if rule := strings.TrimRight(ansi.Strip(lines[i]), " "); strings.HasPrefix(rule, "──") {
			at, rules = append(at, i), append(rules, rule)
		}
	}
	// The lower rule carries no name, so a line under the composer that only
	// looks like a rule is passed over.
	lower := slices.IndexFunc(rules, func(r string) bool { return strings.Trim(r, "─") == "" || scrolledRule.MatchString(r) })
	if lower < 0 {
		lower = len(rules)
	}
	if upper := lower + 1; upper < len(rules) {
		if inside := lines[at[upper]+1 : at[lower]]; startsComposer(inside) || scrolledRule.MatchString(rules[upper]) {
			return inside, scrolledRule.MatchString(rules[upper]) || scrolledRule.MatchString(rules[lower])
		}
	}
	if len(rules) == 0 {
		return nil, false
	}
	if scrolledRule.MatchString(rules[0]) {
		return nil, true
	}
	if rest := lines[at[0]+1:]; startsComposer(rest) {
		return rest, false
	}
	return nil, false
}

// startsComposer reports whether the lines start as a composer that is not
// scrolled does.
func startsComposer(lines []string) bool {
	if len(lines) == 0 {
		return false
	}
	first := plainLine(lines[0])
	return strings.HasPrefix(first, "❯") || strings.HasPrefix(first, "!")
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
