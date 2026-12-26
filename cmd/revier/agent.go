package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"time"

	usecase "github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/checkout"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/pkg/revier"
)

const agentUsage = `revier agent - drive one agent from a script

usage:
  revier agent wait <agent>.. --until <status> [--timeout <seconds>] [--json]
  revier agent prompt <agent> [--] <text>
  revier agent read <agent> [--screen [--lines <n>]]
  revier agent send-keys <agent> [--] <key>..
  revier agent new [<name>] [-p <project>[:<target>] | --panel <id>]
      [--resume <id>] [--dir <path>] [--no-focus]
  revier agent focus <agent>
  revier agent close <agent> [--force]

  <agent>    <project>:<target>:<panel>, the agent's address as
             revier list --agents and agent new --no-focus give it; or
             <project> or <project>:<target>, for the only agent there, or
             the default agent among named ones
  --until    idle, working, done, error, blocked, or stopped (any of
             them but working)
  --timeout  give up after this many seconds and exit 2; 0 waits for good
  --json     with wait, print {"status": ..., "session": ...}: the session
             is the id of the conversation the agent holds, empty when its
             harness does not name it; with several agents, "address" too
  --screen   print what the agent's panel shows, not what the agent said
  --lines    with --screen, the last <n> lines of it
  <name>     one of the project's named agents, the [[agent]] tables of its
             configuration; without it, the project's default agent
  <key>      esc, enter, tab, shift+tab, space, backspace, up, down, left,
             right, ctrl+c, or one character
  --panel    the open workspace that holds this panel; kitty's
             @active-kitty-window-id is the window a key was pressed in
  --resume   start the agent on this conversation
  --dir      start the agent and its shell here, not in the project;
             without --dir, --panel starts them in the project too,
             not in the panel's directory
  --no-focus leave the focus where it is, and print the new agent's address;
             start a workspace that is not open, with no window, and
             clone a missing checkout
  --force    with close, close an agent that is working or waiting for an
             answer, or whose status is unknown

new opens a tab in an open workspace: the project's agent panel and its
shell, the tab a restore adds for an agent opened beside the workspace. With
<name> the tab's agent panel runs that named agent, and an address of the
project alone still names the default agent among them.
Without a project in -p and without --panel the project is the one --dir is
in, or without --dir the one this directory is in; a directory in no project
is an error, which exits 3. It goes to the new agent and raises its window;
with --no-focus it does neither, and prints the address a script reaches the
agent by, which names an agent once the harness in the tab has started. The
workspace's window, when it does not have the focus, still shows the new tab.
A workspace that is not open is refused without --no-focus. With it, the
workspace starts with no window, with the tabs and the agent of its layout
beside the new agent, and a line on stderr says so; the next revier open shows
it. A missing checkout is cloned first, from the git_url of the project file:
that can take minutes, and git's output goes to stderr. git cannot ask for a
password or a host key there, and the command fails where it would: revier open
in a terminal lets it ask. A clone that another revier runs is waited for.
With --panel in a window that is no project's open workspace, it opens what
[terminal] outside says: a plain shell tab beside the window, the agent in
the window's directory, or nothing. An agent that cannot be focused is ended
with its tab, and the command fails. With --panel, a window that cannot be
raised is no failure: the agent is there, and the log says why.
With --resume it opens no tab and fails when the agent cannot be started on
that conversation: it is gone, the directory --dir names is gone, or an agent
already holds it. Without --dir the conversation goes on in the project's
checkout, wherever it was held before. With --panel in a window that is no
project's open workspace, nothing is resumed, and a warning says so.

focus makes the agent's tab current and raises the window that holds it.

close ends the agent by closing its panel, and returns once the panel is
gone. In a tab that new opened, the whole tab closes, the shell beside the
agent with it; in a tab the workspace declares, the agent's panel closes
alone.
It prints which of the two it did. Unless --force is given, it refuses while
an agent in what it closes, the tab's other agents included, is working or
waiting for an answer, or has the status unknown, since it may be doing
either: look at it with revier agent read <agent> --screen. It refuses a panel
that runs no agent, and saves no session.

wait prints the status it ended on, and with --json the id of the
conversation the agent holds as well: how a script learns it for an agent
that agent new --no-focus started. On a panel that is not an agent's, such as
the one agent new --no-focus prints before its harness has started, wait
waits for the harness to start, within --timeout. It fails at once when the
panel's program ended.
With several agents, wait ends on the first that reaches the status and
prints its address, as you gave it, in front of the status. Where several
match at once, that is the first in the order you gave. An agent that ends or
whose tab closes during the wait ends it as "<address> gone", with exit
status 0. One whose program had ended before gives the same, at once, when you
give its whole address, <project>:<target>:<panel>. An address that names no
listed panel is an error for all. A timeout names every agent with its status,
or says that hc does not answer, once hc was silent for 2 seconds. While hc
does not answer, as when an update restarts it, a wait that runs already goes
on until its timeout, and without --timeout it fails after 10 seconds of that.
A wait that starts while hc is away fails.

prompt types one line and submits it, and returns once an agent at rest has
started on it, so
  revier agent prompt demo "..." && revier agent wait demo --until stopped
waits for that turn. Claude Code reports a turn that started a background
task working until the task ends, so such a wait needs a --timeout. An
agent still at rest after the text was delivered, and that said nothing
new, gets a warning and exit status 7: the text is in the panel, so check
the panel before you prompt again. Text the user typed in the agent's input
and has not sent goes out together with the prompt. It refuses a panel that
is not an agent's, an agent blocked on an answer, where the Enter would pick
an option in its dialog, and an agent whose state is unknown, since it may be
showing such a dialog: send-keys reaches an agent in either state. It refuses
an empty or blank prompt too, which starts no turn.

read prints the last thing the agent said, where its harness keeps a
conversation revier can read: Claude Code's does. --screen prints the text
of the agent's panel, which every harness has.

send-keys types the keys in order, whatever the agent is doing: it is how a
dialog is answered and a turn interrupted. Read the screen first; a key
lands on whatever the panel shows.
`

