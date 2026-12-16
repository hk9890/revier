# 0216: A kitty window opened again over a live hc workspace lands on the panel that had the focus last, and each of its tabs on the panel last focused in it, as a watcher revier gives each window records it.

Under hc the programs outlive the window, so a person who closes it comes back expecting it as it was.
Only kitty sees a tab switch or a click, so each window the view opens loads revier's kitty watcher, which writes the panel that gains the focus to a file in revier's state directory; the file outlives the window and a kitty crash.
With no record, the window opens on the active tab, and each tab on its first panel, the agent's.
Rejected: the active tab on every reopen, because the person loses the tab and the panel they worked in.
Rejected: the hc terminal's labels as the record, because the focus is the view's fact, and each focus change would start a process to write it.
Rejected: a watcher in the user's kitty.conf, because it would load into every kitty window of theirs.
