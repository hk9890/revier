package core_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/pkg/revier"
)

// A machine serves a project's agent to a terminal elsewhere: no runtime here
// holds the process, and the served processes list it under the workspace's
// name. The survey probes it beside whatever the runtime holds, and on a
// machine with no runtime at all.
func TestASurveyReportsTheAgentsServedToAnotherMachine(t *testing.T) {
	served := hosttest.New("proc")
	ref := served.Add("session:revier", "", revier.Panel{ID: "box.4242", Kind: revier.PanelTool, Title: "agent", PID: 7})
	probe := &hosttest.FakeProbe{Harness: "claude", Marker: "agent", State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking}}
	p := prepared(t, project())

	for name, rt := range map[string]revier.Runtime{"beside a runtime": hosttest.NewRuntime("rt"), "with no runtime": nil} {
		c := &core.Core{Runtime: rt, Served: served, Probes: []revier.AgentProbe{probe}}
		agents := agentsOf(t, c, p)
		if len(agents) != 1 || agents[0].Panel != "box.4242" || agents[0].Ref != ref || agents[0].Target != "home" || agents[0].State.Status != revier.StatusWorking {
			t.Errorf("%s: agents = %+v, want box.4242 of home running in %v", name, agents, ref)
		}
		a, err := c.Agent(context.Background(), p, "home:box.4242")
		if err != nil || a.Ref != ref {
			t.Errorf("%s: Agent = %+v, %v; want the served one", name, a, err)
		}
	}
}

// Beside a named agent served to another machine, the project's address names
// the served default agent, as it does beside a named agent's tab here.
func TestTheProjectNamesTheServedDefaultAgentBesideANamedOne(t *testing.T) {
	named := agentPanel("box.4242", "idle")
	named.Vars = map[string]string{revier.PanelAgentVar: "dtop"}
	served := hosttest.New("proc")
	served.Add("session:revier", "", named, agentPanel("box.4300", "busy"))
	c := &core.Core{Served: served, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "agent"}}}

	a, err := c.Agent(context.Background(), prepared(t, project()), "")
	if err != nil || a.Panel.ID != "box.4300" {
		t.Fatalf("Agent = %+v, %v; want box.4300, the default agent", a, err)
	}
}

// The activity line is the panel's title here: it crosses the ssh, and the
// process on the host has none.
func TestALinksAgentTakesItsActivityFromThePanelHere(t *testing.T) {
	c, _, _, _ := linked(t, hostAgent("box.4242", revier.StatusWorking))
	c.Probes = []revier.AgentProbe{activityProbe{}}
	if a := agentsOf(t, c, linkProject(t))[0]; a.State.Activity != "fixing the build" || a.State.Status != revier.StatusWorking {
		t.Errorf("state = %+v, want the panel's title and the host's status", a.State)
	}
}

// activityProbe reads the activity from a title and nothing from a panel, as
// the Claude probe does for a panel whose process is not on this machine.
// hosttest.TitleProbe does not fit: it is not a revier.Titled, the capability
// the core asks a link's agent for its activity through, so the title would
// never be read. Its Inspect takes the activity from a title too, but the core
// inspects a link's panel only in a terminal attached by hand, which this
// workspace is not.
type activityProbe struct{}

func (activityProbe) Name() string            { return "claude" }
func (activityProbe) Match(revier.Panel) bool { return false }
func (activityProbe) Inspect(context.Context, revier.Panel) (revier.AgentState, error) {
	return revier.AgentState{}, errors.New("no claude here")
}
func (activityProbe) Activity(title string) string { return title }

// composerProbe is activityProbe whose harness draws an input.
type composerProbe struct{ activityProbe }

func (composerProbe) HoldsDraft(screen string) bool { return screen == "❯ ok can" }
func (composerProbe) Shows(screen, _ string) (revier.TextShown, string) {
	return revier.TextUnseen, screen
}

