package tui

import (
	"testing"
	"time"

	"github.com/hk9890/revier/pkg/revier"
)

// paneRow is a pane row for the agent of panel id, in the state given.
func paneRow(id revier.PanelID, s revier.Status) agentRow {
	return agentRow{agentItem: agentItem{agent: revier.AgentView{
		Panel: id,
		Ref:   revier.TargetRef{Host: "rt", ID: "1"},
		State: revier.AgentState{Status: s},
	}}}
}

// The asks for details are not answered in order: an answer older than the
// one the pane holds is dropped, as is one for a project the cursor left. An
// agent an answer has nothing for keeps what it said before.
func TestTheNewestAnswerForTheProjectShownIsTaken(t *testing.T) {
	one := agentKey{host: "rt", id: "1", panel: "1"}
	two := agentKey{host: "rt", id: "1", panel: "2"}
	said := func(text string) revier.AgentDetail { return revier.AgentDetail{Message: text, At: time.Unix(1, 0)} }
	p := agentPane{asked: "demo"}

	p.take(detailsMsg{project: "demo", seq: 2, said: map[agentKey]revier.AgentDetail{one: said("newer"), two: said("two speaks")}})
	if p.take(detailsMsg{project: "demo", seq: 1, said: map[agentKey]revier.AgentDetail{one: said("older")}}) {
		t.Error("an older answer was taken")
	}
	if got := p.detail(one).Message; got != "newer" {
		t.Errorf("after an older answer the pane holds %q, want the newer", got)
	}
	if p.take(detailsMsg{project: "other", seq: 3, said: map[agentKey]revier.AgentDetail{one: said("another project")}}) {
		t.Error("another project's answer was taken")
	}
	if got := p.detail(one).Message; got != "newer" {
		t.Errorf("after another project's answer the pane holds %q, want this project's", got)
	}
	p.take(detailsMsg{project: "demo", seq: 4, said: map[agentKey]revier.AgentDetail{one: {}, two: said("two again")}})
	if got := p.detail(one).Message; got != "newer" {
		t.Errorf("after a read that failed the pane holds %q, want what the agent said before", got)
	}
	if got := p.detail(two).Message; got != "two again" {
		t.Errorf("the other agent holds %q, want its new word", got)
	}
	// A turn read with no message in it: the last message is further back
	// than the probe reads, and still the last, with the time it was said.
	p.take(detailsMsg{project: "demo", seq: 5, said: map[agentKey]revier.AgentDetail{one: {Prompt: "now push it"}}})
	if got := p.detail(one); got.Message != "newer" || !got.At.Equal(time.Unix(1, 0)) || got.Prompt != "now push it" {
		t.Errorf("after a turn with no message the pane holds %+v, want the turn with the message and the time before it", got)
	}
}

// After /clear the transcript names no model until the agent answers, and the
// agent still has the one it was set to.
func TestAReadThatNamesNoModelKeepsTheOneBefore(t *testing.T) {
	one := agentKey{host: "rt", id: "1", panel: "1"}
	p := agentPane{asked: "demo"}
	p.take(detailsMsg{project: "demo", seq: 1, said: map[agentKey]revier.AgentDetail{one: {Message: "done", Model: "Opus 5.5"}}})
	p.take(detailsMsg{project: "demo", seq: 2, said: map[agentKey]revier.AgentDetail{one: {Prompt: "/clear"}}})
	if got := p.detail(one).Model; got != "Opus 5.5" {
		t.Errorf("after a read with no model the pane holds %q, want the one before", got)
	}
	p.take(detailsMsg{project: "demo", seq: 3, said: map[agentKey]revier.AgentDetail{one: {Model: "Opus 5.6"}}})
	if got := p.detail(one).Model; got != "Opus 5.6" {
		t.Errorf("the pane holds %q, want the model read last", got)
	}
}

// A partial answer replaces the details the pane holds, so they are no longer
// the last project's: a return to it waits for its answer again.
func TestAPartialAnswerEndsThePreviousProjectsAnswer(t *testing.T) {
	p := agentPane{asked: "first"}
	p.take(detailsMsg{project: "first", seq: 1})
	p.asked = "second"
	p.take(detailsMsg{project: "second", seq: 2, partial: true})
	if p.answers("first") {
		t.Error("the pane still counts the first project as answered, with the second's details")
	}
}

// The agent the user put the cursor on stays under it, even beside one more
// worth a look.
func TestAgentPaneKeepsTheUsersChoiceOverABetterRankedAgent(t *testing.T) {
	rows := []agentRow{paneRow("1", revier.StatusIdle), paneRow("2", revier.StatusWorking)}
	p := agentPane{answered: "demo"}
	p.pick(keyOf(rows[1].agent))
	if got := p.choose(rows, "demo"); got != 1 {
		t.Errorf("choose = %d, want the user's choice 1", got)
	}
	if !p.settled() {
		t.Error("the pane waits with the user's choice made")
	}
}

// Among equals the pane does not choose before it knows when each spoke.
func TestAgentPaneWaitsAmongEqualsForTheProjectsAnswer(t *testing.T) {
	rows := []agentRow{paneRow("1", revier.StatusIdle), paneRow("2", revier.StatusIdle)}
	p := agentPane{answered: "other"}
	p.choose(rows, "demo")
	if p.settled() {
		t.Error("the pane chose among equals before the project's answer")
	}
	if p.kept != (agentKey{}) {
		t.Errorf("the pane kept %+v before the project's answer", p.kept)
	}
	p.answered = "demo"
	p.choose(rows, "demo")
	if !p.settled() {
		t.Error("the pane still waits with the project answered")
	}
	if p.kept != keyOf(rows[0].agent) {
		t.Errorf("the pane kept %+v, want the agent it chose", p.kept)
	}
}

// A choice among equals made on the bound of partial answers alone is not
// kept: the first complete answer chooses again.
func TestAgentPaneKeepsNoChoiceAmongEqualsAfterAForcedAnswer(t *testing.T) {
	rows := []agentRow{paneRow("1", revier.StatusIdle), paneRow("2", revier.StatusIdle)}
	p := agentPane{answered: "demo", forced: true}
	if got := p.choose(rows, "demo"); got != 0 {
		t.Errorf("choose = %d, want the first agent 0", got)
	}
	if !p.settled() {
		t.Error("the pane waits after a forced answer")
	}
	if p.kept != (agentKey{}) {
		t.Errorf("the pane kept %+v after a forced answer", p.kept)
	}
}

// The agent the pane chose stays chosen while no agent of a better rank
// appears, and gives way to one that does.
func TestAgentPaneKeepsItsChoiceUntilABetterRankedAgent(t *testing.T) {
	rows := []agentRow{paneRow("1", revier.StatusWorking), paneRow("2", revier.StatusWorking)}
	p := agentPane{answered: "demo", kept: keyOf(rows[1].agent)}
	if got := p.choose(rows, "demo"); got != 1 {
		t.Errorf("choose = %d, want the kept agent 1", got)
	}
	rows = append(rows, paneRow("3", revier.StatusIdle))
	if got := p.choose(rows, "demo"); got != 2 {
		t.Errorf("choose = %d, want the better-ranked agent 2", got)
	}
	if p.kept != keyOf(rows[2].agent) {
		t.Errorf("the pane kept %+v, want the better-ranked agent", p.kept)
	}
}
