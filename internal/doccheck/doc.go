// Package doccheck holds the test that checks every Markdown file of the
// checkout: each relative link target exists, each anchor names a heading of
// its target, each decisions/NNNN citation names a record, and no link in
// docs/user-guide/ leaves that directory, whose reader has no copy of this
// repository. BareRecordNumbers holds commit messages and PR text to the
// decisions/NNNN form.
package doccheck
