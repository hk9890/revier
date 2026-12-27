package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/ledger"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// An agent that starts empty with a recorded id never got a prompt, so the
// plan says so rather than show the id as a conversation it resumes; one with
// no id recorded needs no word.
func TestAnUnfiledAgentStartsEmptyWithItsReason(t *testing.T) {
	r := core.RestoreResult{
		RestoreStep: core.RestoreStep{Action: core.RestoreLaunch, Resumes: []core.Resume{
			{Harness: "claude", Session: "never-prompted", Unfiled: true}, {Harness: "claude"},
		}},
		Agents: []core.AgentOutcome{core.AgentEmpty, core.AgentEmpty},
	}
	if _, reason := agentOp(theme.Default(), r, 0); reason != "empty: it never got a prompt" {
		t.Errorf("reason with an id = %q, want it never got a prompt", reason)
	}
	if _, reason := agentOp(theme.Default(), r, 1); reason != "" {
		t.Errorf("reason with no id = %q, want none", reason)
	}
}

// A launch a restore writes reaches the surface on its update loop, before
// the next survey: a press on that target in between must find it coming up,
// not launch a second copy.
func TestARestoresLaunchReachesTheSurfaceAtOnce(t *testing.T) {
	root := t.TempDir()
	if err := (&state.State{}).Save(root); err != nil {
		t.Fatal(err)
	}
	written := make(chan struct{}, 1)
	restoring := toldLedger{Ledger: ledger.File{Root: root}, written: written}
	m := bare(Model{stateRoot: root, core: &core.Core{Ledger: ledger.File{Root: root}}})

	restoring.Update(func(st *state.State) bool {
		st.Launched("work", "home", "", time.Now())
		return true
	})
	msg, ok := waitLedger(written)().(ledgerMsg)
	if !ok || !msg.ok {
		t.Fatalf("msg = %+v, want the write said", msg)
	}
	next, again := m.ledgerWritten(msg)
	if p := next.(Model).pending; !p.Pending(time.Now()) || p.Project != "work" || p.Target != "home" {
		t.Errorf("pending = %+v, want the restore's launch", next.(Model).pending)
	}
	if again == nil {
		t.Error("no wait for the restore's next write")
	}

	ref := revier.TargetRef{Host: "rt", ID: "1"}
	restoring.Update(func(st *state.State) bool {
		st.Landed("work", "home", ref)
		return true
	})
	close(written)
	msg = waitLedger(written)().(ledgerMsg)
	next, _ = next.(Model).ledgerWritten(msg)
	if got := next.(Model).bound["work"]["home"]; got != ref {
		t.Errorf("bound = %+v, want the restore's landing", got)
	}
	if msg = waitLedger(written)().(ledgerMsg); msg.ok {
		t.Error("the wait did not end with the restore")
	}
}

// A write while the surface has not yet read the last one's signal does not
// wait for it: the one signal stands for both.
func TestAToldLedgerDoesNotBlockOnAnUnreadWrite(t *testing.T) {
	written := make(chan struct{}, 1)
	l := toldLedger{Ledger: ledger.File{Root: t.TempDir()}, written: written}
	for range 2 {
		l.Update(func(st *state.State) bool {
			st.Launched("work", "home", "", time.Now())
			return true
		})
	}
	if len(written) != 1 {
		t.Errorf("signals = %d, want 1", len(written))
	}
}

// While a save runs, the sessions screen says it saves rather than that no
// session is saved, and the footer names the session the save made.
func TestTheSessionsScreenSaysASaveRunsAndWhatItMade(t *testing.T) {
	m := onTerminal(t, nil, t.TempDir(), 120, 40)
	m.screen, m.sessions.saving = m.sessions, true
	if empty := ansi.Strip(m.sessions.body(m.surface()).text); !strings.Contains(empty, "saving the projects open now") || strings.Contains(empty, "No saved sessions") {
		t.Errorf("empty list = %q, want the save said", empty)
	}
	if !m.anySpins() {
		t.Error("a running save draws no spinner")
	}

	next, _ := m.saved(savedMsg{stored: session.Session{ID: "2026-12-17T08-00-00"}})
	if said := next.(Model).said; said != "saved as session 2026-12-17T08-00-00" {
		t.Errorf("said = %q, want the session the save made", said)
	}
	next, _ = m.saved(savedMsg{stored: session.Session{ID: "2026-12-17T08-00-00", Name: "friday"}})
	if said := next.(Model).said; said != "saved as session friday" {
		t.Errorf("said = %q, want the session by its name", said)
	}
}

