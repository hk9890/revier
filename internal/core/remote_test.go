package core_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/pkg/revier"
)

// answer is what the remote revier says about a project: its checkout is
// there, and one agent in it is in the given state.
func answer(name string, status revier.Status) revier.ProjectView {
	return revier.ProjectView{
		Project:    revier.Project{Name: revier.ProjectName(name), Path: "/home/user/dev/" + name},
		Running:    true,
		PathExists: true,
		Agents:     []revier.AgentView{{Panel: "1", State: revier.AgentState{Harness: "claude", Status: status}}},
	}
}

func TestSurveyTakesARemoteProjectsAgentsFromItsHost(t *testing.T) {
	rt := hosttest.NewRuntime("kitty")
	rt.Add("session:demo", "kitty")
	remote := hosttest.NewRemote("buildbox", answer("demo", revier.StatusBlocked))
	c := &core.Core{Runtime: rt, View: rt, Remotes: map[string]revier.Remote{"buildbox": remote}}

	report := c.Survey(context.Background(), []core.Project{prepared(t, remoteProject("demo"))})
	v := report.Views[0]
	if !v.WaitsForYou() {
		t.Errorf("agents = %+v, want the host's blocked agent", v.Agents)
	}
	if !v.PathExists {
		t.Error("the checkout is on the host, which said so")
	}
	if !v.Running || v.Home.IsZero() {
		t.Errorf("running = %v, home = %v: the ssh pane here is the project's window", v.Running, v.Home)
	}
	if v.Unreachable != "" {
		t.Errorf("unreachable = %q, want none", v.Unreachable)
	}
}

// A link's own file can be refused here and its project's file there: both
// reasons are the surface's to show, and the host answering whole does not
// clear what this side found.
func TestSurveyKeepsALinksOwnReasonBesideTheHosts(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", answer("demo", revier.StatusIdle))
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), Remotes: map[string]revier.Remote{"buildbox": remote}}
	p := prepared(t, remoteProject("demo"))
	p.Invalid = errors.New(`demo.toml: git_url: "x y" contains whitespace`)

	report := c.Survey(context.Background(), []core.Project{p})
	if got := report.Views[0].Invalid; !strings.Contains(got, "whitespace") {
		t.Errorf("Invalid = %q, want this side's reason kept", got)
	}
	remote.Views[0].Invalid = "demo.toml: no target is marked home"
	report = c.Survey(context.Background(), []core.Project{p})
	if got := report.Views[0].Invalid; !strings.Contains(got, "whitespace") || !strings.Contains(got, "marked home") {
		t.Errorf("Invalid = %q, want both machines' reasons", got)
	}
}

// Running is about the window here. An agent working on the host with no
// pane onto it here is an agent in a stopped project, and Enter opens one.
func TestSurveyKeepsRunningLocalForARemoteProject(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", answer("demo", revier.StatusWorking))
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), Remotes: map[string]revier.Remote{"buildbox": remote}}

	report := c.Survey(context.Background(), []core.Project{prepared(t, remoteProject("demo"))})
	v := report.Views[0]
	if v.Running {
		t.Error("no pane here is on the project, so it is not running here")
	}
	if len(v.Agents) != 1 || v.Agents[0].State.Status != revier.StatusWorking {
		t.Errorf("agents = %+v, want the host's working agent", v.Agents)
	}
}

// A link's own file names no path, so the host's answer is where the
// surface learns the directory the project is in there.
func TestSurveyTakesALinksPathOnItsHostFromTheAnswer(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", answer("demo", revier.StatusIdle))
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), Remotes: map[string]revier.Remote{"buildbox": remote}}

	v := c.Survey(t.Context(), []core.Project{prepared(t, remoteProject("demo"))}).Views[0]
	if v.HostPath != "/home/user/dev/demo" {
		t.Errorf("host path = %q, want the host's /home/user/dev/demo", v.HostPath)
	}
}