// The panel of a link's agent runs an ssh, which no probe claims, so its
// composer is read by the probe of the harness the host reports.
func TestAPromptForALinksAgentIsRefusedOverADraft(t *testing.T) {
	c, rt, _, _ := linked(t, hostAgent("box.4242", revier.StatusIdle))
	c.Probes = []revier.AgentProbe{composerProbe{}}
	rt.Screens = map[revier.PanelID]string{"9": "❯ ok can"}
	a, err := c.Agent(t.Context(), linkProject(t), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Prompt(t.Context(), a, "run the tests", time.Millisecond); !errors.Is(err, core.ErrComposerBusy) || len(rt.Sent) != 0 {
		t.Errorf("err = %v, sent %+v; want ErrComposerBusy and nothing sent", err, rt.Sent)
	}
}

// A prompt for a link's agent is typed into the panel here. Whether it may be
// is judged from the state the host reports, and the turn it starts is seen
// by asking the host again.
func TestAPromptForALinksAgentIsTypedIntoThePanelHere(t *testing.T) {
	c, rt, remote, pane := linked(t, hostAgent("box.4242", revier.StatusIdle))
	p := linkProject(t)
	a, err := c.Agent(context.Background(), p, "")
	if err != nil || a.Ref != pane || a.Panel.ID != "9" {
		t.Fatalf("Agent = %+v, %v; want panel 9 of %v", a, err, pane)
	}
	rt.OnSend = func(revier.PanelID, string) {
		remote.Views[0].Agents = []revier.AgentView{hostAgent("box.4242", revier.StatusWorking)}
	}
	state, err := c.Prompt(context.Background(), a, "run the tests", time.Millisecond)
	if err != nil || state.Status != revier.StatusWorking {
		t.Fatalf("Prompt = %+v, %v; want the turn seen running", state, err)
	}
	if len(rt.Sent) != 2 || rt.Sent[0].Panel != "9" || rt.Sent[0].Text != "run the tests" || rt.Sent[1].Text != "\r" {
		t.Errorf("sent = %+v, want the text and an Enter into panel 9", rt.Sent)
	}

	remote.Views[0].Agents = []revier.AgentView{hostAgent("box.4242", revier.StatusBlocked)}
	waiting, err := c.Agent(context.Background(), p, "home:9")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Prompt(context.Background(), waiting, "again", time.Millisecond); !errors.Is(err, core.ErrBlocked) {
		t.Errorf("err = %v, want ErrBlocked from the host's state", err)
	}
}

// A wait on a link's agent that its host lists no more ends with
// ErrAgentGone and says why: the host no longer lists it.
func TestAWaitOnALinksAgentItsHostListsNoMoreSaysWhy(t *testing.T) {
	c, _, remote, _ := linked(t, hostAgent("box.4242", revier.StatusWorking))
	a, err := c.Agent(t.Context(), linkProject(t), "")
	if err != nil {
		t.Fatal(err)
	}
	remote.Views[0].Agents = nil
	_, err = c.Wait(t.Context(), a, []revier.Status{revier.StatusIdle}, time.Millisecond)
	if want := "the agent is gone: buildbox lists it no more"; !errors.Is(err, core.ErrAgentGone) || err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

// An agent nothing here shows cannot be driven from here, and is told from a
// link with no agent at all, and from a panel here the host lists no agent in.
func TestAnAgentShownNowhereHereIsNotFound(t *testing.T) {
	c, _, _, _ := linked(t, hostAgent("laptop.77", revier.StatusIdle))
	if _, err := c.Agent(context.Background(), linkProject(t), ""); !errors.Is(err, core.ErrAgentElsewhere) {
		t.Errorf("err = %v, want ErrAgentElsewhere", err)
	}
	if _, err := c.Agent(context.Background(), linkProject(t), "home:10"); !errors.Is(err, core.ErrNotAgent) {
		t.Errorf("err = %v, want ErrNotAgent for the shell panel", err)
	}
	c, _, _, _ = linked(t)
	if _, err := c.Agent(context.Background(), linkProject(t), ""); !errors.Is(err, core.ErrNoAgent) {
		t.Errorf("err = %v, want ErrNoAgent", err)
	}
}

// A link's agent is addressed by the target whose instance shows it, as a
// local one is: the home for the agent in the link's workspace, and a local
// window of the link holds none of the host's agents.
func TestALinksAgentIsAddressedByItsTarget(t *testing.T) {
	c, rt, _, pane := linked(t, hostAgent("box.4242", revier.StatusIdle))
	rt.Add("far-logs", "", revier.Panel{ID: "20", Kind: revier.PanelShell, PID: 5000})
	p := linkProject(t)
	a, err := c.Agent(context.Background(), p, "home")
	if err != nil || a.Ref != pane || a.Panel.ID != "9" {
		t.Errorf("Agent(far:home) = %+v, %v; want panel 9 of %v", a, err, pane)
	}
	if _, err := c.Agent(context.Background(), p, "logs"); !errors.Is(err, core.ErrNoAgent) {
		t.Errorf("Agent(far:logs) err = %v, want ErrNoAgent", err)
	}
}

// sshPanel is a panel that runs ssh to the link's host, with the marks given.
func sshPanel(id string, pid int, vars map[string]string) revier.Panel {
	return revier.Panel{ID: revier.PanelID(id), Kind: revier.PanelTool, PID: pid, Command: []string{"ssh", "-t", "buildbox"}, Vars: vars}
}

// A link's agent is addressed by its tab as a local one is: the name of the
// tab is the agent in that tab's panels alone, while the workspace around it
// also holds the agent of an agent tab and names two.
func TestALinksAgentIsAddressedByItsTab(t *testing.T) {
	tab := map[string]string{core.PanelTargetVar: "agent"}
	remote := hosttest.NewRemote("buildbox", revier.ProjectView{Project: revier.Project{Name: "far-there"}, PathExists: true,
		Agents: []revier.AgentView{hostAgent("box.4242", revier.StatusIdle), hostAgent("box.4300", revier.StatusWorking)}})
	rt := hosttest.NewRuntime("rt")
	pane := rt.Add("far", "", sshPanel("9", 4242, tab), sshPanel("10", 4250, tab), sshPanel("11", 4300, nil), sshPanel("12", 4310, nil))
	c := &core.Core{Runtime: rt, View: rt, Machine: "box", Remotes: map[string]revier.Remote{"buildbox": remote}}
	p := linkProject(t)

	a, err := c.Agent(context.Background(), p, "agent")
	if err != nil || a.Ref != pane || a.Panel.ID != "9" {
		t.Errorf("Agent(far:agent) = %+v, %v; want panel 9 of %v", a, err, pane)
	}
	for _, addr := range []string{"home", ""} {
		if _, err := c.Agent(context.Background(), p, addr); !errors.Is(err, core.ErrAmbiguous) {
			t.Errorf("Agent(%q) err = %v, want ErrAmbiguous", addr, err)
		}
	}

	// The survey addresses each through the target that lists it: the tab
	// for its own panel, the workspace for the agent tab's.
	targets := map[revier.PanelID]revier.TargetName{}
	for _, v := range agentsOf(t, c, p) {
		targets[v.Panel] = v.Target
	}
	if targets["9"] != "agent" || targets["11"] != "home" {
		t.Errorf("targets = %v, want 9 in agent and 11 in home", targets)
	}
	for addr, panel := range map[string]revier.PanelID{"agent:9": "9", "home:11": "11"} {
		if a, err := c.Agent(context.Background(), p, addr); err != nil || a.Panel.ID != panel {
			t.Errorf("Agent(far:%s) = %+v, %v; want panel %s", addr, a, err, panel)
		}
	}
	// The tab's panel has that one address: the workspace names it no second
	// time.
	if _, err := c.Agent(t.Context(), p, "home:9"); err == nil || !strings.Contains(err.Error(), "its address is far:agent:9") {
		t.Errorf("Agent(far:home:9) err = %v, want the tab's address given", err)
	}
}

// A link's agent whose tab moved to a window no target of the link holds is
// shown, and has no address: the refusal names its panel and suggests no
// address that would itself be refused.
func TestALinksAgentInNoTargetHasNoAddress(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", revier.ProjectView{Project: revier.Project{Name: "far-there"}, PathExists: true,
		Agents: []revier.AgentView{hostAgent("box.4242", revier.StatusIdle), hostAgent("box.4300", revier.StatusIdle)}})
	rt := hosttest.NewRuntime("rt")
	rt.Add("far", "", sshPanel("9", 4242, nil))
	rt.Add("moved away", "", sshPanel("11", 4300, nil))
	c := &core.Core{Runtime: rt, View: rt, Machine: "box", Remotes: map[string]revier.Remote{"buildbox": remote}}
	p := linkProject(t)

	targets := map[revier.PanelID]revier.TargetName{}
	for _, v := range agentsOf(t, c, p) {
		targets[v.Panel] = v.Target
	}
	if len(targets) != 2 || targets["9"] != "home" || targets["11"] != "" {
		t.Errorf("targets = %v, want 9 in home and 11 shown in none", targets)
	}
	_, err := c.Agent(context.Background(), p, "")
	if !errors.Is(err, core.ErrAmbiguous) || !strings.Contains(err.Error(), "use one of far:home:9; no target of far holds panel 11") || strings.Contains(err.Error(), "far::") {
		t.Errorf("err = %v, want far:home:9 suggested and panel 11 named without an address", err)
	}
}

