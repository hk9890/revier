// Command revier is the CLI, and with no arguments the TUI.
//
// It constructs the adapter of every port. It also calls the claude adapter
// directly, and reads the variable names of the proc adapter.
//
// Every command here is one process per invocation: a keybinding spawns it,
// does one thing, and exits. There is no daemon, which is why the commands
// avoid work they do not need - `go` never surveys every project, only the one
// it acts on. The TUI is the one long-lived process, and it refreshes through
// the same Survey `list` prints once.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/internal/build"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/tui"
)

// usage is the index: one line per command, so an agent or a person finds the
// command here and reads its detail with --help. * marks a command that
// opens, raises or closes a window or a tab, which an agent leaves to its
// user.
const usage = `revier - a project-grouped control surface for running agents

usage: revier [<command>]

  revier                     the TUI: every project, its agents and its targets
  revier guide               how an agent or a script uses revier, on one page
  revier help <command>      the usage of one command, as <command> --help
  revier --on <machine> [<command>]
                             the same on another machine, with its windows here

A command marked * opens, raises or closes a window or a tab.

find projects and agents
  revier list                the projects, or with --agents the agents
  revier status              the project of this directory, and the hosts in use
  revier events              what revier did in each project in the last days
  revier state               what revier managed at a moment
  revier summary             how many agents are in each state
  revier tags                every tag, its values and what they mean
  revier tag                 set, remove or print the tags of a project

drive an agent
  revier agent new         * add an agent tab; with --no-focus no window moves
  revier agent wait          block until an agent reaches a status
  revier agent prompt        type one line into an agent and submit it
  revier agent read          print what an agent said last, or its screen
  revier agent send-keys     type keys into an agent, whatever it is doing
  revier agent focus       * go to an agent's tab and raise its window
  revier agent close       * end an agent
  revier pause               ask the working agents to finish a step and stop

open and close
  revier open              * open or raise a project's workspace
  revier go                * open or raise a target, or run its command
  revier run               * run a configured action in a project
  revier popup             * the TUI in a window of its own
  revier shell new         * add a shell tab or split to an open workspace
  revier panel close       * close one panel and end its program
  revier tab close         * close a tab and end every terminal in it
  revier session save        record the projects that are open now
  revier session restore   * open what a saved session recorded
  revier session list        the saved sessions, newest first
  revier shutdown          * save the session, then close what runs

projects and configuration
  revier new                 write a project file for this directory
  revier link                list the other machines, or link a project of one
  revier rename              give a project a new name
  revier attach              bind the focused window to a project
  revier each                run one command in every project's directory
  revier each log            what past runs of it did
  revier doctor              what is wrong in the configuration, and its fix
  revier assist              start Claude Code, briefed to configure revier
  revier setup status        the keys, rules and top-bar button revier wants
  revier setup install       write them
  revier setup refresh       update the top-bar button after an upgrade
  revier setup uninstall     remove them
  revier version             the installed version

run by revier on the host of a link
  revier agent exec          become the project's agent in this terminal
  revier shell exec          become the project's shell in this terminal

flags of most commands
  -p, --project <project>    act on this project instead of the resolved one
  -h, --help                 the usage of the command, or of its family
`

