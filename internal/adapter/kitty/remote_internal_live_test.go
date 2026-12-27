//go:build live

package kitty

import (
	"testing"

	"github.com/hk9890/revier/internal/testenv"
)

// A command that kitty refuses says why in front of its own arguments: the
// surface has one line for it and cuts the end.
func TestARefusedKittenCommandSaysWhyFirst(t *testing.T) {
	testenv.NoTools(t)
	testenv.Tool(t, "kitten", "echo 'Error: remote control is disabled' >&2; exit 1")
	_, err := (&remote{}).kitten(t.Context(), "unix:/run/k.sock", "launch", "--type=os-window")
	const want = "kitten @ launch: exit status 1: Error: remote control is disabled (kitten @ --to unix:/run/k.sock launch --type=os-window)"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}
