package core

import (
	"cmp"
	"slices"

	"github.com/hk9890/revier/pkg/revier"
)

// TagDoc is what the user wrote down about their tags: a description of each
// key, and of each value they describe, and a text about the tags together.
// It is text for a person or an agent, never a schema: a tag it does not
// name is as valid as one it does, and nothing is refused for it.
type TagDoc struct {
	Keys []TagKeyDoc // in the order the file writes them
	Text string      // the Markdown after the frontmatter
}

// TagKeyDoc is one key of a TagDoc.
type TagKeyDoc struct {
	Key         string
	Description string
	Values      []TagValueDoc // in the order the file writes them
}

// TagValueDoc is one described value of a key.
type TagValueDoc struct {
	Value       string
	Description string
}

// Key is the doc of one key, and whether the file has it.
func (d TagDoc) Key(key string) (TagKeyDoc, bool) {
	i := slices.IndexFunc(d.Keys, func(k TagKeyDoc) bool { return k.Key == key })
	if i < 0 {
		return TagKeyDoc{}, false
	}
	return d.Keys[i], true
}

// Value is the description of one value of the key, or "".
func (k TagKeyDoc) Value(value string) string {
	i := slices.IndexFunc(k.Values, func(v TagValueDoc) bool { return v.Value == value })
	if i < 0 {
		return ""
	}
	return k.Values[i].Description
}

// TagKeyInfo is one tag key as the projects carry it and the doc describes
// it.
type TagKeyInfo struct {
	Key         string
	Description string
	Values      []TagValueInfo
}

// TagValueInfo is one value of a key, its description, and the projects that
// carry it: none for a value only the doc names.
type TagValueInfo struct {
	Value       string
	Description string
	Projects    []revier.ProjectName
}

// TagCatalog is every key the projects carry or the doc describes, by key,
// each with every value the projects carry or the doc describes, by value.
// It is how a user or an agent learns which tags exist and what each means
// before selecting by one.
func TagCatalog(projects []Project, doc TagDoc) []TagKeyInfo {
	byKey := map[string]*TagKeyInfo{}
	info := func(key string) *TagKeyInfo {
		if k, ok := byKey[key]; ok {
			return k
		}
		k := &TagKeyInfo{Key: key}
		byKey[key] = k
		return k
	}
	value := func(k *TagKeyInfo, v string) *TagValueInfo {
		i := slices.IndexFunc(k.Values, func(x TagValueInfo) bool { return x.Value == v })
		if i < 0 {
			k.Values = append(k.Values, TagValueInfo{Value: v})
			i = len(k.Values) - 1
		}
		return &k.Values[i]
	}
	for _, kd := range doc.Keys {
		k := info(kd.Key)
		k.Description = kd.Description
		for _, vd := range kd.Values {
			value(k, vd.Value).Description = vd.Description
		}
	}
	for _, u := range TagsInUse(projects) {
		v := value(info(u.Key), u.Value)
		v.Projects = u.Projects
	}
	out := make([]TagKeyInfo, 0, len(byKey))
	for _, k := range byKey {
		slices.SortFunc(k.Values, func(a, b TagValueInfo) int { return cmp.Compare(a.Value, b.Value) })
		out = append(out, *k)
	}
	slices.SortFunc(out, func(a, b TagKeyInfo) int { return cmp.Compare(a.Key, b.Key) })
	return out
}
