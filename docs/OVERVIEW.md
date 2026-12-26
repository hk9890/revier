# Overview

A findability map: where things live, and how to search for them.

## Layout

| Path | Holds |
|---|---|
| `pkg/revier/` | The ports and the types that cross them, the project model included. |
| `internal/core/` | All policy: resolution, matching, run-or-raise, toggle-back, survey. |
| `internal/app/` | The use cases that cross stores, for both surfaces. |
| `internal/adapter/<tool>/` | One package per tool or mechanism: `kitty` (view, terminal keys), `hc` (runtime), `gnome` (window, key binder, window rules, shell panel), `proc` (processes), `claude` (probe, assistant launcher), `programstatus` (probe), `ssh` (the way to another machine), `relay` (view on another machine's desktop). |
| `internal/panelstart/` | Why a panel's command did not start. |
| `internal/config/` | Configuration loading and validation. |
| `internal/state/` | What revier learned at runtime. |
| `internal/ledger/` | The core's persistence, and its press, tab close and clone locks. |
| `internal/session/` | The saved sets of open projects. |
| `internal/checkout/` | git and mise on a project's directory. |
| `internal/userunit/` | Long-lived programs as user services. |
| `internal/procgroup/` | The process group of each host command, and its end. |
| `internal/plain/` | Text with its escape sequences and control characters taken off. |
| `internal/statusrun/` | The run of a `[[status]]` command. |
| `internal/shell/` | Quoting for a POSIX shell and for fish. |
| `internal/fsutil/` | File and socket helpers. |
| `internal/logging/` | The daily log file. |
| `internal/events/` | The event file `revier events` prints. |
| `internal/record/` | The state record `revier state` replays. |
| `internal/runlog/` | The record of every `revier each`. |
| `internal/sshconfig/` | The reading of `~/.ssh/config`. |
| `internal/hosttest/` | The fakes of every port, and of the core's `Ledger` and `PopupSurface`, that layers L2 and L4 run against, and `Prepare`, for the projects a test gives the core. |
| `internal/testenv/` | The scratch directories and PATH a test binary runs in, and the helpers the tests of several packages share. |
| `internal/fixturecheck/` | The gate that keeps a real home path and user name out of tracked files. |
| `internal/testcheck/` | The gate on the test-file conventions of [TESTING.md](TESTING.md#conventions). |
| `internal/popupswitch/` | The popup's socket. |
| `internal/curtain/` | The socket between a shutdown or a restore and its curtains. |
| `internal/tui/` | The TUI surface. |
| `internal/theme/` | The TUI's colours and glyphs. |
| `internal/doccheck/` | The Markdown link gate, and the record-number check of PR text. |
| `internal/build/` | The build stamp. |
| `cmd/revier/` | The CLI, and the wiring of every adapter. |
| `scripts/drive/` | The manual headless driver. |
| `scripts/recordnumbers/` | The record-number check that `pr-text.yml` runs on PR text. |
| `scripts/lease-desktop` | A werft lease made into a desktop revier can drive. |
| `scripts/lease-machines` | The end-to-end run of the work on another machine, on two such leases. |
| `scripts/release-notes` | The release text of one version. |
| `scripts/demo/` | The recording of the README's clips. |
| `docs/design/` | What revier is meant to be, and why; [its README](design/README.md) says which doc owns what. |
| `docs/user-guide/` | The [user guide](user-guide/README.md). |

Each package comment says more: `go doc ./internal/<package>`.

## The ports

Which interfaces of `pkg/revier` are ports, and what each is:
[docs/design/architecture.md](design/architecture.md#ports). Its window host is
`WindowController`, which is a `Host`.

## Finding things

```bash
rg 'func \(c \*Core\)' internal/core      # every decision the core makes
rg -n '^type \w+ interface' pkg/revier   # the ports and their optional capabilities, by file
rg 'revier\.(Runtime|View|Host)\b' --type go   # what implements or consumes a terminal or window port
rg -l '//go:build live'                   # tests needing a real substrate
rg 'ErrNo' pkg internal                   # the normal-outcome sentinels
rg 'func cmd' cmd/revier                  # every CLI command
rg 'decisions/0085'                       # replace 0085 with the cited number: every citation of that record
```

Behaviour is almost never in the adapter named after the tool. Search
`internal/core` first.

## Outside this repository

- `wctl` — <https://github.com/carlo9890/gnome-window-control>, the GNOME window
  host's dependency.
