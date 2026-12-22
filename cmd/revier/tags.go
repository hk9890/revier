package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"golang.org/x/term"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/pkg/revier"
)

// tagFlags is a selector given once per tag: -t type=work -t language=go
// selects the projects that carry both.
type tagFlags []core.Tag

func (f *tagFlags) String() string { return strings.Join(f.words(), " ") }

// words is each tag as the command line wrote it.
func (f tagFlags) words() []string {
	words := make([]string, len(f))
	for i, t := range f {
		words[i] = t.String()
	}
	return words
}

func (f *tagFlags) Set(s string) error {
	t, err := core.ParseTag(s)
	if err != nil {
		return err
	}
	*f = append(*f, t)
	return nil
}

func (f *tagFlags) register(fs *flag.FlagSet) {
	fs.Var(f, "tag", "only the projects with this key=value tag; given again, with each")
	fs.Var(f, "t", "only the projects with this key=value tag (shorthand)")
}

// selection is how a listing picks its projects by their tags: -t, --filter
// and --default-filter, which all hold together.
type selection struct {
	tags       tagFlags
	expr       core.Filter
	useDefault bool
}

func (s *selection) register(fs *flag.FlagSet) {
	s.tags.register(fs)
	fs.Func("filter", "only the projects this tag expression selects: key=value, key!=value, key, not, and, or, brackets", func(text string) error {
		f, err := core.ParseFilter(text)
		if err != nil {
			return err
		}
		s.expr = s.expr.And(f)
		return nil
	})
	fs.BoolVar(&s.useDefault, "default-filter", false, "also apply [filter] default of config.toml")
}

// given reports whether the command line selects by tag at all.
func (s selection) given() bool {
	return len(s.tags) > 0 || !s.expr.Empty() || s.useDefault
}

// filter is the expression every part of the selection holds in, and how it
// is named to the reader: the expression, marked where config.toml's default
// is part of it. A --default-filter without a default that parses fails: the
// listing the user asked for is then not the one they get.
func (s selection) filter(root string, cfg *config.Config) (core.Filter, string, error) {
	f := core.TagsFilter(s.tags).And(s.expr)
	if !s.useDefault {
		return f, f.String(), nil
	}
	def, err := core.ParseFilter(cfg.Filter.Default)
	if err != nil {
		return core.Filter{}, "", fmt.Errorf("--default-filter: [filter] default in %s does not parse: %w", config.File(root), err)
	}
	if def.Empty() {
		return core.Filter{}, "", fmt.Errorf("--default-filter: %s sets no [filter] default", config.File(root))
	}
	f = f.And(def)
	return f, f.String() + " (default filter)", nil
}

// apply is the projects the selection picks, and the filter that picked
// them. It names the filter on stderr before any output, so a reader, or an
// agent, knows the listing is partial.
func (s selection) apply(root string, cfg *config.Config, projects []core.Project) ([]core.Project, core.Filter, error) {
	f, name, err := s.filter(root, cfg)
	if err != nil || f.Empty() {
		return projects, f, err
	}
	name = plain.Line(name)
	fmt.Fprintf(os.Stderr, "revier: filter: %s\n", name)
	picks := core.Filtered(projects, f)
	if len(picks) == 0 {
		return nil, f, fmt.Errorf("no project matches the filter %s", name)
	}
	return picks, f, nil
}

// tagCatalog is `revier tags --json`: the tags.md it reads, every tag key and
// value, and the text about them.
type tagCatalog struct {
	File  string       `json:"file"`
	Keys  []tagKeyJSON `json:"keys"`
	Text  string       `json:"text"`
	Error string       `json:"error,omitempty"`
}

type tagKeyJSON struct {
	Key         string         `json:"key"`
	Description string         `json:"description"`
	Values      []tagValueJSON `json:"values"`
}

type tagValueJSON struct {
	Value       string               `json:"value"`
	Description string               `json:"description"`
	Projects    []revier.ProjectName `json:"projects"`
}

// cmdTags prints every tag key and value the project files carry or tags.md
// describes, with the projects that carry each: what a -t selector and a
// --filter can name, and what each means. It reads the files alone and asks
// no host. A tags.md that does not parse costs its descriptions alone.
func cmdTags(w io.Writer, args []string) error {
	if len(args) > 0 && args[0] == "doc" {
		return cmdTagsDoc(w, args[1:])
	}
	fs := flag.NewFlagSet("tags", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "emit the tags, their descriptions and the text of tags.md as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return errors.New("usage: revier tags [--json] | revier tags doc [--write]")
	}
	root, err := config.Root()
	if err != nil {
		return err
	}
	cfg, projects, err := config.Load(root)
	if err != nil {
		return err
	}
	warnProblems(cfg, projects)
	doc, _, docErr := config.ReadTagDoc(root)
	if docErr != nil {
		fmt.Fprintf(os.Stderr, "revier: warning: %v; the tags are shown without descriptions\n", docErr)
	}
	catalog := core.TagCatalog(projects, doc)
	if *asJSON {
		return printJSON(w, catalogJSON(config.TagDocFile(root), catalog, doc, docErr))
	}
	if len(catalog) == 0 {
		_, _ = fmt.Fprintln(w, "no project has a tag. add one with revier tag key=value")
	} else if err := tagTable(w, catalog); err != nil {
		return err
	}
	if strings.TrimSpace(doc.Text) != "" {
		_, _ = fmt.Fprintf(w, "\n%s has notes on the tags: revier tags doc prints them\n", config.TagDocFile(root))
	}
	return nil
}

