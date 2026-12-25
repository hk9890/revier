package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/hk9890/revier/pkg/revier"
)

// A shared target is a [[target]] table in config.toml. Every project file
// gets it, merged with the project's own target of the same name
// (decisions/0059). The merge is on the tables as TOML decoded
// them, not on revier.Target, because a decoded struct cannot tell a field
// the project left out from one it set to its zero value.
//
// A table merges key by key, at every depth: a project that writes
// `match = { title = "..." }` keeps the shared class. Any other value - a
// string, a bool, a list such as panels or launch - replaces the shared one
// whole.

// validateShared refuses a shared target that no project could use: one with
// no name, a name given twice, or a value of the wrong type. One error per
// target, parallel to shared and nil where the target is sound, so the
// refused one reaches no project and the others reach every one. Whether a
// target is complete - a realization, a match - is checked per project,
// after the merge, because a project may supply what it leaves out.
func validateShared(shared []map[string]any) []error {
	out := make([]error, len(shared))
	seen := map[string]bool{}
	for i, t := range shared {
		var errs []error
		name, _ := t["name"].(string)
		if name == "" {
			out[i] = fmt.Errorf("target %d has no name", i+1)
			continue
		}
		if seen[name] {
			errs = append(errs, fmt.Errorf("target %q declared twice", name))
		}
		seen[name] = true
		var typed revier.Target
		if err := recode(t, &typed); err != nil {
			errs = append(errs, fmt.Errorf("target %q: %w", name, err))
		}
		if remote, ok := t["remote"].(map[string]any); ok {
			var parts struct {
				Window  *revier.Realization `toml:"window"`
				Runtime *revier.Realization `toml:"runtime"`
			}
			if err := recode(remote, &parts); err != nil {
				errs = append(errs, fmt.Errorf("target %q remote: %w", name, err))
			}
			errs = append(errs, validateRemoteKeys(name, remote)...)
		}
		out[i] = errors.Join(errs...)
	}
	return out
}

// validateRemoteKeys refuses a key under [target.remote] that is not one of
// the two realizations: nothing reads it there. A command has no remote part,
// because the desktop the person sits at runs the target's one command.
func validateRemoteKeys(name string, remote map[string]any) []error {
	var errs []error
	// Sorted: problemsAdded compares the joined text of two parses.
	for _, k := range slices.Sorted(maps.Keys(remote)) {
		switch k {
		case "window", "runtime":
		case "command":
			errs = append(errs, fmt.Errorf("target %q: [target.remote] holds no command; [target.command] runs on the desktop you sit at, wherever the project is", name))
		default:
			errs = append(errs, fmt.Errorf("target %q: [target.remote] holds a window and a runtime realization; %q belongs on the target itself", name, k))
		}
	}
	return errs
}

// errNameKey refuses a project file that names itself. The file name is the
// project's name, and a key that could disagree with it
// would be ignored without a word.
var errNameKey = errors.New("name is not read: the file name is the project's name; delete the line")

// errLink refuses a project file with a [remote] table, which earlier releases
// read as a link to a project on another machine. Such a file must act on
// nothing here: its path is a directory of that machine.
func errLink(remote any) error {
	machine := "<machine>"
	if table, ok := remote.(map[string]any); ok {
		if host, ok := table["host"].(string); ok && ValidHost(host) == nil {
			machine = host
		}
	}
	return fmt.Errorf("[remote] is not read: links are gone; delete the file, and reach the project on its machine with alt+r or `revier --on %s`", machine)
}

// decodeProject is the text of a project file with the shared targets merged
// in. It is parsed once as tables; the typed decode of the file alone runs
// only where it is the answer - with no shared targets - or where the merge
// failed, so an error in the file is still reported against its own lines. The
// second answer is the targets the file writes a [target.remote] for, by name
// (refuseRemoteParts): they decode without it, and the caller that prepares the
// project refuses each.
func decodeProject(data []byte, shared []map[string]any) (revier.Project, map[revier.TargetName]error, error) {
	return decodeProjectFor(data, shared, false)
}

// decodeProjectFor is decodeProject, with away for another machine's desktop
// (Inherited.Away).
func decodeProjectFor(data []byte, shared []map[string]any, away bool) (revier.Project, map[revier.TargetName]error, error) {
	var raw map[string]any
	if _, err := toml.Decode(string(data), &raw); err != nil {
		return revier.Project{}, nil, err
	}
	if remote, ok := raw["remote"]; ok {
		return revier.Project{}, nil, errLink(remote)
	}
	if _, ok := raw["name"]; ok {
		return revier.Project{}, nil, errNameKey
	}
	own := func() (revier.Project, error) {
		var p revier.Project
		_, err := toml.Decode(string(data), &p)
		return p, err
	}
	ownTargets := tablesOf(raw["target"])
	parts := refuseRemoteParts(ownTargets)
	if len(shared) == 0 && !away {
		p, err := own()
		return p, parts, err
	}
	declared := map[string]bool{}
	for _, t := range ownTargets {
		name, _ := t["name"].(string)
		declared[name] = true
	}
	targets := mergeByName(shared, ownTargets)
	if away {
		refuseOwnCommands(ownTargets, targets, parts)
	}
	raw["target"] = partsFor(targets, declared, away)
	var merged revier.Project
	if err := recode(raw, &merged); err != nil {
		if p, ownErr := own(); ownErr != nil {
			return p, parts, ownErr
		}
		return revier.Project{}, parts, fmt.Errorf("with the shared targets of config.toml: %w", err)
	}
	return merged, parts, nil
}

