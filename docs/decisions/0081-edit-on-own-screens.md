# 0081: Projects and config are edited on revier's own screens, never in `$EDITOR`, and a project edit never writes `config.toml`.

The user needs every setting, and the shared values merged, in view while
editing, and `$EDITOR` shows neither. A screen marks each value that is
`config.toml`'s and writes only the values that differ from it.

Rejected: `$EDITOR`, because it opens an empty file with no list of settings and
hides merged shared values.