func TestSurveyMarksTheProjectsOfAHostThatDidNotAnswer(t *testing.T) {
	remote := hosttest.NewRemote("buildbox")
	remote.Err = errors.New("buildbox: connection refused")
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), Remotes: map[string]revier.Remote{"buildbox": remote}}
	projects := []core.Project{prepared(t, remoteProject("demo")), prepared(t, project())}

	report := c.Survey(context.Background(), projects)
	v := report.Views[0]
	if !strings.Contains(v.Unreachable, "connection refused") {
		t.Errorf("unreachable = %q, want the failure", v.Unreachable)
	}
	if len(v.Agents) != 0 {
		t.Errorf("agents = %+v, want none: nothing is known", v.Agents)
	}
	if v.PathExists {
		t.Error("nothing said the checkout is there")
	}
	if local := report.Views[1]; local.Unreachable != "" {
		t.Errorf("the local project is unreachable %q; it has no host", local.Unreachable)
	}
}

// A host that answered but could not reach the project itself has said why,
// and that is this side's word too, not a healthy project with no agent.
func TestSurveyTakesAHostsOwnUnreachableWord(t *testing.T) {
	said := revier.ProjectView{Project: revier.Project{Name: "demo"}, Unreachable: "farbox: connection refused"}
	remote := hosttest.NewRemote("buildbox", said)
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), Remotes: map[string]revier.Remote{"buildbox": remote}}

	report := c.Survey(context.Background(), []core.Project{prepared(t, remoteProject("demo"))})
	if u := report.Views[0].Unreachable; !strings.Contains(u, "farbox") {
		t.Errorf("unreachable = %q, want the host's own failure", u)
	}
}

// The pane here that reaches a remote project is not the agent in it: what
// the local probes make of it is not the project's agent, whatever the host
// then says.
func TestSurveyDoesNotProbeTheLocalPaneOfARemoteProject(t *testing.T) {
	rt := hosttest.NewRuntime("kitty")
	rt.Add("session:demo", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"})
	remote := hosttest.NewRemote("buildbox")
	remote.Err = errors.New("buildbox: connection refused")
	probe := &hosttest.FakeProbe{Harness: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking}}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}, Remotes: map[string]revier.Remote{"buildbox": remote}}

	report := c.Survey(context.Background(), []core.Project{prepared(t, remoteProject("demo"))})
	v := report.Views[0]
	if !v.Running || len(v.Agents) != 0 {
		t.Errorf("running = %v, agents = %+v: want the pane counted as the window and nothing as an agent", v.Running, v.Agents)
	}
}

// A link's name here and the project's name on the host may differ: the
// host is asked by its own name, and its answer lands on the link's.
func TestSurveyAsksByTheHostsNameAndAnswersByTheLinks(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", answer("far", revier.StatusBlocked))
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), Remotes: map[string]revier.Remote{"buildbox": remote}}
	link := remoteProject("build")
	link.Remote.Project = "far"

	report := c.Survey(context.Background(), []core.Project{prepared(t, link)})
	if want := []revier.ProjectName{"far"}; len(remote.Asked) != 1 || !slices.Equal(remote.Asked[0], want) {
		t.Errorf("asked %v, want %v: the host's name", remote.Asked, want)
	}
	v := report.Views[0]
	if v.Project.Name != "build" || !v.WaitsForYou() || v.Unreachable != "" {
		t.Errorf("view = %+v, want build here with far's blocked agent", v)
	}
}

func TestSurveyAsksAHostOnceForAllItsProjects(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", answer("one", revier.StatusIdle), answer("two", revier.StatusIdle))
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), Remotes: map[string]revier.Remote{"buildbox": remote}}
	projects := []core.Project{prepared(t, remoteProject("one")), prepared(t, project()), prepared(t, remoteProject("two"))}

	c.Survey(context.Background(), projects)
	want := []revier.ProjectName{"one", "two"}
	if len(remote.Asked) != 1 || !slices.Equal(remote.Asked[0], want) {
		t.Errorf("asked %v, want one call for %v", remote.Asked, want)
	}
}