// tagTable is the catalog as a person reads it: a line for each key, with the
// count of projects that have it and its description, then a line for each
// of its values.
func tagTable(w io.Writer, catalog []core.TagKeyInfo) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "TAG\tCOUNT\tPROJECTS\tDESCRIPTION")
	for _, k := range catalog {
		count := 0
		for _, v := range k.Values {
			count += len(v.Projects)
		}
		// A tab in a key, a value or a description would move every column
		// after it.
		_, _ = fmt.Fprintf(tw, "%s\t%d\t-\t%s\n", plain.Line(k.Key), count, dash(plain.Line(k.Description)))
		for _, v := range k.Values {
			names := make([]string, len(v.Projects))
			for i, n := range v.Projects {
				names[i] = string(n)
			}
			tag := core.Tag{Key: k.Key, Value: v.Value}
			_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%s\n", plain.Line(tag.String()), len(v.Projects), dash(strings.Join(names, " ")), dash(plain.Line(v.Description)))
		}
	}
	return tw.Flush()
}

// catalogJSON is the catalog as `revier tags --json` gives it. A value no
// project carries has an empty list of projects, not none.
func catalogJSON(file string, catalog []core.TagKeyInfo, doc core.TagDoc, docErr error) tagCatalog {
	out := tagCatalog{File: file, Keys: make([]tagKeyJSON, len(catalog)), Text: doc.Text}
	if docErr != nil {
		out.Error = docErr.Error()
	}
	for i, k := range catalog {
		key := tagKeyJSON{Key: k.Key, Description: k.Description, Values: make([]tagValueJSON, len(k.Values))}
		for j, v := range k.Values {
			projects := v.Projects
			if projects == nil {
				projects = []revier.ProjectName{}
			}
			key.Values[j] = tagValueJSON{Value: v.Value, Description: v.Description, Projects: projects}
		}
		out.Keys[i] = key
	}
	return out
}

// cmdTagsDoc prints tags.md as it is on disk, or with --write replaces it
// with the text on stdin. A text that does not parse is printed all the same,
// since it is the text the user has to mend, and it is never written.
func cmdTagsDoc(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("tags doc", flag.ContinueOnError)
	write := fs.Bool("write", false, "replace tags.md with the text on stdin; the old file is kept as tags.md.bak")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return errors.New("usage: revier tags doc [--write]")
	}
	root, err := config.Root()
	if err != nil {
		return err
	}
	if *write {
		return writeTagDoc(w, root)
	}
	_, data, err := config.ReadTagDoc(root)
	if data == nil {
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "revier: there is no %s; write one with revier tags doc --write, or describe one tag with revier tag --describe <key> <text>\n", config.TagDocFile(root))
		return nil
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "revier: warning: %v\n", err)
	}
	_, err = w.Write(data)
	return err
}

// writeTagDoc replaces tags.md with the text on stdin, and says where the
// file it replaced is kept. A blank stdin is refused: it is more often a
// command that printed nothing than a wish to empty the file.
func writeTagDoc(w io.Writer, root string) error {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("tags doc --write reads the new text of tags.md from stdin: pipe it in, as revier tags doc --write < tags.md")
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(config.TagDocFile(root)); err == nil && bytes.Equal(old, data) {
		_, _ = fmt.Fprintf(w, "%s already holds this text; nothing is written\n", config.TagDocFile(root))
		return nil
	}
	backedUp, err := config.WriteTagDoc(root, data)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(w, "wrote %s\n", config.TagDocFile(root))
	if backedUp {
		_, _ = fmt.Fprintf(w, "kept the previous one as %s\n", config.TagDocBackup(root))
	}
	return nil
}

