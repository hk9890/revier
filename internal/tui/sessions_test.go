package tui_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// The sessions button is on the bar with its key, and the screen it opens
// lists the saved sessions newest first, each with its name and, at the
// row's right end, what it holds. An agent with no conversation is still one
// of the agents counted.
func TestAltSListsTheSavedSessionsNewestFirst(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	older := saved(t, root, "before-reboot", 10, homeOf("project-00"), homeOf("project-01"))
	// Saved in the same second as the older one, so its id carries a suffix.
	// Its agents name no conversation, and the pane counts them all the same.
	agents := homeOf("project-00")
	agents.Targets[0].Agents = []session.Agent{{Harness: "claude"}, {Harness: "claude"}}
	newer := saved(t, root, "", 10, agents)
	m := resize(refreshed(t, c, projects, root), 150, 30)

	if bar := barLine(m); !strings.Contains(bar, "alt+ ") || !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the sessions button and its key", bar)
	}
	m, _ = press(m, "alt+s")
	if bar := barLine(m); !strings.Contains(bar, "Sessions") || !strings.Contains(bar, "save alt+s") {
		t.Errorf("top line = %q, want the screen's name and its save button", bar)
	}
	if rule := ruleLine(m); !strings.Contains(rule, "2 sessions") {
		t.Errorf("rule = %q, want 2 sessions", rule)
	}
	body := rows(m)
	if !strings.Contains(body[0], newer.ID) || !strings.Contains(body[1], older.ID) {
		t.Fatalf("rows = %q, want the newer session first", body)
	}
	for i, holds := range []string{"1 project · 2 agents", "2 projects · 0 agents"} {
		list, _, _ := strings.Cut(body[i], "│")
		if !strings.HasSuffix(strings.TrimSpace(list), holds) {
			t.Errorf("row = %q, want %q at its right end", body[i], holds)
		}
	}
	if !strings.Contains(body[1], "before-reboot") {
		t.Errorf("row = %q, want the name", body[1])
	}
	// Why a session was saved is a column after the name: it starts in one
	// place on every row, named or not. A session with no reason, as a file
	// from before reasons were saved is, reads unknown there.
	if a, b := column(body[0], "unknown"), column(body[1], "unknown"); a < 0 || a != b || column(body[1], "before-reboot") > b {
		t.Errorf("rows = %q, want both reasons, aligned after the name, at %d and %d", body[:2], a, b)
	}
	if holds := pane(m); !strings.Contains(holds, "1 project · 1 target · 2 agents") {
		t.Errorf("pane = %q, want the counts of the session under the cursor", holds)
	}

	m, _ = press(m, "esc")
	if bar := barLine(m); !strings.Contains(bar, "new") {
		t.Errorf("top line = %q after esc, want the surface's bar", bar)
	}
}

// Every session shows why it was saved in one column, a session with a name
// and one with none alike: in the name column, an unnamed session's reason
// read as its name.
func TestTheSessionsScreenShowsWhyEachSessionWasSavedInOneColumn(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	for minute, s := range []session.Session{
		{Reason: session.ReasonSaved, Name: "kept"}, {Reason: session.ReasonProjectClosed}, {Reason: session.ReasonShutdown},
	} {
		s.At, s.Projects = time.Date(2026, 9, 15, 18, minute, 0, 0, time.Local), []session.Project{homeOf("project-00")}
		if _, _, err := session.Save(root, s); err != nil {
			t.Fatal(err)
		}
	}
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")
	body := rows(m)
	at := column(body[2], "saved by hand")
	for i, want := range []string{"shutdown", "project closed", "saved by hand"} {
		if column(body[i], want) != at || at <= column(body[2], "kept") {
			t.Errorf("rows = %q, want %q at %d, after the name", body[:3], want, at)
		}
	}
}

// A long session name takes the room its row has: the column stopped at 24
// cells with thirty free after it.
func TestALongSessionNameTakesTheRoomItsRowHas(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	const name = "a-very-long-session-name-to-check"
	if _, _, err := session.Save(root, session.Session{
		Name: name, At: time.Date(2026, 9, 15, 18, 0, 0, 0, time.Local), Projects: []session.Project{homeOf("project-00")},
	}); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{80, 120} {
		m := resize(refreshed(t, c, projects, root), width, 30)
		m, _ = press(m, "alt+s")
		if row := rows(m)[0]; !strings.Contains(row, name) {
			t.Errorf("at %d, row = %q, want the name whole", width, row)
		}
	}
}

