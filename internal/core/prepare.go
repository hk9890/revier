package core

import (
	"fmt"
	"time"

	"github.com/hk9890/revier/pkg/revier"
)

// Project is a revier.Project prepared for the hot path: every realization
// rendered and every match compiled, once, when the configuration is loaded.
// A survey and a press take this form and render or compile nothing of their own, so
// a refresh re-derives nothing from inputs that have not changed since load.
//
// The embedded Project is the rendered one: its realizations are what a host
// receives, and what --json prints. The zero value is unusable; construct one
// with PrepareProject or PrepareElsewhere.
type Project struct {
	revier.Project

	// File is the project file this was loaded from, for the surface that
	// edits or removes it. Empty for a project built in memory.
	File string

	// Invalid is why nothing in this project can run: its file did not
	// parse, or a rule about the project as a whole refused it. The project
	// is kept and listed anyway - a file that vanishes from the surface
	// takes with it the one place its reason could be read (decisions/0085).
	Invalid error

	// Status is the [[status]] tables the project file writes itself, as
	// written: StatusOf merges them with config.toml's. StatusRefused is
	// why each table the file writes and a rule refused is left out, and,
	// once config.Load merged them, why each that still runs nothing is.
	Status        []Status
	StatusRefused []error

	// Agents are the named agents the project has: the [[agent]] tables of
	// config.toml, merged by name with the project file's own, and the
	// file's other ones after them. Each command is rendered, as a panel's
	// is. AgentRefused is why each table a rule refused is left out.
	Agents       []NamedAgent
	AgentRefused []error

	// TagRefused is why each tag of the file's [tags] that a selector could
	// not name is left out of Tags.
	TagRefused []error

	compiled []compiledTarget // parallel to Project.Targets
}

// NamedAgent is one [[agent]] table of a project: what a `kind = "agent"`
// panel that names it runs.
type NamedAgent struct {
	Name    string
	Command []string
}

type compiledTarget struct {
	window, runtime revier.CompiledMatch

	// windowClass is the window rule's class alone, for binding a window
	// that has just appeared and whose title has not settled. hasClass is
	// false when the rule constrains no class, and then any new window may
	// be the one.
	windowClass revier.CompiledMatch
	hasClass    bool

	// runWait is how long a run of a command target's command may take.
	runWait time.Duration

	// err is why this target cannot be used: a template that did not
	// render, a match that did not compile, or a rule that refused it. The
	// target keeps its place in the project so the surface can name it and
	// say why, and every lookup fails closed on it through resolveAt.
	err error

	// renderErr is the template failure alone, for the rules that read a
	// rendered value: a target whose templates did not render carries them
	// as written.
	renderErr error
}

// refuse records why a target cannot be used and leaves it matching nothing.
// Every match is blanked, not only the one that failed: the zero CompiledMatch
// is the opposite of matchesNothing - it constrains nothing and takes every
// instance - and the lookups that read a match without resolving first
// (Core.declared) would then hand this target every instance the host lists.
func (c *compiledTarget) refuse(err error) {
	c.err = err
	c.runtime, c.window, c.windowClass = matchesNothing, matchesNothing, matchesNothing
	c.hasClass = true
}

// TargetErr is why the i-th target cannot be used, or nil when it can.
func (p Project) TargetErr(i int) error { return p.compiled[i].err }

// RenderErr is why the i-th target's templates did not render, or nil when
// they did. A target that rendered and then failed to compile has its
// realizations rendered all the same.
func (p Project) RenderErr(i int) error { return p.compiled[i].renderErr }

// Refuse records that a rule refused the i-th target. config calls it for the
// rules it checks before a project is prepared, so that a refusal and a
// rendering failure reach the surface by the same route - and match nothing
// by the same route too, which is what keeps a refused target out of every
// lookup and not only out of the ones that resolve.
func (p *Project) Refuse(i int, err error) { p.compiled[i].refuse(err) }

// lookup is the position of the named target, for an operation that needs it.
// A project its file refused as a whole answers with that reason: it can hold
// no target at all, and a missing name would then be the wrong thing to fix
// (decisions/0085).
func (p Project) lookup(name revier.TargetName) (int, error) {
	if p.Invalid != nil {
		return 0, p.Invalid
	}
	i, ok := p.index(name)
	if !ok {
		return 0, fmt.Errorf("%w: %s", ErrNoTarget, name)
	}
	return i, nil
}

// index returns the position of the named target.
func (p Project) index(name revier.TargetName) (int, bool) {
	for i, t := range p.Targets {
		if t.Name == name {
			return i, true
		}
	}
	return 0, false
}

