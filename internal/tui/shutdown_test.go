package tui_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// The shutdown's button is on the sessions screen, not on the surface's bar.
// There it shuts down every project: it plans every project, names the busy
// agent over the button that confirms, saves the session as a shutdown's,
// records the shutdown, closes everything, says what came of it, and quits
// on the next key.
func TestAFullShutdownSavesThenClosesEverything(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	root := emptyState(t)
	m := resize(refreshed(t, c, projects, root), 150, 30)

	if bar := barLine(m); strings.Contains(bar, "shut down") {
		t.Errorf("bar = %q, want no shutdown button on the surface", bar)
	}
	m, _ = press(m, "alt+s")
	m = run(press(m, "alt+q"))
	if sub := lines(m)[2]; !strings.Contains(sub, "Shut down every project?") {
		t.Fatalf("subtitle = %q, want the full shutdown's question", sub)
	}
	// The world's agent waits for an answer, so the confirm says so.
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "1 needs you") || !strings.Contains(body, "Shut down every project anyway") {
		t.Errorf("rows = %q, want the busy agent named on the confirm", body)
	}
	if plan := pane(m); !strings.Contains(plan, "Shutdown plan") || !strings.Contains(plan, "project-01") || !strings.Contains(plan, "home") {
		t.Errorf("pane = %q, want project-01's home in the plan", plan)
	}
	// The plan ends an agent in a turn, so a quick Enter keeps it: the
	// cursor starts on Cancel, as after the recheck.
	if row := selectedRow(t, m); !strings.Contains(row, "Cancel") {
		t.Errorf("row under the cursor = %q, want Cancel", row)
	}

	m, _ = press(m, "up")
	m, cmd := press(m, "enter")
	m = run(m, cmd)
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "Shutdown complete: closed 1 target. It is safe to leave.") || !strings.Contains(body, "saved as session") ||
		!strings.Contains(body, "revier quits") {
		t.Errorf("rows = %q, want the result, the save and the quit", body)
	}
	if left, _ := rt.Instances(t.Context()); len(left) != 0 {
		t.Errorf("instances = %+v, want none", left)
	}
	all, _ := session.List(root)
	if len(all) != 1 || all[0].Reason != session.ReasonShutdown {
		t.Fatalf("sessions = %+v, want the one saved before the close, saved by a shutdown", all)
	}
	if sd := shutDownOnRecord(t, root); sd == nil || sd.Session != all[0].ID {
		t.Errorf("shutdown on record = %+v, want one naming session %s", sd, all[0].ID)
	}
	// The logs key too: a screen opened now would close with the surface.
	for _, k := range []string{"esc", "alt+l"} {
		if _, quit := press(m, k); quit == nil || quit() != tea.Quit() {
			t.Errorf("%s on the result of a full shutdown did not quit", k)
		}
	}
}

// The sessions screen's bar has the save and the shutdown buttons. Its
// shutdown asks about every project and nothing narrower, and Esc goes back
// to the sessions screen.
func TestTheSessionsScreenOpensTheShutdown(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m, _ = press(m, "alt+s")
	if bar := barLine(m); !strings.Contains(bar, "save alt+s") || !strings.Contains(bar, "shut down alt+q") {
		t.Fatalf("bar = %q, want the save and the shutdown buttons", bar)
	}
	m = run(press(m, "alt+q"))
	if got := choices(m); !slices.Equal(got, []string{"1 needs you", "Shut down every project anyway", "Cancel"}) {
		t.Errorf("rows = %q, want every project and Cancel alone", got)
	}
	m, _ = press(m, "esc")
	if bar := barLine(m); !strings.Contains(bar, "Sessions") {
		t.Errorf("bar = %q, want the sessions screen back", bar)
	}
	m, _ = press(m, "esc")
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the surface", bar)
	}
}

// alt+q on a project row asks about that project alone, with its parts as
// rows: all of it, only its agents, only its targets with no agent.
func TestAltQOnAProjectRowAsksAboutItsParts(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m = run(press(m, "alt+q"))
	if sub := lines(m)[2]; !strings.Contains(sub, "Shut down project-01?") {
		t.Errorf("subtitle = %q, want the project's question", sub)
	}
	want := []string{"1 needs you", "Shut down project-01 anyway", "Only its agents anyway", "Only targets with no agent", "Cancel"}
	if got := choices(m); !slices.Equal(got, want) {
		t.Errorf("rows = %q, want %q", got, want)
	}
}