// A survey's line names the linked host it waited for and why it gave no
// answer: that host's own WARN may be another survey's, logged once. A survey
// that asked no host says nothing of one.
func TestASurveyLineNamesTheLinkedHostItWaitedFor(t *testing.T) {
	remote := hosttest.NewRemote("buildbox")
	remote.Err = errors.New("buildbox: no answer before the wait ran out")
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), Remotes: map[string]revier.Remote{"buildbox": remote}}
	fields := func(line []any) map[string]any {
		m := map[string]any{}
		for i := 0; i+1 < len(line); i += 2 {
			m[line[i].(string)] = line[i+1]
		}
		return m
	}

	line := fields(core.SurveyLine(1, core.Report{}, c.AskRemotes(t.Context(), []core.Project{prepared(t, remoteProject("demo"))}), 800*time.Millisecond))
	asked, _ := line["asked"].([]string)
	unanswered, _ := line["unanswered"].([]string)
	if !slices.Equal(asked, []string{"buildbox"}) || len(unanswered) != 1 || !strings.Contains(unanswered[0], "no answer") || line["local_ms"] != int64(800) {
		t.Errorf("line = %v, want buildbox asked, its reason, and local_ms 800", line)
	}
	if line := fields(core.SurveyLine(1, core.Report{}, c.AskRemotes(t.Context(), nil), 0)); line["asked"] != nil || line["unanswered"] != nil || line["local_ms"] != nil {
		t.Errorf("line of a survey that asked no host = %v, want no asked, unanswered or local_ms", line)
	}
}

// A survey that waited for a linked host holds its ssh round trip, so it is
// slow at the remote survey's time. One of this machine alone stays at the
// local time, and so does one whose listing of this machine was slow by
// itself: a link does not hide a slow kitty ls.
func TestASurveyThatWaitedForALinkedHostIsSlowAtTheRemoteTime(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), Remotes: map[string]revier.Remote{"buildbox": hosttest.NewRemote("buildbox")}}
	linked := c.AskRemotes(t.Context(), []core.Project{prepared(t, remoteProject("demo"))})
	if got := core.SlowSurvey(linked, 100*time.Millisecond); got != logging.SlowRemotePoll {
		t.Errorf("slow at %v after a linked host, want %v", got, logging.SlowRemotePoll)
	}
	if got := core.SlowSurvey(linked, 800*time.Millisecond); got != logging.SlowPoll {
		t.Errorf("slow at %v after a linked host and an 800 ms local listing, want %v", got, logging.SlowPoll)
	}
	if got := core.SlowSurvey(c.AskRemotes(t.Context(), nil), 0); got != logging.SlowPoll {
		t.Errorf("slow at %v with no linked host, want %v", got, logging.SlowPoll)
	}
}

// slowRemote answers only once the local probe has run: a survey that
// probed after the host answered would wait here for good.
type slowRemote struct {
	*hosttest.FakeRemote
	probed chan struct{}
}

func (r slowRemote) Survey(ctx context.Context, names []revier.ProjectName) ([]revier.ProjectView, error) {
	select {
	case <-r.probed:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return r.FakeRemote.Survey(ctx, names)
}

type signalProbe struct {
	*hosttest.FakeProbe
	once   sync.Once
	probed chan struct{}
}

func (p *signalProbe) Inspect(ctx context.Context, panel revier.Panel) (revier.AgentState, error) {
	p.once.Do(func() { close(p.probed) })
	return p.FakeProbe.Inspect(ctx, panel)
}

// The local agents are probed while the host is still answering: the round
// trip to it is the slow part of a survey, and a probe here that waited for
// it would put its whole cost before the first frame.
func TestSurveyProbesTheLocalAgentsWhileAHostAnswers(t *testing.T) {
	probed := make(chan struct{})
	rt := hosttest.NewRuntime("kitty")
	rt.Add("session:revier", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"})
	remote := slowRemote{hosttest.NewRemote("buildbox", answer("demo", revier.StatusIdle)), probed}
	probe := &signalProbe{FakeProbe: &hosttest.FakeProbe{Harness: "claude", State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking}}, probed: probed}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}, Remotes: map[string]revier.Remote{"buildbox": remote}}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	report := c.Survey(ctx, []core.Project{prepared(t, project()), prepared(t, remoteProject("demo"))})
	if u := report.Views[1].Unreachable; u != "" {
		t.Errorf("unreachable = %q: the host answered, once the local probe had run", u)
	}
	if a := report.Views[0].Agents; len(a) != 1 || a[0].State.Status != revier.StatusWorking {
		t.Errorf("agents = %+v, want the local agent probed", a)
	}
}

