package core_test

import (
	"context"
	"errors"
	"slices"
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

// pauseCore is the project's home workspace with the panels, read by a probe
// that reads a prompt while it works, over a ledger of its own.
func pauseCore(panels ...revier.Panel) (*core.Core, *hosttest.FakeRuntime, *hosttest.FakeLedger, revier.TargetRef) {
	rt := hosttest.NewRuntime("rt")
	ref := rt.Add("session:revier", "kitty", panels...)
	l := &hosttest.FakeLedger{}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.SessionProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}, Steer: true}}, Ledger: l, Poll: time.Millisecond}
	return c, rt, l, ref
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

func phases(rows []core.PauseRow) map[revier.SessionID]core.PausePhase {
	out := map[revier.SessionID]core.PausePhase{}
	for _, r := range rows {
		out[r.Session] = r.Phase
	}
	return out
}

func pausedOf(l *hosttest.FakeLedger) map[revier.SessionID]state.Paused {
	out := map[revier.SessionID]state.Paused{}
	for _, p := range l.State().Paused {
		out[p.Session] = p
	}
	return out
}

// A pause asks each working agent to stop, once, records an agent that waits
// for the human to be asked later, and leaves an agent at rest alone: a
// shutdown ends no turn of it.
func TestPauseAsksEachWorkingAgentOnce(t *testing.T) {
	c, rt, l, _ := pauseCore(pausePanel("1", "busy", "s1", 11), pausePanel("2", "ask", "s2", 12), pausePanel("3", "idle", "s3", 13))
	p := prepared(t, project())

	rows := c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))

	if got := prompts(rt); !slices.Equal(got["1"], []string{core.StopPrompt}) || len(got) != 1 {
		t.Errorf("prompts = %v, want the stop prompt in panel 1 alone", got)
	}
	paused := pausedOf(l)
	if len(paused) != 2 || !paused["s1"].Asked || paused["s2"].Asked {
		t.Errorf("paused = %+v, want s1 asked and s2 recorded unasked", paused)
	}
	if got := phases(rows); got["s1"] != core.PauseStopping || got["s2"] != core.PauseBlocked || len(got) != 2 {
		t.Errorf("phases = %v, want s1 stopping and s2 blocked", got)
	}
	if core.Ready(rows) {
		t.Error("Ready with an agent working, want not")
	}

	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); len(got["1"]) != 1 {
		t.Errorf("prompts to panel 1 after a second pause = %v, want one", got["1"])
	}
}

// An agent that waited for the human is asked once it works again, in the
// process the pause found it in.
func TestTendAsksABlockedAgentOnceItWorks(t *testing.T) {
	c, rt, l, _ := pauseCore(pausePanel("2", "ask", "s2", 12))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))

	c.Tend(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); len(got) != 0 {
		t.Fatalf("prompts while blocked = %v, want none", got)
	}
	rt.Retitle("2", "agent busy")
	c.Tend(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); !slices.Equal(got["2"], []string{core.StopPrompt}) || !pausedOf(l)["s2"].Asked {
		t.Errorf("prompts = %v, paused %+v; want the stop prompt once it works", got, pausedOf(l))
	}
}

// Every agent stopped, at rest or done, holds no shutdown back.
func TestPauseIsReadyOnceEveryAgentStopped(t *testing.T) {
	c, rt, _, _ := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))

	rt.Retitle("1", "agent done")
	rows := c.PauseRows(c.Survey(t.Context(), []core.Project{p}))
	if got := phases(rows); got["s1"] != core.PauseStopped || !core.Ready(rows) {
		t.Errorf("phases = %v, ready %v; want s1 stopped and ready", got, core.Ready(rows))
	}
}

// A working agent the pause cannot ask is named, with the reason, and holds
// the shutdown back: no conversation to find after the restart, or a harness
// not known to read a prompt while it works.
func TestPauseSkipsAnAgentItCannotAsk(t *testing.T) {
	for name, tc := range map[string]struct {
		session string
		steer   bool
	}{
		"no conversation": {"", true},
		"no steering":     {"s1", false},
	} {
		t.Run(name, func(t *testing.T) {
			c, rt, l, _ := pauseCore(pausePanel("1", "busy", tc.session, 11))
			c.Probes = []revier.AgentProbe{hosttest.SessionProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}, Steer: tc.steer}}
			rows := c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{prepared(t, project())}))
			if len(rt.Sent) != 0 || len(l.State().Paused) != 0 {
				t.Errorf("sent %v, paused %+v; want nothing", rt.Sent, l.State().Paused)
			}
			if len(rows) != 1 || rows[0].Phase != core.PauseSkipped || rows[0].Err == "" || core.Ready(rows) {
				t.Errorf("rows = %+v, want one skipped with its reason, and not ready", rows)
			}
		})
	}
}