// commandUsage is the usage of each command that has no page of its own in
// familyUsage, in full.
const commandUsage = `  revier --on <machine> [<command> [<argument>..]]
                                run the TUI or the command with the revier of
                                another machine, over ssh; the windows it opens
                                are on this desktop, and its programs go on
                                there when the connection ends
  revier list [--json [--conversations] | --agents [--json]]
      [[-t <key>=<value>].. [--filter <expr>] [--default-filter]
      [--match <word>] | <name>..]
                                what the TUI shows, printed once, or for the
                                named projects, exiting 1 after them when a
                                name is no project's; -t lists the projects
                                that carry every tag given; --filter lists
                                the projects a tag expression selects, as
                                'type=work and not lang=go'; --default-filter
                                adds [filter] default of config.toml, which
                                list applies only when asked; a filtered list
                                names its filter on stderr; --match lists the
                                projects whose name, directory, repository,
                                name on a link's host or agent activity holds
                                the word, or whose agent has the word as the
                                whole name its harness gives it; --agents
                                prints one row per agent, with the address
                                revier agent takes, and with --json the
                                session, the id of the conversation it holds;
                                --conversations names the conversation each
                                agent holds
  revier summary [--json]       how many agents here are in each state, and the
                                panel status's answer, for the desktop's top
                                bar; asks no linked host, writes no state file
                                and keeps only the panel status's answer
  revier open [<name>] [--attach]
                                run-or-raise a project's workspace; an unknown
                                name becomes a new project for this directory,
                                and a missing directory is cloned from
                                git_url; --attach ends with this terminal on
                                it (hc)
  revier new [<name>]           write a project file for this directory
  revier rename <old> <new>     give a project a new name: its file, its state
                                and the saved sessions move with it; refused
                                while anything of it runs
  revier link [<host> [<project>]] [--name <name>]
                                the machines config.toml declares, other than
                                this machine; a host's projects; or a link to
                                one, written here under --name or the project's
                                own
  revier go <target> [-p <project>] [--picker]
                                run-or-raise a target, or run its command;
                                pressing it again returns home; --picker opens
                                the popup when no project resolves, and over
                                the focused popup runs the target for the
                                popup's selected row
  revier popup [--agent <session|address> | -p <project>]
                                the TUI in a kitty window of its own, or the
                                one open; --agent opens it on the agent that
                                holds the session or has the address, -p on a
                                project
  revier run <action> [-p <project>]
                                run a configured action in the project
  revier attach [-p <project>]  bind the focused window to a project
  revier status [-p <project>]  the project of this directory, else of the
                                focused window, else of the workspace focused
                                last, else the last one used; and the hosts
                                revier uses
  revier doctor                 every project file that did not load whole, and
                                what to do about each problem; warns about
                                project files that name one checkout
  revier assist [-p <project>] [--print-brief | --reference |
      --exec [--resume <id>]]
                                hand this terminal to Claude Code, briefed to
                                configure revier and to find what is wrong with
                                it, on the conversation it held last; -p tells
                                it which project you mean; --print-brief prints
                                the brief and --reference the configuration
                                format, and neither starts anything; --exec
                                becomes the agent, as the built-in project
                                revier-config-assistant runs it
  revier shutdown [<project>] [--agents | --targets] [--force]
      [--no-session-save] [-n]
                                save the session when it changed, then close
                                what runs in the terminal, or one project's;
                                --agents closes only the agents, --targets
                                only what holds no agent; refuses while an
                                agent is busy unless --force, which also
                                closes a link whose host does not answer;
                                -n, --dry-run prints what it would close and
                                closes nothing
  revier pause [<project>|<address>] [-n] [--json]
                                ask every working agent here, or one project's,
                                or one agent, once, to finish its step and
                                stop; revier keeps nothing of it; -n, --dry-run
                                prints what it would ask and types nothing
  revier tags [--json]          every tag key and value the project files carry
                                or tags.md describes, the projects that carry
                                each, and its description
  revier tags doc [--write]     print tags.md, the text beside config.toml
                                about the tags; --write replaces it with
                                stdin, and refuses a text that does not parse
  revier tag [-p <project> | [-t <key>=<value>].. [--match <word>]]
      [<key>=<value>].. [--remove <key>]..
                                set and remove tags of this directory's
                                project, of the named one, or of every project
                                selected; --match finds a project by its name,
                                directory, repository or name on a link's
                                host, not by its agents; with nothing to
                                write, print the tags
  revier tag --describe <key>[=<value>] <text>
                                write what a tag key, or one value of it,
                                means to tags.md; "" removes it
  revier version
  revier guide                  how an agent or a script uses revier: finding a
                                project and its agents, asking an agent and
                                reading its answer, and the rules for it
  revier help [<command> [<subcommand>]]
                                every command in one line each, or the usage of
                                one
`

