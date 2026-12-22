// Command recordnumbers fails on a decision record number in PR text that is
// not written as decisions/NNNN, as docs/REVIEWING.md#quality-rules requires
// of a commit message, a PR title and a PR body.
//
// It reads the texts on stdin, each ended by a NUL, and checks each apart, so
// an unclosed fence in one cannot hide the next. It fails on empty input too,
// so a CI step that passes it nothing fails instead of passing unchecked. It
// runs in the checkout, whose history says which numbers have named a record.
//
// Usage:
//
//	git log -z --format=%B origin/main..HEAD | go run ./scripts/recordnumbers
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/hk9890/revier/internal/doccheck"
)

func main() {
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		fail(err)
	}
	if strings.TrimSpace(strings.ReplaceAll(string(input), "\x00", "")) == "" {
		fail(errors.New("no text to check on stdin"))
	}
	records, err := recordNumbers()
	if err != nil {
		fail(err)
	}
	bare := false
	for i, text := range strings.Split(string(input), "\x00") {
		first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
		for _, b := range doccheck.BareRecordNumbers(text, records) {
			bare = true
			fmt.Fprintf(os.Stderr, "text %d (%q), line %d: %s: write it as decisions/%s (docs/REVIEWING.md#quality-rules)\n", i+1, first, b.Line, b.Number, b.Number)
		}
	}
	if bare {
		os.Exit(1)
	}
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "recordnumbers: %v\n", err)
	os.Exit(1)
}

var recordFile = regexp.MustCompile(`^docs/decisions/(\d{4})-`)

// recordNumbers is each number that has named a record of docs/decisions in
// this clone's history, so a record a PR deletes still counts. The git
// command is the doc standard's numbering one.
func recordNumbers() (map[string]bool, error) {
	out, err := exec.Command("git", "log", "--all", "-m", "--no-renames", "--diff-filter=A",
		"--name-only", "--format=", "--", ":/docs/decisions/").Output()
	if err != nil {
		return nil, fmt.Errorf("git log of docs/decisions: %w", err)
	}
	records := map[string]bool{}
	for _, path := range strings.Split(string(out), "\n") {
		if m := recordFile.FindStringSubmatch(path); m != nil {
			records[m[1]] = true
		}
	}
	if len(records) == 0 {
		return nil, errors.New("no record in the history of docs/decisions")
	}
	return records, nil
}
