package core

import (
	"context"
	"fmt"

	"github.com/hk9890/revier/pkg/revier"
)

// TabClose is what the close of a tab a terminal key asks for closes: the
// project whose workspace holds the tab, the survey the plan was drawn
// from, and the plan, one step that closes the whole tab.
type TabClose struct {
	Project Project
	Report  Report
	Plan    []CloseStep

	// rest is the view's own windows in the tab, which no step closes, and
	// restErr why the view could not list them.
	rest    []revier.PanelID
	restErr error
}

// TabClosePlan decides what closing the tab of panel closes. panel is the id
// a terminal key passes, which the view maps to the runtime's panel, as
// PanelOwner does for a new tab. The step closes every panel of the tab,
// whatever runs there, and the caller closes it forced: the key closes a
// tab whose agent works (decisions/0229). A panel that no project's
// open workspace holds is an error that wraps ErrNoWorkspace or ErrNoPanel,
// and closes nothing. So is a tab gone between the key and the plan.
func (c *Core) TabClosePlan(ctx context.Context, projects []Project, panel revier.PanelID) (TabClose, error) {
	w, err := c.PanelOwner(ctx, projects, panel)
	if err != nil {
		return TabClose{}, err
	}
	report := c.SurveyToClose(ctx, []Project{w.Project}, w.Project.Name)
	plan := c.ClosePlan(report, w.Project.Name, CloseRow{Tab: w.Ref, Panel: w.panel})
	if len(plan) == 0 {
		return TabClose{}, fmt.Errorf("%w %s", ErrNoPanel, panel)
	}
	tc := TabClose{Project: w.Project, Report: report, Plan: plan}
	// Read now: the window panel names goes with the terminal it shows.
	if rest, ok := c.View.(revier.TabRestCloser); ok {
		tc.rest, tc.restErr = rest.TabRest(ctx, panel)
	}
	return tc, nil
}

// CloseTabRest closes what the view itself still holds of a tab whose plan is
// closed, as a split of the terminal's own beside the panels: the key closes
// the whole tab.
func (c *Core) CloseTabRest(ctx context.Context, tc TabClose) error {
	rest, ok := c.View.(revier.TabRestCloser)
	if !ok || len(tc.rest) == 0 {
		return tc.restErr
	}
	return rest.CloseTabRest(ctx, tc.rest)
}