// exitNoProject is returned when no project could be resolved. It is a
// normal outcome, not a failure: a script can tell it apart, and `go
// --picker`, which a desktop key runs, opens the popup instead.
const exitNoProject = 3

// exitSetupIncomplete is returned when `revier setup install`, `refresh` or
// `uninstall` ran and the machine is not fully what was asked for: something
// was held back for want of --force, or refused, or install skipped a part the
// machine does not have. Every reason is already printed against the part it
// belongs to, so this status carries no message of its own. A part that failed
// exits 1 and names itself on stderr.
const exitSetupIncomplete = 4

// exitTimeout is returned when `revier agent wait` gave up. It is not 1, so a
// script can tell a wait that ran out of time from one that failed.
const exitTimeout = 2

// exitEachFailed is returned when `revier each` ran and the command failed in
// at least one project. It is not 1, so a script can tell a failed project from
// a revier that could not run at all.
const exitEachFailed = 5

// exitNoAssistant is returned when `revier assist` found no coding agent to
// start. It is not 1, so a script can tell a machine with no agent from an
// agent that failed.
const exitNoAssistant = 6

// exitPromptIdle is returned when `revier agent prompt` delivered its text and
// the agent stayed at rest: idle, done or error (decisions/0196). It is not 1,
// so a script can tell a text that is in the panel from a prompt that was
// refused.
const exitPromptIdle = 7

// exitComposerBusy is returned when `revier agent prompt` typed nothing,
// because the agent's composer holds text the user has not sent. It is not 1,
// so a script can prompt again later.
const exitComposerBusy = 8

// main runs one CLI command and logs its end as one "command" line with args,
// exit and duration_ms: at Info when it succeeded, at Error with err when it
// failed. A surface that a signal ended, as a closed terminal does, adds signal
// (hangup or terminated) and exits 128 plus its number; a doctor that found
// problems adds problems, the count of files with problems, and exits 1. Both
// are at Info (logCommand). So is a command between two machines whose status
// only tells the one that waits for it that its terminal is over, or that the
// person went to the list of machines (meantEnd). `revier list` logs only at
// Warn and above, so only its failure writes the line, and `revier summary`
// never writes it (openLog). A process with no "command" line was killed, is still running,
// ended at a second interrupt, or replaced itself with another program:
// `revier assist --exec` logs "assist" in its place (becomeAgent), `revier
// open --attach` logs "attach" (app.attach), and `revier agent exec` and
// `revier shell exec` write no line in its place (serve).
func main() {
	start := time.Now()
	args := os.Args[1:]
	openLog(args)
	err := run(os.Stdout, args)
	if away, ok := errors.AsType[core.Elsewhere](err); ok && relayed == nil {
		err = follow(os.Stdout, args, away)
	}
	if err == nil {
		logging.Op("command", start, nil, "args", args, "exit", 0)
		return
	}
	status, say := outcome(err)
	logCommand(start, args, err, status)
	if say {
		fmt.Fprintln(os.Stderr, "revier:", err)
	}
	os.Exit(status)
}

// logCommand records a command that ended with err and status. A run that
// ended as it should is no failure, whatever its status: a surface a signal
// closed, a doctor that found problems, which is its report, and a command that
// told the one that waits for it, with its status, how it ended. Nor is a key
// that failed on another machine and said so over its window: its "elsewhere"
// line has the error.
func logCommand(start time.Time, args []string, err error, status int) {
	attrs := []any{"args", args, "exit", status}
	var ended signalEnd
	var found problemsFound
	var far farEnd
	switch {
	case errors.As(err, &far) && len(args) > 0 && far == meantEnd[args[0]]:
		err = nil
	case errors.As(err, &ended):
		err, attrs = nil, append(attrs, "signal", ended.sig.String())
	case errors.As(err, &found):
		err, attrs = nil, append(attrs, "problems", found.files)
	}
	logging.Op("command", start, err, attrs...)
}

