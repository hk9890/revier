package tui_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// The key that opens the surface switches it to the agents and back, and the
// bar's first button names where it goes.
func TestTheSwitchKeyShowsTheAgentListAndTheProjectsAgain(t *testing.T) {
	_, _, c, projects := world(t, 3)
	m := resize(refreshed(t, c, projects, emptyState(t)), 140, 20)
	if bar := barLine(m); !strings.Contains(bar, "agents space") {
		t.Fatalf("bar = %q, want the switch to the agents on it", bar)
	}
	m = switched(m)
	if bar := barLine(m); !strings.Contains(bar, "projects space") {
		t.Errorf("bar = %q after the switch, want the switch back to the projects", bar)
	}
	if q := query(m); !strings.Contains(q, "filter agents") {
		t.Errorf("query line = %q, want the agent list's query", q)
	}
	if rows := listedRows(m); len(rows) != 1 || !strings.Contains(rows[0], "needs a decision") {
		t.Errorf("rows = %q, want the one agent of the open project", rows)
	}
	m = switched(m)
	if q := query(m); !strings.Contains(q, "filter projects") {
		t.Errorf("query line = %q after the second switch, want the projects", q)
	}
}

// The popup's key pressed while a screen with a field is up reaches the
// surface as the switch key. The screen has nothing to switch, and its field
// does not take the press as a space.
func TestTheSwitchKeyOverAScreenTypesNothing(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 140, 20)
	m, _ = press(m, "alt+n")
	m, _ = press(m, "x")
	before := query(m)
	m = switched(m)
	if after := query(m); after != before || !strings.Contains(barLine(m), "Add a project") {
		t.Errorf("field = %q after the switch key, was %q; want the screen as it was", after, before)
	}
}

// Every state is its glyph alone in one column, so what each agent does
// starts at the same cell, whichever state leads it.
func TestEveryAgentStateIsItsGlyphInOneColumn(t *testing.T) {
	g := theme.Default().Glyphs
	states := []struct {
		status revier.Status
		glyph  string
		word   string
	}{
		{revier.StatusBlocked, g.NeedsYou, "needs you"},
		{revier.StatusWorking, g.Working, "working"},
		{revier.StatusIdle, g.Idle, "idle"},
		{revier.StatusUnknown, g.Unknown, "unknown"},
	}
	agents := make([]listed, 0, len(states))
	for i, s := range states {
		agents = append(agents, listed{project: "alpha", status: s.status, on: "task " + s.word, at: time.Now().Add(-time.Duration(i+1) * time.Minute)})
	}
	m, _, _ := listedWorld(t, 140, 20, agents...)
	at := -1
	for _, s := range states {
		list := func(l string) string { left, _, _ := strings.Cut(l, "│"); return left }
		i := slices.IndexFunc(lines(m), func(l string) bool { return strings.Contains(list(l), "task "+s.word) })
		if i < 0 {
			t.Fatalf("no row for %s in %q", s.word, lines(m))
		}
		first := list(lines(m)[i])
		if !strings.Contains(first, s.glyph+" task "+s.word) || strings.Contains(strings.Replace(first, "task "+s.word, "", 1), s.word) {
			t.Errorf("row = %q, want the glyph of %s alone before the summary", first, s.word)
		}
		if c := column(first, "task "); at >= 0 && c != at {
			t.Errorf("row = %q starts its summary at %d, want %d as the rows above", first, c, at)
		} else {
			at = c
		}
	}
}

// A row is the agent's state, by its glyph alone, and what it is on, without
// its harness, over its project; the age of what it said last stands at the
// row's right end, and the cache's minutes end under the age. The name its
// harness gives it is the pane's.
func TestAnAgentRowLeadsWithItsStateAndNamesItsProject(t *testing.T) {
	now := time.Now()
	m, _, _ := listedWorld(t, 140, 20,
		listed{project: "alpha", status: revier.StatusIdle, on: "Taskmgr tickets", said: "done", at: now.Add(-4 * time.Minute), name: "alpha-a0", tokens: 62_074})
	all := lines(m)
	first, _, _ := strings.Cut(all[4], "│")
	second, _, _ := strings.Cut(all[5], "│")
	g := theme.Default().Glyphs
	if !strings.HasPrefix(strings.TrimLeft(first, " "+g.Cursor), g.Idle+" Taskmgr tickets") || strings.Contains(first, "idle") || strings.Contains(first, "claude") {
		t.Errorf("row = %q, want the state's glyph leading the summary, no word for the state, and no harness", first)
	}
	if !strings.HasSuffix(strings.TrimSpace(first), "4m") {
		t.Errorf("row = %q, want the age at its right end", first)
	}
	if column(second, "alpha") != column(first, "Taskmgr tickets") || strings.Contains(second, "claude") {
		t.Errorf("second line = %q, want the project under the summary of %q, and no harness", second, first)
	}
	if end := strings.TrimRight(second, " "); !strings.HasSuffix(end, " 56m") || column(second, "56m")+len("56m") != column(first, "4m")+len("4m") || !strings.Contains(second, "62k") {
		t.Errorf("second line = %q, want the tokens, and the cache ending under the age of %q", second, first)
	}
	if strings.Contains(second, "alpha-a0") {
		t.Errorf("second line = %q, want no name", second)
	}
}

