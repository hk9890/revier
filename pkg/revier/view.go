package revier

// ProjectView is what the core produces and both renderers - the TUI and
// --json - consume. It is the only type they share, so a field added here
// serves both surfaces at once.
type ProjectView struct {
	Project Project `json:"project"`
	Running bool    `json:"running"`
	// PathExists reports whether the project directory is on this machine. A
	// project file outlives the checkout it names - a machine that never had
	// it, a directory that was deleted - and a target launched into a path
	// that is not there fails in the tool rather than in revier.
	PathExists bool `json:"path_exists"`
	// HostPath is a link's project directory on its host, as the host's
	// answer gave it: the link's own file names none. Empty until the host
	// answers, and for a project here.
	HostPath string `json:"host_path,omitempty"`
	// Unreachable says why a remote project's host gave no answer: the
	// text of the failure, empty when it answered. Its agents and its
	// checkout are then unknown, and the view carries none of either.
	Unreachable string `json:"unreachable,omitempty"`
	// Invalid says why nothing in this project can run: its file did not
	// parse, or a rule about the project as a whole refused it. The project
	// is listed anyway, because a file that vanishes from the surface takes
	// with it the one place the reason could be read.
	Invalid string       `json:"invalid,omitempty"`
	Home    TargetRef    `json:"home,omitzero"`
	Targets []TargetView `json:"targets"`
	Agents  []AgentView  `json:"agents,omitempty"`
	// Programs are the panels here that run no agent and carry a status
	// their program reported, such as terraform waiting for a yes. A program
	// is no agent, so it enters no count of agents.
	Programs []ProgramView `json:"programs,omitempty"`
}

// Held reports whether anything on this machine holds the project: its home
// target, any other target, or a terminal attached to it. Running alone is the
// home target, which is what run-or-raise and a restore act on; a surface
// draws Held, so a project with an attached terminal and no home reads as
// open. Every agent a surface shows sits in a panel of an instance this
// counts, so a project that reads as closed shows no agents.
func (v ProjectView) Held() bool {
	if v.Running {
		return true
	}
	for _, t := range v.Targets {
		if !t.Ref.IsZero() {
			return true
		}
	}
	return false
}

// WaitsForYou reports whether any agent in the project waits for the human
// (Status.WaitsForYou). The TUI sorts on it.
func (v ProjectView) WaitsForYou() bool {
	for _, a := range v.Agents {
		if a.State.Status.WaitsForYou() {
			return true
		}
	}
	return false
}

// TargetView is one target and the instance backing it, if any. Host names
// which realization won. Attached is true for an instance bound at runtime
// rather than declared in config, which has no Name and no Key.
type TargetView struct {
	Name      TargetName `json:"name,omitempty"`
	Key       string     `json:"key,omitempty"`
	Host      string     `json:"host,omitempty"`
	Ref       TargetRef  `json:"ref,omitzero"`
	Attached  bool       `json:"attached,omitempty"`
	Available bool       `json:"available"` // a host that can realize it is configured
	// Reason says why Available is false. A target no host here can realize
	// and a target its own config refused are both unavailable, and only the
	// reason tells the user which of the two to go and fix.
	Reason string `json:"reason,omitempty"`
	// Unknown says why the host that realizes the target could not list its
	// instances this survey: the target may be running or not, and a press
	// on it is refused with this reason until the host answers again.
	Unknown string `json:"unknown,omitempty"`
	// Command is a target that runs a command and binds no instance: it has
	// no Ref and no Host, and is available wherever it is not refused.
	Command bool `json:"command,omitempty"`
}

// ProgramView is a panel that runs no agent, with the record that leads those
// its programs reported (Leading).
type ProgramView struct {
	Panel PanelID `json:"panel"`
	// Ref is the instance holding the panel, as AgentView's.
	Ref    TargetRef     `json:"ref,omitzero"`
	Status ProgramStatus `json:"status"`
	// Program names what the panel runs, for a record that names no app:
	// its command's program, else its title, as the runtime reports them.
	Program string `json:"program,omitempty"`
}

type AgentView struct {
	Panel PanelID `json:"panel"`
	// Ref is the instance holding the panel. A panel id is unique only within
	// the process that numbers it, so the two together name one agent.
	Ref TargetRef `json:"ref,omitzero"`
	// Target is the project's target the agent is addressed through, which
	// with the project and the panel is the agent's one address:
	// <project>:<target>:<panel>. It is empty for an
	// agent no target of this machine holds.
	Target TargetName `json:"target,omitempty"`
	State  AgentState `json:"state"`
	// Conversation is set only in the answer to Remote.Conversations: what a
	// save records for an agent whose process is on another machine.
	Conversation *Conversation `json:"conversation,omitempty"`
}
