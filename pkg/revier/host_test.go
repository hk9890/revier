package revier_test

import (
	"testing"

	"github.com/hk9890/revier/pkg/revier"
)

// A ref points at nothing only when it names neither a host nor an instance.
// One with a host alone or an id alone still points at something, so a
// project whose only target carries such a ref reads as held.
func TestARefWithAHostOrAnIDIsNotZero(t *testing.T) {
	if !(revier.TargetRef{}).IsZero() {
		t.Error("the empty ref should report IsZero")
	}
	for name, ref := range map[string]revier.TargetRef{
		"a host alone":  {Host: "kitty"},
		"an id alone":   {ID: "@1"},
		"a host and id": {Host: "kitty", ID: "@1"},
	} {
		if ref.IsZero() {
			t.Errorf("%s: IsZero = true, want a ref that points at something", name)
		}
	}
}
