package claude

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/hk9890/revier/pkg/revier"
)

// pastedMark is what the composer shows in place of a long text that reached
// Claude Code at once, such as "[Pasted text #1]", without its blanks.
var pastedMark = regexp.MustCompile(`\[Pastedtext#\d+[^\]]*\]`)

// shownTail is how many characters of the end of a typed text tell where it
// ends in the composer.
const shownTail = 24

// Shows compares the composer with text (revier.Composer), as Claude Code
// 2.1.353 draws it. The composer lies between the last two rules of the screen;
// the upper one can carry the session's name. Help and a status line of the
// user's stand under them, and any text can be in those. Its first line starts
// with "❯", or with "!" in shell mode. A sent prompt in the history starts with
// "❯" too, and lies above both rules.
//
// The composer breaks a line anywhere, so blanks do not count. Behind the mark
// of a paste, and in a composer that scrolls, stands the end of the text alone.
// A mark with nothing behind it can stand for a part of the text whose rest
// Claude Code has not read.
//
// What stands behind the text is passed over. Claude Code draws hints in the
// composer, such as the arguments of a command, and tells them from typed text by
// their colour alone, which the screen does not say.
func (p *Probe) Shows(screen, text string) (revier.TextShown, string) {
	lines, scrolled := composerLines(strings.Split(screen, "\n"))
	drawn := strings.Join(lines, "\n")
	holds := strings.TrimPrefix(noBlanks(drawn), "❯")
	input, all := holds, noBlanks(text)
	if marks := pastedMark.FindAllStringIndex(holds, -1); marks != nil {
		input, scrolled = holds[marks[len(marks)-1][1]:], true
	}
	switch {
	case input == "" && scrolled:
		return revier.TextHidden, holds
	case input == "":
		return revier.TextUnseen, holds
	case scrolled && strings.HasSuffix(all, input), strings.HasPrefix(input, all):
		return revier.TextShownWhole, holds
	case strings.HasPrefix(all, input) && strings.HasSuffix(screen, drawn):
		// The screen ends in the composer.
		return revier.TextHidden, holds
	case strings.Contains(all, input):
		return revier.TextUnseen, holds
	}
	end := []rune(all)
	if strings.HasSuffix(input, string(end[max(0, len(end)-shownTail):])) {
		// A character before it is drawn in another form than it was typed in.
		return revier.TextShownWhole, holds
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

// scrolledRule is a rule of a composer whose text is longer than it shows, such
// as "─── ↑ 3 more ───". The session's name can follow.
var scrolledRule = regexp.MustCompile(`^─+ [↑↓] \d+ more ─`)

// composerLines is the lines of the composer, from the one with its "❯" or
// "!" on, none where the screen shows no composer. scrolled says that a rule
// of it hides a part of the text: the first line shown then need not have the
// "❯". A rule starts in the first column, and a line of typed text that looks
// like one is indented. In a panel of few lines the composer runs past the end of
// the screen, and its lower rule with it: it is then what follows the last rule.
func composerLines(lines []string) (composer []string, scrolled bool) {
	// Each rule of the screen, the last first, by its line and its text.
	var at []int
	var rules []string
	for i := len(lines) - 1; i >= 0; i-- {
		if rule := strings.TrimRight(lines[i], " "); strings.HasPrefix(rule, "──") {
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
	first := strings.TrimSpace(lines[0])
	return strings.HasPrefix(first, "❯") || strings.HasPrefix(first, "!")
}