// The project pane's Agents draw a row as the agent list does: the state, what
// the agent is on and its age, over its worktree and its tokens and cache. The
// project, which every row there shares, is left out, and so is a second line
// that would be blank.
func TestTheProjectPaneDrawsAnAgentAsTheAgentListDoes(t *testing.T) {
	m, _, _ := listedSurface(t, 160, 30,
		listed{project: "alpha", status: revier.StatusIdle, on: "Taskmgr tickets", said: "done",
			at: time.Now().Add(-4 * time.Minute), name: "alpha-a0", dir: "/p/alpha/.claude/worktrees/delete-key", tokens: 62_074})
	rows := strings.Split(pane(m.Said()), "\n")
	var first, second string
	// The pane's agent row is the one the pane keeps, marked as kept: the
	// focus is on the list.
	kept := func(r string) string { return strings.TrimSpace(strings.TrimPrefix(r, theme.Default().Glyphs.Kept)) }
	if i := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "Taskmgr tickets") }); i >= 0 && i+1 < len(rows) {
		first, second = kept(rows[i]), kept(rows[i+1])
	}
	if !strings.HasPrefix(first, theme.Default().Glyphs.Idle+" Taskmgr tickets") || strings.Contains(first, "idle") || !strings.HasSuffix(first, "4m") || strings.Contains(first, "claude") {
		t.Errorf("first line = %q, want the state's glyph, the summary and the age, and no harness", first)
	}
	if !strings.HasPrefix(second, "delete-key") || !strings.HasSuffix(second, " 56m") || !strings.Contains(second, "62k") || strings.Contains(second, "alpha-a0") {
		t.Errorf("second line = %q, want the worktree alone, the tokens and the cache, and no name", second)
	}

	// The Screen heading's blank line follows the row at once.
	m, _, _ = listedSurface(t, 160, 30, listed{project: "alpha", status: revier.StatusIdle, on: "Taskmgr tickets"})
	rows = strings.Split(pane(m), "\n")
	if i := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "Taskmgr tickets") }); i < 0 || i+2 >= len(rows) || rows[i+1] != "" || !strings.HasPrefix(rows[i+2], "Screen") {
		t.Errorf("pane = %q, want no second line for an agent with no worktree and no name", rows)
	}
}

// An agent that works in another directory than its project's shows it
// beside the project: that is how a worktree reads.
func TestAnAgentInAWorktreeNamesItBesideItsProject(t *testing.T) {
	m, _, _ := listedWorld(t, 140, 20,
		listed{project: "alpha", status: revier.StatusIdle, on: "one", dir: "/p/alpha"},
		listed{project: "alpha", status: revier.StatusIdle, on: "two", dir: "/p/alpha/.claude/worktrees/delete-key"})
	body := screen(m)
	if !strings.Contains(body, "alpha · delete-key") {
		t.Errorf("no row names the worktree:\n%s", body)
	}
	if strings.Count(body, "alpha · ") != 1 {
		t.Errorf("an agent in the project's own directory names a directory:\n%s", body)
	}
}

// An agent with no title yet shows the start of what it said last, without
// its Markdown marks.
func TestAnAgentWithNoTitleShowsWhatItSaidLast(t *testing.T) {
	m, _, _ := listedWorld(t, 140, 20,
		listed{project: "alpha", status: revier.StatusIdle, said: "\n## Housekeeping done\nAll merged."})
	if rows := listedRows(m); len(rows) != 1 || strings.Contains(rows[0], "#") || !strings.Contains(rows[0], "Housekeeping done") {
		t.Errorf("rows = %q, want the first line of the last message without its mark", rows)
	}
}

// The working agents come first, by project, then the agents at rest,
// blocked or idle, as one group, then the unknown. In the group a
// warm cache goes first, the soonest to go cold first; then a cold cache, and
// then no cache, each the latest to speak first. With no done agent, the list
// opens on the agent whose cache goes cold soonest.
func TestTheAgentListIsOrderedByStateAndThenByTheCache(t *testing.T) {
	now := time.Now()
	m, _, _ := listedWorld(t, 140, 40,
		listed{project: "beta", status: revier.StatusWorking, on: "work-b", at: now.Add(-time.Minute)},
		listed{project: "alpha", status: revier.StatusIdle, on: "cold-old", at: now.Add(-3 * time.Hour), cache: now.Add(-2 * time.Hour)},
		listed{project: "alpha", status: revier.StatusUnknown, on: "unknown-a"},
		listed{project: "alpha", status: revier.StatusBlocked, on: "warm-late", at: now.Add(-5 * time.Minute), cache: now.Add(55 * time.Minute)},
		listed{project: "beta", status: revier.StatusIdle, on: "uncached-new", at: now.Add(-2 * time.Minute)},
		listed{project: "alpha", status: revier.StatusWorking, on: "work-a", at: now.Add(-time.Hour)},
		listed{project: "beta", status: revier.StatusIdle, on: "warm-soon", at: now.Add(-50 * time.Minute), cache: now.Add(10 * time.Minute)},
		listed{project: "beta", status: revier.StatusBlocked, on: "cold-new", at: now.Add(-70 * time.Minute), cache: now.Add(-10 * time.Minute)},
		listed{project: "beta", status: revier.StatusIdle, on: "uncached-untimed"})
	names := []string{"work-a", "work-b", "warm-soon", "warm-late", "cold-new", "cold-old", "uncached-new", "uncached-untimed", "unknown-a"}
	var got []string
	for _, row := range listedRows(m) {
		for _, name := range names {
			if strings.Contains(row, name) {
				got = append(got, name)
			}
		}
	}
	if !slices.Equal(got, names) {
		t.Errorf("order = %v, want %v", got, names)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "warm-soon") {
		t.Errorf("selected = %q, want the agent whose cache goes cold soonest", row)
	}
}

// The project pane's Agents stand in the agent list's order.
func TestTheProjectPaneOrdersItsAgentsAsTheAgentListDoes(t *testing.T) {
	now := time.Now()
	m, _, _ := listedSurface(t, 160, 40,
		listed{project: "alpha", status: revier.StatusIdle, on: "uncached", at: now.Add(-time.Minute)},
		listed{project: "alpha", status: revier.StatusBlocked, on: "warm-late", at: now.Add(-5 * time.Minute), cache: now.Add(55 * time.Minute)},
		listed{project: "alpha", status: revier.StatusWorking, on: "working"},
		listed{project: "alpha", status: revier.StatusIdle, on: "warm-soon", at: now.Add(-50 * time.Minute), cache: now.Add(10 * time.Minute)})
	body := pane(m.Said())
	var at []int
	for _, name := range []string{"working", "warm-soon", "warm-late", "uncached"} {
		at = append(at, strings.Index(body, name))
	}
	if at[0] < 0 || !slices.IsSorted(at) {
		t.Errorf("pane = %q, want working, warm-soon, warm-late, uncached in that order", body)
	}
}