// alt+q on an agent row, in the agent list or in the pane's Agents section,
// closes that agent, and asks first even when the agent is idle, which del
// closes at once. Enter on Cancel closes nothing.
func TestAltQOnAnAgentRowAlwaysAsks(t *testing.T) {
	for _, tc := range []struct {
		name string
		to   func(tui.Model) tui.Model
	}{
		{"agent list", switched},
		{"pane's agents", func(m tui.Model) tui.Model { m, _ = press(m, "tab"); return m }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, _, c, projects := world(t, 2)
			probeOf(c).State = revier.AgentState{Harness: "claude", Status: revier.StatusIdle}
			m := tc.to(resize(refreshed(t, c, projects, emptyState(t)), 150, 30))
			m = run(press(m, "alt+q"))
			if sub := lines(m)[2]; !strings.Contains(sub, "Close claude of project-01?") {
				t.Fatalf("subtitle = %q, want the agent's question", sub)
			}
			if got := choices(m); !slices.Equal(got, []string{"Close", "Cancel"}) {
				t.Errorf("rows = %q, want the agent's close and Cancel", got)
			}
			m, _ = press(m, "down")
			m = run(press(m, "enter"))
			if len(rt.Closed) != 0 || strings.Contains(screen(m), "Close claude of project-01?") {
				t.Errorf("closed %v, screen %q; want nothing closed and the confirm gone", rt.Closed, screen(m))
			}
		})
	}
}

// A click on the agent pane's close button asks as alt+q does.
func TestAClickOnTheCloseButtonAsks(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := switched(resize(refreshed(t, c, projects, emptyState(t)), 150, 30))
	x, y := cellOf(t, m, "close alt+q")
	m, cmd := clickCell(m, x+1, y)
	m = run(m, cmd)
	if sub := lines(m)[2]; !strings.Contains(sub, "Close claude") || !strings.Contains(sub, " of project-01?") {
		t.Errorf("subtitle = %q, want the agent's question", sub)
	}
}

// del and alt+q on one busy agent ask one question with one choice: the
// two keys close it the same way.
func TestDelAndAltQAskTheSameOfAnAgent(t *testing.T) {
	_, _, c, projects := world(t, 2)
	probeOf(c).State.Status = revier.StatusWorking
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, _ = press(m, "tab")

	asked := func(k string) (string, []string) {
		next := run(press(m, k))
		return lines(next)[2], choices(next)
	}
	delSub, delRows := asked("delete")
	altSub, altRows := asked("alt+q")
	if !strings.Contains(delSub, "Close claude") || delSub != altSub || !slices.Equal(delRows, altRows) {
		t.Errorf("del asks %q %q, alt+q asks %q %q; want one question and one choice", delSub, delRows, altSub, altRows)
	}
}

// Where the plan ends an agent in a turn that a pause can ask, the confirm
// offers alt+p, on its red line and in its footer, and alt+p goes from the
// shutdown's confirm to the pause's, for the same agent, project or every
// agent, and closes nothing.
func TestAltPOnABusyShutdownOpensThePauseOfTheSameScope(t *testing.T) {
	for _, tc := range []struct {
		name     string
		to       func(tui.Model) tui.Model
		question string
	}{
		{"project row", func(m tui.Model) tui.Model { return m }, "Pause demo?"},
		{"agent row", switched, "Pause agent of demo?"},
		{"sessions screen", func(m tui.Model) tui.Model { m, _ = press(m, "alt+s"); return m }, "Pause every agent?"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, rt := pauseWorld(t)
			m = run(press(tc.to(m), "alt+q"))
			if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "1 working · alt+p pause first") {
				t.Fatalf("rows = %q, want the pause offered", body)
			}
			if f := footer(m); !strings.Contains(f, "alt+p pause first") {
				t.Errorf("footer = %q, want alt+p", f)
			}
			m, _ = press(m, "alt+p")
			if sub := lines(m)[2]; !strings.Contains(sub, tc.question) {
				t.Errorf("subtitle = %q, want %q", sub, tc.question)
			}
			if len(rt.Closed) != 0 || len(rt.Sent) != 0 {
				t.Errorf("closed %v, sent %+v; want nothing", rt.Closed, rt.Sent)
			}
		})
	}
}

// A footer too narrow for the pause, the way back and the page keys keeps the
// way back: the plan's last line says already that more is below.
func TestANarrowBusyConfirmKeepsTheWayBackInItsFooter(t *testing.T) {
	m, _ := pauseWorld(t)
	m = run(press(resize(m, 80, 9), "alt+q"))
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, theme.Default().Glyphs.More+" more") {
		t.Fatalf("rows = %q, want a plan longer than the screen", body)
	}
	if f := footer(m); !strings.Contains(f, "alt+p pause first") || !strings.Contains(f, "esc back") {
		t.Errorf("footer = %q, want the pause and the way back", f)
	}
}

// On a terminal too short for the busy line, the choices and the plan, the
// row the cursor is on stays in view over the mark, at the start and as it
// moves.
func TestAShortShutdownConfirmKeepsItsCursorInView(t *testing.T) {
	for h := 8; h <= 14; h++ {
		m, _ := pauseWorld(t)
		m = run(press(resize(m, 80, h), "alt+q"))
		for i, k := range []string{"", "up", "up", "up", "down", "down", "down"} {
			if k != "" {
				m, _ = press(m, k)
			}
			if body := strings.Join(rows(m), "\n"); !strings.Contains(body, theme.Default().Glyphs.Cursor) {
				t.Errorf("height %d, press %d %q: rows = %q, want the cursor in them", h, i, k, body)
			}
		}
	}
}

