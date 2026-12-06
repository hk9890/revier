# AGENTS.md — revier routing

## Repository purpose

revier is a project-grouped control surface for running coding agents: it shows
what every agent across every project is doing and reaches the one that needs
you. Go, ports-and-adapters, with the policy in `internal/core` and every
tool-specific fact behind a port in `pkg/revier`.

## Use-case routing

Every route below is **mandatory, not advisory**. Load the document BEFORE the
first action of that kind — loading it afterwards does not count, and no route
becomes skippable because the change looks small.

### Any change, commit, branch, PR

**MUST read [docs/CHANGE-WORKFLOW.md](docs/CHANGE-WORKFLOW.md) before the first
edit to ANY file in this repository, and before any git command that writes.**
Where a change is made, and how it lands.

### Research, planning, architecture — and finding anything at all

**MUST read [docs/OVERVIEW.md](docs/OVERVIEW.md) before your first `rg`, `grep`,
`ls` or `Glob` of the source tree, and before writing any plan.** Which package
owns a decision is not guessable from the tree.

### Coding and file changes

**MUST read [docs/CODING.md](docs/CODING.md) before creating or editing ANY file
under `cmd/`, `pkg/`, `internal/`, or `scripts/`, `docs/user-guide/embed.go`,
or `.golangci.yml`.**
Its rules are not visible from the code.

### Go tooling

**MUST call the Skill tool with `go-dev:go-standard` before editing
`.mise.toml`, `.golangci.yml`, `.goreleaser.yaml` or any file under
`.github/workflows/`.** It holds the tooling standard each of these files
meets, with the reason for each rule.

### Design intent, and any change to the model

**MUST read [docs/design/architecture.md](docs/design/architecture.md) and
[docs/design/product.md](docs/design/product.md) before the first edit under
`pkg/revier/` or `internal/core/`, and before writing any plan that touches
`cmd/`, `pkg/` or `internal/`. MUST read
[docs/design/extending.md](docs/design/extending.md), with architecture.md and
product.md, before the first edit under `internal/adapter/`, and before
writing a plan that adds a host or a probe. MUST read [docs/design/README.md](docs/design/README.md) before the
first edit under `docs/design/`.** The model and its boundaries are not visible from the
code.

### Decisions in force

**MUST read the records in [docs/decisions/](docs/decisions/) that bear on the
change before editing `cmd/`, `pkg/` or `internal/`.** A change against a record
is the user's call.

### Testing and verification

**MUST read [docs/TESTING.md](docs/TESTING.md) before writing a test, before
your first `go test`, `mise run test*` or `mise run quality*`, before editing
`.github/workflows/ci.yml`, `.golangci.yml` or the mise config, and before
reporting a change as green.** The layer a test belongs in decides whether it can run at all on a
machine with no display.

### Reviewing a change

**MUST read [docs/REVIEWING.md](docs/REVIEWING.md) before your first
`gh pr view`, `gh pr diff` or `git diff` of a change under review, and before
you invoke a review skill.** It carries the quality rules a finished change is
held to, and the check of PR text before a push.

### Running revier by hand

**MUST read [docs/RUNNING.md](docs/RUNNING.md) before your first `vm`,
`virsh`, `werft`, `scripts/lease-desktop`, ssh into a lease, `./bin/revier`,
`revier`, `go run ./scripts/drive`, `hc`, `kitten` or `wctl` command, and
before running anything else that opens a window, starts a terminal, or talks
to a window manager.** revier acts on the user's live desktop.

### Finding out what revier did

**MUST read [docs/MONITORING.md](docs/MONITORING.md) before you open a log file
or anything else under the state directory (`~/.local/state/revier` by
default), before you run `revier events` or `revier state`, and before you
explain a past run, restore or keypress.** Every process writes to one daily
file, so a line means nothing until you know which process wrote it.

### Cutting a release, or changing what a release ships

**MUST read [docs/RELEASING.md](docs/RELEASING.md) before tagging a version,
before editing `.github/workflows/release.yml`, `.github/workflows/ci.yml` or
`.goreleaser.yaml`, and before adding, renaming or removing a released
artifact.** The release steps, and the ref rule the workflow depends on.

### Writing project docs

**MUST read [docs/DOCUMENTING.md](docs/DOCUMENTING.md) AND invoke the
`instruction-writing:writing-project-docs` skill before creating or editing ANY
Markdown file** — the root steering files, anything under `docs/`,
`docs/decisions/`, `docs/design/` or `docs/user-guide/`. The four trees have
different owners and different registers.
