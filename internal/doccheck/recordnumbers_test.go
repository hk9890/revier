package doccheck_test

import (
	"reflect"
	"testing"

	"github.com/hk9890/revier/internal/doccheck"
)

func TestBareRecordNumbers(t *testing.T) {
	records := map[string]bool{"0040": true, "0081": true, "0085": true, "0151": true, "0206": true, "0207": true, "0208": true}
	tests := []struct {
		name string
		text string
		want []doccheck.BareNumber
	}{
		{"citation form passes", "Records decisions/0085 and decisions/0206 change.", nil},
		{"bare number is found", "Record 0085 changes.", []doccheck.BareNumber{{Line: 1, Number: "0085"}}},
		{"each bare number on its line", "title\n\nmove 0151 to 0206 and decisions/0207",
			[]doccheck.BareNumber{{Line: 3, Number: "0151"}, {Line: 3, Number: "0206"}}},
		{"a code span is left out", "a wrong form such as `0085` or ``0085`` is quoted", nil},
		{"an unclosed backtick is text", "a ` then 0085", []doccheck.BareNumber{{Line: 1, Number: "0085"}}},
		{"a fenced block is left out and keeps line numbers", "```go\n0085\n```\n0040",
			[]doccheck.BareNumber{{Line: 4, Number: "0040"}}},
		{"a tilde fence is a fence", "~~~\n0085\n~~~", nil},
		{"a longer fence holds a shorter one", "````\n```\n0085\n````\n0040",
			[]doccheck.BareNumber{{Line: 5, Number: "0040"}}},
		{"a run with an info string closes no fence", "```\n```go\n0085\n```", nil},
		{"a ``` inside a sentence opens no fence", "wrap code in ``` fences\nsee 0081\n```\nx\n```",
			[]doccheck.BareNumber{{Line: 2, Number: "0081"}}},
		{"a number that named no record passes", "2026, v0.35.0, 1.0042, umask 0077, mode 0700, +0100, a0085b, 10085", nil},
		{"a file name is a bare number", "see 0040-remote-surveyed-by-host-revier.md",
			[]doccheck.BareNumber{{Line: 1, Number: "0040"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := doccheck.BareRecordNumbers(tt.text, records); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("BareRecordNumbers(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}
