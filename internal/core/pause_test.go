package core_test

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

// pausePanel is an agent panel in the state its title names, holding the
// conversation session, in a process of the pid.
func pausePanel(id, title, session string, pid int) revier.Panel {
	p := agentPanel(id, "agent "+title)
	p.PID = pid
	if session != "" {
		p.Vars = map[string]string{"session": session}
	}
	return p
}

// updateCounter is a ledger that counts its Updates.
type updateCounter struct {
	*hosttest.FakeLedger
	updates int
}

func (l *updateCounter) Update(apply func(*state.State) bool) *state.State {
	l.updates++
	return l.FakeLedger.Update(apply)
}

// pauseCore is the project's home workspace with the panels, read by a probe
// that reads a prompt while it works, over a ledger that counts its Updates.
func pauseCore(panels ...revier.Panel) (*core.Core, *hosttest.FakeRuntime, *updateCounter) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:revier", "kitty", panels...)
	l := &updateCounter{FakeLedger: &hosttest.FakeLedger{}}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.SessionProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}, Steer: true}}, Ledger: l, Poll: time.Millisecond}
	return c, rt, l
}

// otherProject is a second project, whose home workspace is "session:other".
func otherProject() revier.Project {
	return revier.Project{
		Name: "other",
		Path: "/home/user/dev/github/other",
		Targets: []revier.Target{{
			Name: "home", Home: true,
			Runtime: &revier.Realization{Launch: []string{"kitty"}, Match: revier.Match{Title: "^session:other$"}},
		}},
	}
}

// prompts is each prompt typed, by panel, the Enters left out.
func prompts(rt *hosttest.FakeRuntime) map[revier.PanelID][]string {
	out := map[revier.PanelID][]string{}
	for _, s := range rt.Sent {
		if s.Text != "\r" {
			out[s.Panel] = append(out[s.Panel], s.Text)
		}
	}
	return out
}

// verbs is the verb of each row, by session.
func verbs(rows []core.PauseRow) map[revier.SessionID]core.PauseVerb {
	out := map[revier.SessionID]core.PauseVerb{}
	for _, r := range rows {
		out[r.Session] = r.Verb
	}
	return out
}

// A pause types the stop message once into each working agent, and nothing
// into one that waits for the human or is at rest.
func TestPauseAsksEachWorkingAgentOnce(t *testing.T) {
	c, rt, _ := pauseCore(pausePanel("1", "busy", "s1", 11), pausePanel("2", "ask", "s2", 12), pausePanel("3", "idle", "s3", 13))

	rows := c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{prepared(t, project())}), core.PauseScope{})

	if got := prompts(rt); !slices.Equal(got["1"], []string{core.StopPrompt}) || len(got) != 1 {
		t.Errorf("prompts = %v, want the stop prompt in panel 1 alone", got)
	}
	want := map[revier.SessionID]core.PauseVerb{"s1": core.PauseAsk, "s2": core.PauseSkip, "s3": core.PauseLeave}
	if got := verbs(rows); !maps.Equal(got, want) {
		t.Errorf("verbs = %v, want %v", got, want)
	}
	for _, r := range rows {
		if r.Err != "" {
			t.Errorf("row %+v has an error, want none", r)
		}
	}
}

// Each status has its verb, and each agent not asked its reason: a working
// agent whose harness may drop a prompt, one that waits for the human and
// would take the Enter as its answer, and one whose state cannot be read are
// skipped; one at rest is left, with its status as the reason.
func TestPausePlanGivesEachStatusItsVerb(t *testing.T) {
	for title, want := range map[string]struct {
		steer  bool
		verb   core.PauseVerb
		reason string
	}{
		"busy":       {true, core.PauseAsk, ""},
		"busy steer": {false, core.PauseSkip, "its harness is not known to read a prompt while it works"},
		"ask":        {true, core.PauseSkip, "it waits for you: answer it first"},
		"what":       {true, core.PauseSkip, "its state cannot be read"},
		"idle":       {true, core.PauseLeave, "idle"},
		"done":       {true, core.PauseLeave, "done"},
		"error":      {true, core.PauseLeave, "error"},
	} {
		t.Run(title, func(t *testing.T) {
			status, _, _ := strings.Cut(title, " ")
			c, rt, _ := pauseCore(pausePanel("1", status, "s1", 11))
			c.Probes = []revier.AgentProbe{hosttest.SessionProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}, Steer: want.steer}}

			rows := c.PausePlan(c.Survey(t.Context(), []core.Project{prepared(t, project())}), core.PauseScope{})

			if len(rows) != 1 || rows[0].Verb != want.verb || rows[0].Reason != want.reason {
				t.Errorf("rows = %+v, want one %s with reason %q", rows, want.verb, want.reason)
			}
			if len(rt.Sent) != 0 {
				t.Errorf("sent %v, want nothing typed by a plan", rt.Sent)
			}
		})
	}
}