// An agent query over the pane keeps the groups of the order: a working
// agent stays above an idle one that holds the query whole. The cursor goes
// to the idle one, and Enter to its panel.
func TestAnAgentQueryInThePaneKeepsTheWorkingAgentsFirst(t *testing.T) {
	m, rt, _ := listedSurface(t, 160, 40,
		listed{project: "alpha", status: revier.StatusIdle, on: "tests"},
		listed{project: "alpha", status: revier.StatusWorking, on: "txexsxtxs"})
	m, _ = press(m.Said(), "tab")
	m, _ = press(m, "tests")
	body := pane(m)
	// The last "tests" line is the row: the first is the query.
	working, idle := strings.Index(body, "txexsxtxs"), strings.LastIndex(body, "tests\n")
	if working < 0 || idle < 0 || working > idle {
		t.Errorf("pane = %q, want the working agent above the idle one", body)
	}
	_, cmd := press(m, "enter")
	runAll(cmd)
	if !slices.Equal(rt.PanelFocuses, []revier.PanelID{"1"}) {
		t.Errorf("panel focuses = %v, want the idle agent's panel", rt.PanelFocuses)
	}
}

// A query over the agent list puts the cursor on the first match that waits
// for the user, past the working agents its group order puts above it.
func TestAQueryOverTheAgentListGoesToTheWaitingMatch(t *testing.T) {
	m, rt, _ := listedWorld(t, 140, 30,
		listed{project: "alpha", status: revier.StatusBlocked, on: "tests"},
		listed{project: "beta", status: revier.StatusWorking, on: "txexsxtxs"})
	m, _ = press(m, "tests")
	if row := selectedRow(t, m); !strings.Contains(row, "tests") || strings.Contains(row, "txexsxtxs") {
		t.Fatalf("selected = %q, want the agent that waits", row)
	}
	_, cmd := press(m, "enter")
	runAll(cmd)
	if !slices.Equal(rt.PanelFocuses, []revier.PanelID{"1"}) {
		t.Errorf("panel focuses = %v, want the waiting agent's panel", rt.PanelFocuses)
	}
}

// A query goes to the agent whose row holds it whole, also when that agent
// works: an agent at rest that holds its letters apart is not the one typed
// for. Among agents that hold it whole, the one at rest is selected.
func TestAQueryGoesToTheAgentThatHoldsItWhole(t *testing.T) {
	working := listed{project: "infra", status: revier.StatusWorking, on: "move the zone"}
	apart := listed{project: "observability", status: revier.StatusIdle, on: "in no form are any"}
	m, _, _ := listedWorld(t, 140, 30, working, apart)
	m, _ = press(m, "infra")
	if rows := listedRows(m); len(rows) != 2 {
		t.Fatalf("rows = %q, want both agents matched", rows)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "move the zone") {
		t.Errorf("selected = %q, want the agent of infra", row)
	}

	// No project's name, so that the row that holds it whole decides alone.
	m, _, _ = listedWorld(t, 140, 30, working, apart)
	m = typeInto(m, "nfra")
	if rows := listedRows(m); len(rows) != 2 {
		t.Fatalf("rows = %q, want both agents matched", rows)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "move the zone") {
		t.Errorf("selected = %q, want the agent that holds the query whole", row)
	}

	m, _, _ = listedWorld(t, 140, 30, working, apart,
		listed{project: "infra", status: revier.StatusIdle, on: "the rester"})
	m, _ = press(m, "infra")
	if row := selectedRow(t, m); !strings.Contains(row, "the rester") {
		t.Errorf("selected = %q, want the idle agent of infra", row)
	}
}

// The whole name of a project goes to an agent of that project, also when it
// works: an agent at rest of another project that holds the name, in its
// project's name or in its title, is not the one typed for. Among the agents of
// the project named, the one at rest is selected.
func TestAProjectNameGoesToAnAgentOfThatProject(t *testing.T) {
	working := listed{project: "revier", status: revier.StatusWorking, on: "the worker"}
	for _, other := range []listed{
		{project: "revier-web", status: revier.StatusBlocked, on: "the asker"},
		{project: "my-revier", status: revier.StatusBlocked, on: "the asker"},
		{project: "shop", status: revier.StatusBlocked, on: "the asker about revier"},
	} {
		for _, query := range []string{"revier", "Revier"} {
			for _, agents := range [][]listed{{working, other}, {other, working}} {
				m, _, _ := listedWorld(t, 140, 30, agents...)
				m = typeInto(m, query)
				if rows := listedRows(m); len(rows) != 2 {
					t.Fatalf("rows for %s = %q, want both agents matched", query, rows)
				}
				if row := selectedRow(t, m); !strings.Contains(row, "the worker") {
					t.Errorf("selected = %q for %s beside %s, want the agent of revier", row, query, other.project)
				}
			}
		}

		m, _, _ := listedWorld(t, 140, 30, other, working,
			listed{project: "revier", status: revier.StatusIdle, on: "the rester"})
		m = typeInto(m, "revier")
		if row := selectedRow(t, m); !strings.Contains(row, "the rester") {
			t.Errorf("selected = %q beside %s, want the idle agent of revier", row, other.project)
		}
	}
}

