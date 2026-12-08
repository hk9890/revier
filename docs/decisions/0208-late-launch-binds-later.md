# 0208: A launch that outlives its wait stays on record and binds its window when it comes.

A cold editor opens its windows late and in any order. So a late launch binds
the one unheld window (one no binding or attachment holds) that its full rule
(the target's whole rule, title included) matches.

Rejected: dropping a launch at the end of its wait, because its window then
comes unbound and the next press launches a second one.
