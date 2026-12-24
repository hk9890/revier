# hc

hc ([herdr-core](https://github.com/herdrdev/herdr-core)) is an experimental
runtime host. hc runs your workspaces' programs headless, and kitty shows
them. Your agents keep running when you close kitty, or when it crashes; the
next press opens the window again over them. Until you name hc, kitty runs
and shows your workspaces.

## What you need

- hc 0.1.23 on your PATH as `herdr-core`, or as an `hc` that links to
  `herdr-core`, as hc's install makes it. revier takes no other `hc`,
  because `hc` can also be Holochain's CLI. If you set `socket` in hc's
  `config.toml`, set `HC_SOCKET` to the same path for revier.
- kitty, to see the workspaces. Without kitty, or with no display, as over
  ssh, revier runs hc with no view.

## Switch to hc

1. Close the workspaces kitty runs with `revier shutdown`. Once you switch,
   revier does not see them, and a window left open has the title of the
   hc workspace's window, so a press cannot tell the two apart.

2. Name hc in `~/.config/revier/config.toml`
   (see [`[hosts]`](../configuration.md#hosts)):

   ```toml
   [hosts]
   runtime = ["hc"]
   ```

3. Run `revier doctor` to check the setup.

Your project files stay as they are. A press opens the workspace in a kitty
OS window, with its tabs, panels and keys as on kitty, and a second press
goes home.

To switch back, run `revier shutdown` first, then remove the line: the kitty
runtime does not read hc's terminals.

## What changes

- Each panel shows one hc terminal. Closing a panel, or the whole kitty OS
  window with its close button, ends no program. The next press, or
  `revier session restore`, brings back what you closed, over the running
  terminals, on the tab and the panel you left it on.
- ctrl+shift+q closes the tab and ends every program in it, the agents too,
  and asks nothing. The tab goes at once, and its programs end just after it.
  Until they have ended, the key closes no other tab of the project. See
  `close_key` in [`[terminal]`](../configuration.md#terminal).
- To split a tab or close one window, map two keys: see
  [Split and close a panel](#split-and-close-a-panel).
- To end a program, close it in revier: `revier shutdown`, `revier agent
  close`, or `revier panel close` for any one panel. Its panel then closes.
- When a panel's command ends on its own, as an agent that exits or fails,
  the panel stays open with what the command printed and its exit code, and
  closes when you press Enter. Until then the panel is still the
  workspace's, and `revier agent close` or `revier shutdown` closes it. A
  shell's panel closes when the shell exits.
- When hc restarts, as an update of hc does, the windows stay open and show
  their programs again once hc is back. What you type until then is dropped.
  While no hc runs, as after `hc server stop`, a window says so, and Enter
  closes it.
- `revier agent new --no-focus` adds the tab to the window that shows the
  workspace, and opens no window where none shows it.
- An agent is `done` or `error` until you look at its kitty window, as on
  kitty. Only that window knows you looked. An agent with no window, as
  without a view or after you close the window, shows the state until its
  next turn, or until you look at it in a new window. If it does not change
  when the window opens, leave the window and come back.
- In a kitty OS window that shows no workspace, the shell key opens a plain kitty
  tab, as `outside = "tab"` says. revier does not list it, and it ends with
  kitty.

## Split and close a panel

Under hc, a split that kitty opens itself is no part of the workspace: revier
does not list an agent you start in it. kitty's own close of a window ends no
program. To split and close as on kitty, add these lines to `kitty.conf`,
below the include of `revier.conf` and below your own maps of the same keys:

```
map --when-focus-on var:REVIER_VIEW_PANEL ctrl+shift+enter launch --type=background --copy-env sh -c 'revier shell new --split --panel "$1" || kitten @ launch --type=window --match "window_id:$1" --cwd=current' sh @active-kitty-window-id
map --when-focus-on var:REVIER_VIEW_PANEL ctrl+shift+w launch --type=background --copy-env sh -c 'revier panel close --panel "$1" || kitten @ close-window --match "id:$1"' sh @active-kitty-window-id
```

They hold only in a kitty window that shows an hc terminal. In every other
window your own map runs, or else kitty's.

- ctrl+shift+enter opens the project's shell beside the panel, in the panel's
  directory while that is in the project. The split is part of the tab:
  ctrl+shift+q closes it too, and a restore does not bring it back.
- ctrl+shift+w ends the program in the window, an agent too, and asks nothing.
  The rest of the tab stays.

## From another machine

hc's terminals can be shown on the desktop of another machine: see
[Work on another machine](../machines.md).

## Without a view

Set `view = ["none"]` under `[hosts]`, or run revier over ssh. revier opens,
lists, reads and types into the workspaces, and focuses nothing. To see one,
put a terminal on it:

```bash
revier open demo --attach
```

Detach with hc's key, `ctrl+\`. To see another terminal, run `hc attach` with
its name from `hc ls`.

## The core's environment

The core gives every program it starts the environment of the command that
started the core. Where systemd runs your session, revier starts the core as
a user service with your desktop session's environment, so a shell's own
settings, such as an activated virtualenv, do not reach your agents. To give
your agents a variable, set it before the core starts:

```bash
systemctl --user set-environment NAME=value
```

`hc server stop` stops the core and every program in it. A core you start
yourself with `hc server start` takes your shell's environment.

Without systemd, the core takes the environment of the revier command, with
the variables of the terminal, tmux and Claude Code session it ran in set
empty. A core that `hc server restart` restarted keeps its old environment;
run `hc server restart --fresh` from a terminal outside tmux to replace it.

## Limits

- An image an agent draws, such as with `kitten icat`, is gone after the
  window opens again, and `kitten icat` draws one only with
  `--use-window-size`.
- A program that writes a lot of output at once lags in its window.
- The TUI and `revier agent read --screen` show the screen without its
  colours and without the lines above it.
- `revier agent prompt` and `revier pause` cannot see text you typed in
  Claude Code and did not send: without colours it looks like a hint. Their
  text goes out together with yours.
- A close gives a program about a second to save before hc kills it.
- hc does not bring a program back after a reboot. Run
  `revier session restore` to open the workspaces again.
- Terminals on a machine hc added are not listed, and one that does not
  answer slows each listing by up to 3 s.
- A kitty panel shows its `title` only until its program sets one. Without a
  `title` it shows the first word of its command, such as `sh` for a wrapper
  or a link. When the program clears its title, as some do on exit, the panel
  shows `env`. A terminal you attach by hand shows no `title`.
- A terminal you attach to by hand in a kitty of your own is not the
  workspace's window: a press opens the workspace's own window beside it.
