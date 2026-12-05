# 0203: The default filter applies in the TUI, and in a command only when asked; a filtered listing says so on stderr.

The TUI is read by the person who set the filter. A command is read by a script
or an agent that did not, and `each` acts on every project it lists. A filtered
listing names its filter on stderr, so its reader knows the list is partial.

Rejected: the default in every command, because an agent or `each` then acts
on a partial list without knowing.
Rejected: a mark in the JSON, because it changes the shape every script reads.
