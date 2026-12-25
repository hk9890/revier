# 0205: The top-bar count reads this machine's agents alone, takes no lock, and writes no state file.

The bar asks every few seconds, each time from a new process. Another machine
costs an ssh round trip at every ask, and a settle (the wait for a survey to
stop changing) or a state write takes the press lock, which every key press
takes. So the bar records nothing it saw; the panel status keeps its own file.

Rejected: the agents of every machine on the list, because the bar would wait on
the slowest one and load each one's revier at every ask.