// The footer of a restore names the session by its name where it has one, and
// a long one leaves room for what the restore does.
func TestTheFooterOfARestoreNamesTheSession(t *testing.T) {
	for name, want := range map[string]string{
		"":                       " restoring 2026-12-22T10-00-00: surveying",
		"friday":                 " restoring friday: surveying",
		strings.Repeat("x", 128): "x…: surveying",
		"two\nwords  here":       " restoring two words  here: surveying",
		" ":                      " restoring 2026-12-22T10-00-00: surveying",
	} {
		m := onTerminal(t, nil, t.TempDir(), 120, 30)
		stored, _, err := session.Save(m.stateRoot, session.Session{Name: name, At: time.Date(2026, 12, 22, 10, 0, 0, 0, time.Local), Projects: []session.Project{{Name: "demo"}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.sessions.open(m.stateRoot, *m.theme, stored.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := m.sessions.restore(m.surface()); err != nil {
			t.Fatal(err)
		}
		if foot := ansi.Strip(m.footer()); !strings.Contains(foot, want) || !strings.Contains(foot, "ctrl+c cancels") {
			t.Errorf("footer = %q, want %q and the key that cancels", foot, want)
		}
		narrow := ansi.Strip(m.sessions.progressLine(*m.theme, "quits", 50))
		if name == "" && !strings.Contains(narrow, " restoring 2026-12-22T10-00-00") || lipgloss.Width(narrow) > 50 {
			t.Errorf("footer = %q in 50 columns, want the id whole", narrow)
		}
	}
}

// The step a restore runs is read whole under the steps done, on a terminal of
// any height: a launch that hangs is the line left on the screen.
func TestARunningRestoreNamesItsStepWithinThePane(t *testing.T) {
	name := func(i int) revier.ProjectName {
		return revier.ProjectName(fmt.Sprintf("observability-platform-metrics-and-tracing-shard-%02d", i))
	}
	root := t.TempDir()
	var held session.Session
	var done core.Restored
	for i := range 10 {
		held.Projects = append(held.Projects, session.Project{Name: name(i), Targets: []session.Target{{Name: "home"}}})
		done = append(done, core.RestoreResult{RestoreStep: core.RestoreStep{Project: name(i), Target: "home", Action: core.RestoreLaunch}, Ref: revier.TargetRef{Host: "rt", ID: "1"}})
	}
	stored, _, err := session.Save(root, held)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []int{30, 24, 20} {
		m := onTerminal(t, nil, root, 120, h)
		if err := m.sessions.open(root, *m.theme, stored.ID); err != nil {
			t.Fatal(err)
		}
		m.screen, m.sessions.restoring = m.sessions, stored.ID
		for n := 1; n < 10; n++ {
			m.sessions.walk = walk{restored: done[:n], last: core.Progress{Phase: core.PhaseLaunch, N: n + 1, Of: 10, Label: "home", Restored: done[n]}}
			m.syncDetail()
			got := strings.Join(strings.Fields(ansi.Strip(m.detail.View())), "")
			if want := fmt.Sprintf("opening%dof10:%shome", n+1, name(n)); !strings.Contains(strings.ReplaceAll(got, "│", ""), want) {
				t.Errorf("height %d, step %d:\n%s\nwant the step that runs whole", h, n+1, ansi.Strip(m.detail.View()))
			}
		}
	}
}

// A save that could not record every conversation says so in the footer where no
// pane says it: on a terminal too narrow for one, and over any other screen.
func TestASaveWithGapsSaysSoWhereNoPaneDoes(t *testing.T) {
	const whole, gaps = "saved as session 2026-12-17T08-00-00", "saved, but not every conversation: 2026-12-17T08-00-00"
	unnamed := core.SessionGaps{Unnamed: []string{"shop:home:t0"}}
	for what, tc := range map[string]struct {
		width, height int
		gaps          core.SessionGaps
		left          bool
		want          string
	}{
		"narrow":               {80, 24, unnamed, false, gaps},
		"narrow, probe failed": {80, 24, core.SessionGaps{Failed: []error{errors.New("claude: not found")}}, false, gaps},
		"narrow, no gap":       {80, 24, core.SessionGaps{}, false, whole},
		"wide":                 {140, 40, unnamed, false, whole},
		"wide, screen left":    {140, 40, unnamed, true, gaps},
		"wide and short":       {140, 12, unnamed, false, gaps},
	} {
		m := onTerminal(t, nil, t.TempDir(), tc.width, tc.height)
		if !tc.left {
			m.screen = m.sessions
		}
		next, _ := m.saved(savedMsg{stored: session.Session{ID: "2026-12-17T08-00-00"}, gaps: tc.gaps})
		if said := next.(Model).said; said != tc.want {
			t.Errorf("%s: said = %q, want %q", what, said, tc.want)
		}
	}
}
