package config_test

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
)

const tagDocText = `---
# what my tags mean
type:
  description: Who the work is for.
  values:
    work: For the employer.  # also in a private repo
    private: My own time.
lang:
  description: The main language.
owner:
---

# Tags

To find all employer work, select type=work.
`

func TestParseTagDocReadsTheFrontmatterAndTheBody(t *testing.T) {
	doc, err := config.ParseTagDoc([]byte(tagDocText))
	if err != nil {
		t.Fatal(err)
	}
	want := core.TagDoc{
		Keys: []core.TagKeyDoc{
			{Key: "type", Description: "Who the work is for.", Values: []core.TagValueDoc{
				{Value: "work", Description: "For the employer."},
				{Value: "private", Description: "My own time."},
			}},
			{Key: "lang", Description: "The main language."},
			{Key: "owner"},
		},
		Text: "# Tags\n\nTo find all employer work, select type=work.\n",
	}
	if !reflect.DeepEqual(doc, want) {
		t.Errorf("ParseTagDoc =\n%+v\nwant\n%+v", doc, want)
	}
}

func TestATagDocWithoutFrontmatterIsAllBody(t *testing.T) {
	for _, text := range []string{"", "# Tags\n\nno frontmatter\n", "--- not a fence\n"} {
		doc, err := config.ParseTagDoc([]byte(text))
		if err != nil || doc.Keys != nil || doc.Text != text {
			t.Errorf("ParseTagDoc(%q) = %+v, %v", text, doc, err)
		}
	}
	doc, err := config.ParseTagDoc([]byte("---\r\ntype:\r\n  description: d\r\n---\r\nbody\r\n"))
	if err != nil || len(doc.Keys) != 1 || doc.Keys[0].Description != "d" || doc.Text != "body\r\n" {
		t.Errorf("a CRLF file = %+v, %v", doc, err)
	}
}

func TestATagDocThatDoesNotParseSaysWhy(t *testing.T) {
	for text, want := range map[string]string{
		"---\ntype:\n  description: x\n":                               "not closed",
		"---\n- a\n- b\n---\n":                                         "one entry per tag key",
		"---\ntype:\n  descripton: x\n---\n":                           `"descripton" is not a field`,
		"---\ntype: just text\n---\n":                                  "description: and values:",
		"---\ntype:\n  values: [a, b]\n---\n":                          "values is a table",
		"---\ntype:\n  description: [a]\n---\n":                        "is text",
		"---\n\"a=b\":\n  description: x\n---\n":                       `holds "="`,
		"---\ntype:\n  description: x\ntype:\n  description: y\n---\n": "",
		"---\ntype: [\n---\n":                                          "frontmatter",
		"---\ntype:\n  description: x\n  description: y\n---\n":        `"description" is written twice`,
		"---\ntype:\n  values:\n    a: x\n  values:\n    b: y\n---\n":  `"values" is written twice`,
	} {
		_, err := config.ParseTagDoc([]byte(text))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseTagDoc(%q) = %v, want an error with %q", text, err, want)
		}
	}
}

func TestReadTagDocOfNoFileIsTheEmptyDoc(t *testing.T) {
	doc, data, err := config.ReadTagDoc(t.TempDir())
	if err != nil || data != nil || !reflect.DeepEqual(doc, core.TagDoc{}) {
		t.Errorf("ReadTagDoc = %+v, %q, %v", doc, data, err)
	}
}

