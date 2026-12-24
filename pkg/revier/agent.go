package revier

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type PanelID string

// PanelSpec declares one pane of a tab's layout.
type PanelSpec struct {
	Kind    PanelKind `toml:"kind" json:"kind"`
	Title   string    `toml:"title" json:"title,omitempty"`
	Command []string  `toml:"command" json:"command,omitempty"`

	// Agent names one of the project's named agents, the [[agent]] tables
	// of its configuration. Loading gives the panel that agent's command,
	// and its name as the title when the panel has none, so a host reads
	// Command alone. On a link the name is the host's to resolve.
	Agent string `toml:"agent" json:"agent,omitempty"`

	// Dir is where this panel starts. No project file sets it: the core fills
	// it with the realization's Dir when it renders the project, so a host
	// starts a panel in its Dir and decides nothing. A restore sets another,
	// for an agent that worked in a worktree of the project rather than in the
	// project itself, and so does `revier agent new`.
	Dir string `toml:"-" json:"dir,omitempty"`

	// Link marks a panel the core opens for a link: it runs the ssh that
	// reaches the link's host. No project file sets it: the core sets it on
	// every panel of a link's tab, so a host reads it as it reads Dir.
	Link bool `toml:"-" json:"link,omitempty"`
}

// PanelVars is vars, the variables a host sets on every panel of a tab, with
// PanelKindVar added for a panel of kind PanelAgent and PanelLinkVar for a
// panel of a link: the vars a host sets on this panel.
func (s PanelSpec) PanelVars(vars map[string]string) map[string]string {
	if s.Kind != PanelAgent && !s.Link {
		return vars
	}
	out := make(map[string]string, len(vars)+2)
	for k, v := range vars {
		out[k] = v
	}
	if s.Kind == PanelAgent {
		out[PanelKindVar] = string(PanelAgent)
	}
	if s.Link {
		out[PanelLinkVar] = "1"
	}
	return out
}

type PanelKind string

const (
	PanelAgent PanelKind = "agent"
	PanelShell PanelKind = "shell"
	PanelTool  PanelKind = "tool"
)

// IsShell reports whether a live panel's command is a shell, by the name of
// its program. A login shell carries a leading dash in argv[0]. Every runtime
// asks here, so a panel has the same kind whichever host reports it. A host
// never reports PanelAgent for a live panel: whether a program is an agent is
// the probes' to say.
func IsShell(program string) bool {
	switch strings.TrimPrefix(baseName(program), "-") {
	case "sh", "bash", "zsh", "fish", "dash", "ksh", "ash", "mksh", "tcsh", "csh", "nu", "elvish", "xonsh", "pwsh":
		return true
	}
	return false
}

// Panel is one live pane inside a runtime instance. A probe reads this and
// nothing else.
type Panel struct {
	ID      PanelID           `json:"id"`
	Kind    PanelKind         `json:"kind"`
	Title   string            `json:"title"` // live OSC title, as the process last set it
	Vars    map[string]string `json:"vars,omitempty"`
	PID     int               `json:"pid,omitempty"`
	Command []string          `json:"command,omitempty"`

	// Tab is the tab of the instance that holds the panel: a kitty tab id, an
	// hc tab's token. It is empty on a runtime that has no
	// tabs.
	Tab string `json:"tab,omitempty"`

	// Dir is the panel's working directory, as the runtime reports it, and
	// empty on a runtime that reports none. It can name a directory that was
	// removed since.
	Dir string `json:"dir,omitempty"`

	// ProgramStatus is what the programs in the panel reported of themselves
	// with OSC 7501, as the runtime keeps it, and empty on a runtime that
	// keeps none. A record names a program, not always an agent, so the host
	// passes the records on unread: whether a program is an agent is a
	// probe's to say. The program-status probe reads the leading record's
	// word as the status of the agent the panel holds, and in a panel that
	// holds none the record is a program's (decisions/0228).
	ProgramStatus []ProgramStatus `json:"program_status,omitempty"`
}

