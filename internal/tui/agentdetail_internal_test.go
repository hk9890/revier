package tui

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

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

// A probe that failed says why in the log, so the pane names its key.
func TestAnUnknownAgentNamesTheLogsKey(t *testing.T) {
	it := agentItem{
		agent:   revier.AgentView{State: revier.AgentState{Status: revier.StatusUnknown}},
		project: revier.Project{Name: "demo"},
	}
	if got, _ := agentFacts(theme.Default(), it, time.Now(), 80, -1); !strings.Contains(got, logsKey) {
		t.Errorf("facts = %q, want the logs key", got)
	}
}

// The Cache line says in words what the row says in two short columns: the
// same characters, in the colour the row gives the minutes. An agent whose
// cache nothing says has no such line.
func TestTheAgentPaneSaysWhatTheRowsCacheMinutesAre(t *testing.T) {
	th, now := theme.Default(), time.Now()
	for _, tc := range []struct {
		said  revier.AgentDetail
		value string
		style lipgloss.Style
	}{
		{revier.AgentDetail{Context: 91_000, CacheUntil: now.Add(56 * time.Minute)}, "cold in 56m · 91k tokens", th.Path},
		{revier.AgentDetail{Context: 91_000, CacheUntil: now.Add(12 * time.Minute)}, "cold in 12m · 91k tokens", th.Warning},
		{revier.AgentDetail{Context: 91_000, CacheUntil: now.Add(3 * time.Minute)}, "cold in 3m · 91k tokens", th.Expiring},
		{revier.AgentDetail{Context: 91_000, CacheUntil: now.Add(-time.Minute)}, "cold · 91k tokens", th.Path},
		{revier.AgentDetail{CacheUntil: now.Add(3 * time.Minute)}, "cold in 3m", th.Expiring},
		{revier.AgentDetail{Context: 91_000}, "", th.Path},
		{revier.AgentDetail{}, "", th.Path},
	} {
		tc.said.At = now.Add(-time.Minute)
		it := newAgentItem(revier.AgentView{}, revier.Project{Name: "demo"}, tc.said, now)
		facts, _ := agentFacts(th, it, now, 80, -1)
		if tc.value == "" {
			if strings.Contains(facts, "Cache") {
				t.Errorf("facts = %q, want no Cache line for an agent that reports no cache", facts)
			}
			continue
		}
		if want := th.Label.Render("Cache    ") + tc.style.Render(tc.value) + "\n"; !strings.HasSuffix(facts, want) {
			t.Errorf("facts = %q, want them to end in %q", facts, want)
		}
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
