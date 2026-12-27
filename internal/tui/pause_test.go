package tui_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// alt+p opens the confirm for the scope of where it is pressed, and types
// nothing: a project row is its project, an agent row in the agent list or
// in the pane's Agents section that agent, and the sessions screen every
// agent.
func TestAltPOpensTheConfirmOfWhereItIsPressed(t *testing.T) {
	for _, c := range []struct {
		name     string
		to       func(tui.Model) tui.Model
		question string
		choice   string
	}{
		{"project row", func(m tui.Model) tui.Model { return m }, "Pause demo?", "Pause demo"},
		{"agent list", switched, "Pause agent of demo?", "▌ Pause "},
		{"pane's agents", func(m tui.Model) tui.Model { m, _ = press(m, "tab"); return m }, "Pause agent of demo?", "▌ Pause "},
		{"sessions screen", func(m tui.Model) tui.Model { m, _ = press(m, "alt+s"); return m }, "Pause every agent?", "Pause every agent"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, rt := pauseWorld(t)
			m, _ = press(c.to(m), "alt+p")
			s := screen(m)
			for _, want := range []string{c.question, c.choice, "Cancel", "asks 1", "Pause plan", "home:1", core.StopPrompt[:40]} {
				if !strings.Contains(s, want) {
					t.Errorf("screen lacks %q:\n%s", want, s)
				}
			}
			if len(rt.Sent) != 0 {
				t.Errorf("sent %+v, want nothing before Enter", rt.Sent)
			}
		})
	}
}

// The question names the one agent it pauses as the close's does, by its harness,
// what it is on and its project, and asks the same when alt+p leads to it from
// the close confirm. The name follows the survey, since another agent can run in
// the panel by then, and stays while the runtime does not answer.
func TestThePauseOfOneAgentNamesIt(t *testing.T) {
	const asks = `Pause agent "Terraform: move DNS to …" of demo?`
	for _, keys := range [][]string{{"alt+p"}, {"alt+q", "alt+p"}, {"delete", "alt+p"}} {
		m, rt := pauseWorld(t)
		rt.Retitle("1", "agent busy Terraform: move DNS to the new zone")
		m = switched(survey(m))
		for _, k := range keys {
			m = step(m, k)
		}
		if sub := lines(m)[2]; !strings.Contains(sub, asks) {
			t.Errorf("%v: question = %q, want %q", keys, sub, asks)
		}
		if sub := lines(silence(m, rt))[2]; !strings.Contains(sub, asks) {
			t.Errorf("%v: question = %q while the runtime is silent, want %q", keys, sub, asks)
		}
		rt.Retitle("1", `agent busy Fix the "name" column`)
		if sub, now := lines(survey(m))[2], `Pause agent "Fix the "name" column" of demo?`; !strings.Contains(sub, now) {
			t.Errorf("%v: question = %q after a survey, want %q", keys, sub, now)
		}
	}
}

// What an agent said last names it only in its own conversation: with another one
// in the panel, the question has the harness alone. While the pause runs, the
// question stays the one that was asked.
func TestThePauseQuestionQuotesNoOtherConversation(t *testing.T) {
	m, _, probes := listedWorld(t, 200, 40, listed{project: "demo", status: revier.StatusWorking, said: "I moved the DNS zone.", session: "s1"})
	m, _ = press(m, "alt+p")
	if sub := lines(survey(m))[2]; !strings.Contains(sub, `Pause claude "I moved the DNS zone." of demo?`) {
		t.Errorf("question = %q, want what the agent said last", sub)
	}
	probes[0].State.Session = "s2"
	if sub := lines(survey(m))[2]; !strings.Contains(sub, "Pause claude of demo?") {
		t.Errorf("question = %q with another conversation in the panel, want the harness alone", sub)
	}

	m, rt := pauseWorld(t)
	m, _ = press(switched(m), "alt+p")
	m, _ = press(m, "enter")
	rt.Retitle("1", "agent busy Write the changelog")
	if sub := lines(survey(m))[2]; !strings.Contains(sub, "Pause agent of demo?") {
		t.Errorf("question = %q while the pause runs, want the one that was asked", sub)
	}
}

