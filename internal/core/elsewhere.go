package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/hk9890/revier/pkg/revier"
)

// Elsewhere is a command that means a window here of a project on another
// machine: the caller runs the command there. It is an error, so no command
// that does not know of it acts on a project of this machine instead.
type Elsewhere struct {
	Machine string
	// Ref is the instance the window shows, as this desktop knows it. It is
	// zero for a window this desktop opened for a project there, which Project
	// names then.
	Ref     revier.TargetRef
	Project revier.ProjectName
	// Panel is the runtime's panel behind the window a key was pressed in,
	// "" for a command that named none.
	Panel revier.PanelID
}

func (e Elsewhere) Error() string {
	return fmt.Sprintf("the window is of a project on %s; revier --on %s runs a command there", e.Machine, e.Machine)
}

// awayOf is Elsewhere for a ref of another machine, and nil for any other.
func awayOf(ref revier.TargetRef, panel revier.PanelID) error {
	machine, _ := ref.Machine()
	if machine == "" {
		return nil
	}
	return Elsewhere{Machine: machine, Ref: ref, Panel: panel}
}

// awayFocused is what the finder says of the windows of other machines. One that
// cannot say has none, and logs a WARN "resolve: window of another machine" with
// err.
func (c *Core) awayFocused(ctx context.Context) (now, last revier.TargetRef) {
	if c.Away == nil {
		return revier.TargetRef{}, revier.TargetRef{}
	}
	now, last, err := c.Away.AwayFocused(ctx)
	if err != nil {
		slog.Warn("resolve: window of another machine", "err", err)
	}
	return now, last
}

// awayPanel is Elsewhere for a key pressed in a window of another machine. It
// reads this desktop alone, so it answers also while this machine's runtime does
// not. A window it cannot tell from one of this machine ends the key.
func (c *Core) awayPanel(ctx context.Context, panel revier.PanelID) error {
	if c.Away == nil {
		return nil
	}
	ref, own, err := c.Away.AwayPanel(ctx, panel)
	if err != nil {
		return fmt.Errorf("panel %s: is it of another machine: %w", panel, err)
	}
	return awayOf(ref, own)
}

// AwayProject is the name this desktop's state has for a project of another
// machine: what its press of a target opened there is on record under it. No
// project file can have the name.
func AwayProject(machine string, name revier.ProjectName) revier.ProjectName {
	return revier.ProjectName("@" + machine + ":" + string(name))
}

// awayHolding is Elsewhere for a window that this desktop opened for a project
// of another machine, by its binding on record.
func (c *Core) awayHolding(ref revier.TargetRef) error {
	for project, bound := range c.state().Bound {
		rest, ok := strings.CutPrefix(string(project), "@")
		if !ok {
			continue
		}
		for _, held := range bound {
			if key(held) == key(ref) {
				// An address can hold a colon, and a project's name none.
				at := strings.LastIndex(rest, ":")
				return Elsewhere{Machine: rest[:at], Project: revier.ProjectName(rest[at+1:])}
			}
		}
	}
	return nil
}

// inFront is the project of the instance Front names, for a command that
// another machine's desktop sent for the window in front there.
func (c *Core) inFront(ctx context.Context, projects []Project) (Project, error) {
	snap, err := c.answered(ctx, nameOf(c.Runtime))
	if err != nil {
		return Project{}, err
	}
	if inst, ok := byRef(snap, c.Front); ok {
		p, ok := c.projectOf(projects, inst)
		if !ok {
			p, ok = c.projectHolding(projects, inst.Ref)
		}
		if ok {
			return p, nil
		}
	}
	return Project{}, fmt.Errorf("%w: the window's workspace is no project's any more", ErrNoProject)
}

// ErrInFront is a run of a command target (Core.Run) that ran nothing, since
// what it shows is in front already: the press is the second one, and goes
// home. Only a runner that knows of a run this core did not make returns it.
var ErrInFront = errors.New("what the target shows is in front already")

// InFront reports whether a press of the target is a second press: the window
// its last run left the focus on, or its own, still has the focus.
func (c *Core) InFront(ctx context.Context, p Project, name revier.TargetName) bool {
	i, ok := p.index(name)
	if !ok {
		return false
	}
	if p.isCommand(i) {
		now, _ := c.focusedNow(ctx)
		return onRun(c.state().LastRun, p.Name, name, now)
	}
	snap, failed := c.listing(ctx)
	host, _, m, err := c.resolveAt(p, i)
	if err != nil || failed[host.Name()] != nil {
		return false
	}
	inst, ok := c.locate(snap, p, i, host, m, c.boundTo(p.Name, name))
	return ok && c.focusedOn(ctx, snap, inst)
}

func (c *Core) boundTo(p revier.ProjectName, t revier.TargetName) revier.TargetRef {
	return c.state().Bound[p][t]
}
