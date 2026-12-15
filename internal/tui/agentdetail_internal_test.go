package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// An agent is the same agent whatever its instance is titled: a window host
// retitles an instance as the program in it retitles itself.
func TestAnAgentsKeyIgnoresItsInstancesTitle(t *testing.T) {
	a := revier.AgentView{Panel: "1", Ref: revier.TargetRef{Host: "wm", ID: "7", Title: "✳ fixing the tests"}}
	b := a
	b.Ref.Title = "⠏ fixing the tests"
	if keyOf(a) != keyOf(b) {
		t.Errorf("keyOf differs by title: %+v and %+v", keyOf(a), keyOf(b))
	}
	b.Ref.ID = "8"
	if keyOf(a) == keyOf(b) {
		t.Error("keyOf is the same for two instances")
	}
}

// The log of a link's agent is on its host, so its pane names no key here.
func TestALinksUnknownAgentNamesNoLogsKey(t *testing.T) {
	it := agentItem{
		agent:   revier.AgentView{State: revier.AgentState{Status: revier.StatusUnknown}},
		project: revier.Project{Name: "far", Remote: &revier.Link{Host: "box", Project: "far"}},
	}
	if got, _ := agentFacts(theme.Default(), it, time.Now(), 80, -1); strings.Contains(got, logsKey) {
		t.Errorf("facts = %q, want no logs key for a link's agent", got)
	}
	it.project.Remote = nil
	if got, _ := agentFacts(theme.Default(), it, time.Now(), 80, -1); !strings.Contains(got, logsKey) {
		t.Errorf("facts = %q, want the logs key", got)
	}
}

func TestAgoSaysTheLargestWholeUnit(t *testing.T) {
	now := time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		before time.Duration
		want   string
	}{
		{20 * time.Second, "just now"},
		{time.Minute, "1 minute ago"},
		{14 * time.Minute, "14 minutes ago"},
		{90 * time.Minute, "1 hour ago"},
		{5 * time.Hour, "5 hours ago"},
		{50 * time.Hour, "2 days ago"},
	} {
		if got := ago(now, now.Add(-tc.before)); got != tc.want {
			t.Errorf("ago(%v before) = %q, want %q", tc.before, got, tc.want)
		}
	}
}

// A partial answer leaves the agent list's opening choice standing, up to the
// bound the pane waits through: its order does not yet know when each spoke.
func TestAPartialAnswerKeepsTheAgentListsOpeningChoice(t *testing.T) {
	m := bare(Model{pane: agentPane{asked: everyAgent}})
	m.agents.top = true
	for seq := 1; seq < partialAnswers; seq++ {
		m.took(detailsMsg{project: everyAgent, seq: seq, partial: true})
		if !m.agents.top {
			t.Fatalf("partial answer %d ended the opening choice", seq)
		}
	}
	m.took(detailsMsg{project: everyAgent, seq: partialAnswers, partial: true})
	if m.agents.top {
		t.Error("the bound of partial answers did not end the opening choice")
	}
}

// An answer from when the agent list was last open does not end the opening
// choice of the next opening on a partial answer.
func TestAReopenedAgentListWaitsThroughAPartialAnswer(t *testing.T) {
	root := t.TempDir()
	m := New(&core.Core{Ledger: ledger.File{Root: root}}, nil, root, t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	m.pane.asked, m.pane.answered = everyAgent, everyAgent
	next, _ := m.switchList()
	reopened := next.(Model)
	reopened.took(detailsMsg{project: everyAgent, seq: 1, partial: true})
	if !reopened.agents.top {
		t.Error("a partial answer ended the opening choice of a reopened list")
	}
}
