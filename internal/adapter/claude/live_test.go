//go:build live

// Layer L4: the listing command as a real process, with a fake claude first
// on PATH.
package claude_test

import (
	"context"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/adapter/claude"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// hungClaude puts a claude first on PATH that never answers, with a child
// that keeps its stdout open.
func hungClaude(t *testing.T) {
	t.Helper()
	testenv.Tool(t, "claude", "sleep 30 &\nsleep 30")
}

// A claude whose child keeps stdout open past the deadline does not hold the
// probe: Inspect returns soon after the context ends, and the next Inspect is
// not left waiting on the lock.
func TestInspectReturnsWhenAChildOfClaudeHoldsItsOutput(t *testing.T) {
	hungClaude(t)
	p := &claude.Probe{SessionsDir: t.TempDir()}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := p.Inspect(ctx, revier.Panel{PID: 101}); err == nil {
		t.Fatal("Inspect returned no error")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("Inspect took %v, want it back within a few seconds of its deadline", took)
	}
}

// A caller with no deadline of its own still gets an answer: the listing has
// its own bound.
func TestInspectReturnsWithoutADeadlineOfItsCaller(t *testing.T) {
	hungClaude(t)
	p := &claude.Probe{SessionsDir: t.TempDir()}

	start := time.Now()
	if _, err := p.Inspect(context.Background(), revier.Panel{PID: 101}); err == nil {
		t.Fatal("Inspect returned no error")
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("Inspect took %v, want the listing's own bound", took)
	}
}

// A listing that fails says what claude wrote to stderr after its exit, and
// ends at the exit when claude wrote nothing.
func TestAFailedListingSaysWhatClaudeWrote(t *testing.T) {
	for body, want := range map[string]string{
		"echo 'not logged in' >&2\nexit 1": "claude agents --json: exit status 1: not logged in",
		"exit 3":                           "claude agents --json: exit status 3",
	} {
		testenv.Tool(t, "claude", body)
		p := &claude.Probe{SessionsDir: t.TempDir()}
		if _, err := p.Inspect(t.Context(), revier.Panel{PID: 101}); err == nil || err.Error() != want {
			t.Errorf("Inspect with a claude that runs %q = %v, want %q", body, err, want)
		}
	}
}

// The listing runs in a process group of its own.
func TestTheListingRunsInAProcessGroupOfItsOwn(t *testing.T) {
	p := &claude.Probe{SessionsDir: t.TempDir()}
	testenv.OwnGroup(t, "claude", func() { _, _ = p.Inspect(context.Background(), revier.Panel{PID: 101}) })
}
