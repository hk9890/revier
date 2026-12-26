package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// secondLine is the second line of the row of an agent of project p that said
// d, w cells wide at now, as plain text.
func secondLine(a revier.AgentView, p revier.ProjectName, d revier.AgentDetail, now time.Time, w int) string {
	row := agentLines(theme.Default(), newAgentItem(a, revier.Project{Name: p}, d, now), nil, w, false, false, false, false)
	_, second, _ := strings.Cut(ansi.Strip(row), "\n")
	return second
}

// A second line short of room cuts the project and the worktree, and keeps
// the tokens and the cache whole.
func TestANarrowAgentRowKeepsTheUsage(t *testing.T) {
	a := revier.AgentView{State: revier.AgentState{Harness: "claude", Dir: "/p/revier/.claude/worktrees/agent-key-starts"}}
	now := time.Now()
	d := revier.AgentDetail{Context: 62_074, CacheUntil: now.Add(40 * time.Minute)}
	usage := strings.TrimSpace(ansi.Strip(newAgentItem(a, revier.Project{}, d, now).usage(theme.Default(), func(s lipgloss.Style) lipgloss.Style { return s })))
	width := func(left string) int { return 2 + listedStateWidth + lipgloss.Width(left) + gridGap + usageWidth + 1 }
	for _, c := range []struct {
		width int
		want  string
	}{
		{80, "revier · agent-key-starts"},
		{width("revier · agent-k…"), "revier · agent-k…"},
	} {
		row := strings.TrimSpace(secondLine(a, "revier", d, now, c.width))
		if !strings.HasPrefix(row, c.want+" ") || !strings.HasSuffix(row, " "+usage) {
			t.Errorf("w=%d: second line = %q, want %q and the whole %q", c.width, row, c.want, usage)
		}
	}
}

// A row too narrow for the usage columns leaves them out rather than cut
// them.
func TestARowTooNarrowForTheUsageLeavesItOut(t *testing.T) {
	a := revier.AgentView{State: revier.AgentState{Harness: "claude"}}
	now := time.Now()
	d := revier.AgentDetail{Context: 62_074, CacheUntil: now.Add(40 * time.Minute)}
	if row := secondLine(a, "revier", d, now, 2+listedStateWidth+usageWidth); strings.Contains(row, "62k") {
		t.Errorf("second line = %q, want no usage", row)
	}
}

// The tokens and the cache stand in columns: whatever their widths, each
// ends at the same cell on every row, under the age.
func TestTheUsageColumnsLineUp(t *testing.T) {
	a := revier.AgentView{State: revier.AgentState{Harness: "claude"}}
	now := time.Now()
	ends := map[string]int{}
	for _, d := range []revier.AgentDetail{
		{Context: 840, CacheUntil: now.Add(3 * time.Minute)},
		{Context: 62_074, CacheUntil: now.Add(time.Hour)},
		{Context: 1_250_000, CacheUntil: now.Add(-time.Minute)},
		{Context: 75_000},
	} {
		row := secondLine(a, "revier", d, now, 80)
		tokens := shortTokens(d.Context)
		end := lipgloss.Width(row[:strings.Index(row, tokens)+len(tokens)])
		if was, ok := ends["tokens"]; ok && was != end {
			t.Errorf("%q: the tokens end at %d, want %d", row, end, was)
		}
		ends["tokens"] = end
		if minutes, _ := cacheLeft(now, d.CacheUntil); minutes != "" {
			if end := lipgloss.Width(strings.TrimRight(row, " ")); ends["cache"] != 0 && end != ends["cache"] {
				t.Errorf("%q: the cache ends at %d, want %d", row, end, ends["cache"])
			} else {
				ends["cache"] = end
			}
		}
	}
}

// In the pane, an agent its harness names keeps its second line before its
// usage is read, so the row does not grow a line when it comes; one with no
// name, no worktree and no usage has none.
func TestAPaneRowKeepsItsHeightUntilItsUsageComes(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		name  string
		lines int
	}{{"revier-c0", 2}, {"", 1}} {
		it := newAgentItem(revier.AgentView{State: revier.AgentState{Harness: "claude", Name: c.name}}, revier.Project{Name: "revier"}, revier.AgentDetail{}, now)
		if got := strings.Count(agentLines(theme.Default(), it, nil, 60, false, false, false, true), "\n") + 1; got != c.lines {
			t.Errorf("name %q: the pane row has %d lines, want %d", c.name, got, c.lines)
		}
	}
}

