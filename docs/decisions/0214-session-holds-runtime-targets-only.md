# 0214: A shutdown, a project close or delete, a session save and a restore act only on runtime targets; a window is closed only by a close of its own row.

revier knows a runtime instance by the id its host returns, but finds a window
only by class and title after a launch, and the application decides if one
comes at all. A window target is reached by its key, which raises the window
or launches the application. The close of a window's own row names it, so it
closes it. A target with both parts is restored when it resolves to the runtime at the restore.
Rejected: a restore that reopens windows, because one application that shows nothing costs a full wait per target.
Rejected: a shutdown or a project close that closes windows, because no restore reopens them.
