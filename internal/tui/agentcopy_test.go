package tui_test

import (
	"encoding/base64"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// copyGlyph is the copy button as the default glyph set draws it.
var copyGlyph = theme.Default().Glyphs.Copy

// copyWorld is the agent list on one Claude agent whose probe names its
// session and gives the mention a prompt writes, in a pane w columns wide.
func copyWorld(t *testing.T, w int) tui.Model {
	t.Helper()
	m, _ := copyWorldProbed(t, w)
	return m
}

// copyWorldProbed is copyWorld with the probe, whose state a test changes
// before the next survey.
func copyWorldProbed(t *testing.T, w int) (tui.Model, *hosttest.FakeProbe) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	rt.Add("session:demo", "kitty", revier.Panel{ID: "7", Kind: revier.PanelTool, Title: "claude"})
	probe := &hosttest.FakeProbe{
		Harness: "claude", Marker: "claude",
		State: revier.AgentState{
			Harness: "claude", Status: revier.StatusIdle, Session: "e198b266-4316-45f8-881f-2ea4aba3b068",
			Name: "release notes", Mention: `@"release notes"`,
		},
	}
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{probe}}
	projects := hosttest.Prepare([]revier.Project{{Name: "demo", Path: "/p/demo", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:demo", Launch: []string{"x"}, Match: revier.Match{Title: "^session:demo$"}}},
	}}})
	return switched(resize(refreshed(t, c, projects, emptyState(t)), w, 40)), probe
}

// clipboard runs a command and returns what it wrote to the clipboard with
// OSC 52, or fails when it wrote none.
func clipboard(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		t.Fatal("the click returned no command")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	runAll(cmd)
	os.Stdout = stdout
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	_, payload, ok := strings.Cut(string(out), "]52;c;")
	if !ok {
		t.Fatalf("the command wrote %q, want an OSC 52 clipboard write", out)
	}
	payload = strings.TrimRight(payload, "\a\x1b\\")
	text, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		t.Fatalf("clipboard payload %q: %v", payload, err)
	}
	return string(text)
}

// The pane gives the agent's address, the mention a Claude prompt writes, and
// the session, each with a copy button after it; the mention takes the name's row.
func TestTheAgentPaneShowsTheIdsToCopy(t *testing.T) {
	p := pane(copyWorld(t, 200))
	for _, want := range []string{
		"Address  demo:home:7 " + copyGlyph,
		`Message  @"release notes" ` + copyGlyph,
		"Session  e198b266-4316-45f8-881f-2ea4aba3b068 " + copyGlyph,
	} {
		if !strings.Contains(p, want) {
			t.Errorf("the pane has no line %q:\n%s", want, p)
		}
	}
	if strings.Contains(p, "Name ") {
		t.Errorf("the pane shows the name beside its mention:\n%s", p)
	}
}

// One click on a copy button puts that row's value on the clipboard, whole,
// and the footer says how much it copied.
func TestAClickOnACopyButtonCopiesItsValue(t *testing.T) {
	for _, c := range []struct{ row, want string }{
		{"Address  demo:home:7 ", "demo:home:7"},
		{`Message  @"release notes" `, `@"release notes"`},
		{"Session  e198b266-4316-45f8-881f-2ea4aba3b068 ", "e198b266-4316-45f8-881f-2ea4aba3b068"},
	} {
		m := copyWorld(t, 200)
		x, y := cellOf(t, m, c.row+copyGlyph)
		x += len(c.row)
		m, cmd := clickCell(m, x, y)
		if got := clipboard(t, cmd); got != c.want {
			t.Errorf("a click on the copy of %q copied %q, want %q", c.row, got, c.want)
		}
		if want := "Copied " + strconv.Itoa(len([]rune(c.want))) + " characters."; !strings.Contains(footer(m), want) {
			t.Errorf("footer = %q, want %q", footer(m), want)
		}
	}
}

