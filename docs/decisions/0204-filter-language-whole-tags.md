# 0204: A filter is a small boolean language over whole tag values, with no pattern and no fuzzy match.

A filter is saved as a default and passed by agents, so it must select the
same projects on every reading and fail at one place when it is wrong.

Rejected: regular expressions and wildcards, because a pattern also selects
values the user never meant.
Rejected: the fuzzy query line for tags, because `work` there also finds
`network`.
