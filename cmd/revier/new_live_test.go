//go:build live

// Layer L4 for the commands that write a project file or clone a checkout:
// the real command paths, a real hc, real git. Every origin is a local bare
// repository, so nothing reaches the network, and mise's trust list is
// redirected to a temporary directory.
package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/testenv"
)

// fileScratch is scratch plus what these commands touch besides hc: git,
// a mise trust list of their own, and a `claude` that is a sleep, because the
// template's workspace starts one and the real one must not start here.
func fileScratch(t *testing.T) (root, workdir string) {
	t.Helper()
	workdir = scratch(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("MISE_STATE_DIR", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	// It lists its agents at once, as the survey asks, and runs on as an agent.
	testenv.Tool(t, "claude", `[ "$1" = agents ] && echo '[]' && exit; exec sleep 300`)
	return os.Getenv("REVIER_CONFIG_HOME"), workdir
}

// A checkout with an origin: `revier new` in it writes a project named after
// the directory, with the origin recorded, and the file loads.
func TestNewWritesAProjectForTheDirectory(t *testing.T) {
	root, _ := fileScratch(t)
	dir := filepath.Join(t.TempDir(), "fresh")
	gitIn(t, "", "clone", "-q", bareRepo(t), dir)
	t.Chdir(dir)

	out := capture(t, "new")
	file := filepath.Join(root, "projects", "fresh.toml")
	if !strings.Contains(out, file) {
		t.Errorf("new printed %q, want the file it wrote", out)
	}
	p := config.LoadProject(file, config.Inherited{})
	if p.Path != dir || p.GitURL == "" {
		t.Errorf("project = %+v, want the directory and its origin", p.Project)
	}
}

// A directory that is already a project would become two projects fighting
// over it.
func TestNewRefusesADirectoryThatIsAlreadyAProject(t *testing.T) {
	_, workdir := fileScratch(t)
	t.Chdir(workdir)
	err := run(io.Discard, []string{"new", "again"})
	if err == nil || !strings.Contains(err.Error(), `already project "demo"`) {
		t.Fatalf("err = %v, want a refusal naming the project", err)
	}
}

// `revier open <unknown>` in a directory is `revier new <unknown>` and then
// the open, in one step.
func TestOpenAnUnknownNameCreatesTheProjectAndOpensIt(t *testing.T) {
	root, _ := fileScratch(t)
	dir := t.TempDir()
	t.Chdir(dir)

	out := capture(t, "open", "brandnew")
	if _, err := os.Stat(filepath.Join(root, "projects", "brandnew.toml")); err != nil {
		t.Fatalf("no project file written: %v\n%s", err, out)
	}
	if !strings.Contains(out, "brandnew:") {
		t.Errorf("open printed %q, want the workspace it opened", out)
	}
	if list := capture(t, "list"); !strings.Contains(list, "brandnew") || !strings.Contains(list, "*home") {
		t.Errorf("list = %q, want brandnew running", list)
	}
}

// With no name, a directory name that cannot be a project name is changed,
// and revier new says so. A name that needs no change prints the file alone.
func TestNewSaysWhenTheProjectNameDiffersFromTheDirectory(t *testing.T) {
	root, _ := fileScratch(t)

	dir := filepath.Join(t.TempDir(), "sp ace")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	out := capture(t, "new")
	file := filepath.Join(root, "projects", "sp_ace.toml")
	if !strings.Contains(out, `"sp ace"`) || !strings.Contains(out, "project name sp_ace") || !strings.Contains(out, "created "+file) {
		t.Errorf("new printed %q, want both names and the file", out)
	}

	dir = filepath.Join(t.TempDir(), "shop")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	out = capture(t, "new")
	if want := "created " + filepath.Join(root, "projects", "shop.toml") + "\n"; out != want {
		t.Errorf("new printed %q, want only %q", out, want)
	}
}

// An open that fails after it created the project keeps the file, and the
// error names it, so the user fixes the cause and runs the command again. A
// real core can list the panel before its command ends, and the open then
// succeeds: TestAFailedOpenNamesTheFileOnlyWhenItCreatedIt pins the failure.
func TestAFailedOpenKeepsTheProjectItCreatedAndSaysSo(t *testing.T) {
	root, _ := fileScratch(t)
	testenv.Tool(t, "claude", "exit 1")
	t.Chdir(t.TempDir())

	err := run(io.Discard, []string{"open", "typo-name"})
	file := filepath.Join(root, "projects", "typo-name.toml")
	if err == nil {
		t.Skip("the core listed the panel before its command ended, so the open succeeded")
	}
	if !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), "stays") {
		t.Fatalf("err = %v, want it to name %s and say it stays", err, file)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the project file is gone: %v", err)
	}
}

