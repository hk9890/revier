package hc_test

import (
	"bytes"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// revierTerminal is a terminal of revier's instance 0123456789abcdef.
func revierTerminal(address, state, reason string) *fakeTerminal {
	return &fakeTerminal{
		Address: address, State: state, Reason: reason, Argv: []string{"/usr/bin/claude", "--resume"},
		Labels: map[string]string{"revier.instance": "0123456789abcdef", "revier.panel": "0"},
	}
}

// A window whose terminal's program ended on its own shows what the program
// left and how it ended, in place of what the attach left on the screen, holds the terminal while it waits for Enter, and
// removes it on Enter.
func TestAWindowHoldsATerminalWhoseProgramEnded(t *testing.T) {
	for _, tc := range []struct {
		name       string
		exit, sig  *int
		wantEnding string
	}{
		{"an exit code", new(3), nil, "[claude exited with code 3; press Enter to close]"},
		{"exit 0", new(0), nil, "[claude exited with code 0; press Enter to close]"},
		{"a signal", nil, new(11), "[claude ended on signal 11; press Enter to close]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, sock := newCore(t)
			c.read = "boom: no such file\n"
			term := revierTerminal("t1", "finished", "exited")
			term.ExitCode, term.Signal = tc.exit, tc.sig
			c.terminals = []*fakeTerminal{term}
			var out bytes.Buffer
			if err := (&hc.Host{Socket: sock}).Hold(t.Context(), "t1", typed(t, "\r"), &out); err != nil {
				t.Fatalf("Hold: %v", err)
			}
			if want := "\x1b[H\x1b[2J\x1b[3Jboom: no such file\r\n" + tc.wantEnding + "\x1b[K"; out.String() != want {
				t.Errorf("the window shows %q, want %q", out.String(), want)
			}
			if labels := c.paramsOf("terminal.label"); len(labels) != 1 || asMap(labels[0]["labels"])["revier.held"] != "1" {
				t.Errorf("labels set = %v, want the terminal marked held", labels)
			}
			if reads := c.paramsOf("terminal.read"); len(reads) != 1 || reads[0]["lines"] != float64(1000) {
				t.Errorf("reads = %v, want one with the history above the screen", reads)
			}
			if records := c.records(); len(records) != 0 {
				t.Errorf("records = %q, want the terminal removed on Enter", records)
			}
		})
	}
}

// A window whose attach showed the output keeps it, colours included: only the
// line hc ended its attach with goes, for how the program ended.
func TestAWindowThatHasTheOutputKeepsIt(t *testing.T) {
	c, sock := newCore(t)
	term := revierTerminal("t1", "finished", "exited")
	term.ExitCode = new(3)
	c.terminals = []*fakeTerminal{term}
	var out bytes.Buffer
	if err := (&hc.Host{Socket: sock}).HoldShown(t.Context(), "t1", typed(t, "\r"), &out); err != nil {
		t.Fatalf("Hold: %v", err)
	}
	if want := "\x1b[A\r\x1b[2K[claude exited with code 3; press Enter to close]\x1b[K"; out.String() != want {
		t.Errorf("the window gets %q, want %q", out.String(), want)
	}
	if records := c.records(); len(records) != 0 || len(c.paramsOf("terminal.label")) != 1 {
		t.Errorf("records = %q, want the terminal held, and removed on Enter", records)
	}
}

// What a program left on the full screen went with the attach, its panic too: it
// takes the screen, and what the window has goes into the scrollback. A terminal
// that only printed more than hc keeps has lines over its screen, and keeps the
// window as it is.
func TestAWindowShowsWhatAFullScreenProgramLeft(t *testing.T) {
	for above, want := range map[string]string{
		"":                 "\x1b[A\r\x1b[2K\x1b[22J\x1b[Hpanic: boom\r\n[claude ended; press Enter to close]\x1b[K",
		"line 1\nline 2\n": "\x1b[A\r\x1b[2K[claude ended; press Enter to close]\x1b[K",
	} {
		c, sock := newCore(t)
		c.above, c.read, c.partly = above, "panic: boom", true
		c.terminals = []*fakeTerminal{revierTerminal("t1", "finished", "exited")}
		var out bytes.Buffer
		if err := (&hc.Host{Socket: sock}).HoldShown(t.Context(), "t1", typed(t, "\r"), &out); err != nil {
			t.Fatalf("Hold: %v", err)
		}
		if out.String() != want {
			t.Errorf("with %q above the screen the window gets %q, want %q", above, out.String(), want)
		}
	}
}

