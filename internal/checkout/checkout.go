// Package checkout is what revier does to a project's directory rather than to
// its windows: it reads the origin a new project records, clones the
// repository of a project whose directory is missing, and trusts the mise
// configuration of a checkout it created or adopted. revier clones because a
// project file travels between machines and its checkout does not.
//
// Cloning is the only write revier makes outside its own configuration and
// state. It runs only on an explicit open, or for an agent a script asks for -
// never as a side effect of a survey. git's output goes to the writer the caller
// gives: the CLI's terminal, or nowhere for the TUI, which draws on its terminal
// itself.
package checkout

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/pkg/revier"
)

// ErrNoGitURL means a project's directory is missing and its file records no
// repository to clone it from. Only the user can fix that, by adding git_url.
var ErrNoGitURL = errors.New("the project file records no git_url to clone it from")

// CloneError is a clone that was handed to git and failed. Reason is why: in
// git's words with what to check, or the run's own error first when git said
// nothing fatal, as when it did not start or was interrupted.
type CloneError struct {
	Project revier.ProjectName
	URL     string
	Reason  string
	err     error
}

func (e *CloneError) Error() string {
	return fmt.Sprintf("project %q: cannot clone %s: %s", e.Project, e.URL, e.Reason)
}

func (e *CloneError) Unwrap() error { return e.err }

// Unattended is the out of a caller that nobody watches, such as a script's
// `revier agent new`. git runs with no terminal, as for any out that is no
// file, and with no askpass program either: its dialog would open on the user's
// desktop and take the focus, or wait where nobody sees it.
type Unattended struct{ io.Writer }

// Origin is the URL of dir's origin remote, or "" when dir has none. A URL
// config.ValidateCloneURL refuses is dropped too: a remote with a token in it
// must not be copied into a file that is shared between machines, and one
// that is a page link would refuse the whole project it is recorded for.
//
// So is the origin of a repository dir is only inside. A clone of it lands at
// the project's path, so recorded for a subdirectory it would put the whole
// repository where the subdirectory was, nested one level too deep.
func Origin(ctx context.Context, dir string) string {
	git := func(args ...string) (string, error) {
		var out bytes.Buffer
		spec := procgroup.Spec{Place: procgroup.RevierGroup}
		c := spec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
		c.Stdout = &out
		err := spec.Run(c)
		return strings.TrimSpace(out.String()), err
	}
	if prefix, err := git("rev-parse", "--show-prefix"); err != nil || prefix != "" {
		return ""
	}
	u, err := git("remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	if config.ValidateCloneURL(u) != nil {
		return ""
	}
	return u
}

// Ensure makes the project's directory exist. It does nothing when it does,
// and clones GitURL into it when it does not; it reports whether it cloned.
// git's own output goes to out, because a clone takes as long as it takes and
// the user has to see why nothing has opened yet. An out that is a file is a
// caller's that gives git its terminal, as the CLI's stderr does, also through
// a pipe: git asks there for a password or a host key. Any other out is a
// caller's that keeps the terminal for itself, as the TUI does: git runs in a
// session of its own with no terminal at all and fails where it would ask, as
// it would write the question over a screen it does not own and wait for an
// answer that never comes. There an askpass program can still ask, except for
// an Unattended out.
//
// git fills a directory beside the project's, hidden by its name, which is
// renamed once it is whole: nobody sees or starts in a checkout that is half
// there. Of two clones at once the one that is done last finds the directory
// there, throws its own away, and reports that it did not clone.
//
// git ends with its caller: on ctx's cancel, at procgroup.KillAll, and when
// the process that started it ends, so a quit or a ctrl+c leaves no clone
// running that nothing records. It is ended with SIGTERM, on which git removes
// the directory it was filling. A clone that fails or is cancelled leaves
// neither that directory, which git keeps when only the checkout of the files
// failed, nor the folders above it that were made for it.
//
// No deadline: the clone of a large repository outlasts any timeout a keypress
// command sets for its host calls. A caller passes a ctx without one.
//
// Every clone logs "clone" with project, git_url, path and duration_ms.
// Every failure logs it at Error with err, also a refusal before git runs. A
// clone cancelled before git was done, by ctx or by procgroup.KillAll at
// revier's end, logs "clone cancelled" instead. A directory that is there
// logs nothing.
func Ensure(ctx context.Context, p revier.Project, out io.Writer) (bool, error) {
	start := time.Now()
	cloned, err := ensure(ctx, p, out)
	switch {
	case Cancelled(ctx, err):
		// Logs "clone cancelled" at Info with project, git_url, path and
		// duration_ms: a clone that ended on ctx's cancel, or on
		// procgroup.KillAll, did not fail, and nothing of it stays. A clone
		// git was done with before the cancel logs "clone".
		slog.Info("clone cancelled", "project", p.Name, "git_url", p.GitURL, "path", p.Path, "duration_ms", time.Since(start).Milliseconds())
	case cloned || err != nil:
		logging.Op("clone", start, err, "project", p.Name, "git_url", p.GitURL, "path", p.Path)
	}
	if cloned {
		// A cancel that comes after git was done does not undo the clone, so
		// it does not leave the checkout untrusted either. Only the end of
		// revier stops the trust.
		Trust(context.WithoutCancel(ctx), p.Path, out)
	}
	return cloned, err
}

