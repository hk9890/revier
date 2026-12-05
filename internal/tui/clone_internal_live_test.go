//go:build live

// Layer L4 for the clone Enter starts: real git, against local repositories
// only, with mise's trust list in a temporary directory.
package tui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/checkout"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/pkg/revier"
)

// cloning is a model whose clone of a project at path from url has started:
// the model while it runs, and the clone to run.
func cloning(t *testing.T, path, url string) (Model, func() clonedMsg) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("MISE_STATE_DIR", t.TempDir())
	m := onTerminal(t, nil, t.TempDir(), 120, 30)
	m.core.Ledger = ledger.File{}
	m, cmd := m.clone(core.Project{Project: revier.Project{Name: "demo", Path: path, GitURL: url}})
	return m, func() clonedMsg { return cmd().(clonedMsg) }
}

// The surface stays up while a clone runs, and the footer names it; the
// directory is there afterwards. A second clone is refused while one runs.
func TestACloneRunsUnderTheSurfaceAndTheFooterNamesIt(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "origin.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	path := filepath.Join(t.TempDir(), "demo")
	m, run := cloning(t, path, repo)
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "cloning demo") {
		t.Errorf("footer = %q, want the clone named", foot)
	}
	if again, cmd := m.clone(core.Project{Project: revier.Project{Name: "demo", Path: path, GitURL: repo}}); cmd != nil || again.err == nil {
		t.Errorf("second clone: cmd %v, err %v, want it refused", cmd != nil, again.err)
	}
	if msg := run(); msg.err != nil {
		t.Fatalf("clone: %v", msg.err)
	}
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		t.Errorf("no clone at %s: %v", path, err)
	}
}

// Nothing of the clone reaches the screen, so the reason a clone failed has
// to come back in the error.
func TestACloneFailureCarriesGitsReason(t *testing.T) {
	_, run := cloning(t, filepath.Join(t.TempDir(), "demo"), filepath.Join(t.TempDir(), "absent.git"))
	var ce *checkout.CloneError
	if err := run().err; !errors.As(err, &ce) || !strings.Contains(ce.Reason, "fatal:") {
		t.Fatalf("err = %v, want git's own reason in it", err)
	}
}

// A clone ends with the surface: the context WithLife gives ends git, and
// the clone returns, so a quit leaves no git cloning on.
func TestTheCloneEndsWithTheSurface(t *testing.T) {
	bin, dir := t.TempDir(), t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	script := "#!/bin/sh\necho $$ > " + pidFile + ".tmp && mv " + pidFile + ".tmp " + pidFile + "\nexec sleep 600\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	life, end := context.WithCancel(t.Context())
	defer end()
	m := onTerminal(t, nil, t.TempDir(), 120, 30).WithLife(life)
	m.core.Ledger = ledger.File{}
	_, cmd := m.clone(core.Project{Project: revier.Project{Name: "demo", Path: filepath.Join(dir, "demo"), GitURL: filepath.Join(dir, "origin.git")}})
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()

	var pid int
	for deadline := time.Now().Add(10 * time.Second); pid == 0 && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if b, err := os.ReadFile(pidFile); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
	}
	if pid == 0 {
		t.Fatal("the git on PATH never started")
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	end()
	select {
	case msg := <-done:
		if msg.(clonedMsg).err == nil {
			t.Error("the clone the surface ended reported no error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the clone did not end with the surface")
	}
}