// Prepare prepares every project. Preparing cannot fail: a target that does
// not render or compile is kept and marked, and the project keeps the rest.
func Prepare(projects []revier.Project) []Project {
	out := make([]Project, 0, len(projects))
	for _, p := range projects {
		out = append(out, PrepareProject(p))
	}
	return out
}

// PrepareProject renders one project's templates and compiles its matches. A
// realization that names no Dir starts in the project's path.
//
// A template referring to a missing key, a pattern that does not parse, and a
// match that constrains nothing are all failures of one target. Each is
// recorded against that target, which then reports itself unavailable with
// the reason; the project's other targets are prepared and work. Refusing the
// whole project costs the user every target that was written correctly
// (decisions/0085).
func PrepareProject(p revier.Project) Project { return prepare(Render(p, p.Path)) }

// PrepareElsewhere is PrepareProject for a project of the machine host, for a
// target this desktop shows for it: the path is a directory there, so it is
// template data alone, and a realization that names no Dir gets none. Its
// templates also read {{.Remote.Host}}, the machine, and {{.Remote.Project}},
// the name the project has there.
func PrepareElsewhere(p revier.Project, host string) Project {
	data := elsewhereData{Name: p.Name, Path: p.Path, GitURL: p.GitURL, Vars: p.Vars, Tags: p.Tags}
	data.Remote.Host, data.Remote.Project = host, p.Name
	return prepare(render(p, "", data))
}

// elsewhereData is what a template of PrepareElsewhere reads. It lists the fields
// and embeds no revier.Project: the embedded name would be a field too, and
// {{.Project}}, a slip for {{.Remote.Project}}, would render the whole struct.
type elsewhereData struct {
	Name   revier.ProjectName
	Path   string
	GitURL string
	Vars   map[string]string
	Tags   map[string]string
	Remote struct {
		Host    string
		Project revier.ProjectName
	}
}

func prepare(rendered revier.Project, errs []error) Project {
	compiled := make([]compiledTarget, len(rendered.Targets))
	for i, t := range rendered.Targets {
		if errs[i] != nil {
			// The realizations are as written, not as rendered: a match
			// compiled from an unrendered pattern would match by accident.
			compiled[i].refuse(errs[i])
			compiled[i].renderErr = errs[i]
			continue
		}
		// A command target has no instance to match. Both its matches match
		// nothing, so no loop over compiled matches takes an instance for it.
		if t.Command != nil {
			compiled[i].window, compiled[i].runtime = matchesNothing, matchesNothing
			var err error
			if compiled[i].runWait, err = RunTimeout(*t.Command); err != nil {
				compiled[i].refuse(fmt.Errorf("target %q: %w", t.Name, err))
			}
			continue
		}
		var err error
		if t.Window != nil {
			if compiled[i].window, err = compileMatch(t.Name, revier.HostWindow, t.Window.Match); err != nil {
				compiled[i].refuse(err)
				continue
			}
			if class := t.Window.Match.Class; class != "" {
				// Already known to compile: the full match did.
				compiled[i].windowClass, _ = revier.Match{Class: class}.Compile()
				compiled[i].hasClass = true
			}
		}
		// A tab inside another target is found by its name, not by a match.
		// Its compiled match matches nothing, so no loop over compiled
		// matches can take a tab for an instance.
		if tabTarget(t) {
			compiled[i].runtime = matchesNothing
			continue
		}
		if t.Runtime != nil {
			if compiled[i].runtime, err = compileMatch(t.Name, revier.HostRuntime, t.Runtime.Match); err != nil {
				compiled[i].refuse(err)
				continue
			}
		}
	}
	return Project{Project: rendered, compiled: compiled}
}

// matchesNothing is a compiled match no instance satisfies. The zero
// CompiledMatch is the opposite: it constrains nothing and matches every one.
var matchesNothing, _ = revier.Match{Title: `[^\s\S]`}.Compile()

func compileMatch(name revier.TargetName, kind revier.HostKind, m revier.Match) (revier.CompiledMatch, error) {
	if m.IsZero() {
		// An unconstrained match would select whichever instance the host
		// happens to list first, so run-or-raise would raise a random window.
		return revier.CompiledMatch{}, fmt.Errorf("target %q %s realization: %w", name, kind, ErrUnboundedMatch)
	}
	c, err := m.Compile()
	if err != nil {
		return revier.CompiledMatch{}, fmt.Errorf("target %q %s realization: %w", name, kind, err)
	}
	return c, nil
}
