# Architecture

## Shape

Ports and adapters. The core holds the domain and the orchestration and knows
nothing about kitty, hc, GNOME, or Claude. Every tool-specific fact lives
behind one of the ports below.

revier is one static Go binary with a fast start. A keypress is a process of
its own, so a start cost is paid on every keystroke, and an interpreted
implementation pays its bootstrap there.

```
                        ┌──────────────┐
                        │     TUI      │
                        └──────┬───────┘
                               │
                        ┌──────▼───────┐
         config ───────▶│     core     │  match, run-or-raise, toggle-back
                        └──────┬───────┘
                               │
  ┌─────────┬─────────┬────────┴───┬────────────┬──────────┬──────────┬──────────┬────────────┐
  │         │         │            │            │          │          │          │            │
  Runtime   View      Window host  AgentProbe   Remote     KeyBinder  TermKeys   WindowRules  ShellPanel
  │         │         │            │            │          │          │          │            │
  kitty     kitty     gnome        claude       ssh        gnome      kitty      gnome        gnome
  hc        relay     hyprland*    program status

  * not built
```

## Ports

| Port | Answers | Second implementation |
|---|---|---|
| **Runtime** | What runs, in which instances and panels; how do I start one, type into it, read it, close it? | hc, beside kitty |
| **View** | Which window and tab shows an instance; how do I show one, focus one, and which has the focus? | The desktop of another machine, beside kitty |
| **Window host** | What OS windows exist, how do I open one, how do I raise one? | Another compositor |
| **AgentProbe** | What is this agent doing right now? | program status, for every agent that reports its state to the terminal |
| **Remote** | What does the revier on that machine know about these projects? | ssh. Another transport would be a second one; a second revier is not needed. |
| **KeyBinder** | Which keyboard shortcuts does the desktop hold? | Another desktop's shortcut store. A shortcut store is not a **Window host**. |
| **TermKeys** | Which keys does the terminal's configuration hold for revier? | Another terminal's configuration. |
| **WindowRules** | Which rules does the window host apply to a window as it appears? | Another compositor's window rules. |
| **ShellPanel** | Does the desktop shell's top bar carry revier's button, and does the shell run it? | Another desktop's panel or status bar. |

**Runtime** and **View** are the two halves of a terminal: one runs programs,
the other draws them. kitty does both, and hc only the first, so each
half is a port. Run-or-raise stays one operation of the core: it asks the
runtime what runs, starts what is missing there, has the view show it, and
focuses it. The invariant it relies on is that what the runtime opens, the
same realization's match finds.

- **Runtime** lists its instances, each with its panels and each panel's
  process, command, directory and marks; starts terminals in a new or a live
  instance; and types into, reads and closes a panel or an instance. It is the
  only port whose instances carry panels, because only it can see inside a
  terminal. A tab is its fact, kept in the marks of the panels, so every view
  draws the same tabs.
- **View** opens a window for an instance, draws its tabs, focuses an
  instance, a tab or a panel, and reports which has the focus, and which
  instance's window had it last while another program has it now
  (decisions/0227). It maps the
  panel id a terminal key passes to the runtime panel behind it, and reports
  which instances it shows. Every call takes and returns the runtime's refs
  and panel ids, so the core never holds an id of the view's own. It
  says whether its windows are OS windows the window host lists. It ends
  no program of the runtime's; a window of the view's own ends with its program
  when its tab closes (decisions/0229). A view of another runtime can also say
  which status records its windows still keep: a record of finished work that
  its window dropped was seen, which a runtime that draws nothing cannot know.
- **Window host** lists, opens and raises OS windows, and reports the one with
  the focus. The terminal's split leaves it as it was.

Each port can also offer optional capabilities: a runtime may close an
instance; a view may focus a tab; a window host may hide or place a window.
The core detects each one, and an adapter without it loses only what it would
have given.

### Setups

A runtime is shown by the view that follows it, and four setups work:

| Runtime | View | What the setup gives |
|---|---|---|
| kitty | kitty | The same kitty processes run and draw, so a kitty window id names a runtime panel directly, and nothing more is installed |
| hc | kitty | An agent outlives the window that shows it; tabs, focus and the terminal keys are kitty's |
| hc | none | Over ssh or with no display: every panel runs and is listed, read and typed into, and a terminal reaches one by attaching to it; no tab is drawn and nothing is focused |
| hc | relay | Work from another machine: this revier runs whole, and its windows are drawn on the desktop of the machine the person sits at (decisions/0231) |

A kitty runtime in another view is not a setup, because kitty runs programs
in its own windows.

