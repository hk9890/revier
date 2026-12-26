package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// NameFor is the project name a directory gets when none is given: its base
// name, with spaces and colons turned into underscores. ValidateName refuses
// whitespace, and a colon separates a project from its target in an agent
// address.
func NameFor(dir string) revier.ProjectName {
	return revier.ProjectName(strings.Map(func(r rune) rune {
		if r == ':' || unicode.IsSpace(r) {
			return '_'
		}
		return r
	}, filepath.Base(dir)))
}

// validatePath refuses a project path no surface could draw: a line break in
// it would break the row it stands in.
func validatePath(path string) error {
	if strings.ContainsFunc(path, unicode.IsControl) {
		return fmt.Errorf("path %q contains a control character", path)
	}
	return nil
}

// ValidateName refuses a name that cannot be a project file's stem.
func ValidateName(name revier.ProjectName) error {
	n := string(name)
	switch {
	case n == "", n == ".", n == "..":
		return fmt.Errorf("project name %q is not a file name", n)
	case strings.ContainsRune(n, filepath.Separator):
		return fmt.Errorf("project name %q contains %q", n, filepath.Separator)
	case strings.IndexFunc(n, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }) >= 0:
		return fmt.Errorf("project name %q contains whitespace or a control character", n)
	}
	return nil
}

// CanAddress is why an agent address cannot name the project, or nil.
// `revier agent` addresses <project>:<target>:<panel>, and the address is
// split at its first colon.
func CanAddress(name revier.ProjectName) error {
	if strings.ContainsRune(string(name), ':') {
		return fmt.Errorf("project name %q contains \":\", which separates a project from its target in an agent address", name)
	}
	return nil
}

// ProjectFile is where the project called name lives under a config root.
func ProjectFile(root string, name revier.ProjectName) string {
	return filepath.Join(ProjectsDir(root), string(name)+".toml")
}

// CanCreate is why a project named name cannot be made for dir, or nil. Two
// directories are refused, and a name already taken. A directory that is
// already a project's path would become two projects fighting over it. The
// home directory would own every directory under it that no other project
// claims, so a keypress in any of them would resolve to it instead of
// reporting no project.
func CanCreate(projects []core.Project, name revier.ProjectName, dir string) error {
	if home, err := os.UserHomeDir(); err == nil && filepath.Clean(home) == dir {
		return errors.New("refusing to make the home directory a project; run this in the project's own directory")
	}
	for _, p := range projects {
		if filepath.Clean(p.Path) == dir {
			return fmt.Errorf("%s is already project %q", ContractHome(dir), p.Name)
		}
		// A file of another name can declare this project name, and the load
		// refuses two projects under one name.
		if p.Name == name && !IsBuiltin(p) {
			return fmt.Errorf("project %q already exists: %s", name, ContractHome(p.File))
		}
	}
	return nil
}

// Create writes a project file for dir from the built-in template, and loads
// it back. An existing file is never overwritten, and a file that does not
// load is removed again, so Create leaves behind a project revier accepts or
// nothing at all. gitURL may be empty; a non-empty one must pass
// ValidateCloneURL. When config.toml has shared targets, the file has no
// targets of its own: the project has the shared ones. When none of them is
// home, the file writes the template's home target and its agent tab alone,
// since a project with no home is refused at load. What config.toml gives is
// asked before the file is written (SharedFault).
func Create(root string, name revier.ProjectName, dir, gitURL string) (core.Project, error) {
	if err := validatePath(dir); err != nil {
		return core.Project{}, err
	}
	if gitURL != "" {
		if err := ValidateCloneURL(gitURL); err != nil {
			return core.Project{}, fmt.Errorf("git_url: %w", err)
		}
	}
	cfg, err := Read(root)
	if err != nil {
		return core.Project{}, err
	}
	inh := cfg.Inherited()
	if err := SharedFault(cfg.Targets, inh, gitURL); err != nil {
		return core.Project{}, err
	}
	return write(root, name, projectTOML(name, dir, gitURL, inh.Targets), inh)
}