// One long name leaves the other rows their columns: an unnamed session keeps
// its reason whole at every width, and where the list has room each row keeps
// what it holds.
func TestALongSessionNameLeavesTheOtherRowsTheirColumns(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	long := "before the reboot with a fairly long name so that it is cut " + strings.Repeat("x", 6)
	for minute, s := range []session.Session{
		{Reason: session.ReasonProjectClosed}, {Reason: session.ReasonShutdown}, {Reason: session.ReasonSaved, Name: long},
	} {
		s.At, s.Projects = time.Date(2026, 9, 15, 18, minute, 0, 0, time.Local), []session.Project{homeOf("project-00")}
		if _, _, err := session.Save(root, s); err != nil {
			t.Fatal(err)
		}
	}
	for _, width := range []int{60, 80, 120, 200} {
		m := resize(refreshed(t, c, projects, root), width, 30)
		m, _ = press(m, "alt+s")
		body := rows(m)
		if !strings.Contains(body[0], "saved by hand") || strings.Contains(body[2], "project closed│") {
			t.Errorf("at %d, rows = %q, want the named session's reason too, and air before the border", width, body[:3])
		}
		if !strings.Contains(body[0], "before") || !strings.Contains(body[0], "…") {
			t.Errorf("at %d, row = %q, want the long name cut with a mark", width, body[0])
		}
		for i, reason := range map[int]string{1: "shutdown", 2: "project closed"} {
			if !strings.Contains(body[i], reason) {
				t.Errorf("at %d, row = %q, want %q whole", width, body[i], reason)
			}
		}
		for _, row := range body[:3] {
			if width >= 200 && !strings.Contains(row, "1 project · 0 agents") {
				t.Errorf("at %d, row = %q, want what it holds", width, row)
			}
		}
	}
}

// A long name leaves the reason of a named session too, also where no session is
// without a name.
func TestALongSessionNameLeavesANamedRowItsReason(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	for minute, name := range []string{strings.Repeat("long name ", 7), "work"} {
		s := session.Session{Name: name, Reason: session.ReasonSaved, At: time.Date(2026, 9, 15, 18, minute, 0, 0, time.Local), Projects: []session.Project{homeOf("project-00")}}
		if _, _, err := session.Save(root, s); err != nil {
			t.Fatal(err)
		}
	}
	for _, width := range []int{60, 80, 120, 200} {
		m, _ := press(resize(refreshed(t, c, projects, root), width, 30), "alt+s")
		for _, row := range rows(m)[:2] {
			if !strings.Contains(row, "saved by hand") {
				t.Errorf("at %d, row = %q, want why it was saved", width, row)
			}
		}
	}
}

// With nothing saved the screen says how to save.
func TestTheSessionsScreenWithNoneSaysHowToSave(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, _ = press(m, "alt+s")
	if view := drawn(m); !strings.Contains(view, "No saved sessions") {
		t.Errorf("screen = %q, want it to say there are none", view)
	}
}

// The pane says what restoring the session under the cursor would do here
// now, project by project: open what is down and leave what is up, and for
// each target the agents it held, with their conversation, their directory
// and what becomes of them.
func TestTheSessionPaneShowsTheRestorePlan(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	root := emptyState(t)
	down, up := homeOf("project-00"), homeOf("project-01")
	down.Targets[0].Agents = []session.Agent{{Harness: "claude", Session: "abc12345-6789", Dir: "/w/feature"}}
	up.Targets[0].Agents = []session.Agent{{Harness: "claude"}}
	saved(t, root, "work", 10, down, up)
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	body := pane(m)
	lines := strings.Split(body, "\n")
	// at is the index of the first line from `from` with every part in it.
	at := func(from int, parts ...string) int {
		for i := from; i < len(lines); i++ {
			all := true
			for _, p := range parts {
				all = all && strings.Contains(lines[i], p)
			}
			if all {
				return i
			}
		}
		t.Fatalf("no line from %d holds %q:\n%s", from, parts, body)
		return -1
	}
	g := theme.Default().Glyphs
	down0 := at(0, "project-00")
	home0 := at(down0, g.Start+" open", "home", g.Stopped+" stopped")
	// The world's home declares no agent panel, so the agent cannot start in it.
	agent0 := at(home0, g.Skip+" skip", "claude", "stopped", "no agent panel to start in")
	up1 := at(agent0, "project-01")
	home1 := at(up1, g.Keep+" keep", "home", g.Running+" running")
	// The agent kept is the one running, and says what it is doing.
	at(home1, g.Keep+" keep", "claude", "needs you", "needs a decision")
	if len(rt.Opened) != 0 {
		t.Errorf("Opened = %v, want the plan to open nothing", rt.Opened)
	}
}

// An agent that resumes is not running yet, so its row says the conversation
// it resumes, and the directory where that is not the project's own.
func TestAPlannedResumeShowsItsConversation(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.NewResumableProbe("claude", "claude")}}
	worktree := t.TempDir()
	projects := hosttest.Prepare([]revier.Project{{Name: "work", Path: "/p/work", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "work", Match: revier.Match{Title: "^work$"}, Tabs: []revier.TargetName{"agent"},
		}},
		{Name: "agent", Runtime: &revier.Realization{
			Inside: "home", Panels: []revier.PanelSpec{{Kind: revier.PanelAgent, Command: []string{"claude"}}},
		}},
	}}})
	root := emptyState(t)
	work := homeOf("work")
	work.Targets[0].Agents = []session.Agent{{Harness: "claude", Session: "3f2a9c1e-77b0", Dir: worktree}}
	saved(t, root, "", 10, work)
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	g := theme.Default().Glyphs
	body := pane(m)
	want := g.Start + " resume"
	for _, line := range strings.Split(body, "\n") {
		if strings.Contains(line, want) && strings.Contains(line, "claude") {
			// Too long for the row, the conversation and its directory go on
			// lines of their own under it.
			flat := strings.Join(strings.Fields(body), "")
			if !strings.Contains(flat, "3f2a9c1e-77b0in"+strings.ReplaceAll(worktree, " ", "")) {
				t.Errorf("agent row = %q, want its conversation and its directory", line)
			}
			return
		}
	}
	t.Errorf("no %q row for the agent:\n%s", want, body)
}