func TestWriteTagDocRefusesATextThatDoesNotParseAndKeepsABackup(t *testing.T) {
	root := t.TempDir()
	if _, err := config.WriteTagDoc(root, []byte(tagDocText)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(config.TagDocBackup(root)); !os.IsNotExist(err) {
		t.Errorf("the first write left a backup: %v", err)
	}
	if _, err := config.WriteTagDoc(root, []byte("---\ntype: [\n")); err == nil {
		t.Fatal("a text that does not parse is written")
	}
	if got := read(t, config.TagDocFile(root)); got != tagDocText {
		t.Errorf("a refused write changed the file:\n%s", got)
	}
	next := "---\nkind:\n  description: What it is.\n---\n"
	if _, err := config.WriteTagDoc(root, []byte(next)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, config.TagDocFile(root)); got != next {
		t.Errorf("tags.md =\n%s\nwant\n%s", got, next)
	}
	if got := read(t, config.TagDocBackup(root)); got != tagDocText {
		t.Errorf("tags.md.bak =\n%s\nwant the file it replaced", got)
	}
}

// A blank text would empty tags.md, and a text equal to it would put the
// file itself into tags.md.bak: neither is written, and the backup keeps the
// file that the last real change replaced.
func TestWriteTagDocRefusesABlankTextAndKeepsTheBackupOfARealChange(t *testing.T) {
	root := t.TempDir()
	if _, err := config.WriteTagDoc(root, []byte(" \n\t\n")); err == nil {
		t.Error("a blank text is written")
	}
	if _, err := os.Stat(config.TagDocFile(root)); !os.IsNotExist(err) {
		t.Errorf("a refused blank text made tags.md: %v", err)
	}
	if err := os.WriteFile(config.TagDocFile(root), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if backedUp, err := config.WriteTagDoc(root, []byte(tagDocText)); err != nil || backedUp {
		t.Fatalf("replacing an empty tags.md = %v, %v; want no backup", backedUp, err)
	}
	if _, err := os.Stat(config.TagDocBackup(root)); !os.IsNotExist(err) {
		t.Errorf("an empty tags.md is kept as a backup: %v", err)
	}
	next := "---\nkind:\n  description: What it is.\n---\n"
	if backedUp, err := config.WriteTagDoc(root, []byte(next)); err != nil || !backedUp {
		t.Fatalf("a changed tags.md = %v, %v; want a backup", backedUp, err)
	}
	if backedUp, err := config.WriteTagDoc(root, []byte(next)); err != nil || backedUp {
		t.Fatalf("the same text again = %v, %v; want no backup", backedUp, err)
	}
	if _, err := config.WriteTagDoc(root, []byte("")); err == nil {
		t.Error("an empty text is written")
	}
	if got := read(t, config.TagDocFile(root)); got != next {
		t.Errorf("tags.md =\n%s\nwant\n%s", got, next)
	}
	if got := read(t, config.TagDocBackup(root)); got != tagDocText {
		t.Errorf("tags.md.bak =\n%s\nwant the file the change replaced", got)
	}
}

// Removing a description that is not there, or setting the one there is,
// changes nothing and writes nothing: no file is made, and a body without
// frontmatter gets none.
func TestDescribeTagThatChangesNothingWritesNothing(t *testing.T) {
	root := t.TempDir()
	if changed, err := config.DescribeTag(root, "type", nil, ""); err != nil || changed {
		t.Errorf("removing from no tags.md = %v, %v; want no change", changed, err)
	}
	if _, err := os.Stat(config.TagDocFile(root)); !os.IsNotExist(err) {
		t.Errorf("removing from no tags.md made one: %v", err)
	}

	body := "# Tags\n\nRules.\n"
	if err := os.WriteFile(config.TagDocFile(root), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, value := range []*string{nil, ptr("work")} {
		if changed, err := config.DescribeTag(root, "type", value, " "); err != nil || changed {
			t.Errorf("removing %v from a body = %v, %v; want no change", value, changed, err)
		}
	}
	if got := read(t, config.TagDocFile(root)); got != body {
		t.Errorf("tags.md =\n%s\nwant it unchanged", got)
	}

	if err := os.WriteFile(config.TagDocFile(root), []byte(tagDocText), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		key, text string
		value     *string
	}{
		{"type", "Who the work is for.", nil},
		{"type", "", ptr("oss")},
		{"lang", "", ptr("go")},
		{"owner", "", nil},
		{"none", "", nil},
		{"type", "For the employer.", ptr("work")},
	} {
		if changed, err := config.DescribeTag(root, step.key, step.value, step.text); err != nil || changed {
			t.Errorf("DescribeTag(%q, %v, %q) = %v, %v; want no change", step.key, step.value, step.text, changed, err)
		}
	}
	if got := read(t, config.TagDocFile(root)); got != tagDocText {
		t.Errorf("tags.md =\n%s\nwant it unchanged", got)
	}
	if changed, err := config.DescribeTag(root, "lang", nil, ""); err != nil || !changed {
		t.Errorf("removing a description = %v, %v; want a change", changed, err)
	}
}

func ptr(s string) *string { return &s }

func TestDescribeTagChangesOneDescriptionAndKeepsTheRest(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(config.TagDocFile(root), []byte(tagDocText), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := config.DescribeTag(root, "type", ptr("oss"), "A third party's project."); err != nil {
		t.Fatal(err)
	}
	if _, err := config.DescribeTag(root, "lang", nil, "The language most of the code is in."); err != nil {
		t.Fatal(err)
	}
	if _, err := config.DescribeTag(root, "owner", nil, "Who owns the repository."); err != nil {
		t.Fatal(err)
	}
	if _, err := config.DescribeTag(root, "kind", ptr("cli"), "A command-line tool."); err != nil {
		t.Fatal(err)
	}
	want := `---
# what my tags mean
type:
  description: Who the work is for.
  values:
    work: For the employer. # also in a private repo
    private: My own time.
    oss: A third party's project.
lang:
  description: The language most of the code is in.
owner:
  description: Who owns the repository.
kind:
  values:
    cli: A command-line tool.
---

# Tags

To find all employer work, select type=work.
`
	if got := read(t, config.TagDocFile(root)); got != want {
		t.Errorf("tags.md =\n%s\nwant\n%s", got, want)
	}
}

func TestDescribeTagWithNoTextRemovesItAndAnEmptyKey(t *testing.T) {
	root := t.TempDir()
	text := "---\ntype:\n  description: Who.\n  values:\n    work: W.\nkind:\n  description: What.\n---\nbody\n"
	if err := os.WriteFile(config.TagDocFile(root), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		key   string
		value *string
	}{{"type", ptr("work")}, {"kind", nil}, {"lang", nil}, {"type", ptr("none")}} {
		if _, err := config.DescribeTag(root, step.key, step.value, ""); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := read(t, config.TagDocFile(root)), "---\ntype:\n  description: Who.\n---\nbody\n"; got != want {
		t.Errorf("tags.md =\n%s\nwant\n%s", got, want)
	}
}

func TestDescribeTagMakesTheFileAndKeepsABodyWithoutFrontmatter(t *testing.T) {
	root := t.TempDir()
	if _, err := config.DescribeTag(root, "type", nil, "Who the work is for."); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, config.TagDocFile(root)), "---\ntype:\n  description: Who the work is for.\n---\n"; got != want {
		t.Errorf("a new tags.md =\n%s\nwant\n%s", got, want)
	}

	other := t.TempDir()
	if err := os.WriteFile(config.TagDocFile(other), []byte("# Tags\n\nRules.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := config.DescribeTag(other, "type", ptr("work"), "For: the employer"); err != nil {
		t.Fatal(err)
	}
	got := read(t, config.TagDocFile(other))
	if want := "---\ntype:\n  values:\n    work: 'For: the employer'\n---\n\n# Tags\n\nRules.\n"; got != want {
		t.Errorf("tags.md =\n%s\nwant\n%s", got, want)
	}
	doc, err := config.ParseTagDoc([]byte(got))
	if err != nil || doc.Keys[0].Value("work") != "For: the employer" {
		t.Errorf("the written doc reads back as %+v, %v", doc, err)
	}
}

func TestDescribeTagRefusesAFileThatDoesNotParseAndABadKey(t *testing.T) {
	root := t.TempDir()
	broken := "---\ntype: [\n---\n"
	if err := os.WriteFile(config.TagDocFile(root), []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := config.DescribeTag(root, "type", nil, "x"); err == nil {
		t.Error("a description is written into a file that does not parse")
	}
	if got := read(t, config.TagDocFile(root)); got != broken {
		t.Errorf("the file changed:\n%s", got)
	}
	for _, key := range []string{"", "a=b"} {
		if _, err := config.DescribeTag(t.TempDir(), key, nil, "x"); err == nil {
			t.Errorf("key %q is described", key)
		}
	}
}

func TestDefaultFilterIsParsedAndABadOneIsAProblem(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(config.File(root), []byte("[filter]\ndefault = \"type=work and not kind=poc\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	f := cfg.DefaultFilter()
	if f.String() != "type=work and not kind=poc" || !f.Holds(map[string]string{"type": "work"}) || len(cfg.Problems) != 0 {
		t.Errorf("DefaultFilter = %q, problems %v", f, cfg.Problems)
	}

	if err := config.Set(root, "filter", "default", "type=work and ("); err == nil {
		t.Error("Set wrote a filter that does not parse")
	}
	if err := os.WriteFile(config.File(root), []byte("[filter]\ndefault = \"type=\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.DefaultFilter().Empty() || len(cfg.Problems) != 1 || !strings.HasPrefix(cfg.Problems[0].Error(), "filter.default: at 6: expected a value") {
		t.Errorf("a bad default = %q, problems %v", cfg.DefaultFilter(), cfg.Problems)
	}
}
