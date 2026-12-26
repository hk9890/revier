// Package testenv keeps a test binary off the user's own revier files: the
// configuration, the state, the ssh configuration the machine list is checked
// against, the socket of the hc core, and the kitty configuration, the window
// rules and the panel extension `revier setup` writes. A package whose code reaches any of them
// calls Run from its TestMain; see docs/TESTING.md. NoTools keeps one test off the tools on the
// PATH, and NoServiceManager off the user's service manager. Tool puts a
// script in a tool's place, and OwnGroup is the test that a tool runs in a
// process group of its own. SocketDir is a directory for a test's socket.
// Eventually waits for what a process or a socket does. CaptureLog gives a
// test the lines it logs.
package testenv

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode"

	"github.com/hk9890/revier/internal/fsutil"
)

// noHosts is the scratch configuration: it names no host, so a test that
// runs a command without its own configuration reaches no window. The key binder
// and key writer do not read it.
const noHosts = "[hosts]\nview = [\"none\"]\nwindow = [\"none\"]\n"

// Run runs the tests with REVIER_CONFIG_HOME, REVIER_STATE_HOME,
// REVIER_SSH_CONFIG, KITTY_CONFIG_DIRECTORY, XDG_CONFIG_HOME, XDG_DATA_HOME and
// HC_SOCKET pointing into one scratch directory, and returns the exit
// code for os.Exit. No core listens on that socket, so no test reads or types
// into the user's terminals. kitty's variable and the two XDG ones are the ones of
// other tools set here: the user's kitty directory and wctl's rules file are
// often links into a dotfiles repository, and a test that wrote through one
// would change a tracked file; a test that wrote the panel extension under
// the user's own data directory would add a button to the user's top bar. A test sets its own with t.Setenv, which wins. One that
// forgets writes into the scratch directory, and Run fails the binary and
// names what was written. Run also leaves the flush to disk out of every
// write (fsutil.SkipFlush).
func Run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "revier-test-")
	if err != nil {
		panic(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	config, err := prepare(dir)
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("REVIER_CONFIG_HOME", config)
	_ = os.Setenv("REVIER_STATE_HOME", filepath.Join(dir, "state"))
	_ = os.Setenv("REVIER_SSH_CONFIG", filepath.Join(dir, "ssh_config"))
	_ = os.Setenv("KITTY_CONFIG_DIRECTORY", filepath.Join(dir, "kitty"))
	_ = os.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))
	_ = os.Setenv("XDG_DATA_HOME", filepath.Join(dir, "xdg-data"))
	_ = os.Setenv("HC_SOCKET", filepath.Join(dir, "hc.sock"))

	fsutil.SkipFlush()
	code := m.Run()
	if written := writtenSince(dir, config); len(written) > 0 {
		fmt.Fprintf(os.Stderr, "FAIL: a test wrote outside its own roots; give it a t.Setenv of REVIER_CONFIG_HOME, REVIER_STATE_HOME, REVIER_SSH_CONFIG, KITTY_CONFIG_DIRECTORY, XDG_CONFIG_HOME, XDG_DATA_HOME or HC_SOCKET:\n\t%s\n", strings.Join(written, "\n\t"))
		return 1
	}
	return code
}

// NoServiceManager leaves the test no user service manager to reach: run, a
// directory of the test's own, becomes XDG_RUNTIME_DIR, and no session bus is
// named. A start through the user's service manager then runs detached, as on
// a machine with none, and no test starts a unit in the user's own manager.
// The test fails when systemctl reaches a manager all the same.
func NoServiceManager(t *testing.T, run string) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", run)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	_ = os.Unsetenv("DBUS_SESSION_BUS_ADDRESS")
	if systemctl, err := exec.LookPath("systemctl"); err == nil {
		if exec.Command(systemctl, "--user", "--quiet", "show-environment").Run() == nil {
			t.Fatal("systemctl --user still reaches a service manager; a start through it would run in the user's own")
		}
	}
}

