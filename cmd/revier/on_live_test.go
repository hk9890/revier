//go:build live

package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/adapter/relay"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/shell"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// farMachine makes the scratch world the machine "box", which a stand-in ssh
// reaches: it carries the socket by a link and runs the command here, with a
// login shell that keeps the test's PATH. The desktop is a view that opens no
// window. While the file it returns as down is there, box does not answer.
func farMachine(t *testing.T) (desktop *hosttest.FakeView, down string) {
	t.Helper()
	scratch(t)
	bin := t.TempDir()
	down = filepath.Join(bin, "down")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, filepath.Join(bin, "revier")); err != nil {
		t.Fatal(err)
	}
	loginShell := filepath.Join(bin, "loginsh")
	if err := os.WriteFile(loginShell, []byte("#!/bin/sh\nshift\nexec sh -c \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.Tool(t, "loginctl", "echo Linger=yes")
	testenv.Tool(t, "ssh", "[ -e "+shell.Quote(down)+" ] && { echo 'ssh: connect to host box port 22: Connection timed out' >&2; exit 255; }\n"+
		"while [ \"$1\" != -- ]; do case $1 in LocalCommand=*) sh -c \"${1#*=}\";; esac; [ \"$1\" = -R ] && ln -s \"${2#*:}\" \"${2%%:*}\"; shift; done\n"+
		"PATH="+shell.Quote(bin)+":$PATH SHELL="+shell.Quote(loginShell)+" sh -c \"$3\"")
	desktop = hosttest.NewView("kitty")
	real, sockets := desktopFor, farSockets
	farSockets = testenv.SocketDir(t)
	desktopFor = func(_ context.Context, host string) (*relay.Desktop, error) {
		return &relay.Desktop{Machine: host, View: desktop}, nil
	}
	t.Cleanup(func() { desktopFor, farSockets = real, sockets })
	return desktop, down
}

// The other machine's revier runs the command, its hc the programs, and this
// desktop shows them: opened once, raised after, closed with a shutdown.
func TestACommandOnAnotherMachineDrawsItsWindowsHere(t *testing.T) {
	desktop, _ := farMachine(t)
	capture(t, "--on", "box", "open", "demo")
	if len(desktop.Opened) != 1 || desktop.Opened[0].Title != "box: home" || !strings.HasPrefix(desktop.Opened[0].ID, "@box/") {
		t.Fatalf("opened %+v, want the workspace of box", desktop.Opened)
	}
	if len(liveView.Opened) != 0 {
		t.Errorf("box drew %+v on its own desktop", liveView.Opened)
	}
	before := workspaces(t)
	capture(t, "--on", "box", "open", "demo")
	if len(desktop.Opened) != 1 || workspaces(t) != before {
		t.Errorf("a second open opened %+v over %q, want the same workspace", desktop.Opened, workspaces(t))
	}
	if got := capture(t, "--on", "box", "list"); !strings.Contains(got, "demo") || !strings.Contains(got, "second") {
		t.Errorf("list = %q, want the projects of box", got)
	}
}

// A connection that ended before the revier there came up leaves its socket: the
// next one removes it, and not that of a connection made a moment ago, nor
// another socket of revier's.
func TestTheNextConnectionRemovesASocketThatWasLeft(t *testing.T) {
	farMachine(t)
	old, young, popup := farSocket(farSockets, "0123456789abcdef"), farSocket(farSockets, "fedcba9876543210"), farSocket(farSockets, "popup")
	for _, path := range []string{old, young, popup} {
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path})
		if err != nil {
			t.Fatal(err)
		}
		ln.SetUnlinkOnClose(false)
		_ = ln.Close()
	}
	long := time.Now().Add(-time.Hour)
	for _, path := range []string{old, popup} {
		if err := os.Chtimes(path, long, long); err != nil {
			t.Fatal(err)
		}
	}
	capture(t, "--on", "box", "list")
	if _, err := os.Lstat(old); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the old socket: %v, want it gone", err)
	}
	for _, path := range []string{young, popup} {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("%s: %v, want it left", path, err)
		}
	}
}

// A command that fails there has said why, and its status is this one's.
func TestAFailureOnAnotherMachineKeepsItsWordsAndStatus(t *testing.T) {
	farMachine(t)
	said, err := stderrOf(t, func() error { return run(io.Discard, []string{"--on", "box", "go", "nothing", "-p", "demo"}) })
	status, say := outcome(err)
	if status != 1 || say || !strings.Contains(said, "nothing") {
		t.Errorf("status %d, say %v, stderr %q; want box's own words once", status, say, said)
	}
}