// ProgramStatus is one record of the Program Status Protocol, OSC 7501: what
// one program, or one part of it, says it is doing. The words are the
// program's own. State is idle, working, done, blocked or error in the
// protocol, and a word it adds later arrives as it is.
type ProgramStatus struct {
	// ID is the record's path, its segments split by "/". The root record's
	// is "".
	ID    string `json:"id"`
	State string `json:"state"`

	// Kind is what a blocked program waits for: permission, question or
	// auth.
	Kind string `json:"kind,omitempty"`

	// Progress is the share of the work done, 0 to 100, and nil when the
	// record carries none.
	Progress *int `json:"progress,omitempty"`

	// App names the program that sent the record, such as claude-code. A
	// record without one has the app of the nearest record above it.
	App string `json:"app,omitempty"`

	// Title and Msg are the record's text, decoded.
	Title string `json:"title,omitempty"`
	Msg   string `json:"msg,omitempty"`
}

// protocolWords are the states of the Program Status Protocol. A record of
// any other word, a former revier word included, is one the protocol tells a
// terminal to ignore.
var protocolWords = map[string]Status{
	"idle":    StatusIdle,
	"working": StatusWorking,
	"done":    StatusDone,
	"error":   StatusError,
	"blocked": StatusBlocked,
}

// Status is the record's word as a Status, and false for a word the protocol
// does not know.
func (r ProgramStatus) Status() (Status, bool) {
	s, ok := protocolWords[r.State]
	return s, ok
}

// Leading is the record whose word is the status of the records that keep
// accepts and whose word the protocol knows. A blocked record anywhere leads,
// since the program waits for the person whichever part asks. Else the root
// record leads, with the id "": it speaks for the whole program, so a part
// that finished or failed does not hide a main record that works. With no
// root record, the most urgent of the others leads, the first of them in the
// given order on a tie.
func Leading(records []ProgramStatus, keep func(ProgramStatus) bool) (ProgramStatus, bool) {
	var found, root ProgramStatus
	var urgency Status
	ok, rooted := false, false
	for _, r := range records {
		status, known := r.Status()
		if !known || !keep(r) {
			continue
		}
		if status == StatusBlocked {
			return r, true
		}
		if r.ID == "" && !rooted {
			root, rooted = r, true
		}
		if !ok || status > urgency {
			found, urgency, ok = r, status, true
		}
	}
	if rooted {
		return root, true
	}
	return found, ok
}

// PanelAgentVar is the panel variable that names the named agent an agent tab
// runs. Every panel the tab opened with carries it, as OpenTab sets a tab's
// vars on each; a tab holds one agent, so the tab's mark is its agent's. A
// split added later carries none. The default
// agent's tab carries none. A host that reports a panel
// it did not open, such as one served to a link, sets it from the name the
// panel's process was started with.
const PanelAgentVar = "revier_agent"

// PanelKindVar is the panel variable a runtime sets to PanelAgent on each
// panel whose spec declares it an agent's, and on no other. A terminal's own
// configuration reads it to tell an agent's window from the shell beside it,
// as a kitty watcher that names a tab after its agent does. It says what the
// project file declared, not what runs: a program that is no shell in such a
// panel is an agent (decisions/0228).
const PanelKindVar = "revier_kind"

// PanelLinkVar is the panel variable a runtime sets on each panel the core
// opened for a link (PanelSpec.Link). The panel runs the ssh to an agent on
// the link's host, which that host reports, so the core claims no agent in it
// whatever project the panel is in now: a tab the user moved into another
// project's window would otherwise make the ssh an idle agent of that project.
const PanelLinkVar = "revier_link"

