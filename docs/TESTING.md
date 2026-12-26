# Testing

```bash
mise run test              # L1 + L2 + gates  fast, no display
mise run test:integration  # L1-L3            + adapter parsing against recorded output
mise run test:live         # L1-L4            + real processes: hc and sh; everything runnable without a screen
mise run quality           # fmt + vet + lint + tidy + build + release check + test:integration   (pre-commit)
mise run quality:full      # the same with test:live in its place                                 (pre-handoff, and CI)
```

Each `test` task runs the layers of the one above it too: run one of them, not
several. Give a test file no negative build tag, such as `!live`: a wider run
would then leave it out.

CI runs `quality:full`, not the `quality` that the Go standard names: a
`quality` beside a run of the live layer would run most tests twice.

## Layers

The layer decides whether a test can run at all on a machine with no display.
Only L6 ever reaches one. L5 was retired and its number is not reused.

| Layer | Substrate | Tag | Covers |
|---|---|---|---|
| L1 | none — pure functions | — | matching, status encoding, project lookup (`pkg/revier`) |
| L2 | `internal/hosttest.Fake` | — | resolution, run-or-raise, toggle-back, survey, probe dispatch (`internal/core`) |
| L3 | recorded tool output | `integration` | adapter parsing: `kitten @ ls` JSON, `wctl list --json`, `gnome-extensions info`, hc `hello` and `terminal.list` |
| L4 | real processes: hc on private sockets, `sh` scripts | `live` | the hc host, the core and the CLI against a real hc core beside `hosttest.FakeView`, the adapters that run a shell (`claude`, `ssh`), and the process group of what `kitty` and `gnome` run |
| L6 | a werft lease's GNOME session ([RUNNING.md](RUNNING.md#drive-the-desktop-on-a-werft-lease)) | manual | the GNOME host, the kitty view, and the top-bar button |

Start no process in an L1 or L2 test. Keep the repository gates
`internal/doccheck`, `internal/fixturecheck` and `internal/testcheck`
untagged, beside them: they read the checkout, and the first two run `git`
and skip outside a git checkout.

Pin core behaviour at L2 with `hosttest.Fake`.

L2 does not replace L4. L4 pins that a press on a real hc core focuses what
`Open` made, as `hosttest.FakeView` reports the focus. Check at L6 whether a
real view moves the focus: it has no headless test.

## What every host test must cover

- **`Open` produces what `Match` finds** ([CODING.md](CODING.md)).
  `TestOpenThenMatchFindsIt` in `internal/adapter/hc` is the shape.
- **`Instances` does not scale with the project count** ([CODING.md](CODING.md)).
  Assert on the tool invocation count, not on timing.
- **Free text survives the round trip.** Test a title that contains the host's
  field separator, a newline and a non-ASCII letter, as
  `internal/adapter/hc/testdata` records one.

## Conventions

- Tests sit next to the code. A live test file ends in `live_test.go` and
  carries `//go:build live`. An integration test file ends in
  `integration_test.go` and carries `//go:build integration`.
- Put a test file in the external `_test` package. When it needs an unexported
  name, put it in the package and end its name in `_internal_test.go`, or in
  `_internal_live_test.go` when it is live. Two exceptions: `export_test.go` is
  in the package and has no suffix, and no test file in `cmd/revier` has the
  suffix: all of them are in `package main`.
- Put a helper, a fake or a constant that more than one test file uses, or
  that a helper there uses, in the `helpers_test.go` of the package. A
  constant is, for example, the text of a project file.
  - Use `helpers_internal_test.go` when in-package test files use it.
  - Use `export_test.go` when the external test package needs something from
    inside the package.
  - Use `helpers_live_test.go` or `helpers_integration_test.go`, with the
    build tag, when only tests of that tag use it.
  - Leave one that a single test file uses in that file.
- Give each package whose code reaches `config.Root`, `state.Root`,
  `sshconfig.Path`, `kitty.ConfigDir` or the socket of `hc.Host`, by its own
  call or through another package, a `TestMain` in its `helpers_test.go` that runs
  `os.Exit(testenv.Run(m))`. The comment of `testenv.Run` says what it sets.
  - Set a new `REVIER_*` override in `testenv.Run`, and name it in the
    failure message there.
  - Add the function that resolves it to the list this rule opens with.
  - Reach the GNOME Shell's settings only through a recorder `run` or
    `fakeStores`, never a real `gnome.ShellPanelWriter`, and doctor's panel check
    through a fake `doctorPanel`: they are dconf, which no variable moves.
  - Set the variable of any other tool with `t.Setenv` in each test that
    reaches that tool's path.
  - Set `KITTY_CONFIG_DIRECTORY` with `t.Setenv` in each test that reads or
    writes kitty's configuration, and `XDG_DATA_HOME` in each test that reads
    or writes the GNOME Shell extension.
  - Give `revier setup` in a `cmd/revier` test fake stores through
    `app.stores`, as `fakeStores` in its `helpers_test.go` does: the default
    probes this machine and writes its desktop keys.
- Call `testenv.NoTools(t)` in a test that must start no tool, such as git or
  mise, rather than setting PATH inline.
- Put a script in a tool's place with `testenv.Tool(t, name, body)`. Call
  `testenv.NoTools(t)` first where no other tool may be found.
- Test that a tool runs in a process group of its own with
  `testenv.OwnGroup(t, name, run)`.
- Wait for what a process or a socket does with
  `testenv.Eventually(t, what, holds)`, not with a loop of the test's own.
