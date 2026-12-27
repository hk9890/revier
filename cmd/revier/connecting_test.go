package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// A visit draws on the alternate screen from its first byte to its last, also
// one that ends before ssh starts: what the shell showed is there after it.
func TestAVisitLeavesTheShellsScreenAlone(t *testing.T) {
	var out bytes.Buffer
	if err := cmdVisit(&out, []string{"no/host", "terminal"}, strings.NewReader("")); err == nil {
		t.Fatal("cmdVisit took a host with a slash")
	}
	got := out.String()
	enter, clear := strings.Index(got, "\x1b[?1049h"), strings.Index(got, "\x1b[2J")
	if enter != 0 || clear < enter || !strings.HasSuffix(got, "\x1b[?1049l") {
		t.Errorf("the visit wrote %q, want the alternate screen around all of it", got)
	}
}

// onPage is the page over a terminal of its own, whose keys go in at master and
// whose screen comes out there, and left, which is closed once the visit is to
// end.
func onPage(t *testing.T) (page *connecting, master *os.File, left <-chan struct{}) {
	t.Helper()
	master, tty, err := openTerminal()
	if err != nil {
		t.Skip("no terminal here:", err)
	}
	if err := unix.IoctlSetWinsize(int(tty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 40, Row: 8}); err != nil {
		t.Fatal(err)
	}
	leaves := make(chan struct{})
	page, err = showConnecting(tty, tty, "box", func() { close(leaves) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { page.end(); _ = tty.Close(); _ = master.Close() })
	return page, master, leaves
}

// Until the machine's surface draws, the greeting before it included, no key
// reaches ssh, what the login shell there prints is not shown, and Esc leaves.
// From its first output on every key is ssh's, Esc too.
func TestTheKeysAreThePagesUntilTheMachinesSurfaceDraws(t *testing.T) {
	page, _, _ := onPage(t)
	take := func(keys string) {
		t.Helper()
		if page.typed([]byte(keys), page.surfaceShown()) {
			t.Errorf("%q left the page", keys)
		}
	}
	take("early")
	if _, err := page.Write([]byte("message of the day")); err != nil || page.surfaceShown() {
		t.Errorf("the page went at the output of a login shell: %v", err)
	}
	page.greeted.Store(true)
	take("greeted")
	if _, err := page.Write([]byte("surface")); err != nil {
		t.Fatal(err)
	}
	take("\x1b\r")
	got := make([]byte, 64)
	if n, err := page.keys.Read(got); err != nil || string(got[:n]) != "\x1b\n" {
		t.Errorf("ssh read %q, %v; want the keys typed after the surface drew alone", got[:n], err)
	}

	page, master, left := onPage(t)
	page.greeted.Store(true)
	if _, err := master.WriteString("\x1b"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-left:
	case <-time.After(10 * time.Second):
		t.Fatal("Esc after the greeting did not leave")
	}
	if !page.left.Load() {
		t.Error("the visit does not know that the person left")
	}
}

// A key that starts with the byte of Esc and arrives in two parts, as over a
// slow line, does not leave.
func TestAKeyInTwoPartsDoesNotLeaveTheConnectingPage(t *testing.T) {
	real := escWait
	escWait = time.Minute
	t.Cleanup(func() { escWait = real })
	page, master, left := onPage(t)
	for _, part := range []string{"\x1b", "[A"} {
		if _, err := master.WriteString(part); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	select {
	case <-left:
		t.Error("the parts of ↑ left the page")
	case <-time.After(300 * time.Millisecond):
	}
	if page.left.Load() {
		t.Error("the page says that the person left")
	}
}

// The page takes the colours the TUI does: any NO_COLOR that is not empty turns
// them off.
func TestTheConnectingPageHasNoColourWithNoColor(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	for value, colour := range map[string]bool{"": true, "yes": false} {
		t.Setenv("NO_COLOR", value)
		_, master, _ := onPage(t)
		shown := ""
		b := make([]byte, 4096)
		for !strings.Contains(shown, "back") {
			n, err := master.Read(b)
			if err != nil {
				t.Fatalf("%q: %v", shown, err)
			}
			shown += string(b[:n])
		}
		if strings.Contains(shown, "\x1b[38;") != colour {
			t.Errorf("NO_COLOR=%q: the page is %q, want colour %v", value, shown, colour)
		}
	}
}

// The page of a light theme has its ground, as the surface has. The surface of
// the machine starts on the terminal's own colours, and so does this desktop's
// after a visit whose surface did not give them back.
func TestTheConnectingPageHasTheGroundOfALightTheme(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	if err := os.WriteFile(filepath.Join(root, "config.toml"), []byte("[ui]\ntheme = \"catppuccin-latte\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NO_COLOR", "")
	t.Setenv("CLICOLOR_FORCE", "1")
	t.Setenv("COLORTERM", "truecolor")
	t.Setenv("TERM", "xterm-256color")
	const light, own = "\x1b]10;#4c4f69\a\x1b]11;#eff1f5\a", "\x1b]110\x1b\\\x1b]111\x1b\\"
	var out bytes.Buffer
	page, err := showConnecting(os.Stdin, &out, "box", func() {})
	if err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, light) {
		t.Errorf("the page is %q, want latte's colours for the terminal", got)
	}
	out.Reset()
	page.greeted.Store(true)
	for _, part := range []string{"surface", " there"} {
		if _, err := page.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	if got := out.String(); got != own+"surface there" {
		t.Errorf("the machine's surface came as %q, want the terminal's own colours before it, once", got)
	}
	out.Reset()
	page.end()
	if got := out.String(); !strings.Contains(got, own) {
		t.Errorf("the end of the visit wrote %q, want the terminal's own colours back", got)
	}
}

// A terminal that is gone ends the visit, and the person did not leave.
func TestAVisitEndsWithItsTerminal(t *testing.T) {
	page, master, left := onPage(t)
	_ = master.Close()
	select {
	case <-left:
	case <-time.After(10 * time.Second):
		t.Fatal("the visit goes on with no terminal")
	}
	if page.left.Load() {
		t.Error("the end of the terminal counts as the person's own")
	}
}

// ssh's terminal has the size of the real one from the start.
func TestSshsTerminalHasTheSizeOfTheRealOne(t *testing.T) {
	master, tty, err := openTerminal()
	if err != nil {
		t.Skip("no terminal here:", err)
	}
	t.Cleanup(func() { _ = tty.Close(); _ = master.Close() })
	if err := unix.IoctlSetWinsize(int(tty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 97, Row: 31}); err != nil {
		t.Fatal(err)
	}
	page, err := showConnecting(tty, tty, "box", func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer page.end()
	if w, h, err := term.GetSize(int(page.keys.Fd())); err != nil || w != 97 || h != 31 {
		t.Errorf("ssh's terminal is %dx%d, %v; want 97x31", w, h, err)
	}
}

// Esc alone and ctrl+c leave the page. Every other key, one that starts with
// the byte of Esc too, does nothing.
func TestOnlyEscAndCtrlCLeaveTheConnectingPage(t *testing.T) {
	for keys, want := range map[string]bool{
		"\x1b": true, "\x1b\x1b": true, "\x03": true, "hello\x03": true,
		"hello": false, "\x1b[A": false, "\x1bx": false, "\r": false, "": false,
	} {
		if got := leavesConnecting([]byte(keys)); got != want {
			t.Errorf("%q leaves = %v, want %v", keys, got, want)
		}
	}
}

// The machine's surface came up once it took the alternate screen, also where the
// line cuts that in two. The words of a revier that failed before it are none.
func TestThePageKnowsWhetherTheMachinesSurfaceCameUp(t *testing.T) {
	page := &connecting{out: io.Discard}
	for _, w := range []struct {
		greeted bool
		text    string
		cameUp  bool
	}{
		{false, "motd " + alternateScreen, false},
		{true, "revier: no state directory\r\n", false},
		{true, "\x1b[?10", false},
		{true, "49h", true},
		{true, "a row", true},
	} {
		page.greeted.Store(w.greeted)
		if _, err := page.Write([]byte(w.text)); err != nil || page.cameUp() != w.cameUp {
			t.Errorf("after %q: came up %v, %v; want %v", w.text, page.cameUp(), err, w.cameUp)
		}
	}
}
