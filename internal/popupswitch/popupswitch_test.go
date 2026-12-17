package popupswitch_test

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/popupswitch"
)

// listen binds a socket in a directory of the test's own and closes it at
// the end.
func listen(t *testing.T) (*net.UnixListener, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "popup.sock")
	ln, err := popupswitch.Listen(path)
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln, path
}

// await runs Await on ln and reports its answer, or fails the test when none
// comes in time.
func await(t *testing.T, ln net.Listener) (popupswitch.Press, error) {
	t.Helper()
	type answer struct {
		press popupswitch.Press
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		press, err := popupswitch.Await(ln)
		done <- answer{press, err}
	}()
	select {
	case got := <-done:
		return got.press, got.err
	case <-time.After(5 * time.Second):
		t.Fatal("Await returned nothing in 5s")
		return popupswitch.Press{}, nil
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

// A press says switch, and the wait for it returns. The socket is the user's
// alone, and closing it removes its file.
func TestASwitchReachesTheSurfaceThatListens(t *testing.T) {
	ln, path := listen(t)
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("socket = %v, %v; want mode 0600", info, err)
	}
	if err := popupswitch.Switch(t.Context(), path); err != nil {
		t.Fatalf("Switch: %v", err)
	}
	if press, err := await(t, ln); err != nil || press != (popupswitch.Press{}) {
		t.Fatalf("Await = %+v, %v; want the switch", press, err)
	}
	_ = ln.Close()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("socket file after the close: %v, want it removed", err)
	}
}

// A connection that says anything but switch or a pick, or nothing, is no
// press: the wait goes on to the next one.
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
	if err := popupswitch.Switch(t.Context(), path); err != nil {
		t.Fatalf("Switch: %v", err)
	}
	if _, err := await(t, ln); err != nil {
		t.Fatalf("Await: %v", err)
	}
	_ = ln.Close()
	if _, err := await(t, ln); err == nil {
		t.Error("Await on a closed socket returned no error")
	}
}

// With no surface listening a press fails, so the caller raises the popup
// in its place.
func TestASwitchWithNoSurfaceFails(t *testing.T) {
	if err := popupswitch.Switch(t.Context(), filepath.Join(t.TempDir(), "popup.sock")); err == nil {
		t.Error("Switch with no socket returned no error")
	}
}

// A pick reaches the surface whole: the agent by its session or its address,
// or the project, a name with a space in it included.
func TestAPickReachesTheSurfaceThatListens(t *testing.T) {
	ln, path := listen(t)
	for _, press := range []popupswitch.Press{
		{Agent: "57a21de0-b9d4-4f12-934a-46836f82cd45"},
		{Agent: "demo:home:245"},
		{Project: "my notes"},
	} {
		if err := popupswitch.Pick(t.Context(), path, press); err != nil {
			t.Fatalf("Pick(%+v): %v", press, err)
		}
		if got, err := await(t, ln); err != nil || got != press {
			t.Errorf("Await = %+v, %v; want %+v", got, err, press)
		}
	}
}

// A pick that names neither or both, or holds a line break, is refused
// before it is sent: a line break would end the line in the value's middle.
func TestAPickThatIsNoOneLineIsRefused(t *testing.T) {
	_, path := listen(t)
	for _, press := range []popupswitch.Press{
		{},
		{Agent: "demo:home:245", Project: "demo"},
		{Agent: "demo:home:245\nswitch"},
		{Project: "demo\r"},
	} {
		if err := popupswitch.Pick(t.Context(), path, press); err == nil {
			t.Errorf("Pick(%+v) returned no error", press)
		}
	}
}

// The project a raise was pressed over, and a target key pressed over the
// popup, reach the surface whole.
func TestTheFocusedProjectAndAGoReachTheSurfaceThatListens(t *testing.T) {
	ln, path := listen(t)
	if err := popupswitch.Focused(t.Context(), path, "my notes"); err != nil {
		t.Fatalf("Focused: %v", err)
	}
	if got, err := await(t, ln); err != nil || got != (popupswitch.Press{Focused: "my notes"}) {
		t.Errorf("Await = %+v, %v; want the focused project", got, err)
	}
	if err := popupswitch.Go(t.Context(), path, "editor"); err != nil {
		t.Fatalf("Go: %v", err)
	}
	if got, err := await(t, ln); err != nil || got != (popupswitch.Press{Go: "editor"}) {
		t.Errorf("Await = %+v, %v; want the go", got, err)
	}
}

// An empty value, or one with a line break, is refused before it is sent.
func TestAFocusedProjectOrAGoThatIsNoOneLineIsRefused(t *testing.T) {
	_, path := listen(t)
	for _, value := range []string{"", "demo\nswitch", "demo\r"} {
		if err := popupswitch.Focused(t.Context(), path, value); err == nil {
			t.Errorf("Focused(%q) returned no error", value)
		}
		if err := popupswitch.Go(t.Context(), path, value); err == nil {
			t.Errorf("Go(%q) returned no error", value)
		}
	}
}