// Cancelled reports whether err ended a clone that was cancelled, by ctx or by
// procgroup.KillAll at revier's end, and so did not fail.
func Cancelled(ctx context.Context, err error) bool {
	return err != nil && (ctx.Err() != nil || errors.Is(err, procgroup.ErrKilled))
}

// ensure is Ensure up to the clone, which it reports.
func ensure(ctx context.Context, p revier.Project, out io.Writer) (bool, error) {
	fi, err := os.Stat(p.Path)
	switch {
	case err == nil && fi.IsDir():
		return false, nil
	case err == nil:
		return false, fmt.Errorf("project %q: %s exists and is not a directory", p.Name, p.Path)
	case !errors.Is(err, fs.ErrNotExist):
		return false, err
	case p.GitURL == "":
		return false, fmt.Errorf("project %q: %s does not exist, and %w", p.Name, p.Path, ErrNoGitURL)
	}
	// A file written by hand is not checked as one the surface writes is.
	if err := config.ValidateCloneURL(p.GitURL); err != nil {
		return false, fmt.Errorf("project %q: git_url: %w", p.Name, err)
	}
	path := filepath.Clean(p.Path)
	parent := filepath.Dir(path)
	made := firstMissing(parent)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return false, err
	}
	_, _ = fmt.Fprintf(out, "%s is not on this machine; cloning %s\n", p.Path, p.GitURL)
	// git draws its progress only on a terminal, and out reaches it through
	// the pipe that keeps what it said: a terminal behind out gets it anyway.
	args := []string{"clone"}
	f, isFile := out.(*os.File)
	if isFile && term.IsTerminal(int(f.Fd())) {
		args = append(args, "--progress")
	}
	detached := !isFile
	spec := procgroup.Spec{Place: procgroup.RevierGroup, End: syscall.SIGTERM}
	if detached {
		// A detached git leads a session of its own, which holds the helpers
		// it starts, such as ssh: an end reaches them all.
		spec.Place = procgroup.OwnSession
	}
	filling := filepath.Join(parent, "."+filepath.Base(path)+".revier-clone-"+rand.Text())
	discard := func() {
		_ = os.RemoveAll(filling)
		removeMade(parent, made)
	}
	// "--" because a URL is data: one starting with a dash must not reach git
	// as an option.
	c := spec.CommandContext(ctx, "git", append(args, "--", p.GitURL, filling)...)
	if detached {
		c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	}
	if _, ok := out.(Unattended); ok {
		// An empty GIT_ASKPASS is no program, and hides core.askPass and
		// SSH_ASKPASS from git.
		c.Env = append(c.Env, "GIT_ASKPASS=", "SSH_ASKPASS_REQUIRE=never")
	}
	c.WaitDelay = cloneEndWait
	// One writer for both streams, so exec copies them in one goroutine and
	// out is never written from two.
	var said bytes.Buffer
	both := io.MultiWriter(out, &said)
	c.Stdout, c.Stderr = both, both
	err = spec.Run(c)
	if err != nil {
		discard()
		cause, fatal := gitCause(said.String())
		reason := cause
		switch {
		// A clone that ended with no fatal line, such as one interrupted, ends
		// on whatever git last printed, maybe a line of progress: the exit or
		// the signal comes first.
		case !fatal && cause == "":
			reason = err.Error()
		case !fatal:
			reason = err.Error() + ": " + cause
		// What git's words mean is not read: they change with its version and
		// its language. So the hint is the same for every refusal, and is true
		// of each.
		default:
			reason += "; check git_url in its project file and your access to that repository"
		}
		// The reader knows the project's directory, not the one git filled.
		reason = strings.ReplaceAll(reason, filling, path)
		return false, &CloneError{Project: p.Name, URL: p.GitURL, Reason: reason, err: err}
	}
	if err := os.Rename(filling, path); err != nil {
		discard()
		if fi, statErr := os.Stat(path); statErr == nil && fi.IsDir() {
			return false, nil
		}
		return false, fmt.Errorf("project %q: %w", p.Name, err)
	}
	return true, nil
}