// meantEnd is the status other than 0 that each command between two machines
// ends with when nothing failed. `revier --on` has none: its status is the
// command's own.
var meantEnd = map[string]farEnd{
	terminalCmd: terminalEnded,
	thereCmd:    tui.LeftForMachines,
	visitCmd:    tui.LeftForMachines,
}

// openLog starts the day's log for this process. A log that cannot be opened
// costs the record, not the command.
//
// `list` records only what went wrong. A surface with a linked project runs
// `revier list` on that host every few seconds, so its successes would bury
// the host's own log.
//
// `summary` records only its panel status's own lines (logPanel). The top
// bar's extension runs it every 10 seconds, each time as a new process, so
// a failure that recurs - a probe, a host's listing, a config.toml that does
// not load - would write its line on every run: logging.Repeat keeps one
// line per failure within one process only. The TUI and doctor report those.
func openLog(args []string) {
	cmd := "tui"
	if len(args) > 0 {
		cmd = args[0]
	}
	invoked = cmd
	level := slog.LevelInfo
	switch cmd {
	case "list":
		level = slog.LevelWarn
	case "summary":
		level = logQuiet
	}
	root, err := state.Root()
	if err == nil {
		err = logging.Setup(root, cmd, level)
	}
	if err != nil {
		slog.SetDefault(slog.New(slog.DiscardHandler))
		fmt.Fprintf(os.Stderr, "revier: warning: no log: %v\n", err)
	}
}

// logQuiet is one level above every line slog writes.
const logQuiet = slog.LevelError + 4

// invoked is the command this process is running, as openLog read it. The
// configuration warning reads it to stay out of `revier list` and `revier
// summary`, and the ledger stamps it on each line of the state record.
var invoked string

// outcome is the exit status a failed command ends with, and whether its
// message is still to be printed.
func outcome(err error) (status int, say bool) {
	var exit *exec.ExitError
	var ended signalEnd
	var far farEnd
	switch {
	case errors.Is(err, errFailedThere):
		return tui.FailedThere, true
	// The command on the other machine has said why itself.
	case errors.As(err, &far):
		return int(far), false
	// An action's own exit status passes through, so whatever bound the key
	// sees the failure the command reported and not a generic one. The action
	// has said why on the terminal it was given. A tool a host drives fails
	// with a status too, and that one is revier's failure: it is printed.
	case errors.Is(err, errActionFailed) && errors.As(err, &exit):
		return exit.ExitCode(), false
	// A window or, for a tab, a directory that belongs to no project is a
	// normal outcome with its own status, so a script can tell it from a
	// failure.
	case errors.Is(err, core.ErrNoProject):
		return exitNoProject, true
	// The setup command has already said, part by part, what did not happen. A
	// line here would repeat the summary it just printed.
	case errors.Is(err, errSetupIncomplete):
		return exitSetupIncomplete, false
	case errors.Is(err, errWaitTimeout):
		return exitTimeout, true
	// `revier each` has already named every project it failed in.
	case errors.Is(err, errEachFailed):
		return exitEachFailed, false
	case errors.Is(err, errNoAssistant):
		return exitNoAssistant, true
	// `revier agent prompt` has already printed its warning.
	case errors.Is(err, core.ErrStillIdle):
		return exitPromptIdle, false
	case errors.Is(err, core.ErrComposerBusy):
		return exitComposerBusy, true
	// The surface a signal ended has no terminal left to say it on.
	case errors.As(err, &ended):
		return 128 + int(ended.sig), false
	// `revier list` has said, name by name, which projects it does not know.
	case errors.Is(err, errNoProjectNamed):
		return 1, false
	// `revier doctor` is its own report; a line here would add nothing to it.
	case errors.As(err, new(problemsFound)):
		return 1, false
	}
	return 1, true
}

