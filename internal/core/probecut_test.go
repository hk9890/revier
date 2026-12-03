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
		return revier.AgentState{}, errors.New("claude agents --json: exit status 1")
	case p.split:
		return revier.AgentState{}, errors.New("source " + string(panel.ID) + " failed")
	case p.slow && p.asked == 1:
		<-ctx.Done()
		return revier.AgentState{}, fmt.Errorf("%w: claude agents --json: signal: killed", ctx.Err())
	case p.slow:
		return revier.AgentState{}, fmt.Errorf("claude agents --json: %w", ctx.Err())
	case panel.ID == p.alone:
		return revier.AgentState{}, errors.New("the session of " + panel.Title + " is gone")
	}
	return revier.AgentState{Harness: "claude", Status: revier.StatusIdle}, nil
}

// twoProjects is two projects whose homes hold two agent panels each, read by
// one sharedListingProbe.
func twoProjects(t *testing.T) (*core.Core, *sharedListingProbe, []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	var projects []revier.Project
	for _, name := range []string{"one", "two"} {
		rt.Add("session:"+name, "kitty",
			revier.Panel{ID: "1", Kind: revier.PanelTool, Title: name + " claude 1"},
			revier.Panel{ID: "2", Kind: revier.PanelTool, Title: name + " claude 2"})
		projects = append(projects, revier.Project{Name: revier.ProjectName(name), Path: "/p/" + name, Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{
				Name: "session:" + name, Launch: []string{"x"}, Match: revier.Match{Title: "^session:" + name + "$"}}},
		}})
	}
	probe := &sharedListingProbe{FakeProbe: hosttest.FakeProbe{Harness: "claude", Marker: "claude"}}
	return &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}, probe, core.Prepare(projects)
}

func surveyed(t *testing.T, ctx context.Context, c *core.Core, projects []core.Project) core.Report {
	t.Helper()
	r, err := c.Survey(ctx, projects)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A survey read that its deadline cuts stops its probe for the rest of the
// survey, across every instance: the agents not yet read are unknown, and the
// cut is one WARN for the probe, not one per agent - 49 agents wrote 49 WARNs
// in one cut survey on a loaded machine. The next survey that reads the probe
// in time writes one recovered line for it, and none per agent.
func TestASurveyCutByItsDeadlineLogsItOncePerProbe(t *testing.T) {
	logged := captureLog(t)
	c, probe, projects := twoProjects(t)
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
		!strings.Contains(logged.String(), `"level":"WARN","msg":"probe","probe":"claude","read":0,"failed":0,"unread":4,"cut":"context deadline exceeded: claude agents --json: signal: killed"`) {
		t.Errorf("logged %d probe lines, want one WARN for the probe with its counts and the cut read:\n%s", n, logged.String())
	}

	probe.slow = false
	surveyed(t, t.Context(), c, projects)
	if n := strings.Count(logged.String(), `"msg":"probe: recovered"`); n != 1 ||
		!strings.Contains(logged.String(), `"msg":"probe: recovered","probe":"claude","read":4,"failed":0,"unread":0`) {
		t.Errorf("a survey that read the probe in time wrote %d recovered lines, want one for the probe:\n%s", n, logged.String())
	}
}

// A failure of the probe's shared source fails every read with one err: it
// is one WARN for the probe, not one per agent, and a survey in which every
// read failed writes no recovered line. The next survey that reads in time
// writes one recovered line for the probe, and none per agent.
func TestASurveyLogsAFailureEveryReadSharesOncePerProbe(t *testing.T) {
	logged := captureLog(t)
	c, probe, projects := twoProjects(t)

	probe.broken = true
	surveyed(t, t.Context(), c, projects)
	surveyed(t, t.Context(), c, projects)
	if n := strings.Count(logged.String(), `"msg":"probe"`); n != 1 ||
		!strings.Contains(logged.String(), `"level":"WARN","msg":"probe","probe":"claude","read":0,"failed":4,"unread":0,"cut":"","err":"claude agents --json: exit status 1"`) {
		t.Errorf("two surveys whose every read failed logged %d probe lines, want one WARN for the probe:\n%s", n, logged.String())
	}
	if strings.Contains(logged.String(), `recovered`) {
		t.Errorf("a survey whose every read failed wrote a recovered line:\n%s", logged.String())
	}

	probe.broken = false
	surveyed(t, t.Context(), c, projects)
	if n := strings.Count(logged.String(), `"msg":"probe: recovered"`); n != 1 ||
		!strings.Contains(logged.String(), `"msg":"probe: recovered","probe":"claude","read":4,"failed":0,"unread":0`) {
		t.Errorf("a survey that read the probe wrote %d recovered lines, want one for the probe:\n%s", n, logged.String())
	}
}

// Each err that more than one read of a walk shares is a WARN for the probe
// of its own: a second one is not lost behind the first.
func TestASurveyLogsEachSharedFailureOnce(t *testing.T) {
	logged := captureLog(t)
	c, probe, projects := twoProjects(t)

	probe.split = true
	surveyed(t, t.Context(), c, projects)
	for _, want := range []string{"source 1 failed", "source 2 failed"} {
		if n := strings.Count(logged.String(), `"failed":4,"unread":0,"cut":"","err":"`+want+`"`); n != 1 {
			t.Errorf("logged %q %d times for the probe, want once:\n%s", want, n, logged.String())
		}
	}
	if n := strings.Count(logged.String(), `"level":"WARN"`); n != 2 {
		t.Errorf("logged %d WARNs, want one per shared err:\n%s", n, logged.String())
	}
}

// A read that fails for a cause of its own is still the line of its panel,
// with its ref and panel, and writes no line for the probe.
func TestASurveyLogsAFailureOfOnePanelForThatPanel(t *testing.T) {
	logged := captureLog(t)
	c, probe, projects := twoProjects(t)

	probe.alone = "2"
	surveyed(t, t.Context(), c, projects)
	if n := strings.Count(logged.String(), `"level":"WARN","msg":"probe"`); n != 2 ||
		!strings.Contains(logged.String(), `"panel":"2","err":"the session of one claude 2 is gone"`) ||
		!strings.Contains(logged.String(), `"panel":"2","err":"the session of two claude 2 is gone"`) {
		t.Errorf("logged %d probe WARNs, want one for panel 2 of each instance:\n%s", n, logged.String())
	}

	probe.alone = ""
	surveyed(t, t.Context(), c, projects)
	if n := strings.Count(logged.String(), `"msg":"probe: recovered","probe":"claude","ref"`); n != 2 {
		t.Errorf("logged %d recovered lines for a panel, want one for panel 2 of each instance:\n%s", n, logged.String())
	}
}

// Resolving an agent's address reads its panels in one walk too: a cut there
// is one WARN for the probe, not one per agent.
func TestAnAgentAddressCutByItsDeadlineLogsItOncePerProbe(t *testing.T) {
	logged := captureLog(t)
	c, probe, projects := twoProjects(t)
	probe.slow = true

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, _ = c.Agent(ctx, projects[0], "")
	if probe.asked != 1 {
		t.Errorf("the probe was asked %d times, want once: the cut read stops it", probe.asked)
	}
	if n := strings.Count(logged.String(), `"msg":"probe"`); n != 1 ||
		!strings.Contains(logged.String(), `"level":"WARN","msg":"probe","probe":"claude","read":0,"failed":0,"unread":2,"cut":`) {
		t.Errorf("logged %d probe lines, want one WARN for the probe:\n%s", n, logged.String())
	}
}