// The busy line counts the agents in the attention colour and offers alt+p
// in the help colour, as every key hint is.
func TestTheBusyLineDrawsItsKeyHintInTheHelpColour(t *testing.T) {
	inColour(t)
	th := theme.Default()
	m, _ := pauseWorld(t)
	m = run(press(m, "alt+q"))

	body := strings.Join(rows(m), "\n")
	for _, want := range []string{th.Attention.Render("working"), th.Help.Render("alt+p"), th.Help.Render("first")} {
		if !strings.Contains(body, want) {
			t.Errorf("rows = %q, want %q in them", body, want)
		}
	}
}

// A busy agent a pause cannot ask, as one that waits for an answer, is still
// counted in red, but the confirm offers no alt+p: its pause would ask
// nothing.
func TestABusyShutdownOffersNoPauseThatAsksNothing(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m = run(press(m, "alt+q"))
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "1 needs you") || strings.Contains(body, "alt+p") {
		t.Errorf("rows = %q, want the busy count and no pause", body)
	}
	if f := footer(m); strings.Contains(f, "alt+p") {
		t.Errorf("footer = %q, want no alt+p", f)
	}
	if m, _ = press(m, "alt+p"); !strings.Contains(lines(m)[2], "Shut down project-01?") {
		t.Errorf("subtitle = %q, want the shutdown's confirm still up", lines(m)[2])
	}
}

// A confirm with nothing to close offers no Enter in its footer.
func TestAShutdownWithNothingToCloseOffersNoEnter(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	open, err := rt.Instances(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, inst := range open {
		rt.Remove(inst.Ref)
	}
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m = run(press(m, "alt+q"))
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "Nothing to close.") {
		t.Fatalf("rows = %q, want nothing to close", body)
	}
	if f := footer(m); strings.Contains(f, "enter") || !strings.Contains(f, "esc back") {
		t.Errorf("footer = %q, want esc back and no enter", f)
	}
}

// A confirm with nothing to close says so once, and speaks of no save. A part
// with nothing to close, whose choices stand, says it in the pane.
func TestAShutdownWithNothingToCloseSaysItOnce(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	if part, _ := press(run(press(m, "alt+q")), "up"); !strings.Contains(pane(part), "nothing to close") {
		t.Errorf("pane = %q of the targets with no agent, want nothing to close", pane(part))
	}
	closeAll(t, rt)
	m = survey(m)
	sessions, _ := press(m, "alt+s")
	for name, confirm := range map[string]tui.Model{"a project": run(press(m, "alt+q")), "every project": run(press(sessions, "alt+q"))} {
		s := strings.ToLower(oneLine(confirm))
		if strings.Count(s, "nothing to close") != 1 || strings.Contains(s, "saved first") || strings.Contains(s, "shutdown plan") {
			t.Errorf("%s:\n%s\nwant it said once that there is nothing to close, and no plan or save", name, screen(confirm))
		}
	}
}

// A full shutdown says what came of it, and quits once the wait is over.
func TestAFullShutdownQuitsAfterItsResult(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	m := fullShutdownPlanned(t, c, projects, root)
	m, cmd := press(m, "enter")
	m, after := deliver(m, cmd)
	if after == nil {
		t.Fatal("the full shutdown's answer returned no command, want the wait before the quit")
	}
	if _, quit := update(m, tui.ShutQuit()); quit == nil || quit() != tea.Quit() {
		t.Error("the end of the wait did not quit")
	}
}

// A full shutdown with a step that did not close keeps its result up until the
// user leaves it, and is on no record: the next start would offer a restore over
// what still runs.
func TestAFullShutdownWithAFailedStepStaysUp(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	rt.CloseErr = errors.New("hc: timeout")
	root := emptyState(t)
	m := fullShutdownPlanned(t, c, projects, root)
	m, cmd := press(m, "enter")
	m, after := deliver(m, cmd)
	if after != nil {
		t.Error("the answer returned a command, want no wait before a quit")
	}
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "1 failed") || strings.Contains(body, "revier quits") {
		t.Errorf("rows = %q, want the failed step and no quit", body)
	}
	if sd := shutDownOnRecord(t, root); sd != nil {
		t.Errorf("shutdown on record = %+v, want none", sd)
	}
	if m, cmd = press(m, "esc"); quits(cmd) || !strings.Contains(barLine(m), "Sessions") {
		t.Errorf("bar = %q after Esc, quit %v; want the sessions screen", barLine(m), quits(cmd))
	}
}

