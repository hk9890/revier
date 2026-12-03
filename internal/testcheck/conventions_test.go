package testcheck_test

import (
	"fmt"
	"go/build/constraint"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// backgroundBaseline is the count of context.Background calls in test
// files. Lower it when a change removes some; never raise it.
const backgroundBaseline = 867

// background is split so that this file does not count itself.
const background = "context." + "Background()"

// repositoryRoot is the module root, seen from this package's directory,
// where go test runs the test.
const repositoryRoot = "../.."

// layers pairs each tagged layer's file suffix with its build tag.
var layers = []struct{ suffix, tag string }{
	{"live_test.go", "live"},
	{"integration_test.go", "integration"},
}

// TestConventions walks the tree in process, not through git: go test
// caches a result by the files and directories the test opens, so a new
// test file anywhere in the tree runs the check again.
func TestConventions(t *testing.T) {
	for _, failure := range conventionFailures(repositoryRoot, backgroundBaseline) {
		t.Error(failure)
	}
}

func TestConventionsFailWhenNoTestFileMatches(t *testing.T) {
	failures := conventionFailures(t.TempDir(), backgroundBaseline)
	if len(failures) != 1 || !strings.Contains(failures[0], "no test file") {
		t.Errorf("failures = %q, want one that says no test file matches", failures)
	}
}

func TestConventionsFailAboveTheBaseline(t *testing.T) {
	dir := t.TempDir()
	content := "package x_test\n\nvar _, _ = " + background + ", " + background + "\n"
	if err := os.WriteFile(filepath.Join(dir, "x_test.go"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if failures := conventionFailures(dir, 2); len(failures) != 0 {
		t.Errorf("at the baseline: failures = %q, want none", failures)
	}
	failures := conventionFailures(dir, 1)
	if len(failures) != 1 || !strings.Contains(failures[0], "t.Context()") {
		t.Errorf("above the baseline: failures = %q, want one that names t.Context()", failures)
	}
}

func TestConventionsSkipWhatGoTestSkips(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a_test.go", "package a_test\n")
	for _, skipped := range []string{".hidden", "_under", "testdata", "nested"} {
		write(filepath.Join(skipped, "x_live_test.go"), "package x_test\n")
	}
	write(filepath.Join("nested", "go.mod"), "module nested\n")
	write(".x_live_test.go", "package x_test\n")
	write("_x_live_test.go", "package x_test\n")
	if failures := conventionFailures(dir, 0); len(failures) != 0 {
		t.Errorf("failures = %q, want none", failures)
	}
}

func TestLayerFailures(t *testing.T) {
	cases := []struct {
		name, buildLine string
		want            []string
	}{
		{"a_live_test.go", "//go:build live", nil},
		{"live_test.go", "//go:build live", nil},
		{"a_live_test.go", "//go:build live && !race", nil},
		{"a_integration_test.go", "//go:build integration", nil},
		{"a_test.go", "", nil},
		{"a_test.go", "//go:build !race", nil},
		{"alive_test.go", "", nil},
		{"a_test.go", "//go:build !live", nil},
		{"a_live_test.go", "", []string{"does not carry //go:build live"}},
		{"a_live_test.go", "//go:build integration", []string{
			"does not carry //go:build live", "carries //go:build integration but"}},
		{"a_test.go", "//go:build live", []string{"carries //go:build live but"}},
		{"a_live_test.go", "//go:build live || linux", []string{"does not carry //go:build live"}},
	}
	for _, c := range cases {
		var expr constraint.Expr
		if c.buildLine != "" {
			var err error
			if expr, err = constraint.Parse(c.buildLine); err != nil {
				t.Fatal(err)
			}
		}
		got := layerFailures(c.name, expr)
		matches := len(got) == len(c.want)
		for i := 0; matches && i < len(got); i++ {
			matches = strings.Contains(got[i], c.want[i])
		}
		if !matches {
			t.Errorf("layerFailures(%q, %q) = %q, want %q", c.name, c.buildLine, got, c.want)
		}
	}
}

// conventionFailures checks the test files under root that go test would
// build, and returns one message per broken convention.
func conventionFailures(root string, baseline int) []string {
	var failures []string
	files, count := 0, 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && ignoredByGo(path, entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if name := entry.Name(); !strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			return nil
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files++
		file, err := readTestFile(path)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", name, err))
			return nil
		}
		failures = append(failures, layerFailures(name, file.buildTag)...)
		count += file.backgroundCalls
		return nil
	})
	if err != nil {
		return append(failures, fmt.Sprintf("walk %s: %v", root, err))
	}
	if files == 0 {
		return append(failures, fmt.Sprintf("no test file matches *_test.go under %s", root))
	}
	if count > baseline {
		failures = append(failures, fmt.Sprintf(
			"test files call %s %d times, above the baseline of %d: give a new test the context t.Context() returns, "+
				"and a t.Cleanup function a context of its own (docs/TESTING.md#conventions); "+
				"when the count falls, lower backgroundBaseline to it",
			background, count, baseline))
	}
	return failures
}

// ignoredByGo reports whether go test ./... at the root skips a directory:
// by its name, or because it holds a module of its own.
func ignoredByGo(path, name string) bool {
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" {
		return true
	}
	_, err := os.Stat(filepath.Join(path, "go.mod"))
	return err == nil
}

func layerFailures(name string, buildTag constraint.Expr) []string {
	base := filepath.Base(name)
	var failures []string
	for _, layer := range layers {
		named := base == layer.suffix || strings.HasSuffix(base, "_"+layer.suffix)
		tagged := requires(buildTag, layer.tag)
		switch {
		case named && !tagged:
			failures = append(failures, fmt.Sprintf(
				"%s ends in %s but does not carry //go:build %s (docs/TESTING.md#conventions)", name, layer.suffix, layer.tag))
		case tagged && !named:
			failures = append(failures, fmt.Sprintf(
				"%s carries //go:build %s but its name does not end in %s (docs/TESTING.md#conventions)", name, layer.tag, layer.suffix))
		}
	}
	return failures
}

// requires reports whether a build expression holds only when tag is set:
// it tries every setting of the expression's other tags with tag unset.
func requires(expr constraint.Expr, tag string) bool {
	if expr == nil {
		return false
	}
	var others []string
	expr.Eval(func(name string) bool {
		if name != tag && !slices.Contains(others, name) {
			others = append(others, name)
		}
		return false
	})
	for set := range 1 << len(others) {
		holds := expr.Eval(func(name string) bool {
			i := slices.Index(others, name)
			return i >= 0 && set&(1<<i) != 0
		})
		if holds {
			return false
		}
	}
	return true
}

type testFile struct {
	buildTag        constraint.Expr
	backgroundCalls int
}

func readTestFile(path string) (testFile, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return testFile{}, err
	}
	var file testFile
	inHeader := true
	for line := range strings.Lines(string(content)) {
		line = strings.TrimSuffix(line, "\n")
		if strings.HasPrefix(line, "package ") {
			inHeader = false
		}
		if inHeader && constraint.IsGoBuild(line) {
			if file.buildTag, err = constraint.Parse(line); err != nil {
				return testFile{}, err
			}
		}
		file.backgroundCalls += strings.Count(line, background)
	}
	return file, nil
}