// The sessions screen starts on the session a plain restore opens, not on a
// close saved after it, so Enter there is `revier session restore`.
func TestTheSessionsScreenStartsOnWhatARestoreOpens(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	shut := saved(t, root, "", 10, homeOf("project-00"), homeOf("project-01"))
	if _, _, err := session.Save(root, session.Session{Reason: session.ReasonProjectClosed, At: shut.At.Add(time.Minute), Projects: []session.Project{homeOf("project-01")}}); err != nil {
		t.Fatal(err)
	}
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	if holds := pane(m); !strings.Contains(holds, "2 projects") {
		t.Errorf("pane = %q, want the counts of the save of both projects", holds)
	}
	m, _ = restoreConfirmed(t, m)
	if foot := footer(m); !strings.Contains(foot, "restoring "+shut.ID) {
		t.Errorf("footer = %q, want %s restoring", foot, shut.ID)
	}
}

// Enter restores the session: the target that is down opens, the one that is
// up is left, the landing is written to state, and the restore ends on the
// project list.
func TestEnterRestoresTheSession(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	root := emptyState(t)
	saved(t, root, "work", 10, homeOf("project-00"), homeOf("project-01"))
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	m, cmd := restoreConfirmed(t, m)
	if foot := footer(m); !strings.Contains(foot, "restoring work:") {
		t.Errorf("footer = %q, want the restore said as running", foot)
	}
	if _, again := press(m, "enter"); again != nil {
		t.Error("a second enter returned a command, want it held while the restore runs")
	}
	// The restore is a batch: the walk, the wait that takes its writes into
	// the surface, and the wait on its reports. The walk runs first, as its
	// writes and reports come before the waits can read them.
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatalf("enter returned %T, want the walk and the waits on its writes and reports", cmd())
	}
	for _, part := range batch {
		m = run(m, part)
	}

	if len(rt.Opened) != 1 || rt.Opened[0].Name != "session:project-00" {
		t.Errorf("Opened = %+v, want project-00's workspace alone", rt.Opened)
	}
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the project list once the restore ended", bar)
	}
	st, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if st.Bound["project-00"]["home"].IsZero() {
		t.Errorf("state bound = %+v, want project-00's home landed", st.Bound)
	}
}

// A restore ends on the project list with no query and the cursor on the
// project it opened, also when the query it was asked under hides that project,
// and when it was asked over the agent list.
func TestARestoreEndsOnTheProjectListWithNoQuery(t *testing.T) {
	for name, before := range map[string]func(tui.Model) tui.Model{
		"a query that hides the project":    func(m tui.Model) tui.Model { return typeInto(m, "01") },
		"the agent list":                    switched,
		"a query typed over the agent list": func(m tui.Model) tui.Model { return typeInto(switched(m), "01") },
	} {
		t.Run(name, func(t *testing.T) {
			_, _, c, projects := world(t, 2)
			root := emptyState(t)
			saved(t, root, "work", 10, homeOf("project-00"))
			m := before(resize(refreshed(t, c, projects, root), 150, 30))
			m, _ = press(m, "alt+s")

			m, cmd := restoreConfirmed(t, m)
			m = run(m, cmd)

			wantSelected(t, m, "project-00", "the project the restore opened")
			for _, p := range []string{"project-00", "project-01"} {
				if !listedName(m, p) {
					t.Errorf("the list does not show %s, want every project and no query:\n%s", p, screen(m))
				}
			}
			if bar := barLine(m); !strings.Contains(bar, "agents") {
				t.Errorf("bar = %q, want the project list, whose first button goes to the agents", bar)
			}
		})
	}
}

// A restore whose launch of the project the session was left on fails ends on
// the project that did open, and on the one left when the return home opens it
// after all.
func TestARestoreWithAFailedLaunchEndsOnAnOpenProject(t *testing.T) {
	for want, fails := range map[string]int{"project-00": 2, "project-01": 1} {
		t.Run(want, func(t *testing.T) {
			rt, _, c, projects := world(t, 3)
			rt.OnOpen = func(r revier.Realization) {
				rt.OpenErr = nil
				if r.Name == "session:project-01" && fails > 0 {
					fails--
					rt.OpenErr = errors.New("refused")
				}
			}
			root := emptyState(t)
			if _, _, err := session.Save(root, session.Session{
				Current: "project-01", At: time.Date(2026, 9, 15, 18, 10, 0, 0, time.Local),
				Projects: []session.Project{homeOf("project-00"), homeOf("project-01")},
			}); err != nil {
				t.Fatal(err)
			}
			m := resize(refreshed(t, c, projects, root), 150, 30)
			m, _ = press(m, "alt+s")

			m, cmd := restoreConfirmed(t, m)
			m = run(m, cmd)

			if fails != 0 {
				t.Fatalf("%d launches of project-01 left to fail, want none", fails)
			}
			wantSelected(t, m, want, "the project that is open")
		})
	}
}

