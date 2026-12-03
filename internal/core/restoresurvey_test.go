package core_test

import (
	"testing"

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
