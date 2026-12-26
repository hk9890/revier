package popupswitch_test

import (
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/popupswitch"
	"github.com/hk9890/revier/internal/testenv"
)

// listen binds the socket in a runtime directory of the test's own and closes
// it at the end.
func listen(t *testing.T) (*net.UnixListener, string) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", testenv.SocketDir(t))
	path, err := popupswitch.Path()
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	ln, err := popupswitch.Listen(path)
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln, path
}

// await runs Await on ln and reports its answer, or fails the test when none
// comes in time.
func await(t *testing.T, ln net.Listener) (core.PopupMessage, error) {
	t.Helper()
	type answer struct {
		msg core.PopupMessage
		err error
	}
	done := make(chan answer, 1)
	go func() {
		msg, err := popupswitch.Await(ln)
		done <- answer{msg, err}
	}()
	select {
	case got := <-done:
		return got.msg, got.err
	case <-time.After(5 * time.Second):
		t.Fatal("Await returned nothing in 5s")
		return nil, nil
	}
}

// The socket is in the runtime directory, and there is none where the
// environment names no absolute one: a relative one resolves where every user
// can enter.
func TestPathIsInTheRuntimeDirectory(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	if path, err := popupswitch.Path(); err != nil || path != "/run/user/1000/revier-popup.sock" {
		t.Errorf("Path = %q, %v; want /run/user/1000/revier-popup.sock", path, err)
	}
	for _, dir := range []string{"", "run/user/1000"} {
		t.Setenv("XDG_RUNTIME_DIR", dir)
		if path, err := popupswitch.Path(); !errors.Is(err, popupswitch.ErrNoRuntimeDir) {
			t.Errorf("XDG_RUNTIME_DIR=%q: Path = %q, %v; want ErrNoRuntimeDir", dir, path, err)
		}
	}
}

// The surface is known to listen without a word to it: the wait returns the
// press that comes after, and nothing listens once the socket is closed.
func TestListeningSaysNothingToTheSurface(t *testing.T) {
	ln, _ := listen(t)
	if err := (popupswitch.Surface{}).Listening(t.Context()); err != nil {
		t.Fatalf("Listening: %v", err)
	}
	if err := (popupswitch.Surface{}).Tell(t.Context(), core.PopupSwitch{}); err != nil {
		t.Fatalf("Tell: %v", err)
	}
	if msg, err := await(t, ln); err != nil || msg != (core.PopupSwitch{}) {
		t.Errorf("Await = %v, %v; want the switch", msg, err)
	}
	_ = ln.Close()
	if err := (popupswitch.Surface{}).Listening(t.Context()); err == nil {
		t.Error("Listening on a closed socket did not fail")
	}
}

// A press says switch, and the wait for it returns. The socket is the user's
// alone, and closing it removes its file.
func TestASwitchReachesTheSurfaceThatListens(t *testing.T) {
	ln, path := listen(t)
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("socket = %v, %v; want mode 0600", info, err)
	}
	if err := (popupswitch.Surface{}).Tell(t.Context(), core.PopupSwitch{}); err != nil {
		t.Fatalf("Tell: %v", err)
	}
	if msg, err := await(t, ln); err != nil || msg != (core.PopupSwitch{}) {
		t.Fatalf("Await = %+v, %v; want the switch", msg, err)
	}
	_ = ln.Close()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("socket file after the close: %v, want it removed", err)
	}
}

// A connection that says no message of the popup's, or nothing, is no press:
// the wait goes on to the next one.
func TestAWaitSkipsWhatIsNoSwitch(t *testing.T) {
	ln, path := listen(t)
	for _, said := range []string{"", "hello\n", "agent\n", "agent \n", "window 4\n"} {
		conn, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = conn.Write([]byte(said))
		_ = conn.Close()
	}
	if err := (popupswitch.Surface{}).Tell(t.Context(), core.PopupSwitch{}); err != nil {
		t.Fatalf("Tell: %v", err)
	}
	if _, err := await(t, ln); err != nil {
		t.Fatalf("Await: %v", err)
	}
	_ = ln.Close()
	if _, err := await(t, ln); err == nil {
		t.Error("Await on a closed socket returned no error")
	}
}

// With no surface listening, or no runtime directory to hold its socket, a
// press fails, so the caller raises the popup in its place.
func TestASwitchWithNoSurfaceFails(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if err := (popupswitch.Surface{}).Tell(t.Context(), core.PopupSwitch{}); err == nil {
		t.Error("Tell with no socket returned no error")
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	if err := (popupswitch.Surface{}).Tell(t.Context(), core.PopupSwitch{}); !errors.Is(err, popupswitch.ErrNoRuntimeDir) {
		t.Errorf("Tell with no runtime directory = %v, want ErrNoRuntimeDir", err)
	}
}

// A message with a value reaches the surface whole: a pick of an agent by its
// session or its address, or of a project, a name with a space in it included;
// the project a raise was pressed over; and a target key pressed over the
// popup.
func TestAMessageReachesTheSurfaceThatListens(t *testing.T) {
	ln, _ := listen(t)
	for _, msg := range []core.PopupMessage{
		core.PopupPick{Agent: "57a21de0-b9d4-4f12-934a-46836f82cd45"},
		core.PopupPick{Agent: "demo:home:245"},
		core.PopupPick{Project: "my notes"},
		core.PopupFocused{Project: "my notes"},
		core.PopupGo{Target: "editor"},
	} {
		if err := (popupswitch.Surface{}).Tell(t.Context(), msg); err != nil {
			t.Fatalf("Tell(%#v): %v", msg, err)
		}
		if got, err := await(t, ln); err != nil || got != msg {
			t.Errorf("Await = %#v, %v; want %#v", got, err, msg)
		}
	}
}

// A pick that names neither an agent nor a project or both, and a value that
// is empty or holds a line break, are refused before they are sent: a line
// break would end the line in the value's middle.
func TestAMessageThatIsNoOneLineIsRefused(t *testing.T) {
	listen(t)
	for _, msg := range []core.PopupMessage{
		core.PopupPick{},
		core.PopupPick{Agent: "demo:home:245", Project: "demo"},
		core.PopupPick{Agent: "demo:home:245\nswitch"},
		core.PopupPick{Project: "demo\r"},
		core.PopupFocused{},
		core.PopupFocused{Project: "demo\nswitch"},
		core.PopupFocused{Project: "demo\r"},
		core.PopupGo{},
		core.PopupGo{Target: "demo\nswitch"},
		core.PopupGo{Target: "demo\r"},
	} {
		if err := (popupswitch.Surface{}).Tell(t.Context(), msg); err == nil {
			t.Errorf("Tell(%#v) returned no error", msg)
		}
	}
}
