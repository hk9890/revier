# kitty

kitty shows your workspaces, and [hc](hc.md) runs the programs in them. revier
opens each workspace as a kitty OS window, with a kitty tab for each of its tabs
and a kitty window for each panel. The popup is also a kitty window.

- revier opens your workspaces in a kitty of its own, never in one you
  started. Where systemd runs your session it is the user service
  `revier-kitty`.
- An OS window you open yourself in revier's kitty is no workspace. To work
  beside a workspace, add a tab to it with a kitty key.
- To make revier's kitty read a changed `kitty.conf`, or to use an updated
  kitty, stop it; the next workspace you open starts it again:

```bash
systemctl --user stop revier-kitty
```

This closes the windows of every workspace. Your programs go on in hc.

## What you need

- kitty 0.42 or later, with `kitten` on your PATH or beside the `kitty` binary.
- `XDG_RUNTIME_DIR` set. A desktop login sets it.
- To raise a kitty window under Wayland, and for the popup: GNOME with `wctl`.
  See [GNOME](gnome.md).

## Set it up

Run `revier open demo`. The workspace opens in revier's kitty, which revier
starts when it is not running.

To use the keys below in a kitty you start yourself too, let revier reach it.
Add to `~/.config/kitty/kitty.conf`, then restart kitty:

```
allow_remote_control socket-only
listen_on unix:${XDG_RUNTIME_DIR}/kitty
```

## Add tabs from a kitty key

kitty keys add a tab to the workspace you are in: ctrl+shift+z an agent tab,
ctrl+shift+t a shell tab, and the `key` of each named agent a tab of that
agent. In a workspace, ctrl+shift+q closes a tab and ends its programs
([hc](hc.md#how-it-works)). [`[terminal]`](../configuration.md#terminal)
sets them. To write them into kitty's configuration:

```bash
revier setup install --dry-run   # see what would change
revier setup install
```

This writes `revier.conf` in kitty's configuration directory and adds
`include revier.conf` at the top of `kitty.conf`. kitty reads the change by
itself. If `kitty.conf` did not exist, restart kitty. Run `revier setup
install` again after you change a terminal key in `config.toml`. `revier setup
status` shows each key, and `revier setup uninstall` removes both again. If
nothing else is left in `kitty.conf`, uninstall removes the file too, or
leaves it empty when `kitty.conf` itself is a link. When `revier.conf` is a
link, uninstall removes the link and keeps the file it points at. A later
`revier setup install` writes a plain `revier.conf` where the link was, so
link a `revier.conf` you keep in a dotfiles repository again, for example
with `stow --restow`.

- revier writes through links, so a `kitty.conf` in a dotfiles repository
  stays a link.
- A map of your own below the include wins: for example a
  `map --when-focus-on var:in_tmux ctrl+shift+t ...` for windows that run
  tmux, or an old map of yours that runs `revier agent new` or `revier shell
  new`: delete that one. `revier setup status` names each such map by its
  line. On Print or a media key, write your map with kitty's name of the key,
  such as `print_screen`: kitty does not run one by the name `Print` where
  revier has the key.
- Which terminal keys revier refuses or leaves out is in
  [`[terminal]`](../configuration.md#terminal).
- A shell tab starts in the directory of the window you pressed the key in,
  when that directory is in the project of the workspace. Outside it, for
  example in a git worktree beside the project's directory, the tab starts in
  the project. An agent tab starts in the project, so from a worktree the
  agent can still enter any worktree.
- In a window that is no project's workspace, `outside` in
  [`[terminal]`](../configuration.md#terminal) sets what a key that opens a
  tab does. When revier itself fails, for example on an agent whose command
  uses a template, kitty's own new tab opens. The same section says what
  ctrl+shift+q does there.

## Tell an agent's window from its shell

revier gives the kitty window of each agent panel the user variable
`revier_kind=agent`. A kitty watcher
or a custom tab bar of yours can read it, for example to name a tab after its
agent while you work in the shell beside it:

```python
if window.user_vars.get("revier_kind") == "agent":
    ...
```

A variable your agent's program sets itself, with a `SetUserVar`
escape when it starts, does not reach kitty: hc starts the program before
kitty shows it, and does not send the variable again.

## What does not work

- revier sees no agent in a kitty window you opened yourself, also when you
  attached it. Start the agent in a workspace.