// A full shutdown whose recheck left nothing to close saved and recorded
// nothing, so the surface stays up: the next start would offer no restore.
func TestAFullShutdownThatClosedNothingStaysUp(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	root := emptyState(t)
	m := fullShutdownPlanned(t, c, projects, root)
	rt.InstancesErr = errors.New("socket gone")
	m, cmd := press(m, "enter")
	m, after := deliver(m, cmd)
	if after != nil {
		t.Error("the answer returned a command, want no wait before a quit")
	}
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "nothing was saved") || strings.Contains(body, "revier quits") {
		t.Errorf("rows = %q, want the result and no quit", body)
	}
	if sd := shutDownOnRecord(t, root); sd != nil {
		t.Errorf("shutdown on record = %+v, want none", sd)
	}
}

// A project shutdown of only the targets closes the project's target that
// holds no agent, and keeps the workspace that holds the agent. The pane
// shows the plan of the row under the cursor.
func TestProjectShutdownOfOnlyTargetsKeepsTheAgent(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	projects[1] = withNotes(projects[1])
	notes := rt.Add("notes:project-01", "kitty")
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m = run(press(m, "alt+q"))
	m, _ = press(m, "up")
	if plan := pane(m); !strings.Contains(plan, "notes") || strings.Contains(plan, "home") {
		t.Errorf("pane = %q, want the notes alone in the plan", plan)
	}

	m, cmd := press(m, "enter")
	run(m, cmd)
	if !slices.Equal(rt.Closed, []revier.TargetRef{notes}) {
		t.Errorf("runtime closed %v, want the notes", rt.Closed)
	}
	if left, _ := rt.Instances(t.Context()); len(left) != 1 {
		t.Errorf("instances = %+v, want the workspace kept", left)
	}
}

// The pane shows the plan of the part under the cursor, as it moves across
// the project's rows: all of it, its agents alone, its targets with no agent
// alone.
func TestTheProjectShutdownPaneFollowsTheCursor(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	projects[1] = withNotes(projects[1])
	rt.Add("notes:project-01", "kitty")
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m = run(press(m, "alt+q"))
	for range 3 {
		m, _ = press(m, "up")
	}
	for _, want := range []struct {
		row      string
		has, not []string
	}{
		{"Shut down project-01", []string{"notes", "home"}, nil},
		{"Only its agents", []string{"claude"}, []string{"notes"}},
		{"Only targets with no agent", []string{"notes"}, []string{"home"}},
	} {
		if row := selectedRow(t, m); !strings.Contains(row, want.row) {
			t.Fatalf("row under the cursor = %q, want %q", row, want.row)
		}
		plan := pane(m)
		for _, s := range want.has {
			if !strings.Contains(plan, s) {
				t.Errorf("%s: pane = %q, want %q", want.row, plan, s)
			}
		}
		for _, s := range want.not {
			if strings.Contains(plan, s) {
				t.Errorf("%s: pane = %q, want no %q", want.row, plan, s)
			}
		}
		m, _ = press(m, "down")
	}
}

// A plan that answers for another shutdown is not the plan confirmed: a full
// shutdown's survey that arrives on a project's confirm is dropped.
func TestAStalePlanIsNotShownForAnotherShutdown(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m, _ = press(m, "alt+s")
	m, full := press(m, "alt+q")
	m, _ = press(m, "esc")
	m, _ = press(m, "esc")
	m, project := press(m, "alt+q")

	m = run(m, full)
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "surveying") {
		t.Errorf("rows = %q, want the project's plan still awaited", body)
	}
	m = run(m, project)
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "Shut down project-01 anyway") {
		t.Errorf("rows = %q, want the project's plan", body)
	}
}

// Enter on Cancel, and Esc, close nothing, save nothing, and go back to the
// surface.
func TestCancelAndEscCloseNothing(t *testing.T) {
	for _, keys := range [][]string{{"enter"}, {"esc"}} {
		rt, _, c, projects := world(t, 2)
		root := emptyState(t)
		m := resize(refreshed(t, c, projects, root), 150, 30)
		m = run(press(m, "alt+q"))
		if row := selectedRow(t, m); !strings.Contains(row, "Cancel") {
			t.Fatalf("row under the cursor = %q, want Cancel", row)
		}
		for _, k := range keys {
			m, _ = press(m, k)
		}
		if left, _ := rt.Instances(t.Context()); len(left) != 1 || len(rt.Closed) != 0 {
			t.Errorf("%v: instances = %+v, closed %v; want the workspace kept", keys, left, rt.Closed)
		}
		if all, _ := session.List(root); len(all) != 0 {
			t.Errorf("%v: sessions = %d, want none saved", keys, len(all))
		}
		if bar := barLine(m); !strings.Contains(bar, "sessions s") {
			t.Errorf("%v: bar = %q, want the surface", keys, bar)
		}
	}
}