func TestSurveyReportsAProjectItsHostDidNotList(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", answer("other", revier.StatusIdle))
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), Remotes: map[string]revier.Remote{"buildbox": remote}}

	report := c.Survey(context.Background(), []core.Project{prepared(t, remoteProject("demo"))})
	if u := report.Views[0].Unreachable; !strings.Contains(u, "demo") || !strings.Contains(u, "buildbox") {
		t.Errorf("unreachable = %q, want the host and the project it left out", u)
	}
}

// Failed is a host that gave no answer at all, which the surface backs off
// from. A host that answered and did not list the
// project is reachable, so the next round asks it at the usual gap.
func TestFailedIsAHostThatGaveNoAnswer(t *testing.T) {
	down := hosttest.NewRemote("buildbox")
	down.Err = errors.New("buildbox: connection refused")
	up := hosttest.NewRemote("buildbox", answer("other", revier.StatusIdle))
	for _, tc := range []struct {
		name   string
		remote revier.Remote
		want   bool
	}{
		{"unreached", down, true},
		{"did not list the project", up, false},
	} {
		c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), Remotes: map[string]revier.Remote{"buildbox": tc.remote}}
		answers := c.AskRemotes(context.Background(), []core.Project{prepared(t, remoteProject("demo"))})
		if got := answers.Failed(); got != tc.want {
			t.Errorf("%s: Failed() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A host with no remote yet gets one from the factory, once, and keeps it:
// a link written while the surface runs, or a host the dialog asks about,
// needs no restart.
func TestARemoteIsMadeOnDemandAndKept(t *testing.T) {
	made := 0
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), NewRemote: func(host string) revier.Remote {
		made++
		return hosttest.NewRemote(host, answer("far", revier.StatusIdle))
	}}
	views, err := c.ProjectsOn(context.Background(), "buildbox")
	if err != nil || len(views) != 1 || views[0].Project.Name != "far" {
		t.Fatalf("ProjectsOn = %+v, %v; want the host's one project", views, err)
	}
	c.Survey(context.Background(), []core.Project{prepared(t, remoteProject("far"))})
	if made != 1 {
		t.Errorf("made %d remotes for one host, want 1", made)
	}
}

func TestSurveyReportsAHostNothingIsWiredFor(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty")}
	report := c.Survey(context.Background(), []core.Project{prepared(t, remoteProject("demo"))})
	if u := report.Views[0].Unreachable; !strings.Contains(u, "buildbox") {
		t.Errorf("unreachable = %q, want the host named", u)
	}
}

// A launch started in the project's path would fail here, where the path is
// not: a remote project's launches start where revier did.
func TestRemoteProjectLaunchesStartWhereRevierRuns(t *testing.T) {
	p := prepared(t, remoteProject("demo"))
	if dir := p.Targets[0].Runtime.Dir; dir != "" {
		t.Errorf("dir = %q, want none", dir)
	}
	local := prepared(t, project())
	if dir := local.Targets[0].Runtime.Dir; dir != local.Path {
		t.Errorf("a local project's launch starts in its path, got %q", dir)
	}
}

// The survey of this machine asks no linked host, so it costs what the hosts
// here cost. A link's view is the one of the window that reaches it, and the
// host's answer is laid over it whenever it arrives, the same listing as often
// as answers do.
func TestSurveyLocalAsksNoHostAndLayPutsItsAnswerOver(t *testing.T) {
	rt := hosttest.NewRuntime("kitty")
	rt.Add("session:demo", "kitty")
	remote := hosttest.NewRemote("buildbox", answer("demo", revier.StatusBlocked))
	c := &core.Core{Runtime: rt, View: rt, Remotes: map[string]revier.Remote{"buildbox": remote}}
	projects := []core.Project{prepared(t, remoteProject("demo"))}

	local := c.SurveyLocal(context.Background(), projects)
	if len(remote.Asked) != 0 {
		t.Fatalf("the host was asked %d times, want none", len(remote.Asked))
	}
	if v := local.Views[0]; !v.Running || len(v.Agents) != 0 || v.PathExists || v.Unreachable != "" {
		t.Errorf("local view = %+v, want the window here and nothing of the host's", v)
	}

	answers := c.AskRemotes(context.Background(), projects)
	for range 2 {
		v := c.Lay(local, answers).Views[0]
		if !v.WaitsForYou() || len(v.Agents) != 1 || !v.PathExists || !v.Running {
			t.Errorf("laid view = %+v, want the host's one agent and checkout over the window here", v)
		}
	}
	if v := local.Views[0]; len(v.Agents) != 0 || v.PathExists {
		t.Errorf("local view after the lay = %+v, want it as it was listed", v)
	}
}

