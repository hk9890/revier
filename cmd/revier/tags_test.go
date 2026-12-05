package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/runlog"
	"github.com/hk9890/revier/pkg/revier"
)

// taggedApp is listApp with tm tagged type=work and language=go, and demo
// untagged.
func taggedApp(t *testing.T) *app {
	t.Helper()
	a := listApp(t)
	for i := range a.projects {
		if a.projects[i].Name == "tm" {
			a.projects[i].Tags = map[string]string{"type": "work", "language": "go"}
		}
	}
	return a
}

func TestListTagIsTheProjectsThatCarryEveryTag(t *testing.T) {
	a := taggedApp(t)
	for _, args := range [][]string{
		{"-t", "type=work"},
		{"--tag", "type=work", "-t", "language=go"},
	} {
		out := output(t, a, func() error { return cmdList(t.Context(), a, args) })
		if !strings.Contains(out, "\ntm ") || strings.Contains(out, "demo") {
			t.Errorf("list %v = %q, want tm alone", args, out)
		}
	}
	// The JSON carries the tags, so a script can select by them itself.
	out := output(t, a, func() error { return cmdList(t.Context(), a, []string{"--json", "-t", "type=work"}) })
	var views []revier.ProjectView
	if err := json.Unmarshal([]byte(out), &views); err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].Project.Tags["language"] != "go" {
		t.Errorf("list --json -t type=work = %+v, want tm with its tags", views)
	}
}

// A key that ends in "!" is quoted in the filter -t builds, so a=b is not
// read as a != b.
func TestListTagWithAKeyEndingInBangSelectsThatKey(t *testing.T) {
	a := listApp(t)
	for i := range a.projects {
		switch a.projects[i].Name {
		case "tm":
			a.projects[i].Tags = map[string]string{"a!": "b"}
		case "demo":
			a.projects[i].Tags = map[string]string{"a": "c"}
		}
	}
	out := output(t, a, func() error { return cmdList(t.Context(), a, []string{"-t", "a!=b"}) })
	if !strings.Contains(out, "\ntm ") || strings.Contains(out, "demo") {
		t.Errorf("list -t a!=b = %q, want tm alone", out)
	}
}

// The filter is named on stderr without the escapes its text holds.
func TestListFilterIsNamedWithoutEscapes(t *testing.T) {
	a := taggedApp(t)
	a.out = new(strings.Builder)
	stderr, err := stderrOf(t, func() error { return cmdList(t.Context(), a, []string{"--filter", "type=\"work\x1b[2J\""}) })
	if err == nil || strings.Contains(err.Error(), "\x1b") {
		t.Errorf("err = %v, want no project matched, without the escape", err)
	}
	if strings.Contains(stderr, "\x1b") || !strings.Contains(stderr, "revier: filter: ") {
		t.Errorf("stderr = %q, want the filter named without the escape", stderr)
	}
}

func TestListTagThatNoProjectCarriesFails(t *testing.T) {
	a := taggedApp(t)
	err := cmdList(t.Context(), a, []string{"-t", "type=work", "-t", "language=ts"})
	if err == nil || err.Error() != "no project matches the filter type=work and language=ts" {
		t.Errorf("err = %v, want no project matches the filter", err)
	}
}

func TestListTagRefusesNamesAndAMalformedTag(t *testing.T) {
	a := taggedApp(t)
	if err := cmdList(t.Context(), a, []string{"-t", "type=work", "tm"}); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
		t.Errorf("list -t with a name: err = %v, want a usage error", err)
	}
	if err := cmdList(t.Context(), a, []string{"-t", "work"}); err == nil || !strings.Contains(err.Error(), "key=value") {
		t.Errorf("list -t work: err = %v, want the tag's form", err)
	}
}

// A link's tags are its own file's: the host is not asked for them.
const taggedLinkTOML = `[remote]
host = "far"
[tags]
type = "work"
`

