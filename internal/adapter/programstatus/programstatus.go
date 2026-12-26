// Package programstatus implements the AgentProbes that read an agent's
// state from the records programs report to their terminal with the Program
// Status Protocol, OSC 7501, which the runtime keeps on the panel.
//
// A record names a program, not always an agent: terraform and rsync send
// them too. So a record makes no agent. A program that is no shell, in a panel
// its project declares an agent's (revier.PanelKindVar), is one, and the
// probe Declared returns claims such a panel. The probe New returns is the
// status probe, which claims no agent: it gives the status of every agent in
// such a panel that carries a record, Claude Code's included. Elsewhere
// Claude Code's own records give its status, which the Claude probe reads,
// and a record in a panel that holds no agent is a program's
// (decisions/0228).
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

	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/pkg/revier"
)

// Name is the name of both probes. The harness of an agent they read is the
// program its panel runs, with a record or without one, so that it names the
// agent the same in every survey; the app its leading record names only where
// the runtime reports no command.
const Name = "program-status"

// Probe reads the records of a panel. Construct it with New or Declared.
type Probe struct {
	// declared claims a panel its project declares an agent's, with or
	// without a record, instead of such a panel with a record.
	declared bool
}

// New returns the status probe: it claims a panel its project declares an
// agent's that carries a record in a word of the protocol, of any app.
func New() *Probe { return &Probe{} }

// Declared returns the probe that claims a panel its project declares an
// agent's. The core leaves a panel with a shell in the foreground to no
// probe, so what it claims runs a program that is no shell.
func Declared() *Probe { return &Probe{declared: true} }

func (p *Probe) Name() string { return Name }

// Match reports whether the panel's project declares it an agent's and,
// for the probe New returns, whether it carries a record in a word of the
// protocol.
func (p *Probe) Match(panel revier.Panel) bool {
	if panel.Vars[revier.PanelKindVar] != string(revier.PanelAgent) {
		return false
	}
	_, ok := leading(panel)
	return p.declared || ok
}

// Inspect reports the leading record: its word is the status, its message on
// one line the agent's, and that, else its title, the activity. The harness is the
// program the panel runs, else the record's app, which is the program's own
// text, as the message is, so it passes as text. A panel of the probe
// Declared returns with no record is idle. An idle agent with no message has
// that of the result the person has seen (revier.SeenResult). The directory is
// the panel's: the agent works where it runs.
func (p *Probe) Inspect(_ context.Context, panel revier.Panel) (revier.AgentState, error) {
	r, ok := leading(panel)
	switch {
	case ok:
		activity := r.Msg
		if activity == "" {
			activity = r.Title
		}
		status, _ := r.Status()
		message := r.Msg
		if status == revier.StatusIdle && message == "" {
			message = revier.SeenResult(panel, anyApp).Msg
		}
		return revier.AgentState{
			Harness:  harness(r.App, panel),
			Status:   status,
			Activity: plain.OneLine(activity),
			Message:  plain.OneLine(message),
			Dir:      panel.Dir,
		}, nil
	case p.declared:
		return revier.AgentState{Harness: harness("", panel), Status: revier.StatusIdle, Message: plain.OneLine(revier.SeenResult(panel, anyApp).Msg), Dir: panel.Dir}, nil
	}
	return revier.AgentState{Harness: Name, Status: revier.StatusUnknown}, nil
}

// harness is the program the panel runs, else the app on one line, else the
// probe's name.
func harness(app string, panel revier.Panel) string {
	for _, name := range []string{panel.Program(), app} {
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
	return revier.Leading(panel.ProgramStatus, anyApp)
}

func anyApp(revier.ProgramStatus) bool { return true }
