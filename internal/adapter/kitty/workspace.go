package kitty

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/internal/userunit"
)

// The workspace kitty: the one kitty process the view starts, and opens every
// new OS window in. One kitty serves every workspace: a kitty per workspace
// costs its memory for each. More than one can run, as where no service manager
// keeps two presses at once from starting two.

// workspaceName is the workspace kitty's own name for an OS window: the one
// of the window it hides, and of any window opened in it without a name, as
// one opened by hand. kitty takes a process's `--name` for those, and a
// workspace's name would make that window a second copy of the workspace.
const workspaceName = "revier-kitty"

// socketFile is the name of a workspace kitty's control socket in the runtime
// directory, which only the user can enter.
var socketFile = regexp.MustCompile(`^revier-kitty-\d+$`)

// PopupListenOn is the `--listen-on` address of the popup's kitty, "" when there
// is no runtime directory. It is no workspace kitty's, so no workspace opens
// there.
func PopupListenOn() string { return listenOn("kitty-{kitty_pid}") }

// listenOn is a `--listen-on` address: a socket file in the runtime directory,
// with `{kitty_pid}` for kitty to expand. It is "" when there is no runtime
// directory.
func listenOn(file string) string {
	dir := fsutil.RuntimeDir()
	if dir == "" {
		return ""
	}
	return "unix:" + filepath.Join(dir, file)
}

// workspaces lists the control sockets of the workspace kitties the kernel
// knows about.
func (r *remote) workspaces() []string {
	if r.sockets != nil {
		return r.sockets()
	}
	b, _ := os.ReadFile("/proc/net/unix")
	return socketsIn(string(b))
}

// socketsIn is the control sockets of the workspace kitties in one kernel
// socket table, in order. The table holds a socket file by its path, and only
// while a process is bound to it: a kitty that crashed leaves a file and no
// entry.
func socketsIn(table string) []string {
	dir := fsutil.RuntimeDir()
	var out []string
	for line := range strings.Lines(table) {
		f := strings.Fields(line)
		if len(f) >= 8 && isWorkspaceSocket(dir, f[len(f)-1]) {
			out = append(out, "unix:"+f[len(f)-1])
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// isWorkspaceSocket says whether the path is a workspace kitty's socket. dir is
// the runtime directory. A socket file is taken by the path it was bound to, as
// written, and never by what that path cleans to: the kernel table holds the
// paths of every user, and one with a `..` behind a symbolic link cleans to the
// runtime directory and is a file somewhere else. Only the slash before the
// file name may repeat: `$XDG_RUNTIME_DIR` can end in one.
func isWorkspaceSocket(dir, path string) bool {
	file, ok := strings.CutPrefix(path, dir)
	return dir != "" && ok && strings.HasPrefix(file, "/") && socketFile.MatchString(strings.TrimLeft(file, "/"))
}

// workspaceKitty is the socket of the workspace kitty, started when none
// answers.
func (r *remote) workspaceKitty(ctx context.Context) (string, error) {
	if s, ok := r.answering(ctx); ok {
		return s, nil
	}
	return r.startKitty(ctx)
}

// answering is the first workspace kitty socket that answers. The kernel
// lists a socket until its kitty has exited, so one that is listed can be one
// a launch would fail on.
func (r *remote) answering(ctx context.Context) (string, bool) {
	for _, s := range r.workspaces() {
		if _, err := r.kitten(ctx, s, "ls"); err == nil {
			return s, true
		}
	}
	return "", false
}

// startKitty starts the workspace kitty and waits for its control socket. It
// starts hidden, with no workspace in it, so every workspace opens the same
// way, and its hidden window keeps it running when the last workspace
// closes. That window runs sleep: a shell's startup files can start anything.
// `{kitty_pid}` is expanded by kitty, so the socket matches the name
// discovery looks for. With no runtime directory there is no place that is
// the user's alone, and no kitty is started: a socket anywhere else is one
// another user can connect to.
func (r *remote) startKitty(ctx context.Context) (string, error) {
	socket := listenOn("revier-kitty-{kitty_pid}")
	if socket == "" {
		return "", errors.New("kitty: XDG_RUNTIME_DIR is not set to an absolute path, so a new kitty has no private directory for its control socket")
	}
	if err := r.startProcess(ctx, "--listen-on", socket,
		"-o", "allow_remote_control=socket-only",
		"--name", workspaceName, "--start-as=hidden", "sleep", "infinity"); err != nil {
		return "", err
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if s, ok := r.answering(ctx); ok {
			return s, nil
		}
		if !time.Now().Before(deadline) {
			// kitty refuses --start-as=hidden before 0.42 and exits at once,
			// and under the service manager it says so in the journal alone.
			return "", fmt.Errorf("kitty: started the workspace kitty, but no control socket answered within 5s; it needs kitty %s or later, and `journalctl --user -u %s` has what it said", minKitty, workspaceUnit)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// workspaceUnit is the service the user's service manager runs the workspace
// kitty as. One name for it makes a second start while it runs fail, so two
// presses at once start one kitty, and names it to stop or restart.
const workspaceUnit = "revier-kitty"

// minKitty is the first kitty that starts hidden.
const minKitty = "0.42"

// startProcess starts the workspace kitty as a service of the user's service
// manager, so it has the session's login environment whatever process asked
// first: started from a shell, it would hand that shell's environment to
// every workspace after. Where there is none, kitty is
// started detached from this process.
func (r *remote) startProcess(ctx context.Context, args ...string) error {
	if r.start != nil {
		return r.start(ctx, args...)
	}
	kitty, err := exec.LookPath("kitty")
	if err != nil {
		return fmt.Errorf("kitty: start: %w", err)
	}
	err = userunit.Start(ctx, userunit.Unit{Name: workspaceUnit}, append([]string{kitty}, args...), func(ctx context.Context) error {
		return userunit.Run(ctx, kitty, append([]string{"--detach"}, args...)...)
	})
	if err != nil {
		return fmt.Errorf("kitty: start: %w", err)
	}
	return nil
}