// Beside a link's named agents, the link's address names its default agent,
// as a local project's does: the one panel here that
// carries no named agent's mark.
func TestALinksAddressNamesItsDefaultAgent(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", revier.ProjectView{Project: revier.Project{Name: "far-there"}, PathExists: true,
		Agents: []revier.AgentView{hostAgent("box.4242", revier.StatusIdle), hostAgent("box.4300", revier.StatusWorking)}})
	rt := hosttest.NewRuntime("rt")
	rt.Add("far", "", sshPanel("9", 4242, map[string]string{revier.PanelAgentVar: "dtop"}), sshPanel("11", 4300, nil))
	c := &core.Core{Runtime: rt, View: rt, Machine: "box", Remotes: map[string]revier.Remote{"buildbox": remote}}

	a, err := c.Agent(context.Background(), linkProject(t), "")
	if err != nil || a.Panel.ID != "11" {
		t.Errorf("Agent(far) = %+v, %v; want panel 11, the default agent", a, err)
	}
}

// The panels of a link are in the tab its home lists, declared by kind alone.
// The workspace opens as that tab, and each panel runs the ssh that reaches
// the host: without it the two would be shells of this machine.
func TestALinksWorkspaceOpensWithTheSSHOfEachPanel(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Remotes: map[string]revier.Remote{"buildbox": hosttest.NewRemote("buildbox")}}
	p := linkProject(t)

	res, err := press(context.Background(), c, p, "home")
	if err != nil || !res.Launched {
		t.Fatalf("press = %+v, %v; want the workspace launched", res, err)
	}
	if len(rt.Opened) != 1 || len(rt.Tabs) != 0 {
		t.Fatalf("opened = %+v, tabs = %+v; want the one tab as the instance itself", rt.Opened, rt.Tabs)
	}
	samePanels(t, "launch", rt.Opened[0].Panels, []revier.PanelSpec{
		{Kind: revier.PanelAgent, Command: sshArgv(revier.PanelAgent)},
		{Kind: revier.PanelShell, Command: sshArgv(revier.PanelShell)},
	})
	if got := p.Targets[2].Runtime.Panels; len(got[0].Command) != 0 || len(got[1].Command) != 0 {
		t.Errorf("the project's panels = %+v, want them left as declared", got)
	}
}

// A link whose host has no remote cannot build the ssh, and opens nothing: a
// workspace of two local shells would look like the link and reach no host.
func TestALinkWithNoRemoteForItsHostOpensNothing(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt}
	if _, err := press(context.Background(), c, linkProject(t), "home"); err == nil || !strings.Contains(err.Error(), "buildbox") {
		t.Errorf("err = %v, want the host with no remote named", err)
	}
	if len(rt.Opened) != 0 {
		t.Errorf("opened = %+v, want nothing", rt.Opened)
	}
}

// A restore of a link's workspace resumes on the host: the conversation and
// its directory go to the ssh of the agent panel as arguments, and an agent
// past the declared one opens as an agent tab built from the same ssh. The dry
// run says the same of both.
func TestARestoreOfALinkResumesThroughTheSSHOfItsAgentPanel(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Remotes: map[string]revier.Remote{"buildbox": hosttest.NewRemote("buildbox")}}
	p := linkProject(t)
	resumes := []core.Resume{
		{Session: "abc-123", Dir: "/srv/far/wt", Harness: "claude"},
		{Session: "def-456", Harness: "claude"},
	}
	want := []core.AgentOutcome{core.AgentResumed, core.AgentResumed}
	if got := c.Resumes(p, "home", resumes); !slices.Equal(got, want) {
		t.Errorf("Resumes = %v, want %v", got, want)
	}

	res, err := pressResuming(context.Background(), c, p, "home", resumes)
	if err != nil || res.AgentErr != nil || !slices.Equal(res.Agents, want) {
		t.Fatalf("press = %+v, %v; want both agents resumed", res, err)
	}
	if len(rt.Opened) != 1 || len(rt.Tabs) != 1 {
		t.Fatalf("opened = %+v, tabs = %+v; want the workspace and one agent tab", rt.Opened, rt.Tabs)
	}
	samePanels(t, "launch", rt.Opened[0].Panels, []revier.PanelSpec{
		{Kind: revier.PanelAgent, Command: sshArgv(revier.PanelAgent, "--resume", "abc-123", "--dir", "/srv/far/wt")},
		{Kind: revier.PanelShell, Command: sshArgv(revier.PanelShell)},
	})
	samePanels(t, "agent tab", rt.Tabs[0].Real.Panels, []revier.PanelSpec{
		{Kind: revier.PanelAgent, Command: sshArgv(revier.PanelAgent, "--resume", "def-456")},
		{Kind: revier.PanelShell, Command: sshArgv(revier.PanelShell)},
	})
}

// A tab of a link that its key opens in a workspace that is there gets the
// ssh too: it is read from the target, not from the tabs the home lists.
func TestAKeyOpenedTabOfALinkRunsTheSSHOfEachPanel(t *testing.T) {
	c, rt, _, pane := linked(t)
	res, err := press(context.Background(), c, linkProject(t), "agent")
	if err != nil || !res.Launched || res.Tab != "agent" {
		t.Fatalf("press = %+v, %v; want the tab agent opened", res, err)
	}
	if len(rt.Tabs) != 1 || rt.Tabs[0].Ref != pane {
		t.Fatalf("tabs = %+v, want one in %v", rt.Tabs, pane)
	}
	samePanels(t, "tab", rt.Tabs[0].Real.Panels, []revier.PanelSpec{
		{Kind: revier.PanelAgent, Command: sshArgv(revier.PanelAgent)},
		{Kind: revier.PanelShell, Command: sshArgv(revier.PanelShell)},
	})
}

// A host with a terminal of its own reports the agents in it too, in a runtime
// that may be named as the one here. Only an agent a panel here shows is
// here: the host's own is reached from nowhere here, and a shutdown leaves it
// alone rather than closing a panel of the runtime here by the host's ids.
func TestTheHostsOwnAgentIsNotTakenForOneHere(t *testing.T) {
	theirs := revier.AgentView{Panel: "3", Ref: revier.TargetRef{Host: "kitty", ID: "unix:@kitty-999/1"}, State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle}}
	remote := hosttest.NewRemote("buildbox", revier.ProjectView{Project: revier.Project{Name: "far-there"}, PathExists: true, Agents: []revier.AgentView{theirs}})
	rt := hosttest.NewRuntime("kitty")
	rt.Add("far", "", revier.Panel{ID: "3", Kind: revier.PanelTool, PID: 4242})
	c := &core.Core{Runtime: rt, View: rt, Machine: "box", Remotes: map[string]revier.Remote{"buildbox": remote}}
	p := linkProject(t)

	agents := agentsOf(t, c, p)
	if len(agents) != 1 || agents[0].Panel != "3" || !agents[0].Ref.IsZero() {
		t.Fatalf("agents = %+v, want the host's under its own name and no ref here", agents)
	}
	if _, err := c.ActivateAgentWaiting(context.Background(), p, agents[0]); !errors.Is(err, core.ErrAgentElsewhere) {
		t.Errorf("ActivateAgentWaiting err = %v, want ErrAgentElsewhere", err)
	}
	if _, err := c.Agent(context.Background(), p, ""); !errors.Is(err, core.ErrAgentElsewhere) {
		t.Errorf("Agent err = %v, want ErrAgentElsewhere", err)
	}
	report := c.Survey(context.Background(), []core.Project{p})
	if plan := c.ShutdownPlan(report, "", core.ShutdownAgents); len(plan) != 0 {
		t.Errorf("plan = %+v, want nothing closed here for the host's own agent", plan)
	}
}

