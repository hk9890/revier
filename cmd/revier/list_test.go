package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// --match lists the projects a word finds, in the form the list takes
// without it: the table's rows, or the views as --json gives them.
func TestListMatchIsTheProjectsAWordFinds(t *testing.T) {
	a := listApp(t)
	ctx := context.Background()

	for _, word := range []string{"task-manager", "TASKMGR", "tm"} {
		out := output(t, a, func() error { return cmdList(ctx, a, []string{"--match", word}) })
		if !strings.Contains(out, "\ntm ") || strings.Contains(out, "demo") {
			t.Errorf("list --match %s = %q, want tm alone", word, out)
		}
	}
	out := output(t, a, func() error { return cmdList(ctx, a, []string{"--json", "--match", "dtop"}) })
	var views []revier.ProjectView
	if err := json.Unmarshal([]byte(out), &views); err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].Project.Name != "demo" || len(views[0].Agents) != 1 {
		t.Errorf("list --json --match dtop = %+v, want demo's view with its agent", views)
	}
}

// The JSON carries a program that is no agent on its panel, with its most
// urgent record, and not among the agents.
func TestListJSONCarriesTheStatusOfAProgramThatIsNoAgent(t *testing.T) {
	a := listApp(t)
	home := withTerraform(t, a)
	out := output(t, a, func() error { return cmdList(t.Context(), a, []string{"--json", "demo"}) })
	var views []revier.ProjectView
	if err := json.Unmarshal([]byte(out), &views); err != nil {
		t.Fatal(err)
	}
	want := []revier.ProgramView{{Panel: terraformBlocked.ID, Ref: home, Status: terraformBlocked.ProgramStatus[0], Program: "terraform"}}
	if len(views) != 1 || !reflect.DeepEqual(views[0].Programs, want) {
		t.Fatalf("list --json = %+v, want demo with programs %+v", views, want)
	}
	if agents := views[0].Agents; len(agents) != 1 || agents[0].Panel == terraformBlocked.ID {
		t.Errorf("agents = %+v, want the claude panel alone", agents)
	}
}

func TestListMatchThatFindsNothingFails(t *testing.T) {
	a := listApp(t)
	err := cmdList(context.Background(), a, []string{"--match", "no-such-word-xyz"})
	if err == nil || err.Error() != `no project matches "no-such-word-xyz"` {
		t.Errorf("err = %v, want no project matches", err)
	}
}

func TestListMatchTakesNoNames(t *testing.T) {
	a := listApp(t)
	err := cmdList(context.Background(), a, []string{"--match", "demo", "demo"})
	if err == nil || !strings.HasPrefix(err.Error(), "usage:") {
		t.Errorf("err = %v, want a usage error", err)
	}
}

// --conversations has effect only on the projects' JSON, so anywhere else it
// is refused rather than ignored.
func TestListConversationsNeedsTheProjectsJSON(t *testing.T) {
	a := listApp(t)
	for _, args := range [][]string{{"--conversations"}, {"--agents", "--conversations"}, {"--agents", "--json", "--conversations"}} {
		var out bytes.Buffer
		a.out = &out
		err := cmdList(t.Context(), a, args)
		if err == nil || !strings.HasPrefix(err.Error(), "usage:") || out.Len() != 0 {
			t.Errorf("list %q: err = %v, printed %q; want a usage error and nothing printed", args, err, out.String())
		}
	}
	a.out = &bytes.Buffer{}
	if err := cmdList(t.Context(), a, []string{"--json", "--conversations"}); err != nil {
		t.Errorf("list --json --conversations: %v", err)
	}
}