// restart is the shutdown and the reboot: the shutdown closes every paused
// agent, and the restore's new workspace holds the conversations in new
// panels.
func restart(c *core.Core, rt *hosttest.FakeRuntime, ref revier.TargetRef, panels ...revier.Panel) {
	shutDown(c)
	rt.Remove(ref)
	rt.Add("session:revier", "kitty", panels...)
}

// shutDown is a close of a step that held every paused agent.
func shutDown(c *core.Core) {
	var agents []revier.AgentView
	for _, p := range c.Ledger.State().Paused {
		agents = append(agents, revier.AgentView{State: revier.AgentState{Session: p.Session}})
	}
	c.ClosedPaused(core.Closed{{CloseStep: core.CloseStep{Agents: agents}}})
}

// A restart brings an asked agent back in another process, which is asked to
// continue once it is at rest, and leaves the pause.
func TestTendAsksARestartedAgentToContinue(t *testing.T) {
	c, rt, l, ref := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))

	rt.Retitle("1", "agent idle")
	c.Tend(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); len(got["1"]) != 1 || len(l.State().Paused) != 1 {
		t.Fatalf("prompts = %v, paused %+v; want no continue before a restart", got, l.State().Paused)
	}

	restart(c, rt, ref, pausePanel("7", "idle", "s1", 71))
	_, continued := c.Tend(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); !slices.Equal(got["7"], []string{core.ContinuePrompt}) {
		t.Errorf("prompts = %v, want the continue prompt in panel 7", got)
	}
	if len(continued) != 1 || len(l.State().Paused) != 0 {
		t.Errorf("continued %+v, paused %+v; want s1 continued and the pause empty", continued, l.State().Paused)
	}
}

// An agent back after the restart that works already, or failed, leaves the
// pause with no message; one that waits for the human, or is not back yet,
// stays in it; one never asked leaves it.
func TestTendLeavesARestartedAgentThatIsNotAtRest(t *testing.T) {
	c, rt, l, ref := pauseCore(pausePanel("1", "busy", "s1", 11), pausePanel("2", "busy", "s2", 12), pausePanel("3", "busy", "s3", 13), pausePanel("4", "busy", "s4", 14), pausePanel("5", "ask", "s5", 15))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))

	restart(c, rt, ref, pausePanel("6", "busy", "s1", 61), pausePanel("7", "error", "s2", 62), pausePanel("8", "ask", "s3", 63), pausePanel("9", "idle", "s5", 65))
	sent := len(rt.Sent)
	c.Tend(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if len(rt.Sent) != sent {
		t.Errorf("sent %v, want nothing more", rt.Sent[sent:])
	}
	paused := pausedOf(l)
	if _, ok := paused["s3"]; !ok || len(paused) != 2 {
		t.Errorf("paused = %+v, want s3 (blocked) and s4 (not back) alone", paused)
	}
	if _, ok := paused["s4"]; !ok {
		t.Errorf("paused = %+v, want s4 kept until it is back", paused)
	}
}

// Resume asks every asked agent at rest to continue, in any process, and
// keeps the one not here.
func TestResumeAsksEveryStoppedAgentToContinue(t *testing.T) {
	c, rt, l, _ := pauseCore(pausePanel("1", "busy", "s1", 11), pausePanel("2", "busy", "s2", 12))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	rt.Retitle("1", "agent idle")
	rt.Retitle("2", "agent ask")

	_, continued := c.Resume(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); !slices.Equal(got["1"], []string{core.StopPrompt, core.ContinuePrompt}) || len(continued) != 1 {
		t.Errorf("prompts = %v, continued %+v; want panel 1 asked to continue", got, continued)
	}
	if paused := pausedOf(l); len(paused) != 1 || !paused["s2"].Asked {
		t.Errorf("paused = %+v, want s2 alone, still blocked", paused)
	}
}