// A core that refuses the read of the screen alone does not close the window.
func TestAWindowStaysWhenItsScreenCannotBeRead(t *testing.T) {
	c, sock := newCore(t)
	c.partly, c.readErr = true, map[string]any{"code": -32000, "message": "busy", "data": map[string]string{"kind": "busy"}}
	c.terminals = []*fakeTerminal{revierTerminal("t1", "finished", "exited")}
	var out bytes.Buffer
	if err := (&hc.Host{Socket: sock}).HoldShown(t.Context(), "t1", typed(t, "\r"), &out); err != nil {
		t.Fatalf("Hold: %v", err)
	}
	if want := "\x1b[A\r\x1b[2K[claude ended; press Enter to close]\x1b[K"; out.String() != want {
		t.Errorf("the window gets %q, want %q", out.String(), want)
	}
}

// A read that fails still shows how the program ended: the window says so under
// what the attach left there, which is all there is of the text.
func TestAWindowWhoseReadFailsStillShowsTheEnd(t *testing.T) {
	c, sock := newCore(t)
	c.readErr = map[string]any{"code": -32000, "message": "busy", "data": map[string]string{"kind": "busy"}}
	term := revierTerminal("t1", "finished", "exited")
	term.ExitCode = new(1)
	c.terminals = []*fakeTerminal{term}
	var out bytes.Buffer
	if err := (&hc.Host{Socket: sock}).Hold(t.Context(), "t1", typed(t, "\n"), &out); err != nil {
		t.Fatalf("Hold: %v", err)
	}
	if want := "\r\n(revier could not read what it left)\r\n[claude exited with code 1; press Enter to close]\x1b[K"; out.String() != want {
		t.Errorf("the window shows %q, want %q", out.String(), want)
	}
}

// A held terminal that revier removes, as a close or a shutdown does, ends
// its window with no Enter.
func TestAHeldWindowEndsWhenRevierRemovesItsTerminal(t *testing.T) {
	c, sock := newCore(t)
	c.terminals = []*fakeTerminal{revierTerminal("t1", "finished", "exited")}
	never := typed(t, "")
	done := make(chan error, 1)
	go func() { done <- (&hc.Host{Socket: sock}).Hold(t.Context(), "t1", never, io.Discard) }()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(5 * time.Second)
	for len(c.paramsOf("terminal.label")) == 0 {
		select {
		case <-tick.C:
		case err := <-done:
			t.Fatalf("Hold returned %v before it held the terminal", err)
		case <-deadline:
			t.Fatal("Hold never labelled the terminal held")
		}
	}
	c.mu.Lock()
	c.terminals = nil
	c.mu.Unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Hold = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the held window still waits after its terminal was removed")
	}
	if rms := c.paramsOf("terminal.rm"); len(rms) != 0 {
		t.Errorf("removed %v, want nothing: the terminal was gone", rms)
	}
}