// Enter on a session restores at once while nothing is open here.
func TestEnterRestoresAtOnceWhileNothingIsOpen(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	closeAll(t, rt)
	root := emptyState(t)
	saved(t, root, "work", 10, homeOf("project-00"))
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	m, cmd := press(m, "enter")
	if foot := footer(m); !strings.Contains(foot, "restoring work:") {
		t.Errorf("footer = %q, want the restore running with no confirm", foot)
	}
	run(m, cmd)
	if len(rt.Opened) != 1 || rt.Opened[0].Name != "session:project-00" {
		t.Errorf("Opened = %+v, want project-00's workspace", rt.Opened)
	}
}

// A window, such as an editor, is no part of a restore. While the runtime does
// not answer, a workspace can be open beside the window, so Enter on a session
// asks; once it answers that nothing runs, Enter restores at once.
func TestAWindowAloneIsNothingARestoreAsksAbout(t *testing.T) {
	rt, wm, c, projects := world(t, 1)
	closeAll(t, rt)
	wm.Add("main.go", "code-project-00")
	root := emptyState(t)
	saved(t, root, "work", 10, homeOf("project-00"))
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	m, _ = press(silence(m, rt), "enter")
	if sub := lines(m)[2]; !strings.Contains(sub, "Restore work? What is open now is unknown.") {
		t.Errorf("subtitle = %q while the runtime is silent, want the restore confirm", sub)
	}
	m = survey(m)
	if sub, _, _ := strings.Cut(lines(m)[2], "│"); strings.TrimSpace(sub) != "Restore work?" {
		t.Errorf("subtitle = %q once nothing is open, want the question alone", sub)
	}
	m, _ = press(m, "esc")
	m, _ = press(m, "enter")
	if foot := footer(m); !strings.Contains(foot, "restoring work:") {
		t.Errorf("footer = %q, want the restore running with no confirm", foot)
	}
}

// The restore confirm counts the projects with a workspace open, and not one of
// which a window alone is open.
func TestTheRestoreConfirmCountsNoProjectOfAWindowAlone(t *testing.T) {
	_, wm, c, projects := world(t, 2)
	wm.Add("main.go", "code-project-00")
	root := emptyState(t)
	saved(t, root, "work", 10, homeOf("project-00"))
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	m, _ = press(m, "enter")
	if sub := lines(m)[2]; !strings.Contains(sub, "Restore work? 1 project is open now.") {
		t.Errorf("subtitle = %q, want the project with the workspace counted alone", sub)
	}
}

// While a workspace is open, Enter on a session asks first: how many projects
// are open, Restore and Cancel with the cursor on Restore, that nothing
// closes, and the restore plan in the pane. Nothing opens before Enter on
// Restore, which runs the restore.
func TestEnterAsksBeforeARestoreWhileAProjectIsOpen(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	root := emptyState(t)
	saved(t, root, "work", 10, homeOf("project-00"), homeOf("project-01"))
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	m, cmd := press(m, "enter")
	if cmd != nil || len(rt.Opened) != 0 {
		t.Fatalf("Opened = %+v, want nothing opened before the confirm is answered", rt.Opened)
	}
	if bar := barLine(m); !strings.Contains(bar, "Restore") {
		t.Errorf("top line = %q, want the restore confirm", bar)
	}
	if sub := lines(m)[2]; !strings.Contains(sub, "Restore work? 1 project is open now.") {
		t.Errorf("subtitle = %q, want the question with the count of what is open", sub)
	}
	body := strings.Join(rows(m), "\n")
	if !strings.Contains(body, "▌ Restore") || !strings.Contains(body, "Cancel") {
		t.Errorf("rows = %q, want Restore under the cursor, then Cancel", body)
	}
	if !strings.Contains(strings.Join(strings.Fields(body), " "), "Nothing closes") {
		t.Errorf("rows = %q, want the line that nothing closes", body)
	}
	if p := pane(m); !strings.Contains(p, "Restore plan") {
		t.Errorf("pane = %q, want the restore plan", p)
	}

	m, cmd = press(m, "enter")
	if foot := footer(m); !strings.Contains(foot, "restoring work:") {
		t.Errorf("footer = %q, want the restore running", foot)
	}
	run(m, cmd)
	if len(rt.Opened) != 1 || rt.Opened[0].Name != "session:project-00" {
		t.Errorf("Opened = %+v, want project-00's workspace", rt.Opened)
	}
}

