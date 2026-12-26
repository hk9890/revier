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

// Names a list does not know cost the names it knows nothing: those are
// listed, each unknown one has its line on stderr with the project it
// probably meant, and the exit fails.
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

// --agents is one row per agent, with the address `revier agent` takes.
func TestListAgentsIsOneRowPerAgentWithItsAddress(t *testing.T) {
	views := []revier.ProjectView{
		{Project: revier.Project{Name: "demo"}, Running: true, Agents: []revier.AgentView{
			{Panel: "7", Target: "home", State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking, Activity: "tests", Message: "Run make?", Name: "dynatui-94", Session: "abc-123"}},
			{Panel: "8", Target: "home", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Dir: "/x/demo/wt"}},
		}},
		{Project: revier.Project{Name: "far"}, Running: true, Agents: []revier.AgentView{
			{Panel: "2", Target: "agent", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle}},
		}},
	}

	rows := agentRows(views)
	var addresses []string
	for _, r := range rows {
		addresses = append(addresses, r.Address)
	}
	if want := []string{"demo:home:7", "demo:home:8", "far:agent:2"}; !slices.Equal(addresses, want) {
		t.Errorf("addresses = %q, want %q", addresses, want)
	}
	encoded, err := json.Marshal(rows[2])
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Session != "abc-123" || strings.Contains(string(encoded), `"session"`) {
		t.Errorf("rows[0].Session = %q, the agent of no known conversation = %s; want abc-123, and no session", rows[0].Session, encoded)
	}
	if rows[0].Message != "Run make?" || !strings.Contains(string(encoded), `"message":""`) {
		t.Errorf("rows[0].Message = %q, the agent with no message = %s; want the harness's line, and an empty message", rows[0].Message, encoded)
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
	if len(lines) != 4 || strings.Contains(out.String(), "Run make?") || !strings.HasPrefix(lines[1], "demo:home:7 ") || !strings.Contains(lines[1], "dynatui-94") || !strings.Contains(lines[2], "/x/demo/wt") {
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

// `revier list <name>` is that project alone.
func TestListNamedProjectsIsThoseAlone(t *testing.T) {
	c := &core.Core{Runtime: hosttest.NewRuntime("hc")}
	far := core.PrepareProject(revier.Project{Name: "far", Path: "/x/far"})
	a := withState(t, &app{cfg: &config.Config{}, projects: []core.Project{demoProject(t), far}, stateRoot: t.TempDir(), core: c}, &state.State{})

	out := output(t, a, func() error { return cmdList(t.Context(), a, []string{"--json", "far"}) })
	var views []revier.ProjectView
	if err := json.Unmarshal([]byte(out), &views); err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].Project.Name != "far" {
		t.Errorf("views = %+v, want far alone", views)
	}
}

// A project whose host did not answer can be open: its state is unknown, where
// a closed project's is "-".
func TestListSaysUnknownForAProjectWhoseHostDidNotAnswer(t *testing.T) {
	a, rt := demoDesktop(t, &state.State{}, "home")
	row := func() string {
		return strings.Join(strings.Fields(strings.Split(output(t, a, func() error { return cmdList(t.Context(), a, nil) }), "\n")[1]), " ")
	}
	if got := row(); !strings.HasPrefix(got, "demo running ") {
		t.Fatalf("row = %q, want demo running", got)
	}
	rt.SetInstancesErr(errors.New("socket timed out"))
	if got := row(); !strings.HasPrefix(got, "demo unknown ") {
		t.Errorf("row = %q, want demo unknown", got)
	}
	rt.SetInstancesErr(nil)
	closed, _ := demoDesktop(t, &state.State{})
	a = closed
	if got := row(); !strings.HasPrefix(got, "demo - ") {
		t.Errorf("row = %q, want a closed project's -", got)
	}
}
