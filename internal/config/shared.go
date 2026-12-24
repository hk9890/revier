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
// (decisions/0059). A local project takes its local part, and a link its
// remote part (decisions/0232). The merge is on the tables as TOML decoded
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
// the two realizations. partsFor lifts the remote table onto the target for a
// link, so a key beside them would silently change that target's name, key or
// home for every link and for no local project. A command has no remote part:
// a link runs no command target.
func validateRemoteKeys(name string, remote map[string]any) []error {
	var errs []error
	// Sorted: problemsAdded compares the joined text of two parses.
	for _, k := range slices.Sorted(maps.Keys(remote)) {
		switch k {
		case "window", "runtime":
		case "command":
			errs = append(errs, fmt.Errorf("target %q: [target.remote] holds no command; a link runs no command target", name))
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

// decodeProject is the text of a project file with the shared targets merged
// in. It is parsed once as tables; the typed decode of the file alone runs
// only where it is the answer - a local project with no shared targets - or
// where the merge failed, so an error in the file is still reported against
// its own lines. The second answer is the targets the file writes the wrong
// part for, by name (validateParts): they decode without that part, and the
// caller that prepares the project refuses each.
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
	if _, ok := raw["name"]; ok {
		return revier.Project{}, nil, errNameKey
	}
	own := func() (revier.Project, error) {
		var p revier.Project
		_, err := toml.Decode(string(data), &p)
		return p, err
	}
	_, isLink := raw["remote"]
	ownTargets := tablesOf(raw["target"])
	parts := validateParts(ownTargets, isLink)
	if len(shared) == 0 && !isLink && !away {
		p, err := own()
		return p, parts, err
	}
	declared := map[string]bool{}
	for _, t := range ownTargets {
		name, _ := t["name"].(string)
		declared[name] = true
	}
	targets := mergeByName(shared, ownTargets)
	if away && !isLink {
		refuseOwnCommands(ownTargets, targets, parts)
	}
	raw["target"] = partsFor(targets, declared, isLink, away)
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
// project from another machine under [target.remote.window] and
// [target.remote.runtime] (decisions/0232): in a link, and on the desktop of
// another machine. Both parts together are only
// ever written in config.toml, where one target serves every project: a
// project file is one kind or the other, and writes the part of its kind. A
// command, [target.command], is a local part alone: a link has no command
// target.
//
// partsFor is the targets of one project with the part of its kind taken as
// the realization. A shared target with no part of that kind is not a target
// of that project at all - one with no remote part is local-only and no link
// has it, one with no local part is a link's and no local project has it.
// declared names the targets the project file writes itself: those stay
// whatever they hold, so a target of its own with no realization is refused
// by Validate against its own file rather than disappearing.
//
// For another machine's desktop a local project's targets are as that desktop
// shows them (seenFromAway).
func partsFor(targets []map[string]any, declared map[string]bool, isLink, away bool) []map[string]any {
	out := make([]map[string]any, 0, len(targets))
	for _, t := range targets {
		flat := maps.Clone(t)
		remote, _ := flat["remote"].(map[string]any)
		delete(flat, "remote")
		if isLink {
			// The two realizations alone: any other key under [target.remote]
			// is refused by name (validateRemoteKeys), and lifted it would
			// change the name the refusal is laid on.
			// A command is a local part alone, and a link drops it.
			delete(flat, "window")
			delete(flat, "runtime")
			delete(flat, "command")
			for _, k := range []string{"window", "runtime"} {
				if v, ok := remote[k]; ok {
					flat[k] = v
				}
			}
		} else if away {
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

// localOnly is the shared targets a link does not get, by name, and true for
// a command target (core.Project.LocalOnly). A target the link writes itself
// is its own, whatever config.toml holds of it.
func localOnly(shared []map[string]any, link revier.Project) map[revier.TargetName]bool {
	out := map[revier.TargetName]bool{}
	for _, t := range shared {
		name, _ := t["name"].(string)
		if _, has := link.Target(revier.TargetName(name)); has {
			continue
		}
		_, command := t["command"]
		out[revier.TargetName(name)] = command
	}
	return out
}

// validateParts refuses a target that writes the part of the other kind: a
// realization nothing would ever read is a target that silently does
// nothing, which is exactly what loading catches. The refusals are by target
// name, one target's mistake costing that target and not the project
// (decisions/0085): the part is dropped by partsFor either way, and
// loadProject lays the reason on the target once the project is prepared.
func validateParts(targets []map[string]any, isLink bool) map[revier.TargetName]error {
	out := map[revier.TargetName]error{}
	for i, t := range targets {
		name, _ := t["name"].(string)
		shown := name
		if shown == "" {
			shown = fmt.Sprintf("%d", i+1)
		}
		var errs []error
		if isLink {
			for _, k := range []string{"window", "runtime"} {
				if _, ok := t[k]; ok {
					errs = append(errs, fmt.Errorf("target %q: a link declares its realization under [target.remote.%s], because it reaches a project on another machine", shown, k))
				}
			}
			if _, ok := t["command"]; ok {
				errs = append(errs, fmt.Errorf("target %q: a link runs no command target", shown))
			}
			if remote, ok := t["remote"].(map[string]any); ok {
				errs = append(errs, validateRemoteKeys(shown, remote)...)
			}
		} else if _, ok := t["remote"]; ok {
			errs = append(errs, fmt.Errorf("target %q: [target.remote] is for a link, and this project is local; declare [target.window], [target.runtime] or [target.command]", shown))
		}
		if len(errs) > 0 {
			out[revier.TargetName(name)] = errors.Join(append([]error{out[revier.TargetName(name)]}, errs...)...)
		}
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
