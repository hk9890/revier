# Product

## The job

You run several projects at once. Each one holds coding agents, a shell, and
the things that belong with them — an editor, a diff viewer, a page. The agents
work unattended for minutes at a time. The questions you ask all day are:

> Which of my agents is working, which is idle, and which one is waiting for me?
>
> Where is the editor for this project, and how do I get back to the terminal?

revier answers both, in one keystroke each.

A *Revier* is a hunting ground or a patrolled district. Your projects are the
territory. revier is how you walk it.

## Model

| Term | Meaning |
|---|---|
| **Project** | A directory, a name, and the targets bound to it |
| **Target** | A named thing you reach with a key: the workspace, an editor, a diff viewer, a page |
| **Home** | The project's workspace target — the terminal you live in and return to |
| **Panel** | One terminal of a runtime target: an agent, a shell, a tool |
| **Tab** | The panels of one instance that share a tab mark |
| **Agent** | A program an agent panel runs. The layout's first agent panel is the project's default agent; a named agent is declared once and opened by its name |
| **Agent state** | What an agent panel is doing, in the words the agents send (decisions/0209): blocked, error, done, working, idle, or unknown. The first three wait for you |
| **Session** | A recorded set: which projects were open, which of their runtime targets, and each agent's conversation, directory and named agent |

A target is reached one way: **run-or-raise it, revier's or its command's; a
second press returns to the project's home.** Opening a project is
run-or-raise on its home target. Pressing the editor key is run-or-raise on its
editor target. There is no second mechanism for a person to reach a target. An
agent or a script that asks for an agent in a project that is not open runs the
workspace and shows it nowhere (decisions/0234): that reaches no target, and the
person's next press does. A command target
hands the run-or-raise to a command the user writes, for a thing that shows in
a window shared with other projects; revier keeps the key, the project and the
second press.

An agent tab or a shell tab is not a target. It is a launcher: each press opens
one more beside the open workspace, because another agent on the same project
is what the press asks for. A script's agent is one more in the same way, also
where the script had to start the workspace: the agent of the layout stays the
person's.

## A target is logical; its realization is not

"Diff viewer" means the same thing in every project that declares one. What
the diff viewer *is* depends on which host can provide it:

| Host | The same target, realized |
|---|---|
| Compositor (GNOME) | a Meld window, found by its window class, raised by the compositor |
| Runtime (hc) | a diff in nvim, in a panel, found by what the runtime reports of it, shown and focused by the view |

The key, the name, and the promise are identical. Only the resolution differs.
This is why the same binding works on a desktop and on a headless SSH box, and
why a terminal TUI and a GUI application are not two features.

## How an instance becomes bound

A target's match rule finds the instance that is already open, and a press binds
the target to it (decisions/0190). When nothing matches, revier launches the
target and binds the window that appears: deterministic in the launch's wait,
and at best effort for a late window (decisions/0208). No host reports window
events, so past the wait the TUI, the one long-lived process, finds the new
window by comparing one survey with the next.

Only a declared target binds. A key is a promise about where you land: press it
and you are there, press it again and you are back at home, and the same key
always means the same target. Only a declaration can make that promise. So a
window that no target describes belongs to no project, however it was opened.

A command target binds nothing. Its window is shared with other projects, so a
binding would claim that window for one of them. revier records only the
window the run left the focus on, which is enough to judge the second press.

Targets live in the project's configuration as match rules. Bindings live in
revier's own state and last until the application restarts, because instance
ids do not survive a restart.

## Surface

The picker and the monitor are one surface: a list of projects, sorted so
the ones that need you come first, and a pane for the project under the
cursor. An agent that waits for you decides the order, because it is the
reason to open revier at all. Every command is in the
[CLI reference](../user-guide/cli.md).

The agents of every project are a second list behind the key that opens the
surface. With
many agents across many projects the question is which agent, and the project
list answers it one project at a time. The second list puts the working
agents first and then orders every agent out of a turn, those that wait for
you and the idle ones alike, by how soon their prompt cache goes cold,
because a prompt to a warm cache costs the least. It
is a list of its own, not a mode of the project list, which would hide
the projects it is for.

A program that is no agent can report its state too: a tool run that waits for
a yes, or a build that failed. The project's pane shows it on its panel, and no
count, list or guard of agents holds it, because those answer which agent
needs you, and a tool run is not one.

A pane shows one agent's panel as the terminal draws it. No
harness renders a running session for another process, and a transcript is one
harness's format; the panel is what every harness draws. The mirror shows the
whole screen, the harness's own frame included, because a cut by one
harness's layout breaks on its next layout. Only text passes from the screen to
the surface, so what an agent printed cannot repaint the surface that shows it.

The popup is the surface in a window revier places and run-or-raises,
sized by the window host's rules before it is drawn.
Leaving it hides it, and the next press raises the same process again. A cold start
on every press — a terminal, the TUI, and a first survey —
is too slow for the one keystroke the product promises. A full shutdown that is
remembered is the exception: it quits the popup, because nothing is left to
raise it over, and the next press is a cold start that offers the restore.

Another machine takes the surface's place, whole: its own surface, in the same
window, until the person leaves it (decisions/0231). The person always knows
whose project a key acts on: the switch is one key, the bar names the machine,
and a key pressed over it is never kept for this one.

A shutdown is the moment before a restart, so it saves the session first. It
refuses while an agent works or waits for an answer, because that agent would
lose its turn. A close of one agent that a script asks for also refuses an
agent whose state revier cannot read, because nobody looked at it. The guard
sits in the close path, so every way to close passes it. The terminal's key that
closes a tab is the exception: it never refuses (decisions/0229). A close gives
each program a moment to save, and then hc kills it.

