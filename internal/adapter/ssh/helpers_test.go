package ssh_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/hk9890/revier/internal/testenv"
)

func TestMain(m *testing.M) { os.Exit(testenv.Run(m)) }

// awkward are names a user may give a project or an agent that each shell
// on the way reads in its own way: a backtick, a backslash, a trailing
// backslash, quotes, a dollar and spaces.
var awkward = []string{"it's far", "back`tick", `back\slash`, `trail\`, `say "hi"`, "$HOME", "a  b", `'\''`}

// exitStatus stands for the *exec.ExitError a failed ssh returns: an error
// that carries the status the command exited with.
type exitStatus int

func (e exitStatus) Error() string { return fmt.Sprintf("exit status %d", int(e)) }
func (e exitStatus) ExitCode() int { return int(e) }
