// Command recordnumbers fails on a decision record number in PR text that is
// not written as decisions/NNNN, as docs/REVIEWING.md#quality-rules requires
// of a commit message, a PR title and a PR body.
//
// It reads the text on stdin and fails on empty input too, so a CI step that
// passes it nothing fails instead of passing unchecked. It runs from the
// checkout's root: the highest record of docs/decisions bounds what a number
// can name.
//
// Usage:
//
//	git log --format=%B origin/main..HEAD | go run ./scripts/recordnumbers
package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/hk9890/revier/internal/doccheck"
)

func main() {
	text, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "recordnumbers: %v\n", err)
		os.Exit(1)
	}
	if strings.TrimSpace(string(text)) == "" {
		fmt.Fprintln(os.Stderr, "recordnumbers: no text to check on stdin")
		os.Exit(1)
	}
	highest, err := highestRecord("docs/decisions")
	if err != nil {
		fmt.Fprintf(os.Stderr, "recordnumbers: %v\n", err)
		os.Exit(1)
	}
	found := doccheck.BareRecordNumbers(string(text), highest)
	for _, b := range found {
		fmt.Fprintf(os.Stderr, "line %d: %s: write it as decisions/%s (docs/REVIEWING.md#quality-rules)\n", b.Line, b.Number, b.Number)
	}
	if len(found) > 0 {
		os.Exit(1)
	}
}

// highestRecord is the highest NNNN of the NNNN-*.md files in dir.
func highestRecord(dir string) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	highest := 0
	for _, e := range entries {
		number, _, ok := strings.Cut(e.Name(), "-")
		if n, err := strconv.Atoi(number); ok && err == nil && len(number) == 4 && strings.HasSuffix(e.Name(), ".md") {
			highest = max(highest, n)
		}
	}
	if highest == 0 {
		return 0, fmt.Errorf("no NNNN-*.md record in %s", dir)
	}
	return highest, nil
}
