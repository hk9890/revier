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
  agents, new, machines, sessions, config, logs, assist and help. Once you
  added a [machine](machines.md), the name of the one you see is in front. Each
  button shows its key. The line writes `alt+` once, in front of the
  buttons, so `new n` means alt+n; in the popup, when the trigger key does
  not start with `alt+`, each button shows its whole key. In the popup on
  another machine the first button shows no key: click it, or press your own
  trigger key. In a narrow
  terminal the last buttons fold into `≡`,
  which turns the line to the next page of buttons, and from the last page
  back to the first. `≡` stays at the right end of the line on every page, so you can
  click it again to turn the next page. The keys of the folded buttons still
  work.
- **The query line** filters the rows under it. At its right, the filter
  button shows the tag filter in force; see [Filter by tags](#filter-by-tags).
- **The project list** is on the left. **The pane** on the right shows the
  project under the cursor.
- **The footer** shows the keys for where the cursor is. Beside the pane, it
  leaves out the target keys: the pane shows each target's key. In the project list and its pane, it also leaves out alt+f where the filter button shows it. An error replaces
  the keys until the next key press; the [logs screen](#screens) has the full
  error. While hc or the window host does not answer, the footer of the project
  list and of the agent list says so in the same way. A footer too narrow for all
  keys ends in `…` and the key that quits; on a screen it keeps Esc too.

A [status](extending/status.md#places) can show on the rule under the top
line, and in the pane.

### The project list

Each project shows its name, its path, a mark when it is open, and its agents
counted by [state](concepts.md#agents). While a target of it opens, a spinner stands in the place of the mark, and the pane gives the status of a workspace that opens as `opening`. The counts stand at the right of the
row, the count of agents that need you last. A narrow list keeps only the
count of the state closest to needing you, and cuts the name for it. The
path is on the line under the name. While hc does not answer, or revier
cannot use it, revier cannot tell which projects are open. A project then has
no mark, unless its editor or another window of it is open, and the pane gives
its status as `unknown`. The same shows on a project that revier last saw
open through a window alone, while the window host does not answer. No project changes its place for
an answer that is missing. Projects with an agent that waits for you are on top: one with a blocked agent first, then one with a failed agent, then one with a done agent. Open projects come next, then all others. The list shows whole rows only: lines
left at the bottom stay blank.

The line over the list says how many projects there are, or while you type,
how many match out of all of them. Its right side totals the agents by state,
each over the column the rows count that state in.

### The pane

The pane's top line holds the project's name, which opens the project screen.
Under it the pane shows the project's status, path, git URL and
[tags](projects.md#tag-projects), then these sections:

- **Targets**: each target, its key and its state.
- **Agents**: each agent as the [agent list](#the-agent-list) shows it,
  without the project. What the agent does wraps to as many lines as it
  needs. The second line is left out when it would be empty, but stays under an
  agent that has a name, so that its row does not grow when its tokens come.
  Under the list is the terminal of the selected agent, as it is now. A pane
  with fewer than 8 lines left for it leaves it out: the agent list
  (alt+space) shows it down to one line.
- **Programs**: each panel that runs a program which is no agent and
  reports its state with OSC 7501, such as `terraform  blocked  apply?`: the
  name the program reports, else the panel's command, else its title; its
  state, chosen among its records as for an agent (see
  [Agents](agents.md#what-revier-sees)); and that state's
  message, whole. A program counts in no agent count. The section is left out when
  no such panel is open.

When the pane holds more than the terminal shows, its last line says
`↓ more`; scroll the pane to read the rest. The agent's terminal says so too
while you are scrolled up in it, and follows the agent again once you scroll
back to its end. After a scroll of the pane past the cursor's row, the next key
brings that row back into view; Enter and del do only that.

The tags take one line. When they do not fit, the line ends in how many more
there are, or a tag too long for the line ends in …: click it to show every
tag whole, with the description [`tags.md`](configuration.md#tagsmd) gives
it, and click it again to close it.

When a file does not load, the pane gives the reason. In a terminal too narrow
for the pane, the project's second line starts the reason; press Enter on it,
then alt+l, to read all of it on the logs screen.

When the project directory is missing and the project has a `git_url`, Enter
clones it, and the footer says `clone and open`. While the clone runs, the
project's mark is a spinner, its status is `cloning`, and the footer names the clone in front of the
keys, where it has room. To cancel the clone, press del on the project's row. git cannot ask
for a password or a host key in the TUI: for a repository that needs one, use
a credential helper or an ssh agent, or run `revier open <project>` in a
terminal.

| Target state | Means |
|---|---|
| running | an instance is open |
| stopped | no instance is open |
| command | it runs a command and has no instance; see [command targets](configuration.md#command-targets) |
| opening | your press still opens it, or runs its command |
| surveying | revier is still looking |
| no host here | no host on this machine can open it; see [troubleshooting.md](troubleshooting.md#a-target-says-no-host-here) |
| invalid | its configuration is wrong; its row on the project screen (alt+e) gives the first reason, `revier doctor` gives all |
| unknown | the host did not answer; a press is refused until it does |

## Move and act

The row the keys act on has a bar and a band across it. The project list and
the Agents each keep their row while the cursor is in another section: a thin
bar marks it, so you see which project and which agent the pane shows. The row
or button under the pointer has a weaker band, and so has a query field that
the cursor is not in; in a terminal of 16 colours, or with `NO_COLOR`, its text
is underlined instead.

Type to filter the project list or the Agents, where the cursor is. The
Targets have no filter. The match is fuzzy. In the project list, the
cursor goes to the project with exactly that name, else to the first row that
holds the query in one piece. The TUI has no single-letter keys, so every letter
goes to the query. The query matches names, not
tags: to select by tags, use the filter.

| Key | Does |
|---|---|
| ↑ ↓, ctrl+p ctrl+n, pgup pgdown, home end | Move |
| Tab, shift+tab | Move between the project list and the Agents |
| alt+t | Move to the Targets |
| Enter | A project: open its home target; with no home target, move to its Targets. A target: run or raise it, or run its command. An agent: bring its tab to the front. |
| a target's key | Run or raise that target of the selected project, or run its command |
| del | Close the row: the project, the target or the agent. The close of a project leaves its windows, such as an editor, open; del on a window's own row closes it. An application with unsaved text asks what to do with it and stays open: the footer says so, and Enter on the row shows it. The TUI asks first when this closes a whole project, a target that holds an agent, or an agent that works or waits for an answer; when the close ends such an agent, the cursor starts on Cancel. Until every host says what is open, the footer names the ones it waits for, such as hc. When you press a key, click or scroll before the answer comes, the TUI does not ask, and closes nothing that it would ask about. The footer says what the close came to once the list shows it. |
| alt+del, alt+d | Delete the project file, or the target's entry in it. When nothing of it is open, it asks `y`; when something is open, it offers to close it and then delete. It waits for the hosts, and drops its question when you go on, as del does. While hc does not answer, it deletes nothing. A project's windows, such as its editor, stay open: the delete closes what runs in the terminal, as del does. When a desktop key goes with it, the footer names the command that takes the key off the desktop. An agent is in no file. |
| alt+space | Switch between the project list and the [agent list](#the-agent-list); in the popup, press the trigger key instead |
| Esc | Turn the top line back to its first page. Then clear the query. Then, from the Targets or the Agents, go back to the project list. Then quit, or hide the popup. In the agent list, Esc with no query quits or hides. |
| ctrl+c | Quit. While a shutdown, a close or a restore runs: cancel it; a second ctrl+c quits. While a session is saved or a pause asks the agents: quit once that is done; a second ctrl+c quits at once. When the save fails, the TUI stays open and shows the error. While a clone runs: the first press warns that a quit cancels the clone; a second press quits. Esc, where it quits, waits and warns in the same way. On [another machine](machines.md#switch-in-the-tui), a key that quits goes back to your own. |

While a shutdown, a close or a restore runs, the TUI shows each step as it
runs and what came of it. No key other
than ctrl+c and no click does anything until it ends, except under
[the popup's curtain](#the-popup). After ctrl+c the TUI stays open, to show
what was done and what was not reached; see
[Shut everything down](projects.md#shut-everything-down). On a terminal too
narrow for the pane, the result names each project that has something left; when
it is longer than the screen, the page keys scroll it.

While a shutdown or a close runs, wait until it ends;
[After a full shutdown](#after-a-full-shutdown) says what follows. A ctrl+c
while it waits for what it closed to go ends the wait only, and what was
still open can still close.

A restore ends on the project list with no query, with the cursor on the
project the session was left on, also when the filter hides that project. When
the session does not hold that project, or it did not open, the cursor is on
the first project of the session that is open. When none is open, the cursor
is on the project the session was left on, or else on the first one it holds.
The footer names what did not open
and what the restore skipped, with the reason. After a cancel, it first says
how many targets the restore did not reach. When the restore ends, failed or cancelled too, the
popup comes back to the front once, and so does a TUI you started inside a
workspace. A TUI in a terminal window of your own stays where it is.

Closing a whole project saves the session first. You cannot rename a project
while something in it runs: close it first. When you found the project by a
query that its new name does not match, the rename clears the query.

**Mouse.** A click selects, a double click acts as Enter, on a row of a list
and on a choice of a question or of the start dialog. One click runs a
button; a double click on it runs nothing on the screen or the page of buttons it
opened, and on `≡` it turns two pages. A click on the
error in the footer opens the logs screen, as alt+l does. The wheel
scrolls the pane, an agent's terminal, or the project or config screen; there
the cursor stays on its row, and the next key brings that row back into view.
A drag copies the text of a box to the
clipboard (OSC 52, works over ssh), without the TUI's own rules, the pane's
border, the copy buttons, the `↓ more` of an agent's terminal and the empty lines at its top and bottom. An agent's terminal is copied as it shows,
borders and rules included. Use shift+drag for the terminal's own
selection.

## Filter by tags

The filter shows only the projects whose tags match an expression, such as
`type=work and not kind=poc`, and the agent list (alt+space) shows only the
agents of those projects. The TUI starts with your default filter, if you
set one, and the filter button at the right of the query line shows the
filter in force. The button takes the room your query leaves; a filter too
long for it is cut after a whole word, and its key, alt+f, shows only where there is room for it.

Click the button, or press the filter screen's key (see [Screens](#screens)),
to change it. The screen lists the tag keys on the left, each with what you
chose for it, such as `is go, java`. On the right it lists the values of
the open key, with what each means. The number beside a value is how many
projects have it and match your other choices. A window too narrow for both
lists shows the open key alone, with its place among the keys.

- Press tab or click a key to open it. Press space or click a value to
  choose it, and again to take it out.
- The values you choose of one key are joined by `or`, and the keys by
  `and`: `lang` is go, java and `type` is work is
  `(lang=go or lang=java) and type=work`.
- Press alt+x to turn the key to "is not", so that it leaves the chosen
  values out.
- `(not set)` is the projects without the key.
- Type to find a tag among every key, and press Enter to choose it.
- The line over the tags shows the filter as an expression. To type the
  expression yourself, press alt+e, or click `edit`; alt+e goes back to the
  tags. An error shows at the place where the expression stops, and the
  tags show the part before it. A part that
  names more than one key shows as an `also` row under the keys; space on
  it takes it out.
- ctrl+u clears the search, then every choice. The count over the tags says
  how many projects the filter selects, and how many more the list shows
  anyway.
- Enter applies the filter, and alt+s saves it as the default filter. Esc
  ends a search, or drops the expression you typed; then it leaves the
  filter as it was.

A project with an agent that waits for you always shows, and so does that
agent on the agent list, so that the filter never hides what needs you. Its
name is in italics. A project that [`revier popup`](#the-popup) opens on, or
that a restore ends on, shows too, until you change the filter; when a raise of the hidden popup
opens on it, only until a raise opens on another project. So does an agent
it opens on, until you close the agent list. The language
is in [Filter expressions](configuration.md#filter-expressions).

## The agent list

Press alt+space to see every agent of every open project the
[filter](#filter-by-tags) shows. In the popup, press
the trigger key instead. In a terminal of your own, the trigger key opens the
popup; where the trigger key is alt+space, click `agents` in the top line.
Working agents are on top, then the agents at rest: blocked, failed, done and
idle, in one group. Those in state `unknown` come last. The agents at rest
stand in this order:

1. Those whose prompt cache is warm, the one that goes cold soonest first. A
   prompt to an agent costs the least while its cache is warm.
2. Those whose cache is cold, the one that spoke last first.
3. Those that report no cache, the one that spoke last first. An agent whose
   harness does not say when it spoke, such as one whose state comes from
   its OSC 7501 records, shows no age and stands after these, by project.

The list opens with no query, on the first `done` agent in the order
above: a done agent finished work you have not seen yet. With no done agent,
it opens on the first agent at rest. It skips working agents because they need
nothing from you yet. When every agent is working or `unknown`, it opens on
the first row. The project pane's Agents stand in the same order. With no
project open, the list is empty: press Enter on a project in the project
list to open it. While hc does not answer, the list is empty too, and says so; the cursor is
on the same agent again once hc answers.

Each agent takes two lines:

```
 ◇ Fix the login redirect                                     4m
   shop · login-fix                                   62k  ⛁ 56m
```

- The first line: the agent's state, what it does, and how long ago it spoke.
  What it does is the line the agent's harness reports, for Claude Code the
  title it gave its terminal. With no such line, the row shows the first line of the agent's last
  message, without its Markdown marks. With no message that revier can read, it
  shows the name of the harness, dimmed. The state is a glyph and its colour, as the
  [states](concepts.md#agents) table shows. The pane says the state in words.
  For a Claude Code agent in state `unknown`, it adds that alt+l shows why.
- The second line: the project, then the worktree the agent works in, if it
  works in one. At the right, for a Claude Code agent: how many tokens its
  conversation holds, and the minutes until its prompt cache goes cold. The
  minutes turn yellow in the last 20 and red in the last 5, and show `--`
  once the cache is cold:
  the next prompt to that agent then reads the whole conversation again.

Type to filter by what the agent does, its project or its worktree. The
cursor goes to an agent of the project whose whole name you typed. Without one,
it goes to an agent whose row holds what you typed in one piece, and only
without that to an agent that holds the letters apart. Among several, it goes
to one at rest before one that works.

The pane shows the agent's [address](agents.md#drive-an-agent-from-a-script), its
harness, its name, its conversation id, and its terminal. The Model row
gives the model of a Claude Code agent, such as `Opus 5.5`, once the agent has
answered or you set one with `/model`. A switch with `/model` while the
agent is at rest shows at once, any other change with the agent's next answer.
For a Claude Code agent, the Message row gives the name as a prompt writes it,
such as `@"release notes"`: type it in another Claude Code session to send this agent
a message. The Session row is the id `claude --resume` takes. The Cache row
says in words what the right end of the agent's row says in short. A click on the
copy icon after the address, the message or the session puts it on the
clipboard. Under them, the pane's Actions line has a
pause and a close button: a click does what alt+p or alt+q does. The pause
button is dim when a pause would ask the agent nothing; the confirm it opens
says why.

## The popup

```
revier popup [--agent <session|address> | -p <project>]
```

`revier popup` opens the TUI in its own kitty window, or raises the one that
is open. The trigger key runs it, Alt+Space by default; see
[getting-started.md](getting-started.md#install-the-desktop-keys). It needs
kitty, and GNOME with the Window Control extension. See
[integrations/kitty.md](integrations/kitty.md) and
[integrations/gnome.md](integrations/gnome.md).

- The popup opens on the project of the window that had the focus. A raise
  of the hidden popup does this too. When no project owns that window, a
  raise shows the project the popup showed before, and a popup that starts
  opens on the project of the workspace you were in last.
- To open it on one agent, pass `--agent` with the session the agent's
  conversation holds or the agent's address, for example
  `revier popup --agent shop:home:245`. The popup opens the agent list on
  that agent, also when it was open or hidden. To open it on a project, pass
  `-p shop`. A link that stands for an agent, such as one in the agent's
  status line, uses this. A pick that cannot name anything opens no window.
- The popup holds the TUI alone and has no title bar. Of kitty's keys, only
  copy (ctrl+shift+c) and paste (ctrl+shift+v or ctrl+v) work in it: every
  other kitty key, revier's and your own included, does nothing there.
  ctrl+c copies what you selected with shift+drag and clears that selection.
  With no such selection, ctrl+c does what the table above says.
- When Enter or a target key brings a window to the front, the popup hides.
  As after Esc, the next raise opens on the project list with no query.
  It stays when you press a key, click, scroll or raise it again before the
  window comes up, so a question you started, such as a delete, waits for
  your answer. When you pressed the popup's key since, to raise it again or
  to switch its list, the popup comes back in front of the window when the
  window comes up, so the keys you type next go to the popup. After a key, a
  click or a scroll alone it stays behind that window. For a project that
  must be cloned first, "before the window comes up" counts from your Enter,
  not from the end of the clone.
- A target key, such as Ctrl+Shift+O, pressed while the popup has the focus,
  runs that target for the selected row: the project on the project list, or
  the agent's project on the agent list. Under a screen or a question it does
  nothing.
- `revier setup install` keeps the popup on top and hides it when another
  window takes the focus; see
  [The popup's window](integrations/gnome.md#the-popups-window). That hide
  acts as Esc. An error the popup showed stays, except that of a restore when the
  dialog [after a full shutdown](#after-a-full-shutdown) or
  [after an end without one](#after-an-end-without-a-shutdown) opens. A screen
  or a question, such as the help or a delete, still waits for you.
- A full shutdown or a restore that you start in the popup runs under a
  curtain on every monitor, so the windows that open and close stay out of
  sight. The curtain on the main monitor lists each step; Tab shows it on one
  line. To cancel, press ctrl+c or click Cancel: the step that runs finishes
  first, and a second ctrl+c quits. To see the desktop while the run goes on,
  press Esc; the popup's key brings the curtain back. The curtain lifts by
  itself when the run went well. After a failure, a cancel or a restore that skipped something it stays with a
  summary until you press Enter or Esc, or click Close. With the
  [top-bar button](integrations/gnome.md#the-top-bar-button) on, GNOME shows
  no "is ready" notice while the curtain is open and for 10 seconds after.
- After a remembered full shutdown the popup quits; see
  [After a full shutdown](#after-a-full-shutdown) and
  [Shut everything down](projects.md#shut-everything-down).
- Which edits a raise reads again is in [Files](configuration.md#files).

## Screens

Each screen takes the place of the list. Esc goes back one step. When you
scrolled the choice of a question out of view, the first Enter shows it again
and runs nothing. When the text
of the config, project, new-project or help screen, of an opened log line or of a question, or
the choices of the start dialog, do not fit, the line above the footer says `↓ more`.

| Key | Screen | Does |
|---|---|---|
| alt+n | new | Add a project. Type a path, a name, or a git URL to clone. Choose one of the folders it lists with ↑ ↓, the wheel or a click. The project list then has the cursor on the new project, and a query that does not match it goes. |
| alt+r | machines | This machine and the ones you added, each with its revier version, in the warning colour where it is not this machine's. Enter shows a machine in place of this one: see [Work on another machine](machines.md). On the screen, alt+n adds a machine from `~/.ssh/config`, and alt+d removes the machine. alt+r goes back, as Esc does. |
| alt+e | project | Edit the project's name, path, git URL, targets and tags. Each change is written at once. The targets stand in the order of their files, so the row of a tab names the target it opens inside, as `agent in home`. The row of a target whose configuration is wrong says `invalid` and why. While you type a tag, it suggests the keys and values in use or described, with their descriptions. On a short terminal, press ↓ on the last row, or turn the wheel, to read the `vars` under it. |
| alt+s | sessions | Restore a saved session with Enter, save the open projects with alt+s (the screen says the save runs, and the footer names the new session), pause every agent with alt+p, or shut down every project with alt+q. While a workspace is open, or hc does not answer, Enter asks first, and says that nothing closes: the projects open now that the session does not hold stay open. The cursor starts on the session `revier session restore` opens. Each row gives the session's name and why it was saved, and, where it has room, how many projects and agents it holds; the pane always says how many. A long name is cut for the other columns, and the pane has it whole. Its top line has the save, pause and shut down buttons. See [projects.md](projects.md#save-and-restore-sessions). |
| alt+p | pause | Ask the working agents of what the cursor is on to finish their step and stop: the agent of an agent row, the project of a project row, every agent on the sessions screen. The footer names it. A confirm shows what the pause asks of each agent, and the message; nothing is typed before Enter. When it asks no agent, its pause is dim and the cursor stays on Cancel. On a terminal too narrow for the pane, the plan stands under the choices and stays while the pause runs; pgup, pgdown and the wheel scroll it. See [projects.md](projects.md#pause-agents). |
| alt+q | shutdown | Close what the cursor is on: the agent of an agent row, the project of a project row, every project on the sessions screen. The footer names it. For a project, choose all of it, only its agents, or only its targets with no agent. It shows the plan; a shutdown of a project or of every project saves the session first. When the plan ends an agent that works or waits for an answer, it says how many, the cursor starts on Cancel, and, when a pause can ask one of them, alt+p opens the pause of the same agents first. The plan follows the agents while the question stands; when one starts to work, the cursor goes to Cancel. While hc does not answer, it says so and closes nothing. On an agent row it waits for the hosts, and drops its question when you go on, as del does. A plan too long for the pane shows a project whose agents are idle, done or unknown on one line. Projects with no agent that works or waits for an answer are left out first; the last line counts what is left out, and the agents in it that work or wait. On a terminal too narrow for the pane, the plan stands under the choices; when it is longer than the screen, pgup, pgdown, home, end and the wheel scroll it. Esc goes back to where you opened it. |
| alt+c | config | Change theme, glyphs, trigger key and shared targets. ←→, or a click on ‹ or ›, steps the theme and the glyphs. Each change is written to `config.toml` at once. The row of a shared tab names the target it opens inside, and the row of a shared target that is wrong for your projects says `invalid` and why, as on the project screen. Its Tags section sets the default filter, says as you type where it does not parse, and lists every tag key and value with how many projects carry it and its description, which you can edit there; descriptions are written to `tags.md`. On a short terminal, the problems of `config.toml` stand over the rows: press ↑ on the first row, or turn the wheel, to read them. alt+c on a row goes back, as Esc does. |
| alt+f | filter | Change the [tag filter](#filter-by-tags), or save it as the default. |
| alt+a | assist | Raise `revier-config-assistant`: Claude Code beside the TUI, briefed to fix your configuration. See [agents.md](agents.md#let-an-agent-configure-revier). |
| alt+h | help | Every key the TUI knows, those of each screen and your target keys included |
| alt+l | logs | The warnings and errors of this machine's log over the last 14 days, newest first: an error has the mark of a failed agent, a warning a dot. Enter, or a click, shows every field of a line. When revier cannot read the log or a part of it, the screen says so. It opens from every screen; Esc or alt+l goes back to the screen you opened it from. The operations on another machine are in its own log. |

In a form, Tab and ↑ ↓ move between fields, and from the last one to the first;
shift+tab and ↑ go back. A click goes to a field, and a double click does no more. Enter saves, and alt+s saves a target from every row, also where Enter opens a panel; Esc cancels. The
fields are those of [configuration.md](configuration.md).

## After a full shutdown

When a shutdown says it is complete, you can leave. A shutdown of one
project says that the project is shut down instead, because other projects
can still be open.

A remembered full shutdown shows what it closed for about 1.5 seconds, then
the TUI, or the popup, quits. Press any key to quit at once. When it left a
workspace open that an agent started, the TUI waits for that key, and the popup
until you closed its summary. A project
shutdown, a close with del, and a full shutdown that is not remembered keep
the TUI open, and the next start does not show the dialog. Which full
shutdowns are remembered is in
[Shut everything down](projects.md#shut-everything-down).

After a remembered full shutdown, the next start of the TUI, or of the popup,
opens on a dialog that says when revier was shut down. When `revier shutdown`
shut everything down while the popup was hidden, the next raise shows it. The
pane, titled with the session's name, or its ID when it has none, shows what
the saved session holds, and names its projects. On a terminal too narrow for
the pane, they stand under the choices.
A TUI left open while `revier shutdown` runs elsewhere shows the dialog at its
next refresh, on the project list with no query. A raise of the popup while a
pause runs shows the pause; the next raise after it shows the dialog.

- **Restore this session** restores the session the shutdown saved. While
  a workspace is open, or hc does not answer, it asks first, as Enter on the
  sessions screen does. The sessions screen shows each step, then the project
  list opens.
- **Pick another session** opens the sessions screen. Esc there goes back to
  this dialog, until you save a session or open something.
- **Start fresh** opens the project list. It deletes no session.
- **Not now**, or Esc, quits the TUI, or hides the popup, and changes
  nothing: the shutdown stays, and the next start, or the next
  raise of the popup, shows the dialog again. While a clone runs, a quit
  takes a second press, or a second double click.

Anything you open before that, with a desktop key, `revier go` or
`revier open`, ends the shutdown, and the dialog does not show. A project that
an agent [starts with no window](agents.md#start-an-agent-in-a-project-that-is-not-open)
does not end it, until you go to that project or to an agent in it.
`revier session restore` ends it as it starts, also when it opens nothing or you
cancel it. A dry run does not end it, and neither does a
restore that stops because hc cannot be used, or one without a name that finds
no session, or that you cancel while it still looks for one.

## After an end without a shutdown

When revier ended without a shutdown, for example because its terminal was
killed, the next start of the TUI, or of the popup, saves what it last saw
open as a `last seen` session, if something of it is not open now, or runs only
because an agent started it again with no window. It then
opens on a dialog that says that revier ended unexpectedly, and when what was
open last changed. If you already typed a query or opened a screen, the dialog waits until you
are back on the plain project list. What that session holds stands in the pane, or under the choices.
The choices are those of the dialog after a full shutdown. A restore or save
from the sessions screen stops the dialog, and a later shutdown shows its own
dialog in its place.
The dialog stays until you choose, and a later start does not offer the
session again, unless you chose Not now, or left revier from the sessions screen
or the question that your choice opened: then the next start, or the next
raise of the popup, offers it again, until you restore or save a session,
start fresh or open anything. A project an agent started with no window counts
as opened when you first go to it. A raise while a pause runs shows the pause; the
next raise after it offers the session. See
[Save and restore sessions](projects.md#save-and-restore-sessions).
