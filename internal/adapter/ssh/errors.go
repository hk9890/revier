package ssh

import (
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strings"

	"github.com/hk9890/revier/internal/sshconfig"
	"github.com/hk9890/revier/pkg/revier"
)

// A failed ssh writes its reason to stderr, and the reason is nearly always
// one of a handful: the host key is not known, the key was refused, the
// machine is not there, or it is there and has no revier. Passing that text
// through named the fault in ssh's words and left the reader to work out what
// to do about it. classify says the same thing in one line, cause then
// remedy, and passes anything it does not know through as it stands.
//
// OpenSSH is not translated, so matching its own words holds wherever ssh
// runs: the macOS and the Windows builds say the same. Its own failures are
// told apart from the remote's by the status it exits with - 255 is ssh's
// and nothing else's - so a remote revier that says "permission denied"
// about a file of its own is not read as a refused key. The remote's own
// reasons are matched on the status first, which every POSIX shell and
// cmd.exe agree on, and on words only where they differ.

// sshStatus is the status ssh exits with when the failure is its own.
const sshStatus = 255

// notFound are the statuses a shell uses for a command it cannot find: 127 in
// every POSIX shell, 9009 in cmd.exe.
var notFound = map[int]bool{127: true, 9009: true}

// sshReasons are the failures ssh itself reports, in the words it reports
// them in, each with what the reader can do about it. The first match wins: a
// changed or a revoked host key fails the verification too, and the advice to
// accept it would be wrong. A key is revoked by a mark in known_hosts or by the
// file that RevokedHostKeys names, and ssh words the two differently. With a file
// it cannot read, it refuses every key. HOST stands for the machine, and PORT for
// the port ssh tried.
var sshReasons = []struct{ match, say string }{
	{"identification has changed", "its host key is not the one this machine knows - run `ssh HOST` and read what it says"},
	{"revoked host key detected", "its host key is revoked on this machine - run `ssh HOST` and read what it says"},
	{"revoked by file", "its host key is revoked on this machine - run `ssh HOST` and read what it says"},
	{"in revoked keys file", "ssh cannot read its file of revoked host keys - run `ssh HOST` and read what it says"},
	{"host key verification failed", "host key not known - run `ssh HOST` once to accept it"},
	{"could not resolve hostname", "hostname does not resolve"},
	{"permission denied", "ssh refused the key - revier cannot type a password, so set up key auth"},
	{"connection timed out", "no answer on port PORT"},
	{"operation timed out", "no answer on port PORT"},
	{"connection refused", "nothing is listening on port PORT"},
	{"no route to host", "the machine is not reachable"},
}

// triedPort is ssh's own words, in lower case, for the host and the port it could
// not connect to.
var triedPort = regexp.MustCompile(`connect to host (\S+) port (\d+):`)

// shellReasons are what the machine at the other end says when it answers but
// runs nothing: a git host, which has a shell that takes git and no more.
var shellReasons = []struct{ match, say string }{
	{"does not provide shell access", "no shell there - it is a git host, not a machine"},
	{"invalid command", "no shell there - it is a git host, not a machine"},
}

// classify turns one failed call into the line the reader sees. args is the
// command that was run, kept only in the fallback, where the reason is
// unknown and the whole of what happened is worth reading.
func classify(ctx context.Context, host string, args []string, stderr string, err error) error {
	msg := strings.TrimSpace(stderr)
	low := strings.ToLower(msg)
	if status(err) == sshStatus {
		if say, ok := match(sshReasons, low); ok {
			return reason(host, withPort(host, say, low))
		}
	}
	if say, ok := match(shellReasons, low); ok {
		return reason(host, say)
	}
	if isNotFound(low, err) {
		return noRevier{reason(host, "no revier on the PATH of the login shell there - install it, or set PATH in that shell's profile")}
	}
	if errors.Is(err, exec.ErrNotFound) {
		return reason(host, "no ssh on this machine")
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return reason(host, "no answer before the wait ran out")
	}
	if msg == "" {
		msg = err.Error()
	}
	return errors.New(host + ": " + strings.Join(args, " ") + ": " + oneLine(msg))
}

// withPort puts the port ssh tried into a reason, with the host where that is
// another one, such as a jump host, and leaves it out where ssh named none, as
// behind a jump host.
func withPort(host, say, low string) string {
	tried := triedPort.FindStringSubmatch(low)
	switch {
	case tried == nil:
		return strings.ReplaceAll(say, " on port PORT", "")
	case !isMachine(tried[1], host):
		return strings.ReplaceAll(say, "PORT", tried[2]+" of "+tried[1])
	}
	return strings.ReplaceAll(say, "PORT", tried[2])
}

// isMachine reports whether the host ssh tried, in lower case, is the machine the
// user calls host, by that name or by the one the ssh configuration gives it.
func isMachine(tried, host string) bool {
	host = strings.ToLower(host[strings.LastIndex(host, "@")+1:])
	if tried == host {
		return true
	}
	path, err := sshconfig.Path()
	if err != nil {
		return false
	}
	file, err := sshconfig.Read(path)
	if err != nil {
		return false
	}
	return tried == strings.ToLower(strings.ReplaceAll(file.HostName(host), "%h", host))
}

func match(reasons []struct{ match, say string }, low string) (string, bool) {
	for _, r := range reasons {
		if strings.Contains(low, r.match) {
			return r.say, true
		}
	}
	return "", false
}

// status is what the command exited with, or -1 where it did not run at all.
func status(err error) int {
	var exit interface{ ExitCode() int }
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return -1
}

// isNotFound reports whether the remote shell could not find revier. It is
// not the same as revier not being installed, and the message does not say
// it is: a shim under a version manager is on the PATH of an interactive
// shell and not on the one of a login shell, so the machine that answers
// "command not found" is as often as not a machine with revier on it.
//
// The words count only where they name revier. A revier that ran, and failed
// because a command of its own was not found, says the same words about that
// command, and its PATH is not the fault.
func isNotFound(low string, err error) bool {
	if low == "" {
		return notFound[status(err)]
	}
	return strings.Contains(low, "command not found: revier") ||
		strings.Contains(low, "revier: command not found") ||
		strings.Contains(low, "revier: not found") ||
		strings.Contains(low, "'revier' is not recognized") ||
		strings.Contains(low, "unknown command: revier")
}

// isOlder reports whether the remote revier ran and did not know the command:
// its words for a command a newer revier added. Some releases print their whole
// usage ahead of them.
func isOlder(low string) bool {
	return strings.Contains(low, `unknown command "`)
}

// noRevier is the line for a machine whose shell found no revier, which is
// revier.ErrNoRevier to a caller that tells the states of a machine apart.
type noRevier struct{ error }

func (noRevier) Unwrap() error { return revier.ErrNoRevier }

func reason(host, say string) error {
	return errors.New(host + ": " + strings.ReplaceAll(say, "HOST", host))
}

// oneLine folds a reason of several lines into one, because the footer that
// shows it has one line. ssh's own reasons are one line already; a remote
// shell's need not be.
func oneLine(s string) string {
	lines := strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' })
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return strings.Join(lines, "; ")
}
