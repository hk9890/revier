# Agent probes

A probe tells revier the state of a coding agent that revier does not know.
revier knows Claude Code and opencode. For another agent, write a small
program: it reads one panel as JSON on stdin and prints one state as JSON.
On this machine, a probe reads the runtime's panels. For a link,
declare and install the probe on the host. There it reads the process that
`revier agent exec` started for the link's agent panel. That panel has no
`title`, `tab` or `dir`, so use `pid` or `command`.

## Declare a probe

Only in `config.toml`; in a project file revier ignores it. Restart the TUI
after you add one ([Files](../configuration.md#files)), and run
`revier doctor`: a `[[probe]]` without `name` or `exec` is not run, and
`revier doctor` names it.

```toml
[[probe]]
name = "aider"
exec = "~/bin/aider-probe"
```

| Key | Default | Meaning |
|---|---|---|
| `name` | required | The agent's name, and the program the probe claims. |
| `exec` | required | The program revier runs, with no arguments. A bare name is looked up on `PATH`; `~/` is your home; another relative path is read against your home. |

A probe named `aider` reads the panels whose program is `aider` (with any
directory), or `node`, `bun`, `deno` or `python…` with `aider` as the first
argument that is not a flag. The Claude Code probe goes first, then yours in
file order, then the others. With
[`[agent_state] source`](../configuration.md#agent_state) set to
`program-status`, an OSC 7501 record of an agent in the panel gives the
`status`, and your probe the rest.

## Input and output

```json
{"id":"3","kind":"tool","title":"aider: refactoring the store","vars":{"revier_target":"agent"},"pid":41221,"command":["aider"],"tab":"2"}
```

| Field | Always there | Meaning |
|---|---|---|
| `id` | yes | The panel: a kitty window id, or an hc address. |
| `kind` | yes | `shell` when the command is a shell, else `tool`. |
| `title` | yes; empty for a link's panel | The panel's title. Many agents write their state there. |
| `vars` | no | The panel's variables. |
| `pid`, `command` | no | The panel's foreground process. |
| `tab` | no | The panel's tab. |
| `dir` | no | The panel's working directory. |
| `program_status` | no | The records the panel's programs reported with OSC 7501. |

`program_status` is there when a program in the panel reported its state with
OSC 7501, under hc and under kitty 0.50 or later. Each record has:

| Field | Always there | Meaning |
|---|---|---|
| `id` | yes | The record's path; `""` is the program's main record. |
| `state` | yes | The program's word: `idle`, `working`, `done`, `blocked` or `error`. |
| `kind` | no | What a `blocked` program waits for: `permission`, `question` or `auth`. |
| `progress` | no | How much of the work is done, 0 to 100. |
| `app` | no | The program that sent it, such as `codex`. |
| `title`, `msg` | no | The program's text. |

Any program can send a record, and one program can keep several, so pick the
records by `app`. This prints dtop's state, a `blocked` record before its
main record and the main record before the others, or an empty line:

```sh
jq -r '.program_status // [] | map(select(.app == "dtop"))
  | (map(select(.state == "blocked")) + map(select(.id == "")) + .)[0].state // ""'
```

Print one JSON object and exit 0 within 500 ms:

| Field | Required | Meaning |
|---|---|---|
| `status` | yes | `blocked` (waits for you), `error` (failed and stopped), `done` (finished, not seen yet), `working`, `idle` (waits for a prompt), `unknown`. A probe written for an older revier may print `attention` for `blocked` and `running` for `working`. |
| `harness` | no | The agent's name. Default: the probe's `name`. |
| `activity` | no | One line about the work, shown on the agent's row. |
| `dir` | no | The agent's directory when it is not the project's, for example a worktree. |
| `session` | no | The conversation id. `revier events` records the agent by it. |
| `name` | no | What the harness calls the agent; it need not be unique. The agent list's pane shows it. |
| `mention` | no | The name as a prompt of another agent of the harness writes it to send this one a message, such as `@"release notes"`. The agent list's pane shows it in place of `name`, with a copy button. |

A non-zero exit, bad JSON, an unknown `status` or a run over 500 ms makes the
panel `unknown`; the log has the reason and the probe's stderr. revier runs
the probe for each panel on each refresh, so keep it fast. What a probed agent
cannot do, such as resume, is in [Agents](../agents.md).

## Example

```sh
#!/bin/sh
# ~/bin/aider-probe
title=$(jq -r '.title // ""')

case "$title" in
  *'?')      status=blocked ;;
  *working*) status=working ;;
  *)         status=idle ;;
esac

jq -cn --arg status "$status" --arg activity "$title" \
  '{harness: "aider", status: $status, activity: $activity}'
```

Test it by hand:

```
$ chmod +x ~/bin/aider-probe
$ echo '{"id":"3","kind":"tool","title":"apply this edit?"}' | ~/bin/aider-probe
{"harness":"aider","status":"blocked","activity":"apply this edit?"}
```
