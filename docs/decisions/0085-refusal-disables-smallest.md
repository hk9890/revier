# 0085: A configuration error disables only the smallest thing that is wrong, which stays listed with its reason, except a `config.toml` that cannot be read and a `[hosts]` list that cannot be met.

The tool that reaches a broken project must not break with it: a rule refuses
the target or the project it names, never the set. A `config.toml` that does
not parse, or holds a value of the wrong type, has nothing smaller to refuse;
a `[hosts]` list the user wrote names hosts on purpose, and a silent fallback would hide a broken setup.

Rejected: refusing the whole set at load, because one bad file then removes the
surface, the keys and the one place that shows why.