// The row leaves the harness's name to the pane: on a row it said the
// project a second time.
func TestAnAgentRowLeavesTheNameOut(t *testing.T) {
	a := revier.AgentView{State: revier.AgentState{Harness: "claude", Name: "revier-c0"}}
	if row := secondLine(a, "revier", revier.AgentDetail{}, time.Now(), 80); strings.Contains(row, "revier-c0") {
		t.Errorf("second line = %q, want no name", row)
	}
}

// The tokens and the cache are gray; the cache alone takes the warning colour
// in its last 20 minutes, and the expiring colour in its last 5.
func TestTheCacheIsLitOnlyInItsLastMinutes(t *testing.T) {
	th := theme.Default()
	th.Warning = lipgloss.NewStyle().Transform(func(s string) string { return "!" + strings.TrimSpace(s) })
	th.Expiring = lipgloss.NewStyle().Transform(func(s string) string { return "^" + strings.TrimSpace(s) })
	a := revier.AgentView{State: revier.AgentState{Harness: "claude"}}
	now := time.Now()
	for _, c := range []struct {
		until time.Duration
		want  string
	}{
		{40 * time.Minute, " 40m"},
		{9 * time.Minute, "!9m"},
		{3 * time.Minute, "^3m"},
		{-time.Minute, " --"},
	} {
		it := newAgentItem(a, revier.Project{Name: "revier"}, revier.AgentDetail{Context: 62_074, CacheUntil: now.Add(c.until)}, now)
		row := ansi.Strip(agentLines(th, it, nil, 80, false, false, false, false))
		if !strings.HasSuffix(strings.TrimRight(row, " "), c.want) || strings.Count(row, "!")+strings.Count(row, "^") != strings.Count(c.want, "!")+strings.Count(c.want, "^") {
			t.Errorf("cache %v: row = %q, want it to end in %q and nothing else lit", c.until, row, c.want)
		}
	}
}

// A token count fits its column, and a cache says its minutes rounded up,
// how urgent its last 20 and 5 minutes are, "--" once it is cold, and nothing
// where the harness said nothing.
func TestTheUsageAsTheRowSaysIt(t *testing.T) {
	for n, want := range map[int]string{0: "", 840: "840", 62_074: "62k", 999_999: "999k", 1_250_000: "1.2M", 1_299_999: "1.2M", 9_960_000: "9.9M", 12_500_000: "12M", 2_000_000_000: "999M"} {
		if got := shortTokens(n); got != want || lipgloss.Width(got) > tokensWidth {
			t.Errorf("shortTokens(%d) = %q, want %q in %d cells", n, got, want, tokensWidth)
		}
	}
	now := time.Now()
	for _, c := range []struct {
		until   time.Time
		want    string
		urgency cacheUrgency
	}{
		{time.Time{}, "", cacheCalm},
		{now.Add(time.Hour), "60m", cacheCalm},
		{now.Add(3 * time.Hour), "99m", cacheCalm},
		{now.Add(59*time.Minute + 30*time.Second), "60m", cacheCalm},
		{now.Add(20*time.Minute + time.Second), "21m", cacheCalm},
		{now.Add(20 * time.Minute), "20m", cacheCooling},
		{now.Add(5*time.Minute + time.Second), "6m", cacheCooling},
		{now.Add(5 * time.Minute), "5m", cacheExpiring},
		{now.Add(30 * time.Second), "1m", cacheExpiring},
		{now, "--", cacheCalm},
		{now.Add(-time.Hour), "--", cacheCalm},
	} {
		if got, urgency := cacheLeft(now, c.until); got != c.want || urgency != c.urgency || lipgloss.Width(got) > minutesWidth {
			t.Errorf("cacheLeft(%v) = %q, %v; want %q, %v", c.until.Sub(now), got, urgency, c.want, c.urgency)
		}
	}
}

