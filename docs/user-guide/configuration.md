# Configuration

The reference for every file, table and field revier reads. For a
walk-through, read [projects.md](projects.md).

## Files

revier reads `config.toml`, `tags.md` and `projects/*.toml` from one directory:

| Directory | When |
|---|---|
| `$REVIER_CONFIG_HOME` | the variable is set and not empty |
| `$XDG_CONFIG_HOME/revier` | the variable is set and not empty |
| `~/.config/revier` | otherwise |

- `config.toml` holds global settings and shared tables. It is optional.
- `tags.md` describes your [tags](#tagsmd). It is optional.
- `projects/<name>.toml` is one project. The file name is the project's name.
  revier ignores subdirectories of `projects/`.
- A link file is a project file with a `[remote]` table: a project on another
  machine.

Which file can hold which table:

| Table or key | `config.toml` | project file | link file |
|---|---|---|---|
| `path`, `git_url`, `[vars]`, `[tags]` | no | yes | yes |
| `[remote]` | no | no (it makes the file a link) | yes |
| `[[target]]` with `[target.window]`, `[target.runtime]`, `[target.command]` | yes, shared | yes | no |
| `[[target]]` with `[target.remote.window]`, `[target.remote.runtime]` | yes, shared | no | yes |
| `[[status]]` at `rule-left`, `rule-right`, `panel` | yes | no | no |
| `[[status]]` at `project-line`, `project` | yes, shared with local projects only | yes | yes |
| `[[agent]]` | yes, shared with local projects only | yes, without `key` | no |
| `[ui]`, `[terminal]`, `[hosts]`, `[filter]`, `[[action]]`, `[[machine]]` | yes | no | no |

- revier ignores an unknown key, and a table in a file that does not take it.
  `revier doctor` reports only a `[[status]]` at a rule place or at
  `panel`, a target part in the wrong file, an `[[agent]]` in a link file, an
  agent's `key` in a project file, and a key or table that a release removed. If a field has no effect, check its
  spelling.
- `revier new`, `revier link`, `revier rename`, `revier tag`, the project
  screen (alt+e), the config screen (alt+c) and the machine list (alt+r) also
  write these files. They keep your comments.
- Every TUI reads the files again when it gets the focus; the popup, when
  you raise it. After you change `[ui]` or `[hosts]` by hand, restart
  the TUI.

## Project file

```toml
# ~/.config/revier/projects/shop.toml
path    = "~/dev/shop"
git_url = "git@github.com:example/shop.git"

[vars]
board = "https://github.com/example/shop/projects/1"
```

| Key | Type | Default | Meaning |
|---|---|---|---|
| `path` | string | required | The project's directory, written in full or from `~`, your home directory. revier refuses a relative path. |
| `git_url` | string | none | The repository `path` is a clone of. When `path` is missing, opening the project clones it. No whitespace, no shell metacharacters, no user or token in an `http(s)` URL, and no link to a page of the repository, such as `.../tree/main`. |
| `[vars]` | table of strings | none | Your own values for [templates](#templates): `{{.Vars.board}}`. |
| `[tags]` | table of strings | none | Your own marks on the project, such as `type = "work"`. `revier tag` and the project screen (alt+e) write them, `revier list -t type=work` and `revier each -t type=work` select by them, as does a [filter](#filter-expressions), and `revier tags` lists them. [`tags.md`](#tagsmd) says what they mean. A link's tags are those in its file on this machine. revier leaves out a tag whose value is not a string, or whose key is empty or holds `=`, and `revier doctor` names it; the rest of the project loads. |
| `[[target]]` | array of tables | none | The project's [targets](#targets). |
| `[[status]]` | array of tables | none | Statuses in this project's pane. See [extending/status.md](extending/status.md). |

- Do not write `name =` at the top level. The file name is the project's name.
- A project name is not empty, `.` or `..`, and has no whitespace, no control
  or other non-printing character, no `/` and no `:`. `revier new` and a
  rename refuse any other name, and revier refuses a project whose file you
  named so yourself. Every other character is allowed: a name can start with
  `.` or `-`, and hold `\` or non-ASCII letters. On the command line, put `--`
  before a name that starts with `-`: `revier open -- -x`.
- A project needs exactly one target with `home = true`. With a
  [shared](#shared-targets) home, `path` alone is a complete project. A home
  with an agent tab is in [Tabs](#tabs).

## Targets

A target is a named thing you reach with a key: the workspace, an editor, a
page.

| Key | Type | Default | Meaning |
|---|---|---|---|
| `name` | string | required | Letters, digits, `.`, `_`, `-`; starts with a letter or digit. Unique in the project. |
| `key` | string | none | The key that runs-or-raises the target. See [Keys](#keys). |
| `home` | bool | `false` | The workspace: what opens the project, and where toggle-back returns. |
| `prefer` | `"window"` or `"runtime"` | `"window"` | Which realization wins when the target has both and both hosts work. |
| `[target.window]` | table | none | How the window host (GNOME) opens and finds it. |
| `[target.runtime]` | table | none | How the runtime host opens and finds it. |
| `[target.command]` | table | none | A command that shows the target in place of a host. See [Command targets](#command-targets). |
| `[target.remote.window]`, `[target.remote.runtime]` | tables | none | The same, for a project you look at from another machine. Only in a link file and in `config.toml`. See [From another machine](#from-another-machine). |

A target needs at least one realization, or a command. A realization with no
host on this machine reports that it is unavailable.

### Realization fields

`[target.window]` and `[target.runtime]` take these keys:

| Key | Type | Applies to | Meaning |
|---|---|---|---|
| `launch` | list of strings | both | The command revier runs when `match` finds nothing. An argv list, not a shell string. Required, except on a runtime part with `tabs`, and on a tab with `panels`. |
| `match` | inline table | both | How revier finds an open instance. Required, except on a tab. |
| `name` | string | runtime; required, except on a tab | The name of the instance revier opens: the kitty OS window title, the name of the hc workspace. `match` must find this name. |
| `dir` | string | both | The directory `launch` and the panels start in. Default: the project's `path`. |
| `place` | string | both | Where a new window goes: x, y, width, height as `wctl place` reads them, for example `"right top 75% 100%"`. Needs GNOME. Applies on launch only, and under hc also to the window that opens again over a running workspace. A window that opens maximized keeps its size, and the log says why. A rule of the Window Control extension for the same window must name the same position, or the window jumps from the rule's position to this one. |
| `inside` | string | runtime | Makes the target a tab of the named target. See [Tabs](#tabs). |
| `tabs` | list of strings | runtime | The tabs a new instance opens with, in order. |
| `active` | string | runtime | The entry of `tabs` that has the focus in a new instance. Default: the first. |
| `[[...panels]]` | array of tables | runtime, tab only | The panes of the tab. See [Panels](#panels). |

`match` keys. Set at least one. Every key you set must match.

| Key | Meaning |
|---|---|
| `class` | Regular expression on the window class (`WM_CLASS`). |
| `title` | Regular expression on the window title, or on the runtime instance name. |
| `pid` | A process id. |

The patterns are not anchored: write `^` and `$` to match the whole name.

```toml
[[target]]
name = "pulls"
key  = "ctrl-g"
  [target.window]
  launch = ["google-chrome", "--app=https://github.com/example/shop/pulls",
            "--class=revier-{{.Name}}-pulls"]
  match  = { class = "^revier-{{.Name}}-pulls$" }
  place  = "right top 50% 100%"
```

A target can have both realizations. revier uses the window one when a window
host works, else the runtime one. `prefer = "runtime"` reverses this when both
work.

### Command targets

A command target runs your command in place of a host. Use it for a thing
that shows in a window you share with other projects, such as a browser tab
group: no new window appears, so revier has nothing to find or bind.

```toml
[[target]]
name = "web"
key  = "ctrl-shift-i"
  [target.command]
  run     = ["repo-web", "{{.Name}}", "{{.GitURL}}"]
  timeout = "5s"
```

| Key | Type | Default | Meaning |
|---|---|---|---|
| `run` | list of strings | required | The command, an argv list with [templates](#templates). Runs in the project's `path`, or for a project of [another machine](#from-another-machine) in no directory of its own. |
| `timeout` | string | `"10s"` | How long a run may take, as a duration such as `"5s"` or `"500ms"`. More than zero, at most `"30s"`. |

A press runs the command and waits for it to end. When it ends with status 0,
the project becomes the current one, and revier notes the window the run left
the focus on. The next press of the key goes to the project's home while that
window still has the focus; any other press runs the command again. A run
that leaves the focus where it was notes nothing, so the next press runs the
command again.

Your command must:

- **Do the same thing each time.** A second run shows what the first run
  showed. It does not open one more thing.
- **Leave the focus where you land.** Raise the window that shows the thing
  before you exit.
- **End within its `timeout`.** Start anything long-lived, such as a browser
  that is not running, in the background, and exit. At the timeout revier
  stops the command, but not what it started in the background.
- **Fail with one line.** On failure, exit with a status that is not 0 and
  write one line to stderr. revier reports the status and the last line.
- **Notify on failure.** A desktop key shows nothing, so send your own
  notification when the command fails.

The command gets no input and no terminal, and its standard output is
discarded. Its stderr is a deleted temporary file, so a program it started in
the background can write to stderr after the run ends; the file takes disk
space until that program ends.

A command target cannot have a `[target.window]` or `[target.runtime]` part,
`home = true`, or `prefer`, and no tab can name it in `inside`. revier does not
save it in a session, and a restore or a shutdown skips it. A link has no
command target.

An [action](#actions) also runs a command, but it is no target: its key works
only in the TUI, and a second press runs it again. Use
an action when the result is not a place to go.

### Templates

revier fills in `{{...}}` before it runs a command. Templates work in
`launch`, `name`, `dir`, `place`, `match.class`, `match.title`, a panel's
`title` and `command`, a command target's `run`, and an action's `run`.

| Template | Value |
|---|---|
| `{{.Name}}` | The project's name. |
| `{{.Path}}` | The project's `path`, with `~` expanded. On a link, the path on the host. |
| `{{.GitURL}}` | The project's `git_url`. |
| `{{.Vars.<key>}}` | A value from `[vars]`. |
| `{{.Remote.Host}}` | The project's machine: a link's host, or in `[target.remote.window]` the [other machine](#from-another-machine). Only in `[target.remote.*]`. |
| `{{.Remote.Project}}` | The project's name on the host. Only in `[target.remote.*]`. |

A template that reads a missing key, or an argument that renders empty,
refuses the target. An argument you write as `""` stays empty.

### Keys

Write modifiers and a key joined by `-` or `+`: `ctrl-o`, `ctrl+shift+d`,
`alt-f5`. The GNOME form `<Control><Shift>d` also works.

| Part | Values |
|---|---|
| Modifiers | `ctrl` (`control`, `primary`), `alt` (`mod1`), `shift`, `super` (`mod4`, `meta`, `hyper`) |
| Keys | a letter, a digit, `f1`-`f24`, `enter`, `esc`, `tab`, `backspace`, `delete`, `insert`, `up`, `down`, `left`, `right`, `home`, `end`, `pgup`, `pgdown`, `menu`, `print`, a punctuation character, any GNOME key name |

`revier setup install` binds the key to the target's name in the project you
are in, so give a target the same key in every project. Two targets of a
project cannot share a key. A target named `popup` or `picker` cannot have a key.

### Tabs

`inside` opens the target as a tab of another target's instance: a kitty tab,
or hc terminals that kitty shows as one. `tabs` on the outer target opens a
new instance with those tabs.

```toml
[[target]]
name = "home"
home = true
  [target.runtime]
  name   = "session:{{.Name}}"
  match  = { title = "^session:{{.Name}}$" }
  tabs   = ["tickets", "agent"]
  active = "agent"

[[target]]
name = "tickets"
key  = "ctrl-shift-t"
  [target.runtime]
  inside = "home"
  launch = ["taskmgr-ui"]

[[target]]
name = "agent"
  [target.runtime]
  inside = "home"
    [[target.runtime.panels]]
    kind    = "agent"
    title   = "claude"
    command = ["claude"]
    [[target.runtime.panels]]
    kind  = "shell"
```

| Rule | Tab (has `inside`) | Target a tab is inside |
|---|---|---|
| Needs | `launch` or `panels`, not both | a runtime realization with `name` and `match`, in the same project |
| Cannot have | `tabs`, a window realization, `home = true` | a window realization, `inside`; with `tabs`, a `launch` |
| `tabs`, `active` | not allowed | each `tabs` entry is a tab inside this target; `active` is one of them |

- A tab ignores `match` and `name`: revier finds it by the target's name.
- `tabs` and `active` apply only when revier creates the instance.
- When a tab of `tabs` fails to open, the tabs after it do not open. The
  instance stays open with the tabs it has.
- A tab that is not in `tabs` opens when you press its key.
- Tabs need a runtime host.

### Panels

Panels are the panes of one tab. Write them only on a target with `inside`,
as `[[target.runtime.panels]]` (`[[target.remote.runtime.panels]]` in a link
file).

| Key | Type | Meaning |
|---|---|---|
| `kind` | `"agent"`, `"shell"` or `"tool"` | A coding agent, a shell, or another program. With `"agent"`, the program in the panel is an agent while it is no shell: revier lists it and counts it, its state comes from the records it sends with OSC 7501, and it is `idle` while it has none. Default: `"tool"`. revier refuses the target for another value. |
| `title` | string | The panel's first title. A program that sets its own title, such as your shell's prompt or Claude Code, replaces it. |
| `command` | list of strings | What the panel runs. Default: your shell. |
| `agent` | string | A [named agent](#named-agents): the panel runs its `command`, and its name is the default `title`. Only with `kind = "agent"` and no `command`. revier refuses the target for a name the project has no agent of. |

The first agent and shell panels in the home's `tabs` are the workspace's
agent and shell: `revier agent new` and `revier shell new` copy them. A
restore adds the resume flag to the agent's `command`, so a wrapper must pass
its arguments on: `["sh", "-lc", "exec my-agent \"$@\"", "sh"]`. A restore
resumes the agent panels of a tab in `tabs`. A tab that runs a `launch` comes
back, but without a resume.

## Shared targets

A `[[target]]` in `config.toml` goes to every project. A project target with
the same name merges into it:

```toml
# config.toml
[[target]]
name = "editor"
key  = "ctrl-shift-o"
  [target.window]
  launch = ["idea", "{{.Path}}"]
  match  = { class = "^jetbrains-idea", title = "^{{.Name}}( |$)" }
  [target.remote.window]
  launch = ["code", "--remote", "ssh-remote+{{.Remote.Host}}", "{{.Path}}"]
  match  = { class = "^Code$", title = "\\[SSH: {{.Remote.Host}}\\]" }
```

```toml
# projects/platform.toml: only the title changes.
# It still needs a home target, its own or a shared one.
path = "~/dev/platform"

[[target]]
name = "editor"
  [target.window]
  match = { title = "^platform-service( |$)" }
```

| Merge rule | Effect |
|---|---|
| Table | Merges key by key, at any depth. The example keeps the shared `class`. |
| Any other value (string, bool, list such as `launch`, `tabs`, `panels`) | Replaces the shared value. |
| Order | Shared targets first, in `config.toml` order, then the project's new targets. |
| Removal | Not possible: every project gets every shared target that has a part for its kind. A project can change every field, its `key` included. |

- `[target.window]`, `[target.runtime]` and `[target.command]` reach local
  projects; `[target.remote.window]` and `[target.remote.runtime]` reach
  links, and local projects you look at from
  [another machine](#from-another-machine). A shared target with no part for a kind of project does not reach
  it, so a shared command target reaches no link.
- A shared `home` gives every project its home. Override it by name; a second
  target with `home = true` is refused.

## From another machine

One `config.toml` serves every machine you use. A target can be one thing where
the project lives and another one when you look at the project from
[another machine](machines.md):

```toml
# config.toml
[[target]]
name = "editor"
key  = "ctrl-shift-o"
  [target.window]                # you sit at the project's machine
  launch = ["idea", "{{.Path}}"]
  match  = { class = "^jetbrains-idea", title = "^{{.Name}}( |$)" }
  [target.remote.runtime]        # you sit at another machine
  name   = "editor:{{.Name}}"
  match  = { title = "^editor:{{.Name}}$" }
  launch = ["nvim", "."]
```

| Part | Where it runs when you look from another machine |
|---|---|
| `[target.remote.runtime]` | In a terminal on the project's machine, shown here. |
| `[target.remote.window]` | As a window on the desktop you sit at. `{{.Remote.Host}}` is the project's machine. |
| `[target.command]` | On the desktop you sit at, with the name and the `git_url` of the project. A command that reads `{{.Path}}` or `{{.Vars}}` is refused, and so is one from a project file: all three are on the other machine. |
| `[target.runtime]` | On the project's machine, as always. An empty remote part changes nothing. |
| only `[target.window]` | Nowhere: the key says that the target is unavailable. |

A tab of the workspace keeps its place there: a remote part applies to it only
with the same `inside`. The home is always the workspace.

A program that `[target.remote.runtime]` opened belongs to the view from another
machine. At the project's own machine no list shows it, and `revier shutdown`
leaves it running: close it where you opened it.

The project's machine reads its `config.toml` for what runs there, and the
desktop you sit at reads its own for its windows and commands.

A [link](links.md) reads the same remote parts, but runs
`[target.remote.runtime]` on this machine, so its `launch` needs an ssh of its
own. A part for one is wrong for the other: use links or the machine list for a
target, not both.

## Named agents

An `[[agent]]` names a program an agent panel runs. Declare it in
`config.toml`, and every local project has it:

```toml
# config.toml
[[agent]]
name    = "claude"
command = ["claude"]

[[agent]]
name    = "dtop"
command = ["dtop", "{{.Path}}"]
key     = "ctrl+shift+d"
```

`revier agent new dtop` opens a tab that runs it
([Agents](agents.md#open-more-agent-and-shell-tabs)). A panel names one with
`agent` in place of `command`:

```toml
    [[target.runtime.panels]]
    kind  = "agent"
    agent = "claude"
```

| Key | Type | Meaning |
|---|---|---|
| `name` | string | The agent's name. Required, and unique. Use letters, digits, `-`, `_` and `.`, and do not start it with `-`: the name is one word of the `revier agent new <name>` command that its terminal key runs. revier refuses the agent for another name. |
| `command` | list of strings | What the agent runs. Required. [Templates](#templates) work as in a panel's `command`. |
| `key` | string | The terminal key that opens this agent, in the [key](#keys) form. Only in `config.toml`. See [`[terminal]`](#terminal). |

A project file can declare `[[agent]]` too:

- The same name as one in `config.toml` changes that agent key by key: write
  only the `command` to give this project another one.
- A new name is an agent of this project alone.
- A project cannot remove an agent `config.toml` declares.
- A `key` in a project file is refused: the terminal's keys are one file per
  machine. The agent keeps its command.

A link has no named agents of its own: its host runs them, and the host's
configuration names them.

## Actions

An action is a command with nothing to raise: a script, a sync, a clipboard
copy. Only in `config.toml`. For a command that shows a thing you reach with a
desktop key, declare a [command target](#command-targets).

```toml
[[action]]
key  = "ctrl-y"
name = "copy path"
run  = ["wl-copy", "{{.Path}}"]
```

| Key | Type | Default | Meaning |
|---|---|---|---|
| `name` | string | none | The name `revier run <name>` and the help screen use. |
| `key` | string | required | The TUI key that runs it on the selected project. |
| `run` | list of strings | required | The command, an argv list with [templates](#templates). Runs in the project's directory. |

The key works only in the TUI. Use ctrl or alt: a plain character filters the
list. A key the TUI uses itself (alt+h lists them) is refused. A key the TUI
cannot read, such as `XF86Tools`, does nothing: `revier doctor` names it, and
`revier run <name>` still runs the action.

`revier run <name> -p <project>` runs an action from a shell. For a link, it
runs the action of that name from the host's `config.toml`.

## Link file

A link is a project on another machine. `revier link` writes the file; see
[links.md](links.md).

```toml
# ~/.config/revier/projects/far.toml
path    = "/home/user/dev/far"
git_url = "git@github.com:example/far.git"

[remote]
host    = "buildbox"
project = "far"
```

| Key | Default | Meaning |
|---|---|---|
| `path` | none | The project's path on the host. Write it in full: `~` is not expanded. |
| `git_url` | none | The host's repository. |
| `[remote] host` | required | The ssh destination. No leading `-`, no whitespace. |
| `[remote] project` | the file's name | The project's name on the host. |

revier adds what the file leaves out:

| Derived | What it is |
|---|---|
| Target `home` | A runtime instance `session:<name>` with one tab, `agent`. A home you write keeps its fields; revier fills `name` and `match`. A home with a `launch` gets no tab. |
| Tab `agent` | Inside the home: an agent panel and a shell panel, each an ssh to the host that runs `revier agent exec` or `revier shell exec` there. |

- revier drops `tabs` and `active` on a link's targets. The home cannot be
  named `agent`, and cannot have panels.
- revier skips a link whose host is this machine (by name, or by `HostName`
  in `~/.ssh/config`), so both machines can share the project files.
- A link works also when its host is not one of your
  [machines](#machines). `revier doctor` names such a link.

## Machines

The machines the machine list (alt+r) and `revier link` show. Only in
`config.toml`. The list's `new` (alt+n) writes a table, and its
`remove` (alt+d) deletes one.

```toml
[[machine]]
host = "buildbox"
```

| Key | Default | Meaning |
|---|---|---|
| `host` | required | The ssh destination, as for `[remote] host`: a `Host` of `~/.ssh/config`, or `user@machine`. No leading `-`, no whitespace. |

- revier does not list a machine that is this machine (by name, or by
  `HostName` in `~/.ssh/config`), so both machines can share `config.toml`.

## `[ui]`

Only in `config.toml`.

| Key | Default | Values |
|---|---|---|
| `theme` | `catppuccin-mocha` | `catppuccin-mocha`, `catppuccin-macchiato`, `catppuccin-frappe`, `catppuccin-latte` |
| `glyphs` | `nerd` | `nerd` (needs a Nerd Font), `unicode`, `ascii` |
| `trigger_key` | `alt-space` | The desktop key that opens the popup, in the [key](#keys) form. |
| `panel_position` | `right` | Where the GNOME [top-bar button](integrations/gnome.md#the-top-bar-button) sits: `right`, before the indicators of the system menu; `center-before-clock`; `center-after-clock`; `left`, after the workspace indicator. The button moves at its next refresh, with no restart. |

You cannot set a single colour. To turn colour off, set `NO_COLOR`
([Environment variables](cli.md#environment-variables)).

## `[terminal]`

The keys your terminal holds for revier, and what they do in a terminal window
that is no project's workspace. Only in `config.toml`. `revier setup install`
writes the keys into the terminal's configuration; run it again after you
change one.

```toml
[terminal]
shell_key = "ctrl+shift+t"
agent_key = "ctrl+shift+z"
close_key = "ctrl+shift+q"
outside   = "tab"
```

| Key | Default | Meaning |
|---|---|---|
| `shell_key` | `ctrl+shift+t` | Opens a shell tab in the workspace of the focused window, as `revier shell new` does. |
| `agent_key` | `ctrl+shift+z` | Opens a tab with the workspace's agent, as `revier agent new` does. |
| `close_key` | `ctrl+shift+q` | Under the hc runtime, closes the tab and ends every program in it, the agents too, as `revier tab close` does. It asks nothing about them, whatever kitty's `confirm_os_window_close` says. It holds only in a kitty window that shows an hc terminal: in every other window, kitty's own key stays. |
| `outside` | `tab` | What a key does in a window of no workspace: `tab` opens a plain tab beside it, `none` does nothing, `agent` runs the agent the key opens. |

- Write a key in the [key](#keys) form. An empty string turns that key off.
- A named agent's key is its `key` in `[[agent]]`.
- `outside` does not apply to `close_key`. When the window is in no
  workspace, or revier fails, kitty closes the tab as its own key does, and
  the programs in its hc terminals run on. In a window of
  [another machine](machines.md) a key that fails says so, and kitty does
  nothing.
- A split of kitty's own in the tab closes with it. For its program, kitty
  asks when `confirm_os_window_close` says so.
- With `outside = "agent"`, in a window of no workspace, `agent_key` opens a
  tab that runs the first `[[agent]]` of `config.toml`, and a named agent's
  key that agent, each in the window's directory. The shell key still opens
  a plain tab. With no `[[agent]]` in `config.toml`, `agent_key` opens a
  plain tab. An agent whose `command` uses a [template](#templates) opens no
  tab there, because no project fills it in; the error names the agent.
- revier refuses a key that another terminal key already holds, or that it
  cannot read. The other keys still work.
- `revier setup install` leaves out a key on the same chord as `trigger_key`
  or a target's `key`: the desktop takes that press first.

## `[hosts]`

Only in `config.toml`. Leave it out: revier then uses the first host that
works.

```toml
[hosts]
runtime = ["hc"]
window  = ["none"]
```

| Key | Values | Default |
|---|---|---|
| `runtime` | `kitty`, `hc`, `none` | `["kitty"]` |
| `view` | `kitty`, `none` | the runtime's own; for `hc`, `kitty` where it works |
| `window` | `gnome`, `none` | `["gnome"]` |

The `runtime` runs your workspaces' programs, and the `view` shows them: it
draws the tabs, focuses a target and tells revier where you are. The kitty
view shows the kitty runtime. hc shows
nothing itself, so the kitty view shows it, in kitty windows that attach to
hc's terminals; it works where kitty is installed and a display is set
([hc](integrations/hc.md)). With no view, revier opens and lists the
workspaces, and a press focuses nothing. With `runtime = ["none"]` there is
nothing to show, and revier ignores `view`.

- A key you leave out uses its default, and revier skips a default host that
  does not work, without a message.
- `hc` is experimental, and revier uses it only where you name it.
- A list you write is strict: revier tries the names in order and stops at
  the first that works, or at `none`, which turns that kind off.
- When it reaches an unknown name first, or no name works, every command that
  opens, raises or lists stops with an error.
- `revier doctor` reports every unknown name, wherever it is in the list; it
  does not check whether a host works.

## `tags.md`

What your tags mean, for you and for an agent that tags or filters projects.
`revier tags` shows each description beside the tag, and `revier tags --json`
gives them to a script.

```markdown
---
kind:
  description: What the project is.
  values:
    app: A program people run.
    lib: Code that other projects import.
    poc: A trial. Delete it or change its kind within a month.
lang:
  description: The main language of the code, in lower case.
type:
  description: Who the work is for.
  values:
    work: For the employer.
    private: My own.
visibility:
  description: Who can read the repository.
  values:
    public: Anyone.
    internal: The employer only.
---

Every project has `type` and `visibility`. A `work` project is never `public`.
```

- The frontmatter, between two lines `---` at the top, has one entry per tag
  key. Each has an optional `description` and optional `values`, a table of
  value and its description. A key is not empty, holds no `=`, and is
  described once; the same holds for a value under its key.
- The text after the frontmatter is yours: write the rules that join the
  tags. A file with no frontmatter is all text.
- It is not a schema. revier refuses no tag for it: a tag it does not describe
  works and lists as before, and a key or value it describes lists with no
  project.
- `revier tag --describe`, the config screen (alt+c) and
  `revier tags doc --write` write the file. The first two write one
  description and keep the rest of the file, comments included.
  `revier tags doc --write` replaces the file with its input, refuses text
  that does not parse, and keeps the old file as `tags.md.bak`.
  `revier tags doc` prints the file.
- A file that does not parse costs only the descriptions: every tag still
  selects, and `revier doctor` names the error.

## Filter expressions

A filter selects projects by their tags. `revier list --filter`,
`revier each --filter`, the TUI's filter and [`[filter]`](#filter) take one.

```
type=work and (lang=go or lang=rust) and not kind=poc
```

| Write | Selects a project that |
|---|---|
| `key=value` | has the tag with that value, whole and in the same case |
| `key!=value` | does not have that value, a project without the key included |
| `key` | has the key, with any value |
| `not a` | `a` does not select |
| `a and b` | both select |
| `a or b` | either selects |
| `( a )` | groups |

- `not` binds closest, then `and`, then `or`: `a or b and not c` is
  `a or (b and (not c))`.
- Put a key or value in double quotes when it holds a space, a bracket, `=`,
  `!=` or a quote, or is one of the words `and`, `or` and `not`. Inside the
  quotes, write `\"` for `"` and `\\` for `\`: `lang="c and c++"`. Write an
  empty value as `""`.
- An expression of only blanks selects every project.

## `[filter]`

Only in `config.toml`.

```toml
[filter]
default = "type=work and not kind=poc"
```

| Key | Default | Meaning |
|---|---|---|
| `default` | none | A [filter expression](#filter-expressions). The TUI starts with it. A command applies it only with `--default-filter`, joined with its own `--filter` and `-t` by `and`. |

- A `default` that does not parse filters nothing in the TUI, and
  `revier doctor` names it. `--default-filter` fails when `default` is
  missing or does not parse.

## Statuses

`[[status]]` shows the output of your command on the TUI or in the GNOME
top bar: see [extending/status.md](extending/status.md).

## Mistakes

A mistake stops only the table, target or project it is in. An unknown
`theme`, `glyphs` or `panel_position` uses its default, a
`trigger_key` revier cannot read
stops only `revier setup`. Two exceptions stop more:

- When `config.toml` is not valid TOML, or a value in it has the wrong type,
  such as `theme = 3`, no command that reads the projects runs. `revier
  doctor` prints the error, and `revier assist` starts to fix it.
- When a `[hosts]` list you wrote cannot be met, every command that opens,
  raises or lists stops ([Hosts](#hosts)). Its error names the host that
  does not work; `revier doctor` names only an unknown one.

Short of those exceptions, every command runs, and warns on stderr that some
files have problems, naming `revier doctor`; `revier list` marks the projects
instead. The config screen (alt+c) lists each problem of `config.toml`. An
edit revier makes, such as on the project screen, the config screen or a
rename, is refused only for a problem it adds. A file that was broken before
can be repaired one target at a time.

Run `revier doctor` to see every problem, with the fix where it knows one. See
[troubleshooting.md](troubleshooting.md).
