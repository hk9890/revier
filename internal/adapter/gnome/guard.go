package gnome

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// Words of a guard's command that match any argument: oneArg exactly one,
// and anyArgs, last, the rest of the command, none included.
const (
	oneArg  = "<arg>"
	anyArgs = "<args...>"
)

// guard is every command one type may run, each an argv whose first word is
// the binary's base name. The tools this package runs write as well as read,
// and a write is one word away from a read, so each type's commands are named
// here and checked before each one runs, rather than trusted to the call
// sites. name opens the error of a refused command.
type guard struct {
	name     string
	commands [][]string
}

// with is the guard of a writer: the reader's commands, and those it adds.
func (g guard) with(added ...[]string) guard {
	return guard{name: g.name, commands: append(slices.Clip(g.commands), added...)}
}

// check refuses a command that is not one of the guard's. The binary is
// matched on its base name, so one named by its path is held to the same
// rule.
func (g guard) check(bin string, args []string) error {
	argv := append([]string{filepath.Base(bin)}, args...)
	for _, c := range g.commands {
		if matches(c, argv) {
			return nil
		}
	}
	return fmt.Errorf("%s: %s is not allowed here", g.name, strings.Join(append([]string{bin}, args...), " "))
}

func matches(command, argv []string) bool {
	for i, word := range command {
		if word == anyArgs {
			return true
		}
		if i == len(argv) || (word != oneArg && word != argv[i]) {
			return false
		}
	}
	return len(argv) == len(command)
}
