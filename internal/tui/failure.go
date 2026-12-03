package tui

import (
	"errors"
	"strings"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// failed is an operation's error as the footer shows it: what failed, and
// where. The error a tool gave can quote its output or join several, and the
// footer is one line, so it names the operation and the logs screen holds the
// rest. The log line keeps the full text: Error is the
// error's own.
type failed struct {
	what    string
	project revier.ProjectName
	err     error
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

// refused reports an error that is a refusal and not a failure: a target with
// no host here or no such target, a project with no home, a tab no runtime
// opens, an agent no panel here shows, and a target or a project its file
// refused.
// Its own text says why, and is short, so the footer keeps it.
func refused(p core.Project, err error) bool {
	for _, why := range []error{core.ErrNoHost, core.ErrNoTarget, core.ErrNoHome, core.ErrNoTabs, core.ErrUnraisable, core.ErrAgentElsewhere, core.ErrAgentGone, core.ErrNoAgent} {
		if errors.Is(err, why) {
			return true
		}
	}
	if p.Invalid != nil && errors.Is(err, p.Invalid) {
		return true
	}
	for i := range p.Targets {
		if why := p.TargetErr(i); why != nil && errors.Is(err, why) {
			return true
		}
	}
	return false
}

// short is the footer's text for an error. An operation's names what failed
// and, when asked, the key that opens the rest; any other error is its own
// text, which a refusal words for the footer. Either is one line, an
// action's name too: a second line pushes the frame past the terminal.
func short(err error, withKey bool) string {
	text, hint := shortParts(err, withKey)
	if hint != "" {
		text += " (" + hint + " for details)"
	}
	return text
}

// shortParts is short's text and the key that shows the details, apart, so
// the footer can draw the key as it draws every key.
func shortParts(err error, withKey bool) (text, key string) {
	text = err.Error()
	if f, ok := err.(*failed); ok {
		text = f.what + " failed"
		if f.project != "" {
			text += ": " + string(f.project)
		}
		if withKey {
			key = logsKey
		}
	}
	return strings.ReplaceAll(text, "\n", "; "), key
}
