package ssh_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/ssh"
	"github.com/hk9890/revier/pkg/revier"
)

// What ssh says is not what the reader needs to know. Each of its usual
// failures is one line naming the cause and what to do about it.
func TestClassifyNamesTheCauseAndTheRemedy(t *testing.T) {
	status255 := exitStatus(255)
	for _, tc := range []struct {
		name, stderr, want string
		err                error
	}{
		{"host key", "Host key verification failed.", "run `ssh router` once", status255},
		{"changed host key", "@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @\nHost key verification failed.", "not the one this machine knows", status255},
		{"auth", "user@desk: Permission denied (publickey,password).", "key auth", status255},
		{"dns", "ssh: Could not resolve hostname nope: Name or service not known", "does not resolve", status255},
		{"timeout", "ssh: connect to host x port 22: Connection timed out", "no answer on port 22", status255},
		{"timeout on macos", "ssh: connect to host x port 22: Operation timed out", "no answer on port 22", status255},
		{"refused", "ssh: connect to host x port 22: Connection refused", "nothing is listening", status255},
		{"git host", "Invalid command: revier list --json\n  You appear to be using ssh to clone a git:// URL.", "git host", exitStatus(1)},
		{"git host that says so", "You've successfully authenticated, but GitHub does not provide shell access.", "git host", exitStatus(1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ssh.Classify("router", []string{"revier", "list", "--json"}, tc.stderr, tc.err).Error()
			if !strings.HasPrefix(got, "router: ") || !strings.Contains(got, tc.want) {
				t.Errorf("classify = %q, want the host and %q", got, tc.want)
			}
			if strings.Contains(got, "revier list --json") {
				t.Errorf("classify = %q, want no command in a known failure", got)
			}
		})
	}
}

// The port is the one ssh tried, which `~/.ssh/config` can set, and none where
// ssh names none, as behind a jump host. One of the jump host names that host.
func TestClassifyNamesThePortSshTried(t *testing.T) {
	for stderr, want := range map[string]string{
		"ssh: connect to host x port 22: Connection refused":                                                             "router: nothing is listening on port 22",
		"ssh: connect to host x port 2222: Connection refused":                                                           "router: nothing is listening on port 2222",
		"ssh: connect to host x port 2222: Connection timed out":                                                         "router: no answer on port 2222",
		"ssh: connect to host x port 2222: Operation timed out":                                                          "router: no answer on port 2222",
		"ssh: connect to host Jump.example.com port 2222: Connection timed out\nConnection closed by UNKNOWN port 65535": "router: no answer on port 2222 of jump.example.com",
		"channel 0: open failed: connect failed: Connection refused":                                                     "router: nothing is listening",
		"channel 0: open failed: connect failed: Connection timed out":                                                   "router: no answer",
	} {
		if got := ssh.Classify("router", nil, stderr, exitStatus(255)).Error(); got != want {
			t.Errorf("classify of %q = %q, want %q", stderr, got, want)
		}
	}
}

// A shell that cannot find revier says so in its own words, which differ by
// shell and by platform. The status it exits with does not.
func TestClassifySeesTheShellCannotFindRevier(t *testing.T) {
	for _, tc := range []struct {
		name, stderr string
		err          error
	}{
		{"by status", "", exitStatus(127)},
		{"zsh", "zsh:1: command not found: revier", exitStatus(127)},
		{"bash", "bash: line 1: revier: command not found", exitStatus(127)},
		{"powershell", "The term 'revier' is not recognized as a name of a cmdlet.", exitStatus(1)},
		{"dash", "sh: 1: revier: not found", exitStatus(127)},
		{"fish", "fish: Unknown command: revier", exitStatus(127)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ssh.Classify("box", nil, tc.stderr, tc.err)
			got := err.Error()
			if !strings.Contains(got, "PATH of the login shell") || !strings.Contains(got, "install it") {
				t.Errorf("classify = %q, want the login shell's PATH named, and the install", got)
			}
			if strings.Contains(got, "zshenv") || strings.Contains(got, "mise") {
				t.Errorf("classify = %q, want no advice for one shell alone", got)
			}
			if !errors.Is(err, revier.ErrNoRevier) {
				t.Errorf("classify = %v, want it to be revier.ErrNoRevier", err)
			}
		})
	}
}

// A revier that ran and could not find a command of its own is not a revier
// missing from the PATH: its words are passed through.
func TestClassifyDoesNotReadAnotherMissingCommandAsRevier(t *testing.T) {
	for _, tc := range []struct {
		name, stderr string
		err          error
	}{
		{"exit 1", "probe: sh: mise: command not found", exitStatus(1)},
		{"exit 127", "sh: 1: mise: not found", exitStatus(127)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ssh.Classify("box", []string{"revier", "list"}, tc.stderr, tc.err).Error()
			if strings.Contains(got, "login shell") || !strings.Contains(got, "mise") {
				t.Errorf("classify = %q, want the remote's own words passed through", got)
			}
		})
	}
}

// A failure nothing here knows is passed through whole: the command that was
// run, and what it said, on one line.
func TestClassifyPassesAnUnknownFailureThrough(t *testing.T) {
	got := ssh.Classify("box", []string{"revier", "list"}, "config error: bad toml\nline 3", exitStatus(2)).Error()
	want := "box: revier list: config error: bad toml; line 3"
	if got != want {
		t.Errorf("classify = %q, want %q", got, want)
	}
}

// ssh's own failures are the ones it exits 255 with. A remote revier that
// says "permission denied" about a file of its own is not a refused key.
func TestClassifyDoesNotReadTheRemotesWordsAsSshsOwn(t *testing.T) {
	got := ssh.Classify("box", []string{"revier", "list"}, "open /etc/revier: permission denied", exitStatus(1)).Error()
	if strings.Contains(got, "key auth") {
		t.Errorf("classify = %q, want the remote's own words passed through", got)
	}
}

// Only a shell that found no revier is revier.ErrNoRevier: a machine that
// does not answer is not one that answers with no revier.
func TestClassifyIsNoRevierOnlyWhereTheShellFoundNone(t *testing.T) {
	err := ssh.Classify("box", []string{"revier", "version"}, "ssh: connect to host x port 22: Connection refused", exitStatus(255))
	if errors.Is(err, revier.ErrNoRevier) {
		t.Errorf("classify = %v, want a refused connection not to be revier.ErrNoRevier", err)
	}
}
