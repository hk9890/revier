# Projects

A project is one TOML file in `projects/` in the configuration directory
([Files](configuration.md#files)). The file name is the project's name:
`projects/shop.toml` is the project `shop`.

## Make a project

Go to the project's directory and run `revier new`:

```bash
cd ~/dev/shop
revier new    # the project is called shop; or: revier new storefront
```

`revier new` prints the file it wrote. It refuses a directory that is already
a project.

`revier open shop`, with a name revier does not know, makes the project for
the current directory and opens it. If the open then fails, the project file
stays and the error names it: fix the cause and run the command again, or
delete the file. In the TUI, alt+n takes a path, a name or
a git URL. In a git checkout, the file records `origin` as `git_url`, and
`revier open` clones the directory from it when it is missing.

The file gives you a workspace with an agent tab:

```toml
path = "~/dev/shop"
git_url = "git@github.com:example/shop.git"

[[target]]
name = "home"            # the workspace that toggle-back returns to
home = true
  [target.runtime]
  name = "session:{{.Name}}"              # {{.Name}}: the project's name
  match = { title = "^session:{{.Name}}$" } # ^ and $: the whole title
  tabs = ["agent"]                        # tabs that open with home

[[target]]
name = "agent"           # the agent beside a shell
  [target.runtime]
  inside = "home"        # this target is a tab of home
    [[target.runtime.panels]]
    kind = "agent"       # the panel revier reads the agent state of
    title = "claude"
    command = ["claude"]
    [[target.runtime.panels]]
    kind = "shell"
    title = "shell"
```

When `config.toml` has no shared target, the file also gets an `editor`
target that opens IntelliJ IDEA. Change its `launch` and `match` to your
editor, or put your editor in `config.toml`, as below. Reach a target with
`revier go editor` or from the TUI. After each edit, run `revier doctor`: it
names what did not load and how to fix it. Every field is in
[Configuration](configuration.md#project-file), and the `{{...}}` values are
in [Templates](configuration.md#templates).

To rename a project, close it, then run `revier rename <old> <new>`, or use the
project screen in the TUI (alt+e). revier moves the file and changes the name
in every saved session. Do not move the file by hand: the saved sessions keep
the old name, and an open window of the project is no longer found.

## Share targets

A target that most projects have, such as an editor, goes once into
`config.toml`, in the same form as in a project file. Every project then has
it. Give its key there too. How a project changes a shared target is in
[Shared targets](configuration.md#shared-targets).

## Tag projects

Tags are your own `key=value` marks on a project, such as which projects are
work and which are private. To tag the project of the current directory:

```bash
revier tag type=work lang=go         # set two tags
revier tag --remove lang             # remove one
revier tag                           # print the project's tags
revier tag -p shop type=work         # tag another project
revier tag --match dynatrace type=work   # every project the word finds
```

`revier tag` writes the `[tags]` table of the project file and keeps the rest
of the file as it is. The project screen (alt+e) edits the tags too: Enter on
a tag changes its value, alt+d removes it, and the last row adds one typed as
`key=value`. `--match` finds a project by its name, directory or
repository, not by its agents. You can also write the table by hand:

```toml
# ~/.config/revier/projects/shop.toml
[tags]
type = "work"
lang = "go"
```

### Describe your tags

Write down what each tag means, so that you and an agent tag the next project
the same way:

```bash
revier tag --describe lang "The main language of the code, in lower case."
revier tag --describe visibility=public "Anyone can read the repository."
revier tag --describe lang ""        # remove the description
revier tags doc                      # print tags.md
```

The descriptions are in `tags.md` beside `config.toml`, with a text of your
own about the tags:

```markdown
---
lang:
  description: The main language of the code, in lower case.
visibility:
  description: Who can read the repository.
  values:
    public: Anyone can read the repository.
---

Every project has `type` and `visibility`.
```

To write the whole file at once, pipe it to `revier tags doc --write`. The
format, and the commands that read it, are in
[`tags.md`](configuration.md#tagsmd).

### Select by tags

```bash
revier tags                          # every tag in use or described, and its projects
revier list -t type=private          # the private projects
revier each -t lang=go -- go mod tidy
revier list --filter 'type=work and (lang=go or lang=rust) and not kind=poc'
```

More than one `-t` selects the projects that carry every tag given, and `-t`
joins a `--filter` with `and`. A value must match whole and in the same case.
The language is in [Filter expressions](configuration.md#filter-expressions).
A filtered listing names its filter on stderr; see
[Output](cli.md#output). When the filter selects no project, `revier list`
and `revier each` fail.

To filter the TUI from its start, set a default filter. Save it from the
[TUI's filter screen](tui.md#filter-by-tags), or write it in `config.toml`:

```toml
[filter]
default = "type=work and not kind=poc"
```

How the commands use it is in [`[filter]`](configuration.md#filter).

The TUI shows the tags in the project's pane; click the row to see every tag
and its description when they do not fit on one line. The fields are in
[Project file](configuration.md#project-file).

## Run one command in every project

Pull every repository before you start the day:

```bash
revier each -- git pull --ff-only
```

Projects run one at a time, with no input. Each project prints one line:
`ok`, `failed`, or why it was skipped. The output of each project goes to a
log, not to the terminal: `revier each log` shows it, with each run's
command quoted so that you can paste it after `revier each`. `revier each --help`
has the filters.

To run the command only where a shell test passes, give `--test`. It runs in
each directory, and the command runs only where it exits 0:

```bash
revier each --test 'test -f go.mod' -- go mod tidy
```

## Save and restore sessions

A session is the set of open projects and which of their terminal targets are
open: each workspace, its tabs, and its agents. Save one before a restart, and
restore it after:

```bash
revier session save --name work   # the name is optional
revier session list
revier session restore            # the newest session that holds every open project
revier session restore work --dry-run   # or -n: print what it would open, open nothing
```

A shutdown, and closing a whole project in the TUI, save a session for you.
`revier session list` and the TUI sessions screen show why each session was
saved.

`revier session restore` with no argument opens the newest session that
holds every open project: one saved by hand, by a full shutdown, or as
`last seen`. A `project closed` session holds only what was open before that
one close, so a plain restore skips it; restore it by id. The last line of
`revier session list` names the session a plain restore opens:

```
revier session restore opens 2026-10-16T23-54-55
```

When a plain restore first saves what revier last saw, as the next paragraph
says, that last line says so instead, with the time revier last saw it.

While the TUI runs, or the popup shows, it keeps what it last saw open. When
revier ended without a shutdown, for example because the terminal was
killed, and something it saw is not open now, the next start saves that as a
`last seen` session and offers it; see
[After an end without a shutdown](tui.md#after-an-end-without-a-shutdown).
A plain `revier session restore` does the same, and with `--dry-run` it
shows that session and saves nothing. A dry run of any other restore names
the session it opens first. A session saved after what the TUI
last saw wins, and nothing is offered.

A restore ends on the project you were in at the save: the project of the
focused window. When that window belongs to no project the session holds, it
ends on the project revier acted on last. A `last seen` session always ends
on the project revier acted on last.

A session records names, not windows. A restore reads the project files as
they are now, leaves open targets as they are, and steps over a project or
target that is gone. The restore says how many agents it skipped, and why.
A project that runs already keeps its agents, also when an agent
[started it with no window](agents.md#start-an-agent-in-a-project-that-is-not-open)
after your shutdown. The plan you confirm in the TUI, and
`revier session restore`, then name each saved conversation that is not
resumed. After the restore, the footer of the TUI names the project, and the
[popup's curtain](tui.md#the-popup) the conversation too. Where the restore
cannot read the conversation of every agent there, it says that an agent may
hold the saved one: look at those agents first. To continue one, run
`revier agent new -p shop --resume <conversation>`, with `--dir` when it worked
in another directory than the project's.
A window, such as an editor, is not saved and not reopened: the application
keeps its own windows, and the target's key raises the window or launches the
application.
When an agent resumes, when it starts fresh, and which agent comes back in
which tab is in [Resume an agent](agents.md#resume-an-agent). In the TUI,
alt+s opens the sessions screen.

## Pause agents

To let a working agent finish its step and stop, for example before a
shutdown, pause it:

```bash
revier pause                       # every agent on this machine
revier pause shop                  # the agents of shop
revier pause shop:agent:8          # one agent, by its address
revier pause shop --dry-run        # or -n: print what it would ask, type nothing
```

A pause types one message into each working agent of its scope: finish the
step you are on, leave your work so you can continue it later, then stop and
wait. Nothing is interrupted. revier keeps nothing of the pause: to go on,
restart the agent or prompt it yourself.

`revier pause` prints a row for each agent, with what it does to it:

- `running`: the agent works, and gets the message.
- `paused`: the agent does not work now, so there is nothing to ask.
- `skip`: the agent gets no message, and the row says why. An agent that
  waits for you, or whose state cannot be read, is skipped: answer it, or
  stop it yourself. So is an agent whose harness is not known to read a
  message while it works: stop it yourself. An agent that stopped working
  since revier last looked is skipped too, and is no failure.

Text you typed in a working agent and did not send goes out together with the
message. Send or delete it before you pause the agent.

In the TUI, alt+p pauses what the cursor is on: the agent of an agent row,
the project of a project row, every agent on the sessions screen. A confirm
shows what the pause asks of each agent, and types nothing before Enter: `ask`
gets the message, `skip` cannot take it and the plan says why, and `keep` does
not work now and gets nothing. Ctrl+C while it asks quits once every agent has
its message; a second Ctrl+C quits at once.

## Shut everything down

```bash
revier shutdown                  # every open project
revier shutdown shop --agents    # only the agents of shop; an agent tab closes with its shell
revier shutdown --dry-run        # or -n: print the plan, close nothing
```

A shutdown first saves the session when it changed, so `revier session
restore` brings back what it closed. It closes only what runs in the terminal:
a window, such as an editor, stays open. Close it in its application, or with
del on its row in the TUI. While an agent works or waits for an answer, nothing
closes and revier names the agent; `--force` closes it anyway. In the TUI, open the sessions screen with alt+s and press alt+q, or
press alt+q on a project row: it shows the plan before anything closes. When
the plan ends a working agent that a pause can ask, alt+p there opens the
[pause](#pause-agents) of the same agents first.

A shutdown of every project, all of each, is remembered. The TUI quits after
it, and its next start offers to restore the saved session, to start
fresh, or to ask again at the start after; see [After a full shutdown](tui.md#after-a-full-shutdown). Anything
you open first ends that offer. A full shutdown is not remembered when:

- it found nothing left to close;
- revier could not write its state;
- you opened something while it ran;
- you stopped it before its last step;
- something it closes failed to close, or stayed open;
- a second copy of a closed workspace is still open after it.

A workspace that an agent started with no window, and that you did not go to,
does not count in the last two.

One you stopped before it saved the session leaves an earlier full shutdown
remembered. So does one that closes only projects that agents started with no
window since then, and that you did not go to: revier offers the earlier session,
and saves the later one as `project closed`. An end without a shutdown that
is still offered stays so in the same way. An earlier shutdown with
`--no-session-save` has nothing to offer, so the later one takes its place.

A shutdown waits for what it closed to go. When something failed, stayed
open or was left by a cancel, it exits `1`, so `revier shutdown && poweroff`
powers off only when it is safe.
A second copy of a workspace counts as still open: revier names it and
leaves it running. A window that only matches a target's rule does not count.

To stop a shutdown or a restore, press ctrl+c: the step that runs finishes,
and the rest is not reached. A shutdown then looks once at what it closed, for
at most 5 seconds: what has not gone by then is named `still open`, and may
still close. After the last step, ctrl+c ends the wait for
what was closed to go, and names what has not gone `still open`. When a step
hangs, press ctrl+c again to quit at once: the command the step waits for
ends too.

- A program that keeps its terminal open is named `still open`. revier does
  not kill it.
- A workspace revier cannot see go, because the terminal stopped answering,
  is named `still open` too.
- A shutdown of one project leaves open what another project also holds,
  such as a shared workspace.
- When revier cannot read a step's agents, for example because the terminal
  did not answer, that step stays open and is named. The rest closes.

## See what revier did

To see which projects you used most this week:

```bash
revier events --by-project --days 7
```

It prints one JSON line per project, the one used on most days first.
Without `--by-project`, `revier events` prints one JSON line each time you
used a project: a target opened or raised, an agent or shell tab added.

To see what was open at a moment, for example what a restore should have
brought back:

```bash
revier state --at "2026-10-16 23:50"
revier state --session 2026-10-16T23-54-55   # why that save differs from what was open
```

`revier state` reads only this machine's record, asks no host, and marks what
it cannot know then, such as a host that did not answer, as unknown. Only a
running TUI or a shown popup records what was open.
