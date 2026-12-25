package core_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// A project worked in on more days comes before one toggled more often, and an
// agent that was only open makes no day.
func TestUseByProjectRanksByDaysThenByGo(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 12, 0, 0, 0, time.Local) }
	events := []revier.Event{
		{Time: day(1), Kind: revier.EventGo, Project: "steady"},
		{Time: day(1), Kind: revier.EventGo, Project: "toggled"},
		{Time: day(1), Kind: revier.EventGo, Project: "toggled"},
		{Time: day(1), Kind: revier.EventGo, Project: "once"},
		{Time: day(2), Kind: revier.EventAgentSession, Project: "idle", Agent: "claude", Session: "s1", Dir: "/idle"},
		{Time: day(3), Kind: revier.EventAgentSession, Project: "idle", Agent: "claude", Session: "s1", Dir: "/idle/wt"},
		{Time: day(3), Kind: revier.EventAgentNew, Project: "steady"},
	}

	got := core.UseByProject(events)

	want := []core.ProjectUse{
		{Project: "steady", Days: []string{"2026-12-01", "2026-12-03"}, Last: day(3), Events: map[string]int{revier.EventGo: 1, revier.EventAgentNew: 1}, Sessions: []core.UsedSession{}},
		{Project: "toggled", Days: []string{"2026-12-01"}, Last: day(1), Events: map[string]int{revier.EventGo: 2}, Sessions: []core.UsedSession{}},
		{Project: "once", Days: []string{"2026-12-01"}, Last: day(1), Events: map[string]int{revier.EventGo: 1}, Sessions: []core.UsedSession{}},
		{Project: "idle", Days: []string{}, Last: day(3), Events: map[string]int{}, Sessions: []core.UsedSession{{Session: "s1", Agent: "claude", Dir: "/idle/wt"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("use =\n%+v\nwant\n%+v", got, want)
	}
}