// A row's text is bright where it says what the agent is on, its activity line
// or what it said last, and dim where it is the harness's name.
func TestOnlyAHarnessNameIsDim(t *testing.T) {
	th, now := theme.Default(), time.Now()
	for _, c := range []struct {
		name, activity, said, text string
		style                      lipgloss.Style
	}{
		{"a title", "New release", "All merged.", "New release", th.ProjectName},
		{"what it said last", "", "All merged.", "All merged.", th.ProjectName},
		{"its harness", "", "", "claude", th.NameDim},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := revier.AgentView{State: revier.AgentState{Harness: "claude", Activity: c.activity}}
			it := newAgentItem(a, revier.Project{Name: "revier"}, revier.AgentDetail{Message: c.said}, now)
			for _, sel := range []bool{false, true} {
				style := c.style
				if sel {
					style = th.OnSelection(style.Bold(true))
				}
				row := agentLines(th, it, nil, 60, sel, false, true, false)
				if want := style.Render(c.text); !strings.Contains(row, want) {
					t.Errorf("selected %v: row = %q, want %q in it", sel, row, want)
				}
			}
		})
	}
}

// No row is wider than the pane, however long its title, so a click and the
// hover land on the row drawn under the pointer.
func TestAPaneRowFitsThePane(t *testing.T) {
	m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, nil, "", t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	title := strings.Repeat("a very long window title ", 4)
	long := newAgentItem(revier.AgentView{Target: "a-long-target-name", Panel: "1234", State: revier.AgentState{
		Harness: "cursor-agent-with-a-long-name", Name: "a-long-session-name", Activity: title, Dir: "/p/" + title,
	}}, revier.Project{Name: "a-long-project-name"}, revier.AgentDetail{At: time.Now()}, time.Now())
	for _, w := range []int{20, 42, 60} {
		rows := []string{
			m.detailRow(targetRow{target: revier.TargetView{Name: "a-long-target-name", Key: "ctrl+shift+alt+u"}}, columnOf(nil, 0), w, false, false),
			agentLines(m.spun(), long, nil, w, true, false, true, false),
			agentLines(m.spun(), long, nil, w, true, false, true, true),
		}
		for _, row := range rows {
			for _, line := range strings.Split(row, "\n") {
				if got := lipgloss.Width(line); got > w {
					t.Errorf("w=%d: line %q is %d cells", w, ansi.Strip(line), got)
				}
			}
		}
	}
}

// The letters a query matched are lit where they are, after a character
// wider than a byte too: an activity line carries glyphs and dashes.
func TestTheMatchedLettersAreLitAfterAWideCharacter(t *testing.T) {
	upper := lipgloss.NewStyle().Transform(strings.ToUpper)
	label := "✳ fix remote"
	// The label holds fix whole and fre apart: the positions of the first are
	// wholeMatch's, and those of the second the scorer's.
	for query, want := range map[string]string{"fix": "✳ FIX remote", "fre": "✳ Fix REmote"} {
		ranks := ranked(ungrouped)(query, []string{label})
		if len(ranks) != 1 {
			t.Fatalf("filter ranks for %s = %v, want one match", query, ranks)
		}
		if got := highlight(label, ranks[0].MatchedIndexes, lipgloss.NewStyle(), upper); got != want {
			t.Errorf("highlight = %q, want the letters of %s lit: %q", got, query, want)
		}
	}

	m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, nil, "", t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	m.theme.Match = upper
	it := newAgentItem(revier.AgentView{State: revier.AgentState{Harness: "claude", Activity: "— wide dash, then words"}}, revier.Project{Name: "alpha"}, revier.AgentDetail{}, time.Now())
	matches := ranked(ungrouped)("then", []string{it.filterValue(true)})[0].MatchedIndexes
	if got := ansi.Strip(agentLines(m.spun(), it, matches, 60, false, false, false, true)); !strings.Contains(got, "THEN words") {
		t.Errorf("agent row = %q, want the letters of then lit", got)
	}
}

