//go:build live

// Layer L4 for the lock around a clone: scripts named git and mise first on
// PATH, and the lock files of a real ledger.
package app_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// Two clones of one project at once run git once. The second waits until mise
// trusts the checkout, and uses it.
func TestASecondCloneWaitsForTheFirstAndUsesItsCheckout(t *testing.T) {
	sync := t.TempDir()
	t.Setenv("SYNC", sync)
	testenv.Tool(t, "git", "for last; do :; done\necho run >> \"$SYNC/runs\"\nmkdir \"$last\"")
	testenv.Tool(t, "mise", "touch \"$SYNC/trusting\"\nwhile [ ! -e \"$SYNC/go\" ]; do sleep 0.02; done")
	exists := func(name string) bool { _, err := os.Stat(filepath.Join(sync, name)); return err == nil }
	l := ledger.File{Root: t.TempDir()}
	p := revier.Project{Name: "demo", Path: filepath.Join(t.TempDir(), "demo"), GitURL: "/srv/git/demo.git"}
	type result struct {
		cloned bool
		err    error
	}
	clone := func() <-chan result {
		done := make(chan result, 1)
		go func() {
			cloned, err := app.Clone(t.Context(), l, p, io.Discard)
			done <- result{cloned, err}
		}()
		return done
	}

	first := clone()
	testenv.Eventually(t, "mise trusting the checkout", func() bool { return exists("trusting") })
	if !l.Cloning(p.Path) {
		t.Error("the lock is free while mise trusts the checkout")
	}
	second := clone()
	select {
	case r := <-second:
		t.Fatalf("the second clone ended before the first: %+v", r)
	case <-first:
		t.Fatal("the first clone ended before mise")
	default:
	}
	if err := os.WriteFile(filepath.Join(sync, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if r := <-first; !r.cloned || r.err != nil {
		t.Errorf("first = %+v, want the clone", r)
	}
	if r := <-second; r.cloned || r.err != nil {
		t.Errorf("second = %+v, want the checkout of the first", r)
	}
	if runs, _ := os.ReadFile(filepath.Join(sync, "runs")); strings.Count(string(runs), "run") != 1 {
		t.Errorf("git ran %q, want once", runs)
	}
	if l.Cloning(p.Path) {
		t.Error("the lock is held after both clones")
	}
}

// What an unfinished clone left is not taken as the checkout. A clone that left
// nothing is made again.
func TestACloneRefusesWhatAnUnfinishedOneLeft(t *testing.T) {
	l := ledger.File{Root: t.TempDir()}
	p := revier.Project{Name: "demo", Path: filepath.Join(t.TempDir(), "demo"), GitURL: "/srv/git/demo.git"}
	testenv.Tool(t, "mise", "")
	testenv.Tool(t, "git", "for last; do :; done\nmkdir \"$last\"\nexit 1")
	if _, err := app.Clone(t.Context(), l, p, io.Discard); err == nil {
		t.Fatal("a failed clone reported no error")
	}
	if cloned, err := app.Clone(t.Context(), l, p, io.Discard); cloned || err == nil || !strings.Contains(err.Error(), "did not finish") {
		t.Errorf("Clone over what is left = %v, %v; want it refused", cloned, err)
	}
	if err := os.Remove(p.Path); err != nil {
		t.Fatal(err)
	}
	// A hook that fails fails the clone after every file is there.
	testenv.Tool(t, "git", "for last; do :; done\nmkdir -p \"$last/.git\"\ntouch \"$last/.git/index\"\nexit 1")
	if _, err := app.Clone(t.Context(), l, p, io.Discard); err == nil {
		t.Fatal("a failed clone reported no error")
	}
	trusted := filepath.Join(t.TempDir(), "trusted")
	t.Setenv("TRUSTED", trusted)
	testenv.Tool(t, "mise", "touch \"$TRUSTED\"")
	if cloned, err := app.Clone(t.Context(), l, p, io.Discard); cloned || err != nil {
		t.Errorf("Clone over a complete checkout = %v, %v; want it used", cloned, err)
	}
	if _, err := os.Stat(trusted); err != nil {
		t.Error("the checkout of the clone that failed is used without mise's trust")
	}
	if err := os.RemoveAll(p.Path); err != nil {
		t.Fatal(err)
	}
	testenv.Tool(t, "git", "for last; do :; done\nmkdir \"$last\"")
	if cloned, err := app.Clone(t.Context(), l, p, io.Discard); !cloned || err != nil {
		t.Errorf("Clone after the removal = %v, %v; want the clone", cloned, err)
	}
	if cloned, err := app.Clone(t.Context(), l, p, io.Discard); cloned || err != nil {
		t.Errorf("Clone of the finished checkout = %v, %v; want it used", cloned, err)
	}
}