func run(out io.Writer, args []string) error {
	// Before anything starts a process: a command run in a directory that was
	// removed under the shell must not fail every probe and every git call
	// for that reason. The surface leaves its start
	// directory outright, and does it after reading the project there.
	leaveLostStartDir()

	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}

	// Before any command runs: a usage request must not probe the desktop,
	// open a window, or contact a host.
	if asksHelp(cmd, args) {
		if text := commandHelp(cmd, args...); text != "" {
			_, _ = fmt.Fprint(out, text)
			return nil
		}
	}

	switch cmd {
	case "version", "--version":
		if len(args) > 0 {
			return errors.New("usage: revier version")
		}
		_, _ = fmt.Fprintf(out, "revier %s (%s, %s)\n", build.Version, build.Commit, build.Date)
		return nil
	case "help", "--help", "-h":
		return printHelp(out, args)
	case "guide":
		if len(args) > 0 {
			return errors.New("usage: revier guide")
		}
		_, _ = fmt.Fprint(out, guide)
		return nil
	case "new":
		// No deadline: git and mise run on the directory as long as they take.
		return cmdNew(context.Background(), out, args)
	case onFlag:
		// No app: the revier of the other machine has one.
		return cmdOn(out, args)
	case visitCmd:
		return cmdVisit(out, args)
	case thereCmd:
		return cmdThere(out, args)
	case windowCmd:
		// No app, as hc.AttachCmd has none.
		return cmdWindow(args)
	case terminalCmd:
		return cmdTerminal(args)
	case connectedCmd:
		return cmdConnected(args)
	case hc.AttachCmd:
		// No app: a view's window runs it, with no configuration to read.
		return cmdHcAttach(args)
	case curtainCmd:
		// No app: a curtain's window runs it, and it reads only its socket
		// and the theme config.toml names.
		return cmdCurtain(args)
	case "doctor":
		// No app: what is wrong with the configuration is a question about
		// files, and probing the desktop for hosts would be a second way for
		// the command that diagnoses failures to fail.
		return cmdDoctor(out, args)
	case "assist":
		// No app either: see cmdAssist.
		return cmdAssist(out, args)
	case "events":
		// No app, for the reason each has none: the file and the hosts the
		// project files name are all it reads.
		return cmdEvents(out, args)
	case "state":
		// No app: the state record is all it reads, and it asks no host.
		return cmdState(out, args)
	case "each":
		// No app: a run in every project needs the project list and the state
		// root, and no host. Probing the desktop would be work, and a way to
		// fail, that has nothing to do with running a command in directories.
		// No deadline either, for the reason runAction has none.
		return cmdEach(out, args)
	case "tags":
		// No app: the tags are in the project files, and no host has them.
		return cmdTags(out, args)
	case "tag":
		// No app, for the reason tags has none.
		return cmdTag(out, args)
	case "agent":
		// Its own app: how long an agent command may take is one of its
		// flags, and the hosts are probed and listed inside that bound.
		return cmdAgent(out, args)
	case "shell":
		// Its own app, as agent new has: the hosts are probed and listed
		// inside the command's own bound.
		return cmdShell(out, args)
	case "tab":
		// Its own app, as shell new has.
		return cmdTab(out, args)
	case "panel":
		// Its own app, as shell new has.
		return cmdPanel(out, args)
	case "setup":
		// No app for refresh: an upgrade's hook runs it on any machine, and
		// a configured host this one lacks must not fail it.
		if len(args) > 0 && args[0] == "refresh" {
			return cmdSetupRefresh(out, args[1:])
		}
	case "summary":
		// Its own app, in a bound shorter than commandWait: the top bar
		// runs it every few seconds.
		return cmdSummary(out, args)
	}

	// An unknown command is refused before the app probes the desktop. Every
	// command the switch below takes has a line of usage.
	if cmd != "" && commandHelp(cmd) == "" {
		return unknownCommand(cmd)
	}

	// A keypress command gets long enough for a detached launch's wait
	// (core.BindWait) on top of the host calls around it.
	ctx, cancel := context.WithTimeout(context.Background(), commandWait)
	defer cancel()

	a, err := newApp(ctx, out)
	if err != nil {
		return err
	}

	switch cmd {
	case "":
		return cmdTUI(ctx, a)
	case "list":
		return cmdList(ctx, a, args)
	case "open":
		return cmdOpen(ctx, a, args)
	case "go":
		return cmdGo(ctx, a, args)
	case "popup":
		// Refused before the launch: an argument must not open a window.
		pick, err := popupPick(a, args)
		if err != nil {
			return err
		}
		return cmdPopup(ctx, a, pick)
	case "run":
		return cmdRun(ctx, a, args)
	case "attach":
		return cmdAttach(ctx, a, args)
	case "link":
		return cmdLink(ctx, a, args)
	case "rename":
		// An app: the rename is refused while the project runs, which the
		// hosts are listed to know.
		return cmdRename(ctx, a, args)
	case "status":
		return cmdStatus(ctx, a, args)
	case "session":
		return cmdSession(ctx, a, args)
	case "setup":
		return cmdSetup(ctx, a, args)
	case "shutdown":
		return cmdShutdown(ctx, a, args)
	case "pause":
		return cmdPause(ctx, a, args)
	default:
		return unknownCommand(cmd)
	}
}

