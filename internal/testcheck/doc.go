// Package testcheck holds no code: its test holds every test file of the
// repository to four conventions of docs/TESTING.md that no compiler checks.
// A file named for the live or the integration layer carries that layer's
// build tag, and a file with the tag carries the name. The count of
// context.Background calls in test files never grows past a baseline. A
// top-level function, variable or constant that another test file of its
// package uses sits in a helpers file or export_test.go. And a helpers file
// holds no such name that one other test file alone uses, and no helper
// does.
package testcheck
