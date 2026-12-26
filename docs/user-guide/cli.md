# Command line

`revier` with no command opens the TUI. Every other command does one thing and
exits. `revier help` lists the commands, one line each. `revier <command>
--help`, or `revier help <command>`, gives the usage of one command. `revier agent help`, `shell help`, `tab help`, `panel help`,
`session help`, `setup help`, `each help`, `events help` and `state help` give each family
in full, and `revier agent <subcommand> --help` gives one subcommand.

- `-p <name>` names the project. Without it, revier finds the project as
  [Concepts](concepts.md#project) says.
- An agent is named by its [address](agents.md#drive-an-agent-from-a-script).
- Put `--` before text that starts with a dash:
  `revier agent prompt demo -- "-v is the flag"`.

## Commands

| Command | Does |
|---|---|
| `revier` | The TUI. See [The TUI](tui.md). |
| `revier guide` | Print how an agent or a script uses revier, on one page. |
| `revier popup` | The TUI in a kitty window of its own. See [The popup](tui.md#the-popup). |
| `revier --on <machine> [<command>]` | Run the TUI or a command with the revier of another machine, and show its windows here. See [Work on another machine](machines.md). |
| `revier list` | Print every project, its state, agents and targets. |
| `revier summary` | Print how many of this machine's agents wait for you (blocked, error or done), work, are idle or unknown, and the answer of the `panel` status: what the GNOME [top-bar button](integrations/gnome.md#the-top-bar-button) shows. |
| `revier tag` | Set, remove or print the tags of a project, or of every project `-t` or `--match` selects. See [Tag projects](projects.md#tag-projects). |
| `revier tags` | Print every tag in use or described in [`tags.md`](configuration.md#tagsmd), the projects that carry each, and its description. |
| `revier tags doc` | Print `tags.md`. |
| `revier new` | Write a project file for the current directory. |
| `revier rename <old> <new>` | Give a closed project a new name. See [Projects](projects.md). |
| `revier open` | Run-or-raise the project's workspace. |
| `revier go <target>` | Run-or-raise a target, or run its [command](configuration.md#command-targets). Run again, it returns to the home. This is what a desktop key runs. |
| `revier each -- <cmd>` | Run a command in every project's directory. `revier each log` shows past runs. |
| `revier agent new` / `revier shell new` | Add an agent tab, of the default agent or a named one, or a shell tab to an open workspace. `revier agent new --no-focus` also starts a workspace that is not open, with no window, and clones a missing checkout first. `revier shell new --split` adds the shell as a split. |
| `revier agent prompt` | Type one line into an agent and submit it. |
| `revier agent wait` | Wait for an agent to reach a state. |
| `revier agent read` | Print an agent's last reply, or its screen. |
| `revier agent send-keys` | Type keys into an agent, such as `esc` or `enter`. |
| `revier agent focus` | Go to an agent's tab. |
| `revier agent close` | End one agent: close the tab `agent new` opened, or in a declared tab its panel alone. |
| `revier tab close` | Close a tab and end every program in it. This is what the close key runs. |
| `revier panel close` | Close one panel and end its program. See [hc](integrations/hc.md#split-and-close-a-panel). |
| `revier session save` / `restore` / `list` | Record the open projects, open them again, list the saves. See [Save and restore sessions](projects.md#save-and-restore-sessions). |
| `revier pause` | Ask the working agents here, of one project or one agent, once, to finish their step and stop. See [Pause agents](projects.md#pause-agents). |
| `revier shutdown` | Save the session, then close what runs in the terminal; windows stay open. See [Shut everything down](projects.md#shut-everything-down). |
| `revier setup status` / `install` / `uninstall` | Show, write or remove what revier puts in this machine's configuration: the desktop keys, the terminal keys, the popup's window rules, and the GNOME top-bar button. |
| `revier setup refresh` | Update the installed GNOME top-bar button after an upgrade, and change nothing else. See [GNOME](integrations/gnome.md#after-an-upgrade). |
| `revier status` | The project revier finds here (directory, focused window, last workspace, last project), and the hosts it uses. |
| `revier doctor` | Every configuration problem, and why no workspace opens, each with its fix. |
| `revier assist` | Start Claude Code, briefed on your revier configuration. See [Agents](agents.md#let-an-agent-configure-revier). |
| `revier events` | Each time you used a project, as JSON lines, or with `--by-project` how much you used each. |
| `revier state` | What revier had open at a moment, per machine, and why a saved session differs from what was open when it was saved. |
| `revier version` | The installed version. |

`revier _hc-attach` is what a kitty window of a workspace runs, `revier _visit`
is what the TUI runs to show another machine, `revier _window` what a window of
another machine runs, `revier _connected` what tells it that the machine
answered, `revier _there` and
`revier _terminal` are what they run on that machine, and `revier _curtain` is
what a curtain window runs. You do not run them by hand.

[Agents](agents.md) and [Projects](projects.md) show these commands in use.

## Output

Commands print tables for a person. `--help` names the commands that take
`--json` for a script. `revier events` always prints JSON.
Warnings and errors go to stderr, so stdout stays clean. When a tag filter
selects the projects of `revier list` or `revier each`, one line on stderr
names it, so a script or an agent knows the list is partial.

The STATE column of `revier list` is `running`, `-` for a closed project,
`invalid` for a project whose file is refused, or `unknown`: hc does not
answer, or revier cannot use it, and no window of the project is open.

The TARGETS column marks each target: `*` open, `x` no host
on this machine can open it, `!` its configuration is refused (`revier
doctor` says why), `?` its host did not answer.

## Exit codes

| Code | Means |
|---|---|
| `0` | Success. |
| `1` | Failure. A `-p` or an address that names no project exits `1`, and a name too on commands that act on an existing project; `revier open` and `revier new` create the project instead. `revier doctor` also exits `1` when a file has a problem or no workspace opens, `revier shutdown` when a target is still open or ctrl+c left a step, `revier session restore` when a target failed to open or ctrl+c left one, and `revier pause` when its message did not reach an agent. |
| `2` | `revier agent wait` timed out. |
| `3` | No project found: not from the directory, the focused window, the last workspace or the last project. For `revier agent new` and `revier shell new` without `-p` or `--panel`: the directory is in no project. |
| `4` | `revier setup install`, `refresh` or `uninstall`: some key, rule or the top-bar button is not as asked, or install skipped a part this machine does not have, such as the button where GNOME's settings switch off your extensions. |
| `5` | `revier each`: the command failed in at least one project. |
| `6` | `revier assist`: `claude` is not on `PATH`. |
| `7` | `revier agent prompt`: the text was delivered, but the agent was still at rest (`idle`, `done` or `error`) when revier stopped watching, and had said nothing new. Check the panel before you prompt again. |

## Environment variables

| Variable | Does |
|---|---|
| `REVIER_CONFIG_HOME` | The configuration directory; see [Files](configuration.md#files). |
| `REVIER_STATE_HOME` | The state directory: logs, events, sessions, the state record. Default `$XDG_STATE_HOME/revier`, else `~/.local/state/revier`. |
| `REVIER_SSH_CONFIG` | The file revier reads ssh hosts from, in place of `~/.ssh/config`. |
| `NO_COLOR` | A value that is not empty turns colour off in the TUI. |
| `CLAUDE_CONFIG_DIR` | Where revier reads Claude Code's files. Default `~/.claude`. |

revier sets `REVIER_PROJECT` and `REVIER_PROJECT_PATH` for a status command; see [Statuses](extending/status.md#environment).