// Closing the panel that shows a link's agent ends the ssh and the agent with
// it, so a shutdown of the agents closes that panel, names a busy one, and
// leaves an agent no panel here shows to its host.
func TestAShutdownClosesThePanelsThatShowALinksAgents(t *testing.T) {
	c, _, _, pane := linked(t, hostAgent("box.4242", revier.StatusWorking), hostAgent("laptop.77", revier.StatusIdle))
	projects := []core.Project{linkProject(t)}
	report := c.Survey(context.Background(), projects)
	plan := c.ShutdownPlan(report, "", core.ShutdownAgents)
	if len(plan) != 1 || plan[0].Ref != pane || plan[0].Panel != "9" || !plan[0].Busy() {
		t.Errorf("plan = %+v, want panel 9 of %v alone, busy", plan, pane)
	}
}

// A save records a link's agents as its host names them, each under the panel
// here that shows it and in the panels' order, so a restore resumes them on
// the host.
func TestASaveRecordsALinksConversationsFromItsHost(t *testing.T) {
	c, _, remote, _ := linked(t, hostAgent("box.4250", revier.StatusIdle), hostAgent("box.4242", revier.StatusIdle))
	second, first := hostAgent("box.4250", revier.StatusIdle), hostAgent("box.4242", revier.StatusIdle)
	first.Conversation = &revier.Conversation{ID: "abc-123", Dir: "/srv/far/wt"}
	remote.Named = []revier.ProjectView{{Project: revier.Project{Name: "far-there"}, Agents: []revier.AgentView{second, first}}}

	report := c.Survey(context.Background(), []core.Project{linkProject(t)})
	s, gaps := c.Session(context.Background(), report)
	if len(s.Projects) != 1 || len(s.Projects[0].Targets) == 0 {
		t.Fatalf("session = %+v, want the link's home", s)
	}
	agents := s.Projects[0].Targets[0].Agents
	if len(agents) != 2 || agents[0].Session != "abc-123" || agents[0].Dir != "/srv/far/wt" || agents[0].Harness != "claude" || agents[1].Session != "" {
		t.Errorf("agents = %+v, want abc-123 in /srv/far/wt first, then one with no conversation", agents)
	}
	if gaps.Unnamed != 1 || len(gaps.Failed) != 0 {
		t.Errorf("gaps = %+v, want one agent unnamed", gaps)
	}

	remote.Err = errors.New("buildbox: connection refused")
	if _, gaps := c.Session(context.Background(), report); len(gaps.Failed) != 1 {
		t.Errorf("gaps = %+v, want the host's failure said", gaps)
	}
}

// A host that answers a save and does not list a link, for a project file
// gone there, gives that link no conversations. The save says so, as it does
// for a host that does not answer, and records the link's agents by nothing.
func TestASaveSaysALinkItsHostDidNotList(t *testing.T) {
	c, _, remote, _ := linked(t, hostAgent("box.4242", revier.StatusIdle))
	report := c.Survey(context.Background(), []core.Project{linkProject(t)})
	remote.Named = nil

	s, gaps := c.Session(context.Background(), report)
	if len(gaps.Failed) != 1 || !strings.Contains(gaps.Failed[0].Error(), `did not list project "far-there"`) {
		t.Errorf("Failed = %v, want the link the host did not list said", gaps.Failed)
	}
	if len(s.Projects) != 1 || len(s.Projects[0].Targets) == 0 || len(s.Projects[0].Targets[0].Agents) != 0 {
		t.Errorf("session = %+v, want the link's home with no agent", s)
	}
}

// The answer a host gives a save: the conversation of each agent it surveyed.
func TestNameConversationsFillsInWhatEachAgentHolds(t *testing.T) {
	served := hosttest.New("proc")
	served.Add("session:revier", "", revier.Panel{ID: "box.4242", Kind: revier.PanelTool, Title: "claude", Vars: map[string]string{"session": "abc-123", "dir": "/srv/wt"}})
	c := &core.Core{Served: served, Probes: []revier.AgentProbe{resumable()}}
	report := c.Survey(context.Background(), []core.Project{prepared(t, project())})
	c.NameConversations(context.Background(), report)
	got := report.Views[0].Agents[0].Conversation
	if got == nil || got.ID != "abc-123" || got.Dir != "/srv/wt" {
		t.Errorf("conversation = %+v, want abc-123 in /srv/wt", got)
	}
}

// The survey already read each agent's conversation: naming them asks the
// probe nothing, so a poll does not pay the probe's process twice. The
// directory is the one the probe gave, also where the view left it out for
// being the project's own.
func TestNameConversationsTakesWhatTheSurveyRead(t *testing.T) {
	proj := project()
	served := hosttest.New("proc")
	served.Add("session:revier", "", agent("box.1", "abc-123", proj.Path), agent("box.2", "def-456", "/srv/wt"))
	probe := resumable()
	c := &core.Core{Served: served, Probes: []revier.AgentProbe{probe}}
	report := c.Survey(t.Context(), []core.Project{prepared(t, proj)})
	c.NameConversations(t.Context(), report)
	got := conversationsByPanel(report)
	if c := got["box.1"]; c == nil || c.ID != "abc-123" || c.Dir != proj.Path {
		t.Errorf("box.1 conversation = %+v, want abc-123 in %s", c, proj.Path)
	}
	if c := got["box.2"]; c == nil || c.ID != "def-456" || c.Dir != "/srv/wt" {
		t.Errorf("box.2 conversation = %+v, want def-456 in /srv/wt", c)
	}
	if probe.Calls != 0 {
		t.Errorf("Sessions asked %d times, want never", probe.Calls)
	}
}

// An agent the survey read no conversation or no directory for is asked
// about, alone: the read may have failed, an agent not yet prompted still
// says where it works, and a probe that names no directory in its read may
// name one when asked.
func TestNameConversationsAsksTheProbeForWhatTheSurveyCouldNotName(t *testing.T) {
	proj := project()
	served := hosttest.New("proc")
	served.Add("session:revier", "", agent("box.1", "abc-123", proj.Path), agent("box.2", "", "/srv/wt"), agent("box.3", "ghi-789", ""))
	probe := resumable()
	c := &core.Core{Served: served, Probes: []revier.AgentProbe{probe}}
	report := c.Survey(t.Context(), []core.Project{prepared(t, proj)})
	c.NameConversations(t.Context(), report)
	if want := []revier.PanelID{"box.2", "box.3"}; !slices.Equal(probe.Asked, want) {
		t.Errorf("Sessions asked about %v, want %v", probe.Asked, want)
	}
	got := conversationsByPanel(report)
	if c := got["box.1"]; c == nil || c.ID != "abc-123" || c.Dir != proj.Path {
		t.Errorf("box.1 conversation = %+v, want abc-123 in %s, as the survey read it", c, proj.Path)
	}
	if c := got["box.2"]; c == nil || c.ID != "" || c.Dir != "/srv/wt" {
		t.Errorf("box.2 conversation = %+v, want none yet, in /srv/wt", c)
	}
}

