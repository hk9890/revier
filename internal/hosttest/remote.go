package hosttest

import (
	"context"
	"sync"

	"github.com/hk9890/revier/pkg/revier"
)

// FakeRemote is an in-memory revier.Remote: the revier on another machine,
// answering with whatever views a test gives it.
type FakeRemote struct {
	mu   sync.Mutex
	name string

	// Revier is the version of the revier there: what Version answers with.
	Revier string
	// Views is what Survey answers with, whatever names it was asked for.
	Views []revier.ProjectView
	// Err makes every call fail, for the unreachable host path.
	Err error

	// Asked records the names of every Survey call, in order, so a test can
	// assert that a refresh costs one call per host whatever the project
	// count.
	Asked [][]revier.ProjectName
	// RunArgv is what RunCommand answers with; Runs records every ask.
	RunArgv []string
	Runs    []Run
	// Named is what Conversations answers with; Conversed records the names
	// of every Conversations call, in order.
	Named     []revier.ProjectView
	Conversed [][]revier.ProjectName
	// Recorded is what Events answers with; Days records every ask.
	Recorded []revier.Event
	Days     []int
}

// Run is one action asked for on one project.
type Run struct {
	Project revier.ProjectName
	Action  string
}

// PanelCommand is a stand-in for the ssh: the host, the kind, the project and
// the named agent, so a test can read what the panel was built for and what
// was appended.
func (f *FakeRemote) PanelCommand(project revier.ProjectName, kind revier.PanelKind, agent string) []string {
	argv := []string{"ssh", f.name, "revier", string(kind), "exec", "-p", string(project)}
	if agent != "" {
		argv = append(argv, "--agent", agent)
	}
	return argv
}

func (f *FakeRemote) RunCommand(project revier.ProjectName, action string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Runs = append(f.Runs, Run{Project: project, Action: action})
	return append([]string(nil), f.RunArgv...)
}

// NewRemote returns a fake remote for the host.
func NewRemote(name string, views ...revier.ProjectView) *FakeRemote {
	return &FakeRemote{name: name, Views: views}
}

func (f *FakeRemote) Name() string { return f.name }

func (f *FakeRemote) Version(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", f.Err
	}
	return f.Revier, nil
}

func (f *FakeRemote) Survey(_ context.Context, names []revier.ProjectName) ([]revier.ProjectView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Asked = append(f.Asked, append([]revier.ProjectName(nil), names...))
	if f.Err != nil {
		return nil, f.Err
	}
	return answer(f.Views), nil
}

func (f *FakeRemote) Conversations(_ context.Context, names []revier.ProjectName) ([]revier.ProjectView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Conversed = append(f.Conversed, append([]revier.ProjectName(nil), names...))
	if f.Err != nil {
		return nil, f.Err
	}
	return answer(f.Named), nil
}

func (f *FakeRemote) Events(_ context.Context, days int) ([]revier.Event, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Days = append(f.Days, days)
	if f.Err != nil {
		return nil, f.Err
	}
	return append([]revier.Event(nil), f.Recorded...), nil
}

// answer is a copy of the views down to their agents, as an answer decoded
// from JSON would be: the core renames a link's agents in place, and the
// next call must answer as the host does, not as the core left it.
func answer(views []revier.ProjectView) []revier.ProjectView {
	out := append([]revier.ProjectView(nil), views...)
	for i := range out {
		out[i].Agents = append([]revier.AgentView(nil), out[i].Agents...)
	}
	return out
}
