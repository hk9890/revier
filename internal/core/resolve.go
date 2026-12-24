package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/pkg/revier"
)

// ErrNoProject is the normal outcome of a keypress on a window that belongs
// to no project, and of a tab asked for from a directory in no project. It
// has its own exit status, and `go --picker` opens the popup instead.
var ErrNoProject = errors.New("no project for this directory, for the focused window, and none remembered")

// ErrOverPopup is the normal outcome of a target key pressed over the focused
// popup, for a press that asked (Ask.Popup): no project owns the popup's
// window, and the target is the popup's to run for the row under its cursor
// (GoInPopup). Without it, the press would fall back to the project revier
// focused last, which is not the one the user looks at.
var ErrOverPopup = errors.New("the focused window is the popup")

// Ask is what a command knows when it asks which project it acts on.
type Ask struct {
	// Name is the project named by the user, by its name or by a link's
	// name@host (ProjectCalled), and when set the only step.
	Name revier.ProjectName
	// Dir is a directory on this machine: the project is the one whose path
	// holds it. The caller reads it, so the core reads no working directory.
	Dir string
	// Away lets a command go on past Dir: to the project of the focused
	// window, then to the project of the workspace that had the focus last,
	// then to the project revier focused last.
	Away bool
	// Popup ends the steps at the focused window when that window is the
	// popup, with ErrOverPopup: a target key the desktop took over the popup.
	Popup bool
}

// ProjectFor decides which project a command acts on, in the order a user
// would expect to be obeyed:
//
//  1. the project the user named,
//  2. the project owning the directory, which is what makes a command typed
//     in a terminal mean the obvious thing,
//  3. with Away, the project of the focused window, then the project of the
//     workspace whose window had the focus last, before the project revier
//     focused last.
//
// Step 3 is why state exists. A keybinding pressed while the editor is focused
// has no working directory, so without the focused window or a remembered
// project "go back to the terminal" could not be answered. The project the
// user is looking at beats the one revier last acted on. So does the
// workspace the user was in last: a window of another program, as a
// browser, that the user went to by the window manager, names no project, and
// revier sees no change of focus it did not make (decisions/0227). The focused
// window lists every host, which is why the TUI asks after its first frame.
//
// The step that picks the project logs "resolve" at Info with project and
// by: flag, directory (with dir), focused window, last focused workspace or
// last project. With Popup, a focused popup ends the steps with ErrOverPopup
// and writes no "resolve" line. A focused window that cannot be read, or
// whose host cannot list, logs a WARN "resolve: focused window" with err, and
// the last focused workspace is tried next. A view that cannot say which
// workspace that is, or a runtime that cannot list it, logs a WARN
// "resolve: last focused workspace" with err, and the last project is tried
// next. No project found writes no "resolve" line. A focused window, or a
// workspace focused last, of a project on another machine ends the steps with
// Elsewhere: the person means that project, and never one of this machine. For a
// command sent for the window in front on another desktop, Front decides after
// step 1, by window in front.
func (c *Core) ProjectFor(ctx context.Context, projects []Project, ask Ask) (Project, error) {
	if ask.Name != "" {
		p, ok := ProjectCalled(projects, ask.Name)
		if !ok {
			return Project{}, fmt.Errorf("no project named %q", ask.Name)
		}
		slog.Info("resolve", "project", p.Name, "by", "flag")
		return p, nil
	}
	if !c.Front.IsZero() {
		p, err := c.inFront(ctx, projects)
		if err == nil {
			slog.Info("resolve", "project", p.Name, "by", "window in front")
		}
		return p, err
	}
	if ask.Dir != "" {
		if p, ok := projectAt(projects, ask.Dir); ok {
			slog.Info("resolve", "project", p.Name, "by", "directory", "dir", ask.Dir)
			return p, nil
		}
	}
	if !ask.Away {
		if ask.Dir == "" {
			return Project{}, ErrNoProject
		}
		return Project{}, noProjectAt(ask.Dir)
	}
	inst, focused, err := c.focusedInstance(ctx)
	if err != nil {
		slog.Warn("resolve: focused window", "err", err)
	}
	if focused && ask.Popup && c.isPopup(inst) {
		return Project{}, ErrOverPopup
	}
	now, last := c.awayFocused(ctx)
	if err := awayOf(now, ""); err != nil {
		return Project{}, err
	}
	if focused {
		if err := c.awayHolding(inst.Ref); err != nil {
			return Project{}, err
		}
		p, ok := c.projectOf(projects, inst)
		if !ok {
			p, ok = c.projectHolding(projects, inst.Ref)
		}
		if ok {
			slog.Info("resolve", "project", p.Name, "by", "focused window")
			return p, nil
		}
	}
	if err := awayOf(last, ""); err != nil {
		return Project{}, err
	}
	if p, ok := c.lastFocusedProject(ctx, projects); ok {
		slog.Info("resolve", "project", p.Name, "by", "last focused workspace")
		return p, nil
	}
	if current := c.state().Current; current != "" {
		if p, ok := ProjectNamed(projects, current); ok {
			slog.Info("resolve", "project", p.Name, "by", "last project")
			return p, nil
		}
	}
	return Project{}, ErrNoProject
}

