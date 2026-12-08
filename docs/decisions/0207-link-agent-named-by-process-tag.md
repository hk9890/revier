# 0207: A link's agent is one agent on both machines by a tag its process carries: this machine's name and the panel's pid.

The panel here starts the process on the host, so it can name it at start.
With the name on the process, nothing is recorded on either machine, and no
title the agent or the user changes can move it.

Rejected: matching by window or tab title, because a title moves after launch.