// A keycap emoji is two cells of the terminal: a long title that holds one is
// cut to its column, so the pane beside the list stands where it stood.
func TestAKeycapInALongTitleKeepsTheLayout(t *testing.T) {
	m, _, _ := listedWorld(t, 160, 30,
		listed{project: "alpha", status: revier.StatusIdle, on: "Step 1️⃣ of the migration: move the customer tables to the new cluster, then run the checks and tell the team about it"},
		listed{project: "beta", status: revier.StatusIdle, on: "a short one"})
	divider := -1
	for i, line := range lines(m) {
		if w := lipgloss.Width(line); w > 160 {
			t.Errorf("line %d is %d cells wide, want at most 160: %q", i, w, line)
		}
		at := column(line, "│")
		if at < 0 {
			continue
		}
		if divider < 0 {
			divider = at
		}
		if at != divider {
			t.Errorf("line %d has the divider in column %d, want %d: %q", i, at, divider, line)
		}
	}
	if divider < 0 {
		t.Fatalf("no line has the divider:\n%s", drawn(m))
	}
}

// The cursor stays on its agent when a survey reorders the rows, so the
// mirror beside it does not change under the reader.
func TestTheCursorFollowsItsAgentThroughAReordering(t *testing.T) {
	now := time.Now()
	m, _, fakes := listedWorld(t, 140, 30,
		listed{project: "alpha", status: revier.StatusWorking, on: "the worker", screen: "worker screen"},
		listed{project: "alpha", status: revier.StatusIdle, on: "the rester", at: now.Add(-time.Hour), screen: "rester screen"})
	m, _ = press(m, "up")
	if row := selectedRow(t, m); !strings.Contains(row, "the worker") {
		t.Fatalf("selected = %q after up, want the worker", row)
	}
	// The worker ends its turn and joins the rester's group. It has said
	// nothing, and the agent with no time stands last there, so it moves
	// from row 0 to row 1.
	fakes[0].State.Status = revier.StatusIdle
	m = survey(m).Said()
	rows := listedRows(m)
	if len(rows) != 2 || !strings.Contains(rows[0], "the rester") || !strings.Contains(rows[1], "the worker") {
		t.Fatalf("rows = %q, want the agent that spoke first", rows)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "the worker") {
		t.Errorf("selected = %q after the reordering, want the cursor still on its agent", row)
	}
}

// The list opens before it knows when each agent spoke, and the answer
// reorders it. The cursor is on the first row of the order that knows: the
// agent that asked for the user last. A cursor the user moved before the
// answer stays on its agent.
func TestTheAgentListOpensOnTheAgentThatSpokeLast(t *testing.T) {
	now := time.Now()
	agents := []listed{
		{project: "alpha", status: revier.StatusBlocked, on: "asks-old", at: now.Add(-2 * time.Hour)},
		{project: "beta", status: revier.StatusBlocked, on: "asks-new", at: now.Add(-5 * time.Minute)},
		{project: "gamma", status: revier.StatusBlocked, on: "asks-between", at: now.Add(-time.Hour)},
	}
	m, _, _ := listedSurface(t, 140, 30, agents...)
	m = switched(m)
	if row := selectedRow(t, m); !strings.Contains(row, "asks-old") {
		t.Fatalf("selected = %q before the answer, want the first row by project", row)
	}
	m = m.Said()
	if rows := listedRows(m); len(rows) != 3 || !strings.Contains(rows[0], "asks-new") {
		t.Fatalf("rows = %q, want the latest to speak first", rows)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "asks-new") {
		t.Errorf("selected = %q, want the first row, the agent that spoke last", row)
	}

	m, _, _ = listedSurface(t, 140, 30, agents...)
	m = switched(m)
	m, _ = press(m, "down")
	m, _ = press(m, "down")
	m = m.Said()
	if row := selectedRow(t, m); !strings.Contains(row, "asks-between") {
		t.Errorf("selected = %q, want the cursor still on the agent the user moved it to", row)
	}
}

// The agent list opens on the first done agent in its order, the one whose
// cache goes cold soonest, over an agent at rest above it in any other state.
// The order itself does not change.
func TestTheAgentListOpensOnTheDoneAgentWhoseCacheGoesColdSoonest(t *testing.T) {
	now := time.Now()
	m, _, _ := listedWorld(t, 140, 30,
		listed{project: "alpha", status: revier.StatusWorking, on: "worker"},
		listed{project: "beta", status: revier.StatusIdle, on: "idle-soonest", at: now.Add(-55 * time.Minute), cache: now.Add(5 * time.Minute)},
		listed{project: "gamma", status: revier.StatusBlocked, on: "asks-soon", at: now.Add(-50 * time.Minute), cache: now.Add(10 * time.Minute)},
		listed{project: "delta", status: revier.StatusDone, on: "done-late", at: now.Add(-5 * time.Minute), cache: now.Add(55 * time.Minute)},
		listed{project: "epsilon", status: revier.StatusDone, on: "done-soon", at: now.Add(-40 * time.Minute), cache: now.Add(20 * time.Minute)})
	names := []string{"worker", "idle-soonest", "asks-soon", "done-soon", "done-late"}
	var got []string
	for _, row := range listedRows(m) {
		for _, name := range names {
			if strings.Contains(row, name) {
				got = append(got, name)
			}
		}
	}
	if !slices.Equal(got, names) {
		t.Errorf("order = %v, want %v", got, names)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "done-soon") {
		t.Errorf("selected = %q, want the done agent whose cache goes cold soonest", row)
	}
}

