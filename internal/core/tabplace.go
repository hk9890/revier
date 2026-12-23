package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/panelstart"
	"github.com/hk9890/revier/pkg/revier"
)

// TabRequest is the tab or split `revier agent new` or `revier shell new` asks
// for.
type TabRequest struct {
	// Kind is revier.PanelAgent or revier.PanelShell.
	Kind revier.PanelKind
	// Project is the project -p names, and Target the target after its
	// colon. Without Target an agent tab opens in AgentTarget's, and a shell
	// tab in the home target.
	Project revier.ProjectName
	Target  revier.TargetName
	// Panel is the panel a terminal key was pressed in.
	Panel revier.PanelID
	// Split opens a shell as a split of the tab that holds Panel, not as a
	// tab. It needs a Panel, and one that no project's workspace holds is
	// refused whatever Outside says: the terminal's own split is what fits
	// there.
	Split bool
	// Dir is the directory the tab starts in, or "".
	Dir string
	// Cwd is the command's working directory, which the core does not read:
	// without Project, Panel and Dir the tab opens in the project it is in.
	Cwd string
	// Resume is how an agent tab's agent starts. PlaceTab sets its Dir.
	Resume Resume
	// NoFocus opens an agent tab and leaves the focus where it is: AddAgent,
	// not NewAgent.
	NoFocus bool
	// Outside is what a Panel no project's workspace holds gets, without
	// Split.
	Outside OutsideKey
}

// PlacedTab is what PlaceTab did.
type PlacedTab struct {
	// Outside is a Panel that no project's open workspace holds: the tab
	// Outside asked for opened beside it, or nothing did.
	Outside bool
	// Outcome is what an agent tab's agent came to.
	Outcome AgentOutcome
	// Address is, with NoFocus, the address of the new agent, also when the
	// tab opened and then failed; "" while no tab opened.
	Address string
}

// PlaceTab opens the tab req asks for in the open workspace the core places
// it in. The place is the owner of Panel; or the project req names, else the
// one Dir is in, or without Dir the one Cwd is in, with req's target or the
// kind's. A Panel that no project's workspace holds gets what Outside says, with
// Outside.Agent the named agent an agent tab asks for; with Split it is
// ErrNoWorkspace and opens nothing. With a Panel and
// no Dir, a shell tab's directory is the panel's own, and
// an agent tab's is the project's. Outside a workspace, with outside =
// "agent", an agent tab starts in the panel's directory.
// With a Panel, a failure to focus or raise a tab or split that opened and still
// runs is logged and not returned: the key's fallback would open the terminal's
// own tab beside the one that is there.
// A workspace's agent tab skips the panel's directory: Claude Code takes the
// directory it starts in as its project, and then enters no other worktree.
func (c *Core) PlaceTab(ctx context.Context, projects []Project, req TabRequest) (PlacedTab, error) {
	if req.Panel == "" {
		w, err := c.tabWorkspace(ctx, projects, req)
		if err != nil {
			return PlacedTab{}, err
		}
		return c.openPlaced(ctx, projects, w, req, req.Dir)
	}
	w, err := c.PanelOwner(ctx, projects, req.Panel)
	if errors.Is(err, ErrNoWorkspace) && !req.Split {
		return PlacedTab{Outside: true}, c.tabOutside(ctx, w, req)
	}
	if err != nil {
		return PlacedTab{}, err
	}
	return c.openPlaced(ctx, projects, w, req, panelTabDir(w, req, false))
}

// tabWorkspace is the open workspace a tab asked for with no Panel opens in.
// Its project is never the focused window's or the last one: a tab is asked
// for from a terminal or a script, which has a directory, so one in no
// project fails.
func (c *Core) tabWorkspace(ctx context.Context, projects []Project, req TabRequest) (Workspace, error) {
	p, err := c.ProjectFor(ctx, projects, Ask{Name: req.Project, Dir: cmp.Or(req.Dir, req.Cwd)})
	if err != nil {
		return Workspace{}, err
	}
	target := req.Target
	if target == "" {
		if req.Kind == revier.PanelAgent {
			target, err = c.AgentTarget(p)
		} else {
			target, err = p.homeTarget()
		}
		if err != nil {
			return Workspace{}, err
		}
	}
	return c.AgentWorkspace(ctx, p, target)
}