// projectHolding is the project whose binding or attachment on record holds
// ref: a window revier bound to a target of it, whose title the target's
// rule may no longer match (decisions/0190), or one attached to it by hand.
func (c *Core) projectHolding(projects []Project, ref revier.TargetRef) (Project, bool) {
	st := c.state()
	holds := func(r revier.TargetRef) bool { return key(r) == key(ref) }
	for _, p := range projects {
		if slices.ContainsFunc(st.Attached[p.Name], holds) {
			return p, true
		}
		for _, bound := range st.Bound[p.Name] {
			if holds(bound) {
				return p, true
			}
		}
	}
	return Project{}, false
}

// lastFocusedProject is the project of the runtime instance whose window had
// the focus last, as the view reports it (revier.InstanceRecaller), when a
// project claims that instance. A view that cannot say, or a runtime that
// cannot list, logs a WARN "resolve: last focused workspace" with err, and
// the caller goes on to the last project.
func (c *Core) lastFocusedProject(ctx context.Context, projects []Project) (Project, bool) {
	recaller, ok := c.View.(revier.InstanceRecaller)
	if !ok || c.Runtime == nil {
		return Project{}, false
	}
	ref, err := recaller.LastFocusedInstance(ctx)
	if err == nil && ref.IsZero() {
		return Project{}, false
	}
	var snap snapshot
	if err == nil {
		snap, err = c.answered(ctx, c.Runtime.Name())
	}
	if err != nil {
		slog.Warn("resolve: last focused workspace", "err", err)
		return Project{}, false
	}
	inst, ok := byRef(snap, ref)
	if !ok {
		return Project{}, false
	}
	return c.projectOf(projects, inst)
}

// noProjectAt is a directory in no project, asked for without Away: a tab is
// opened from a terminal or a script, which has a directory, so one in no
// project fails, and never opens the tab in the project of the focused window
// or the last one. It is ErrNoProject, so it exits with
// that status, but says which directory and what to give instead.
type noProjectAt string

func (d noProjectAt) Error() string {
	return string(d) + " is in no project; name one with -p <project>"
}

func (d noProjectAt) Unwrap() error { return ErrNoProject }

// projectAt returns the project whose path contains dir, preferring the
// longest match so a project nested inside another wins. It compares the paths
// with every symlink resolved: a shell keeps the path through a link, a
// program started in it reads the one behind it. Where that finds none, it
// compares them as text, which still places a directory that does not exist
// yet.
func projectAt(projects []Project, dir string) (Project, bool) {
	if p, ok := projectContaining(projects, fsutil.RealPath(dir), fsutil.RealPath); ok {
		return p, true
	}
	return projectContaining(projects, filepath.Clean(dir), filepath.Clean)
}

// projectContaining is projectAt with every project's path in one form.
func projectContaining(projects []Project, dir string, form func(string) string) (Project, bool) {
	best, bestLen := Project{}, -1
	for _, p := range projects {
		// A remote project's path is on its host; a directory here of the
		// same name is some other checkout.
		if p.Remote != nil {
			continue
		}
		root := form(p.Path)
		if dir == root || strings.HasPrefix(dir, root+string(filepath.Separator)) {
			if len(root) > bestLen {
				best, bestLen = p, len(root)
			}
		}
	}
	return best, bestLen >= 0
}