// A query that matches the second line lights its letters there: the
// worktree, in the list and in the pane, which leaves the project out. The
// harness's name is not on the row, so no query matches it.
func TestTheMatchedLettersAreLitOnTheSecondLine(t *testing.T) {
	m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, nil, "", t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	m.theme.Match = lipgloss.NewStyle().Transform(strings.ToUpper)
	it := newAgentItem(revier.AgentView{State: revier.AgentState{
		Harness: "claude", Name: "revier-c0", Activity: "one", Dir: "/p/revier/.claude/worktrees/delete-key"}}, revier.Project{Name: "revier"}, revier.AgentDetail{}, time.Now())
	if ranks := ranked(ungrouped)("c0", []string{it.filterValue(false)}); len(ranks) != 0 {
		t.Errorf("the query c0 matched %v, want the name not matched", ranks)
	}
	query, want := "delete", "DELETE-key"
	for _, inPane := range []bool{false, true} {
		matches := ranked(ungrouped)(query, []string{it.filterValue(inPane)})[0].MatchedIndexes
		if got := ansi.Strip(agentLines(m.spun(), it, matches, 80, false, false, false, inPane)); !strings.Contains(got, want) {
			t.Errorf("%s, in pane %v: agent row = %q, want %q", query, inPane, got, want)
		}
	}
}

// A name that holds the query whole has those letters lit, not the scattered
// ones the scorer prefers: it gives the p after the dash more than the p
// beside the a.
func TestAWholeMatchLightsItsOwnLetters(t *testing.T) {
	upper := lipgloss.NewStyle().Transform(strings.ToUpper)
	ranks := ranked(ungrouped)("cap", []string{"Cap-pool"})
	if len(ranks) != 1 {
		t.Fatalf("filter ranks = %v, want one match", ranks)
	}
	if got := highlight("Cap-pool", ranks[0].MatchedIndexes, lipgloss.NewStyle(), upper); got != "CAP-pool" {
		t.Errorf("highlight = %q, want the letters of cap lit together", got)
	}
}

// One band on the screen says where Enter acts. The agent a section keeps
// while the focus is elsewhere has the kept mark and no band; with the focus
// it has the cursor and the band.
func TestARowASectionKeepsHasTheKeptMarkAndNoBand(t *testing.T) {
	th := theme.Default()
	a := revier.AgentView{State: revier.AgentState{Harness: "claude", Activity: "Fixing the pane"}}
	it := newAgentItem(a, revier.Project{Name: "revier"}, revier.AgentDetail{}, time.Now())
	band := th.OnSelection(th.Path).Render(" ")

	kept := agentLines(th, it, nil, 60, true, false, false, true)
	if !strings.HasPrefix(ansi.Strip(kept), th.Glyphs.Kept) || strings.Contains(kept, band) {
		t.Errorf("kept row = %q, want the kept mark and no band", kept)
	}
	focused := agentLines(th, it, nil, 60, true, false, true, true)
	if !strings.HasPrefix(ansi.Strip(focused), th.Glyphs.Cursor) || !strings.Contains(focused, band) {
		t.Errorf("focused row = %q, want the cursor and the band", focused)
	}
}

// A path is cut between directories: its first one stays, and as many of its
// last ones as fit. A last directory too long to keep whole beside the first
// is cut inside its name.
func TestElideCutsInsideANameOnlyWhenNoWholeOneFits(t *testing.T) {
	for _, c := range []struct{ path, want string }{
		{"/tmp/claude-1000/s/4922/scratchpad/scratch/work/infra", "/tmp/…/scratch/work/infra"},
		{"~/dev/projects/revier/.claude/worktrees/tui-lookmax", "~/…/worktrees/tui-lookmax"},
		{"/srv/a-very-long-directory-name-that-will-not-fit", "/srv/a-v…that-will-not-fit"},
		// A trailing slash keeps the checkout's own name.
		{"/home/u/dev/projects/checkouts/revier/", "/home/…/checkouts/revier"},
		{"short/enough", "short/enough"},
		// A name of wide characters is measured and cut in cells.
		{"/srv/プロジェクト/ウェブサイトのコード", "/srv/プ…ェブサイトのコード"},
	} {
		if got := elide(c.path, 26); got != c.want || lipgloss.Width(got) > 26 {
			t.Errorf("elide(%q, 26) = %q, want %q", c.path, got, c.want)
		}
	}
}