// agentHelp is the part of agentUsage about sub: its usage, what its arguments
// and flags mean, and the paragraph that starts with its name. It is empty for
// a subcommand that does not exist.
func agentHelp(sub string) string {
	blocks := strings.Split(strings.TrimSuffix(agentUsage, "\n"), "\n\n")
	synopsis := usageEntries(blocks[1], func(line string) bool {
		return strings.HasPrefix(line, "  revier agent "+sub+" ")
	})
	if synopsis == "" {
		return ""
	}
	text := "usage:\n" + synopsis
	if flags := usageEntries(blocks[2], func(line string) bool {
		return strings.Contains(synopsis, strings.Fields(line)[0])
	}); flags != "" {
		text += "\n" + flags
	}
	for _, paragraph := range blocks[3:] {
		if strings.HasPrefix(paragraph, sub+" ") {
			text += "\n" + paragraph + "\n"
		}
	}
	return text
}

// errWaitTimeout is a wait that ran out of time. It has its own exit status,
// so a script can tell it from a failure.
var errWaitTimeout = errors.New("timed out")

// promptWait bounds `revier agent prompt` from the host probe to the watch
// for the turn to start. A wedged runtime would otherwise hold it for good. A
// variable, so a test need not wait this long for it.
var promptWait = commandWait

func cmdAgent(out io.Writer, args []string) error {
	sub := ""
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "wait":
		return cmdAgentWait(out, args)
	case "prompt":
		return cmdAgentPrompt(out, args)
	case "read":
		return cmdAgentRead(out, args)
	case "send-keys":
		return cmdAgentKeys(out, args)
	case "new":
		return cmdAgentNew(out, args)
	case "focus":
		return cmdAgentFocus(out, args)
	case "close":
		return cmdAgentClose(out, args)
	default:
		return unknownSubcommand("agent", sub)
	}
}

// cmdAgentWait waits as long as its caller says, which by default is for
// good: `revier agent wait` on a long turn is the point of it. The timeout
// covers the host probes and the lookup as well as the wait, since a host that
// never answers is a wait that never ends.
func cmdAgentWait(out io.Writer, args []string) error {
	return agentWait(out, args, newApp)
}

