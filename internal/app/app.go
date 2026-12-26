// Package app is the use cases a driving surface asks for that are a sequence
// across more than one store: the project files, a checkout, the state, the
// saved sessions and the events. The command line and the
// TUI call it and keep only what is theirs: taking the input and showing the
// result. A decision about a target or a host is not here; it is the core's.
// The sequences are outside the core so that it stays free of files, and are
// written once because a copy in each surface drifts from the other.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"

	"github.com/hk9890/revier/internal/checkout"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// CreateProject writes the project file for dir under name, or under the
// directory's own name when name is empty. What config.CanCreate refuses is
// refused here.
//
// A directory that is there records its own origin, so the project can be
// cloned on the next machine, and gitURL is not used. Its mise configuration
// is trusted once the file is written, as an open trusts the checkout it
// clones: a file that could not be written leaves nothing trusted. What the
// trust has to say goes to warn. A directory that is not there records
// gitURL, the repository the caller clones into it, or nothing.
//
// The state record has the create, refused or not (decisions/0151).
func CreateProject(ctx context.Context, cfgRoot string, ledger core.Ledger, projects []core.Project, name revier.ProjectName, dir, gitURL string, warn io.Writer) (p core.Project, err error) {
	if name == "" {
		name = config.NameFor(dir)
	}
	defer func() { ledger.Note(record.Line{Kind: record.KindProjectCreated, Project: name, Dir: dir}.Failed(err)) }()
	if err := config.CanCreate(projects, name, dir); err != nil {
		return core.Project{}, err
	}
	info, err := os.Stat(dir)
	there := err == nil && info.IsDir()
	if there {
		gitURL = checkout.Origin(ctx, dir)
	}
	p, err = config.Create(cfgRoot, name, dir, gitURL)
	if err != nil {
		return core.Project{}, err
	}
	if there {
		checkout.Trust(ctx, dir, warn)
	}
	return p, nil
}

// Clone clones the repository of a project whose directory is missing, with
// git's output on out, and reports whether it cloned. git ends on ctx's
// cancel (checkout.Ensure). It holds the clone's lock over git and mise trust: a
// call that meets another's clone waits for it, says so on out, and uses the
// directory it then finds. Where that clone did not finish, what is there can be
// half a checkout, or one git still removes, and the call is refused unless the
// repository has an index (core.UnfinishedClone).
// The state record has each clone, and each refusal or failure, with its error (decisions/0151); a
// clone cancelled before git was done, or in that wait, is a cancel there, with
// no error, and a directory that is there writes nothing.
func Clone(ctx context.Context, ledger core.Ledger, p revier.Project, out io.Writer) (bool, error) {
	cloned, err := cloneAlone(ctx, ledger, p, out)
	switch {
	case checkout.Cancelled(ctx, err):
		ledger.Note(record.Line{Kind: record.KindCloneCancelled, Project: p.Name, Dir: p.Path})
	case cloned || err != nil:
		ledger.Note(record.Line{Kind: record.KindClone, Project: p.Name, Dir: p.Path}.Failed(err))
	}
	return cloned, err
}

func cloneAlone(ctx context.Context, ledger core.Ledger, p revier.Project, out io.Writer) (bool, error) {
	if ledger.Cloning(p.Path) {
		_, _ = fmt.Fprintf(out, "another revier is cloning %s; waiting for it\n", p.Path)
	}
	release, unfinished, err := ledger.HoldClone(ctx, p.Path)
	if err != nil {
		return false, err
	}
	cloned, err := checkout.Ensure(ctx, p, out)
	if err == nil && !cloned && unfinished {
		// A clone that failed after git's last file, as in a hook, is whole, and
		// ended before the trust.
		if err = core.UnfinishedClone(p); err == nil {
			checkout.Trust(ctx, p.Path, out)
		}
	}
	// A failure that left no directory left nothing to refuse either.
	_, statErr := os.Stat(p.Path)
	release(err == nil || errors.Is(statErr, fs.ErrNotExist))
	return cloned, err
}

// RenameProject moves a project to a new name in the three stores that hold
// it by name: the project file, the state, and the saved sessions. It is
// refused, before the file moves, while the project runs here or what of it
// runs is not known, as core.RefuseChange says of v, the project's view, and s.
// The file is first, and a file that cannot be moved changes nothing. The saved
// sessions are last and cannot fail the rename: one that keeps the old name no
// longer opens the project, which the log says, and the project itself is
// renamed. The state record has the rename, refused, failed or not.
func RenameProject(c *core.Core, cfgRoot, stateRoot string, v revier.ProjectView, s core.Settled, to revier.ProjectName, inh config.Inherited) (core.Project, error) {
	from := v.Project.Name
	var p core.Project
	err := c.RefuseChange(v, s, "renaming")
	if err == nil {
		p, err = config.Rename(cfgRoot, from, to, inh)
	}
	c.Ledger.Note(record.Line{Kind: record.KindProjectRenamed, Project: to, From: string(from)}.Failed(err))
	if err != nil {
		return core.Project{}, err
	}
	c.Ledger.Update(func(st *state.State) bool {
		st.Rename(from, to)
		return true
	})
	if err := session.Rename(stateRoot, from, to); err != nil {
		// After "project renamed": the project is renamed, and its saved
		// sessions could not be. The WARN carries from, to and err.
		slog.Warn("rename: the saved sessions keep the old name", "from", from, "to", to, "err", err)
	}
	return p, nil
}

// DeleteProject removes the project's file. The state record has the delete,
// failed or not.
func DeleteProject(ledger core.Ledger, p core.Project) error {
	err := os.Remove(p.File)
	ledger.Note(record.Line{Kind: record.KindProjectDeleted, Project: p.Name, Dir: p.File}.Failed(err))
	if err == nil {
		// path is the file removed.
		slog.Info("project deleted", "project", p.Name, "path", p.File)
		ledger.Update(func(st *state.State) bool { st.Forget(p.Name); return true })
	}
	return err
}