// AttachedVar is the variable a view's window carries once the attach that
// draws its panel has ended: "0" while none runs, else when the attach that
// runs now started, in ns since the epoch. A window without it runs its first
// attach since it opened. The runtime's attach sets it from inside the window,
// and the view reads it: a window without an attach hears nothing of its
// panel, so what it lacks says nothing of what the person saw.
const AttachedVar = "revier_attached"

// Runs reports whether the panel's foreground command is the program called
// name: its argv[0], or the script an interpreter was started on - `node
// .../bin/claude` and `python3 -m aider` are how an npm or a pip install runs
// one. Any other argument is data: `nvim claude` edits a file, and a probe
// that claimed it would have `revier agent prompt` type into the editor.
func (p Panel) Runs(name string) bool {
	if len(p.Command) == 0 {
		return false
	}
	return baseName(p.Command[0]) == name || p.Program() == name
}

// Program is the name of the program the panel's foreground command runs, as
// Runs reads it: the script's base name where an interpreter runs one, else
// argv[0]'s. It is empty when the runtime reports no command.
func (p Panel) Program() string {
	if len(p.Command) == 0 {
		return ""
	}
	program := baseName(p.Command[0])
	if !interpreter(program) {
		return program
	}
	for _, arg := range p.Command[1:] {
		if !strings.HasPrefix(arg, "-") {
			return baseName(arg)
		}
	}
	return program
}

func interpreter(program string) bool {
	switch program {
	case "node", "bun", "deno":
		return true
	}
	return strings.HasPrefix(program, "python")
}

func baseName(arg string) string { return arg[strings.LastIndex(arg, "/")+1:] }

// AgentProbe derives agent state from a panel.
//
// Inspect receives the whole Panel rather than a narrow signal, because which
// signal is trustworthy differs per harness and is not obvious. Claude Code is
// the worked example: its title glyph is a level, describing the state right
// now, while the user variable its hooks set records edges and reports "busy"
// indefinitely after a turn interrupted with Esc. The probe reads the glyph and
// treats the variable as advisory.
type AgentProbe interface {
	Name() string

	// Match reports whether this probe understands the panel. The first
	// matching probe wins, in configured order.
	Match(p Panel) bool

	Inspect(ctx context.Context, p Panel) (AgentState, error)
}

// AgentState is what a probe reports about one panel. It says what the agent
// is doing now and not since when: a field a probe author fills for nothing
// is a field to leave out of the contract, and the one surface that shows an
// age reads it from Detailed.
type AgentState struct {
	Harness  string `json:"harness"`
	Status   Status `json:"status"`
	Activity string `json:"activity,omitempty"`

	// Dir is the directory the agent works in, empty when the harness does
	// not say. It is the agent's and not the panel's: an agent started in a
	// project can work in one of its worktrees, which is what tells two
	// agents of one project apart on the agent list.
	//
	// A probe reports the directory as the harness names it. A project's
	// view keeps it only when it is not the project's own directory, which
	// the core decides on the machine that read the agent, where both are
	// paths of one file system.
	Dir string `json:"dir,omitempty"`

	// Session is the conversation the agent holds, empty when the harness
	// does not say or the probe would pay a process to learn it: a survey
	// reads it every refresh. It is what the event file records an agent by
	// (decisions/0112). A save on this machine asks Resumable instead,
	// which answers for that moment. A save on another machine records it,
	// with Dir, as the survey that answered the save read them, and asks
	// Resumable about an agent whose read named no Session or no Dir.
	Session SessionID `json:"session,omitempty"`

	// Name is what the harness calls the agent, empty when it names none:
	// Claude Code's session name, the one its peer messages address. A
	// surface shows it where the harness gives no Mention, and decides
	// nothing by it, since a harness need not keep it unique or stable; a
	// search finds the agent's project by it.
	Name string `json:"name,omitempty"`

	// Mention is the agent's name as a prompt of another agent of the same
	// harness writes it to send it a message, such as Claude Code's
	// `@"release notes"`, empty when the harness has no such form. The
	// harness owns the syntax, so the probe writes it and a surface shows it
	// as it is.
	Mention string `json:"mention,omitempty"`
}

