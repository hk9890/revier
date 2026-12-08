// Package programstatus implements the AgentProbe that reads an agent's
// state from the records it reports to its terminal with the Program Status
// Protocol, OSC 7501, which the runtime keeps on the panel.
//
// A record names a program, not always an agent: terraform and rsync send
// them too. So the probe claims a panel only by a record of an agent app: one
// of the coding agents known to send the records, or a name the user adds
// (decisions/0210). The list is this probe's Match, as a foreground command
// is another probe's, and no other probe reads it (decisions/0119).
//
// The records carry no conversation, so the probe names none and a panel it
// claims cannot be resumed.
package programstatus

import (
	"context"
	"slices"
	"strings"

	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/pkg/revier"
)

// Name is the probe's name, and the harness a session records for an agent
// this probe claims.
const Name = "program-status"

// Apps are the app names of the coding agents that send the records. An
// agent whose app name is not confirmed is left out until it is.
var Apps = []string{"claude-code", "codex", "opencode", "qwen-code", "crush", "pi", "kimi-code", "goose", "mcode"}

// words are the states of the protocol. A record of any other word is one
// the protocol tells a terminal to ignore, so it counts as no record.
var words = map[string]revier.Status{
	"idle":    revier.StatusIdle,
	"working": revier.StatusWorking,
	"done":    revier.StatusDone,
	"error":   revier.StatusError,
	"blocked": revier.StatusBlocked,
}

// Probe reads the records of agent apps. Construct it with New.
type Probe struct {
	apps []string
}

// New returns a probe that takes the records of Apps and of the apps the
// user adds as an agent's.
func New(added []string) *Probe {
	return &Probe{apps: slices.Concat(Apps, added)}
}

func (p *Probe) Name() string { return Name }

// Match reports whether the panel carries a record of an agent app in a word
// of the protocol.
func (p *Probe) Match(panel revier.Panel) bool {
	_, ok := p.record(panel)
	return ok
}

// Inspect reports the most urgent record of an agent app: its word is the
// status, its app the harness, and its message, else its title, on one line
// the activity.
func (p *Probe) Inspect(_ context.Context, panel revier.Panel) (revier.AgentState, error) {
	r, ok := p.record(panel)
	if !ok {
		return revier.AgentState{Harness: Name, Status: revier.StatusUnknown}, nil
	}
	activity := r.Msg
	if activity == "" {
		activity = r.Title
	}
	return revier.AgentState{
		Harness:  r.App,
		Status:   words[r.State],
		Activity: strings.Join(strings.Fields(plain.Text(activity)), " "),
	}, nil
}

// record is the panel's most urgent record of an agent app in a word of the
// protocol, the first of them in the panel's order on a tie.
func (p *Probe) record(panel revier.Panel) (revier.ProgramStatus, bool) {
	var found revier.ProgramStatus
	ok := false
	for _, r := range panel.ProgramStatus {
		status, known := words[r.State]
		if !known || !slices.Contains(p.apps, r.App) {
			continue
		}
		if !ok || status > words[found.State] {
			found, ok = r, true
		}
	}
	return found, ok
}
