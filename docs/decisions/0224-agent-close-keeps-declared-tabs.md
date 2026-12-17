# 0224: A close of an agent takes its whole tab only when no panel of the tab carries a target mark, which is a tab that agent new opened; in every tab the workspace declares, the agent's panel closes alone.

The home mark is only on the declared active tab, so the active tab cannot stand for "declared".
Before, a close of the agent in another declared tab took the declared shell and what ran in it.
Rejected: counting only the tab with the home mark as the workspace's own, because what a close does would then depend on which tab is active.
