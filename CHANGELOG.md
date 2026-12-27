# Changelog

What changed in each release, written for whoever runs `revier`. This is the
history readable from a checkout with no network.

Each section is also the text of its release on the
[GitHub Releases](https://github.com/hk9890/revier/releases) page.

## v0.48.1

This release corrects the advice that revier gives for a revoked or a changed ssh
host key, and four faults of the TUI.

- **Action required: after the upgrade, quit the popup with ctrl+c and open it
  again.** Until then it runs the old release.
- **revier no longer tells you to accept the revoked ssh host key of a machine.** It
  said `host key not known` and told you to run ssh once to accept it. It now says
  that the key is revoked, or that ssh cannot read its file of revoked host keys. A
  changed key got the same wrong advice where your ssh configuration has
  `LogLevel FATAL`, and is now named as changed.
- With `LogLevel FATAL`, revier still gives that wrong advice for a jump host: for a
  changed key, a revoked key, and a file of revoked host keys that ssh cannot read.
  Read what ssh says before you accept a key.
- Where your ssh configuration has a quiet `LogLevel`, revier now still says why the
  connection to a machine failed. It could show only the exit status. A failure at a
  jump host can still have no reason.
- **In the agent list, when you type the whole name of a project, the cursor goes to
  an agent of that project.** With the projects `web` and `web-admin`, a search for
  `web` could put the cursor on an agent of `web-admin`, and Enter then opened the
  wrong project.
- **A restore that you cancel also says what it skipped, with the reason, and which
  targets did not open.** It names the first ones and counts the rest, and alt+l has
  the reason why a target did not open. It said only how many targets it did not
  reach.
- The footer offers `del` on a target only where `del` closes that target. It also
  offered it on a stopped or an invalid target of an open project, where `del` only
  said that nothing is open.
- When you add a project, the step that chooses the folder says at once why it
  refuses one, such as a folder that is another project already. It said that Enter
  adds the project, and only Enter then refused it. A folder that is there already,
  but has no git remote `origin` that revier can use, is still refused only after
  Enter, where a shared target in `config.toml` needs the git URL.
- When a folder is refused because of such a target, the screen also says that a
  change of `config.toml` can make Enter work. It named only the field.

## v0.48.0

This release closes the gaps that a full test of the TUI found. A shutdown closes
every project also when hc is slow, a failure says why, and
`revier setup install` takes the key of a deleted target off the desktop.

- **Action required: after the upgrade, quit the popup with ctrl+c and open it
  again.** Until then it runs the old release.
- **Action required where you deleted a target, or cleared its `key`: run
  `revier setup install` once.** It now removes the desktop shortcut that was left
  over. Before, the old key still ran revier, and no other program got it: the key
  of a deleted target failed, and a key you had cleared still opened its target.
  A shortcut you made yourself stays. While a part of the configuration does not
  load, the install removes none and says which part.
- **Action required where a target has the same key as the popup: run
  `revier doctor`, give one of the two another key, then run
  `revier setup install`.** With such a clash, the install writes no desktop key.
  Doctor now names it, and the project and config screens refuse it.
- **Action required in a script that uses one of these:**
  - `revier setup install` exits 4 when `config.toml` has a terminal key that revier
    refuses. Correct the key, or set it to an empty string to have none. Before, the
    install left the key out and reported success.
  - `revier doctor` exits 1 when a target has the key of the popup. It exited 0 and
    did not name the clash.
  - `revier setup install --json` also lists the shortcuts that no target wants, with
    an empty `target` and the action `remove`, or `keep` with the reason in `kept`.
    There and in `revier setup status --json`, a terminal key that revier refuses has
    a row with the status `refused` and the reason in `refused`. It had no row.

**Shutdown, save and restore**

- **A full shutdown closes every project, also when hc is slow.** With many open
  projects, it could leave the last ones open with `i/o timeout`, and a second
  shutdown then saved a session of only those.
- **A session save names the agents that have no conversation id**, in the TUI and
  on the command line. A restore cannot continue their conversation, so you can
  find them before a reboot. The TUI ends a long list with how many more there are,
  and `revier session save` names all. A terminal too small for the pane names no agent: its
  footer says that not every conversation was saved.
- The start dialog names the projects of the session it offers, also on a terminal
  too narrow for the pane.
- A restore no longer asks first when only a window, such as an editor, is open.
- While hc does not answer, a long plan of a restore says `unknown` also for a
  project that it shows on one line. It said that the restore opens the project, also
  when it ran.
- At the start of a restore, the curtain says that revier surveys what is open. It
  showed `0 / 0`.
- At the end of a restore or a shutdown, the curtain keeps its last picture until it
  closes. An empty black screen could show for a moment.
- While a close that failed checks what is still open, the TUI says so. It said
  `nothing to wait for`.

**Pause and close**

- The plan of a pause says `ask`, `skip` or `keep` for each agent, and counts the
  agents it skips. It said `paused` for agents that nobody paused, and told
  you to stop an agent yourself that already waited for you.
- The question before the pause of one agent names the agent: its harness, what it
  is on and its project. Where the line has room, the question before a pause or a
  close shows the whole title.

**Project list and pane**

- **The footer says why something failed**, and no longer only what and where. alt+l
  still has the full error.
- A project that is cloned, and one that takes a moment to open, shows a spinner in
  place of its mark. The row of the target in the pane says `opening`.
- **A quit during a clone warns first.** The first ctrl+c, or Esc where it quits,
  says that a quit cancels the clone, and the second quits. No process of git stays
  behind. In the popup, Esc still only hides it, and the clone goes on.
- The pane shows the whole message of a program that waits for you, such as the
  question of terraform. It was cut to one line.
- The agent pane says when the prompt cache goes cold and how many tokens the
  conversation holds.
- An agent's terminal that you scrolled up says `↓ more` in its last line: it does
  not follow the agent until you scroll back to its end.
- The project pane shows the agent's terminal only where at least 8 rows are left
  for it. In a lower window, alt+space shows the terminal of the agent.
- The wheel over the pane reaches its last line also while the cursor is on a row
  far above. The next key brings that row back into view, and Enter and del do only
  that: press them again to open or close it.
- On a wide terminal, the pane shows the last line of the agent's terminal also when
  the project's own text is longer than the pane. `↓ more` hid that line.
- In a narrow pane, a `[[status]]` at `project-line` takes the place of
  `edit alt+e` when only one of them fits. The status went with no sign.
- On a narrow terminal, a double click on `↓ more` in the pane no longer opens the
  agent hidden under it. A project whose file does not load shows the reason on its
  second line.
- The filter button at the end of the query line shows its key, alt+f, where it has
  room. The footer of a project then leaves that key out.
- With no project configured, the TUI names alt+n, which adds one.
- The help says that Esc clears the query. It said `clear the filter`, but Esc does
  not change the tag filter.

**Forms, config and filter screens**

- **A click in the form of a target goes to the field you click.** It did nothing.
- **alt+s saves a target from every row of its form.** On the row of a panel, Enter
  opens the panel, and the only way out that the footer named was Esc,
  which dropped the target.
- On a narrow terminal, the footer of a panel's form shows Enter, which keeps the
  panel. It left that key out and showed Esc, which drops the change.
- **The TUI refuses a plain key, such as `x` or `enter`, as the trigger key or the
  key of a target.** The desktop would take it from every program. Add ctrl, alt or
  super, or take a function key. A configuration that holds such a key still loads.
- After you change a key, or delete a target or a project whose key no other project
  uses, the TUI names `revier setup install`, which puts the change on the desktop.
- ctrl+v in a form gives up after two seconds when the clipboard does not answer, as
  on GNOME in a plain terminal, and names ctrl+shift+v. It hung in silence.
- The form of a target is easier to read: its parts have headings, and a blank line
  ends it.
- The new screen says which line is the project file and which targets the project
  gets. The path of the file read as the project's folder. On a short terminal, it
  says `↓ more` while more folders are below.
- The config screen tells several problems of `config.toml` apart, and lists your
  tag keys in the order of `tags.md`. alt+c closes it.
- The footer of the filter screen names alt+s `save default`. After the press, it
  says that the default filter was saved, or that there is none now.
- When you delete the last target of a file, the file keeps its final newline. A
  target that a script appended then broke the file.

**Commands and logs**

- When the command of a panel exits at once or does not start, the error gives the
  reason before the command.
- `revier setup install` no longer writes over a shortcut of revier's that you gave
  another command and another key. It adds a new one for the target.
- `revier setup status` says that `revier setup install` removes the `ORPHANED` keys
  it wrote, and names `trigger_key` where the key of the popup and of a target clash.
  `revier setup status` and `revier setup install` list a terminal key that revier
  refuses, with the reason. `revier setup install --dry-run` says of each part of a
  change that it would happen.
- On a terminal of 60 to 80 columns, the logs screen keeps room for the error of each
  row. The row of a project file that does not load starts with the reason, not with
  the path of the file. An opened line shows its error first.

**Other machines**

- **Esc on the machine list goes back to the machine you came from.** After alt+r on
  another machine, Esc showed this machine, and the next key acted on its projects.
  To come back to this machine, press Enter on its row. alt+r closes the list too.
- A window of another machine whose connection is lost says that Enter tries again
  at once.
- The popup on another machine no longer names the trigger key of that machine,
  which did nothing on your desktop. The help there leaves out the desktop keys of
  that machine too.

**Colours and look**

- The popup has a thin line at its edge, so you see where it ends over a dark
  window. It needs kitty 0.51.1 or later.
- **`catppuccin-latte` can be read in a terminal with a dark background.** revier
  sets the terminal's background to the light one of the theme while it runs. The
  other three themes need a dark terminal.
- A path or a key hint no longer gets paler under the pointer.
- In kitty, the folder icon of a project keeps its size after you open a target. It
  shrank to half.
- When the command of a status fails, the dots between its values are dimmed with
  the values.

## v0.47.0

This release goes over the pages of the TUI again. The footer leaves out keys that
do nothing on the row, and a question no longer comes up late, over what you do
now. While hc restarts, your open projects no longer show as closed.

- **Action required: after the upgrade, quit the popup with ctrl+c and open it
  again.** Until then it runs the old release.
- **Action required: run `revier doctor` once.** revier now refuses a desktop key,
  the `key` of a target or `trigger_key`, that is no key name, such as
  `ctrl-shift-nope`. Before, it took any word, and the desktop did nothing with
  it. It does not check the names of the terminal keys. Doctor names the file, the
  target and the key, and says how to correct it. Until then that target stops.
  When it is the home target, the workspace does not open. When the key is in a
  shared target of `config.toml`, revier also makes no new project.
  `revier setup install` and `revier setup status` refuse a misspelled
  `trigger_key`. `revier setup uninstall` still removes a shortcut that an older
  revier installed for such a key.
- **Action required where a key of `[terminal]` or `[[agent]]` in `config.toml` is
  on Print or on a media key: run `revier setup install` once.** Such a key did
  nothing, unless you wrote it with kitty's name, such as `print_screen`. A map
  of your own in `kitty.conf` on Print or on a media key needs kitty's name too,
  where revier has the key.
- **Action required where a terminal key is one of these two: choose another key,
  then run `revier setup install`.** revier now refuses a key on the double quote,
  and a key that another key of revier has under a second name, such as `[` and
  `left_bracket`. A key with a name of kitty's, such as `left_bracket`, no longer
  reads as missing in `revier setup status` after an install.
- **Action required: run `revier setup refresh`, then log out and in, where you
  use the top-bar button.** With many status segments, or a few long ones, the
  bar cut all of them. The icons and the meters now grow with the text size of the
  desktop.
- **Action required in a script that uses one of these:**
  - `revier session restore` exits 1 when ctrl+c left targets that it did not
    open. It exited 0.
  - The line of `revier shutdown` that counts reads `2 targets closed` in place of
    `closed 2, 0 still open`. The word is `agents` with `--agents`, or `steps`
    where one tab held more than one agent. A target that closes with its agents
    counts as one target. What is still open, failed or was not reached follows
    only where there is some, as `1 target closed · 1 still open`. The exit codes
    are the same.
  - `revier agent wait` with a `--timeout` over 8 seconds exits 1 after 8 seconds
    when hc already hangs as the command starts. It exited 2 at the end of the timeout.
  - `revier session save` with nothing to save prints
    `nothing is open to save; no session saved`. It printed
    `nothing is open; no session saved`. The exit code is still 0.

**When hc does not answer**

- **While hc restarts, as in an update, your open projects no longer show as
  closed.** revier opens no workspace until hc is back. When hc's core crashed and
  stays away, the footer names the command that starts it: `hc server start`.
- **A command that needs hc fails after 8 seconds when hc hangs.** It waited for
  up to a minute. A `revier agent wait` that runs already goes on until its
  `--timeout`, and without one for 10 seconds. In the TUI, a close and a shutdown
  say so after at most 10 seconds.
- The footer of the project list and of the agent list says in words that hc or
  the window host does not answer, and a key press brings the keys back. A raw
  error covered the keys of every screen.
- `revier agent wait` with a short `--timeout` says that hc did not answer, when
  hc was silent for the last 2 seconds or more. It gave the old status.

**Close, shutdown, save and restore**

- **del and alt+del no longer ask late.** The footer says at once which hosts they
  wait for. When you press a key, click or scroll before the answer, revier drops
  the question, and says that nothing was closed or deleted. The question could
  come up over what you did next, with the cursor on Close. A close that asks
  nothing still runs.
- **A full shutdown that could not close everything is no longer remembered.**
  revier stays open and shows what is left, and the next start does not offer to
  restore projects that still run. A workspace that an agent started, and that you
  did not go to, does not count.
- The result of a shutdown says what it closed, as `closed 6 targets`, and of
  which project, or that you cancelled it. A narrow terminal also names what is
  left open. When a close fails, the footer names alt+l, and the logs screen has
  the reason.
- After "Pick another session" on the start dialog, Esc goes back to the dialog.
  It went to the project list. After an end without a shutdown, the dialog says
  that its time is when what was open last changed. It read as the time of the
  end. After such an end, the next start also offers the session again when you
  quit from the list of other sessions. It did not. The dialog no longer shows the error of an earlier restore.
- The footer of a question names what Enter does on the row, such as `enter back`
  on Cancel. On a short terminal, Enter runs no choice that you cannot see.
- **After a restore, the cursor is on a project of that session, and no query is
  on.** A query you typed before, a tag filter or the agent list could leave the
  cursor on another project, and Enter opened that one.
- After a restore, the popup no longer shows for a moment that the projects are
  stopped. The curtain names the project and the conversation of each agent that
  the restore skipped, and keeps a margin to the edges of the screen. A restore
  that only left a running project as it was no longer says that it finished with
  problems.
- The save screen leaves out a project that has only a window open, such as an
  editor: a session does not record it. What a save could not record stands under
  `Not recorded`, as a warning. It stood in red under `Saved`.
- The shutdown question no longer says that alt+p pauses every agent it counts: a
  pause skips an agent that waits for you.
- The footer names a session that you save or restore by its name, not by its ID.
- The spinner of a working agent turns in the plans too. On a narrow terminal, the
  questions and their plans keep the names, the counts and what closes in view.

**Agents and commands**

- **Nothing starts in what a clone that did not finish left.** An agent could
  start there with files missing. The command now says what to do: remove the
  directory to clone again, or run `git reset` in it to keep it.
- `revier guide` now tells the agent that leads others that a project it opened
  stays open, with the agent of its layout, and to name that project to you.
- In the agent list, the cursor stays on the agent you found when you delete the
  query. It went to another agent.
- A box on an agent's screen, such as a question, keeps its form in a pane
  narrower than the box. A long address breaks between its parts.
- Without Claude Code, the window of alt+a says so and closes with one Enter. It
  asked for Enter twice.

**Project list**

- **The list selects the project whose name you type.** An open project that only
  held the same letters could take the cursor, and Enter opened the wrong one.
  When the tag filter hides what you type, the list says so.
- A project you add with alt+n is under the cursor, also when a query was on. The
  next Enter could open another project. Its targets read `surveying` until revier
  has looked for them, and no longer "No targets.". Until then alt+del is refused:
  it could delete the project file while hc did not answer.
- The popup opens on the right project the first time you raise it over a project
  that you just added. `revier popup --agent` with a value that no open agent has
  says that it takes a session or an address.
- The footer says `clone and open` where Enter clones, and the keys stay while a
  clone runs. It offers no close, edit or delete where there is nothing to close
  or no file. While another revier clones the project, Enter says so. It said only
  that it failed.
- A narrow terminal keeps Esc in the footer of every screen. With an error too
  long for it, the footer names alt+l, which shows the error whole.
- A key press clears an error on the pause and restore questions. It stayed, and
  hid the keys.
- A target that nothing here can open says so in a short sentence, such as
  `editor of shop: no window host can open it`, on the command line too. alt+e on
  the built-in project says why it opens nothing.
- The list no longer jumps when you first resize the terminal. When the terminal
  grows again, the projects above the cursor come back.

**Project, new, config and filter screens**

- **ctrl+v in a form pastes into the field you are in.** It went into the query of
  the project list. Tab after a paste into a tag field no longer ends the TUI.
- **alt+d on the second of two shared targets with one name deletes that one, also
  where the two differ only in what is wrong with them.** It deleted the first
  there, and an edit of the second changed the first.
- **The new screen promises a project file only where Enter writes one**, and else
  says why. When the shared targets in `config.toml` can make no new project, it
  and `revier new` name the target and what to declare. The folders take a click
  and the wheel.
- The project screen scrolls with the wheel. It closes when another program
  removed the project file. On the config screen, a double click after a turn of
  the wheel opens the row you clicked. It opened the one beside it.
- In the form of a target, Tab goes round from the last field to the first, and a
  field of a shared target with no value says `none`. A long key no longer runs
  into the name of the target.
- The config screen shows the theme, the glyphs and the trigger key that
  `config.toml` holds now. A click on ‹ or › steps the theme and the glyphs. An
  empty trigger key is the default. It was refused.
- When `config.toml` changed while you edited a shared target, the config screen
  reads it again and asks for no restart. Your edit is kept, unless that target
  changed too.
- A description you type stays on its tag when the files change meanwhile. It
  could move to another tag. The config screen names `tags.md` as the file it
  writes a description to, where it said `config.toml`. A long tag value has
  more room. The screen says when `[hosts]` in `config.toml` sets the window host.
- The filter screen marks the place of an error also in a long expression, and
  shows the tags of the part before it. alt+x under a search with no result no
  longer changes the filter. A tag with an empty value shows as `""`. In a narrow
  window, the screen says which tag key is open and that tab opens the next one.
- The help lists the keys of the project, new and config screens. A text that goes
  on below the terminal says `↓ more`.

**Other machines**

- On another machine shown with alt+r, the footer says `back to <your machine>`
  for ctrl+c, and in a terminal `back` for Esc, once both have this release. It
  said `quit`. The keys do what they did.
- The machine list no longer says that a machine does not answer when the fault is
  on your own desktop. The footer says what is wrong here. The list no longer
  offers `remove` on your own machine, where it did nothing.
- The reason for a machine that does not answer names the port that ssh tried, and
  the jump host where that one gave no answer. It said port 22 for every host.
- For a machine with no revier, the reason says to install it or to set PATH in
  the profile of the login shell. When two reviers do not match, it names the
  machine to update.

**Colours, mouse and copy**

- The selected row is easier to read, but not in 16 colours with a dark theme. In a
  dark theme with 256 or 16 colours, the row under the pointer no longer looks
  selected. The rows of the machines, sessions and logs
  screens and the query fields light up under the pointer too.
- With `catppuccin-latte`, the selected row can be read in 16 colours, and the
  warning, idle and done colours are darker in true colour. With `catppuccin-frappe` in true
  colour, paths and key hints are easier to read. With `NO_COLOR`, a status whose
  command failed is faint.
- The logs screen marks an error with another sign than a warning, and names the
  press that failed, such as `open failed`.
- A drag copies no border of the pane and no copy button, and takes a wide
  character, such as a Japanese one, whole.

## v0.46.0

This release goes over every page of the TUI. What it says about your projects,
your agents and a shutdown is now true in the cases where it was not, and names,
reasons and keys no longer get lost on the way to the screen. One agent can now
lead others in all your projects.

- **Action required: after the upgrade, quit the popup with ctrl+c and open it
  again.** Until then it runs the old release.
- **Action required: run `revier setup refresh`, then log out and in, where you
  use the top-bar button.** With little room, the button covered the clock. It
  now leaves out the words of the agent states, and then the last status
  segments.
- **Action required where a script closes agents:** `revier agent close` refuses
  an agent whose status is `unknown`, as that agent can be working. Look at it
  with `revier agent read <agent> --screen`, then add `--force`. It also no
  longer closes the panel of an agent that has ended: press Enter in that panel.

**One agent leads others**

- **`revier agent new --no-focus` works for every project.** One that is not open
  starts with no window and takes no focus, and your next press shows it. A
  missing checkout is cloned first from its `git_url`. git asks for nothing
  there: where it needs a password, the command fails, and `revier open` in a
  terminal lets it ask. Before, the command refused both.
- An agent started like this leaves the offer to restore your last session in
  place. A restore does not resume a saved conversation in a project that runs
  already: the plan in the TUI and `revier session restore` name it.
- `revier guide` tells an agent how to lead others: start them, wait for the
  first that needs something, read its answer and close it. Tell your agent to
  use revier, and name the projects.
- **`revier agent wait` takes several agents.** It ends on the first that reaches
  the status and prints its address in front, as `docs:home:11 done`. An agent
  that ends during the wait gives `gone` in place of a status.
- **`revier list --agents --json` gives the `message` of each agent**: its result,
  what it waits for, or the step it is on, in one line. It is empty when the
  agent sent none.
- Two clones of one checkout no longer run at the same time, and nothing starts
  in a checkout while a clone still fills it. A second command waits for the
  clone. Enter in the TUI fails meanwhile: press it again after the clone.

**Shutdown, save and restore**

- **A shutdown that you stop with ctrl+c says what it closed.** It said
  "closed 0" and named every closed project "still open", in the TUI and in
  `revier shutdown`. What was still closing at that moment is named as such.
- **A restore says what it skipped, and why**: the projects whose file is gone,
  the targets that cannot open here, and the agents it did not start. It ended
  with no message, as if all were back. The popup's curtain stays up in that
  case.
- **Quitting while a session is saved no longer loses the session.** ctrl+c, and
  Esc where it quits, wait for the save. A second ctrl+c quits at once. When the
  save fails, the TUI stays open and says why.
- **The confirm of a shutdown or a close follows your agents while it stands.**
  When one starts to work, it is counted and the cursor goes to Cancel.
- A plan that is too long for the pane always shows the projects with an agent
  that works or needs you, and those that are skipped. What it leaves out is
  counted, as `15 more projects · 2 working`.
- A running shutdown names the project it closes, as
  `closing 9 of 20: shop home`.
- The choices of the shutdown, pause and restore questions and of the start
  dialog take the mouse: a click selects, a double click acts as Enter.
- One long session name no longer hides why the other sessions were saved and
  what they hold.
- The curtain of a full shutdown or a restore no longer starts in the top left
  corner and jumps to the centre.

**When hc does not answer**

- **Your open projects no longer read as stopped.** They have no mark and the
  status `unknown`, and no project changes its place in the list. The agent list
  says that hc does not answer, and a restore asks first. `revier list` shows
  `unknown` too, where it showed `-`: a script that reads the STATE column meets
  this new word.
- **The shutdown, del and a save no longer say that nothing is open.** Each says
  that hc does not answer, and closes, deletes and saves nothing.
- **del on the agent list no longer closes another agent than the one you chose.**
  When hc missed one answer, the cursor was on another agent after it.

**Agents**

- **An agent that ended or crashed no longer counts as idle** while its window
  waits for Enter. This was wrong for every agent but Claude Code.
  `revier agent wait` on it alone fails at once, and `revier agent read --screen` with
  its whole address still prints what it left.
- **Typing on the agent list selects the agent whose title, project or worktree
  holds what you typed.** Enter and del could act on another agent that only
  held the same letters.
- A window whose agent or tool ended shows its output once, with its colours. It
  stood there twice, the second time with the first line shifted to the right. An
  Enter you type as soon as the window asks for it now closes it. It was lost.
- An agent title with a keycap emoji such as 1️⃣ no longer breaks the layout of
  the whole screen.
- `revier agent wait` goes on while hc restarts, as in an update. It said that
  the agent was gone. When hc stays away, a wait without `--timeout` fails after
  10 seconds. It also no longer takes an agent that a wrapper script starts for
  ended between two programs of the script.

**Project list and screens**

- **A double click on `sessions` in the top line no longer opens the shutdown of
  every project.** Each button of the line runs alone now.
- Two targets whose names start alike no longer read the same in the pane and in
  the plans. The names show whole where there is room, and else keep the part
  that differs.
- The project screen and the config screen mark a target whose configuration is
  wrong as `invalid` and say why. Before, only `revier doctor` did. A target
  that starts nothing no longer shows an empty `runtime:`.
- The project screen and the default filter on the config screen show what
  another program wrote to the file while they were open. Enter could write the
  old value over the new one.
- A value the project screen refuses says why in the footer, where the path of
  the project file filled the line.
- An error on the project, config and new-project screens goes at the next key
  press. It stayed under a value you had corrected.
- While you type the default filter, the config screen says where it does not
  parse on an 80-column terminal too.
- pgup, pgdown, home and end work on the config, project and sessions screens.
- A project you found by a query and renamed stays in the list, under the cursor.
- A pasted line that ends in a newline no longer leaves a space at the end of a
  query or a tag's value.
- A click on the blank line under the last row of a list does nothing. It
  selected a row that was not on the screen.
- The error of a target that failed stays until the next key. It went when
  another target ended well.
- When you close an editor with unsaved text with del, the footer says that it
  may ask to save, and Enter shows it.
- The logs screen says when it could not read the log. It said that nothing went
  wrong.
- A mouse drag that the terminal reports above the screen no longer ends the TUI.
- Blocked and failed agents and critical statuses are red again in terminals with
  16 or 256 colours, as over ssh. In 16 colours, the letters that match a query
  are underlined and no longer red.

**Other machines**

- **The machine list no longer advises you to accept a host key that has
  changed.** It says that the key is not the one this machine knows, and to read
  what `ssh <machine>` says.
- **Every screen of another machine shows that machine's name at the top left**,
  also the shutdown confirm. A long name is cut, so the buttons after it stay.
- While revier connects to a machine, it shows a page in your theme, and Esc goes
  back to the list. The keys you typed stood on the screen, and Esc did nothing.
- After you showed another machine and quit, your terminal shows what it showed
  before revier. It was cleared.
- A machine whose revier refuses to be shown here reads `revier failed` or
  `no revier` after Enter. It read `does not answer`.
- In a terminal too narrow for the pane, the machine list says under its rows why
  a machine does not answer, or that its version differs.

## v0.45.0

This release makes revier smaller. hc runs every workspace and kitty only shows
them, and links, actions and attached windows are gone. The steps below take you
over; step 1 to 3 use the old release.

1. **Action required: close the workspace of each link**, and each tab of one
   that you moved to another window. revier no longer knows those windows after
   the update, and you close what is still open by hand.
2. **Action required where your workspaces run in kitty: run
   `revier session save`, then `revier shutdown`.** The new release does not
   see a workspace that still runs in kitty. Such a window has the title of the
   new one: close it by hand.
3. **Action required: quit the popup with ctrl+c.** A popup left open runs the
   old release, and a restore from it opens your workspaces in kitty.
4. **Action required: install hc 0.1.23 as `herdr-core` on your PATH**
   (https://github.com/herdrdev/herdr-core). Without it no workspace opens: each
   command that needs one says what is missing, and the TUI still opens.
5. **Action required: update revier**, here and on each machine that has a link
   to this one. The link of an older revier there opens an error in place of its
   agent and its shell.
6. Run `revier session restore` where you did step 2, and open the popup again.
7. **Action required: run `revier doctor`, and change each file it names:**
   - Delete each project file with a `[remote]` table. Its row stays in the
     list as one that does not load, and alt+d on it deletes the file. Nothing
     on the other machine changes.
   - A target or a command that reads `{{.Remote}}` outside
     `[target.remote.window]`, or `{{.Label}}` anywhere, is refused. Remove a
     test such as `{{if .Remote}}` and keep its part for a project here, and
     write `{{.Name}}` for `{{.Label}}`.
   - Delete the `[[action]]` tables and the `runtime` line under `[hosts]`.
     They do nothing, and the file loads with them.

What is gone, and what to use:

- **Action required where you used links: work on the other machine with alt+r
  or `revier --on <machine>`.** `revier link` and alt+k on the machine list are
  gone: `revier --on <machine> list` prints the projects of a machine.
  `revier open <project>@<machine>` is refused and prints the command to run.
- **Action required where you used actions: `[[action]]` and `revier run` are
  gone.** For a command that shows something you reach with a key, write a
  target with a `[target.command]`, as the guide's page "Configuration" says.
  Run a sync, a copy or another one-off in a shell, or in every project with
  `revier each`. The key of the action is free for a target.
- **Action required where you used `revier attach`: it is gone, and so are the
  attached windows under a project.** Give the project a target whose `match`
  finds the window: it can have a key, and it finds the window again after a
  restart. A new window that no target describes is no longer added to the
  project you are in.
- **Action required where you worked in kitty alone: the close button of a
  workspace's window ends no program, and a split that kitty opens itself is no
  part of the workspace.** ctrl+shift+q ends a tab with its programs. The hc page
  of the user guide has two keys to split and to close one panel, and lists what
  hc does not do.
- **Action required where your `rules.json` still holds the popup rules that
  revier 0.28 wrote, or the overlay rule its guide showed: remove them.**
  `revier setup install` no longer does. They win over revier's own rules, and
  `revier setup status` names each one with its index for `wctl rules remove`:
  start with the highest, because each removal moves the later rules down.
- **Action required with a `wctl` older than 0.24.0: upgrade it.** `revier setup
  status` and `revier setup uninstall` skip the popup rules with it, as install
  did before.

**Action required in a script that uses one of these:**

- `revier agent prompt` no longer exits with status 8.
- `revier events` has no `--local`, and prints what this machine recorded, as
  `--local` did. Its lines have no `host`, `link` and `host_project`, and
  revier writes no `action` line any more. For another machine, run
  `revier --on <machine> events`.
- `revier list` has no `--conversations`: `revier list --agents --json` names
  the conversation of each agent as `session`. The JSON has no `remote`,
  `host_path`, `unreachable`, `conversation` and `attached`. For another
  machine, run `revier --on <machine> list --json`.
- `revier setup status --json` and `revier setup install --json` have no
  `legacy`, `moved`, `removed` and `raw` in the popup rules.
- A status command no longer gets `REVIER_PROJECT_HOST`: every project is on the
  machine the command runs on.

What changed:

- **Your agents keep running when you close kitty, or when it crashes.** This
  now holds for every workspace.
- **Text you typed in an agent and did not send goes out together with the
  prompt of `revier agent prompt` and the message of `revier pause`**, as it did
  with hc before. A pause no longer passes over such an agent.
- **The pane shows an agent's screen as plain text, and the wheel scrolls over
  the screen alone**, as it did with hc before.
  `revier agent read --screen --lines` prints lines of the screen, not of the
  scrollback.
- **`revier session save`, `revier shutdown` and `revier pause` fail when hc
  does not answer.** They said that nothing is open. A plain
  `revier session restore`, and `revier session list` after revier ended with no
  shutdown, fail too: they cannot tell which session to open. A restore in the
  TUI stops with the reason, and the next start offers the session again.
- **After a restore, a TUI in a terminal window of your own no longer comes to
  the front.** The popup still does.
- **alt+d on the machine list no longer asks before it removes a machine.**
- **`revier state` shows no attached window, also for a time before the
  update**, and every agent that `revier list --agents` prints has an address.
- **The config screen (alt+c) offers no runtime and no actions.**
- **A command on a project whose file does not load says why.** `revier go`,
  `revier agent` and a restore said that a target or an agent panel is missing.
- **`revier each` no longer runs its command for a project file that does not
  parse.** It ran in the directory you started it from. The project is now
  listed as missing.
- **Two quick presses of the popup's key no longer open two popups.** When the
  popup did not run yet, each press started one. Esc in one then hid the
  other, and a press of the key switched the list in the one you did not look
  at. When the popup ran but was hidden, the second of two quick presses could
  be lost, and the popup stayed on the project list.

## v0.44.1

- **The log no longer names a normal end of the work on another machine an
  error.** A window of another machine that you closed, and a visit that you
  left, each wrote an error line. A real failure still does.

## v0.44.0

- **Action required: after the upgrade, quit the popup with ctrl+c and open it
  again.** Until then it runs the old release, without the keys below.
- **Action required: press alt+k on the alt+r screen to link a project.** Enter
  on a machine now shows that machine, see below. The screen is now called
  machines, and lists this machine too.
- **Action required: under hc, close a window with kitty's own close, not with
  hc's detach key.** After the detach key, the window now shows its program
  again at once. The close button of the kitty window still ends no program.
  ctrl+shift+q ends every program in the tab.
- **Work on another machine from the TUI: alt+r lists your machines, and Enter
  shows one in place of this one.** You see its projects, agents and sessions,
  every key does what it does there, and only the windows open here. Each
  window has the machine in its title, as in `workstation: demo`. Both machines
  need this release. The other one needs hc as its runtime and
  `loginctl enable-linger`, and `ssh <machine>` must work without a question.
  The guide's new page "Work on another machine" has the steps.
- **`revier --on <machine> <command>` runs a command with the revier of
  another machine and shows its windows here**, such as
  `revier --on workstation open demo`. With no command it shows the TUI of that
  machine.
- **A window of another machine survives a lost network and a machine that
  slept.** It stays open, its programs run on, and it connects again by itself.
  What you type while it says that the connection is lost is dropped.
- **revier's keys in a window of another machine act on its project.** New
  tabs, agents and splits open on that machine. A `[target.command]` of your
  `config.toml`, such as the page of a repository, runs on the desktop you sit
  at. A key that cannot reach the machine says so over the window.
- **A target can be another program when you sit at another machine.** Give a
  shared target a `[target.remote.runtime]` in `config.toml`, and the editor key
  opens nvim there and your graphical editor at the project's own machine. One
  `config.toml` serves both. A link reads the same table, but runs it on this
  machine: use one of the two for a target.
- **Under hc, the windows stay open when hc restarts, as an update of hc
  does.** Before, every window of every workspace closed. Now each shows its
  programs again once hc is back. What you type until then is dropped. A window
  that was open before this release still closes: before you update hc, close it
  with its close button and open the workspace again.
- **A target you press over ssh no longer makes the desktop forget its window.**
  For a target with both a window and a terminal part, the next press at the
  desktop could then open a second window.

## v0.43.1

- **A kitty key that opens a tab, an agent or a split no longer opens two.**
  When revier's own had opened but its window could not be brought to the
  front, kitty opened one of its own beside it. Under hc, an agent started in
  that second one was in no list and not saved with the session.
- **A new tab or split that cannot be shown no longer runs on unseen.** When
  kitty could not draw it, its programs kept running with no window. Now revier
  ends a tab or split that it cannot give the focus, and the key opens a plain
  kitty tab or split in its place.

## v0.43.0

- **Under hc, ctrl+shift+q takes the tab off the screen at once.** Before, the
  tab stayed until its programs had ended, which took about a second, or five
  in a link whose host did not answer. The programs still get about a second to
  save. Until they have ended, the key closes no other tab of the project.
- **Under hc, a tab can be split with a shell that belongs to the workspace:
  `revier shell new --split`.** A Claude Code you start in the split is listed
  and saved with the session, and ctrl+shift+q closes the split with its tab.
  One in a split that kitty opens itself is still not listed. To put the command
  on ctrl+shift+enter, add the line from the hc page of the user guide to
  `kitty.conf`.
- **`revier panel close` closes one panel and ends its program.** The rest of
  the tab stays. It asks nothing, also while an agent works. Under hc, kitty's
  own close of a window still leaves the program running. The hc page has the
  line that puts the command on ctrl+shift+w.
- **Under hc, a kitty key that opens a split or a tab in the current directory,
  such as `launch --cwd=current`, starts in the directory of the panel.**
  Before, it started in your home directory.
- **Under hc, a tab of kitty's own that is left in a workspace's window no
  longer breaks the workspace.** Before, the next press opened a second window
  of the same title, and every press after it failed. Now the workspace comes
  back in the window that is there.
- **The dialog after a shutdown or an unclean end no longer covers a pause that
  runs.** A second pause started from there ended too early, and ctrl+c then
  quit before the stop message was sent. The next raise of the popup shows the
  dialog.
- **A popup that fails to hide while a pause runs quits only once the pause has
  ended.** Before, it quit at once, and the stop message could stay unsent.
- **A popup raised again right after it was hidden keeps its list up to date.**
  Before, the list could stand still until you left the popup and came back.
- **The filter button stays in its place after "Add a project".** After a
  resize or a look at the logs on that screen, a long query was cut and the
  button was gone until the next resize.
- **Esc from "Add a project" also clears its error.** Before, the error stayed
  in the footer, in the place of the key help, until the next key press.

## v0.42.0

- **Action required: delete `[[probe]]` and `[agent_state]` from
  `config.toml`.** Both stop working: revier runs no probe of yours and reads
  no `apps` list. `revier doctor` names the lines to delete.
- **Action required: start an agent other than Claude Code in an agent tab.**
  Such an agent is now listed only in an agent panel: a panel with
  `kind = "agent"`, or a tab that `revier agent new` or an agent's key
  opens. A Codex or a dtop that you start by hand in a shell tab is gone from
  the agent list, the counts in the TUI and the top bar, and the shutdown
  plan. Claude Code is still an agent in every panel.
- **Action required: a named agent's `key` on ctrl+shift+q is refused.**
  The new close key below holds that chord, and `revier doctor` names the
  agent. Give the agent another key, or set `close_key` under `[terminal]`
  to another chord.
- **Under hc, ctrl+shift+q closes the tab and ends every program in it, the
  agents too, as it does under the kitty runtime.** Before, it closed only
  kitty's tab, and the next press opened the tab again with its programs
  still running. It asks nothing about the programs in hc terminals, also while
  an agent works. A split of kitty's own in the tab closes too, and kitty asks
  about its program where `confirm_os_window_close` says so. Run
  `revier setup install` to write the key. The close button of the kitty
  window still ends no program. To keep kitty's own key, set
  `close_key = ""` under `[terminal]`.
- **Any agent that reports its state with OSC 7501 shows that state in an
  agent panel, with nothing to set.** This includes agents that revier did not
  know before, such as dtop. An agent in an agent panel that has not reported
  yet is `idle`.
- **An agent other than Claude Code shows the name of the program its panel
  runs.** Before, it showed the app that its report named.
- **Outside an agent panel, only Claude Code's own reports set its state.** A
  report that another program sent in the same shell tab no longer does.
- **opencode before 2.1.0 shows `idle`, not `unknown`.** `revier agent
  prompt` no longer refuses it.
- **The agents of a link other than Claude Code are listed again.** This
  holds once the host runs this release, for an agent started after the
  upgrade: an agent that runs since before it is listed once it restarts.
- **A key pressed over a window that no project owns, such as a browser, acts
  on the workspace you used last.** Before, it acted on the project that revier
  acted on last, which could be one you had left long ago. A jump to an agent
  from the popup now also makes its project the current one.
- **The agent pane shows the model of a Claude Code agent** on a `Model` row.
  A switch with `/model` while the agent is at rest shows at once, any other
  change with the agent's next answer.
- **The popup's key opens the popup on the right project over more windows.**
  Before, a popup that ran already kept the row it showed last when the window
  you pressed over was attached to a project, or bound to one of its targets,
  and its title matched no target.
- **The shutdown and close confirm scrolls.** On a terminal too narrow for the
  pane, a plan longer than the screen was cut. Now pgup, pgdown, home, end and
  the mouse wheel move it, and its last line says `↓ more`.
- **A project path with a control character, such as a newline, is refused with
  that reason.** Before, the refusal was a parse error.
- **An unknown subcommand of `revier agent`, `shell`, `session` or `setup` is
  refused in one line** that names the help to read. Before, the whole help
  page came first.
- **A press that waits while another press starts the hc core gives up at its
  own deadline.** Before, it waited as long as that start took.
- **A host tool that hangs, such as `kitten`, `mise` or `systemctl`, ends at
  its deadline and does not outlive revier.**
- **With a relative `XDG_RUNTIME_DIR`, revier no longer makes a `revier`
  directory and an ssh socket below the current directory.** Each call to the
  host then connects on its own.
- **On the curtain of a shutdown or a restore, the waiting and skipped steps
  and the notes are a little brighter.**
- **The log says once, not once per agent, that revier could not read what the
  agents said last**, when every read failed for the same reason.
- **`revier session restore <name>` ends the offer of the last shutdown as it
  starts.** Before, when you stopped it with ctrl+c while it still looked at
  what is open, the next start of the TUI offered the restore again.
- **ctrl+c while `revier session restore <name>` looks at what is open says how
  many targets it did not reach**, and the command exits 0, as when you stop it
  between two targets. Before, it ended with no message.
- **`revier pause`, `revier session restore` and `revier shutdown` take `-n`
  for `--dry-run`**, as `revier each` does.

## v0.41.0

- **Action required: after the upgrade, quit the popup with ctrl+c and open it
  again.** A popup that the old release started stays the old one: it has none
  of the TUI changes below, and it can show a finished agent as idle.
- **Action required: an agent that finished is now `done`, not `idle`, until
  you look at its window.** The state of an agent on this machine that reports
  it to the terminal now always comes from that report, under kitty 0.50 or
  later and under hc. Claude Code 2.1.295 or newer is such an agent.
  - In a script, replace `revier agent wait --until idle` with
    `--until stopped`. A wait for `idle` now runs into its `--timeout`, or
    without one waits until you look at the window. `stopped` also holds for
    the agent of a link, which can still end a turn in `idle`.
  - A script that looks for `idle` in `revier list --json` must take `done`
    too.
  - In the TUI and the top bar, a finished agent counts as waiting for you,
    and its project shows past the tag filter, until you look at its window.
- **Codex, opencode 2.1.0 or later, Qwen Code, Crush, Pi, Kimi Code, Goose and
  MiniMax Code show their state with nothing to set.** revier now always does
  what `source = "program-status"` in `[agent_state]` did, and the setting is
  removed. A file that still has the line loads as before, and `revier doctor`
  names the line in a note. Delete it when every machine that reads the file
  has this release. MiniMax Code has one limit: when you look at its window
  after it finished, it leaves the list until its next report.
- **Under hc, an agent that finished is `idle` again after you look at its
  window.** Before, with `source = "program-status"`, it stayed `done` or
  `error` until its next turn.
- **Action required: `revier agent prompt` has a new exit status, 8.** When the
  input of Claude Code holds text you typed and did not send, revier types
  nothing and exits 8. Before, your words and the prompt went out as one
  message. In a script, prompt again later. `revier pause` leaves such an agent
  working, shows the error in its row and exits 1. Under hc revier cannot see
  your text, and both still go out together.
- **Action required: `revier agent new --resume` fails when it cannot resume.**
  It opens no tab when the conversation is gone, when an agent already holds
  it, when `--resume` is empty, or when the directory `--dir` names is gone
  or, with `--panel`, outside that panel's project. Before, it opened an empty
  agent, put a second agent on the conversation, or, with `--panel`, dropped
  the directory and went on in the project's checkout. In a script, handle the
  failure: use the agent that already holds the conversation, which
  `revier list --agents --json` shows, or leave out `--resume` to start an
  empty agent. For a link, leave out `--dir`: with `--resume` it is now
  refused. Nothing else is checked for a link: its tab opens as before, and the
  agent starts empty when the host cannot resume. With `--panel` in a window
  that is no project's, nothing is resumed and you still get only a warning.
- **Action required: give an `[[action]]` another key when `revier doctor`
  names its key.** A key that the TUI cannot read, such as `XF86Tools`, never
  ran its action, and nothing said so. Now `revier doctor` names it and exits 1.
  `revier run <name>` still runs the action.
- **A prompt no longer stays unsent in the agent's input.** Before, when Claude
  Code was busy, as in a new tab, the text of `revier agent prompt` or
  `revier pause` could wait there until you pressed Enter. revier still holds
  the Enter back when the agent asks something meanwhile, when you type behind
  the text, or when you press ctrl+c. The command then fails and says that the
  text sits unsent: press Enter there, and do not send the prompt again. In
  the TUI, ctrl+c during a pause quits after every agent has its
  message, and a second ctrl+c quits at once.
- **`revier agent prompt` no longer exits 7 for an agent that answered at
  once.** Before, a very short turn of Claude Code counted as no turn, so
  `prompt && wait` stopped with the answer on the screen. For the agent of a
  link this can still happen.
- **One process that uses up the memory no longer ends every agent.** Before,
  when the system killed one process in a kitty workspace for lack of memory,
  all workspaces and their agents closed with it. Now only that process ends.
  This holds from the next time revier starts the kitty of your workspaces.
- **The filter screen chooses tags by key.** The keys are on the left and the
  values of the open key on the right, each with how many projects have it.
  Space chooses a value, alt+x turns a key to "is not", `(not set)` is the
  projects without the key, and typing finds a tag. Two values of one key now
  mean either of them; before, they selected nothing. To type the expression
  yourself, press alt+e.
- **`revier setup refresh` updates the GNOME top-bar button after an upgrade.**
  An upgrade alone leaves the old button installed. The command changes nothing
  else and exits 0 on a machine without GNOME, so a hook can run it: the GNOME
  page of the user guide has the line for mise.
- **`revier guide` prints how an agent or a script uses revier, on one page.**
  `revier help` is now one line per command, with a `*` at each command that
  opens, raises or closes a window. The flags are in `revier <command> --help`,
  and `revier agent <subcommand> --help` prints that subcommand alone.
- **`revier events --by-project` prints how much you used each project,** one
  JSON line per project, the one used on most days first.
- **`revier list --agents --json` gives the `session` of each agent,** the id of
  the conversation it holds.
- **The popup fits the monitor it comes back on.** Before, when you docked or
  undocked a laptop while the popup was hidden, it kept the size of the other
  monitor.
- **The TUI lists the agent of a kitty terminal you attached,** and shows the
  window and its terminal as one row. Before, it drew two rows and left the
  agent out. alt+p and `revier pause` now ask that agent to stop too.
- **An action runs on every key that the configuration takes.** Before, ctrl or
  shift with a function key, and f21 to f24, stood in the footer and did
  nothing.
- **A rename or a delete of a project just after an action says how long to
  wait.** Before, it named a window that might never come.
- **The screen of a shutdown no longer starts with "Restoring your session
  0 / 0".**
- **`revier setup install --force` says how a key it took comes back.** Before,
  it said that `revier setup uninstall` gives the key back, which it does not.
- **The log says why GNOME did not place a window,** such as one that opens
  maximized.

## v0.40.0

- **Action required: after the upgrade, quit the popup with ctrl+c and open
  it again.** A popup that the old release started does not understand the
  new one: a target key pressed over it does nothing, and
  `revier popup --agent` and `-p` do not move it.
- **Action required: `revier shutdown --force` now also closes a link whose
  host does not answer,** without reading its agents. Before, the link stayed
  open and the command exited 1, so `revier shutdown --force && poweroff`
  stopped there; now it goes on. If a script relies on that stop, leave out
  `--force`: the link then stays open and the command exits 1, as before. In
  the TUI, del and alt+q on such a link ask first, with the cursor on Cancel,
  and a confirm closes it. Before, it stayed open also after the confirm.
- **Action required: closing an agent keeps the shell beside it in every tab
  that a project file or `config.toml` declares.** Before,
  `revier agent close`, del, alt+q and `revier shutdown --agents` closed such
  a tab whole when it was not the home tab, with the shell and what ran in
  it. To close the tab with its shell, press del on the tab's row in the
  Targets. A tab that `revier agent new` opened still closes whole.
- **Action required: change a script that reads the text of these commands.**
  - `revier session save` prints `session <id> saved: ...`, or
    `session <id> (<name>) saved: ...` for a session with a name. The line
    started with `<id>:` before. `revier shutdown` names a session the same
    way.
  - `revier open`, `go` and `attach` print a window as `kitty <id>`, not
    `kitty/<id>`.
  - `revier shutdown` of one project, or with `--agents` or `--targets`, ends
    with what it closed, such as `shop is shut down`. Only a full shutdown
    says `shutdown complete; safe to leave`. `--dry-run` ends with a line
    that says the shutdown saves the session first.
  - `revier session restore --dry-run` starts with the session it opens.
  - `revier setup install` prints `keys: 4 of 4 installed`, not
    `keybindings: yes (4/4 installed)`. It and `revier setup uninstall` print
    a key as `alt+space`, not `Alt+Space`.
  - `revier agent wait` and `revier agent prompt` say `the agent is gone`,
    with the reason, not `agent panel is gone`. An address whose panel is
    closed answers `target "home" holds no running panel 7`.
  - `revier help <command>` prints the usage of that command alone, and an
    unknown command gets one line. An unknown command or a second word after
    `help`, and an argument after `version`, now exit 1. A bare
    `revier each` prints its usage and now exits 0.
- **`revier popup --agent <session|address>` and `revier popup -p <project>`
  open the popup on one agent or one project,** also when it is open or
  hidden. Use them in a script or behind a notification.
- **The popup opens on the project of the window you were in,** also when the
  tag filter leaves that project out. Before, it kept the row it was hidden
  on. A target key, such as ctrl+shift+o, pressed over the popup now runs for
  the selected row, not for the project revier opened last.
- **The popup comes back when you call it back.** When you open a project and
  press the popup's key again before its window is there, the popup returns
  in front of that window. Before, the window took the keys you typed. It
  also works while the project is still being cloned.
- **In kitty, a key to an open tab lands on the panel you left in it.**
  Before, it always went to the first panel, also when you had worked in the
  shell beside the agent.
- **In kitty, a new agent tab starts on the agent.** Before, a tab opened with
  `revier agent new --no-focus` was left on its shell, so the tab bar showed
  the shell's title and a switch to the tab put the keyboard in the shell.
- **With hc, a closed window opens again where you left it:** on the same tab
  and panel. Before, it opened on the home tab, and each other tab with an
  agent and a shell had the shell in front. A window from before the upgrade
  opens on the home tab once more.
- **With hc, an agent that a shell script starts shows as an agent.** Before,
  when the script ran it without `exec`, revier took the panel for a shell:
  no list showed the agent, and `revier agent prompt` and `wait` did not find
  it.
- **A restore ends on the project of the window you were in when you saved.**
  Before, it ended on the project revier acted on last, also when you had
  moved to another window since, or when the session did not hold that
  project. When that window is no project's, such as the popup, it is still
  the project revier acted on last.
- **After `revier agent new` or `revier shell new`, a home key pressed on the
  desktop goes to the project of the new tab.** Before, it went to the project
  you were in earlier.
- **A host that is down costs one wait, not several.** Before, a save, a close
  or a shutdown waited for it up to three times. A save now asks only the
  hosts of links that are open here.
- **A command that takes a project name takes a link as `name@host`,** the way
  `revier list` prints it: `open`, `go`, `list`, `shutdown`, `pause` and
  others. Before, `revier open shop@buildbox` took it for the name of a new
  project.
- **An agent read from its program status stays in the list after it
  finishes.** With `source = "program-status"`, Codex, Qwen Code, Crush, Pi,
  Kimi Code, Goose or an agent you added in `apps` left the list when you
  looked at its window, while it still ran. It now stays as idle, with the
  directory it works in. This holds for a panel the new release opened: close
  an open workspace and open it again.
- **`revier setup uninstall` keeps the file behind a linked `revier.conf`.**
  When `revier.conf` was a link, for example into a dotfiles repository,
  uninstall deleted the file in the repository, and the next install refused
  the broken link. It now removes the link alone. The next install writes a
  plain file there, so link your copy again after it.
- **A clone that fails, or that you cancel with del in the TUI, leaves no
  empty folders behind.**
- **`revier session list` names the session a plain restore really opens.**
  Before, it named the newest save also when revier had ended without a
  shutdown, where a restore opens what revier last saw. A save warns when an
  older session has the same name, and the TUI shows that a save is running.
- **After a shutdown of one project, the TUI says that this project is shut
  down.** Before, it said that it is safe to leave, also while other projects
  were open.
- **The TUI marks and confirms only what it will do.** When a pause can ask no
  agent, its choice is dim and the cursor stays on Cancel; before, Enter did
  nothing. A close in a shutdown plan has a mark of its own; before, it had
  the mark of a skipped step. When a close leaves something open, the footer
  names it and says why; before, it gave only the count.
- **A save that cannot ask a host names it once,** such as
  `could not ask buildbox: no answer on port 22`. Before, the line had the
  name twice.
- **The TUI is clearer in many small places.** A tab's row on the project and
  config screens names the target it is in, such as `agent in home`. The
  footer of an open project is shorter: it leaves out the target keys, which
  the pane shows, and says `pause project` and `shut down project`, not the
  project's name. The footer of the agent list says what Esc does: clear,
  hide or quit. The progress line of a restore names the project beside the
  target. On the new-project screen, Enter on the folder list clones
  or creates at once. An agent of the config assistant shows as `claude`
  before it has a title, not as `env`. When del asks before it closes
  an agent, it asks the same question as alt+q. The sessions list shows why a
  session was saved in a column of its own, and the logs screen writes your
  home directory as `~`. A refresh no longer moves the selected row to the top
  of the list.
- **Help fits 80 columns,** and `revier session help` explains its flags. When
  `revier agent prompt` refuses an agent that shows a dialog, it says that
  `revier agent send-keys` reaches it.
- **`revier state` no longer lists the window of an open workspace** under
  `instances no project holds`.
- **A kitty tab bar or watcher of your own can tell an agent's panel:** it has
  the user variable `revier_kind=agent`. A panel gets it when revier opens it.

## v0.39.0

- **Action required: a pause no longer waits, and nothing asks a paused
  agent to continue.** `revier resume`, `revier pause --wait`, `--timeout`
  and `--cancel` are removed, and so are the pause screen and its alt+x. A
  pause types its stop message once and keeps nothing: after a restart or a
  restore, restart each agent or prompt it yourself. alt+x is free again: an
  action in `config.toml` can take it. A script that runs
  `revier pause --wait --timeout 1800 && revier shutdown` now fails: run
  `revier pause`, then wait for each agent with
  `revier agent wait <address> --until stopped` before `revier shutdown`.
- **`revier pause` takes a scope:** a project (`revier pause shop`) or an
  agent address (`revier pause shop:agent:8`); with none, every agent on
  this machine. `--dry-run` prints what it would ask and types nothing. Each
  agent gets a row: `running` gets the message, `paused` is at rest, and
  `skip` says why it gets none. It exits 1 when a message did not reach an
  agent.
- **In the TUI, alt+p and alt+q act on what the cursor is on:** the agent of
  an agent row, the project of a project row, everything on the sessions
  screen. The footer names it. A confirm shows the plan and acts only on
  Enter. When a shutdown would end a working agent that a pause can ask,
  alt+p in its confirm opens the pause of the same agents first.
- **The start dialog after a shutdown has Not now.** Not now, and Esc, quit
  the TUI or hide the popup and change nothing: the next start, or the next
  raise of the popup, shows the dialog again. Before, Esc was Start fresh.
- **A restore asks first while anything is open,** from the dialog after a
  shutdown and from Enter on the sessions screen. It still closes nothing.
- **The agent list's pane shows the agent's Message and Session rows, with a
  copy button after each and after the address.** For a Claude Code agent,
  Message is the name as a prompt writes it, such as `@"release notes"`:
  type it in another Claude Code session to message this agent. Session is
  the id `claude --resume` takes. The pane also has pause and close buttons.
  A probe can print `mention` to fill the Message row.
- **The agent list opens on the first `done` agent,** the one whose cache
  goes cold soonest: it finished work you have not seen yet. With no done
  agent, it opens on the first agent at rest, as before.

## v0.38.0

- **Action required: close your editor and other windows yourself before a
  power off.** `revier shutdown`, del on a project and alt+del on a project
  now close only what runs in the terminal: each workspace, its tabs, and its
  agents. The editor and every other window stay open, so
  `revier shutdown && poweroff` no longer stops at an editor that asks about
  unsaved work. To close one window, press del on its own row in the Targets.
- **A restore no longer waits for editor windows.** After a logout, a restore
  waited 30 seconds for each editor window that never came. A save now
  records no window, and a restore reopens none: open the editor with its key
  as usual. A session saved by an older release that names a window skips it
  with `opens a window; not restored`, and `revier state --session` names a
  window the save left out as `a window`.

## v0.37.0

- **Action required: run `revier setup install` again and log out and in,**
  so the GNOME top bar gets the new button and keeps the "is ready" notices
  off during a restore.
- **Action required: an action in `config.toml` cannot take alt+p or alt+x
  any more.** The TUI uses them for the pause. An action on one of these keys
  is refused, and `revier doctor` names it: give it another key. A target
  bound to alt+p no longer runs from the TUI, and one bound to alt+x does
  nothing on the pause screen: give it another key too.
- **`revier pause` lets each working agent finish its step before a
  shutdown.** It types a message into each working agent on this machine:
  finish the step, leave the work so it can continue, then stop. `--wait`
  waits as long as an agent works, waits for an answer, or cannot be read or
  asked, so `revier pause --wait --timeout 1800 && revier shutdown` shuts
  down once every agent stopped, and exits 2 at the timeout. Stop an agent
  the pause names `skipped` yourself. After the restart, restore the
  session: the TUI asks each agent the pause stopped to continue. Where no
  TUI runs, or you restarted with no shutdown of every project, run
  `revier resume`. `revier pause --cancel` ends a pause and tells no agent.
- **In the TUI, alt+p opens the pause screen.** It pauses the agents and
  follows each one while you do other work. alt+x on it ends the pause, and
  alt+q opens the shutdown: the screen says when no agent works any more.
  Start fresh in the dialog after a shutdown also ends a pause.
- **The top-bar button shows each agent state that has agents: an icon in
  the state's colour, the count and the word,** for example `1 needs you
  2 done 3 working`. With no agents it says `no agents`. It replaces the
  badge and the `running` count.
- **A `[[status]]` at `panel` can show a meter.** Print a `value` from 0 to
  1 in a segment, and the top bar shows a bar after its text, filled as far
  as the value says, in the level's colour. The TUI shows the text alone.
- **`panel_position` in `[ui]` moves the top-bar button:** `right` (the
  default), `center-before-clock`, `center-after-clock` or `left`. It moves at
  the next refresh. `revier summary --json` also prints `position`, the
  button's place.
- **While the curtain of a full shutdown or a restore is open, and for 10
  seconds after, GNOME shows no "is ready" notice.** Before, each window a
  restore opened posted one.
- **A done agent is now green and a working agent blue in the TUI.** Before,
  done was yellow and working green. With Nerd Font glyphs, a failed agent is
  a cross, no longer a warning sign. A cache in its last 5 minutes is red but
  no longer bold, so it no longer reads as an agent that needs you, except
  on a 16-colour terminal. A dim name is a lighter grey, easier to tell from
  the path under it.
- **The TUI's top line writes `alt+` once, in front of its buttons,** so
  `new n` means alt+n. In the popup with a trigger key that does not start
  with `alt+`, each button shows its whole key.
- **The footer of the project list says `esc quit` (`esc hide` in the popup)
  while nothing is typed, and `esc clear` while you type.** Before, it said
  `esc clear/quit`, and Tab said `next section`; it now says `section`.
- **Built with Go 1.27.5, which fixes GO-2026-7038 in JSON decoding.**

## v0.36.0

- **Action required: a probe reads a program's OSC 7501 state from
  `program_status`, not from `vars.kitty_program_status`.** The var is
  removed. `program_status` is a list of records, not a JSON string, so drop
  the `fromjson` from a probe that read the var.
- **A probe gets the OSC 7501 records under hc too.** Before, it got them
  only under kitty.
- **Action required: an agent's states are now the OSC 7501 words: `blocked`,
  `error`, `done`, `working`, `idle` and `unknown`.** `attention` is now
  `blocked`, and `running` is now `working`. Change a script that runs
  `revier agent wait --until running` or `--until attention`, or that reads
  a status from `revier list --json`. `--until stopped` now also ends on
  `done` and `error`. A probe that prints `attention` or `running` still
  works, and so does a link to a host with an older revier. A revier older
  than this one cannot read the agents of a host that runs this one: update
  revier on every machine you link from.
- **Action required: `revier summary --json` counts `waiting`, `blocked`,
  `error`, `done`, `working`, `idle` and `unknown`.** `attention` and
  `running` are gone. `waiting` holds the agents that are `blocked`, `error`
  or `done`. Run `revier setup install` again and log out and in, so the top
  bar reads the new counts.
- **The top bar's badge counts the agents that are `blocked`, `error` or
  `done`, and its `running` count the agents that are `working`.**
- **The top bar's badge takes the accent colour you pick in GNOME
  Settings, and a `critical` status shows in bold.** Before, the badge was
  always amber, and a critical status was not bold. On GNOME 45 and 46,
  which have no accent colour, the badge is blue. The `running` label and a
  stale status use the bar's own text colour, faded, so they stay readable on
  a light bar.
- **The TUI shows an agent that failed (`error`) or that is done with a
  result you have not seen (`done`)** with a glyph and a count of its own. A
  project with a blocked agent sorts first, then one with a failed agent,
  then one with a done agent.
- **An agent can get its state from what it reports to the terminal with
  OSC 7501.** Set `source = "program-status"` in `[agent_state]` of
  `config.toml`. Codex, opencode, Qwen Code, Crush, Pi, Kimi Code, Goose and
  MiniMax Code then show their state with no probe, and Claude Code its state
  from its reports. Add another agent with `apps`. The default, `probe`, keeps
  the state as before.
- **A program that is no agent shows the state it reports with OSC 7501.**
  terraform waiting for its yes, or a build that failed, shows its state and
  message under Programs in the TUI pane, and under `programs` in `revier
  list --json`. It counts in no agent count.

## v0.35.0

- **Action required: `revier setup install` now adds a button to the GNOME
  top bar and switches it on in GNOME's extension settings.** Run it again on
  a machine you set up before, then log out and in to see the button. To do
  without it, switch it off in the Extensions app; a later install leaves
  it off. Where GNOME's settings switch off all your extensions, install
  skips the button and exits 4.
- **A button in the GNOME top bar shows how many agents wait for you and how
  many run.** It counts this machine's agents, refreshes every 10 seconds, and
  a click opens the popup. It shows `?` for the counts when this machine's
  terminals cannot be listed. It needs GNOME Shell 45 to 50. `revier setup
  status` and `revier doctor` say whether the shell runs it, and `revier setup
  uninstall` removes it, over ssh too.
- **`revier summary` prints the counts of this machine's agents by state and
  the answer of the `panel` status.** The counts include the agents in
  terminals you attached. `--json` prints one line for a script, with an
  `error` field when the counts may leave agents out. It asks no linked host
  and changes no project, agent or setting.
- **A `[[status]]` at `panel` in `config.toml` shows beside the top-bar
  button.** Its command runs at most once per `every`.

## v0.34.1

- **Action required: a clone started from the TUI can no longer ask for a
  password or a host key in the terminal.** If git must ask and no askpass
  helper is set up, the clone fails and the pane shows git's reason. For such
  a repository, set up a credential helper or an ssh agent, and add a new
  host to `~/.ssh/known_hosts`. You can also run `revier open <project>` in a
  terminal, where git still asks.
- **A clone from the TUI runs in the background.** The list stays on the
  screen, the footer shows `cloning <project>…` until the clone ends, and
  git's output no longer writes over the screen. To cancel a clone, press del
  on its row: git stops and removes the folder, and Enter clones again. Only
  one clone runs at a time. While a project clones, revier refuses to open,
  change or delete it. When you quit revier, the clone stops.
- **revier gives the terminal back cleanly.** If you closed the terminal or
  stopped revier while an action, a clone or the assistant ran, the shell
  could stay in raw mode on the alternate screen.
- **revier no longer crashes on some agent output.** An agent that printed an
  escape sequence with more than 32 parameters crashed revier.
- **A close or shutdown that would end a busy agent starts on Cancel.** A
  quick Enter no longer ends an agent that works or waits for you. The confirm
  counts the agents that work and the agents that wait for you, on a line of
  its own. The question to close one agent quotes what that agent is on. del
  opens a dialog titled Close, not Shutdown. While the close runs, the dialog
  names the project. On a narrow terminal, the confirm shows its choices and
  lists what it will close.
- **The shutdown and close plan fits the pane.** A project with only closes
  folds to one line, and the dialog counts the projects that it does not show.
  The note that the session is saved first stays in view. While the shutdown
  runs, the step that runs now and the count of steps to go stay in view.
  Closed steps show a check, and steps in progress show the spinner. Before,
  a step that still waited showed a done check. Each agent shows on one row,
  and paths break only after a slash. If you press ctrl+c during the final
  wait, the result says that the wait was cancelled. The footer reports a
  complete close only when the list shows it. With a long project name, the
  footer shortens the name and keeps the result.
- **The project list keeps the counts of agents that need you.** The counts
  stand at the right end of the row, and the count of agents that need you is
  nearest the edge. On a narrow terminal, the row cuts the name and keeps that
  count. The list shows only whole two-line rows when you scroll to its end
  and at every terminal height. The path line uses the full row and does not
  change as agents start and stop.
- **More is shown on each project row.** A project on another machine shows
  its path on that host, or `on <host>` until the host answers. A project
  whose file does not load says `does not load · enter`. Its pane gives the
  reason in line with the values above it, with no empty Path row, and says
  why there are no targets.
- **Text that is cut ends in an ellipsis.** This applies to names, titles,
  subtitles, footer errors, log rows and the pane. Before, text was cut with
  no mark and looked complete. The mark keeps the colour of a selected row.
  Text wraps at spaces, and paths break only after a slash, not at a hyphen.
  On a terminal narrower than 20 columns, text wraps to the real width. When
  the pane or a hint has more text than the screen shows, its last line shows
  a more mark (`↓ more`, or `v more` with ASCII glyphs).
- **You can use the mouse on the config screen and the project screen.** A
  click selects a row, a double click acts as Enter, and the row under the
  pointer is highlighted.
- **The config screen forms are easier to use.** The form to edit or add an
  action opens under its row. Typed text in a form, in the trigger key or in
  a value that you edit in place fits the row and scrolls under the cursor.
  It also follows a resize. Every field has a hint, and every form lists its
  keys in the same order. Target descriptions line up in one column. When you
  type the default filter, the Filter row shows where the filter does not
  parse as you type. On a short terminal, press Up on the first row or turn
  the mouse wheel to read the problems with `config.toml`.
- **The filter button and the filter screen stay steady.** The button uses
  the free room beside the query and cuts after a whole word, not inside a
  tag. It no longer jumps when the query takes the focus, and it gets
  shorter as you type a long query. On the filter screen, a
  parse error shows under the tag list, so the list does not jump while you
  type.
- **The start dialog names the session that it offers to restore.** After a
  crash, it reads "revier ended unexpectedly". It gives the time when your
  open projects last changed, and on a narrow terminal the short title keeps
  the time. If you ran `revier shutdown` while the TUI stayed open, chose
  Start fresh, opened the same projects again and the terminal was then
  killed, the next start offered nothing to restore. It now offers those
  projects.
- **The restore and sessions screens tell more.** A restore with failures
  names the session and the targets that did not open, and gives the key to
  the logs screen. While a restore runs, the pane folds projects and keeps
  the running step in view. Session rows show the name in full where it
  fits, why the session was saved, and how many projects and agents it
  holds. While you name a new session, the pane lists what the save records
  and says Enter saves.
- **On the remote screen, only y removes a machine that a link still
  names.** The question shows in the footer. Any other key keeps the machine,
  Enter too. A machine that runs a different revier version shows that
  version in the warning colour. Long host names are cut, so every machine's
  state shows. An empty list explains what a machine is. Without ssh hosts,
  the list says why it is empty.
- **The new-project screen tells you before Enter refuses.** It names a
  folder that is already a project, a name that is not valid and a name that
  is taken. Refusals name the real fault, such as a clone URL with no
  repository. A `file://` URL now clones. The clone question names the
  folder and the targets that it writes. It no longer says that the folder is
  not there. The folder question and the hint where to add a project now
  scroll. Long folder choices keep their end. revier's own state folder is
  no longer offered. A new project or link shows in its final place in the
  list.
- **The footer is clearer.** Enter, del, tab, alt+d and the scroll keys show
  only where they do something. When the tag filter hides every row, the
  footer shows the filter key. The delete question shortens the path and
  always shows the y key. When you press Enter or alt+e on a project whose
  file does not load, the footer names the press that failed and points to
  alt+l. When you press del on a project with nothing open, revier shows a
  quiet note, not an error. After you delete a project file, the footer names
  the deleted file.
- **On a narrow terminal, the top line pages through whole buttons only.**
  The ≡ button stays in one place and turns through all pages. Esc and a
  resize turn the line back to its first page. Before, Esc on a later page
  quit revier or left the agent list.
- **Smaller fixes.**
  - The help screen takes page up, page down, home and end.
  - The logs screen keeps each line's project visible on a narrow terminal.
  - A log row's error no longer repeats the file name.
  - A log line in full writes your home folder as `~`.
  - The agent pane shows the agent's whole activity.
  - Text you copy with a mouse drag leaves out the dividing lines and the
    blank lines at its start and end.
  - The count of working agents in the line over the list spins, as the row
    counts do.
  - With no project open, the agent list's pane says how to open one, and a
    query that matches no agent says so.
  - Plural forms are correct: "1 other", "1 project".

## v0.34.0

- **Action required: the shell test of `revier each` is now `--test '<sh>'`.**
  `--filter` now takes a tag expression. A script that runs
  `revier each --filter '<sh>'` must use `--test` instead.
- **Action required: `revier tags --json` prints one object, not a list.** It
  holds the path of `tags.md`, each key with its description and values, and
  the text of `tags.md`. Each value has its description and its projects.
  Change a script that reads the old list of tags.
- **Action required: alt+f opens the TUI's filter screen.** An action or a
  target bound to alt+f no longer runs from the TUI, and `revier doctor` names
  such an action. Bind it to another key. In the query line, alt+f no longer
  moves a word forward.
- **You can write down what your tags mean.** `tags.md` beside `config.toml`
  holds a description of each tag key and value, and a text about the tags
  together. `revier tags` shows the descriptions, and `revier tags --json` gives
  them to an agent. `revier tag --describe <key>[=<value>] <text>` sets one
  description. `revier tags doc` prints the file, and `revier tags doc --write`
  replaces it with stdin and keeps the old file as `tags.md.bak`. The file
  refuses no tag. `revier doctor` names a `tags.md` that does not parse.
- **A tag expression selects projects.** `revier list --filter` and
  `revier each --filter` take an expression such as
  `type=work and (lang=go or lang=rust) and not kind=poc`. `-t key=value`
  still works and joins it with `and`. A filtered listing names its filter on
  stderr.
- **A default filter.** `[filter] default` in `config.toml` is the filter the
  TUI starts with. `revier list` and `revier each` apply it only with
  `--default-filter`.
- **The TUI filters by tags.** A button at the right of the query line shows
  the filter, and alt+f opens the filter screen. The screen shows a parse error
  and the match count as you type, and lists every tag with its description.
  Enter applies the filter, and alt+s saves it as the default. The filter
  narrows the project list and the agent list. A project still shows when one
  of its agents waits for you, and when you just added, edited or started on
  it.
- **The config screen (alt+c) has a Tags section.** It shows the default
  filter, and each tag key and value with its count and description, and you
  can edit them there. The project screen (alt+e) suggests known keys and
  values as you type a tag, and the open tags row in the project pane shows
  what each tag means.

## v0.33.0

- **The TUI uses colour for agent state.** An open project, a running target,
  labels and notes no longer carry green or blue, so a red bell stands out.
  Blue is the heading of a section. The project pane shows an agent's screen in
  the agent's own colours; before, it was the dimmest text on the screen. Dim
  text is easier to read, also on the selected row, and the light
  `catppuccin-latte` theme uses darker accents.
- **Only the section with the focus lights its row,** so the screen shows where
  Enter acts. The other section keeps a thin mark on the project or agent that
  the pane shows.
- **The project list says more with less ink.** The digits of a count are grey
  and its glyph has the colour of the state, except for an agent that needs
  you. A name that is cut ends in a mark. A path is
  cut between directories, not inside a name. The rule shows the number of
  rows, or of matches under a query, and the agent column has room for every
  state, so its totals match the agents. After a key press, the row under the
  mouse pointer is not lit until the pointer moves.
- **The other screens follow the same look.** The bar holds every button at
  130 columns. The footer ends in quit and keeps it when it must cut keys. The
  logs screen marks the level of a line with a dot. The shutdown plan shows a
  planned close in grey, not as a warning, under section headings. Settings
  screens say none for an empty value.
- **An agent row that shows the agent's last message is bright and has no
  Markdown marks.** Before, it was grey, as an agent that does not run, and
  showed marks such as `**`.
- **The curtain's summary names every step that did not go well, with its
  whole reason, and keeps Close on the screen.** Before, a long reason could
  hide another step or the button. A window that a restore could not open was
  shown as done; it is now skipped, with why, and the summary stays up until
  you close it. A shutdown with problems no longer ends on an empty list.
- **A restore no longer waits for a host that holds none of its links.** With
  the other machine asleep or off the network, a restore stood behind its
  curtain for 5 to 11 seconds. It now asks only the hosts of the links that
  the session records, and asks them while it lists this machine. A restore
  with no session named still asks every host.
- **A survey that runs out of time, or a `claude` listing that fails for every
  agent, writes one warning for the probe, not one per agent.** Before, it
  wrote one warning and one recovered line per agent, up to 49 of each, and
  filled the logs screen. `revier agent` writes one warning in the same case
  when it looks up an agent. A failure of one agent alone still names that
  agent. A Claude
  session that starts no longer writes a warning about an unknown status.
- **Error messages name a host once and do not end in `: `.** Before, an
  error could read `hc: hc: herdr-core not found on PATH` or
  `kitty: kitty: no display`, and a command that failed with no error output
  left a trailing `: `.

## v0.32.1

- **Action required: revier refuses a change that would declare a table twice
  in a file with dotted keys.** This is a new tag where the project or link file
  has a line such as `tags.type = "work"`, a value on the config screen whose
  table `config.toml` writes as dotted keys, such as `ui.theme = "..."` or
  `hosts.window = [...]`, and the rename of a link that has
  `remote.host = "..."` and no `remote.project`. The file stays as it was. Put
  the header of the table (`[tags]`, `[ui]`, `[hosts]` or `[remote]`) at the end
  of the file, move the keys under it without their prefix, such as
  `type = "work"`, and try again. Before, revier added the header beside the
  dotted keys, and other TOML tools refused the file. revier still changes the
  keys under the header of a file that has both; to make the file valid, move
  its dotted keys under the header in the same way.
- **The curtain of a full shutdown or a restore stays in place while the steps
  run.** In the list on the main monitor, the text of the step that runs is now
  on a line under the list. Before, it was in the row of its project, and the
  list moved and the screen cleared at almost every step. On one line (Tab), the
  curtain of a restore no longer starts with a spinner that has no text.

## v0.32.0

- **Action required: a `tags` key that a project or link file already has is
  now read.** It must be a `[tags]` table whose values are quoted strings, such
  as `type = "work"`. revier leaves out a tag of any other form, and one whose
  key is empty or holds `=`; `revier doctor` names it and exits `1`. Correct or
  delete it. The rest of the project still loads. Before, revier ignored the
  key.
- **Projects can carry tags.** A tag is your own `key=value` mark, such as
  `type=work`. `revier tag type=work` tags the project of the current
  directory, `-p` names another, and `-t` and `--match` tag every project they
  select. `--remove type` removes a tag. You can also write the `[tags]` table
  of a project file or a link file by hand.
- **`revier list -t key=value` and `revier each -t key=value` select projects
  by tag.** Give `-t` again to select the projects that carry every tag.
  `revier tags` lists every tag in use and its projects, and `revier list
  --json` carries the tags of each project.
- **The TUI shows and edits tags.** The project pane shows them in a row that
  opens on a click when they do not fit. The pane of the agent list shows them
  on one line that does not open. The project screen (alt+e) has a Tags
  section: Enter changes a value, alt+d removes a tag, and the last row adds
  one.
- **The agent list puts the working agents on top, then the agents that wait
  for you, then the `unknown` ones.** Agents that ask and agents that are idle
  are now one group. In it, the agent whose prompt cache goes cold soonest is
  first, then the agents with a cold cache, then those with no cache. The list
  opens on the first agent that waits for you. Before, the agents that ask
  were on top and the idle ones were below the working ones.
- **The Agents of the project pane use the same order.** The pane selects the
  first agent that waits for you and shows its terminal, and stays on an idle
  agent when another starts to ask. Before, the rows stood in the order of
  their panels, and the pane selected an agent that asks ahead of an idle one.
- **A query in the agent list or in a pane's Agents puts the cursor on the
  first match that waits for you.** When none waits, the agent list puts it on
  the first match, and the pane on the working match that spoke last.
- **A write to a file with a multi-line string no longer fails or lands in the
  wrong place.** This happened when a `"""` or `'''` string held a line such as
  `[x]` or `path = ...`. The config screen refused the change.
  The project screen could write the new path or clone URL into the string and
  leave the real value as it was. A rename of a link could make it point to
  another project on its host.
- **Deleting a target removes all its lines.** Before, a line with a dotted or
  a quoted key, such as `runtime.launch = ["nvim"]`, stayed in the file and
  became part of the table above it.
- **A write keeps the Windows line ends of a project file or `config.toml`.**
  Before, the lines that revier wrote ended differently from the rest. This
  includes a rename that changes a link file.
- **alt+del or ctrl+del in a text field, with the cursor on the last character,
  no longer crashes the TUI.**
- **With the hc runtime, a kitty panel shows its `title` until its program sets
  one.** Without a `title`, it shows the first word of its command. Before, a
  panel whose program set no title, such as a shell, was called `env`. A panel
  that was started before the update shows the first word of its command until
  you end its program and open it again.
- **The command that `revier each log` prints has its `--` also when the run
  had no `--filter`, so you can paste it after `revier each`.** Leave out the
  `(unfinished)` mark of a run that did not end. Before, `revier each` refused
  the line.

## v0.31.0

- **Action required: a script that passes an empty `-p` now fails.** `-p ""`,
  `--project=` and `-p ":"` exit `1` and name the flag. Before, they acted on
  the project of the current directory, which may be the wrong one. Leave `-p`
  out to use that project. `-p :target` still works. `revier new ""` also
  exits `1` and writes no file. An empty `--panel` exits `1` too.
- **Action required: `revier open ""` now fails with `the project name is
  empty`.** Before, a script whose variable was empty opened the project that
  revier resolved, which may be the wrong one, and exited `0`. Leave the
  argument out to use that project.
- **Action required: `revier list --conversations` needs `--json` and no
  `--agents`.** Any other form now ends with a usage error. Before, it ignored
  the flag.
- **Action required: `revier agent prompt` refuses an empty or blank prompt.**
  Before, it sent an Enter that started no turn and exited `0`. Use `revier
  agent send-keys` to send an Enter.
- **Action required: a panel in a tab has one address, the one with the tab's
  target.** `shop:home:8` for a panel in the tab `agent` now fails, and the
  error gives the address to use, `shop:agent:8`.
- **Action required: a release archive now holds `LICENSE` and
  `third_party_licenses/` beside the binary.** If you install with `tar`, add
  `revier` to the command, as in `tar -xzf <file> -C ~/.local/bin revier`, or
  these files land in that directory too. When root extracts an archive, root
  now owns the files. Before, they kept the user id of the release build.
- **An agent's cache minutes turn yellow at 20 and red at 5.** Before, they
  turned yellow only in the last 5, too late to reach the agent in time.
- **A rename or delete waits for a late launch of the project.** It is refused
  and names the target until the window appears or the launch expires. Before,
  the rename went through and revier then lost track of that window.
- **An action that you start just after its project opened no longer takes the
  project's new window for its own.**
- **`revier go` names the tab it reached**, as in `demo: agent in home (...)`.
  Before, it named only the home.
- **`revier doctor` gives the rename that fixes a refused project name.** It
  quotes the old name for the shell. Replace `<new name>` with the name you
  want. A name with a control character gets no such line.
- **The TUI footer offers no row keys when the filter matches no project.**
  Before, it offered keys that did nothing.
- **`revier agent` refusals say what is wrong.** A negative `--lines` names the
  flag. A shell panel is refused as a shell, not an agent, without the false
  claim that the text would run as a command.
- **A status of Claude Code that revier does not know now writes a warning to
  the logs.** Before, the agent showed `unknown` with no line to explain it.
- **`revier new` says when the project name differs from the directory name.**
  In a directory called `sp ace`, it prints both `sp ace` and `sp_ace`.
- **When `revier open <new name>` fails after it created the project, the error
  names the project file and says that it stays.** Fix the cause and run the
  command again, or delete the file.
- **`revier list --agents` prints its header when there is no agent.** Before,
  it printed nothing.
- **`revier doctor` notes a project file named `revier-config-assistant`.** That
  file replaces the built-in config assistant. Delete it to bring the built-in
  back.
- **Pressing a closed project several times at once opens one workspace.**
  Before, each press opened its own copy, and revier kept track of only one,
  so the agents in the others were invisible. Now the later presses wait and
  raise the workspace the first one opened.
- **A press on a target in the first minute of its launch opens no second copy,
  also after you pressed another target.** Before, that press opened a
  duplicate window.
- **A window that opens but cannot take the focus or finish its tabs still
  goes to its configured place.** Before, it stayed where it opened, and later
  presses did not move it.
- **A shutdown no longer says `safe to leave` while a second copy of a
  workspace still runs.** `revier shutdown` names that copy as still open and
  exits `1`, and the next start does not offer a restore. A window that only
  matches a target's rule, such as a personal browser window, does not count.
  When the terminal host cannot list after the wait and no step on it failed
  or stayed open, revier says `not checked for other instances` and exits `1`.
  A ctrl+c during the wait, while a closed step
  is still listed, withdraws the shutdown, so the next start offers no restore.
- **Action required: `revier agent prompt` exits `7` when the agent does not
  start on the prompt.** A script that relied on exit `0` must handle it. The
  text is in the panel, so check it before you prompt again. Before, the
  command warned and exited `0`, so `revier agent prompt ... && revier agent
  wait ...` went on as if a turn had run. When the agent exits instead, the
  command says so and exits `1`.
- **On a loaded machine, the project pane mirrors the agent that spoke last.**
  Before, the pane could stay on the first agent, and the refresh could slow
  down.
- **The pane of an agent in state `unknown` says where the reason is.** It
  names alt+l, the logs screen, which holds the error of a probe that failed.

## v0.30.0

- **A full shutdown or a restore that you start in the popup runs under a
  curtain on every monitor.** The windows that open and close no longer pop
  up one after another and take the focus: they open under the curtain. The
  curtain on the main monitor lists each step, and Tab shows it on one line.
  To cancel, press ctrl+c or click Cancel: the step that runs finishes
  first, and a second ctrl+c quits. To see the desktop while the run goes
  on, press Esc; the popup's key brings the curtain back. The curtain lifts
  by itself when the run went well. After a failure or a cancel it stays
  with a summary until you close it. When a curtain cannot open, the run
  goes on without it.
- **A linked host that no longer knows one project still lists the
  others.** One stale link on a host made every link on that host show
  unreachable. Now only that link fails, and a session save names it.
- **An agent with no name, such as `dtop` that you started in a shell
  panel, comes back from a restore as the agent that runs that program.**
  Before, it came back as the default agent, so a restore turned two `dtop`
  agents into Claude Code agents. The restore line in the logs now says
  which agent it came back as.
- **A restore no longer says that the conversation of an agent you never
  prompted is gone.** It starts that agent fresh, and says so. When the
  agent got its first prompt after the save, the restore resumes it.
- **The logs no longer show a slow `remote survey` line nearly every minute
  for a healthy linked host.** A survey that waits for a linked host now
  counts as slow at 1 s, and its line says how long the listing of this
  machine took.

## v0.29.0

- **Action required: the popup's window rules move to
  `~/.config/gnome-window-control/rules.d/revier.json`, and need `wctl`
  0.24.0 and extension 24 or later.** Upgrade both, log out and in, and run
  `revier setup install`. It writes `rules.d/revier.json`, and takes out of
  your `rules.json` the rules revier 0.28 wrote there and the overlay rule
  the guide had you copy, printing each one it does not write now. A popup
  rule you changed from them stays, and now wins over revier's: `revier
  setup status` names it, and you delete it to get revier's sizes. After
  that, an install leaves no change to commit in a dotfiles repository that
  holds `rules.json`. With an older `wctl` or extension, install skips the
  rules and says why.
- **A rule of yours for `revier-popup` in `rules.json` now wins over
  revier's.** The extension reads `rules.json` first. `revier setup status`
  and `revier setup install` name each such rule, and install leaves it in
  place: `--force` no longer replaces it. Add one to size the popup your own
  way.
- **`revier setup status` reports the popup's rules file as current, stale
  or missing,** and says when the extension would not apply it, or when
  your `rules.json` does not load. A broken `rules.json` no longer stops
  the popup's rules: the extension loads `revier.json` without it.
- **Action required for a script that reads the popup rules of `revier
  setup status --json` or `install --json`.** The state `"absent"` is now
  `"missing"`, and the state `"held"` and the action `"take-over"` are gone.
  `found` is gone: `legacy` lists an older revier's rules in `rules.json`,
  and `ahead` each rule that wins over revier's, each with `file`, `index`
  and `rule`. New fields: `file`, `exists`, `own`, `broken` and
  `user_broken` in the report, `moved` in the plan, and `rules_unread`
  beside `rules` in the status.
- **`revier setup uninstall` deletes `rules.d/revier.json`,** and takes an
  older revier's rules out of `rules.json`, as install does.
- **A restore with an editor that starts slowly now binds each of its
  windows.** A restore that opened several projects in a cold editor, such
  as IntelliJ, left every editor window of the session unbound. The windows
  came minutes after the launch, and by then revier had stopped waiting for
  them. Now, while a TUI is open, revier waits up to 10 minutes for each
  such launch. It binds the window whose title matches that target's `match`
  and no other target's. During that time, a new window of that class is
  bound only to a target whose full `match` finds it, not by its class
  alone.
- **`revier list --json --conversations` no longer starts Claude Code twice
  while an agent is busy.** In 0.28.1 a call still started it a second time
  when an agent changed state during the call, which a working agent often
  does. That second run could push the call past a caller's time limit. Now
  the second run comes only for an agent that has had no prompt yet, or
  whose first read failed.
- **The logs say why revier shows nothing that a Claude agent said.** After
  a Claude Code release that changes its transcript format, the agent's pane
  had no last message, and the logs said nothing. The logs screen now shows
  one WARN for each such agent, which says that revier does not know the
  transcript format. When `claude agents --json` is slow, the logs screen
  showed one "context deadline exceeded" WARN for each Claude agent. It now
  shows one line, with the number of agents read and not read, and the
  agents of other harnesses are still read.
- **`revier agent read` names `--screen` each time it cannot read what the
  agent said.** Before, it did so only for an agent that had said nothing
  yet. After a transcript format change, it now says that it does not know
  the format.

## v0.28.1

- **A `revier list` call that is cut off no longer leaves
  `claude agents --json` running.** A program that polls `revier list`
  and gives up on a slow call, or the call's own time limit, left one
  behind each time. On a loaded machine dozens ran at once, and the
  desktop stalled.
- **`revier list --json --conversations` uses less CPU and ends
  sooner.** It usually starts Claude Code once per call, not twice.

## v0.28.0

- **Action required: revier no longer runs workspaces in tmux or herdr.** Name
  `kitty` or `hc` in `[hosts] runtime` in place of `tmux` or `herdr`. A command
  that reaches either name there stops with `hosts.runtime: the tmux runtime was
  removed; use hc or kitty` (or `hosts.runtime: the herdr runtime ...`), and
  `revier doctor` reports it wherever the list names it. With no `runtime` set,
  revier now tries kitty alone, and finds no runtime on a machine without kitty.
  Close what runs in tmux with `revier shutdown` before you switch, and reopen
  it with `revier session restore`. Remove the tmux keys that ran `revier agent
  new --panel` and `revier shell new --panel`. Over ssh, or with no display, run
  hc with `view = ["none"]` and `revier open --attach`; Ghostty works the same
  way.
- **Action required: `revier keys` and `revier term` are gone.** Either now
  stops with `unknown command "keys"` (or `"term"`) and exits 1. Run `revier
  setup install` in place of both. It writes the desktop keys, the terminal
  keys and the popup's window rules in one run; `revier setup status` and
  `revier setup uninstall` replace the `status` and `uninstall` commands of
  both. A part this machine does not have is skipped and named, and the rest
  still runs. Install exits 4 when it skips a part or holds a key or rule
  back for want of `--force`.
- **Action required: revier needs `wctl` 0.23.0 or later on GNOME.** With an
  older `wctl`, revier has no GNOME host: a target with only a
  `[target.window]` part is unavailable, `revier attach` and `revier popup`
  do not work, and `revier setup install` skips the popup's rules and
  exits 4. Upgrade `wctl`, and its extension to version 23 or later for the
  popup's rules.
- **Action required: the trigger key no longer switches a revier you run in
  a terminal of your own.** With that terminal focused, the key opens or
  raises the popup. Where the trigger key is alt+space, click `agents` in
  the top line to switch lists there. The second press on the popup still
  switches its lists, now whatever runs your workspaces, hc included. A
  popup that was open before the upgrade only comes to the front on that
  press: quit it once with ctrl+c, and the next press opens one that
  switches.
- **The popup opens at its size, sized to the monitor it opens on.**
  `revier setup install` writes three rules for the popup's window into
  `~/.config/gnome-window-control/rules.json`, above your own: 1800 px wide
  and centred on a monitor of 3400 px or more, 75% of the width from 2200
  px, the whole screen below. Where the rules are not as revier wrote them,
  revier places the popup by the same widths, against the primary monitor
  less its panels. Below 3400 px this is a change: from 2200 px the popup is
  now 75% of the width, and from 1800 to 2199 px it fills the screen, where
  it was 1800 px wide on both. On GNOME older than 49 or under X11 the popup
  still opens and then moves into place.
- **Action required: a rule of yours for `revier-popup` holds `revier setup
  install` back, unless it only keeps the popup on top.** Run `revier setup
  install --force` to replace it. revier's rules keep the popup on top and
  out of Alt+Tab, and hide it when another window takes the focus or the
  overview opens, as an `"overlay": true` rule did; install replaces such a
  rule of yours without `--force`. Install and uninstall print each rule
  they removed that revier does not write, your overlay rule included, as
  the file held it, for you to put back. An extension older than version 23
  cannot read the rules, and install skips them.
- **hc runs your workspaces, as an experimental runtime, and your agents
  outlive kitty.** Install hc 0.1.21 as `herdr-core`, or as an `hc` that
  links to it, close kitty's
  workspaces with `revier shutdown`, and set `runtime = ["hc"]` under
  `[hosts]`. A press then opens the workspace in a kitty window with its
  tabs, the active tab current, and its agent and shell side by side.
  Targets with `inside`, `revier agent new`, `revier shell new`, the kitty
  keys, a second press that goes home and `revier session restore` work as
  on kitty. Closing kitty ends no agent: the next press opens the window
  again over the running agents and starts nothing. When an agent or
  another panel's command ends, its window stays open with what it printed
  and its exit code until you press Enter. Images are gone once a window
  opens again, and a program with a lot of output lags in its window. The
  config screen (alt+c) offers hc beside kitty and `none`. Without the
  setting, kitty runs your workspaces as before.
- **Under systemd, hc's agents get your desktop session's environment.**
  revier starts the hc core as a user service named `revier-hc-` and a
  short hash of the core's socket, not with the environment of the shell
  you ran revier in. Set a variable your agents need, such as
  `CLAUDE_CONFIG_DIR`, with `systemctl --user set-environment`. The core
  stops at your last logout, with every agent in it, unless you run
  `loginctl enable-linger`; `revier doctor` says so.
- **`[hosts] view` names what shows your workspaces.** Left out, kitty shows
  the kitty runtime, as before, and kitty shows hc where kitty and a display
  are, else nothing shows it. `view = ["none"]` shows nothing: revier opens
  and lists your workspaces and focuses none. A view that cannot show the
  runtime in use stops with an error, and `revier doctor` reports an
  unknown name and which view shows hc. With `runtime = ["none"]`, revier
  ignores the view. `revier
  status` prints the view on a `view` line, between `runtime` and `window`.
- A name in `[hosts]` that revier does not know now stops with
  `hosts.runtime: unknown host "<name>"; known: ...` (or `hosts.window: ...`),
  in place of `unknown runtime host "<name>"`.
- **`revier agent wait` takes `--json`, and then prints the agent's conversation
  id beside its status**, as `{"status": "idle", "session": "..."}`. It is the
  id the agent holds when the wait ends. A harness that does not name its
  conversation leaves it empty.
- **A probe reads the state a program reported with OSC 7501** in the
  `kitty_program_status` var of the panel it gets on stdin, with the kitty
  runtime and kitty 0.50 or later. It no longer needs to ask kitty itself.
  Under hc the var is not there.

## v0.27.0

- **A Claude Code agent's row shows its context tokens and the minutes left
  on its prompt cache.** They stand at the right of the row's second line,
  in the agent list and in the project pane, for an agent on this machine.
  The minutes turn yellow in the last 5 and show `--` once the cache is
  cold; the next prompt to that agent then reads the whole conversation
  again. A cache written for five minutes, as with an API key, Bedrock or
  Vertex, counts five minutes.
- **An agent's row no longer shows the name its harness gives it,** such as
  the name Claude Code's other agents send messages to. The agent list's
  pane still shows it, and the filter no longer matches it.
- **An agent's row in the agent list and the project pane shows its state by
  its glyph and colour alone.** The word took 11 cells of each such row;
  those cells now show what the agent does. The agent list's pane and every
  other screen that lists agents, such as the remote screen, still say the
  state in words.
- **The agent list opens on the first agent that needs you,** else on the
  first idle one. With neither, it opens on the first row, as it always did
  before, when that row was often a working agent.
- **A Claude Code agent's row and `revier agent read` no longer show a copy
  of a request** that Claude Code saved in its transcript as the user's
  prompt or the agent's message.
- **The logs explain more of what went wrong.** A slow survey names the host
  it waited for, a recovered failure says when it last failed and how many
  times, and a close declined at its confirm writes a line. In kitty, a panel
  that closes as revier reads it no longer adds a WARN line.

## v0.26.0

- **A `git_url` that is a page of the forge is refused, and revier names the
  repository to clone.** A link to a folder, such as
  `https://github.com/<owner>/<repo>/tree/main/<dir>`, or a repository page
  with `?tab=...`, was accepted. The clone then failed with git's
  `repository not found`, which did not say that the URL was the problem,
  and the pane kept offering the same clone. revier now refuses such a link
  when you set `git_url` in the TUI or for a new project, and before it
  clones a project file that holds one; a GitLab link with `/-/` is refused
  on any host. A project file that holds one still loads. Set `git_url` to
  the repository itself, such as `https://github.com/<owner>/<repo>`.
- **A failed clone says why in the detail pane.** The pane shows git's
  reason until a clone succeeds or you change `git_url` or `path`, and it
  offers Enter to clone again only when git ran.
- **ctrl+v pastes and ctrl+c copies in the popup.** Before, only
  ctrl+shift+v and ctrl+shift+c worked, so a URL could not be pasted into a
  popup dialog with ctrl+v. ctrl+c copies a shift+drag selection and then
  clears it; with no selection, it quits or cancels as before.
- **A tab whose command ends just as you press its key opens again.**
  Before, the press failed, in tmux with `can't find pane`. When the command
  ends at once again, revier says that it exited.
- **The agent list, the logs screen and the status bar show no escape
  sequences.** An agent's or a status command's output could show the text
  of terminal graphics and other control sequences in the row.
- **`revier state` lists a rename that revier refused** among what was done
  since the last survey.
- **del on a row with nothing open, or whose open panels another project
  holds, is no longer logged as an error.** The logs screen showed an ERROR
  line for it.

## v0.25.0

- **Action required: revier refuses a project file with a relative `path`,
  or with a file name that has whitespace or a control character.** Before,
  such a file loaded, and a relative path named a different directory
  for each directory you ran revier in. Now the project is listed with the
  reason. Write the path from `/` or `~`, and rename the file.
- **Action required: `place` is counted after its templates render.** A var
  that holds the whole geometry now loads. A var that adds a token past four
  is now refused when the project loads; before, the window opened and the
  window manager then refused to place it. Shorten such a `place`.
- **Action required: `revier session save`, `session list`, and the `keys` and
  `term` subcommands refuse an extra word.** Before,
  `revier session save before-reboot` saved a session with no name and
  dropped the word. Name a session with `--name`. Remove the extra word from
  the other commands.
- **Action required: an action whose `key` is `plus` or `minus`, bare or
  with shift, is refused.** It never fired, because the TUI took the press
  as typed text. Give it ctrl or alt, such as `ctrl-plus`. A target with
  such a key no longer shows the key in the TUI's footer.
- **`revier shutdown` exits 1 when it is not safe to leave.** Before, it
  exited 0 when a target was still open after the wait, or when its agents
  could not be read, so `revier shutdown && poweroff` powered off while an
  editor still asked about unsaved work. It now prints
  `shutdown incomplete; not safe to leave` and exits 1, also when ctrl+c
  stopped it. It waits up to 10 seconds for what it closed to go, in place
  of 3, so a slow IDE window no longer shows as still open. ctrl+c ends
  that wait at once and says so.
- **The popup knows when the desktop hid it.** Where a window rule minimizes
  the popup when another window takes the focus, the next press showed the
  popup as you left it, with its query. It now shows the project list with
  no query, as after Esc. A popup that asks a question or shows a screen
  stays as it was.
- **`revier doctor` warns when two project files name one directory, or two
  links name one remote project.** Both files loaded as separate projects, so
  the work of one checkout was split across two names.
- **A command target runs when pressed in the TUI.** Before, the TUI refused
  it with `no command runner is configured`; only `revier go` ran it.
- **A restore, or two presses close together, no longer binds one project's
  editor to another project's window.** When two editors opened close
  together, the editor key of the second project could raise the first
  project's window.
- **A workspace that fails to open leaves no half-built window behind**, in
  kitty, tmux and herdr. Before, the next press raised it, for example as an
  agent with no shell beside it. A failed open also no longer closes a
  workspace that another press opened at the same time.
- **`exit` in a workspace's shell panel closes the panel** in kitty. Before,
  it started a new shell.
- **Action required: revier no longer talks to a kitty on an abstract
  socket**, such as `listen_on unix:@mykitty`. Another local user could
  answer on such a socket and read the prompts revier sends to an agent.
  revier now reaches only the socket files in your runtime directory. Set
  `listen_on unix:${XDG_RUNTIME_DIR}/kitty` in `kitty.conf` and restart
  kitty.
- **A kitty of your own whose socket asks a password no longer stops
  revier.** Before, every press failed before revier started its own kitty.
- **A key that ends in plus or minus, such as `ctrl-plus`, fires in the
  TUI.** Before, it loaded and did nothing.
- **ctrl+c quits at a delete question**, as on every other screen. Before,
  it answered no.
- **The config screen saves to, and deletes, the entry it opened.**
  `config.toml` can change while a form or a delete question is open.
  Before, a save could then overwrite another action or target, a delete
  could remove another entry, or the TUI could end. Now an entry that is
  gone or changed is refused in the footer.
- **The dialog after an end with no shutdown is no longer lost or out of
  date.** A query typed before the first survey dropped it. A save, a
  restore or a shutdown made while it waited no longer leaves it offering
  the older session.
- **A refusal names the way out.** `revier agent new --resume` on a closed
  workspace names `revier go home -p <project>`. `revier agent read --screen`
  of an agent shown on another machine names that machine. A press on a
  shared target that a link does not get says why. A press whose window
  host did not answer names that host, not a missing window. del on a
  project with nothing open names alt+del.
- **A new project from a folder takes an https URL and a `git@host:` origin
  of one repository as the same repository.** Before, the footer said the
  URL was ignored.
- **Linked hosts:** a project name that starts with `=`, or that has a
  backtick or a backslash, now reaches the remote revier whole under a zsh or
  fish login shell. A relative `Include` inside an included ssh configuration
  file resolves as ssh resolves it. `revier | grep ...` no longer hangs on a
  linked host whose remote revier hangs.
- **A tmux pane whose foreground program has a `|` in its name keeps its tab
  or panel.** Before, revier lost track of the pane while that program ran,
  so each press of the tab's key opened another copy.
- **A press that places a new terminal window waits for it once**, up to
  2 seconds. Before, when the window did not come, the press held about
  4 seconds. A window that comes after the 2 seconds is no longer raised.
- **A shutdown whose save to revier's state record failed keeps what revier
  last saw**, for example on a full disk. Before, the next start offered no
  dialog for the end with no shutdown. After a shutdown with no session
  save, what the TUI last saw was also gone, so no `last seen` session came
  from it.
- **A state record that does not parse is logged when revier discards it.**
  The state record is a file in the state directory. Before, revier replaced
  it with an empty one and wrote no log line. The windows bound to targets
  and the record of the last shutdown were lost with no trace.
- **Two session saves that run at the same moment keep two sessions.**
  Before, the second could overwrite the first.
- **`revier agent wait --timeout` refuses a value that is too large,
  infinite or not a number.** Before, such a value timed out at once or
  waited for good.

## v0.24.0

- **Action required: revier now needs kitty 0.42 or later.** With an older
  kitty, a workspace does not open: after 5 seconds, the error says that no
  kitty answered and names 0.42. Update kitty.
- **Workspaces open in a kitty of revier's own.** Before, a workspace opened
  in the kitty you ran the command in, or, when no kitty answered, in one
  revier started with your shell's environment. From the popup it opened in
  the popup's kitty. Now revier starts one kitty for every workspace. It has
  no window of its own and keeps running after you close the last workspace.
  Where systemd runs your session, it runs as the user service
  `revier-kitty`, with your desktop session's environment, so a shell's
  activated virtualenv or credentials no longer reach every project. To make
  that service read a changed `kitty.conf`, or use an updated kitty, run
  `systemctl --user stop revier-kitty`. This closes every workspace in it.
- **The popup has no title bar, and of kitty's keys only copy and paste work
  in it.** Before, a kitty key in the popup could open a window or a tab
  there. Now every other kitty key, revier's and your own included, does
  nothing in the popup.
- **A target can run a command in place of opening a window.** Use
  `[target.command]` for a thing that shows in a window you share with other
  projects, such as a browser tab group. Before, such a target held revier
  for its wait on every press, and a second press did not go home. Now a
  press runs the command and waits for it to end. When the command moved the
  focus, the next press goes to the project's home while the focus is still
  there. The TUI shows the target as `command`. A session, a restore and a
  shutdown skip it.
- **A directory reached through a symlink is now in its project.** Before, a
  project saved under a path with a symlink, such as `~/dev` linked
  elsewhere, was in no project from a directory with the link resolved, such
  as a tmux window. `revier agent new` and
  `revier shell new` without `-p` then failed there.
- **`revier agent new --resume --panel` outside a workspace warns that it did
  not resume.** Before, it dropped `--resume` without a word.
- **`revier doctor` names a terminal key whose agent cannot run outside a
  workspace.** With `outside = "agent"`, in kitty, such a key opens a plain
  tab and gives no reason. Now doctor names the key and the fix.

## v0.23.0

- **Action required: `revier agent new` and `revier shell new` without `-p`
  now fail in a directory that is in no project.** Before, the project came
  from `--dir`, else the current directory. If neither was in a project,
  revier used the focused window's project, else the last project. So an
  agent could start in a project you did not mean. Now the project is the one
  that `--dir` is in. Without `--dir`, it is the one the current directory is
  in. A `--dir` in no project fails, even when you run the command inside a
  project. Such a directory is, for example, a worktree outside the project's
  directory. The command exits with status 3. Where a script or alias does
  this, add `-p <project>`, for example
  `revier agent new -p shop --dir ~/dev/shop-wt`. `--panel` does not change.
- **`revier rename <old> <new>` renames a closed project.** Before, only the
  project screen (alt+e) could rename a project. Now an agent or a script can
  do it too. The file, the state and the saved sessions move to the new name.
  The command refuses while any part of the project runs, including a launch
  that still waits for its window. It also refuses while a window is attached
  to the project, or while a host cannot say what runs. Do not move a project
  file by hand: the saved sessions keep the old name, and revier no longer
  finds the project's open windows.
- **`revier agent close <agent>` ends one agent.** Before, no command ended
  one agent, so a script typed `/exit`, and that worked only for Claude Code.
  Now the command closes the agent and returns when it is gone. It closes the
  agent's tab, and the shell in that tab, when the agent is in a tab beside
  the workspace's own tab. In the workspace's own tab, it closes only the
  agent's panel. It refuses while an agent in what it closes is `running` or
  in `attention`, unless you give `--force`. An opencode agent outside herdr
  shows `unknown`, so the command does not refuse it in a turn. It saves no
  session.
- **`revier list --agents` prints one row per agent, with its address.** Each
  row shows the address that `revier agent` takes, the agent's name, status,
  activity, harness and directory. With `--json`, each agent is one flat
  object. Before, you had to build the address from `revier list --json`. An
  agent that no target holds has no address, so its row names its project
  and panel.
- **`revier list --match <word>` lists only the projects that a word
  finds.** The word can be part of a project's name, the name of its
  directory, its repository, its name on a link's host or an agent's
  activity. Case does not matter. It can also be the full name the harness
  gives an agent. `--match` takes no project names. When nothing matches,
  the command fails.
- **A terminal agent key can now start an agent in a window of no
  workspace.** Before, no value of `[terminal] outside` started an agent.
  With `tab`, the agent keys opened the same plain shell tab as the shell
  key. With `none`, they did nothing. Now `outside = "agent"` opens a tab in
  the window's directory that runs the agent the key asks for. A named
  agent's key runs that agent. `agent_key` runs the first `[[agent]]` of
  `config.toml`, and with no `[[agent]]` it opens a plain tab. An agent whose
  `command` uses a template opens no tab there, and the error names it. The
  shell key still opens a plain tab, and `tab` and `none` do not change. This
  works in kitty and tmux.
- **In tmux and herdr, a tab opened beside a pane starts in that pane's
  directory.** Before, `revier shell new --panel <id>` without `--dir`, and
  the plain tab of `outside = "tab"`, did not start in the pane's directory.
  In a workspace, the shell tab started in the project's directory. Outside a
  workspace, the plain tab started where the runtime put it. Now they start
  in the pane's directory, as in kitty.
- **`revier list` with an unknown name still lists the names it knows.**
  Before, one unknown name in `revier list a b` stopped the command, and it
  printed nothing. Now it lists the known projects. Each unknown name gets a
  line on stderr, with "did you mean ...?" when a project name is near. The
  exit status is still 1.
- **`revier agent wait` on a panel with no agent yet waits for the agent to
  start.** Before, on such an address, for example the one that
  `revier agent new --no-focus` prints, `wait` failed at once with "not an
  agent panel", and `--timeout` had no effect. Now it waits for an agent to
  start, within the same `--timeout`, then for the status. Without
  `--timeout`, `wait` on a panel where no agent starts waits for good.
- **The tmux keys open their tab where kitty is also installed.** Before,
  `revier agent new --panel "#{pane_id}"` and `revier shell new --panel
  "#{pane_id}"` failed with "no open target holds panel" when kitty was the
  first runtime that worked. Now a tmux pane id makes these commands use
  tmux, if `[hosts] runtime` names tmux before `none` or you set no list.
- **On a link, the project's address finds the default agent beside named
  agents.** Before, `<project>` and `<project>:<target>` were ambiguous on a
  link when two or more agents ran there, even when all but one were named
  agents. Now the address names the default agent, as it does on this
  machine. The project's machine must run v0.23.0. This works only for
  agents started after the upgrade.
- **A rename no longer refuses a project whose name is part of
  `jetbrains-idea`, such as "a", "idea" or "jetbrains".** Before, the
  project screen refused to rename such a project when `revier new` had
  written its file. Now the editor's window class in that file does not block
  the rename.

## v0.22.0

- **Action required: an agent address now has three parts,
  `<project>:<target>:<panel>`, and `revier agent focus --ref` is removed.**
  Before, `<project>:<panel>` failed when two kitty processes held one
  project's windows, and some agents had no address that worked. A script that uses `<project>:<panel>` must use the new form.
  The agent pane, `revier list --json`, `revier agent new --no-focus` and
  every "which agent?" error print it. `<project>` and `<project>:<target>`
  still name the default agent, now on a link too. Where you used
  `agent focus --ref`, give the address.
- **Action required: drop `--dir` from the tmux agent key.** If you copied
  the tmux binding from the guide, change it to
  `bind-key A run-shell -b 'revier agent new --panel "#{pane_id}"'`. With
  `--dir`, the agent still starts in the worktree.
- **Action required: an `[[action]]` on alt+l must move to another key.**
  alt+l now opens the logs screen, so `config.toml` with an action on it no
  longer loads.
- **A terminal key's agent tab starts in the project.** Before, ctrl+shift+z
  in an agent that works in a worktree started the new agent in that
  worktree, so it could enter no other worktree. A shell tab still starts in
  the panel's directory.
- **A logs screen.** alt+l, the new "logs" button in the top bar, or a click
  on the footer's error opens a list of this machine's warnings and errors,
  newest first. Enter shows a line in full. The footer now names only what
  failed; the reason is on the logs screen.
- **The remote screen lists your machines.** Before, alt+r and `revier link`
  listed every host of `~/.ssh/config`. Now they list the new `[[machine]]`
  tables of `config.toml`, so the list is empty until you add a machine:
  alt+n on the remote screen adds a host of the ssh configuration, and alt+d
  removes one. Both keep the comments in `config.toml`. Each row shows that
  machine's revier version, "no revier" or "does not answer". A link to a
  machine that is not on the list still works, and `revier doctor` names it.
- **A link shows a link icon.** In the project list and on the remote screen,
  a link now has the link icon, not the server icon. A host's projects list
  the linked ones first.
- **An agent row shows the agent's name.** Under its age, a row in the agent
  list and in the project pane shows the name the harness gives the agent,
  for Claude Code the name its peer messages use. The pane also shows the
  agent's address. An exec probe can report the name in a new `name` field.
- **revier no longer picks a herdr server it cannot drive.** Before, a running
  herdr server older than 0.9.5, or one that did not answer, was chosen, and
  every key then failed. Now revier goes on to the next runtime of
  `[hosts] runtime`.
- **herdr: revier finds a panel's program as herdr does.** Before, revier
  started from a desktop key refused a program that a herdr server started
  from a login shell could run, and let through one that herdr could not
  find.
- **A tab whose command exits at once says so.** Before, a tab whose only
  command exited right after it opened failed with "can't find pane", which
  named neither the panel nor its command.
- **A failed clone says why git failed.** Before, the error was only
  "exit status 128". A clone onto a terminal now shows git's progress.
- **del on a project whose window another project holds names that project.**
  Before, the footer said "nothing of it is open here" while the row showed
  the window open.
- **A config or state file is no longer left broken by a crash during a
  write.**

## v0.21.0

- **A restore no longer loses agents to a smaller save.** Before, a plain
  restore opened the newest save, so after you closed one project, or deleted
  a few, it opened only what was left. Now a plain restore, the first entry of
  the sessions screen and the start dialog take the newest save of the whole
  set: one saved by hand, by a full shutdown, or after a crash. A save made
  when you close a project is still listed, and you open it by its id.
  `revier session list` ends with the id a plain restore opens.
- **A crash no longer loses what was open.** While the TUI runs, revier
  remembers what it shows. When revier ended without a shutdown, for example
  because kitty was killed, the next start offers what was open as a
  `last-seen` session. `revier session restore` offers it too.
- **Named agents.** An `[[agent]]` in `config.toml` names a program that an
  agent tab runs, such as a second agent beside Claude Code. Give it a `key`
  for its own terminal key. `revier agent new <name>` opens one, and a
  restore brings it back as that agent, not as the default one. A project
  file can change an agent's command or add an agent of its own.
- **`revier term install` writes your terminal keys into kitty.** It writes
  `revier.conf` in kitty's configuration directory and adds one `include` at
  the top of `kitty.conf`, also through stow links. You no longer write the
  maps by hand. The keys come from the new `[terminal]` table (`shell_key`,
  `agent_key`) and from each agent's `key`. `revier term status` shows them,
  and `revier term uninstall` removes them.
- **A terminal key in a window of no project opens a plain tab.** Before,
  revier refused the key there. Set `[terminal] outside = "none"` to make it
  do nothing.
- **A terminal key works in a panel whose directory was removed.** Before,
  ctrl+shift+t and ctrl+shift+z did nothing in a panel of a deleted worktree,
  in kitty and with the tmux keys of the guide. Now the tab opens in the
  project. In a worktree that still exists, the new tab still opens in that
  worktree.
- **`revier state` shows what revier had open at a moment.** `--at <time>`
  goes back in time, and `--session <id>` explains why a save differs from
  what was open when it was saved. The record it reads is kept under
  revier's state directory.
- **Shutdown says when it is safe to leave.** While the TUI shuts down, it
  says to wait, and how many of what it closed are still open. Then it says "Shutdown complete", and
  `revier shutdown` prints "shutdown complete; safe to leave". Every restore in
  the TUI now ends on the project list, with the TUI raised. What did not
  open is named in the footer.

## v0.20.0

- **Action required: on GNOME, revier needs `wctl` 0.16.0 or later.** revier
  uses GNOME only when `wctl` is 0.16.0 or later and a Window Control
  extension runs. With an older `wctl` and no `[hosts] window`, revier now
  runs with no window host and says nothing: no window targets, no raise, no
  return home, no `place` and no popup. With `[hosts] window = ["gnome"]`, commands stop with
  `no configured window host is usable: gnome: wctl X is older than 0.16.0, the oldest revier drives`.
  To fix it, update the Window Control extension and `wctl` to 0.16.0 or
  later, then log out and in. Then check that `wctl version --json` shows
  `wctl` 0.16.0 or later and an `extension` version.
- **Action required: a script that reads `revier session list` by position
  must read NAME from the third column.** REASON is now the second column,
  after ID, so NAME and every column after it move one place to the right.
- **herdr is a new runtime host.** Before, revier ran workspaces in kitty or
  tmux only. Now revier can open each workspace as a herdr workspace, its tabs
  as herdr tabs and its panels as panes, and it reads every pane to find
  agents. You need herdr 0.9.5 or later on your PATH. revier uses the server
  that `herdr` would attach to, and starts it when none runs. The default
  runtime order is now kitty, tmux, herdr: a machine with only herdr uses it.
  When kitty or tmux is installed, set `[hosts] runtime = ["herdr"]`.
  `revier open --attach` and tab targets work with herdr, and `revier doctor`
  knows herdr. So that `revier session restore` resumes the agents and herdr
  does not, set `resume_agents_on_restore = false` under `[session]` in
  herdr's own `config.toml`. Some things do not work with herdr:
  - A focus moves every terminal that is attached to herdr. Attach one
    terminal.
  - revier does not raise the desktop window that shows herdr, a second press
    does not return home on GNOME, and `place` does nothing.
  - While you scroll a pane up, the TUI and `revier agent read --screen` show
    those lines, not the newest.
  - When the herdr server starts, for example at the first open after a
    reboot, herdr brings its workspaces back as shells that revier does not
    know. revier then opens a second workspace or tab. Run `herdr`, close
    those workspaces, then run `revier session restore`.
  - The popup is a kitty window. With herdr and no kitty, run `revier` in a
    terminal.
- **In herdr, agents other than Claude Code show a state.** Before, only
  Claude Code and agents with a `[[probe]]` of your own showed a state, and
  opencode was always `unknown`. Now, in herdr, an agent such as Codex, Gemini
  or opencode shows the state that herdr detects: working, needs you, idle, or
  unknown. A `[[probe]]` that you declared for that agent still wins. Outside
  herdr, opencode still shows no state.
- **The TUI and `revier shutdown` show each step of a shutdown or a restore
  while it runs, and ctrl+c stops between steps.** Before, a shutdown or a
  restore could run for a minute and showed nothing until it ended: the TUI
  showed one line, and the CLI printed one table at the end. A host that hung
  on one step looked like a hung revier. Keys and clicks in the TUI still acted
  on a half-changed desktop, and ctrl+c killed `revier shutdown` or
  `revier session restore` in the middle of a step. Now:
  - The TUI shows each step of a shutdown, a close or a restore, and its
    result. No other key or click does anything until it ends.
  - `revier shutdown` and `revier session restore` print one line per step:
    its name before the step, its result after it. A hung step is the last
    line.
  - ctrl+c lets the running step finish, then stops. revier counts and lists
    the steps it did not reach, and the TUI stays open to show the result. A
    restore stopped after its last target says `return home cancelled`. A save
    stopped by ctrl+c writes no incomplete session. An alt+del stopped
    during its last close still deletes the entry.
  - When a step hangs, a second ctrl+c quits at once and also stops the
    command that the step waits for, such as kitten, tmux, ssh, `wctl` or
    claude.
- **After a full shutdown, the next start offers to restore it.** Before,
  the next start offered nothing, the restore was three keys deep on the
  sessions screen, and the TUI stayed open after the shutdown. Now revier
  remembers a shutdown of all of every project. The TUI and the popup show the
  result for about 1.5 seconds, then quit; any key quits at once. The next
  start of the TUI or the popup opens on a dialog, for example
  `revier was shut down at 18:30.`, with Restore this session, Pick another
  session, and Start fresh (or Esc). A TUI that stays open, or a hidden popup,
  while `revier shutdown` runs in another place shows the same dialog at its
  next refresh or raise. The offer ends when you open something first, with a
  desktop key, `revier go`, `revier open` or `revier run`, and when
  `revier session restore` starts. revier does not remember the shutdown, and
  the TUI stays open, when:
  - you shut down one project, or closed with del;
  - the shutdown found nothing to close;
  - revier could not write what it remembers;
  - you opened something while the shutdown ran;
  - you stopped it with ctrl+c before its last step. A ctrl+c after its last
    step started keeps it.
- **`revier session list` shows why each session was saved.** Before, a
  session without a name showed a dash on the TUI sessions screen and a blank
  NAME in `revier session list`, and you could not tell the saves of a
  shutdown, a project close and a save by hand apart. Now
  `revier session list` has a REASON column: `shutdown`, `project closed` or
  `saved by hand`. The TUI sessions screen shows the reason where a name is
  missing. A session that an older revier saved shows `unknown`. NAME is still
  the value that `revier session restore` accepts.
- **The shutdown button moved to the sessions screen.** Before, the top line
  of the TUI had a shutdown button. Now the sessions screen (alt+s) has the
  save and shutdown buttons on its top line, and alt+q there opens the
  shutdown. alt+q in the project list still opens it, and Esc goes back to
  where you opened it.
- **A restore no longer brings each window that it opens to the front, and
  the TUI comes back to the front when the restore ends.** Before, a restore
  raised every window that it opened, so the desktop flipped through each
  editor and browser, and the last window hid the result of the restore. Now
  revier still finds and places each window, but does not raise it. GNOME
  itself still shows most new windows over the TUI. A terminal that a restore
  opens still gets the focus, so its tabs come up as saved. When the restore
  ends (done, failed or cancelled), the TUI or the popup brings its own window
  to the front once. A TUI in a terminal that revier does not list stays where
  it is. A normal key press still raises the window that it opens.
- **A `[[probe]]` named `opencode` now runs.** Before, revier ran its own
  opencode probe before your `[[probe]]` entries, so a `[[probe]]` named
  `opencode` never ran. Now the Claude Code probe runs first, then your
  `[[probe]]` entries in file order, then the probes that come with revier.
- **A press that opens a window, and each step of a restore, end sooner.**
  Placing each window takes about 150 ms less, and revier finds a new window
  sooner.
- **A new terminal window is placed also when another host does not
  answer.** Before, when one other host, such as tmux or herdr, could not
  list what it runs, revier left the new terminal window where it opened.
- **A del or alt+del question from before the popup hid no longer answers
  itself with your next key.** Before, when you pressed del or alt+del in the
  popup just before it hid, for example while the window that Enter opened
  came up, the popup could hide with the question still open. The next raise
  showed that question, and the first key answered it: Enter closed the
  project, and after alt+del also deleted the project file. Now a raise drops
  a question from before the hide. Press del or alt+del again. When you press
  a key, click or turn the wheel before the window comes up, the popup now
  stays on the screen.
- **`revier open --attach` in a tmux pane no longer ends with an error.**
  Before, in a pane of the tmux server that holds the workspace, the command
  switched the pane to the workspace and then printed
  `sessions should be nested with care, unset $TMUX to force`. Now it switches
  the pane, prints the workspace, and exits 0. A terminal that you started
  from a tmux pane still attaches.

## v0.19.0

- **A wrong `[ui]` value or `[[probe]]` in `config.toml` no longer stops every
  command.** Before, one such mistake stopped every command that reads the
  projects: the TUI, the desktop chords and `revier popup`. `revier doctor`
  showed only that one error. The mistake could be a `[[probe]]` without
  `name` or `exec`, an unknown `theme` or `glyphs`, or a `trigger_key` that
  revier cannot read. Now only the wrong value is affected:
  - An unknown `theme` or `glyphs` uses its default.
  - A `[[probe]]` without `name` or `exec` does not run.
  - A `trigger_key` that revier cannot read stops only `revier keys status`,
    `install` and `uninstall`. They do not bind alt+space in its place, and
    the TUI help shows no trigger key.

  `revier doctor` names each mistake under the `config.toml` heading and
  exits 1. Correct the value. revier still stops every command when
  `config.toml` is not valid TOML, or when a value has the wrong type, such as
  `theme = 3`.
- **The config screen (alt+c) shows the problems of `config.toml`.** Before,
  the TUI showed none of them. The one warning line on stderr disappeared when
  the TUI started, and only `revier doctor` named the problems. Now each
  problem shows above the rows of the screen, and a long problem wraps. A
  problem can be an unknown theme or glyph set, a trigger key that revier
  cannot read, an action, shared target or `[[status]]` that cannot be used,
  or a `[[probe]]` without `name` or `exec`. A theme name with a typo now
  shows as the default theme, and this screen tells you why. If `config.toml`
  stops being valid TOML while the TUI runs, the screen shows the path and the
  reason the next time you open it. The screen reads the list again when it
  opens, after each change you make on it, and when the TUI reads the files
  again without an error. When you choose a valid theme on the screen, its
  problem goes away.
- **An agent whose Claude Code conversation is gone starts empty, and revier
  tells you.** Claude Code keeps no conversation for an agent that never got a
  prompt. It also deletes conversations older than `cleanupPeriodDays`, which
  is 30 days by default. Before, a restore resumed such an agent anyway.
  Claude Code stopped at once with `No conversation found with session ID`,
  the window showed a failed command, and the restore counted the agent as
  resumed. Now the agent starts empty in the directory where it worked. The
  restore summary adds, for example, `2 agents empty: conversation gone`. The
  sessions screen shows `empty: its conversation is gone`, also in the plan
  before you restore. `revier agent new --resume <id>` does the same check,
  and so does the agent of a linked project when its host runs this version.
  Both print `revier: warning: <id> was not resumed (conversation gone)` and
  then tell you that the agent starts empty. For the agent of a linked
  project, only that warning on the host tells you: the restore summary and
  the sessions screen still count it as resumed.
- **A double click in the TUI opens only the row that you clicked two times.**
  Before, a refresh between the two clicks could move another project or agent
  into the place that you clicked. For example, a project that needs you moved
  to the top, or an agent closed and the rows below it moved up. The second
  click then opened that other row, which you had clicked only once. This was
  also true for the agent and target rows of the pane and for the rows of a
  screen. Now a double click counts only when the same project, agent or
  target is still in the same place. If the row moves, the second click is a
  new single click.

## v0.18.0

- **Action required: a target with a key cannot be named `popup`.** The
  trigger key, the chord that opens `revier popup` (alt+space by default), is
  now named `revier: popup`, not `revier: picker`. A target that has a `key`
  and is named `popup` or `picker` is refused at load, and `revier doctor`
  names it. Rename the target. Then run `revier keys install` once. It renames
  the old `revier: picker` entry in GNOME Settings and prints `renamed` for
  that row. `--dry-run` shows the rename too. A shortcut that you bound to
  revier by hand keeps your name. `revier keys status`, `install` and
  `uninstall` name the row `popup`, also in `--json` (`"target": "popup"`,
  before `"picker"`). Change a script that reads the old name.
- **Action required: a panel `kind` must be `agent`, `shell` or `tool`.**
  Before, revier accepted any value without a message. A typo such as
  `kind = "agnet"` made the panel a `tool`, so a restore did not resume its
  conversation, a link did not fill its command, and `revier agent new` did
  not copy it. Now revier refuses only that target, and `revier doctor`
  shows `target "<name>": panel <n> has kind "<value>"; use agent, shell or
  tool`. Correct the value. A panel with no `kind` is still a `tool`.
- **Action required: an unknown name in `[hosts]` makes `revier doctor`
  fail.** An unknown name in `hosts.runtime` or `hosts.window` is reported
  under the `config.toml` heading, with the known names, and doctor exits 1.
  This also applies to a name after a host that works, or after `none`, which
  no command reported before. Correct the name or remove it from the list.
  Doctor does not check if a host works.
- **A user guide is on
  [GitHub](https://github.com/hk9890/revier/tree/main/docs/user-guide).** It
  has pages for getting started, concepts, the TUI, projects, agents, links,
  configuration, CLI commands, troubleshooting, statuses and agent probes. It
  also has one page each for kitty, tmux, Ghostty, GNOME, Claude Code and
  opencode. `revier assist --reference` now prints the configuration, status
  and probe pages of the guide, so the assistant also gets the status and
  probe formats.
- **revier sees an agent in a tmux pane that an interpreter runs.** Before,
  revier showed no agent state for an agent that started as, for example,
  `node .../bin/claude`, and an agent typed into a shell pane showed as
  `unknown`. Now, in tmux as in kitty, the agent shows its state in the TUI,
  the agent list and probes, and a session save records it. An external probe
  gets the whole command line and the foreground pid of a tmux panel.
- **`revier <command> --help` prints that command's usage and exits 0.**
  `-h` and `-help` do the same. Before, most commands printed a different
  usage text and exited 1, and some were refused or contacted the hosts.
  Help opens no window and contacts no host. `revier link help` and
  `revier <family> help` print the usage. `revier help` now names every
  command and flag. `revier agent help` says that `agent prompt` also
  refuses an agent whose state is unknown, as an opencode agent always is.
  For such an agent, use `agent send-keys`. An unknown flag is reported
  once. Each word after `--` is text, also a word that starts with a dash.
- **The agent mirror shows the whole screen.** v0.17.0 cut Claude Code's
  screen above its input box. When Claude Code drew something under the box
  or in its place, such as the background-agent selector or the workflow
  view, the cut was in the wrong place. Now the mirror shows the agent's
  whole screen, the input box included.
- **`revier each log` prints a command that you can paste into a shell.**
  Each word of the command and the filter is quoted as a shell reads it.
  Before, `sh -c 'echo a b; true'` showed as `sh -c echo a b; true`, and a
  filter that held a single quote showed incorrect quotes.
- **`revier session list` and the sessions screen count every saved
  agent.** Before, they counted only agents with a conversation, so a
  session could show `0 agents` and then restore three. Session files do
  not change.
- **A restore starts a Claude Code agent in the directory where it
  worked.** Before, a restore started a Claude Code agent that had no
  conversation yet in the project directory. An agent with a conversation
  resumes it as before.
- **The tmux host names the command that does not start.** Before,
  `revier open` failed with a raw tmux error such as `no such session: $0`.
  Now a `launch` or panel command whose program is not on PATH is refused
  before tmux starts, with `the <kind> panel's command "<prog>" is not on
  PATH`, or `the command "<prog>" is not on PATH` for a launch or a panel
  with no kind. A command that exits at once gives `... command "<cmd>"
  exited as soon as it started`. A program given as a path is not checked in
  advance. Install the command, put it on PATH, or correct the command.
- **A target that no host can open is named in the error.** `revier go`
  printed only `no host can realize this target`. Now the message names the
  target, its project and the kind of host that is missing, for example
  `target "editor" of project "myproj" has only a window realization, and
  no window host is configured or available`.
- **`revier doctor` gives better advice.** In a link project, doctor tells a
  target with no realization to add a `[target.remote.window]` or
  `[target.remote.runtime]` table. Before, it told you to add a
  `[target.window]` table, which a link project refuses. A value of the wrong
  type is advised on its type, not on TOML syntax. A refusal such as
  `action "c" runs nothing` prints once, under its name, not two times. A
  doctor run that finds problems is no longer written to the log as an
  error.

## v0.17.0

- **alt+a raises the config assistant beside the surface.** Before, alt+a
  handed the surface's terminal to Claude Code until it exited. Now it raises
  `revier-config-assistant`, a project that revier builds in: Claude Code in a
  workspace of its own, briefed to change the configuration and to find what
  is wrong with it. Its row has a cog where other rows have a folder. Like any
  other project, it shows in the agent list, a saved session restores its
  conversation, and a second alt+a raises the same window. It continues the
  conversation you held with it last, also the one from the old hand-over. A
  second agent there, while the first one runs, starts a new one. It is not
  told which project the cursor is on, so name the project. The surface reads the files again when it gets
  the focus back. A project file with the same name replaces the built-in
  project, and the built-in project comes back when that file goes. Another
  machine's built-in project is not offered as a link. With no runtime, alt+a
  hands the terminal over as before. When the assistant cannot start, its
  window stays open and shows why until you press Enter.
- **A `[[status]]` shows a command's output on the surface.** A `[[status]]`
  table in `config.toml` runs a command and shows what it prints at one of
  these places: an end of the rule under the top line, the end of the pane's
  first line, or a section of the pane for the selected project. Examples are
  an account's usage limits or a CI result. A project file adds its own status
  to the pane, or changes a shared one. The command can mark its output as a
  warning or as critical. When a run fails, the last answer stays, dimmed.
  `revier doctor` names a table that it refuses. `revier assist --reference`
  prints the format.
- **The pane shows each tab under the target it opens inside.** Before, the
  targets were listed in the configuration order, so a tab looked like a window
  of its own. Now a tab is drawn on a branch line under its container, and a
  glyph marks each window and each container.
- **The agent mirror is easier to read.** A line that is wider than the pane
  now continues on the next line at a word, not in the middle of a word, and
  keeps the indent of its list item. A rule is shortened to fit the pane.
  Claude Code's input box and status lines are left out, so the pane shows more
  of the conversation. `revier agent read --screen` still prints the whole
  screen.

## v0.16.0

- **The surface no longer keeps a CPU core busy.** A TUI or popup left on
  the screen used 60 to 70 percent of a core all the time, with or without
  the focus. With the focus it now uses about 10 percent. In a terminal
  that reports the focus, such as kitty, or tmux with `focus-events` on, a
  surface without the focus refreshes every ten seconds, the working
  spinner stands still, and the hover does not follow the pointer. When
  the focus comes back, it refreshes at once. A launch that is still coming
  up keeps the one-second refresh until its window appears, for at most a
  minute.
- **Enter in the popup hides the popup.** A press that brings a target or an
  agent to the front takes the popup off the screen; the popup key brings
  it back with fresh rows. A press that fails leaves the popup on the screen
  to show why. If you hide and raise the popup again before a slow launch
  lands, the popup stays.
- **A linked host is no longer asked every second.** Before, a linked host
  spent a third of a core answering each surface. Now it is asked at most
  once in five seconds, and a press, or the focus coming back, asks a host
  that answers at once. A host that does not answer is asked less often
  after each round it misses, up to once a minute, and a press or the
  focus that comes back does not ask it again before then. A round to a
  host that stops answering ends after about ten seconds, not after more
  than a minute.
- **A link to the machine revier runs on is left out.** The project files
  are shared between machines, so a link that one machine writes to another
  is read on that other machine too, where it names the machine itself.
  There, revier asked itself over ssh every second for what it lists
  already. Such a link is now left out of every command on that machine,
  by the host's name or by the HostName in `~/.ssh/config`. Only the part
  of a name before the first dot counts, so a link to a machine with the
  same short name in another domain is left out too. `revier doctor` names
  each file it skipped. `revier link` and alt+r do not offer this machine,
  and refuse it as a host.
- **`revier link` and alt+r list a host whose `~/.ssh/config` line uses a
  tab.** A `Host` or `Include` line that separated the keyword from its
  value with a tab was not read.
- **A ctrl+shift target key works inside revier in kitty.** In a terminal that
  reports key disambiguation, such as kitty, pressing ctrl+shift+o in the
  surface runs the target bound to it, as the desktop key does outside, and
  ctrl+o keeps its own meaning. Before, the press arrived as ctrl+o, so a
  target key whose ctrl key the surface used did nothing there. In other
  terminals, keys work as before. The help screen and the footer name the
  ctrl+shift keys that now work.
- **With `NO_COLOR` set, the selected row is bold and a text field shows its
  cursor.** Colour stays off, for any value of `NO_COLOR` that is not empty.
  Before, the surface drew no emphasis at all, and the cursor was invisible.
- **A session saved by v0.3.0 restores without its conversations.** It
  opens its projects as before but resumes no agent conversation. Renaming
  a project that such a session holds rewrites the session, and its
  conversations are then gone for good.

## v0.15.0

- **Action required: `panels` are on a tab target only.** A project file or a
  `config.toml` with `[[target.runtime.panels]]` on a target that has no
  `inside` is refused at load, and `revier doctor` names each file with the
  fix. Give the target the line `tabs = ["agent"]` in its `[target.runtime]`,
  and move the panels into a new target:

  ```toml
  [[target]]
  name = "agent"
    [target.runtime]
    inside = "home"   # the name of the target the panels were on
      # the [[target.runtime.panels]] tables go here, as they were
  ```

  A `dir` on the target moves with the panels: a tab starts in its own `dir`.
  A machine that a link reaches must have this version and its project files
  in this form too, and so must a link file whose home declares `panels`. A
  link home with a window part and a runtime part that has no `launch` is
  refused as well: give the runtime part a `launch`, or remove one of the two
  parts. A session saved before the change restores after it. `revier new`
  writes the new form, and `revier assist --reference` prints a whole file in
  it.
- **A workspace opens with a list of tabs.** `tabs = ["tickets", "agent"]` on
  the runtime of the home target is the order, and `active = "agent"` is the
  tab that has the focus. Each name is a target with `inside = "home"`, which
  holds `panels` or a `launch`. The key of a listed tab goes to that tab and
  opens no second one, also after the first panel of the tab has ended. A
  workspace that is open already keeps its tabs as they are.
  `revier agent new`, `revier shell new`, a save and a restore take the agent
  and the shell from the listed tabs, so the conversation in the `agent` tab
  is resumed. A linked project opens with one tab, `agent`, which holds its
  agent and its shell.
- **The target form has `tabs` and `active`.** The config screen and the
  project screen can make the target that lists its tabs, and change the
  order and the tab that has the focus. A target that lists a tab is saved
  after the tab exists.
- **A refusal on a linked project names a fix that works there.** Panels on a
  target of a link go into a tab of its home, and panels on the home go into
  the tab `agent`. A link whose home has the name `agent` is refused for the
  name. `revier new` is refused beside a shared target named `agent` that is
  no tab. The project screen refuses `tabs` and `active` on a link, where it
  dropped them with no message.
- **The mouse works after an action or a clone.** After a key ran an action,
  or Enter cloned a missing project, a click did nothing, and a drag selected
  text that was lost at once while an agent worked.
- **Fast pointer motion no longer types into a filter.** Text such as
  `<35;76;40M` appeared in the project filter with no key pressed, and the
  list then matched nothing.
- **A raised popup no longer shows the states of the moment it was hidden.**
  The list stopped refreshing when the pointer was over the popup at the
  raise, so a closed project stayed listed as open until the next Esc and
  raise.
- **The log says how a surface ended when its terminal closed.** The
  `command` line of the process has `signal`, and the process exits with 128
  plus the number of the signal. Before, a surface whose terminal closed
  wrote no line.
- **A desktop with no focused window is no error on GNOME.** `revier attach`
  says `no window is focused`, where it printed a JSON error, and the popup
  key writes no `resolve: focused window` warning to the log. The
  `popup: launched` line has the id of the window the key was pressed over,
  as `over`, and an empty one when no window had the focus.
- **The pane beside the project list shows the terminal of one agent, as the
  pane beside the agent list does.** The section is headed `Screen`, follows
  the agent each second in its own colours, and the wheel scrolls back
  through it. It showed the agent's last message, set again from Markdown,
  with the turn above it; both are gone. An agent of any harness is shown
  now, and so is an agent of a linked project in a terminal here.
- **The pane no longer puts an agent with a message before one without.** It
  shows the agent that needs you, else one at rest before one working, and
  the last to speak among equals. It keeps that agent until another needs you
  more, so an agent that speaks does not take the screen from its equal.

## v0.14.0

- **The pane shows the turn an agent is in, above its last message:** your
  last prompt, the tools the agent called since with the failures counted,
  and the call it is running or waits on you for. The section is headed
  `Last turn`. A Claude Code agent that has called tools and said nothing yet
  now shows them, where the pane said nothing could be read.
- **Action required for an out-of-tree probe that compares an `AgentDetail`
  with `==`:** the type holds a slice now, so the comparison no longer
  builds. Call `IsZero` in its place.
- **`revier agent read` prints what an agent said last.** With `--screen` it
  prints the text of the agent's panel, and `--screen --lines <n>` prints the
  last n lines of the panel and its scrollback. Both print plain text, with
  no escape sequence in it. The last message needs an agent on this machine
  whose harness keeps a conversation revier can read, which Claude Code
  does; `--screen` works for every harness and for a linked project.
- **`revier agent send-keys` types named keys into an agent, whatever it is
  doing.** It answers the dialog that `revier agent prompt` refuses, and `esc`
  interrupts a turn. The keys are `esc`, `enter`, `tab`, `shift+tab`, `space`,
  `backspace`, `up`, `down`, `left`, `right`, `ctrl+c`, or one character. One
  unknown name types none of them.
- **`revier agent new --no-focus` adds an agent and leaves the focus where it
  is.** It raises no window and prints the address of the new agent,
  `<project>:<panel>`, which `agent wait`, `prompt`, `read` and `send-keys`
  take once the harness in the tab has started. Under kitty, a kitty OS
  window that does not hold the keyboard still shows the new tab.
- **Action required when `XDG_RUNTIME_DIR` is not set, under kitty:** revier
  starts no kitty for a workspace and says so. It started one. Set
  `XDG_RUNTIME_DIR` to an absolute path, which a login session does. A
  workspace in a kitty that revier already reaches still opens, and so does
  the popup.
- **Action required for a script that reaches a kitty revier started:** the
  control socket is `unix:$XDG_RUNTIME_DIR/kitty-<pid>`. It was
  `unix:@kitty-<pid>`, and for the popup's kitty the one `listen_on` in
  `kitty.conf` names. Pass the new address to `kitten @ --to`.
- **A kitty that revier starts listens on a socket file only you can reach.**
  It listened on the abstract socket `@kitty-<pid>`, which every user of the
  machine can connect to, and through it read and type into each kitty
  window. The popup's kitty gets a socket file of its own, and without
  `XDG_RUNTIME_DIR` it listens where `kitty.conf` says.
- **revier finds a kitty that `kitty.conf` puts on a socket file.** Set
  `listen_on unix:${XDG_RUNTIME_DIR}/kitty` to close the kitty windows you
  start yourself to other users too. A kitty on `@kitty-<pid>` is still found
  in this release, and no longer in the next.
- **A command acts on the state as it is when it acts.** `revier open`,
  `agent`, `session` and `shutdown` used the state read when the command
  started, so a window another process bound in the meantime was not found by
  its binding.
- **A project can be renamed or deleted 5 seconds after one of its actions
  ran.** The surface refused both for 60 seconds, the wait that belongs to a
  target's window.
- **A state file that cannot be read no longer stops a command.** The command
  runs with nothing remembered and the log says why, as the surface does.
- **A theme change repaints the query of the agent list and the name field of
  a session.** Both kept the colours of the theme before.
- **A folder that appears while the surface asks to clone into it is added as
  it is, and the footer says the clone URL is ignored.** Nothing was cloned
  and nothing said so: the project recorded the URL as its repository and was
  opened as if it were cloned.
- **A press and `revier list` say `could not save state` on stderr when the
  state file cannot be written.** Only the log said it; `revier attach` and
  `revier run` already did.
- **Action required for an out-of-tree runtime adapter:** a runtime's
  `Capabilities` no longer have the fields `Layout` and `Persistent`. revier
  never read them. An adapter that sets them no longer builds: delete the two
  fields from what it returns.
- **Action required for a `[[probe]]` script that reads `kind`:** under tmux,
  a pane that runs claude, opencode or aider reaches the script with the kind
  `tool`, as it does under kitty. It was `agent`. A pane that holds a `dash`,
  a `ksh` or a login shell alone has the kind `shell`. It was `tool`. Match on
  `command` in its place.
- **An agent started from a login shell, a `dash` or a `ksh` is found under
  kitty.** The shell was taken for the pane's program, so the agent was not
  listed, saved or counted by a close.
- **`revier agent prompt` says that a pane holds a shell for `dash`, `ksh` and
  a login shell too.** It refused such a pane with `no probe recognises what
  runs in it`, which sent the reader to the probes.
- **revier knows `ash`, `mksh`, `tcsh`, `csh`, `nu`, `elvish`, `xonsh` and
  `pwsh` as shells.** What the three entries above say of a `dash` and a
  `ksh` holds for each of them.
- **`revier events` prints a line that a linked host recorded with `link`,**
  the project here that links to the host's project, where one does. The
  line's `project` is the name on the host, so a reader had to ask `revier
  list --json` to join the two. Where two projects link to one, `link` is the
  first by name.

## v0.13.0

- **Action required for an out-of-tree remote adapter:** the `Remote` port has
  a new method, `Events`. An adapter without it no longer builds.
- **`revier events` prints what revier did in each project,** one JSON line
  per event: a target run or raised, an agent focused, an agent or shell tab
  opened, an action run, and the conversation each agent held. `--days` sets
  how far back it reads. The events are kept in
  `~/.local/state/revier/events.jsonl`, which revier never prunes. It counts
  nothing, so `jq` or a script decides what "most used" means.
- **`revier events` also prints what each linked host recorded,** with its
  `host`. This needs this version of revier on the host; an older one is named
  on stderr and the other events are printed. `--local` asks no host.
- **A linked host that is slow or gone no longer holds the project list.** A
  project closed in the surface stayed listed as open for eight seconds while
  one linked host did not answer. The rows refresh from this machine alone
  now, and each host's answer is laid over them when it arrives. A link's pane
  says `surveying` until its host has answered once, in place of a checkout
  reported missing.
- **A close no longer waits for a linked host it is not about.** With a host
  that was gone, a close of a project on this machine took 10 seconds, and 60
  to 90 with a host that hangs. A close waits only for the hosts of the links
  it closes.
- **A linked host that takes the connection and says nothing holds a save for
  ten seconds,** in place of thirty. The session saved before a close lost the
  conversations of the agents on this machine when a link to such a host was
  open.
- **A query keeps the list's order.** `cap` put a stopped project above an
  open one, because the match alone decided the order. The rows stay in the
  groups the list sorts them into, and within a group a row that holds the
  query whole stands above one that holds its letters apart.
- **A host that fails on every refresh no longer fills the log.** One linked
  host that refused the key wrote 53456 warnings in a day. Each different
  cause is written once until the host recovers.

## v0.12.1

- **A hidden popup comes back in place on GNOME,** in place of the animation
  that grew it out of a corner of the monitor. A window you minimized by hand
  comes back the same way. This needs a wctl whose `activate` takes
  `--no-animation`, with its extension loaded in the shell; with an older one
  the window comes back with the animation as before.

## v0.12.0

- **Action required: `alt+space` is the surface's own key now.** An
  `[[action]]` bound to `alt+space` is refused at load and named by
  `revier doctor`; give it another key.
- **The key that opens revier, pressed again on it, shows every agent in one
  list,** in the project list's place: every agent of every open project, the
  ones that need you first, then the working ones, then the ones at rest, the
  latest to speak on top. A row is the agent's state, what it is on and how
  long ago it spoke, over its project and the worktree it works in. The cursor
  starts on the agent that asked last. Enter goes to the agent and `del`
  closes its tab. revier always opens on the projects.
- **Beside the agent list the pane shows the agent's terminal as it is now,**
  once a second, in its colours. The wheel scrolls back through it, and a line
  wider than the pane continues on the next.
- **The same key switches the lists on a revier in a terminal of your own,**
  not only on the popup. With no revier in the focused window it raises or
  opens the popup as before.
- **A top line too narrow for every button ends in `≡`.** A click on it shows
  the remaining buttons.
- **Esc hides the popup at once on GNOME,** in place of the minimize animation
  that shrank it into a corner of the monitor. This needs wctl 0.13.0 with its
  extension loaded in the shell; with an older one the popup hides with the
  animation as before.
- **The cursor keeps its place when the project under it closes.** A closed
  project sorts down among the stopped rows and took the cursor with it, away
  from the open projects. The row that moved up is selected now, however the
  project closed: `del`, a shutdown, or a window closed by hand. A shutdown
  that closes everything puts the cursor on the first row.
- **A project name with a colon is refused before anything is written.**
  Renaming a project that was already refused for another reason wrote the
  file under the new name and removed the old one. The link dialog says the
  colon as it is typed, in place of refusing on Enter, and its message is no
  longer cut before it says what the name breaks.
- **`revier list --json` names the directory an agent works in,** as the
  agent's `dir`, when it is not the project's own.

## v0.11.0

- **Action required: `alt+t` is the surface's own key now.** An `[[action]]`
  bound to `alt+t` is refused at load and named by `revier doctor`; give it
  another key. A target bound to it keeps its desktop binding and does nothing
  inside the surface.
- **The pane ends in what one of the project's agents said last**, and how
  long ago, in place of the directory tree the path above it already named.
  Without a keypress it shows the agent that needs you, else one with a
  message to show, one at rest before one working, the latest to speak among
  equals; moving the agent cursor chooses instead, and the choice holds until
  another project is under the list's cursor. A message too long for the room
  keeps its end, where an agent says what it did and what it needs. Only
  Claude Code agents are read, and only ones on this machine; for anything
  else the pane says so.
- **Tab now walks the projects and the agents; alt+t reaches the targets.**
  Tab no longer stops at the targets, which have no filter field of their own
  any more, and Tab from the targets goes back to the projects. One click
  selects a target or an agent row and a second opens it, as on a project row,
  so a single target can be reached for `del` and `alt+del`.
- **The top line says which revier is running,** at its right end, where the
  terminal is wide enough for the buttons and the version both. A released
  binary and one built from source no longer look the same.
- **A project open only because you attached a window to it now reads as
  open.** Its row carried no mark, the pane said "stopped" and it sorted with
  the closed projects, while the targets listed right under those facts showed
  it attached and running.
- **A link's row no longer counts agents you cannot reach from here.** A
  project on another machine listed every agent in it, including the ones
  opened over there, so a row drawn as closed counted an agent and Enter on it
  refused: there is no window here to raise. The same held the other way for
  an agent this machine serves to a terminal elsewhere. `revier list` counts
  the same way; `revier list --json` still reports every agent the survey
  found, which is what the revier on the other machine reads.
- **Restoring a link that was open on something other than its home target no
  longer comes back empty.** The save recorded the target and left the agent
  in it out.
- **A message an agent wrote can no longer repaint the surface.** Agents quote
  what tools print, and a captured colour diff, a progress line or a window
  title in that quote was passed to the terminal as an instruction rather than
  shown as text.
- **The surface no longer crashes on a table whose header holds a tab.**
- **The pane no longer flickers or loses the agent you chose** when the
  terminal retitles its window on every refresh.
- **A click on the message no longer runs the row it is level with,** and a
  click on another project's row is no longer half of a double click.
- **A long-running surface no longer grows** by holding on to the last message
  of every agent that has ever run in it, and no longer re-reads every Claude
  Code project folder on every refresh for an agent that has written nothing
  yet.
- **The daily log no longer gains a warning per agent per refresh** for agents
  there is simply nothing to read for - one whose session is not listed, or
  which has not spoken yet.
- **The surface says "running" in one voice.** The clone hint, the link
  dialog's status word and the save screen's count of open projects each read
  differently from the rows beside them.
- **`alt+t` is offered in the footer only where it does something,** and the
  footer no longer calls Tab "next section" in the targets, where it goes back
  to the projects.

## v0.10.0

- **Action required: `del` and `alt+del` are the surface's own keys now.** An
  `[[action]]` bound to `delete` or `alt+delete` is refused at load and named
  by `revier doctor`; give it another key. A target bound to one keeps its
  desktop binding and does nothing inside the surface.
- **`del` closes the row under the cursor, `alt+del` deletes what the
  configuration holds of it.** On a project row that is the whole project, on
  a target row that target, on an agent row that agent. A delete closes first
  and asks before it writes, so a delete the file would refuse costs no
  window. `alt+del` on a link unlinks it and changes nothing on its host.
- **Closing a tab closes every panel in it.** Before, the panel the target is
  found by went and the rest stayed on screen while revier said "closed". An
  agent working in any panel of that tab refuses the close, including one
  that appeared while the confirm was on screen.
- **One project revier cannot read no longer stops the others closing.** A
  shutdown with a dead remote host used to refuse everything, and `--force`
  was the only way past - which also closed every busy agent on the machine
  unasked. Now the unreachable project's own targets are left open with the
  reason beside them and every other project closes. `--force` means one
  thing: do not refuse a busy agent.
- **A slow or unreachable host no longer makes a shutdown fail or close
  nothing.** Reading the agents again, saving the session and closing each
  get their own time to do it in. Ctrl-C still stops a shutdown or a restore
  at any point.
- **A busy agent is protected in more places.** An agent in a terminal you
  attached to a link by hand was invisible to a shutdown and was ended
  mid-turn; so was one in a project the survey could not reach. Both refuse
  the close now. An agent that both a link's host and this machine report is
  listed once, not twice.
- **The surface opens with the rows above the starting project in view**
  rather than with that project alone on the last line, and the rule over the
  list carries the total agents in each state, in the column the rows count
  in.
- **Deleting a project leaves the cursor on the row that took its place,**
  instead of jumping to the top of the list.
- **A workspace whose first panel could not be marked still opens.** Before,
  `revier go` reported a failure with the window already on screen, and the
  next press opened a second copy. The only thing lost is that a return home
  from a tab may land in the wrong pane.
- **Agents no longer all read as unknown when a command is run from a
  directory that was removed** - a worktree deleted while a shell sat in it.
  `revier status`, `list`, `doctor` and `shutdown` were affected; the surface
  was already fixed in v0.9.0.
- **A return home lands in the pane revier opened the workspace at.**
- **A new project writes a home target of its own** when no shared target in
  `config.toml` is home.
- For anyone writing a `[[probe]]`: the optional `since` field is gone from
  the state a probe reports. Nothing read it. A script that still prints it
  is not refused; the value is ignored.

## v0.9.0

- **Esc hides the popup instead of closing it.** The next press of the
  desktop key raises it with the cursor and the query where you left them,
  and the agent states arrive in a fraction of the time a cold start took.
  The popup opens on the project of the window you pressed the key in, and a
  project made, edited or deleted while it was hidden shows at once. Where
  the window manager cannot hide a window, Esc closes the popup as before.
- **A linked host answers over one shared ssh connection.** The first call
  opens it and the calls after it cost milliseconds instead of a handshake,
  for ten minutes after the last use.
- **A window manager that does not answer costs only its own targets.**
  Before, one timeout emptied the whole view and every key. Now those targets
  show as unknown with the reason, a press on one is refused with it, and
  every other target works. The footer and `revier list` name the host that
  did not answer. A project with an unknown target cannot be renamed or
  deleted until the host answers.
- **A mistake in one `[[action]]` or one shared `[[target]]` in `config.toml`
  disables only that entry.** Before, it stopped every project, the TUI, the
  desktop keys and the popup. `revier doctor` reports `config.toml` under its
  own heading.
- **`revier open` and Enter in the TUI do the same thing.** A running
  workspace is raised, a start into a missing checkout with nothing to clone
  from is refused with the reason, and a project with no home target says so.
- **Agents no longer all show as unknown after the directory revier started
  in is removed,** for example a worktree deleted under a running TUI. Before,
  only a restart of revier brought them back.
- **A project rename that is interrupted no longer cuts a saved session
  short.**
- **`revier new` accepts a local checkout at the same path as a link's
  remote checkout,** as the TUI already did.
- **`revier session --help` prints usage** instead of failing with an unknown
  command.
- **The pane's first row reads `Project  <name>  edit alt+e`,** and every key
  hint is grey.
- **revier is licensed MIT.**

## v0.8.0

- **Action required if a project file has a `name = ...` line: delete it.**
  The file name is the project's name now. A file that still has the line is
  listed as invalid and does not open until the line is gone.
- **Action required if a link file declares its own targets: move each
  `[target.window]` or `[target.runtime]` table to `[target.remote.window]` or
  `[target.remote.runtime]`.** A link's targets are its remote part. A link
  that writes a local part has that target refused.
- **Action required for a link made before this release: run `revier
  doctor`.** A target whose template reads `{{.Path}}` or `{{.GitURL}}`
  renders nothing on an older link, and is now refused instead of opening an
  editor on nothing. Add the host's `path` and `git_url` to the link file, or
  make the link again. A new `revier link` records both.
- **A mistake in a project file disables only what is wrong.** Before, one
  bad file stopped every project, the TUI, the desktop keys and `revier
  popup`. Now a bad target shows as invalid and its key says why when
  pressed, a bad file stays listed with the reason, and every other project
  works. Every command warns once on stderr.
- **`revier doctor` lists every problem in the project files,** each under
  its file with the edit that fixes it, and exits non-zero when it finds one.
- **alt+e opens a project screen instead of `$EDITOR`.** A click on the
  project's name at the top of the pane opens it too. You type the name, path
  and git URL in place, and a new name renames the project, its file and its
  saved sessions. Every target the project has is listed with the file it
  comes from. An edit to a target shared with `config.toml` is written to the
  project file as the values that differ, and alt+d on it gives the shared
  target back. A rename is refused while a target's pattern holds the old
  name, and names the value to change.
- **A shared target can say what it does for a project on another machine.**
  In `config.toml`, `[target.remote.window]` or `[target.remote.runtime]`
  beside the local part gives every link that target, for example VS Code
  over ssh where a local project opens IntelliJ. A shared target with no
  remote part is not given to links.
- **A link's workspace is tabs of your terminal.** It opens an agent tab and
  a shell tab, each an ssh that runs the project's agent or shell on the
  host. Tabs, scrollback, keys and focus are your terminal's, with no tmux in
  between, and the host needs no tmux. An agent ends with its tab or its
  connection; a saved session resumes it on the host.
- **A link's agents show their state on a host whose login profile sets the
  PATH.** Before, revier ran on the host without the profile, so claude was
  not found and every agent read as unknown. A host whose shell is fish, or
  whose profile prints, no longer breaks the survey.
- **The popup lists every project in about 80 ms.** Before, it showed
  "surveying" until every linked host answered. The names come first, and the
  state marks and counts appear when the hosts answer. A delete or a rename
  waits until then.

## v0.7.0

- **Action required if an action uses Home, End, Page Up, Page Down, Up,
  Down, Enter, Tab, Shift+Tab or Esc: give it another key.** The TUI now uses
  these keys itself, so such an action never ran. It is now refused at
  startup with "one of revier's own keys".
- **A project row counts its agents by state.** The right column shows one
  glyph and count for each state, with the state closest to needing you
  first. Each state keeps its own column, so the counts line up from row to
  row. The activity line, the open targets and a missing checkout are now
  only in the pane.
- **Home, End, Page Up and Page Down move the cursor.** They move it in the
  project list, the pane's sections and the link dialog. Home and End no
  longer move the cursor in the query; ctrl+a and ctrl+e still do.
- **A host's project list in the link dialog filters as you type.** Esc
  clears the query before it steps back.
- **The new-project screen takes a full path, a name or a clone URL.** Tab
  completes a directory, and an empty field lists the folders your projects
  are in. A full path adds that folder. For a name or a clone URL, you pick
  which of those folders it goes in. revier asks before it creates a missing
  folder or clones into it. A folder that is already there is added with its
  own origin, and a folder that is already a project is refused. A project
  added here records its git origin and is trusted by mise, as `revier new`
  does.
- **The new-project screen refuses your home directory**, as `revier new`
  does.
- **The popup is 1800 px wide on every screen.** On a very wide screen, 70%
  of the width spread the list and the pane too far apart. A screen narrower
  than 1800 px still gets a popup that fills it.
- **Page Up in the agents section moves by a full page.** Before, it moved
  only by the number of rows below the cursor.
- **In the link dialog, the first Esc closes the dialog.** Before, it
  cleared a hidden query that was left from the previous link.

## v0.6.1

- **The popup opens at full screen height.** In v0.6.0 it opened at 70% height,
  leaving blank desktop above and below the window. The width is unchanged: 70%
  on a wide screen, 100% when the screen is too narrow for the detail pane.

## v0.6.0

- **Action required: run `revier keys install` once.** The desktop keys ran
  the scripts `revier-popup` and `revier-go`, which are no longer shipped, so
  Alt+Space and the target keys do nothing until they are installed again.
  The install rewrites revier's own shortcuts in place; the keys now run
  `revier popup` and `revier go <target> --picker`.
- **A new popup opens centred at 70% of the screen, or fills the screen when
  that is too narrow for the detail pane.** A popup already open is raised
  where you left it. The popup needs kitty and the GNOME Window Control
  extension, and `revier popup` names whichever is missing.
- **`revier shutdown` closes what is open, and saves the session first.** It
  closes every project, or one named project, and `--agents` closes only the
  agents while `--targets` closes only what holds no agent. The session is
  saved when it differs from the newest saved one, unless
  `--no-session-save`, so a restore brings back what the shutdown closed.
  While an agent works or waits for an answer it saves and closes nothing and
  names that agent; `--force` shuts down anyway. A window whose application
  asks about unsaved work stays open and is named. In the TUI, alt+q asks
  every project or one, then what of it, and shows the plan before anything
  closes.
- **Action required if an action uses Alt+Q: give it another key.** alt+q now
  opens the TUI's shutdown wizard, so a `[[action]]` with `key = "alt+q"` is
  refused at startup with "one of revier's own keys".
- **The TUI has a sessions screen, on alt+s.** It lists the saved sessions,
  newest first, and the pane beside it shows what a restore of the one under
  the cursor would do to each target and each recorded agent: open or resume
  it, keep what is already open, or skip it with the reason. Enter restores,
  and the pane then says what each step came to. alt+s on the screen saves
  what is open now under an optional name, and names what the save could not
  record.
- **Action required if an action uses Alt+S: give it another key.** alt+s now
  opens the TUI's sessions screen, so a `[[action]]` with `key = "alt+s"` is
  refused at startup with "one of revier's own keys".
- **A restore no longer hangs on a host that never answers.** Each step has
  its own deadline, in the TUI and in `revier session restore`; before, one
  silent host left the TUI on "restoring" for good and refused every later
  restore. A target the restore is launching can no longer be launched a
  second time by a keypress, a save is refused while a restore runs, and an
  agent tab that did not open says why.
- **A search ends as soon as something opens.** A double click, a click on a
  pane row, a target key and an action drop the query the way Enter does, so
  the next popup comes up with an empty field. The cursor stays on the row the
  query found.
- **An agent opened at a panel whose directory is gone starts in the project.**
  When the panel's shell sat in a worktree that was removed, the agent started
  in the root directory instead.
- **Action required on sway: sway is no longer supported.** A `config.toml`
  that names `sway` in `[hosts] window` fails every command with `unknown
  window host "sway"`; remove it from the list.

## v0.5.0

- **Action required: on tmux, every workspace is a session of its own.**
  revier no longer sees workspaces opened by v0.4.0 on tmux: they were windows
  of one shared session. Those windows keep running, but a key launches a new
  workspace beside them. Close the old session (`tmux kill-session`) once its
  agents are done. In return tmux has tabs: `revier agent new` works there, a
  restore brings back every agent, and two terminals on two workspaces no
  longer switch each other.
- **The TUI has three sections: projects, targets and agents.** Tab and
  shift+tab move between them, and each section has its own filter. Enter
  opens a project, runs a target, or goes to an agent's tab and raises its
  window, on a remote project's host too. Esc clears the filter, then returns
  to the projects.
- **A drag selects a box of the screen and copies its text.** The screen holds
  still during the drag, and the text goes to the clipboard on release. Esc
  drops the selection. A click still runs the item it pressed on.
- **In a remote project's window, `revier agent new` and the new `revier shell
  new` open their tab on the host.** Before, the agent key was refused and the
  shell key opened a shell on this machine. A target the link declares locally
  still opens here. A host that runs an older revier is named, with the advice
  to update it.
- **revier writes a log of what it did.** Every operation is one line in a
  daily file under the state root, kept for 14 days, with its duration and any
  error. A failure that repeats on every refresh is written once.
- **The pane's targets and agents line up on one grid**, and a long harness
  name no longer pushes a row out of the pane.
- **A key pressed while a workspace launches no longer opens a second one.**
  This happened when the TUI saved its state at the same moment, or when the
  window came up but could not be focused.
- **On tmux, a key moves only the terminal it was pressed in**, and a grouped
  session (`tmux new-session -t`) shows its workspace's agents.
- **On a machine with no tmux server, every keypress wrote a warning** to the
  log. It no longer does.
- **Enter on an agent works when two kitty processes of one project are
  open.** It was refused as ambiguous.

## v0.4.0

- **A restore brings back every agent, each in the directory it worked in.**
  A save records every agent a workspace holds, including the ones opened by
  hand in extra tabs, and the directory each worked in. An agent that worked in
  a worktree carries on in that worktree, not in the project root. A worktree
  removed since the save starts its agent empty in the project, and the restore
  says so. Sessions saved by v0.3.0 still restore their conversations.
- **`revier agent new` opens an agent beside an open workspace.** In kitty it
  opens a tab with the project's agent panel and its shell, in `--dir`, on the
  conversation `--resume` names. A kitty key can pass the window it was pressed
  in; the README has the `map` line. A restore opens the agents past the
  declared layout the same way. tmux has no tabs, so there a restore names
  those agents as not restored.
- **A target can open as a tab inside another.** `inside = "home"` in a
  target's `[target.runtime]` opens it as a tab of that workspace in kitty,
  for a ticket viewer beside the agents. A second press returns home.
- **A conversation is resumed only by the harness that holds it.** A Claude
  conversation laid over an opencode panel started opencode with Claude's
  resume flag. That agent now starts empty, and the restore names every agent
  whose conversation could not be resumed here.
- **A working agent's glyph spins** in the project rows and the pane.
- **A minimized window is raised by its key.** revier did not see it and
  launched a second copy.
- **A kitty workspace is raised, or the key says why.** A window revier could
  not tell from its siblings was focused inside kitty only, and GNOME showed
  an "is ready" notice instead of the window.
- **An agent is still seen as one after it copies to the clipboard.** The
  clipboard helper Claude Code starts hid the agent, and its panel read as a
  plain tool.

## v0.3.0

- **Action required: an action on alt+n, alt+r, alt+c, alt+h, alt+e, alt+d,
  ctrl+p, ctrl+n or ctrl+c is refused at start.** These keys are revier's
  own, and an action on one of them never ran. Give the action another key in
  `config.toml`; the error names the action.
- **Action required: a Claude agent's state is what Claude Code reports, and
  needs Claude Code 2.1.212 or newer.** revier reads `claude agents --json`,
  so a permission prompt or a question shows as attention on tmux as well as
  kitty, with no hook to install. Update Claude Code; on an older one every
  Claude pane reads as unknown. `CS_STATE` and `CS_TAB` are no longer read, so
  a hook that sets them can be removed. The pane title is the activity line
  only.
- **`revier session save` and `revier session restore` bring the desktop back
  after a restart.** A save records which projects and targets are open;
  restore opens them again from the project files as they read now, leaves
  what is already up alone, and names what has since been deleted. A Claude
  agent in a panel declared `kind = "agent"` comes back on the conversation
  it held. `--dry-run` shows what a restore would open, and `revier session
  list` shows the saved sessions. A save with nothing open writes nothing, so
  it never replaces the session saved before the restart.
- **Targets most projects share are declared once, in `config.toml`.** A
  `[[target]]` there is every project's. A project file overrides any one field
  of it by declaring a target of the same name, and adds targets of its own.
  `revier new` and alt+n write no targets when shared ones exist.
- **alt+c is a configuration screen that applies each change as it is made.**
  It sets the theme, the glyphs, the trigger key and the runtime host, and
  adds, changes and deletes actions and shared targets, panels included. The
  file keeps its comments, and a change that would break a project is refused
  with the project named.
- **The TUI is right on its first screen.** A workspace revier knows only by
  where it last landed showed as stopped, with no agent, until the next
  refresh a second later. Its state and its agent now show on the first
  screen.
- **A top line of actions: new, remote, config, help.** Each is a button and a
  key. alt+n adds a project from a directory on this machine, writing the file
  `revier new` writes; alt+r is the remote link dialog; alt+c is the
  config screen; alt+h lists every key revier answers to, in the
  TUI and on the desktop.
- **A host that cannot be reached says what to do about it.** The remote
  dialog and `revier link` turn ssh's usual failures into one line each: an
  unknown host key, a refused key, a name that does not resolve, nothing on
  port 22, a revier the PATH of an ssh command does not reach, a code-hosting
  service that runs nothing.
- **The remote dialog asks what to name a link.** Enter on a host's project
  offers `rs-<host>-<project>`; typing replaces it, and a name a project here
  already has is said as it is typed and not written. The host's projects are
  listed in the same table as the project list.
- **The pointer lights what it is over.** Rows, targets and buttons take a
  background a step below the selection's. A click on a project selects it and
  a double click opens it; one click runs a target or a button.
- **The header and the border are gone.** The rule over the list carries the
  counts, now by agent state - blockers, working, idle - beside how many rows
  the filter left. The list gains four columns.

## v0.2.0

- **Tab moves the cursor into the pane, and the target list is gone.** The
  list stays on the screen with the pane beside it; Tab moves the cursor onto
  the project's targets and attached instances, where typing filters them,
  Enter runs the one under the cursor, and Tab or Esc brings the cursor back.
  A click on a target row runs it. On a terminal too narrow for both, the
  pane stands in the list's place while the cursor is on it. Clearing the
  query puts the cursor back on the project it was on before the first letter.
- **A project can live on another machine.** A link file, `[remote]` with
  `host` and the project's name there, stands for it here, and revier on
  the host, installed with tmux and the project's own file, reports what
  its agent is doing. The list shows the link as `name@host` with a server
  icon, Enter opens an ssh pane onto the workspace, and `revier agent
  prompt`, `revier agent wait` and `revier run` run on the host, an action
  being one the host's configuration defines. A link may add targets of its
  own. A host that does not answer shows as unreachable and holds nothing
  else up.
- **alt+r links a project on another machine.** It lists the hosts
  `~/.ssh/config` names, then the projects the revier on the chosen host has,
  and Enter on one writes the link and puts it in the list. `revier link
  [host [project]]` is the same three steps as a command, with `--name` for
  a different name here.
- **`revier open --attach` ends with the terminal on the workspace**, on
  tmux. It is what the ssh pane of a remote project runs on the host.
- **`revier list` takes project names** and lists those alone.
- **The rows are a table and the frame takes the whole terminal.** Project and
  agent stand in their own columns on both lines of a row, the list stops at
  the table's width and the pane takes the rest, and on a narrow terminal the
  agent column gives way before the project column.

## v0.1.0

The first release. It ships the `revier` binary and the two desktop scripts,
`revier-popup` and `revier-go`, for Linux x64 and arm64.

- **The TUI shows every project and what its agent is doing.** Projects whose
  agent needs you say so and sort first; the rest read working or idle. Type
  to filter, Enter opens the project's home, Tab lists its targets. A click
  selects a row and a double click opens it.
- **One key runs-or-raises a target, and the same key returns you.** `revier
  go <target>` opens the target when it is absent, focuses it when it exists,
  and takes you back to where you came from when you are already on it.
- **The project is resolved from the focused window.** A desktop key needs no
  working directory: revier reads which project owns the window in front of
  you. `revier attach` binds a window revier did not open.
- **Agent state for Claude Code.** Idle, working, and waiting for you are read
  from the agent's terminal. opencode is recognised but reports no state. An
  external probe command can report state for anything else.
- **Runtime hosts kitty and tmux; window hosts GNOME and sway.** A target
  opened by revier is found again on the next keypress, including windows
  that appear after the launch.
- **Desktop keys on GNOME.** `revier keys install` claims `Alt+Space` for the
  popup and the `Ctrl+Shift` keys for home, editor and web; `revier keys
  status` says who holds each; `revier keys uninstall` gives them back.
- **`revier each -- <cmd>` runs one command in every project's directory** and
  keeps each project's output under `~/.local/state/revier/runs/`.
- **`revier agent wait` and `revier agent prompt`** let a script block until
  an agent reaches a state, and type one line into it.
- **Projects are TOML files** under `~/.config/revier/projects/`; `revier new`
  writes one, and a project whose directory is missing is cloned from its
  `git_url` when opened.
