// Package doccheck holds the test that checks every tracked Markdown file:
// each relative link target exists, each anchor names a heading of its
// target, each decisions/NNNN citation names a record, and no link in
// docs/user-guide/ leaves that directory, which ships in the binary.
package doccheck
