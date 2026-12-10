# 0213: The top-bar button's place is a key of config.toml, and the button reads it from `revier summary`, which it runs every few seconds anyway.

The person configures revier in one file, and the button already reads the
summary on each refresh, so a change of place shows at the next refresh, with
no new files and no login. The top bar places a button only as it is added,
so the button makes itself again at the new place.
Rejected: a GSettings schema and a preferences window, because it needs a
compiled schema in the extension and makes a second place to configure revier.
