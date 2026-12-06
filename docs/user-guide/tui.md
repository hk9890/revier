# The TUI

`revier` with no command opens the TUI: revier's full-screen view in a
terminal. It shows every project, what its agents do, and its targets. To open
it from a desktop key, use [the popup](#the-popup).

```
revier
```

When the output is not a terminal, for example `revier | grep`, revier prints
the `revier list` table and exits.

## The screen

- **The top line** has a button for each thing that is not about one project:
  agents, new, remote, sessions, config, logs, assist and help. Each
  button shows its key. In a narrow terminal the last buttons fold into `≡`,
  which turns the line to the next page of buttons, and from the last page
  back to the first. `≡` stays at the right end of the line on every page, so you can
  click it again to turn the next page. The keys of the folded buttons still
  work.
- **The query line** filters the rows under it. At its right, the filter
  button shows the tag filter in force; see [Filter by tags](#filter-by-tags).
- **The project list** is on the left. **The pane** on the right shows the
  project under the cursor.
- **The footer** shows the keys for where the cursor is. An error replaces
  them until the next key press. When an operation such as a go, a clone or an
  action fails, the footer names it and the project, for example
  `clone failed: alpha (alt+l for details)`; the [logs screen](#screens) has
  the full error.

A [status](extending/status.md#places) can show on the rule under the top
line, and in the pane.

### The project list

Each project shows its name, its path, a mark when it is open, and its agents
counted by [state](concepts.md#agents). The counts stand at the right of the
row, the count of agents that need you last. A narrow list keeps only the
count of the state closest to needing you, and cuts the name for it. The
path is on the line under the name. Projects with an agent that needs you are on top. Open projects come next, then all others. A project
on another machine shows its link name, for example `far@buildbox`, and its
path on the host; until the host answers, the line under the name says
`on buildbox`. See [links.md](links.md). The list shows whole rows only: lines
left at the bottom stay blank.

The line over the list says how many projects there are, or while you type,
how many match out of all of them. Its right side totals the agents by state,
each over the column the rows count that state in.

### The pane

The pane's top line holds the project's name, which opens the project screen.
Under it the pane shows the project's status, path, git URL and
[tags](projects.md#tag-projects), then two sections:

- **Targets**: each target, its key and its state, then each window you
  attached with `revier attach`.
- **Agents**: each agent as the [agent list](#the-agent-list) shows it,
  without the project. What the agent does wraps to as many lines as it
  needs, and the second line is left out when it would be empty. Under the
  list is the terminal of the selected agent, as it is now.

When the pane holds more than the terminal shows, its last line says
`↓ more`; scroll the pane to read the rest.

The tags take one line. When they do not fit, the line ends in how many more
there are, or a tag too long for the line ends in …: click it to show every
tag whole, with the description [`tags.md`](configuration.md#tagsmd) gives
it, and click it again to close it.

When a file does not load or a host does not answer, the pane gives the
reason. In a terminal too narrow for the pane, the project's second line says
that the file does not load; press Enter on it, then alt+l, to read the
reason on the logs screen. When the project directory is missing and the project has a
`git_url`, Enter clones it. While git clones, the footer says
`cloning <project>…`, and the pane says the project opens once the clone is
done. Until then, the TUI refuses everything that would start in its folder
or move its file: Enter, a target key, a double click on a target, an action
key, a restore of a session that holds the project, alt+del, and a new name
or path on the project screen. To cancel the clone, press del on the
project's row: git stops and removes what it cloned, and Enter clones again.
When git was done before the cancel, the clone stays and nothing opens.
A clone that ends during a shutdown, a
close or a restore opens nothing, and the footer says that the clone is
done. When you quit the TUI, git stops and removes what it cloned. The TUI does not show git's output, and git cannot ask
for a password or a host key there. For a repository that needs one, use a
credential helper or an ssh agent, or run `revier open <project>` in a
terminal. When the clone fails, the pane gives git's reason until a clone
succeeds or you change `git_url` or `path`.

| Target state | Means |
|---|---|
| running | an instance is open |
| stopped | no instance is open |
| command | it runs a command and has no instance; see [command targets](configuration.md#command-targets) |
| surveying | revier is still looking |
| no host here | no host on this machine can open it; see [troubleshooting.md](troubleshooting.md#a-target-says-no-host-here) |
| invalid | its configuration is wrong; `revier doctor` says why |
| unknown | the host did not answer; a press is refused until it does |

## Move and act

The row the keys act on has a bar and a band across it. The project list and
the Agents each keep their row while the cursor is in another section: a thin
bar marks it, so you see which project and which agent the pane shows.

Type to filter the project list or the Agents, where the cursor is. The
Targets have no filter. The match is fuzzy. The TUI has no single-letter
keys, so every letter goes to the query. The query matches names, not
tags: to select by tags, use the filter.

| Key | Does |
|---|---|
| ↑ ↓, ctrl+p ctrl+n, pgup pgdown, home end | Move |
| Tab, shift+tab | Move between the project list and the Agents |
| alt+t | Move to the Targets |
| Enter | A project: open its home target; with no home target, move to its Targets. A target: run or raise it, or run its command. An agent: bring its tab to the front. |
| a target's key | Run or raise that target of the selected project, or run its command |
| an action's key | Run that action in the selected project |
| del | Close the row: the project, the target or the agent. It asks first when this closes a whole project, a target that holds an agent, or an agent that works or waits for you; when the close ends such an agent, the cursor starts on Cancel. The footer says what the close came to once the list shows it. |
| alt+del, alt+d | Delete the project file, or the target's entry in it. On a link, delete the link file alone: nothing on the host changes. When nothing of it is open, it asks `y`; when something is open, it offers to close it and then delete. The footer then names the file it deleted. An agent is in no file. |
| alt+space | Switch between the project list and the [agent list](#the-agent-list) |
| Esc | Turn the top line back to its first page. Then clear the query. Then, from the Targets or the Agents, go back to the project list. Then quit, or hide the popup. In the agent list, Esc with no query quits or hides at once. |
| ctrl+c | Quit. While a shutdown, a close or a restore runs: cancel it; a second ctrl+c quits. |

While a shutdown, a close or a restore runs, the TUI shows each step as it
runs and what came of it. No key other
than ctrl+c and no click does anything until it ends, except under
[the popup's curtain](#the-popup). After ctrl+c the TUI stays open, to show
what was done and what was not reached; see
[Shut everything down](projects.md#shut-everything-down).

While a shutdown or a close runs, its title says to wait until it ends. After
the last step it waits for what it closed to go: each such step shows
`waiting` until then. A shutdown in which nothing failed, stayed open or was
cancelled ends on `Shutdown complete`, and you can leave. A close with del
says in the footer when it is complete. A ctrl+c during that wait ends the
wait only: the result says so, and what was still open can still close.

A restore ends on the project list, with the cursor on the project the
session was left on. The footer names what did not open, or how many targets
a cancel did not reach. When the restore ends, failed or cancelled too, the
TUI brings its own window to the front once.

Closing a whole project saves the session first. You cannot rename a project
while something in it runs: close it first.

**Mouse.** A click selects, a double click acts as Enter. A click on the
error in the footer opens the logs screen, as alt+l does. The wheel
scrolls the pane or an agent's terminal. A drag copies the text of a box to the
clipboard (OSC 52, works over ssh), without the TUI's own rules and the empty
lines at its top and bottom. An agent's terminal is copied as it shows,
borders and rules included. Use shift+drag for the terminal's own
selection.

## Filter by tags

The filter shows only the projects whose tags match an expression, such as
`type=work and not kind=poc`, and the agent list (alt+space) shows only the
agents of those projects. The TUI starts with your default filter, if you
set one, and the filter button at the right of the query line shows the
filter in force. The button takes the room your query leaves; a filter too
long for it is cut after a whole word.

Click the button, or press the filter screen's key (see [Screens](#screens)),
to change it:

- Type an expression. The screen shows how many projects match as you type,
  and under the list of keys an error at the place the expression stops. On
  a short terminal, Enter shows the error at the bottom.
- The screen lists the keys and values in use or described, with their
  descriptions. Pick one to insert it.
- Enter applies the filter, and alt+s saves it as the default filter. Esc
  leaves the filter as it was.

A project with an agent that waits for you always shows, and so does that
agent on the agent list, so that the filter never hides what needs you. Its
name is in italics. The language
is in [Filter expressions](configuration.md#filter-expressions).

## The agent list

Press alt+space to see every agent of every open project the
[filter](#filter-by-tags) shows. In the popup, press
the trigger key instead. In a terminal of your own, the trigger key opens the
popup; where the trigger key is alt+space, click `agents` in the top line.
Working agents are on top, then the agents that wait for you, then those in
state `unknown`. The agents that wait for you are the ones that need you and
the idle ones, in one group:

1. Those whose prompt cache is warm, the one that goes cold soonest first. A
   prompt to an agent costs the least while its cache is warm.
2. Those whose cache is cold, the one that spoke last first.
3. Those that report no cache, the one that spoke last first.

The list opens with no query, on the first agent that waits for you in the
order above. It skips working agents because they need
nothing from you yet. When every agent is working or `unknown`, it opens on
the first row. The project pane's Agents stand in the same order. With no
project open, the list is empty: press Enter on a project in the project
list to open it.

Each agent takes two lines:

```
 ◇ Fix the login redirect                                     4m
   shop · login-fix                                   62k  ⛁ 56m
```

- The first line: the agent's state, what it does, and how long ago it spoke.
  What it does is the line the agent's harness or
  [probe](extending/probes.md) reports, for Claude Code the title it gave its
  terminal. With no such line, the row shows the first line of the agent's last
  message, without its Markdown marks. With no message that revier can read, it
  shows the name of the harness, dimmed. The state is a glyph and its colour, as the
  [states](concepts.md#agents) table shows. The pane says the state in words.
  For an agent in state `unknown`, it adds that alt+l shows why if a probe
  failed. A harness that reports no state, such as opencode, is `unknown`
  with nothing in the log.
- The second line: the project, then the worktree the agent works in, if it
  works in one. At the right, for a Claude Code agent: how many tokens its
  conversation holds, and the minutes until its prompt cache goes cold. The
  minutes turn yellow in the last 20 and red in the last 5, and show `--`
  once the cache is cold:
  the next prompt to that agent then reads the whole conversation again.

Type to filter by what the agent does, its project or its worktree. The pane
shows the agent's [address](agents.md#drive-an-agent-from-a-script), its
harness, the name its harness gives it, and its terminal. Claude Code's other
agents send messages to that name.

## The popup

```
revier popup
```

`revier popup` opens the TUI in its own kitty window, or raises the one that
is open. The trigger key runs it, Alt+Space by default; see
[getting-started.md](getting-started.md#install-the-desktop-keys). It needs
kitty, and GNOME with the Window Control extension. See
[integrations/kitty.md](integrations/kitty.md) and
[integrations/gnome.md](integrations/gnome.md).

- The popup opens on the project of the window that had the focus.
- The popup holds the TUI alone and has no title bar. Of kitty's keys, only
  copy (ctrl+shift+c) and paste (ctrl+shift+v or ctrl+v) work in it: every
  other kitty key, revier's and your own included, does nothing there.
  ctrl+c copies what you selected with shift+drag and clears that selection.
  With no such selection, ctrl+c does what the table above says.
- When Enter or a target key brings a window to the front, the popup hides.
  As after Esc, the next raise opens on the project list with no query.
  It stays when you press a key, click, scroll or raise it again before the
  window comes up, so a question you started, such as a delete, waits for
  your answer.
- `revier setup install` keeps the popup on top and hides it when another
  window takes the focus; see
  [The popup's window](integrations/gnome.md#the-popups-window). That hide
  acts as Esc.
- A full shutdown or a restore that you start in the popup runs under a
  curtain on every monitor, so the windows that open and close stay out of
  sight. The curtain on the main monitor lists each step; Tab shows it on one
  line. To cancel, press ctrl+c or click Cancel: the step that runs finishes
  first, and a second ctrl+c quits. To see the desktop while the run goes on,
  press Esc; the popup's key brings the curtain back. The curtain lifts by
  itself when the run went well. After a failure or a cancel it stays with a
  summary until you press Enter or Esc, or click Close.
- After a full shutdown the popup quits, so the next press starts it again
  and shows the [start dialog](#after-a-full-shutdown). When `revier shutdown`
  shut everything down while the popup was hidden, the next raise shows the
  dialog.
- Which edits a raise reads again is in [Files](configuration.md#files).

## Screens

Each screen takes the place of the list. Esc goes back one step.

| Key | Screen | Does |
|---|---|---|
| alt+n | new | Add a project. Type a path, a name, or a git URL to clone. |
| alt+r | remote | The machines you added, each with its revier version, in the warning colour where it is not this machine's. Pick a machine, a project, a name to link a project there. On the screen, alt+n adds a machine from `~/.ssh/config` and alt+d removes one, after y in the footer where a link names it. See [links.md](links.md). |
| alt+e | project | Edit the project's name, path, git URL, targets and tags. Each change is written at once. While you type a tag, it suggests the keys and values in use or described, with their descriptions. |
| alt+s | sessions | Restore a saved session with Enter, save the open projects with alt+s, or shut down with alt+q. The cursor starts on the session `revier session restore` opens. Each row gives the session's name and why it was saved, and how many projects and agents it holds. Its top line has the save and shutdown buttons. See [projects.md](projects.md#save-and-restore-sessions). |
| alt+q | shutdown | Close every project or one. It shows the plan and saves the session first. When the plan ends an agent that works or waits for you, the cursor starts on Cancel. On a terminal too narrow for the pane, the plan stands under the choices. It belongs to the sessions screen; alt+q opens it from the project list too, and Esc goes back to where you opened it. |
| alt+c | config | Change theme, glyphs, trigger key, runtime host, shared targets and actions. Each change is written to `config.toml` at once. Its Tags section sets the default filter, says as you type where it does not parse, and lists every tag key and value with how many projects carry it and its description, which you can edit there; descriptions are written to `tags.md`. |
| alt+f | filter | Change the [tag filter](#filter-by-tags), or save it as the default. |
| alt+a | assist | Raise `revier-config-assistant`: Claude Code beside the TUI, briefed to fix your configuration. See [agents.md](agents.md#let-an-agent-configure-revier). |
| alt+h | help | Every key the TUI knows, including your target keys and actions |
| alt+l | logs | The warnings and errors of this machine's log over the last 14 days, newest first. When the footer shows an error, the cursor starts on the newest line the TUI wrote by the time of that error, which is usually the error's own. A row's error leaves out the file the line names. Enter, or a click, shows every field of a line, with a path under your home written from `~`. It opens from every screen; Esc or alt+l goes back to the screen you opened it from. A linked project's operations are in the log of its host. |

In a form, Tab and ↑ ↓ move between fields, Enter saves, Esc cancels. The
fields are those of [configuration.md](configuration.md).

## After a full shutdown

A full shutdown shows what it closed for about 1.5 seconds, then the TUI
quits. Press any key to quit at once. A project shutdown, a close with del,
and a full shutdown that is not remembered keep the TUI open, and the next
start does not show the dialog. Which full shutdowns are remembered is in
[Shut everything down](projects.md#shut-everything-down).

The next start of the TUI, or of the popup, opens on a dialog:
`revier was shut down at 18:30.` The pane, titled with the session's name, or
its ID when it has none, shows what the saved session holds.
A TUI left open while `revier shutdown` runs elsewhere shows the dialog at its
next refresh, on the project list with no query.

- **Restore this session** restores the session the shutdown saved. The
  sessions screen shows each step, then the project list opens.
- **Pick another session** opens the sessions screen.
- **Start fresh**, or Esc, opens the project list. It deletes no session.

Anything you open before that, with a desktop key, `revier go`,
`revier open` or `revier run`, ends the shutdown, and the dialog does not
show. `revier session restore` ends it as it starts, also when it opens
nothing.

## After an end without a shutdown

When revier ended without a shutdown, for example because its terminal was
killed, the next start of the TUI, or of the popup, saves what it last saw
open as a `last seen` session, if something of it is not open now. It then
opens on a dialog titled `revier ended unexpectedly`:
`revier ended without a shutdown; last changed 18:30.`
On a narrow terminal it reads `Ended without shutdown · 18:30`.
If you already typed a query or opened a screen, the dialog waits until you
are back on the plain project list. The pane shows what that session holds.
The choices are those of the dialog after a full shutdown. A restore or save
from the sessions screen stops the dialog, and a later shutdown shows its own
dialog in its place.
The dialog stays until you choose, and shows once: a later start does not
offer the session again. See
[Save and restore sessions](projects.md#save-and-restore-sessions).
