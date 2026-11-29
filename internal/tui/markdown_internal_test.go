package tui

import "testing"

func TestOpeningLineTakesOffTheMarksAndKeepsTheText(t *testing.T) {
	for _, tc := range []struct{ name, message, want string }{
		{"plain text", "All merged.", "All merged."},
		{"code in bold", "I filed the park as **`park-wc8aic`**. The `park-body` hook", "I filed the park as park-wc8aic. The park-body hook"},
		{"two bolds", "**one** and **two**", "one and two"},
		{"an asterisk in bold", "**a *b* c** d", "a *b* c d"},
		{"a heading", "## Housekeeping done", "Housekeeping done"},
		{"a quoted heading", "> ## Done", "Done"},
		{"a bullet", "- **Next:** append", "Next: append"},
		{"a task", "- [x] tests pass", "tests pass"},
		{"a numbered item keeps its number", "1. first", "1. first"},
		{"a link", "See [`a.go`](src/a.go) first", "See a.go first"},
		{"a link in bold", "**[PR 3](https://x.test/3)** is open", "PR 3 is open"},
		{"a link with parentheses and a title", `[a](https://x.test/b_(c) "t") b`, "a b"},
		{"an image", "![shot](a.png)", "shot"},
		{"code with a backtick", "``a`b`` c", "a`b c"},

		{"an issue number is no heading", "#382 is merged", "#382 is merged"},
		{"a comparison is no quote", ">=3 tests fail", ">=3 tests fail"},
		{"an index before a call is no link", "handlers[name](ctx) panics", "handlers[name](ctx) panics"},
		{"a glob in code", "`src/**/a` and `b/**`", "src/**/a and b/**"},
		{"a link in code", "`[a](b)` is a link", "[a](b) is a link"},
		{"an unpaired mark", "2**3 is 8, and a ` alone", "2**3 is 8, and a ` alone"},
		{"keyword arguments", "Passes *args, **kwargs and **opts", "Passes *args, **kwargs and **opts"},
		{"powers", "2**3 is 8, 2**4 is 16", "2**3 is 8, 2**4 is 16"},
		{"spaced powers", "2 ** 3 is 8 and 2 ** 4 is 16", "2 ** 3 is 8 and 2 ** 4 is 16"},
		{"pointers", "char **argv, char **envp", "char **argv, char **envp"},
		{"globs", "src/**/a and b/**/c", "src/**/a and b/**/c"},
		{"an underscore", "__init__ and snake_case", "__init__ and snake_case"},

		{"blank lines first", "\n \nDone.", "Done."},
		{"a break first", "---\nAll merged.", "All merged."},
		{"a spaced break first", "* * *\nAll merged.", "All merged."},
		{"an empty quote line first", ">\n> Green", "Green"},
		{"an empty heading first", "##\nGreen", "Green"},
		{"a code block keeps its code", "```diff\n- old\n+ new\n```", "- old"},
		{"a comment in a code block", "```sh\n# remove the cache\n```", "# remove the cache"},
		{"a tilde fence", "~~~go\nx := **p\n~~~", "x := **p"},
		{"a fence of four", "````md\n# Title\n````", "# Title"},
		{"a fence in a list", "- ```go\n  x()\n  ```", "x()"},
		{"an empty code block", "```\n```\nDone.", "Done."},
		{"nothing but marks", "---\n```\n```", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := openingLine(tc.message); got != tc.want {
				t.Errorf("openingLine(%q) = %q, want %q", tc.message, got, tc.want)
			}
		})
	}
}
