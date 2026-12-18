// Package programstatus implements the AgentProbe that reads an agent's
// state from the records it reports to its terminal with the Program Status
// Protocol, OSC 7501, which the runtime keeps on the panel.
//
// A record names a program, not always an agent: terraform and rsync send
// them too. So the probe claims a panel only by a record of an agent app: one
// of the coding agents known to send the records, or a name the user adds
// (decisions/0226). The list is this probe's Match, as a foreground command
// is another probe's, and no other probe reads it (decisions/0119).
//
// kitty drops a done record once the person focuses the window, so an agent
// that finished and was seen carries no record. The probe AtRest returns
// claims such a panel by its program, as an agent at rest (idle), when
// revier made it as an agent's panel: a program of the same name in any
// other panel, such as goose the database migration tool in a shell tab, is
// no agent. It comes after every other probe, so a probe that reads the
// program's state still reads it.
//
// The records carry no conversation, so the probe names none and a panel it
// claims cannot be resumed.
package programstatus

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/pkg/revier"
)

// Name is the probe's name. The harness of an agent it claims is the app its
// record names.
const Name = "program-status"

// Apps are the app names of the coding agents that send the records. An
// agent whose app name is not confirmed is left out until it is.
var Apps = []string{"claude-code", "codex", "opencode", "qwen-code", "crush", "pi", "kimi-code", "goose", "mcode"}

// programs are the programs of the agent apps that no other built-in probe
// reads, by app: the Claude and the opencode probe read their own. An app
// whose program is not confirmed is left out until it is. An app the user
// adds is its own program.
var programs = map[string]string{"codex": "codex", "qwen-code": "qwen", "crush": "crush", "pi": "pi", "kimi-code": "kimi", "goose": "goose"}

// Probe reads the records of agent apps. Construct it with New.
type Probe struct {
	apps     []string
	programs map[string]string

	// atRest claims a panel by its program where no record of an agent app
	// is, instead of by a record.
	atRest bool
}

// New returns a probe that takes the records of Apps and of the apps the
// user adds as an agent's.
func New(added []string) *Probe {
	known := maps.Clone(programs)
	for _, app := range added {
		known[app] = app
	}
	return &Probe{apps: slices.Concat(Apps, added), programs: known}
}

// AtRest returns the probe of the same apps that claims a panel revier made
// as an agent's (revier.PanelKindVar) whose foreground program is an agent
// app's and that carries no record of an agent app: the agent is at rest,
// since an agent app reports every turn. It has the same Name.
func (p *Probe) AtRest() *Probe {
	return &Probe{apps: p.apps, programs: p.programs, atRest: true}
}

func (p *Probe) Name() string { return Name }

// Match reports whether the panel carries a record of an agent app in a word
// of the protocol, or, for the probe AtRest returns, is an agent's panel
// revier made that runs an agent app's program with no record of an agent
// app.
func (p *Probe) Match(panel revier.Panel) bool {
	if p.atRest {
		_, ok := p.program(panel)
		return ok
	}
	_, ok := p.record(panel)
	return ok
}

// Inspect reports the leading record of an agent app: its word is the
// status, its app the harness, and its message, else its title, on one line
// the activity. The app is the program's own text, as the message is, so it
// passes as text. The probe AtRest returns reports the app whose program
// runs, idle. The directory is the panel's: the agent works where it runs.
func (p *Probe) Inspect(_ context.Context, panel revier.Panel) (revier.AgentState, error) {
	if p.atRest {
		app, ok := p.program(panel)
		if !ok {
			return revier.AgentState{Harness: Name, Status: revier.StatusUnknown}, nil
		}
		return revier.AgentState{Harness: plain.Line(app), Status: revier.StatusIdle, Dir: panel.Dir}, nil
	}
	r, ok := p.record(panel)
	if !ok {
		return revier.AgentState{Harness: Name, Status: revier.StatusUnknown}, nil
	}
	activity := r.Msg
	if activity == "" {
		activity = r.Title
	}
	status, _ := r.Status()
	return revier.AgentState{
		Harness:  plain.Line(r.App),
		Status:   status,
		Activity: strings.Join(strings.Fields(plain.Text(activity)), " "),
		Dir:      panel.Dir,
	}, nil
}

// program is the agent app whose program the panel runs, when revier made
// the panel as an agent's and it carries no record of an agent app in any
// word.
func (p *Probe) program(panel revier.Panel) (string, bool) {
	if panel.Vars[revier.PanelKindVar] != string(revier.PanelAgent) {
		return "", false
	}
	if slices.ContainsFunc(panel.ProgramStatus, func(r revier.ProgramStatus) bool { return slices.Contains(p.apps, r.App) }) {
		return "", false
	}
	for _, app := range slices.Sorted(maps.Keys(p.programs)) {
		if panel.Runs(p.programs[app]) {
			return app, true
		}
	}
	return "", false
}

// record is the record that leads the panel's records of agent apps in a
// word of the protocol, as revier.Leading says. A record in any other word
// counts as no record.
func (p *Probe) record(panel revier.Panel) (revier.ProgramStatus, bool) {
	return revier.Leading(panel.ProgramStatus, func(r revier.ProgramStatus) bool { return slices.Contains(p.apps, r.App) })
}
