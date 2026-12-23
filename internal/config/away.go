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
// (decisions/0082). A window or a command is then the desktop's to show, and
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

// WorkForDesktop has every project loaded from now on take the targets a
// desktop on another machine shows.
func WorkForDesktop() { forDesktop = true }

// WorkForThisMachine takes WorkForDesktop back.
func WorkForThisMachine() { forDesktop = false }

// seenFromAway is a target of a local project as another machine's desktop
// shows it: its remote runtime part here, else what the desktop shows of it,
// else the target as it is. A remote part that starts nothing, as an empty one,
// says that there is no difference.
func seenFromAway(target, remote map[string]any) map[string]any {
	runtime, _ := remote["runtime"].(map[string]any)
	if starts(runtime) {
		return with(target, "runtime", runtime)
	}
	window, _ := remote["window"].(map[string]any)
	command, _ := target["command"].(map[string]any)
	if !starts(window) && command == nil {
		return target
	}
	name, _ := target["name"].(string)
	run := map[string]any{"run": []any{DesktopRun, name, desktopName + "{{.Name}}", desktopGitURL + "{{.GitURL}}"}}
	if timeout, ok := command["timeout"]; ok {
		run["timeout"] = timeout
	}
	return with(target, "command", run)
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
// The project it returns is named "@<machine>:<name>", as no project file can
// be, so what this machine records of the run is never taken for a project of
// its own.
func (c *Config) DesktopTarget(machine string, target revier.TargetName, on revier.Project) (core.Project, error) {
	if err := errors.Join(ValidateName(on.Name), CanAddress(on.Name)); err != nil {
		return core.Project{}, err
	}
	if on.GitURL != "" {
		if err := ValidateGitURL(on.GitURL); err != nil {
			return core.Project{}, fmt.Errorf("git_url: %w", err)
		}
	}
	if on.Path != "" && !path.IsAbs(on.Path) {
		return core.Project{}, fmt.Errorf("path %q is not absolute", on.Path)
	}
	if err := validatePath(on.Path); err != nil {
		return core.Project{}, err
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
			shown = with(t, "window", window)
		case command != nil:
			if reads(command, ".Path") {
				return core.Project{}, fmt.Errorf("target %q reads {{.Path}}, which is a directory on %s", target, machine)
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
		if err := validateTargets(p, prepared)[0]; err != nil {
			return core.Project{}, err
		}
		if err := prepared.TargetErr(0); err != nil {
			return core.Project{}, err
		}
		prepared.Name = revier.ProjectName("@" + machine + ":" + string(on.Name))
		if prepared.Targets[0].Command != nil {
			// A command starts in the project's path, which is not here.
			prepared.Path = ""
		}
		return prepared, nil
	}
	return core.Project{}, noDesktopTarget(target)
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