// With no done agent, the agent list opens on the first agent that asked for
// the user or is at rest, passing over the working ones above it, and on the
// first row when every agent works.
func TestTheAgentListOpensPastTheWorkingAgents(t *testing.T) {
	now := time.Now()
	m, _, _ := listedWorld(t, 140, 30,
		listed{project: "alpha", status: revier.StatusWorking, on: "worker"},
		listed{project: "beta", status: revier.StatusIdle, on: "rest-old", at: now.Add(-time.Hour)},
		listed{project: "gamma", status: revier.StatusIdle, on: "rest-new", at: now.Add(-time.Minute)})
	if row := selectedRow(t, m); !strings.Contains(row, "rest-new") {
		t.Errorf("selected = %q, want the agent that stopped last", row)
	}

	m, _, _ = listedWorld(t, 140, 30,
		listed{project: "alpha", status: revier.StatusWorking, on: "worker-a"},
		listed{project: "beta", status: revier.StatusWorking, on: "worker-b"},
		listed{project: "gamma", status: revier.StatusUnknown, on: "unknown"})
	if row := selectedRow(t, m); !strings.Contains(row, "worker-a") {
		t.Errorf("selected = %q, want the first row when no agent asks or rests", row)
	}
}

// The list chooses its row from the moment it opens, before it knows when
// each agent spoke, and again on a survey that comes before that answer: an
// agent it opened on that starts working gives the cursor to one worth a look.
func TestTheAgentListChoosesItsRowUntilTheAnswer(t *testing.T) {
	m, _, fakes := listedSurface(t, 140, 30,
		listed{project: "alpha", status: revier.StatusWorking, on: "worker"},
		listed{project: "beta", status: revier.StatusIdle, on: "rester"})
	m = switched(m)
	if row := selectedRow(t, m); !strings.Contains(row, "rester") {
		t.Fatalf("selected = %q at the open, want the agent at rest", row)
	}
	fakes[0].State.Status = revier.StatusBlocked
	fakes[1].State.Status = revier.StatusWorking
	m = survey(m)
	if row := selectedRow(t, m); !strings.Contains(row, "worker") {
		t.Errorf("selected = %q after a survey before the answer, want the agent that now asks", row)
	}
}

// A row the list opens on far down it keeps the rows after it in view as far
// as the screen allows, rather than standing alone on the last line: with no
// done agent, the other agents at rest are under it.
func TestTheAgentListPlacesTheRowItOpensOn(t *testing.T) {
	now := time.Now()
	var agents []listed
	for i := range 25 {
		agents = append(agents, listed{project: fmt.Sprintf("p%02d", i), status: revier.StatusWorking, on: fmt.Sprintf("worker-%02d", i)})
	}
	agents = append(agents,
		listed{project: "q1", status: revier.StatusIdle, on: "rest-a", at: now.Add(-time.Minute)},
		listed{project: "q2", status: revier.StatusIdle, on: "rest-b", at: now.Add(-time.Hour)},
		listed{project: "q3", status: revier.StatusIdle, on: "rest-c", at: now.Add(-2 * time.Hour)})
	m, _, _ := listedWorld(t, 140, 40, agents...)
	if row := selectedRow(t, m); !strings.Contains(row, "rest-a") {
		t.Fatalf("selected = %q, want the agent that stopped last", row)
	}
	rows := strings.Join(listedRows(m), "\n")
	for _, want := range []string{"rest-b", "rest-c"} {
		if !strings.Contains(rows, want) {
			t.Errorf("rows in view = %q, want %s, the other agents at rest, under the row the list opened on", rows, want)
		}
	}
}

// With no done agent, the agent list opens on the first agent that asks or
// rests every time, the project list keeps its cursor and its query across the switch, and a raise
// of the popup opens on the projects.
func TestTheSwitchKeepsTheProjectListAndTheRaiseOpensOnIt(t *testing.T) {
	now := time.Now()
	m, _, _ := listedWorld(t, 140, 30,
		listed{project: "alpha", status: revier.StatusBlocked, on: "first", at: now},
		listed{project: "beta", status: revier.StatusIdle, on: "second", at: now})
	m, _ = press(m, "down")
	if row := selectedRow(t, m); !strings.Contains(row, "second") {
		t.Fatalf("selected = %q after down, want the second agent", row)
	}
	m = switched(m)
	m, _ = press(m, "b")
	if q := query(m); !strings.Contains(q, "b") || !strings.Contains(selectedRow(t, m), "beta") {
		t.Fatalf("query = %q, selected = %q; want the project query to select beta", q, selectedRow(t, m))
	}
	m = switched(m)
	if row := selectedRow(t, m); !strings.Contains(row, "first") {
		t.Errorf("selected = %q after switching back, want the agent that asks", row)
	}
	m = switched(m)
	if q := query(m); !strings.Contains(q, "b") || !strings.Contains(selectedRow(t, m), "beta") {
		t.Errorf("query = %q, selected = %q after the round trip; want the project list as it was left", q, selectedRow(t, m))
	}

	m = switched(m).Raised()
	if q := query(m); !strings.Contains(q, "filter projects") {
		t.Errorf("query line = %q after a raise, want the projects with no query, as Esc leaves them", q)
	}
}

// Typing filters the agents by what they are on and by where, and Esc clears
// the query before it leaves.
func TestTypingFiltersTheAgentList(t *testing.T) {
	m, _, _ := listedWorld(t, 140, 30,
		listed{project: "alpha", status: revier.StatusIdle, on: "review the parser"},
		listed{project: "beta", status: revier.StatusIdle, on: "fix the build"})
	m = typeInto(m, "build")
	if rows := listedRows(m); len(rows) != 1 || !strings.Contains(rows[0], "fix the build") {
		t.Errorf("rows = %q, want the agent the query matches", rows)
	}
	if rule := ruleLine(m); !strings.Contains(rule, "1/2") {
		t.Errorf("rule = %q, want the count of the rows the query left", rule)
	}
	m, cmd := press(m, "esc")
	if cmd != nil || len(listedRows(m)) != 2 {
		t.Errorf("after esc: %d rows, command %v; want the query cleared and nothing else", len(listedRows(m)), cmd)
	}
	m = typeInto(m, "beta")
	if rows := listedRows(m); len(rows) != 1 || !strings.Contains(rows[0], "fix the build") {
		t.Errorf("rows = %q, want the agent of the project the query names", rows)
	}
}

