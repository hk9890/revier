package config

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"strings"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// A process that works for the desktop of another machine (decisions/0231)
// reads the same files, and takes the remote part of each shared target: what
// the target is for a person who looks at the project from another machine
// (decisions/0232). A window or a command is then the desktop's to show, and
// this machine only names the target.

// DesktopRun is the program of the command a target gets in place of what the
// desktop shows for it: the runner of the process asks the desktop for the
// target, and starts nothing.
const DesktopRun = "revier-desktop"

// The words of a DesktopRun command after the target's name: the facts of the
// project, each after its word, since a value can be empty.
const (
	desktopName   = "name="
	desktopGitURL = "git_url="
)

// forDesktop says that this process works for another machine's desktop.
var forDesktop bool

// WorkForDesktop has Load, from now on, give each project the targets a desktop
// on another machine shows. What an edit reads and checks stays what the files
// say.
func WorkForDesktop() { forDesktop = true }

// toRun is p, which an edit loaded from data, as this process runs it.
func toRun(p core.Project, file string, data []byte, inh Inherited) core.Project {
	if !forDesktop {
		return p
	}
	inh.Away = true
	return loadProject(file, data, inh)
}

// seenFromAway is a target of a project as another machine's desktop
// shows it: its remote runtime part here, else what the desktop shows of it,
// else the target as it is. A remote part that starts nothing, as an empty one,
// says that there is no difference. The workspace stays one, whatever a remote
// part says of it: its home, and each tab in the place that
// lists it.
func seenFromAway(target, remote map[string]any) map[string]any {
	runtime, _ := remote["runtime"].(map[string]any)
	local, _ := target["runtime"].(map[string]any)
	inside, tab := local["inside"]
	switch home, _ := target["home"].(bool); {
	case home, tab && (!starts(runtime) || runtime["inside"] != inside):
		return target
	case starts(runtime):
		return with(target, "runtime", runtime)
	}
	window, _ := remote["window"].(map[string]any)
	command, _ := target["command"].(map[string]any)
	if !starts(window) && command == nil {
		return target
	}
	name, _ := target["name"].(string)
	run := map[string]any{"run": []any{DesktopRun, name, desktopName + "{{.Name}}", desktopGitURL + "{{.GitURL}}"}}
	switch timeout, ok := command["timeout"]; {
	case starts(window):
		// The desktop waits for the window as for one of its own.
		run["timeout"] = core.MaxRunWait.String()
	case ok:
		run["timeout"] = timeout
	}
	asked := with(target, "command", run)
	delete(asked, "prefer")
	return asked
}

// refuseOwnCommands lays on each target whose command the desktop would have to
// run, and the project file writes itself, why it does not run from another
// machine: the desktop has its own config.toml and not this file, and would run
// the shared command in its place. targets are the project's, merged.
func refuseOwnCommands(own, targets []map[string]any, parts map[revier.TargetName]error) {
	for _, t := range own {
		name, _ := t["name"].(string)
		if _, ok := t["command"]; !ok {
			continue
		}
		for _, merged := range targets {
			remote, _ := merged["remote"].(map[string]any)
			window, _ := remote["window"].(map[string]any)
			seen, _ := seenFromAway(merged, remote)["command"].(map[string]any)
			if merged["name"] != name || seen == nil || starts(window) {
				continue
			}
			parts[revier.TargetName(name)] = errors.Join(parts[revier.TargetName(name)],
				fmt.Errorf("target %q: its [target.command] is in the project file, which the desktop you sit at does not have; only a command of config.toml runs from another machine", name))
		}
	}
}

// starts reports a realization that says what to start.
func starts(r map[string]any) bool {
	_, launch := r["launch"]
	_, panels := r["panels"]
	return launch || panels
}

// with is the target with the one realization in place of all it had.
func with(target map[string]any, kind string, r map[string]any) map[string]any {
	out := maps.Clone(target)
	for _, k := range []string{"window", "runtime", "command"} {
		delete(out, k)
	}
	out[kind] = r
	return out
}

// DesktopFacts reads the command seenFromAway writes: the target, and the
// project's name and repository. ok is false for any other command.
func DesktopFacts(argv []string) (target revier.TargetName, p revier.Project, ok bool) {
	if len(argv) != 4 || argv[0] != DesktopRun {
		return "", revier.Project{}, false
	}
	return revier.TargetName(argv[1]), revier.Project{
		Name: revier.ProjectName(strings.TrimPrefix(argv[2], desktopName)), GitURL: strings.TrimPrefix(argv[3], desktopGitURL),
	}, true
}

