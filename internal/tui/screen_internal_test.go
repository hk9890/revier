package tui

import (
	"strings"
	"testing"
)

// A text body moves by the least that shows the line it follows over the mark
// that says more is below, and an offset past the end of a text that got shorter
// counts from that end.
func TestATextBodyFollowsALineByTheLeastScroll(t *testing.T) {
	ten := strings.Repeat("line\n", 9) + "line"
	for _, tc := range []struct {
		name             string
		offset, at, want int
	}{
		{"in view", 2, 4, 2},
		{"above", 5, 1, 1},
		{"below", 0, 6, 4},
		{"under the mark", 2, 5, 3},
		{"the last line, with no mark", 2, 9, 6},
		{"from past the end", 40, 7, 6},
	} {
		if got := inViewOverMore(ten, tc.offset, tc.at, tc.at, 4); got != tc.want {
			t.Errorf("%s: offset = %d, want %d", tc.name, got, tc.want)
		}
	}
	if got := inViewOverMore("one\ntwo", 3, 1, 1, 4); got != 0 {
		t.Errorf("offset = %d in a body the text fits, want 0", got)
	}
}
