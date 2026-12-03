package doccheck_test

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

var (
	linkTarget = regexp.MustCompile(`\]\(([^)\s]*)\)`)
	citation   = regexp.MustCompile(`decisions/(\d{4})\b`)
	atxHeading = regexp.MustCompile(`^#{1,6}\s+(.*?)(\s+#+)?\s*$`)
	inlineLink = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	urlScheme  = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
)

const userGuide = "docs/user-guide/"

func TestMarkdownLinks(t *testing.T) {
	root := checkoutRoot(t)
	files := filesOnDisk(root, git(t, root, "ls-files", "-z", "--cached", "--others", "--exclude-standard"))
	paths := withDirectories(files)
	// go test caches a pass against what the test opens, not git's listing:
	// reading each directory lets a new file in it run the test again.
	for p := range paths {
		_, _ = os.ReadDir(filepath.Join(root, p))
	}
	var docs []string
	for _, file := range files {
		if strings.HasSuffix(file, ".md") {
			docs = append(docs, file)
		}
	}
	if len(docs) == 0 {
		t.Fatal("scanned 0 Markdown files: git ls-files listed none")
	}

	slugs := map[string]map[string]bool{}
	lines := map[string][]string{}
	for _, doc := range docs {
		data, err := os.ReadFile(filepath.Join(root, doc))
		if err != nil {
			t.Fatal(err)
		}
		lines[doc] = strings.Split(string(data), "\n")
		slugs[doc] = headingSlugs(lines[doc])
	}

	for _, doc := range docs {
		for i, line := range lines[doc] {
			for _, m := range citation.FindAllStringSubmatch(line, -1) {
				if !recordExists(files, m[1]) {
					t.Errorf("%s:%d: %s: no record docs/decisions/%s-*.md", doc, i+1, m[0], m[1])
				}
			}
		}
		for _, p := range paragraphs(prose(lines[doc])) {
			text := stripCodeSpans(p.text)
			for _, m := range linkTarget.FindAllStringSubmatchIndex(text, -1) {
				target := text[m[2]:m[3]]
				if problem := checkLink(doc, target, paths, slugs); problem != "" {
					t.Errorf("%s:%d: %s: %s", doc, p.number+strings.Count(text[:m[0]], "\n"), target, problem)
				}
			}
		}
	}
	t.Logf("scanned %d Markdown files", len(docs))
}

// checkoutRoot returns the top of the git checkout the test runs in, and
// skips the test outside one: the check reads the files git lists.
func checkoutRoot(t *testing.T) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Skipf("no git checkout to list the Markdown files of: %s", describe(err))
	}
	return strings.TrimSpace(string(out))
}

// checkLink returns why target, linked from doc, is broken, or "" when it
// is not.
func checkLink(doc, target string, paths map[string]bool, slugs map[string]map[string]bool) string {
	if urlScheme.MatchString(target) {
		return ""
	}
	file, anchor, _ := strings.Cut(target, "#")
	file, err := url.PathUnescape(file)
	if err != nil {
		return err.Error()
	}
	resolved := doc
	if file != "" {
		if strings.HasPrefix(file, "/") {
			resolved = path.Clean(strings.TrimPrefix(file, "/"))
		} else {
			resolved = path.Join(path.Dir(doc), file)
		}
	}
	if !paths[resolved] {
		return "no such file or directory in the checkout"
	}
	if strings.HasPrefix(doc, userGuide) && !strings.HasPrefix(resolved+"/", userGuide) {
		return "leaves " + userGuide + ", whose reader has no copy of this repository"
	}
	if anchor == "" || !strings.HasSuffix(resolved, ".md") {
		return ""
	}
	if !slugs[resolved][anchor] {
		return fmt.Sprintf("no heading #%s in %s", anchor, resolved)
	}
	return ""
}

// filesOnDisk returns each file of a NUL-separated git ls-files listing that
// exists in the working tree: a deleted file that is not staged is gone.
func filesOnDisk(root, listing string) []string {
	var files []string
	for _, file := range strings.Split(strings.TrimSuffix(listing, "\x00"), "\x00") {
		if _, err := os.Stat(filepath.Join(root, file)); file != "" && err == nil {
			files = append(files, file)
		}
	}
	return files
}