// unknownCommand refuses cmd in one line that says where the commands are
// listed: the whole usage on stderr put the refusal under a hundred lines.
func unknownCommand(cmd string) error {
	return fmt.Errorf("unknown command %q; revier help lists the commands", cmd)
}

// unknownSubcommand is unknownCommand for a command of a family. The revier
// that asked over ssh reads its first words (internal/adapter/ssh).
func unknownSubcommand(family, sub string) error {
	return fmt.Errorf("unknown %s command %q; revier help %s lists the commands", family, sub, family)
}

// printHelp is `revier help`: the index, or with a command the usage that
// command's --help prints.
func printHelp(out io.Writer, args []string) error {
	switch {
	case len(args) == 0:
		_, _ = fmt.Fprint(out, usage)
		return nil
	case len(args) > 2:
		return errors.New("usage: revier help [<command> [<subcommand>]]")
	}
	text := commandHelp(args[0], args[1:]...)
	if text == "" {
		return unknownCommand(args[0])
	}
	_, _ = fmt.Fprint(out, text)
	return nil
}

// familyUsage is the usage of each command that has its own, in full: the
// families, and the commands whose output wants a page of its own.
var familyUsage = map[string]string{
	"agent":   agentUsage,
	"shell":   shellUsage,
	"tab":     tabUsage,
	"panel":   panelUsage,
	"session": sessionUsage,
	"setup":   setupUsage,
	"each":    eachUsage,
	"events":  eventsUsage,
	"state":   stateUsage,
}

// commandHelp is what `revier <cmd> --help` prints: the family's own usage, or
// for a subcommand of agent that part of it, else the lines of commandUsage
// that describe cmd. It is empty for a command that does not exist.
func commandHelp(cmd string, args ...string) string {
	if cmd == "agent" && len(args) > 0 {
		return cmp.Or(agentHelp(args[0]), agentUsage)
	}
	if text, ok := familyUsage[cmd]; ok {
		return text
	}
	text := usageEntries(commandUsage, func(line string) bool {
		return line == "  revier "+cmd || strings.HasPrefix(line, "  revier "+cmd+" ")
	})
	if text == "" {
		return ""
	}
	return "usage:\n" + text
}

