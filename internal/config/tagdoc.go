package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/fsutil"
)

// The tag doc, tags.md beside config.toml, is what the user wrote down about
// their tags. Its YAML frontmatter describes each key and the values it
// names, and its Markdown body is a text about the tags together:
//
//	---
//	type:
//	  description: Who the work is for.
//	  values:
//	    work: For the employer.
//	---
//
//	To find all employer work, select type=work.
//
// It is text for a person or an agent, not a schema: no tag is refused for
// it. A file that does not parse costs itself alone: the tags select as
// before, and the error is shown where the doc is read.

// TagDocFile is tags.md under a configuration root.
func TagDocFile(root string) string {
	return filepath.Join(root, "tags.md")
}

// TagDocBackup is the copy of tags.md that a whole write of it leaves.
func TagDocBackup(root string) string {
	return TagDocFile(root) + ".bak"
}

// ReadTagDoc is tags.md under root, and its text as it is on disk. A missing
// file is the empty doc and no text.
func ReadTagDoc(root string) (core.TagDoc, []byte, error) {
	path := TagDocFile(root)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return core.TagDoc{}, nil, nil
	}
	if err != nil {
		return core.TagDoc{}, nil, err
	}
	doc, err := ParseTagDoc(data)
	if err != nil {
		return core.TagDoc{}, data, fmt.Errorf("%s: %w", path, err)
	}
	return doc, data, nil
}

// ParseTagDoc reads the text of a tag doc. A text without frontmatter is all
// body.
func ParseTagDoc(data []byte) (core.TagDoc, error) {
	front, body, _, err := splitFrontmatter(string(data))
	if err != nil {
		return core.TagDoc{}, err
	}
	doc := core.TagDoc{Text: strings.TrimLeft(body, "\r\n")}
	root, err := frontRoot(front)
	if err != nil || root == nil {
		return doc, err
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		key := k.Value
		if err := docKey(k); err != nil {
			return core.TagDoc{}, err
		}
		if seen[key] {
			return core.TagDoc{}, fmt.Errorf("line %d: tag %q is described twice", k.Line, key)
		}
		seen[key] = true
		kd, err := keyDoc(key, v)
		if err != nil {
			return core.TagDoc{}, err
		}
		doc.Keys = append(doc.Keys, kd)
	}
	return doc, nil
}

// docKey refuses a key that no selector could name.
func docKey(k *yaml.Node) error {
	switch {
	case k.Kind != yaml.ScalarNode:
		return fmt.Errorf("line %d: a tag key is a word, not a list or a table", k.Line)
	case k.Value == "":
		return fmt.Errorf("line %d: a tag key is empty", k.Line)
	case strings.Contains(k.Value, "="):
		return fmt.Errorf("line %d: tag key %q holds \"=\", where key=value splits", k.Line, k.Value)
	}
	return nil
}

func keyDoc(key string, v *yaml.Node) (core.TagKeyDoc, error) {
	kd := core.TagKeyDoc{Key: key}
	if nullNode(v) {
		return kd, nil
	}
	if v.Kind != yaml.MappingNode {
		return kd, fmt.Errorf("line %d: tag %q: write description: and values: under it", v.Line, key)
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(v.Content); i += 2 {
		f, fv := v.Content[i], v.Content[i+1]
		if seen[f.Value] {
			return kd, fmt.Errorf("line %d: tag %q: %q is written twice", f.Line, key, f.Value)
		}
		seen[f.Value] = true
		switch f.Value {
		case "description":
			s, err := docText(fv, fmt.Sprintf("tag %q: description", key))
			if err != nil {
				return kd, err
			}
			kd.Description = s
		case "values":
			values, err := valueDocs(key, fv)
			if err != nil {
				return kd, err
			}
			kd.Values = values
		default:
			return kd, fmt.Errorf("line %d: tag %q: %q is not a field; a tag has description and values", f.Line, key, f.Value)
		}
	}
	return kd, nil
}

func valueDocs(key string, v *yaml.Node) ([]core.TagValueDoc, error) {
	if nullNode(v) {
		return nil, nil
	}
	if v.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("line %d: tag %q: values is a table of value: description", v.Line, key)
	}
	var out []core.TagValueDoc
	seen := map[string]bool{}
	for i := 0; i+1 < len(v.Content); i += 2 {
		val, desc := v.Content[i], v.Content[i+1]
		if val.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("line %d: tag %q: a value is a word, not a list or a table", val.Line, key)
		}
		if seen[val.Value] {
			return nil, fmt.Errorf("line %d: tag %q: value %q is described twice", val.Line, key, val.Value)
		}
		seen[val.Value] = true
		s, err := docText(desc, fmt.Sprintf("tag %q: value %q", key, val.Value))
		if err != nil {
			return nil, err
		}
		out = append(out, core.TagValueDoc{Value: val.Value, Description: s})
	}
	return out, nil
}

