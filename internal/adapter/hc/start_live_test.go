//go:build live

// Layer L4: how Open starts a core through "hc server start", with an sh
// script in hc's place and a core the test serves itself.
package hc_test

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// "hc server start" can exit 0 while the core it started still holds its
// stderr: the start worked, and does not wait for the core.
func TestAStartThatExitedWhileTheCoreHoldsStderrWorked(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skipf("sleep: %v", err)
	}
	bin := t.TempDir()
	started := filepath.Join(bin, "started")
	script := "#!/bin/sh\n" + sleep + " 2 >&2 &\n: > " + started + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "herdr-core"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("REVIER_STATE_HOME", t.TempDir())
	// Named after the test, cut short: a Unix socket path longer than 107
	// bytes cannot be bound, and t.TempDir carries the test's whole name.
	dir, err := os.MkdirTemp("", "rvhc-"+testenv.ShortName(t)+"-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s.sock")
	c := newFakeCore()
	// The core answers once the start ran, as hc's does.
	listening := make(chan net.Listener, 1)
	go func() {
		defer close(listening)
		for {
			if _, err := os.Stat(started); err == nil {
				break
			}
			select {
			case <-t.Context().Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
		l, err := net.Listen("unix", sock)
		if err != nil {
			return
		}
		listening <- l
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go c.serve(conn)
		}
	}()
	t.Cleanup(func() {
		if l, ok := <-listening; ok {
			_ = l.Close()
		}
	})
	if _, err := (&hc.Host{Socket: sock}).Open(t.Context(), revier.Realization{Name: "home"}); err != nil {
		t.Errorf("Open = %v, want the started core to open the instance", err)
	}
}

// A start that fails is reported with what "hc server start" said, not as a
// socket the core answers elsewhere. What it said stays in a file under
// revier's state directory, which the next start empties.
func TestAFailedCoreStartGivesWhatHcSaid(t *testing.T) {
	dir := t.TempDir()
	write := func(said string) {
		script := "#!/bin/sh\necho '" + said + "' >&2\nexit 1\n"
		if err := os.WriteFile(filepath.Join(dir, "herdr-core"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stateDir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("REVIER_STATE_HOME", stateDir)
	h := &hc.Host{Socket: filepath.Join(t.TempDir(), "none.sock")}

	write("hc: cannot start core: no room")
	_, err := h.Open(t.Context(), revier.Realization{Name: "home"})
	if err == nil || !strings.Contains(err.Error(), "hc: cannot start core: no room") || strings.Contains(err.Error(), "HC_SOCKET") {
		t.Errorf("Open = %v, want hc's own reason and no socket hint", err)
	}
	write("second")
	if _, err := h.Open(t.Context(), revier.Realization{Name: "home"}); err == nil || strings.Contains(err.Error(), "no room") {
		t.Errorf("second Open = %v, want what the second start said alone", err)
	}
	if said, err := os.ReadFile(filepath.Join(stateDir, "hc-server-start.log")); err != nil || string(said) != "second\n" {
		t.Errorf("start log = %q, %v; want what the last start said alone", said, err)
	}
}

// A start waits for the start of another process only as long as its context
// runs, and then fails, starting no core.
func TestACoreStartWaitsForAnotherOnlyWhileItsContextRuns(t *testing.T) {
	bin, stateDir := t.TempDir(), t.TempDir()
	started := filepath.Join(bin, "started")
	if err := os.WriteFile(filepath.Join(bin, "herdr-core"), []byte("#!/bin/sh\n: > "+started+"\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("REVIER_STATE_HOME", stateDir)
	other, _, err := fsutil.Lock(t.Context(), filepath.Join(stateDir, "hc-server-start.log"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	// The other start ends well after this one's deadline, so a wait that
	// ignores the deadline fails the test and does not hang it.
	release := time.AfterFunc(2*time.Second, func() { fsutil.Unlock(other) })
	defer func() {
		if release.Stop() {
			fsutil.Unlock(other)
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	h := &hc.Host{Socket: filepath.Join(t.TempDir(), "none.sock")}
	begin := time.Now()
	if _, err := h.Open(ctx, revier.Realization{Name: "home"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Open = %v, want it failed at its deadline", err)
	}
	if took := time.Since(begin); took > time.Second {
		t.Errorf("Open took %v, want it over at its deadline of 100ms", took)
	}
	if _, err := os.Stat(started); !os.IsNotExist(err) {
		t.Errorf("the start ran: err = %v, want no core started", err)
	}
}

// Two starts at the same time, by two revier processes or one, each report
// what their own "hc server start" said: the second does not empty the start
// log before the first has read it back.
func TestTwoFailedCoreStartsAtOnceEachGiveTheirOwnReason(t *testing.T) {
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skipf("sleep: %v", err)
	}
	dir := t.TempDir()
	script := "#!/bin/sh\necho \"said $$\" >&2\n" + sleep + " 0.3\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "herdr-core"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("REVIER_STATE_HOME", t.TempDir())
	h := &hc.Host{Socket: filepath.Join(t.TempDir(), "none.sock")}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { _, errs[i] = h.Open(t.Context(), revier.Realization{Name: "home"}) })
	}
	wg.Wait()
	for _, err := range errs {
		if err == nil || strings.Count(err.Error(), "said ") != 1 {
			t.Fatalf("Open = %v, want the reason of one start", err)
		}
	}
	if errs[0].Error() == errs[1].Error() {
		t.Errorf("both Opens = %v, want each its own start's reason", errs[0])
	}
}
