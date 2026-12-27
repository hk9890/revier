package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// A delete question keeps its answers whole, the y first, and cuts the name
// it asks about to fit; a narrow footer says the answers short.
func TestADeleteQuestionKeepsItsAnswers(t *testing.T) {
	th := theme.Default()
	name := "a-target-with-a-very-long-name-indeed"
	wide := ansi.Strip(dropLine(th, name, 120, "delete target %q from every project?", "delete %q?"))
	if !strings.Contains(wide, `"`+name+`"`) || !strings.HasSuffix(wide, "y delete · any other key keep") {
		t.Errorf("wide question = %q, want the name whole and the answers", wide)
	}
	narrow := dropLine(th, name, 50, "delete target %q from every project?", "delete %q?")
	if got := ansi.Strip(narrow); !strings.HasSuffix(got, "y delete · other keep") || !strings.Contains(got, "…") {
		t.Errorf("narrow question = %q, want the name cut and the answers short", got)
	}
	if w := lipgloss.Width(narrow); w > 50 {
		t.Errorf("narrow question is %d wide, over 50", w)
	}
}

// The question about a shared target says that it is about every project while its
// name leaves a word for that.
func TestADeleteOfASharedTargetSaysEverywhere(t *testing.T) {
	onConfig := configScreen{drop: &dropQuestion{name: "a-shared-target"}}
	got := ansi.Strip(onConfig.header(surface{theme: theme.Default(), foot: 60, list: 60}).asks)
	if !strings.Contains(got, `delete "a-shared-target" everywhere?`) {
		t.Errorf("question = %q, want the name whole and everywhere", got)
	}
}

// The words of a delete question give way before the name it asks about, on
// both settings screens: a short name is whole at 60 columns, and is cut and not
// gone at 40.
func TestADeleteQuestionKeepsAShortName(t *testing.T) {
	th := theme.Default()
	onConfig := configScreen{drop: &dropQuestion{name: "editor"}}
	target := func(s config.Source) projectScreen {
		return projectScreen{row: len(projectFields), text: config.ProjectText{Targets: []config.ProjectTarget{{Target: revier.Target{Name: "editor"}, Source: s}}}}
	}
	overridden, own := target(config.Overridden), target(config.FromProject)
	for _, w := range []int{37, 57, 77, 117} {
		for screen, said := range map[string]string{
			"config":   onConfig.header(surface{theme: th, foot: w, list: w}).asks,
			"override": overridden.dropPrompt(th, w),
			"own":      own.dropPrompt(th, w),
		} {
			if got := ansi.Strip(said); !strings.Contains(got, `"ed`) || w > 40 && (!strings.Contains(got, `"editor"`) || strings.Contains(got, "…")) || lipgloss.Width(got) > w {
				t.Errorf("%s at %d = %q, want the name in it", screen, w, got)
			}
		}
	}
}

// An expression that does not parse is said in at most the lines the screen
// keeps for it, the words wrapped and not cut mid-word.
func TestAFilterProblemWrapsUnderItsMark(t *testing.T) {
	th := theme.Default()
	_, err := core.ParseFilter("type=")
	lines := filterProblem(th, "type=", err, 40)
	if len(lines) > filterProblemLines {
		t.Fatalf("problem = %d lines, want %d at most", len(lines), filterProblemLines)
	}
	if got := ansi.Strip(lines[1]); !strings.HasPrefix(strings.TrimSpace(got), "^ expected a value") {
		t.Errorf("mark line = %q, want the mark and the start of the reason", got)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > 40 {
			t.Errorf("line %q is over 40 wide", ansi.Strip(l))
		}
	}
	if !strings.HasSuffix(strings.TrimSpace(ansi.Strip(lines[2])), "…") {
		t.Errorf("last line = %q, want it marked where the reason goes on", ansi.Strip(lines[2]))
	}
}

