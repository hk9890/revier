//go:build live

package hc_test

import (
	"bytes"
	"encoding/base64"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// endingPanel opens an instance whose command prints a line and exits 3 once
// the file the test writes exists, and returns it, its panel and that file.
func endingPanel(t *testing.T, h *hc.Host) (revier.TargetRef, revier.PanelID, string) {
	t.Helper()
	c := ctx(t)
	done := filepath.Join(t.TempDir(), "done")
	ref, err := h.Open(c, revier.Realization{Name: "ends", Launch: []string{"sh", "-c", `echo no such config; while [ ! -e "$0" ]; do sleep 0.05; done; exit 3`, done}})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	panel := waitFor(t, h, func(in []revier.Instance) bool { return len(in) == 1 })[0].Panels[0].ID
	return ref, panel, done
}

// endedPanel is endingPanel's instance once its command ended.
func endedPanel(t *testing.T, h *hc.Host) (revier.TargetRef, revier.PanelID) {
	t.Helper()
	ref, panel, done := endingPanel(t, h)
	if err := os.WriteFile(done, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitForRecords(t, ctx(t), h, ref, "finished")
	return ref, panel
}

// A window whose command ended shows what it left and its exit code, though
// the program ended before hc's attach could show it, and removes the
// terminal on Enter.
func TestAWindowShowsWhatAnEndedCommandLeft(t *testing.T) {
	h := world(t)
	ref, panel := endedPanel(t, h)
	keys, shown, ended := viewWindow(t, h, ref, panel)
	testenv.Eventually(t, "the window holds", func() bool {
		return strings.Contains(shown.String(), "[sh exited with code 3; press Enter to close]")
	})
	if !strings.Contains(shown.String(), "no such config") {
		t.Errorf("the window shows %q, want the program's line", shown.String())
	}
	if _, err := io.WriteString(keys, "\r"); err != nil {
		t.Fatal(err)
	}
	ends(t, shown, ended)
	waitForRecords(t, ctx(t), h, ref, "")
}

// A terminal a close ended holds no window.
func TestAClosedTerminalHoldsNoWindow(t *testing.T) {
	h, c := world(t), ctx(t)
	ref, err := h.Open(c, revier.Realization{Name: "home", Launch: []string{"sh", "-c", "exec sleep 30"}})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	panel := waitFor(t, h, func(in []revier.Instance) bool { return len(in) == 1 })[0].Panels[0].ID
	if err := h.ClosePanel(c, ref, panel); err != nil {
		t.Fatalf("ClosePanel: %v", err)
	}
	var out strings.Builder
	if err := h.Hold(c, panel, nil, &out); err != nil || out.Len() != 0 {
		t.Errorf("Hold = %v and showed %q; want not held", err, out.String())
	}
}

// A held terminal is its workspace's panel until revier closes it, as a
// shutdown or a panel close does: the close removes it, and the held window
// ends with no Enter.
func TestAHeldWindowEndsWithTheCloseOfItsTerminal(t *testing.T) {
	h := world(t)
	ref, panel := endedPanel(t, h)
	never, wait, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = never.Close(); _ = wait.Close() }()
	done := make(chan error, 1)
	go func() { done <- h.Hold(ctx(t), panel, never, &bytes.Buffer{}) }()
	got := waitFor(t, h, func(in []revier.Instance) bool { return len(in) == 1 })
	if got[0].Ref != ref || len(got[0].Panels) != 1 || got[0].Panels[0].ID != panel {
		t.Fatalf("Instances = %+v, want the held terminal's instance", got)
	}
	if err := h.ClosePanel(ctx(t), ref, panel); err != nil {
		t.Fatalf("ClosePanel of the held terminal: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Hold = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the held window still waits after the close")
	}
	waitForRecords(t, ctx(t), h, ref, "")
}

// viewWindow runs the panel's window as a view does, on a terminal of its own.
// The test binary is revier here.
func viewWindow(t *testing.T, h *hc.Host, ref revier.TargetRef, panel revier.PanelID) (typed io.Writer, shown *syncBuffer, ended <-chan error) {
	t.Helper()
	script, err := exec.LookPath("script")
	if err != nil {
		t.Skip("script is not installed; the attach needs a terminal")
	}
	h.Revier = os.Args[0]
	argv, err := h.AttachPanel(ref, panel)
	if err != nil {
		t.Fatalf("AttachPanel: %v", err)
	}
	window := windowCmd(script, argv)
	in, err := window.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	shown = &syncBuffer{}
	window.Stdout = shown
	if err := window.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- window.Wait() }()
	t.Cleanup(func() { _ = window.Process.Kill() })
	return in, shown, done
}