// docText is a description: text, or nothing.
func docText(v *yaml.Node, what string) (string, error) {
	if nullNode(v) {
		return "", nil
	}
	if v.Kind != yaml.ScalarNode {
		return "", fmt.Errorf("line %d: %s is text, not a list or a table", v.Line, what)
	}
	return strings.TrimSpace(v.Value), nil
}

func nullNode(v *yaml.Node) bool {
	return v.Kind == yaml.ScalarNode && v.Tag == "!!null"
}

// frontRoot is the mapping the frontmatter holds, or nil for none.
func frontRoot(front string) (*yaml.Node, error) {
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(front), &node); err != nil {
		return nil, fmt.Errorf("frontmatter: %w", err)
	}
	if node.Kind == 0 || len(node.Content) == 0 {
		return nil, nil
	}
	root := node.Content[0]
	if nullNode(root) {
		return nil, nil
	}
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("frontmatter: write one entry per tag key, as key: with description: under it")
	}
	return root, nil
}

// errUnclosed is a frontmatter with no line that ends it.
var errUnclosed = errors.New("the frontmatter opened by --- is not closed by a line ---")

// splitFrontmatter is the YAML between a first line "---" and the next line
// "---", the text after it, and whether the text has frontmatter. A text that
// does not open with "---" is all body.
func splitFrontmatter(text string) (front, body string, has bool, err error) {
	first, rest, _ := strings.Cut(text, "\n")
	if strings.TrimRight(first, "\r") != "---" {
		return "", text, false, nil
	}
	for at := 0; ; {
		line, _, more := strings.Cut(rest[at:], "\n")
		if strings.TrimRight(line, "\r") == "---" {
			end := at + len(line)
			if more {
				end++
			}
			return rest[:at], rest[end:], true, nil
		}
		if !more {
			return "", "", false, errUnclosed
		}
		at += len(line) + 1
	}
}

// WriteTagDoc replaces tags.md with data, whole, once it parses: a text that
// does not, or that is blank, is refused and the file stays as it was. A file
// that has text and is replaced by another is kept as tags.md.bak, and the
// result reports whether it was. A text equal to the file writes nothing.
func WriteTagDoc(root string, data []byte) (backedUp bool, err error) {
	if strings.TrimSpace(string(data)) == "" {
		return false, fmt.Errorf("%s: the new text is blank; nothing is written", TagDocFile(root))
	}
	if _, err := ParseTagDoc(data); err != nil {
		return false, fmt.Errorf("%s: %w; nothing is written", TagDocFile(root), err)
	}
	old, err := os.ReadFile(TagDocFile(root))
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	if bytes.Equal(old, data) {
		return false, nil
	}
	if strings.TrimSpace(string(old)) != "" {
		if _, err := fsutil.WriteThrough(TagDocBackup(root), old); err != nil {
			return false, fmt.Errorf("%s: %w", TagDocBackup(root), err)
		}
		backedUp = true
	}
	return backedUp, replaceFile(TagDocFile(root), data)
}