// revier tags reads the files alone: a project file and a link file, and
// the table and the JSON both say which projects carry each tag.
func TestTagsListsEveryTagWithItsProjects(t *testing.T) {
	configRoot(t, "", map[string]string{
		"shop.toml": fmt.Sprintf("path = %q\n[tags]\ntype = \"work\"\nlanguage = \"go\"\n", t.TempDir()),
		"blog.toml": fmt.Sprintf("path = %q\n[tags]\ntype = \"private\"\nlanguage = \"go\"\n", t.TempDir()),
		"far.toml":  taggedLinkTOML,
	})
	t.Setenv("REVIER_STATE_HOME", t.TempDir())

	var out strings.Builder
	if err := cmdTags(&out, nil); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"TAG", "language=go   2      blog shop", "type=private  1      blog", "type=work     2      far shop"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("revier tags does not print %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	if err := cmdTags(&out, []string{"--json"}); err != nil {
		t.Fatal(err)
	}
	var got tagCatalog
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Keys) != 2 || got.Keys[1].Key != "type" || len(got.Keys[1].Values) != 2 ||
		got.Keys[1].Values[1].Value != "work" || len(got.Keys[1].Values[1].Projects) != 2 {
		t.Errorf("revier tags --json = %+v", got)
	}
}

const tagDocText = `---
type:
  description: Who the work is for.
  values:
    work: For the employer.
    poc: A proof of concept.
---

Tag every new project with a type.
`

// taggedWithDoc is a configuration whose projects carry type=work and
// type=private, and whose tags.md is text. It returns the root.
func taggedWithDoc(t *testing.T, text string) string {
	t.Helper()
	root := configRoot(t, "", map[string]string{
		"shop.toml": fmt.Sprintf("path = %q\n[tags]\ntype = \"work\"\n", t.TempDir()),
		"blog.toml": fmt.Sprintf("path = %q\n[tags]\ntype = \"private\"\n", t.TempDir()),
	})
	t.Setenv("REVIER_STATE_HOME", t.TempDir())
	if err := os.WriteFile(config.TagDocFile(root), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// A value only tags.md names is listed with no project, and the body of
// tags.md is pointed at, not printed.
func TestTagsShowsTheDescriptionsOfTagsMd(t *testing.T) {
	root := taggedWithDoc(t, tagDocText)
	var out strings.Builder
	printed, err := stderrOf(t, func() error { return cmdTags(&out, nil) })
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"TAG COUNT PROJECTS DESCRIPTION",
		"type 2 - Who the work is for.",
		"type=poc 0 - A proof of concept.",
		"type=private 1 blog -",
		"type=work 1 shop For the employer.",
		"",
		config.TagDocFile(root) + " has notes on the tags: revier tags doc prints them",
	}
	if got := words(out.String()); !slices.Equal(got, want) {
		t.Errorf("revier tags =\n%s\nwant, blanks aside,\n%s", out.String(), strings.Join(want, "\n"))
	}
	if strings.Contains(printed, "tags.md") {
		t.Errorf("revier tags warned %q", printed)
	}
}

// words is each line of out with its blanks run together: what a table says,
// whatever its column widths.
func words(out string) []string {
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(line), " ")
	}
	return lines
}

