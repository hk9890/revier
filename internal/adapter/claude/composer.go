package claude

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/pkg/revier"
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
// Claude Code at once, such as "[Pasted text #1]", without its blanks.
var pastedMark = regexp.MustCompile(`\[Pastedtext#\d+[^\]]*\]`)

// shownTail is how many characters of the end of a typed text tell where it
// ends in the composer.
const shownTail = 24

// Shows compares the composer with text (revier.Composer). The composer breaks
// a line anywhere, so blanks do not count. Behind the mark of a paste, and in a
// composer that scrolls, stands the end of the text alone. A mark with nothing
// behind it can stand for a part of the text whose rest Claude Code has not read.
//
// With the colours, a hint is not text: not one in an empty composer that reads
// as the prompt does, nor one behind a command that names its arguments. Without
// them, what stands behind the text can be such a hint, so it is passed over.
func (p *Probe) Shows(screen, text string) (revier.TextShown, string) {
	lines, scrolled := composerLines(strings.Split(screen, "\n"))
	drawn := strings.Join(lines, "\n")
	coloured := strings.Contains(screen, "\x1b[")
	holds := drawn
	if coloured {
		holds = typedText(drawn)
	}
	holds = strings.TrimPrefix(noBlanks(ansi.Strip(holds)), "❯")
	input, all := holds, noBlanks(text)
	marks := pastedMark.FindAllStringIndex(holds, -1)
	if marks != nil {
		input, scrolled = holds[marks[len(marks)-1][1]:], true
	}
	switch {
	case input == "" && scrolled:
		return revier.TextHidden, holds
	case input == "":
		return revier.TextUnseen, holds
	case input == all, scrolled && strings.HasSuffix(all, input), !coloured && strings.HasPrefix(input, all):
		return revier.TextShownWhole, holds
	case strings.HasPrefix(all, input) && strings.HasSuffix(screen, drawn):
		// The screen ends in the composer.
		return revier.TextHidden, holds
	case strings.Contains(all, input):
		return revier.TextUnseen, holds
	}
	end := []rune(all)
	tail := string(end[max(0, len(end)-shownTail):])
	switch {
	case strings.HasSuffix(input, tail):
		// A character before it is drawn in another form than it was typed in.
		return revier.TextShownWhole, holds
	case coloured && (marks != nil || strings.Contains(input, tail)):
		return revier.TextMixed, holds
	}
	return revier.TextUnseen, holds
}

// noBlanks is s without its white space, and without what has no width of its
// own: an accent apart from its letter, a joiner, the selector of an emoji. A
// terminal hands those back in another form than they were typed in.
func noBlanks(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.In(r, unicode.M, unicode.Cf) {
			return -1
		}
		return r
	}, s)
}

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
		return lines[at[0]+1:], true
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
func typed(s string) bool { return strings.TrimFunc(typedText(s), unicode.IsSpace) != "" }

// typedText is the text s draws without its styles and its hints: what is dim,
// and the character under the cursor where dim text is beside it, which is the
// first of a hint.
func typedText(s string) string {
	var style uv.Style
	var state byte
	var dim bool
	var all, plain strings.Builder // with and without the characters under the cursor
	parser := ansi.NewParser()
	for len(s) > 0 {
		seq, width, n, next := ansi.DecodeSequence(s, state, parser)
		s, state = s[n:], next
		if width == 0 {
			if ansi.Cmd(parser.Command()).Final() == 'm' && strings.HasPrefix(seq, "\x1b[") {
				uv.ReadStyle(parser.Params(), &style)
			}
			if seq == "\n" {
				all.WriteString(seq)
				plain.WriteString(seq)
			}
			continue
		}
		switch {
		case style.Attrs&uv.AttrFaint != 0:
			dim = dim || strings.TrimFunc(seq, unicode.IsSpace) != ""
		case style.Attrs&uv.AttrReverse != 0:
			all.WriteString(seq)
		default:
			all.WriteString(seq)
			plain.WriteString(seq)
		}
	}
	if dim {
		return plain.String()
	}
	return all.String()
}
