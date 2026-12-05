package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
)

func projectFileText(t *testing.T, name string) string {
	t.Helper()
	root, err := config.Root()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(config.ProjectsDir(root), name+".toml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func tagRun(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out strings.Builder
	err := cmdTag(&out, args)
	return out.String(), err
}

// With no -p, the tags go to the project of the directory the command runs
// in, and the line it prints is that project's tags after the write.
func TestTagWritesTheProjectOfThisDirectory(t *testing.T) {
	t.Chdir(tagScratch(t))
	out, err := tagRun(t, "type=private", "language=go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "alpha  language=go type=private") {
		t.Errorf("revier tag = %q, want alpha's tags", out)
	}
	if text := projectFileText(t, "alpha"); !strings.Contains(text, "[tags]\ntype = \"private\"\nlanguage = \"go\"\n") {
		t.Errorf("alpha.toml =\n%s", text)
	}
	if text := projectFileText(t, "beta"); strings.Contains(text, "[tags]") {
		t.Errorf("beta.toml got tags:\n%s", text)
	}

	out, err = tagRun(t, "--remove", "language")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "alpha  type=private") || strings.Contains(projectFileText(t, "alpha"), "language") {
		t.Errorf("revier tag --remove language = %q, file\n%s", out, projectFileText(t, "alpha"))
	}

	// With nothing to write it prints the tags.
	if out, err = tagRun(t); err != nil || !strings.Contains(out, "alpha  type=private") {
		t.Errorf("revier tag = %q, %v", out, err)
	}
}

// A directory in no project is an error: the tag never goes to some other
// project.
func TestTagInADirectoryOfNoProjectFails(t *testing.T) {
	tagScratch(t)
	t.Chdir(t.TempDir())
	if _, err := tagRun(t, "type=work"); err == nil {
		t.Error("revier tag outside every project: want an error")
	}
}

func TestTagPNamesTheProject(t *testing.T) {
	t.Chdir(tagScratch(t))
	if _, err := tagRun(t, "-p", "beta", "type=work"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(projectFileText(t, "beta"), "type = \"work\"") || strings.Contains(projectFileText(t, "alpha"), "[tags]") {
		t.Errorf("revier tag -p beta wrote the wrong file")
	}
}

// -t and --match select every project to write; -p goes with neither.
func TestTagSelectorWritesEverySelectedProject(t *testing.T) {
	t.Chdir(tagScratch(t))
	for _, args := range [][]string{{"-p", "alpha", "type=work"}, {"-p", "beta", "type=work"}} {
		if _, err := tagRun(t, args...); err != nil {
			t.Fatal(err)
		}
	}
	out, err := tagRun(t, "-t", "type=work", "stage=prod")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "alpha  stage=prod type=work") || !strings.Contains(out, "beta   stage=prod type=work") {
		t.Errorf("revier tag -t type=work stage=prod = %q", out)
	}
	if out, err = tagRun(t, "--match", "bet", "--remove", "stage"); err != nil || !strings.Contains(out, "beta  type=work") || strings.Contains(out, "alpha") {
		t.Errorf("revier tag --match bet --remove stage = %q, %v", out, err)
	}
	if _, err := tagRun(t, "-p", "alpha", "-t", "type=work"); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
		t.Errorf("revier tag -p with -t: err = %v, want a usage error", err)
	}
}

func TestTagRefusesAMalformedOrContradictoryTag(t *testing.T) {
	t.Chdir(tagScratch(t))
	// An empty --match is a script's empty variable: read as no --match, it
	// would tag the project of this directory.
	for _, args := range [][]string{{"type"}, {"a b=c"}, {"type=work", "--remove", "type"}, {"--remove", ""}, {"--match", "", "type=work"}, {"type=work", "type=private"}, {"--remove", "type=work"}} {
		if _, err := tagRun(t, args...); err == nil {
			t.Errorf("revier tag %q: want an error", args)
		}
	}
	if strings.Contains(projectFileText(t, "alpha"), "[tags]") {
		t.Error("a refused tag command wrote the file")
	}
}

// --describe writes tags.md, and needs no project: it describes a tag, not a
// project's.
func TestTagDescribeWritesAKeyAndAValue(t *testing.T) {
	tagScratch(t)
	t.Chdir(t.TempDir())
	out, err := tagRun(t, "--describe", "type", "Who the work is for.")
	if err != nil || out != "type: Who the work is for.\n" {
		t.Fatalf("revier tag --describe type = %q, %v", out, err)
	}
	out, err = tagRun(t, "--describe", "type=work", "For the employer.")
	if err != nil || out != "type=work: For the employer.\n" {
		t.Fatalf("revier tag --describe type=work = %q, %v", out, err)
	}
	doc := tagDocOf(t)
	key, ok := doc.Key("type")
	if !ok || key.Description != "Who the work is for." || key.Value("work") != "For the employer." {
		t.Errorf("tags.md = %+v", doc)
	}

	out, err = tagRun(t, "--describe", "type=work", "")
	if err != nil || out != "type=work: description removed\n" {
		t.Fatalf("revier tag --describe type=work \"\" = %q, %v", out, err)
	}
	if key, _ := tagDocOf(t).Key("type"); key.Value("work") != "" || key.Description != "Who the work is for." {
		t.Errorf("after the removal tags.md = %+v", key)
	}

	out, err = tagRun(t, "--describe", "type=work", "")
	if err != nil || out != "type=work: there was no description\n" {
		t.Fatalf("revier tag --describe type=work \"\" again = %q, %v", out, err)
	}
}

// tagDocOf is tags.md of the configuration root the test set.
func tagDocOf(t *testing.T) core.TagDoc {
	t.Helper()
	root, err := config.Root()
	if err != nil {
		t.Fatal(err)
	}
	doc, _, err := config.ReadTagDoc(root)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestTagDescribeRefusesEveryOtherArgument(t *testing.T) {
	t.Chdir(tagScratch(t))
	for _, args := range [][]string{
		{"--describe", "type"},
		{"--describe", "type", "a", "b"},
		{"--describe", "type", "-p", "alpha", "text"},
		{"--describe", "type", "-t", "type=work", "text"},
		{"--describe", "type", "--match", "alp", "text"},
		{"--describe", "type", "--remove", "lang", "text"},
	} {
		if _, err := tagRun(t, args...); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
			t.Errorf("revier tag %q: err = %v, want a usage error", args, err)
		}
	}
	if _, err := tagRun(t, "--describe", "", "text"); err == nil {
		t.Error("revier tag --describe \"\": want an error")
	}
	root, err := config.Root()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(config.TagDocFile(root)); err == nil {
		t.Error("a refused --describe wrote tags.md")
	}
}
