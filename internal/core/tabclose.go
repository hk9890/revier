package core

import (
	"context"
	"log/slog"

	"github.com/hk9890/revier/pkg/revier"
)

// TabClose is what the close of a tab a terminal key asks for closes: the
// project whose workspace holds the tab, and the plan, one step that closes the
// whole tab.
type TabClose struct {
	Project Project
	Plan    []CloseStep

	// rest is the view's tab when it also holds windows of the view's own,
	// which no step closes, and restErr why the view could not say.
	rest    string
	restErr error
}

// TabClosePlan decides what closing the tab of panel closes. panel is the id
// a terminal key passes, which the view maps to the runtime's panel, as
// PanelOwner does for a new tab. The step closes every panel of the tab,
// whatever runs there, and the caller closes it forced: the key closes a
// tab whose agent works (decisions/0229). So the plan needs no survey, and the
// step of a link is marked Unread, which keeps the close from asking its
// host. A panel that no project's open workspace holds is an error that wraps
// ErrNoWorkspace or ErrNoPanel, and closes nothing.
func (c *Core) TabClosePlan(ctx context.Context, projects []Project, panel revier.PanelID) (TabClose, error) {
	w, err := c.PanelOwner(ctx, projects, panel)
	if err != nil {
		return TabClose{}, err
	}
	inst, _ := instanceIn(w.snap[c.Runtime.Name()], w.Ref)
	step := CloseStep{Project: w.Project.Name, Ref: w.Ref, Panel: w.panel, Panels: tabAt(inst, w.panel), Tab: true}
	if w.Project.Remote != nil {
		step.Unread = "its host is not asked"
	}
	tc := TabClose{Project: w.Project, Plan: []CloseStep{c.closeStep(step)}}
	// Read before the tab is hidden: the window panel names goes then.
	if rest, ok := c.View.(revier.TabRestCloser); ok {
		tc.rest, tc.restErr = rest.TabRest(ctx, panel)
	}
	return tc, nil
}

// HoldTabClose reports whether no other close of a tab of the project runs,
// and holds the next one off until release. A tab is off the screen before its
// programs end, so the repeats of a key held too long would reach the next tab.
func (c *Core) HoldTabClose(tc TabClose) (release func(), ok bool) {
	if c.Ledger == nil {
		return func() {}, true
	}
	return c.Ledger.TryTabClose(tc.Project.Name)
}

// HideTab closes the view's windows of the tab's panels, so the tab leaves the
// screen at the press and not when its last program has ended. The caller
// ends the programs next. It has a budget of its own, as CloseTabRest has. A
// view that fails leaves the windows to go with their programs.
func (c *Core) HideTab(ctx context.Context, tc TabClose) {
	hider, ok := c.View.(revier.PanelHider)
	if !ok {
		return
	}
	hiding, stop := phaseContext(ctx, CloseListBudget)
	defer stop()
	step := tc.Plan[0]
	if err := hider.HidePanels(hiding, step.Ref, step.Panels); err != nil {
		// Logs "tab hide" at Warn with project, ref, panel and err when the view
		// could not close the tab's windows. The close of the tab goes on.
		slog.Warn("tab hide", "project", tc.Project.Name, "ref", step.Ref, "panel", step.Panel, "err", err)
	}
}

// CloseTabRest closes what the view itself still holds of a tab whose plan
// ran, as a split of the terminal's own beside the panels: the key closes the
// whole tab, also where a panel did not end (decisions/0229). It has a budget
// of its own, as each phase of the close has: the survey can have used up ctx.
func (c *Core) CloseTabRest(ctx context.Context, tc TabClose) error {
	rest, ok := c.View.(revier.TabRestCloser)
	if !ok || tc.rest == "" {
		return tc.restErr
	}
	closing, stop := phaseContext(ctx, CloseListBudget)
	defer stop()
	return rest.CloseTabRest(closing, tc.rest)
}
