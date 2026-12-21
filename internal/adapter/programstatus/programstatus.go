// Package programstatus implements the AgentProbes that read an agent's
// state from the records programs report to their terminal with the Program
// Status Protocol, OSC 7501, which the runtime keeps on the panel.
//
// A record names a program, not always an agent: terraform and rsync send
// them too. So a record makes no agent. A program that is no shell, in a panel
// its project declares an agent's (revier.PanelKindVar), is one, and the
// probe Declared returns claims such a panel. The probe New returns is the
// status probe, which claims no agent: it gives the status of every agent
// whose panel carries a record, Claude Code's included. A record in a panel
// that holds no agent is a program's (decisions/0228).
//
// kitty drops a done record once the person focuses the window, so an agent
// that finished and was seen carries no record: a declared agent with no
// record is idle.
//
// The records carry no conversation, so neither probe names one and a panel
// they claim cannot be resumed.
package programstatus

import (
	"context"
	"strings"

	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/pkg/revier"
)

// Name is the name of both probes. The harness of an agent they read is the
// app its leading record names, else the program its panel runs.
const Name = "program-status"

// Probe reads the records of a panel. Construct it with New or Declared.
type Probe struct {
	// declared claims a panel its project declares an agent's, with or
	// without a record, instead of a panel with a record.
	declared bool
}

// New returns the status probe: it claims a panel that carries a record in
// a word of the protocol, of any app.
func New() *Probe { return &Probe{} }

// Declared returns the probe that claims a panel its project declares an
// agent's. The core leaves a panel with a shell in the foreground to no
// probe, so what it claims runs a program that is no shell.
func Declared() *Probe { return &Probe{declared: true} }

func (p *Probe) Name() string { return Name }

// Match reports whether the panel carries a record in a word of the
// protocol, or, for the probe Declared returns, whether its project declares
// it an agent's.
func (p *Probe) Match(panel revier.Panel) bool {
	if p.declared {
		return panel.Vars[revier.PanelKindVar] == string(revier.PanelAgent)
	}
	_, ok := leading(panel)
	return ok
}

// Inspect reports the leading record: its word is the status, its app the
// harness, and its message, else its title, on one line the activity. The
// app is the program's own text, as the message is, so it passes as text. A
// record with no app, and a panel of the probe Declared returns with no
// record, are named by the program the panel runs; the latter is idle. The
// directory is the panel's: the agent works where it runs.
func (p *Probe) Inspect(_ context.Context, panel revier.Panel) (revier.AgentState, error) {
	r, ok := leading(panel)
	switch {
	case ok:
		activity := r.Msg
		if activity == "" {
			activity = r.Title
		}
		status, _ := r.Status()
		return revier.AgentState{
			Harness:  harness(r.App, panel),
			Status:   status,
			Activity: strings.Join(strings.Fields(plain.Text(activity)), " "),
			Dir:      panel.Dir,
		}, nil
	case p.declared:
		return revier.AgentState{Harness: harness("", panel), Status: revier.StatusIdle, Dir: panel.Dir}, nil
	}
	return revier.AgentState{Harness: Name, Status: revier.StatusUnknown}, nil
}

// harness is the app on one line, else the program the panel runs, else the
// probe's name.
func harness(app string, panel revier.Panel) string {
	for _, name := range []string{app, panel.Program()} {
		if line := plain.Line(name); line != "" {
			return line
		}
	}
	return Name
}

// leading is the record that leads the panel's records in a word of the
// protocol, as revier.Leading says, whatever app sent it. A record in any
// other word counts as no record.
func leading(panel revier.Panel) (revier.ProgramStatus, bool) {
	return revier.Leading(panel.ProgramStatus, func(revier.ProgramStatus) bool { return true })
}