// A path wraps after a slash, so no line ends inside a directory's name; one
// name wider than the line is cut where the line ends.
func TestWrapPathBreaksAfterASlash(t *testing.T) {
	for _, c := range []struct {
		path string
		want []string
	}{
		{"/tmp/claude-1000/s/49228/scratch/work/infra", []string{"/tmp/claude-1000/s/", "49228/scratch/work/", "infra"}},
		{"~/short", []string{"~/short"}},
		{"/a/abcdefghijklmnopqrstuvwxyz/b", []string{"/a/", "abcdefghijklmnopqrst", "uvwxyz/b"}},
		// A name of wide characters is cut by the columns it takes, between
		// two characters.
		{"/a/日本語のプロジェクト名です", []string{"/a/", "日本語のプロジェクト", "名です"}},
	} {
		if got := wrapPath(c.path, 20); !slices.Equal(got, c.want) {
			t.Errorf("wrapPath(%q, 20) = %q, want %q", c.path, got, c.want)
		}
	}
}

// A target's name cut to its column keeps its end behind a mark, so two names
// that share their start do not read alike, and a cut name does not read as
// whole.
func TestACutTargetNameKeepsItsEnd(t *testing.T) {
	m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, nil, "", t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	row := func(name string) string {
		return ansi.Strip(m.detailRow(targetRow{target: revier.TargetView{Name: revier.TargetName(name), Key: "ctrl+shift+j", Command: true}}, columnOf(nil, 0), 60, true, false))
	}
	if got := row("deploy-staging"); !strings.Contains(got, "dep…aging ") {
		t.Errorf("row = %q, want the name cut to dep…aging", got)
	}
	if got := row("tab"); strings.Contains(got, "…") {
		t.Errorf("row = %q, want a name that fits whole", got)
	}
}

// Two names that share their start and their end differ in the middle: the cut
// that would draw them alike gives way to one that keeps the start.
func TestNamesThatDifferInTheMiddleAreToldApart(t *testing.T) {
	names := []string{"test-unit-watch", "test-e2e-watch"}
	c := columnOf(names, detailNameWidth)
	for i, want := range []string{"test-uni…", "test-e2e…"} {
		if got := c.cell(names[i], lipgloss.NewStyle(), lipgloss.NewStyle()); got != want+" " {
			t.Errorf("%s = %q, want %q", names[i], got, want)
		}
	}
}

// Two names that the cut in the middle draws alike take the cut at the end, and
// leave the other names of the table theirs: cut at the end too, two names that
// differ at theirs would read as one.
func TestNamesCutAlikeLeaveTheOthersTheirCut(t *testing.T) {
	names := []string{"documentation-site", "documentation-api", "test-unit-watch", "test-e2e-watch"}
	c := columnOf(names, detailNameWidth)
	drawn := map[string]string{}
	for _, name := range names {
		got := c.cell(name, lipgloss.NewStyle(), lipgloss.NewStyle())
		if other, ok := drawn[got]; ok {
			t.Errorf("%s and %s are both drawn %q", other, name, got)
		}
		drawn[got] = name
	}
}

