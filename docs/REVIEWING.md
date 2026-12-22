# Reviewing

Call the Skill tool with `project-review:project-review-change` for the rules
review, or with `worktree-flow:worktree-review` to review a PR and push the
fixes. **Local delta:** the rules below, which win where they disagree with the
skill.

## Quality rules

How finished code must look. Each rule is a condition to check on the diff,
with the correct form.

- **Decision citation, form**: a Go comment cites a record as
  `(decisions/NNNN)`, several together as `(decisions/NNNN, decisions/NNNN)`.
  Flag a citation in any other form.
- **Decision citation, content**: a Go comment gives a number only to a fact
  that its record carries; [OVERVIEW.md](OVERVIEW.md#finding-things) has the
  search. Flag a number on any other fact: the comment states that fact in its
  own words, with no number.
- **Decision numbers, outside Go**: a commit message, a PR title or a PR body
  writes every record number as `decisions/NNNN`. A number placed next to a
  fact is a citation, and only for a fact that its record carries. A wrong form
  quoted in backticks, as in a report of it, is no number. Flag a number in any
  other form, or a citation on any other fact.
  `.github/workflows/pr-text.yml` fails a PR on a bare number; check the
  commits before a push with
  `git log -z --format=%B origin/main..HEAD | go run ./scripts/recordnumbers`.
- **Call-site comment**: a new, renamed or changed log `msg` (its fields, or
  when it is written) has a comment at its call site that says when it is
  written and which fields it carries. A new or changed state record kind has
  the same in the comment of its `Kind` constant in `internal/record`.
  [MONITORING.md](MONITORING.md) reads a line's meaning from that comment
  alone. Flag a `msg` without one, or a comment the change made false.
  `TestEveryKindHasAComment` fails a kind without one.
- **Docs with the behaviour**: a change to behaviour updates every place that
  describes it: `README.md`, the page of `docs/user-guide/` that covers it,
  package doc comments, test comments. Flag a change that leaves one of them
  describing the old behaviour.
- **Doc text**: a new, changed or moved Markdown file, at the root or under
  `docs/`, meets the `instruction-writing:writing-project-docs` standard. Call
  the Skill tool with it and an argument that says the review only reads its
  standard, even where it loaded earlier in this session, and apply every rule
  of the files it names as its standard to the lines the change wrote and to
  the name and place of each doc it creates or moves.
- **TUI colour**: TUI code draws with the `internal/theme` role whose field
  comment names what it draws. Where no comment names it, the change adds it
  to a role's comment or adds a role. Flag a colour borrowed from a role whose
  comment names something else: it drifts when that role changes.
