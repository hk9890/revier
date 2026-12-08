package core_test

import (
	"reflect"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// A panel that runs no agent and carries records is a program, listed with
// its leading record in a word of the protocol. A panel a probe claims is
// an agent whatever records it carries, a shell is no agent, and a record in
// a word the protocol does not know counts as none. Each program is named by
// its command's program, else by its panel's title, for a record that names
// no app.
func TestAPanelThatRunsNoAgentIsAProgramWithItsLeadingRecord(t *testing.T) {
	plan := revier.ProgramStatus{ID: "plan", State: "working", App: "terraform"}
	apply := revier.ProgramStatus{ID: "apply", State: "blocked", App: "terraform", Msg: "apply?"}
	built := revier.ProgramStatus{State: "error", App: "hugo", Msg: "build failed"}
	terraform := revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "terraform", Command: []string{"/usr/bin/terraform"},
		ProgramStatus: []revier.ProgramStatus{plan, apply, {ID: "x", State: "thinking", App: "terraform"}}}
	shell := shellPanel("3")
	shell.ProgramStatus = []revier.ProgramStatus{built}
	claimed := agentPanel("4", "agent idle")
	claimed.ProgramStatus = []revier.ProgramStatus{{State: "blocked", App: "codex"}}
	unknownWord := revier.Panel{ID: "5", Kind: revier.PanelTool, Title: "rsync", Command: []string{"rsync"},
		ProgramStatus: []revier.ProgramStatus{{State: "copying", App: "rsync"}}}

	untitled := revier.Panel{ID: "7", Kind: revier.PanelTool, Title: "nightly build",
		ProgramStatus: []revier.ProgramStatus{{State: "done"}}}

	c, rt := agentCore(terraform, shell, claimed, unknownWord, agentPanel("6", "agent busy"), untitled)
	v := survey(t, c, []core.Project{prepared(t, agentProject())}, nil).Views[0]

	insts, err := rt.Instances(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ref := insts[0].Ref
	want := []revier.ProgramView{
		{Panel: "2", Ref: ref, Status: apply, Program: "terraform"},
		{Panel: "3", Ref: ref, Status: built, Program: "zsh"},
		{Panel: "7", Ref: ref, Status: revier.ProgramStatus{State: "done"}, Program: "nightly build"},
	}
	if !reflect.DeepEqual(v.Programs, want) {
		t.Errorf("programs = %+v, want %+v", v.Programs, want)
	}
	if len(v.Agents) != 2 || v.Agents[0].Panel != "4" || v.Agents[1].Panel != "6" {
		t.Errorf("agents = %+v, want the panels the probe claims", v.Agents)
	}
}
