package core

import (
	"context"

	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/pkg/revier"
)

// ClosePanel ends the program of one panel and leaves the rest of its tab, as
// a terminal's own close of one window does: what a terminal key asks for in a
// window a view draws over another runtime. panel is the id the key passes, as
// for TabClosePlan. It asks nothing, also while an agent works in the panel
// (decisions/0230), and saves no session. It names the project whose workspace
// held the panel. A panel that no project's open workspace holds is an error
// that wraps ErrNoWorkspace or ErrNoPanel, and closes nothing.
func (c *Core) ClosePanel(ctx context.Context, projects []Project, panel revier.PanelID) (revier.ProjectName, error) {
	w, err := c.PanelOwner(ctx, projects, panel)
	if err != nil {
		return "", err
	}
	err = c.Runtime.ClosePanel(ctx, w.Ref, w.panel)
	c.note(record.Line{Kind: record.KindClose, Project: w.Project.Name, Host: w.Ref.Host, Ref: w.Ref.ID, Panel: w.panel}.Failed(err))
	return w.Project.Name, err
}
