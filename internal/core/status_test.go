package core_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// sharedStatuses is config.toml's statuses: one at each place.
var sharedStatuses = []core.Status{
	{At: core.StatusRuleLeft, Run: []string{"rule-left"}},
	{At: core.StatusRuleRight, Run: []string{"rule-right"}, Every: time.Minute},
	{At: core.StatusProjectLine, Run: []string{"ci"}, Every: 30 * time.Second},
	{At: core.StatusProject, Title: "Info", Run: []string{"info"}, Every: time.Minute},
}

func statusProject(own ...core.Status) core.Project {
	p := core.PrepareProject(revier.Project{Name: "revier", Path: "/src/revier"})
	p.Status = own
	return p
}

func TestStatusOfTakesTheSharedPaneStatusesAndNotTheRule(t *testing.T) {
	got, errs := statusProject().StatusOf(sharedStatuses)
	if len(errs) != 0 {
		t.Fatalf("errors = %v, want none", errs)
	}
	want := []core.Status{sharedStatuses[2], sharedStatuses[3]}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("StatusOf = %+v, want %+v", got, want)
	}
}

func TestStatusOfMergesAProjectTableIntoTheSharedOneFieldByField(t *testing.T) {
	p := statusProject(
		core.Status{At: core.StatusProject, Title: "Build"},
		core.Status{At: core.StatusProjectLine, Run: []string{"ci", "--branch"}},
	)
	got, errs := p.StatusOf(sharedStatuses)
	if len(errs) != 0 {
		t.Fatalf("errors = %v, want none", errs)
	}
	want := []core.Status{
		{At: core.StatusProjectLine, Run: []string{"ci", "--branch"}, Every: 30 * time.Second},
		{At: core.StatusProject, Title: "Build", Run: []string{"info"}, Every: time.Minute},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("StatusOf = %+v, want %+v", got, want)
	}
}

func TestStatusOfAddsAProjectTableAtAPlaceNoSharedOneFills(t *testing.T) {
	shared := []core.Status{sharedStatuses[0], sharedStatuses[2]}
	own := core.Status{At: core.StatusProject, Title: "Deploy", Run: []string{"deploy-state"}}
	got, errs := statusProject(own).StatusOf(shared)
	if len(errs) != 0 {
		t.Fatalf("errors = %v, want none", errs)
	}
	want := []core.Status{sharedStatuses[2], own}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("StatusOf = %+v, want %+v", got, want)
	}
}

// A project with no path, such as one whose file did not load, has no
// checkout for a shared command to read: it takes its own status alone.
func TestStatusOfOfAProjectWithNoPathTakesNoSharedStatus(t *testing.T) {
	p := core.PrepareProject(revier.Project{Name: "broken"})
	if got, errs := p.StatusOf(sharedStatuses); len(got) != 0 || len(errs) != 0 {
		t.Errorf("StatusOf = %+v, %v; want nothing", got, errs)
	}
	p.Status = []core.Status{{At: core.StatusProject, Run: []string{"info"}}}
	if got, errs := p.StatusOf(sharedStatuses); !reflect.DeepEqual(got, p.Status) || len(errs) != 0 {
		t.Errorf("StatusOf = %+v, %v; want its own", got, errs)
	}
}

func TestStatusOfLeavesOutAStatusThatRunsNothing(t *testing.T) {
	shared := []core.Status{sharedStatuses[2]}
	p := statusProject(
		core.Status{At: core.StatusProject, Title: "Build"},
		core.Status{At: core.StatusProjectLine, Every: 10 * time.Second},
	)
	got, errs := p.StatusOf(shared)
	want := []core.Status{{At: core.StatusProjectLine, Run: []string{"ci"}, Every: 10 * time.Second}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("StatusOf = %+v, want %+v", got, want)
	}
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), `"project"`) {
		t.Errorf("errors = %v, want one naming status \"project\"", errs)
	}
}

func TestStatusOfDoesNotChangeTheSharedStatuses(t *testing.T) {
	shared := []core.Status{{At: core.StatusProject, Title: "Info", Run: []string{"info"}}}
	statusProject(core.Status{At: core.StatusProject, Title: "Build"}).StatusOf(shared)
	if shared[0].Title != "Info" {
		t.Errorf("shared title = %q, want Info", shared[0].Title)
	}
}
