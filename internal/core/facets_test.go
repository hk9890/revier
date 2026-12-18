package core_test

import (
	"slices"
	"testing"

	"github.com/hk9890/revier/internal/core"
)

// tagWorlds is every project two keys and their values can make: lang go,
// rust, java or none, and kind cli, poc or none.
func tagWorlds() []map[string]string {
	var out []map[string]string
	for _, lang := range []string{"go", "rust", "java", ""} {
		for _, kind := range []string{"cli", "poc", ""} {
			tags := map[string]string{}
			if lang != "" {
				tags["lang"] = lang
			}
			if kind != "" {
				tags["kind"] = kind
			}
			out = append(out, tags)
		}
	}
	return out
}

func parsed(t *testing.T, expr string) core.Filter {
	t.Helper()
	f, err := core.ParseFilter(expr)
	if err != nil {
		t.Fatalf("ParseFilter(%q): %v", expr, err)
	}
	return f
}

// The facets of an expression select the projects the expression selects,
// however it is written.
func TestFacetsSelectWhatTheExpressionSelects(t *testing.T) {
	for _, expr := range []string{
		"",
		"lang=go",
		"lang=go or lang=rust",
		"not lang",
		"lang",
		"lang!=go and lang!=rust",
		"not (lang=go or lang=rust)",
		"lang and lang!=java",
		"lang=go or not lang",
		"lang=go and lang=rust",
		"lang=go or lang!=go",
		"lang=go or kind=cli",
		"(lang=go or lang=rust) and not kind=poc and kind",
		"lang=go and (kind=cli or lang=rust)",
		"not not lang=go",
		"lang=go or kind=cli and lang=rust",
	} {
		f := parsed(t, expr)
		facets := core.ReadFacets(f)
		back := facets.Filter()
		for _, tags := range tagWorlds() {
			if f.Holds(tags) != back.Holds(tags) {
				t.Errorf("%q read as %q: they differ on %v", expr, facets.String(), tags)
			}
		}
		if again := core.ReadFacets(back).String(); again != facets.String() {
			t.Errorf("%q: facets %q read back as %q", expr, facets.String(), again)
		}
	}
}

// Each key's clauses are read by what they select, into one choice: the
// values it is, or the values it is not, and the projects without the key.
func TestFacetsReadOneChoicePerKey(t *testing.T) {
	for expr, want := range map[string]core.Facets{
		"type=work and (lang=go or lang=java) and not retired": {Keys: []core.KeyChoice{
			{Key: "type", Values: []string{"work"}},
			{Key: "lang", Values: []string{"go", "java"}},
			{Key: "retired", Unset: true},
		}},
		"not (kind=poc or kind=docs)":    {Keys: []core.KeyChoice{{Key: "kind", Not: true, Values: []string{"poc", "docs"}}}},
		"kind!=poc and not kind=docs":    {Keys: []core.KeyChoice{{Key: "kind", Not: true, Values: []string{"poc", "docs"}}}},
		"lang and lang!=java":            {Keys: []core.KeyChoice{{Key: "lang", Not: true, Values: []string{"java"}, Unset: true}}},
		"lang=go or not lang":            {Keys: []core.KeyChoice{{Key: "lang", Values: []string{"go"}, Unset: true}}},
		"lang=go or kind=cli":            {Other: []string{"(lang=go or kind=cli)"}},
		"lang=go and lang=rust":          {Other: []string{"lang=go", "lang=rust"}},
		"type=work and (a=b or c) and x": {Keys: []core.KeyChoice{{Key: "type", Values: []string{"work"}}, {Key: "x", Not: true, Unset: true}}, Other: []string{"(a=b or c)"}},
	} {
		got := core.ReadFacets(parsed(t, expr))
		if got.String() != want.String() || len(got.Keys) != len(want.Keys) || !slices.Equal(got.Other, want.Other) {
			t.Errorf("%q read as %+v, want %+v", expr, got, want)
		}
	}
}

// A choice is written as the language reads it: values of one key joined
// by or in brackets, values left out by !=, and the projects without the
// key with not or the key alone.
func TestAKeyChoiceWritesItsExpression(t *testing.T) {
	for want, c := range map[string]core.KeyChoice{
		"lang=go":                  {Key: "lang", Values: []string{"go"}},
		"(lang=go or lang=java)":   {Key: "lang", Values: []string{"go", "java"}},
		"(lang=go or not lang)":    {Key: "lang", Values: []string{"go"}, Unset: true},
		"not retired":              {Key: "retired", Unset: true},
		"kind!=poc and kind!=docs": {Key: "kind", Not: true, Values: []string{"poc", "docs"}},
		"lang and lang!=java":      {Key: "lang", Not: true, Values: []string{"java"}, Unset: true},
		"owner!=\"a b\"":           {Key: "owner", Not: true, Values: []string{"a b"}},
		"\"and\"=x":                {Key: "and", Values: []string{"x"}},
	} {
		if got := c.String(); got != want {
			t.Errorf("%+v = %q, want %q", c, got, want)
		}
	}
}

// A toggle takes a value in or out, and keeps the choice's "is not".
func TestAToggleTakesAValueInOrOut(t *testing.T) {
	c := core.KeyChoice{Key: "kind", Not: true, Values: []string{"poc"}}
	c = c.Toggle("docs", false)
	if c.String() != "kind!=poc and kind!=docs" {
		t.Fatalf("after docs: %q, want both left out", c.String())
	}
	c = c.Toggle("poc", false).Toggle("docs", false)
	if !c.Empty() || !c.Not {
		t.Fatalf("after both out: %+v, want an empty choice that still asks is not", c)
	}
	if got := c.Toggle("poc", false).String(); got != "kind!=poc" {
		t.Errorf("poc in again = %q, want kind!=poc", got)
	}
}

// With replaces a key's choice in its place, adds a new key at the end, and
// takes a key whose choice is empty out.
func TestWithReplacesOneKey(t *testing.T) {
	fs := core.ReadFacets(parsed(t, "type=work and lang=go and (a or b)"))
	fs = fs.With(core.KeyChoice{Key: "type", Values: []string{"oss"}})
	fs = fs.With(core.KeyChoice{Key: "kind", Values: []string{"cli"}})
	if got := fs.String(); got != "type=oss and lang=go and kind=cli and (a or b)" {
		t.Errorf("facets = %q", got)
	}
	if got := fs.With(core.KeyChoice{Key: "lang"}).String(); got != "type=oss and kind=cli and (a or b)" {
		t.Errorf("after lang emptied: %q", got)
	}
}