// A project reached through a link: the view leaves out the agent's
// directory, the link's target, as the project's own, and the conversation
// keeps the directory the probe gave, not the link.
func TestNameConversationsKeepsTheDirectoryTheProbeGaveForALinkedProject(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "proj")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	proj := project()
	proj.Path = link
	served := hosttest.New("proc")
	served.Add("session:revier", "", agent("box.1", "abc-123", real))
	c := &core.Core{Served: served, Probes: []revier.AgentProbe{resumable()}}
	report := c.Survey(t.Context(), []core.Project{prepared(t, proj)})
	if dir := report.Views[0].Agents[0].State.Dir; dir != "" {
		t.Fatalf("view's directory = %q, want it left out as the project's own", dir)
	}
	c.NameConversations(t.Context(), report)
	if got := report.Views[0].Agents[0].Conversation; got == nil || got.ID != "abc-123" || got.Dir != real {
		t.Errorf("conversation = %+v, want abc-123 in %s", got, real)
	}
}

func conversationsByPanel(r core.Report) map[revier.PanelID]*revier.Conversation {
	out := map[revier.PanelID]*revier.Conversation{}
	for _, v := range r.Views {
		for _, a := range v.Agents {
			out[a.Panel] = a.Conversation
		}
	}
	return out
}

// An agent this machine serves to a terminal elsewhere ends with that
// terminal: a shutdown here plans nothing for it, and no busy check names it.
func TestAShutdownLeavesAServedAgentToItsTerminal(t *testing.T) {
	served := hosttest.New("proc")
	served.Add("session:revier", "", revier.Panel{ID: "box.4242", Kind: revier.PanelTool, Title: "agent", PID: 7})
	probe := &hosttest.FakeProbe{Harness: "claude", Marker: "agent", State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking}}
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Served: served, Probes: []revier.AgentProbe{probe}}
	report := c.Survey(context.Background(), []core.Project{prepared(t, project())})
	if len(report.Views[0].Agents) != 1 {
		t.Fatalf("agents = %+v, want the served one surveyed", report.Views[0].Agents)
	}
	if plan := c.ShutdownPlan(report, "", core.ShutdownAgents); len(plan) != 0 {
		t.Errorf("plan = %+v, want nothing to close here", plan)
	}
}

// Two links to one project on one host are handed one answer, and each
// names the host's agents by its own panels: the second must not undo the
// first, and neither reads the other's agents as elsewhere.
func TestTwoLinksToOneProjectEachKeepTheirAgents(t *testing.T) {
	c, _, _, pane := linked(t, hostAgent("box.4242", revier.StatusIdle))
	alt := linkProject(t)
	alt.Name = "far-alt"
	report := c.Survey(context.Background(), []core.Project{linkProject(t), alt})
	for _, v := range report.Views {
		if len(v.Agents) != 1 || v.Agents[0].Ref != pane || v.Agents[0].Panel != "9" {
			t.Errorf("%s: agents = %+v, want the one in panel 9 of %v", v.Project.Name, v.Agents, pane)
		}
	}
}

// A target its file refused is not served: the realization it keeps is as
// written, not as rendered, so nothing may run from it,
// and the reason is what the panel on the other machine prints. The shell of
// a home whose listed tab is refused is refused with it, and is not a plain
// shell in the place of the one the tab declares.
func TestServeSkipsARefusedTarget(t *testing.T) {
	p := prepared(t, revier.Project{Name: "demo", Path: "/srv/demo", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Match: revier.Match{Title: "^session:demo$"}, Tabs: []revier.TargetName{"agent"}}},
		{Name: "agent", Runtime: &revier.Realization{
			Inside: "home",
			Panels: []revier.PanelSpec{
				{Kind: revier.PanelAgent, Command: []string{"claude", "--add-dir", "{{.Vars.extra}}"}},
				{Kind: revier.PanelShell},
			}}},
	}})
	if p.TargetErr(0) != nil || p.TargetErr(1) == nil {
		t.Fatalf("refused = %v, %v; want the tab alone refused, for the key it renders", p.TargetErr(0), p.TargetErr(1))
	}
	c := &core.Core{}
	if _, err := c.ServeAgent(p, core.Resume{}); err == nil || !strings.Contains(err.Error(), "extra") {
		t.Errorf("ServeAgent = %v, want the refusal, naming the key that is missing", err)
	}
	if _, err := c.ServeShell(p, ""); err == nil || !strings.Contains(err.Error(), "extra") {
		t.Errorf("ServeShell = %v, want the refusal", err)
	}
}

// A conversation reaches `revier agent exec` by its id alone, so the harness
// is the panel's, as an agent tab takes it: a conversation is not resumed
// into a panel that runs another harness, which would start
// `opencode --resume <claude id>`.
func TestServeResumesOnlyIntoThePanelsOwnHarness(t *testing.T) {
	p := prepared(t, revier.Project{Name: "demo", Path: "/srv/demo", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Match: revier.Match{Title: "^session:demo$"}, Tabs: []revier.TargetName{"agent"}}},
		{Name: "agent", Runtime: &revier.Realization{
			Inside: "home",
			Panels: []revier.PanelSpec{{Kind: revier.PanelAgent, Title: "opencode", Command: []string{"opencode"}}}}},
	}})
	c := &core.Core{Probes: []revier.AgentProbe{resumable(), &hosttest.FakeProbe{Harness: "opencode", Marker: "opencode"}}}
	s, err := c.ServeAgent(p, core.Resume{Session: "abc-123"})
	if err != nil || s.Outcome != core.AgentUnresumable || !slices.Equal(s.Argv, []string{"opencode"}) {
		t.Errorf("ServeAgent = %+v, %v; want the agent started empty, its command as declared", s, err)
	}
}

