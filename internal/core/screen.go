package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/hk9890/revier/pkg/revier"
)

// ErrNoScreen means nothing here can say what the agent's panel shows: it is
// no panel of the runtime. It is a normal outcome, and the mirror says so.
var ErrNoScreen = errors.New("the agent's panel cannot be read")

// Screen is what the agent's panel shows: what both panes mirror, and what
// `revier agent read --screen` prints.
func (c *Core) Screen(ctx context.Context, a revier.AgentView) (string, error) {
	if !c.onRuntime(a.Ref) {
		return "", fmt.Errorf("agent %s: %w", a.Panel, ErrNoScreen)
	}
	return c.Runtime.ReadPanel(ctx, a.Ref, a.Panel)
}