// Cancel and Esc on the restore confirm go back to the sessions screen and
// open nothing.
func TestCancelOnTheRestoreConfirmOpensNothing(t *testing.T) {
	for _, keys := range [][]string{{"down", "enter"}, {"esc"}} {
		t.Run(strings.Join(keys, " "), func(t *testing.T) {
			rt, _, c, projects := world(t, 2)
			root := emptyState(t)
			saved(t, root, "work", 10, homeOf("project-00"))
			m := resize(refreshed(t, c, projects, root), 150, 30)
			m, _ = press(m, "alt+s")
			m, _ = press(m, "enter")

			var cmd tea.Cmd
			for _, k := range keys {
				m, cmd = press(m, k)
			}
			if cmd != nil || len(rt.Opened) != 0 {
				t.Errorf("Opened = %+v, want nothing opened", rt.Opened)
			}
			if bar := barLine(m); !strings.Contains(bar, "Sessions") {
				t.Errorf("top line = %q, want the sessions screen back", bar)
			}
		})
	}
}

// The windows a restore opens come up over the surface, so once the restore
// ends the surface brings its own terminal back, once, after the last of
// them.
func TestARestoreRaisesTheSurfaceOnceItEnds(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	self := rt.Add("revier", "kitty", revier.Panel{ID: "9", Kind: revier.PanelShell})
	c.Self = func(p revier.Panel) bool { return p.ID == "9" }
	root := emptyState(t)
	saved(t, root, "work", 10, homeOf("project-00"), homeOf("project-01"))
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	m, cmd := restoreConfirmed(t, m)
	m, raise := deliver(m, cmd)
	runAll(raise)

	if len(rt.Focuses) < 2 || rt.Focuses[len(rt.Focuses)-1] != self || slices.Index(rt.Focuses, self) != len(rt.Focuses)-1 {
		t.Errorf("Focuses = %v, want the restore's, then the surface's terminal %v once", rt.Focuses, self)
	}
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q, want the project list once the restore ended", bar)
	}
}

// The popup is raised by its class through the window host once a restore
// ends, not by its panel: a runtime that lists no popup, as hc does, leaves
// it raised all the same.
func TestARestoreRaisesThePopupByItsClass(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	c.Self = func(revier.Panel) bool { return false }
	popup := wm.Add("revier", core.PopupClass)
	root := emptyState(t)
	saved(t, root, "work", 10, homeOf("project-00"), homeOf("project-01"))
	m := resize(refreshed(t, c, projects, root).WithPopup(), 150, 30)
	m, _ = press(m, "alt+s")

	m, cmd := restoreConfirmed(t, m)
	_, raise := deliver(m, cmd)
	wm.Focuses = nil
	runAll(raise)

	if !slices.Equal(wm.Focuses, []revier.TargetRef{popup}) {
		t.Errorf("window focuses = %v, want the popup %v raised once", wm.Focuses, popup)
	}
	if len(rt.Opened) == 0 {
		t.Error("the restore opened nothing, want the saved homes")
	}
}

// The project list and the input come back before the surface is raised: a
// slow raise holds neither.
func TestARestoreShowsItsResultBeforeItRaisesTheSurface(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	self := rt.Add("revier", "kitty", revier.Panel{ID: "9", Kind: revier.PanelShell})
	c.Self = func(p revier.Panel) bool { return p.ID == "9" }
	root := emptyState(t)
	saved(t, root, "work", 10, homeOf("project-00"), homeOf("project-01"))
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	m, cmd := restoreConfirmed(t, m)
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatalf("enter returned %T, want the walk and the waits on its writes and reports", cmd())
	}
	answer := batch[0]()
	if slices.Contains(rt.Focuses, self) {
		t.Fatalf("Focuses = %v when the restore answered, want the surface not raised yet", rt.Focuses)
	}
	m, raise := update(m, answer)
	if bar := barLine(m); !strings.Contains(bar, "sessions s") {
		t.Errorf("bar = %q before the raise, want the project list", bar)
	}
	if again, _ := press(m, "alt+s"); !strings.Contains(barLine(again), "Sessions") {
		t.Errorf("bar = %q after alt+s before the raise, want the input back and the sessions screen", barLine(again))
	}
	if raise == nil {
		t.Fatal("the restore's answer returned no command, want the raise")
	}
	runAll(raise)
	if len(rt.Focuses) == 0 || rt.Focuses[len(rt.Focuses)-1] != self {
		t.Errorf("Focuses = %v, want the surface's terminal %v raised last", rt.Focuses, self)
	}
}