// What `revier agent exec` becomes is the project's agent panel as a restore
// would start it, named for the workspace it belongs to and served as an
// agent's panel; `revier shell exec` the declared shell, served as a shell's.
func TestServeStartsTheDeclaredPanels(t *testing.T) {
	dir := t.TempDir()
	p := prepared(t, revier.Project{Name: "demo", Path: dir, Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Dir: dir, Match: revier.Match{Title: "^session:demo$"}, Tabs: []revier.TargetName{"agent"}}},
		{Name: "agent", Runtime: &revier.Realization{
			Inside: "home",
			Panels: []revier.PanelSpec{
				{Kind: revier.PanelAgent, Command: []string{"claude", "--model", "opus"}},
				{Kind: revier.PanelShell, Command: []string{"zsh", "-l"}},
			}}},
	}})
	c := &core.Core{Probes: []revier.AgentProbe{resumable()}}

	agent, err := c.ServeAgent(p, core.Resume{Session: "abc-123", Dir: dir})
	want := []string{"claude", "--model", "opus", "--resume", "abc-123"}
	if err != nil || agent.Workspace != "session:demo" || agent.Kind != revier.PanelAgent || agent.Dir != dir || !slices.Equal(agent.Argv, want) || agent.Outcome != core.AgentResumed {
		t.Errorf("ServeAgent = %+v, %v; want %q in %s for session:demo", agent, err, want, dir)
	}
	gone, err := c.ServeAgent(p, core.Resume{Session: "abc-123", Dir: dir + "/gone"})
	if err != nil || gone.Outcome != core.AgentDirGone || !slices.Equal(gone.Argv, want[:3]) || gone.Dir != dir {
		t.Errorf("ServeAgent = %+v, %v; want the agent empty in the project", gone, err)
	}
	shell, err := c.ServeShell(p, "")
	if err != nil || shell.Workspace != "session:demo" || shell.Kind != revier.PanelShell || shell.Dir != dir || !slices.Equal(shell.Argv, []string{"zsh", "-l"}) {
		t.Errorf("ServeShell = %+v, %v; want zsh -l in %s", shell, err, dir)
	}
}

// A terminal attached to a link by hand holds an agent of this machine. It is
// probed like any attachment, and the host's answer adds to it rather than
// replacing it, so the view shows both and a shutdown sees the busy one.
func TestALinkKeepsTheAgentInAnAttachedTerminal(t *testing.T) {
	c, rt, _, _ := linked(t, hostAgent("box.4242", revier.StatusIdle))
	c.Probes = []revier.AgentProbe{&hosttest.FakeProbe{Harness: "claude", Marker: "claude",
		State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking}}}
	term := rt.Add("scratch", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"})
	p := linkProject(t)

	c.Ledger = attachments(map[revier.ProjectName][]revier.TargetRef{p.Name: {term}})
	report := c.Survey(context.Background(), []core.Project{p})
	agents := report.Views[0].Agents
	if len(agents) != 2 {
		t.Fatalf("agents = %+v, want the attached terminal's and the host's", agents)
	}
	if agents[0].Ref != term || agents[0].State.Status != revier.StatusWorking {
		t.Errorf("first agent = %+v, want the running one in the attached terminal", agents[0])
	}
	if agents[1].Panel != "9" || agents[1].State.Status != revier.StatusIdle {
		t.Errorf("second agent = %+v, want the host's, on the panel here that shows it", agents[1])
	}

	s, ok := stepFor(c.ShutdownPlan(report, "", core.ShutdownAll), term)
	if !ok || !s.Busy() {
		t.Errorf("step = %+v, %v; want the attached terminal marked busy", s, ok)
	}
}

// One agent both sides report is listed once. A probe that claims the panel
// running the ssh reads it here, and the host names the same agent under the
// tag that panel gave it, so the two land on one panel: the local reading
// stands, and the row counts one agent rather than two.
func TestALinkListsAnAgentBothSidesReportOnce(t *testing.T) {
	c, _, _, pane := linked(t, hostAgent("box.4242", revier.StatusIdle))
	c.Probes = []revier.AgentProbe{&hosttest.FakeProbe{Harness: "claude", Marker: "fixing",
		State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking}}}
	p := linkProject(t)

	c.Ledger = attachments(map[revier.ProjectName][]revier.TargetRef{p.Name: {pane}})
	report := c.Survey(context.Background(), []core.Project{p})
	agents := report.Views[0].Agents
	if len(agents) != 1 {
		t.Fatalf("agents = %+v, want the one agent, read here and named by the host", agents)
	}
	if agents[0].Ref != pane || agents[0].Panel != "9" || agents[0].State.Status != revier.StatusWorking {
		t.Errorf("agent = %+v, want panel 9 of %v as the probe here read it", agents[0], pane)
	}
	// It keeps the address its host lists it under, which resolves.
	if agents[0].Target != "home" {
		t.Errorf("target = %q, want home, the host's agent's", agents[0].Target)
	}
	if a, err := c.Agent(context.Background(), p, "home:9"); err != nil || a.Panel.ID != "9" {
		t.Errorf("Agent(far:home:9) = %+v, %v; want panel 9", a, err)
	}
	if plan := c.ShutdownPlan(report, "", core.ShutdownAll); len(core.Busy(plan)) != 1 {
		t.Errorf("busy steps = %d, want the one agent named once", len(core.Busy(plan)))
	}
}

// A link whose host stops answering between the plan and the close reports no
// agent, and no agent read is not idle: its own steps are left open and named,
// rather than ending a busy agent on the far side unasked.
func TestShutdownLeavesOpenALinkWhoseHostStoppedAnswering(t *testing.T) {
	c, rt, remote, pane := linked(t, hostAgent("box.4242", revier.StatusIdle))
	p := linkProject(t)
	projects := []core.Project{p}

	plan := c.ShutdownPlan(survey(t, c, projects, nil), "", core.ShutdownAll)
	s, ok := stepFor(plan, pane)
	if !ok || len(s.Agents) != 1 {
		t.Fatalf("plan = %+v, want the workspace with the host's idle agent", plan)
	}

	remote.Err = errors.New("connection refused")
	out, err := c.Shutdown(context.Background(), plan, 0, core.ShutdownOpts{Projects: projects})
	if err != nil || len(rt.Closed) != 0 {
		t.Fatalf("shutdown = %v, closed %v; want the step left open and nothing closed", err, rt.Closed)
	}
	if _, open, _ := out.Counts(); open != len(out) {
		t.Errorf("counts = %d open of %d, want every step of the link left open", open, len(out))
	}
	if !strings.Contains(out[0].Note(), "connection refused") {
		t.Errorf("note = %q, want the host's failure named", out[0].Note())
	}
}

// A surface shows only the agents a panel of this machine's runtime shows. A
// link's host reports every agent in its project, including ones started on
// that machine, and those stay in the survey - `revier list --json` is that
// survey, and the revier on another machine reads it to learn about the agents
// its own links started here. Shown drops them, so a project nothing here
// holds counts no agents.
func TestShownDropsTheAgentsNoPanelHereShows(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", revier.ProjectView{Project: revier.Project{Name: "far-there"}, PathExists: true,
		Agents: []revier.AgentView{hostAgent("elsewhere.7", revier.StatusWorking)}})
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Machine: "box", Remotes: map[string]revier.Remote{"buildbox": remote}}

	views := survey(t, c, []core.Project{linkProject(t)}, nil).Views
	if len(views[0].Agents) != 1 || views[0].Held() {
		t.Fatalf("view = %+v, want the host's agent in a project nothing here holds", views[0])
	}
	if agents := c.Shown(views)[0].Agents; len(agents) != 0 {
		t.Errorf("shown agents = %+v, want none: no panel here shows the one the host reported", agents)
	}
	if len(views[0].Agents) != 1 {
		t.Errorf("surveyed agents = %+v, want the host's answer left whole behind the surface", views[0].Agents)
	}
}

