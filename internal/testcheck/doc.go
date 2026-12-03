// Package testcheck holds no code: its test holds every test file of the
// repository to two conventions of docs/TESTING.md that no compiler checks.
// A file named for the live or the integration layer carries that layer's
// build tag, and a file with the tag carries the name. The count of
// context.Background calls in test files never grows past a baseline.
package testcheck