// A question too long for its line cuts the project's name in its middle, and
// then what the agent is on, so it keeps its end, on the pause as on the close.
func TestAQuestionTooLongForItsLineKeepsItsEnd(t *testing.T) {
	const name = "customer-portal-frontend"
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:"+name, "", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "opencode busy Terraform: move DNS to the new zone", PID: 21})
	c := pauseCoreOn(rt, &hosttest.FakeLedger{})
	c.Probes = []revier.AgentProbe{hosttest.SessionProbe{TitleProbe: hosttest.TitleProbe{Harness: "opencode"}, Steer: true}}
	projects := []core.Project{core.PrepareProject(revier.Project{Name: name, Path: t.TempDir(), Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{Launch: []string{"kitty"}, Match: revier.Match{Title: "^session:" + name + "$"}}},
	}})}
	m := refreshed(t, c, projects, t.TempDir())
	question := func(m tui.Model, key string) string {
		sub, _, _ := strings.Cut(lines(step(m, key))[2], "│")
		return strings.TrimSpace(sub)
	}
	if got := question(resize(m, 30, 36), "alt+p"); !strings.HasPrefix(got, "Pause custo") || !strings.HasSuffix(got, "end?") {
		t.Errorf("question = %q for the project, want both ends of its name", got)
	}
	m = switched(m)
	for w := 44; w <= 160; w += 4 {
		for _, key := range []string{"alt+p", "alt+q"} {
			got := question(resize(m, w, 36), key)
			if !strings.Contains(got, ` opencode "Terra`) || !strings.Contains(got, " of cust") || !strings.HasSuffix(got, "end?") {
				t.Errorf("width %d, %s: question = %q, want the agent and both ends of the project's name", w, key, got)
			}
		}
	}
}

// Enter types the stop message into the working agent alone, once, and the
// surface the confirm was opened from comes back and says so. An idle agent
// gets nothing, and a survey after it asks no more: revier keeps no pause.
func TestEnterAsksTheWorkingAgentAlone(t *testing.T) {
	m, rt := pauseWorld(t, "agent idle")
	m, _ = press(m.WithRefresh(time.Millisecond), "alt+p")
	if s := pane(m); !strings.Contains(s, "keep") || !strings.Contains(s, "home:2") {
		t.Errorf("pane = %q, want the idle agent kept", s)
	}

	m, cmd := press(m, "enter")
	m = run(m, cmd)
	if len(rt.Sent) != 2 || rt.Sent[0].Text != core.StopPrompt || rt.Sent[0].Panel != "1" || rt.Sent[1].Panel != "1" {
		t.Fatalf("sent %+v, want the stop prompt and its Enter in panel 1 alone", rt.Sent)
	}
	if s := screen(m); strings.Contains(s, "Pause demo?") || !strings.Contains(footer(m), "asked 1 agent to stop") {
		t.Errorf("screen = %q, want the project list back and the agent asked", s)
	}

	next, cmd := m.Update(m.Survey()())
	run(next.(tui.Model), cmd)
	if len(rt.Sent) != 2 {
		t.Errorf("sent %+v, want no second prompt", rt.Sent)
	}
}

// Esc, and Enter on Cancel, go back and type nothing.
func TestEscAndCancelTypeNothing(t *testing.T) {
	for _, keys := range [][]string{{"esc"}, {"down", "enter"}} {
		m, rt := pauseWorld(t)
		m, _ = press(m, "alt+p")
		for _, k := range keys {
			m, _ = press(m, k)
		}
		if len(rt.Sent) != 0 {
			t.Errorf("%v: sent %+v, want nothing", keys, rt.Sent)
		}
		if s := screen(m); strings.Contains(s, "Pause demo?") {
			t.Errorf("%v: screen = %q, want the confirm gone", keys, s)
		}
	}
}