// A close kills a terminal, a shell hc removes as it exits, and a terminal
// started by hand is the user's: none of them holds the window, and nothing is
// removed, as the close removes its own.
func TestAWindowIsNotHeldAfterACloseAShellsExitOrForAUsersTerminal(t *testing.T) {
	byHand := revierTerminal("t1", "finished", "exited")
	byHand.Labels = map[string]string{}
	for name, terminals := range map[string][]*fakeTerminal{
		"a close":      {revierTerminal("t1", "finished", "killed")},
		"a shell exit": nil,
		"by hand":      {byHand},
	} {
		t.Run(name, func(t *testing.T) {
			c, sock := newCore(t)
			c.terminals = terminals
			var out bytes.Buffer
			if err := (&hc.Host{Socket: sock}).Hold(t.Context(), "t1", typed(t, ""), &out); err != nil || out.Len() != 0 {
				t.Errorf("Hold = %v and showed %q; want not held, nothing shown", err, out.String())
			}
			if len(c.records()) != len(terminals) || len(c.paramsOf("terminal.label")) != 0 {
				t.Errorf("records = %q, labels set %v; want the terminal left as it was", c.records(), c.paramsOf("terminal.label"))
			}
		})
	}
}

// A held terminal is still its workspace's panel, so a press raises the
// workspace and a key in the held window is the workspace's; a finished one no
// window holds is no instance.
func TestInstancesListAHeldTerminal(t *testing.T) {
	c, sock := newCore(t)
	held := revierTerminal("t1", "finished", "exited")
	held.Labels["revier.held"] = "1"
	other := revierTerminal("t2", "finished", "exited")
	other.Labels["revier.instance"] = "fedcba9876543210"
	c.terminals = []*fakeTerminal{held, other}
	got, err := (&hc.Host{Socket: sock}).Instances(t.Context())
	if err != nil || len(got) != 1 || len(got[0].Panels) != 1 || got[0].Panels[0].ID != "t1" {
		t.Fatalf("Instances = %+v, %v; want the held terminal's instance alone", got, err)
	}
	if _, ok := got[0].Panels[0].Vars["revier.held"]; ok {
		t.Errorf("panel vars = %v, want revier's held label left out", got[0].Panels[0].Vars)
	}
}

// A held terminal's panel says that its program ended, and a live one's does
// not: the window stays open over both.
func TestAPanelSaysThatItsProgramEnded(t *testing.T) {
	c, sock := newCore(t)
	held := revierTerminal("t1", "finished", "exited")
	held.Labels["revier.held"] = "1"
	live := revierTerminal("t2", "live", "")
	live.Labels["revier.panel"] = "1"
	c.terminals = []*fakeTerminal{held, live}
	got, err := (&hc.Host{Socket: sock}).Instances(t.Context())
	if err != nil || len(got) != 1 || len(got[0].Panels) != 2 {
		t.Fatalf("Instances = %+v, %v; want one instance of two panels", got, err)
	}
	if panels := got[0].Panels; !panels[0].Ended || panels[1].Ended {
		t.Errorf("ended = %v and %v, want the held panel ended and the live one not", panels[0].Ended, panels[1].Ended)
	}
}

// A window whose core does not answer stays, and says why only once a restart
// would be over; the core that answers next says what became of the terminal.
func TestAWindowWaitsForItsCore(t *testing.T) {
	in, _ := pipe(t)
	for name, terminals := range map[string][]*fakeTerminal{
		"live": {revierTerminal("t1", "live", "")},
		"":     nil,
	} {
		c, sock := newCore(t)
		c.terminals = terminals
		var out bytes.Buffer
		if state, answered := (&hc.Host{Socket: sock}).UntilAnswered(t.Context(), "t1", in, &out); !answered || state != name || out.Len() != 0 {
			t.Errorf("a core that answers: %q, %v and showed %q; want %q, answered, nothing shown", state, answered, out.String(), name)
		}
	}
}

