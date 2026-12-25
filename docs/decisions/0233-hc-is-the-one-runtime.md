# 0233: hc is the one runtime that runs the workspaces, and kitty only shows them.

An agent must outlive the window that shows it, and be reachable from another machine (decisions/0231). A terminal that runs programs in its own windows can do neither, and hc does both.
A second runtime doubled each feature and its tests, and what only one of them could do needed a rule for the other.
The cost is one more program to install: with no hc no workspace opens, and each command that needs one says what is missing.
Rejected: kitty as a second runtime, kept as a way back, because every change would still be built and tested for it, and a workspace in one is unseen by the other.
