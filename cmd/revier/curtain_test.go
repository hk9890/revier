package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/curtain"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// A curtain's kitty has the curtains' class, which no window rule names. It has
// the title of its monitor and runs the curtain on the surface's socket, and
// the primary monitor's lists the steps. It has no control socket and no
// remote control, whatever kitty.conf says.
func TestCurtainArgvRunsTheCurtainOfItsMonitor(t *testing.T) {
	primary := revier.Monitor{Index: 0, Primary: true}
	argv := curtainArgv("/usr/bin/revier", primary, "/run/user/1000/revier-curtain-7.sock", true)
	want := []string{"kitty", "--class", core.CurtainClass, "--title", core.CurtainTitle(primary),
		"-o", "remember_window_size=no",
		"-o", "resize_debounce_time=0",
		"-o", "initial_window_width=10c",
		"-o", "initial_window_height=3c",
		"-o", "hide_window_decorations=yes",
		"-o", "confirm_os_window_close=0",
		"-o", "clear_all_shortcuts=yes",
		"-o", "background_opacity=1",
		"-o", "listen_on=none",
		"-o", "allow_remote_control=no",
		"-e", "/usr/bin/revier", curtainCmd, "--socket", "/run/user/1000/revier-curtain-7.sock", "--main"}
	if !slices.Equal(argv, want) {
		t.Errorf("argv = %q, want %q", argv, want)
	}
	other := revier.Monitor{Index: 1}
	argv = curtainArgv("/usr/bin/revier", other, "/s.sock", false)
	if slices.Contains(argv, "--main") || argv[slices.Index(argv, "--title")+1] != core.CurtainTitle(other) {
		t.Errorf("argv of another monitor = %q, want its own title and no --main", argv)
	}
}

// The curtain is no command for the user: no usage names it.
func TestNoUsageNamesTheCurtain(t *testing.T) {
	if strings.Contains(usage, curtainCmd) {
		t.Errorf("usage names %s", curtainCmd)
	}
}

// A curtain that reaches no socket ends at once, so its window closes.
func TestACurtainWithNoSocketFails(t *testing.T) {
	if err := cmdCurtain([]string{"--socket", t.TempDir() + "/none.sock"}); err == nil {
		t.Error("cmdCurtain with no socket returned no error")
	}
	if err := cmdCurtain(nil); err == nil {
		t.Error("cmdCurtain with no --socket returned no error")
	}
}

// A curtain whose socket ended keeps its last picture until its window closes:
// it neither leaves the alternate screen nor shows the cursor, which would stand
// on an empty screen until then.
func TestACurtainKeepsItsPictureWhenTheSocketEnds(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testenv.SocketDir(t))
	server, err := curtain.Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	client, err := curtain.Dial(server.Path())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	var out lockedBuffer
	t.Cleanup(func() {
		testenv.Eventually(t, "the end of the program", func() bool { return strings.Contains(out.String(), "\x1b[?1049l") })
	})
	ended := make(chan error, 1)
	go func() {
		ended <- runCurtain(client, true, tea.WithContext(t.Context()), tea.WithInput(nil), tea.WithOutput(&out), tea.WithWindowSize(100, 30))
	}()
	server.Send(curtain.State{Mode: "restore", End: &curtain.End{OK: true, Title: "Restore done"}})
	testenv.Eventually(t, "the end of the restore on the curtain", func() bool { return strings.Contains(out.String(), "Restore done") })

	server.Close()

	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("runCurtain = %v, want a clean end", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the curtain outlives its socket")
	}
	for does, sequence := range map[string]string{"shows the cursor": "\x1b[?25h", "leaves the alternate screen": "\x1b[?1049l"} {
		if strings.Contains(out.String(), sequence) {
			t.Errorf("the curtain %s at the end of its socket", does)
		}
	}
}
