package core

import (
	"slices"
	"strings"
)

// Facets is a filter read as one choice per tag key, the form the filter
// screen shows. A project has one value of a key or none, so the clauses
// of an expression that name one key select a set of that key's values,
// and whether a project without the key is in, or select all but such a
// set. A clause that names more than one key is kept as it is written.
//
// The clauses are the parts of the expression joined by its top-level and.
// A key's clauses are read by what they select, not by how they are
// written: kind!=poc and kind!=docs, not (kind=poc or kind=docs) and not
// kind=poc and not kind=docs are one choice.
type Facets struct {
	Keys  []KeyChoice // in the order the expression first names each key
	Other []string    // the clauses no choice of one key can show, each as an expression writes it
}

// KeyChoice is what a filter asks of one tag key: the projects whose value
// is one of Values, or with Not, the projects whose value is none of them.
// Unset is the projects without the key: with Not false they are chosen
// too, with Not true they are left out.
type KeyChoice struct {
	Key    string
	Not    bool
	Values []string
	Unset  bool
}

// Empty reports whether the choice asks nothing: no value and not the
// projects without the key.
func (c KeyChoice) Empty() bool { return len(c.Values) == 0 && !c.Unset }

// Has reports whether the choice names the value, or with unset, the
// projects without the key.
func (c KeyChoice) Has(value string, unset bool) bool {
	if unset {
		return c.Unset
	}
	return slices.Contains(c.Values, value)
}

// Toggle is the choice with the value, or with unset the projects without
// the key, taken in or out. It keeps Not, so a value taken out and in again
// is the choice it was.
func (c KeyChoice) Toggle(value string, unset bool) KeyChoice {
	c.Values = slices.Clone(c.Values)
	switch {
	case unset:
		c.Unset = !c.Unset
	case slices.Contains(c.Values, value):
		c.Values = slices.DeleteFunc(c.Values, func(v string) bool { return v == value })
	default:
		c.Values = append(c.Values, value)
	}
	return c
}

// String is the choice as an expression writes it: its values joined by
// or, in brackets where there are several, or with Not each value left out
// with !=.
func (c KeyChoice) String() string {
	key := QuoteFilterWord(c.Key)
	var terms []string
	if c.Not {
		if c.Unset {
			terms = append(terms, key)
		}
		for _, v := range c.Values {
			terms = append(terms, key+"!="+QuoteFilterWord(v))
		}
		return strings.Join(terms, " and ")
	}
	for _, v := range c.Values {
		terms = append(terms, key+"="+QuoteFilterWord(v))
	}
	if c.Unset {
		terms = append(terms, "not "+key)
	}
	if len(terms) == 1 {
		return terms[0]
	}
	return "(" + strings.Join(terms, " or ") + ")"
}

// ReadFacets is the filter as one choice per key. The empty filter has no
// choice.
func ReadFacets(f Filter) Facets {
	var clauses []filterNode
	var flat func(n filterNode)
	flat = func(n filterNode) {
		if and, ok := n.(filterAnd); ok {
			flat(and[0])
			flat(and[1])
			return
		}
		clauses = append(clauses, n)
	}
	if f.root != nil {
		flat(f.root)
	}
	var keys []string
	byKey := map[string][]filterNode{}
	var other []filterNode
	for _, c := range clauses {
		var named []string
		c.keys(&named)
		if len(named) != 1 {
			other = append(other, c)
			continue
		}
		if _, seen := byKey[named[0]]; !seen {
			keys = append(keys, named[0])
		}
		byKey[named[0]] = append(byKey[named[0]], c)
	}
	var out Facets
	for _, k := range keys {
		parts := byKey[k]
		node := parts[0]
		for _, p := range parts[1:] {
			node = filterAnd{node, p}
		}
		if c, ok := readChoice(k, node); ok {
			out.Keys = append(out.Keys, c)
			continue
		}
		other = append(other, parts...)
	}
	for _, n := range other {
		out.Other = append(out.Other, clauseText(n))
	}
	return out
}