// SharedFault is why no new project with gitURL can be made from what
// config.toml gives each one, or nil: a shared target that is refused in a
// project whose file declares nothing of its own beside what Create writes. The
// projects that declare what the target misses load, so no other rule reports
// it. shared is every [[target]] of config.toml, the unusable ones too.
func SharedFault(shared []map[string]any, inh Inherited, gitURL string) error {
	if err := agentTabFree(inh.Targets); err != nil {
		return err
	}
	const name = "new"
	p := loadProject(name+".toml", []byte(projectTOML(name, "/"+name, gitURL, inh.Targets)), inh)
	for _, t := range p.Targets {
		if t.Runtime == nil {
			continue
		}
		for _, tab := range t.Runtime.Tabs {
			if findTarget(p.Targets, tab) < 0 {
				return fmt.Errorf("config.toml's target %q lists the tab %q, %w", t.Name, tab, missingTab(shared, tab))
			}
		}
	}
	probs := Problems(p)
	if p.Invalid != nil && len(probs) > 1 {
		// A target refused is why the whole project is, as a home that is none.
		probs = probs[1:]
	}
	if len(probs) > 0 {
		return fmt.Errorf("config.toml: %s", strings.TrimPrefix(probs[0].Error(), p.File+": "))
	}
	return nil
}

// missingTab is why a tab that a shared target lists is no target of a new
// project: config.toml has none of that name, one it cannot use, or one that
// opens nothing here, as with a remote part alone.
func missingTab(shared []map[string]any, tab revier.TargetName) error {
	i := slices.IndexFunc(shared, func(t map[string]any) bool { return nameIn(t) == string(tab) })
	if i < 0 {
		return errors.New("which config.toml does not declare; declare it there")
	}
	if err := validateShared(shared)[i]; err != nil {
		return fmt.Errorf("which cannot be used: %s", tomlPlace.ReplaceAllString(err.Error(), "key $1"))
	}
	return errors.New("which has no [target.runtime] there; give it one")
}

// tomlPlace is the place that the decoder names in a table on its own, whose
// lines are not config.toml's.
var tomlPlace = regexp.MustCompile(`toml: line \d+ \(last key ("[^"]*")\)`)

// agentTab is the name of the tab `revier new` writes.
const agentTab revier.TargetName = "agent"

// agentTabFree refuses a new project whose agent tab would merge with a
// shared target of its name that is no tab: one with a window or a command,
// or with a runtime that launches or lists tabs of its own. A shared target
// that starts nothing merges into the tab. A shared home leaves the file with
// no tab of its own, so no name can collide.
func agentTabFree(shared []map[string]any) error {
	if SharedHome(shared) {
		return nil
	}
	targets, err := targetsFor(shared)
	if err != nil {
		return err
	}
	i := findTarget(targets, agentTab)
	if i < 0 {
		return nil
	}
	t := targets[i]
	starts := t.Runtime != nil && t.Runtime.Inside == "" && (len(t.Runtime.Launch) > 0 || len(t.Runtime.Tabs) > 0)
	if t.Window != nil || t.Command != nil || starts {
		return fmt.Errorf("config.toml has a shared target named %q that is no tab, and a new project gives that name to the tab of its agent; rename the shared target", agentTab)
	}
	return nil
}

// SharedHome is whether the usable shared targets give a project its home, so a
// new project file needs no home of its own. A home with a remote part alone
// gives none. A command target is refused as a home, so it gives
// none.
func SharedHome(shared []map[string]any) bool {
	for _, t := range partsFor(shared, nil, false) {
		if _, cmd := t["command"]; cmd {
			continue
		}
		if home, _ := t["home"].(bool); home {
			return true
		}
	}
	return false
}

// write puts body under the project's file name and loads it back. An
// existing file is never overwritten, and a file that does not load whole is
// removed again, so the directory holds a project revier accepts or nothing.
func write(root string, name revier.ProjectName, body string, inh Inherited) (core.Project, error) {
	return writeUnless(root, name, body, inh, Problems)
}

// writeUnless is write with what the loaded project may not carry: the
// problems refuse names are the file's, and it goes again.
//
// The name is asked before the file is written. The load back refuses a name
// with a colon too, but a rename is refused only for what it breaks, and a
// project already refused as a whole would carry the colon across.
func writeUnless(root string, name revier.ProjectName, body string, inh Inherited, refuse func(core.Project) []error) (core.Project, error) {
	if err := ValidateName(name); err != nil {
		return core.Project{}, err
	}
	if err := CanAddress(name); err != nil {
		return core.Project{}, err
	}
	path := ProjectFile(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return core.Project{}, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return core.Project{}, fmt.Errorf("project %q already exists: %s", name, path)
	}
	if err != nil {
		return core.Project{}, err
	}
	_, werr := f.WriteString(body)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(path)
		return core.Project{}, werr
	}
	// A file revier itself has just written is expected to load as it was
	// meant to, so a problem in it is revier's mistake, not the user's, and
	// the file goes again rather than becoming a project that cannot run.
	p := LoadProject(path, inh)
	if probs := refuse(p); len(probs) > 0 {
		_ = os.Remove(path)
		return core.Project{}, errors.Join(probs...)
	}
	// Logs "project file written" with project and path: the file of a new
	// project or a renamed one.
	slog.Info("project file written", "project", name, "path", path)
	return toRun(p, path, []byte(body), inh), nil
}