func TestCancelPauseForgetsEveryAgent(t *testing.T) {
	c, rt, l, _ := pauseCore(pausePanel("1", "busy", "s1", 11))
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{prepared(t, project())}))
	sent := len(rt.Sent)
	if n := c.CancelPause(); n != 1 || len(l.State().Paused) != 0 || len(rt.Sent) != sent {
		t.Errorf("CancelPause = %d, paused %+v, sent %d more; want 1, none and nothing", n, l.State().Paused, len(rt.Sent)-sent)
	}
}

// A stop prompt goes only to an agent that still works when it is typed: the
// survey that chose it can be old, and an agent that shows a dialog since
// would take the Enter for its answer. The claim is taken back, so the next
// pause asks it once it works again.
func TestPauseTypesNothingIntoAnAgentBlockedSinceTheSurvey(t *testing.T) {
	c, rt, l, _ := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	old := c.Survey(t.Context(), []core.Project{p})
	rt.Retitle("1", "agent ask")

	rows := c.Pause(t.Context(), old)
	if len(rt.Sent) != 0 {
		t.Fatalf("sent %+v, want nothing typed into a blocked agent", rt.Sent)
	}
	if paused := pausedOf(l); paused["s1"].Asked || paused["s1"].Err == "" || rows[0].Err == "" {
		t.Errorf("paused = %+v, rows %+v; want s1 unasked, with why", paused, rows)
	}

	rt.Retitle("1", "agent busy")
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); !slices.Equal(got["1"], []string{core.StopPrompt}) {
		t.Errorf("prompts = %v, want the stop prompt once it works", got)
	}
}

// An agent reopened in another process before any close ended it gets no
// continue prompt: no restart came between.
func TestTendDoesNotContinueAnAgentReopenedBeforeTheShutdown(t *testing.T) {
	c, rt, l, ref := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))

	rt.Remove(ref)
	rt.Add("session:revier", "kitty", pausePanel("7", "idle", "s1", 71))
	sent := len(rt.Sent)
	rows, continued := c.Tend(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if len(rt.Sent) != sent || len(continued) != 0 || len(l.State().Paused) != 1 {
		t.Errorf("sent %v, continued %+v, paused %+v; want nothing sent and s1 kept", rt.Sent[sent:], continued, l.State().Paused)
	}
	if got := phases(rows); got["s1"] != core.PauseRestarted {
		t.Errorf("phases = %v, want s1 restarted", got)
	}
}

// An agent that starts working after the pause holds the shutdown back as
// not asked, and the next pause asks it.
func TestAnAgentThatStartsWorkingAfterThePauseIsNotAsked(t *testing.T) {
	c, rt, _, _ := pauseCore(pausePanel("1", "busy", "s1", 11), pausePanel("2", "idle", "s2", 12))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	rt.Retitle("1", "agent idle")
	rt.Retitle("2", "agent busy")

	rows := c.PauseRows(c.Survey(t.Context(), []core.Project{p}))
	if got := phases(rows); got["s2"] != core.PauseNotAsked || core.Ready(rows) {
		t.Errorf("phases = %v, ready %v; want s2 not asked and not ready", got, core.Ready(rows))
	}
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); !slices.Equal(got["2"], []string{core.StopPrompt}) {
		t.Errorf("prompts = %v, want s2 asked by the next pause", got)
	}
}

// An asked agent that stopped and was given new work is asked again by a
// pause, and not by a survey's Tend.
func TestAPauseAsksAgainAnAgentThatStoppedAndWorksAgain(t *testing.T) {
	c, rt, _, _ := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	rt.Retitle("1", "agent idle")
	c.Tend(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	rt.Retitle("1", "agent busy")

	c.Tend(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); len(got["1"]) != 1 {
		t.Fatalf("prompts = %v, want no second ask from a tend", got)
	}
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); len(got["1"]) != 2 {
		t.Errorf("prompts = %v, want a second ask from the pause", got)
	}
}

// A paused agent a survey cannot find while a host did not answer may still
// work: it is unknown, and the pause is not ready.
func TestAPausedAgentIsUnknownWhileAHostDoesNotAnswer(t *testing.T) {
	c, rt, _, _ := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	rt.SetInstancesErr(errors.New("socket closed"))

	rows := c.PauseRows(c.Survey(t.Context(), []core.Project{p}))
	if got := phases(rows); got["s1"] != core.PauseUnknown || core.Ready(rows) {
		t.Errorf("phases = %v, ready %v; want s1 unknown and not ready", got, core.Ready(rows))
	}
}