// While the runtime does not answer, what is open is not known: the restore
// plan claims no state, the save's name step does not say that nothing is open,
// and Enter on a session asks first, as before the first survey.
func TestEnterAsksBeforeARestoreWhileTheRuntimeIsSilent(t *testing.T) {
	rt, _, c, projects := world(t, 1)
	root := emptyState(t)
	home := homeOf("project-00")
	home.Targets[0].Agents = []session.Agent{{Harness: "claude", Session: "abc12345-6789"}}
	saved(t, root, "work", 10, home)
	m := resize(refreshed(t, c, projects, root), 150, 30)
	rt.SetInstancesErr(errors.New("socket timed out"))
	m = survey(m)
	m, _ = press(m, "alt+s")

	plan := pane(m)
	if strings.Contains(plan, "stopped") || strings.Count(plan, "unknown") != 2 {
		t.Errorf("plan = %q, want the target and its agent unknown", plan)
	}
	naming, _ := press(m, "alt+s")
	if s := oneLine(naming); strings.Contains(s, "Nothing is open") || strings.Contains(s, "0 projects") {
		t.Errorf("name step = %q, want no claim that nothing is open", s)
	}

	m, _ = press(naming, "esc")
	m, _ = press(m, "enter")
	if bar := barLine(m); !strings.Contains(bar, "Restore") {
		t.Fatalf("top line = %q, want the restore confirm", bar)
	}
	if sub := lines(m)[2]; !strings.Contains(sub, "Restore work? What is open now is unknown.") {
		t.Errorf("subtitle = %q, want that what is open is unknown", sub)
	}
}

// A window host that does not answer leaves nothing open to doubt on the
// sessions screen: a save and a restore act on the runtime alone, which says that
// nothing runs. So the name step says so, and Enter restores at once.
func TestASilentWindowHostLeavesTheSessionsScreenSure(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	closeAll(t, rt)
	wm.InstancesErr = errors.New("no answer")
	root := emptyState(t)
	saved(t, root, "work", 10, homeOf("project-00"))
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")

	name, _ := press(m, "alt+s")
	if view := screen(name); strings.Contains(view, "unknown") || strings.Count(view, "Nothing is open to save") != 2 {
		t.Errorf("name step = %q, want nothing open said for sure", view)
	}
	m, _ = press(name, "esc")
	m, _ = press(m, "enter")
	if foot := footer(m); !strings.Contains(foot, "restoring work:") {
		t.Errorf("footer = %q, want the restore running with no confirm", foot)
	}
}

// The save button names a session and saves what is open now; the new session
// is a row under the cursor, and the pane says what the save could not record.
func TestTheSaveButtonSavesWhatIsOpenUnderAName(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")
	m, _ = press(m, "alt+s")
	if bar := barLine(m); !strings.Contains(bar, "Save the projects open now") {
		t.Fatalf("top line = %q, want the name step", bar)
	}
	m = typeInto(m, "before")
	m, cmd := press(m, "enter")
	m = run(m, cmd)

	all, err := session.List(root)
	if err != nil || len(all) != 1 {
		t.Fatalf("sessions = %+v, %v, want the one saved", all, err)
	}
	if all[0].Name != "before" || len(all[0].Projects) != 1 || all[0].Projects[0].Name != "project-01" {
		t.Errorf("saved %+v, want project-01 under the name before", all[0])
	}
	if _, err := os.Stat(filepath.Join(session.Dir(root), all[0].ID+".toml")); err != nil {
		t.Errorf("session file: %v", err)
	}
	if row := rows(m)[0]; !strings.Contains(row, "before") {
		t.Errorf("row = %q, want the new session", row)
	}
	// The world's agent has a probe that cannot name its conversation.
	if body := strings.Join(strings.Fields(pane(m)), " "); !strings.Contains(body, "1 agent without a conversation id, to be restored empty: project-01:home:1 ") {
		t.Errorf("pane = %q, want the agent named", body)
	}
}

// A save with nothing open writes nothing and says so.
func TestASaveWithNothingOpenWritesNothing(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	insts, _ := rt.Instances(t.Context())
	for _, inst := range insts {
		rt.Remove(inst.Ref)
	}
	root := emptyState(t)
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")
	m, _ = press(m, "alt+s")
	m, cmd := press(m, "enter")
	m = run(m, cmd)

	if foot := footer(m); !strings.Contains(foot, "nothing is open") {
		t.Errorf("footer = %q, want it to say nothing is open", foot)
	}
	if all, _ := session.List(root); len(all) != 0 {
		t.Errorf("sessions = %+v, want none written", all)
	}
}

// One click on the save button is the name step, as its key is.
func TestOneClickOnTheSaveButtonAsksForTheName(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, _ = press(m, "alt+s")

	line := barLine(m)
	mr, _ := margins(m)
	x := strings.Index(line, "save") + 1 // the line keeps its margin
	m = clickAt(m, x, mr)
	if bar := barLine(m); !strings.Contains(bar, "Save the projects open now") {
		t.Errorf("top line = %q after a click on save, want the name step", bar)
	}
}

// While the name is typed, the pane names the projects Enter saves, and no
// longer the restore plan of a session the name step hides.
func TestTheNameStepPaneNamesWhatEnterSaves(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	saved(t, root, "work", 10, homeOf("project-00"))
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")
	m, _ = press(m, "alt+s")

	body := pane(m)
	for _, want := range []string{"Saves", "project-01", "Enter: save"} {
		if !strings.Contains(body, want) {
			t.Errorf("pane = %q, want %q", body, want)
		}
	}
	for _, gone := range []string{"Restore plan", "project-00"} {
		if strings.Contains(body, gone) {
			t.Errorf("pane = %q, want no %q", body, gone)
		}
	}
}

