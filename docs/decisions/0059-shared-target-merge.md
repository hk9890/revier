# 0059: A shared target merges tables key by key and replaces every other value whole.

Most projects repeat the same targets, so `config.toml` declares them once. A
table's keys name what they override, and a list's entries have no identity to
match on.

Rejected: merging lists, because a panel has no identity to merge on.
