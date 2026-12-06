# 0205: The top-bar count reads this machine's agents alone, and takes no lock and writes no state file.

The bar asks every few seconds, each time from a new process that holds
nothing between calls. A linked host would cost an ssh round trip and a survey
on that host at every ask, and a settle or a state write would take the press
lock under every key the user presses.

Rejected: the full survey with linked hosts, because the bar would wait on the
slowest host and load each host's revier at every ask.