// Each name of a column keeps the part that tells it apart: one pair that the
// cut in the middle draws alike changes the cut of that pair alone, and a pair
// that shares its start and its end too shows where it differs.
func TestNoTwoNamesOfAColumnReadAlike(t *testing.T) {
	wide := []string{"デプロイ・ステージング・東京・監視", "デプロイ・ステージング・大阪・監視"}
	for _, tc := range []struct {
		names []string
		width int
		want  []string
	}{
		{
			[]string{"test-unit-watch", "test-e2e-watch", "deploy-to-staging", "deploy-to-production", "logs"}, detailNameWidth,
			[]string{"test-uni…", "test-e2e…", "dep…aging", "dep…ction", "logs"},
		},
		{
			[]string{"integration-tests-api-watch", "integration-tests-web-watch", "integration-tests-api-serve", "integration-tests-web-serve"}, detailNameWidth,
			[]string{"…pi-watch", "…eb-watch", "…pi-serve", "…eb-serve"},
		},
		{[]string{"collector-of-metrics-a-in-production", "collector-of-metrics-b-in-production"}, detailNameWidth, []string{"…cs-a-in…", "…cs-b-in…"}},
		{[]string{"release-1.1.1", "release-1.1.1.1"}, detailNameWidth, []string{"…1.1", "…1.1.1"}},
		{[]string{"integration-tests-api-watch", "integration-tests-api-watch-api-watch"}, detailNameWidth, nil},
		{wide, 13, nil},
	} {
		c := columnOf(tc.names, tc.width)
		drawn := map[string]string{}
		for i, name := range tc.names {
			got := ansi.Strip(c.cell(name, lipgloss.NewStyle(), lipgloss.NewStyle()))
			if other, ok := drawn[got]; ok {
				t.Errorf("%s and %s both read %q", other, name, got)
			}
			drawn[got] = name
			if w := lipgloss.Width(got); w != c.width {
				t.Errorf("%s = %q, %d cells wide, want %d", name, got, w, c.width)
			}
			if tc.want != nil && strings.TrimSpace(got) != tc.want[i] {
				t.Errorf("%s = %q, want %q", name, got, tc.want[i])
			}
		}
	}
}

// The mark that ends a cut text takes the style of the text it ends, so a
// cut name on a selected row keeps its colour and the row's background.
func TestEllipsisMarksTheCutInTheTextsStyle(t *testing.T) {
	th := theme.Default()
	got := ellipsis(th.Header.Render("deploy-staging"), 9)
	if plain := ansi.Strip(got); plain != "deploy-s…" {
		t.Errorf("ellipsis = %q, want deploy-s…", plain)
	}
	if want := th.Header.Render("deploy-s…"); got != want {
		t.Errorf("ellipsis = %q, want the mark inside the style: %q", got, want)
	}
}

// A subtitle too narrow to keep its words and its path whole is cut at its
// end with a mark.
func TestANarrowPathNoteEndsInAMark(t *testing.T) {
	got := ansi.Strip(pathNote(theme.Default(), "warnings and errors of this machine, from ", "~/state/logs", "", 20))
	if got != " warnings and error…" {
		t.Errorf("pathNote = %q, want the line cut at 20 cells with a mark", got)
	}
}

// A project name too long for the pane's top line is cut with a mark, and the
// key hint keeps its place; the pointer's reach is the width drawn.
func TestALongProjectNameKeepsTheEditHint(t *testing.T) {
	m := NewWithoutWaits(&core.Core{Runtime: hosttest.NewRuntime("rt")}, nil, "", t.TempDir(), &config.Config{}, time.Second, theme.Default(), "")
	const w = 50
	name := revier.ProjectName("this-is-a-really-long-project-name-that-should-overflow")
	got := ansi.Strip(m.nameButton(name, w))
	if !strings.Contains(got, "… edit alt+e") || lipgloss.Width(got) > w {
		t.Errorf("button = %q, want the name cut with a mark and the edit hint within %d cells", got, w)
	}
	if reach := nameButtonStart + m.nameButtonWidth(name, w); reach != lipgloss.Width(got) {
		t.Errorf("the pointer reaches %d cells, the button is %d", reach, lipgloss.Width(got))
	}
	if got := ansi.Strip(m.nameButton("demo", w)); got != "Project  demo edit alt+e " {
		t.Errorf("button = %q, want a short name whole", got)
	}
}