// The agent this machine serves to a terminal elsewhere is the same case from
// the other side: the revier there shows it and can close it, and nothing at
// this screen can. The survey keeps it, because a shutdown here reads the
// survey to see that the machine is busy, and the surface leaves it out.
func TestShownDropsTheAgentServedToAnotherMachine(t *testing.T) {
	served := hosttest.New("proc")
	served.Add("session:revier", "", revier.Panel{ID: "box.4242", Kind: revier.PanelTool, Title: "agent", PID: 7})
	c := &core.Core{Runtime: hosttest.NewRuntime("rt"), Served: served,
		Probes: []revier.AgentProbe{&hosttest.FakeProbe{Harness: "claude", Marker: "agent",
			State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking}}}}

	views := survey(t, c, []core.Project{prepared(t, project())}, nil).Views
	if len(views[0].Agents) != 1 {
		t.Fatalf("view = %+v, want the served agent surveyed", views[0])
	}
	if agents := c.Shown(views)[0].Agents; len(agents) != 0 {
		t.Errorf("shown agents = %+v, want none: the terminal holding it is on another machine", agents)
	}
}

// A link's own agent stays. It runs on the host, and a panel here shows it,
// so Enter reaches it and the row counting it is a row whose project is open.
func TestShownKeepsTheAgentAPanelHereShows(t *testing.T) {
	c, _, _, pane := linked(t, hostAgent("box.4242", revier.StatusWorking))
	views := survey(t, c, []core.Project{linkProject(t)}, nil).Views

	shown := c.Shown(views)[0]
	if !shown.Held() {
		t.Fatalf("view = %+v, want the link's workspace open here", shown)
	}
	if len(shown.Agents) != 1 || shown.Agents[0].Ref != pane || shown.Agents[0].Panel != "9" {
		t.Errorf("shown agents = %+v, want the host's agent on panel 9 of %v", shown.Agents, pane)
	}
}

// A link's named agent is the host's: the ssh of its tab names it to
// `revier agent exec` there, which resolves it, so no name is refused here.
// Its tab is marked with the name, as a local one is.
func TestANamedAgentOfALinkIsAskedOfItsHost(t *testing.T) {
	c, rt, _, _ := linked(t)
	if _, err := newAgent(t, c, linkProject(t), "home", core.Resume{Agent: "dtop"}); err != nil {
		t.Fatalf("NewAgent: %v", err)
	}
	if len(rt.Tabs) != 1 || rt.Tabs[0].Vars[revier.PanelAgentVar] != "dtop" {
		t.Fatalf("tabs = %+v, want one tab marked dtop", rt.Tabs)
	}
	samePanels(t, "agent tab", rt.Tabs[0].Real.Panels, []revier.PanelSpec{
		{Kind: revier.PanelAgent, Title: "dtop", Command: sshArgv(revier.PanelAgent, "--agent", "dtop")},
		{Kind: revier.PanelShell, Command: sshArgv(revier.PanelShell)},
	})
}

// A save records a link's named agent by the mark of the panel here that
// shows it, and a restore asks the host for that agent again.
func TestARestoreOfALinkAsksTheHostForItsNamedAgent(t *testing.T) {
	remote := hosttest.NewRemote("buildbox", revier.ProjectView{Project: revier.Project{Name: "far-there"}, PathExists: true,
		Agents: []revier.AgentView{hostAgent("box.4242", revier.StatusIdle), hostAgent("box.4250", revier.StatusIdle)}})
	remote.Named = remote.Views
	rt := hosttest.NewRuntime("rt")
	rt.Add("far", "",
		revier.Panel{ID: "9", Kind: revier.PanelTool, PID: 4242},
		revier.Panel{ID: "10", Kind: revier.PanelTool, PID: 4250, Vars: map[string]string{revier.PanelAgentVar: "dtop"}})
	c := &core.Core{Runtime: rt, View: rt, Machine: "box", Remotes: map[string]revier.Remote{"buildbox": remote}}
	report := c.Survey(context.Background(), []core.Project{linkProject(t)})
	s, _ := c.Session(context.Background(), report)
	agents := s.Projects[0].Targets[0].Agents
	if len(agents) != 2 || agents[0].Name != "" || agents[1].Name != "dtop" {
		t.Fatalf("agents = %+v, want the default agent, then dtop", agents)
	}

	fresh := hosttest.NewRuntime("rt")
	c.Runtime = fresh
	c.View = fresh
	if _, err := pressResuming(context.Background(), c, linkProject(t), "home", c.RestorePlan(s, core.Report{})[0].Resumes); err != nil {
		t.Fatalf("ActivateWaiting: %v", err)
	}
	if len(fresh.Tabs) != 1 {
		t.Fatalf("tabs = %+v, want dtop's tab", fresh.Tabs)
	}
	if got := fresh.Tabs[0].Real.Panels[0].Command; !slices.Equal(got, sshArgv(revier.PanelAgent, "--agent", "dtop")) {
		t.Errorf("agent command = %q, want the host asked for dtop", got)
	}
}

// `revier agent exec --agent` runs the named agent this machine declares for
// the project, under its name, and refuses a name it does not declare.
func TestServeRunsTheNamedAgent(t *testing.T) {
	p := prepared(t, agentProject())
	p.Agents = []core.NamedAgent{{Name: "dtop", Command: []string{"dtop", "--watch"}}}
	c := &core.Core{Probes: []revier.AgentProbe{resumable()}}

	s, err := c.ServeAgent(p, core.Resume{Agent: "dtop"})
	if err != nil || !slices.Equal(s.Argv, []string{"dtop", "--watch"}) || s.Agent != "dtop" || s.Kind != revier.PanelAgent {
		t.Errorf("ServeAgent = %+v, %v; want dtop --watch, served as dtop", s, err)
	}
	if _, err := c.ServeAgent(p, core.Resume{Agent: "review"}); !errors.Is(err, core.ErrUnknownAgent) {
		t.Errorf("ServeAgent err = %v, want ErrUnknownAgent", err)
	}
}

