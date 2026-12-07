package doccheck_test

import (
	"reflect"
	"testing"

	"github.com/hk9890/revier/internal/doccheck"
)

func TestBareRecordNumbers(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []doccheck.BareNumber
	}{
		{"citation form passes", "Records decisions/0085 and decisions/0206 change.", nil},
		{"bare number is found", "Record 0085 changes.", []doccheck.BareNumber{{Line: 1, Number: "0085"}}},
		{"each bare number on its line", "title\n\nmove 0151 to 0206 and decisions/0207",
			[]doccheck.BareNumber{{Line: 3, Number: "0151"}, {Line: 3, Number: "0206"}}},
		{"inline code is left out", "a wrong form such as `0085` is quoted", nil},
		{"fenced code is left out and keeps line numbers", "```\n0085\n```\n0040",
			[]doccheck.BareNumber{{Line: 4, Number: "0040"}}},
		{"a year, a version and a hash are no record", "2026, v0.35.0, a0085b, 10085", nil},
		{"a file name is a bare number", "see 0040-remote-surveyed-by-host-revier.md",
			[]doccheck.BareNumber{{Line: 1, Number: "0040"}}},
		{"a ``` inside a sentence opens no fence", "wrap code in ``` fences\nsee 0081\n```\nx\n```",
			[]doccheck.BareNumber{{Line: 2, Number: "0081"}}},
		{"a fraction and a version part are no record", "latency 0.0045 s, version 1.0042", nil},
		{"a number above the highest record is no record", "the directory is now 0700, record 0208",
			[]doccheck.BareNumber{{Line: 1, Number: "0208"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := doccheck.BareRecordNumbers(tt.text, 208); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("BareRecordNumbers(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}
