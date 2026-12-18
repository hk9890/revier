package revier_test

import (
	"testing"

	"github.com/hk9890/revier/pkg/revier"
)

// A project is held while anything on this machine holds it. The home target
// is one way; a target that is not the home is another, and so is a terminal
// attached by hand, which the survey adds as a target of its own. Every agent
// a surface shows sits in a panel of one of these, so a project that reads as
// closed shows no agents.
func TestHeldIsAnyTargetOrAttachmentHere(t *testing.T) {
	ref := revier.TargetRef{Host: "kitty", ID: "@1"}
	for name, v := range map[string]revier.ProjectView{
		"the home target": {Running: true, Home: ref, Targets: []revier.TargetView{{Name: "home", Ref: ref}}},
		"another target":  {Targets: []revier.TargetView{{Name: "home"}, {Name: "logs", Ref: ref}}},
		"an attachment":   {Targets: []revier.TargetView{{Name: "home"}, {Ref: ref, Attached: true}}},
	} {
		if !v.Held() {
			t.Errorf("%s: Held = false, want the project open", name)
		}
	}
	closed := revier.ProjectView{Targets: []revier.TargetView{{Name: "home", Available: true}, {Name: "logs"}}}
	if closed.Held() {
		t.Errorf("Held = true, want closed: no instance here is its")
	}
}

// A project waits for you when any one of its agents does, wherever that agent
// stands among the others: a surface sorts and filters projects on this, so an
// agent that waits behind one that works must still bring its project forward.
func TestAProjectWaitsForYouWhenAnyOfItsAgentsDoes(t *testing.T) {
	agents := func(statuses ...revier.Status) revier.ProjectView {
		var v revier.ProjectView
		for _, s := range statuses {
			v.Agents = append(v.Agents, revier.AgentView{State: revier.AgentState{Status: s}})
		}
		return v
	}
	for name, v := range map[string]revier.ProjectView{
		"blocked, after one that works": agents(revier.StatusWorking, revier.StatusBlocked),
		"error, between two at rest":    agents(revier.StatusIdle, revier.StatusError, revier.StatusIdle),
		"done, last of three":           agents(revier.StatusIdle, revier.StatusWorking, revier.StatusDone),
	} {
		if !v.WaitsForYou() {
			t.Errorf("%s: WaitsForYou = false, want the project to wait", name)
		}
	}
	for name, v := range map[string]revier.ProjectView{
		"idle and working": agents(revier.StatusIdle, revier.StatusWorking),
		"no agents":        agents(),
	} {
		if v.WaitsForYou() {
			t.Errorf("%s: WaitsForYou = true, want no agent to wait", name)
		}
	}
}