// A message that does not reach its agent is said as such on the status
// line, and the agent is not counted as asked.
func TestAPauseThatFailsSaysItCouldNotAsk(t *testing.T) {
	m, rt := pauseWorld(t)
	rt.SendErr = errors.New("the panel is gone")
	m, _ = press(m, "alt+p")
	m = run(press(m, "enter"))
	if f := footer(m); !strings.Contains(f, "asked 0 agents to stop") || !strings.Contains(f, "could not ask demo:home:1: the panel is gone") {
		t.Errorf("footer = %q, want the agent it could not ask", f)
	}
}

// An agent that moved on since the survey gets nothing typed, and is no
// failure: it is not counted as asked, and nothing says it could not be.
func TestAPauseOfAnAgentThatMovedOnIsNoFailure(t *testing.T) {
	m, rt := pauseWorld(t)
	m, _ = press(m, "alt+p")
	rt.Retitle("1", "agent idle")
	m = run(press(m, "enter"))
	if len(rt.Sent) != 0 {
		t.Errorf("sent %+v, want nothing", rt.Sent)
	}
	if f := footer(m); !strings.Contains(f, "no agent to ask") || strings.Contains(f, "could not ask") {
		t.Errorf("footer = %q, want no agent asked and no failure", f)
	}
}

// A skipped agent is on the plan with why the pause does not ask it.
func TestThePausePlanSaysWhyItSkipsAnAgent(t *testing.T) {
	m, _ := pauseWorld(t, "agent ask")
	m, _ = press(m, "alt+p")
	if s := pane(m); !strings.Contains(s, "skip") || !strings.Contains(s, "it waits for you: answer it first") {
		t.Errorf("pane = %q, want the waiting agent skipped with its reason", s)
	}
	if s := screen(m); !strings.Contains(s, "asks 1 · 1 you stop yourself") {
		t.Errorf("screen = %q, want the skip counted", s)
	}
}

// The plan's first column says what the pause does to each agent: ask, skip, or
// keep for one out of a turn, a failed one too. "asks" over the choices counts
// the rows that say ask.
func TestThePausePlanSaysWhatItDoesToEachAgent(t *testing.T) {
	m, _ := pauseWorld(t, "agent ask", "agent idle", "agent error", "agent busy")
	m, _ = press(m, "alt+p")
	var ops []string
	for _, line := range strings.Split(pane(m), "\n") {
		if f := strings.Fields(line); len(f) > 2 && strings.HasPrefix(f[2], "home:") {
			ops = append(ops, f[1]+" "+f[2])
		}
	}
	if want := []string{"ask home:1", "skip home:2", "keep home:3", "keep home:4", "ask home:5"}; !slices.Equal(ops, want) {
		t.Errorf("plan = %q, want %q in:\n%s", ops, want, pane(m))
	}
	if s := screen(m); !strings.Contains(s, "asks 2 ·") {
		t.Errorf("screen = %q, want the two agents it asks counted", s)
	}
}

// A plan that asks no agent offers no pause: the cursor starts on Cancel and
// ↑ does not leave it, so the footer offers no pause and no choice, and Enter
// goes back with nothing typed.
func TestAPlanThatAsksNoAgentStartsOnCancel(t *testing.T) {
	m, rt := pauseWorld(t)
	rt.Retitle("1", "agent idle")
	m = survey(m)
	m, _ = press(m, "alt+p")
	m, _ = press(m, "up")
	if s := screen(m); !strings.Contains(s, "nothing to ask") {
		t.Errorf("screen = %q, want nothing to ask", s)
	}
	if f := footer(m); strings.Contains(f, "enter pause") || strings.Contains(f, "choose") || !strings.Contains(f, "enter back") {
		t.Errorf("footer = %q, want Enter to go back and no pause or choice offered", f)
	}
	m, _ = press(m, "enter")
	if len(rt.Sent) != 0 || strings.Contains(screen(m), "Pause demo?") {
		t.Errorf("sent %+v, screen %q; want nothing sent and the confirm gone", rt.Sent, screen(m))
	}
}