// goneProject is the project gone, whose directory is not on this machine and
// whose git_url is a bare repository, and an app that has read it.
func goneProject(t *testing.T) (*app, core.Project) {
	t.Helper()
	root, workdir := fileScratch(t)
	path := filepath.Join(t.TempDir(), "checkouts", "gone")
	body := "git_url = \"" + bareRepo(t) + "\"\n" + strings.ReplaceAll(projectTOML, "%PATH%", path)
	if err := os.WriteFile(filepath.Join(config.ProjectsDir(root), "gone.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(workdir)
	a, err := newApp(t.Context(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := a.project("gone")
	return a, p
}

// A project whose directory is not on this machine is cloned from its
// git_url, and then opened.
func TestOpenClonesAMissingDirectory(t *testing.T) {
	_, p := goneProject(t)
	path := p.Path

	out := capture(t, "open", "gone")
	if _, err := os.Stat(filepath.Join(path, "README")); err != nil {
		t.Fatalf("the directory was not cloned: %v\n%s", err, out)
	}
	if !strings.HasPrefix(out, "gone:") {
		t.Errorf("open printed %q, want the workspace opened after the clone", out)
	}
}

// The clone outlives the command's time limit, and what follows it has one of
// its own.
func TestACloneIsNotCutByTheCommandsTimeLimit(t *testing.T) {
	a, p := goneProject(t)
	spent, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	runs := 0
	err := a.onCheckout(spent, io.Discard, func(ctx context.Context) error {
		if runs++; runs == 1 {
			return &core.MissingCheckout{Project: p}
		}
		if _, limited := ctx.Deadline(); ctx.Err() != nil || !limited {
			t.Errorf("the context after the clone: err %v, limited %v; want a new limit", ctx.Err(), limited)
		}
		return nil
	})
	if err != nil || runs != 2 {
		t.Fatalf("err = %v after %d runs, want two and no error", err, runs)
	}
	if _, err := os.Stat(filepath.Join(p.Path, "README")); err != nil {
		t.Errorf("no clone: %v", err)
	}
}

// A project whose file goes or names another directory while git runs is
// cloned, and nothing starts.
func TestAProjectThatMovedDuringItsCloneStartsNothing(t *testing.T) {
	for name, change := range map[string]func(file, path string) error{
		"gone": func(file, _ string) error { return os.Remove(file) },
		"moved": func(file, path string) error {
			body, err := os.ReadFile(file)
			if err != nil {
				return err
			}
			return os.WriteFile(file, []byte(strings.ReplaceAll(string(body), path, path+"-new")), 0o644)
		},
	} {
		t.Run(name, func(t *testing.T) {
			a, p := goneProject(t)
			runs := 0
			err := a.onCheckout(t.Context(), io.Discard, func(context.Context) error {
				runs++
				if err := change(p.File, p.Path); err != nil {
					t.Fatal(err)
				}
				return &core.MissingCheckout{Project: p}
			})
			if err == nil || !strings.Contains(err.Error(), "is cloned to "+p.Path) || !strings.Contains(err.Error(), "nothing started") || runs != 1 {
				t.Errorf("err = %v after %d runs, want the clone said and nothing started", err, runs)
			}
		})
	}
}

// revier open does not start in a checkout that another revier still clones: it
// waits for that clone, and opens what it left.
func TestOpenWaitsForTheCloneOfAnotherRevier(t *testing.T) {
	a, p := goneProject(t)
	release, _, err := a.core.Ledger.HoldClone(t.Context(), p.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(p.Path, 0o755); err != nil {
		t.Fatal(err)
	}
	var released atomic.Bool
	time.AfterFunc(500*time.Millisecond, func() { released.Store(true); release(true) })
	said, _ := stderrOf(t, func() error {
		if got := capture(t, "open", "gone"); !strings.HasPrefix(got, "gone:") || !released.Load() {
			t.Errorf("open printed %q, after the clone %v; want the workspace once the clone is done", got, released.Load())
		}
		return nil
	})
	if !strings.Contains(said, "another revier is cloning "+p.Path) {
		t.Errorf("stderr = %q, want the wait said", said)
	}
}

// Without a git_url there is nothing to clone from, and the message says
// which field would have made it possible.
func TestOpenAMissingDirectoryWithoutGitURLNamesTheField(t *testing.T) {
	root, _ := fileScratch(t)
	body := strings.ReplaceAll(projectTOML, "%PATH%", filepath.Join(t.TempDir(), "gone"))
	if err := os.WriteFile(filepath.Join(config.ProjectsDir(root), "gone.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	err := run(io.Discard, []string{"open", "gone"})
	if err == nil || !strings.Contains(err.Error(), "git_url") {
		t.Fatalf("err = %v, want a failure naming git_url", err)
	}
}