// A project's shutdown answer starts no survey: the timer's chain shows what
// closed, and a survey started here would be a second chain that never ends.
// It records no shutdown, and the surface stays up.
func TestAProjectShutdownStartsNoSecondSurveyAndStaysUp(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	m := resize(refreshed(t, c, projects, root), 150, 30)

	m = run(press(m, "alt+q"))
	m = toFirstChoice(m)
	m, cmd := press(m, "enter")
	m, after := deliver(m, cmd)
	if after != nil {
		t.Error("the shutdown's answer returned a command, want none: the timer's survey shows the result")
	}
	if sub := lines(m)[2]; !strings.Contains(sub, "project-01 is shut down") {
		t.Errorf("subtitle = %q, want the project said to be shut down", sub)
	}
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "Closed 1 target.") || strings.Contains(body, "safe to leave") || strings.Contains(body, "revier quits") {
		t.Errorf("rows = %q, want the result and no quit", body)
	}
	if sd := shutDownOnRecord(t, root); sd != nil {
		t.Errorf("shutdown on record = %+v, want none for one project", sd)
	}
	if m, _ = press(m, "esc"); !strings.Contains(barLine(m), "sessions s") {
		t.Errorf("bar = %q after Esc on a project's result, want the surface back", barLine(m))
	}
}

// An agent that starts a turn while the confirm is on screen is not closed
// on a plan that showed it idle: the confirm closes nothing, saves nothing,
// and shows the plan again with the agent busy.
func TestConfirmClosesNothingWhenAnAgentTurnedBusy(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	probeOf(c).State = revier.AgentState{Harness: "claude", Status: revier.StatusIdle}
	root := emptyState(t)
	m := fullShutdownPlanned(t, c, projects, root)
	if body := strings.Join(rows(m), "\n"); strings.Contains(body, "anyway") {
		t.Fatalf("rows = %q, want a plan with no busy agent", body)
	}

	probeOf(c).State = revier.AgentState{Harness: "claude", Status: revier.StatusWorking, Activity: "editing"}
	m, cmd := press(m, "enter")
	m = run(m, cmd)
	if left, _ := rt.Instances(t.Context()); len(left) != 1 {
		t.Errorf("instances = %+v, want the workspace still open", left)
	}
	if all, _ := session.List(root); len(all) != 0 {
		t.Errorf("sessions = %d, want no save for a shutdown that closed nothing", len(all))
	}
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "1 working") || !strings.Contains(body, "Shut down every project anyway") {
		t.Errorf("rows = %q, want the plan again with the agent busy", body)
	}
	if plan := pane(m); !strings.Contains(plan, "Shutdown plan") || !strings.Contains(plan, "editing") {
		t.Errorf("pane = %q, want the plan with the agent's current activity", plan)
	}
	if foot := screen(m); !strings.Contains(foot, "an agent turned busy since the plan was shown") {
		t.Errorf("screen = %q, want the reason nothing closed", foot)
	}
	// The cursor is off the close it refused, so the Enter that forces it is
	// aimed and not the second half of a double press.
	if row := selectedRow(t, m); !strings.Contains(row, "Cancel") {
		t.Errorf("row under the cursor = %q, want Cancel", row)
	}

	m, _ = press(m, "up")
	m, cmd = press(m, "enter")
	run(m, cmd)
	if left, _ := rt.Instances(t.Context()); len(left) != 0 {
		t.Errorf("instances = %+v, want the plan shown busy to close on the next confirm", left)
	}
}

// The confirm says what the agents do now: each survey makes its plan again.
// An agent that starts a turn meanwhile is counted, stands in the plan, and
// takes the cursor to Cancel, so an Enter on its way ends no agent the plan did
// not name. Agents that come to rest take the warning away.
func TestAStandingConfirmFollowsTheSurveys(t *testing.T) {
	for _, tc := range []struct {
		name string
		open func(tui.Model) tui.Model
	}{
		{"project", func(m tui.Model) tui.Model { return run(press(m, "alt+q")) }},
		{"every project", func(m tui.Model) tui.Model { m, _ = press(m, "alt+s"); return run(press(m, "alt+q")) }},
		{"del", func(m tui.Model) tui.Model { return run(press(m, "delete")) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, rt := pauseWorld(t, "agent idle")
			m = toFirstChoice(tc.open(m))
			first := selectedRow(t, m)
			if m = survey(m); selectedRow(t, m) != first {
				t.Errorf("row under the cursor = %q after a survey that changed nothing, want %q", selectedRow(t, m), first)
			}

			rt.Retitle("2", "agent busy")
			m = survey(m)
			if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "2 working") || strings.Count(pane(m), "working") != 2 {
				t.Errorf("rows = %q, want both agents counted and in the plan", body)
			}
			if row := selectedRow(t, m); !strings.Contains(row, "Cancel") {
				t.Errorf("row under the cursor = %q, want Cancel", row)
			}

			rt.SetInstancesErr(errors.New("no answer"))
			if m = survey(m); !strings.Contains(strings.Join(rows(m), "\n"), "2 working") {
				t.Errorf("rows = %q after a survey with no answer, want the plan kept", rows(m))
			}
			rt.SetInstancesErr(nil)

			rt.Retitle("1", "agent idle")
			rt.Retitle("2", "agent idle")
			m = survey(m)
			if body := strings.Join(rows(m), "\n"); strings.Contains(body, "working") || strings.Contains(body, "anyway") {
				t.Errorf("rows = %q, want no busy agent left", body)
			}
		})
	}
}