// The footers name what alt+p and alt+q act on.
func TestTheFootersNameWhatThePauseActsOn(t *testing.T) {
	m, _ := pauseWorld(t)
	m = resize(m, 400, 40)
	if f := footer(m); !strings.Contains(f, "alt+p pause project") || !strings.Contains(f, "alt+q shut down project") {
		t.Errorf("project list footer = %q", f)
	}
	if f := footer(switched(m)); !strings.Contains(f, "alt+p pause agent") || !strings.Contains(f, "alt+q close agent") {
		t.Errorf("agent list footer = %q", f)
	}
	sessions, _ := press(m, "alt+s")
	if f := footer(sessions); !strings.Contains(f, "alt+p pause all") || !strings.Contains(f, "alt+q shut down all") {
		t.Errorf("sessions footer = %q", f)
	}
}

// A click on the agent pane's pause button opens the confirm for the agent,
// as alt+p does, and types nothing.
func TestAClickOnThePauseButtonOpensTheConfirm(t *testing.T) {
	m, rt := pauseWorld(t)
	m = switched(m)
	x, y := cellOf(t, m, "pause alt+p")
	m = clickAt(m, x+1, y)
	if s := screen(m); !strings.Contains(s, "Pause agent of demo?") || len(rt.Sent) != 0 {
		t.Errorf("screen = %q, sent %+v; want the agent's confirm and nothing sent", s, rt.Sent)
	}
}

// The pause button of an agent a pause asks nothing is dim, and the pane
// adds no line for it: the confirm the button opens says why.
func TestThePauseButtonOfAnAgentItCannotAskIsDim(t *testing.T) {
	inColour(t)
	m, rt := pauseWorld(t)
	m = switched(m)
	working := drawn(m)
	rt.Retitle("1", "agent idle")
	m = survey(m)
	pauseLine := func(s string) string {
		for _, line := range strings.Split(s, "\n") {
			if strings.Contains(ansi.Strip(line), "pause alt+p") {
				return line
			}
		}
		t.Fatalf("no pause button in:\n%s", s)
		return ""
	}
	if pauseLine(drawn(m)) == pauseLine(working) {
		t.Error("the pause button of an idle agent is drawn as a working agent's is")
	}
	// Its key is no brighter than another button's.
	th := theme.Default()
	if want := th.NameDim.Render(" pause ") + th.Help.Render("alt+p "); !strings.Contains(pauseLine(drawn(m)), want) {
		t.Errorf("the button = %q, want the word alone dimmed, %q", pauseLine(drawn(m)), want)
	}
	if s := pane(m); strings.Contains(s, "pause:") {
		t.Errorf("pane = %q, want no line about the pause", s)
	}
	m, _ = press(m, "alt+p")
	if s := pane(m); !strings.Contains(s, "keep") {
		t.Errorf("confirm pane = %q, want the idle agent kept as it is", s)
	}
}

// ctrl+c quits from the confirm, as its footer says.
func TestCtrlCQuitsFromThePauseConfirm(t *testing.T) {
	m, _ := pauseWorld(t)
	m, _ = press(m, "alt+p")
	if _, cmd := send(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); cmd == nil || cmd() != (tea.QuitMsg{}) {
		t.Error("ctrl+c on the pause confirm did not quit")
	}
}

// A quit while the pause runs waits for it: the surface's end would cut the wait
// for the text to show, and leave the message unsent. A second one quits at once.
func TestAQuitWhileThePauseRunsWaitsForIt(t *testing.T) {
	ctrlC := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	for _, over := range []string{"", "alt+l"} {
		m, _ := pauseWorld(t)
		m, _ = press(m, "alt+p")
		m, asks := press(m, "enter")
		if over != "" {
			m, _ = press(m, over)
		}
		m, cmd := send(m, ctrlC)
		if cmd != nil || !strings.Contains(footer(m), "then quitting") {
			t.Fatalf("over %q, the first ctrl+c: quits = %v, screen %q; want it to wait and to say so", over, cmd != nil, screen(m))
		}
		if _, cmd := send(m, ctrlC); cmd == nil || cmd() != (tea.QuitMsg{}) {
			t.Errorf("over %q, the second ctrl+c did not quit", over)
		}
		if _, cmd := deliver(m, asks); cmd == nil || cmd() != (tea.QuitMsg{}) {
			t.Errorf("over %q, the end of the pause did not quit", over)
		}
	}
}

