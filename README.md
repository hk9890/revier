# revier

[![CI](https://github.com/hk9890/revier/actions/workflows/ci.yml/badge.svg)](https://github.com/hk9890/revier/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/hk9890/revier)](https://github.com/hk9890/revier/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)
![Platform: Linux](https://img.shields.io/badge/platform-Linux-lightgrey)

A project-grouped control surface for running coding agents.

![Alt+Space opens the popup, typing web finds web-shop, and Enter jumps to its agent](.github/assets/popup.webp)

You run several projects at once. Each holds a coding agent, a shell, and the
things that belong with them — an editor, a diff viewer, a page. revier answers
the two questions that come up all day, in one keystroke each:

- Which of my agents is working, which is idle, and which one is waiting for me?
- Where is the editor for this project, and how do I get back to the terminal?

A *Revier* is a hunting ground or a patrolled district. Your projects are the
territory.

## Features

**Find the agent that needs you**

- **Popup on a desktop key.** The trigger key opens the TUI in its own kitty
  window, on the project of the focused window. See [The
  popup](docs/user-guide/tui.md#the-popup).
- **All agents in one list.** Every agent of every open project in one list,
  working ones first, then the ones that wait
  for you. See [The agent
  list](docs/user-guide/tui.md#the-agent-list).
- **Jump to an agent.** Select an agent and press Enter, and revier raises its
  tab and window. See [Move and act](docs/user-guide/tui.md#move-and-act).
- **Count in the top bar.** On GNOME, a top-bar button counts the agents in
  each state, and can show a status such as your usage limits. See [The top-bar
  button](docs/user-guide/integrations/gnome.md#the-top-bar-button).

![Alt+Space twice shows every agent; Enter jumps to it](.github/assets/agents.webp)

**Open a project and its tools**

- **Search and open a workspace.** Type to find a project, and Enter opens its
  kitty workspace with its tabs, or raises it. See
  [Tabs](docs/user-guide/configuration.md#tabs).
- **One key per tool.** Each tool, such as the editor, has its own key: a
  press opens or raises it, and a second press goes back to the workspace. See
  [Go to a target and
  back](docs/user-guide/getting-started.md#go-to-a-target-and-back).
- **Windows placed for you.** On GNOME, revier opens, raises and places
  desktop windows through the [Window Control
  extension](https://github.com/carlo9890/gnome-window-control). See
  [Realization fields](docs/user-guide/configuration.md#realization-fields).

![Ctrl+Shift+O opens the editor on the left half and goes back; Ctrl+Shift+T opens the tickets tab and goes back](.github/assets/tools.webp)

**Stop and start again**

- **Shut everything down.** revier saves the session, then closes what runs
  in the terminal of every open project, and stops while an agent works or
  waits for an answer. Windows, such as an editor, stay open. See [Shut
  everything down](docs/user-guide/projects.md#shut-everything-down).
- **Restore a session.** revier opens the saved projects and their terminal
  targets again, and each Claude Code agent resumes its conversation. See
  [Save and restore sessions](docs/user-guide/projects.md#save-and-restore-sessions).

![The shutdown plan closes every project; the next start offers the restore](.github/assets/restore.webp)

**Reach further**

- **Projects on another machine.** A project on an ssh host is a row in your
  list; its agents run on the host and show in your local terminal. See [Link
  a project](docs/user-guide/links.md#link-a-project).
- **Drive agents from a script.** Commands prompt, wait for, read and type
  into an agent without raising a window. See [Drive an agent from a
  script](docs/user-guide/agents.md#drive-an-agent-from-a-script).
- **Run one command in every project.** revier runs a command in each project
  directory and prints the result for each. See [Run one command in every
  project](docs/user-guide/projects.md#run-one-command-in-every-project).

## Status

Early, but usable. Linux only.

- **Terminals:** kitty, and hc as an experiment, shown in kitty, whose
  agents outlive the kitty window, or with no display, as over ssh. Ghostty
  works through hc.
- **Desktop:** GNOME, for window targets, desktop keys and the top-bar button.
- **Agents:** Claude Code 2.1.212 or newer reports its state; opencode reports
  none unless `[agent_state] source` is `program-status` ([What revier
  sees](docs/user-guide/agents.md#what-revier-sees)). With it, Codex, opencode,
  Qwen Code, Crush, Pi, Kimi Code, Goose and MiniMax Code report their state
  over OSC 7501. An external probe adds any other tool.
- **Commands:** every command in the
  [command line reference](docs/user-guide/cli.md).

To follow the design, read [docs/design/](docs/design/README.md) — it states
the model, its boundaries and the reasons. The decisions behind it are in
[docs/decisions/](docs/decisions/).

## Install

With [mise](https://mise.jdx.dev), which reads the releases page and puts
`revier` on your PATH:

```bash
mise use -g github:hk9890/revier
```

Or download an archive from the
[releases page](https://github.com/hk9890/revier/releases) and put `revier`
on your PATH. Archives are
named `revier_<version>_linux_<arch>.tar.gz`, with `x64` or `arm64` as the
architecture:

```bash
tar -xzf revier_<version>_linux_x64.tar.gz -C ~/.local/bin revier
```

`revier version` prints what is installed. To install from source instead,
see [Building](#building).

To verify an archive against the release's signed checksums, see
[Verify a download](docs/user-guide/getting-started.md#verify-a-download).

## First use

```bash
cd ~/dev/demo
revier new                     # write a project file for this directory
revier open                    # open its workspace: an agent beside a shell
revier setup install --dry-run  # see which keys, window rules and top-bar button revier would write
revier setup install            # write the ones nothing else holds
revier                         # every project, its agent state, its targets
```

## User guide

The [user guide](docs/user-guide/README.md) covers the rest: getting started,
the concepts, the TUI and every key, projects, agents, projects on another
machine, the configuration reference, every command, troubleshooting,
statuses and agent probes, and how to set revier up with kitty,
hc, Ghostty, GNOME, Claude Code and opencode.

## Building

Go 1.27, pinned with [mise](https://mise.jdx.dev).

```bash
mise install
mise run build     # ./bin/revier
```

To contribute, see [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE).