A shutdown, a project's close, a save and a restore act only on what revier
starts in its runtime: the workspaces, their tabs and panels, and the agents
in them. A window target, such as an editor, is its application's: none of
them closes, records or reopens it, and its key reaches it again when the
application shows it, or launches the application when it does not. The
close of the window's own row closes it, because that close names it
(decisions/0214).

A pause asks the working agents of one agent, one project or this whole
machine to finish the step they are on and stop, in one message typed into
each agent as the person would type it. Where the person asks names the
scope, so a pause never reaches wider than the agent or project in front of
them. Nothing is interrupted, and revier keeps nothing of it
(decisions/0215). A pause and a shutdown stay apart. The one link is
the shutdown's confirm: when its plan would close a working agent, it says so
and offers the pause of the same scope first, so the guard has nothing to
refuse.

A full shutdown that left nothing open is remembered until the person opens
anything again; after one that left something, a restore would be offered over
what still runs. The surface quits after a remembered one, and its next start
opens on the restore of what it closed, or on a fresh start. Any open of the
person's ends the memory, so a desktop key pressed in the meantime is never
answered later by a dialog about a desktop that is gone. A workspace that an
agent started ends nothing, because the person did not choose it over the
restore (decisions/0234). It ends the memory when the person first reaches it,
also through a restore. Until then a second full shutdown keeps the memory of
the first when that has a session, and after an end with no shutdown the
workspace counts as lost. The restore leaves such a workspace as it is, and
names the conversations it did not resume there, or says that it cannot tell.

A surface without the focus refreshes slowly, since nobody reads it.

The desktop's top bar carries a count of this machine's agents in each
state, and opens the popup. It is not a surface: it reads through
a command, as a script does, and takes no lock and writes no state file. It
reads this machine alone (decisions/0205).

A command run in every project is revier's and not a separate tool's, because
the list of projects is revier's.

## Scope

**In**

- Project inventory from TOML files
- Run-or-raise for every target, both realizations
- Toggle back to home on a second keypress
- Agent state for Claude Code, and for the agents that report their state to
  the terminal in an agent panel (decisions/0228), shown per project
- hc as the runtime, shown by kitty, on the desktop of another machine, or by no
  view; GNOME window control; the Claude probe
- The popup the desktop key opens: the TUI in kitty on GNOME, hidden and
  raised again
- A count in the desktop's top bar (GNOME) of the agents in each state
- JSON output
- Tags: the user's own key and value on a project, which a listing and a
  command run in every project select by. They are free text with no schema,
  because the classes a user sorts projects into are the user's, not revier's.
  The user describes them in a text of their own, which tells an agent what
  each tag means and refuses none (decisions/0202). A filter is a boolean
  expression over whole tags (decisions/0204). The surface starts with the
  user's default filter, a command applies it only when asked and says when a
  list is partial (decisions/0203). On the surface, a project with an agent
  that waits for the user shows through any filter, because reaching that
  agent is the job; a command makes no such exception
- Work on another machine: its own revier, with its windows on this desktop
  (decisions/0231)
- Saved sessions, pause, and shutdown
- `revier doctor` (decisions/0085), `revier each` and `revier events`
  (decisions/0112)
- The config assistant

**Out, deliberately**

| Left out | Why |
|---|---|
| Dev container execution | The heaviest, least general transport. It belongs to whatever launches the shell, not to a project switcher. |
| The contents of a pane across a reboot | The runtime owns persistence. hc keeps a panel when its view closes but not across a reboot, and revier does not paper over that. The *set* of open projects is revier's own model and is recorded. |
| Browser tabs | A tab cannot be enumerated or activated from outside the browser. An app-mode window can, which is what a bound page is. A command target can hand a tab to a tool that drives the browser; revier still knows no tab. |
| A window bound to a project by hand | It has no key, and the binding dies with its application. A target with a match finds the same window each time. |
| A command with nothing to reach | A key of revier's goes to a thing. A sync or a copy goes nowhere, so it is the shell's. |

## Non-goals

revier is not a terminal multiplexer and does not replace one. It sits above
a runtime, hc, and gives it a project-shaped surface.

revier does not wrap your agent or proxy its output. It starts the program a
panel declares, then observes the panel and reports what it sees. What it
types into an agent is a prompt a person or a script asked for, or a pause's
stop message (decisions/0215). The one
agent it brings itself is its own config assistant, a project revier builds
in, so that it gets run-or-raise, the survey and restore with no code of its
own.

## What degrades, and how far

Degradation is per target, not per feature. A target is available when a host
that can realize it is available. A command target needs no host: its command
runs on any machine, and what it can reach there is its own concern.

| Environment | What works |
|---|---|
| hc shown by kitty, GNOME | every target, both realizations |
| hc over SSH, no desktop, no view | every target with a runtime realization runs and is monitored, and a terminal reaches a panel by attaching to it; window-only targets are unavailable |
| No hc | the project list, and window-only and command targets |
| hc shown by kitty, unsupported compositor | home and agent monitoring; window-only targets are unavailable, and under Wayland the home opens but is not raised |

A pane's mirror has no colour and no history, a prompt cannot see text the
person has not sent, a view that attaches again loses the images a program drew,
and a large output lags. Each is hc's, and revier does not work around it.

The mechanism is portable. An individual target may not be, and its config says
so by which realizations it declares.

A mistake in the configuration degrades the same way: what is wrong is
disabled, and nothing above it is, short of a main configuration file that
cannot be read or a list of hosts the user named that cannot be met (decisions/0085).
