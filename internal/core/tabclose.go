package core

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/hk9890/revier/pkg/revier"
)

// TabClose is what the close of a tab a terminal key asks for closes: the
// project whose workspace holds the tab, and, once TabClosePlan ran, the survey
// the plan was drawn from and the plan, one step that closes the whole tab.
type TabClose struct {
	Project Project
	Report  Report
	Plan    []CloseStep

	// ref and panels are the tab as FindTab listed it, and panel the one of
	// them the key was pressed in.
	ref    revier.TargetRef
	panel  revier.PanelID
	panels []revier.PanelID

	// rest is the view's tab when it also holds windows of the view's own,
	// which no step closes, and restErr why the view could not say.
	rest    string
	restErr error
}

// FindTab finds the tab of panel, the id a terminal key passes, which the view
// maps to the runtime's panel, as PanelOwner does for a new tab. A panel that
// no project's open workspace holds is an error that wraps ErrNoWorkspace or
// ErrNoPanel.
func (c *Core) FindTab(ctx context.Context, projects []Project, panel revier.PanelID) (TabClose, error) {
	w, err := c.PanelOwner(ctx, projects, panel)
	if err != nil {
		return TabClose{}, err
	}
	inst, _ := instanceIn(w.snap[c.Runtime.Name()], w.Ref)
	tc := TabClose{Project: w.Project, ref: w.Ref, panel: w.panel, panels: tabAt(inst, w.panel)}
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
// screen at the press and not when its last program has ended. It runs before
// the plan's survey, which can wait for a link's host. It has a budget of its
// own, as CloseTabRest has. A view that fails leaves the windows to go with
// their programs.
func (c *Core) HideTab(ctx context.Context, tc TabClose) {
	hider, ok := c.View.(revier.PanelHider)
	if !ok {
		return
	}
	hiding, stop := phaseContext(ctx, CloseListBudget)
	defer stop()
	if err := hider.HidePanels(hiding, tc.ref, tc.panels); err != nil {
		// Logs "tab hide" at Warn with project, ref, panel and err when the view
		// could not close the tab's windows. The close of the tab goes on.
		slog.Warn("tab hide", "project", tc.Project.Name, "ref", tc.ref, "panel", tc.panel, "err", err)
	}
}

// TabClosePlan surveys, and decides what closing the tab FindTab found closes.
// The step closes every panel of the tab, whatever runs there, and the caller
// closes it forced: the key closes a tab whose agent works (decisions/0229). A
// tab gone since is an error that wraps ErrNoPanel.
func (c *Core) TabClosePlan(ctx context.Context, tc TabClose) (TabClose, error) {
	tc.Report = c.SurveyToClose(ctx, []Project{tc.Project}, tc.Project.Name)
	tc.Plan = c.ClosePlan(tc.Report, tc.Project.Name, CloseRow{Tab: tc.ref, Panel: tc.panel})
	if len(tc.Plan) == 0 {
		return tc, fmt.Errorf("%w %s", ErrNoPanel, tc.panel)
	}
	return tc, nil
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
