package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Filter is a tag expression that selects projects: comparisons of one tag,
// joined by and, or and not, and grouped by brackets.
//
//	type=work and (lang=go or lang=rust) and not kind=poc
//
// key=value holds where the project's tag has that value, whole and in the
// same case. key!=value holds where it does not, a project without the key
// included. A key alone holds where the project has it, with any value. not
// binds closest, then and, then or. A word that holds a space, a bracket, an
// "=", a "!", a quote or is one of and, or and not is written in double
// quotes, in which \" and \\ stand for themselves.
//
// The zero Filter is empty and holds for every project.
type Filter struct {
	text string
	root filterNode
}

// FilterError is an expression that does not parse, and where it stops: Pos
// is the byte in the expression without its leading blanks, Column the
// character in the expression as given, counted from 1.
type FilterError struct {
	Pos    int
	Column int
	Msg    string
}

func (e *FilterError) Error() string { return fmt.Sprintf("filter: at %d: %s", e.Column, e.Msg) }

// ParseFilter reads an expression. Only blanks is the empty Filter.
func ParseFilter(given string) (Filter, error) {
	text := strings.TrimSpace(given)
	if text == "" {
		return Filter{}, nil
	}
	root, err := parseFilter(text)
	if err != nil {
		var fe *FilterError
		if errors.As(err, &fe) {
			lead := len(given) - len(strings.TrimLeftFunc(given, unicode.IsSpace))
			fe.Column = utf8.RuneCountInString(given[:lead+fe.Pos]) + 1
		}
		return Filter{}, err
	}
	return Filter{text: text, root: root}, nil
}

func parseFilter(text string) (filterNode, error) {
	toks, err := lexFilter(text)
	if err != nil {
		return nil, err
	}
	p := filterParser{toks: toks}
	root, err := p.or()
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tokEnd {
		return nil, &FilterError{Pos: t.pos, Msg: "expected and, or or the end, found " + t.show()}
	}
	return root, nil
}

// TagsFilter is the expression every one of tags holds in, the one a -t
// selector given once per tag asks for.
func TagsFilter(tags []Tag) Filter {
	words := make([]string, len(tags))
	for i, t := range tags {
		words[i] = QuoteFilterWord(t.Key) + "=" + QuoteFilterWord(t.Value)
	}
	f, err := ParseFilter(strings.Join(words, " and "))
	if err != nil {
		panic("core: a quoted tag does not parse: " + err.Error())
	}
	return f
}

// And is f and g both: the expression each one holds in, joined by and.
func (f Filter) And(g Filter) Filter {
	switch {
	case f.Empty():
		return g
	case g.Empty():
		return f
	}
	return Filter{text: "(" + f.text + ") and (" + g.text + ")", root: filterAnd{f.root, g.root}}
}

// Empty reports whether the filter holds for every project because it asks
// nothing.
func (f Filter) Empty() bool { return f.root == nil }

// String is the expression as it was written, without the blanks around it.
func (f Filter) String() string { return f.text }

// Holds reports whether a project with these tags is one the filter selects.
func (f Filter) Holds(tags map[string]string) bool {
	return f.root == nil || f.root.holds(tags)
}

// Keys is every tag key the expression names, each once, in the order of the
// first mention.
func (f Filter) Keys() []string {
	var keys []string
	if f.root != nil {
		f.root.keys(&keys)
	}
	return keys
}

// Filtered is the projects the filter selects, in the order given.
func Filtered(projects []Project, f Filter) []Project {
	if f.Empty() {
		return projects
	}
	return slices.DeleteFunc(slices.Clone(projects), func(p Project) bool { return !f.Holds(p.Tags) })
}

