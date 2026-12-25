package core

import (
	"fmt"
	"strings"
	"text/template"

	"github.com/hk9890/revier/pkg/revier"
)

// Render expands every template in a project's realizations and commands
// against the project itself. A host receives literal argv and literal match
// patterns and never sees a `{{ }}`, which is what keeps templating out of
// every adapter.
//
// The fields available are those of revier.Project: {{.Name}}, {{.Path}}, and
// {{.Vars.<key>}}, and in PrepareElsewhere {{.Remote.Host}} and
// {{.Remote.Project}} beside them. A realization whose Dir is empty once
// rendered gets dir, and every panel of a tab gets the tab's Dir.
//
// A target whose templates do not render is returned as it was written, and
// its error sits at the same index of the returned slice. The other targets
// are rendered and usable: one launch argv that cannot be built is that
// target's problem and no other's (decisions/0085).
func Render(p revier.Project, dir string) (revier.Project, []error) { return render(p, dir, p) }

// render is Render against data, what a template reads.
func render(p revier.Project, dir string, data any) (revier.Project, []error) {
	out := p
	out.Targets = make([]revier.Target, len(p.Targets))
	copy(out.Targets, p.Targets)
	errs := make([]error, len(p.Targets))

	for i := range out.Targets {
		for _, slot := range []**revier.Realization{&out.Targets[i].Window, &out.Targets[i].Runtime} {
			if *slot == nil {
				continue
			}
			r, err := renderRealization(data, **slot, dir)
			if err != nil {
				errs[i] = fmt.Errorf("target %q: %w", out.Targets[i].Name, err)
				break
			}
			*slot = &r
		}
		if cmd := out.Targets[i].Command; cmd != nil && errs[i] == nil {
			run, err := expandArgv(data, cmd.Run)
			if err != nil {
				errs[i] = fmt.Errorf("target %q: command run%w", out.Targets[i].Name, err)
				continue
			}
			out.Targets[i].Command = &revier.Command{Run: run, Timeout: cmd.Timeout}
		}
	}
	return out, errs
}

func renderRealization(data any, r revier.Realization, dir string) (revier.Realization, error) {
	out := r
	var err error

	if out.Name, err = expand(data, r.Name); err != nil {
		return revier.Realization{}, fmt.Errorf("name: %w", err)
	}
	if out.Dir, err = expand(data, r.Dir); err != nil {
		return revier.Realization{}, fmt.Errorf("dir: %w", err)
	}
	if out.Dir == "" {
		out.Dir = dir
	}
	if out.Match.Class, err = expand(data, r.Match.Class); err != nil {
		return revier.Realization{}, fmt.Errorf("match class: %w", err)
	}
	if out.Match.Title, err = expand(data, r.Match.Title); err != nil {
		return revier.Realization{}, fmt.Errorf("match title: %w", err)
	}
	if out.Place, err = expand(data, r.Place); err != nil {
		return revier.Realization{}, fmt.Errorf("place: %w", err)
	}
	if len(r.Launch) > 0 {
		if out.Launch, err = expandArgv(data, r.Launch); err != nil {
			return revier.Realization{}, fmt.Errorf("launch%w", err)
		}
	}
	if len(r.Panels) > 0 {
		out.Panels = make([]revier.PanelSpec, len(r.Panels))
		copy(out.Panels, r.Panels)
		for i, spec := range r.Panels {
			if out.Panels[i].Title, err = expand(data, spec.Title); err != nil {
				return revier.Realization{}, fmt.Errorf("panel[%d] title: %w", i, err)
			}
			// Every panel starts where the realization does unless a restore
			// says otherwise, and that fallback is decided once, here, rather
			// than in every runtime.
			if out.Panels[i].Dir == "" {
				out.Panels[i].Dir = out.Dir
			}
			if len(spec.Command) == 0 {
				continue
			}
			cmd, err := expandArgv(data, spec.Command)
			if err != nil {
				return revier.Realization{}, fmt.Errorf("panel[%d] command%w", i, err)
			}
			out.Panels[i].Command = cmd
		}
	}
	return out, nil
}

// readsTemplate reports whether expand renders s as a template.
func readsTemplate(s string) bool { return strings.Contains(s, "{{") }

// expand renders one string. A template referring to a missing key is an
// error rather than an empty string: a launch argv silently losing an argument
// is far harder to diagnose than a refusal at load.
func expand(data any, s string) (string, error) {
	if !readsTemplate(s) {
		return s, nil
	}
	t, err := template.New("realization").Option("missingkey=error").Parse(s)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := t.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

// expandArgv renders an argv list, and refuses an argument that renders to
// nothing. A template over a value the project leaves
// empty - a git_url it does not record, a var written blank - hands the
// program an empty argument, which it reads as the current directory, an
// empty pattern or a missing operand, and nothing says why. The error names
// the index, because an argv is read by position. A word written empty is
// not rendered and stays: the file says so, and `-m ""` is an argument.
func expandArgv(data any, argv []string) ([]string, error) {
	out := make([]string, len(argv))
	for i, arg := range argv {
		var err error
		if out[i], err = expand(data, arg); err != nil {
			return nil, fmt.Errorf("[%d]: %w", i, err)
		}
		if out[i] == "" && arg != "" {
			return nil, fmt.Errorf("[%d]: %q renders to an empty argument", i, arg)
		}
	}
	return out, nil
}

// RenderArgv expands an argv list against a project, for a configured action
// or an agent's command. It uses the rules that render a realization's launch
// argv, so a user learns one template language.
func RenderArgv(p revier.Project, argv []string) ([]string, error) {
	out, err := expandArgv(p, argv)
	if err != nil {
		return nil, fmt.Errorf("argv%w", err)
	}
	return out, nil
}
