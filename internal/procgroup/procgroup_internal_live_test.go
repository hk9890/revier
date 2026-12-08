//go:build live

package procgroup

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// KillAll ends a command that runs, and the child it started in its group,
// and refuses every later command: revier is ending, and a command started
// now would outlive it.
func TestKillAllEndsTheGroupsThatRunAndRefusesNewOnes(t *testing.T) {
	t.Cleanup(func() {
		groups.Lock()
		defer groups.Unlock()
		groups.ended = false
	})
	pidFile := filepath.Join(t.TempDir(), "child")
	c := exec.Command("sh", "-c", `sleep 300 & echo $! > "$0"; wait`, pidFile)
	ran := make(chan error, 1)
	go func() { ran <- Run(c) }()
	child := waitForPid(t, pidFile)

	KillAll()
	select {
	case err := <-ran:
		if !errors.Is(err, ErrKilled) {
			t.Errorf("Run of a command KillAll ended = %v, want ErrKilled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("KillAll did not end the command")
	}
	waitEnded(t, child, fmt.Sprintf("the command's child %d outlived KillAll", child))
	if err := Run(exec.Command("true")); !errors.Is(err, ErrEnded) || errors.Is(err, ErrKilled) {
		t.Errorf("Run after KillAll = %v, want ErrEnded alone: it never ran", err)
	}
}

// deathPidFile names, in the environment of the test binary started as a
// stand-in for revier, the file its command writes its pid to.
const deathPidFile = "PROCGROUP_TEST_DEATH_PIDFILE"

// The command Run started ends when revier is killed: SIGKILL runs no
// KillAll, and a caller that kills a slow `revier list` at its deadline left
// the listing running. The test binary starts itself as the stand-in for
// revier.
func TestRunEndsTheCommandWhenRevierIsKilled(t *testing.T) {
	if path := os.Getenv(deathPidFile); path != "" {
		_ = Run(exec.Command("sh", "-c", `echo $$ > "$0"; exec sleep 300`, path))
		return
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh on PATH")
	}
	pidFile := filepath.Join(t.TempDir(), "child")
	stand := exec.Command(os.Args[0], "-test.run=^TestRunEndsTheCommandWhenRevierIsKilled$")
	stand.Env = append(os.Environ(), deathPidFile+"="+pidFile)
	if err := stand.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stand.Process.Kill()
		_ = stand.Wait()
	})
	child := waitForPid(t, pidFile)

	if err := stand.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = stand.Wait()
	waitEnded(t, child, fmt.Sprintf("the command %d outlived the revier that was killed", child))
}

// waitForPid is the pid the command wrote to path, once it has.
func waitForPid(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(path)
		if pid, perr := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && perr == nil {
			return pid
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the command did not start its child")
	return 0
}

// waitEnded waits until pid has ended. If it has not ended in time, it kills
// pid and fails the test with failure.
func waitEnded(t *testing.T, pid int, failure string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for alive(pid) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal(failure)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// alive reports a process that runs: a zombie waiting for its new parent to
// reap it has ended.
func alive(pid int) bool {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
	return len(fields) > 0 && fields[0] != "Z"
}
