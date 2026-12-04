package tui

import (
	"slices"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/theme"
)

// The pane's frame gives its border a colour and lends none to what it holds:
// a foreground on the frame is taken by every cell of the mirror with no
// colour of its own, which drew an agent's screen in the border's grey.
func TestThePaneLendsNoColourToWhatItHolds(t *testing.T) {
	th := theme.Default()
	style := newDetail(th).Style
	if _, unset := style.GetForeground().(lipgloss.NoColor); !unset {
		t.Errorf("the pane's frame has foreground %v, want none", style.GetForeground())
	}
	if got := style.GetBorderLeftForeground(); got != th.Border.GetForeground() {
		t.Errorf("the pane's border = %v, want the border colour %v", got, th.Border.GetForeground())
	}
}

// The pane appears at the least width that holds both the list and the pane,
// and not one column below it.
func TestThePaneAppearsAtTheLeastWidthThatHoldsItBesideTheList(t *testing.T) {
	least := minListWidth + minPaneWidth
	for _, c := range []struct{ inner, pane int }{{least - 1, 0}, {least, minPaneWidth}} {
		m := bare(Model{width: c.inner + 2*marginCols, height: 30})
		if w, _ := m.inner(); w != c.inner {
			t.Fatalf("inner width = %d, want %d", w, c.inner)
		}
		if got := m.paneWidth(); got != c.pane {
			t.Errorf("pane width at %d inner columns = %d, want %d", c.inner, got, c.pane)
		}
	}
}

// A match at the first byte of the next segment is that segment's, not this
// one's: no letter is lit past the end of the part that holds it.
func TestAMatchAtASegmentsEndBelongsToTheNextSegment(t *testing.T) {
	matches := []int{3, 4, 7, 8}
	if got := within(matches, 4, 4); !slices.Equal(got, []int{0, 3}) {
		t.Errorf("within(%v, 4, 4) = %v, want [0 3]", matches, got)
	}
}
