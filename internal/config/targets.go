package config

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// The shared targets of config.toml, written from the config screen. A
// target is edited line by line, as a machine is: only a value that changed
// is written, in place of the old one, so the comments in an entry and the
// values the screen does not show stay as they were. A realization is a
// sub-table of its entry, [target.runtime] or [target.window], and each panel
// an entry of [[target.runtime.panels]] under it. A command is the sub-table
// [target.command].
//
// A write is refused unless every project still loads with the result:
// a shared target is part of every project, and a change that breaks one
// would make the next start refuse.

// ErrTargetsChanged is an edit to shared targets that config.toml no longer
// holds as the caller read them: the file was changed by hand since.
var ErrTargetsChanged = errors.New("the shared targets in config.toml changed since revier read them")

// TargetEdit is a shared target as the config screen changed it.
type TargetEdit struct {
	Target revier.Target
	// PanelFrom is, for each panel of Target.Runtime, the index of the
	// panel it was in the file, or -1 for a new one. A panel of the file no
	// index names was deleted. Kept panels stay in their order, and new ones
	// come after them.
	PanelFrom []int
}

// TargetsWritten is what a change to the shared targets left: the shared
// targets as config.toml now holds them, and every project loaded with them.
type TargetsWritten struct {
	Shared   []map[string]any
	Projects []core.Project
}

// targetsFor is the shared targets a project has, as typed targets: a target
// with a remote part alone is left out (decisions/0232).
func targetsFor(shared []map[string]any) ([]revier.Target, error) {
	return DecodeTargets(partsFor(shared, nil, false))
}

