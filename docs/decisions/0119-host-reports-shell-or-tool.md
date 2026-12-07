# 0119: A host reports a live panel as shell or tool, and only a probe says whether a program is an agent.

A tool is a panel that runs a program other than a shell. A host reads a
program's name and nothing of what it does. A host that names harnesses gives
one pane two kinds, its own and the probe's.

Rejected: one shared list of harnesses, because it is a second registry beside
the probes and omits a probe declared in config.
