# 0219: A close confirmed on a plan that names a link whose host did not answer closes that link's panels here, unread.

The plan marks such a step when it is drawn, and the confirm says why its agents were not read, with the cursor on Cancel; without the confirm, or --force, the step stays open.
Before, a link to a dead host could be opened but not closed, except with the terminal's own close button.
Rejected: leaving it open and saying why, because revier could then never close it.
Rejected: closing it with no confirm, because an ssh still connected through a network blip could end a working agent on the host.
