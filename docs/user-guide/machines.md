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

## Open a project there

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

A window whose connection is lost stays open and says so. The program runs on.
The window connects again by itself: at once, then less often, at most every
30 seconds. Enter tries now, and so does the next command that reaches the
machine.

- For about ten seconds, a window cannot know that the network is gone. What
  you type then arrives when it returns within that time, and is lost if not.
- After that, what you type in the window is dropped.
- When the machine refuses your key, or its host key changed, the window waits
  for Enter.

## Limits

- The `place` of a target, and targets that are windows of the desktop, such as
  a graphical editor, do nothing for another machine.
- `revier popup` runs only on the desktop you sit at.
