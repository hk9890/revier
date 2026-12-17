# 0221: A target key pressed over the focused popup runs for the popup's selected row, not for the project revier focused last.

No project owns the popup's window, so the press fell back to the last project, which is not the one the user looks at.
The press hands the target to the surface over its socket, and the surface runs it for the row under its cursor: the project on the project list, the agent's project on the agent list.
With no surface that listens, the press opens nothing.
Rejected: resolving the project in the press process, because the popup's cursor lives in the surface alone.
