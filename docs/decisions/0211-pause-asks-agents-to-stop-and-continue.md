# 0211: A pause types a stop message into each working agent of this machine whose harness reads a prompt while it works, and types a continue message into each agent it stopped once a close ended it and a restart brought it back.

A shutdown that closes a working agent ends its turn at any point, with work
half done. A message lets the agent finish its step and leave work it can
continue; the conversation id finds it again after the restart. A close comes
first, so an agent reopened by hand before the shutdown is not told the
machine restarted.

Rejected: Esc or a kill, because each stops the agent at a random point.
Rejected: a wait with no message, because an agent on a long task never stops.