// Status is what an agent is doing, in the words of the Program Status
// Protocol (OSC 7501), and unknown for an agent whose state its probe cannot
// read (decisions/0209). The values rise with urgency, so the greater of two
// is the one closer to needing the human: blocked, error, done, working,
// idle, unknown.
type Status uint8

const (
	StatusUnknown Status = iota
	// StatusIdle is an agent at rest, waiting for its next instruction.
	StatusIdle
	// StatusWorking is an agent in a turn.
	StatusWorking
	// StatusDone is an agent that finished a piece of work the human has
	// not seen yet.
	StatusDone
	// StatusError is an agent that failed and stopped.
	StatusError
	// StatusBlocked is an agent that cannot go on until the human acts: it
	// asks a question or for a permission. It is the state the product
	// exists to surface.
	StatusBlocked
)

var statusNames = map[Status]string{
	StatusUnknown: "unknown",
	StatusIdle:    "idle",
	StatusWorking: "working",
	StatusDone:    "done",
	StatusError:   "error",
	StatusBlocked: "blocked",
}

// formerNames are the words revier wrote before it took the protocol's. A
// revier on a linked host that is older than this one still sends them.
var formerNames = map[string]Status{
	"attention": StatusBlocked,
	"running":   StatusWorking,
}

func (s Status) String() string {
	if n, ok := statusNames[s]; ok {
		return n
	}
	return "unknown"
}

// WaitsForYou reports whether the status waits for the human: blocked on a
// question, stopped on an error, or done with a result not seen yet.
func (s Status) WaitsForYou() bool {
	return s == StatusBlocked || s == StatusError || s == StatusDone
}

// MarshalJSON writes the status as its name. The survey a linked host sends
// carries these names, so the wire form is part of that contract.
func (s Status) MarshalJSON() ([]byte, error) { return json.Marshal(s.String()) }

func (s *Status) UnmarshalJSON(b []byte) error {
	var name string
	if err := json.Unmarshal(b, &name); err != nil {
		return err
	}
	parsed, err := ParseStatus(name)
	if err != nil {
		return err
	}
	*s = parsed
	return nil
}

// ParseStatus reads a status from its name, the word String writes, or from
// a word revier wrote before: attention is blocked, running is working.
func ParseStatus(name string) (Status, error) {
	for v, n := range statusNames {
		if n == name {
			return v, nil
		}
	}
	if v, ok := formerNames[name]; ok {
		return v, nil
	}
	return StatusUnknown, fmt.Errorf("unknown agent status %q", name)
}

// String makes a PanelID usable where a host expects a plain target argument.
func (p PanelID) String() string { return string(p) }

// SessionID is a harness's own name for one conversation, opaque to revier.
// Only the probe that produced it knows how to spell it back into an argv.
type SessionID string

// Conversation is what a probe can say about the conversation a panel holds:
// its id, and the directory the agent works in. The directory is the agent's
// and not the panel's: an agent started in a project can work in one of its
// worktrees, and resumed anywhere else it carries on in the wrong checkout.
// Either is empty when the harness does not say.
type Conversation struct {
	ID  SessionID `json:"id,omitempty"`
	Dir string    `json:"dir,omitempty"`
}

// Titled is an optional capability of an AgentProbe, detected by type
// assertion. Activity is the activity line a harness writes into its panel's
// title, read from the title alone: what a survey shows for an agent whose
// process is on another machine, where the title crosses the ssh and nothing
// else does. A probe without it shows no activity there.
type Titled interface {
	Activity(title string) string
}

