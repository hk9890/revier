package tui

import (
	"regexp"
	"strings"
)

// code is a code span. The patterns for bold and links match it too, as their
// first group, since what stands in one is not a mark.
const code = "``.+?``|`[^`]+`"

var (
	thematicBreak = regexp.MustCompile(`^(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$`)
	blockMark     = regexp.MustCompile(`^(?:(?:#{1,6}|>|[-*+])(?:\s+|$))+(?:\[[ xX]\](?:\s+|$))?`)
	fence         = regexp.MustCompile("^(?:```+|~~~+)[^`]*$")
	codeSpan      = regexp.MustCompile("``(.+?)``|`([^`]+)`")

	// A bold opener stands after a space or an opening bracket or quote, and
	// the text inside starts and ends with no space, so a power, a glob, a
	// pointer and a keyword argument keep their asterisks.
	boldSpan = regexp.MustCompile("(" + code + `)|(^|[\s(\["'])\*\*(` + boldEdge + "(?:" + boldInner + "*" + boldEdge + `)?)\*\*`)
	// A link's bracket stands after no word character: an index before a call
	// is no link.
	linkSpan = regexp.MustCompile("(" + code + `)|(^|\W)!?\[((?:` + code + "|[^\\[\\]`])+)" + `\]\((?:[^()\s]|\([^()\s]*\))+(?:\s+"[^"]*")?\)`)
)

const (
	boldEdge  = "(?:" + code + "|[^\\s`*])"
	boldInner = "(?:" + code + "|[^`*]|\\*[^`*])"
)

// openingLine is the first line of a Markdown message that says something, as a
// title shows it. A line of a code block is shown as it is written.
func openingLine(message string) string {
	inBlock := false
	for _, line := range strings.Split(message, "\n") {
		line = strings.TrimSpace(line)
		if thematicBreak.MatchString(line) && !inBlock {
			continue
		}
		if fence.MatchString(blockMark.ReplaceAllString(line, "")) {
			inBlock = !inBlock
			continue
		}
		if !inBlock {
			line = unmarked(line)
		}
		if line != "" {
			return line
		}
	}
	return ""
}

// unmarked is a line of Markdown without its heading, quote and list marks,
// and with the text of its bold, its links and its code. Emphasis by a single
// asterisk or an underscore stays: each is part of a name or a glob more often.
func unmarked(line string) string {
	line = blockMark.ReplaceAllString(line, "")
	line = boldSpan.ReplaceAllString(line, "$1$2$3")
	line = linkSpan.ReplaceAllString(line, "$1$2$3")
	return strings.TrimSpace(codeSpan.ReplaceAllString(line, "$1$2"))
}
