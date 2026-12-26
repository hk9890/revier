# Agents

An agent is a panel in a workspace that runs a coding agent, such as Claude
Code.

## What revier sees

revier shows each agent in one of six [states](concepts.md#agents):
`blocked`, `error`, `done`, `working`, `idle` or `unknown`.

- Claude Code is an agent in every panel, also in a shell tab where you start
  it by hand. revier reads its state, its conversation and its last answer;
  see [Claude Code](integrations/claude-code.md). Outside an agent panel,
  only the records Claude Code sends give its state: a record that another
  program sent in that panel does not.
- Any other program is an agent only in an agent panel: a panel with
  [`kind = "agent"`](configuration.md#panels), or the tab that
  `revier agent new` or an agent's [`key`](configuration.md#named-agents)
  opens.
- An agent other than Claude Code that you start by hand in a shell tab is
  not listed, and no count or shutdown plan includes it. To see it, start it
  in an agent tab, such as `revier agent new dtop -p shop`.

An agent other than Claude Code gets its state from the records it sends to
the terminal with OSC 7501. Claude
Code gets its state from them too, when it sends them. Each agent that sends
them works with no setting. These agents send them:

| Agent | Reports from version |
|---|---|
| Claude Code | 2.1.295 |
| Codex | 0.163.0 |
| opencode | 2.1.0 |
| Qwen Code | 0.26.9 |
| Crush | 0.98.0 |
| Pi | 1.1.0 |
| Kimi Code | 2.4.0 |
| Goose | 1.56.0 |
| MiniMax Code | 0.7.2 |

Inside tmux, most agents send no record.

- A record in a state word that OSC 7501 does not have counts as no record.
- When the panel holds several records, a `blocked` one gives the state.
  Else the program's main record gives it, so a part of the work that
  finished or failed does not hide a program that works. With no main
  record, the most urgent one gives it.
- The agent's name is the program its panel runs, not the app its record
  names. What it does is the record's message, else its title.
- kitty drops a `done` or an `error` record when the window that shows the
  agent gets the focus, and the agent is `idle` again. A record that arrives
  while you look at that window stays until the window loses the focus and
  gets it again. This needs kitty 0.50 or later: see
  [hc](integrations/hc.md#how-it-works).
- A program that sends records in a panel with no agent, such as terraform
  in a shell tab, is no agent: it shows as a program
  ([Agents](concepts.md#agents)).

## Drive an agent from a script

A script, or an agent that directs other agents, uses `revier agent`. These
commands do not raise a window or move the keyboard:

```bash
revier agent prompt shop 'run the tests and say what failed'
revier agent wait shop --until stopped --timeout 600
revier agent read shop                         # the agent's last answer
revier agent read shop --screen --lines 40     # what its panel shows
revier agent send-keys shop esc                # interrupt, or answer a dialog
```

To wait for the first of several agents, name them all:

```bash
revier agent wait shop docs:home:11 --until stopped --timeout 600   # prints: docs:home:11 done
```

To see which agents need you and what for, read the `message` of each:

```bash
revier list --agents --json | jq -r '.[] | [.address, .status, .message] | @tsv'
```

`message` is the one line the agent reported with its state: its result, what
it waits for, or the step it is on. An `idle` agent keeps the line of a result
you looked at, so a question in it can still be open. After `/clear`, or after
another agent ran in the same panel, the line can be of the conversation
before. It is empty when the agent sent no line with its state.

Each command takes the agent's address: `<project>:<target>:<panel>`,
for example `shop:home:7`. The agent list shows it in the pane, `revier list
--agents` prints it for each agent, and `agent new --no-focus` prints it. A
panel of a tab target has the tab's target in its address, also when the tab
sits inside the home: `shop:agent:8`, never `shop:home:8`. Two
short forms name the one agent there is: `shop`, the project's only agent, and
`shop:agent`, the only agent in the target `agent`. Beside
named agents, both name the default agent, the one that runs no named agent.

- `prompt` types one line and submits it. It refuses an agent that is
  `blocked` or `unknown`, because the Enter would answer a dialog. Use
  `send-keys` for those. When the agent is still at rest (`idle`, `done` or
  `error`) after the text arrived, and said nothing new, it warns and
  exits [`7`](cli.md#exit-codes), so a `prompt && wait` chain stops there.
  When the agent exits instead, it says so and exits `1`. Text you typed in the
  agent and did not send goes out together with the prompt.
- `wait --until` takes a state, `idle`, `working`, `done`, `error` or
  `blocked`, or `stopped`: `idle`, `done`, `error` or `blocked`, the turn
  stopped and the agent did not exit. `unknown` does not end it. An agent
  that reports its state ends a turn in `done`, not `idle`, until you look
  at its window, so wait for `stopped` to wait for the end of a turn. Claude Code
  reports `working` while a background task its turn started still runs, so
  `stopped` waits for that task to end too: give such a wait a `--timeout`,
  and read the screen when it runs out. A `--timeout` that
  runs out has its own [exit code](cli.md#exit-codes), so a script can tell a
  timeout from a failure. On a panel address that is not an agent's yet, such
  as the one `agent new --no-focus` prints, `wait` first waits for an agent to
  start in the panel, within the same `--timeout`, so you can run it at once.
  Without `--timeout`, a panel that stays a shell holds the wait for good. When
  the panel's program ended, `wait` fails at once.
  With `--json`, `wait` also prints the id of the conversation the agent
  holds, such as `{"status": "idle", "session": "..."}`. It is the id when
  the wait ends: Claude Code starts another conversation on `/clear`. A
  harness that does not name its conversation leaves it empty.
- `wait` with several agents ends on the first that reaches the state, and
  prints its address, as you gave it, before the state. When several match at
  once, that is the first in your order, so leave out an agent that is
  already at rest. An agent that ends or whose tab closes during the wait
  gives `gone` in place of a state, and `wait` exits `0`. An agent whose
  program had ended before gives `gone` at once, when you give its whole
  address, such as `shop:agent:8`. An address that names no
  listed panel fails the whole `wait`. `--json` adds the `address`.
- While hc does not answer, as when an update restarts it, a `wait` that runs
  already goes on until its `--timeout`, and without `--timeout` it fails after
  10 seconds of that. A `wait` that starts while hc is away fails.
- `read` needs a harness whose conversation revier can read, which today is
  Claude Code. `--screen` works for every harness. For an agent that
  ended, give the whole address, `shop:agent:8`: it prints what the agent left
  while its panel is open.
- `send-keys` types keys whatever the agent does, so read the screen first.
  `revier agent --help` lists the key names.
- `revier agent focus shop` brings the agent to the front. Unlike the
  commands above, it moves the keyboard.

For a project on another machine, put `--on <machine>` in front, as in
`revier --on workstation agent wait shop`
([Work on another machine](machines.md)).

## Let one agent lead others

An agent in any project can start agents in your other projects, give them
their tasks and read their answers. Tell it to use revier, name the projects,
and say what each agent does:

```text
Use revier. Start an agent in shop, docs and api, and let each one update the
linter and open a pull request. Tell me when one needs me, and close the agents
that are done.
```

The agents run in tabs of their own, and nothing takes your focus. You find them
in the agent list, and you can type to each one. When an agent asks something,
you answer it: the agent that leads tells you which one it is. It closes only
agents that it started. It learns the commands from `revier guide`.

## Open more agent and shell tabs

`revier agent new` adds a tab to an open workspace, with the project's agent
panel and its first shell panel. It goes to the new tab, unless you give
`--no-focus`. With `--no-focus` the keyboard stays where it is, but the
workspace's window, when it does not have the focus, shows the new tab:
kitty cannot switch a tab back without taking the focus. `revier shell new`
adds a tab with the shell alone.

```bash
revier agent new -p shop                       # in the workspace of shop
revier agent new dtop -p shop                  # the named agent dtop
revier agent new -p shop --dir ~/dev/shop-wt   # start the agent in a worktree
revier agent new -p shop --no-focus            # stay here; print the address, e.g. shop:home:7
revier shell new -p shop
```

Without a name, the tab runs the project's default agent: the first agent
panel of its layout. With a name, the tab's agent panel runs that
[named agent](configuration.md#named-agents), and the tab keeps the shell.

Without `-p` or `--panel`, the project is the one `--dir` is in, or without
`--dir` the one the current directory is in. A directory in no project is an
error. The workspace must be open already, unless you give `--no-focus`. With
`--panel`, a window that is no project's workspace gets a plain shell tab beside it, nothing if you set
[`outside`](configuration.md#terminal) to `none`, or with `agent` a tab of
the agent. To bind these commands to a
kitty key, see [kitty](integrations/kitty.md).

### Start an agent in a project that is not open

With `--no-focus`, a script or an agent can start an agent in any project whose
directory is on this machine or whose file has a
[`git_url`](configuration.md#project-file):

```bash
revier agent new -p shop --no-focus   # prints the address, and that shop:home was not open
```

The workspace starts with no window, and nothing takes the focus. The new agent
is in a tab of its own, beside the tabs and the agent the workspace always opens
with. Your next press on the project, or `revier open shop`, opens the window.
`revier shutdown shop` ends it, as any open project.

A missing directory is cloned first. That can take minutes, so run the command in
the background from a script. For a repository that needs a password, set up a
credential helper or an ssh agent. A clone that fails late can leave a part of
the checkout. Nothing starts there: remove the directory, then run the command
again.

## End an agent

To end an agent, close it by its address:

```bash
revier agent close shop:home:7          # prints: closed the tab
```

`revier agent close` returns once the agent is gone. An agent in a tab that
`agent new` opened closes with its whole tab, the shell beside it included.
An agent in a tab the workspace declares, in its `tabs` or by a target with
`inside`, closes as its panel alone, and the shell there stays. The command prints
which of the two it did. It refuses while an agent in what it closes, any
agent of that tab, is `working`, `blocked` or `unknown`, unless you give
`--force`. It saves no session.

## Resume an agent

`revier session restore` and `revier agent new --resume <id>` start an agent on
a conversation. revier adds the harness's resume flag, for Claude Code
`--resume <id>`, to the end of the agent panel's `command`. Today only Claude
Code can resume.

For a `command` that wraps the agent in a shell, see
[Panels](configuration.md#panels):

```toml
# Right: the resume flag reaches my-agent as "$@".
command = ["sh", "-lc", "exec my-agent \"$@\"", "sh"]

# Wrong: the resume flag goes to sh.
command = ["sh", "-lc", "my-agent"]
```

`revier agent new --resume` never starts a fresh agent in place of a
conversation on this machine that it cannot resume; `revier agent new --help`
says when it refuses.

A restored agent resumes its conversation unless one of these holds, checked
in this order:

- **The directory the agent worked in is gone.** It starts fresh in the
  project, whatever became of its conversation.
- **It cannot resume there.** It starts fresh when it ran in a tab that runs
  a `launch` or that its outer target does not list in `tabs`, or when the
  panel it starts in now runs another harness.
- **Claude Code no longer has the conversation.** It starts fresh in its
  directory: an agent that never got a prompt has none, and Claude Code
  deletes old ones after `cleanupPeriodDays`, 30 days by default.

A save by hand, at shutdown or at a project close notes an agent on this
machine that never got a prompt. Its restore starts it fresh and does not say
that its conversation is gone, or resumes it when it got its first prompt
after the save. A `last seen` save carries no such note.

Which agent a restore starts, and where:

- The first agents fill the target's agent panels, in order, and each runs
  that panel's command.
- A [named agent](configuration.md#named-agents) comes back as that agent.
  When its project no longer declares it, the restore skips it and says so.
- An agent past the panels with no name, such as Claude Code you started in
  a shell panel, comes back in a tab of its own as the agent that runs that
  program: the default agent, or else a named agent. When no agent of the
  project runs it, the restore skips it and says so.
- When revier cannot read the program in an agent's `command`, as with a
  `zsh -ilc` wrapper, the named agent whose name is the program runs it.
  When the default agent is such a wrapper, only that named agent takes its
  place, and otherwise the default agent comes back.

## Let an agent configure revier

`revier assist` hands this terminal to Claude Code, briefed to change revier's
configuration and to find out why revier does not do what you expect. Say what
you want. Leave with `/exit`.

```bash
revier assist             # start, or continue the last assist conversation
revier assist -p shop     # say which project "this project" is
```

The agent can read and write the configuration directory and runs `revier doctor` after
each edit. It starts even when your configuration does not load, and gets the
errors first. `/clear` in Claude Code starts a new conversation.

- `revier assist --print-brief` prints what the agent is told.
- `revier assist --reference` prints the configuration reference:
  [Configuration](configuration.md) and
  [Status commands](extending/status.md).

`revier assist` needs `claude` on your `PATH`.

In the TUI, alt+a raises `revier-config-assistant`, a project revier builds
in: the same agent, in a workspace of its own beside the TUI. Its row has a
cog where other rows have a folder. It shows in the agent list, and a saved
session restores it. It is not told which project the cursor is on: name it.
What the TUI reads again after its edits is in [Files](configuration.md#files).
Where no workspace opens, as with no hc on this machine, alt+a hands the
terminal over, as `revier assist` does.
