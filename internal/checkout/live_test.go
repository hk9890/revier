//go:build live

// Layer L4 for checkout: real git against repositories in temporary
// directories, or a sh script named git first on PATH. Nothing reaches the
// network - every origin is a local bare repository or none - and mise's
// trust list is redirected to a temporary directory.
package checkout_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/checkout"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// bare makes a bare repository with one commit and returns its path.
func bare(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("MISE_STATE_DIR", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	work, repo := t.TempDir(), filepath.Join(t.TempDir(), "origin.git")
	git(t, "", "init", "-q", "--bare", repo)
	git(t, "", "clone", "-q", repo, work)
	if err := os.WriteFile(filepath.Join(work, "README"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, work, "add", "README")
	git(t, work, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "one")
	git(t, work, "push", "-q", "origin", "HEAD")
	return repo
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// A missing directory with a git_url comes back as a clone of it, with git's
// own output on the writer the user is watching.
func TestEnsureClonesAMissingDirectory(t *testing.T) {
	repo := bare(t)
	path := filepath.Join(t.TempDir(), "nested", "demo")
	var out bytes.Buffer

	cloned, err := checkout.Ensure(t.Context(), revier.Project{Name: "demo", Path: path, GitURL: repo}, &out)
	if err != nil || !cloned {
		t.Fatalf("Ensure = %v, %v\n%s", cloned, err, out.String())
	}
	if _, err := os.Stat(filepath.Join(path, "README")); err != nil {
		t.Errorf("the clone has no README: %v", err)
	}
	if !strings.Contains(out.String(), "cloning") {
		t.Errorf("output = %q, want the clone announced", out.String())
	}
}

// git asks nobody for an Unattended caller: neither git nor ssh starts an
// askpass program, whose dialog would wait on the desktop, and the clone fails
// with git's reason. For the surface it may ask.
func TestAnUnattendedCloneAsksNothing(t *testing.T) {
	bare(t)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("LC_ALL", "C")
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", "Basic")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(forge.Close)
	for _, tc := range []struct {
		out  io.Writer
		asks bool
	}{{checkout.Unattended{Writer: io.Discard}, false}, {io.Discard, true}} {
		dir := t.TempDir()
		t.Setenv("ASKED", dir)
		// A credential helper that asks in a dialog of its own reads this variable.
		t.Setenv("GIT_CONFIG_COUNT", "1")
		t.Setenv("GIT_CONFIG_KEY_0", "credential.helper")
		t.Setenv("GIT_CONFIG_VALUE_0", "!f() { echo \"$GCM_INTERACTIVE $(git config credential.interactive)\" > \"$ASKED/helper\"; }; f")
		testenv.Tool(t, "askpass", "touch \"$ASKED/git\"\necho wrong")
		testenv.Tool(t, "ssh", "echo \"$SSH_ASKPASS_REQUIRE\" > \"$ASKED/ssh\"\nexit 1")
		t.Setenv("GIT_ASKPASS", "askpass")
		ensure := func(url string) error {
			_, err := checkout.Ensure(t.Context(), revier.Project{Name: "demo", Path: filepath.Join(t.TempDir(), "demo"), GitURL: url}, tc.out)
			return err
		}
		err := ensure(forge.URL + "/demo.git")
		if err == nil || !strings.Contains(err.Error(), "fatal:") {
			t.Errorf("out %T: err = %v, want git's reason", tc.out, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "git")); (err == nil) != tc.asks {
			t.Errorf("out %T: git asked = %v, want %v", tc.out, err == nil, tc.asks)
		}
		helper, err := os.ReadFile(filepath.Join(dir, "helper"))
		if err != nil {
			t.Fatal(err)
		}
		if never := strings.TrimSpace(string(helper)) == "never false"; never == tc.asks {
			t.Errorf("out %T: the credential helper was told %q", tc.out, helper)
		}
		_ = ensure("git@example.invalid:demo.git")
		b, err := os.ReadFile(filepath.Join(dir, "ssh"))
		if err != nil {
			t.Fatal(err)
		}
		if never := strings.TrimSpace(string(b)) == "never"; never == tc.asks {
			t.Errorf("out %T: ssh told to ask never = %v, want %v", tc.out, never, !tc.asks)
		}
	}
}

// A failed clone carries git's own reason, and for a repository that is not
// there, the field to correct; git's exit status says nothing more.
func TestEnsureReportsAFailedClone(t *testing.T) {
	bare(t)
	path := filepath.Join(t.TempDir(), "demo")
	_, err := checkout.Ensure(t.Context(), revier.Project{Name: "demo", Path: path, GitURL: filepath.Join(t.TempDir(), "absent.git")}, &bytes.Buffer{})
	var ce *checkout.CloneError
	if !errors.As(err, &ce) || !strings.Contains(ce.Reason, "fatal:") || !strings.Contains(ce.Reason, "check git_url") {
		t.Fatalf("err = %v, want the clone failure with git's reason and the field to correct", err)
	}
	if strings.Contains(err.Error(), "exit status") {
		t.Errorf("err = %v, want git's reason in place of its exit status", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a failed clone must not leave a directory that looks like a checkout")
	}
}

// A clone that ends with no fatal line, as one interrupted does, gives its
// exit status, and then git's last line when git said anything.
func TestEnsureReportsACloneWithNoFatalLine(t *testing.T) {
	for _, tc := range []struct {
		says, want string
	}{
		{"echo 'error: something' >&2\n", "exit status 1: error: something"},
		{"", "exit status 1"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			testenv.NoTools(t)
			testenv.Tool(t, "git", tc.says+"exit 1")
			p := revier.Project{Name: "demo", Path: filepath.Join(t.TempDir(), "demo"), GitURL: filepath.Join(t.TempDir(), "origin.git")}
			_, err := checkout.Ensure(t.Context(), p, &bytes.Buffer{})
			var ce *checkout.CloneError
			if !errors.As(err, &ce) || ce.Reason != tc.want {
				t.Fatalf("err = %v, want a clone failure with the reason %q", err, tc.want)
			}
		})
	}
}

func TestOriginReadsTheRemote(t *testing.T) {
	repo := bare(t)
	work := filepath.Join(t.TempDir(), "w")
	git(t, "", "clone", "-q", repo, work)
	if got := checkout.Origin(t.Context(), work); got != repo {
		t.Errorf("Origin = %q, want %q", got, repo)
	}
	if got := checkout.Origin(t.Context(), t.TempDir()); got != "" {
		t.Errorf("Origin of a directory with no repository = %q, want empty", got)
	}
}

// A subdirectory of a checkout is not the checkout: cloning the origin to its
// path would nest the whole repository there.
func TestOriginOfASubdirectoryIsEmpty(t *testing.T) {
	repo := bare(t)
	work := filepath.Join(t.TempDir(), "w")
	git(t, "", "clone", "-q", repo, work)
	sub := filepath.Join(work, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := checkout.Origin(t.Context(), sub); got != "" {
		t.Errorf("Origin of a subdirectory = %q, want empty", got)
	}
}

// A remote with a token in it is not copied into a project file.
func TestOriginDropsARemoteWithCredentials(t *testing.T) {
	bare(t)
	work := t.TempDir()
	git(t, work, "init", "-q")
	git(t, work, "remote", "add", "origin", "https://user:s3cret@example.invalid/a.git")
	if got := checkout.Origin(t.Context(), work); got != "" {
		t.Errorf("Origin = %q, want the credential URL dropped", got)
	}
}

// The read of the origin ends with its context, also while a helper of git
// holds git's output.
func TestOriginEndsWithItsContext(t *testing.T) {
	pids := slowGit(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dir := t.TempDir()
	done := make(chan string, 1)
	go func() { done <- checkout.Origin(ctx, dir) }()
	waitPid(t, pids, "helper")
	cancel()
	select {
	case got := <-done:
		if got != "" {
			t.Errorf("Origin = %q, want empty", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Origin did not return after the cancel")
	}
}

// slowGit puts first on PATH a git that writes its pid and the pid of a
// helper it starts, as git starts ssh, to files under the returned directory,
// and then waits for the helper, which sleeps.
func slowGit(t *testing.T) (pids string) {
	t.Helper()
	pids = t.TempDir()
	testenv.Tool(t, "git", "sleep 600 &\necho $! > \"$PIDS/helper.tmp\" && mv \"$PIDS/helper.tmp\" \"$PIDS/helper\"\necho $$ > \"$PIDS/git.tmp\" && mv \"$PIDS/git.tmp\" \"$PIDS/git\"\nwait")
	t.Setenv("PIDS", pids)
	t.Cleanup(func() {
		for _, name := range []string{"git", "helper"} {
			if pid, ok := readPid(pids, name); ok {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})
	return pids
}

// readPid is the pid slowGit wrote under name, once it has.
func readPid(dir, name string) (int, bool) {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	return pid, err == nil
}

// waitPid waits for a script on PATH, such as slowGit, to write the pid under
// name.
func waitPid(t *testing.T, dir, name string) int {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if pid, ok := readPid(dir, name); ok {
			return pid
		}
	}
	t.Fatalf("no script on PATH wrote the %s pid", name)
	return 0
}

// ended reports whether pid ends within a few seconds. A process that ended
// and nobody reaped yet has ended.
func ended(pid int) bool {
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil {
			return true
		}
		// The state follows the command's closing parenthesis.
		if i := bytes.LastIndexByte(stat, ')'); i >= 0 && bytes.HasPrefix(stat[i+1:], []byte(" Z")) {
			return true
		}
	}
	return false
}

// A clone whose caller keeps the terminal ends on the cancel, with every
// helper git started: the surface that quits leaves no clone running.
func TestEnsureEndsTheCloneOnCancel(t *testing.T) {
	pids := slowGit(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := revier.Project{Name: "demo", Path: filepath.Join(t.TempDir(), "demo"), GitURL: filepath.Join(t.TempDir(), "origin.git")}
	done := make(chan error, 1)
	go func() {
		_, err := checkout.Ensure(ctx, p, io.Discard)
		done <- err
	}()
	git, helper := waitPid(t, pids, "git"), waitPid(t, pids, "helper")
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a cancelled clone reported no error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Ensure did not return after the cancel")
	}
	if gitEnded, helperEnded := ended(git), ended(helper); !gitEnded || !helperEnded {
		t.Errorf("git ended %v, its helper ended %v; want both ended by the cancel", gitEnded, helperEnded)
	}
}

// cloneHelperEnv names the scratch directory TestEnsureEndsTheCloneWithItsCaller's
// process runs its clone in, and marks the process as that one.
const cloneHelperEnv = "REVIER_TEST_CLONE_HELPER"

// A clone ends when the process that started it ends, also one killed with
// no chance to cancel it: a revier that a signal ended leaves no git cloning
// into a directory that nothing records.
func TestEnsureEndsTheCloneWithItsCaller(t *testing.T) {
	if dir := os.Getenv(cloneHelperEnv); dir != "" {
		p := revier.Project{Name: "demo", Path: filepath.Join(dir, "demo"), GitURL: filepath.Join(dir, "origin.git")}
		_, _ = checkout.Ensure(t.Context(), p, io.Discard)
		return
	}
	pids := slowGit(t)
	caller := exec.Command(os.Args[0], "-test.run=^TestEnsureEndsTheCloneWithItsCaller$")
	caller.Env = append(os.Environ(), cloneHelperEnv+"="+t.TempDir())
	if err := caller.Start(); err != nil {
		t.Fatal(err)
	}
	git := waitPid(t, pids, "git")
	if err := caller.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = caller.Wait()
	if !ended(git) {
		t.Error("git still runs after the process that started it was killed")
	}
}

// killAllHelperEnv names the scratch directory TestKillAllEndsTheClone's
// process runs its clone in, and marks the process as that one.
const killAllHelperEnv = "REVIER_TEST_KILLALL_HELPER"

// procgroup.KillAll ends a clone that runs, with every helper git started:
// the second ctrl+c that ends revier on a hung step leaves no clone behind.
// KillAll refuses every later command of its process, so a process of its
// own runs the clone and checks that it ended.
func TestKillAllEndsTheClone(t *testing.T) {
	if dir := os.Getenv(killAllHelperEnv); dir != "" {
		p := revier.Project{Name: "demo", Path: filepath.Join(dir, "demo"), GitURL: filepath.Join(dir, "origin.git")}
		done := make(chan error, 1)
		go func() {
			_, err := checkout.Ensure(t.Context(), p, io.Discard)
			done <- err
		}()
		pids := os.Getenv("PIDS")
		git, helper := waitPid(t, pids, "git"), waitPid(t, pids, "helper")
		procgroup.KillAll()
		select {
		case err := <-done:
			if err == nil {
				t.Error("a clone KillAll ended reported no error")
			}
		case <-time.After(10 * time.Second):
			t.Fatal("Ensure did not return after KillAll")
		}
		if gitEnded, helperEnded := ended(git), ended(helper); !gitEnded || !helperEnded {
			t.Errorf("git ended %v, its helper ended %v; want both ended by KillAll", gitEnded, helperEnded)
		}
		return
	}
	slowGit(t)
	caller := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestKillAllEndsTheClone$")
	caller.Env = append(os.Environ(), killAllHelperEnv+"="+t.TempDir())
	if out, err := caller.CombinedOutput(); err != nil {
		t.Fatalf("the process that ran the clone: %v\n%s", err, out)
	}
}

// trustHelperEnv names the scratch directory TestOnlyTheEndOfRevierStopsMiseTrust's
// process runs its clone in, and marks the process as that one.
const trustHelperEnv = "REVIER_TEST_TRUST_HELPER"

// A cancel that comes once git is done leaves mise trust running, as the
// checkout is kept; procgroup.KillAll ends one that hangs. KillAll refuses
// every later command of its process, so a process of its own runs the clone.
func TestOnlyTheEndOfRevierStopsMiseTrust(t *testing.T) {
	if dir := os.Getenv(trustHelperEnv); dir != "" {
		ctx, cancel := context.WithCancel(t.Context())
		p := revier.Project{Name: "demo", Path: filepath.Join(dir, "demo"), GitURL: filepath.Join(dir, "origin.git")}
		done := make(chan error, 1)
		go func() {
			_, err := checkout.Ensure(ctx, p, io.Discard)
			done <- err
		}()
		mise := waitPid(t, os.Getenv("PIDS"), "mise")
		cancel()
		select {
		case err := <-done:
			t.Fatalf("Ensure = %v after the cancel, want it to wait for mise trust", err)
		case <-time.After(300 * time.Millisecond):
		}
		procgroup.KillAll()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Ensure = %v, want the clone kept", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("Ensure did not return after KillAll")
		}
		if !ended(mise) {
			t.Error("mise still runs after KillAll")
		}
		return
	}
	pids := t.TempDir()
	testenv.Tool(t, "git", "exit 0")
	testenv.Tool(t, "mise", "echo $$ > \"$PIDS/mise.tmp\" && mv \"$PIDS/mise.tmp\" \"$PIDS/mise\"\nexec sleep 600")
	t.Setenv("PIDS", pids)
	t.Cleanup(func() {
		if pid, ok := readPid(pids, "mise"); ok {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	caller := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestOnlyTheEndOfRevierStopsMiseTrust$")
	caller.Env = append(os.Environ(), trustHelperEnv+"="+t.TempDir())
	if out, err := caller.CombinedOutput(); err != nil {
		t.Fatalf("the process that ran the clone: %v\n%s", err, out)
	}
}

// The CLI's mise trust, whose out is a file, runs in the caller's own process
// group, so ctrl+c ends it and what it started. The TUI's runs in a group of
// its own, which procgroup.KillAll ends whole.
func TestTrustRunsMiseInTheGroupOfACallerWithATerminal(t *testing.T) {
	dir := t.TempDir()
	pgid := filepath.Join(dir, "pgid")
	testenv.Tool(t, "mise", "cut -d' ' -f5 /proc/$$/stat > '"+pgid+"'")
	file, err := os.Create(filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	for _, tc := range []struct {
		out  io.Writer
		same bool
	}{{file, true}, {io.Discard, false}} {
		checkout.Trust(t.Context(), dir, tc.out)
		b, err := os.ReadFile(pgid)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(b)) == strconv.Itoa(syscall.Getpgrp()); got != tc.same {
			t.Errorf("out %T: mise in the caller's group = %v, want %v", tc.out, got, tc.same)
		}
	}
}

// A clone whose out is a file, the CLI's stderr through a pipe too, runs git
// in the caller's own process group: ctrl+c reaches git, and git may ask on
// the terminal. Only a caller that keeps the terminal detaches git.
func TestEnsureDetachesGitOnlyFromACallerThatKeepsTheTerminal(t *testing.T) {
	dir := t.TempDir()
	testenv.Tool(t, "git", "cut -d' ' -f5 /proc/$$/stat > \"$PIDS/pgid\"\nexit 1")
	t.Setenv("PIDS", dir)
	file, err := os.Create(filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	for _, tc := range []struct {
		out  io.Writer
		own  bool
		what string
	}{
		{file, true, "a file"},
		{io.Discard, false, "a writer that is no file"},
	} {
		p := revier.Project{Name: "demo", Path: filepath.Join(t.TempDir(), "demo"), GitURL: filepath.Join(t.TempDir(), "origin.git")}
		_, _ = checkout.Ensure(t.Context(), p, tc.out)
		pgid, ok := readPid(dir, "pgid")
		if !ok {
			t.Fatalf("out %s: the git on PATH wrote no process group", tc.what)
		}
		if own := pgid == syscall.Getpgrp(); own != tc.own {
			t.Errorf("out %s: git in the caller's process group = %v, want %v", tc.what, own, tc.own)
		}
	}
}
