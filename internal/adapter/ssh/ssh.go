// Package ssh reaches the revier on another machine over an ssh command line:
// it asks for its version, and runs it there to work on the machine
// (machine.go), where what the two say is the relay adapter's. Nothing about
// the remote machine's terminal, its runtime or its agents is interpreted here;
// the revier there did that.
package ssh

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/internal/shell"
)

// Remote is a revier reached over ssh. Its host is the destination as ssh
// resolves it, so an alias in ~/.ssh/config works and so does user@machine.
// The zero value is unusable; construct it with New.
type Remote struct {
	host string
	run  func(ctx context.Context, args ...string) (stdout, stderr []byte, err error)
}

// New returns a remote for the host.
func New(host string) *Remote {
	r := &Remote{host: host}
	r.run = r.exec
	return r
}

// flags are what every call that reads an answer carries. BatchMode refuses to
// ask for a password, which the surface could not answer; the connect timeout
// bounds a host that is down, where ssh would otherwise wait for the kernel to
// give up; and the keepalives end a connection whose network went away within a
// minute. LogLevel has ssh write why it failed, which classify reads, also
// where the user's ssh configuration silences it. INFO is the default of ssh:
// at ERROR it leaves out some reasons, such as "Unable to negotiate". The ssh
// that it starts for a ProxyJump does not get the option.
//
// The calls to one host share one connection, whose master outlives the process
// that opened it by ControlPersist: a handshake is a quarter of a second where
// a call over the master is under ten milliseconds. The keepalives are the
// master's, so every call carries them. The socket lives under the runtime
// directory, which is the user's alone and is gone at logout; the path must
// stay under the socket limit, so its name is a hash of the destination.
// Without the directory - no runtime directory, or one that refuses a
// subdirectory - every call connects on its own: a directory under /tmp is not
// the user's alone.
func flags() []string {
	flags := []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=4", "-o", "LogLevel=INFO"}
	dir := fsutil.RuntimeDir()
	if dir == "" {
		return flags
	}
	dir = filepath.Join(dir, "revier")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return flags
	}
	return append(flags, "-o", "ControlMaster=auto", "-o", "ControlPath="+filepath.Join(dir, "ssh-%C"), "-o", "ControlPersist=10m")
}

// login wraps a command line in the login shell of the user on the remote.
// sshd runs a command in a shell that reads no profile, so a PATH set there -
// ~/.local/bin, where Claude Code installs - is missing: the remote revier
// then found no `claude`, and every agent read as unknown. sshd always sets
// SHELL, and it is $SHELL and not ${SHELL:-sh} because the line is parsed by
// that login shell, and fish rejects the braces. The line is one word,
// quoted by shell.Quote, which a POSIX shell and fish read alike: the line
// passes through the login shell and then through $SHELL -lc, and a user's
// login shell can be either.
func login(line string) string {
	return `exec "$SHELL" -lc ` + shell.Quote(line)
}

// quiet is login for a command whose output is read: what the profile writes
// on the way - a greeting, a version manager's notice - goes to stderr, and
// only the command's own stdout comes back, else a profile that says one
// word breaks the answer.
func quiet(line string) string {
	return login(line+" >&3") + " 3>&1 1>&2"
}

// exec runs one command on the remote and returns what it wrote, also when
// it failed: what a remote revier said of its failure is on stderr. The remote
// shell joins the words ssh is given back into one line, so each is quoted
// here to reach the remote revier as the one argument it was. A failure is
// classified: what ssh or the remote shell said, in one line that says what
// to do about it. A failure the remote revier ended itself is a failedThere.
func (r *Remote) exec(ctx context.Context, args ...string) ([]byte, []byte, error) {
	words := make([]string, len(args))
	for i, a := range args {
		words[i] = shell.Quote(a)
	}
	full := append(flags(), "--", r.host, quiet(strings.Join(words, " ")))
	var out, errb bytes.Buffer
	c := exec.CommandContext(ctx, "ssh", full...)
	c.Stdout, c.Stderr = &out, &errb
	// A call over the shared connection hands its output to the master,
	// which holds it open until the remote command ends, or until the
	// keepalives give a dead network up a minute later. The call is over at
	// its context, so the wait for its output is bounded too.
	c.WaitDelay = waitDelay
	if err := procgroup.Run(c); err != nil {
		failed := classify(ctx, r.host, args, errb.String(), err)
		if status(err) == revierStatus {
			failed = failedThere{failed}
		}
		return out.Bytes(), errb.Bytes(), failed
	}
	return out.Bytes(), errb.Bytes(), nil
}

// revierStatus is the status a remote revier exits with when it fails. ssh
// passes it through. A call that was killed, a connection that dropped and
// a revier that panicked each end with another status.
const revierStatus = 1

// failedThere is a call that the remote revier ended itself, with
// revierStatus: what it wrote is all it had to say.
type failedThere struct{ error }

func (f failedThere) Unwrap() error { return f.error }

// waitDelay is how long a call whose context ended waits for its output to
// close.
const waitDelay = time.Second

// Version asks the remote revier for its version: the word after "revier"
// in what `revier version` prints, which every revier has. A machine that
// answers and has no revier is revier.ErrNoRevier.
func (r *Remote) Version(ctx context.Context) (string, error) {
	out, _, err := r.run(ctx, "revier", "version")
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(out))
	if len(fields) < 2 || fields[0] != "revier" {
		return "", fmt.Errorf("%s: revier version: %q is no version", r.host, strings.TrimSpace(string(out)))
	}
	return fields[1], nil
}
