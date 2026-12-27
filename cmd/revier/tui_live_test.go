//go:build live

// Layer L4 for the working directory of the surface and of a command, and for
// what the surface leaves behind: real git and real scripts, started after the
// directory the process was started in is gone, or still running as the surface
// ends.
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/hk9890/revier/internal/adapter/claude"
	"github.com/hk9890/revier/internal/checkout"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// inHome fails a script that does not run in the home directory. A script run
// in a removed directory fails it too, as git and claude fail there.
const inHome = `[ "$(pwd -P)" = "$(cd "$HOME" && pwd -P)" ] || exit 1`

// startedInRemovedWorktree starts the surface in a worktree of a project, as
// the user does, and then removes the worktree, as the user does once its
// branch is merged. The surface keeps running.
func startedInRemovedWorktree(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	worktree := filepath.Join(project, "worktree")
	if err := os.Mkdir(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(worktree)
	if start, _, _ := tuiStart(tuiApp(project)); start != "demo" {
		t.Fatalf("start = %q, want demo", start)
	}
	if err := os.Remove(worktree); err != nil {
		t.Fatal(err)
	}
}

// git cannot check out a clone from a removed directory, so without leaving
// it the surface could not clone a missing checkout until it was restarted.
func TestTUIClonesAfterItsStartDirectoryWasRemoved(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	origin := filepath.Join(t.TempDir(), "origin")
	if err := os.Mkdir(origin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(origin, "README"), []byte("demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "README"},
		{"-c", "user.name=revier", "-c", "user.email=revier@example.invalid", "commit", "-q", "-m", "demo"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", origin}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	startedInRemovedWorktree(t)

	missing := filepath.Join(t.TempDir(), "checkout")
	cloned, err := checkout.Ensure(t.Context(), revier.Project{Name: "demo", Path: missing, GitURL: origin}, io.Discard)
	if err != nil || !cloned {
		t.Fatalf("Ensure = %v, %v; want a clone", cloned, err)
	}
	if _, err := os.Stat(filepath.Join(missing, "README")); err != nil {
		t.Errorf("the clone checked out nothing: %v", err)
	}
}

// The claude listing refuses to run in a removed directory, which blanked
// every agent of a surface started in a worktree once it was removed.
func TestTUIListsClaudeAgentsAfterItsStartDirectoryWasRemoved(t *testing.T) {
	testenv.Tool(t, "claude", inHome+"\n"+`echo '[{"pid":101,"status":"busy"}]'`)
	startedInRemovedWorktree(t)

	p := &claude.Probe{SessionsDir: t.TempDir()}
	got, err := p.Inspect(context.Background(), revier.Panel{PID: 101})
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if got.Status != revier.StatusWorking {
		t.Errorf("status = %v, want working", got.Status)
	}
}

// A command is not the surface: it does not outlive its directory, but the
// shell it was run from may already have lost one. `revier status` in a
// removed worktree reported every agent unknown, because the listing it runs
// refuses to start there.
func TestACommandListsClaudeAgentsAfterItsStartDirectoryWasRemoved(t *testing.T) {
	testenv.Tool(t, "claude", inHome+"\n"+`echo '[{"pid":101,"status":"busy"}]'`)
	t.Setenv("HOME", t.TempDir())
	worktree := filepath.Join(t.TempDir(), "worktree")
	if err := os.Mkdir(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(worktree)
	if err := os.Remove(worktree); err != nil {
		t.Fatal(err)
	}

	// Any command: every one of them goes through run, which leaves a start
	// directory that is gone before it does anything else.
	if err := run(io.Discard, []string{"version"}); err != nil {
		t.Fatalf("run: %v", err)
	}
	p := &claude.Probe{SessionsDir: t.TempDir()}
	got, err := p.Inspect(context.Background(), revier.Panel{PID: 101})
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if got.Status != revier.StatusWorking {
		t.Errorf("status = %v, want working", got.Status)
	}
}

// quitHelperEnv names the directory TestTheEndOfTheSurfaceEndsTheClone's process
// runs revier over, and marks the process as that one.
const quitHelperEnv = "REVIER_TEST_QUIT_HELPER"

// However the surface ends, no process of the clone it started runs on: git
// starts helpers of its own, and one that waits for a silent server held its
// connection for minutes. A process of its own is revier, on a terminal of its
// own, as what is left is what the end of the process does not stop.
func TestTheEndOfTheSurfaceEndsTheClone(t *testing.T) {
	if dir := os.Getenv(quitHelperEnv); dir != "" {
		t.Setenv("REVIER_CONFIG_HOME", dir)
		t.Setenv("REVIER_STATE_HOME", filepath.Join(dir, "state"))
		os.Args = []string{"revier"}
		main()
		os.Exit(0)
	}
	for how, end := range map[string]func(p *os.Process, keys *os.File) error{
		"ctrl+c, and ctrl+c again on the warning": func(_ *os.Process, keys *os.File) error {
			_, err := keys.WriteString("\x03\x03")
			return err
		},
		"a closed terminal": func(p *os.Process, _ *os.File) error { return p.Signal(syscall.SIGHUP) },
	} {
		t.Run(how, func(t *testing.T) {
			dir, pids := t.TempDir(), t.TempDir()
			for file, text := range map[string]string{
				"config.toml":        "[hosts]\nview = [\"none\"]\nwindow = [\"none\"]\n",
				"projects/demo.toml": "git_url = \"/srv/git/demo.git\"\n" + strings.ReplaceAll(projectTOML, "%PATH%", filepath.Join(dir, "demo")),
			} {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			testenv.NoTools(t)
			testenv.Tool(t, "git", `PATH=/usr/bin:/bin
sleep 600 &
echo $! > '`+pids+`/helper'
echo $$ > '`+pids+`/git'
wait`)

			master, tty, err := openTerminal()
			if err != nil {
				t.Skip("no terminal here:", err)
			}
			defer func() { _ = master.Close() }()
			if err := unix.IoctlSetWinsize(int(tty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: 100, Row: 30}); err != nil {
				t.Fatal(err)
			}
			surface := exec.Command(os.Args[0], "-test.run=^TestTheEndOfTheSurfaceEndsTheClone$")
			surface.Env = append(os.Environ(), quitHelperEnv+"="+dir, "TMPDIR="+t.TempDir(), "TERM=xterm-256color")
			surface.Stdin, surface.Stdout, surface.Stderr = tty, tty, tty
			surface.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
			if err := surface.Start(); err != nil {
				t.Fatal(err)
			}
			_ = tty.Close()
			var listed atomic.Bool
			go func() {
				var shown []byte
				for part := make([]byte, 4096); ; {
					n, err := master.Read(part)
					shown = append(shown, part[:n]...)
					listed.Store(bytes.Contains(shown, []byte("demo")))
					if err != nil {
						return
					}
				}
			}()
			testenv.Eventually(t, "the project on the screen", listed.Load)
			if _, err := master.WriteString("\r"); err != nil {
				t.Fatal(err)
			}
			var git, helper int
			testenv.Eventually(t, "the clone's processes", func() bool {
				git, helper = pidIn(filepath.Join(pids, "git")), pidIn(filepath.Join(pids, "helper"))
				return git != 0 && helper != 0
			})
			t.Cleanup(func() {
				_ = syscall.Kill(git, syscall.SIGKILL)
				_ = syscall.Kill(helper, syscall.SIGKILL)
			})

			if err := end(surface.Process, master); err != nil {
				t.Fatal(err)
			}
			_ = surface.Wait()
			testenv.Eventually(t, "the end of git and of its helper", func() bool { return gone(git) && gone(helper) })
		})
	}
}

// pidIn is the pid a script wrote to file, and 0 until it has.
func pidIn(file string) int {
	b, _ := os.ReadFile(file)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return pid
}

// gone reports a process that ended, reaped or not.
func gone(pid int) bool {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return err != nil || bytes.Contains(stat[bytes.LastIndexByte(stat, ')')+1:], []byte(" Z"))
}