// NoTools sets PATH to one empty directory for the test, so the code under
// test finds no tool to start: the test starts no process, and mise's trust
// list is left as it was.
func NoTools(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
}

// Tool puts an executable called name first on PATH for the test, a script in
// which sh runs body. The PATH behind it stays: a second Tool stands beside
// the first, or before it under the same name. After NoTools, a test's Tools
// are the only tools it finds.
func Tool(t *testing.T, name, body string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// OwnGroup fails the test unless the tool called name, which run makes the
// code under test start, runs in a process group of its own: the ctrl+c a
// terminal sends to revier's group cancels a shutdown or a restore after its
// step, and must not end the call that step makes. The tool is a Tool that
// answers with an empty JSON list.
func OwnGroup(t *testing.T, name string, run func()) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "pgrp")
	Tool(t, name, "cut -d' ' -f5 /proc/$$/stat > '"+file+"'\necho '[]'")
	run()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("%s never ran: %v", name, err)
	}
	if pgrp, _ := strconv.Atoi(strings.TrimSpace(string(b))); pgrp == 0 || pgrp == syscall.Getpgrp() {
		t.Errorf("%s's process group = %d, want one other than revier's (%d)", name, pgrp, syscall.Getpgrp())
	}
}

// eventuallyLimit bounds Eventually. It is what a loaded machine can take: the
// live tests run beside the linter and the build.
const eventuallyLimit = 20 * time.Second

// Eventually polls until holds reports true, for what a process or a socket
// does a moment later, and fails the test at once when it does not within the
// limit. what names it in the failure.
func Eventually(t *testing.T, what string, holds func() bool) {
	t.Helper()
	deadline := time.Now().Add(eventuallyLimit)
	for !holds() {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %s", what, eventuallyLimit)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// SocketDir is a directory for a Unix socket of the test, removed when the
// test ends. A socket path is at most 107 bytes, and a long test name in
// t.TempDir's leaves too few of them for a long socket name, as a curtain's is.
// This one is short, and its ShortName tells which test left it behind.
func SocketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "rv-"+ShortName(t)+"-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// CaptureLog sends the default logger's lines, as JSON at Info and above, to
// the buffer it returns until the test ends. It sets the process-wide
// default, so a test that calls it must not run in parallel.
func CaptureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logged
}

// ShortName is at most 32 of the test name's letters and digits, enough to
// tell which test left a socket behind, and a hash of the whole name, so two
// tests whose names differ only in what was cut or dropped still differ. It
// is at most 40 bytes, short enough for a Unix socket path, which is at most
// 107 bytes.
func ShortName(t *testing.T) string {
	name := strings.Map(func(r rune) rune {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			return r
		}
		return -1
	}, strings.TrimPrefix(t.Name(), "Test"))
	sum := fnv.New32a()
	sum.Write([]byte(t.Name()))
	return fmt.Sprintf("%s%08x", name[:min(len(name), 32)], sum.Sum32())
}

// prepare makes the scratch configuration under dir and returns its root.
func prepare(dir string) (config string, err error) {
	config = filepath.Join(dir, "config")
	if err := os.Mkdir(config, 0o755); err != nil {
		return "", err
	}
	return config, os.WriteFile(filepath.Join(config, "config.toml"), []byte(noHosts), 0o644)
}

// writtenSince lists every path under dir that prepare did not make, and
// config/config.toml where its content changed or it is gone.
func writtenSince(dir, config string) []string {
	file := filepath.Join(config, "config.toml")
	var written []string
	if b, err := os.ReadFile(file); err != nil || string(b) != noHosts {
		written = append(written, file)
	}
	_ = filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		switch {
		case err != nil:
			written = append(written, fmt.Sprintf("%s: %v", path, err))
		case path == dir, path == config, path == file:
		default:
			written = append(written, path)
		}
		return nil
	})
	return written
}
