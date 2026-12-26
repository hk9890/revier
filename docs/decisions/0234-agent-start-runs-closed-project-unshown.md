# 0234: An agent that a script asks for with no focus starts a project that is not open, in no window, and changes neither the current project nor the shutdown on record.

An agent that leads work in many projects cannot wait for the person to open each one, and a window that opens or takes the focus stops the person's typing.
The current project and the restore after a shutdown answer what the person did last, and an agent's start is not that; the person's first reach of the workspace is, so the state marks the workspace until then, and an end that finds only marked ones still offers what was open before.
The new agent gets a tab of its own, because a close of the layout's agent leaves its tab without one (decisions/0224); the cost is one idle agent for each project started this way.
A restore finds the workspace running and resumes nothing in it, so it names the conversations it left.
Rejected: an open with no focus as a command of its own, because the script then needs two steps for one agent, and the first alone gives it nothing.
Rejected: a refusal while a shutdown is on record, because the agent would then depend on the person again.
