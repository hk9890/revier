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
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/pkg/revier"
)

// sharedListingProbe reads every panel through one shared source, as the
// claude probe reads its listing. With slow set, the source outlasts the
// walk's ctx: the first read is killed at the deadline, and every later one
// fails at once, each with an error that wraps the ctx's. With broken set,
// the source fails, and every read with it. With split set, the reads of
// each panel id fail with an err of their own, which the same panel id of
// every instance shares. The panel named alone fails for a cause of its own.
type sharedListingProbe struct {
	hosttest.FakeProbe
	slow, broken, split bool
	alone               revier.PanelID
	asked               int
}

func (p *sharedListingProbe) Inspect(ctx context.Context, panel revier.Panel) (revier.AgentState, error) {
	p.asked++
	switch {
	case p.broken:
		return revier.AgentState{}, errors.New("listing: exit status 1")
	case p.split:
		return revier.AgentState{}, errors.New("source " + string(panel.ID) + " failed")
	case p.slow && p.asked == 1:
		<-ctx.Done()
		return revier.AgentState{}, fmt.Errorf("%w: listing: signal: killed", ctx.Err())
	case p.slow:
		return revier.AgentState{}, fmt.Errorf("listing: %w", ctx.Err())
	case panel.ID == p.alone:
		return revier.AgentState{}, errors.New("the session of " + panel.Title + " is gone")
	}
	return revier.AgentState{Harness: p.Harness, Status: revier.StatusIdle}, nil
}

// twoProjects is two projects whose homes hold two agent panels each, read by
// one sharedListingProbe named probe. The log remembers a failing line per
// probe name for the whole test binary, so each test names its own probe
// and ends on a walk that succeeds.
func twoProjects(t *testing.T, probe string) (*core.Core, *sharedListingProbe, []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	var projects []revier.Project
	for _, name := range []string{"one", "two"} {
		rt.Add("session:"+name, "kitty",
			revier.Panel{ID: "1", Kind: revier.PanelTool, Title: name + " agent 1"},
			revier.Panel{ID: "2", Kind: revier.PanelTool, Title: name + " agent 2"})
		projects = append(projects, revier.Project{Name: revier.ProjectName(name), Path: "/p/" + name, Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{
				Name: "session:" + name, Launch: []string{"x"}, Match: revier.Match{Title: "^session:" + name + "$"}}},
		}})
	}
	p := &sharedListingProbe{FakeProbe: hosttest.FakeProbe{Harness: probe, Marker: "agent"}}
	return &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{p}}, p, hosttest.Prepare(projects)
}

func surveyed(t *testing.T, ctx context.Context, c *core.Core, projects []core.Project) core.Report {
	t.Helper()
	r := c.Survey(ctx, projects)
	return r
}