// A popup that cannot hide quits, but only once a pause started before the
// hide answered has ended, as a quit by its key does.
func TestAHideThatFailsWaitsForThePauseThatRuns(t *testing.T) {
	m, _ := pauseWorld(t) // no window host: the hide fails
	m, hide := press(m.WithPopup(), "esc")
	m, _ = press(m, "alt+p")
	m, asks := press(m, "enter")

	m, cmd := deliver(m, hide)
	if cmd != nil || !strings.Contains(screen(m), "then quitting") {
		t.Fatalf("the failed hide: command = %v, screen %q; want it to wait and to say so", cmd != nil, screen(m))
	}
	if _, cmd := deliver(m, asks); cmd == nil || cmd() != (tea.QuitMsg{}) {
		t.Error("the end of the pause did not quit")
	}
}

// A raise with a shutdown on record leaves a pause that runs on the screen:
// over it, the start dialog would lead to a second pause, which the first
// one's answer closes. The next raise after the pause offers the dialog.
func TestARaiseKeepsAPauseThatRuns(t *testing.T) {
	rt, l, projects := pauseSurface(t)
	m := resize(refreshed(t, pauseCoreOn(rt, l), projects(), t.TempDir()), 200, 40)
	m, _ = press(m, "alt+p")
	m, asks := press(m, "enter")
	l.Stored.MarkShutDown(time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), "")

	m = m.Raised()
	if s := screen(m); !strings.Contains(s, "asking 1 agent to stop") {
		t.Fatalf("screen = %q after the raise, want the pause that runs", s)
	}
	m = run(m, asks)
	if s := screen(m.Raised()); !strings.Contains(s, "revier was shut down at 2026-09-15 18:30.") {
		t.Errorf("screen = %q after the next raise, want the start dialog", s)
	}
}

// Before the first survey the confirm has no plan, and Enter types nothing;
// the survey draws the plan under it.
func TestTheConfirmBeforeTheFirstSurveyWaitsForIt(t *testing.T) {
	rt, l, projects := pauseSurface(t)
	m, _ := clocked(tui.NewWithoutWaits(pauseCoreOn(rt, l), projects(), t.TempDir(), configHome(), &config.Config{}, time.Millisecond, theme.Default(), "").StaticCursors())
	m, _ = press(m, "alt+p")
	m, _ = press(m, "enter")
	if s := screen(m); !strings.Contains(s, "surveying") || len(rt.Sent) != 0 {
		t.Fatalf("screen = %q, sent %+v; want the survey waited for and nothing sent", s, rt.Sent)
	}
	next, _ := m.Update(m.Survey()())
	if s := screen(next.(tui.Model)); !strings.Contains(s, "asks 1") {
		t.Errorf("screen = %q, want the plan of the first survey", s)
	}
}