// A target carries a realization for a person at the project's machine under
// [target.window] and [target.runtime], and one for a person who looks at the
// project from the desktop of another machine under [target.remote.window] and
// [target.remote.runtime] (decisions/0232). The remote part is only ever
// written in config.toml, where one target serves every project.
//
// partsFor is the targets of one project without their remote part, or, with
// away, as another machine's desktop shows them (seenFromAway). A shared target
// that is left with nothing to run is not a target of the project at all.
// declared names the targets the project file writes itself: those stay
// whatever they hold, so a target of its own with no realization is refused
// by Validate against its own file rather than disappearing.
func partsFor(targets []map[string]any, declared map[string]bool, away bool) []map[string]any {
	out := make([]map[string]any, 0, len(targets))
	for _, t := range targets {
		flat := maps.Clone(t)
		remote, _ := flat["remote"].(map[string]any)
		delete(flat, "remote")
		if away {
			flat = seenFromAway(flat, remote)
		}
		name, _ := flat["name"].(string)
		_, window := flat["window"]
		_, runtime := flat["runtime"]
		_, command := flat["command"]
		if !window && !runtime && !command && !declared[name] {
			continue
		}
		out = append(out, flat)
	}
	return out
}

// refuseRemoteParts refuses each target of a project file that writes a
// [target.remote], which is read from config.toml alone. The refusals are by
// target name, one target's mistake costing that target and not the project
// (decisions/0085): partsFor drops the part, and loadProject lays the reason on
// the target once the project is prepared.
func refuseRemoteParts(targets []map[string]any) map[revier.TargetName]error {
	out := map[revier.TargetName]error{}
	for i, t := range targets {
		if _, ok := t["remote"]; !ok {
			continue
		}
		name, _ := t["name"].(string)
		shown := name
		if shown == "" {
			shown = fmt.Sprintf("%d", i+1)
		}
		out[revier.TargetName(name)] = fmt.Errorf("target %q: [target.remote] goes in config.toml, not in a project file; declare [target.window], [target.runtime] or [target.command]", shown)
	}
	return out
}

// mergeByName is the shared tables, each merged with the project's own of
// the same name, then the project's tables the shared ones do not name, in
// the project's order: the targets, and the named agents.
func mergeByName(shared, own []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(shared)+len(own))
	at := map[string]int{}
	for _, t := range shared {
		name, _ := t["name"].(string)
		at[name] = len(out)
		out = append(out, t)
	}
	for _, t := range own {
		name, _ := t["name"].(string)
		if i, ok := at[name]; ok && name != "" {
			out[i] = mergeTable(out[i], t)
			continue
		}
		out = append(out, t)
	}
	return out
}

// mergeTable is base with over written onto it. Neither is changed: the
// shared tables are read by every project.
func mergeTable(base, over map[string]any) map[string]any {
	out := maps.Clone(base)
	for k, v := range over {
		b, bok := out[k].(map[string]any)
		o, ook := v.(map[string]any)
		if bok && ook {
			out[k] = mergeTable(b, o)
			continue
		}
		out[k] = v
	}
	return out
}

// tablesOf is a decoded array of tables. An array of inline tables decodes as
// []any, and is taken the same way.
func tablesOf(v any) []map[string]any {
	switch v := v.(type) {
	case []map[string]any:
		return v
	case []any:
		out := make([]map[string]any, 0, len(v))
		for _, e := range v {
			if t, ok := e.(map[string]any); ok {
				out = append(out, t)
			}
		}
		return out
	}
	return nil
}

// recode decodes tables TOML already decoded into a typed value, by writing
// them out as TOML and reading that back.
func recode(tables any, into any) error {
	var b strings.Builder
	if err := toml.NewEncoder(&b).Encode(tables); err != nil {
		return err
	}
	_, err := toml.Decode(b.String(), into)
	return err
}

// inherited is what a project gets from the config.toml under root.
func inherited(root string) (Inherited, error) {
	cfg, err := Read(root)
	if err != nil {
		return Inherited{}, err
	}
	return cfg.Inherited(), nil
}