// homeTarget is the target `revier shell new -p <project>` opens its tab in.
// A project without one is loaded and listed all the same (decisions/0085),
// and is refused here with its reason.
func (p Project) homeTarget() (revier.TargetName, error) {
	home, ok := p.Home()
	if !ok || home.Name == "" {
		if p.Invalid != nil {
			return "", p.Invalid
		}
		return "", fmt.Errorf("project %q has no home target", p.Name)
	}
	return home.Name, nil
}

// panelTabDir is the directory a tab asked for at req's panel in w starts
// in: Dir, else for a shell tab, and for every tab outside a workspace, the
// panel's own; each only while it is a directory. A key passes the directory
// its terminal names for the panel, which can be one removed since. A shell
// tab keeps the directory: without it, a tab from a worktree opens in the
// project.
func panelTabDir(w Workspace, req TabRequest, outside bool) string {
	if dirExists(req.Dir) {
		return req.Dir
	}
	if outside || req.Kind != revier.PanelAgent {
		return panelDir(w, w.panel)
	}
	return ""
}

// openPlaced opens the tab req asks for in the workspace w, started in dir,
// else where the project's tab starts. dir is a path on this machine, so a
// link, whose tab starts on its host, drops it. With a Panel, a directory
// outside the project that holds it is dropped too: a panel's shell can sit
// anywhere. With a conversation to resume, resumeDir refuses such a Dir, and no
// tab opens.
func (c *Core) openPlaced(ctx context.Context, projects []Project, w Workspace, req TabRequest, dir string) (PlacedTab, error) {
	// op is the log's msg: "shell new" for a shell tab or split, "agent new"
	// for an agent tab. Both carry project, target, ref and dir; a shell also
	// carries split, and an agent tab agent, session and outcome. A --panel directory outside the
	// project logs op at Warn with err, project and dir, and the tab opens
	// in the project. An err with a tab that opened is a focus or a raise that
	// failed. A directory resumeDir refuses writes no op line.
	op := "shell new"
	if req.Kind == revier.PanelAgent {
		op = "agent new"
	}
	if req.Resume.Session != "" && req.Dir != "" {
		if err := resumeDir(projects, w.Project, req); err != nil {
			return PlacedTab{}, err
		}
	}
	if w.Project.Remote != nil {
		dir = ""
	}
	if req.Panel != "" && dir != "" {
		if p, ok := projectAt(projects, dir); !ok || p.Name != w.Project.Name {
			slog.Warn(op, "err", "the directory is outside the project of --panel; the tab opens in the project", "project", w.Project.Name, "dir", dir)
			dir = ""
		}
	}
	if dir != "" && !dirExists(dir) {
		return PlacedTab{}, fmt.Errorf("--dir %s: not a directory", dir)
	}
	start := time.Now()
	if req.Kind != revier.PanelAgent {
		panel, err := c.newShell(ctx, w, dir, req.Split)
		logging.Op(op, start, err, "project", w.Project.Name, "target", w.Target, "ref", w.Ref, "dir", dir, "split", req.Split)
		return PlacedTab{}, c.unlessOpen(ctx, w, req, panel, err)
	}
	r := req.Resume
	r.Dir = dir
	var placed PlacedTab
	var panel revier.PanelID
	var err error
	if req.NoFocus {
		panel, placed.Outcome, err = c.AddAgent(ctx, w, r)
		if panel != "" {
			placed.Address = c.AddressIn(w, panel)
		}
	} else {
		panel, placed.Outcome, err = c.NewAgent(ctx, w, r)
	}
	logging.Op(op, start, err, "project", w.Project.Name, "target", w.Target, "ref", w.Ref, "agent", r.Agent, "session", r.Session, "dir", dir, "outcome", placed.Outcome.String())
	return placed, c.unlessOpen(ctx, w, req, panel, err)
}

// unlessOpen is err, or nil where req has a Panel and the runtime still lists
// the panel that opened for it, as PlaceTab says. An agent that ended at once,
// or a runtime that went away, left nothing the key asked for, so its fallback
// runs.
func (c *Core) unlessOpen(ctx context.Context, w Workspace, req TabRequest, panel revier.PanelID, err error) error {
	if err != nil && req.Panel != "" && panel != "" && stillListed(ctx, c.Runtime, w.Ref, panel) {
		return nil
	}
	return err
}