// Detailed is an optional capability of an AgentProbe, detected by type
// assertion. Detail is the last thing the agent in a panel said, for the
// surface, which orders its agents by when each spoke, and for `revier agent
// read`, which prints it, with the turn the agent is in, which nothing in
// revier draws, the tokens and the cache of the conversation, which every
// agent's row draws, and its model, which the agent list's pane draws. It is
// asked for every agent the surface shows - one project's beside the project
// list, every project's on the agent list - each time the surface refreshes,
// and never in a survey: keep it cheap, and read again only what
// changed since the last answer.
//
// The answer is display: no status, match or resume may depend on it. Its one
// other use is proof that a prompt started a turn no status read saw, where a
// probe that cannot answer costs only that proof. A harness keeps its conversation in whatever form it likes, so
// a probe that cannot read it returns an error, and the surface shows nothing:
// ErrNoDetail where there is nothing to read, ErrDetailPending where the probe
// cannot tell yet, any other error where reading it failed.
type Detailed interface {
	Detail(ctx context.Context, p Panel) (AgentDetail, error)
}

// ErrNoDetail is Detail's normal outcome: the panel holds no conversation the
// probe can name, or the one it names has said nothing yet. Neither is a tool
// misbehaving, so the core shows nothing and logs nothing; any other error is
// a probe that broke, and is logged (docs/CODING.md, "Errors").
var ErrNoDetail = errors.New("the probe has no detail for this panel")

// ErrDetailPending is Detail's answer while what the probe reads a panel
// through is not there yet, or its last read failed: the probe cannot say
// whether the agent spoke. A surface does not take it for an agent with nothing
// to say, and the core does not log it as a failed read: the probe's own read
// logs its failure.
var ErrDetailPending = errors.New("the probe cannot read this panel's detail yet")

// AgentDetail is what an agent said last, and when, with the turn it is in:
// what the user asked, and the tools the agent called since, and the tokens,
// the cache and the model of its conversation. Any of them is empty when the
// harness does not say.
type AgentDetail struct {
	Message string    `json:"message,omitempty"`
	At      time.Time `json:"at,omitzero"`

	// Prompt is what the user asked last, and Tools the calls the agent made
	// since, in the order it made them. A probe hands both over short: the
	// surface keeps every answer while the agent lives.
	Prompt string     `json:"prompt,omitempty"`
	Tools  []ToolCall `json:"tools,omitempty"`

	// Context is how many tokens the conversation holds, as the harness
	// counted them for the agent's last answer, and CacheUntil when the
	// harness's prompt cache of the conversation goes cold.
	Context    int       `json:"context,omitempty"`
	CacheUntil time.Time `json:"cache_until,omitzero"`

	// Model is the model the agent is set to, as the harness names it for
	// the user.
	Model string `json:"model,omitempty"`
}

// IsZero reports whether the probe had nothing to say about the agent.
func (d AgentDetail) IsZero() bool {
	return d.Message == "" && d.At.IsZero() && d.Prompt == "" && len(d.Tools) == 0 &&
		d.Context == 0 && d.CacheUntil.IsZero() && d.Model == ""
}

// ToolCall is one tool an agent called: the tool under the harness's own
// name, and what it was called on - a command, a file, a question.
type ToolCall struct {
	Name  string `json:"name"`
	Input string `json:"input,omitempty"`

	// Pending is a call with no result yet: the tool is running, or the
	// harness is asking the user whether it may. Which of the two is the
	// agent's status to say, not the call's.
	Pending bool `json:"pending,omitempty"`
	Failed  bool `json:"failed,omitempty"`
}

