package doccheck

import (
	"regexp"
	"strconv"
	"strings"
)

// A record number is four digits with a leading zero. The optional prefix
// lets one match tell a citation in the required form from a bare number,
// since Go's regexp has no lookbehind.
var recordNumber = regexp.MustCompile(`(decisions/)?\b0\d{3}\b`)

var inlineCode = regexp.MustCompile("`[^`\n]*`")

// BareNumber is a record number written outside the decisions/NNNN form, at
// its 1-based line of the text.
type BareNumber struct {
	Line   int
	Number string
}

// BareRecordNumbers finds each record number in text, such as a commit
// message or a PR body, that is not written as decisions/NNNN. Code in
// backticks is left out: a wrong form quoted there is no number. A fence
// opens and closes only at the start of a line, as Markdown reads it, so a
// ``` inside a sentence hides nothing. A number above highest, the highest
// record there has been, names no record: a file mode such as 0700 is one.
func BareRecordNumbers(text string, highest int) []BareNumber {
	var found []BareNumber
	inFence := false
	for i, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, " "), "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		line = inlineCode.ReplaceAllString(line, "")
		for _, m := range recordNumber.FindAllStringSubmatchIndex(line, -1) {
			number := line[m[1]-4 : m[1]]
			n, _ := strconv.Atoi(number)
			// A digit run after a '.' is a fraction or a version part.
			afterDot := m[0] > 0 && line[m[0]-1] == '.'
			if m[2] < 0 && !afterDot && n <= highest {
				found = append(found, BareNumber{Line: i + 1, Number: number})
			}
		}
	}
	return found
}
