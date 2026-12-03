package core_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

// sharedListingProbe reads every panel through one shared source. With slow
// set, the source outlasts the survey's ctx: the first read is killed at the
// deadline, and every later one fails at once, each with an error that wraps
// the ctx's, as the claude probe's listing does.
type sharedListingProbe struct {
	hosttest.FakeProbe
	slow, broken bool
	asked        int
}

func (p *sharedListingProbe) Inspect(ctx context.Context, panel revier.Panel) (revier.AgentState, error) {
	p.asked++
	if p.broken {
		return revier.AgentState{}, errors.New("claude agents --json: exit status 1")
	}
	if p.slow {
		if p.asked == 1 {
			<-ctx.Done()
			return revier.AgentState{}, fmt.Errorf("%w: claude agents --json: signal: killed", ctx.Err())
		}
		return revier.AgentState{}, fmt.Errorf("claude agents --json: %w", ctx.Err())
	}
	return revier.AgentState{Harness: "claude", Status: revier.StatusIdle}, nil
}

// A survey read that its deadline cuts stops its probe for the rest of the
// survey, across every instance: the agents not yet read are unknown, and the
// cut is one WARN for the probe, not one per agent - 49 agents wrote 49 WARNs
// in one cut survey on a loaded machine. The next survey that reads the probe
// in time writes one recovered line for it, and none per agent.
func TestASurveyCutByItsDeadlineLogsItOncePerProbe(t *testing.T) {
	logged := captureLog(t)
	rt := hosttest.NewRuntime("rt")
	var projects []revier.Project
	for _, name := range []string{"one", "two"} {
		rt.Add("session:"+name, "kitty",
			revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude 1"},
			revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "claude 2"})
		projects = append(projects, revier.Project{Name: revier.ProjectName(name), Path: "/p/" + name, Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{
				Name: "session:" + name, Launch: []string{"x"}, Match: revier.Match{Title: "^session:" + name + "$"}}},
		}})
	}
	probe := &sharedListingProbe{FakeProbe: hosttest.FakeProbe{Harness: "claude", Marker: "claude"}, slow: true}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	r, err := c.Survey(ctx, core.Prepare(projects))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range r.Views {
		if len(v.Agents) != 2 {
			t.Fatalf("%s has agents %+v, want two", v.Project.Name, v.Agents)
		}
		for _, a := range v.Agents {
			if a.State.Status != revier.StatusUnknown {
				t.Errorf("%s panel %s is %q, want unknown after the cut", v.Project.Name, a.Panel, a.State.Status)
			}
		}
	}
	if probe.asked != 1 {
		t.Errorf("the probe was asked %d times, want once: the cut read stops it", probe.asked)
	}
	if n := strings.Count(logged.String(), `"msg":"probe"`); n != 1 ||
		!strings.Contains(logged.String(), `"level":"WARN","msg":"probe","probe":"claude","read":0,"failed":0,"unread":4,"cut":"context deadline exceeded: claude agents --json: signal: killed"`) {
		t.Errorf("logged %d probe lines, want one WARN for the probe with its counts and the cut read:\n%s", n, logged.String())
	}

	// A survey in which every read fails for a cause of its own says nothing
	// about the cut: the probe has not recovered.
	probe.slow, probe.broken = false, true
	if _, err := c.Survey(t.Context(), core.Prepare(projects)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logged.String(), `"msg":"probe: recovered","probe":"claude","read":0`) {
		t.Errorf("a survey whose every read failed wrote the probe's recovered line:\n%s", logged.String())
	}

	probe.broken = false
	if _, err := c.Survey(t.Context(), core.Prepare(projects)); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(logged.String(), `"msg":"probe: recovered","probe":"claude","read":`); n != 1 ||
		!strings.Contains(logged.String(), `"msg":"probe: recovered","probe":"claude","read":4,"failed":0,"unread":0`) {
		t.Errorf("a survey that read the probe in time wrote %d recovered lines, want one for the probe:\n%s", n, logged.String())
	}
}
