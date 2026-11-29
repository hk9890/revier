package tui

import "testing"

func TestUnmarkedTakesOffTheMarksAndKeepsTheText(t *testing.T) {
	for _, tc := range []struct{ name, line, want string }{
		{"plain text", "All merged.", "All merged."},
		{"code in bold", "I filed the park as **`park-wc8aic`**. The `park-body` hook", "I filed the park as park-wc8aic. The park-body hook"},
		{"a heading", "## Housekeeping done", "Housekeeping done"},
		{"a quoted heading", "> ## Done", "Done"},
		{"a bullet", "- **Next:** append", "Next: append"},
		{"a task", "- [x] tests pass", "tests pass"},
		{"a numbered item keeps its number", "1. first", "1. first"},
		{"a link", "See [`a.go`](src/a.go) first", "See a.go first"},
		{"a link in bold", "**[PR 3](https://x.test/3)** is open", "PR 3 is open"},
		{"an issue number is no heading", "#382 is merged", "#382 is merged"},
		{"a glob in code", "`src/**/a` and `b/**`", "src/**/a and b/**"},
		{"a link in code", "`[a](b)` is a link", "[a](b) is a link"},
		{"an unpaired mark", "2**3 is 8, and a ` alone", "2**3 is 8, and a ` alone"},
		{"an underscore", "__init__ and snake_case", "__init__ and snake_case"},
		{"a fence", "```go", ""},
		{"a fence with no language", "```", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := unmarked(tc.line); got != tc.want {
				t.Errorf("unmarked(%q) = %q, want %q", tc.line, got, tc.want)
			}
		})
	}
}
