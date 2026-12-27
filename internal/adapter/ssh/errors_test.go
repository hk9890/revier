package ssh_test

import (
	"errors"
	"os"
	"path/filepath"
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
		{"revoked keys file", "Error checking host key ED25519 SHA256:o/gl58Dk in revoked keys file /etc/ssh/revoked_keys: No such file or directory\nHost key verification failed.", "cannot read its file of revoked host keys", status255},
		{"auth", "user@desk: Permission denied (publickey,password).", "key auth", status255},
		{"dns", "ssh: Could not resolve hostname nope: Name or service not known", "does not resolve", status255},
		{"timeout", "ssh: connect to host router port 22: Connection timed out", "no answer on port 22", status255},
		{"timeout on macos", "ssh: connect to host router port 22: Operation timed out", "no answer on port 22", status255},
		{"refused", "ssh: connect to host router port 22: Connection refused", "nothing is listening", status255},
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

// A revoked host key can be a stolen one, so the reason never advises to accept
// it. ssh says so in two ways: for a mark in known_hosts, and for the file that
// RevokedHostKeys names.
func TestClassifyNeverAdvisesToAcceptARevokedHostKey(t *testing.T) {
	for name, stderr := range map[string]string{
		"known_hosts": `@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@
@       WARNING: REVOKED HOST KEY DETECTED!               @
@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@
The ED25519 host key for router is marked as revoked.
This could mean that a stolen key is being used to
impersonate this host.
ED25519 host key for router was revoked and you have requested strict checking.
Host key verification failed.`,
		"RevokedHostKeys": `Host key ED25519 SHA256:NUOUBQQMp82MY/RAahgEOCiMm+YLjONhU+cJsaJTqe8 revoked by file /etc/ssh/revoked_keys
Host key verification failed.`,
	} {
		t.Run(name, func(t *testing.T) {
			got := ssh.Classify("router", nil, stderr, exitStatus(255)).Error()
			if !strings.Contains(got, "its host key is revoked") || strings.Contains(got, "accept") {
				t.Errorf("classify = %q, want the key named as revoked and no advice to accept it", got)
			}
		})
	}
}

// The port is the one ssh tried, which `~/.ssh/config` can set, and none where
// ssh names none, as behind a jump host. Where ssh tried another host than the
// machine, as a jump host, the reason names that host.
func TestClassifyNamesThePortSshTried(t *testing.T) {
	sshConfig := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(sshConfig, []byte("Host router\n  HostName 192.0.2.7\nHost *.lan\n  HostName %h.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REVIER_SSH_CONFIG", sshConfig)
	for _, tc := range []struct{ host, stderr, want string }{
		{"router", "ssh: connect to host 192.0.2.7 port 22: Connection refused", "nothing is listening on port 22"},
		{"router", "ssh: connect to host 192.0.2.7 port 2222: Connection refused", "nothing is listening on port 2222"},
		{"router", "ssh: connect to host 192.0.2.7 port 2222: Connection timed out", "no answer on port 2222"},
		{"router", "ssh: connect to host 192.0.2.7 port 2222: Operation timed out", "no answer on port 2222"},
		{"me@Box", "ssh: connect to host box port 2222: Connection refused", "nothing is listening on port 2222"},
		{"nas.lan", "ssh: connect to host nas.lan.example.com port 2222: Connection refused", "nothing is listening on port 2222"},
		{"router", "ssh: connect to host Jump.example.com port 2222: Connection refused", "nothing is listening on port 2222 of jump.example.com"},
		{"router", "channel 0: open failed: connect failed: Connection refused", "nothing is listening"},
		{"router", "channel 0: open failed: connect failed: Connection timed out", "no answer"},
	} {
		if got := ssh.Classify(tc.host, nil, tc.stderr, exitStatus(255)).Error(); got != tc.host+": "+tc.want {
			t.Errorf("classify of %q for %s = %q, want %q", tc.stderr, tc.host, got, tc.want)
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
	err := ssh.Classify("box", []string{"revier", "version"}, "ssh: connect to host box port 22: Connection refused", exitStatus(255))
	if errors.Is(err, revier.ErrNoRevier) {
		t.Errorf("classify = %v, want a refused connection not to be revier.ErrNoRevier", err)
	}
}