// readChoice is what node, whose every comparison names key, selects, as a
// choice. A project without the key, one with each value node names, and
// one with a value it does not name are all a choice needs: every value
// node does not name is selected as that one is. A node that selects
// nothing or every project is no choice: it stays as written.
func readChoice(key string, node filterNode) (KeyChoice, bool) {
	var named []string
	collectValues(node, &named)
	unnamed := "\x00"
	for slices.Contains(named, unnamed) {
		unnamed += "\x00"
	}
	missing := node.holds(map[string]string{})
	other := node.holds(map[string]string{key: unnamed})
	c := KeyChoice{Key: key, Not: other}
	for _, v := range named {
		if node.holds(map[string]string{key: v}) != other {
			c.Values = append(c.Values, v)
		}
	}
	c.Unset = missing != other
	return c, !c.Empty()
}

// collectValues adds each value node compares its key with, once.
func collectValues(n filterNode, into *[]string) {
	switch n := n.(type) {
	case filterAnd:
		collectValues(n[0], into)
		collectValues(n[1], into)
	case filterOr:
		collectValues(n[0], into)
		collectValues(n[1], into)
	case filterNot:
		collectValues(n.inner, into)
	case filterEqual:
		if !slices.Contains(*into, n.value) {
			*into = append(*into, n.value)
		}
	}
}

// Choice is the choice of one key, and whether the facets hold one.
func (fs Facets) Choice(key string) (KeyChoice, bool) {
	i := slices.IndexFunc(fs.Keys, func(c KeyChoice) bool { return c.Key == key })
	if i < 0 {
		return KeyChoice{Key: key}, false
	}
	return fs.Keys[i], true
}

// With is the facets with the choice of its key replaced: in the place of
// the key's old choice, or after the last key. An empty choice asks
// nothing, so the expression leaves it out; it stays in its place, with
// its Not, until another choice of the key takes it.
func (fs Facets) With(c KeyChoice) Facets {
	out := Facets{Keys: slices.Clone(fs.Keys), Other: slices.Clone(fs.Other)}
	i := slices.IndexFunc(out.Keys, func(k KeyChoice) bool { return k.Key == c.Key })
	switch {
	case i >= 0:
		out.Keys[i] = c
	default:
		out.Keys = append(out.Keys, c)
	}
	return out
}

// String is the facets as an expression: each key's choice, then each
// other clause, joined by and. No choice and no clause is the empty
// expression.
func (fs Facets) String() string {
	var parts []string
	for _, c := range fs.Keys {
		if !c.Empty() {
			parts = append(parts, c.String())
		}
	}
	parts = append(parts, fs.Other...)
	return strings.Join(parts, " and ")
}

// Filter is the facets as a filter.
func (fs Facets) Filter() Filter {
	f, err := ParseFilter(fs.String())
	if err != nil {
		panic("core: facets write an expression that does not parse: " + err.Error())
	}
	return f
}

// Precedence of the operators, for clauseText: or binds loosest.
const (
	precOr = iota + 1
	precAnd
	precNot
	precWord
)

// clauseText is a clause as an expression writes it, in brackets where an
// and beside it would bind closer than its own operator.
func clauseText(n filterNode) string { return nodeText(n, precAnd) }

// nodeText is the node as an expression, in brackets when its operator
// binds looser than least.
func nodeText(n filterNode, least int) string {
	var text string
	prec := precWord
	switch n := n.(type) {
	case filterOr:
		text, prec = nodeText(n[0], precOr)+" or "+nodeText(n[1], precOr), precOr
	case filterAnd:
		text, prec = nodeText(n[0], precAnd)+" and "+nodeText(n[1], precAnd), precAnd
	case filterNot:
		text, prec = "not "+nodeText(n.inner, precNot), precNot
	case filterHas:
		text = QuoteFilterWord(n.key)
	case filterEqual:
		op := "="
		if n.negated {
			op = "!="
		}
		text = QuoteFilterWord(n.key) + op + QuoteFilterWord(n.value)
	}
	if prec < least {
		return "(" + text + ")"
	}
	return text
}