Under hc, the kitty view opens one kitty OS window per instance, one kitty tab
per tab, and one kitty window per panel of a tab, each running hc's attach for
its terminal. Each kitty window carries the hc address it attaches, so
a kitty window id maps to its terminal and a terminal to its window. It
also carries its panel's variables, as a window of the kitty runtime does,
so a kitty configuration reads the same marks under both (decisions/0217).
A window drawn again gives each tab the panel last focused in it, else its
first: which window of a tab is current is kitty's to draw (decisions/0216). A window
ends with its panel, and a tab with its last one. A panel's command
that ends holds its window, as the kitty runtime holds it: the window shows
what the command left and how it ended, until the person dismisses it. A lost
connection to the runtime is no end: a window closes by itself only on the
runtime's own answer that the terminal ended, so a restart of the runtime,
which ends no program, ends no window either. The person can dismiss it while
no runtime answers. A window without its attach heard nothing of
its panel meanwhile, so it does not say that the person saw a result.
The view's close of a window ends no program, but the terminal's key that
closes a tab ends the tab's panels in the runtime, as it does under the
kitty runtime (decisions/0229). The view drops the tab before the runtime ends
the panels: a program can take a while to end, and a key that seems to do
nothing is pressed again, on the tab that comes next. A split and the close of
one window go through the runtime too, by commands a person maps
(decisions/0230).

Under the relay, each call of the view goes over one connection to the revier
of the desktop, which carries it out with its own kitty view and window host.
What that machine may ask is the record's (decisions/0231): windows, and a
target of the desktop's own by name. A window belongs to its machine by name, in its title and in the
ref it carries, so no call reaches a window of the desktop's own. The relay
raises a window itself, as the runtime's machine has no window host that lists
it, and offers nothing that reads the terminal a key was pressed in. A key
pressed in such a window means the project of its machine: the core names that
machine in place of a project, and the command runs there, so no fallback of the
core reaches a project of this one. A target that a desktop shows comes back the
other way: that machine names it with the facts of the project, and the desktop
runs its own (decisions/0232). Each window
attaches its terminal over a connection of its own, and makes it again when it
is lost: the command that opened the window has ended by then.

What a setup without the kitty runtime does not read:

- **The user's own kitty windows.** Under hc revier reads no kitty but the
  view, so a terminal attached by hand there is its window alone.
- **A plain tab.** Outside a workspace a terminal key that opens a tab opens
  kitty's own shell, since an hc terminal no instance holds would list as an
  instance of its own. Under a mark the survey skips, it would keep a program
  running that nothing shows or reaches.

## The other ports

**AgentProbe** reads a panel and reports the agent's state. It receives the
whole panel rather than one signal, because which signal is trustworthy
differs per harness and changes: the Claude probe moved from the title to
Claude Code's own agent listing and the port did not change. Claude Code is
an agent in any panel; any other program is one only in a panel its project
declares an agent's, while no shell runs in its foreground (decisions/0228).
Many agents report their own state to the terminal, which keeps it
on the panel: those reports give the status of the agent in the panel, Claude
Code included, and a declared agent with none is idle (decisions/0228).
Whether a harness reads a prompt typed while it works is a fact of the harness,
so the probe that matched the panel says it, and a pause asks only such an
agent to stop (decisions/0215).
What a panel reports comes from programs that run as the user, and revier takes
it as it is: such a program can already do worse than show an agent that is not
there.

**Remote** is a revier on another machine, not a runtime: it answers with the
survey the core produces, and lists, opens and focuses nothing here
(decisions/0040). The core lays its answer over the local survey of the projects
that live there. The panels that show a link's agents are this machine's
runtime's (decisions/0084).

**KeyBinder** reads and writes the desktop's shortcut store, which is not the
window host's tool even on one desktop.

**TermKeys** reads and writes the terminal's keys: a file revier owns whole,
and one include of it in the terminal's own configuration. It is not
**KeyBinder**: that store is shared with other programs, and taking a key there
displaces one of theirs; a terminal key opens a tab beside the window it was
pressed in, or closes that window's tab. It is not the **View** either: the
view is the terminal's remote control, this is its configuration file.

**WindowRules** reads and writes the window host's placement rules, of which
revier owns one file whole, the popup's. It is not the **Window host**:
the host acts on a window that exists, a rule on a window before it is drawn.