// echoing opens an instance whose program prints each line it reads between
// brackets, and returns its panel.
func echoing(t *testing.T, h *hc.Host) (revier.TargetRef, revier.PanelID) {
	t.Helper()
	ref, err := h.Open(ctx(t), revier.Realization{Name: "home", Launch: []string{"sh", "-c", `while read -r l; do echo "<$l>"; done`}})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return ref, waitFor(t, h, func(in []revier.Instance) bool { return len(in) == 1 })[0].Panels[0].ID
}

// answers types line until the window shows what the program made of it: the
// attach takes no input before it runs.
func answers(t *testing.T, typed io.Writer, shown *syncBuffer, line string) {
	t.Helper()
	testenv.Eventually(t, "the program answers "+line+" in the window", func() bool {
		if strings.Contains(shown.String(), "<"+line+">") {
			return true
		}
		_, _ = io.WriteString(typed, line+"\r")
		time.Sleep(200 * time.Millisecond)
		return strings.Contains(shown.String(), "<"+line+">")
	})
}

func stillOpen(t *testing.T, shown *syncBuffer, ended <-chan error) {
	t.Helper()
	select {
	case err := <-ended:
		t.Fatalf("the window ended: %v; it showed %q", err, shown.String())
	case <-time.After(500 * time.Millisecond):
	}
}

func ends(t *testing.T, shown *syncBuffer, ended <-chan error) {
	t.Helper()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatalf("the window still runs; it showed %q", shown.String())
	}
}

// A restart of the core, as an update of hc makes, ends every attach and no
// program: the window attaches again, to the same program, and says to the view
// that its attach is a new one.
func TestAWindowAttachesAgainAfterTheCoreRestarts(t *testing.T) {
	h := world(t)
	ref, panel := echoing(t, h)
	typed, shown, ended := viewWindow(t, h, ref, panel)
	answers(t, typed, shown, "before")
	was, err := h.CorePID(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"after", "again"} {
		if out, err := exec.CommandContext(ctx(t), hcPath(t), "server", "restart").CombinedOutput(); err != nil {
			t.Fatalf("hc server restart: %v: %s", err, out)
		}
		testenv.Eventually(t, "another core answers", func() bool {
			pid, err := h.CorePID(ctx(t))
			if err != nil || pid == was {
				return false
			}
			was = pid
			return true
		})
		stillOpen(t, shown, ended)
		answers(t, typed, shown, line)
	}
	if got := attachedIn(shown.String()); len(got) != 4 || got[0] != "0" || got[1] == "0" || got[2] != "0" || got[3] == "0" {
		t.Errorf("the window marked its attaches %q, want none, a time, none, a time", got)
	}
}

// attachedIn is each value of revier.AttachedVar a window's output sets.
func attachedIn(output string) []string {
	var values []string
	for _, m := range regexp.MustCompile("SetUserVar="+revier.AttachedVar+"=([^\x07]*)").FindAllStringSubmatch(output, -1) {
		v, _ := base64.StdEncoding.DecodeString(m[1])
		values = append(values, string(v))
	}
	return values
}

// "hc server stop" ends every program, and no core answers for them: the window
// waits and starts none, as any hc command would. The next core says that the
// terminal ended, and the window ends.
func TestAWindowWaitsForTheNextCoreAndStartsNone(t *testing.T) {
	h := world(t)
	ref, panel := echoing(t, h)
	typed, shown, ended := viewWindow(t, h, ref, panel)
	answers(t, typed, shown, "before")
	stopUnheard(t, h)
	testenv.Eventually(t, "the window says why it waits", func() bool {
		return strings.Contains(shown.String(), "attaches again once hc answers")
	})
	if _, err := h.CorePID(ctx(t)); err == nil {
		t.Error("a core answers; want none started")
	}
	stillOpen(t, shown, ended)
	if _, err := h.Open(ctx(t), revier.Realization{Name: "other", Launch: []string{"sh", "-c", "exec sleep 30"}}); err != nil {
		t.Fatalf("Open: %v", err)
	}
	ends(t, shown, ended)
}