// A survey asked for before the confirm's plan was made is older than the plan,
// and does not replace it.
func TestAConfirmDropsASurveyOlderThanItsPlan(t *testing.T) {
	m, rt := pauseWorld(t)
	rt.Retitle("1", "agent idle")
	older := m.Survey()()
	rt.Retitle("1", "agent busy")
	m = run(press(m, "alt+q"))
	m, _ = update(m, older)
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "1 working") {
		t.Errorf("rows = %q, want the plan's own count kept", body)
	}
}

// A project that closes while its delete is asked about leaves the question
// up: there is nothing left to close, and the delete still runs.
func TestADeleteWhoseProjectClosedStillAsks(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	inFiles(projects)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m = run(press(m, "alt+delete"))
	closeAll(t, rt)
	if m = survey(m); !strings.Contains(strings.Join(rows(m), "\n"), "Close and delete") {
		t.Errorf("rows = %q, want the delete still offered", rows(m))
	}
}

// The session saved before the close is the recheck's survey, not the one
// the plan was drawn from: a workspace the user closed by hand while the
// confirm was on screen is gone, and a restore must not open it again.
func TestTheSaveBeforeTheCloseRecordsWhatIsOpenAtTheConfirm(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	probeOf(c).State = revier.AgentState{Harness: "claude", Status: revier.StatusIdle}
	home := rt.Add("session:project-00", "kitty")
	root := emptyState(t)
	m := fullShutdownPlanned(t, c, projects, root)
	if plan := pane(m); !strings.Contains(plan, "project-00") {
		t.Fatalf("pane = %q, want project-00's home in the plan", plan)
	}

	rt.Remove(home)
	m, cmd := press(m, "enter")
	run(m, cmd)

	all, err := session.List(root)
	if err != nil || len(all) != 1 {
		t.Fatalf("sessions = %+v, %v; want the one saved before the close", all, err)
	}
	if names := savedProjects(all[0]); !slices.Equal(names, []revier.ProjectName{"project-01"}) {
		t.Errorf("saved projects = %v, want project-01 alone: its home was closed by hand", names)
	}
}

// A confirm that forces a busy agent saves from the same fresh survey as any
// other close: forcing says not to refuse, not to work from the listing the
// plan was drawn from.
func TestTheForcedConfirmSavesWhatIsOpenAtTheConfirm(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	home := rt.Add("session:project-00", "kitty")
	root := emptyState(t)
	m := fullShutdownPlanned(t, c, projects, root)
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "1 needs you") || !strings.Contains(body, "Shut down every project anyway") {
		t.Fatalf("rows = %q, want the busy agent named, so the confirm is the force", body)
	}

	rt.Remove(home)
	m, cmd := press(m, "enter")
	run(m, cmd)

	all, err := session.List(root)
	if err != nil || len(all) != 1 {
		t.Fatalf("sessions = %+v, %v; want the one saved before the forced close", all, err)
	}
	if names := savedProjects(all[0]); !slices.Equal(names, []revier.ProjectName{"project-01"}) {
		t.Errorf("saved projects = %v, want project-01 alone: its home was closed by hand", names)
	}
}

// savedProjects names the projects a session recorded.
func savedProjects(s session.Session) []revier.ProjectName {
	var out []revier.ProjectName
	for _, p := range s.Projects {
		out = append(out, p.Name)
	}
	return out
}

// A host that stops answering between the plan and the confirm closes
// nothing of its own: a survey that lists no agent has not shown them idle.
// The result names each step it left and why, and nothing was saved, because
// a shutdown that closes nothing changes nothing to record.
func TestConfirmLeavesOpenWhatTheRecheckCannotRead(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	probeOf(c).State = revier.AgentState{Harness: "claude", Status: revier.StatusIdle}
	root := emptyState(t)
	m := fullShutdownPlanned(t, c, projects, root)

	rt.InstancesErr = errors.New("no server running")
	m, cmd := press(m, "enter")
	m = run(m, cmd)
	rt.InstancesErr = nil
	if left, _ := rt.Instances(t.Context()); len(left) != 1 {
		t.Errorf("instances = %+v, want the workspace still open", left)
	}
	if all, _ := session.List(root); len(all) != 0 {
		t.Errorf("sessions = %d, want no save for a shutdown that closed nothing", len(all))
	}
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "0 targets closed · 1 still open") {
		t.Errorf("rows = %q, want the step left open", body)
	}
	if plan := pane(m); !strings.Contains(plan, "left open: rt does not answer") || strings.Contains(plan, "no server running") {
		t.Errorf("pane = %q, want the reason the step was left once, in words", plan)
	}
}

