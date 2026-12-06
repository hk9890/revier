package statusrun_test

import (
	"slices"
	"testing"

	"github.com/hk9890/revier/internal/statusrun"
)

// A command may print a JSON list of segments, one JSON segment, or plain
// text, of which every line that holds anything is a segment. Its escape
// sequences and control characters do not reach the frame, and a segment
// with no text is dropped.
func TestParseReadsWhatACommandPrints(t *testing.T) {
	for _, c := range []struct {
		name string
		out  string
		want []statusrun.Segment
	}{
		{"a list", `[{"text":"5h 40%","level":"critical"},{"text":"7d 12%"}]`,
			[]statusrun.Segment{{Text: "5h 40%", Level: "critical"}, {Text: "7d 12%"}}},
		{"one segment", `{"text":"main","level":"warning"}`, []statusrun.Segment{{Text: "main", Level: "warning"}}},
		{"plain text", "first\n\n  \nsecond\n", []statusrun.Segment{{Text: "first"}, {Text: "second"}}},
		{"escapes stripped", "\x1b[31mred\x1b[0m\x07 text\r\n", []statusrun.Segment{{Text: "red text"}}},
		{"a tab is a space", "branch\tmain\n", []statusrun.Segment{{Text: "branch main"}}},
		{"a C1 introducer stripped", "a\u009b31mb", []statusrun.Segment{{Text: "a31mb"}}},
		{"empty text dropped", `[{"text":""},{"text":"kept"},{"text":"\u001b[1m\u001b[0m"}]`, []statusrun.Segment{{Text: "kept"}}},
		{"nothing", "", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := statusrun.Parse([]byte(c.out)); !slices.Equal(got, c.want) {
				t.Errorf("Parse(%q) = %+v, want %+v", c.out, got, c.want)
			}
		})
	}
}