// Enter on a row goes to the agent, as from the pane's Agents.
func TestEnterOnAnAgentRowGoesToTheAgent(t *testing.T) {
	m, rt, _ := listedWorld(t, 140, 30,
		listed{project: "alpha", status: revier.StatusIdle, on: "one"},
		listed{project: "beta", status: revier.StatusIdle, on: "two"})
	m, _ = press(m, "down")
	_, cmd := press(m, "enter")
	runAll(cmd)
	if !slices.Equal(rt.PanelFocuses, []revier.PanelID{"2"}) {
		t.Errorf("panel focuses = %v, want the second agent's panel", rt.PanelFocuses)
	}
}

// An agent in a workspace two projects match is a row under each, and a click
// on each row is two choices, not a double click: a second click on one row
// goes to the agent.
func TestClicksOnAnAgentsRowsUnderTwoProjectsAreNotADoubleClick(t *testing.T) {
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:shared", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude idle fix the build"})
	var raw []revier.Project
	for _, name := range []revier.ProjectName{"alpha", "beta"} {
		raw = append(raw, revier.Project{Name: name, Path: "/p/" + string(name), Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{
				Name: "session:shared", Launch: []string{"x"}, Match: revier.Match{Title: "^session:shared$"}}},
		}})
	}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "claude"}}}
	m, now := clocked(switched(resize(refreshed(t, c, hosttest.Prepare(raw), emptyState(t)), 120, 20)))
	if rows := listedRows(m); len(rows) != 2 {
		t.Fatalf("rows = %q, want the agent under each project", rows)
	}

	m = clickAt(m, 5, 5)
	*now = now.Add(100 * time.Millisecond)
	m, cmd := clickCell(m, 5, 7)
	runAll(cmd)
	if len(rt.PanelFocuses) != 0 {
		t.Fatalf("panel focuses = %v, want none: one click on each row", rt.PanelFocuses)
	}
	*now = now.Add(100 * time.Millisecond)
	_, cmd = clickCell(m, 5, 7)
	runAll(cmd)
	if !slices.Equal(rt.PanelFocuses, []revier.PanelID{"1"}) {
		t.Errorf("panel focuses = %v after a second click on the row, want the agent's panel", rt.PanelFocuses)
	}
}

// del on a row closes the agent's tab, as del on its row in the pane does.
func TestDelOnAnAgentRowClosesTheAgent(t *testing.T) {
	m, rt, _ := listedWorld(t, 140, 30,
		listed{project: "alpha", status: revier.StatusIdle, on: "one"},
		listed{project: "alpha", status: revier.StatusIdle, on: "two"})
	m, _ = press(m, "down")
	m, cmd := press(m, "delete")
	m, cmd = deliver(m, cmd)
	runAll(cmd)
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"2"}) {
		t.Errorf("closed panels = %v, want the second agent's", rt.ClosedPanels)
	}
	if q := query(m); !strings.Contains(q, "filter agents") {
		t.Errorf("query line = %q after the close, want the agent list still", q)
	}
}

// The rule totals the agents under it by state.
func TestTheAgentListsRuleTotalsItsRowsByState(t *testing.T) {
	m, _, _ := listedWorld(t, 140, 30,
		listed{project: "alpha", status: revier.StatusBlocked, on: "one"},
		listed{project: "alpha", status: revier.StatusIdle, on: "two"},
		listed{project: "beta", status: revier.StatusIdle, on: "three"})
	rule, _, _ := strings.Cut(ruleLine(m), "│")
	if !strings.Contains(rule, " 3 ") {
		t.Errorf("rule = %q, want the count of the agents", rule)
	}
	for _, want := range []string{" 1", " 2"} {
		if !strings.Contains(rule, want) {
			t.Errorf("rule = %q, want the total %q on it", rule, want)
		}
	}
}

// The pane names the agent as the project pane names a project: the agent in
// the title, and the project among the lines under it.
func TestTheAgentPaneNamesTheAgentAndItsProject(t *testing.T) {
	m, _, _ := listedWorld(t, 160, 30,
		listed{project: "alpha", status: revier.StatusBlocked, on: "Taskmgr tickets", said: "which one?",
			at: time.Now().Add(-4 * time.Minute), dir: "/p/alpha/.claude/worktrees/delete-key"})
	body := pane(m)
	for _, want := range []string{
		"Agent    Taskmgr tickets", "needs you", "Project  alpha",
		"Path     /p/alpha/.claude/worktrees/delete-key", "Git URL  https://example.com/alpha.git",
		"Harness  claude", "4 minutes ago",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("pane has no %q:\n%s", want, body)
		}
	}
	if at, project := strings.Index(body, "Agent "), strings.Index(body, "Project "); at < 0 || at > project {
		t.Errorf("the agent is not the pane's title:\n%s", body)
	}
}

// An activity too long for the pane's title wraps under itself, whole: the
// row cuts it, and the pane is where it is read.
func TestTheAgentPaneWrapsALongActivityWhole(t *testing.T) {
	m, _, _ := listedWorld(t, 120, 30, listed{project: "alpha", status: revier.StatusIdle, on: longActivity})
	head, _, _ := strings.Cut(pane(m), "─")
	if !strings.HasPrefix(head, "Agent    Reading") || strings.Contains(head, "…") || strings.Count(strings.TrimSpace(head), "\n") < 1 {
		t.Fatalf("pane title = %q, want the activity on more than one line, uncut", head)
	}
	// Without its breaks and indent, what the lines say is the activity.
	solid := func(s string) string { return strings.Join(strings.Fields(s), "") }
	if !strings.Contains(solid(head), solid(longActivity)) {
		t.Errorf("pane title = %q, want all of %q", head, longActivity)
	}
}