func TestTagsJSONCarriesTheDocAndAnUnusedValue(t *testing.T) {
	root := taggedWithDoc(t, tagDocText)
	var out strings.Builder
	if err := cmdTags(&out, []string{"--json"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"projects": []`) || strings.Contains(out.String(), `"error"`) {
		t.Errorf("an unused value has no empty list of projects, or the JSON has an error:\n%s", out.String())
	}
	var got tagCatalog
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	want := tagCatalog{
		File: config.TagDocFile(root),
		Keys: []tagKeyJSON{{Key: "type", Description: "Who the work is for.", Values: []tagValueJSON{
			{Value: "poc", Description: "A proof of concept.", Projects: []revier.ProjectName{}},
			{Value: "private", Projects: []revier.ProjectName{"blog"}},
			{Value: "work", Description: "For the employer.", Projects: []revier.ProjectName{"shop"}},
		}}},
		Text: "Tag every new project with a type.\n",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("revier tags --json =\n%+v\nwant\n%+v", got, want)
	}
}

// A tags.md that does not parse costs its descriptions alone: the tags are
// listed, the error is a warning, and the command succeeds.
func TestTagsWithABrokenDocWarnsAndListsTheTags(t *testing.T) {
	taggedWithDoc(t, "---\ntype: [\n---\n")
	var out strings.Builder
	printed, err := stderrOf(t, func() error { return cmdTags(&out, nil) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(printed, "warning:") || !strings.Contains(printed, "tags.md") {
		t.Errorf("stderr = %q, want a warning naming tags.md", printed)
	}
	if !strings.Contains(out.String(), "type=work") {
		t.Errorf("revier tags with a broken doc:\n%s", out.String())
	}

	out.Reset()
	if _, err := stderrOf(t, func() error { return cmdTags(&out, []string{"--json"}) }); err != nil {
		t.Fatal(err)
	}
	var got tagCatalog
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Error, "tags.md") || len(got.Keys) != 1 {
		t.Errorf("revier tags --json with a broken doc = %+v", got)
	}
}

// withStdin makes text what the command reads on stdin.
func withStdin(t *testing.T, text string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	stdin := os.Stdin
	os.Stdin = f
	t.Cleanup(func() {
		os.Stdin = stdin
		_ = f.Close()
	})
}

func TestTagsDocPrintsTheFileAsItIs(t *testing.T) {
	taggedWithDoc(t, tagDocText)
	var out strings.Builder
	if err := cmdTags(&out, []string{"doc"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != tagDocText {
		t.Errorf("revier tags doc =\n%s", out.String())
	}
}

// A file that does not parse is printed all the same: it is the text the
// user has to mend.
func TestTagsDocPrintsABrokenFileAndWarns(t *testing.T) {
	broken := "---\ntype: [\n---\n"
	taggedWithDoc(t, broken)
	var out strings.Builder
	printed, err := stderrOf(t, func() error { return cmdTags(&out, []string{"doc"}) })
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != broken || !strings.Contains(printed, "warning:") {
		t.Errorf("revier tags doc = %q, stderr %q", out.String(), printed)
	}
}

func TestTagsDocWithNoFileSaysHowToMakeOne(t *testing.T) {
	configRoot(t, "", nil)
	var out strings.Builder
	printed, err := stderrOf(t, func() error { return cmdTags(&out, []string{"doc"}) })
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "" || !strings.Contains(printed, "revier tags doc --write") {
		t.Errorf("revier tags doc with no file = %q, stderr %q", out.String(), printed)
	}
}

// --write makes the file, and a second write keeps the first as the backup.
func TestTagsDocWriteReplacesTheFileAndKeepsTheOld(t *testing.T) {
	root := configRoot(t, "", nil)
	withStdin(t, tagDocText)
	var out strings.Builder
	if err := cmdTags(&out, []string{"doc", "--write"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "wrote "+config.TagDocFile(root)+"\n" {
		t.Errorf("revier tags doc --write = %q", out.String())
	}

	withStdin(t, "All tags are lower case.\n")
	out.Reset()
	if err := cmdTags(&out, []string{"doc", "--write"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "kept the previous one as "+config.TagDocBackup(root)) {
		t.Errorf("revier tags doc --write = %q, want where the old file is", out.String())
	}
	if data, _ := os.ReadFile(config.TagDocBackup(root)); string(data) != tagDocText {
		t.Errorf("tags.md.bak = %q", data)
	}
	if data, _ := os.ReadFile(config.TagDocFile(root)); string(data) != "All tags are lower case.\n" {
		t.Errorf("tags.md = %q", data)
	}
}

// A blank stdin, as from a command that printed nothing, does not empty
// tags.md, and the same text again does not put the file into the backup.
func TestTagsDocWriteRefusesABlankTextAndKeepsTheBackup(t *testing.T) {
	root := taggedWithDoc(t, tagDocText)
	withStdin(t, "\n")
	var out strings.Builder
	if err := cmdTags(&out, []string{"doc", "--write"}); err == nil || !strings.Contains(err.Error(), "blank") {
		t.Errorf("err = %v, want the blank text refused", err)
	}
	if data, _ := os.ReadFile(config.TagDocFile(root)); string(data) != tagDocText {
		t.Errorf("tags.md = %q, want it as it was", data)
	}

	next := "All tags are lower case.\n"
	for range 2 {
		withStdin(t, next)
		if err := cmdTags(&out, []string{"doc", "--write"}); err != nil {
			t.Fatal(err)
		}
	}
	if data, _ := os.ReadFile(config.TagDocBackup(root)); string(data) != tagDocText {
		t.Errorf("tags.md.bak = %q, want the file the change replaced", data)
	}
}

func TestTagsDocWriteRefusesATextThatDoesNotParse(t *testing.T) {
	root := taggedWithDoc(t, tagDocText)
	withStdin(t, "---\ntype: [\n---\n")
	var out strings.Builder
	if err := cmdTags(&out, []string{"doc", "--write"}); err == nil || !strings.Contains(err.Error(), "nothing is written") {
		t.Errorf("err = %v, want the text refused", err)
	}
	if data, _ := os.ReadFile(config.TagDocFile(root)); string(data) != tagDocText {
		t.Errorf("tags.md = %q, want it as it was", data)
	}
	if _, err := os.Stat(config.TagDocBackup(root)); err == nil {
		t.Error("a refused write left a backup")
	}
}

func TestTagsWithNoneSaysWhereToAddThem(t *testing.T) {
	configRoot(t, "", map[string]string{"shop.toml": fmt.Sprintf("path = %q\n", t.TempDir())})
	t.Setenv("REVIER_STATE_HOME", t.TempDir())
	var out strings.Builder
	if err := cmdTags(&out, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "revier tag key=value") {
		t.Errorf("revier tags with none = %q, want where to add them", out.String())
	}
}

// A project without the tag is not in the run at all: no line, not even a
// skipped one.
func TestEachTagRunsOnlyWhereEveryTagIs(t *testing.T) {
	tagScratch(t)
	appendFile(t, "alpha", "[tags]\ntype = \"work\"\n")

	var out strings.Builder
	if err := cmdEach(&out, []string{"-t", "type=work", "-n", "--", "true"}); err != nil {
		t.Fatalf("each -t: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "alpha") || strings.Contains(out.String(), "beta") {
		t.Errorf("each -t type=work -n = %q, want alpha alone", out.String())
	}
	if err := cmdEach(&out, []string{"-t", "type=private", "-n", "--", "true"}); err == nil {
		t.Error("each -t with no project tagged so: want an error")
	}
}

func TestARunWithTagsIsNamedAsAShellReadsItBack(t *testing.T) {
	r := runlog.Run{Argv: []string{"git", "pull"}, Tags: []string{"type=work", "note=a b"}, Filter: "test -d .git"}
	want := `-t type=work -t 'note=a b' --test 'test -d .git' -- git pull  (unfinished)`
	if got := runCommand(r); got != want {
		t.Errorf("runCommand = %s, want %s", got, want)
	}
}

func TestARunNamesItsTagFilterWithoutEscapes(t *testing.T) {
	r := runlog.Run{Argv: []string{"ls"}, TagFilter: "type=\"work\x1b[2J\""}
	if got := runCommand(r); strings.Contains(got, "\x1b") || !strings.Contains(got, "--filter ") {
		t.Errorf("runCommand = %q, want the tag filter without the escape", got)
	}
}
