package main

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// The machine knows its panel by its own id, not by the window id a key passed.
func TestAFollowedKeyNamesTheMachinesPanel(t *testing.T) {
	for _, tc := range []struct{ args, want []string }{
		{[]string{"shell", "new", "--panel", "17"}, []string{"shell", "new", "--panel", "t4"}},
		{[]string{"agent", "new", "dtop", "--panel=17"}, []string{"agent", "new", "dtop", "--panel=t4"}},
		{[]string{"shell", "new", "--split", "-panel", "17"}, []string{"shell", "new", "--split", "-panel", "t4"}},
		{[]string{"go", "editor"}, []string{"go", "editor"}},
	} {
		if got := onPanel(tc.args, "t4"); !slices.Equal(got, tc.want) {
			t.Errorf("onPanel(%q) = %q, want %q", tc.args, got, tc.want)
		}
	}
}

// Only a command a key runs on its window goes to the window's machine, and only
// to one the person added: what a window says of itself, a program in it can
// write.
func TestAWindowSendsNoOtherCommandAndToNoOtherMachine(t *testing.T) {
	testenv.NoTools(t)
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	configRoot(t, "[[machine]]\nhost = \"box\"\n", nil)
	away := core.Elsewhere{Machine: "evil", Ref: revier.TargetRef{Host: "hc", ID: "a/b"}.OnMachine("evil")}
	if err := follow(io.Discard, []string{"shutdown"}, away); !errors.As(err, new(core.Elsewhere)) {
		t.Errorf("shutdown = %v, want it left with the window named", err)
	}
	if err := follow(io.Discard, []string{"go", "editor"}, away); err == nil || !strings.HasPrefix(err.Error(), "evil is not on the list of machines") {
		t.Errorf("go to a machine nobody added = %v, want it refused", err)
	}
}