// A value that leaves no room for the button on its last line puts the
// button on a line of its own under it, where a click still copies it.
func TestACopyButtonWithNoRoomBesideItsValueStandsUnderIt(t *testing.T) {
	m := copyWorld(t, 107)
	x, y := cellOf(t, m, "e198b266")
	mr, _ := margins(m)
	l := lines(m)
	if strings.Contains(l[y-mr], copyGlyph) {
		t.Fatalf("the session's line has room for the button at this width:\n%s", screen(m))
	}
	bx := column(l[y-mr+1], copyGlyph)
	if bx < 0 {
		t.Fatalf("no copy button under the session:\n%s", screen(m))
	}
	if bx != x {
		t.Errorf("the button stands in column %d, want %d, under the value", bx, x)
	}
	at := column(l[y-mr], "Session")
	if got := dragged(m, at, y, at+50, y+2).Selected(); !strings.Contains(got, "\nActions") || strings.Contains(got, "\n\n") {
		t.Errorf("a drag over the button's line copied %q, want no line for it", got)
	}
	_, cmd := clickCell(m, bx, y+1)
	if got := clipboard(t, cmd); got != "e198b266-4316-45f8-881f-2ea4aba3b068" {
		t.Errorf("the button under the session copied %q", got)
	}
}

// The pointer lights the copy button it is over, as it lights every other
// button, so the button says it can be clicked before it is.
func TestThePointerLightsTheCopyButtonUnderIt(t *testing.T) {
	// The highlight is a colour.
	inColour(t)

	m := copyWorld(t, 200)
	x, y := cellOf(t, m, "demo:home:7")
	x += len("demo:home:7 ")
	plain := drawn(m)
	m = motion(m, x, y)
	if drawn(m) == plain {
		t.Error("the surface is unchanged with the pointer on a copy button")
	}
	m = motion(m, x-4, y) // onto the address itself
	if back := drawn(m); back != plain {
		t.Errorf("the surface with the pointer off the button is not the surface before it:\n%q\n%q", back, plain)
	}
}

// A refresh between the press and the release that puts another value under
// the pressed button copies nothing: the click was on the value it showed.
func TestACopyButtonCopiesNothingWhenARefreshChangedItsValue(t *testing.T) {
	m, probe := copyWorldProbed(t, 200)
	row := "Session  e198b266-4316-45f8-881f-2ea4aba3b068 "
	x, y := cellOf(t, m, row+copyGlyph)
	x += len(row)
	m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	probe.State.Session = "0f1e2d3c-4b5a-6978-8796-a5b4c3d2e1f0"
	m = survey(m)
	m, cmd := update(m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	if cmd != nil || strings.Contains(footer(m), "Copied") {
		t.Errorf("the release copied after the session under the button changed; footer %q", footer(m))
	}
}

// An address too long for its line breaks between its parts, and inside a part
// only where that part alone is too long. A click copies it in one piece.
func TestALongAddressBreaksAfterAColon(t *testing.T) {
	for project, want := range map[string][]string{
		"observability-platform-metrics-and-tracing-collector": {"Address  observability-platform-metrics-and-tracing-collector:", "home:1 " + copyGlyph},
		"alpha": {"Address  alpha:home:1 " + copyGlyph},
	} {
		m, _, _ := listedWorld(t, 140, 40, listed{project: project, status: revier.StatusIdle, on: "one"})
		var got []string
		for _, line := range strings.Split(pane(m), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "Address") || len(got) > 0 && len(got) < len(want) {
				got = append(got, line)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("the address of %s = %q, want %q", project, got, want)
		}
		x, y := cellOf(t, m, want[len(want)-1])
		_, cmd := clickCell(m, x+lipgloss.Width(want[len(want)-1])-1, y)
		if copied := clipboard(t, cmd); copied != project+":home:1" {
			t.Errorf("a click copied %q", copied)
		}
	}
}

// A copy button is no text of the agent: a drag over the values copies them with
// no button and no blank after them, whatever the button is drawn as. A value
// that ends in the ASCII button's letter keeps it.
func TestADragOverTheFactsLeavesTheCopyButtonsOut(t *testing.T) {
	m, probe := copyWorldProbed(t, 200)
	probe.State.Session = "session-ABC"
	for _, set := range theme.GlyphSets() {
		th, err := theme.Lookup("", set)
		if err != nil {
			t.Fatal(err)
		}
		m := survey(m).WithTheme(th)
		for row, want := range map[string]string{
			"Address ": "Address  demo:home:7",
			"Message ": `Message  @"release notes"`,
			"Session ": "Session  session-ABC",
		} {
			x, y := cellOf(t, m, row)
			if !strings.Contains(lines(m)[y-1], want+" "+th.Glyphs.Copy) {
				t.Fatalf("%s: line = %q, want %q and its button", set, lines(m)[y-1], want)
			}
			m = dragged(m, x, y, x+60, y)
			if got := m.Selected(); got != want {
				t.Errorf("%s: copied %q, want %q", set, got, want)
			}
			m, _ = press(m, "esc")
		}
	}
}