// The pane says the address revier reaches the agent by, and the name its
// harness gives it, under the harness line; an agent its harness names
// nothing has no such line.
func TestTheAgentPaneSaysTheAddressAndTheHarnessName(t *testing.T) {
	m, _, _ := listedWorld(t, 160, 30, listed{project: "alpha", status: revier.StatusIdle, on: "one", name: "alpha-a0"})
	body := pane(m)
	for _, want := range []string{"Address  alpha:home:1", "Harness  claude", "Name     alpha-a0"} {
		if !strings.Contains(body, want) {
			t.Errorf("pane has no %q:\n%s", want, body)
		}
	}
	m, _, _ = listedWorld(t, 160, 30, listed{project: "alpha", status: revier.StatusIdle, on: "one"})
	if body := pane(m); strings.Contains(body, "Name ") {
		t.Errorf("pane names an agent its harness names nothing:\n%s", body)
	}
}

// The pane says the model under the harness, as plain text; an agent whose
// harness says none has no such line.
func TestTheAgentPaneSaysTheModel(t *testing.T) {
	m, _, _ := listedWorld(t, 160, 30, listed{project: "alpha", status: revier.StatusIdle, on: "one", model: "\x1b[31mOpus 5.5\x07"})
	if body := pane(m); !strings.Contains(body, "Model    Opus 5.5") || strings.Contains(body, "\x07") {
		t.Errorf("pane does not say the model as plain text:\n%q", body)
	}
	m, _, _ = listedWorld(t, 160, 30, listed{project: "alpha", status: revier.StatusIdle, on: "one"})
	if body := pane(m); strings.Contains(body, "Model ") {
		t.Errorf("pane has a model line for an agent whose harness says none:\n%s", body)
	}
}

// The name is the harness's text, so what would move the cursor or recolour
// the terminal is dropped before the pane draws it.
func TestTheAgentPaneDrawsTheHarnessNameAsPlainText(t *testing.T) {
	m, _, _ := listedWorld(t, 160, 30, listed{project: "alpha", status: revier.StatusIdle, on: "one", name: "\x1b[31mred\x07\nline"})
	body := pane(m)
	if !strings.Contains(body, "Name     redline") || strings.Contains(body, "\x07") {
		t.Errorf("pane draws the name with its control text:\n%q", body)
	}
}

// The pane beside an agent list with no agent says how one gets there.
func TestAnEmptyAgentListsPaneSaysHowAgentsGetThere(t *testing.T) {
	_, m, _ := fileWorld(t, "alpha")
	m = switched(resize(m, 120, 24))
	if p := strings.Join(strings.Fields(pane(m)), " "); !strings.Contains(p, "Enter on a project in the project list opens it, and its agents show here.") {
		t.Errorf("pane = %q, want the way an agent gets on the list", p)
	}
}

// fourIdle is the agent list over four projects with an agent at rest each, and
// the cursor on the third.
func fourIdle(t *testing.T) (tui.Model, *hosttest.FakeRuntime) {
	t.Helper()
	var agents []listed
	for _, name := range []string{"alpha", "beta", "gamma", "omega"} {
		agents = append(agents, listed{project: name, status: revier.StatusIdle, on: "work of " + name})
	}
	m, rt, _ := listedWorld(t, 140, 30, agents...)
	m = downs(m, 2)
	if row := selectedRow(t, m); !strings.Contains(row, "work of gamma") {
		t.Fatalf("selected %q, want the third agent", row)
	}
	return m, rt
}

// A runtime that misses one survey, or several, closes no agent: the cursor is
// on the agent it was on once the runtime answers, so del closes that one.
func TestTheCursorIsOnItsAgentAfterTheRuntimeWasSilent(t *testing.T) {
	m, rt := fourIdle(t)
	m = silence(silence(m, rt), rt)
	m, _ = press(m, "down") // no row to move on
	m = survey(m)
	if row := selectedRow(t, m); !strings.Contains(row, "work of gamma") {
		t.Fatalf("selected %q once the runtime answers, want the agent selected before", row)
	}
	m, cmd := press(m, "delete")
	_, cmd = deliver(m, cmd)
	runAll(cmd)
	if !slices.Equal(rt.ClosedPanels, []revier.PanelID{"3"}) {
		t.Errorf("closed panels = %v, want the third agent's", rt.ClosedPanels)
	}
}