// agentWait is cmdAgentWait on the app that open makes: a test makes it on a
// fake host.
func agentWait(out io.Writer, args []string, open func(context.Context, io.Writer) (*app, error)) error {
	fs := flag.NewFlagSet("agent wait", flag.ContinueOnError)
	until := fs.String("until", "", "idle, working, done, error, blocked, or stopped")
	timeout := fs.Float64("timeout", 0, "seconds before giving up; 0 waits for good")
	asJSON := fs.Bool("json", false, "print the status and the conversation id as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 || *until == "" {
		return errors.New("usage: revier agent wait <agent>.. --until <status> [--timeout <seconds>] [--json]")
	}
	statuses, err := core.Until(*until)
	if err != nil {
		return err
	}
	if *timeout < 0 {
		return errors.New("--timeout must not be negative")
	}
	if math.IsNaN(*timeout) || *timeout >= time.Duration(math.MaxInt64).Seconds() {
		return fmt.Errorf("--timeout %g is not a number of seconds revier can wait; 0 waits for good", *timeout)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if *timeout > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), time.Duration(*timeout*float64(time.Second)))
	}
	defer cancel()
	if len(pos) > 1 {
		agents, i, err := waitForAny(ctx, out, open, pos, statuses)
		if errors.Is(err, core.ErrNoAnswer) && ctx.Err() != nil {
			return fmt.Errorf("%w after %gs waiting for one of these to be %s: %s: %w", errWaitTimeout, *timeout, *until, strings.Join(pos, ", "), err)
		}
		if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			last := make([]string, len(pos))
			for j, address := range pos {
				last[j] = address + " " + agents[j].State.Status.String()
			}
			return fmt.Errorf("%w after %gs waiting for one of these to be %s: %s", errWaitTimeout, *timeout, *until, strings.Join(last, ", "))
		}
		if err != nil {
			return err
		}
		first := waitedAny{Address: pos[i], Status: agents[i].State.Status.String(), Session: agents[i].State.Session}
		if agents[i].Gone {
			first.Status = "gone"
		}
		if *asJSON {
			return printJSON(out, first)
		}
		_, _ = fmt.Fprintln(out, first.Address, first.Status)
		return nil
	}
	state, err := waitFor(ctx, out, open, pos[0], statuses)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		if errors.Is(err, core.ErrNotAgent) || errors.Is(err, core.ErrNoAnswer) {
			return fmt.Errorf("%w after %gs waiting for %s to be %s: %w", errWaitTimeout, *timeout, pos[0], *until, err)
		}
		return fmt.Errorf("%w after %gs waiting for %s to be %s; it is %s", errWaitTimeout, *timeout, pos[0], *until, state.Status)
	}
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(out, waited{Status: state.Status, Session: state.Session})
	}
	_, _ = fmt.Fprintln(out, state.Status)
	return nil
}

// waited is what `revier agent wait --json` prints: a shape of its own, so a
// field the survey adds to an agent's state does not change it.
type waited struct {
	Status  revier.Status    `json:"status"`
	Session revier.SessionID `json:"session"`
}

// waitedAny is what `revier agent wait --json` prints for several agents.
type waitedAny struct {
	Address string           `json:"address"`
	Status  string           `json:"status"` // a status, or gone (core.Agent.Gone)
	Session revier.SessionID `json:"session"`
}

// waitForAny finds the agents the addresses name, waits for the first of them
// to reach one of the statuses, and returns its place (core.WaitAny). The
// agents carry the last state read, zero where none was found.
func waitForAny(ctx context.Context, out io.Writer, open func(context.Context, io.Writer) (*app, error), addresses []string, until []revier.Status) ([]core.Agent, int, error) {
	unread := make([]core.Agent, len(addresses))
	a, err := open(ctx, out)
	if err != nil {
		return unread, 0, err
	}
	named := make([]core.Addressed, len(addresses))
	for i, address := range addresses {
		if named[i].Project, named[i].Addr, err = a.addressed(address); err != nil {
			return unread, 0, err
		}
	}
	agents, err := a.core.Agents(ctx, named)
	if err != nil {
		return unread, 0, err
	}
	i, err := a.core.WaitAny(ctx, agents, until)
	return agents, i, err
}

// waitFor finds the agent an address names and waits for one of the statuses.
// The state is the last one read, zero when the agent was never found.
func waitFor(ctx context.Context, out io.Writer, open func(context.Context, io.Writer) (*app, error), address string, until []revier.Status) (revier.AgentState, error) {
	a, err := open(ctx, out)
	if err != nil {
		return revier.AgentState{}, err
	}
	p, addr, err := a.addressed(address)
	if err != nil {
		return revier.AgentState{}, err
	}
	// The panel of `agent new --no-focus` is a shell until its harness starts,
	// which Agents takes and Wait waits for.
	agents, err := a.core.Agents(ctx, []core.Addressed{{Project: p, Addr: addr}})
	if err != nil {
		return revier.AgentState{}, err
	}
	state, err := a.core.Wait(ctx, agents[0], until)
	if err != nil {
		return state, fmt.Errorf("%s: %w", address, err)
	}
	return state, nil
}