// A confirm whose agents are as the plan showed them closes the plan.
func TestConfirmWithUnchangedAgentsCloses(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	probeOf(c).State = revier.AgentState{Harness: "claude", Status: revier.StatusIdle}
	root := emptyState(t)
	m := fullShutdownPlanned(t, c, projects, root)

	m, cmd := press(m, "enter")
	m = run(m, cmd)
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "Shutdown complete: closed 1 target. It is safe to leave.") {
		t.Errorf("rows = %q, want the plan closed", body)
	}
	if left, _ := rt.Instances(t.Context()); len(left) != 0 {
		t.Errorf("instances = %+v, want none", left)
	}
}

// A confirm of a plan that already names a busy agent is forced, and is not
// checked again: the agent, busy still in another way, is closed.
func TestForcedConfirmClosesAnAgentStillBusy(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	m := fullShutdownPlanned(t, c, projects, emptyState(t))
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "1 needs you") || !strings.Contains(body, "Shut down every project anyway") {
		t.Fatalf("rows = %q, want the forced confirm", body)
	}

	probeOf(c).State = revier.AgentState{Harness: "claude", Status: revier.StatusWorking, Activity: "editing"}
	m, cmd := press(m, "enter")
	m = run(m, cmd)
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "Shutdown complete: closed 1 target. It is safe to leave.") {
		t.Errorf("rows = %q, want the plan closed", body)
	}
	if left, _ := rt.Instances(t.Context()); len(left) != 0 {
		t.Errorf("instances = %+v, want none", left)
	}
}

// The footer says what Enter does: it shuts down on the rows, goes back on
// Cancel, and does nothing on the result, since nothing is left to choose.
func TestTheShutdownFooterFollowsTheStep(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)

	m = run(press(m, "alt+q"))
	if foot := footer(m); !strings.Contains(foot, "enter back") {
		t.Errorf("footer = %q on Cancel, want enter back", foot)
	}
	// No target without an agent is open, so Enter has nothing to shut down.
	m, _ = press(m, "up")
	if foot := footer(m); strings.Contains(foot, "enter") || !strings.Contains(foot, "choose") {
		t.Errorf("footer = %q on a part with nothing to close, want no enter", foot)
	}
	for range 2 {
		m, _ = press(m, "up")
		if foot := footer(m); !strings.Contains(foot, "enter shut down") {
			t.Errorf("footer = %q on %q, want enter shut down", foot, selectedRow(t, m))
		}
	}
	m = run(press(m, "enter"))
	if foot := footer(m); strings.Contains(foot, "enter") || strings.Contains(foot, "choose") || !strings.Contains(foot, "esc back") {
		t.Errorf("footer = %q on the result, want esc back alone before quit", foot)
	}
}

// With no pane beside the list, the confirm shows the plan under its
// choices: a line a project with the steps that close, and under it each
// agent the close ends in a turn.
func TestANarrowConfirmShowsThePlanUnderTheChoices(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 80, 24)
	m = run(press(m, "alt+q"))
	body := strings.Join(rows(m), "\n")
	for _, want := range []string{"Cancel\n\n project-01: home\n   claude ", "needs you"} {
		if !strings.Contains(body, want) {
			t.Errorf("rows = %q, want %q", body, want)
		}
	}
	if wide := strings.Join(rows(resize(m, 150, 30)), "\n"); strings.Contains(wide, "project-01: home") {
		t.Errorf("rows = %q beside the pane, want the plan in the pane alone", wide)
	}
}

// With no pane, a plan longer than the screen says that more is below, and
// the page keys and the wheel reach its last project. The choices come back
// with the cursor.
func TestANarrowShutdownConfirmScrolls(t *testing.T) {
	rt, _, c, projects := world(t, 40)
	for i, p := range projects[:39] {
		rt.Add("session:"+string(p.Name), "kitty", revier.Panel{ID: revier.PanelID(fmt.Sprintf("sh%d", i)), Kind: revier.PanelShell, Title: "sh"})
	}
	m := resize(refreshed(t, c, projects, emptyState(t)), 80, 24)
	m, _ = press(m, "alt+s")
	m = run(press(m, "alt+q"))
	more := theme.Default().Glyphs.More + " more"
	top := strings.Join(rows(m), "\n")
	if !strings.Contains(top, "Cancel") || strings.Contains(top, "project-39: home") || !strings.Contains(top, more) || !strings.Contains(footer(m), "pgup/pgdown scroll") {
		t.Fatalf("rows = %q, footer = %q; want the choices, a plan cut with %q and the page keys offered", top, footer(m), more)
	}

	if got := strings.Join(rows(wheel(m, 2, tea.MouseWheelDown)), "\n"); got == top {
		t.Errorf("rows = %q after the wheel, want them scrolled", got)
	}
	// Each page starts where the last one ended, so no project is skipped.
	seen := top
	for range 3 {
		m, _ = press(m, "pgdown")
		seen += strings.Join(rows(m), "\n")
	}
	for i := range 40 {
		if name := fmt.Sprintf("project-%02d: home", i); !strings.Contains(seen, name) {
			t.Errorf("no page of the plan shows %s", name)
		}
	}
	if end := strings.Join(rows(m), "\n"); !strings.Contains(end, "project-39: home") || strings.Contains(end, more) {
		t.Errorf("rows = %q, want the end of the plan and no %q", end, more)
	}
	// A survey that arrives under the reader does not move the plan.
	if end := strings.Join(rows(m), "\n"); strings.Join(rows(survey(m)), "\n") != end {
		t.Errorf("a survey moved the plan from %q", end)
	}

	m, _ = press(m, "up")
	if got := strings.Join(rows(m), "\n"); !strings.Contains(got, "Shut down every project") {
		t.Errorf("rows = %q after ↑, want the choices back", got)
	}
}

