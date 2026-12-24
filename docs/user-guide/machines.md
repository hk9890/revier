# Work on another machine

Your agents run on your workstation, and you sit at your laptop. `revier --on`
uses the revier of the workstation: its projects, its agents, its sessions.
Only the windows are on your laptop. To close one, to lose the network or to
shut the laptop ends no agent.

To put single projects of another machine into your own list, use
[links](links.md).

## What you need

- On both machines: revier, of a version that speaks to the other one.
- On the other machine: [hc](integrations/hc.md) as the runtime, and
  `loginctl enable-linger`, so that its programs go on when you log out.
- On this machine: kitty.
- An ssh key: `ssh <machine>` must work without a question.

revier checks all of it first, and names what is missing.

## Switch in the TUI

Add the machine once ([Add the machine](links.md#add-the-machine)). Then
**alt+r** lists your machines, and Enter shows one in place of this one. The TUI is now that machine's: its name is at the top left, and every key does
what it does there. Press alt+r and Enter again to come back.

The popup stays on the machine you chose. Esc hides it, and the next press
shows the same machine again. When the machine does not answer, the list says
why, and the next press tries it again first.

Theme, keys and actions are those of the other machine's configuration.

## Keys in a window of another machine

A key acts where the window belongs. In `workstation: demo`, revier's terminal
keys open and close tabs, agents and splits on the workstation, and a target key
is a target of that project:

- An editor can be another one than at the project's own machine, such as nvim
  in place of a graphical one. See
  [From another machine](configuration.md#from-another-machine).
- A [command target](configuration.md#command-targets), such as the one that
  shows the project's page in your browser, runs on the desktop you sit at.

A key that cannot reach the machine says so over the window. It never acts on a
project of this machine. Keys reach only machines on your list (alt+r).

## Open a project from a shell

```bash
revier --on workstation list          # the projects of workstation
revier --on workstation open demo     # its windows open here
revier --on workstation               # the TUI of workstation
```

After `--on <machine>` comes any command, as you would type it there. The title
of each window begins with the machine's name: `workstation: demo`.

Both machines can show one project at the same time. They show the same
terminals, and the one you type in sets the size.

## When the network goes

A window whose connection is lost stays open, and the program runs on. The
window connects again by itself: at once, then less often, at most every 30
seconds. Enter tries now, and so does the next command that reaches the machine.

For about ten seconds, a window cannot know that the network is gone. What you
type then arrives when it returns within that time, and is lost if not.

## Limits

- The `place` of a target does nothing for another machine.
- A target with only a graphical window needs a remote part to show here.
- `revier popup` runs only on the desktop you sit at.