func cmdAgentPrompt(out io.Writer, args []string) error {
	return agentPrompt(out, args, newApp)
}

// agentPrompt is cmdAgentPrompt on the app that open makes: a test makes it on
// a fake host. An agent still at rest after the delivery gets the warning here,
// and exits exitPromptIdle (decisions/0196).
func agentPrompt(out io.Writer, args []string, open func(context.Context, io.Writer) (*app, error)) error {
	fs := flag.NewFlagSet("agent prompt", flag.ContinueOnError)
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return errors.New("usage: revier agent prompt <agent> [--] <text>")
	}
	ctx, cancel := context.WithTimeout(context.Background(), promptWait)
	defer cancel()
	a, err := open(ctx, out)
	if err != nil {
		return err
	}
	ag, err := a.agent(ctx, pos[0])
	if err != nil {
		return err
	}
	// An interrupt ends the prompt with an error, which says where the text
	// sits unsent, and not the process without a word.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	_, err = a.core.Prompt(ctx, ag, pos[1])
	if errors.Is(err, core.ErrStillIdle) {
		fmt.Fprintf(os.Stderr, "revier: warning: %s was still at rest after the prompt was delivered; check the panel before waiting on it\n", pos[0])
	}
	if err != nil {
		return fmt.Errorf("%s: %w", pos[0], err)
	}
	return nil
}

// cmdAgentRead prints what an agent said last, or with --screen what its
// panel shows. Either is printed as text: what an agent
// wrote and what a tool printed are not instructions to the terminal that
// reads this. The screen is not the default, because it hands the
// caller a harness's chrome to parse.
func cmdAgentRead(out io.Writer, args []string) error {
	return agentRead(out, args, newApp)
}

