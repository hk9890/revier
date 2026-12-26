package core

import (
	"fmt"
	"time"

	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// Settled is what a surface knows of what runs here beside a project's view:
// whether a survey has looked for the project, and what the state it settled says landed, or
// was launched and has no window yet: the launch on record and the late
// launches.
type Settled struct {
	Surveyed bool
	Bound    map[revier.ProjectName]map[revier.TargetName]revier.TargetRef
	Launch   *state.Launch
	Late     []state.Launch
}

// RefuseChange refuses renaming a project with a target running, since its
// windows are found by titles its name is part of; RefuseDelete refuses a
// delete. The last survey says what runs; a target that
// landed since, or a launch whose window is still to appear, is read from
// state, else the change would leave that window reachable by no name. A
// binding on a host here is alive: every settle prunes the ones that host no
// longer lists. One on another host - a surface started
// where that host does not probe - cannot be reached from here, so it does
// not hold the change up. doing is the change, as in "renaming".
func (c *Core) RefuseChange(v revier.ProjectView, s Settled, doing string) error {
	name := v.Project.Name
	// Before a survey looked for the project, the view is the file's alone, and
	// says nothing about what runs.
	if !s.Surveyed {
		return fmt.Errorf("no survey has looked for all of %s yet; wait for it before %s it", name, doing)
	}
	if c.RunsHere(v, s.Bound[name]) {
		return fmt.Errorf("%s is running; close its targets before %s it", name, doing)
	}
	return RefuseUnsettled(v, s, doing)
}

// RefuseDelete refuses deleting a project as RefuseChange refuses a change,
// but counts only what runs on the runtime. A window of the project is its
// application's: the delete leaves it open, as a project's close does
// (decisions/0214). A project whose file does not load and names no target has
// none a close here could reach, so what state still binds to it does not hold
// the delete up: the file could otherwise not be deleted at all.
func (c *Core) RefuseDelete(v revier.ProjectView, s Settled) error {
	name := v.Project.Name
	if !s.Surveyed {
		return fmt.Errorf("no survey has looked for all of %s yet; wait for it before deleting it", name)
	}
	nothingToClose := v.Invalid != "" && len(v.Targets) == 0
	if !nothingToClose && c.runtimeHere(v, s.Bound[name]) {
		return fmt.Errorf("%s is running; close its targets before deleting it", name)
	}
	return RefuseUnsettled(v, s, "deleting")
}

// runtimeHere reports a target of the project open on the runtime, by the
// last survey or by a binding settled since.
func (c *Core) runtimeHere(v revier.ProjectView, bound map[revier.TargetName]revier.TargetRef) bool {
	for _, t := range v.Targets {
		if !t.Ref.IsZero() && c.onRuntime(t.Ref) {
			return true
		}
	}
	for _, ref := range bound {
		if c.onRuntime(ref) {
			return true
		}
	}
	return false
}

// RefuseUnsettled refuses the change while what of the project runs is not
// known: a target whose host could not list may be running, and the launch on
// record, or a late launch while it is kept (decisions/0208), may be the
// project's with its window still to appear: a rename moves the late launch to
// a name its window's title never carries. A launch on record past its
// pending window is a late launch that no settle has set aside yet. The change
// waits for either, not for a guess.
func RefuseUnsettled(v revier.ProjectView, s Settled, doing string) error {
	name := v.Project.Name
	for _, t := range v.Targets {
		if t.Unknown != "" {
			return fmt.Errorf("%s: %s; wait for the host before %s it", name, t.Unknown, doing)
		}
	}
	now := time.Now()
	if s.Launch.Pending(now) && s.Launch.Project == name {
		return fmt.Errorf("%s is coming up; wait for its window before %s it", name, doing)
	}
	late := s.Late
	if l := s.Launch; l != nil {
		late = append([]state.Launch{*l}, late...)
	}
	for _, l := range late {
		if l.Kept(now) && l.Project == name {
			return fmt.Errorf("%s: the late launch of %s waits for its window; wait for it before %s the project", name, l.Target, doing)
		}
	}
	return nil
}

// RunsHere reports a project with a target running, by the survey or by where
// state says a target landed: bound is the project's entry in state.Bound.
func (c *Core) RunsHere(v revier.ProjectView, bound map[revier.TargetName]revier.TargetRef) bool {
	running := v.Held()
	for _, ref := range bound {
		running = running || c.HostHere(ref.Host)
	}
	return running
}

// HostHere reports a host this core lists, whose refs a settle prunes.
func (c *Core) HostHere(host string) bool {
	return (c.Runtime != nil && host == c.Runtime.Name()) || (c.Window != nil && host == c.Window.Name())
}
