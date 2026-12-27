package ssh_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/ssh"
)

// record replaces ssh with a function that keeps the argv and answers with
// out, or fails with err.
func record(r *ssh.Remote, out string, err error) *[][]string {
	var calls [][]string
	r.SetRunner(func(_ context.Context, args ...string) ([]byte, []byte, error) {
		calls = append(calls, args)
		return []byte(out), nil, err
	})
	return &calls
}

// Version is the word after "revier" in what `revier version` prints.
func TestVersionReadsTheWordAfterRevier(t *testing.T) {
	r := ssh.New("buildbox")
	calls := record(r, "revier 0.21.0 (c7566fe, 2026-10-26T00:38:30Z)\n", nil)

	got, err := r.Version(context.Background())
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	if want := []string{"revier", "version"}; len(*calls) != 1 || !slices.Equal((*calls)[0], want) {
		t.Errorf("ran %v, want one call %v", *calls, want)
	}
	if got != "0.21.0" {
		t.Errorf("version = %q, want 0.21.0", got)
	}
}

// An answer that is not revier's is an error, not a version.
func TestVersionRefusesAnAnswerThatIsNotRevier(t *testing.T) {
	r := ssh.New("buildbox")
	record(r, "hello from the profile\n", nil)
	if v, err := r.Version(context.Background()); err == nil {
		t.Errorf("Version = %q, want an error", v)
	}
}

// sshd runs a command in a shell that read no profile, where a PATH set in
// one - the directory Claude Code installs into - is missing. The command
// line runs in the user's login shell instead, as one word. The shell is
// $SHELL, which sshd sets, and not ${SHELL:-sh}: the line is parsed by that
// login shell, and fish rejects the braces. The word is quoted as shell.Quote
// quotes, which fish and a POSIX shell read alike; fish_test.go and
// ssh_live_test.go read it through each.
func TestACommandRunsInTheLoginShell(t *testing.T) {
	got := ssh.Login("revier list --json '$HOME'")
	want := `exec "$SHELL" -lc 'revier list --json '\''$HOME'\'''`
	if got != want {
		t.Errorf("login = %s, want %s", got, want)
	}
}

// A profile that writes to stdout - a greeting, a version manager's notice -
// would precede the JSON. A read command's stdout is moved aside before the
// login shell runs, and the profile's goes to stderr; ssh_live_test.go runs
// the line in a real shell.
func TestAReadCommandKeepsTheProfileOutOfItsStdout(t *testing.T) {
	line := ssh.Quiet("revier list --json far")
	if want := ssh.Login("revier list --json far >&3") + " 3>&1 1>&2"; line != want {
		t.Fatalf("quiet = %s, want %s", line, want)
	}
}

func TestOptionsNeverAskForAPassword(t *testing.T) {
	opts := strings.Join(ssh.Flags(), " ")
	if !strings.Contains(opts, "BatchMode=yes") || !strings.Contains(opts, "ConnectTimeout=") {
		t.Errorf("options = %q, want BatchMode and a connect timeout", opts)
	}
}

// classify reads the reason in what ssh writes, and a LogLevel in the user's ssh
// configuration can leave that out, such as the warning of a changed host key.
func TestSSHWritesItsReasonWhateverTheUsersLogLevel(t *testing.T) {
	if flags := ssh.Flags(); !slices.Contains(flags, "LogLevel=INFO") {
		t.Errorf("flags = %q, want LogLevel=INFO", flags)
	}
}

// Every call to a host goes over one connection: a handshake is most of what a
// call costs. Every call probes the connection too, since the keepalives are
// the master's and any call may be the one that opens it. The socket's
// directory exists before ssh is asked to write there, is the user's alone, and
// its path stays under the limit a unix socket path has.
func TestEveryCallSharesOneConnection(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	line := strings.Join(ssh.Flags(), " ")
	if !strings.Contains(line, "ControlMaster=auto") || !strings.Contains(line, "ControlPersist=") {
		t.Errorf("%q: want a shared connection", line)
	}
	if !strings.Contains(line, "ServerAliveInterval=") || !strings.Contains(line, "ServerAliveCountMax=") {
		t.Errorf("%q: want a probed connection", line)
	}
	var path string
	for _, f := range ssh.Flags() {
		if p, ok := strings.CutPrefix(f, "ControlPath="); ok {
			path = p
		}
	}
	if path == "" {
		t.Fatalf("connection = %q, want a ControlPath", ssh.Flags())
	}
	info, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatalf("%s: %v; want the directory made", filepath.Dir(path), err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("%s: mode %v; want the directory the user's alone", filepath.Dir(path), info.Mode())
	}
	if !strings.HasSuffix(path, "%C") {
		t.Errorf("path = %s, want the destination's hash, not its name", path)
	}
}

// Without a runtime directory there is nowhere that is the user's alone for
// the socket, so every call connects on its own, still probed.
// A relative path names no such directory, and nothing is made below the
// current one.
func TestNoRuntimeDirectoryMeansNoSharedConnection(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, dir := range []string{"", "run"} {
		t.Setenv("XDG_RUNTIME_DIR", dir)
		line := strings.Join(ssh.Flags(), " ")
		if strings.Contains(line, "ControlPath=") || !strings.Contains(line, "ServerAliveInterval=") {
			t.Errorf("XDG_RUNTIME_DIR=%q: connection = %q, want keepalives and no socket", dir, line)
		}
	}
	if _, err := os.Stat("run"); !os.IsNotExist(err) {
		t.Errorf("the relative directory: err = %v, want none made", err)
	}
}
