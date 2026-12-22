package tui

import (
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// A pick of no agent ends only once every linked host has answered a round
// asked at or after the pick: an answer from before it cannot hold an agent
// that started since, and a round still out has not answered.
func TestAPickWaitsForARoundOfEveryHostAskedSinceIt(t *testing.T) {
	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	link := core.Project{Project: revier.Project{Name: "far", Remote: &revier.Link{Host: "buildbox", Project: "far"}}}
	for name, c := range map[string]struct {
		rounds  map[string]time.Time
		polling []string
		want    bool
	}{
		"never asked":            {want: false},
		"asked before the pick":  {rounds: map[string]time.Time{"buildbox": at.Add(-time.Minute)}, want: false},
		"asked since, still out": {rounds: map[string]time.Time{"buildbox": at}, polling: []string{"buildbox"}, want: false},
		"asked since, answered":  {rounds: map[string]time.Time{"buildbox": at.Add(time.Second)}, want: true},
	} {
		m := Model{projects: []core.Project{link}, sched: schedule{rounds: c.rounds, polling: c.polling}}
		if got := m.sched.answeredSince(m.linkedHosts(), at); got != c.want {
			t.Errorf("%s: answeredSince = %v, want %v", name, got, c.want)
		}
	}
	m := Model{}
	if !m.sched.answeredSince(m.linkedHosts(), at) {
		t.Error("with no linked host the pick waited for one")
	}
}
