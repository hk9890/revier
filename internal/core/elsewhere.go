package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/hk9890/revier/pkg/revier"
)

// Elsewhere is a command that means a window here of a project on another
// machine: the caller runs the command there. It is an error, so no command
// that does not know of it acts on a project of this machine instead.
type Elsewhere struct {
	Machine string
	// Ref is the instance the window shows, as this desktop knows it.
	Ref revier.TargetRef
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

// focusedElsewhere is Elsewhere where the view's window with the keyboard shows
// an instance of another machine. A view that cannot say has none.
func (c *Core) focusedElsewhere(ctx context.Context) error {
	if c.View == nil {
		return nil
	}
	ref, err := c.View.Focused(ctx)
	if err != nil {
		return nil
	}
	return awayOf(ref, "")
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