// An answer is for the link as its file named it when the host was asked: a
// local project has none, and a link pointed at another project since has
// none until that one is asked for.
func TestAnAnswerIsForTheLinkThatWasAsked(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", answer("demo", revier.StatusIdle))
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), Remotes: map[string]revier.Remote{"buildbox": remote}}
	link := prepared(t, remoteProject("demo"))
	answers := c.AskRemotes(context.Background(), []core.Project{link, prepared(t, project())})

	if !answers.Has(link.Project) {
		t.Error("the link has no answer, want its host's")
	}
	if answers.Has(project()) {
		t.Error("a local project has an answer, want none")
	}
	moved := remoteProject("demo")
	moved.Remote.Project = "other"
	if answers.Has(moved) {
		t.Error("a link pointed at another project has the old one's answer")
	}
	local := c.SurveyLocal(context.Background(), []core.Project{prepared(t, moved)})
	if v := c.Lay(local, answers).Views[0]; v.PathExists || len(v.Agents) != 0 {
		t.Errorf("view = %+v, want nothing laid over a link the answer is not for", v)
	}
}

// One host answers by itself: its answer takes the place of what it said
// last, and what another host said stands.
func TestAnAnswerOfOneHostLeavesTheOthersStanding(t *testing.T) {
	near, far := remoteProject("near"), remoteProject("far")
	far.Remote.Host = "farbox"
	nearbox := hosttest.NewRemote("buildbox", answer("near", revier.StatusIdle))
	c := &core.Core{Runtime: hosttest.NewRuntime("kitty"), Remotes: map[string]revier.Remote{
		"buildbox": nearbox, "farbox": hosttest.NewRemote("farbox", answer("far", revier.StatusIdle)),
	}}
	projects := []core.Project{prepared(t, near), prepared(t, far)}
	all := c.AskRemotes(context.Background(), projects)

	nearbox.Err = errors.New("buildbox: connection refused")
	all = all.With([]string{"buildbox"}, c.AskRemotes(context.Background(), projects[:1]))

	local := c.SurveyLocal(context.Background(), projects)
	views := c.Lay(local, all).Views
	if !strings.Contains(views[0].Unreachable, "connection refused") {
		t.Errorf("near = %+v, want what buildbox said last", views[0])
	}
	if views[1].Unreachable != "" || len(views[1].Agents) != 1 {
		t.Errorf("far = %+v, want what farbox said standing", views[1])
	}
}

// A program on a link's host, such as terraform waiting for its yes, is the
// host's word as its agents are: the survey and a lay show it on the link,
// without the host's ref, which names an instance there. The listing the lay
// went over keeps none.
func TestALinkShowsTheProgramsItsHostReports(t *testing.T) {
	apply := revier.ProgramStatus{ID: "apply", State: "blocked", App: "terraform", Msg: "apply?"}
	host := answer("demo", revier.StatusIdle)
	host.Programs = []revier.ProgramView{{Panel: "2", Ref: revier.TargetRef{Host: "kitty", ID: "7"}, Status: apply}}
	rt := hosttest.NewRuntime("kitty")
	rt.Add("session:demo", "kitty")
	c := &core.Core{Runtime: rt, View: rt, Remotes: map[string]revier.Remote{"buildbox": hosttest.NewRemote("buildbox", host)}}
	projects := []core.Project{prepared(t, remoteProject("demo"))}
	want := []revier.ProgramView{{Panel: "2", Status: apply}}

	if got := c.Survey(t.Context(), projects).Views[0].Programs; !slices.Equal(got, want) {
		t.Errorf("surveyed programs = %+v, want %+v", got, want)
	}
	local := c.SurveyLocal(t.Context(), projects)
	if got := c.Lay(local, c.AskRemotes(t.Context(), projects)).Views[0].Programs; !slices.Equal(got, want) {
		t.Errorf("laid programs = %+v, want %+v", got, want)
	}
	if got := local.Views[0].Programs; len(got) != 0 {
		t.Errorf("local programs after the lay = %+v, want none", got)
	}
}
