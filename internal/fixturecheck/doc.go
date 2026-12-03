// Package fixturecheck holds the gate that keeps the owner's home path and
// user name out of the repository, which is public. A fixture recorded on a
// live desktop carries the path and name of the machine it was recorded on.
//
// The test reads every file git tracks, and every untracked file it does
// not ignore, so a new recording fails before it is added. A /home/<name>
// path passes only when the name is a stand-in, such as /home/user. A
// <name>@<host> string fails when the name is the user name of the account
// that runs the test, or the local part of its git user.email: the gate
// learns both at run time, so its own source names neither.
package fixturecheck