// firstMissing is the outermost directory of dir's path that is not there,
// which a MkdirAll of dir would make first, or "" when dir is there.
func firstMissing(dir string) string {
	missing := ""
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(d); err == nil || !errors.Is(err, fs.ErrNotExist) {
			return missing
		}
		missing = d
		if filepath.Dir(d) == d {
			return missing
		}
	}
}

// removeMade removes the directories from dir up to made, which a clone that
// failed made for nothing, while each is empty: a failed clone leaves the
// disk as it was. An empty made removes nothing.
func removeMade(dir, made string) {
	if made == "" {
		return
	}
	for d := dir; ; d = filepath.Dir(d) {
		if os.Remove(d) != nil || d == made {
			return
		}
	}
}

// cloneEndWait is how long a cancelled git has to remove what it cloned
// before it is killed.
const cloneEndWait = 5 * time.Second

// gitCause is why git says a clone failed, and whether git said it in a
// "fatal:" line. It is the first fatal line, after the line before it, where
// ssh, the forge or curl says what went wrong. git ends with a hint about
// access rights, so its last line names no cause, and its "Cloning into" line
// names none either. Output with no fatal line gives its last line.
func gitCause(said string) (string, bool) {
	var lines []string
	for _, l := range strings.FieldsFunc(said, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "Cloning into") {
			lines = append(lines, l)
		}
	}
	for i, l := range lines {
		switch {
		case !strings.HasPrefix(l, "fatal:"):
			continue
		case i > 0:
			return lines[i-1] + "; " + l, true
		}
		return l, true
	}
	if len(lines) == 0 {
		return "", false
	}
	return lines[len(lines)-1], false
}

// Trust runs `mise trust` on dir, so the tools a checkout pins are active in
// the first shell that opens there instead of behind a prompt. It cannot fail
// the command it is part of: without mise there is nothing to trust, and a
// refusal is printed to out as a warning. mise ends at ctx's end, and with
// revier, as at procgroup.KillAll. As Ensure's git does, it runs in revier's
// own process group where out is a file: a ctrl+c in the CLI's terminal then
// ends mise and what it started.
//
// A run that fails logs "mise trust" at Warn with dir, err and out, what mise
// said: out may be nowhere, as the TUI's is. mise refused, or ctx or the end
// of revier stopped it, which err then says.
func Trust(ctx context.Context, dir string, out io.Writer) {
	if _, err := exec.LookPath("mise"); err != nil {
		return
	}
	var said bytes.Buffer
	var spec procgroup.Spec
	if _, isFile := out.(*os.File); isFile {
		spec.Place = procgroup.RevierGroup
	}
	c := spec.CommandContext(ctx, "mise", "trust", dir)
	c.Stdout, c.Stderr = &said, &said
	if err := spec.Run(c); err != nil {
		slog.Warn("mise trust", "dir", dir, "err", err, "out", strings.TrimSpace(said.String()))
		_, _ = fmt.Fprintf(out, "revier: warning: mise trust %s: %v\n%s", dir, err, said.String())
	}
}