// A pause with an address asks that agent alone.
func TestPauseOfAnAgentAsksThatAgentAlone(t *testing.T) {
	c, rt, _ := pauseCore(pausePanel("1", "busy", "s1", 11), pausePanel("2", "busy", "s2", 12))
	addr := core.Address("revier", "home", "2")

	rows := c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{prepared(t, project())}), core.PauseScope{Project: "revier", Address: addr})

	if got := prompts(rt); !slices.Equal(got["2"], []string{core.StopPrompt}) || len(got) != 1 {
		t.Errorf("prompts = %v, want the stop prompt in panel 2 alone", got)
	}
	if len(rows) != 1 || rows[0].Address != addr || rows[0].Verb != core.PauseAsk {
		t.Errorf("rows = %+v, want the one of %s, asked", rows, addr)
	}
}

// An address no agent has plans nothing and types nothing.
func TestPauseOfAnAddressNoAgentHasAsksNothing(t *testing.T) {
	c, rt, _ := pauseCore(pausePanel("1", "busy", "s1", 11))

	rows := c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{prepared(t, project())}), core.PauseScope{Project: "revier", Address: core.Address("revier", "home", "9")})

	if len(rows) != 0 || len(rt.Sent) != 0 {
		t.Errorf("rows = %+v, sent %v; want none", rows, rt.Sent)
	}
}

// A pause of a project asks the agents of that project alone; one of every
// project asks all of them, by project.
func TestPauseOfAProjectAsksItsAgentsAlone(t *testing.T) {
	for name, tc := range map[string]struct {
		scope    core.PauseScope
		projects []revier.ProjectName
	}{
		"project": {core.PauseScope{Project: "other"}, []revier.ProjectName{"other"}},
		"all":     {core.PauseScope{}, []revier.ProjectName{"other", "revier"}},
	} {
		t.Run(name, func(t *testing.T) {
			c, rt, _ := pauseCore(pausePanel("1", "busy", "s1", 11))
			rt.Add("session:other", "kitty", pausePanel("2", "busy", "s2", 12))
			projects := []core.Project{prepared(t, project()), prepared(t, otherProject())}

			rows := c.Pause(t.Context(), c.Survey(t.Context(), projects), tc.scope)

			var got []revier.ProjectName
			for _, r := range rows {
				got = append(got, r.Project)
			}
			if !slices.Equal(got, tc.projects) {
				t.Errorf("rows of %v, want %v in that order", got, tc.projects)
			}
			if n := len(prompts(rt)); n != len(tc.projects) {
				t.Errorf("prompts in %d panels, want %d", n, len(tc.projects))
			}
		})
	}
}

// An agent that two projects list, as when both match one workspace, gets one
// row, the first project's, and one stop message.
func TestPauseAsksAnAgentTwoProjectsListOnce(t *testing.T) {
	c, rt, _ := pauseCore(pausePanel("1", "busy", "s1", 11))
	twin := otherProject()
	twin.Name = "alpha"
	twin.Targets[0].Runtime.Match.Title = "^session:revier$"
	projects := []core.Project{prepared(t, project()), prepared(t, twin)}

	rows := c.Pause(t.Context(), c.Survey(t.Context(), projects), core.PauseScope{})

	if len(rows) != 1 || rows[0].Project != "alpha" || rows[0].Verb != core.PauseAsk {
		t.Errorf("rows = %+v, want one ask row of alpha", rows)
	}
	if got := prompts(rt); !slices.Equal(got["1"], []string{core.StopPrompt}) || len(got) != 1 {
		t.Errorf("prompts = %v, want the stop prompt once in panel 1", got)
	}
}

// A pause keeps nothing: it writes no state, and a second one types the
// message again.
func TestPauseWritesNothing(t *testing.T) {
	c, rt, l := pauseCore(pausePanel("1", "busy", "s1", 11))
	report := c.Survey(t.Context(), []core.Project{prepared(t, project())})
	before, updates := l.State(), l.updates

	c.Pause(t.Context(), report, core.PauseScope{})
	c.Pause(t.Context(), report, core.PauseScope{})

	if l.updates != updates {
		t.Errorf("the pause updated the state %d times, want none", l.updates-updates)
	}
	if after := l.State(); !reflect.DeepEqual(after, before) {
		t.Errorf("state = %+v, want %+v", after, before)
	}
	if got := prompts(rt); len(got["1"]) != 2 {
		t.Errorf("prompts to panel 1 = %v, want one per pause", got["1"])
	}
}

// A stop prompt goes only to an agent that still works when it is typed: the
// survey that chose it can be old, and an agent that shows a dialog since
// would take the Enter for its answer. The row turns to skip, with why nothing
// was typed, and is no failure.
func TestPauseTypesNothingIntoAnAgentBlockedSinceTheSurvey(t *testing.T) {
	c, rt, _ := pauseCore(pausePanel("1", "busy", "s1", 11))
	old := c.Survey(t.Context(), []core.Project{prepared(t, project())})
	rt.Retitle("1", "agent ask")

	rows := c.Pause(t.Context(), old, core.PauseScope{})

	if len(rt.Sent) != 0 {
		t.Fatalf("sent %+v, want nothing typed into a blocked agent", rt.Sent)
	}
	if len(rows) != 1 || rows[0].Verb != core.PauseSkip || rows[0].Err != "" || !strings.Contains(rows[0].Reason, "changed since the survey") {
		t.Errorf("rows = %+v, want s1 skipped, with why nothing was typed and no error", rows)
	}
}
