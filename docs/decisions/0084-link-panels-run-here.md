# 0084: A linked project's panels run on this machine, each an ssh that becomes the host's panel.

This machine's runtime opens, types into and closes each panel, and its view
focuses it. `Remote`, the port that asks the host's revier, answers questions
only.

Rejected: one pane attached to a tmux workspace on the host, because tmux then
owns tabs, scrollback, keys and focus, and every act on an agent is a round
trip.
