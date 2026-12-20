# GNOME

GNOME is the window host. Through it, revier lists the desktop's windows,
raises, places and closes them, and reads which one has the focus. A target
can then be any desktop window: an editor, a browser page, a diff viewer.
revier also writes its desktop keys into GNOME, puts a button in its top bar,
and the popup needs it.

## What you need

- The [Window Control extension](https://github.com/carlo9890/gnome-window-control),
  switched on, and its command `wctl` 0.23.0 or later on your PATH. GNOME
  gives no window list to an outside program; `wctl` does. The popup's
  window rules need `wctl` 0.24.0 and extension 24 or later.
- `revier` on the PATH of a login shell. Each desktop key and the top-bar
  button run it through `sh -lc`.
- For the top-bar button, GNOME Shell 45 to 50.

revier uses GNOME when `XDG_CURRENT_DESKTOP` names GNOME (or is not set) and
`wctl version --json` names a running extension. Else it does what
[`[hosts]`](../configuration.md#hosts) says.

## Set it up

1. Install the extension and `wctl`. Log out and in.
2. Check that `wctl version --json` shows `wctl` 0.23.0 or later and an
   `extension` version, and that `wctl list --json` prints your windows.
3. Give a target a window, as
   [Give your editor a key](../getting-started.md#give-your-editor-a-key)
   shows.
4. Run `revier setup install`, as
   [Install the desktop keys](../getting-started.md#install-the-desktop-keys)
   shows. `revier setup status` shows who holds each key. The trigger key is
   `revier: popup` in GNOME Settings.

## The popup's window

`revier setup install` writes three rules for the popup's window into a file
of its own, `~/.config/gnome-window-control/rules.d/revier.json`. It edits
your `rules.json` only to take out the rules an older revier wrote there, and
prints each one. The rules set the popup's size by the width of the
monitor it opens on:

| Monitor width | Popup |
|---|---|
| 3400 px or more | 1800 px wide, centred |
| 2200 px or more, such as a 29 inch wide screen | 75% of the width, centred |
| less | the whole screen |

The rules also keep the popup over every other window and out of Alt+Tab, and
hide it when another window takes the focus or the overview opens.

- The width is in logical pixels: the monitor's width divided by its scale.
- The extension sizes the window before it draws it on GNOME 49 or later
  under Wayland. On an older GNOME, and under X11, the popup opens and then
  moves into place.
- When the popup is hidden on a monitor of another size than the one it was
  sized for, as after you dock a laptop, the next press sizes it for that
  monitor. A size you gave it by hand holds until then.
- To size the popup your own way, add a rule for the class `revier-popup` to
  your `rules.json`. The extension reads `rules.json` before `rules.d`, so
  your rule wins over revier's. `revier setup status` and `revier setup
  install` name each rule of yours that wins, and install leaves it. Do not
  edit `revier.json`: the next install writes it again.
- An extension older than version 24 does not read `rules.d`, and
  `revier setup install` skips the rules and says so. Upgrade the extension
  and `wctl`. `revier setup uninstall` deletes `revier.json`, with or without
  a running extension.

## The top-bar button

`revier setup install` also installs a GNOME Shell extension and switches it
on. GNOME reads a new
extension only at login: log out and in to see the button, and again after
an install that changed its files. `revier setup status` says whether the
shell runs it, and whether it holds an older copy.

The button shows, from left to right:

- Each agent state that has agents, in the order the TUI counts them: an
  icon in the state's colour, the count, and the word. For example,
  `1 needs you  2 done  3 working  4 idle`. The words are `needs you`
  (blocked), `failed` (error), `done`, `working`, `idle` and `unknown`. A
  state with no agents is hidden, and with no agents at all the button says
  `no agents`.
- The segments of your `[[status]]` at `panel`, each in its level's colour,
  greyed while the last run failed. A segment with a `value` is a meter: its
  text, then a bar in the level's colour.

The button sits on the right, before the indicators of the system menu. To
move it, set
`panel_position` in [`[ui]`](../configuration.md#ui):

```toml
[ui]
panel_position = "center-after-clock"
```

The button moves at its next refresh, with no new install and no login. In
the centre, the clock moves aside by half the button's width, since GNOME
centres the clock and the button together.

It refreshes every 10 seconds, from `revier summary --json`. It counts this
machine's agents alone, those in terminals you attached included, not a
linked project's: a linked host would cost an ssh round trip on every
refresh. It shows `?` when `revier summary` fails or does not answer within
25 seconds, for example when `revier` is not on the login shell's PATH, or
your shell profile waits for input. It also shows `?` for the counts when
`revier summary` cannot list this machine's terminals, for example when
kitty does not answer, and says why in the `error` field of its JSON.

A click, a tap, or Enter on the button runs `revier popup`, as the desktop
key does. The button has no menu.

To show a status beside the button, declare it in `config.toml`:

```toml
[[status]]
at    = "panel"
run   = ["usage-limits", "--json"]
every = "2m"
```

See [Statuses](../extending/status.md#places), and
[Output](../extending/status.md#output) for a meter.

- If GNOME's settings switch off all your extensions, or no GNOME Shell runs
  in the session, for example over ssh, install skips the button and exits 4.
- If you switch the button off in the Extensions app, it stays off:
  `revier setup install` updates its files and leaves it off. Switch it on
  in the Extensions app.
- `revier setup uninstall` switches it off and deletes its directory. The
  button leaves the bar at once. The uninstall needs no running GNOME
  Shell, so it also works over ssh. From a session of another desktop it
  skips the button.

### After an upgrade

An upgrade of revier does not update the button that is installed. Run this
after each upgrade, by hand or from a hook:

```bash
revier setup refresh
```

It updates the button's files when they are old, and tells you to log out and
in when GNOME runs an older copy. It claims no key, changes no setting and no
file of kitty's, installs no button where you have none, and exits 0 on a
machine without GNOME. With [mise](https://mise.jdx.dev), set it as the
tool's `postinstall`:

```toml
[tools]
"github:hk9890/revier" = { version = "latest", postinstall = '"$MISE_TOOL_INSTALL_PATH/revier" setup refresh' }
```

### The "is ready" notices

The extension also keeps GNOME's "is ready" notices off while a curtain of a
full shutdown or a restore is open, also while you hide it with Esc, and for
10 seconds after it closes. Each window a restore opens comes up behind the
curtain, which holds the keyboard, so GNOME would post one notice for each.
In that time no other application gets an "is ready" notice either; its
other notifications still show. A window that comes up later, or while the
screen is locked, gets its notice.

## Windows that open late

Many applications open their window a while after the command starts. revier
binds the one new window whose class matches the target within 60 seconds.
While a TUI is open, revier keeps the launch of an editor that starts cold for
10 minutes, and binds it to the window whose title the target's `match` finds
and no other target's `match` finds.

While a TUI is open, the one new window that appears in the first seconds
after an action, such as a browser page, and that no target matches, is
attached to the project.

To give a project a window no target describes, focus it and run
`revier attach -p demo`.

**The key launches a second window.** `match` does not find the window that
`launch` opened. Compare it with `wctl list --json`. Give a browser window a
`--class` of its own.

## Without GNOME

On another desktop, or with no display, a target with only a
`[target.window]` part is unavailable, and a target that also has a
`[target.runtime]` part uses that. `revier attach` and `revier popup` do not
work, and `revier setup` writes no desktop keys, no rules and no top-bar
button. Workspaces, agent state and the TUI in a terminal still work.