// A named session's row gives why it was saved after its name, in the dim
// of a reason, and what it holds at its right end in the dim of a count.
func TestANamedSessionsRowGivesItsReasonAndWhatItHolds(t *testing.T) {
	inColour(t)
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	for _, name := range []string{"friday-review", "monday"} {
		if _, _, err := session.Save(root, session.Session{Name: name, Reason: session.ReasonSaved, Projects: []session.Project{homeOf("project-00")}}); err != nil {
			t.Fatal(err)
		}
	}
	m, _ := press(resize(refreshed(t, c, projects, root), 160, 30), "alt+s")
	th := theme.Default()
	// The row the cursor is not on: the cursor's row is drawn on the selection.
	row := rows(m)[1]
	for text, style := range map[string]lipgloss.Style{"saved by hand": th.NameDim, "1 project · 0 agents": th.Count} {
		want, _, _ := strings.Cut(style.Render("x"), "x")
		before, _, ok := strings.Cut(row, text)
		if !ok {
			t.Fatalf("row = %q, want %q", row, text)
		}
		if got := strings.TrimRight(before[strings.LastIndex(before, "\x1b["):], " "); got != want {
			t.Errorf("row draws %q with %q, want %q", text, got, want)
		}
	}
}

// Enter with no session has nothing to restore, so it leaves the error in the
// footer; a key that acts on the screen clears it.
func TestEnterWithNoSessionLeavesTheError(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, _ = press(m, "alt+s")
	m = m.WithErr(errors.New("boom"))
	if f := footer(step(m, "enter")); !strings.Contains(f, "boom") {
		t.Errorf("footer = %q after enter, want the error still there", f)
	}
	if f := footer(step(m, "down")); strings.Contains(f, "boom") {
		t.Errorf("footer = %q after ↓, want the error gone", f)
	}
}

// With more sessions than lines, the page keys, home and end move the cursor
// as on the project list.
func TestThePageKeysMoveTheSessionsCursor(t *testing.T) {
	_, _, c, projects := world(t, 1)
	root := emptyState(t)
	for i := range 40 {
		saved(t, root, fmt.Sprintf("s%02d", 39-i), i, homeOf("project-00"))
	}
	m := resize(refreshed(t, c, projects, root), 80, 24)
	m, _ = press(m, "alt+s")
	_, top := cellOf(t, m, "s00")
	_, bottom := cellOf(t, m, "enter")
	page := bottom - top
	for _, tc := range []struct {
		key string
		row int
	}{{"pgdown", page}, {"end", 39}, {"pgup", 39 - page}, {"home", 0}} {
		m, _ = press(m, tc.key)
		if row, want := cursorOn(m), fmt.Sprintf("s%02d", tc.row); !strings.Contains(row, want) {
			t.Errorf("cursor on %q after %s, want %s:\n%s", row, tc.key, want, screen(m))
		}
	}
}

// A save whose survey the runtime did not answer says so, and not that nothing
// is open.
func TestASaveWhileTheRuntimeIsSilentSaysSo(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	root := emptyState(t)
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")
	m, _ = press(m, "alt+s")
	rt.SetInstancesErr(errors.New("socket timed out"))
	m = run(press(m, "enter"))
	if foot := footer(m); !strings.Contains(foot, "no session saved: rt does not answer (alt+l for details)") {
		t.Errorf("footer = %q, want that rt does not answer", foot)
	}
	if all, _ := session.List(root); len(all) != 0 {
		t.Errorf("sessions = %+v, want none written", all)
	}
}

// The restore confirm says how many projects are open at every width: a long
// session name gives way, with a mark.
func TestTheRestoreConfirmKeepsTheOpenCountBesideALongName(t *testing.T) {
	rt, _, c, projects := world(t, 24)
	for _, p := range projects[:23] {
		rt.Add("session:"+string(p.Name), "kitty")
	}
	for name, whole := range map[string]bool{"before the reboot with a fairly long name so that it is over sixty": false, "short": true} {
		root := emptyState(t)
		saved(t, root, name, 10, homeOf("project-00"))
		for _, size := range [][2]int{{120, 36}, {80, 24}, {60, 20}} {
			m := resize(refreshed(t, c, projects, root), size[0], size[1])
			m, _ = press(m, "alt+s")
			m, _ = press(m, "enter")
			line, _, _ := strings.Cut(query(m), "│")
			line = strings.TrimSpace(line)
			if !strings.HasSuffix(line, "? 24 projects are open now.") || strings.Contains(line, name) != whole || strings.Contains(line, "…?") == whole {
				t.Errorf("at %v the confirm asks %q, want the open projects counted and %q cut only where it must be", size, line, name)
			}
		}
	}
}

