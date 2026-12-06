package tui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

const taggedDoc = `---
type:
  description: Who the work is for.
  values:
    work: For the employer.
lang:
  description: The language it is written in.
---

Select type=work for the employer's projects.
`

// taggedWorld is a surface over four tagged projects: alpha and beta are
// work, gamma and delta private. An agent in gamma waits for the user, and
// one in delta is at rest. config.toml holds the shared targets and the
// filter given as [filter] default, and tags.md is taggedDoc. It returns the
// configuration root too.
func taggedWorld(t *testing.T, filter string) (tui.Model, string) {
	t.Helper()
	return taggedWorldAt(t, filter, "")
}

// taggedWorldAt is taggedWorld started on the project called start, as from
// its directory.
func taggedWorldAt(t *testing.T, filter string, start revier.ProjectName) (tui.Model, string) {
	t.Helper()
	text := sharedTargets
	if filter != "" {
		text += "\n[filter]\ndefault = \"" + filter + "\"\n"
	}
	root := configRoot(t, text)
	if err := os.WriteFile(config.TagDocFile(root), []byte(taggedDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := config.ProjectsDir(root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, tags := range map[string]string{
		"alpha": "type = \"work\"\nlang = \"go\"\n",
		"beta":  "type = \"work\"\nlang = \"rust\"\n",
		"gamma": "type = \"private\"\n",
		"delta": "type = \"private\"\n",
	} {
		body := "path = \"/tmp/" + name + "\"\n\n[tags]\n" + tags
		if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg, projects, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:gamma", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "asking"})
	rt.Add("session:delta", "kitty", revier.Panel{ID: "2", Kind: revier.PanelTool, Title: "resting"})
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{
		&hosttest.FakeProbe{Harness: "claude", Marker: "asking", State: revier.AgentState{Harness: "claude", Status: revier.StatusAttention, Activity: "needs a decision"}},
		&hosttest.FakeProbe{Harness: "claude", Marker: "resting", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Activity: "done for now"}},
	}}
	m, _ := clocked(tui.NewWithoutWaits(c, projects, stateWith(t, nil), cfg, time.Second, theme.Default(), start).StaticCursors())
	return resize(survey(m), 140, 40), root
}

// listedName reports whether the project list shows a row of the project.
func listedName(m tui.Model, name string) bool {
	return strings.Contains(listColumn(m), name)
}

// filterButtonCell is a terminal cell on the filter button, at the end of
// the query line.
func filterButtonCell(t *testing.T, m tui.Model) (x, y int) {
	t.Helper()
	line := query(m)
	at := strings.LastIndex(line, "filter")
	if at < 0 {
		t.Fatalf("query line = %q, want the filter button on it", line)
	}
	mr, _ := margins(m)
	return lipgloss.Width(line[:at]), mr + 2
}

// filterScreen is the surface with the filter screen opened by its key and
// the expression it opened with deleted.
func filterScreen(m tui.Model) tui.Model {
	m, _ = press(m, "alt+f")
	return clearField(m)
}

func TestTheSurfaceStartsWithTheDefaultFilter(t *testing.T) {
	m, _ := taggedWorld(t, "type=work")
	for name, want := range map[string]bool{"alpha": true, "beta": true, "gamma": true, "delta": false} {
		if got := listedName(m, name); got != want {
			t.Errorf("%s listed = %v, want %v under type=work:\n%s", name, got, want, screen(m))
		}
	}
	if q := query(m); !strings.Contains(q, "filter: type=work") {
		t.Errorf("query line = %q, want the button to name the filter", q)
	}
	if r := ruleLine(m); !strings.Contains(r, "3/4") {
		t.Errorf("rule = %q, want 3 of the 4 projects counted", r)
	}
}

func TestTheFilterButtonSaysFilterWithNoFilter(t *testing.T) {
	m, _ := taggedWorld(t, "")
	q := strings.TrimSpace(strings.Split(query(m), "│")[0])
	if !strings.HasSuffix(q, " filter") {
		t.Errorf("query line = %q, want it to end in the filter button", q)
	}
	for _, name := range []string{"alpha", "beta", "gamma", "delta"} {
		if !listedName(m, name) {
			t.Errorf("%s is not listed with no filter:\n%s", name, screen(m))
		}
	}
	if r := ruleLine(m); strings.Contains(r, "/") {
		t.Errorf("rule = %q, want the count alone with nothing narrowing the list", r)
	}
}

// The screen opens on the filter in use, with every tag under it: its
// projects and what tags.md says it means.
func TestTheFilterKeyOpensTheFilterScreen(t *testing.T) {
	m, _ := taggedWorld(t, "type=work")
	m, _ = press(m, "alt+f")
	s := screen(m)
	for _, want := range []string{"Filter the projects by their tags", "❯ type=work", "3 of 4 projects",
		"type", "Who the work is for.", "work", "2 projects", "For the employer.", "rust", "1 project"} {
		if !strings.Contains(s, want) {
			t.Errorf("the filter screen does not show %q:\n%s", want, s)
		}
	}
	if f := footer(m); !strings.Contains(f, "alt+s") || !strings.Contains(f, "apply") {
		t.Errorf("footer = %q, want the screen's keys", f)
	}
	m, _ = press(m, "alt+f")
	if strings.Contains(screen(m), "Filter the projects by their tags") {
		t.Errorf("the key that opened the screen does not close it:\n%s", screen(m))
	}
}

func TestAClickOnTheFilterButtonOpensTheFilterScreen(t *testing.T) {
	m, _ := taggedWorld(t, "")
	x, y := filterButtonCell(t, m)
	m = clickAt(m, x, y)
	if !strings.Contains(screen(m), "Filter the projects by their tags") {
		t.Errorf("a click on the button does not open the screen:\n%s", screen(m))
	}
}

// The count follows each key typed, and counts the rows the list would
// show: alpha, which lang=go holds for, and gamma, whose agent waits. An
// expression that does not parse is pointed at where it stops, and is not
// applied.
func TestTheFilterScreenCountsAndPointsAtAnError(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m = typeInto(filterScreen(m), "lang=go")
	if r := ruleLine(m); !strings.Contains(r, "2 of 4 projects") {
		t.Errorf("rule = %q, want alpha and gamma counted under lang=go", r)
	}
	m = typeInto(m, " and (")
	l := lines(m)
	at := -1
	for i := 1; i < len(l); i++ {
		if strings.Contains(l[i], "^ expected a tag key") {
			at = i
		}
	}
	if at < 0 || !strings.HasSuffix(l[at-1], " lang=go and (") {
		t.Fatalf("the screen does not point at the error under the expression:\n%s", screen(m))
	}
	if mark, end := column(l[at], "^"), column(l[at-1], "(")+1; mark != end {
		t.Errorf("the mark stands in column %d, want %d, where the expression ends:\n%s", mark, end, screen(m))
	}
	m, _ = press(m, "enter")
	if !strings.Contains(screen(m), "Filter the projects by their tags") {
		t.Errorf("enter applied an expression that does not parse:\n%s", screen(m))
	}
}

// Enter on a tag, or a click on it, adds it to the expression, joined by and.
func TestATagRowAddsItselfToTheExpression(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m = filterScreen(m)
	m, _ = press(m, "down") // lang
	m, _ = press(m, "enter")
	if q := query(m); !strings.Contains(q, "❯ lang") {
		t.Fatalf("input = %q, want the key added", q)
	}
	m = downs(m, 6) // type, then its values: private, work
	m, _ = press(m, "enter")
	if q := query(m); !strings.Contains(q, "❯ lang and type=work") {
		t.Fatalf("input = %q, want the value joined by and", q)
	}

	x, y := 0, -1
	for i, line := range lines(m) {
		if strings.Contains(line, "  rust ") {
			mr, _ := margins(m)
			x, y = column(line, "rust"), mr+i
		}
	}
	if y < 0 {
		t.Fatalf("no row shows rust:\n%s", screen(m))
	}
	m = clickAt(m, x, y)
	if q := query(m); !strings.Contains(q, "❯ lang and type=work and lang=rust") {
		t.Errorf("input = %q, want the clicked value added", q)
	}
}

// Enter applies the expression; the filter lasts across a read of the
// files, and an empty expression clears it.
func TestEnterAppliesTheFilterAndAnEmptyOneClearsIt(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m, _ = press(typeInto(filterScreen(m), "lang=rust"), "enter")
	if listedName(m, "alpha") || !listedName(m, "beta") {
		t.Fatalf("lang=rust does not narrow the list to beta:\n%s", screen(m))
	}
	if !strings.Contains(query(m), "filter: lang=rust") {
		t.Errorf("query line = %q, want the button to name the filter", query(m))
	}

	m, _ = update(m, tea.BlurMsg{})
	m, cmd := update(m, tea.FocusMsg{})
	m = run(m, cmd)
	if listedName(m, "alpha") || !listedName(m, "beta") {
		t.Errorf("the filter did not last across a read of the files:\n%s", screen(m))
	}

	m, _ = press(filterScreen(m), "enter")
	for _, name := range []string{"alpha", "beta", "gamma", "delta"} {
		if !listedName(m, name) {
			t.Errorf("%s is not listed once the filter is cleared:\n%s", name, screen(m))
		}
	}
}

// Esc closes the screen and leaves the filter as it was.
func TestEscLeavesTheFilterAsItWas(t *testing.T) {
	m, _ := taggedWorld(t, "type=work")
	m, _ = press(typeInto(filterScreen(m), "lang=rust"), "esc")
	if !listedName(m, "alpha") || !strings.Contains(query(m), "filter: type=work") {
		t.Errorf("esc changed the filter:\n%s", screen(m))
	}
}

// The save key applies the expression and writes it as [filter] default.
func TestTheSaveKeyWritesTheDefaultFilter(t *testing.T) {
	m, root := taggedWorld(t, "")
	m, _ = press(typeInto(filterScreen(m), "lang=go"), "alt+s")
	if got := fileText(t, config.File(root)); !strings.Contains(got, "[filter]\ndefault = \"lang=go\"") {
		t.Errorf("config.toml =\n%s\nwant the default filter", got)
	}
	if listedName(m, "beta") || !listedName(m, "alpha") {
		t.Errorf("the saved filter is not applied:\n%s", screen(m))
	}
}

// A project the filter hides shows while an agent there waits for the user,
// its name in the theme's mark for that, and so does that agent on the agent
// list; an agent at rest there does not.
func TestAnAgentThatWaitsShowsOutsideTheFilter(t *testing.T) {
	inColour(t)
	m, _ := taggedWorld(t, "type=work")
	m, _ = press(m, "down") // off gamma, which needs the user and is first
	if !strings.Contains(listColumn(m), theme.Default().Outside.Render("gamma")) {
		t.Errorf("gamma is not marked as outside the filter:\n%q", listColumn(m))
	}
	if strings.Contains(listColumn(m), theme.Default().Outside.Render("alpha")) {
		t.Errorf("alpha, which the filter holds for, is marked as outside it")
	}

	agents := switched(m)
	if s := listColumn(agents); !strings.Contains(s, "needs a decision") || strings.Contains(s, "done for now") {
		t.Errorf("agent list = \n%s\nwant gamma's waiting agent and not delta's agent at rest", s)
	}
	th := theme.Default()
	if !strings.Contains(listColumn(agents), th.OnSelection(th.Outside).Render("gamma")) { // the one agent, so the selected row
		t.Errorf("gamma's agent is not marked as outside the filter:\n%q", listColumn(agents))
	}
}

func TestTheConfigScreenListsTheTags(t *testing.T) {
	m, _ := taggedWorld(t, "type=work")
	m, _ = press(m, "alt+c")
	s := screen(m)
	for _, want := range []string{"Tags", "Filter", "type=work", "the tag filter revier starts with",
		"Who the work is for.", "4 projects", "For the employer.", "2 projects"} {
		if !strings.Contains(s, want) {
			t.Errorf("the config screen does not show %q:\n%s", want, s)
		}
	}
}

// configOn moves the config screen's cursor down to the row that holds text.
func configOn(t *testing.T, m tui.Model, text string) tui.Model {
	t.Helper()
	for range 60 {
		if strings.Contains(selectedRow(t, m), text) {
			return m
		}
		m, _ = press(m, "down")
	}
	t.Fatalf("no row of the config screen holds %q:\n%s", text, screen(m))
	return m
}

// The default filter is typed in place and written at once; one that does
// not parse is refused with its reason.
func TestTheConfigScreenWritesTheDefaultFilter(t *testing.T) {
	m, root := taggedWorld(t, "type=work")
	m, _ = press(m, "alt+c")
	m = configOn(t, m, "Filter")
	m, _ = press(m, "enter")
	m, _ = press(typeInto(clearField(m), "lang="), "enter")
	if f := footer(m); !strings.Contains(f, "expected a value after") {
		t.Errorf("footer = %q, want the parse error", f)
	}
	if got := fileText(t, config.File(root)); !strings.Contains(got, `default = "type=work"`) {
		t.Errorf("a refused filter changed config.toml:\n%s", got)
	}
	m, _ = press(typeInto(m, "go"), "enter")
	if got := fileText(t, config.File(root)); !strings.Contains(got, `default = "lang=go"`) {
		t.Errorf("config.toml =\n%s\nwant the new default", got)
	}
	if !strings.Contains(screen(m), "lang=go") {
		t.Errorf("the screen does not show the new default:\n%s", screen(m))
	}
}

// A default filter that does not parse is said in the Filter row's note while
// it is typed, in the colour of an error, before Enter refuses it.
func TestTheConfigScreenSaysAFilterProblemWhileItIsTyped(t *testing.T) {
	inColour(t)
	m, _ := taggedWorld(t, "")
	m, _ = press(m, "alt+c")
	m = configOn(t, m, "Filter")
	m, _ = press(m, "enter")
	m = typeInto(clearField(m), "lang=go and (")
	th := theme.Default()
	want := th.OnSelection(th.Attention).Render(` at 14: expected a tag key, not, or "(", found the end`)
	if !strings.Contains(drawn(m), want) {
		t.Errorf("the Filter row does not say the problem in the colour of an error:\n%s", screen(m))
	}
	m = typeInto(m, "type=work)")
	if strings.Contains(screen(m), "expected a tag key") {
		t.Errorf("the problem is still said once the filter parses:\n%s", screen(m))
	}
}

// longFilter is a default filter wider than a third of an 80-column query
// line.
const longFilter = "lang=go and (type=work or type=private) and not lang=rust"

// The filter button takes every column the query leaves, and a third of the
// line once the query typed needs the rest. Cut, it ends at a word or an
// operator, never inside a tag.
func TestTheFilterButtonGrowsIntoTheRoomTheQueryLeaves(t *testing.T) {
	m, _ := taggedWorld(t, longFilter)
	m = resize(m, 80, 30)
	shown := func(m tui.Model) string {
		_, button, ok := strings.Cut(query(m), "filter: ")
		if !ok {
			t.Fatalf("query line = %q, want the filter on the button", query(m))
		}
		return button
	}
	wide := shown(m)
	if !strings.HasPrefix(wide, "lang=go and (type=work or") {
		t.Errorf("button = %q, want it grown into the room the query leaves", wide)
	}
	m = typeInto(m, strings.Repeat("x", 40))
	narrow := shown(m)
	if len(narrow) >= len(wide) || !strings.Contains(query(m), strings.Repeat("x", 40)) {
		t.Errorf("query line = %q, want the button shrunk for the query typed", query(m))
	}
	for _, b := range []string{wide, narrow} {
		head, cut := strings.CutSuffix(b, "…")
		if !cut || !strings.HasPrefix(longFilter, head) {
			t.Fatalf("button = %q, want the start of the filter, cut", b)
		}
		next, last := longFilter[len(head)], head[len(head)-1]
		if !strings.ContainsRune(" )=", rune(next)) && !strings.ContainsRune(" (=", rune(last)) {
			t.Errorf("button = %q is cut inside a word", b)
		}
	}
	x, y := filterButtonCell(t, m)
	if m = clickAt(m, x, y); !strings.Contains(screen(m), "Filter the projects by their tags") {
		t.Errorf("a click on the shrunk button does not open the screen:\n%s", screen(m))
	}
}

// Enter on a value types its description, written to tags.md at once and
// shown.
func TestTheConfigScreenWritesATagDescription(t *testing.T) {
	m, root := taggedWorld(t, "")
	m, _ = press(m, "alt+c")
	m = configOn(t, m, "  rust")
	m, _ = press(m, "enter")
	m, _ = press(typeInto(m, "Rust code."), "enter")
	if got := fileText(t, config.TagDocFile(root)); !strings.Contains(got, "rust: Rust code.") {
		t.Errorf("tags.md =\n%s\nwant rust described", got)
	}
	if !strings.Contains(screen(m), "Rust code.") {
		t.Errorf("the screen does not show the new description:\n%s", screen(m))
	}
}

// A tags.md that does not parse is said in the Tags section, which then
// offers no description to change.
func TestABrokenTagDocIsSaidOnTheConfigScreen(t *testing.T) {
	m, root := taggedWorld(t, "")
	if err := os.WriteFile(config.TagDocFile(root), []byte("---\ntype: [\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ = update(m, tea.BlurMsg{})
	m, cmd := update(m, tea.FocusMsg{})
	m = run(m, cmd)
	m, _ = press(m, "alt+c")
	s := screen(m)
	if !strings.Contains(s, "tags.md") || strings.Contains(s, "  rust") {
		t.Errorf("the Tags section does not say tags.md is broken, or still lists tags:\n%s", s)
	}
}

// A tag typed on the project screen is offered from the catalog, with what
// it means, and tab takes the offer.
func TestTheProjectScreenSuggestsKnownTags(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m, _ = press(m, "alt+e")
	m = downs(m, 50) // the row that adds a tag
	m, _ = press(m, "enter")
	m = typeInto(m, "ty")
	if s := screen(m); !strings.Contains(s, "tab type=") || !strings.Contains(s, "Who the work is for.") {
		t.Fatalf("the screen does not offer type=:\n%s", s)
	}
	m, _ = press(m, "tab")
	m = typeInto(m, "w")
	if s := screen(m); !strings.Contains(s, "tab type=work") || !strings.Contains(s, "For the employer.") {
		t.Errorf("the screen does not offer type=work:\n%s", s)
	}

	m, _ = press(m, "esc")
	m, _ = press(m, "up") // the last tag, type
	m, _ = press(m, "enter")
	m = typeInto(clearField(m), "p")
	if s := screen(m); !strings.Contains(s, "tab private") {
		t.Errorf("a tag's row does not offer its key's values:\n%s", s)
	}
}

// The open tags row says under each tag what tags.md says it means: its
// value's description, else its key's. tags.md is read again with the files.
func TestTheOpenTagsRowSaysWhatEachTagMeans(t *testing.T) {
	m, _, _ := projectSurface(t, manyTagsProject, hosttest.NewRuntime("rt"))
	root := os.Getenv("REVIER_CONFIG_HOME")
	doc := "---\nalpha:\n  description: The first key.\n  values:\n    first-value-of-many: The first value.\nbravo:\n  description: The second key.\n---\n"
	if err := os.WriteFile(config.TagDocFile(root), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ = update(m, tea.BlurMsg{})
	m, cmd := update(m, tea.FocusMsg{})
	m = run(m, cmd)
	x, y := paneCell(t, m, "Tags")
	m = clickAt(m, x, y)
	p := pane(m)
	for _, want := range []string{"The first value.", "The second key."} {
		if !strings.Contains(p, want) {
			t.Errorf("the open row does not say %q:\n%s", want, p)
		}
	}
	if strings.Contains(p, "The first key.") {
		t.Errorf("the open row says the key's description where its value has one:\n%s", p)
	}
}
