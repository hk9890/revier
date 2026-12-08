# 0202: Project tags are described in a text file the user writes, which refuses no tag.

An agent that tags or filters needs what each key and value means, and the
rules that join them: YAML frontmatter gives each a line a tool edits, and the
Markdown body holds the rest.

Rejected: a schema, because the classes a user sorts by are the user's.
Rejected: a table per tag in `config.toml`, because it holds no text about the
tags together.
