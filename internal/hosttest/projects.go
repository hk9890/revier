package hosttest

import (
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// Prepare prepares every project, as the configuration prepares each file it
// loads.
func Prepare(projects []revier.Project) []core.Project {
	out := make([]core.Project, 0, len(projects))
	for _, p := range projects {
		out = append(out, core.PrepareProject(p))
	}
	return out
}