// DecodeTargets is shared targets as typed targets.
func DecodeTargets(shared []map[string]any) ([]revier.Target, error) {
	out := make([]revier.Target, len(shared))
	for i, t := range shared {
		if err := recode(t, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ListTargets is every [[target]] config.toml writes, typed, in file order,
// for the config screen. One validateShared refuses for its values is its name
// alone, so the screen still lists it and can delete it (decisions/0085).
func ListTargets(shared []map[string]any) []revier.Target {
	out := make([]revier.Target, len(shared))
	for i, t := range shared {
		if err := recode(t, &out[i]); err != nil {
			name, _ := t["name"].(string)
			out[i] = revier.Target{Name: revier.TargetName(name)}
		}
	}
	return out
}

// SharedRefusals is why each shared target cannot be used, parallel to shared
// and nil where it can: what config.toml's own rules refuse, and what no project
// can use as config.toml has it. The reason is then the first project's. A shared
// target is not judged apart from the projects, as one can be good only with what
// each project declares itself. A project counts for a target it does not
// override, and as it loads without its overrides of the other shared tables:
// what those break or mend is the project's.
func SharedRefusals(projects []core.Project, shared []map[string]any, inh Inherited) []error {
	type taken struct {
		project    core.Project
		overridden map[string]bool
	}
	read := map[string]taken{}
	// use is whether p takes the target as config.toml has it, and why it
	// cannot use it. It reads p's file, once for all the targets.
	use := func(p core.Project, name string) (takes bool, refused error) {
		t, ok := read[p.File]
		if !ok {
			t.project, t.overridden = withoutOverrides(p.File, inh)
			read[p.File] = t
		}
		i := findTarget(t.project.Targets, revier.TargetName(name))
		if i < 0 || t.overridden[name] {
			return false, nil
		}
		return true, t.project.TargetErr(i)
	}
	out := validateShared(shared)
	for s := range shared {
		if out[s] != nil {
			continue
		}
		name := nameIn(shared[s])
		var refusing, using []core.Project
		for _, p := range projects {
			switch i := findTarget(p.Targets, revier.TargetName(name)); {
			case i >= 0 && p.TargetErr(i) != nil:
				refusing = append(refusing, p)
			case i >= 0:
				using = append(using, p)
			}
		}
		if len(refusing) == 0 {
			continue
		}
		for _, p := range slices.Concat(refusing, using) {
			takes, refused := use(p, name)
			if takes && refused == nil {
				out[s] = nil
				break
			}
			out[s] = cmp.Or(out[s], refused)
		}
	}
	return out
}

// SharedKeyRefusals is the refusal of each key config.toml writes that is no
// key or is the trigger key of ui, in the order of its targets, and each
// project's reasons without it: parallel to projects, then to the project's
// targets, one reason per line and empty where none is left. The refusal is
// taken off a project whose file writes no key for the target, and one no
// project has is left out.
func SharedKeyRefusals(projects []core.Project, inh Inherited, ui UI) (refused []error, reasons [][]string) {
	shared := ListTargets(inh.Targets)
	broken := map[revier.TargetName]error{}
	for _, t := range shared {
		if _, err := chordOf(t); t.Key != "" && err != nil {
			broken[t.Name] = err
		} else if err := ui.SharesTrigger(t); err != nil {
			broken[t.Name] = err
		}
	}
	inherited := map[revier.TargetName]bool{}
	reasons = make([][]string, len(projects))
	for n, p := range projects {
		reasons[n] = make([]string, len(p.Targets))
		keyed, err := keysWritten(p.File)
		for i, t := range p.Targets {
			reason := errors.Join(p.TargetErr(i), ui.SharesTrigger(t))
			if reason == nil {
				continue
			}
			lines := strings.Split(reason.Error(), "\n")
			if refusal := broken[t.Name]; refusal != nil && err == nil && !keyed[t.Name] {
				own := slices.DeleteFunc(slices.Clone(lines), func(line string) bool { return line == refusal.Error() })
				inherited[t.Name] = inherited[t.Name] || len(own) < len(lines)
				lines = own
			}
			reasons[n][i] = strings.Join(lines, "\n")
		}
	}
	for _, t := range shared {
		if inherited[t.Name] {
			refused = append(refused, broken[t.Name])
		}
	}
	return refused, reasons
}

// keysWritten is the targets the project file writes a key for.
func keysWritten(file string) (map[revier.TargetName]bool, error) {
	var written struct {
		Target []struct {
			Name revier.TargetName
			Key  any
		}
	}
	if _, err := toml.DecodeFile(file, &written); err != nil {
		return nil, err
	}
	out := map[revier.TargetName]bool{}
	for _, t := range written.Target {
		if t.Key != nil {
			out[t.Name] = true
		}
	}
	return out, nil
}

// chordOf is the key of t, or the refusal of a key that is no key.
func chordOf(t revier.Target) (core.Chord, error) {
	chord, err := core.ParseChord(t.Key)
	if err != nil {
		return "", fmt.Errorf("target %q: %w", t.Name, err)
	}
	return chord, nil
}

func nameIn(table map[string]any) string {
	name, _ := table["name"].(string)
	return name
}

// withoutOverrides is the project in file as it loads without the values it
// changes of shared targets and agents, and the names of those targets. A file
// that does not read is a project with no target.
func withoutOverrides(file string, inh Inherited) (core.Project, map[string]bool) {
	data, err := os.ReadFile(file)
	if err != nil {
		return core.Project{}, nil
	}
	var raw map[string]any
	if _, err := toml.Decode(string(data), &raw); err != nil {
		return core.Project{}, nil
	}
	overridden := map[string]bool{}
	own := func(tables, shared []map[string]any, overrides func(name string)) []map[string]any {
		return slices.DeleteFunc(tables, func(t map[string]any) bool {
			name := nameIn(t)
			over := slices.ContainsFunc(shared, func(s map[string]any) bool { return nameIn(s) == name })
			if over {
				overrides(name)
			}
			return over
		})
	}
	raw["target"] = own(tablesOf(raw["target"]), inh.Targets, func(name string) { overridden[name] = true })
	raw["agent"] = own(tablesOf(raw["agent"]), inh.Agents, func(string) {})
	var text bytes.Buffer
	if err := toml.NewEncoder(&text).Encode(raw); err != nil {
		return core.Project{}, nil
	}
	return toRun(loadProject(file, text.Bytes(), inh), file, text.Bytes(), inh), overridden
}

// AddTarget writes a new shared target at the end of config.toml, which must
// still hold the shared targets was.
func AddTarget(root string, was []map[string]any, t revier.Target) (TargetsWritten, error) {
	return editTargets(root, was, func(lines []string, have []revier.Target, raw []map[string]any) ([]string, []revier.Target, error) {
		lines = appendTarget(lines, t.Name)
		old := revier.Target{Name: t.Name}
		lines, err := applyTarget(lines, len(have), old, map[string]any{}, TargetEdit{Target: t, PanelFrom: newPanels(panelCount(t))})
		return lines, append(slices.Clone(have), t), err
	})
}

// ReplaceTarget writes the i-th shared target as e says.
func ReplaceTarget(root string, i int, was []map[string]any, e TargetEdit) (TargetsWritten, error) {
	return editTargets(root, was, func(lines []string, have []revier.Target, raw []map[string]any) ([]string, []revier.Target, error) {
		if i >= len(have) {
			return nil, nil, ErrTargetsChanged
		}
		lines, err := applyTarget(lines, i, have[i], raw[i], e)
		want := slices.Clone(have)
		want[i] = e.Target
		return lines, want, err
	})
}

// RemoveTarget deletes the i-th shared target. Its tables and values go; its
// comments stay.
func RemoveTarget(root string, i int, was []map[string]any) (TargetsWritten, error) {
	return editTargets(root, was, func(lines []string, have []revier.Target, _ []map[string]any) ([]string, []revier.Target, error) {
		if i >= len(have) {
			return nil, nil, ErrTargetsChanged
		}
		e := targetEntries(lines)[i]
		return dropLines(lines, e.start, e.end), slices.Delete(slices.Clone(have), i, i+1), nil
	})
}

// editTargets runs one change to the [[target]] entries of config.toml, and
// writes it only if it parses, decodes to the targets the change meant, and
// leaves every project loading.
func editTargets(root string, was []map[string]any, change func(lines []string, have []revier.Target, raw []map[string]any) ([]string, []revier.Target, error)) (TargetsWritten, error) {
	path := File(root)
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return TargetsWritten{}, fmt.Errorf("%s: %w", path, err)
	}
	cfg, err := parse(old)
	if err != nil {
		return TargetsWritten{}, fmt.Errorf("%s: %w", path, err)
	}
	if (len(cfg.Targets) > 0 || len(was) > 0) && !reflect.DeepEqual(cfg.Targets, was) {
		return TargetsWritten{}, ErrTargetsChanged
	}
	lines := strings.Split(string(old), "\n")
	if len(targetEntries(lines)) != len(cfg.Targets) {
		return TargetsWritten{}, fmt.Errorf("%s: the shared targets are not written as [[target]] tables; change them by hand", path)
	}
	lines, want, err := change(lines, ListTargets(cfg.Targets), cfg.Targets)
	if err != nil {
		return TargetsWritten{}, fmt.Errorf("%s: %w", path, err)
	}
	text := strings.Join(lines, "\n")
	next, err := parse([]byte(text))
	if err != nil {
		return TargetsWritten{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := problemsAdded(cfg, next); err != nil {
		return TargetsWritten{}, fmt.Errorf("%s: %w", path, err)
	}
	if !sameTargets(ListTargets(next.Targets), want) {
		return TargetsWritten{}, fmt.Errorf("%s: the shared targets did not come out as written; change them by hand", path)
	}
	// A shared target is part of every project, so this write can break
	// projects the editor never opened. It is refused for what it breaks, not
	// for what is already broken: a project that does not load today must not
	// be able to lock the config screen against every other edit. The two
	// loads read the same files, so before is taken first: a file changed
	// between them must read as the change this write did not make, not as a
	// breakage it did.
	dir := ProjectsDir(root)
	before, err := LoadProjects(dir, cfg.Inherited())
	if err != nil {
		return TargetsWritten{}, err
	}
	projects, err := LoadProjects(dir, next.Inherited())
	if err != nil {
		return TargetsWritten{}, err
	}
	if err := brokenBy(before, projects); err != nil {
		return TargetsWritten{}, fmt.Errorf("not written, it would break %w", err)
	}
	if err := replaceFile(path, []byte(text)); err != nil {
		return TargetsWritten{}, err
	}
	if forDesktop {
		// As this process runs them, like Load.
		inh := next.Inherited()
		inh.Away = true
		if projects, err = LoadProjects(dir, inh); err != nil {
			return TargetsWritten{}, err
		}
	}
	return TargetsWritten{Shared: next.Targets, Projects: projects}, nil
}

// brokenBy names what this write would cost: each project with a problem in
// after that it did not have in before. A problem a project already had is
// left out, and so is one this write repairs; a project with one broken
// target of its own still vetoes the loss of the shared home it opens with.
func brokenBy(before, after []core.Project) error {
	prior := make(map[revier.ProjectName]core.Project, len(before))
	for _, p := range before {
		prior[p.Name] = p
	}
	var errs []error
	for _, p := range after {
		was, known := prior[p.Name]
		if !known {
			continue
		}
		if probs := newProblems(was, p); len(probs) > 0 {
			errs = append(errs, fmt.Errorf("%s: %w", p.Name, errors.Join(probs...)))
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("%s: %w", core.Count(len(errs), "project"), errors.Join(errs...))
}

// sameTargets compares targets as they serialize, so an empty list and a
// missing one are the same, as they are in TOML.
func sameTargets(a, b []revier.Target) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(ja) == string(jb)
}

// applyTarget writes into entry i every value of e.Target that differs from
// old. raw is the entry as TOML decoded it, for the keys of a match the
// screen does not show.
func applyTarget(lines []string, i int, old revier.Target, raw map[string]any, e TargetEdit) ([]string, error) {
	t := e.Target
	var err error
	for _, kv := range []struct {
		key      string
		old, new any
	}{
		{"name", string(old.Name), string(t.Name)},
		{"key", old.Key, t.Key},
		{"home", old.Home, t.Home},
		{"prefer", string(old.Prefer), string(t.Prefer)},
	} {
		if lines, err = putValue(lines, i, "target", kv.key, kv.old, kv.new); err != nil {
			return nil, err
		}
	}
	for _, r := range []struct {
		kind     string
		old, new *revier.Realization
	}{
		{"runtime", old.Runtime, t.Runtime},
		{"window", old.Window, t.Window},
	} {
		path := "target." + r.kind
		if r.new == nil {
			if r.old != nil {
				lines = dropTables(lines, i, path)
			}
			continue
		}
		o := r.old
		if o == nil {
			o = &revier.Realization{}
		}
		for _, kv := range []struct {
			key      string
			old, new any
		}{
			{"name", o.Name, r.new.Name},
			{"launch", o.Launch, r.new.Launch},
			{"dir", o.Dir, r.new.Dir},
			{"place", o.Place, r.new.Place},
			{"inside", string(o.Inside), string(r.new.Inside)},
			{"tabs", o.Tabs, r.new.Tabs},
			{"active", string(o.Active), string(r.new.Active)},
		} {
			if lines, err = putValue(lines, i, path, kv.key, kv.old, kv.new); err != nil {
				return nil, err
			}
		}
		if o.Match != r.new.Match {
			rawRealization, _ := raw[r.kind].(map[string]any)
			rawMatch, _ := rawRealization["match"].(map[string]any)
			if lines, err = putMatch(lines, i, path, rawMatch, r.new.Match); err != nil {
				return nil, err
			}
		}
		if r.kind == "runtime" {
			if lines, err = putPanels(lines, i, o.Panels, r.new.Panels, e.PanelFrom); err != nil {
				return nil, err
			}
		}
	}
	return putCommand(lines, i, old.Command, t.Command)
}

// putCommand writes a target's command, [target.command].
func putCommand(lines []string, i int, old, c *revier.Command) ([]string, error) {
	const path = "target.command"
	if c == nil {
		if old != nil {
			lines = dropTables(lines, i, path)
		}
		return lines, nil
	}
	if old == nil {
		old = &revier.Command{}
	}
	var err error
	for _, kv := range []struct {
		key      string
		old, new any
	}{
		{"run", old.Run, c.Run},
		{"timeout", old.Timeout, c.Timeout},
	} {
		if lines, err = putValue(lines, i, path, kv.key, kv.old, kv.new); err != nil {
			return nil, err
		}
	}
	return lines, nil
}

// putValue writes key under the table path of entry i when the value
// changed: set, or removed when the new value is empty. A missing table is
// added at the end of the entry.
func putValue(lines []string, i int, path, key string, old, value any) ([]string, error) {
	if reflect.DeepEqual(old, value) || isEmpty(old) && isEmpty(value) {
		return lines, nil
	}
	if isEmpty(value) {
		if t, ok := tableIn(lines, i, path); ok {
			lines = deleteKey(lines, t, key)
		}
		return lines, nil
	}
	literal, err := literalOf(value)
	if err != nil {
		return nil, fmt.Errorf("%s.%s: %w", path, key, err)
	}
	return putLiteral(lines, i, path, key, literal), nil
}

func putLiteral(lines []string, i int, path, key, literal string) []string {
	t, ok := tableIn(lines, i, path)
	if !ok {
		lines = addTable(lines, i, path, false)
		t, _ = tableIn(lines, i, path)
	}
	return putKey(lines, t, key, literal)
}

// putMatch writes a realization's match. A match written as a table of its
// own is changed key by key; otherwise it is an inline table, written whole
// with the keys the screen does not show kept.
func putMatch(lines []string, i int, path string, raw map[string]any, m revier.Match) ([]string, error) {
	values := map[string]any{"class": m.Class, "title": m.Title, "pid": int64(m.PID)}
	if t, ok := tableIn(lines, i, path+".match"); ok {
		for _, key := range []string{"class", "title", "pid"} {
			if isEmpty(values[key]) || values[key] == int64(0) {
				lines = deleteKey(lines, t, key)
				t, _ = tableIn(lines, i, path+".match")
				continue
			}
			literal, err := literalOf(values[key])
			if err != nil {
				return nil, err
			}
			lines = putKey(lines, t, key, literal)
			t, _ = tableIn(lines, i, path+".match")
		}
		return lines, nil
	}
	merged := map[string]any{}
	maps.Copy(merged, raw)
	for k, v := range values {
		if isEmpty(v) || v == int64(0) {
			delete(merged, k)
		} else {
			merged[k] = v
		}
	}
	if len(merged) == 0 {
		if t, ok := tableIn(lines, i, path); ok {
			lines = deleteKey(lines, t, "match")
		}
		return lines, nil
	}
	literal, err := inlineTable(merged)
	if err != nil {
		return nil, err
	}
	return putLiteral(lines, i, path, "match", literal), nil
}

// inlineTable writes a table on one line, class and title first.
func inlineTable(t map[string]any) (string, error) {
	keys := slices.Collect(maps.Keys(t))
	rank := map[string]int{"class": 0, "title": 1, "pid": 2}
	slices.SortFunc(keys, func(a, b string) int {
		ra, oka := rank[a]
		rb, okb := rank[b]
		switch {
		case oka && okb:
			return cmp.Compare(ra, rb)
		case oka:
			return -1
		case okb:
			return 1
		}
		return cmp.Compare(a, b)
	})
	parts := make([]string, len(keys))
	for j, k := range keys {
		literal, err := literalOf(t[k])
		if err != nil {
			return "", err
		}
		parts[j] = k + " = " + literal
	}
	return "{ " + strings.Join(parts, ", ") + " }", nil
}

// putPanels writes a runtime realization's panels. A panel deleted on the
// screen loses its entry, a kept one is changed value by value, and a new one
// is added after the last.
func putPanels(lines []string, i int, old, panels []revier.PanelSpec, from []int) ([]string, error) {
	const path = "target.runtime.panels"
	if len(arrayTables(lines, i, path)) != len(old) {
		return nil, fmt.Errorf("the panels are not written as [[%s]] tables; change them by hand", path)
	}
	kept := map[int]bool{}
	for _, f := range from {
		if f >= 0 {
			kept[f] = true
		}
	}
	for j := len(old) - 1; j >= 0; j-- {
		if !kept[j] {
			t := arrayTables(lines, i, path)[j]
			lines = dropLines(lines, t.header, t.end)
		}
	}
	// A kept panel's entry is found by its rank among the kept ones.
	rank := 0
	for k, p := range panels {
		f := -1
		if k < len(from) {
			f = from[k]
		}
		if f < 0 {
			continue
		}
		was := old[f]
		for _, kv := range []struct {
			key      string
			old, new any
		}{
			{"kind", string(was.Kind), string(p.Kind)},
			{"title", was.Title, p.Title},
			{"command", was.Command, p.Command},
			{"agent", was.Agent, p.Agent},
		} {
			if reflect.DeepEqual(kv.old, kv.new) || isEmpty(kv.old) && isEmpty(kv.new) {
				continue
			}
			t := arrayTables(lines, i, path)[rank]
			if isEmpty(kv.new) {
				lines = deleteKey(lines, t, kv.key)
				continue
			}
			literal, err := literalOf(kv.new)
			if err != nil {
				return nil, err
			}
			lines = putKey(lines, t, kv.key, literal)
		}
		rank++
	}
	for k, p := range panels {
		if k < len(from) && from[k] >= 0 {
			continue
		}
		lines = addTable(lines, i, path, true)
		all := arrayTables(lines, i, path)
		t := all[len(all)-1]
		for _, kv := range []struct {
			key   string
			value any
		}{{"kind", string(p.Kind)}, {"title", p.Title}, {"command", p.Command}, {"agent", p.Agent}} {
			if isEmpty(kv.value) {
				continue
			}
			literal, err := literalOf(kv.value)
			if err != nil {
				return nil, err
			}
			lines = putKey(lines, t, kv.key, literal)
			t = arrayTables(lines, i, path)[len(all)-1]
		}
	}
	return lines, nil
}

// entry is the lines of one [[target]]: its header, and the line after the
// last line of its last sub-table.
type entry struct{ start, end int }

// targetEntries is every [[target]] of a file, in file order.
func targetEntries(lines []string) []entry {
	var out []entry
	for _, t := range tables(lines) {
		switch {
		case t.array && t.name == "target":
			out = append(out, entry{t.header, t.end})
		case len(out) > 0 && strings.HasPrefix(t.name, "target.") && out[len(out)-1].end == t.header:
			out[len(out)-1].end = t.end
		}
	}
	return out
}

// tableIn is the table called path in entry i: the entry's own header for
// "target", a sub-table otherwise.
func tableIn(lines []string, i int, path string) (table, bool) {
	e := targetEntries(lines)[i]
	for _, t := range tables(lines) {
		if t.header < e.start || t.header >= e.end {
			continue
		}
		if path == "target" && t.header == e.start || !t.array && t.name == path {
			return t, true
		}
	}
	return table{}, false
}

// arrayTables is every array entry called path in entry i, in order.
func arrayTables(lines []string, i int, path string) []table {
	e := targetEntries(lines)[i]
	var out []table
	for _, t := range tables(lines) {
		if t.header >= e.start && t.header < e.end && t.array && t.name == path {
			out = append(out, t)
		}
	}
	return out
}

// addTable adds the header of table path to entry i: after the tables it
// belongs under, or at the end of the entry. It is indented two spaces a
// level, as the project files are.
func addTable(lines []string, i int, path string, array bool) []string {
	e := targetEntries(lines)[i]
	parent := path[:strings.LastIndex(path, ".")]
	at := e.end
	for _, t := range tables(lines) {
		if t.header > e.start && t.header < e.end && (t.name == parent || strings.HasPrefix(t.name, parent+".")) {
			at = t.end
		}
	}
	// Before the blank lines that end the stretch, so the entry stays
	// separated from what follows it.
	for at > e.start+1 && strings.TrimSpace(lines[at-1]) == "" {
		at--
	}
	header := "[" + path + "]"
	if array {
		header = "[" + header + "]"
	}
	return slices.Insert(lines, at, strings.Repeat("  ", strings.Count(path, "."))+header)
}

// dropTables removes table path of entry i and every table under it.
func dropTables(lines []string, i int, path string) []string {
	for {
		e := targetEntries(lines)[i]
		var last *table
		for _, t := range tables(lines) {
			if t.header > e.start && t.header < e.end && (t.name == path || strings.HasPrefix(t.name, path+".")) {
				last = &t
			}
		}
		if last == nil {
			return lines
		}
		lines = dropLines(lines, last.header, last.end)
	}
}

func isEmpty(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.String, reflect.Slice, reflect.Map:
		return r.Len() == 0
	case reflect.Bool:
		return !r.Bool()
	}
	return false
}

func panelCount(t revier.Target) int {
	if t.Runtime == nil {
		return 0
	}
	return len(t.Runtime.Panels)
}
