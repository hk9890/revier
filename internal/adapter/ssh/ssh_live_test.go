//go:build live

// Layer L4: the command lines the adapter builds, run through a real POSIX
// shell on this machine, with no ssh and no host.
package ssh_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/ssh"
	"github.com/hk9890/revier/internal/testenv"
)

// A login shell that prints from its profile, then runs the read line: the
// answer alone reaches stdout, and the profile's greeting goes to stderr.
func TestAReadCommandKeepsTheProfileOutOfItsStdoutInAShell(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(home+"/.profile", []byte("echo welcome\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	c := exec.Command("sh", "-c", ssh.Quiet("printf '[]'"))
	c.Env = append(os.Environ(), "SHELL=sh", "HOME="+home)
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if out.String() != "[]" || !strings.Contains(errb.String(), "welcome") {
		t.Errorf("stdout %q, stderr %q; want the answer alone on stdout and the profile on stderr", out.String(), errb.String())
	}
}

// ssh runs in a process group of its own.
func TestSSHRunsInAProcessGroupOfItsOwn(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	testenv.OwnGroup(t, "ssh", func() { _, _ = ssh.New("box").Version(context.Background()) })
}

// loginShells are the shells installed here that a user's login shell on a
// host may be, by the path sshd would set SHELL to. fish is one when this
// machine has it.
func loginShells(t *testing.T) []string {
	t.Helper()
	var found []string
	for _, name := range []string{"sh", "bash", "dash", "zsh", "fish"} {
		if path, err := exec.LookPath(name); err == nil {
			found = append(found, path)
		}
	}
	if len(found) == 0 {
		t.Skip("no shell installed")
	}
	return found
}

// asTheHost puts a stand-in ssh first on PATH that hands its last word to
// login, as sshd hands the command line to the user's login shell with
// SHELL set to it, and a stand-in revier that writes its arguments to the
// file it returns. HOME and ZDOTDIR are
// scratch, so no profile of the user's runs.
func asTheHost(t *testing.T, login string) string {
	t.Helper()
	home := t.TempDir()
	argv := filepath.Join(home, "argv")
	testenv.Tool(t, "ssh", "for a; do last=$a; done\nexec \"$SHELL\" -c \"$last\"")
	testenv.Tool(t, "revier", "printf '%s\\0' \"$@\" > '"+argv+"'")
	t.Setenv("SHELL", login)
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", home)
	t.Setenv("XDG_RUNTIME_DIR", "")
	return argv
}

// argsOf reads what the stand-in revier was last run with, and removes the
// file for the next run.
func argsOf(t *testing.T, file string) []string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("revier never ran on the host: %v", err)
	}
	_ = os.Remove(file)
	return strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00")
}

// Each argument reaches the revier on the host as the one word it was,
// whichever shell the user logs in with there: the line passes through that
// shell, then through $SHELL -lc, and a POSIX shell and fish each read it.
func TestAnAwkwardArgumentReachesTheHostAsOneWordInEveryLoginShell(t *testing.T) {
	for _, login := range loginShells(t) {
		t.Run(filepath.Base(login), func(t *testing.T) {
			file := asTheHost(t, login)
			box, args := ssh.New("buildbox"), append([]string{"revier"}, awkward...)
			for name, run := range map[string]func() error{
				"a call that reads the answer": func() error { return box.Check(t.Context(), args...) },
				"a command with a terminal":    box.Relay(t.Context(), "/there", "/here", true, args...).Run,
				"a command with none":          box.Relay(t.Context(), "/there", "/here", false, args...).Run,
				"a window":                     box.Window([]string{"true"}, args...).Run,
			} {
				if err := run(); err != nil {
					t.Errorf("%s: %v", name, err)
				} else if got := argsOf(t, file); !slices.Equal(got, awkward) {
					t.Errorf("%s: on the host revier got %q, want %q", name, got, awkward)
				}
			}
		})
	}
}