// A continue prompt that typed nothing puts the agent back in the pause, with
// why, for the next Tend to ask.
func TestAContinueThatTypedNothingStaysInThePause(t *testing.T) {
	c, rt, l, ref := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	restart(c, rt, ref, pausePanel("7", "idle", "s1", 71))
	report := c.Survey(t.Context(), []core.Project{p})
	rt.Retitle("7", "agent ask")

	_, continued := c.Tend(t.Context(), report)
	if len(continued) != 1 || continued[0].Err == "" {
		t.Fatalf("continued %+v, want s1 with why it was not asked", continued)
	}
	if paused := pausedOf(l); paused["s1"].Err == "" {
		t.Errorf("paused = %+v, want s1 back in the pause with why", paused)
	}
}

// Resume ends the pause of an agent never asked, also one that waits for an
// answer: no later Tend asks it to stop.
func TestResumeEndsThePauseOfAnAgentNeverAsked(t *testing.T) {
	c, _, l, _ := pauseCore(pausePanel("2", "ask", "s2", 12))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))

	rows, _ := c.Resume(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if len(l.State().Paused) != 0 || len(rows) != 0 {
		t.Errorf("paused %+v, rows %+v; want the pause empty", l.State().Paused, rows)
	}
}

// A pause is kept for a week: an older entry leaves it at the next tend.
func TestAPausedAgentLeavesThePauseAfterAWeek(t *testing.T) {
	c, _, l, _ := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	l.Update(func(st *state.State) bool {
		st.Paused[0].At = st.Paused[0].At.Add(-core.PauseKept - time.Minute)
		return true
	})

	c.Tend(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if len(l.State().Paused) != 0 {
		t.Errorf("paused = %+v, want the week-old entry gone", l.State().Paused)
	}
}

// A paused conversation reopened in another process, with no shutdown
// between, that works there holds the shutdown back as not asked, and the
// next pause asks it there: the old entry names a process no shutdown ends.
func TestAPauseAsksAnAgentReopenedInAnotherProcessThatWorks(t *testing.T) {
	c, rt, l, ref := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	rt.Remove(ref)
	rt.Add("session:revier", "kitty", pausePanel("7", "busy", "s1", 71))
	c.Tend(t.Context(), c.Survey(t.Context(), []core.Project{p}))

	rows := c.PauseRows(c.Survey(t.Context(), []core.Project{p}))
	if got := phases(rows); got["s1"] != core.PauseNotAsked || core.Ready(rows) {
		t.Errorf("phases = %v, ready %v; want s1 not asked and not ready", got, core.Ready(rows))
	}
	rows = c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); !slices.Equal(got["7"], []string{core.StopPrompt}) {
		t.Errorf("prompts = %v, want the stop prompt in panel 7", got)
	}
	if got := pausedOf(l)["s1"]; got.Panel != "7" || got.PID != 71 || !got.Asked {
		t.Errorf("paused s1 = %+v, want it asked in panel 7, pid 71", got)
	}
	if got := phases(rows); got["s1"] != core.PauseStopping {
		t.Errorf("phases = %v, want s1 stopping", got)
	}
}

// A conversation open in two panels is the pause's in the process it found
// it in: that one is asked, whatever panel the survey lists first.
func TestAPauseAsksTheProcessItFoundAConversationIn(t *testing.T) {
	c, rt, _, _ := pauseCore(pausePanel("1", "idle", "s1", 11), pausePanel("2", "busy", "s1", 12))
	p := prepared(t, project())

	rows := c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); !slices.Equal(got["2"], []string{core.StopPrompt}) || len(got) != 1 {
		t.Errorf("prompts = %v, want the stop prompt in panel 2 alone", got)
	}
	if got := phases(rows); got["s1"] != core.PauseStopping || core.Ready(rows) {
		t.Errorf("phases = %v, ready %v; want s1 stopping and not ready", got, core.Ready(rows))
	}
}

// An agent of unknown status that names its conversation hides no paused
// agent: one no panel holds is gone, not unknown.
func TestAnAgentOfUnknownStatusWithAConversationLeavesAGoneAgentGone(t *testing.T) {
	c, rt, _, ref := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	rt.Remove(ref)
	rt.Add("session:revier", "kitty", pausePanel("7", "starting", "s9", 71))

	rows := c.PauseRows(c.Survey(t.Context(), []core.Project{p}))
	if got := phases(rows); got["s1"] != core.PauseGone {
		t.Errorf("phases = %v, want s1 gone", got)
	}
}