// resumeDir refuses the directory of a conversation where the tab would not
// start in it. A tab with no conversation opens in the project instead; a
// conversation would carry on there in the wrong checkout.
func resumeDir(projects []Project, p Project, req TabRequest) error {
	if p.Remote != nil {
		return fmt.Errorf("--dir %s: %s is on %s, and a directory there cannot be given to --resume", req.Dir, p.Name, p.Remote.Host)
	}
	if !dirExists(req.Dir) {
		return fmt.Errorf("--dir %s: not a directory", req.Dir)
	}
	if at, ok := projectAt(projects, req.Dir); req.Panel != "" && (!ok || at.Name != p.Name) {
		return fmt.Errorf("--dir %s: outside %s, the project of --panel", req.Dir, p.Name)
	}
	return nil
}

// tabOutside is the tab a terminal key asks for in a panel the runtime holds
// in the instance w, which no project's open workspace holds, or in a
// window of the view's that no project's workspace holds. The key is not
// refused for that: it does what req.Outside says, a plain tab of the
// runtime's own shell beside the panel, or of the view's beside its window,
// also one that shows an instance, as a terminal started by hand, a tab of the
// agent an agent key asks for, or nothing. Every other failure is returned,
// so the key's own fallback runs; so is an
// agent that cannot run there, as OutsideKey's agent says. The key sits on the
// terminal's new-tab chord and most windows are no project's, so a plain tab
// there is the result asked for and no failure. A plain tab or an agent tab of
// the runtime's that opened and could not be focused is no failure either, as
// PlaceTab says.
//
// Before anything opens, it logs "tab outside a workspace" at Info in place
// of the "shell new" or "agent new" line, with panel, ref (empty for a
// window of the view), outside, kind, agent (empty for the default agent and
// for a shell key) and dir. With outside "none" nothing opens. With outside
// "agent", an agent key that names no agent where config.toml declares no
// [[agent]] to run logs the same msg at Warn with err, and the tab is a
// plain shell. A tab of the runtime's that opened and could not be focused
// logs it at Warn with panel, ref and err.
func (c *Core) tabOutside(ctx context.Context, w Workspace, req TabRequest) error {
	dir, outside := panelTabDir(w, req, true), req.Outside
	slog.Info("tab outside a workspace", "panel", req.Panel, "ref", w.Ref, "outside", string(outside.Outside), "kind", string(req.Kind), "agent", outside.Agent, "dir", dir)
	if outside.Outside == OutsideNone {
		return nil
	}
	spec, what := revier.PanelSpec{Kind: revier.PanelShell, Dir: dir}, "plain tab"
	if outside.Outside == OutsideAgent && req.Kind == revier.PanelAgent {
		agent, ok, err := outside.agent()
		if err != nil {
			return err
		}
		if ok {
			spec, what = revier.PanelSpec{Kind: revier.PanelAgent, Title: outside.Agent, Command: agent.Command, Dir: dir}, "agent tab"
		} else {
			slog.Warn("tab outside a workspace", "err", "config.toml declares no [[agent]] to run; the tab is a plain shell")
		}
	}
	if beside, ok := c.View.(revier.BesideOpener); ok && w.beside {
		if err := beside.OpenBeside(ctx, req.Panel, spec); err != nil {
			return fmt.Errorf("%s: %s: %w", c.View.Name(), what, err)
		}
		return nil
	}
	tab := revier.Realization{Dir: dir, Panels: []revier.PanelSpec{spec}}
	opener, _ := c.tabsOf(c.terminal(), false) // PanelOwner found w in the runtime
	opened, err := opener.OpenTab(ctx, w.Ref, tab, nil)
	if err != nil {
		return fmt.Errorf("%s: %s: %w", c.Runtime.Name(), what, err)
	}
	if err := opener.FocusPanel(ctx, w.Ref, opened); err != nil {
		if ended(ctx, c.Runtime, w.Ref, opened, tab.Panels) {
			return fmt.Errorf("%s: %s: %w", c.Runtime.Name(), what, panelstart.ExitedAtOnce(spec))
		}
		err = fmt.Errorf("%s: focus the %s: %w", c.Runtime.Name(), what, err)
		if !stillListed(ctx, c.Runtime, w.Ref, opened) {
			return err
		}
		slog.Warn("tab outside a workspace", "panel", req.Panel, "ref", w.Ref, "err", err)
	}
	return nil
}
