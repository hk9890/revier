package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

func TestAWorkingAgentsGlyphMovesOnEachSpin(t *testing.T) {
	m := spinModel(t, revier.StatusWorking)
	before := m.spun().Glyphs.Working
	next, cmd := m.update(spinMsg{})
	if cmd == nil {
		t.Fatal("spin with an agent working scheduled no next frame")
	}
	if after := next.(Model).spun().Glyphs.Working; after == before {
		t.Errorf("working glyph stayed %q after a spin", after)
	}
	if next.(Model).theme.Glyphs.Working != theme.Default().Glyphs.Working {
		t.Error("the spin changed the theme's own working glyph, which the header count draws")
	}
}

func TestTheSpinnerStopsWhenNothingWorks(t *testing.T) {
	next, cmd := spinModel(t, revier.StatusIdle).update(spinMsg{})
	if cmd != nil {
		t.Error("spin with no agent working scheduled another frame")
	}
	if next.(Model).spinning {
		t.Error("spinner still marked running, so no survey would start it again")
	}
}

// A frame redraws nothing when no row on the screen and not the pane shows a
// working agent: eight times a second, a rebuild of every row for a glyph
// nobody can see is the whole cost of the spinner.
func TestASpinUnderADialogRedrawsNothing(t *testing.T) {
	m := spinModel(t, revier.StatusWorking)
	m.screen = helpScreen{}
	m.body.SetWidth(40)
	m.body.SetHeight(5)
	m.body.SetContent("left as it was")
	next, _ := m.Update(spinMsg{})
	if got := next.(Model).body.View(); !strings.Contains(got, "left as it was") {
		t.Errorf("body = %q, want it not rebuilt for a frame no row shows", got)
	}
}

// The glyph beside a working agent turns in the plan of a pause and of a close,
// beside the list and under the choices, and while the pause asks.
func TestAPlanTurnsTheGlyphOfAWorkingAgent(t *testing.T) {
	for _, size := range [][2]int{{140, 40}, {80, 24}} {
		for name, keys := range map[string][]tea.KeyPressMsg{
			"pause":  {{Code: 'p', Mod: tea.ModAlt}},
			"asking": {{Code: 'p', Mod: tea.ModAlt}, {Code: tea.KeyEnter}},
			"close":  {{Code: tea.KeyDelete}},
		} {
			sf, rt := agentSurface(t, "agent busy")
			m := NewWithoutWaits(sf.core, sf.projects, sf.stateRoot, t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
			feed := func(msg tea.Msg) tea.Cmd {
				next, cmd := m.Update(msg)
				m = next.(Model)
				return cmd
			}
			feed(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			feed(m.Survey()())
			for _, k := range keys {
				if cmd := feed(k); name == "close" {
					feed(cmd())
				}
			}
			if name == "asking" {
				// The agent stops before the pause has answered.
				rt.Retitle("1", "agent idle")
				feed(m.Survey()())
			}
			plan := func() string {
				for _, line := range strings.Split(ansi.Strip(m.View().Content), "\n") {
					if strings.Contains(line, " working  ") || strings.HasSuffix(strings.TrimSpace(line), " working") {
						return line
					}
				}
				t.Fatalf("%s at %v: no working agent in\n%s", name, size, ansi.Strip(m.View().Content))
				return ""
			}
			first := plan()
			if feed(spinMsg{}) == nil {
				t.Errorf("%s at %v: a spin scheduled no next frame", name, size)
			}
			second := plan()
			feed(spinMsg{})
			if third := plan(); first == second || second == third {
				t.Errorf("%s at %v: the plan stood still at a spin: %q", name, size, first)
			}
		}
	}
}

// The glyph of a working agent turns in the restore plan too, on the sessions
// screen and on the restore confirm. The pane of the name step holds no agent,
// and is left alone.
func TestARestorePlanTurnsTheGlyphOfAWorkingAgent(t *testing.T) {
	sf, _ := agentSurface(t, "agent busy")
	if _, _, err := session.Save(sf.stateRoot, session.Session{At: time.Now(), Projects: []session.Project{
		{Name: "demo", Targets: []session.Target{{Name: "home", Agents: []session.Agent{{Harness: "agent"}}}}},
	}}); err != nil {
		t.Fatal(err)
	}
	m := NewWithoutWaits(sf.core, sf.projects, sf.stateRoot, t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	feed := func(msg tea.Msg) {
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	feed(tea.WindowSizeMsg{Width: 140, Height: 40})
	feed(m.Survey()())
	altS := tea.KeyPressMsg{Code: 's', Mod: tea.ModAlt}
	feed(altS)
	for _, k := range []tea.KeyPressMsg{{}, {Code: tea.KeyEnter}} {
		if k.Code != 0 {
			feed(k)
		}
		before := ansi.Strip(m.detail.View())
		if !strings.Contains(before, "working") {
			t.Fatalf("pane:\n%s\nwant the working agent in the restore plan", before)
		}
		feed(spinMsg{})
		if after := ansi.Strip(m.detail.View()); after == before {
			t.Errorf("%T: the restore plan stood still at a spin", m.screen)
		}
		// A frame draws the plan as it was made: the plan reads the disk.
		made := m.sessions.plan
		m.sessions.plan = nil
		if feed(spinMsg{}); m.sessions.plan != nil {
			t.Errorf("%T: a spin made the restore plan again", m.screen)
		}
		m.sessions.plan = made
	}

	feed(tea.KeyPressMsg{Code: tea.KeyEscape})
	feed(altS)
	m.detail.SetContent("left as it was")
	if feed(spinMsg{}); !strings.Contains(m.detail.View(), "left as it was") {
		t.Error("a spin rebuilt the pane of the name step")
	}
}