// cmdTag sets, removes or prints the tags of the project of this directory,
// of the one -p names, or of every project -t and --match select. It writes
// the project files alone and asks no host. A directory in no project is an
// error, never the last project or the focused window's: a tag written to the
// wrong project would select it silently from then on.
func cmdTag(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("tag", flag.ContinueOnError)
	project := projectFlag(fs)
	var selector tagFlags
	selector.register(fs)
	// An empty word is refused: read as no --match, a script's empty
	// variable would tag the project the directory resolves to.
	var word string
	fs.Func("match", "every project whose name, directory, repository or name on a link's host holds this word", func(value string) error {
		if value == "" {
			return errors.New("it names no word")
		}
		word = value
		return nil
	})
	var remove []string
	fs.Func("remove", "remove the tag with this key; given again, each", func(key string) error {
		if err := config.ValidateTagKey(key); err != nil {
			return err
		}
		remove = append(remove, key)
		return nil
	})
	var describe string
	fs.Func("describe", "set the description in tags.md of this tag key, or of this key=value, to the one argument; \"\" removes it", func(what string) error {
		if what == "" {
			return errors.New("it names no tag")
		}
		describe = what
		return nil
	})
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if describe != "" {
		if *project != "" || len(selector) > 0 || word != "" || len(remove) > 0 || len(pos) != 1 {
			return errors.New("usage: revier tag --describe <key>[=<value>] <text> takes one text and no -p, -t, --match or --remove")
		}
		return describeTag(w, describe, pos[0])
	}
	var set []core.Tag
	for _, a := range pos {
		t, err := core.ParseTag(a)
		if err != nil {
			return fmt.Errorf("usage: revier tag [<key>=<value>].. [--remove <key>]..: %w", err)
		}
		if err := config.ValidateTagKey(t.Key); err != nil {
			return err
		}
		if slices.Contains(remove, t.Key) {
			return fmt.Errorf("tag %q is both set and removed", t.Key)
		}
		if i := slices.IndexFunc(set, func(s core.Tag) bool { return s.Key == t.Key }); i >= 0 && set[i].Value != t.Value {
			return fmt.Errorf("tag %q is set twice, to %q and %q", t.Key, set[i].Value, t.Value)
		}
		set = append(set, t)
	}
	selects := len(selector) > 0 || word != ""
	if *project != "" && selects {
		return errors.New("usage: revier tag -p <project> takes no -t and no --match")
	}

	root, err := config.Root()
	if err != nil {
		return err
	}
	cfg, projects, err := config.Load(root)
	if err != nil {
		return err
	}
	warnProblems(cfg, projects)
	picks, err := tagPicks(projects, *project, selector, word, selects)
	if err != nil {
		return err
	}

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	defer func() { _ = tw.Flush() }()
	if len(set) == 0 && len(remove) == 0 {
		for _, p := range picks {
			tagLine(tw, p)
		}
		return nil
	}
	failed := 0
	for _, p := range picks {
		written, err := config.WriteTags(p.File, set, remove, cfg.Inherited())
		if err != nil {
			fmt.Fprintf(os.Stderr, "revier: %s: %v\n", p.Name, err)
			failed++
			continue
		}
		tagLine(tw, written)
	}
	if failed > 0 {
		return fmt.Errorf("%s not written", core.Count(failed, "project"))
	}
	return nil
}

// tagPicks is the projects a tag command acts on: those -t and --match select
// together, else the one -p names, else the one this directory is in. The
// match reads the project files alone, as the rest of the command does: a
// word in an agent's activity finds a project for list --match, not here.
func tagPicks(projects []core.Project, name string, selector []core.Tag, match string, selects bool) ([]core.Project, error) {
	if !selects {
		ask := core.Ask{Name: revier.ProjectName(name)}
		if name == "" {
			ask.Dir = workingDir()
		}
		p, err := (&core.Core{}).ProjectFor(context.Background(), projects, ask)
		if err != nil {
			return nil, err
		}
		return []core.Project{p}, nil
	}
	picks := core.WithTags(projects, selector)
	if match != "" {
		picks = slices.DeleteFunc(picks, func(p core.Project) bool { return !core.Matches(revier.ProjectView{Project: p.Project}, match) })
	}
	if len(picks) == 0 {
		return nil, errors.New("no project matches the selection")
	}
	return picks, nil
}

// tagLine is one project and its tags, by key.
func tagLine(w io.Writer, p core.Project) {
	words := []string{}
	for _, t := range core.SortedTags(p.Tags) {
		words = append(words, plain.Line(t.String()))
	}
	_, _ = fmt.Fprintf(w, "%s\t%s\n", p.Label(), dash(strings.Join(words, " ")))
}

// describeTag writes the description of a key, or of one value of it where
// what is key=value, to tags.md, and prints it as it now reads.
func describeTag(w io.Writer, what, text string) error {
	root, err := config.Root()
	if err != nil {
		return err
	}
	key, value, isValue := strings.Cut(what, "=")
	var valuePtr *string
	if isValue {
		valuePtr = &value
	}
	changed, err := config.DescribeTag(root, key, valuePtr, text)
	if err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	switch {
	case text == "" && changed:
		_, _ = fmt.Fprintf(w, "%s: description removed\n", plain.Line(what))
		return nil
	case text == "":
		_, _ = fmt.Fprintf(w, "%s: there was no description\n", plain.Line(what))
		return nil
	}
	_, _ = fmt.Fprintf(w, "%s: %s\n", plain.Line(what), plain.Line(text))
	return nil
}