// projectTOML is a new project: a workspace whose one tab has an agent beside
// a shell, and an editor: the shape of the ninety projects converted from the
// shell .session files, so a new project looks like the ones before it. The
// panels are on the tab target, the one place a file has them.
//
// No target carries a key. A key means the same target in every project,
// and one written here would either repeat the user's own choice or conflict
// with it; without one, the desktop chords the other projects declare still
// reach these targets by name.
//
// With shared targets the file leaves the editor out, and the home target
// and its tab too when a shared target is home: the shared targets give the
// project the rest.
func projectTOML(name revier.ProjectName, dir, gitURL string, shared []map[string]any) string {
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }

	// revier new, revier open and the TUI all write it: the header names none.
	p("# %s: written by revier.\n", name)
	p("path = %s\n", quote(ContractHome(dir)))
	if gitURL != "" {
		p("git_url = %s\n", quote(gitURL))
	}
	if SharedHome(shared) {
		return b.String()
	}
	p("\n")

	p("[[target]]\nname = \"home\"\nhome = true\n")
	p("  [target.runtime]\n")
	p("  name = \"session:{{.Name}}\"\n")
	p("  match = { title = %s }\n", quote("^session:"+namePattern(name)+"$"))
	p("  tabs = [%s]\n", quote(string(agentTab)))
	p("\n")

	p("[[target]]\nname = %s\n", quote(string(agentTab)))
	p("  [target.runtime]\n")
	p("  inside = \"home\"\n")
	p("    [[target.runtime.panels]]\n")
	p("    kind = \"agent\"\n    title = \"claude\"\n    command = [\"claude\"]\n")
	p("    [[target.runtime.panels]]\n")
	p("    kind = \"shell\"\n    title = \"shell\"\n")
	if len(shared) > 0 {
		return b.String()
	}
	p("\n")

	// IntelliJ shows the project name first in its title, then " - <file>" or
	// " [<path>] - <file>"; project names carry no spaces, so a space or the
	// end of the title ends the name.
	p("[[target]]\nname = \"editor\"\n")
	p("  [target.window]\n")
	p("  launch = [\"snap\", \"run\", \"intellij-idea\", \"{{.Path}}\"]\n")
	p("  match = { class = %s, title = %s }\n", quote(editorClass), quote("^"+namePattern(name)+"( |$)"))
	return b.String()
}

// editorClass is the window class of the editor `revier new` writes.
const editorClass = "^jetbrains-idea"

// namePattern is the name inside a match regexp: the {{.Name}} template, or
// the name quoted literally when it holds a character a regexp would read,
// such as the dot in "example.com".
func namePattern(name revier.ProjectName) string {
	if quoted := regexp.QuoteMeta(string(name)); quoted != string(name) {
		return quoted
	}
	return "{{.Name}}"
}

// quote is literalOf for a string, which always encodes.
func quote(s string) string {
	literal, _ := literalOf(s)
	return literal
}

// ContractHome writes a path under the home directory as ~/...: the form a
// project file keeps, because it is shared between machines and the home
// directory is not, and the form the surface shows, because it is how the user
// names the path.
func ContractHome(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return "~/" + rest
	}
	return p
}

// ContractHomes is text with every path under the home written as
// ContractHome writes it: an error that names a file, as the log keeps it.
// A path is one that starts a word: at the start of text, or after a blank,
// a quote, an equals sign or a colon. The home inside a URL, as in
// file:///home/u/repo.git, or deeper in another path is left as it is.
func ContractHomes(text string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return text
	}
	under := home + string(filepath.Separator)
	var b strings.Builder
	done := 0
	for {
		i := strings.Index(text[done:], under)
		if i < 0 {
			b.WriteString(text[done:])
			return b.String()
		}
		at := done + i
		b.WriteString(text[done:at])
		if at == 0 || strings.ContainsAny(text[at-1:at], " \t\n\"'=:") {
			b.WriteString("~/")
		} else {
			b.WriteString(under)
		}
		done = at + len(under)
	}
}