// agentRead is cmdAgentRead on the app that open makes, as agentPrompt.
func agentRead(out io.Writer, args []string, open func(context.Context, io.Writer) (*app, error)) error {
	fs := flag.NewFlagSet("agent read", flag.ContinueOnError)
	screen := fs.Bool("screen", false, "what the agent's panel shows")
	lines := fs.Int("lines", 0, "with --screen, the last lines of it")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || (*lines > 0 && !*screen) {
		return errors.New("usage: revier agent read <agent> [--screen [--lines <n>]]")
	}
	if *lines < 0 {
		return errors.New("--lines must not be negative")
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	a, err := open(ctx, out)
	if err != nil {
		return err
	}
	ag, err := a.agent(ctx, pos[0])
	// The screen of an agent that failed says why, while its panel shows it.
	if err != nil && (!*screen || !ag.Panel.Ended) {
		return err
	}
	if !*screen {
		// A message that cannot be read, for nothing to read or for a probe
		// that broke, names the read that still works.
		said, err := a.core.Said(ctx, ag)
		if err != nil {
			return fmt.Errorf("%s: %w; --screen prints what its panel shows", pos[0], err)
		}
		_, _ = fmt.Fprintln(out, strings.TrimRight(plain.Text(said.Message), "\n"))
		return nil
	}
	text, err := a.core.Runtime.ReadPanel(ctx, ag.Ref, ag.Panel.ID)
	if err != nil {
		return fmt.Errorf("%s: %w", pos[0], err)
	}
	for _, line := range screenLines(text, *lines) {
		_, _ = fmt.Fprintln(out, line)
	}
	return nil
}

// screenLines is a panel's text as lines of plain text, without the space a
// terminal pads a row with and without the empty rows under the last line:
// all of them, or the last n.
func screenLines(text string, n int) []string {
	lines := strings.Split(plain.Text(text), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if n > 0 && len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

// cmdAgentKeys types named keys into an agent's panel.
func cmdAgentKeys(out io.Writer, args []string) error {
	fs := flag.NewFlagSet("agent send-keys", flag.ContinueOnError)
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		return errors.New("usage: revier agent send-keys <agent> [--] <key> [<key> ..]")
	}
	ctx, cancel := context.WithTimeout(context.Background(), promptWait)
	defer cancel()
	a, err := newApp(ctx, out)
	if err != nil {
		return err
	}
	ag, err := a.agent(ctx, pos[0])
	if err != nil {
		return err
	}
	if err := a.core.SendKeys(ctx, ag, pos[1:], core.KeyGap); err != nil {
		return fmt.Errorf("%s: %w", pos[0], err)
	}
	return nil
}

// cmdAgentFocus brings one agent to the front.
func cmdAgentFocus(out io.Writer, args []string) error {
	fs := flag.NewFlagSet("agent focus", flag.ContinueOnError)
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: revier agent focus <agent>")
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	a, err := newApp(ctx, out)
	if err != nil {
		return err
	}
	address := pos[0]
	start := time.Now()
	ag, err := a.agent(ctx, address)
	if err != nil {
		return err
	}
	p, _, _ := a.addressed(address)
	err = a.core.FocusAgent(ctx, p.Name, revier.AgentView{Ref: ag.Ref, Panel: ag.Panel.ID, State: ag.State})
	// Logs "agent focus" with address, ref and panel, and err when the focus
	// failed. An address a.agent cannot resolve returns before it and logs no
	// line here.
	logging.Op("agent focus", start, err, "address", address, "ref", ag.Ref, "panel", ag.Panel.ID)
	return err
}

// cmdAgentClose ends one agent by closing its panel, as del on its row in the
// TUI does: through app.Close, without a session save. Unless forced, it is
// refused while the agent works, waits for an answer or is unknown; del takes
// an unknown one.
func cmdAgentClose(out io.Writer, args []string) error {
	fs := flag.NewFlagSet("agent close", flag.ContinueOnError)
	force := fs.Bool("force", false, "close the agent while it works, waits for an answer or is unknown")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: revier agent close <agent> [--force]")
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	a, err := newApp(ctx, out)
	if err != nil {
		return err
	}
	start := time.Now()
	err = a.closeAgent(ctx, pos[0], *force)
	// Logs "agent close" with address and force, and err when the close failed
	// or was refused. A close past the busy check in closeAgent first writes
	// "shutdown recheck", then "shutdown refused", or "shutdown step",
	// "shutdown: step did not close" when the step failed and is not known to be
	// gone, and "shutdown". It writes no "shutdown save" or "session saved".
	logging.Op("agent close", start, err, "address", pos[0], "force", *force)
	return err
}

// closeAgent closes the panel of the agent an address names, and says
// whether that closed the agent's whole tab or its panel alone.
func (a *app) closeAgent(ctx context.Context, address string, force bool) error {
	ag, err := a.agent(ctx, address)
	if errors.Is(err, core.ErrNotAgent) {
		return fmt.Errorf("%s: no agent runs in that panel", address)
	}
	if err != nil {
		return err
	}
	name, _, _ := strings.Cut(address, ":")
	p, _ := a.project(revier.ProjectName(name))
	projects := []core.Project{p}
	report := a.core.Survey(ctx, projects)
	plan := a.core.ClosePlan(report, p.Name, core.CloseRow{Agent: ag.Ref, Panel: ag.Panel.ID})
	// The agent ended since the address found it, unless the runtime did not
	// list: then nobody knows.
	if len(plan) == 0 {
		if err := report.HostErr(); err != nil {
			return fmt.Errorf("%s: %w; nothing closed", address, err)
		}
		return fmt.Errorf("%s: %w; nothing closed", address, core.ErrAgentGone)
	}
	plan[0].RefusesUnknown = true
	if busy := core.Busy(plan); len(busy) > 0 && !force {
		return busyAgent(address, busy)
	}
	res, err := usecase.Close(ctx, usecase.CloseRequest{
		Core: a.core, Plan: plan, Projects: projects, Project: p.Name, Force: force, Wait: closeWait,
	})
	switch {
	case res.Refused != nil:
		return busyAgent(address, core.Busy(res.Refused))
	case err != nil:
		return fmt.Errorf("%s: %w; nothing closed", address, err)
	}
	if r := res.Closed[0]; r.Action.Leaves() || r.Err != nil || r.Open {
		return fmt.Errorf("%s: %s", address, r.Note())
	}
	if core.ClosesTab(report.Instances, plan[0]) {
		_, _ = fmt.Fprintln(a.out, "closed the tab")
	} else {
		_, _ = fmt.Fprintln(a.out, "closed the agent panel")
	}
	return nil
}

// busyAgent refuses the close of an agent that works or waits for an answer, or
// that may, as its status is unknown.
func busyAgent(address string, busy []core.CloseStep) error {
	agents, look := busy[0].BusyAgents(), ""
	if slices.ContainsFunc(agents, func(a revier.AgentView) bool { return a.State.Status == revier.StatusUnknown }) {
		look = "an unknown agent may be working: see what it shows with revier agent read <agent> --screen. "
	}
	return fmt.Errorf("%s: %s; nothing closed. %suse --force to close it anyway", address, busyNote(agents), look)
}

// cmdAgentNew adds an agent tab to an open workspace. It is what the kitty
// hotkey runs, so it prints nothing on success: there is no terminal to read
// it in. With --no-focus the caller is a script, and reads the address; the
// workspace then starts where it is not open.
func cmdAgentNew(out io.Writer, args []string) error {
	fs := flag.NewFlagSet("agent new", flag.ContinueOnError)
	project := projectFlag(fs)
	panel := panelFlag(fs)
	resume := fs.String("resume", "", "the conversation to start the agent on")
	dir := fs.String("dir", "", "the directory the agent starts in")
	noFocus := fs.Bool("no-focus", false, "leave the focus where it is, and print the agent's address")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 1 || (*project != "" && *panel != "") {
		return errors.New("usage: revier agent new [<name>] [-p <project>[:<target>] | --panel <id>] [--resume <id>] [--dir <path>] [--no-focus]")
	}
	// Read as no flag, a script's empty variable would start an agent with no
	// conversation, or resume one in the project's checkout. An empty --dir
	// alone stays: a terminal key passes one for a panel with no directory.
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if given["resume"] && *resume == "" {
		return errors.New("--resume: it names no conversation")
	}
	if given["resume"] && given["dir"] && *dir == "" {
		return errors.New("--dir: it names no directory to resume the conversation in")
	}
	r := core.Resume{Session: revier.SessionID(*resume)}
	if len(pos) == 1 {
		r.Agent = pos[0]
	}
	if *dir != "" {
		if *dir, err = filepath.Abs(*dir); err != nil {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()
	a, err := newApp(ctx, out)
	if err != nil {
		return err
	}
	return a.agentTab(ctx, *project, *panel, *dir, r, *noFocus)
}

// agentTab opens an agent tab, started as r says, where the core places it.
// With noFocus, it leaves the focus where it is and prints the address the new
// agent answers to: the caller is a script, which has nothing else to find it
// by. A checkout it had to clone and a workspace it had to start are named on
// stderr. A --panel no workspace holds resumes nothing, and says so.
func (a *app) agentTab(ctx context.Context, project, panel, dir string, r core.Resume, noFocus bool) error {
	req, err := tabRequest(revier.PanelAgent, project, panel, dir)
	if err != nil {
		return err
	}
	req.Resume, req.NoFocus, req.Outside = r, noFocus, a.cfg.OutsideKey(r.Agent)
	var placed core.PlacedTab
	err = a.onCheckout(ctx, checkout.Unattended{Writer: os.Stderr}, func(ctx context.Context) (err error) {
		placed, err = a.core.PlaceTab(ctx, a.projects, req)
		return err
	})
	if placed.Address != "" {
		_, _ = fmt.Fprintln(a.out, placed.Address)
	}
	if placed.Started != "" {
		fmt.Fprintf(os.Stderr, "revier: %s was not open: started with no window\n", placed.Started)
	}
	if err != nil || r.Session == "" {
		return err
	}
	if placed.Outside {
		fmt.Fprintf(os.Stderr, "revier: warning: %s was not resumed (no workspace holds panel %s)\n", r.Session, panel)
	}
	return nil
}

// tabRequest is the tab of kind that -p, --panel and --dir ask for. Without
// a project before -p's colon, a --panel or a --dir, the tab's project is the
// one of the working directory.
func tabRequest(kind revier.PanelKind, project, panel, dir string) (core.TabRequest, error) {
	name, target, _ := strings.Cut(project, ":")
	req := core.TabRequest{Kind: kind, Project: revier.ProjectName(name), Target: revier.TargetName(target), Panel: revier.PanelID(panel), Dir: dir}
	if name == "" && panel == "" && dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return core.TabRequest{}, fmt.Errorf("working directory: %w", err)
		}
		req.Cwd = cwd
	}
	return req, nil
}

// agent finds the agent an address names: <project>, <project>:<target> or
// <project>:<target>:<panel>.
func (a *app) agent(ctx context.Context, address string) (core.Agent, error) {
	p, addr, err := a.addressed(address)
	if err != nil {
		return core.Agent{}, err
	}
	return a.core.Agent(ctx, p, addr)
}

// addressed is the project an agent's address names, and the rest of the
// address, which the core reads.
func (a *app) addressed(address string) (core.Project, string, error) {
	name, addr, _ := strings.Cut(address, ":")
	p, ok := a.project(revier.ProjectName(name))
	if !ok {
		return core.Project{}, "", fmt.Errorf("no project named %q", name)
	}
	return p, addr, nil
}