// Resumable is an optional capability of an AgentProbe, detected by type
// assertion. A probe that implements it can name the conversation a panel
// holds, so a workspace reopened after a reboot starts its agent where the
// agent was rather than empty. A probe that does not restores an empty agent,
// which is the whole of the degradation.
//
// It exists because a snapshot records names and nothing else: the argv is
// derived again at restore from the project file as it reads then, so an
// edited project file wins over a stale recording. ResumeCommand is handed
// that current spec and folds its own resume flag into it, which is why the
// flag's spelling never reaches the core.
type Resumable interface {
	// Sessions names the conversation each panel holds, in the panels'
	// order, with a zero Conversation for a panel the harness does not
	// list, and the Dir alone for an agent it lists with no conversation
	// yet, so that one restores empty where it worked. It is asked once for
	// every panel of a save rather than once per panel, because the answer
	// may cost a process - `claude agents --json` - and a save of twenty
	// agents must cost that once, the rule Host.Instances follows.
	Sessions(ctx context.Context, panels []Panel) ([]Conversation, error)

	// ResumeCommand returns the argv that starts the harness on that
	// conversation, built from the panel as it is configured now. The
	// configured arguments are kept: a project that runs its agent with a
	// model flag keeps the flag across a restore.
	ResumeCommand(spec PanelSpec, id SessionID) []string
}

// Holder is an optional capability of a Resumable probe, detected by type
// assertion. A harness that files a conversation late, or prunes old ones,
// refuses a resume of one it does not keep and ends at once; a restore asks a
// Holder first and starts that agent empty instead. A save that asks the
// probes on this machine asks it too, and marks a conversation it does not
// keep, as one never prompted, so a restore that still finds it not kept does
// not say it is gone. What a surface last saw asks no probe and marks none.
// A Resumable probe that is no Holder has every conversation resumed.
type Holder interface {
	// Holds reports whether the harness still keeps the conversation, the
	// agent having worked in dir, so a resume of it opens it.
	Holds(id SessionID, dir string) bool
}

// RunningFinder is an optional capability of a Resumable probe, detected by
// type assertion. An agent a person or a script asks for on a conversation is
// refused while the harness already runs it: two agents on one conversation
// write one transcript. A restore asks nothing, since it starts what ended.
type RunningFinder interface {
	// Running reports whether a live session of the harness holds the
	// conversation, in a panel or not, and the directory it works in.
	Running(ctx context.Context, id SessionID) (dir string, running bool, err error)
}

// Steerable is an optional capability of an AgentProbe, detected by type
// assertion. A probe that implements it says its harness takes a prompt typed
// while it works as more words from the user, read once its current step
// ends, rather than dropping it or taking its Enter as the answer to a
// dialog. Only such an agent is asked to stop by a pause (decisions/0215); a
// probe without it has its working agents named and left alone.
type Steerable interface {
	ReadsPromptWhileWorking() bool
}

// Composer is an optional capability of an AgentProbe, detected by type
// assertion. A probe that implements it finds, at the end of what a panel
// holds as Runtime.ReadPanel gives it with the scrollback, text the user typed into the harness's input
// and has not sent. A prompt to such an agent is refused: typed after that
// text, both would go out as one message. It also tells when the text of a
// prompt stands in the input, so that the Enter follows it and is not read as a
// part of it. An agent whose probe is no Composer is prompted without the check,
// and its Enter follows after a fixed pause.
type Composer interface {
	// HoldsDraft reports whether the input holds unsent text. It is false
	// where the screen does not tell: no input is on it, or it has no
	// colours, so a hint the harness draws in the input reads as typed text.
	HoldsDraft(screen string) bool

	// Shows reports how the input shows text, one line that was just typed into
	// it, and what the input holds, by which two reads of it compare. It needs
	// no colours, but for TextMixed.
	Shows(screen, text string) (TextShown, string)
}

// TextShown is how an input shows a text typed into it.
type TextShown uint8

const (
	// TextUnseen is an input that does not show the text, or not all of it.
	TextUnseen TextShown = iota
	// TextShownWhole is an input that shows the text to its end and nothing
	// behind it.
	TextShownWhole
	// TextHidden is an input that holds something and does not show whether it
	// is all of the text: a mark stands in its place, or the screen ends.
	TextHidden
	// TextMixed is an input with other text behind the typed one.
	TextMixed
)
