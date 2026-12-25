# Concepts

Read this page once. Each word below has one meaning in the whole guide.

## One operation

Every target is reached the same way: **run-or-raise it**, by revier or by a
command you name. A desktop key, `revier go`, `revier open` and Enter in the
TUI all do it. Actions and agent or shell tabs are not targets: each press
runs or opens one more.

A press of the key of a window or runtime target does one of three things:

- **Run.** Nothing matches the target. revier launches it.
- **Raise.** The target is open but has no focus. revier raises it.
- **Toggle back.** The target has the focus. revier goes to the project's
  home, not to the window you were in before.

A press on the home target itself only raises it.

A raise of a tab lands on the panel you left it on. A tab that opens lands on
its first panel.

A press on an open tab that lost a panel it declares raises the tab and does
not bring the panel back, because you may have closed it on purpose. To get the
panel back, close the tab and press again.

A command target is the one exception: a press runs your command. See
[Command targets](configuration.md#command-targets).

## Hosts

revier drives three kinds of program, called hosts:

- **The runtime host** runs terminals: kitty, or the experimental hc. It
  opens the workspace and its tabs, and lets revier read each panel.
- **The view** shows the runtime's terminals: kitty, or none. It draws the
  tabs and focuses a target.
- **The window host** manages desktop windows: GNOME, through `wctl`. It opens
  and raises window targets, and tells which window has the focus.

revier uses kitty as the runtime host and GNOME as the window host when it
finds them ([Hosts](configuration.md#hosts)). There is no daemon: each keypress is one
revier process.

A missing host costs only the targets that need it, unless you write your own
`[hosts]` list ([Hosts](configuration.md#hosts)). Over ssh with hc and no
desktop, every target with a runtime part works, and window-only targets do
not. In the same way, a configuration mistake costs only one target or one
project, with two exceptions ([Mistakes](configuration.md#mistakes)).

## Project

A project is a directory, a name and its targets, in one file:
`projects/<name>.toml` in the configuration directory. Settings for all
projects are in `config.toml` ([Files](configuration.md#files)). The projects of
another machine are that machine's; see [Work on another
machine](machines.md).

revier finds the project you mean in this order:

1. The project you name, as an argument or with `-p <name>`.
2. The project whose directory holds the current directory. The deepest wins.
3. The project of the focused window.
4. The project of the workspace you were in last, when the focused window
   belongs to no project, such as a browser you went to from the workspace.
5. The project revier took you to last: a target it opened or raised, an
   agent it went to, or a tab it added and went to.

When the window of step 3 or 4 shows a project of
[another machine](machines.md), the search ends there: a target key acts on that
project, and any other command says which machine it is.

A desktop key has no useful directory, so it starts at step 3.
`revier agent new` and `revier shell new` without `--panel` stop at step 2,
and read `--dir` in place of the current directory: from a directory in no
project they fail, so an agent never starts in a project you did not mean.

## Target

A target is a named thing you reach with a key: the workspace, an editor, a
diff viewer, a page. A target is logical: Ctrl+Shift+D means "diff viewer" in
every project that declares one. Each host has its own part of the target,
which says how that host opens and finds it:

| Part | The diff viewer |
|---|---|
| `[target.window]`, for the window host | a Meld window, found by its window class |
| `[target.runtime]`, for the runtime host | `nvim -d` in a terminal, found by its title |

A target can have one part or both; which one a press uses is in
[Targets](configuration.md#targets). Targets that most projects share, such
as an editor, go once in `config.toml`
([Shared targets](configuration.md#shared-targets)).

A third part, `[target.command]`, is for a thing no host opens; see
[Which kind to declare](#which-kind-to-declare).

## Which kind to declare

Start from what one press of the key should do.

| You want the key to... | Declare | Second press |
|---|---|---|
| Reach a terminal workspace or a tab in it | a target with a `runtime` part | goes home |
| Reach a program with its own window, such as an editor or a diff viewer | a target with a `window` part | goes home |
| Show something in a window you share with other projects, such as a browser tab group | a target with a `command` part | goes home, if the focus is still where the command left it |
| Run a script once, with nothing to reach, such as a sync or a copy | an `[[action]]` | runs it again |
| Start one more agent or shell beside the open workspace | nothing; use the agent or shell tab key | opens one more |

**Use a window or runtime part** when the program makes its own window or tab
for this project. revier finds it, raises it, or launches it and waits for it.
A session saves and restores what runs in the terminal. A shutdown or the
close of a project leaves a window open, and a restore does not reopen it:
press its key.

**Use a command part** when no new window appears.
[Command targets](configuration.md#command-targets) says what your command
must do.

```toml
[[target]]
name = "web"
key  = "ctrl-shift-i"
  [target.command]
  run = ["repo-web", "{{.Name}}", "{{.GitURL}}"]
```

**Use an action** when the result is not a place to go. Use
`revier run <name>` to run one from a shell.

The fields of each kind are in [Targets](configuration.md#targets) and
[Actions](configuration.md#actions).

## Home, tabs and panels

Each project has one home target: the workspace you return to. In kitty it is
an OS window. In hc it is a set of terminals, which kitty shows as one OS
window. A workspace holds tabs, and a tab holds panels. A panel is one pane: an agent, a shell or another tool.

## Agents

An agent is a panel that runs a coding agent. The **harness** is the agent
program, such as Claude Code or opencode. The states are the words of the Program Status Protocol
(OSC 7501), which many agents send, and `unknown`. They are listed most
urgent first, and the TUI sorts by that order:

| State | In the TUI | Glyph: nerd, unicode, ascii | Means |
|---|---|---|---|
| `blocked` | needs you, red | bell, `◆`, `!` | The agent asked a question or a permission, and waits for you. |
| `error` | failed, red | cross, `✖`, `X` | The agent failed and stopped. |
| `done` | done, green | check mark, `◈`, `#` | The agent finished a piece of work that you have not seen yet. |
| `working` | working, blue | spinner, `⠋`, `\|` | The agent is in a turn. |
| `idle` | idle, sky blue | pause, `◇`, `.` | The agent waits for its next prompt. |
| `unknown` | unknown, gray | question mark, `?`, `?` | revier cannot read the state of a Claude Code agent. |

An agent that is `blocked`, `error` or `done` waits for you: its project sorts
first, and the top bar counts it.

Claude Code is an agent in every panel. Any other program is an agent only
in an agent panel, and gets its state from what it reports to the terminal:
see [Agents](agents.md#what-revier-sees). A program in another panel is not
an agent, and revier does not list it among the agents. When such a program
reports its state with OSC 7501, as terraform does while it waits for its
yes, the TUI pane shows that state under Programs, and `revier list --json`
under `programs`. It counts nowhere: not in the top bar, the agent list or
the shutdown check.

## Attached windows

A window you open while you work, such as a browser page, has no target.
`revier attach` attaches the focused window to the current project. The TUI
then lists it in the project's Targets, and Enter raises it. A session does
not save it.
