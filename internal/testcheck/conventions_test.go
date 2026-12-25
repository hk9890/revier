package testcheck_test

import (
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// backgroundBaseline is the count of context.Background calls in test
// files. Lower it when a change removes some; never raise it.
const backgroundBaseline = 616

// waitLoopBaseline is the count of hand-written wait loops in test files, as
// waitLoops finds them. Lower it when a change removes some; never raise it.
const waitLoopBaseline = 20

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
	names, err := testFileNames(root)
	if err != nil {
		return []string{err.Error()}
	}
	var failures []string
	count := 0
	for _, name := range names {
		file, err := readTestFile(filepath.Join(root, name))
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		failures = append(failures, layerFailures(name, file.buildTag)...)
		count += file.backgroundCalls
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

// testFileNames returns the test files under root that go test would build,
// relative to root. It fails when it finds none.
func testFileNames(root string) ([]string, error) {
	var names []string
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
		names = append(names, name)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", root, err)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no test file matches *_test.go under %s", root)
	}
	return names, nil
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

func TestWaitLoopsStayAtTheBaseline(t *testing.T) {
	for _, failure := range waitLoopFailures(repositoryRoot, waitLoopBaseline) {
		t.Error(failure)
	}
}

func TestWaitLoopFailures(t *testing.T) {
	const loop = "for time.Now().Before(deadline) {\n}\n"
	dir := t.TempDir()
	if failures := waitLoopFailures(dir, 0); len(failures) != 1 || !strings.Contains(failures[0], "no test file") {
		t.Errorf("no test file: failures = %q, want one that says no test file matches", failures)
	}
	for name, content := range map[string]string{
		"a_test.go": "package x_test\n\nfunc a() {\n" + loop + "}\n",
		"b_test.go": "package x_test\n\nfunc b() {\n" + loop + "}\n",
		"code.go":   "package x\n\nfunc c() {\n" + loop + "}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if failures := waitLoopFailures(dir, 2); len(failures) != 0 {
		t.Errorf("at the baseline: failures = %q, want none", failures)
	}
	failures := waitLoopFailures(dir, 1)
	if len(failures) != 1 || !strings.Contains(failures[0], "testenv.Eventually") || !strings.Contains(failures[0], "docs/TESTING.md") {
		t.Errorf("above the baseline: failures = %q, want one that names testenv.Eventually and docs/TESTING.md", failures)
	}
}

func TestWaitLoops(t *testing.T) {
	cases := []struct {
		name, body string
		want       int
	}{
		{"a deadline in the condition", "for !ok() && time.Now().Before(deadline) { pause() }", 1},
		{"a deadline in the body", "for { if ok() { return }\nif time.Now().After(deadline) { t.Fatal() } }", 1},
		{"a deadline asked for the time", "for deadline.After(time.Now()) { pause() }", 1},
		{"a deadline in the init", "for d := time.Now().Add(limit); time.Now().Before(d); pause() { }", 1},
		{"a deadline checked twice", "for time.Now().Before(deadline) { if time.Now().After(soon) { warn() } }", 1},
		{"a wait loop in another loop", "for i := 0; i < 3; i++ { for time.Now().Before(deadline) { pause() } }", 1},
		{"a wait loop in a function of a loop", "for i := 0; i < 3; i++ { run(func() { for time.Now().Before(deadline) { pause() } }) }", 1},
		{"testenv.Eventually", "for i := 0; i < 3; i++ { testenv.Eventually(t, \"it\", func() bool { return time.Now().After(due) }) }", 0},
		{"a time that is no deadline", "for !pending(time.Now()) { pause() }", 0},
		{"a deadline outside a loop", "if time.Now().After(deadline) { t.Fatal() }", 0},
		{"the words in a string", "for { say(\"time.Now().After(deadline)\") }", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			file, err := parser.ParseFile(token.NewFileSet(), "x_test.go", "package x_test\n\nfunc f() {\n"+c.body+"\n}\n", 0)
			if err != nil {
				t.Fatal(err)
			}
			if got := waitLoops(file); got != c.want {
				t.Errorf("waitLoops = %d, want %d", got, c.want)
			}
		})
	}
}

