package testcheck_test

import (
	"errors"
	"fmt"
	"go/build/constraint"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// backgroundBaseline is the count of lines in test files that call
// context.Background. Lower it when a change removes some; never raise it.
const backgroundBaseline = 867

// background is split so that this file does not count itself.
const background = "context." + "Background()"

// layers pairs each tagged layer's file suffix with its build tag.
var layers = []struct{ suffix, tag string }{
	{"live_test.go", "live"},
	{"integration_test.go", "integration"},
}

func TestConventions(t *testing.T) {
	out, err := exec.CommandContext(t.Context(), "git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Fatalf("git rev-parse --show-toplevel: %v", err)
	}
	for _, failure := range conventionFailures(t, strings.TrimSpace(string(out))) {
		t.Error(failure)
	}
}

func TestConventionsFailWhenNoTestFileMatches(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.CommandContext(t.Context(), "git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	failures := conventionFailures(t, dir)
	if len(failures) != 1 || !strings.Contains(failures[0], "no test file") {
		t.Errorf("failures = %q, want one that says no test file matches", failures)
	}
}

// conventionFailures checks the test files under root that git tracks or
// would track, and returns one message per broken convention.
func conventionFailures(t *testing.T, root string) []string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", "ls-files", "--cached", "--others", "--exclude-standard", "-z", "--", "*_test.go")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return []string{fmt.Sprintf("git ls-files in %s: %v", root, err)}
	}
	names := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if names[0] == "" {
		return []string{fmt.Sprintf("no test file matches *_test.go under %s", root)}
	}
	var failures []string
	count := 0
	for _, name := range names {
		file, err := readTestFile(filepath.Join(root, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		failures = append(failures, layerFailures(name, file.buildTag)...)
		count += file.backgroundLines
	}
	if count > backgroundBaseline {
		failures = append(failures, fmt.Sprintf(
			"%d lines of test files call %s, above the baseline of %d: give a new test the context t.Context() returns "+
				"(docs/TESTING.md#conventions); when the count falls, lower backgroundBaseline to it",
			count, background, backgroundBaseline))
	}
	return failures
}

func layerFailures(name string, buildTag constraint.Expr) []string {
	var failures []string
	for _, layer := range layers {
		named := strings.HasSuffix(name, layer.suffix)
		tagged := buildTag != nil && !buildTag.Eval(func(tag string) bool { return tag != layer.tag })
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

type testFile struct {
	buildTag        constraint.Expr
	backgroundLines int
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
		if strings.Contains(line, background) {
			file.backgroundLines++
		}
	}
	return file, nil
}
