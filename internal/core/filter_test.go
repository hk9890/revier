package core_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

func filterProjects() []core.Project {
	return []core.Project{
		tagged("shop", map[string]string{"type": "work", "lang": "go", "kind": "service"}),
		tagged("blog", map[string]string{"type": "private", "lang": "go"}),
		tagged("api", map[string]string{"type": "work", "lang": "rust", "kind": "poc"}),
		tagged("notes", map[string]string{"type": "work", "kind": "docs", "note": "a b (c)"}),
		tagged("bare", nil),
	}
}

func selected(t *testing.T, expr string) []revier.ProjectName {
	t.Helper()
	f, err := core.ParseFilter(expr)
	if err != nil {
		t.Fatalf("ParseFilter(%q): %v", expr, err)
	}
	var out []revier.ProjectName
	for _, p := range core.Filtered(filterProjects(), f) {
		out = append(out, p.Name)
	}
	return out
}

func TestFilterSelectsByItsExpression(t *testing.T) {
	for _, c := range []struct {
		expr string
		want []revier.ProjectName
	}{
		{"", []revier.ProjectName{"shop", "blog", "api", "notes", "bare"}},
		{"   ", []revier.ProjectName{"shop", "blog", "api", "notes", "bare"}},
		{"type=work", []revier.ProjectName{"shop", "api", "notes"}},
		{"type=Work", nil},
		{"type=wor", nil},
		{"kind", []revier.ProjectName{"shop", "api", "notes"}},
		{"not kind", []revier.ProjectName{"blog", "bare"}},
		{"kind!=poc", []revier.ProjectName{"shop", "blog", "notes", "bare"}},
		{"type=work and (lang=go or lang=rust) and not kind=poc", []revier.ProjectName{"shop"}},
		{"type=work and lang=go or lang=rust", []revier.ProjectName{"shop", "api"}},
		{"lang=rust or type=work and lang=go", []revier.ProjectName{"shop", "api"}},
		{"not type=work and lang", []revier.ProjectName{"blog"}},
		{"not not type=private", []revier.ProjectName{"blog"}},
		{`note="a b (c)"`, []revier.ProjectName{"notes"}},
		{`"type" = "work" and "kind"="docs"`, []revier.ProjectName{"notes"}},
		{"((type=private))", []revier.ProjectName{"blog"}},
	} {
		if got := selected(t, c.expr); !slices.Equal(got, c.want) {
			t.Errorf("%q selects %v, want %v", c.expr, got, c.want)
		}
	}
}

func TestAFilterThatDoesNotParseSaysWhere(t *testing.T) {
	for expr, pos := range map[string]int{
		"type=":                 5,
		"type=work and":         13,
		"(type=work":            10,
		"type=work)":            9,
		`note="open`:            5,
		"and type=work":         0,
		"type=work lang=go":     10,
		"type==work":            5,
		"type=work or or lang":  13,
		"type=work and (lang=)": 20,
	} {
		_, err := core.ParseFilter(expr)
		var fe *core.FilterError
		if !errors.As(err, &fe) {
			t.Errorf("ParseFilter(%q) = %v, want a FilterError", expr, err)
			continue
		}
		if fe.Pos != pos {
			t.Errorf("ParseFilter(%q) stops at %d (%v), want %d", expr, fe.Pos, err, pos)
		}
	}
}

// A word in quotes is read back as it was, whatever it holds, so any key and
// value a project file can carry can be named.
func TestQuotedWordsRoundTrip(t *testing.T) {
	for _, w := range []string{"work", "a b", `say "hi"`, `back\slash`, "and", "or", "not", "x(y)", "a!=b", "", "é ü", "x!y"} {
		tags := map[string]string{w: w}
		f, err := core.ParseFilter(core.QuoteFilterWord(w) + "=" + core.QuoteFilterWord(w))
		if err != nil {
			t.Errorf("%q: %v", w, err)
			continue
		}
		if !f.Holds(tags) {
			t.Errorf("%q: the quoted word does not select itself (%s)", w, f)
		}
	}
}

func TestTagsFilterIsEveryTagAtOnce(t *testing.T) {
	f := core.TagsFilter([]core.Tag{{Key: "type", Value: "work"}, {Key: "note", Value: "a b (c)"}})
	if want := `type=work and note="a b (c)"`; f.String() != want {
		t.Errorf("String() = %q, want %q", f, want)
	}
	if !f.Holds(map[string]string{"type": "work", "note": "a b (c)"}) || f.Holds(map[string]string{"type": "work"}) {
		t.Error("TagsFilter does not hold where every tag is, and only there")
	}
	if !core.TagsFilter(nil).Empty() {
		t.Error("TagsFilter of no tag is not empty")
	}
}

func TestFilterAndIsBothAndKeepsAnEmptyOneOut(t *testing.T) {
	a, _ := core.ParseFilter("type=work or lang=go")
	b, _ := core.ParseFilter("not kind")
	both := a.And(b)
	if want := "(type=work or lang=go) and (not kind)"; both.String() != want {
		t.Errorf("String() = %q, want %q", both, want)
	}
	if both.Holds(map[string]string{"type": "work", "kind": "x"}) || !both.Holds(map[string]string{"lang": "go"}) {
		t.Error("And does not hold where both do")
	}
	if got := a.And(core.Filter{}); got.String() != a.String() {
		t.Errorf("And(empty) = %q, want %q", got, a)
	}
	if got := (core.Filter{}).And(b); got.String() != b.String() {
		t.Errorf("empty.And = %q, want %q", got, b)
	}
}

func TestFilterKeysAreEachKeyOnceInOrder(t *testing.T) {
	f, _ := core.ParseFilter("type=work and (lang=go or lang=rust) and not kind and type!=x")
	if got, want := f.Keys(), []string{"type", "lang", "kind"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Keys() = %v, want %v", got, want)
	}
}