// On a terminal with no pane the plan goes under the choices, and a body
// longer than the screen scrolls with the wheel and the page keys.
func TestANarrowPauseConfirmScrolls(t *testing.T) {
	m, _ := pauseWorld(t, "agent idle", "agent idle", "agent idle", "agent idle", "agent idle", "agent idle")
	m, _ = press(resize(m, 80, 14), "alt+p")
	top := strings.Join(rows(m), "\n")
	more := theme.Default().Glyphs.More + " more"
	if !strings.Contains(top, "Cancel") || !strings.HasSuffix(strings.TrimSpace(strings.TrimSuffix(top, footer(m))), more) || !strings.Contains(footer(m), "pgup/pgdown") {
		t.Fatalf("rows = %q, footer = %q; want the choices on top, %q on the last line and the page keys offered", top, footer(m), more)
	}
	if got := strings.Join(rows(wheel(m, 2, tea.MouseWheelDown)), "\n"); got == top {
		t.Errorf("rows = %q after the wheel, want them scrolled", got)
	}
	m, _ = press(m, "pgdown")
	if got := strings.Join(rows(m), "\n"); got == top {
		t.Errorf("rows = %q after pgdown, want them scrolled", got)
	}
	for range 5 {
		m, _ = press(m, "pgdown")
	}
	if got := strings.Join(rows(m), "\n"); strings.Contains(got, more) || !strings.Contains(got, lastWord(core.StopPrompt)) {
		t.Errorf("rows = %q at the end, want the end of the message and no %q", got, more)
	}
	if got := strings.Join(rows(resize(m, 80, 40)), "\n"); strings.Contains(got, more) {
		t.Errorf("rows = %q on a tall terminal, want no %q", got, more)
	}

	// The plan stays while the pause runs, and scrolls too.
	m, asks := press(resize(m, 80, 14), "enter")
	if asks != nil || !strings.Contains(strings.Join(rows(m), "\n"), "Pause demo") {
		t.Fatalf("rows = %q after Enter on a choice scrolled away, want it shown and nothing asked", rows(m))
	}
	m, asks = press(m, "enter")
	if asks == nil || !strings.Contains(footer(m), "pgup/pgdown") {
		t.Fatalf("footer = %q while the pause runs, want the page keys", footer(m))
	}
	at := strings.Join(rows(m), "\n")
	if !strings.Contains(at, "asking 1 agent to stop") {
		t.Errorf("rows = %q once the pause runs, want its line in view", at)
	}
	if m, _ = press(m, "pgdown"); strings.Join(rows(m), "\n") == at {
		t.Errorf("rows = %q after pgdown while the pause runs, want them scrolled", at)
	}
}

// lastWord is the last word of text, which no wrap breaks.
func lastWord(text string) string {
	words := strings.Fields(text)
	return words[len(words)-1]
}

// While the runtime does not answer, which agents run is not known: the
// confirm asks none, and does not say that none runs.
func TestAPauseWhileTheRuntimeIsSilentClaimsNoAgentIsGone(t *testing.T) {
	m, rt := pauseWorld(t)
	rt.SetInstancesErr(errors.New("socket timed out"))
	m, _ = press(survey(m), "alt+p")
	if p := pane(m); strings.Contains(p, "no agent of demo runs") || !strings.Contains(p, "rt does not answer") {
		t.Errorf("pane = %q, want that rt does not answer", p)
	}
}

// ↓ scrolls a plan that asks no agent, as ↑ does: the cursor has no row to go to.
func TestDownScrollsAPauseThatAsksNothing(t *testing.T) {
	m, rt := pauseWorld(t, "agent idle", "agent idle", "agent idle", "agent idle", "agent idle", "agent idle")
	rt.Retitle("1", "agent idle")
	m, _ = press(survey(resize(m, 80, 12)), "alt+p")
	m, _ = press(m, "pgdown")
	at := strings.Join(rows(m), "\n")
	m, _ = press(m, "up")
	if m, _ = press(m, "down"); strings.Join(rows(m), "\n") != at {
		t.Errorf("rows = %q after ↑ and ↓, want the plan where it was: %q", rows(m), at)
	}
}

// On a terminal too short for the choices, the one the cursor is on stays in
// view over the line that says more is below.
func TestAShortPauseConfirmKeepsItsCursorInView(t *testing.T) {
	for h := 8; h <= 14; h++ {
		for _, title := range []string{"agent busy", "agent idle"} {
			m, rt := pauseWorld(t)
			rt.Retitle("1", title)
			m, _ = press(survey(resize(m, 80, h)), "alt+p")
			for i, k := range []string{"", "down", "up", "pgdown", "down"} {
				if k != "" {
					m, _ = press(m, k)
				}
				// Every key scrolls a plan that locks the cursor on Cancel.
				scrolls := k == "pgdown" || k != "" && title == "agent idle"
				if body := strings.Join(rows(m), "\n"); !scrolls && !strings.Contains(body, theme.Default().Glyphs.Cursor) {
					t.Errorf("height %d, %s, press %d %q: rows = %q, want the cursor in them", h, title, i, k, body)
				}
			}
		}
	}
}
