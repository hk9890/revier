package checkout_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/checkout"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// A link records the host's path and repository for its targets to render, so
// both name a directory on another machine and neither is cloned here. The
// refusal names the host that holds the checkout.
func TestEnsureRefusesToCloneALink(t *testing.T) {
	p := revier.Project{
		Name:   "far",
		Path:   "/srv/far",
		GitURL: "git@github.com:example/far.git",
		Remote: &revier.Link{Host: "buildbox", Project: "far"},
	}
	cloned, err := checkout.Ensure(t.Context(), p, io.Discard)
	if cloned {
		t.Error("cloned a link")
	}
	if err == nil || !strings.Contains(err.Error(), "buildbox") {
		t.Errorf("err = %v, want the clone refused, naming the host that holds the checkout", err)
	}
}

// A git_url written by hand as a forge's page link is refused before git
// runs, naming the repository to clone instead, and nothing is created.
func TestEnsureRefusesAPageLink(t *testing.T) {
	testenv.NoTools(t)
	path := filepath.Join(t.TempDir(), "x", "demo")
	_, err := checkout.Ensure(t.Context(), revier.Project{Name: "demo", Path: path, GitURL: "https://github.com/o/r/tree/main/demo"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "git_url") || !strings.Contains(err.Error(), "its repository is https://github.com/o/r") {
		t.Fatalf("err = %v, want the page refused, naming the repository", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Error("nothing may be created for a URL that cannot be cloned")
	}
}

// A directory that is there is left alone: no clone, no output.
func TestEnsureLeavesAnExistingDirectoryAlone(t *testing.T) {
	var out bytes.Buffer
	cloned, err := checkout.Ensure(t.Context(), revier.Project{Name: "demo", Path: t.TempDir(), GitURL: "/nowhere.git"}, &out)
	if err != nil || cloned || out.Len() > 0 {
		t.Fatalf("Ensure = %v, %v, %q; want nothing done", cloned, err, out.String())
	}
}

// With no git_url there is nothing to clone, and the error says which field
// is missing.
func TestEnsureWithoutGitURLNamesTheField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gone")
	_, err := checkout.Ensure(t.Context(), revier.Project{Name: "demo", Path: path}, &bytes.Buffer{})
	if !errors.Is(err, checkout.ErrNoGitURL) || !strings.Contains(err.Error(), "git_url") {
		t.Fatalf("err = %v, want ErrNoGitURL naming git_url", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("nothing may be created when there is nothing to clone")
	}
}

// A clone refused before git runs is a clone line of the log too: the TUI's
// footer names a failed clone alone and leaves why to the log, and its detail
// pane says why.
func TestEnsureLogsAFailureBeforeGitRuns(t *testing.T) {
	logged := testenv.CaptureLog(t)
	file := filepath.Join(t.TempDir(), "demo")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := checkout.Ensure(t.Context(), revier.Project{Name: "demo", Path: file, GitURL: "/nowhere.git"}, io.Discard)
	if err == nil {
		t.Fatal("Ensure over a file cloned nothing and reported no error")
	}
	if line := logged.String(); !strings.Contains(line, `"level":"ERROR","msg":"clone"`) || !strings.Contains(line, "not a directory") {
		t.Errorf("log = %q, want the clone's error line", line)
	}
}

// A clone that fails leaves the disk as it was: the folders made above the
// checkout for it go too, and a folder that was there stays.
func TestAFailedCloneLeavesNoFolderItMade(t *testing.T) {
	testenv.NoTools(t)
	base := t.TempDir()
	p := revier.Project{Name: "demo", Path: filepath.Join(base, "dt", "davis", "demo"), GitURL: "/srv/git/demo.git"}
	if _, err := checkout.Ensure(t.Context(), p, io.Discard); err == nil {
		t.Fatal("a clone with no git reported no error")
	}
	if _, err := os.Stat(filepath.Join(base, "dt")); !os.IsNotExist(err) {
		t.Errorf("stat %s: %v, want the folders made for the clone gone", filepath.Join(base, "dt"), err)
	}
	if _, err := os.Stat(base); err != nil {
		t.Errorf("the folder that was there: %v", err)
	}
}

// A clone that fails removes only what it made: an empty folder that was
// there before it, which the checkout would sit in, stays, though nothing in
// it holds it.
func TestAFailedCloneKeepsAnEmptyFolderThatWasThere(t *testing.T) {
	testenv.NoTools(t)
	parent := filepath.Join(t.TempDir(), "dt")
	if err := os.Mkdir(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	p := revier.Project{Name: "demo", Path: filepath.Join(parent, "demo"), GitURL: "/srv/git/demo.git"}
	if _, err := checkout.Ensure(t.Context(), p, io.Discard); err == nil {
		t.Fatal("a clone with no git reported no error")
	}
	if _, err := os.Stat(parent); err != nil {
		t.Errorf("the empty folder that was there: %v", err)
	}
}

// A clone the caller cancelled is no failure: the log has it at Info as a
// cancel, not as an error line of the clone.
func TestEnsureLogsACancelledCloneAsACancel(t *testing.T) {
	testenv.NoTools(t)
	logged := testenv.CaptureLog(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p := revier.Project{Name: "demo", Path: filepath.Join(t.TempDir(), "demo"), GitURL: "/srv/git/demo.git"}
	if _, err := checkout.Ensure(ctx, p, io.Discard); err == nil {
		t.Fatal("a cancelled clone reported no error")
	}
	if line := logged.String(); !strings.Contains(line, `"level":"INFO","msg":"clone cancelled"`) || strings.Contains(line, `"level":"ERROR"`) {
		t.Errorf("log = %q, want the clone logged as cancelled and no error line", line)
	}
}

// A clone that procgroup.KillAll ended at revier's end was cancelled, as one
// its ctx ended was: neither failed. Any other error is a failure.
func TestCancelledCountsTheEndOfRevierAsACancel(t *testing.T) {
	ended := fmt.Errorf("%w: signal: terminated", procgroup.ErrKilled)
	if !checkout.Cancelled(t.Context(), ended) {
		t.Error("a clone KillAll ended is not cancelled")
	}
	if checkout.Cancelled(t.Context(), errors.New("exit status 128")) {
		t.Error("a clone git refused is cancelled")
	}
	if checkout.Cancelled(t.Context(), procgroup.ErrEnded) {
		t.Error("a clone that never started, as revier was ending, is cancelled")
	}
	if checkout.Cancelled(t.Context(), nil) {
		t.Error("a clone that worked is cancelled")
	}
}