// A survey read that its deadline cuts stops its probe for the rest of the
// survey, across every instance: the agents not yet read are unknown, and the
// cut is one WARN for the probe, not one per agent - 49 agents wrote 49 WARNs
// in one cut survey on a loaded machine. The next survey that reads the probe
// in time writes one recovered line for it, and none per agent.
func TestASurveyCutByItsDeadlineLogsItOncePerProbe(t *testing.T) {
	logged := testenv.CaptureLog(t)
	c, probe, projects := twoProjects(t, "cutsurvey")
	probe.slow = true

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	for _, v := range surveyed(t, ctx, c, projects).Views {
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
		!strings.Contains(logged.String(), `"level":"WARN","msg":"probe","probe":"cutsurvey","read":0,"failed":0,"unread":4,"cut":"context deadline exceeded: listing: signal: killed"`) {
		t.Errorf("logged %d probe lines, want one WARN for the probe with its counts and the cut read:\n%s", n, logged.String())
	}

	probe.slow = false
	surveyed(t, t.Context(), c, projects)
	if n := strings.Count(logged.String(), `"msg":"probe: recovered"`); n != 1 ||
		!strings.Contains(logged.String(), `"msg":"probe: recovered","probe":"cutsurvey","read":4,"failed":0,"unread":0`) {
		t.Errorf("a survey that read the probe in time wrote %d recovered lines, want one for the probe:\n%s", n, logged.String())
	}
}

// A failure of the probe's shared source fails every read with one err: it
// is one WARN for the probe, not one per agent, and a survey in which every
// read failed writes no recovered line. The next survey that reads in time
// writes one recovered line for the probe, and none per agent.
func TestASurveyLogsAFailureEveryReadSharesOncePerProbe(t *testing.T) {
	logged := testenv.CaptureLog(t)
	c, probe, projects := twoProjects(t, "broken")

	probe.broken = true
	surveyed(t, t.Context(), c, projects)
	surveyed(t, t.Context(), c, projects)
	if n := strings.Count(logged.String(), `"msg":"probe"`); n != 1 ||
		!strings.Contains(logged.String(), `"level":"WARN","msg":"probe","probe":"broken","read":0,"failed":4,"unread":0,"cut":"","err":"listing: exit status 1"`) {
		t.Errorf("two surveys whose every read failed logged %d probe lines, want one WARN for the probe:\n%s", n, logged.String())
	}
	if strings.Contains(logged.String(), `recovered`) {
		t.Errorf("a survey whose every read failed wrote a recovered line:\n%s", logged.String())
	}

	probe.broken = false
	surveyed(t, t.Context(), c, projects)
	if n := strings.Count(logged.String(), `"msg":"probe: recovered"`); n != 1 ||
		!strings.Contains(logged.String(), `"msg":"probe: recovered","probe":"broken","read":4,"failed":0,"unread":0`) {
		t.Errorf("a survey that read the probe wrote %d recovered lines, want one for the probe:\n%s", n, logged.String())
	}
}

// Reads that fail with errs of their own are each their panel's line, with
// its ref and panel, also where another panel shares the text: only the
// panel says which agent failed. They write no line for the probe.
func TestASurveyLogsFailuresThatDifferForTheirPanels(t *testing.T) {
	logged := testenv.CaptureLog(t)
	c, probe, projects := twoProjects(t, "split")

	probe.split = true
	surveyed(t, t.Context(), c, projects)
	if n := strings.Count(logged.String(), `"level":"WARN","msg":"probe","probe":"split","ref"`); n != 4 {
		t.Errorf("logged %d probe WARNs for a panel, want one per panel:\n%s", n, logged.String())
	}
	if strings.Contains(logged.String(), `"probe":"split","read"`) {
		t.Errorf("a survey whose failures differ wrote a line for the probe:\n%s", logged.String())
	}

	probe.split = false
	surveyed(t, t.Context(), c, projects)
	if n := strings.Count(logged.String(), `"msg":"probe: recovered","probe":"split","ref"`); n != 4 {
		t.Errorf("logged %d recovered lines for a panel, want one per panel:\n%s", n, logged.String())
	}
}

// A read that fails for a cause of its own while others succeed is the line
// of its panel, with its ref and panel, and writes no line for the probe.
func TestASurveyLogsAFailureOfOnePanelForThatPanel(t *testing.T) {
	logged := testenv.CaptureLog(t)
	c, probe, projects := twoProjects(t, "alone")

	probe.alone = "2"
	surveyed(t, t.Context(), c, projects)
	if n := strings.Count(logged.String(), `"level":"WARN","msg":"probe"`); n != 2 ||
		!strings.Contains(logged.String(), `"panel":"2","err":"the session of one agent 2 is gone"`) ||
		!strings.Contains(logged.String(), `"panel":"2","err":"the session of two agent 2 is gone"`) {
		t.Errorf("logged %d probe WARNs, want one for panel 2 of each instance:\n%s", n, logged.String())
	}

	probe.alone = ""
	surveyed(t, t.Context(), c, projects)
	if n := strings.Count(logged.String(), `"msg":"probe: recovered","probe":"alone","ref"`); n != 2 {
		t.Errorf("logged %d recovered lines for a panel, want one for panel 2 of each instance:\n%s", n, logged.String())
	}
}

// The one read of a walk, failed, is the line of its panel, with its ref and
// panel, and writes no line for the probe: one failure says nothing of the
// probe's source, and only the panel says which agent failed.
func TestASurveyLogsTheOnlyReadThatFailedForItsPanel(t *testing.T) {
	logged := testenv.CaptureLog(t)
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:one", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "one agent 1"})
	probe := &sharedListingProbe{FakeProbe: hosttest.FakeProbe{Harness: "single", Marker: "agent"}}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}
	projects := hosttest.Prepare([]revier.Project{{Name: "one", Path: "/p/one", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:one", Launch: []string{"x"}, Match: revier.Match{Title: "^session:one$"}}},
	}}})

	probe.broken = true
	surveyed(t, t.Context(), c, projects)
	if probe.asked != 1 {
		t.Fatalf("the probe was asked %d times, want once: the walk has one panel", probe.asked)
	}
	if n := strings.Count(logged.String(), `"level":"WARN","msg":"probe"`); n != 1 ||
		!strings.Contains(logged.String(), `"level":"WARN","msg":"probe","probe":"single","ref"`) ||
		!strings.Contains(logged.String(), `"panel":"1","err":"listing: exit status 1"`) {
		t.Errorf("logged %d probe WARNs, want one for panel 1 with its ref:\n%s", n, logged.String())
	}
	if strings.Contains(logged.String(), `"probe":"single","read"`) {
		t.Errorf("a survey whose only read failed wrote a line for the probe:\n%s", logged.String())
	}

	probe.broken = false
	surveyed(t, t.Context(), c, projects)
	if n := strings.Count(logged.String(), `"msg":"probe: recovered","probe":"single","ref"`); n != 1 {
		t.Errorf("logged %d recovered lines for a panel, want one for panel 1:\n%s", n, logged.String())
	}
}

// Resolving an agent's address reads its panels in one walk too: a cut there
// is one WARN for the probe, not one per agent.
func TestAnAgentAddressCutByItsDeadlineLogsItOncePerProbe(t *testing.T) {
	logged := testenv.CaptureLog(t)
	c, probe, projects := twoProjects(t, "cutaddress")
	probe.slow = true

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, _ = c.Agent(ctx, projects[0], "")
	if probe.asked != 1 {
		t.Errorf("the probe was asked %d times, want once: the cut read stops it", probe.asked)
	}
	if n := strings.Count(logged.String(), `"msg":"probe"`); n != 1 ||
		!strings.Contains(logged.String(), `"level":"WARN","msg":"probe","probe":"cutaddress","read":0,"failed":0,"unread":2,"cut":`) {
		t.Errorf("logged %d probe lines, want one WARN for the probe:\n%s", n, logged.String())
	}

	probe.slow = false
	_, _ = c.Agent(t.Context(), projects[0], "")
	if !strings.Contains(logged.String(), `"msg":"probe: recovered","probe":"cutaddress","read":2`) {
		t.Errorf("a walk that read the probe in time wrote no recovered line for it:\n%s", logged.String())
	}
}
