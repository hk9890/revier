package tui

import (
	"regexp"
	"strings"
)

var (
	blockMark = regexp.MustCompile(`^(?:(?:#{1,6}|>|[-*+])\s+)+(?:\[[ xX]\]\s+)?`)
	fenceLine = regexp.MustCompile("^```[^`]*$")
	codeSpan  = regexp.MustCompile("`([^`]+)`")
	// Each also matches a code span, as its first group: what stands in one is
	// not a mark.
	boldSpan = regexp.MustCompile("(`[^`]+`)|\\*\\*((?:`[^`]+`|[^*`])+)\\*\\*")
	linkSpan = regexp.MustCompile("(`[^`]+`)|\\[((?:`[^`]+`|[^\\[\\]`])+)\\]\\([^()\\s]+\\)")
)

// unmarked is a line of Markdown as a title shows it: without its heading,
// quote and list marks, and with the text of its bold, its links and its code.
// A code fence is nothing but a mark. An underscore stays: it is part of a
// name more often than it is emphasis.
func unmarked(line string) string {
	line = strings.TrimSpace(line)
	if fenceLine.MatchString(line) {
		return ""
	}
	line = blockMark.ReplaceAllString(line, "")
	line = boldSpan.ReplaceAllString(line, "$1$2")
	line = linkSpan.ReplaceAllString(line, "$1$2")
	return strings.TrimSpace(codeSpan.ReplaceAllString(line, "$1"))
}
