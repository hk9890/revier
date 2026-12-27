# Troubleshooting

Start with `revier doctor`. Then find your problem below.

## revier doctor

```
revier doctor
```

It also warns when two project files name one checkout. A warning does not
change the exit status.

What a mistake stops is in [Mistakes](configuration.md#mistakes). When
every other command fails, `revier doctor` still prints the error, and
`revier assist` still starts. It hands the terminal to Claude Code, briefed to find and fix the
problem. See [Agents](agents.md#let-an-agent-configure-revier).

## No workspace opens

`revier doctor` says `no workspace opens` when it cannot use hc, with the
reason and the fix. The TUI still opens, and its footer says the same. See
[hc](integrations/hc.md#what-you-need).

When hc's core is away while its programs still run, as for a moment while hc
restarts or after its core crashed, revier opens nothing until it is back, and the
footer of the TUI says so. If it stays away, run `hc server start`.

## A key does nothing

```
revier setup status
```

This lists each desktop key revier wants, and who holds it.

| Status | What to do |
|---|---|
| `active` | revier holds the key. Read on. |
| `free`, `stale`, `inert` | `revier setup install` |
| `taken`, `builtin` | `revier setup install --force`, or give the target another key |

Under `ORPHANED` it lists the keys that no target has any more. They still run
revier until `revier setup install` removes them. It leaves a shortcut that you
made yourself: remove that one by its name in GNOME's keyboard settings. While a
part of the configuration does not load, it removes none and says which part.

Run `revier setup install --dry-run` first to see what changes. See
[integrations/gnome.md](integrations/gnome.md).

When the key is `active` and still does nothing:

- The focused window belongs to no project, so the key acts on the project
  of the workspace you were in last, else on the project revier took you to
  last. Give the project a [target](configuration.md#targets) whose `match`
  finds the window. `revier status` says which project revier finds.
- The project has no such target, or the target is `invalid`.
- In the TUI, a terminal that does not report key disambiguation (kitty does)
  sends Ctrl+Shift+X as Ctrl+X. The TUI then runs the target only if Ctrl+X
  has no other use there.

## A target says no host here

No host on this machine can open the target.

A window target needs GNOME with the Window Control extension and `wctl`. See
[integrations/gnome.md](integrations/gnome.md). `revier status` prints which
hosts revier uses.

## An agent shows no state

- Claude Code needs the version
  [integrations/claude-code.md](integrations/claude-code.md#what-you-need)
  names.
- Any other agent shows a state only in an agent panel, and only when it
  reports its state to the terminal: it needs a version and a terminal that
  [Agents](agents.md#what-revier-sees) names. Until it reports, it is
  `idle`. opencode before 2.1.0 reports none: see
  [integrations/opencode.md](integrations/opencode.md).

When revier cannot read a Claude Code agent, the agent shows `unknown` and
the log has the reason. The agent's pane names the key that opens it: alt+l.

## An agent is not listed

An agent other than Claude Code is listed only when it runs in an agent
panel. Start it in an agent tab, such as with `revier agent new`: see
[Agents](agents.md#what-revier-sees).

## Another machine does not answer

The machine list (alt+r) shows `does not answer`, `no revier` or `revier failed`,
and the pane says why and what to do. revier cannot type a password: set up key
authentication, and run `ssh <machine>` once to accept the host key of a machine
that is new to you. revier must be on the PATH of your login shell on the
machine. Check it:

```
ssh <machine> '$SHELL -lc "command -v revier"'
```

The list asks each machine over an ssh connection that stays open for ten
minutes. When it says `does not answer` after a VPN change or a suspend, and
`ssh <machine>` works, close that connection. The next visit to the list opens a
new one:

```sh
ssh -O exit -o ControlPath="$XDG_RUNTIME_DIR/revier/ssh-%C" <machine>
```

## The top-bar button does not show, or shows ?

```
revier setup status
```

Read the `panel button:` block.

- `the shell says the extension is out of date`: your GNOME Shell is not 45
  to 50.
- `the shell says the extension is error`: the shell refused it.
  `journalctl --user -b | grep revier` shows why.
- `switch off every extension of yours`: switch extensions on in the
  Extensions app, then run `revier setup install`.

The button shows `?` when its `revier summary` fails, or prints an `error`
field. Run it as the button does:

```
sh -lc 'revier summary --json'
```

A greyed status is a run of your `panel` status that failed. The
[log](#the-log) has the reason.

## The popup does not open

A desktop key or the top-bar button shows no error. Run `revier popup` in a
terminal: the message names what is missing, kitty or the GNOME Window
Control extension.

## The log

Every revier process writes to one log file per day, one JSON line per
record. The log is in `logs/` in the state directory
([Environment variables](cli.md#environment-variables)). revier removes files
older than 14 days.

In the TUI, press alt+l, or click the error in the footer, to list the
warnings and errors of the log, newest first; see
[Screens](tui.md#screens). With jq:

```bash
L=${REVIER_STATE_HOME:-${XDG_STATE_HOME:-$HOME/.local/state}/revier}/logs/revier-$(date +%F).log
jq -c 'select(.level != "INFO")' "$L"     # everything that went wrong
```

Use `pid` to tell the processes apart. A project of another machine logs there. To
see what revier did in each project, run `revier events --days 3`.
