// Which control sockets the view takes for a workspace kitty's, from a kernel
// socket table each test writes. No kitty runs.
package kitty

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/fsutil"
)

// Discovery reads the kernel's socket table, which holds the sockets of every
// user. It takes the workspace kitties' socket files in the user's own runtime
// directory, and nothing else: no kitty of the user's, whose options would reach
// a workspace opened in it. An abstract name has no permissions, so any user can
// bind it. A path another user bound is taken as written: one that only cleans
// to the runtime directory is a file wherever its symbolic links lead.
func TestDiscoveryFindsTheWorkspaceKittiesOfTheRuntimeDirectory(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000/")
	table := `Num       RefCount Protocol Flags    Type St Inode Path
0000000000000000: 00000002 00000000 00010000 0001 01 101 /run/user/1000/revier-kitty-4002
0000000000000000: 00000002 00000000 00010000 0001 01 102 @revier-kitty-4001
0000000000000000: 00000002 00000000 00010000 0001 01 103 /run/user/1000/revier-kitty-4000
0000000000000000: 00000003 00000000 00000000 0001 03 114 /run/user/1000/revier-kitty-4000
0000000000000000: 00000002 00000000 00010000 0001 01 104 /run/user/1001/revier-kitty-4003
0000000000000000: 00000002 00000000 00010000 0001 01 105 /tmp/revier-kitty-4004
0000000000000000: 00000002 00000000 00010000 0001 01 106 /run/user/1000/revier-kitty-4005/sock
0000000000000000: 00000002 00000000 00010000 0001 01 107 /run/user/1000/bus
0000000000000000: 00000002 00000000 00010000 0001 01 108 /tmp/link/../../run/user/1000/revier-kitty-4006
0000000000000000: 00000002 00000000 00010000 0001 01 109 /run/user/1001/../1000/revier-kitty-4007
0000000000000000: 00000002 00000000 00010000 0001 01 110 /run/user/1000x/revier-kitty-4008
0000000000000000: 00000002 00000000 00010000 0001 01 112 /run/user/1000/kitty-4010
0000000000000000: 00000002 00000000 00010000 0001 01 113 /run/user/1000/revier-kitty-x
0000000000000000: 00000002 00000000 00010000 0001 01 115 /run/user/1000//revier-kitty-4009
0000000000000000: 00000003 00000000 00000000 0001 03 111
`
	got := socketsIn(table)
	want := []string{"unix:/run/user/1000//revier-kitty-4009", "unix:/run/user/1000/revier-kitty-4000", "unix:/run/user/1000/revier-kitty-4002"}
	if !slices.Equal(got, want) {
		t.Errorf("socketsIn = %q, want %q", got, want)
	}
}

// Without a runtime directory no path is the user's own, so no socket file is
// taken. A relative one is no directory either.
func TestDiscoveryTakesNoSocketFileWithoutARuntimeDirectory(t *testing.T) {
	table := "0000000000000000: 00000002 00000000 00010000 0001 01 101 /revier-kitty-4000\n" +
		"0000000000000000: 00000002 00000000 00010000 0001 01 102 revier-kitty-4001\n" +
		"0000000000000000: 00000002 00000000 00010000 0001 01 103 run/revier-kitty-4002\n"
	for _, dir := range []string{"", ".", "run"} {
		t.Setenv("XDG_RUNTIME_DIR", dir)
		if got := socketsIn(table); len(got) != 0 {
			t.Errorf("XDG_RUNTIME_DIR=%q: socketsIn = %q, want none", dir, got)
		}
	}
}

// The socket a new kitty is started on must be one discovery takes, or the
// kitty is never found and every press starts another.
func TestDiscoveryTakesTheSocketANewKittyIsStartedOn(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000/")
	var listenOn string
	r := &remote{
		sockets: func() []string { return nil },
		start: func(_ context.Context, args ...string) error {
			listenOn = args[slices.Index(args, "--listen-on")+1]
			return errors.New("no kitty in this test")
		},
	}
	if _, err := r.startKitty(t.Context()); err == nil {
		t.Fatal("startKitty reported a kitty that the starter never started")
	}
	socket := strings.TrimPrefix(strings.ReplaceAll(listenOn, "{kitty_pid}", "4000"), "unix:")
	if !isWorkspaceSocket(fsutil.RuntimeDir(), socket) {
		t.Errorf("discovery does not take %q, the socket a new kitty is started on", socket)
	}
}
