package tui

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/hk9890/revier/internal/checkout"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// failed is an operation's error as the footer shows it: what failed, where, and
// why. The error a tool gave can quote its output or join several, and the
// footer is one line, so it says the first line of it and the logs screen holds
// the rest. The log line keeps the full text: Error is the error's own.
type failed struct {
	what    string
	project revier.ProjectName
	file    string // the project's file, which the reason can start with; "" where the failure is not of a project at hand
	err     error
	said    bool // the error's own text is short and fit for the footer
}

func (f *failed) Error() string { return f.err.Error() }
func (f *failed) Unwrap() error { return f.err }

// fail names what failed, on which project, or on none. It is a pointer, so
// two of them compare as two errors and not by what they hold, which can be
// a value no == takes.
func fail(what string, project revier.ProjectName, err error) error {
	if err == nil {
		return nil
	}
	return &failed{what: what, project: project, err: err}
}

// failOn is fail on a project at hand, whose file can be what failed.
func failOn(what string, p core.Project, err error) error {
	if err == nil {
		return nil
	}
	return &failed{what: what, project: p.Name, file: p.File, err: err}
}

// reasonOf is an error as the one line that says why, beside words that name the
// project: git's reason for a clone, the system's for the project's file, else
// the first line of the text with text on it, without the project, the return to
// it that failed, or the project's file and the parser, in front. No other start
// is taken off: a host that names itself says who failed. One that is silent is
// said so in the survey's words, in place of the call it did not answer. A path
// under the home is written from ~.
func reasonOf(err error, project revier.ProjectName, file string) string {
	text := err.Error()
	if clone, ok := errors.AsType[*checkout.CloneError](err); ok {
		text = clone.Reason
	}
	if read, ok := errors.AsType[*fs.PathError](err); ok && read.Path == file {
		text = read.Err.Error()
	}
	if list, ok := errors.AsType[*core.ListError](err); ok && !saysItself(list) {
		silent := core.HostSilent(list.Host, list.Err)
		text = strings.TrimPrefix(strings.Replace(text, list.Error(), silent, 1), silent+": ")
	}
	line := ""
	for l := range strings.Lines(plainText(text)) {
		if line = strings.TrimSpace(l); line != "" {
			break
		}
	}
	line = strings.TrimPrefix(withoutFile(line, file), fmt.Sprintf("could not return to %s: ", project))
	return config.ContractHomes(strings.TrimPrefix(line, fmt.Sprintf("project %q: ", project)))
}

// withoutFile is the line of an error without the project's file and the parser in
// front, which say no more than the project beside it. A file that the system
// refused stands after the word open.
func withoutFile(line, file string) string {
	rest, ok := strings.CutPrefix(strings.TrimPrefix(line, "open "), file+": ")
	if !ok || file == "" {
		return line
	}
	return strings.TrimPrefix(rest, "toml: ")
}

// sameError reports two errors that are one. == ends the program on an error
// that holds what Go cannot compare, such as a list, and an error can come from
// any package: two of those are the same where they are of one type and say the
// same.
func sameError(a, b error) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if reflect.ValueOf(a).Comparable() && reflect.ValueOf(b).Comparable() {
		return a == b
	}
	return reflect.TypeOf(a) == reflect.TypeOf(b) && a.Error() == b.Error()
}

// failSaid is a failure whose own text the footer shows, worded for it, with
// the key to the logs screen that holds why: a restore names the targets that
// did not open, a survey the hosts that did not answer, a close how many steps
// failed.
func failSaid(err error) error {
	return &failed{err: err, said: true}
}

// unwritten is a refused write to files. The footer's line is too short for a
// file's path and the reason, so it shows the reason; Error keeps the path, for
// the logs.
type unwritten struct {
	err   error
	files []string
	named string // stands in front of the reason, for a file the screen does not name
}

func (u *unwritten) Error() string { return u.err.Error() }
func (u *unwritten) Unwrap() error { return u.err }