// QuoteFilterWord is a key or a value as an expression must write it: as it
// is where it lexes as one plain word, else in double quotes.
func QuoteFilterWord(s string) string {
	if plainFilterWord(s) {
		return s
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + r.Replace(s) + `"`
}

func plainFilterWord(s string) bool {
	if s == "" || filterKeyword(s) != "" {
		return false
	}
	return !strings.ContainsRune(s, '!') && !strings.ContainsFunc(s, func(r rune) bool { return !wordRune(r) })
}

type filterNode interface {
	holds(tags map[string]string) bool
	keys(into *[]string)
}

type (
	filterAnd   [2]filterNode
	filterOr    [2]filterNode
	filterNot   struct{ inner filterNode }
	filterHas   struct{ key string }
	filterEqual struct {
		key, value string
		negated    bool
	}
)

func (n filterAnd) holds(t map[string]string) bool { return n[0].holds(t) && n[1].holds(t) }
func (n filterOr) holds(t map[string]string) bool  { return n[0].holds(t) || n[1].holds(t) }
func (n filterNot) holds(t map[string]string) bool { return !n.inner.holds(t) }
func (n filterHas) holds(t map[string]string) bool {
	_, ok := t[n.key]
	return ok
}

func (n filterEqual) holds(t map[string]string) bool {
	v, ok := t[n.key]
	return (ok && v == n.value) != n.negated
}

func (n filterAnd) keys(into *[]string) { n[0].keys(into); n[1].keys(into) }
func (n filterOr) keys(into *[]string)  { n[0].keys(into); n[1].keys(into) }
func (n filterNot) keys(into *[]string) { n.inner.keys(into) }
func (n filterHas) keys(into *[]string) { addKey(into, n.key) }

func (n filterEqual) keys(into *[]string) { addKey(into, n.key) }

func addKey(into *[]string, key string) {
	if !slices.Contains(*into, key) {
		*into = append(*into, key)
	}
}

type tokKind int

const (
	tokEnd tokKind = iota
	tokWord
	tokOpen
	tokClose
	tokEqual
	tokNotEqual
	tokAnd
	tokOr
	tokNot
)

type filterToken struct {
	kind tokKind
	text string // a word's text, its quotes and escapes resolved
	pos  int
}

func (t filterToken) show() string {
	switch t.kind {
	case tokEnd:
		return "the end"
	case tokWord:
		return fmt.Sprintf("%q", t.text)
	case tokOpen:
		return `"("`
	case tokClose:
		return `")"`
	case tokEqual:
		return `"="`
	case tokNotEqual:
		return `"!="`
	}
	return t.text
}

// filterKeyword is the operator a bare word is, or "" for none.
func filterKeyword(word string) string {
	switch word {
	case "and", "or", "not":
		return word
	}
	return ""
}

// wordRune reports whether r can be part of a bare word.
func wordRune(r rune) bool {
	return !unicode.IsSpace(r) && !strings.ContainsRune(`()="`, r)
}

func lexFilter(text string) ([]filterToken, error) {
	var toks []filterToken
	i := 0
	for i < len(text) {
		r, size := utf8.DecodeRuneInString(text[i:])
		switch {
		case unicode.IsSpace(r):
			i += size
		case r == '(':
			toks = append(toks, filterToken{kind: tokOpen, pos: i})
			i++
		case r == ')':
			toks = append(toks, filterToken{kind: tokClose, pos: i})
			i++
		case r == '=':
			toks = append(toks, filterToken{kind: tokEqual, pos: i})
			i++
		case strings.HasPrefix(text[i:], "!="):
			toks = append(toks, filterToken{kind: tokNotEqual, pos: i})
			i += 2
		case r == '"':
			word, next, err := quotedWord(text, i)
			if err != nil {
				return nil, err
			}
			toks = append(toks, filterToken{kind: tokWord, text: word, pos: i})
			i = next
		default:
			start := i
			for i < len(text) {
				r, size := utf8.DecodeRuneInString(text[i:])
				if !wordRune(r) || strings.HasPrefix(text[i:], "!=") {
					break
				}
				i += size
			}
			word := text[start:i]
			kind := tokWord
			switch filterKeyword(word) {
			case "and":
				kind = tokAnd
			case "or":
				kind = tokOr
			case "not":
				kind = tokNot
			}
			toks = append(toks, filterToken{kind: kind, text: word, pos: start})
		}
	}
	return append(toks, filterToken{kind: tokEnd, pos: len(text)}), nil
}

// quotedWord is the word in double quotes at text[start], and the byte after
// its closing quote.
func quotedWord(text string, start int) (string, int, error) {
	var b strings.Builder
	for i := start + 1; i < len(text); i++ {
		switch text[i] {
		case '"':
			return b.String(), i + 1, nil
		case '\\':
			if i+1 < len(text) && (text[i+1] == '"' || text[i+1] == '\\') {
				i++
			}
		}
		b.WriteByte(text[i])
	}
	return "", 0, &FilterError{Pos: start, Msg: "a quote is not closed"}
}

type filterParser struct {
	toks []filterToken
	at   int
}

func (p *filterParser) peek() filterToken { return p.toks[p.at] }

func (p *filterParser) next() filterToken {
	t := p.toks[p.at]
	if t.kind != tokEnd {
		p.at++
	}
	return t
}

func (p *filterParser) or() (filterNode, error) {
	left, err := p.and()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOr {
		p.next()
		right, err := p.and()
		if err != nil {
			return nil, err
		}
		left = filterOr{left, right}
	}
	return left, nil
}

func (p *filterParser) and() (filterNode, error) {
	left, err := p.unary()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokAnd {
		p.next()
		right, err := p.unary()
		if err != nil {
			return nil, err
		}
		left = filterAnd{left, right}
	}
	return left, nil
}

func (p *filterParser) unary() (filterNode, error) {
	if p.peek().kind == tokNot {
		p.next()
		inner, err := p.unary()
		if err != nil {
			return nil, err
		}
		return filterNot{inner}, nil
	}
	return p.primary()
}

func (p *filterParser) primary() (filterNode, error) {
	t := p.next()
	switch t.kind {
	case tokOpen:
		inner, err := p.or()
		if err != nil {
			return nil, err
		}
		if c := p.next(); c.kind != tokClose {
			return nil, &FilterError{Pos: c.pos, Msg: `expected ")", found ` + c.show()}
		}
		return inner, nil
	case tokWord:
		op := p.peek()
		if op.kind != tokEqual && op.kind != tokNotEqual {
			return filterHas{key: t.text}, nil
		}
		p.next()
		v := p.next()
		if v.kind != tokWord {
			return nil, &FilterError{Pos: v.pos, Msg: "expected a value after " + op.show() + ", found " + v.show() + `; write an empty value as ""`}
		}
		return filterEqual{key: t.text, value: v.text, negated: op.kind == tokNotEqual}, nil
	}
	return nil, &FilterError{Pos: t.pos, Msg: "expected a tag key, not, or \"(\", found " + t.show()}
}
