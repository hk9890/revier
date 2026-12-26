package ssh

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"

	"github.com/hk9890/revier/internal/shell"
)

// The two ways the revier here reaches the revier of another machine to work
// on it: Relay runs a command there with the line its windows are drawn over,
// and Window shows one terminal. Nothing else knows that ssh carries them.
//
// Each makes a connection of its own. Over the shared one, a silence would end
// every window at once, and the socket of Relay would outlive its command.

// own are the flags of such a connection: no question, no agent and no X11
// for the machine, no escape character in what is typed, and an end within
// about ten seconds of silence.
var own = []string{
	"-o", "BatchMode=yes", "-o", "ConnectTimeout=5", "-o", "ServerAliveInterval=3", "-o", "ServerAliveCountMax=3",
	"-o", "ControlMaster=no", "-o", "ControlPath=none", "-o", "LogLevel=ERROR", "-o", "RemoteCommand=none", "-e", "none", "-a", "-x",
}

// Relay is the ssh that runs args on the machine, and carries the socket at
// here to there on it. With tty the command gets a terminal. A socket that is
// not carried is the command's to miss: ssh ends on a forwarding that fails
// only for all of them, the user's own included, whose port another connection
// can hold.
//
// The end of ctx asks ssh to end, which gives the terminal back as it found it.
func (r *Remote) Relay(ctx context.Context, there, here string, tty bool, args ...string) *exec.Cmd {
	flags := append(append([]string{}, own...), "-o", "ExitOnForwardFailure=no", "-R", there+":"+here)
	return r.command(ctx, flags, tty, args)
}

// Window is the ssh that shows one terminal of the machine: args run there on
// this terminal. Once the machine let it in, and before args run, it runs
// connected here, on this terminal. No forwarding of the user's ssh
// configuration is made, since a second window could not make it again.
func (r *Remote) Window(connected []string, args ...string) *exec.Cmd {
	words := make([]string, len(connected))
	for i, w := range connected {
		// ssh expands a % in the command.
		words[i] = strings.ReplaceAll(shell.Quote(w), "%", "%%")
	}
	return r.command(context.Background(), append(append([]string{}, own...), "-o", "ClearAllForwardings=yes",
		"-o", "PermitLocalCommand=yes", "-o", "LocalCommand="+strings.Join(words, " ")), true, args)
}

func (r *Remote) command(ctx context.Context, flags []string, tty bool, args []string) *exec.Cmd {
	words := make([]string, len(args))
	for i, a := range args {
		words[i] = shell.Quote(a)
	}
	there, pty := quiet(strings.Join(words, " ")), "-T"
	if tty {
		there, pty = login(strings.Join(words, " ")), "-tt"
	}
	c := exec.CommandContext(ctx, "ssh", append(flags, pty, "--", r.host, there)...)
	c.Cancel = func() error { return c.Process.Signal(syscall.SIGTERM) }
	c.WaitDelay = waitDelay
	return c
}

// Ended reports whether err is the end of the command on the machine, and its
// status. Any other end is ssh's own, which Reason explains.
func Ended(err error) (code int, ended bool) {
	if err == nil {
		return 0, true
	}
	code = status(err)
	return code, code >= 0 && code != sshStatus
}

// Reason is why the ssh that Relay or Window gave failed, in one line, from
// what it wrote to stderr. refused says that a try again cannot help until the
// person changes something: the key was refused or the host key is not the
// known one.
func (r *Remote) Reason(stderr string, err error) (why error, refused bool) {
	low := strings.ToLower(stderr)
	refused = status(err) == sshStatus && (strings.Contains(low, "host key verification failed") || strings.Contains(low, "permission denied"))
	if strings.TrimSpace(stderr) == "" && status(err) == sshStatus {
		return reason(r.host, "the connection ended"), false
	}
	return classify(context.Background(), r.host, []string{"revier"}, stderr, err), refused
}

// Check runs args on the machine, and returns why the machine cannot be
// worked on when they fail, in one line.
func (r *Remote) Check(ctx context.Context, args ...string) error {
	_, stderr, err := r.run(ctx, args...)
	if !RefusedThere(err) {
		return err
	}
	if why := r.Refusal(string(stderr), err); why != nil {
		return failedThere{why}
	}
	return nil
}

// RefusedThere reports the error of a Check that the revier on the machine ended
// itself: ssh reached the machine.
func RefusedThere(err error) bool { return errors.As(err, new(failedThere)) }

// Refusal is why the revier on the machine ended before it began, from what it
// wrote to stderr: its own reason, or that it is too old to know the command.
// It is nil where stderr holds no reason of a revier's.
func (r *Remote) Refusal(stderr string, err error) error {
	if isOlder(strings.ToLower(stderr)) {
		return reason(r.host, "its revier cannot be used from another machine yet - update revier on HOST")
	}
	if isNotFound(strings.ToLower(stderr), err) {
		return classify(context.Background(), r.host, []string{"revier"}, stderr, err)
	}
	if said := Said(stderr); said != nil {
		return fmt.Errorf("%s: %w", r.host, said)
	}
	return nil
}

// Said is the last line revier wrote to stderr about a failure, nil for none.
func Said(stderr string) error {
	var said error
	for l := range strings.Lines(stderr) {
		if m, ok := strings.CutPrefix(strings.TrimSpace(l), "revier: "); ok && !strings.HasPrefix(m, "warning: ") {
			said = errors.New(m)
		}
	}
	return said
}
