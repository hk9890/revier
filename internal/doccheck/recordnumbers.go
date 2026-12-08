package doccheck

import (
	"regexp"
	"strings"
)

// A record number is four digits with a leading zero. The optional prefix
// lets one match tell a citation in the required form from a bare number,
// since Go's regexp has no lookbehind.
var recordNumber = regexp.MustCompile(`(decisions/)?\b0\d{3}\b`)

// BareNumber is a record number written outside the decisions/NNNN form, at
// its 1-based line of the text.
type BareNumber struct {
	Line   int
	Number string
}

// BareRecordNumbers finds each number of records, the numbers that have named
// a record, that text, such as a commit message or a PR body, writes outside
// the decisions/NNNN form. Code is left out, a fenced block and a code span
// as Markdown reads them: a wrong form quoted there is no number. A number
// that never named a record, such as the file mode 0700, is no record.
func BareRecordNumbers(text string, records map[string]bool) []BareNumber {
	var found []BareNumber
	fence := ""
	for i, line := range strings.Split(text, "\n") {
		if run := fenceRun(line); fence == "" && run != "" {
			fence = run
			continue
		} else if fence != "" {
			if closesFence(line, fence) {
				fence = ""
			}
			continue
		}
		line = withoutCodeSpans(line)
		for _, m := range recordNumber.FindAllStringSubmatchIndex(line, -1) {
			number := line[m[1]-4 : m[1]]
			if m[2] < 0 && records[number] {
				found = append(found, BareNumber{Line: i + 1, Number: number})
			}
		}
	}
	return found
}

// fenceRun is the run of three or more backticks or tildes that opens a
// fence on line, after at most three spaces, or "" when line opens none.
func fenceRun(line string) string {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
		return ""
	}
	n := len(trimmed) - len(strings.TrimLeft(trimmed, trimmed[:1]))
	if n < 3 {
		return ""
	}
	return trimmed[:n]
}

// closesFence reports whether line closes the fence opened by run: a bare run
// of the same character, at least as long.
func closesFence(line, run string) bool {
	trimmed := strings.TrimSpace(line)
	return len(line)-len(strings.TrimLeft(line, " ")) <= 3 &&
		len(trimmed) >= len(run) && strings.Trim(trimmed, run[:1]) == ""
}

// withoutCodeSpans drops each code span of line: a run of backticks, up to
// the next run of the same length. A run with no closing run is literal text.
func withoutCodeSpans(line string) string {
	var out strings.Builder
	for i := 0; i < len(line); {
		if line[i] != '`' {
			out.WriteByte(line[i])
			i++
			continue
		}
		n := len(line[i:]) - len(strings.TrimLeft(line[i:], "`"))
		if end := closingRun(line[i+n:], n); end >= 0 {
			i += n + end + n
			continue
		}
		out.WriteString(line[i : i+n])
		i += n
	}
	return out.String()
}

// closingRun is the offset in s of the first backtick run exactly n long, or
// -1 when there is none.
func closingRun(s string, n int) int {
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		run := len(s[i:]) - len(strings.TrimLeft(s[i:], "`"))
		if run == n {
			return i
		}
		i += run
	}
	return -1
}