// Names a list does not know cost the names it knows nothing: those are
// listed, each unknown one has its line on stderr with the project it
// probably meant, and the exit fails, so a revier on another machine still
// reports a missing project file.
func TestListOfKnownAndUnknownNamesListsTheKnown(t *testing.T) {
	a := listApp(t)
	a.projects = append(a.projects, core.PrepareProject(revier.Project{Name: "task-manager-ui", Path: "/x/task-manager-ui"}))
	ctx := context.Background()

	for _, flags := range [][]string{{"--json"}, nil} {
		var out bytes.Buffer
		a.out = &out
		args := append(flags, "demo", "taskmgr-ui", "zzzz-no-such-project")
		printed, err := stderrOf(t, func() error { return cmdList(ctx, a, args) })
		if !errors.Is(err, errNoProjectNamed) {
			t.Errorf("list %q: err = %v, want errNoProjectNamed", args, err)
		}
		if status, say := outcome(err); status == 0 || say {
			t.Errorf("list %q: outcome = %d, %v; want a failure main prints nothing for", args, status, say)
		}
		want := "revier: no project named \"taskmgr-ui\"; did you mean task-manager-ui?\n" +
			"revier: no project named \"zzzz-no-such-project\"\n"
		if printed != want {
			t.Errorf("list %q: stderr = %q, want %q", args, printed, want)
		}
		if !strings.Contains(out.String(), "demo") || strings.Contains(out.String(), "task-manager-ui") {
			t.Errorf("list %q: stdout = %q, want demo alone", args, out.String())
		}
	}

	var out bytes.Buffer
	a.out = &out
	_, err := stderrOf(t, func() error { return cmdList(ctx, a, []string{"--json", "zzzz-no-such-project"}) })
	if !errors.Is(err, errNoProjectNamed) || !strings.Contains(err.Error(), `"zzzz-no-such-project"`) || out.Len() != 0 {
		t.Errorf("list of an unknown name alone: err = %v, stdout = %q; want the failure and nothing", err, out.String())
	}
}

// --agents is one row per agent, with the address `revier agent` takes. A
// link's agent is addressed by the link's name, not its label, and an agent
// no target holds has no address, in the table or in the JSON.
func TestListAgentsIsOneRowPerAgentWithItsAddress(t *testing.T) {
	link := revier.Project{Name: "far", Remote: &revier.Link{Host: "buildbox", Project: "far"}}
	views := []revier.ProjectView{
		{Project: revier.Project{Name: "demo"}, Running: true, Agents: []revier.AgentView{
			{Panel: "7", Target: "home", State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking, Activity: "tests", Name: "dynatui-94", Session: "abc-123"}},
			{Panel: "8", Target: "home", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Dir: "/x/demo/wt"}},
		}},
		{Project: link, Running: true, Agents: []revier.AgentView{
			{Panel: "2", Target: "agent", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle}},
			{Panel: "20", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle}},
		}},
	}

	rows := agentRows(views)
	var addresses []string
	for _, r := range rows {
		addresses = append(addresses, r.Address)
	}
	if want := []string{"demo:home:7", "demo:home:8", "far:agent:2", ""}; !slices.Equal(addresses, want) {
		t.Errorf("addresses = %q, want %q", addresses, want)
	}
	encoded, err := json.Marshal(rows[3])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), `"address"`) || !strings.Contains(string(encoded), `"panel":"20"`) {
		t.Errorf("the agent no target holds = %s, want its panel and no address", encoded)
	}
	if rows[0].Session != "abc-123" || strings.Contains(string(encoded), `"session"`) {
		t.Errorf("rows[0].Session = %q, the agent of no known conversation = %s; want abc-123, and no session", rows[0].Session, encoded)
	}
	if rows[0].Name != "dynatui-94" {
		t.Errorf("rows[0].Name = %q, want the harness's name beside the address", rows[0].Name)
	}

	var out bytes.Buffer
	a := &app{out: &out}
	if err := a.agentTable(views); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 || !strings.HasPrefix(lines[1], "demo:home:7 ") || !strings.Contains(lines[1], "dynatui-94") || !strings.Contains(lines[2], "/x/demo/wt") ||
		!strings.HasPrefix(lines[4], "- (far panel 20) ") || strings.Contains(out.String(), "@buildbox") {
		t.Errorf("table =\n%s\nwant a header and one row per agent", out.String())
	}
}

