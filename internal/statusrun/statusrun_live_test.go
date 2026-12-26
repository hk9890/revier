//go:build live

// Layer L4: the status runner on real sh commands.
package statusrun_test

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/statusrun"
)

func needSh(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not installed")
	}
}

func texts(segs []statusrun.Segment) []string {
	out := make([]string, len(segs))
	for i, s := range segs {
		out[i] = s.Text
	}
	return out
}

// The command runs in dir, with env added to revier's environment.
func TestRunRunsInDirWithEnv(t *testing.T) {
	needSh(t)
	dir := t.TempDir()
	segs, err := statusrun.Run(t.Context(), []string{"sh", "-c", `pwd; echo "$STATUS_TEST"`}, dir, []string{"STATUS_TEST=set"})
	if err != nil || !slices.Equal(texts(segs), []string{dir, "set"}) {
		t.Errorf("Run = %v, %v; want %s and set", texts(segs), err, dir)
	}
}

// A command that fails gives its exit status and the last thing it said on
// standard error.
func TestRunFailsWithWhatTheCommandSaid(t *testing.T) {
	needSh(t)
	_, err := statusrun.Run(t.Context(), []string{"sh", "-c", "echo no token >&2; exit 3"}, "", nil)
	if err == nil || err.Error() != "exit status 3: no token" {
		t.Errorf("Run = %v, want exit status 3: no token", err)
	}
}

// A command that does not answer is ended with every child it started,
// near the timeout: a child that holds the output does not hold the run.
func TestRunEndsAHungCommandAndItsChildren(t *testing.T) {
	needSh(t)
	start := time.Now()
	_, err := statusrun.Run(t.Context(), []string{"sh", "-c", "sleep 60 & sleep 60"}, "", nil)
	took := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "timed out after") {
		t.Errorf("Run = %v, want a timeout", err)
	}
	if took > statusrun.Timeout+30*time.Second {
		t.Errorf("Run took %s, want about %s", took, statusrun.Timeout)
	}
}

// A caller whose context ended gets its own error, not a timeout of the
// command.
func TestRunGivesTheCallersEndAsItsOwn(t *testing.T) {
	needSh(t)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := statusrun.Run(ctx, []string{"sh", "-c", "sleep 60"}, "", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Run = %v, want the caller's deadline", err)
	}
}