// waitLoopFailures returns a message when the test files under root hold more
// hand-written wait loops than the baseline.
func waitLoopFailures(root string, baseline int) []string {
	names, err := testFileNames(root)
	if err != nil {
		return []string{err.Error()}
	}
	var failures []string
	count := 0
	for _, name := range names {
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, name), nil, 0)
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		count += waitLoops(file)
	}
	if count > baseline {
		failures = append(failures, fmt.Sprintf(
			"test files hold %d loops that poll against a deadline, above the baseline of %d: wait with "+
				"testenv.Eventually(t, what, holds), not with a loop of the test's own (docs/TESTING.md#conventions); "+
				"when the count falls, lower waitLoopBaseline to it",
			count, baseline))
	}
	return failures
}

// waitLoops counts the for loops of a file that compare time.Now() with a
// deadline. A comparison counts for the innermost loop around it, and one in
// a function literal for no loop outside the literal.
func waitLoops(file *ast.File) int {
	count := 0
	ast.Inspect(file, func(n ast.Node) bool {
		if loop, ok := n.(*ast.ForStmt); ok && checksDeadline(loop) {
			count++
		}
		return true
	})
	return count
}

func checksDeadline(loop *ast.ForStmt) bool {
	found := false
	ast.Inspect(loop, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ForStmt:
			return n == loop
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			found = found || comparesNow(n)
		}
		return true
	})
	return found
}

// comparesNow reports time.Now().Before(x) and time.Now().After(x), and the
// same with time.Now() as the argument.
func comparesNow(call *ast.CallExpr) bool {
	compare, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) != 1 || compare.Sel.Name != "Before" && compare.Sel.Name != "After" {
		return false
	}
	return isNow(compare.X) || isNow(call.Args[0])
}

func isNow(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	now, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || now.Sel.Name != "Now" {
		return false
	}
	pkg, ok := now.X.(*ast.Ident)
	return ok && pkg.Name == "time"
}

// helperRule is the convention of docs/TESTING.md that helperFailures holds
// test files to.
const helperRule = "put a helper, a fake or a constant that more than one test file uses, " +
	"or that a helper there uses, in the helpers_test.go of the package (docs/TESTING.md#conventions)"

// sharedExemptions are the top-level names that another test file of their
// package may use where they are. Give each its reason.
var sharedExemptions = []exemption{}

type exemption struct{ file, name, reason string }

func TestSharedNamesSitInHelpers(t *testing.T) {
	for _, failure := range helperFailures(repositoryRoot, sharedExemptions) {
		t.Error(failure)
	}
}