// What stands in the way is told in one line, before any window opens.
func TestAMachineThatCannotBeWorkedOnSaysWhy(t *testing.T) {
	desktop, down := farMachine(t)
	refused := func(want string, args ...string) {
		t.Helper()
		said, err := stderrOf(t, func() error { return run(io.Discard, append([]string{"--on", "box"}, args...)) })
		if err == nil || !strings.Contains(err.Error(), want) || said != "" {
			t.Errorf("--on box %q = %v, and wrote %q; want %q alone", args, err, said, want)
		}
	}
	refused("runs on the desktop it is for", "popup")
	testenv.Tool(t, "loginctl", "echo Linger=no; echo Display=7; echo Type=tty")
	refused("enable-linger", "open", "demo")
	if err := os.WriteFile(down, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	refused("no answer on port 22", "open", "demo")
	if len(desktop.Opened) != 0 {
		t.Errorf("opened %+v, want nothing", desktop.Opened)
	}
}

// A visit that the machine refused ends with a status that says the machine
// answers, and why it could not be shown, and one that ssh failed with neither.
func TestAVisitSaysWhetherTheMachineAnswered(t *testing.T) {
	_, down := farMachine(t)
	ends := func(name string, want int, words string) {
		t.Helper()
		err := cmdVisit(io.Discard, []string{"box", "terminal"}, strings.NewReader(""))
		if status, say := outcome(err); status != want || !say || !strings.Contains(err.Error(), words) {
			t.Errorf("%s: status %d, say %v, %v; want %d and %q", name, status, say, err, want, words)
		}
	}
	testenv.Tool(t, "loginctl", "echo Linger=no; echo Display=7; echo Type=tty")
	ends("no linger", tui.FailedThere, "enable-linger")
	testenv.Tool(t, "loginctl", "echo Linger=yes")

	if err := os.Remove(filepath.Join(filepath.Dir(down), "revier")); err != nil {
		t.Fatal(err)
	}
	testenv.Tool(t, "revier", "echo 'revier: the reviers do not match' >&2; exit 1")
	ends("another relay", tui.FailedThere, "do not match")
	testenv.Tool(t, "revier", "echo 'revier: command not found' >&2; exit 127")
	ends("no revier", tui.NoRevierThere, "no revier on the PATH")

	if err := os.WriteFile(down, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ends("no answer", 1, "no answer on port 22")
}

// A visit whose line is lost says whether the machine's surface came up before: the
// revier there answers first and can end with no surface drawn. The stand-in ssh
// gives it no terminal, so what a surface writes as it comes up is echoed.
func TestAVisitWhoseLineIsLostSaysWhetherItsSurfaceCameUp(t *testing.T) {
	_, down := farMachine(t)
	if err := os.Remove(filepath.Join(filepath.Dir(down), "revier")); err != nil {
		t.Fatal(err)
	}
	master, tty, err := openTerminal()
	if err != nil {
		t.Skip("no terminal here:", err)
	}
	stdin := os.Stdin
	os.Stdin = tty
	t.Cleanup(func() { os.Stdin = stdin; _ = tty.Close(); _ = master.Close() })
	go func() { _, _ = io.Copy(io.Discard, master) }()
	for surface, want := range map[string]int{"": 1, "printf '\\033[?1049h'; ": tui.LostThere} {
		testenv.Tool(t, "revier", shell.Quote(os.Args[0])+" \"$@\"; "+surface+"exit 255")
		err := cmdVisit(tty, []string{"box", "terminal"}, strings.NewReader(""))
		if status, say := outcome(err); status != want || !say || !strings.Contains(err.Error(), "the connection ended") {
			t.Errorf("surface %q: status %d, say %v, %v; want %d and the reason", surface, status, say, err, want)
		}
	}
}

// farWindowOf runs the window of the panel here on a terminal of its own, over
// the stand-in ssh.
func farWindowOf(t *testing.T, ref revier.TargetRef, panel revier.PanelID) (keys io.Writer, shown *lockedBuffer, ended <-chan error) {
	t.Helper()
	script, err := exec.LookPath("script")
	if err != nil {
		t.Skip("script is not installed; the window needs a terminal")
	}
	argv, err := farTerminals{host: "box", self: os.Args[0]}.AttachPanel(ref, panel)
	if err != nil {
		t.Fatal(err)
	}
	words := make([]string, len(argv))
	for i, a := range argv {
		words[i] = shell.Quote(a)
	}
	c := exec.Command(script, "-qec", strings.Join(words, " "), "/dev/null")
	in, err := c.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	shown = &lockedBuffer{}
	c.Stdout = shown
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	t.Cleanup(func() { _ = c.Process.Kill() })
	return in, shown, done
}

// A window of another machine outlives its line: it says that the line is lost
// and why, and that Enter tries now, drops what is typed meanwhile, and shows the same program again once
// the machine answers. It ends with its terminal alone.
func TestAWindowOfAnotherMachineOutlivesItsLine(t *testing.T) {
	_, down := farMachine(t)
	h := &hc.Host{Socket: liveSocket}
	ref, err := h.Open(t.Context(), revier.Realization{Name: "echo", Launch: []string{"sh", "-c", `while read -r l; do echo "<$l>"; done`}})
	if err != nil {
		t.Fatal(err)
	}
	panel := instance(t, "echo").Panels[0].ID
	keys, shown, ended := farWindowOf(t, ref, panel)
	answers := func(line string) {
		t.Helper()
		testenv.Eventually(t, "the program answers "+line, func() bool {
			_, _ = io.WriteString(keys, line+"\r")
			time.Sleep(200 * time.Millisecond)
			return strings.Contains(shown.String(), "<"+line+">")
		})
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("shown %q", shown.String())
		}
	})
	answers("before")
	if err := os.WriteFile(down, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("pkill", "-KILL", "-f", "_terminal 1 "+panel.String()+" "+ref.ID).CombinedOutput(); err != nil {
		t.Fatalf("pkill: %v: %s", err, out)
	}
	testenv.Eventually(t, "the window says that box does not answer", func() bool {
		return strings.Contains(shown.String(), "The connection to box is lost") && strings.Contains(shown.String(), "no answer on port 22") &&
			strings.Contains(shown.String(), "Enter tries now")
	})
	if _, err := io.WriteString(keys, "dropped\x03\x04"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := os.Remove(down); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(keys, "\r"); err != nil {
		t.Fatal(err)
	}
	answers("after")
	if strings.Contains(shown.String(), "<dropped") {
		t.Error("what was typed with no line reached the program")
	}
	select {
	case err := <-ended:
		t.Fatalf("the window ended with its program alive: %v", err)
	default:
	}
	if err := h.ClosePanel(t.Context(), ref, panel); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatalf("the window outlives its terminal; it shows %q", shown.String())
	}
}
