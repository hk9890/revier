# Running

Call the Skill tool with `run` for the generic launch-and-drive flow.
**Local delta:** everything below wins where the two disagree.
The automated suites are [TESTING.md](TESTING.md)'s.

## The rule

revier manipulates the user's live desktop: it opens terminal windows, raises
editors, and switches focus. **Never verify a change by driving the user's
session.** A stray `Open` steals focus mid-sentence, and a stray `Focus` moves
a window the user is reading.

Every recipe below runs on a private substrate instead: an hc core of its
own, shown in no view, or a werft lease, whose desktop is its own
([Drive the desktop on a werft lease](#drive-the-desktop-on-a-werft-lease)).
Nothing here reaches the user's display, hc core or service manager, with two
exceptions that only read:
[Verify a keybinding without pressing it](#verify-a-keybinding-without-pressing-it)
reads the user's desktop keys and kitty configuration, and both it and
[Verify the setup without the user's desktop](#verify-the-setup-without-the-users-desktop)
ask the user's running wctl extension.

`revier setup install` and `revier setup uninstall` rewrite the user's
desktop keys, kitty configuration, window rules, top-bar extension and the
shell's list of enabled extensions; the kitty configuration and the rules are
often links into a dotfiles repository. Leave them to the user, except on the
scratch files of [Verify the setup without the user's desktop](#verify-the-setup-without-the-users-desktop);
`setup status` and `--dry-run` read only. In a lease, run them.

Run `mise run build` first. The recipes call `./bin/revier`, and a fresh
worktree has none.

## Drive the CLI against a scratch configuration

`REVIER_CONFIG_HOME` and `REVIER_STATE_HOME` redirect revier away from the
user's projects and state. `hcp` runs a command on a private hc core: its own
config, state, runtime directory and socket, and no session bus. Any `hc`
command starts a core when none answers its socket, so run every `hc` and
every `./bin/revier` through `hcp`. revier starts a core as the unit
`revier-hc-<socket hash>` of the user's service manager; under `hcp` it reaches no manager
and starts the core detached. `REVIER_SSH_CONFIG` points the remote screen's
"new" (alt+r, then alt+n) and the check for this machine at a scratch ssh
configuration instead of `~/.ssh/config`.

Run each recipe as a file, because a Bash call keeps no variable and no
function, and the worktree check refuses most commands after a `.`:

1. Write the setup lines of the recipes to `hako-private/scratch.sh`.
2. Write each set of recipe lines to a file of its own that starts with
   `. hako-private/scratch.sh`.
3. Run that file with `bash <file>` from the worktree root.

```bash
S=$PWD/hako-private/scratch; mkdir -p "$S/projects" "$S/state"   # fixed, so each run finds the last one's state
C=/tmp/hc.$(id -u).$(printf %s "$PWD" | md5sum | cut -c1-8)        # short: a socket path over 107 bytes cannot be bound
mkdir -p -m 700 "$C" "$C/run"
hcp() { env -u DBUS_SESSION_BUS_ADDRESS -u HC_TERMINAL_ID -u HC_TERMINAL_SOCKET -u HC_SESSION SHELL=/bin/sh XDG_CONFIG_HOME=$C XDG_STATE_HOME=$C XDG_RUNTIME_DIR=$C/run HC_SOCKET=$C/s.sock "$@"; }
printf '[hosts]\nruntime = ["hc"]\nview = ["none"]\nwindow = ["none"]\n' > "$S/config.toml"   # never touch a real window
cat > "$S/projects/demo.toml" <<EOF
path = "$S"
[[target]]
name = "home"
home = true
  [target.runtime]
  name = "home"
  match = { title = "^home$" }
  tabs = ["agent"]
[[target]]
name = "agent"
  [target.runtime]
  inside = "home"                                         # panels are on a tab alone
    [[target.runtime.panels]]
    kind = "agent"
    command = ["bash", "-c", "exec -a claude sleep 600"]   # the Claude probe claims a terminal named claude
    [[target.runtime.panels]]
    kind = "shell"
EOF
export REVIER_CONFIG_HOME=$S REVIER_STATE_HOME=$S/state REVIER_SSH_CONFIG=$S/ssh_config
tabs() { for a in $(hcp hc ls --json | jq -r '.terminals[].address'); do hcp hc get "$a" --json | jq -c '{address, tab: .labels["revier.tab"], place: .labels["revier.tabplace"], argv: .foreground.argv}'; done; }
# end of the setup lines

hcp ./bin/revier status -p demo    # which hosts were selected
hcp ./bin/revier doctor            # what did not load whole, and its fix; last line: runtime hc is shown by no view
hcp ./bin/revier open demo         # run-or-raise the workspace: its tabs as hc terminals
tabs                               # each terminal, its tab's token and place
hcp ./bin/revier list              # agent state and target availability
hcp ./bin/revier list --json       # what both renderers read
```

Keep the `[hosts]` lines. Without `runtime = ["hc"]` the workspace opens as
a real kitty OS window; without `view = ["none"]` kitty shows hc in windows
on the user's desktop; without `window = ["none"]` a window target launches a
real application and moves the user's focus.

Leave the core and `$S` in place for the recipes below;
[Clean up](#clean-up) removes them. Run Clean up before the first recipe of a
new task: the directories are fixed, so a task that skipped it leaves its
core, projects and sessions behind.

`revier new` and `revier open <unknown name>` write into
`$REVIER_CONFIG_HOME/projects` and run `mise trust` on the directory. Add
`export MISE_STATE_DIR=$S/mise` to `hako-private/scratch.sh`, so the trust
lands outside the user's list.
Point a `git_url` you test cloning with at a local bare repository
(`git init --bare $S/origin.git`).

Do not run `revier open --attach` here: the attach takes over the shell
that runs it.

To exercise the agent monitor, use the demo's agent panel. Its state is what
`claude agents --json` lists for the terminal's pid, so put a `claude` first on
PATH that lists the files of a scratch sessions directory, and write the terminal's file there. hc reads a
terminal's foreground process about twice a second, so `agentpane` finds a
new agent a moment after it starts. Add the lines up to `st` to
`hako-private/scratch.sh`:

```bash
export CLAUDE_CONFIG_DIR=$S/claude; mkdir -p "$S/bin" "$CLAUDE_CONFIG_DIR/sessions"
printf '#!/bin/sh\nprintf "["; sep=; for f in "$CLAUDE_CONFIG_DIR"/sessions/*.json; do [ -e "$f" ] && printf "$sep" && cat "$f" && sep=,; done; printf "]"\n' > "$S/bin/claude"; chmod +x "$S/bin/claude"
export PATH="$S/bin:$PATH"                            # every revier below asks this claude, never the real one
agentpane() {                                         # the workspace's agent terminal, the first listed; again after a restart
  set -- $(for a in $(hcp hc ls --json | jq -r '.terminals[].address'); do hcp hc get "$a" --json | jq -r 'select(.foreground.argv[0]=="claude") | "\(.foreground.pid) \(.address)"'; done | head -1)
  pid=$1 pane=$2
}
st() { printf '{"pid": %s, "status": "%s"}' "$pid" "$1" > "$CLAUDE_CONFIG_DIR/sessions/$pid.json"; }
# end of the setup lines

agentpane
st busy       # -> running
st waiting    # -> attention
st idle       # -> idle
hcp ./bin/revier agent wait demo --until idle --timeout 5    # exit 0, or 2 on timeout
hcp ./bin/revier agent prompt demo 'hello'                    # types into that terminal only; warns and exits 7, as sleep never starts a turn
hcp hc read "$pane"                                           # the text arrived
hcp ./bin/revier agent send-keys demo x enter                 # typed in any state, st waiting included
hcp ./bin/revier agent read demo --screen --lines 5           # the terminal's last lines, as plain text
hcp ./bin/revier agent read demo                              # refused: the session file names no conversation
hcp ./bin/revier agent new -p demo --no-focus                 # prints demo:home:<address>, a tab of its own token
tabs                                                          # the new tab's two terminals, after the layout's
```

`revier agent prompt` and `revier agent send-keys` type into a terminal, and
`revier agent close` closes one. Run them only with the scratch configuration
above: without it, they reach the user's real agent.

## Drive save and restore across a reboot

`hcp hc server stop` is the reboot: every terminal and binding is gone,
project files and the saved session stay.

```bash
hcp ./bin/revier session save --name before-reboot   # what is open now
hcp ./bin/revier session list                        # id, reason, label, counts
ls "$REVIER_STATE_HOME/sessions"                     # <id>.toml: names, conversations, dirs; never a host or argv
hcp hc server stop                                   # the private core only
hcp ./bin/revier session restore --dry-run           # what it would open
hcp ./bin/revier session restore                     # the newest whole save, in file order
agentpane                                            # the restore started a new agent terminal
```

The save asks `claude agents --json` which conversation each agent
terminal's process holds, and in which directory. To run the resume path,
with the fake `claude` from the agent monitor recipe on PATH:

- Give the terminal's file a `sessionId` and a `cwd`.
- File a transcript for the conversation: revier resumes only a conversation
  Claude Code has filed.

```bash
agentpane                       # sets $pid: a new bash starts without it
printf '{"pid": %s, "status": "idle", "sessionId": "abc-123", "cwd": "%s"}' "$pid" "$S" > "$CLAUDE_CONFIG_DIR/sessions/$pid.json"
mkdir -p "$CLAUDE_CONFIG_DIR/projects/-filed" && echo '{"type":"user"}' > "$CLAUDE_CONFIG_DIR/projects/-filed/abc-123.jsonl"
hcp ./bin/revier session save   # prints "1 agent conversation recorded"
```

To run the agents past the layout, open more agents before the save, each in
its own directory, and list each one's pid the same way. The restore opens
each as a tab of the workspace:

```bash
hcp ./bin/revier agent new -p demo --dir "$S/state"
tabs                                             # the layout, then one tab per agent
```

Run a real `claude` in the terminal instead to check against Claude Code
itself: answer its trust prompt for the directory with "Yes", since the
default exits.

To drive a shutdown, open the workspace again and close it on the private
core only:

```bash
hcp ./bin/revier open demo; agentpane            # the terminal st writes for
hcp ./bin/revier shutdown --dry-run              # what it would close
st busy; hcp ./bin/revier shutdown               # refused, names the agent
hcp ./bin/revier shutdown --force                # saves when changed, then closes
hcp hc ls                                        # no terminal left
```

## Drive a link without a host

Run the agent monitor recipe first: this one needs its `$S/bin` on PATH and its
session file.

Put a stand-in `ssh` first on PATH that runs the panel's command line here,
under a second configuration that plays the host. Add the lines up to `ln` to
`hako-private/scratch.sh`:

```bash
H=$S/host; mkdir -p "$H/projects" "$H/state"                 # the host: no runtime, it is reached over ssh alone
printf '[hosts]\nruntime = ["none"]\nwindow = ["none"]\n' > "$H/config.toml"
cp "$S/projects/demo.toml" "$H/projects/demo.toml"           # with the demo's agent panel
printf '[remote]\nhost = "fakehost"\nproject = "demo"\n' > "$S/projects/far.toml"
printf '#!/bin/sh\nshift\nexec sh -c "$1"\n' > "$S/bin/loginsh"   # a login shell that keeps this PATH
printf '#!/bin/sh\nwhile [ "$1" != "--" ]; do shift; done; shift; shift\nREVIER_CONFIG_HOME=%s REVIER_STATE_HOME=%s/state SHELL=%s/bin/loginsh exec sh -c "$1"\n' "$H" "$H" "$S" > "$S/bin/ssh"
chmod +x "$S/bin/ssh" "$S/bin/loginsh"; ln -sf "$PWD/bin/revier" "$S/bin/revier"
# end of the setup lines

hcp ./bin/revier open far                                    # two terminals, each the stand-in ssh become the host's panel
REVIER_CONFIG_HOME=$H ./bin/revier list --json demo          # the host's view: the agent under its tag, on host "proc"
hcp ./bin/revier list --json far                             # the view here: the same agent, by its terminal here
```

The agent's pid for the session file is the process whose environment carries
`REVIER_TAG`. `revier agent prompt`, `wait`, `new`, `session save` and
`shutdown --agents` then run against `far` as they do against `demo`.

## Drive the TUI without a screen

Call the Skill tool with `tui-dev:tui-drive`. **Local delta**, its launch
contract:

- Start the private core first: the setup lines of the
  [scratch configuration recipe](#drive-the-cli-against-a-scratch-configuration),
  then `hcp hc ls`. A core the TUI starts runs each panel in tui-test's
  environment.
- Give an `--env` for each variable `hcp` sets and `hako-private/scratch.sh`
  exports: the app gets no other.
- Start with `--no-sandbox`: in the sandbox hc cannot start a panel's program.
- Ready text: `filter projects`, then wait for `surveying` to go.

Press Enter on a project only where its panels are harmless, such as the
demo's: Enter runs its home target. On `revier-config-assistant` it starts Claude.

To see the agent line change:

1. Add the agent monitor recipe's setup lines to `hako-private/scratch.sh`
   before the start.
2. Press Enter on demo.
3. Run:

```bash
agentpane     # sets $pid: a new bash starts without it
st waiting    # the agent's mark in its project row turns to attention
st busy       # the mark turns to a spinner
```

To drive a clone:

1. Run `git init --bare $S/origin.git`.
2. Press alt+n and type `file://$S/origin.git`.
3. Choose the folder that holds `$S`, never `~`: the clone lands there as
   `origin`, which Clean up removes.

## Drive the core without any configuration

`scripts/drive` builds a project in memory and runs it against an hc core of
its own in `$TMPDIR/revier-drive-<uid>`, private to it, with no view.

```bash
go run ./scripts/drive go home      # run-or-raise the workspace
go run ./scripts/drive go diff      # opens diff
go run ./scripts/drive go diff      # raises the same diff: with no view nothing reports the focus
go run ./scripts/drive survey       # the view both renderers read, as JSON
go run ./scripts/drive kill         # stop the private core and remove its directory
```

Expect one WARN on the first `go`, `the service manager did not start the
unit; starting it detached`: the driver's environment reaches no service
manager, so the core starts detached, as it should.

Run `kill` when you finish. The core persists between invocations on purpose,
so a stale one skews the next session's first result.

Read `survey` for `available`: a window-only target reports `false` on a machine
with no window host, which is the expected headless result and not a failure.

## Drive the desktop on a werft lease

The GNOME host, kitty's `Open` and `Focus`, the kitty view over hc, the
desktop keys and a real reboot need a GNOME session. Drive them on a werft
lease, a disposable VM.

Call the Skill tool with `werft:werft` for the lease flow.
**Local delta:**

- Lease `ubuntu-26-04` in tier `plain` with `--memory 4096`: its image ships
  GNOME.
- Run `mise run build`, then `scripts/lease-desktop <lease-id>`. It logs GNOME
  in, installs kitty, `wctl`, hc and the tools below, puts `./bin/revier` on
  the lease's PATH and runs `revier setup install` there.
- Run revier and hc in the lease without `REVIER_CONFIG_HOME` or `hcp`: its
  configuration, state and hc core are scratch already.
- Run each block below as a file:
  1. Write it to `hako-private/<name>.sh`.
  2. Copy it in: `scp -F <ssh_config> hako-private/<name>.sh <lease-id>:`.
     It lands in the lease's home as `<name>.sh`.
  3. Run it in one ssh call:
     `ssh -F <ssh_config> <lease-id> 'sh ./<name>.sh'`. A variable then lives
     across its lines, and the block's quotes need no escaping.
- Start a block that reaches the desktop with `. ./session.sh`: it sets the
  GNOME session's environment and defines `kitty_socket` and `gnome_wait`.
- After a rebuild, run `scripts/lease-desktop <lease-id>` again: it replaces
  `revier` in the lease, also while the popup runs it.
- To re-record the README clips, run `scripts/demo/record <lease-id>` on a
  new lease in tier `full`; its header holds the requirements.
- Send a key the way the user presses it to the lease's `domain`, which
  `werft --json leases` prints: `virsh -c qemu:///system send-key <domain> KEY_LEFTALT KEY_SPACE`.

Write the demo project of the scratch configuration recipe in the lease as
`~/.config/revier/projects/demo.toml`, with `path` set to the lease's `$HOME`.
Then verify the kitty host:

```bash
. ./session.sh
printf '[hosts]\nruntime = ["kitty"]\nwindow = ["gnome"]\n' > ~/.config/revier/config.toml   # gnome raises the OS window
revier open demo                                  # a kitty OS window titled home
wctl focused --json | jq .title                   # home
W=$(kitty_socket)
kitten @ --to "$W" ls | jq '.[] | select(.wm_name=="home") | .tabs[].windows[] | {id, title, user_vars}'
revier go agent -p demo; revier go agent -p demo  # the agent tab, and back to home
env PATH=/usr/bin:/bin sh -lc 'revier go agent -p demo'; wctl focused --json | jq .title   # home: the login shell the desktop runs a key in finds revier
hyperfine --warmup 3 -N 'revier go home -p demo'  # the keypress budget
for id in $(kitten @ --to "$W" ls | jq '.[] | select(.wm_name=="home") | .tabs[].windows[].id'); do kitten @ --to "$W" close-window --match id:$id; done
```

Then the kitty view over hc. Each view window runs `hc attach` of one
terminal:

```bash
. ./session.sh
printf '[hosts]\nruntime = ["hc"]\nwindow = ["gnome"]\n' > ~/.config/revier/config.toml
revier open demo                                  # one kitty OS window titled home, a tab per tab
W=$(kitty_socket)
kitten @ --to "$W" ls | jq '.[] | select(.wm_name=="home") | .tabs[].windows[] | {id, user_vars}'   # REVIER_VIEW_PANEL names each terminal
revier go agent -p demo; revier go agent -p demo  # the agent tab, and back to home
for id in $(kitten @ --to "$W" ls | jq '.[] | select(.wm_name=="home") | .tabs[].windows[].id'); do kitten @ --to "$W" close-window --match id:$id; done
hc ls --json | jq '.terminals | length'           # 2: the terminals run on
revier open demo                                  # the window again, over the same terminals
revier shutdown --force                           # the terminals end, and their windows with them
```

A `kitten @` command without `--to` addresses the socket of the kitty it runs
inside. Pass `--to unix:$XDG_RUNTIME_DIR/kitty-<pid>` to reach another
process; the pids are the kitty entries in `wctl list --json`.

To drive save and restore across a real reboot, run the first block, reboot
with `ssh -F <ssh_config> <lease-id> 'sudo -n systemctl reboot'`, wait for ssh
as the werft skill says, then run the second:

```bash
. ./session.sh
revier open demo                                  # something to save
revier session save --name before-reboot
```

```bash
. ./session.sh
gnome_wait                                        # GNOME logs in by itself, after ssh answers
revier session restore before-reboot
wctl focused --json | jq .title                   # home
```

To verify the top-bar button, run the first block, reboot as above, since the
shell reads a new extension only at login, then run the second. Click the
button in the lease's display: the popup opens, as on the desktop key.

```bash
. ./session.sh
revier setup install                              # panel button: written and enabled, from the next login
```

```bash
. ./session.sh
gnome_wait
gnome-extensions info revier@hk9890.github.io | grep -E 'Version|State'   # metadata.json's version-name; ACTIVE
revier setup status                               # panel button: + ok, The shell runs it.
revier summary --json                             # the counts the button shows
revier setup uninstall                            # the button leaves the bar at once
gsettings get org.gnome.shell disabled-extensions # no revier entry
```

## Verify a keybinding without pressing it

A binding is a command. Run `./bin/revier setup status --json` to print the one
each key would carry; it reads and never binds. Run the command itself, or
press the key, on a lease, as
[Drive the desktop on a werft lease](#drive-the-desktop-on-a-werft-lease) says.

## Verify the setup without the user's desktop

Run `revier setup install` and `revier setup uninstall` on scratch files, with
`$S` from the scratch configuration recipe. Set all four variables in the
same shell, every time: `XDG_CURRENT_DESKTOP=none` makes the desktop keys and
the top-bar button skipped parts of status, install and uninstall, so nothing
reads or writes the shell's settings, which are dconf and which no variable
moves; `XDG_DATA_HOME` keeps the
extension's files off the user's; and `XDG_CONFIG_HOME` moves wctl's rules
files, which the extension then does not read. The rules part still needs the extension
running: an install asks it whether it reads `rules.d`.

```bash
export XDG_CURRENT_DESKTOP=none XDG_CONFIG_HOME=$S/xdg XDG_DATA_HOME=$S/data KITTY_CONFIG_DIRECTORY=$S/kitty
mkdir -p "$KITTY_CONFIG_DIRECTORY"
printf 'map ctrl+shift+t new_tab\n' > "$KITTY_CONFIG_DIRECTORY/kitty.conf"
wctl rules path --dir            # must name $S/xdg/gnome-window-control/rules.d
./bin/revier setup install       # desktop keys and panel button skipped, so exit 4; revier.conf, the include, rules.d/revier.json
./bin/revier setup status        # each key written; ctrl+shift+t shadowed by kitty.conf:3
wctl rules list                  # revier's 3 rules, SOURCE rules.d/revier.json
./bin/revier setup uninstall     # panel button skipped; kitty.conf as it was, rules.d/revier.json gone
```

To try a generated map, run `revier setup install` in a lease, as
[Drive the desktop on a werft lease](#drive-the-desktop-on-a-werft-lease) says,
and press the key in the lease's kitty.

## Clean up

Run this after `. hako-private/scratch.sh`, once the last recipe that uses
`$S` is done; they share its state:

```bash
hcp hc server stop    # the private core only; ends every terminal it runs
rm -rf "$S/../origin" "$S" "$C"    # origin is the TUI's clone; $H is inside $S
```