// reason is the error's text without a file's path in front of the reason, and
// for a file the system refused, the system's reason alone.
func (u *unwritten) reason() string {
	if failed, ok := errors.AsType[*fs.PathError](u.err); ok {
		return u.named + "not written: " + failed.Err.Error()
	}
	text := u.err.Error()
	for _, file := range u.files {
		for _, lead := range []string{"", "not written: "} {
			if rest, ok := strings.CutPrefix(text, lead+file+": "); ok {
				return u.named + lead + rest
			}
		}
	}
	return text
}

// notWritten is why a write to files the screen names was refused.
func notWritten(err error, files ...string) error { return &unwritten{err: err, files: files} }

// refused reports an error that is a refusal and not a failure: a target with
// no host here or no such target, a project with no home, a tab no runtime
// opens, an agent that is gone, a checkout that a clone has to fill
// first, and a target its file refused. Its own text
// says why, so the footer keeps it, as far as it fits. A project its file
// refused is not one: that text starts with the file's whole path, so the
// footer names the press that failed and says why without the path.
func refused(p core.Project, err error) bool {
	if p.Invalid != nil && errors.Is(err, p.Invalid) {
		return false
	}
	for _, why := range []error{core.ErrNoHost, core.ErrNoTarget, core.ErrNoHome, core.ErrUnraisable, core.ErrAgentGone, core.ErrNoAgent} {
		if errors.Is(err, why) {
			return true
		}
	}
	if _, ok := errors.AsType[*core.MissingCheckout](err); ok {
		return true
	}
	for i := range p.Targets {
		if why := p.TargetErr(i); why != nil && errors.Is(err, why) {
			return true
		}
	}
	return false
}

// saysItself reports a runtime's failure whose own words say what is wrong and
// what to do about it: it cannot be used, or its core is away. Any other host
// that failed is silent.
func saysItself(err error) bool {
	return errors.Is(err, revier.ErrNoRuntime) || errors.Is(err, revier.ErrRuntimeAway)
}

// failureKind is how a host failed a listing, as the user knows it: it is
// silent, or it fails for the reason it gives (saysItself).
func failureKind(err error) string {
	if saysItself(err) {
		return err.Error()
	}
	return "silent"
}

// surveyFailure is what the footer says of the hosts the survey could not
// list: which, and what is not known without them. A runtime that says itself what
// is wrong (saysItself) does so before any host that is silent: what to do about it
// is not to be cut from the line. It is nil where every host answered.
func surveyFailure(c *core.Core, failed map[string]error) error {
	var silent []string
	var own error
	unknown := "which windows are open"
	for _, host := range slices.Sorted(maps.Keys(failed)) {
		if err := failed[host]; saysItself(err) {
			own = errors.Unwrap(err)
			continue
		}
		if c.Runtime != nil && host == c.Runtime.Name() {
			unknown = "what is open"
		}
		silent = append(silent, host)
	}
	if len(silent) == 0 {
		return own
	}
	if own != nil {
		return failSaid(fmt.Errorf("%w; %s", own, core.HostSilent(silent[0], failed[silent[0]])))
	}
	verb := "does"
	if len(silent) > 1 {
		verb = "do"
	}
	return failSaid(fmt.Errorf("%s %s not answer; %s is not known", strings.Join(silent, " and "), verb, unknown))
}

// short is the footer's text for an error. An operation's says what failed, on
// which project and why (reasonOf), in this order, as the footer cuts the end,
// and, when asked, the key that opens the rest; any other error is its own text, which a refusal words for the footer. Either is one line: a second line
// pushes the frame past the terminal. A path under the home is written from ~,
// so it leaves the reason its room.
//
// It is the text and the key that shows the details, apart, so the footer
// can draw the key as it draws every key.
func short(err error, withKey bool) (text, key string) {
	text = err.Error()
	if f, ok := err.(*failed); ok {
		if !f.said {
			text = f.what + " failed"
		}
		if f.project != "" {
			text += ": " + string(f.project)
		}
		// The core names the target in front of why its command failed.
		why := strings.TrimPrefix(reasonOf(f.err, f.project, f.file), strings.TrimPrefix(f.what, "go to ")+": ")
		if why != "" && !f.said {
			text += ": " + why
		}
		if withKey {
			key = logsKey
		}
	}
	if u, ok := err.(*unwritten); ok {
		text = u.reason()
	}
	return strings.ReplaceAll(config.ContractHomes(text), "\n", "; "), key
}
