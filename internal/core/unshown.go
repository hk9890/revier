package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/internal/shell"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// openUnshown runs the workspace w, which is not open, for the agent tab req
// asks for in it, and reports whether this call started it: a call that waited
// for another's press lock finds it open. It is the launch of a press on a core
// with no view and no window host, so no window opens and nothing takes the
// focus. What refuses the tab refuses it here, before anything starts.
//
// Only the binding is written, and the mark of a workspace the person has not
// reached: the current project and the shutdown on record are the person's
// (decisions/0234). The mark comes once every tab of the layout is open, so a
// full shutdown that finds the workspace before then takes it for the person's.
// The launch writes the "go" line of goToResuming, and one that failed is an "agent new" of the state record.
func (c *Core) openUnshown(ctx context.Context, w Workspace, req TabRequest) (started bool, err error) {
	p, r := w.Project, req.Resume
	r.Dir = req.Dir
	if err := c.unshownRefusal(ctx, w, r); err != nil {
		return false, err
	}
	if c.Ledger != nil {
		release, _, err := c.Ledger.HoldPress(ctx, p.Name)
		if err != nil {
			return false, err
		}
		defer release()
	}
	unshown := c.WithLedger(c.Ledger)
	unshown.View, unshown.Window = nil, nil
	res, err := unshown.goToResuming(ctx, p, w.Target, c.state().Bound[p.Name], nil, true)
	if !res.Ref.IsZero() {
		c.update(func(st *state.State) {
			unshown.besideTheDesktop(st, p.Name, res, st.Bind)
			if res.Launched {
				st.StartedUnshown(res.Ref, time.Now())
			}
		})
	}
	if err != nil {
		c.note(record.Line{Kind: record.KindAgentNew, Project: p.Name, Target: w.Target, Harness: r.Harness, Agent: r.Agent, Dir: r.Dir}.Failed(err))
	}
	return res.Launched, err
}

// unshownRefusal is why the workspace w cannot start for the agent r asks for,
// or nil.
func (c *Core) unshownRefusal(ctx context.Context, w Workspace, r Resume) error {
	t, err := c.tabRuntime(w)
	if err != nil {
		return fmt.Errorf("%s:%s: %w", w.Project.Name, w.Target, err)
	}
	missing := c.missingCheckout(w.Project)
	if _, ok := errors.AsType[MissingCheckout](missing); ok {
		if _, inside := projectAt([]Project{w.Project}, r.Dir); inside {
			r.Dir = "" // only the clone can tell whether it is there
		}
	}
	if r.Dir != "" && !dirExists(r.Dir) {
		return notADirectory(r.Dir)
	}
	if _, _, err := c.newAgentTab(ctx, w.Project, w.Target, t.layout, r); err != nil {
		return err
	}
	return missing
}

// MissingCheckout refuses a start in a checkout that is not whole: it is not on
// this machine and the project's file records where to clone it from, or with
// Filling a clone fills it now. Nothing else refuses the start, so the caller can
// clone it, or wait for that clone, and ask again.
type MissingCheckout struct {
	Project Project
	Filling bool
}

func (e MissingCheckout) Error() string {
	if e.Filling {
		return fmt.Sprintf("%s: another revier is still cloning %s", e.Project.Name, e.Project.Path)
	}
	return fmt.Sprintf("%s: its checkout %s is missing", e.Project.Name, e.Project.Path)
}

// notWhole refuses a start in a checkout that a clone still fills, and in one
// that a clone left half made.
func (c *Core) notWhole(p Project) error {
	switch {
	case c.Ledger == nil:
		return nil
	case c.Ledger.Cloning(p.Path):
		return MissingCheckout{Project: p, Filling: true}
	case c.Ledger.Unfinished(p.Path) && neverCheckedOut(p.Path):
		return UnfinishedClone(p.Project)
	}
	return nil
}

// UnfinishedClone refuses what a clone that did not finish left at p's path.
func UnfinishedClone(p revier.Project) error {
	return fmt.Errorf("project %q: the last clone into %s did not finish: look at what is there, and remove it to clone again, or complete it with git -C %s reset --hard", p.Name, p.Path, shell.Quote(p.Path))
}

// neverCheckedOut reports a git repository with no index. git writes the index
// last in a clone, so a user who completed the checkout by hand, or put another
// directory in its place, has one or no repository there.
func neverCheckedOut(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, ".git", "index"))
	return errors.Is(err, fs.ErrNotExist)
}

// missingCheckout refuses a project whose directory is not here, or not whole:
// its workspace would start in whatever directory the runtime falls back to.
func (c *Core) missingCheckout(p Project) error {
	switch {
	case dirExists(p.Path):
		return c.notWhole(p)
	case p.GitURL == "":
		return fmt.Errorf("%s: its checkout %s is missing, and the project file records no git_url to clone it from", p.Name, p.Path)
	}
	return MissingCheckout{Project: p}
}

// notADirectory refuses the directory --dir names.
func notADirectory(dir string) error { return fmt.Errorf("--dir %s: not a directory", dir) }