// DescribeTag sets the description of a tag key, or of one value of it where
// value is not nil, in the frontmatter of tags.md, and keeps every other
// line's text, comments included. An empty description removes the one
// there is, and a key left with nothing to say is removed. A file that is not
// there is made. The frontmatter is written again by the YAML encoder, so a
// long folded text in it may be wrapped differently. The result reports
// whether tags.md changed: a description set to the text it has, or removed
// where there is none, writes nothing.
func DescribeTag(root, key string, value *string, description string) (bool, error) {
	if key == "" || strings.Contains(key, "=") {
		return false, fmt.Errorf("tag key %q: a key is not empty and holds no \"=\"", key)
	}
	path := TagDocFile(root)
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	front, body, has, err := splitFrontmatter(string(old))
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	if _, err := ParseTagDoc(old); err != nil {
		return false, fmt.Errorf("%s: %w; mend it before a description is written", path, err)
	}
	doc, err := frontDocument(front)
	if err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	if !describe(doc.Content[0], key, value, strings.TrimSpace(description)) {
		return false, nil
	}

	var y bytes.Buffer
	enc := yaml.NewEncoder(&y)
	enc.SetIndent(2)
	if len(doc.Content[0].Content) > 0 {
		if err := enc.Encode(&doc); err != nil {
			return false, err
		}
	}
	text := "---\n" + y.String() + "---\n"
	switch {
	case has:
		text += body
	case strings.TrimSpace(body) != "":
		text += "\n" + body
	}
	if _, err := ParseTagDoc([]byte(text)); err != nil {
		return false, fmt.Errorf("%s: the description does not write back: %w", path, err)
	}
	if string(old) == text {
		return false, nil
	}
	return true, replaceFile(path, []byte(text))
}

// frontDocument is the frontmatter as a YAML document whose content is one
// mapping, empty where the frontmatter is.
func frontDocument(front string) (yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(front), &doc); err != nil {
		return doc, fmt.Errorf("frontmatter: %w", err)
	}
	if doc.Kind == 0 || len(doc.Content) == 0 || nullNode(doc.Content[0]) {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	return doc, nil
}

// describe sets or, for an empty description, removes the description of a
// key or of one of its values, in the mapping of every key, and reports
// whether that changed the mapping.
func describe(keys *yaml.Node, key string, value *string, description string) bool {
	kv := child(keys, key)
	if kv == nil || nullNode(kv) {
		if description == "" {
			return false
		}
		if kv == nil {
			kv = &yaml.Node{Kind: yaml.MappingNode}
			keys.Content = append(keys.Content, scalar(key), kv)
		} else {
			*kv = yaml.Node{Kind: yaml.MappingNode}
		}
	}
	if value == nil {
		if !setField(kv, "description", description) {
			return false
		}
	} else {
		values := child(kv, "values")
		if values == nil || nullNode(values) {
			if description == "" {
				return false
			}
			if values == nil {
				values = &yaml.Node{Kind: yaml.MappingNode}
				kv.Content = append(kv.Content, scalar("values"), values)
			} else {
				*values = yaml.Node{Kind: yaml.MappingNode}
			}
		}
		if !setField(values, *value, description) {
			return false
		}
		if len(values.Content) == 0 {
			dropField(kv, "values")
		}
	}
	if len(kv.Content) == 0 {
		dropField(keys, key)
	}
	return true
}

func child(m *yaml.Node, name string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == name {
			return m.Content[i+1]
		}
	}
	return nil
}

// setField puts text under name in a mapping, in place where name is there,
// and removes name for no text. It reports whether that changed the mapping.
func setField(m *yaml.Node, name, text string) bool {
	if text == "" {
		return dropField(m, name)
	}
	v := child(m, name)
	switch {
	case v == nil:
		m.Content = append(m.Content, scalar(name), &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: text})
	case v.Kind == yaml.ScalarNode && !nullNode(v) && strings.TrimSpace(v.Value) == text:
		return false
	default:
		*v = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: text, LineComment: v.LineComment, HeadComment: v.HeadComment}
	}
	return true
}

// dropField removes name from a mapping, and reports whether it was there.
func dropField(m *yaml.Node, name string) bool {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == name {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return true
		}
	}
	return false
}

func scalar(s string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
}