// An agent this side read in a link's window attached by hand, which its
// host does not list, has no address: the link's address reaches only the
// agents its host lists.
func TestALinksAgentReadHereAloneHasNoAddress(t *testing.T) {
	c, _, _, pane := linked(t)
	c.Probes = []revier.AgentProbe{&hosttest.FakeProbe{Harness: "claude", Marker: "fixing",
		State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking}}}
	p := linkProject(t)
	c.Ledger = attachments(map[revier.ProjectName][]revier.TargetRef{p.Name: {pane}})

	report := c.Survey(context.Background(), []core.Project{p})
	if agents := report.Views[0].Agents; len(agents) != 1 || agents[0].Panel != "9" || agents[0].Target != "" {
		t.Errorf("agents = %+v, want panel 9 with no target", agents)
	}
}

// A link's address that names a panel its target does not hold, or a target
// that is not running, is refused as a local project's is.
func TestALinksAddressIsRefusedAsALocalOneIs(t *testing.T) {
	c, _, _, _ := linked(t, hostAgent("box.4242", revier.StatusIdle))
	p := linkProject(t)
	if _, err := c.Agent(context.Background(), p, "home:99"); err == nil || !strings.Contains(err.Error(), `target "home" holds no running panel 99`) {
		t.Errorf("Agent(far:home:99) err = %v, want no running panel", err)
	}
	if _, err := c.Agent(context.Background(), p, "logs:9"); err == nil || !strings.Contains(err.Error(), "far:logs:9 is not running") {
		t.Errorf("Agent(far:logs:9) err = %v, want not running", err)
	}
}

// declaredProbe claims a panel its project declares an agent's and reads it
// idle, as the program-status probe of declared panels does.
type declaredProbe struct{}

func (declaredProbe) Name() string { return "program-status" }
func (declaredProbe) Match(p revier.Panel) bool {
	return p.Vars[revier.PanelKindVar] == string(revier.PanelAgent)
}
func (declaredProbe) Inspect(_ context.Context, p revier.Panel) (revier.AgentState, error) {
	return revier.AgentState{Harness: p.Program(), Status: revier.StatusIdle}, nil
}

// declaredHere marks the panels of a link's workspace as the link's file
// declares them: agent panels, with the tab mark given.
func declaredHere(rt *hosttest.FakeRuntime, tab revier.TargetName) {
	for _, id := range []revier.PanelID{"9", "10"} {
		pid := map[revier.PanelID]int{"9": 4242, "10": 4250}[id]
		rt.Replace(revier.Panel{ID: id, Kind: revier.PanelTool, PID: pid, Command: []string{"ssh", "-t", "buildbox"},
			Vars: map[string]string{revier.PanelKindVar: string(revier.PanelAgent), core.PanelTargetVar: string(tab)}})
	}
}

// A link's panel that the link declares an agent's runs the ssh to the
// agent on its host. In a terminal attached by hand it is read as declared
// by nobody, so the ssh is no idle agent that hides the one the host reports.
func TestALinksDeclaredPanelIsNoAgentHere(t *testing.T) {
	c, rt, _, pane := linked(t, hostAgent("box.4242", revier.StatusWorking))
	declaredHere(rt, "home")
	c.Probes = []revier.AgentProbe{declaredProbe{}}
	p := linkProject(t)
	c.Ledger = attachments(map[revier.ProjectName][]revier.TargetRef{p.Name: {pane}})

	agents := c.Survey(t.Context(), []core.Project{p}).Views[0].Agents
	if len(agents) != 1 || agents[0].Panel != "9" || agents[0].State.Harness != "claude" || agents[0].State.Status != revier.StatusWorking {
		t.Errorf("agents = %+v, want the host's working claude on panel 9 alone", agents)
	}
}

// A save records no agent of its own for a link's tab its workspace does not
// list: the panel runs the ssh to the agent on the host, which the host
// names.
func TestASaveRecordsNoAgentForALinksDeclaredTab(t *testing.T) {
	c, rt, _, _ := linked(t)
	declaredHere(rt, "review")
	c.Probes = []revier.AgentProbe{declaredProbe{}}
	p := linkProject(t)
	p = prepared(t, revier.Project{Name: p.Name, Remote: p.Remote, Targets: append(slices.Clone(p.Targets),
		revier.Target{Name: "review", Runtime: &revier.Realization{Inside: "home", Panels: []revier.PanelSpec{{Kind: revier.PanelAgent}}}})})

	s, _ := c.Session(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	var review *session.Target
	for i, target := range s.Projects[0].Targets {
		if target.Name == "review" {
			review = &s.Projects[0].Targets[i]
		}
	}
	if review == nil || len(review.Agents) != 0 {
		t.Errorf("session = %+v, want the review tab with no agent", s)
	}
}

// A link's agent tab the user moved into a local project's window still runs
// the ssh to the agent on the link's host, and carries the link's mark from
// its Open. That project's survey and save find no agent in it, and the
// link's own survey reports the host's agent as before.
func TestALinksPanelMovedIntoALocalWindowIsNoAgentThere(t *testing.T) {
	c, rt, _, pane := linked(t, hostAgent("box.4242", revier.StatusWorking))
	c.Probes = []revier.AgentProbe{declaredProbe{}}
	link := linkProject(t)
	local := prepared(t, agentProject())
	here := rt.Add("session:revier", "", revier.Panel{ID: "1", Kind: revier.PanelShell, Command: []string{"zsh"}})
	linkAgents := func() []revier.AgentView {
		return survey(t, c, []core.Project{link, local}, nil).Views[0].Agents
	}
	before := linkAgents()

	if _, err := press(t.Context(), c, link, "agent"); err != nil {
		t.Fatalf("press: %v", err)
	}
	var ssh revier.Panel
	for _, in := range survey(t, c, []core.Project{link}, nil).Instances {
		for _, p := range in.Panels {
			if p.ID == rt.Tabs[0].Panel {
				ssh = p
			}
		}
	}
	if ssh.Vars[revier.PanelLinkVar] == "" || ssh.Vars[revier.PanelKindVar] != string(revier.PanelAgent) {
		t.Fatalf("agent tab's panel = %+v, want the link's mark beside the agent's", ssh)
	}
	if err := rt.ClosePanel(t.Context(), pane, ssh.ID); err != nil {
		t.Fatal(err)
	}
	rt.AddPanel(here, ssh)

	report := survey(t, c, []core.Project{link, local}, nil)
	if agents := report.Views[1].Agents; len(agents) != 0 {
		t.Errorf("local agents = %+v, want none: the moved panel runs the link's ssh", agents)
	}
	if after := report.Views[0].Agents; len(after) != len(before) || after[0].Panel != before[0].Panel || after[0].State != before[0].State {
		t.Errorf("link agents = %+v, want %+v as before the move", after, before)
	}
	s, _ := c.Session(t.Context(), report)
	for _, p := range s.Projects {
		for _, target := range p.Targets {
			if p.Name == local.Name && len(target.Agents) != 0 {
				t.Errorf("saved %s target %s = %+v, want no agent", p.Name, target.Name, target.Agents)
			}
		}
	}
}
