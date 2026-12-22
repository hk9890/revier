package tui

import (
	"strings"
	"testing"
)

// A text body moves by the least that shows the line it follows, and an
// offset past the end of a text that got shorter counts from that end.
func TestATextBodyFollowsALineByTheLeastScroll(t *testing.T) {
	ten := strings.Repeat("line\n", 9) + "line"
	for _, tc := range []struct {
		name             string
		offset, at, want int
	}{
		{"in view", 2, 4, 2},
		{"above", 5, 1, 1},
		{"below", 0, 6, 3},
		{"the first line under the body", 2, 6, 3},
		{"from past the end", 40, 7, 6},
	} {
		if got := followed(ten, tc.offset, tc.at, 4); got != tc.want {
			t.Errorf("%s: offset = %d, want %d", tc.name, got, tc.want)
		}
	}
	if got := followed("one\ntwo", 3, 1, 4); got != 0 {
		t.Errorf("offset = %d in a body the text fits, want 0", got)
	}
}