// The row of a form the cursor is on is one band across the width, the
// field typed into it included, and its label is the header's.
func TestASelectedFormRowIsOneBand(t *testing.T) {
	th := theme.Default()
	in := newFieldInput(th)
	in.SetValue("git pull")
	in.Focus()
	line := formLine(th, "", true, false, "command", &in, "", "a note", 60)
	if w := lipgloss.Width(line); w != 60 {
		t.Errorf("line = %q is %d wide, want 60", ansi.Strip(line), w)
	}
	if !strings.Contains(line, th.OnSelection(th.Header).Render(pad("command", configLabelWidth))) {
		t.Errorf("line = %q, want the label in the header's style on the band", line)
	}
	if !strings.Contains(line, th.OnSelection(th.ProjectName).Inline(true).Render("git pull")) {
		t.Errorf("line = %q, want the typed text on the band", line)
	}
}

// A field typed into is on the band to its last cell, and its note stays in
// the column it has while the field is not typed into: the cursor's cell
// pushed the note a column on.
func TestAFocusedFieldIsOnTheBandAndKeepsItsNote(t *testing.T) {
	th := theme.Default()
	in := newFieldInput(th)
	in.SetValue("git pull")
	blurred := formLine(th, "", true, false, "command", &in, "", "a note", 60)
	in.Focus()
	focused := formLine(th, "", true, false, "command", &in, "", "a note", 60)
	if a, b := strings.Index(ansi.Strip(blurred), "a note"), strings.Index(ansi.Strip(focused), "a note"); a != b {
		t.Errorf("the note is at %d typed into, at %d not:\n%q\n%q", b, a, ansi.Strip(focused), ansi.Strip(blurred))
	}
	buf := uv.NewScreenBuffer(60, 1)
	uv.NewStyledString(focused).Draw(buf, buf.Bounds())
	band := th.OnSelection(th.Path).GetBackground()
	field := lipgloss.Width(cursor(th, true)) + configLabelWidth + len("git pull") // the text cursor's cell, in its own colour
	for x := lipgloss.Width(cursor(th, true)); x < 60; x++ {
		if c := buf.CellAt(x, 0); x != field && (c == nil || !sameColor(c.Style.Bg, band)) {
			t.Errorf("cell %d of %q is off the band", x, ansi.Strip(focused))
		}
	}
}

// A note stands two columns after a field's value, and in the value's place
// when the field is empty; a panel with no title has no gap for one.
func TestATargetFormsNotesLineUp(t *testing.T) {
	th := theme.Default()
	f := newTargetForm(th, &revier.Target{Name: "editor", Key: "ctrl+o",
		Runtime: &revier.Realization{Inside: "home", Panels: []revier.PanelSpec{{Kind: revier.PanelShell, Command: []string{"bash"}}}}})
	f.move(+1) // off the name, so no field is typed into
	lines, _ := f.lines(th, 120, -1)
	text := ansi.Strip(strings.Join(lines, "\n"))
	for _, want := range []string{
		"name          editor  letters",
		"inside        home  the target it is a tab of",
		"tabs          the tabs it opens with",
		"panel         shell  bash",
		"command       the program and its arguments",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("form does not say %q:\n%s", want, text)
		}
	}
}

// A form's row too long for the line is cut with a mark.
func TestATargetFormRowTooLongIsMarked(t *testing.T) {
	th := theme.Default()
	f := newTargetForm(th, nil)
	lines, _ := f.lines(th, 40, -1)
	for _, l := range lines {
		if strings.Contains(ansi.Strip(l), "toggle") && !strings.HasSuffix(strings.TrimRight(ansi.Strip(l), " "), "…") {
			t.Errorf("row %q is cut with no mark", ansi.Strip(l))
		}
	}
}