// With no core, an Enter meant for the program closes nothing: only one typed
// after the window said why it waits does. It starts no core, as any hc command
// would.
func TestAWindowWithNoCoreEndsOnTheEnterItAskedFor(t *testing.T) {
	testenv.NoTools(t)
	sock := filepath.Join(t.TempDir(), "s.sock")
	in, keys := pipe(t)
	if _, err := keys.WriteString("\r"); err != nil {
		t.Fatal(err)
	}
	out := &notice{said: make(chan struct{})}
	done := make(chan bool, 1)
	go func() {
		_, answered := (&hc.Host{Socket: sock}).UntilAnswered(t.Context(), "t1", in, out)
		done <- answered
	}()
	select {
	case <-out.said:
	case <-done:
		t.Fatal("the window ended before it said why it waits")
	case <-time.After(5 * time.Second):
		t.Fatal("the window never said why it waits")
	}
	if !strings.Contains(out.String(), "no core running") {
		t.Errorf("the window shows %q, want the reason", out.String())
	}
	// A paste holds an Enter and is none.
	if _, err := keys.WriteString("ls\r"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		t.Fatal("a pasted line closed the window")
	case <-time.After(500 * time.Millisecond):
	}
	if _, err := keys.WriteString("\r"); err != nil {
		t.Fatal(err)
	}
	select {
	case answered := <-done:
		if answered {
			t.Error("the wait was answered with no core")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the window still waits after Enter")
	}
}

// notice is a window that says when something is first shown.
type notice struct {
	mu   sync.Mutex
	b    bytes.Buffer
	said chan struct{}
}

func (n *notice) Write(p []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.b.Len() == 0 {
		close(n.said)
	}
	return n.b.Write(p)
}

func (n *notice) String() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.b.String()
}

func pipe(t *testing.T) (in, keys *os.File) {
	t.Helper()
	in, keys, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close(); _ = keys.Close() })
	return in, keys
}

// typed is a window's input that holds keys and stays open.
func typed(t *testing.T, keys string) *os.File {
	t.Helper()
	in, w := pipe(t)
	if _, err := w.WriteString(keys); err != nil {
		t.Fatal(err)
	}
	return in
}

// A held window that is dismissed while no core answers waits for the next one
// to remove the terminal: left there, the workspace would list it on.
func TestAHeldWindowDismissedWithNoCoreRemovesItsTerminalLater(t *testing.T) {
	sock := socketFile(t)
	c := newFakeCore()
	c.terminals = []*fakeTerminal{revierTerminal("t1", "finished", "exited")}
	first, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	c.serveOn(t, first)
	in, keys := pipe(t)
	done := make(chan error, 1)
	go func() { done <- (&hc.Host{Socket: sock}).Hold(t.Context(), "t1", in, io.Discard) }()
	testenv.Eventually(t, "the terminal is held", func() bool { return len(c.paramsOf("terminal.read")) == 1 })
	_ = first.Close()
	time.Sleep(100 * time.Millisecond)
	if _, err := keys.WriteString("\r"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
		t.Fatal("the window ended before a core removed its terminal")
	case <-time.After(700 * time.Millisecond):
	}
	second, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	c.serveOn(t, second)
	testenv.Eventually(t, "the window ends", func() bool { return len(done) == 1 })
	if got := c.records(); len(got) != 0 {
		t.Errorf("records = %q, want the terminal removed", got)
	}
}

// An Open removes each terminal of revier's that ended over a minute ago,
// which no window took, as with no view or kitty closed; one that ended a
// moment ago waits for its window, one a window holds is the window's, one
// started by hand is the user's, and one on another machine is its revier's.
func TestAnOpenSweepsTheTerminalsNoWindowTook(t *testing.T) {
	c, sock := newCore(t)
	instance := map[string]string{"revier.instance": "0123456789abcdef"}
	old := time.Now().Add(-2 * time.Minute).UnixMilli()
	c.terminals = []*fakeTerminal{
		{Address: "t1", State: "finished", Reason: "exited", FinishedMS: old, Labels: instance},
		{Address: "t2", State: "finished", Reason: "exited", FinishedMS: time.Now().UnixMilli(), Labels: instance},
		{Address: "t3", State: "finished", Reason: "exited", FinishedMS: old, Labels: map[string]string{}},
		{Address: "t4", State: "live", Labels: instance},
		{Address: "t5", State: "finished", Reason: "exited", FinishedMS: old, Labels: map[string]string{"revier.instance": "0123456789abcdef", "revier.held": "1"}},
		{Address: "box/t1", State: "finished", Reason: "exited", FinishedMS: old, Labels: instance},
	}
	c.runs = 5
	if _, err := (&hc.Host{Socket: sock}).Open(t.Context(), revier.Realization{Name: "home", Launch: []string{"sh", "-c", "sleep 30"}}); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if got := c.records(); !slices.Equal(got, []string{"t2", "t3", "t4", "t5", "box/t1", "t6"}) {
		t.Errorf("records = %q, want t1 swept and the rest left", got)
	}
}