- Give no process a deadline that it must beat to pass: the live tests run
  beside the linter and the build, and a `sh` can take a second to start. End
  a context on what the script wrote, as `cmd/revier/command_live_test.go` does,
  and make the bound of "it returned at once" far shorter than the script's
  sleep and far longer than a slow start.
- Call `testenv.CaptureLog(t)` in a test that reads what it logs, and assert
  on its JSON lines, rather than setting the default logger inline. Install a
  handler of the test's own only when it needs one, as
  `TestSummaryLogsThePanelStatusAlone` in `cmd/revier` does.
- Give a new test the context `t.Context()` returns, not
  `context.Background()`.
- Give a `t.Cleanup` function its own context: `t.Context()` is cancelled
  before cleanups run.
- In `internal/tui`, feed a command that a key press or an `Update` returned
  back to the model with a helper from `internal/tui/helpers_test.go`, not with
  an inline `m.Update(cmd())` or `update(m, cmd())`. Feed by hand only to
  assert between the run and the feed, as `TestEnterOnATargetRunsGo` does.
- In an external `internal/tui` test, put a path that is only set-up in its
  field with `pathInto`, not `typeInto`: every character typed lists a
  directory and draws the screen.
- In an external `internal/tui` test, build a model that the test clicks with
  `refreshed` or `projectSurface`, whose clocks stand still, or give it the
  `clocked` helper's clock: on the real clock the double-click window in
  `mouse.go` passes or fails with the machine's load. In an
  `_internal_test.go` file, set the clicked model's `now` to a clock that
  stands still.
- In an external `internal/tui` test, move time with the hand `clocked`
  returns, also on a model `refreshed` built: `refreshed` keeps no hand of its
  own. An `_internal_test.go` file cannot reach `clocked`: set the model's
  `now` to a clock of its own.
- An adapter test that needs no recorded output and no tool stays untagged, so
  `mise run test` runs it: `internal/adapter/kitty/workspace_internal_test.go`,
  `internal/adapter/gnome/keyswrite_test.go`.
- Bind a test's Unix socket in `testenv.SocketDir(t)`, not in `t.TempDir()`:
  a long test name there can take the path past the 107 bytes a socket allows.
- A live test starts its substrate on such a socket and kills it in
  `t.Cleanup`, so suites cannot collide.
- A missing substrate skips (`t.Skip`), never fails: `mise run test:live` must
  stay green on a machine without hc. A test of another layer that needs hc on
  PATH puts a stand-in there, as `doctor` in `cmd/revier/helpers_test.go` does.
- Keep hc pinned in `.github/workflows/ci.yml`: it is pre-1.0. To
  bump the pin, take the `linux-x86_64` URL and digest from
  `https://releases.herdr.dev/core/<version>/manifest.json`, and record a new
  `internal/adapter/hc/testdata/hc-<version>/`: `hello.json` and `list.json`,
  the `hello` and `terminal.list` answers of the private core in
  [RUNNING.md](RUNNING.md#drive-the-cli-against-a-scratch-configuration), with terminals that carry
  revier's labels. Set `Version` in `internal/adapter/hc` and the version in
  [the user guide](user-guide/integrations/hc.md#what-you-need) to it.
- Run hc in a live test on a private core only, with the helper of
  `internal/adapter/hc/helpers_live_test.go` or
  `cmd/revier/helpers_live_test.go`. Wait there for a panel's program before a
  test reads its pid.
  - A live test of the core on hc sits in `internal/adapter/hc` for that
    helper, with `hosttest.FakeView` as its view: `view_live_test.go`.
  - Assert that a panel whose program exits at once fails the start only on
    the fake core of `internal/adapter/hc/helpers_test.go`; a live test
    accepts either outcome.
- Build a `kitten @ ls` listing of the kitty view from a recorded one, as
  `internal/adapter/kitty/testdata/ls-hc-view.json` is: recording one opens
  windows on a desktop. Run an `hc` command only as
  [RUNNING.md](RUNNING.md#drive-the-cli-against-a-scratch-configuration) says.
- Call `testenv.NoServiceManager(t, dir)` in a live test that reaches a start
  through `internal/userunit` with the real `systemd-run` on PATH, as `world`
  does: without it, the test starts a unit in the user's own service manager.
  Test the start itself with a `testenv.Tool` named `systemd-run` and one named
  `systemctl`, as `internal/userunit/live_test.go` does.

## Benchmarks

`internal/core/bench_test.go` holds the hot path benchmarks. They are not a
gate; run them when changing `Survey`, `Render`, or matching:

```bash
go test -run='^$' -bench='Survey|Render|MatchCompile' -benchtime=200x ./internal/core/
```

`BenchmarkSurvey90` is the size that matters. Put a result in the PR that
changes the hot path, never in the repository — a measurement is one run on
one machine and ages silently in a doc.

A change is green when `mise run quality:full` passes: `quality` alone skips
L4, the only headless layer that proves an adapter drives its tool. Run
`mise run quality` before each commit.

A change under `internal/adapter/gnome`, to the kitty view, or to the top-bar
button is green only after an L6 run on a werft
lease as well ([RUNNING.md](RUNNING.md#drive-the-desktop-on-a-werft-lease)).

A change to `internal/adapter/relay`, to `internal/adapter/ssh/machine.go` or
to `cmd/revier/on.go` and `farwindow.go` is green only after
`scripts/lease-machines` passes on two leases
([RUNNING.md](RUNNING.md#drive-the-work-on-another-machine)).

Driving the product by hand is [RUNNING.md](RUNNING.md)'s, and it is never a
substitute for a layer.
