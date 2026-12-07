# Releasing

Dispatch `.github/workflows/release.yml` by hand against a release tag.

- Keep the archive names, such as `revier_0.1.0_linux_x64.tar.gz`: installers
  such as `mise` detect the asset by them.
- Keep cosign on **v2.6.5**: v3 defaults to `--new-bundle-format`, which the
  `--output-signature` and `--output-certificate` flags in `.goreleaser.yaml`
  do not accept.
- Bump GoReleaser in all four places in one change: `release.yml`, the
  `goreleaser check` and `goreleaser snapshot` steps of
  `.github/workflows/ci.yml`, and the `go install` line of
  [Local fallback](#local-fallback). No check compares them.
- Commit no `third_party_licenses/` directory: the `before` hooks of
  `.goreleaser.yaml` write it on each run.

## Cut a release

`mise run quality:full` gates every step. Drive the binary per
[RUNNING.md](RUNNING.md) as well when the release changes runtime behaviour.

1. Pick `vX.Y.Z` and confirm it is free:
   `git fetch --tags origin && git tag --list "v*"`.
2. Write the `CHANGELOG.md` section (see below) and land it like any other
   change: worktree, PR, merge ([CHANGE-WORKFLOW.md](CHANGE-WORKFLOW.md)).
3. Create a throwaway worktree in `/tmp`, detached at the merged commit, and
   run the gate in it:

   ```bash
   git fetch origin
   git worktree prune    # a reboot clears /tmp and leaves the old registration
   git worktree add --detach /tmp/revier-release-vX.Y.Z origin/main
   mise -C /tmp/revier-release-vX.Y.Z run quality:full
   ```

   Check each commit since the last tag against the section, as
   [What goes in the CHANGELOG section](#what-goes-in-the-changelog-section)
   says. A change with no entry goes back to step 2.

   ```bash
   git -C /tmp/revier-release-vX.Y.Z log --no-merges --oneline \
     "$(git describe --tags --abbrev=0 origin/main)"..HEAD
   ```

4. Tag the worktree's commit, push the tag, then remove the worktree:

   ```bash
   git -C /tmp/revier-release-vX.Y.Z tag -a vX.Y.Z -m "revier vX.Y.Z"
   git push origin vX.Y.Z
   git worktree remove /tmp/revier-release-vX.Y.Z
   ```

5. Dispatch the workflow and watch it. The run takes a few seconds to
   register; re-run the lookup if it returns nothing. GoReleaser creates or
   updates the GitHub release itself. Its notes are the tag's `CHANGELOG.md`
   section, printed by `scripts/release-notes vX.Y.Z`; a tag with no section
   fails the run before it publishes.

   ```bash
   gh workflow run release.yml --ref vX.Y.Z
   gh run watch "$(gh run list --workflow=release.yml --branch vX.Y.Z --limit 1 --json databaseId -q '.[0].databaseId')" --exit-status
   ```

6. Verify. Expect 2 archives, 2 `.sbom.json`, `…_checksums.txt` and both
   `…_checksums.txt.sig` and `…_checksums.txt.pem`, and a body that is the
   tag's CHANGELOG section — an empty body means GoReleaser dropped the notes
   file, and `gh release edit vX.Y.Z --notes-file` repairs it without a
   re-dispatch.

   ```bash
   gh release view vX.Y.Z --json assets,body -q '.body, (.assets[].name)'
   gh release download vX.Y.Z -p '*_linux_x64.tar.gz' -p '*_checksums.txt*' -D /tmp/revier-verify-vX.Y.Z --clobber
   gh attestation verify /tmp/revier-verify-vX.Y.Z/revier_X.Y.Z_linux_x64.tar.gz -R hk9890/revier
   ```

   Then, in `/tmp/revier-verify-vX.Y.Z`, run the `cosign` and `sha256sum`
   lines of [the user guide](user-guide/getting-started.md#verify-a-download).

**The dispatched ref must be the tagged commit.** `workflow_dispatch` reads
the workflow file from the ref it runs on, and GoReleaser requires the
checked-out commit to be the tagged one. A `release.yml` change that a release
needs must live in the tagged commit. To move the tag onto such a fix:

1. Land the `release.yml` fix by PR ([CHANGE-WORKFLOW.md](CHANGE-WORKFLOW.md)).
2. Create a new detached worktree at the new `origin/main` and run the gate,
   as in step 3 of [Cut a release](#cut-a-release).
3. Move the tag and remove the worktree:

   ```bash
   git -C /tmp/revier-release-vX.Y.Z tag -f -a vX.Y.Z -m "revier vX.Y.Z"
   git push -f origin vX.Y.Z
   git worktree remove /tmp/revier-release-vX.Y.Z
   ```

4. Dispatch and verify again, as in steps 5 and 6 of
   [Cut a release](#cut-a-release).

To add a missing asset without a new tag, dispatch again as in step 5: a run
against an existing tag overwrites its assets
(`release.replace_existing_artifacts`). Upload no local `dist/` file: a local
build is not byte-identical, and it would not match the signed checksums.

## What goes in the CHANGELOG section

The section is the release text on GitHub. Write it for the operator, not for
this repository: its reader runs `revier` and has never opened the source.
Features, changed behaviour and fixes, never a commit list. An entry earns its place by telling them what
they must do, what they will see that they did not see before, or what was
wrong that is now fixed. State the symptom; the cause belongs in the commit
message.

- Never name an internal symbol, a Go package, a third-party library, or a
  test. `Instances issued one list-panes per project` is a commit message;
  `the TUI stalled for a second on every refresh` is an entry.
- A change with no user-visible effect gets no entry — a refactor, added
  coverage, a doc fix, a dependency bump nobody has to act on.
- Every other change the operator can see since the last tag gets an entry,
  each fix included. Several commits of one change share one entry. A fix of
  a defect that no tagged release had gets none.
- Anything that now refuses a project file, a config or a habit the operator
  already has leads with **Action required** and names the fix.

## Local fallback

When Actions can't be used. Needs `goreleaser` v2 in PATH
(`go install github.com/goreleaser/goreleaser/v2@v2.19.0`, the version
`release.yml` pins), a clean tree on the tagged commit, and
`mise run quality:full` green there. The CI run builds, vets and tests before
it publishes, so its green run is the provenance for the commit; the local
`quality:full` run stands in for it.

```bash
scripts/release-notes vX.Y.Z > /tmp/release-notes.md
GITHUB_TOKEN=$(gh auth token) goreleaser release --clean --skip=sign --skip=sbom --release-notes /tmp/release-notes.md
```

This produces binaries and checksums but no signing, SBOMs or provenance. Drop
`--skip=sign` with `cosign` installed — keyless signing locally needs an
interactive Sigstore flow, which the workflow avoids with its OIDC token — and
drop `--skip=sbom` with `syft` installed. SLSA provenance needs that same OIDC
token and cannot be produced locally. Verify as in step 6.