func TestHelperFailures(t *testing.T) {
	cases := []struct {
		name       string
		files      map[string]string
		exemptions []exemption
		want       []string
	}{
		{
			name: "a function another file calls",
			files: map[string]string{
				"a_test.go": "package x_test\n\nfunc build() int { return 1 }\n",
				"b_test.go": "package x_test\n\nvar _ = build()\n",
			},
			want: []string{"build, defined in a_test.go, is used by b_test.go", "move it to helpers_test.go", helperRule},
		},
		{
			name: "a constant an in-package file reads",
			files: map[string]string{
				"a_internal_test.go": "package x\n\nconst text = \"t\"\n",
				"b_internal_test.go": "package x\n\nvar _ = text\n",
			},
			want: []string{"move it to helpers_internal_test.go"},
		},
		{
			name: "a variable a live file reads",
			files: map[string]string{
				"a_live_test.go": "//go:build live\n\npackage x_test\n\nvar socket = \"s\"\n",
				"b_live_test.go": "//go:build live\n\npackage x_test\n\nvar _ = socket\n",
			},
			want: []string{"move it to helpers_live_test.go"},
		},
		{
			name: "a name in helpers",
			files: map[string]string{
				"helpers_test.go": "package x_test\n\nfunc build() int { return 1 }\n",
				"b_test.go":       "package x_test\n\nvar _ = build()\n",
			},
		},
		{
			name: "a local that shadows the name",
			files: map[string]string{
				"a_test.go": "package x_test\n\nfunc build() int { return 1 }\n",
				"b_test.go": "package x_test\n\nfunc f() { build := 2; _ = build }\n",
			},
		},
		{
			name: "the same name in another package",
			files: map[string]string{
				"a_test.go":          "package x_test\n\nfunc build() int { return 1 }\n",
				"b_internal_test.go": "package x\n\nvar _ = build()\n",
			},
		},
		{
			name: "an exempt name",
			files: map[string]string{
				"a_test.go": "package x_test\n\nfunc build() int { return 1 }\n",
				"b_test.go": "package x_test\n\nvar _ = build()\n",
			},
			exemptions: []exemption{{"a_test.go", "build", "a reason"}},
		},
		{
			name: "no test file",
			want: []string{"no test file"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range c.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got := helperFailures(dir, c.exemptions)
			if len(c.want) == 0 {
				if len(got) != 0 {
					t.Errorf("failures = %q, want none", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("failures = %q, want one", got)
			}
			for _, part := range c.want {
				if !strings.Contains(got[0], part) {
					t.Errorf("failure = %q, want it to contain %q", got[0], part)
				}
			}
		})
	}
}

// helperFailures returns one message for each top-level function, variable
// or constant of a test file under root that another test file of its
// package uses, unless the file is a helpers file or export_test.go, or an
// exemption names it.
func helperFailures(root string, exemptions []exemption) []string {
	names, err := testFileNames(root)
	if err != nil {
		return []string{err.Error()}
	}
	type packageKey struct{ dir, name string }
	type definition struct{ file, name string }
	files := map[string]*ast.File{}
	defined := map[packageKey]map[string]string{}
	var failures []string
	fset := token.NewFileSet()
	for _, name := range names {
		file, err := parser.ParseFile(fset, filepath.Join(root, name), nil, 0)
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		files[name] = file
		key := packageKey{filepath.Dir(name), file.Name.Name}
		if defined[key] == nil {
			defined[key] = map[string]string{}
		}
		for _, top := range topLevelNames(file) {
			defined[key][top] = name
		}
	}
	users := map[definition][]string{}
	for _, name := range names {
		file := files[name]
		if file == nil {
			continue
		}
		for _, ident := range file.Unresolved {
			owner, ok := defined[packageKey{filepath.Dir(name), file.Name.Name}][ident.Name]
			if !ok || owner == name || isHelpersFile(owner) {
				continue
			}
			used := definition{owner, ident.Name}
			if !slices.Contains(users[used], name) {
				users[used] = append(users[used], name)
			}
		}
	}
	for used, by := range users {
		if slices.ContainsFunc(exemptions, func(e exemption) bool {
			return filepath.FromSlash(e.file) == used.file && e.name == used.name
		}) {
			continue
		}
		failures = append(failures, fmt.Sprintf("%s, defined in %s, is used by %s: %s; move it to %s",
			used.name, used.file, strings.Join(by, ", "), helperRule,
			filepath.Join(filepath.Dir(used.file), helpersFileFor(used.file, files[used.file]))))
	}
	slices.Sort(failures)
	return failures
}

// singleRule is the convention of docs/TESTING.md that singleUseFailures
// holds helpers files to.
const singleRule = "leave a helper, a fake or a constant that a single test file uses in that file (docs/TESTING.md#conventions)"

// singleExemptions are the top-level names of a helpers file that one test
// file alone may use there. Give each its reason.
var singleExemptions = []exemption{}

func TestHelpersHoldOnlySharedNames(t *testing.T) {
	for _, failure := range singleUseFailures(repositoryRoot, singleExemptions) {
		t.Error(failure)
	}
}

func TestSingleUseFailures(t *testing.T) {
	cases := []struct {
		name       string
		files      map[string]string
		exemptions []exemption
		want       []string
	}{
		{
			name: "a helper one file calls",
			files: map[string]string{
				"helpers_test.go": "package x_test\n\nfunc build() int { return 1 }\n",
				"b_test.go":       "package x_test\n\nvar _ = build()\n",
			},
			want: []string{"build, defined in helpers_test.go, is used by b_test.go alone", "move it to b_test.go", singleRule},
		},
		{
			name: "a helper two files call",
			files: map[string]string{
				"helpers_test.go": "package x_test\n\nfunc build() int { return 1 }\n",
				"b_test.go":       "package x_test\n\nvar _ = build()\n",
				"c_test.go":       "package x_test\n\nvar _ = build()\n",
			},
		},
		{
			name: "a helper another helper uses",
			files: map[string]string{
				"helpers_test.go": "package x_test\n\nfunc build() int { return 1 }\n\nfunc twice() int { return 2 * build() }\n",
				"b_test.go":       "package x_test\n\nvar _ = build() + twice() + twice()\n",
				"c_test.go":       "package x_test\n\nvar _ = twice()\n",
			},
		},
		{
			name: "a name export_test.go gives one file",
			files: map[string]string{
				"export_test.go": "package x\n\nvar Build = 1\n",
				"b_test.go":      "package x\n\nvar _ = Build\n",
			},
		},
		{
			name: "an exempt name",
			files: map[string]string{
				"helpers_test.go": "package x_test\n\nfunc build() int { return 1 }\n",
				"b_test.go":       "package x_test\n\nvar _ = build()\n",
			},
			exemptions: []exemption{{"helpers_test.go", "build", "a reason"}},
		},
		{
			name: "no test file",
			want: []string{"no test file"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range c.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got := singleUseFailures(dir, c.exemptions)
			if len(c.want) == 0 {
				if len(got) != 0 {
					t.Errorf("failures = %q, want none", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("failures = %q, want one", got)
			}
			for _, part := range c.want {
				if !strings.Contains(got[0], part) {
					t.Errorf("failure = %q, want it to contain %q", got[0], part)
				}
			}
		})
	}
}

// singleUseFailures returns one message for each top-level function,
// variable or constant of a helpers file under root that one other test
// file of its package uses, and no helper uses, unless an exemption names
// it. export_test.go is no helpers file here: it gives the external package
// a name, which one file may need.
func singleUseFailures(root string, exemptions []exemption) []string {
	names, err := testFileNames(root)
	if err != nil {
		return []string{err.Error()}
	}
	type packageKey struct{ dir, name string }
	type definition struct{ file, name string }
	files := map[string]*ast.File{}
	defined := map[packageKey]map[string]string{}
	var failures []string
	fset := token.NewFileSet()
	for _, name := range names {
		file, err := parser.ParseFile(fset, filepath.Join(root, name), nil, 0)
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		files[name] = file
		key := packageKey{filepath.Dir(name), file.Name.Name}
		if defined[key] == nil {
			defined[key] = map[string]string{}
		}
		for _, top := range topLevelNames(file) {
			defined[key][top] = name
		}
	}
	users := map[definition][]string{}
	shared := map[definition]bool{}
	for _, name := range names {
		file := files[name]
		if file == nil {
			continue
		}
		key := packageKey{filepath.Dir(name), file.Name.Name}
		for _, ident := range file.Unresolved {
			owner, ok := defined[key][ident.Name]
			if !ok || owner == name || !isSharedHelpers(owner) {
				continue
			}
			used := definition{owner, ident.Name}
			if isSharedHelpers(name) {
				shared[used] = true
			}
			if !slices.Contains(users[used], name) {
				users[used] = append(users[used], name)
			}
		}
		if isSharedHelpers(name) {
			for _, top := range usedInFile(file) {
				shared[definition{name, top}] = true
			}
		}
	}
	for used, by := range users {
		if len(by) != 1 || shared[used] || slices.ContainsFunc(exemptions, func(e exemption) bool {
			return filepath.FromSlash(e.file) == used.file && e.name == used.name
		}) {
			continue
		}
		failures = append(failures, fmt.Sprintf("%s, defined in %s, is used by %s alone: %s; move it to %s",
			used.name, used.file, by[0], singleRule, by[0]))
	}
	slices.Sort(failures)
	return failures
}

// isSharedHelpers reports a helpers file: export_test.go left out.
func isSharedHelpers(name string) bool { return strings.HasPrefix(filepath.Base(name), "helpers_") }

// usedInFile returns the top-level names of a file that the file itself
// uses outside their own declaration.
func usedInFile(file *ast.File) []string {
	var used []string
	ast.Inspect(file, func(n ast.Node) bool {
		ident, ok := n.(*ast.Ident)
		if !ok || ident.Obj == nil || file.Scope.Lookup(ident.Name) != ident.Obj || !slices.Contains(topLevelNames(file), ident.Name) {
			return true
		}
		if declared(ident) {
			return true
		}
		if !slices.Contains(used, ident.Name) {
			used = append(used, ident.Name)
		}
		return true
	})
	return used
}

// declared reports the identifier that declares its object, not a use of
// it.
func declared(ident *ast.Ident) bool {
	switch decl := ident.Obj.Decl.(type) {
	case *ast.FuncDecl:
		return decl.Name == ident
	case *ast.ValueSpec:
		return slices.Contains(decl.Names, ident)
	}
	return false
}

// topLevelNames returns the functions, variables and constants a file
// declares at the top level, methods left out.
func topLevelNames(file *ast.File) []string {
	var names []string
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if decl.Recv == nil && decl.Name.Name != "init" {
				names = append(names, decl.Name.Name)
			}
		case *ast.GenDecl:
			if decl.Tok != token.VAR && decl.Tok != token.CONST {
				continue
			}
			for _, spec := range decl.Specs {
				for _, ident := range spec.(*ast.ValueSpec).Names {
					if ident.Name != "_" {
						names = append(names, ident.Name)
					}
				}
			}
		}
	}
	return names
}

func isHelpersFile(name string) bool {
	base := filepath.Base(name)
	return base == "export_test.go" || strings.HasPrefix(base, "helpers_")
}

// helpersFileFor names the helpers file a top-level name of a test file
// moves to: in-package or external, and the file's layer.
func helpersFileFor(name string, file *ast.File) string {
	helpers := "helpers"
	if pkg := file.Name.Name; !strings.HasSuffix(pkg, "_test") && pkg != "main" {
		helpers += "_internal"
	}
	for _, layer := range layers {
		if strings.HasSuffix(filepath.Base(name), "_"+layer.suffix) {
			helpers += "_" + layer.tag
		}
	}
	return helpers + "_test.go"
}

// feedRule is the convention of docs/TESTING.md that inlineFeedFailures
// holds the test files of internal/tui to.
const feedRule = "feed a command back to the model with a helper from internal/tui/helpers_test.go, " +
	"such as deliver or run, not with an inline m.Update(cmd()) or update(m, cmd()) (docs/TESTING.md#conventions)"

// tuiDir holds the only package feedRule is about.
const tuiDir = "internal/tui"

// feedExemptions are the functions that may feed a command inline. Give each
// its reason.
var feedExemptions = []exemption{
	{tuiDir + "/export_test.go", "Said", "it is in the package, where the helpers of the external test package are out of reach"},
}

func TestCommandsAreFedByAHelper(t *testing.T) {
	for _, failure := range inlineFeedFailures(repositoryRoot, feedExemptions) {
		t.Error(failure)
	}
}

func TestInlineFeedFailures(t *testing.T) {
	const inline = "package x_test\n\nfunc feeds(m model, cmd func() any) {\n\tm.Update(cmd())\n}\n"
	cases := []struct {
		name, file, content string
		exemptions          []exemption
		want                []string
	}{
		{
			name: "a command fed inline", file: tuiDir + "/a_test.go", content: inline,
			want: []string{"a_test.go:4", "feeds", feedRule},
		},
		{
			name: "an exempt function", file: tuiDir + "/a_test.go", content: inline,
			exemptions: []exemption{{tuiDir + "/a_test.go", "feeds", "a reason"}},
		},
		{name: "a helper", file: tuiDir + "/helpers_test.go", content: inline},
		{name: "no test file of the TUI", file: "a_test.go", content: inline, want: []string{tuiDir}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, c.file)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(c.content), 0o600); err != nil {
				t.Fatal(err)
			}
			got := inlineFeedFailures(dir, c.exemptions)
			if len(c.want) == 0 {
				if len(got) != 0 {
					t.Errorf("failures = %q, want none", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("failures = %q, want one", got)
			}
			for _, part := range c.want {
				if !strings.Contains(got[0], part) {
					t.Errorf("failure = %q, want it to contain %q", got[0], part)
				}
			}
		})
	}
}

func TestFeedsInline(t *testing.T) {
	cases := []struct {
		name, body string
		want       bool
	}{
		{"a command a call returned", "_, cmd := press(m)\nm.Update(cmd())", true},
		{"a command in a condition", "_, asks := press(m)\nif _, cmd := m.Update(asks()); cmd == nil { fail() }", true},
		{"a command run into the update helper", "_, cmd := press(m)\nm, _ = update(m, cmd())", true},
		{"a message in the update helper", "m, _ = update(m, tick{})", false},
		{"a command the test asks for itself", "m.Update(m.Survey()())", false},
		{"a message a function builds", "m.Update(spin())", false},
		{"a message", "m.Update(tick{})", false},
		{"an assertion between the run and the feed", "_, cmd := press(m)\nmsg := cmd()\ncheck()\nm.Update(msg)", false},
		{"a helper", "_, cmd := press(m)\ndeliver(m, cmd)", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			file, err := parser.ParseFile(token.NewFileSet(), "x_test.go", "package x_test\n\nfunc f() {\n"+c.body+"\n}\n", 0)
			if err != nil {
				t.Fatal(err)
			}
			got := false
			ast.Inspect(file, func(n ast.Node) bool {
				got = got || feedsInline(n)
				return true
			})
			if got != c.want {
				t.Errorf("feedsInline = %v, want %v", got, c.want)
			}
		})
	}
}