// A default filter that does not parse is named as the row names it, with
// where it stops, and not under config.toml's path.
func TestARefusedDefaultFilterSaysWhereItStops(t *testing.T) {
	cs := &configScreen{}
	err := cs.setFilter("type=work and (")
	if err == nil || !strings.HasPrefix(err.Error(), "default filter: at 16: ") {
		t.Errorf("err = %v, want it to start with the row's name and the column", err)
	}
}

// A subtitle too narrow for a path keeps the file's name whole.
func TestASubtitleKeepsTheFilesName(t *testing.T) {
	got := ansi.Strip(pathNote(theme.Default(), "written to ", "~/dev/github/revier/hako-private/config-help/config.toml", " as it changes", 39))
	if !strings.Contains(got, "…/config.toml as it changes") {
		t.Errorf("subtitle = %q, want the directories cut and the file's name whole", got)
	}
}

// The help screen's section rules end where the config screen's headings do.
func TestTheHelpScreensRulesSpanTheWidth(t *testing.T) {
	th := theme.Default()
	want := lipgloss.Width(strings.TrimSuffix(strings.TrimPrefix(screenHeading(th, "Projects", 80), "\n"), "\n"))
	m := onTerminal(t, nil, t.TempDir(), 80, 24)
	m.screen = helpScreen{}
	for _, l := range strings.Split(helpScreen{}.body(m.surface()).text, "\n") {
		if strings.Contains(l, "─") && lipgloss.Width(l) != want {
			t.Errorf("rule %q is %d wide, want %d", ansi.Strip(l), lipgloss.Width(l), want)
		}
	}
}

// A path on a settings row has the home folded and its middle cut, as the
// list shows it, and its note goes where it would not fit whole.
func TestAPathRowIsCutInItsMiddle(t *testing.T) {
	th := theme.Default()
	t.Setenv("HOME", "/home/u")
	value, note := pathSetting(th, "/home/u/dev/github/revier/worktrees/project-filter/w/notes", "the directory", 50)
	if !strings.HasPrefix(value, "~/") || !strings.HasSuffix(value, "/notes") || lipgloss.Width(value) > 50-2-configLabelWidth {
		t.Errorf("path = %q, want it from ~ to its last directory in 34 columns", value)
	}
	if note != "" {
		t.Errorf("note = %q, want none where it does not fit whole", note)
	}
}

// A value typed on a settings row takes the columns its text takes, so the
// note stands two columns after it as on the other rows, the cursor's cell
// one of them, at any width.
func TestATypedSettingKeepsItsNoteBesideIt(t *testing.T) {
	th := theme.Default()
	in := newFieldInput(th)
	in.SetValue("Who the work is for.")
	in.Focus()
	for _, w := range []int{120, 200} {
		value, note := typedSetting(th, in, "4 projects", w)
		line := ansi.Strip(markedLine(th, true, false, "type", value, "", note, th.Path, w, false))
		if !strings.Contains(line, "Who the work is for.  4 projects") {
			t.Errorf("at %d, row = %q, want the note after the text and its cursor", w, line)
		}
	}
}

// A field that is emptied while it is typed in shows its placeholder on the band
// to its last cell: the pad after the placeholder had no background.
func TestAFocusedPlaceholderIsOnTheBand(t *testing.T) {
	th := theme.Default()
	in := newChordInput(th)
	in.Focus()
	value, note := typedSetting(th, in, "the desktop key that opens revier", 80)
	line := markedLine(th, true, false, "Trigger key", value, "", note, th.Path, 80, false)
	buf := uv.NewScreenBuffer(80, 1)
	uv.NewStyledString(line).Draw(buf, buf.Bounds())
	band := th.OnSelection(th.Path).GetBackground()
	start := lipgloss.Width(cursor(th, true))
	field := start + configLabelWidth // the text cursor's cell, in its own colour
	for x := start; x < 80; x++ {
		if c := buf.CellAt(x, 0); x != field && (c == nil || !sameColor(c.Style.Bg, band)) {
			t.Errorf("cell %d of %q is off the band", x, ansi.Strip(line))
		}
	}
}
