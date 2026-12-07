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

var (
	fencedCode = regexp.MustCompile("(?s)```.*?```")
	inlineCode = regexp.MustCompile("`[^`\n]*`")
)

// BareNumber is a record number written outside the decisions/NNNN form, at
// its 1-based line of the text.
type BareNumber struct {
	Line   int
	Number string
}

// BareRecordNumbers finds each record number in text, such as a commit
// message or a PR body, that is not written as decisions/NNNN. Code in
// backticks is left out: a wrong form quoted there is no number. A number
// above highest, the highest record there is, names no record: a file mode
// such as 0700 is one.
func BareRecordNumbers(text string, highest int) []BareNumber {
	text = fencedCode.ReplaceAllStringFunc(text, keepNewlines)
	text = inlineCode.ReplaceAllString(text, "")
	var found []BareNumber
	for i, line := range strings.Split(text, "\n") {
		for _, m := range recordNumber.FindAllStringSubmatch(line, -1) {
			if n, _ := strconv.Atoi(m[0]); m[1] == "" && n <= highest {
				found = append(found, BareNumber{Line: i + 1, Number: m[0]})
			}
		}
	}
	return found
}

// keepNewlines blanks a fenced block but keeps its line count, so the lines
// after it keep their numbers.
func keepNewlines(block string) string {
	return strings.Repeat("\n", strings.Count(block, "\n"))
}