// Nothing but the end of its terminal closes a window whose core answers: not
// hc's detach key, and not an attach that is killed. A close of the panel does.
func TestAWindowEndsWithItsTerminalAndNotWithItsAttach(t *testing.T) {
	h := world(t)
	ref, panel := echoing(t, h)
	typed, shown, ended := viewWindow(t, h, ref, panel)
	answers(t, typed, shown, "before")
	if _, err := io.WriteString(typed, "\x1c"); err != nil {
		t.Fatal(err)
	}
	stillOpen(t, shown, ended)
	answers(t, typed, shown, "detached")
	if err := syscall.Kill(attachOn(t, h.Socket), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	stillOpen(t, shown, ended)
	answers(t, typed, shown, "killed")
	if err := h.ClosePanel(ctx(t), ref, panel); err != nil {
		t.Fatalf("ClosePanel: %v", err)
	}
	ends(t, shown, ended)
}

// A key that a terminal makes a signal of is the program's: typed while no
// attach runs, it is dropped and ends nothing.
func TestAKeyThatSendsASignalClosesNoWaitingWindow(t *testing.T) {
	h := world(t)
	ref, panel := echoing(t, h)
	typed, shown, ended := viewWindow(t, h, ref, panel)
	answers(t, typed, shown, "before")
	stopUnheard(t, h)
	testenv.Eventually(t, "the window says why it waits", func() bool {
		return strings.Contains(shown.String(), "attaches again once hc answers")
	})
	for _, key := range []string{"\x03", "\x04", "\x1c", "\x1a"} {
		if _, err := io.WriteString(typed, key); err != nil {
			t.Fatal(err)
		}
		stillOpen(t, shown, ended)
	}
	// The window takes an Enter alone. On a busy machine it can read this one
	// together with the key before it, as a pasted text, so Enter is typed until
	// the window ends.
	testenv.Eventually(t, "Enter closes the window", func() bool {
		_, _ = io.WriteString(typed, "\r")
		select {
		case <-ended:
			return true
		case <-time.After(500 * time.Millisecond):
			return false
		}
	})
}

// stopUnheard stops the core with its socket moved away first, so no window
// reaches it as it stops: a stopping core says that each terminal ended until it
// has synced its state to the disk. A window that asks before that ends, as it
// should, and a slow disk gives it the time to, where the test needs a window
// that waits for a core.
func stopUnheard(t *testing.T, h *hc.Host) {
	t.Helper()
	away := h.Socket + ".away"
	if err := os.Rename(h.Socket, away); err != nil {
		t.Fatal(err)
	}
	stop(&hc.Host{Socket: away})
}

// attachOn is the pid of the hc attach on the test's own core: the user's hc
// runs attaches of the same addresses.
func attachOn(t *testing.T, socket string) int {
	t.Helper()
	dirs, err := filepath.Glob("/proc/[0-9]*")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range dirs {
		argv, _ := os.ReadFile(filepath.Join(dir, "cmdline"))
		env, _ := os.ReadFile(filepath.Join(dir, "environ"))
		if args := strings.Split(string(argv), "\x00"); len(args) > 1 && args[1] == "attach" && strings.Contains(string(env), "HC_SOCKET="+socket+"\x00") {
			pid, err := strconv.Atoi(filepath.Base(dir))
			if err != nil {
				t.Fatal(err)
			}
			return pid
		}
	}
	t.Fatal("no attach runs on the test's core")
	return 0
}

// On a core whose state was wiped an address names another terminal: a window
// of the one before ends, and never shows the program there.
func TestAWindowNeverAttachesAnotherTerminalOfItsAddress(t *testing.T) {
	h := world(t)
	ref, panel := echoing(t, h)
	_, shown, ended := viewWindow(t, h, revier.TargetRef{Host: ref.Host, ID: "another" + ref.ID}, panel)
	ends(t, shown, ended)
	if strings.Contains(shown.String(), "\x1b[2J") {
		t.Errorf("the window drew the other terminal: %q", shown.String())
	}
	waitForRecords(t, ctx(t), h, ref, "live")
}

// A finished terminal no window took is removed by the next sweep once a
// minute has passed since its end, by the time the core records.
func TestASweepRemovesAnEndedTerminalAfterAMinute(t *testing.T) {
	h := world(t)
	ref, _ := endedPanel(t, h)
	c := ctx(t)
	if err := h.Sweep(c, time.Now()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	waitForRecords(t, c, h, ref, "finished")
	if err := h.Sweep(c, time.Now().Add(2*time.Minute)); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	waitForRecords(t, c, h, ref, "")
}

// A view's window, on a terminal of its own, attaches the panel while its
// command runs; once the command ends the window shows what it left and its
// exit code, its workspace still lists it, and it stays until Enter. The test
// binary is revier here.
func TestAViewsWindowIsHeldUntilEnterOnceItsCommandEnds(t *testing.T) {
	script, err := exec.LookPath("script")
	if err != nil {
		t.Skip("script is not installed; the attach needs a terminal")
	}
	h, c := world(t), ctx(t)
	h.Revier = os.Args[0]
	ref, panel, done := endingPanel(t, h)
	argv, err := h.AttachPanel(ref, panel)
	if err != nil {
		t.Fatalf("AttachPanel: %v", err)
	}
	window := windowCmd(script, argv)
	enter, err := window.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var shown syncBuffer
	window.Stdout = &shown
	if err := window.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- window.Wait() }()
	t.Cleanup(func() { _ = window.Process.Kill() })

	time.Sleep(time.Second)
	if err := os.WriteFile(done, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	const held = "[sh exited with code 3; press Enter to close]"
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(shown.String(), held) {
		select {
		case err := <-ended:
			t.Fatalf("the window ended unheld: %v; it showed %q", err, shown.String())
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatalf("the window never held; it showed %q", shown.String())
		}
	}
	if strings.Count(shown.String(), "no such config") != 1 {
		t.Errorf("the held window got %q, want the command's line once", shown.String())
	}
	if got, err := h.Instances(c); err != nil || len(got) != 1 || got[0].Ref != ref {
		t.Errorf("Instances while held = %+v, %v; want the workspace", got, err)
	}
	select {
	case err := <-ended:
		t.Fatalf("the held window ended before Enter: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	if _, err := enter.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the held window still runs after Enter")
	}
	waitForRecords(t, c, h, ref, "")
}

// syncBuffer is a buffer a process writes and a test reads at once.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// A window shows the panel's title until its program's own, which hc sends
// again at the attach, replaces it, and the terminal's title stays the
// program's. The test binary is revier here.
func TestAViewsWindowIsTitledUntilItsProgramTitlesIt(t *testing.T) {
	script, err := exec.LookPath("script")
	if err != nil {
		t.Skip("script is not installed; the attach needs a terminal")
	}
	for name, tc := range map[string]struct{ run, own, shown string }{
		"a program that titles":   {`printf '\033]2;its own\007'; exec sleep 30`, "its own", "its own"},
		"a program that does not": {"exec sleep 30", "", "the panel"},
	} {
		t.Run(name, func(t *testing.T) {
			h, c := world(t), ctx(t)
			h.Revier = os.Args[0]
			if _, err := h.Open(c, revier.Realization{Name: "home", Panels: []revier.PanelSpec{
				{Kind: revier.PanelAgent, Title: "the panel", Command: []string{"sh", "-c", tc.run}},
			}}); err != nil {
				t.Fatalf("Open: %v", err)
			}
			titled := func(in []revier.Instance) bool { return len(in) == 1 && in[0].Panels[0].Title == tc.own }
			argv, err := h.AttachPanel(revier.TargetRef{}, waitFor(t, h, titled)[0].Panels[0].ID)
			if err != nil {
				t.Fatalf("AttachPanel: %v", err)
			}
			window := windowCmd(script, argv)
			if _, err := window.StdinPipe(); err != nil {
				t.Fatal(err)
			}
			var shown syncBuffer
			window.Stdout = &shown
			if err := window.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = window.Process.Kill(); _ = window.Wait() })
			// hc's attach clears the screen as it first draws, and sends the
			// program's title in the same paint.
			deadline := time.Now().Add(10 * time.Second)
			var titles []string
			for !strings.Contains(shown.String(), "\x1b[2J") || len(titles) == 0 || titles[len(titles)-1] != tc.shown {
				if time.Now().After(deadline) {
					t.Fatalf("the window was titled %q in %q, want %q last", titles, shown.String(), tc.shown)
				}
				time.Sleep(50 * time.Millisecond)
				titles = titlesIn(shown.String())
			}
			if titles[0] != "the panel" {
				t.Errorf("the window was titled %q, want the panel's title first", titles)
			}
			time.Sleep(300 * time.Millisecond)
			if titles = titlesIn(shown.String()); titles[len(titles)-1] != tc.shown {
				t.Errorf("the window was titled %q, want %q to stay", titles, tc.shown)
			}
			if in, err := h.Instances(c); err != nil || !titled(in) {
				t.Errorf("Instances = %+v, %v; want the terminal's title still %q: the window's is not hc's", in, err, tc.own)
			}
		})
	}
}

// titlesIn is each title a window's output sets, in order.
func titlesIn(output string) []string {
	var titles []string
	for _, m := range regexp.MustCompile("\x1b\\][02];([^\x07\x1b]*)").FindAllStringSubmatch(output, -1) {
		titles = append(titles, m[1])
	}
	return titles
}
