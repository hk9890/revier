//go:build live

// Layer L4 for the runner of a command target: what it reports of a command,
// and what it leaves running, is tested against real sh processes.
package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/testenv"
)

// childOf is the pid a script wrote to file, killed when the test ends.
func childOf(t *testing.T, file string) int {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	return pid
}

// A failed run reports its exit status and the last line it wrote to
// stderr; what it wrote to stdout goes nowhere.
func TestACommandsFailureNamesItsStatusAndItsLastLine(t *testing.T) {
	for name, tc := range map[string]struct {
		script, want string
	}{
		"last line":   {"echo out; echo first >&2; echo 'no page known' >&2; echo >&2; exit 3", "command exited 3: no page known"},
		"no stderr":   {"exit 1", "command exited 1"},
		"redrawn":     {`printf 'progress 10%%\rprogress 100%%\rerror: boom\r' >&2; exit 1`, "command exited 1: error: boom"},
		"long stderr": {"i=0; while [ $i -lt 2000 ]; do echo 'noise noise noise' >&2; i=$((i+1)); done; echo last >&2; exit 2", "command exited 2: last"},
	} {
		t.Run(name, func(t *testing.T) {
			err := runTargetCommand(context.Background(), sh(tc.script), t.TempDir())
			if err == nil || err.Error() != tc.want {
				t.Errorf("run = %v, want %q", err, tc.want)
			}
		})
	}
}

// A run starts in the directory it is given, in a session of its own, with
// the null device on stdin.
func TestACommandRunsInItsDirectoryAndItsOwnSession(t *testing.T) {
	dir := t.TempDir()
	script := `[ "$(pwd -P)" = "$(cd "$1" && pwd -P)" ] || { echo "in $(pwd)" >&2; exit 1; }
set -- $(cat /proc/$$/stat); [ "$6" = "$$" ] || { echo "session $6" >&2; exit 1; }
[ "$(readlink /proc/$$/fd/0)" = /dev/null ] || { echo "stdin $(readlink /proc/$$/fd/0)" >&2; exit 1; }`
	if err := runTargetCommand(context.Background(), sh(script, dir), dir); err != nil {
		t.Error(err)
	}
}

// expiring is a context whose deadline passes when expired closes.
type expiring struct {
	context.Context
	expired chan struct{}
}

func (e expiring) Done() <-chan struct{} { return e.expired }

func (e expiring) Err() error {
	select {
	case <-e.expired:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

// deadlineOnce is a context whose deadline passes once a command has written
// file, however long the machine takes to start it.
func deadlineOnce(t *testing.T, file string) context.Context {
	ctx := expiring{Context: t.Context(), expired: make(chan struct{})}
	go func() {
		defer close(ctx.expired)
		for give := time.Now().Add(20 * time.Second); time.Now().Before(give); time.Sleep(10 * time.Millisecond) {
			if info, err := os.Stat(file); err == nil && info.Size() > 0 {
				return
			}
		}
	}()
	return ctx
}

// The end of the context kills the command alone: a child it detached lives
// on, as a browser it started must.
func TestTheDeadlineKillsTheCommandAndNotItsChild(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child")

	err := runTargetCommand(deadlineOnce(t, pidFile), sh(`sleep 60 >/dev/null 2>&1 & echo $! > "$1"; sleep 60`, pidFile), t.TempDir())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("run = %v, want the deadline", err)
	}
	if err := syscall.Kill(childOf(t, pidFile), 0); err != nil {
		t.Errorf("child: %v, want it alive", err)
	}
}

// A run the deadline ends reports the last line it wrote to stderr after
// the deadline.
func TestTheDeadlineNamesTheLastLine(t *testing.T) {
	said := filepath.Join(t.TempDir(), "said")

	err := runTargetCommand(deadlineOnce(t, said), sh(`echo 'waiting for a lock' >&2; echo > "$1"; exec sleep 60`, said), t.TempDir())
	if !errors.Is(err, context.DeadlineExceeded) || err.Error() != "context deadline exceeded: waiting for a lock" {
		t.Errorf("run = %v, want the deadline and the last line", err)
	}
}

// A child that holds stderr open does not hold the run, and it lives on
// through a write to stderr after the run ended, as a browser that logs
// must. The child waits for the end of the run before it writes.
func TestAChildHoldingStderrDoesNotHoldTheRun(t *testing.T) {
	dir := t.TempDir()
	pidFile, ran, wrote := filepath.Join(dir, "child"), filepath.Join(dir, "ran"), filepath.Join(dir, "wrote")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	err := runTargetCommand(ctx, sh(`(until [ -e "$2" ]; do sleep 0.05; done; echo late >&2; touch "$3"; exec sleep 60) & echo $! > "$1"; exit 0`, pidFile, ran, wrote), t.TempDir())
	pid := childOf(t, pidFile)
	if err != nil || ctx.Err() != nil {
		t.Errorf("run = %v, context %v; want it to end with the command", err, ctx.Err())
	}
	if err := os.WriteFile(ran, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	testenv.Eventually(t, "the child's write after the run", func() bool {
		_, err := os.Stat(wrote)
		return err == nil
	})
	if err := syscall.Kill(pid, 0); err != nil {
		t.Errorf("child: %v, want it alive after its write", err)
	}
}