// lostLedger is a ledger whose state file takes no write, as on a full disk:
// Update applies the change to the state it returns and loses it.
type lostLedger struct{ *hosttest.FakeLedger }

func (l lostLedger) Update(apply func(*state.State) bool) *state.State {
	st := l.State()
	apply(st)
	return st
}

// A claim a failed save lost types nothing: the next pause, which reads the
// agent unclaimed, would type it a second time.
func TestAPauseTypesNothingItCouldNotSave(t *testing.T) {
	c, rt, l, _ := pauseCore(pausePanel("1", "busy", "s1", 11))
	c.Ledger = lostLedger{l}

	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{prepared(t, project())}))
	if got := prompts(rt); len(got) != 0 {
		t.Errorf("prompts = %v, want none", got)
	}
}

// A continue whose end of the pause a failed save lost types nothing: each
// next Tend would type it again.
func TestATendTypesNoContinueItCouldNotSave(t *testing.T) {
	c, rt, l, ref := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	restart(c, rt, ref, pausePanel("7", "idle", "s1", 71))
	c.Ledger = lostLedger{l}

	_, continued := c.Tend(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); len(got["7"]) != 0 || len(continued) != 0 {
		t.Errorf("prompts = %v, continued %+v; want no continue", got, continued)
	}
}

// A second ask of an agent that stopped and works again, whose save was lost,
// types nothing: the store still reads it stopped, as before the claim.
func TestAPauseTypesNoSecondAskItCouldNotSave(t *testing.T) {
	c, rt, l, _ := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	rt.Retitle("1", "agent idle")
	c.Tend(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	rt.Retitle("1", "agent busy")
	c.Ledger = lostLedger{l}

	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); len(got["1"]) != 1 {
		t.Errorf("prompts = %v, want the first stop prompt alone", got)
	}
}

// A continue by resume, of an entry no shutdown closed, whose save was lost
// types nothing: the next resume would type it again.
func TestAResumeTypesNoContinueItCouldNotSave(t *testing.T) {
	c, rt, l, _ := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	rt.Retitle("1", "agent idle")
	c.Ledger = lostLedger{l}

	_, continued := c.Resume(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := prompts(rt); len(got["1"]) != 1 || len(continued) != 0 {
		t.Errorf("prompts = %v, continued %+v; want no continue", got, continued)
	}
}

// Resume lists an asked agent a restart brought back that waits for an
// answer: it stays in the pause.
func TestResumeListsARestartedAgentThatWaits(t *testing.T) {
	c, rt, _, ref := pauseCore(pausePanel("1", "busy", "s1", 11))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	restart(c, rt, ref, pausePanel("7", "ask", "s1", 71))

	rows, continued := c.Resume(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if got := phases(rows); len(continued) != 0 || len(got) != 1 || got["s1"] != core.PauseNotAsked {
		t.Errorf("rows %+v, continued %+v; want s1 listed, not asked", rows, continued)
	}
}

// A paused conversation at rest in its own panel and working in a second one
// holds the shutdown back: the second panel is skipped, with why.
func TestASecondPanelOfAPausedConversationThatWorksHoldsTheShutdown(t *testing.T) {
	c, rt, _, _ := pauseCore(pausePanel("1", "busy", "s1", 11), pausePanel("2", "idle", "s1", 12))
	p := prepared(t, project())
	c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	rt.Retitle("1", "agent idle")
	rt.Retitle("2", "agent busy")

	rows := c.Pause(t.Context(), c.Survey(t.Context(), []core.Project{p}))
	if core.Ready(rows) || !slices.ContainsFunc(rows, func(r core.PauseRow) bool { return r.Phase == core.PauseSkipped && r.Err != "" }) {
		t.Errorf("rows = %+v, want the second panel skipped with why, and not ready", rows)
	}
}

// A pause cancelled before it ran, as an end of the pause cancels it,
// records and asks nothing.
func TestACancelledPauseRecordsNothing(t *testing.T) {
	c, rt, l, _ := pauseCore(pausePanel("1", "busy", "s1", 11))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	c.Pause(ctx, c.Survey(t.Context(), []core.Project{prepared(t, project())}))
	if len(rt.Sent) != 0 || len(l.State().Paused) != 0 {
		t.Errorf("sent %+v, paused %+v; want nothing", rt.Sent, l.State().Paused)
	}
}