// inlineFeedFailures returns one message for each inline feed of a command
// in a test file of the TUI under root, unless the file is a helpers file or
// an exemption names the function around it.
func inlineFeedFailures(root string, exemptions []exemption) []string {
	names, err := testFileNames(filepath.Join(root, tuiDir))
	if err != nil {
		return []string{err.Error()}
	}
	var failures []string
	fset := token.NewFileSet()
	for _, name := range names {
		if isSharedHelpers(name) {
			continue
		}
		name = filepath.Join(tuiDir, name)
		file, err := parser.ParseFile(fset, filepath.Join(root, name), nil, 0)
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		for _, decl := range file.Decls {
			function, ok := decl.(*ast.FuncDecl)
			if !ok || slices.ContainsFunc(exemptions, func(e exemption) bool {
				return filepath.FromSlash(e.file) == name && e.name == function.Name.Name
			}) {
				continue
			}
			ast.Inspect(function, func(n ast.Node) bool {
				if feedsInline(n) {
					failures = append(failures, fmt.Sprintf("%s:%d, in %s: %s",
						name, fset.Position(n.Pos()).Line, function.Name.Name, feedRule))
				}
				return true
			})
		}
	}
	return failures
}

// feedsInline reports m.Update(cmd()) and update(m, cmd()) where cmd is a
// variable: neither expands a batch the command answers with. It leaves out
// m.Update(m.Survey()()), whose command no key press or Update returned, and
// a message fed from a variable, which a test can assert on first.
func feedsInline(n ast.Node) bool {
	call, ok := n.(*ast.CallExpr)
	if !ok || !takesMessage(call) {
		return false
	}
	ran, ok := call.Args[len(call.Args)-1].(*ast.CallExpr)
	if !ok || len(ran.Args) != 0 {
		return false
	}
	cmd, ok := ran.Fun.(*ast.Ident)
	return ok && cmd.Obj != nil && cmd.Obj.Kind == ast.Var
}

// takesMessage reports a call of a model's Update, or of the update helper of
// internal/tui: the message is the last argument of both.
func takesMessage(call *ast.CallExpr) bool {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		return fun.Sel.Name == "Update" && len(call.Args) == 1
	case *ast.Ident:
		return fun.Name == "update" && len(call.Args) == 2
	}
	return false
}