**ShellPanel** reads, installs and removes revier's extension of the desktop
shell's top bar: a button that shows how many agents are in each state, and
opens the popup. revier owns the extension's files whole. It
also adds and removes revier's entry in the shell's list of enabled
extensions, a setting the user shares, and changes no other entry. It is
not the **Window host**, which acts on windows, nor **KeyBinder**: the button
is code the shell runs, and a shell reads such code when the session starts,
so the port also says whether the running shell has read it, and which
copy. What the button reads is [product.md](product.md#surface)'s. The
same extension keeps the shell's "is ready" notices off while a curtain is
up, with no call from revier (decisions/0212).

Four things that look like ports and are not:

- **The store.** Projects are TOML files on disk. There is no second storage
  backend planned, so it is a package, not an interface.
- **Output format.** JSON output is a renderer over the same survey the TUI
  reads. A format is not a port.
- **Matching.** The core matches instances against realizations. Putting it
  behind the port would duplicate it in every adapter and let two adapters
  disagree about what a match means.
- **Logging.** It names no tool, so the core logs directly.

## Where the work happens

The core owns everything that is not tool-specific, and an adapter holds no
policy:

- **Preparation.** Templates are rendered once, at load, so no adapter sees a
  template and no refresh renders.
- **Matching.** The runtime lists its instances and the window host its
  windows, each at a cost that does not grow with the project count; the core
  matches them against every project locally. A runtime target matches what
  the runtime reports of an instance, since a title the view gives a window is
  no fact of the runtime's.
- **Resolution.** When both realizations of a target are available, the core
  picks: the target's own preference, otherwise the window host. A separate
  window is what a desktop user expects; one line of config overrides it.
- **Toggle-back.** A press on a target that already has the focus goes to the
  project's home instead, so a key is a round trip and not a one-way jump. The
  view, or the window host for an OS window, says what has the focus.
- **Command targets.** The core runs a command target's command through a
  runner the wiring supplies, and focuses nothing: the command does. The
  command signals nothing, so the core judges the toggle on the run it
  recorded, not on an instance.
- **Focus after open.** The runtime starts and the view shows, and some views
  focus what they show and some do not, so the core focuses on the run path.
  Without it the raise half of run-or-raise holds only by accident of the view.
- **Raising a terminal's OS window.** A terminal on Wayland cannot raise
  itself, so the core raises a view's OS window through the window host. A view
  whose windows are on another machine raises them itself.
- **A view that is gone.** Under hc the runtime outlives the view, so
  run-or-raise on a live instance that no view shows opens a view over its
  terminals and starts nothing, as a restore that finds it running does. That
  window is one revier starts, so it is placed as a launch's. It lands where
  the person left it: on the panel that had the focus last, as the view
  recalls it (decisions/0216).
- **The popup's second press.** The popup's surface listens on a socket of its
  own, and the press finds the popup through the window host, by its class.
  No runtime is asked, so the popup works under every runtime. A target key
  pressed over the popup goes over that socket too (decisions/0221). The same
  socket carries a press that names an agent or a project to open on, for a
  caller that stands for an agent the focused window does not name; the
  surface finds the agent on its own survey, so the press pays for none.

Each process settles its own working directory before it starts anything. A
panel starts in the directory its spec names, and a view starts the window
that shows it in the panel's directory, so what the terminal itself opens
beside it starts there too.

## Adapter selection

Each adapter reports whether it can work in the current environment. An
adapter the config names and that cannot work is an error, because the user
asked for it by name. Otherwise the first adapter in the preference list that
can work is chosen. A prototype adapter stays out of that list, so it runs
only where the config names it. A run for another machine's desktop has the relay as its view and
no window host, whatever the lists say. Else the view is selected after the
runtime, by a list of its own; left out, it is the runtime's own view, as
under kitty, then kitty where it can show the runtime, else none, as under
hc. The list is the view's own because a default alone could
not keep hc unshown on a machine where kitty works, nor say which view a
headless test runs over. With no window host the core runs without one, and
window-only targets report as unavailable rather than failing at the
keystroke.

The host that lists what a link on another machine started here is not
selected. It is wired beside whichever runtime was, because it holds what no
runtime does, and no target resolves to it (decisions/0084).

## Package layout

Where each package sits is the [Layout table](../OVERVIEW.md#layout).

`pkg/revier` is public because an out-of-tree adapter must import the ports.
Everything else is internal, so the public surface stays small and stable. Go
convention puts an interface in the package that consumes it; this project
overrides that convention because the ports are a product feature, and adapter
authors need one obvious import path.

Every adapter is constructed explicitly in one place, not registered when
its package loads. Explicit wiring is greppable, and it makes the set of
compiled-in adapters one readable list.
