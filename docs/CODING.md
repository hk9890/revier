# Coding

```bash
mise run build      # ./bin/revier
mise run fmt        # goimports -local; plain gofmt leaves import groups the gate rejects
```

## Where a change goes

The tree does not tell you. An adapter is named after a tool but holds none of
the behaviour associated with it.

| Change | Package |
|---|---|
| A new port, or a type crossing the port boundary | `pkg/revier` |
| Any decision: which realization wins, what matches, when to toggle | `internal/core` |
| A sequence that crosses project files, checkout, state, sessions or events | `internal/app` |
| Speaking to one tool | `internal/adapter/<tool>` |
| A test fake of a port, or of the core's `Ledger`, that a test configures and reads back | `internal/hosttest` |
| Any other fake, such as a port that fails or blocks | the test files of its package, as [TESTING.md](TESTING.md#conventions) says |

Keep the project model in `pkg/revier`: `Project`, `Target`, and the types of
their fields, such as `Command`, `Link` and `HostKind`.

Put every other new type in `internal/` unless an adapter must name it: a
public type widens the surface an out-of-tree adapter depends on.

Give each new path that revier reads or writes under the user's home a
`REVIER_*` override, as `REVIER_SSH_CONFIG` for `~/.ssh/config`, unless its
tool has one already, as `CLAUDE_CONFIG_DIR` for `~/.claude`. Wire it into the
tests as [TESTING.md](TESTING.md#conventions) says.

## Adapters hold no policy

Template rendering, choosing the realization and the instance a target
resolves to, and toggle-back all live in `internal/core`. The `Match`
predicate itself (`Match.Compile`) is a pure port type in `pkg/revier`. An
adapter that decides any of them lets two adapters disagree about what a match
means.

Concretely, an adapter never: compiles a `Match`, reads `Target`, `Project`, or
`Prefer`, or expands a `{{ }}` template. A `Realization` arrives rendered.

The layers, from the outside in: `cmd/revier` and `scripts/drive` wire the
adapters, `internal/tui` is the surface, `internal/app` holds the use cases,
`internal/core` the policy, `internal/adapter/<tool>` speaks to one tool each,
and `pkg/revier` holds the ports.

Keep the imports one way; `depguard` in `.golangci.yml` fails each break:

- Import no `internal/core`, `internal/config`, `internal/app` or
  `internal/tui` from `internal/adapter`, outside its test files.
- Import no `internal/` package from `pkg/`.
- Import no `internal/adapter`, `internal/app`, `internal/tui` or
  `internal/config` from `internal/core`, its test files included.
- Import no `internal/tui` from `internal/app`, its test files included.
- Import no `internal/adapter` outside `internal/adapter`, `cmd/revier` and
  `scripts/drive`, outside test files: `cmd/revier` wires every adapter, and
  `scripts/drive` wires hc for itself.
- Import no `internal/hosttest` outside test files.

Draw TUI colour as the TUI colour rule of
[REVIEWING.md](REVIEWING.md#quality-rules) says.

## Two invariants

**`Open` must produce an instance that the same realization's `Match` finds.**
Otherwise every keypress opens another copy. A host that assigns its own
identity satisfies it with `Realization.Name`: see
`internal/adapter/hc.Host.Open`. A command target has no `Open`
and no `Match`: its command does the run-or-raise, and the core runs it
through `Core.Run`.

**`Instances` must cost the same whatever the project count.** It runs on every
TUI refresh, and this repository expects roughly ninety projects.

- Query in bulk: hc's `terminal.list`, `kitten @ ls`, `wctl list --json`.
- A constant number of calls is fine.
- Calls that scale with something other than the project count are fine.
- One call per project is not.

## Errors

Return a normal outcome as a sentinel, not as a failure. `core.ErrNoHost` means
a target is unavailable on this machine — a window-only target with no window
host — and the survey renders it as `available: false` rather than erroring.
Reserve errors for a tool that misbehaved.

A probe that fails reports `StatusUnknown`. One broken harness must not blank
the dashboard.

**A refusal disables the smallest thing that is wrong** (decisions/0085). A
rule about one target refuses that target, through
`core.Project.Refuse`; a rule about the project sets `Project.Invalid`; no
rule refuses the set. Add a rule about a target or a project beside the
others in `internal/config/config.go`. Both kinds keep the project loaded and
listed, so every reason stays readable in the surface and in `revier doctor`.

Add a rule about one `[[status]]` table in `internal/config/status.go`. It refuses
that table alone, and only `revier doctor` reports it: the surface leaves the
table out and says nothing, because a status is not how a project is reached.
