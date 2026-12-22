package hc_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// A start waits for the start of another process only as long as its context
// runs, and then fails, starting no core.
func TestACoreStartWaitsForAnotherOnlyWhileItsContextRuns(t *testing.T) {
	stateDir := t.TempDir()
	started := filepath.Join(t.TempDir(), "started")
	testenv.NoTools(t)
	testenv.Tool(t, "herdr-core", ": > "+started+"\nexit 1")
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
