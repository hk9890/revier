package doccheck_test

import (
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
	citation   = regexp.MustCompile(`decisions/(\d{4})`)
	atxHeading = regexp.MustCompile(`^#{1,6}\s+(.*?)(\s+#+)?\s*$`)
	inlineLink = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	urlScheme  = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
)

const userGuide = "docs/user-guide/"

func TestMarkdownLinks(t *testing.T) {
	root := strings.TrimSpace(git(t, ".", "rev-parse", "--show-toplevel"))
	tracked := trackedPaths(git(t, root, "ls-files", "-z"))
	docs := strings.Split(strings.TrimSuffix(git(t, root, "ls-files", "-z", "*.md"), "\x00"), "\x00")
	if len(docs) == 0 || docs[0] == "" {
		t.Fatal("scanned 0 Markdown files: git ls-files '*.md' listed none")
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
				if !recordExists(root, m[1]) {
					t.Errorf("%s:%d: %s: no record docs/decisions/%s-*.md", doc, i+1, m[0], m[1])
				}
			}
		}
		for _, l := range prose(lines[doc]) {
			for _, m := range linkTarget.FindAllStringSubmatch(stripCodeSpans(l.text), -1) {
				if problem := checkLink(doc, m[1], tracked, slugs); problem != "" {
					t.Errorf("%s:%d: %s: %s", doc, l.number, m[1], problem)
				}
			}
		}
	}
	t.Logf("scanned %d Markdown files", len(docs))
}

// checkLink returns why target, linked from doc, is broken, or "" when it
// is not.
func checkLink(doc, target string, tracked map[string]bool, slugs map[string]map[string]bool) string {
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
	if !tracked[resolved] {
		return "no such tracked file or directory"
	}
	if strings.HasPrefix(doc, userGuide) && !strings.HasPrefix(resolved+"/", userGuide) {
		return "leaves " + userGuide + ", which ships in the binary"
	}
	if anchor == "" || !strings.HasSuffix(resolved, ".md") {
		return ""
	}
	if !slugs[resolved][anchor] {
		return fmt.Sprintf("no heading #%s in %s", anchor, resolved)
	}
	return ""
}

// trackedPaths returns every tracked file of a NUL-separated git ls-files
// listing, and every directory that holds one.
func trackedPaths(listing string) map[string]bool {
	paths := map[string]bool{}
	for _, file := range strings.Split(strings.TrimSuffix(listing, "\x00"), "\x00") {
		for p := file; p != "."; p = path.Dir(p) {
			paths[p] = true
		}
	}
	return paths
}

func recordExists(root, number string) bool {
	matches, _ := filepath.Glob(filepath.Join(root, "docs", "decisions", number+"-*.md"))
	return len(matches) > 0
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
		trimmed := strings.TrimLeft(line, " \t")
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

// fenceOpening returns the backtick or tilde run that opens a fenced code
// block on line, or "" when line opens none.
func fenceOpening(line string) string {
	for _, c := range []string{"`", "~"} {
		n := len(line) - len(strings.TrimLeft(line, c))
		if n >= 3 {
			return strings.Repeat(c, n)
		}
	}
	return ""
}

// stripCodeSpans removes each inline code span: a backtick run up to the
// next run of the same length.
func stripCodeSpans(line string) string {
	var b strings.Builder
	for {
		start := strings.Index(line, "`")
		if start < 0 {
			return b.String() + line
		}
		run := len(line[start:]) - len(strings.TrimLeft(line[start:], "`"))
		end := closingRun(line[start+run:], run)
		if end < 0 {
			b.WriteString(line[:start+run])
			line = line[start+run:]
			continue
		}
		b.WriteString(line[:start])
		line = line[start+run+end+run:]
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
// every character but a letter, digit, underscore, hyphen or space goes, and
// each space becomes a hyphen.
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
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return string(out)
}