// An agent that ended while the runtime was silent hands the cursor to the row
// that took its place, as one that ends between two answers does.
func TestAnAgentThatEndedInASilenceHandsTheCursorToItsNeighbour(t *testing.T) {
	m, rt := fourIdle(t)
	m = silence(m, rt)
	in, err := rt.Instances(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rt.Remove(in[2].Ref)
	m = survey(m)
	if row := selectedRow(t, m); !strings.Contains(row, "work of omega") {
		t.Errorf("selected %q, want the agent after the one that ended", row)
	}
}

// A list opened while the runtime is silent opens on its row once the runtime
// answers, also after a key that had no row to act on, and so does a query typed
// meanwhile: neither had an agent to stay on.
func TestAListWithNoAgentYetOpensOnItsRowAfterASilence(t *testing.T) {
	agents := []listed{
		{project: "alpha", status: revier.StatusWorking, on: "work of alpha"},
		{project: "beta", status: revier.StatusIdle, on: "work of beta"},
	}
	m, rt, _ := listedSurface(t, 140, 30, agents...)
	m, _ = press(switched(silence(m, rt)), "down")
	if row := selectedRow(t, survey(m)); !strings.Contains(row, "work of beta") {
		t.Errorf("selected %q, want the agent at rest", row)
	}

	// The agent it was on when it was last open is no choice of this opening.
	m, rt, _ = listedWorld(t, 140, 30, agents...)
	m, _ = press(m, "up")
	m = switched(silence(switched(m), rt))
	m, _ = press(m, "down")
	if row := selectedRow(t, survey(m)); !strings.Contains(row, "work of beta") {
		t.Errorf("selected %q in a list opened again in a silence, want the agent at rest", row)
	}

	m, rt, _ = listedWorld(t, 140, 30, agents...)
	m, _ = press(m, "up")
	m = typeInto(silence(m, rt), "work")
	if row := selectedRow(t, survey(m)); !strings.Contains(row, "work of beta") {
		t.Errorf("selected %q with a query typed in the silence, want the match most worth a look", row)
	}
}

// A silence of the runtime does not scroll the list: every row is back in its
// place once the runtime answers.
func TestASilenceLeavesTheAgentListScrolledAsItWas(t *testing.T) {
	var agents []listed
	for i := range 30 {
		agents = append(agents, listed{project: fmt.Sprintf("project-%02d", i), status: revier.StatusIdle, on: fmt.Sprintf("work %02d", i)})
	}
	m, rt, _ := listedWorld(t, 60, 20, agents...)
	m = downs(m, 20)
	for range 3 {
		m, _ = press(m, "up")
	}
	before := listedRows(m)
	if m = survey(silence(m, rt)); !slices.Equal(listedRows(m), before) {
		t.Errorf("rows = %q, want %q", listedRows(m), before)
	}
}

// A query typed while the runtime is silent chooses the agent that it chooses
// while the runtime answers: a whole match before a done agent that holds the
// letters apart.
func TestAQueryTypedInASilenceChoosesAsAnyQuery(t *testing.T) {
	m, rt, _ := listedWorld(t, 140, 30,
		listed{project: "alpha", status: revier.StatusBlocked, on: "fix api"},
		listed{project: "beta", status: revier.StatusDone, on: "a pretty icon"})
	if row := selectedRow(t, typeInto(m, "api")); !strings.Contains(row, "fix api") {
		t.Fatalf("selected %q, want the whole match", row)
	}
	m = switched(switched(m))
	m = survey(typeInto(silence(m, rt), "api"))
	if row := selectedRow(t, m); !strings.Contains(row, "fix api") {
		t.Errorf("selected %q after a query in the silence, want the whole match", row)
	}
}

// ends is the ways to end a query over the agents that hold it to one letter or
// to a word: Esc, ctrl+u, and a Backspace for each letter.
var ends = map[string]func(m tui.Model, query string) tui.Model{
	"esc":    func(m tui.Model, _ string) tui.Model { return step(m, "esc") },
	"ctrl+u": func(m tui.Model, _ string) tui.Model { return clearField(m) },
	"backspace": func(m tui.Model, query string) tui.Model {
		for range query {
			m = step(m, "backspace")
		}
		return m
	},
}

// The end of a query leaves the cursor on the agent the query led to, however it
// ends.
func TestTheEndOfAnAgentQueryKeepsTheAgentItLedTo(t *testing.T) {
	for name, end := range ends {
		m, _ := fourIdle(t)
		m = step(m, "home")
		m = end(typeInto(m, "g"), "g")
		if row := selectedRow(t, m); !strings.Contains(row, "work of gamma") || len(listedRows(m)) != 4 {
			t.Errorf("%s: selected %q of %d rows, want the match among all four", name, row, len(listedRows(m)))
		}
	}
}

// A query of a word leads to its agent, and each letter that Backspace takes off
// it leaves the cursor there, though the shorter query holds more agents.
func TestAnAgentQueryThatGetsShorterKeepsTheAgent(t *testing.T) {
	m, rt := fourIdle(t)
	m = typeInto(m, "omega")
	silent := survey(ends["backspace"](silence(m, rt), "omega"))
	if row := selectedRow(t, silent); !strings.Contains(row, "work of omega") {
		t.Errorf("in a silence: selected %q, want the match", row)
	}

	m, _ = fourIdle(t)
	m = typeInto(m, "omega")
	for left := len("omega") - 1; left >= 0; left-- {
		m = step(m, "backspace")
		if row := selectedRow(t, m); !strings.Contains(row, "work of omega") {
			t.Fatalf("selected %q with %d letters left, want the match", row, left)
		}
	}
	m, _ = fourIdle(t)
	m = step(typeInto(m, "omz"), "backspace")
	if row := selectedRow(t, m); !strings.Contains(row, "work of omega") {
		t.Errorf("selected %q once the letter that matched nothing went, want the match again", row)
	}
}

// A query that no agent holds leads nowhere: its end goes back to the agent the
// cursor was on as the query began, also where the runtime was silent meanwhile,
// and to that agent's neighbour where it ended.
func TestTheEndOfAnAgentQueryWithNoMatchGoesBack(t *testing.T) {
	for name, end := range ends {
		began, _ := fourIdle(t)
		if row := selectedRow(t, end(typeInto(began, "zzzz"), "zzzz")); !strings.Contains(row, "work of gamma") {
			t.Errorf("%s: selected %q, want the agent the query began on", name, row)
		}

		m, rt := fourIdle(t)
		m = survey(end(silence(typeInto(m, "zzzz"), rt), "zzzz"))
		if row := selectedRow(t, m); !strings.Contains(row, "work of gamma") {
			t.Errorf("%s in a silence: selected %q, want the agent the query began on", name, row)
		}

		m, rt = fourIdle(t)
		m = typeInto(m, "zzzz")
		in, err := rt.Instances(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		rt.Remove(in[2].Ref)
		if row := selectedRow(t, end(survey(m), "zzzz")); !strings.Contains(row, "work of omega") {
			t.Errorf("%s after the agent ended: selected %q, want its neighbour", name, row)
		}
	}
}

// The runtime that goes silent under a query takes the match off the list, and
// not the cursor off its agent.
func TestAnAgentQueryThatEndsInASilenceKeepsTheAgentItLedTo(t *testing.T) {
	m, rt := fourIdle(t)
	m = survey(step(silence(typeInto(m, "omega"), rt), "esc"))
	if row := selectedRow(t, m); !strings.Contains(row, "work of omega") {
		t.Errorf("selected %q once the runtime answers, want the match", row)
	}
}
