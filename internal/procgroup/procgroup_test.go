package procgroup_test

import (
	"errors"
	"testing"

	"github.com/hk9890/revier/internal/procgroup"
)

// A failed command's error carries what it wrote to stderr, and ends at the
// error itself when it wrote nothing or only space.
func TestFailedAddsStderrOnlyWhenTheCommandWroteSome(t *testing.T) {
	exit := errors.New("exit status 3")
	for stderr, want := range map[string]string{
		"not logged in\n": "exit status 3: not logged in",
		"":                "exit status 3",
		" \n\t":           "exit status 3",
	} {
		err := procgroup.Failed(exit, []byte(stderr))
		if err.Error() != want || !errors.Is(err, exit) {
			t.Errorf("Failed(%q) = %q, want %q wrapping the exit", stderr, err, want)
		}
	}
}