// A save records what runs in the runtime alone, so the name step neither
// lists nor counts a project that only a window holds.
func TestTheNameStepLeavesOutAProjectOnlyAWindowHolds(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	wm.Add("Code", "code-project-00")
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	naming := step(step(m, "alt+s"), "alt+s")
	if p := pane(naming); strings.Contains(p, "project-00") || !strings.Contains(p, "project-01") {
		t.Errorf("pane = %q, want the workspace's project alone", p)
	}
	if s := listColumn(naming); !strings.Contains(s, "1 project open") {
		t.Errorf("name step = %q, want one project counted", s)
	}

	closeAll(t, rt)
	naming = step(step(survey(m), "alt+s"), "alt+s")
	if s, p := listColumn(naming), pane(naming); !strings.Contains(s, "Nothing is open to save") || !strings.Contains(p, "Nothing is open to save") {
		t.Errorf("name step = %q, pane = %q, want nothing open to save", s, p)
	}

	// Before the first survey nothing is known of what is open.
	first := tui.NewWithoutWaits(c, projects, emptyState(t), configHome(), &config.Config{}, time.Second, theme.Default(), "").StaticCursors()
	naming = step(step(resize(first, 150, 30), "alt+s"), "alt+s")
	if s, p := listColumn(naming), pane(naming); strings.Contains(s+p, "Nothing is open") || !strings.Contains(s, "Surveying") || !strings.Contains(p, "Surveying") {
		t.Errorf("name step = %q, pane = %q before the first survey, want it surveying", s, p)
	}

	// Whether its workspace runs too is unknown while the runtime is silent.
	naming = step(step(silence(m, rt), "alt+s"), "alt+s")
	if s := oneLine(naming); strings.Contains(s, "Nothing is open") || !strings.Contains(s, "What is open now is unknown") {
		t.Errorf("name step = %q while the runtime is silent, want what is open unknown", s)
	}
}

// An error of something else stays in the footer only until the next key press
// on the confirms and on the name step too.
func TestAKeyClearsTheErrorOnTheConfirmsAndTheNameStep(t *testing.T) {
	for name, open := range map[string]func(tui.Model) tui.Model{
		"pause":   func(m tui.Model) tui.Model { return step(m, "alt+p") },
		"restore": func(m tui.Model) tui.Model { return step(step(m, "alt+s"), "enter") },
		"name":    func(m tui.Model) tui.Model { return step(step(m, "alt+s"), "alt+s") },
	} {
		for _, k := range []string{"down", "pgdown", "alt+x"} {
			m := open(sessionWorld(t, 150, 30)).WithErr(errors.New("boom"))
			if f := footer(m); !strings.Contains(f, "boom") {
				t.Fatalf("%s: footer = %q, want the error", name, f)
			}
			if f := footer(step(m, k)); strings.Contains(f, "boom") || !strings.Contains(f, "esc back") {
				t.Errorf("%s: footer = %q after %s, want the keys back", name, f, k)
			}
		}
	}
}

// With no pane to hold it, a session name cut in the question stands whole under
// the choices: two long names can share the part that is left.
func TestANarrowRestoreConfirmHasACutNameWhole(t *testing.T) {
	const name = "before the upgrade of the build machines and of the runners to 26.10"
	_, _, c, projects := world(t, 2)
	for w, below := range map[int]bool{140: false, 80: true, 60: true} {
		for _, called := range []string{name, "short"} {
			root := emptyState(t)
			saved(t, root, called, 10, homeOf("project-00"))
			m := step(step(resize(refreshed(t, c, projects, root), w, 24), "alt+s"), "enter")
			_, under, _ := strings.Cut(strings.Join(strings.Fields(listColumn(m)), " "), "Cancel")
			if got := strings.Contains(under, called); got != (below && called == name) {
				t.Errorf("at %d columns the confirm says %q under its choices, want %q there: %v", w, under, called, !got)
			}
			fits(t, m, w)
			// A short terminal keeps the sentence and cuts the name.
			if !below || called != name {
				continue
			}
			short := resize(m, w, 11)
			if s := oneLine(short); !strings.Contains(s, "↓ more") || !strings.Contains(s, "Cancel") || !strings.Contains(footer(short), "pgup/pgdown") && w == 80 {
				t.Errorf("at %dx11: %q, want the choices, that more is below, and the page keys", w, s)
			}
			end, _ := press(short, "pgdown")
			if s := oneLine(end); !strings.Contains(s, name) || strings.Contains(s, "↓ more") {
				t.Errorf("at %dx11 after pgdown: %q, want the name whole", w, s)
			}
			if s := oneLine(step(end, "up")); !strings.Contains(s, "▌ Restore") {
				t.Errorf("at %dx11 after ↑: %q, want the choices back", w, s)
			}
		}
	}
}

// On Cancel of the restore confirm, Enter goes back, and nothing on the screen
// says that it restores. The footer says what Enter does on both screens.
func TestTheRestoreConfirmOnCancelOffersNoRestore(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	saved(t, root, "work", 10, homeOf("project-00"))
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")
	if f := footer(m); !strings.Contains(f, "enter restore") {
		t.Errorf("footer = %q on the sessions, want enter restore", f)
	}
	m, _ = press(m, "enter")
	m, _ = press(m, "down")
	if p, f := pane(m), footer(m); !strings.Contains(p, "Restore plan") || strings.Contains(p, "Enter: restore") || !strings.Contains(f, "enter back") {
		t.Errorf("pane = %q, footer = %q; want the plan and Enter named in the footer alone", p, f)
	}
}