// `revier list --agents` lists the agents of the projects asked for, from the
// survey.
func TestListAgentsListsTheSurveyedAgents(t *testing.T) {
	a := listApp(t)
	ctx := context.Background()

	out := output(t, a, func() error { return cmdList(ctx, a, []string{"--agents", "--json"}) })
	var rows []agentRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Address != "demo:home:7" || rows[0].Activity != "Dtop authentication options" {
		t.Errorf("rows = %+v, want demo's agent at demo:home:7", rows)
	}
	out = output(t, a, func() error { return cmdList(ctx, a, []string{"--agents", "tm"}) })
	if want := "ADDRESS  NAME  STATUS  ACTIVITY  HARNESS  DIR\n"; out != want {
		t.Errorf("list --agents tm = %q, want the header alone, %q", out, want)
	}
	out = output(t, a, func() error { return cmdList(ctx, a, []string{"--agents", "--json", "tm"}) })
	if strings.TrimSpace(out) != "[]" {
		t.Errorf("list --agents --json tm = %q, want []", out)
	}
}

// Each target in the list's targets column carries one mark that says why it
// is the way it is: a refusal and a missing host are both unavailable, and
// only the mark tells the user which of the two to go and fix.
func TestTheTargetsColumnMarksWhyEachTargetIsTheWayItIs(t *testing.T) {
	running := revier.TargetRef{Host: "hc", ID: "%1", Title: "home"}
	cases := []struct {
		name string
		t    revier.TargetView
		want string
	}{
		{"refused by its configuration", revier.TargetView{Name: "a", Reason: "bad match"}, "!a"},
		{"no host can realize it", revier.TargetView{Name: "a"}, "xa"},
		{"its host could not list", revier.TargetView{Name: "a", Available: true, Unknown: "hc: no server"}, "?a"},
		{"running", revier.TargetView{Name: "a", Available: true, Ref: running}, "*a"},
		{"closed", revier.TargetView{Name: "a", Available: true}, " a"},
		{"attached, named by its title", revier.TargetView{Available: true, Attached: true, Ref: running}, "*(home)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := targetSummary(revier.ProjectView{Targets: []revier.TargetView{c.t}})
			if got != c.want {
				t.Errorf("targetSummary = %q, want %q", got, c.want)
			}
		})
	}
	both := revier.ProjectView{Targets: []revier.TargetView{{Name: "a"}, {Name: "b", Available: true, Ref: running}}}
	if got := targetSummary(both); got != "xa *b" {
		t.Errorf("two targets = %q, want %q", got, "xa *b")
	}
}

// `revier list <name>` is that project alone, which is how a revier on
// another machine is asked about the projects there.
func TestListNamedProjectsIsThoseAlone(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("hc")}
	a := withState(t, &app{cfg: &config.Config{}, projects: []core.Project{demoProject(t), remoteProject(t)}, stateRoot: t.TempDir(), core: c}, &state.State{})

	out := output(t, a, func() error { return cmdList(t.Context(), a, []string{"--json", "far"}) })
	var views []revier.ProjectView
	if err := json.Unmarshal([]byte(out), &views); err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].Project.Name != "far" {
		t.Errorf("views = %+v, want far alone", views)
	}
}

// The table says which host a project is on and when the host did not
// answer, so a glance at `revier list` tells the two apart from a stopped
// local project.
func TestListTableShowsTheHostAndAnUnreachableOne(t *testing.T) {
	remote := hosttest.NewRemote("buildbox")
	remote.Err = errors.New("buildbox: connection refused")
	c := &core.Core{Runtime: hosttest.NewRuntime("hc"), Remotes: map[string]revier.Remote{"buildbox": remote}}
	a := withState(t, &app{cfg: &config.Config{}, projects: []core.Project{remoteProject(t)}, stateRoot: t.TempDir(), core: c}, &state.State{})

	out := output(t, a, func() error { return cmdList(t.Context(), a, nil) })
	if !strings.Contains(out, "far@buildbox") || !strings.Contains(out, "unreachable") {
		t.Errorf("table = %q, want the host on the name and the state unreachable", out)
	}
}