// withDirectories returns every file, every directory that holds one, and
// the root.
func withDirectories(files []string) map[string]bool {
	paths := map[string]bool{".": true}
	for _, file := range files {
		for p := file; p != "."; p = path.Dir(p) {
			paths[p] = true
		}
	}
	return paths
}

func recordExists(files []string, number string) bool {
	for _, file := range files {
		if strings.HasPrefix(file, "docs/decisions/"+number+"-") && strings.HasSuffix(file, ".md") {
			return true
		}
	}
	return false
}

type numberedLine struct {
	number int
	text   string
}

// prose returns the lines outside fenced code blocks, each with its 1-based
// line number.
func prose(lines []string) []numberedLine {
	var out []numberedLine
	fence := ""
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t>")
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]+" \t") == "" {
				fence = ""
			}
			continue
		}
		if opening := fenceOpening(trimmed); opening != "" {
			fence = opening
			continue
		}
		out = append(out, numberedLine{i + 1, line})
	}
	return out
}

// paragraphs joins each run of adjacent non-blank prose lines with newlines,
// numbered by its first line: a code span or a link can wrap a line.
func paragraphs(lines []numberedLine) []numberedLine {
	var out []numberedLine
	for _, l := range lines {
		if strings.TrimSpace(l.text) == "" {
			continue
		}
		if last := len(out) - 1; last >= 0 && out[last].number+strings.Count(out[last].text, "\n")+1 == l.number {
			out[last].text += "\n" + l.text
			continue
		}
		out = append(out, l)
	}
	return out
}

// fenceOpening returns the backtick or tilde run that opens a fenced code
// block on line, or "" when line opens none. A backtick run with another
// backtick after it on the line is a code span.
func fenceOpening(line string) string {
	for _, c := range []string{"`", "~"} {
		n := len(line) - len(strings.TrimLeft(line, c))
		if n < 3 {
			continue
		}
		if c == "`" && strings.Contains(line[n:], "`") {
			return ""
		}
		return strings.Repeat(c, n)
	}
	return ""
}

// stripCodeSpans removes each inline code span, a backtick run up to the
// next run of the same length, and keeps the newlines inside it.
func stripCodeSpans(text string) string {
	var b strings.Builder
	for {
		start := strings.Index(text, "`")
		if start < 0 {
			return b.String() + text
		}
		run := len(text[start:]) - len(strings.TrimLeft(text[start:], "`"))
		end := closingRun(text[start+run:], run)
		if end < 0 {
			b.WriteString(text[:start+run])
			text = text[start+run:]
			continue
		}
		b.WriteString(text[:start])
		b.WriteString(strings.Repeat("\n", strings.Count(text[start+run:start+run+end], "\n")))
		text = text[start+run+end+run:]
	}
}

// closingRun returns the index in s of the first backtick run exactly n
// long, or -1.
func closingRun(s string, n int) int {
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		run := len(s[i:]) - len(strings.TrimLeft(s[i:], "`"))
		if run == n {
			return i
		}
		i += run
	}
	return -1
}

// headingSlugs returns the anchor GitHub gives each heading of a Markdown
// file, a repeated one with -1, -2 and so on.
func headingSlugs(lines []string) map[string]bool {
	slugs := map[string]bool{}
	seen := map[string]int{}
	for _, l := range prose(lines) {
		m := atxHeading.FindStringSubmatch(l.text)
		if m == nil {
			continue
		}
		slug := slugify(m[1])
		if n := seen[slug]; n > 0 {
			slugs[fmt.Sprintf("%s-%d", slug, n)] = true
		} else {
			slugs[slug] = true
		}
		seen[slug]++
	}
	return slugs
}

// slugify follows GitHub: a link keeps its text, letters go lower case,
// every character but a letter, mark, digit, underscore, hyphen or space
// goes, and each space becomes a hyphen.
func slugify(heading string) string {
	heading = inlineLink.ReplaceAllString(heading, "$1")
	var b strings.Builder
	for _, r := range strings.ToLower(heading) {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %s: %s", strings.Join(args, " "), describe(err))
	}
	return string(out)
}

// describe returns err with the standard error of the command that failed,
// where it wrote one.
func describe(err error) string {
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		return fmt.Sprintf("%v: %s", err, strings.TrimSpace(string(exit.Stderr)))
	}
	return err.Error()
}
