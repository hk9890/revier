# Work on another machine

Your agents run on your workstation, and you sit at your laptop. `revier --on`
uses the revier of the workstation: its projects, its agents, its sessions.
Only the windows are on your laptop. To close one, to lose the network or to
shut the laptop ends no agent.

## What you need

- On both machines: revier, of a version that speaks to the other one.
- On the other machine: [hc](integrations/hc.md), and
  `loginctl enable-linger`, so that its programs go on when you log out.
- On this machine: kitty.
- An ssh key: `ssh <machine>` must work without a question. revier cannot type
  a password.
- On the other machine: revier on the `PATH` of your **login** shell. revier
  runs each command through `$SHELL -l`, so a `PATH` that only your
  interactive shell sets is not enough.

revier checks all of it first, and names what is missing. When it does not
connect, see [Another machine does not
answer](troubleshooting.md#another-machine-does-not-answer).

## Add the machine

The machine list shows the machines you added, not every host in
`~/.ssh/config`. To add one, press **alt+r**, then **alt+n** (`new` on the
screen's bar). Pick a host of your `~/.ssh/config`, and press Enter. revier
writes it to `config.toml` at once ([Machines](configuration.md#machines)).

Each row says what the machine answered when the screen opened:

| Row | Means |
|---|---|
| `checking…` | No answer yet. The other rows do not wait for it. |
| `revier 0.21.0` | The machine answers and runs that version of revier. In the warning colour, it is not this machine's version, and the pane names this machine's: the two may not work together. |
| `no revier` | The machine answers, but revier is not on the `PATH` of its login shell. |
| `does not answer` | ssh failed. The pane says why. |
| `revier failed` | The machine answers, but its revier could not be shown here. The pane says why. |
| `this machine` | The one you sit at. Enter comes back to it. |

In a terminal too narrow for the pane, the reason or the other version stands
under the rows.

To take a machine off the list, press **alt+d** (`remove`) on its row.

## Switch in the TUI

**alt+r** lists your machines, and Enter shows one in place of this one. While
revier connects, Esc goes back to the list. The TUI is then that machine's: its
name is at the top left of every screen, and every key does what it does there.
To come back, press alt+r and Enter again, or ctrl+c. In a terminal, Esc with no
query comes back too. The footer says `back`, and names your machine with ctrl+c.
Esc on the list goes back to the machine you came from, or to your own once the
machine you were on was lost or its revier failed.

The popup stays on the machine you chose. Esc hides it, and the next press
shows the same machine again. When the machine does not answer, the list says
why, and the next press tries it again first.

Theme and keys are those of the other machine's configuration.
The key that opens the popup stays the one of your own desktop.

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

Started so, the TUI of workstation quits with Esc or ctrl+c, back to your shell.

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