// Target names that share their start are told apart wherever the row has
// room: in the pane, and in the plans of a shutdown, a pause and a restore.
// The states stand in one column, and a pane too narrow for the names keeps
// the ends that tell them apart.
func TestNamesThatShareTheirStartAreShownWhole(t *testing.T) {
	names := []string{"documentation-site", "documentation-api"}
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Ledger: &hosttest.FakeLedger{}, Probes: []revier.AgentProbe{hosttest.TitleProbe{Harness: "agent"}}}
	targets := []revier.Target{{Name: "home", Home: true, Runtime: &revier.Realization{Launch: []string{"x"}, Match: revier.Match{Title: "^home$"}}}}
	saved := session.Project{Name: "demo"}
	for i, name := range names {
		rt.Add(name, "", revier.Panel{ID: revier.PanelID(fmt.Sprint(i + 1)), Kind: revier.PanelTool, Title: "agent idle", Command: []string{"agent"}})
		targets = append(targets, revier.Target{Name: revier.TargetName(name), Key: "ctrl-alt-shift-f1" + fmt.Sprint(i),
			Runtime: &revier.Realization{Launch: []string{"x"}, Match: revier.Match{Title: "^" + name + "$"}}})
		saved.Targets = append(saved.Targets, session.Target{Name: revier.TargetName(name)})
	}
	projects := hosttest.Prepare([]revier.Project{{Name: "demo", Path: t.TempDir(), Targets: targets}})
	report := c.Survey(t.Context(), projects)
	th := theme.Default()

	drawn := map[string]func(w int) string{
		"pane": func(w int) string {
			m := onTerminal(t, projects, t.TempDir(), 140, 40)
			m.report, m.views, m.surveyed = report, report.Views, true
			m.reload()
			return m.facts(report.Views[0], w)
		},
		"shutdown plan": func(w int) string {
			s := &shutdown{planned: true, plan: c.ShutdownPlan(report, "", core.ShutdownAll)}
			return s.detail(surface{theme: th, spun: th, pane: w, rows: 40})
		},
		"pause plan": func(w int) string {
			p := pauseScreen{rows: c.PausePlan(report, core.PauseScope{})}
			return joinRows(p.blocks(th, w))
		},
		"restore plan": func(w int) string {
			sf := surface{theme: th, spun: th, views: report.Views, projects: projects}
			s := session.Session{Projects: []session.Project{saved}}
			return joinRows(restoreSteps(sf, s, c.RestorePreview(s, report, projects), w, true))
		},
	}
	for what, draw := range drawn {
		t.Run(what, func(t *testing.T) {
			wide := ansi.Strip(draw(64))
			at := -1
			for _, line := range strings.Split(wide, "\n") {
				if !strings.Contains(line, "documentation-") {
					continue
				}
				for _, state := range []string{" running", " idle"} {
					if i := strings.Index(line, state); i >= 0 {
						if at >= 0 && at != i {
							t.Errorf("states in columns %d and %d:\n%s", at, i, wide)
						}
						at = i
					}
				}
			}
			for _, name := range names {
				if !strings.Contains(wide, name) {
					t.Errorf("%s is cut:\n%s", name, wide)
				}
			}
			for _, line := range strings.Split(ansi.Strip(draw(36)), "\n") {
				if lipgloss.Width(line) > 36 {
					t.Errorf("at 36 columns, line %q is %d wide", line, lipgloss.Width(line))
				}
				if strings.Contains(line, "doc") && !strings.Contains(line, "ite") && !strings.Contains(line, "api") {
					t.Errorf("at 36 columns, line %q lost the end that tells the names apart", line)
				}
			}
		})
	}
}

// joinRows is every block of a plan, whole.
func joinRows(blocks []planBlock) string {
	var b strings.Builder
	for _, p := range blocks {
		b.WriteString(p.rows)
	}
	return b.String()
}

// A row with no age ends in a blank cell, as one with an age does, so a long
// title does not run into the pane's divider. The band of a selected row fills it.
func TestAnAgentRowWithNoAgeEndsInABlankCell(t *testing.T) {
	it := newAgentItem(revier.AgentView{State: revier.AgentState{Harness: "codex", Activity: strings.Repeat("a long title ", 10)}},
		revier.Project{Name: "demo"}, revier.AgentDetail{}, time.Now())
	if it.age != "" {
		t.Fatalf("age = %q, want an agent with none", it.age)
	}
	for _, inPane := range []bool{false, true} {
		for _, line := range strings.Split(ansi.Strip(agentLines(theme.Default(), it, nil, 57, true, false, true, inPane)), "\n") {
			if lipgloss.Width(line) != 57 || !strings.HasSuffix(line, " ") {
				t.Errorf("in the pane %v: line = %q, want 57 cells and the last one blank", inPane, line)
			}
		}
	}
}
