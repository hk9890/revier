package tui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
)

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
	if !strings.HasSuffix(q, " filter alt+f") {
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

// filterExpression is the filter screen's line that shows the filter as an
// expression, the first under the rule.
func filterExpression(m tui.Model) string { return lines(m)[chromeLines] }

// valueRow is the filter screen's line of the value column that holds
// text, trimmed, and "" where none does.
func valueRow(m tui.Model, text string) string {
	for _, l := range lines(m)[chromeLines+1:] {
		_, right, ok := strings.Cut(l, "│")
		if !ok {
			right = l
		}
		if strings.Contains(right, text) {
			return strings.TrimSpace(right)
		}
	}
	return ""
}

// The screen opens on the filter in use: the expression, each key with
// what it asks, and the values of the first key it chooses, each with how
// many projects have it and what tags.md says it means. The rule counts
// the projects the filter selects apart from the one listed anyway.
func TestTheFilterKeyOpensTheFilterScreen(t *testing.T) {
	m, _ := taggedWorld(t, "type=work")
	m, _ = press(m, "alt+f")
	s := screen(m)
	for _, want := range []string{"Filter the projects by their tags", "❯ find a tag", "2 of 4 projects · 1 more shown anyway",
		"type=work", "alt+e edit", "ctrl+u clear", "tab next key", "is work", "lang", "type is", "Who the work is for.",
		"For the employer.", "(not set)", "has no type"} {
		if !strings.Contains(s, want) {
			t.Errorf("the filter screen does not show %q:\n%s", want, s)
		}
	}
	if row := valueRow(m, "] work"); !strings.HasPrefix(row, "▌ [x] work") || !strings.Contains(row, " 2 ") {
		t.Errorf("work row = %q, want it chosen, under the cursor, with its 2 projects", row)
	}
	if f := footer(m); !strings.Contains(f, "space remove") || !strings.Contains(f, "alt+s save as default") {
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

// Space chooses values: two of one key are joined by or, not by and, which
// a project with one value of the key never holds; another key is joined
// by and. Each value counts the projects the other keys' choices leave.
func TestSpaceChoosesValuesOfOneKeyWithOr(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m = filterScreen(m) // on type: private, work, (not set)
	m, _ = press(m, " ")
	m, _ = press(m, "down")
	m, _ = press(m, " ")
	if e := filterExpression(m); !strings.Contains(e, "(type=private or type=work)") {
		t.Fatalf("expression = %q, want both values joined by or", e)
	}
	m, _ = press(m, "tab") // lang: go, rust, (not set)
	m, _ = press(m, " ")
	if e := filterExpression(m); !strings.Contains(e, "(type=private or type=work) and lang=go") {
		t.Fatalf("expression = %q, want lang joined by and", e)
	}
	if r := ruleLine(m); !strings.Contains(r, "1 of 4 projects · 1 more shown anyway") {
		t.Errorf("rule = %q, want alpha counted, and gamma apart", r)
	}
	m, _ = press(m, "shift+tab")
	if row := valueRow(m, "private"); !strings.Contains(row, "private       0") {
		t.Errorf("private row = %q, want no project left with lang=go", row)
	}
	m, _ = press(m, "enter")
	if !listedName(m, "alpha") || listedName(m, "beta") || listedName(m, "delta") {
		t.Errorf("the filter does not narrow the list to alpha:\n%s", screen(m))
	}
}

// alt+x turns a key to "is not": the projects without the key stay.
func TestAltXTurnsAKeyToIsNot(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m = filterScreen(m)
	m, _ = press(m, "tab")
	m, _ = press(m, " ") // go
	m, _ = press(m, "alt+x")
	if e := filterExpression(m); !strings.Contains(e, "lang!=go") {
		t.Fatalf("expression = %q, want go left out", e)
	}
	if !strings.Contains(screen(m), "is not go") || !strings.Contains(valueRow(m, "go "), "[-] go") {
		t.Errorf("the screen does not say lang is not go:\n%s", screen(m))
	}
	m, _ = press(m, "enter")
	for name, want := range map[string]bool{"alpha": false, "beta": true, "delta": true} {
		if got := listedName(m, name); got != want {
			t.Errorf("%s listed = %v, want %v under lang!=go:\n%s", name, got, want, screen(m))
		}
	}
}

// Typing finds a tag over every key, and enter chooses the one found, opens
// its key and ends the search; a second enter applies. Enter on a tag found
// that is chosen already keeps it.
func TestTypingFindsATagAndEnterChoosesIt(t *testing.T) {
	m, _ := taggedWorld(t, "type=work")
	m, _ = press(m, "alt+f")
	m = typeInto(m, "ru")
	if row := valueRow(m, "lang=rust"); !strings.HasPrefix(row, "▌ [ ] lang=rust") {
		t.Fatalf("row = %q, want lang=rust found under the cursor:\n%s", row, screen(m))
	}
	m, _ = press(m, "enter")
	if e := filterExpression(m); !strings.Contains(e, "type=work and lang=rust") {
		t.Fatalf("expression = %q, want rust chosen", e)
	}
	if q := query(m); !strings.Contains(q, "find a tag") || !strings.Contains(screen(m), "lang is") {
		t.Errorf("the search did not end on the key of the tag found:\n%s", screen(m))
	}
	m = typeInto(m, "work")
	m, _ = press(m, "enter")
	if e := filterExpression(m); !strings.Contains(e, "type=work and lang=rust") {
		t.Errorf("expression = %q, want enter on a chosen tag to keep it", e)
	}
	m, _ = press(m, "enter")
	if listedName(m, "alpha") || !listedName(m, "beta") {
		t.Errorf("the filter does not narrow the list to beta:\n%s", screen(m))
	}
}

// Esc ends a search before it closes the screen.
func TestEscEndsASearchFirst(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m, _ = press(m, "alt+f")
	m, _ = press(typeInto(m, "zz"), "esc")
	if s := screen(m); !strings.Contains(s, "Filter the projects by their tags") || !strings.Contains(s, "find a tag") {
		t.Errorf("esc did not end the search on the screen:\n%s", s)
	}
}

// A clause that names two keys stays as it is written, on an also row of
// its own, and space takes it out.
func TestAClauseOfTwoKeysStaysAndSpaceTakesItOut(t *testing.T) {
	m, _ := taggedWorld(t, "type=private or lang=rust")
	m, _ = press(m, "alt+f")
	if !strings.Contains(screen(m), "also  type=private or lang=rust") && !strings.Contains(screen(m), "also  (type=private or lang=rust)") {
		t.Fatalf("no also row for the clause:\n%s", screen(m))
	}
	m, _ = press(m, "shift+tab") // the last entry, the clause
	if !strings.Contains(screen(m), "names more than one key") {
		t.Fatalf("the clause is not open:\n%s", screen(m))
	}
	m, _ = press(m, " ")
	if e := filterExpression(m); !strings.Contains(e, "no filter: every project") {
		t.Errorf("expression = %q, want the clause taken out", e)
	}
}

// Choices that come back to the ones the screen opened on apply the filter
// as the user wrote it, not rewritten.
func TestTheSameChoicesKeepTheFilterAsWritten(t *testing.T) {
	m, _ := taggedWorld(t, "not lang=rust and type=work")
	m, _ = press(m, "alt+f")
	m, _ = press(m, " ")
	m, _ = press(m, " ")
	m, _ = press(m, "enter")
	if q := query(m); !strings.Contains(q, "filter: not lang=rust and type=work") {
		t.Errorf("query line = %q, want the filter as written", q)
	}
}

// ctrl+u clears every choice, and so does the clear button; a click on a
// key opens it, and a click on a value chooses it.
func TestClicksAndTheClearKey(t *testing.T) {
	m, _ := taggedWorld(t, "type=work")
	m, _ = press(m, "alt+f")
	m = clearField(m)
	if e := filterExpression(m); !strings.Contains(e, "no filter: every project") {
		t.Fatalf("expression = %q, want every choice cleared", e)
	}
	mr, _ := margins(m)
	click := func(m tui.Model, text string) tui.Model {
		for i, l := range lines(m) {
			if strings.Contains(l, text) {
				return clickAt(m, column(l, text)+1, mr+i)
			}
		}
		t.Fatalf("no line shows %q:\n%s", text, screen(m))
		return m
	}
	m = click(m, "  lang")
	if !strings.Contains(screen(m), "lang is") {
		t.Fatalf("a click on lang does not open it:\n%s", screen(m))
	}
	m = click(m, "rust ")
	if e := filterExpression(m); !strings.Contains(e, "lang=rust") {
		t.Fatalf("expression = %q, want the clicked value chosen", e)
	}
	m = click(m, "clear")
	if e := filterExpression(m); !strings.Contains(e, "no filter: every project") {
		t.Errorf("expression = %q, want the clear button to clear it", e)
	}
}

// The count follows the expression typed (alt+e), and counts the projects
// it selects apart from the ones listed anyway: gamma, whose agent waits.
// An expression that does not parse is pointed at where it stops, and is
// not applied.
func TestTheTypedExpressionCountsAndPointsAtAnError(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m = typeInto(filterText(m), "lang=go")
	if r := ruleLine(m); !strings.Contains(r, "1 of 4 projects · 1 more shown anyway") {
		t.Errorf("rule = %q, want alpha counted, and gamma apart", r)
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
	m, _ = press(m, "alt+e")
	if f := footer(m); !strings.Contains(f, "expected a tag key") {
		t.Errorf("footer = %q, want alt+e refused with the problem", f)
	}
}

// The tags follow the expression typed while it parses; alt+e goes back to
// them with it, and esc goes back to the choices before the typing.
func TestTheTypedExpressionShowsAsChoices(t *testing.T) {
	m, _ := taggedWorld(t, "type=work")
	m = typeInto(filterText(m), "lang=rust")
	if !strings.Contains(screen(m), "is rust") {
		t.Fatalf("the key column does not follow the expression:\n%s", screen(m))
	}
	m, _ = press(m, "esc")
	if e := filterExpression(m); !strings.Contains(e, "type=work") {
		t.Errorf("expression after esc = %q, want the choices before the typing", e)
	}
	m, _ = press(m, "alt+e")
	m = typeInto(clearField(m), "lang=rust")
	m, _ = press(m, "alt+e")
	if e := filterExpression(m); !strings.Contains(e, "lang=rust") || strings.Contains(e, "type=work") {
		t.Errorf("expression after alt+e = %q, want the one typed", e)
	}
}

// A value half typed is no value: each press that parses shows as the choice
// while it is typed, and only what the expression says at the end keeps a
// row, or nothing of it after esc. The search finds no half-typed one either.
func TestAHalfTypedValueKeepsNoRow(t *testing.T) {
	for end, want := range map[string]string{"alt+e": "python", "esc": ""} {
		m, _ := taggedWorld(t, "")
		m = typeInto(filterText(m), "lang=python")
		m, _ = press(m, end)
		m = typeInto(m, "pyt")
		var found []string
		for _, l := range lines(m) {
			if _, value, ok := strings.Cut(l, "lang=py"); ok {
				found = append(found, "py"+strings.Fields(value + " .")[0])
			}
		}
		if got := strings.Join(found, " "); !strings.HasPrefix(got, want) || (want == "" && got != "") || slices.Contains(found, "pyt") || slices.Contains(found, "pyth") || slices.Contains(found, "pytho") {
			t.Errorf("after %s the search finds %q, want %q alone:\n%s", end, found, want, screen(m))
		}
	}
}

// In a narrow window the words for no filter are cut, not the buttons, so a
// click on a button lands on it.
func TestTheFilterButtonsStayWholeInANarrowWindow(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m = resize(m, 42, 20)
	m, _ = press(m, "alt+f")
	e := filterExpression(m)
	if !strings.Contains(e, "alt+e edit") || !strings.Contains(e, "ctrl+u clear") {
		t.Fatalf("expression line = %q, want both buttons whole", e)
	}
	mr, _ := margins(m)
	m = clickAt(m, column(e, "edit")+1, mr+chromeLines)
	if !strings.Contains(footer(m), "back to the tags") && !strings.Contains(screen(m), "The tags show what") {
		t.Errorf("a click on edit does not open the expression:\n%s", screen(m))
	}
}

// Enter applies the filter; it lasts across a read of the files, and no
// choice clears it.
func TestEnterAppliesTheFilterAndAnEmptyOneClearsIt(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m, _ = press(typeInto(filterText(m), "lang=rust"), "enter")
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
	m, _ = press(filterScreen(m), "esc")
	if !listedName(m, "alpha") || !strings.Contains(query(m), "filter: type=work") {
		t.Errorf("esc changed the filter:\n%s", screen(m))
	}
}

// The config screen and the filter screen list the tag keys in one order: as
// tags.md writes them, then the others by name. A key that gets its first
// description moves among those of tags.md, and the cursor stays on it.
func TestTheTagKeysStandInTheOrderOfTagsMd(t *testing.T) {
	m, root := taggedWorld(t, "")
	project := "path = \"/tmp/alpha\"\n\n[tags]\nkind = \"app\"\nlang = \"go\"\ntype = \"work\"\nvisibility = \"public\"\nstage = \"beta\"\nteam = \"core\"\n"
	if err := os.WriteFile(config.ProjectFile(root, "alpha"), []byte(project), 0o644); err != nil {
		t.Fatal(err)
	}
	m = docWritten(t, m, root, "---\nkind:\n  description: What it is.\nlang:\n  description: The language.\ntype:\n  description: Who it is for.\n---\n")
	m = resize(survey(m), 140, 60)
	keys := func(m tui.Model) []string {
		var out []string
		for _, line := range lines(m)[chromeLines:] {
			fields := strings.Fields(strings.TrimLeft(line, " ▌▏"))
			if len(fields) > 0 && slices.Contains([]string{"kind", "lang", "stage", "team", "type", "visibility"}, fields[0]) {
				out = append(out, fields[0])
			}
		}
		return out
	}
	want := []string{"kind", "lang", "type", "stage", "team", "visibility"}
	filter, _ := press(m, "alt+f")
	if got := keys(filter); !slices.Equal(got, want) {
		t.Errorf("keys of the filter screen = %q, want %q:\n%s", got, want, screen(filter))
	}
	m, _ = press(step(filter, "esc"), "alt+c")
	if got := keys(m); !slices.Equal(got, want) {
		t.Errorf("keys of the config screen = %q, want %q:\n%s", got, want, screen(m))
	}

	m, _ = press(configOn(t, m, "team"), "enter")
	m, _ = press(typeInto(m, "Who owns it."), "enter")
	want = []string{"kind", "lang", "type", "team", "stage", "visibility"}
	if got := keys(m); !slices.Equal(got, want) || !strings.Contains(cursorOn(m), "Who owns it.") {
		t.Errorf("keys = %q with the cursor on %q, want %q and the tag described:\n%s", got, cursorOn(m), want, screen(m))
	}
}

// The save key applies the filter and writes it as [filter] default, from
// the choices and from the expression typed. The footer says so until the next
// press, and nothing of a filter that is only applied or was not written.
func TestTheSaveKeyWritesTheDefaultFilter(t *testing.T) {
	m, root := taggedWorld(t, "")
	m = filterScreen(m)
	m, _ = press(m, "tab")
	m, _ = press(m, " ")
	m, _ = press(m, "alt+s")
	if got := fileText(t, config.File(root)); !strings.Contains(got, "[filter]\ndefault = \"lang=go\"") {
		t.Errorf("config.toml =\n%s\nwant the default filter", got)
	}
	if f := footer(m); strings.TrimSpace(f) != "saved as the default filter" {
		t.Errorf("footer = %q, want the save said", f)
	}
	if listedName(m, "beta") || !listedName(m, "alpha") {
		t.Errorf("the saved filter is not applied:\n%s", screen(m))
	}
	press(typeInto(filterText(m), "lang=rust"), "alt+s")
	if got := fileText(t, config.File(root)); !strings.Contains(got, "default = \"lang=rust\"") {
		t.Errorf("config.toml =\n%s\nwant the typed default filter", got)
	}
	m, _ = press(filterScreen(m), "alt+s")
	if got := fileText(t, config.File(root)); !strings.Contains(got, "default = \"\"") {
		t.Errorf("config.toml =\n%s\nwant no default filter", got)
	}
	if f := footer(m); strings.TrimSpace(f) != "saved: no default filter" {
		t.Errorf("footer = %q, want the save of no filter said", f)
	}
	if m, _ = press(m, "down"); strings.Contains(footer(m), "saved") {
		t.Errorf("footer = %q after the next press, want its keys", footer(m))
	}
	if m, _ = press(filterScreen(m), "enter"); strings.Contains(footer(m), "saved") {
		t.Errorf("footer = %q after Enter, want no save said", footer(m))
	}
	if err := os.WriteFile(config.File(root), []byte("[filter\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if m, _ = press(filterScreen(m), "alt+s"); strings.Contains(footer(m), "saved") || !strings.Contains(screen(m), "Filter the projects by their tags") {
		t.Errorf("a save that failed is said to be done, or closes the screen:\n%s", screen(m))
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
	want := th.OnSelection(th.Attention).Render(` at 14: expected a tag key, "not" or "(", found the end`)
	if !strings.Contains(drawn(m), want) {
		t.Errorf("the Filter row does not say the problem in the colour of an error:\n%s", screen(m))
	}
	m = typeInto(m, "type=work)")
	if strings.Contains(screen(m), "expected a tag key") {
		t.Errorf("the problem is still said once the filter parses:\n%s", screen(m))
	}
}

// Where the row has no room beside the filter, the problem stands on lines of
// its own under it, in view also on a terminal whose last line is the row.
func TestTheConfigScreenSaysAFilterProblemUnderANarrowRow(t *testing.T) {
	const problem = `at 14: expected a tag key, "not" or "(", found the end`
	inColour(t)
	m, _ := taggedWorld(t, "")
	m, _ = press(m, "alt+c")
	m = configOn(t, m, "Filter")
	m, _ = press(m, "enter")
	m = typeInto(clearField(m), "lang=go and (")
	if row := selectedRow(t, resize(m, 120, 40)); !strings.Contains(row, problem) {
		t.Errorf("Filter row = %q at 120 columns, want the problem beside the filter", row)
	}
	for _, size := range [][2]int{{80, 24}, {90, 24}, {60, 20}, {60, 14}} {
		m = resize(m, size[0], size[1])
		fits(t, m, size[0])
		if row := selectedRow(t, m); !strings.Contains(row, "lang=go and (") || strings.Contains(row, "at 14") {
			t.Errorf("Filter row = %q at %v, want the filter alone", row, size)
		}
		if said := strings.Join(strings.Fields(ansi.Strip(screen(m))), " "); !strings.Contains(said, problem) {
			t.Errorf("the screen at %v does not say the problem whole:\n%s", size, screen(m))
		}
	}
	th := theme.Default()
	if want := th.Attention.Render(`at 14: expected a tag key, "not" or "(",`); !strings.Contains(drawn(m), want) {
		t.Errorf("the problem is not in the colour of an error:\n%s", drawn(m))
	}
	if m = typeInto(m, "type=work)"); strings.Contains(screen(m), "expected a tag key") {
		t.Errorf("the problem is still said once the filter parses:\n%s", screen(m))
	}
}

// The filter button shows its key while the query leaves room for it beside the
// whole filter. A query that needs the room drops the key and is not cut for it.
func TestTheFilterButtonShowsItsKeyWhereItHasRoom(t *testing.T) {
	button := func(m tui.Model) string {
		return strings.TrimRight(strings.Split(query(m), "│")[0], " ")
	}
	for _, tc := range []struct {
		filter, want string
		size         [2]int
	}{
		{"", " filter alt+f", [2]int{140, 40}},
		{"", " filter alt+f", [2]int{100, 30}},
		{"", " filter alt+f", [2]int{60, 20}},
		{"", "❯ filter projects     filter", [2]int{30, 20}},
		{"type=private", " filter: type=private alt+f", [2]int{140, 40}},
		{"type=private", " filter: type=…", [2]int{40, 20}},
	} {
		m, _ := taggedWorldAt(t, tc.filter, "gamma")
		m = resize(m, tc.size[0], tc.size[1])
		if got := button(m); !strings.HasSuffix(got, tc.want) {
			t.Errorf("under the filter %q at %v: query line = %q, want %q", tc.filter, tc.size, got, tc.want)
		}
	}
	agents, _ := taggedWorld(t, "")
	if got := button(switched(agents)); !strings.HasSuffix(got, " filter alt+f") {
		t.Errorf("on the agent list: query line = %q, want the key", got)
	}

	m, _ := taggedWorld(t, "")
	m = resize(m, 70, 24)
	keyed, unkeyed := false, false
	for typed := "x"; !unkeyed; typed += "x" {
		m = typeInto(m, "x")
		line := button(m)
		if !strings.Contains(line, "❯ "+typed+" ") {
			t.Fatalf("query line = %q, want the whole query %q", line, typed)
		}
		keyed = keyed || strings.HasSuffix(line, " filter alt+f")
		unkeyed = strings.HasSuffix(line, " filter")
	}
	if !keyed {
		t.Error("the first letter typed takes the key off the button")
	}
}

// The footer of a project leaves alt+f to the button where the button shows it
// with no query typed. It goes by that and not by the query, so no letter typed
// changes the footer.
func TestTheFooterNamesTheFilterKeyWhereTheButtonHasNoRoom(t *testing.T) {
	for filter, onButton := range map[string]bool{"": true, "type=private": true, longFilter: false} {
		m, _ := taggedWorldAt(t, filter, "gamma")
		m = resize(m, 175, 40)
		if got := strings.Contains(query(m), "alt+f"); got != onButton {
			t.Fatalf("under the filter %q the button shows its key = %v, want %v: %q", filter, got, onButton, query(m))
		}
		before := footer(m)
		if got := strings.Contains(before, "alt+f"); got == onButton {
			t.Errorf("under the filter %q, footer = %q, want alt+f in it = %v", filter, before, !onButton)
		}
	}

	_, c, projects := named(t, strings.Repeat("a", 90))
	m := typeInto(resize(refreshed(t, c, projects, emptyState(t)), 70, 24), "a")
	want := footer(m)
	for range 60 {
		if m = typeInto(m, "a"); footer(m) != want {
			t.Fatalf("footer = %q after a letter more, want %q", footer(m), want)
		}
	}
	if q := query(m); strings.Contains(q, "alt+f") {
		t.Errorf("query line = %q, want no room for the key", q)
	}
}

// A click on the key opens the filter screen, as one on the word does.
func TestAClickOnTheFilterButtonsKeyOpensTheScreen(t *testing.T) {
	m, _ := taggedWorld(t, "")
	x, y := cellOf(t, m, "alt+f")
	if m = clickAt(m, x+len("alt+f")-1, y); !strings.Contains(screen(m), "Filter the projects by their tags") {
		t.Errorf("a click on the key does not open the screen:\n%s", screen(m))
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

// The query keeps every blank typed at its end, and its cursor after them:
// a blank typed and the cursor's cell are no padding of the field.
func TestTheQueryKeepsItsCursorAfterATypedBlank(t *testing.T) {
	_, m, _ := fileWorld(t, "alpha", "beta")
	inColour(t)
	for _, typed := range []string{"a", "a ", "a  "} {
		n, _ := press(m, typed)
		before, _, cursor := strings.Cut(query(n), "\x1b[7")
		if !cursor {
			t.Errorf("query line after %q = %q, want the cursor drawn", typed, query(n))
			continue
		}
		if got := ansi.Strip(before); !strings.HasSuffix(got, "❯ "+typed) {
			t.Errorf("query before the cursor after %q = %q, want every blank typed", typed, got)
		}
	}
}

// ctrl+u on a clause no key holds takes the clause, and the entry it was
// on, away; the screen goes on with the keys that are left.
func TestClearingTheOpenClauseKeepsTheScreen(t *testing.T) {
	m, _ := taggedWorld(t, "type=private or lang=rust")
	m, _ = press(m, "alt+f")
	m, _ = press(m, "shift+tab") // the clause
	m = clearField(m)
	if e := filterExpression(m); !strings.Contains(e, "no filter: every project") || !strings.Contains(screen(m), "lang is") {
		t.Errorf("the screen does not go on at the last key:\n%s", screen(m))
	}
}

// A key column longer than the screen scrolls to the open key, and says
// how many keys are below.
func TestTheKeyColumnScrollsToTheOpenKey(t *testing.T) {
	m, _ := taggedWorld(t, "a=1 and b=1 and c=1 and d=1 and e=1 and f=1 and g=1 and h=1")
	m = resize(m, 140, 14)
	m, _ = press(m, "alt+f")
	if !strings.Contains(screen(m), "more") || strings.Contains(screen(m), "▏ h ") {
		t.Fatalf("the key column does not say more keys are below:\n%s", screen(m))
	}
	for range 7 { // from a, the first key chosen, to h
		m, _ = press(m, "tab")
	}
	if !strings.Contains(screen(m), "▏ h ") {
		t.Errorf("the open key is not in view:\n%s", screen(m))
	}
}

// While the expression is typed, a click on a value chooses nothing: the
// text is what enter applies.
func TestAClickWhileTheExpressionIsTypedChoosesNothing(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m = typeInto(filterText(m), "type=work")
	mr, _ := margins(m)
	for i, l := range lines(m) {
		if strings.Contains(l, "[ ] private") {
			m = clickAt(m, column(l, "private")+1, mr+i)
		}
	}
	if strings.Contains(screen(m), "is work, private") || strings.Contains(screen(m), "[x] private") {
		t.Errorf("a click chose a value while the expression is typed:\n%s", screen(m))
	}
}

// A chosen value no project has keeps its row once it is taken out, so a
// second space puts the same value back.
func TestAValueNoProjectHasKeepsItsRow(t *testing.T) {
	m, _ := taggedWorld(t, "lang=cobol")
	m, _ = press(m, "alt+f")
	m, _ = press(m, " ")
	m, _ = press(m, " ")
	if e := filterExpression(m); !strings.Contains(e, "lang=cobol") {
		t.Errorf("expression = %q, want cobol back", e)
	}
}

// Under a search a space is text: a value can hold one.
func TestASpaceInASearchIsText(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m, _ = press(m, "alt+f")
	m = typeInto(m, "wo k")
	if q := query(m); !strings.Contains(q, "❯ wo k") {
		t.Errorf("query = %q, want the space typed", q)
	}
	if e := filterExpression(m); !strings.Contains(e, "no filter: every project") {
		t.Errorf("expression = %q, want nothing chosen", e)
	}
}

// A query with no match under a tag filter names the filter too: the project or
// the agent can stand behind it.
func TestAQueryWithNoMatchNamesTheFilterInForce(t *testing.T) {
	m, _ := taggedWorld(t, "type=work")
	hidden := typeInto(m, "delta")
	if got := screen(hidden); !strings.Contains(got, `No project under the filter type=work matches "delta".`) || !strings.Contains(got, "alt+f changes it.") {
		t.Errorf("screen = %q, want the filter and its key named", got)
	}
	if got := screen(typeInto(switched(m), "zzz")); !strings.Contains(got, `No agent under the filter type=work matches "zzz".`) || !strings.Contains(got, "alt+f changes it.") {
		t.Errorf("agent list = %q, want the filter and its key named", got)
	}
	m, _ = taggedWorld(t, "")
	if got := screen(typeInto(m, "zzz")); !strings.Contains(got, `No project matches "zzz".`) || strings.Contains(got, "changes it") {
		t.Errorf("screen = %q with no filter, want the query alone blamed", got)
	}
}

// Under a search that finds nothing no row is under the cursor, so alt+x turns
// nothing: the key open before the search is not on the screen.
func TestAltXUnderASearchWithNoResultChangesNothing(t *testing.T) {
	m, _ := taggedWorld(t, "")
	m, _ = press(m, "alt+f")
	m, _ = press(m, " ")
	want := filterExpression(m)
	m = typeInto(m, "zzz")
	m, _ = press(m, "alt+x")
	if e := filterExpression(m); e != want || !strings.Contains(e, "type=private") {
		t.Errorf("expression = %q after alt+x with no row, want %q", e, want)
	}
	m = typeInto(clearField(m), "lang=go")
	m, _ = press(m, "alt+x")
	if e := filterExpression(m); !strings.Contains(e, "type=private and lang!=go") {
		t.Errorf("expression = %q, want alt+x to leave out the value found", e)
	}
}

// The footer of the filter screen names no key that does nothing where the
// cursor is: on a clause no key holds, with no tag at all, and under a search
// that finds nothing.
func TestTheFilterFooterNamesOnlyKeysThatAct(t *testing.T) {
	m, _ := taggedWorld(t, "lang=go or type=private")
	m, _ = press(m, "alt+f")
	m, _ = press(m, "shift+tab")
	if f := footer(m); !strings.Contains(f, "space remove") || strings.Contains(f, "alt+x") {
		t.Errorf("footer = %q on a clause, want space and no alt+x", f)
	}

	configRoot(t, "")
	_, _, c, projects := world(t, 1)
	bare := resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
	bare, _ = press(bare, "alt+f")
	if f := footer(bare); strings.Contains(f, "space") || strings.Contains(f, "alt+x") || !strings.Contains(f, "enter apply") {
		t.Errorf("footer = %q with no tag, want neither space nor alt+x", f)
	}

	m, _ = taggedWorld(t, "lang!=go")
	m, _ = press(m, "alt+f")
	m = typeInto(m, "zzz")
	if f := strings.TrimSpace(footer(m)); f != "esc end the search · ctrl+c quit" {
		t.Errorf("footer = %q under a search with no result, want the two keys that act", f)
	}
	m = typeInto(clearField(m), "lang=go")
	if f := footer(m); !strings.Contains(f, "enter choose") || !strings.Contains(f, "alt+x is ·") {
		t.Errorf("footer = %q on a value of a key that is not, want alt+x to say is", f)
	}
}

// A tag with an empty value is named as an expression writes it, on the filter
// screen, in the search, and on the config screen: a blank reads as a mistake
// of the drawing.
func TestAnEmptyTagValueIsNamed(t *testing.T) {
	m, root := taggedWorld(t, "")
	file := filepath.Join(config.ProjectsDir(root), "delta.toml")
	if err := os.WriteFile(file, []byte("path = \"/tmp/delta\"\n\n[tags]\ntype = \"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m = rewritten(t, m, root, sharedTargets)
	m = survey(m)

	m, _ = press(m, "alt+f")
	m = typeInto(m, `type=""`)
	if r := valueRow(m, `type=""`); !strings.HasPrefix(r, `▌ [ ] type=""`) {
		t.Fatalf("the search does not find the empty value by its name:\n%s", screen(m))
	}
	m, _ = press(m, "enter")
	for _, want := range []string{`[x] ""  `, `is ""`, `type=""`} {
		if !strings.Contains(screen(m), want) {
			t.Errorf("the filter screen does not show %q:\n%s", want, screen(m))
		}
	}
	m, _ = press(m, "esc")
	m, _ = press(m, "alt+c")
	if row := selectedRow(t, configOn(t, m, `""`)); !strings.Contains(row, "no description  1 project") {
		t.Errorf("row = %q, want the empty value with its count", row)
	}
}

// An expression wider than the screen is repeated from the part where it stops
// parsing, so the mark stands under the error at every width.
func TestTheMarkOfAnErrorPastTheEdgeStandsUnderIt(t *testing.T) {
	const long = "type=work and (lang=go or lang=rust) and not kind=poc and "
	for _, tc := range []struct {
		w     int
		typed string
		under string // what the line over the mark holds from the mark's column on
	}{
		{50, long + "and", "and"},
		{50, long, ""},
		{50, long + "and " + long, "and type=work"},
		{120, strings.Repeat(long, 2) + "and", "and"},
		{120, strings.Repeat(long, 2) + "and " + long, "and type=work"},
		{50, "type=\"日本語日本語日本語日本語日本語日本語日本語\" and and", "and"},
	} {
		m, _ := taggedWorld(t, "")
		m = typeInto(filterText(resize(m, tc.w, 14)), tc.typed)
		fits(t, m, tc.w)
		l := lines(m)
		at := slices.IndexFunc(l, func(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), "^") })
		if at < 0 {
			t.Errorf("no mark at %d columns for %q:\n%s", tc.w, tc.typed, screen(m))
			continue
		}
		over := l[at-1]
		if !strings.HasPrefix(strings.TrimSpace(over), "…") {
			t.Errorf("line = %q, want an ellipsis at its cut start", over)
		}
		if got := truncateTo(over, column(l[at], "^")); !strings.HasPrefix(got, tc.under) || (tc.under == "" && got != "") {
			t.Errorf("the mark at %d columns stands over %q, want %q:\n%s", tc.w, got, tc.under, screen(m))
		}
		if !strings.Contains(oneLine(m), "expected a tag key") {
			t.Errorf("the screen does not say what is wrong:\n%s", screen(m))
		}
	}
}

// truncateTo is a line from a column on.
func truncateTo(line string, column int) string { return ansi.TruncateLeft(line, column, "") }

// While the expression typed does not parse, the tags show the longest part of
// it before the error that does, and not what an earlier press said: "and" half
// typed is the tag key "an", which nobody wrote once the word is whole.
func TestAnExpressionThatStopsParsingShowsItsPartBeforeTheError(t *testing.T) {
	for _, tc := range []struct {
		typed string
		want  []string
	}{
		{"type=work and lang=go and and", []string{"is work", "is go"}},
		{"type=work and lang=go and ", []string{"is work", "is go"}},
		{"type=work and lang=", []string{"is work"}},
		{"type=work and (lang=go or ", []string{"is work"}},
		{"type=work lang", []string{"is work"}},
		{"type=\"work", nil},
		{"(type=work and lang=go", nil},
		{"and and", nil},
	} {
		m, _ := taggedWorld(t, "")
		m = typeInto(filterText(m), tc.typed)
		var got []string
		for _, l := range lines(m) {
			if key, _, ok := strings.Cut(l, "│"); ok {
				if _, choice, ok := strings.Cut(key, " is "); ok {
					got = append(got, "is "+strings.TrimSpace(choice))
				}
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("choices = %q for %q, want %q:\n%s", got, tc.typed, tc.want, screen(m))
		}
	}

	m, _ := taggedWorld(t, "")
	m = typeInto(filterText(m), "type=work and lang=go and and")
	if r := valueRow(m, "] work"); !strings.HasPrefix(r, "[x] work          1") {
		t.Errorf("row = %q, want the one project with work and go counted", r)
	}
}

// Under the width that has room for the key column, the heading of the open key
// says which of the keys it is and the key that opens the next; with the column
// the hint stands over it alone.
func TestANarrowFilterScreenSaysThatThereAreMoreKeys(t *testing.T) {
	m, _ := taggedWorld(t, "lang=go or type=private")
	m = resize(m, 56, 16)
	m, _ = press(m, "alt+f")
	for _, want := range []string{"type is  Who the", "lang is", "also"} {
		if l := lines(m)[chromeLines+2]; !strings.Contains(l, want) {
			t.Errorf("heading = %q, want it to start with %q", l, want)
		}
		m, _ = press(m, "tab")
	}
	for i := range 3 {
		if l, want := lines(m)[chromeLines+2], fmt.Sprintf("tab next key · %d of 3", i+1); !strings.HasSuffix(l, want) {
			t.Errorf("heading = %q, want it to end in %q", l, want)
		}
		fits(t, m, 56)
		m, _ = press(m, "tab")
	}
	if s := screen(resize(m, 120, 40)); strings.Count(s, "next key") != 1 || strings.Contains(s, "1 of 3") {
		t.Errorf("the hint is not over the key column alone at 120 columns:\n%s", s)
	}
	m = resize(m, 56, 16)
	if s := screen(typeInto(m, "go")); strings.Contains(s, "next key") {
		t.Errorf("a search has no open key, and names the next:\n%s", s)
	}
	m, _ = press(clearField(m), "alt+e")
	if s := screen(m); strings.Contains(s, "next key") {
		t.Errorf("tab opens no key while the expression is typed, and is named:\n%s", s)
	}
}

// The open key and the cursor stay on their tag when the files or the survey put
// another in its place: a key that sorts first, and a value more projects have.
func TestTheFilterCursorStaysOnItsTag(t *testing.T) {
	m, root := taggedWorld(t, "type=work or lang=go")
	m, _ = press(m, "alt+f")
	m, _ = press(m, "tab")
	m, _ = press(m, "down")
	on := func(why, heading, row string) {
		t.Helper()
		if s := screen(m); !strings.Contains(s, heading) {
			t.Fatalf("%q is not open %s:\n%s", heading, why, s)
		}
		if r := cursorOn(m); !strings.Contains(r, row) {
			t.Errorf("cursor on %q %s, want %s", r, why, row)
		}
	}
	on("at first", "lang is", "] rust")
	m = docWritten(t, m, root, strings.Replace(taggedDoc, "---\n", firstTag, 1))
	on("with a key added over it", "lang is", "] rust")

	gamma := filepath.Join(config.ProjectsDir(root), "gamma.toml")
	if err := os.WriteFile(gamma, []byte("path = \"/tmp/gamma\"\n[tags]\nlang = \"rust\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m = survey(rewritten(t, m, root, sharedTargets))
	on("once more projects have it", "lang is", "] rust")
	if r := valueRow(m, "] go"); strings.HasPrefix(r, "▌") {
		t.Errorf("the cursor moved to go:\n%s", screen(m))
	}

	m = typeInto(m, "r")
	m = downs(m, 1)
	tag := func() string {
		_, row, _ := strings.Cut(cursorOn(m), "▌")
		return strings.Fields(row)[2]
	}
	was := tag()
	m = docWritten(t, m, root, "---\nlang:\n  values:\n    rar: New.\n---\n")
	if got := tag(); got != was {
		t.Errorf("cursor on %s under a search after a value was added, want it on %s:\n%s", got, was, screen(m))
	}
	m = clearField(m)

	m, _ = press(m, "shift+tab")
	for range 5 {
		if !strings.Contains(screen(m), "names more than one key") {
			m, _ = press(m, "tab")
		}
	}
	m = docWritten(t, m, root, strings.Replace(taggedDoc, "---\n", firstTag, 1))
	if !strings.Contains(screen(m), "names more than one key") {
		t.Errorf("the clause is not open after a key was added:\n%s", screen(m))
	}
}

// Rows that the wheel scrolled off the cursor stay where they are at a survey.
func TestASurveyLeavesTheFilterRowsWhereTheWheelPutThem(t *testing.T) {
	m, root := taggedWorld(t, "")
	m = resize(m, 120, 9)
	m, _ = press(m, "alt+f")
	was := drawn(m)
	m = wheel(m, 80, tea.MouseWheelDown)
	scrolled := drawn(m)
	if scrolled == was {
		t.Fatalf("the wheel scrolls nothing:\n%s", screen(m))
	}
	if got := drawn(survey(m)); got != scrolled {
		t.Errorf("a survey scrolled the rows:\n%s", got)
	}

	gamma := filepath.Join(config.ProjectsDir(root), "gamma.toml")
	if err := os.WriteFile(gamma, []byte("path = \"/tmp/gamma\"\n[tags]\ntype = \"aaa\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m = survey(rewritten(t, m, root, sharedTargets))
	if strings.Contains(screen(m), "▌") {
		t.Errorf("a survey that sorts the values again brought the cursor back:\n%s", screen(m))
	}
}

// While the expression is typed, no value has the keys, so none has the
// cursor's bar and band.
func TestNoValueHasTheCursorWhileTheExpressionIsTyped(t *testing.T) {
	inColour(t)
	m, _ := taggedWorld(t, "")
	m, _ = press(resize(m, 120, 40), "alt+f")
	if row := cursorOn(m); !strings.Contains(row, "[ ]") {
		t.Fatalf("cursor on %q, want it on a value", row)
	}
	before := drawn(m)
	m, _ = press(m, "alt+e")
	m = typeInto(m, "type=work")
	for _, line := range lines(m) {
		if strings.Contains(line, "▌") && (strings.Contains(line, "[ ]") || strings.Contains(line, "[x]")) {
			t.Errorf("a value has the cursor while the expression is typed: %q", line)
		}
	}
	m, _ = press(clearField(m), "alt+e")
	if got := drawn(m); got != before {
		t.Errorf("the cursor's row is not back once the expression is closed:\n%s", screen(m))
	}
}