// DesktopTarget is the target of that name of this desktop's config.toml, for a
// project of another machine: its remote window, else its command. on is what
// the machine says of the project, checked here as a project file's values are.
//
// The project's path is that machine's. A window's launch can hand it to a
// program that reaches there, and a command that reads it is refused: it would
// look for the directory here.
//
// The path is template data and nothing more: no window starts in it, since it
// is no directory here. {{.Remote.Host}} and {{.Remote.Project}} are template
// data too, and what is returned carries neither.
//
// The project it returns is named "@<machine>:<name>", as no project file can
// be, so what this machine records of the run is never taken for a project of
// its own.
func (c *Config) DesktopTarget(machine string, target revier.TargetName, on revier.Project) (core.Project, error) {
	if err := checkFacts(on); err != nil {
		return core.Project{}, fmt.Errorf("%s: %w", machine, err)
	}
	for _, t := range Usable(c.Targets) {
		if t["name"] != string(target) {
			continue
		}
		remote, _ := t["remote"].(map[string]any)
		window, _ := remote["window"].(map[string]any)
		command, _ := t["command"].(map[string]any)
		var shown map[string]any
		switch {
		case starts(window):
			if reads(window, ".Path") {
				if err := checkPath(on.Path); err != nil {
					return core.Project{}, fmt.Errorf("%s: %w", machine, err)
				}
			}
			shown = with(t, "window", window)
		case command != nil:
			if reads(command, ".Path") {
				return core.Project{}, fmt.Errorf("target %q reads {{.Path}}, which is a directory on %s", target, machine)
			}
			if reads(command, ".Vars") {
				return core.Project{}, fmt.Errorf("target %q reads {{.Vars}}, which %s keeps in the project's file", target, machine)
			}
			shown = with(t, "command", command)
		default:
			return core.Project{}, noDesktopTarget(target)
		}
		delete(shown, "remote")
		var p revier.Project
		if err := recode(map[string]any{"target": []map[string]any{shown}}, &p); err != nil {
			return core.Project{}, err
		}
		p.Name, p.Path, p.GitURL = on.Name, on.Path, on.GitURL
		p.Remote = &revier.Link{Host: machine, Project: on.Name}
		prepared := core.PrepareProject(p)
		prepared.Remote = nil
		if w := prepared.Targets[0].Window; w != nil && p.Targets[0].Window.Dir == "" {
			w.Dir = ""
		}
		if err := validateTargets(p, prepared)[0]; err != nil {
			return core.Project{}, err
		}
		if err := prepared.TargetErr(0); err != nil {
			return core.Project{}, err
		}
		prepared.Name = core.AwayProject(machine, on.Name)
		if prepared.Targets[0].Command != nil {
			// A command starts in the project's path, which is not here.
			prepared.Path = ""
		}
		return prepared, nil
	}
	return core.Project{}, noDesktopTarget(target)
}

// checkFacts refuses what another machine says of a project where a command of
// this desktop could take it for more than a value: an option, a second word,
// or a word a shell reads. That machine can be one that somebody else runs.
func checkFacts(on revier.Project) error {
	if err := errors.Join(ValidateName(on.Name), CanAddress(on.Name)); err != nil {
		return err
	}
	if on.GitURL != "" {
		if err := ValidateGitURL(on.GitURL); err != nil {
			return fmt.Errorf("git_url: %w", err)
		}
	}
	return errors.Join(checkFact("name", string(on.Name)), checkFact("git_url", on.GitURL))
}

// checkPath is checkFacts for the path, asked only where a target reads it: a
// path with a space is a good one for every other target.
func checkPath(p string) error {
	if !path.IsAbs(p) {
		return fmt.Errorf("path %q is not absolute", p)
	}
	return checkFact("path", p)
}

func checkFact(what, value string) error {
	if err := oneWord(value); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if strings.HasPrefix(value, "-") {
		return fmt.Errorf("%s %q starts with a dash, which a command reads as an option", what, value)
	}
	if strings.ContainsAny(value, shellWords) {
		return fmt.Errorf("%s %q contains a shell metacharacter", what, value)
	}
	return nil
}

func noDesktopTarget(target revier.TargetName) error {
	return fmt.Errorf("config.toml of the desktop you sit at has no [target.command] and no [target.remote.window] for target %q", target)
}

// reads reports whether a template anywhere in v names field.
func reads(v any, field string) bool {
	switch v := v.(type) {
	case string:
		return strings.Contains(v, "{{") && strings.Contains(v, field)
	case []any:
		for _, e := range v {
			if reads(e, field) {
				return true
			}
		}
	case map[string]any:
		for _, e := range v {
			if reads(e, field) {
				return true
			}
		}
	}
	return false
}