// A click on the confirm leaves its scroll to the reader, as the wheel does,
// also where nothing is under the pointer: a terminal made shorter then keeps
// the lines in view rather than going to the cursor's row.
func TestAClickOnTheShutdownConfirmHoldsItsScroll(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 80, 20)
	m = run(press(m, "alt+q"))
	if row := selectedRow(t, m); !strings.Contains(row, "Cancel") {
		t.Fatalf("cursor on %q, want Cancel, the last row", row)
	}
	if short := strings.Join(rows(resize(m, 80, 7)), "\n"); !strings.Contains(short, "Cancel") {
		t.Fatalf("rows = %q with no click, want the cursor's row in view", short)
	}
	m = clickAt(m, 40, 17)
	if short := strings.Join(rows(resize(m, 80, 7)), "\n"); strings.Contains(short, "Cancel") {
		t.Errorf("rows = %q after a click, want the top of the confirm still in view", short)
	}
}

// With a runtime that does not answer, the confirm does not say that nothing is
// open, and closes nothing. The next answer brings the plan.
func TestAShutdownWhileTheRuntimeIsSilentClaimsNothing(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	rt.SetInstancesErr(errors.New("socket timed out"))
	m = run(press(m, "alt+q"))
	for range 2 {
		if s := oneLine(m); strings.Contains(strings.ToLower(s), "nothing to close") || strings.Count(s, "rt does not answer, so what is open is unknown") != 2 {
			t.Errorf("confirm:\n%s\nwant that rt does not answer, in the body and in the pane", screen(m))
		}
		if f := footer(m); strings.Contains(f, "enter") || strings.Contains(pane(m), "saved first") {
			t.Errorf("footer = %q, pane = %q, want no enter and no save", f, pane(m))
		}
		m = survey(m)
	}
	rt.SetInstancesErr(nil)
	if s := oneLine(survey(m)); strings.Contains(s, "does not answer") || !strings.Contains(s, "Only its agents") {
		t.Errorf("confirm once rt answers:\n%s\nwant its choices", s)
	}
}

// The line over the choices promises no pause of an agent that the pause skips.
func TestTheBusyLineOffersThePauseForAnyCount(t *testing.T) {
	m, _ := pauseWorld(t, "agent busy", "agent ask")
	m = run(press(m, "alt+q"))
	if body := listColumn(m); !strings.Contains(body, "2 working · 1 needs you · alt+p pause first") {
		t.Errorf("rows = %q, want the busy agents counted and the pause offered", body)
	}
}

// hangingRuntime is a runtime that lists nothing before its caller gives up,
// and keeps how long each caller would wait.
type hangingRuntime struct {
	*hosttest.FakeRuntime
	waits []time.Duration
}

func (h *hangingRuntime) Instances(ctx context.Context) ([]revier.Instance, error) {
	until, _ := ctx.Deadline()
	h.waits = append(h.waits, time.Until(until).Round(time.Second))
	return nil, context.DeadlineExceeded
}

// A confirm asks a runtime that hangs once, and waits for it no longer than a
// refresh of the surface does, before it says that what is open is unknown.
func TestAConfirmWaitsForAHungRuntimeOnceAndNoLongerThanARefresh(t *testing.T) {
	for name, keys := range map[string][]string{
		"project":  {"alt+q"},
		"sessions": {"alt+s", "alt+q"},
		"del":      {"delete"},
	} {
		rt, _, c, projects := world(t, 2)
		m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
		hung := &hangingRuntime{FakeRuntime: rt}
		c.Runtime = hung
		m.Survey()()
		refresh := hung.waits
		hung.waits = nil
		for _, k := range keys {
			m = step(m, k)
		}
		if !slices.Equal(hung.waits, refresh) {
			t.Errorf("%s: waited %v for the runtime, want the %v of a refresh", name, hung.waits, refresh)
		}
		if s := oneLine(m); !strings.Contains(s, "rt does not answer") || strings.Contains(s, "surveying") {
			t.Errorf("%s:\n%s\nwant that rt does not answer", name, screen(m))
		}
	}
}