// A view's window runs revier's attach, which titles and holds it, when the
// host names revier's binary, with hc by its path and the socket named.
func TestAttachPanelRunsRevierToHoldTheWindow(t *testing.T) {
	dir := hcLink(t)
	t.Setenv("PATH", dir)
	self := filepath.Join(fakeBin(t, "revier"), "revier")
	got, err := (&hc.Host{Socket: "/s.sock", Revier: self}).AttachPanel(revier.TargetRef{Host: "hc", ID: "core1/0123456789abcdef"}, "t7")
	if want := []string{"env", "HC_SOCKET=/s.sock", self, hc.AttachCmd, filepath.Join(dir, "hc"), "t7", "core1/0123456789abcdef"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("AttachPanel = %q, %v; want %q", got, err, want)
	}
	if _, err := (&hc.Host{Socket: "/s.sock", Revier: "/opt/a=b/revier"}).AttachPanel(revier.TargetRef{Host: "hc", ID: "core1/0123456789abcdef"}, "t7"); err == nil {
		t.Error("AttachPanel with a \"=\" in revier's path passed; env would read it as a variable")
	}
	// An upgrade can remove the binary under a running revier: the window
	// then shows the terminal untitled and unheld rather than not at all.
	got, err = (&hc.Host{Socket: "/s.sock", Revier: filepath.Join(t.TempDir(), "gone")}).AttachPanel(revier.TargetRef{Host: "hc", ID: "core1/0123456789abcdef"}, "t7")
	if want := []string{"env", "HC_SOCKET=/s.sock", filepath.Join(dir, "hc"), "attach", "t7"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("AttachPanel with revier gone = %q, %v; want %q", got, err, want)
	}
}

// A window is titled with its panel's title, as one line of plain text, or
// with its program's name, never with the attach command. The program is the
// one hc started, not the foreground, which hc reads too late for a first
// attach. A terminal that is gone titles nothing.
func TestAWindowIsTitledBeforeItsAttach(t *testing.T) {
	for name, tc := range map[string]struct {
		title      string
		foreground map[string]any
		want       string
	}{
		"the panel's title":  {"Claude Code", nil, "Claude Code"},
		"no title":           {"", nil, "claude"},
		"a blank title":      {" \x07\n", nil, "claude"},
		"control characters": {"a\x1b]2;b\x07\nc ä", nil, "a c ä"},
		"another foreground": {"", map[string]any{"pid": 10, "argv": []string{"/usr/bin/ssh", "host"}}, "claude"},
	} {
		t.Run(name, func(t *testing.T) {
			c, sock := newCore(t)
			term := revierTerminal("t1", "live", "")
			term.PID, term.Foreground = 10, tc.foreground
			if tc.title != "" {
				term.Labels["revier.title"] = tc.title
			}
			c.terminals = []*fakeTerminal{term}
			var out bytes.Buffer
			(&hc.Host{Socket: sock}).Title(t.Context(), "t1", &out)
			if want := "\x1b]2;" + tc.want + "\x1b\\"; out.String() != want {
				t.Errorf("the window got %q, want %q", out.String(), want)
			}
		})
	}
	_, sock := newCore(t)
	var out bytes.Buffer
	(&hc.Host{Socket: sock}).Title(t.Context(), "t1", &out)
	if out.Len() != 0 {
		t.Errorf("a terminal that is gone gave the window %q, want nothing", out.String())
	}
}
