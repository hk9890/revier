# 0202: Tags are described in a text file the user writes, which refuses no tag.

An agent that tags or filters needs to know what each key and value means, and
a person needs the rules that join them, which no single field holds. YAML
frontmatter gives each key and value a line a tool reads and edits; the
Markdown body holds the rest.

Rejected: a schema that refuses an undeclared key or value, because the
classes a user sorts by are the user's.
Rejected: a table per tag in `config.toml`, because it holds no text about the
tags together, and a mistyped entry there stops every command.
