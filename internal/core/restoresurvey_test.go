package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/pkg/revier"
)

// A restore asks only the hosts of the links its session records: a host
// that sleeps held every restore behind its curtain for 5 to 11 seconds,
// sessions with none of its links included. A session that records the link
// still asks its host, whose word its plan reads.
func TestARestoreAsksOnlyTheHostsOfTheLinksItsSessionRecords(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", revier.ProjectView{Project: revier.Project{Name: "far-there"}})
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Machine: "box", Remotes: map[string]revier.Remote{"buildbox": remote}}
	projects := []core.Project{prepared(t, project()), linkProject(t)}

	here := session.Session{Projects: []session.Project{{Name: "revier", Targets: []session.Target{{Name: "home"}}}}}
	if r := c.SurveyToRestore(t.Context(), projects, here); len(r.Views) != len(projects) {
		t.Fatalf("SurveyToRestore = %d views, want one per project", len(r.Views))
	}
	if len(remote.Asked) != 0 {
		t.Fatalf("a restore of a session with no link asked the host %d times, want never", len(remote.Asked))
	}

	far := session.Session{Projects: []session.Project{{Name: "far", Targets: []session.Target{{Name: "home"}}}}}
	c.SurveyToRestore(t.Context(), projects, far)
	if len(remote.Asked) != 1 {
		t.Errorf("a restore of a session with the link asked the host %d times, want once", len(remote.Asked))
	}
}

// askedRemote tells, by closing asked, that its host was asked for a survey.
type askedRemote struct {
	*hosttest.FakeRemote
	asked chan struct{}
}

func (r *askedRemote) Survey(ctx context.Context, names []revier.ProjectName) ([]revier.ProjectView, error) {
	close(r.asked)
	return r.FakeRemote.Survey(ctx, names)
}

// waitingProbe reads an agent only once the host was asked, or after a
// second, and says which came first.
type waitingProbe struct {
	hosttest.FakeProbe
	asked    <-chan struct{}
	sawAsked bool
}

func (p *waitingProbe) Inspect(ctx context.Context, panel revier.Panel) (revier.AgentState, error) {
	select {
	case <-p.asked:
		p.sawAsked = true
	case <-time.After(time.Second):
	}
	return revier.AgentState{Harness: "claude", Status: revier.StatusIdle}, nil
}

// A restore's survey asks the host of a recorded link while this machine is
// listed, as every survey does: one after the other, a slow listing and a
// slow host add up behind the curtain.
func TestARestoreAsksTheHostOfItsLinkWhileThisMachineIsListed(t *testing.T) {
	asked := make(chan struct{})
	remote := &askedRemote{FakeRemote: hosttest.NewRemote("buildbox", revier.ProjectView{Project: revier.Project{Name: "far-there"}}), asked: asked}
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"})
	probe := &waitingProbe{FakeProbe: hosttest.FakeProbe{Harness: "claude", Marker: "claude"}, asked: asked}
	c := &core.Core{Runtime: rt, View: rt, Machine: "box", Probes: []revier.AgentProbe{probe}, Remotes: map[string]revier.Remote{"buildbox": remote}}
	projects := []core.Project{prepared(t, project()), linkProject(t)}

	far := session.Session{Projects: []session.Project{{Name: "far", Targets: []session.Target{{Name: "home"}}}}}
	c.SurveyToRestore(t.Context(), projects, far)
	if !probe.sawAsked {
		t.Error("the host was asked only after this machine's agents were read, want while they are read")
	}
}
