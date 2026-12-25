# 0223: A press on a tab that is open lands on the panel the view keeps current in that tab.

A person who worked in the shell or a middle panel expects to come back to it, and kitty's own tab switch lands there too.
A tab the press opened lands on its first panel, the agent's.
Rejected: the core picking the panel from the view's focus record, because kitty already knows the focus.
Rejected: always the first panel, because the person loses the panel they worked in.
