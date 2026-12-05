package core_test

import (
	"reflect"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// The catalog holds every key and value either side names: a described key
// no project carries is listed with no projects, and a carried value no one
// described has no description.
func TestTagCatalogJoinsTheDocAndTheTagsInUse(t *testing.T) {
	projects := []core.Project{
		tagged("shop", map[string]string{"type": "work", "lang": "go"}),
		tagged("blog", map[string]string{"type": "private"}),
	}
	doc := core.TagDoc{Keys: []core.TagKeyDoc{
		{Key: "type", Description: "Who the work is for.", Values: []core.TagValueDoc{
			{Value: "work", Description: "For the employer."},
			{Value: "oss", Description: "A third party's project."},
		}},
		{Key: "kind", Description: "What the project is."},
	}}
	got := core.TagCatalog(projects, doc)
	want := []core.TagKeyInfo{
		{Key: "kind", Description: "What the project is."},
		{Key: "lang", Values: []core.TagValueInfo{{Value: "go", Projects: []revier.ProjectName{"shop"}}}},
		{Key: "type", Description: "Who the work is for.", Values: []core.TagValueInfo{
			{Value: "oss", Description: "A third party's project."},
			{Value: "private", Projects: []revier.ProjectName{"blog"}},
			{Value: "work", Description: "For the employer.", Projects: []revier.ProjectName{"shop"}},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("TagCatalog =\n%+v\nwant\n%+v", got, want)
	}
}

func TestTagDocFindsAKeyAndAValue(t *testing.T) {
	doc := core.TagDoc{Keys: []core.TagKeyDoc{{Key: "type", Values: []core.TagValueDoc{{Value: "work", Description: "w"}}}}}
	k, ok := doc.Key("type")
	if !ok || k.Value("work") != "w" || k.Value("oss") != "" {
		t.Errorf("Key(type) = %+v, %v", k, ok)
	}
	if _, ok := doc.Key("lang"); ok {
		t.Error("Key(lang) is found in a doc without it")
	}
}