// usageEntries is the entries of a usage text whose first line keep accepts.
// An entry is a line indented by two columns and the deeper lines under it.
func usageEntries(text string, keep func(line string) bool) string {
	var b strings.Builder
	in := false
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "   ") {
			in = strings.HasPrefix(line, "  ") && keep(line)
		}
		if in {
			b.WriteString(line + "\n")
		}
	}
	return b.String()
}

// asksHelp reports whether args ask cmd for its usage. A help flag counts
// anywhere before `--`, which is what the flag parser reads it as. A first
// argument of help counts only where nothing names a project, a target or an
// action: in a family, and in link, whose first argument is a host. Given
// nothing, agent, shell, tab, panel, session, setup and each answer with their usage
// too: none of them does anything with no subcommand. events and state given
// nothing run.
func asksHelp(cmd string, args []string) bool {
	_, family := familyUsage[cmd]
	if len(args) == 0 {
		return cmd == "agent" || cmd == "shell" || cmd == "tab" || cmd == "panel" || cmd == "session" || cmd == "setup" || cmd == "each"
	}
	if args[0] == "help" && (family || cmd == "link") {
		return true
	}
	for _, a := range args {
		switch a {
		case "--":
			return false
		case "-h", "-help", "--h", "--help":
			return true
		}
	}
	return false
}

// commandWait bounds a command that has no bound of its own.
var commandWait = core.BindWait + 30*time.Second

// projectFlag registers -p/--project on a flag set. A value that names no
// project and no target fails the parse: read as no flag, a script's empty
// variable would act on the project the directory resolves to. ":target"
// names a target of that project, so it stays.
func projectFlag(fs *flag.FlagSet) *string {
	var p string
	set := func(value string) error {
		if value == "" || value == ":" {
			return errors.New("it names no project")
		}
		p = value
		return nil
	}
	fs.Func("project", "act on this project", set)
	fs.Func("p", "act on this project (shorthand)", set)
	return &p
}

// dryRunFlag registers -n/--dry-run on a flag set.
func dryRunFlag(fs *flag.FlagSet, usage string) *bool {
	var dry bool
	fs.BoolVar(&dry, "dry-run", false, usage)
	fs.BoolVar(&dry, "n", false, usage+" (shorthand)")
	return &dry
}

// panelFlag registers --panel on a flag set. An empty value fails the parse:
// read as no flag, a script's empty variable would act on the project the
// directory resolves to.
func panelFlag(fs *flag.FlagSet) *string {
	var panel string
	fs.Func("panel", "the open workspace holding this panel", func(value string) error {
		if value == "" {
			return errors.New("it names no panel")
		}
		panel = value
		return nil
	})
	return &panel
}

// asTyped is err with the flag it names written as args typed it: the flag
// set names every flag with one dash, so a refused --bogus read as -bogus.
func asTyped(err error, args []string) error {
	msg := err.Error()
	for _, a := range args {
		name, _, _ := strings.Cut(a, "=")
		if !strings.HasPrefix(name, "--") || len(name) == 2 {
			continue
		}
		single := " " + name[1:]
		if strings.HasSuffix(msg, single) || strings.Contains(msg, single+":") {
			return errors.New(strings.Replace(msg, single, " "+name, 1))
		}
	}
	return err
}

// parseArgs parses flags that appear anywhere, returning the positional
// arguments in order.
//
// flag.Parse stops at the first non-flag argument, so `revier go editor -p
// other` would leave -p unparsed and act on the resolved project instead of
// the requested one - the wrong project, silently. Every command here takes a
// positional before its flags, so parsing has to continue past them.
//
// The flag set prints nothing: main prints a parse error once, and run answers
// a help request before any command parses its flags. Everything after `--` is
// positional, so a prompt or a key may start with a dash.
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, asTyped(err, args)
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return positional, nil
		}
		if read := len(args) - len(rest); read > 0 && args[read-1] == "--" {
			return append(positional, rest...), nil
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
}
