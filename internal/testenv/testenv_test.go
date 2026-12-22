package testenv_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/testenv"
)

// A name fits a socket path: the test name's letters and digits, then an
// 8-digit hash.
func TestShortName(t *testing.T) {
	t.Run("a b/c,d.1", func(t *testing.T) {
		got := testenv.ShortName(t)
		if want := "ShortNameabcd1"; len(got) != len(want)+8 || got[:len(want)] != want {
			t.Errorf("ShortName = %q, want %q and a hash", got, want)
		}
	})
	t.Run("a subtest whose name runs on past the first thirty-two letters", func(t *testing.T) {
		if got := testenv.ShortName(t); len(got) != 40 || got[:32] != "ShortNameasubtestwhosenamerunson" {
			t.Errorf("ShortName = %q, want its first 32 letters and a hash, 40 in all", got)
		}
	})
}

// Two tests whose names differ only in what ShortName cuts or drops get two
// names: they would otherwise share a socket.
func TestShortNamesDifferWhereTheirTestNamesDo(t *testing.T) {
	for _, pair := range [][2]string{
		{"x y", "xy"},
		{"a name that shares its first thirty-two letters, one", "a name that shares its first thirty-two letters, two"},
	} {
		var names []string
		for _, sub := range pair {
			t.Run(sub, func(t *testing.T) { names = append(names, testenv.ShortName(t)) })
		}
		if names[0] == names[1] {
			t.Errorf("%q and %q are both named %q", pair[0], pair[1], names[0])
		}
	}
}

// After NoTools, a test's Tools are the only tools found, each beside the
// others, and a Tool named again replaces the one before it.
func TestToolsAfterNoToolsAreTheOnlyOnes(t *testing.T) {
	testenv.NoTools(t)
	testenv.Tool(t, "one", "exit 1")
	first, err := exec.LookPath("one")
	if err != nil {
		t.Fatal(err)
	}
	testenv.Tool(t, "two", "exit 1")
	testenv.Tool(t, "one", "exit 2")
	second, err := exec.LookPath("one")
	if err != nil || second == first {
		t.Errorf("one = %q, %v; want the later Tool, not %q", second, err, first)
	}
	if _, err := exec.LookPath("two"); err != nil {
		t.Error(err)
	}
	if path, err := exec.LookPath("sh"); err == nil {
		t.Errorf("sh found at %s, want the Tools alone", path)
	}
}

// A SocketDir is short however long the test's name is, so a socket path in it
// stays within its 107 bytes, and it is gone once the test ends.
func TestASocketDirIsShortWhateverTheTestsName(t *testing.T) {
	var dir string
	t.Run(strings.Repeat("a long name ", 12), func(t *testing.T) {
		dir = testenv.SocketDir(t)
		if name := strings.TrimPrefix(dir, os.TempDir()); len(name) > 60 {
			t.Errorf("%s takes %d bytes under the temporary directory, want at most 60", name, len(name))
		}
	})
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("%s after the test: err = %v, want it removed", dir, err)
	}
}

// Eventually asks again until the answer is yes, and then returns.
func TestEventuallyAsksUntilItHolds(t *testing.T) {
	asked := 0
	testenv.Eventually(t, "the third answer", func() bool { asked++; return asked == 3 })
	if asked != 3 {
		t.Errorf("asked %d times, want 3", asked)
	}
}
