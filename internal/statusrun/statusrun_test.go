package statusrun_test

import (
	"reflect"
	"testing"

	"github.com/hk9890/revier/internal/statusrun"
)

// A command may print a JSON list of segments, one JSON segment, or plain
// text, of which every line that holds anything is a segment. Its escape
// sequences and control characters do not reach the frame, and a segment
// with no text is dropped. A value from 0 to 1 is kept for the top bar's
// meter; one outside that range, or no number, is dropped, and the segment
// stays text.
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
		{"a meter", `[{"text":"7d 45%","value":0.45},{"text":"~59% at reset"}]`,
			[]statusrun.Segment{{Text: "7d 45%", Value: value(0.45)}, {Text: "~59% at reset"}}},
		{"the ends of a meter", `[{"text":"empty","value":0},{"text":"full","value":1}]`,
			[]statusrun.Segment{{Text: "empty", Value: value(0)}, {Text: "full", Value: value(1)}}},
		{"a value out of range", `[{"text":"over","value":1.5},{"text":"under","value":-0.1}]`,
			[]statusrun.Segment{{Text: "over"}, {Text: "under"}}},
		{"a value that is no number", `[{"text":"5h 82%","value":"82%"},{"text":"huge","value":1e400},{"text":"7d 12%","value":true},{"text":"none","value":null}]`,
			[]statusrun.Segment{{Text: "5h 82%"}, {Text: "huge"}, {Text: "7d 12%"}, {Text: "none"}}},
		{"nothing", "", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := statusrun.Parse([]byte(c.out)); !reflect.DeepEqual(got, c.want) {
				t.Errorf("Parse(%q) = %+v, want %+v", c.out, got, c.want)
			}
		})
	}
}

func value(v float64) *float64 { return &v }
