# 0211: A pause types a stop message into each working agent of this machine whose harness reads a prompt while it works, and after a restart types a continue message into each agent it stopped.

A shutdown that closes a working agent ends its turn at any point, with work
half done. A message lets the agent finish its step and leave work it can
continue; the conversation id finds it again after the restart, where a
different process holding it is the sign of the restart.

Rejected: Esc or a kill, because each stops the agent at a random point.
Rejected: a wait with no message, because an agent on a long task never stops.
