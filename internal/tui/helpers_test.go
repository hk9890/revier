// The world, the keys and the screen readers the tests of this package share.
package tui_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/popupswitch"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// TestMain keeps every test off the user's own revier files (testenv.Run).
func TestMain(m *testing.M) {
	os.Exit(testenv.Run(m))
}

// world is a runtime, a window host, and n projects; the last project's
// workspace is running with an agent that wants the human.
func world(t *testing.T, n int) (*hosttest.FakeRuntime, *hosttest.Fake, *core.Core, []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	wm := hosttest.New("wm")
	c := &core.Core{Runtime: rt, View: rt, Window: wm, Probes: []revier.AgentProbe{&hosttest.FakeProbe{
		Harness: "claude", Marker: "claude",
		State: revier.AgentState{Harness: "claude", Status: revier.StatusBlocked, Activity: "needs a decision"},
	}}}
	var raw []revier.Project
	for i := 0; i < n; i++ {
		name := revier.ProjectName(fmt.Sprintf("project-%02d", i))
		raw = append(raw, revier.Project{Name: name, Path: "/p/" + string(name), Targets: []revier.Target{
			{Name: "home", Home: true, Key: "ctrl-shift-u", Runtime: &revier.Realization{
				Name: "session:" + string(name), Launch: []string{"x"}, Match: revier.Match{Title: "^session:" + string(name) + "$"}}},
			{Name: "editor", Key: "ctrl-shift-o", Window: &revier.Realization{
				Launch: []string{"code"}, Match: revier.Match{Class: "^code-" + string(name) + "$"}}},
		}})
	}
	last := raw[n-1].Name
	rt.Add("session:"+string(last), "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"})
	projects := hosttest.Prepare(raw)
	return rt, wm, c, projects
}

// inFiles names a file for each project, as a project loaded from one has,
// for a test that reaches what is refused on a project in no file. No file
// is written: the test stops before one is read.
func inFiles(projects []core.Project) {
	for i := range projects {
		projects[i].File = "/cfg/projects/" + string(projects[i].Name) + ".toml"
	}
}

// emptyState writes a state file that holds nothing and returns its root.
func emptyState(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := (&state.State{}).Save(root); err != nil {
		t.Fatal(err)
	}
	return root
}

// refreshed builds the model over a state root and applies one survey, as the
// timer does. Its clock stands still, so no test measures a window on the
// machine's own speed: one that moves time takes clocked's hand.
func refreshed(t *testing.T, c *core.Core, projects []core.Project, root string) tui.Model {
	t.Helper()
	m, _ := clocked(tui.NewWithoutWaits(c, projects, root, configHome(), &config.Config{}, time.Second, theme.Default(), "").StaticCursors())
	return survey(m)
}

// popupOf is the popup over projects and the state record under root, not yet
// surveyed: a popup's survey can take a minimized window as a hide.
func popupOf(c *core.Core, projects []core.Project, root string) tui.Model {
	return tui.NewWithoutWaits(c, projects, root, configHome(), &config.Config{}, time.Second, theme.Default(), "").WithPopup().StaticCursors()
}

// survey applies one refresh.
func survey(m tui.Model) tui.Model {
	next, _ := m.Update(m.Survey()())
	return next.(tui.Model)
}

// silence is the surface after a survey the runtime did not answer.
func silence(m tui.Model, rt *hosttest.FakeRuntime) tui.Model {
	rt.SetInstancesErr(errors.New("socket timed out"))
	m = survey(m)
	rt.SetInstancesErr(nil)
	return m
}

// press is one key as a terminal's input reader delivers it. A name of several
// characters is typed: one press for each of them.
func press(m tui.Model, key string) (tui.Model, tea.Cmd) {
	named := map[string]tea.KeyPressMsg{
		"enter":      {Code: tea.KeyEnter},
		"tab":        {Code: tea.KeyTab},
		"shift+tab":  {Code: tea.KeyTab, Mod: tea.ModShift},
		"esc":        {Code: tea.KeyEscape},
		"down":       {Code: tea.KeyDown},
		"up":         {Code: tea.KeyUp},
		"left":       {Code: tea.KeyLeft},
		"right":      {Code: tea.KeyRight},
		"backspace":  {Code: tea.KeyBackspace},
		"home":       {Code: tea.KeyHome},
		"end":        {Code: tea.KeyEnd},
		"pgup":       {Code: tea.KeyPgUp},
		"pgdown":     {Code: tea.KeyPgDown},
		"delete":     {Code: tea.KeyDelete},
		"alt+delete": {Code: tea.KeyDelete, Mod: tea.ModAlt},
	}
	if msg, ok := named[key]; ok {
		return send(m, msg)
	}
	if letter, alt := strings.CutPrefix(key, "alt+"); alt {
		r := []rune(letter)[0]
		msg := tea.KeyPressMsg{Code: unicode.ToLower(r), Mod: tea.ModAlt}
		if unicode.IsUpper(r) {
			msg.Mod |= tea.ModShift
		}
		return send(m, msg)
	}
	var cmds []tea.Cmd
	for _, r := range key {
		var cmd tea.Cmd
		m, cmd = send(m, typed(r))
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

// typed is the press of a key that types r, as a terminal's input reader
// delivers it: a capital is its letter with shift.
func typed(r rune) tea.KeyPressMsg {
	if unicode.IsUpper(r) {
		return tea.KeyPressMsg{Code: unicode.ToLower(r), ShiftedCode: r, Mod: tea.ModShift, Text: string(r)}
	}
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

// lines is the surface's content, with the margin taken off: its blank rows
// dropped and each line right-trimmed. Tests assert on what the surface says,
// not on where it sits in the terminal.
//
// The left margin stays on the line. Every line of the surface carries a
// gutter space of its own, so a test that cared where a line starts would
// have to count either way, and margins reads the margin off the render.
func lines(m tui.Model) []string {
	out := strings.Split(drawn(m), "\n")
	for i := range out {
		out[i] = strings.TrimRight(out[i], " ")
	}
	for len(out) > 0 && out[0] == "" {
		out = out[1:]
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// drawn is what the surface draws. lipgloss renders every style in colour, and
// a terminal that shows none drops it, so a test reads the text alone unless
// it asks for the colours with inColour.
func drawn(m tui.Model) string {
	content := m.View().Content
	if coloured {
		return content
	}
	return ansi.Strip(content)
}

// coloured is whether drawn keeps the colours.
var coloured bool

// inColour makes drawn keep the surface's colours for the rest of the test. No
// test that calls it runs in parallel with another.
func inColour(t *testing.T) {
	coloured = true
	t.Cleanup(func() { coloured = false })
}

// The chrome lines, in the order View writes them.
func barLine(m tui.Model) string { return lines(m)[0] }

// closeAll leaves nothing open on the runtime.
func closeAll(t *testing.T, rt *hosttest.FakeRuntime) {
	t.Helper()
	insts, _ := rt.Instances(t.Context())
	for _, inst := range insts {
		rt.Remove(inst.Ref)
	}
}

// restoreConfirmed is Enter on a session, or on the start dialog's restore,
// and then Enter on the restore confirm's Restore row, which a world with a
// project open asks first.
func restoreConfirmed(t *testing.T, m tui.Model) (tui.Model, tea.Cmd) {
	t.Helper()
	m, _ = press(m, "enter")
	if bar := barLine(m); !strings.Contains(bar, "Restore") {
		t.Fatalf("top line = %q, want the restore confirm", bar)
	}
	return press(m, "enter")
}

func query(m tui.Model) string { return lines(m)[2] }

func ruleLine(m tui.Model) string { return lines(m)[chromeLines-1] }

// footer is the last content line: the key legend, or the last failure.
func footer(m tui.Model) string {
	l := lines(m)
	return l[len(l)-1]
}

// rows are the project rows, without the header, the query line and the rule.
func rows(m tui.Model) []string {
	l := lines(m)
	if len(l) < chromeLines {
		return nil
	}
	return l[chromeLines:]
}

// The action bar, the line under it, the query line and the rule sit above
// the list.
const chromeLines = 4

// machineRows is the rows of the machines screen after this machine's own.
func machineRows(m tui.Model) []string { return rows(m)[1:] }

// column is the screen column text sits in, which is not its byte offset: a
// rule is drawn out of three-byte dashes.
func column(line, text string) int {
	at := strings.Index(line, text)
	if at < 0 {
		return -1
	}
	return lipgloss.Width(line[:at])
}

// paneCursor is the pane row carrying the cursor bar, or nothing when the
// cursor is on the list.
func paneCursor(m tui.Model) string {
	for _, line := range strings.Split(pane(m), "\n") {
		if strings.Contains(line, theme.Default().Glyphs.Cursor) {
			return line
		}
	}
	return ""
}

// paneCell is the terminal cell where the text starts on the pane line that
// carries it. The column is the rendered width of what stands before the
// text, not its byte offset: a glyph is three bytes for one cell, and a test
// in colour has escape sequences in the line.
func paneCell(t *testing.T, m tui.Model, text string) (x, y int) {
	t.Helper()
	for y, raw := range strings.Split(drawn(m), "\n") {
		// The list, the pane's border, the pane.
		if parts := strings.Split(raw, "│"); len(parts) > 1 {
			if at := strings.Index(parts[1], text); at >= 0 {
				return paneBorder(t, m) + 1 + lipgloss.Width(parts[1][:at]), y
			}
		}
	}
	t.Fatalf("no pane line carries %q:\n%s", text, drawn(m))
	return 0, 0
}

// selectedRow is the row the cursor is on, found by the cursor glyph the
// delegate renders into it.
func selectedRow(t *testing.T, m tui.Model) string {
	t.Helper()
	g := theme.Default().Glyphs
	for _, line := range lines(m) {
		// The list's part: a pane right of the border has a cursor of its own.
		list, _, _ := strings.Cut(line, "│")
		if strings.Contains(list, g.Cursor) || strings.Contains(list, g.Kept) {
			return strings.TrimSpace(line)
		}
	}
	// A terminal too narrow to split shows the pane in the list's place.
	for _, line := range lines(m) {
		if strings.Contains(line, g.Cursor) {
			return strings.TrimSpace(line)
		}
	}
	t.Fatalf("no row is selected:\n%s", drawn(m))
	return ""
}

// resize is the size message a terminal sends. The default model is 80
// columns, which is too narrow to split, so a test that wants the detail pane
// has to ask for the room.
func resize(m tui.Model, w, h int) tui.Model {
	next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return next.(tui.Model)
}

// pane is the detail pane: whatever is right of the border column on each
// line. The two panes are joined horizontally, so this is how a test reads
// one without the other.
func pane(m tui.Model) string {
	var out []string
	for _, line := range lines(m) {
		if _, right, ok := strings.Cut(line, "│"); ok {
			out = append(out, strings.TrimSpace(right))
		}
	}
	return strings.Join(out, "\n")
}

// mirrorRows is the rows of a numbered screen the pane shows, and whether it
// has the mirror's heading.
func mirrorRows(m tui.Model) (rows int, heading bool) {
	body := pane(m)
	return strings.Count(body, "row "), strings.Contains(body, "Screen ─")
}

// send is one key as bubbletea's input reader delivers it.
func send(m tui.Model, msg tea.KeyPressMsg) (tui.Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(tui.Model), cmd
}

// longActivity is an agent's activity line longer than any pane.
const longActivity = "Reading internal/tui/detail.go and working out why the activity line ends in an ellipsis where fzf wraps it"

// longWorld is one running project at path whose agent reports longActivity,
// and a second project after it.
func longWorld(t *testing.T, path string) (*core.Core, []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{&hosttest.FakeProbe{
		Harness: "claude", Marker: "claude",
		State: revier.AgentState{Harness: "claude", Status: revier.StatusWorking, Activity: longActivity},
	}}}
	home := func(name string) revier.Target {
		return revier.Target{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:" + name, Launch: []string{"x"}, Match: revier.Match{Title: "^session:" + name + "$"}}}
	}
	projects := hosttest.Prepare([]revier.Project{
		{Name: "long", Path: path, Targets: []revier.Target{home("long")}},
		{Name: "short", Path: "/p/short", Targets: []revier.Target{home("short")}},
	})
	rt.Add("session:long", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"})
	return c, projects
}

const longName = "a-project-name-of-thirty-chars"

// longNamedWorld is one running project with a thirty-character name whose
// agent needs the human.
func longNamedWorld(t *testing.T) (*core.Core, []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{&hosttest.FakeProbe{
		Harness: "claude", Marker: "claude",
		State: revier.AgentState{Harness: "claude", Status: revier.StatusBlocked, Activity: "needs a decision"},
	}}}
	projects := hosttest.Prepare([]revier.Project{{Name: longName, Path: "/p/x", Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:x", Launch: []string{"x"}, Match: revier.Match{Title: "^session:x$"}}},
	}}})
	rt.Add("session:x", "kitty", revier.Panel{ID: "1", Kind: revier.PanelTool, Title: "claude"})
	return c, projects
}

// wheel is one notch of the mouse wheel at a column.
func wheel(m tui.Model, x int, b tea.MouseButton) tui.Model {
	next, _ := m.Update(tea.MouseWheelMsg{X: x, Y: 5, Button: b})
	return next.(tui.Model)
}

// paneBorder is the terminal column of the border between the list and the
// pane, read off the rendered surface: the rendered width of what stands
// before it, so the escape sequences of a test in colour do not count.
func paneBorder(t *testing.T, m tui.Model) int {
	t.Helper()
	for _, raw := range strings.Split(drawn(m), "\n") {
		if strings.Count(raw, "│") == 1 {
			return lipgloss.Width(raw[:strings.Index(raw, "│")])
		}
	}
	t.Fatalf("no line with a pane:\n%s", drawn(m))
	return 0
}

// each runs a command and hands what it answers to do. A batch answers one
// message per command, in order, as the program delivers them; a nil command
// answers nothing.
func each(cmd tea.Cmd, do func(tea.Msg)) {
	if cmd == nil {
		return
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		do(msg)
		return
	}
	for _, c := range batch {
		each(c, do)
	}
}

// deliver runs a command and feeds what it answers back, and returns the
// commands the model answers with: a close that needs no confirm plans, then
// runs. run is deliver for a caller that wants less back; runAll walks the
// same commands and feeds nothing back.
func deliver(m tui.Model, cmd tea.Cmd) (tui.Model, tea.Cmd) {
	if cmd == nil {
		// A test that delivers a command expects one: with none, what it
		// asserts next would pass without the message ever arriving.
		panic("deliver: the model returned no command")
	}
	var outs []tea.Cmd
	each(cmd, func(msg tea.Msg) {
		next, out := m.Update(msg)
		m = next.(tui.Model)
		outs = append(outs, out)
	})
	return m, tea.Batch(outs...)
}

// readInput is the messages a bubbletea program makes of the input in, read up
// to the mouse report that ends it. what names that input when the read fails.
func readInput(t *testing.T, in io.Reader, what string) []tea.Msg {
	t.Helper()
	var read []tea.Msg
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	program := tea.NewProgram(recorder{&read}, tea.WithContext(ctx), tea.WithoutSignalHandler(),
		tea.WithInput(in), tea.WithOutput(io.Discard))
	if _, err := program.Run(); err != nil {
		t.Fatalf("bubbletea read no %s: %v", what, err)
	}
	return read
}

// recorder keeps what a bubbletea program's input reader hands to Update, and
// quits on the mouse report that ends the input. What the program says of its
// output and its environment is no input, and is dropped.
type recorder struct{ got *[]tea.Msg }

func (r recorder) Init() tea.Cmd { return nil }

func (r recorder) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg.(type) {
	case tea.WindowSizeMsg, tea.ColorProfileMsg, tea.EnvMsg:
		return r, nil
	}
	*r.got = append(*r.got, msg)
	if _, ok := msg.(tea.MouseMsg); ok {
		return r, tea.Quit
	}
	return r, nil
}

func (r recorder) View() tea.View { return tea.NewView("") }

// update feeds one message and returns the model and its command.
func update(m tui.Model, msg tea.Msg) (tui.Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(tui.Model), cmd
}

// run is deliver without the commands the model answers with.
func run(m tui.Model, cmd tea.Cmd) tui.Model {
	m, _ = deliver(m, cmd)
	return m
}

// quits reports a quit among what cmd answers.
func quits(cmd tea.Cmd) bool {
	quit := false
	each(cmd, func(msg tea.Msg) {
		if _, ok := msg.(tea.QuitMsg); ok {
			quit = true
		}
	})
	return quit
}

var ctrlC = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}

// runAll runs a command for what it does to the world; its messages are
// dropped.
func runAll(cmd tea.Cmd) {
	each(cmd, func(tea.Msg) {})
}

// clickCell is one press and release of the left button on a terminal cell,
// with the command either returned.
func clickCell(m tui.Model, x, y int) (tui.Model, tea.Cmd) {
	next, pressed := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	next, released := next.Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	return next.(tui.Model), tea.Batch(pressed, released)
}

// clocked gives the model a clock a test advances by hand, and returns the
// hand: two clicks are as far apart as the test says, not as the machine ran.
// The hand starts at the real now, so a launch or an agent that a fixture
// stamps with time.Now keeps its age.
func clocked(m tui.Model) (tui.Model, *time.Time) {
	now := time.Now()
	return m.WithClock(func() time.Time { return now }), &now
}

// barCell is a terminal cell inside the "new" button of the action bar: the
// bar is the surface's first line, and "new" is the first button after the
// switch between the two lists.
func barCell(t *testing.T, m tui.Model) (x, y int) {
	t.Helper()
	mr, _ := margins(m)
	x = column(barLine(m), "new")
	if x < 0 {
		t.Fatalf("bar = %q, want the new button on it", barLine(m))
	}
	return x, mr
}

// pathInto is typeInto for a path that is only the set-up of a test: all but
// its last character arrives as one paste. Typed, a path under the test's
// scratch directory lists every directory above it and draws the screen for
// each character.
func pathInto(m tui.Model, path string) tui.Model {
	_, last := utf8.DecodeLastRuneInString(path)
	m, _ = update(m, tea.PasteMsg{Content: path[:len(path)-last]})
	return typeInto(m, path[len(path)-last:])
}

// typeInto types text into the screen's field, a rune at a time. A path that is
// only set-up goes in with pathInto.
func typeInto(m tui.Model, text string) tui.Model {
	for _, r := range text {
		m, _ = press(m, string(r))
	}
	return m
}

// rowTop is the terminal row the first row of the list is on.
func rowTop(m tui.Model) int {
	mr, _ := margins(m)
	return mr + chromeLines
}

// listed is one agent of listedWorld: the project a panel of which shows it,
// its state, what it is on, what it said last and when, the directory it
// works in, what its panel shows, and the tokens its conversation holds.
type listed struct {
	project string
	status  revier.Status
	on      string
	said    string
	at      time.Time
	dir     string
	screen  string
	name    string           // what the harness calls it
	tokens  int              // the tokens its conversation holds, with a cache warm for an hour after at
	cache   time.Time        // when its prompt cache goes cold, in place of the hour after at
	session revier.SessionID // the conversation it holds
	model   string           // the model it is set to
}

// listedWorld is listedSurface with the agent list in view and its asks
// answered.
func listedWorld(t *testing.T, width, height int, agents ...listed) (tui.Model, *hosttest.FakeRuntime, []*hosttest.FakeDetailedProbe) {
	t.Helper()
	m, rt, fakes := listedSurface(t, width, height, agents...)
	return switched(m).Said().Mirrored(), rt, fakes
}

// listedSurface is the given agents in running projects, one probe to each,
// surveyed, with the project list in view and nothing read of what an agent
// said. The projects are named as given and stand in that order in the
// configuration. Agent i is panel i+1 of its project's workspace.
func listedSurface(t *testing.T, width, height int, agents ...listed) (tui.Model, *hosttest.FakeRuntime, []*hosttest.FakeDetailedProbe) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	rt.Screens = map[revier.PanelID]string{}
	var probes []revier.AgentProbe
	var fakes []*hosttest.FakeDetailedProbe
	var names []string
	panels := map[string][]revier.Panel{}
	for i, a := range agents {
		marker := fmt.Sprintf("agent-%d.", i) // the dot keeps agent-1 from matching agent-12
		id := revier.PanelID(fmt.Sprint(i + 1))
		p := hosttest.NewDetailedProbe("claude", marker)
		p.State = revier.AgentState{Harness: "claude", Status: a.status, Activity: a.on, Dir: a.dir, Name: a.name, Session: a.session}
		said := revier.AgentDetail{Message: a.said, At: a.at, Model: a.model}
		if a.tokens != 0 {
			said.Context, said.CacheUntil = a.tokens, a.at.Add(time.Hour)
		}
		if !a.cache.IsZero() {
			said.CacheUntil = a.cache
		}
		p.Said[id] = said
		probes, fakes = append(probes, p), append(fakes, p)
		if !slices.Contains(names, a.project) {
			names = append(names, a.project)
		}
		panels[a.project] = append(panels[a.project], revier.Panel{ID: id, Kind: revier.PanelTool, Title: "claude " + marker})
		rt.Screens[id] = a.screen
	}
	var raw []revier.Project
	for _, name := range names {
		raw = append(raw, revier.Project{Name: revier.ProjectName(name), Path: "/p/" + name, GitURL: "https://example.com/" + name + ".git",
			Targets: []revier.Target{{Name: "home", Home: true, Runtime: &revier.Realization{
				Name: "session:" + name, Launch: []string{"x"}, Match: revier.Match{Title: "^session:" + name + "$"}}}}})
		rt.Add("session:"+name, "kitty", panels[name]...)
	}
	c := &core.Core{Runtime: rt, View: rt, Probes: probes}
	return resize(refreshed(t, c, hosttest.Prepare(raw), emptyState(t)), width, height), rt, fakes
}

// switched is the model after the key that switches between the two lists.
func switched(m tui.Model) tui.Model {
	m, _ = send(m, tea.KeyPressMsg{Code: tea.KeySpace, Mod: tea.ModAlt})
	return m
}

// listedRows is the first line of every row of the list in view, in order:
// the line a row's state and summary are on.
func listedRows(m tui.Model) []string {
	var out []string
	all := lines(m)
	for i := chromeLines; i < len(all)-1; i += 2 {
		left, _, _ := strings.Cut(all[i], "│")
		if strings.TrimSpace(left) != "" {
			out = append(out, strings.TrimSpace(left))
		}
	}
	return out
}

// clearField deletes what a form field holds.
func clearField(m tui.Model) tui.Model {
	next, _ := m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	return next.(tui.Model)
}

// configRoot points the configuration at a scratch directory holding text as
// config.toml.
func configRoot(t *testing.T, text string) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	if err := os.WriteFile(config.File(root), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// configHome is the configuration root a test model is built over: the one
// configRoot or the test pointed REVIER_CONFIG_HOME at, else testenv's
// scratch root.
func configHome() string { return os.Getenv("REVIER_CONFIG_HOME") }

func screen(m tui.Model) string { return strings.Join(lines(m), "\n") }

// oneLine is the screen with every run of blanks and line breaks as one
// space, so a sentence wrapped at its spaces reads whole.
func oneLine(m tui.Model) string { return strings.Join(strings.Fields(screen(m)), " ") }

// rewritten writes text as config.toml while the surface is away, as the
// assistant beside it does, and is the surface once the focus is back and
// the files are read again.
func rewritten(t *testing.T, m tui.Model, root, text string) tui.Model {
	t.Helper()
	if err := os.WriteFile(config.File(root), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ = update(m, tea.BlurMsg{})
	m, cmd := update(m, tea.FocusMsg{})
	m, _ = deliver(m, cmd)
	return m
}

// docWritten writes text as tags.md while the surface is away, and is the
// surface once the focus is back and the files are read again.
func docWritten(t *testing.T, m tui.Model, root, text string) tui.Model {
	t.Helper()
	if err := os.WriteFile(config.TagDocFile(root), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return rewritten(t, m, root, fileText(t, config.File(root)))
}

// firstTag is a tag key that sorts before those of taggedDoc, at the head of
// the frontmatter.
const firstTag = "---\naaa:\n  description: New.\n"

const sharedTargets = `[[target]]
name = "home"
home = true
key = "ctrl-shift-u"
  [target.runtime]
  name = "session:{{.Name}}"
  match = { title = "^session:{{.Name}}$" }
  tabs = ["agent"]

[[target]]
name = "editor"
key = "ctrl-shift-o"
  [target.window]
  launch = ["idea", "{{.Path}}"] # IntelliJ
  match = { class = "^jetbrains-idea" }

[[target]]
name = "agent"
  [target.runtime]
  inside = "home"
    # the agent
    [[target.runtime.panels]]
    kind = "agent"
    title = "Claude Code"
    command = ["claude"]
    [[target.runtime.panels]]
    kind = "shell"
    title = "shell"
`

// notesTarget is a shared target that config.toml gets above the others
// while the surface is away.
const notesTarget = `[[target]]
name = "notes"
  [target.window]
  launch = ["notes"]
  match = { class = "^notes$" }

`

// editorTarget is the editor of sharedTargets, as its text stands there.
const editorTarget = `[[target]]
name = "editor"
key = "ctrl-shift-o"
  [target.window]
  launch = ["idea", "{{.Path}}"] # IntelliJ
  match = { class = "^jetbrains-idea" }

`

func downs(m tui.Model, n int) tui.Model {
	for range n {
		m, _ = press(m, "down")
	}
	return m
}

func wantSelected(t *testing.T, m tui.Model, name, why string) {
	t.Helper()
	if row := selectedRow(t, m); !strings.Contains(row, name) {
		t.Errorf("selected %q, want %s: %s", row, name, why)
	}
}

const fileProject = `
path = "%PATH%"
%GIT%
[[target]]
name = "home"
home = true
  [target.runtime]
  name = "session:{{.Name}}"
  launch = ["sh"]
  match = { title = "^session:{{.Name}}$" }
`

// onDisk writes one project file per name, loads them the way the CLI does,
// and returns the loaded projects and the directory the files are in. path
// maps a name to its directory; a name not in it gets a directory that
// exists.
func onDisk(t *testing.T, names []string, path map[string]string, gitURL map[string]string) ([]core.Project, string) {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		p, ok := path[n]
		if !ok {
			p = t.TempDir()
		}
		git := ""
		if u := gitURL[n]; u != "" {
			git = `git_url = "` + u + `"`
		}
		body := strings.NewReplacer("%PATH%", p, "%GIT%", git).Replace(fileProject)
		if err := os.WriteFile(filepath.Join(dir, n+".toml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	projects, err := config.LoadProjects(dir, config.Inherited{})
	if err != nil {
		t.Fatal(err)
	}
	return projects, dir
}

const demoProject = `# demo
path = "/tmp/demo"

[[target]]
name = "editor"
key = "ctrl-o"
`

// projectSurface is the surface over a configuration root with the shared
// targets of sharedTargets and one project, demo, written as body; the
// runtime is rt. It returns the project file and the state root too.
func projectSurface(t *testing.T, body string, rt *hosttest.FakeRuntime) (tui.Model, string, string) {
	t.Helper()
	return projectSurfaceOver(t, sharedTargets, body, rt)
}

// projectSurfaceOver is projectSurface with shared as config.toml.
func projectSurfaceOver(t *testing.T, shared, body string, rt *hosttest.FakeRuntime) (tui.Model, string, string) {
	t.Helper()
	root := configRoot(t, shared)
	dir := config.ProjectsDir(root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "demo.toml")
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, projects, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	stateRoot := emptyState(t)
	m, _ := clocked(tui.NewWithoutWaits(&core.Core{Runtime: rt, View: rt}, projects, stateRoot, configHome(), cfg, time.Second, theme.Default(), "").StaticCursors())
	next, _ := m.Update(m.Survey()())
	return resize(next.(tui.Model), 140, 60), file, stateRoot
}

func fileText(t *testing.T, file string) string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// clickAt is one press of the left button on a terminal cell.
func clickAt(m tui.Model, x, y int) tui.Model {
	m, _ = clickCell(m, x, y)
	return m
}

// cellOf is the terminal cell where text is first drawn on the surface.
func cellOf(t *testing.T, m tui.Model, text string) (x, y int) {
	t.Helper()
	mr, _ := margins(m)
	for i, line := range lines(m) {
		if col := column(line, text); col >= 0 {
			return col, mr + i
		}
	}
	t.Fatalf("no line holds %q:\n%s", text, screen(m))
	return 0, 0
}

// cursorOn is the line of the surface the cursor bar is on.
func cursorOn(m tui.Model) string {
	for _, line := range lines(m) {
		if strings.Contains(line, "▌") {
			return line
		}
	}
	return ""
}

// setupNote is the footer after a write that changed a key of the desktop.
const setupNote = "run revier setup install to update the desktop's keys"

// margins reads the frame's margin off the rendered surface: the rows above
// its top border and the columns left of it.
func margins(m tui.Model) (rows, cols int) {
	for i, line := range strings.Split(drawn(m), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		// Every line of the surface starts with a gutter space of its own,
		// which is not margin.
		return i, len(line) - len(strings.TrimLeft(line, " ")) - 1
	}
	return 0, 0
}

// probeOf is the world's one agent probe, whose state a test changes between
// the plan and the confirm.
func probeOf(c *core.Core) *hosttest.FakeProbe { return c.Probes[0].(*hosttest.FakeProbe) }

// listColumn is the rows' left side, without the pane beside them.
func listColumn(m tui.Model) string {
	var out []string
	for _, row := range rows(m) {
		left, _, _ := strings.Cut(row, "│")
		out = append(out, left)
	}
	return strings.Join(out, "\n")
}

// saved writes a session into the state root, saved at the given minute.
func saved(t *testing.T, root, name string, minute int, projects ...session.Project) session.Session {
	t.Helper()
	s, _, err := session.Save(root, session.Session{
		Name: name, At: time.Date(2026, 9, 15, 18, minute, 0, 0, time.Local), Projects: projects,
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// fullShutdownPlanned opens the sessions screen's shutdown, shows its plan and
// moves the cursor to the shutdown: a plan that ends a busy agent starts it
// on Cancel.
// The model has no close wait, and the shutdown lists the hosts once after
// its steps, so a window that refuses to close is found still open.
func fullShutdownPlanned(t *testing.T, c *core.Core, projects []core.Project, root string) tui.Model {
	t.Helper()
	m := resize(refreshed(t, c, projects, root), 150, 30)
	m, _ = press(m, "alt+s")
	m, cmd := press(m, "alt+q")
	m, _ = press(run(m, cmd), "up")
	return m
}

// shutDownOnRecord is the full shutdown the state under root records, nil
// with none.
func shutDownOnRecord(t *testing.T, root string) *state.ShutDown {
	t.Helper()
	st, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	return st.ShutDown
}

// seenWorld is world(t, 2) on a surface over root that refreshes at once, so
// a test runs what each survey answers with: the check for an end with no
// shutdown, and the write of what it saw. project-01's workspace holds no
// agent, which the seen and record tests count on.
func seenWorld(t *testing.T, root string) (tui.Model, *hosttest.FakeRuntime) {
	t.Helper()
	rt, _, c, projects := world(t, 2)
	rt.Remove(revier.TargetRef{Host: "rt", ID: "1"})
	rt.Add("session:project-01", "kitty")
	m, _ := clocked(tui.NewWithoutWaits(c, projects, root, configHome(), &config.Config{}, time.Nanosecond, theme.Default(), "").StaticCursors())
	return resize(m, 150, 30), rt
}

// seenSurvey is one survey with every command it answers with run and fed
// back.
func seenSurvey(m tui.Model) tui.Model {
	m, cmd := deliver(m, m.Survey())
	return run(m, cmd)
}

// seenOnDisk is what the surface last wrote under root, and whether it wrote
// anything.
func seenOnDisk(t *testing.T, root string) (session.Session, bool) {
	t.Helper()
	s, err := session.LoadSeen(root)
	if errors.Is(err, session.ErrNoSession) {
		return session.Session{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return s, true
}

// targetsSurface is the surface over a configuration root whose config.toml
// holds sharedTargets and one project with no target of its own, and that
// root.
func targetsSurface(t *testing.T) (tui.Model, string) {
	t.Helper()
	return targetsSurfaceOver(t, sharedTargets)
}

// targetsSurfaceOver is targetsSurface with shared as config.toml.
func targetsSurfaceOver(t *testing.T, shared string) (tui.Model, string) {
	t.Helper()
	m, file, _ := projectSurfaceOver(t, shared, "path = \"/tmp/demo\"\n", hosttest.NewRuntime("rt"))
	return m, filepath.Dir(filepath.Dir(file))
}

// onTargetRow opens the config screen with the cursor on the i-th shared
// target, or on the add row past the last.
func onTargetRow(m tui.Model, i int) tui.Model {
	m, _ = press(m, "alt+c")
	for range 3 + i {
		m, _ = press(m, "down")
	}
	return m
}

// forget removes what the surface wrote, so a test sees whether it writes
// again.
func forget(t *testing.T, root string) {
	t.Helper()
	if err := os.Remove(session.SeenPath(root)); err != nil {
		t.Fatal(err)
	}
}

// homeOf is a recorded project with its home target open.
func homeOf(name string) session.Project {
	return session.Project{Name: revier.ProjectName(name), Targets: []session.Target{{Name: "home"}}}
}

// motion is the pointer moving over a terminal cell, pressing nothing.
func motion(m tui.Model, x, y int) tui.Model {
	next, _ := m.Update(tea.MouseMotionMsg{X: x, Y: y})
	return next.(tui.Model)
}

// shutDownWorld is world with a full shutdown on record, naming a session of
// project-00's home and its agent, and the surface built over that state.
func shutDownWorld(t *testing.T) (m tui.Model, rt *hosttest.FakeRuntime, root string, s session.Session) {
	t.Helper()
	rt, _, c, projects := world(t, 2)
	root = t.TempDir()
	s = saved(t, root, "", 10, session.Project{Name: "project-00", Targets: []session.Target{
		{Name: "home", Agents: []session.Agent{{Harness: "claude"}}},
	}})
	shutDownAt(t, root, time.Date(2026, 9, 15, 18, 30, 0, 0, time.Local), s.ID)
	return resize(refreshed(t, c, projects, root), 150, 30), rt, root, s
}

// sessionWorld is the surface over world with one session saved.
func sessionWorld(t *testing.T, w, h int) tui.Model {
	t.Helper()
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	saved(t, root, "work", 10, homeOf("project-00"))
	return resize(refreshed(t, c, projects, root), w, h)
}

// checkedOut gives each project a directory that is there: Enter opens only
// such a directory.
func checkedOut(t *testing.T, projects []core.Project) {
	t.Helper()
	for i := range projects {
		projects[i].Path = t.TempDir()
	}
}

// shutDownAt writes a full shutdown at a time, naming a session, to the state
// record under root.
func shutDownAt(t *testing.T, root string, at time.Time, id string) {
	t.Helper()
	st := &state.State{}
	st.MarkShutDown(at, id)
	if err := st.Save(root); err != nil {
		t.Fatal(err)
	}
}

// cloningWorld is the surface over cloneable, whose clone runs: Enter started
// it, git made its folder, and a survey has seen the folder there. Its home
// is a runtime target on ctrl-shift-u, its editor a window on ctrl-shift-o.
// root is the state root, which may hold saved sessions.
func cloningWorld(t *testing.T, root string) (*hosttest.FakeRuntime, *hosttest.Fake, tui.Model) {
	t.Helper()
	testenv.NoTools(t)
	rt, wm := hosttest.NewRuntime("rt"), hosttest.New("wm")
	path := filepath.Join(t.TempDir(), "cloneable")
	projects := hosttest.Prepare([]revier.Project{{Name: "cloneable", Path: path, GitURL: "/srv/git/a.git",
		Targets: []revier.Target{
			{Name: "home", Home: true, Key: "ctrl-shift-u", Runtime: &revier.Realization{
				Name: "session:cloneable", Launch: []string{"x"}, Match: revier.Match{Title: "^session:cloneable$"}}},
			{Name: "editor", Key: "ctrl-shift-o", Window: &revier.Realization{
				Launch: []string{"code"}, Match: revier.Match{Class: "^code-cloneable$"}}},
		}}})
	inFiles(projects)
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt, Window: wm}, projects, root), 150, 30)
	m, clone := press(m, "enter")
	if clone == nil {
		t.Fatal("Enter started no clone")
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return rt, wm, survey(m)
}

// step presses a key and delivers the command it returns, when it returns
// one.
func step(m tui.Model, key string) tui.Model {
	m, cmd := press(m, key)
	if cmd == nil {
		return m
	}
	return run(m, cmd)
}

// manyTagsProject is the demo project with more tags than fit on one line.
const manyTagsProject = demoProject + `
[tags]
alpha = "first-value-of-many"
bravo = "second-value-of-many"
charlie = "third-value-of-many"
delta = "fourth-value-of-many"
echo = "fifth-value-of-many"
foxtrot = "sixth-value-of-many"
`

// fits reports a line wider than the terminal, which the terminal would cut
// with no mark.
func fits(t *testing.T, m tui.Model, w int) {
	t.Helper()
	for i, l := range lines(m) {
		if lipgloss.Width(l) > w {
			t.Errorf("line %d is %d wide, over %d: %q", i, lipgloss.Width(l), w, l)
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

// countedWorld is one running project at path, with an agent in each of
// statuses, surveyed on a terminal wide enough for the pane. The path is the
// test's because it sets the project column's width, and with it the room
// the counts beside it have.
func countedWorld(t *testing.T, path string, statuses []revier.Status) tui.Model {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	var probes []revier.AgentProbe
	var panels []revier.Panel
	for i, s := range statuses {
		marker := fmt.Sprintf("agent-%d", i)
		probes = append(probes, &hosttest.FakeProbe{Harness: "claude", Marker: marker,
			State: revier.AgentState{Harness: "claude", Status: s, Activity: marker + " task"}})
		panels = append(panels, revier.Panel{ID: revier.PanelID(fmt.Sprint(i + 1)), Kind: revier.PanelTool, Title: "claude " + marker})
	}
	projects := hosttest.Prepare([]revier.Project{{Name: "duo", Path: path, Targets: []revier.Target{
		{Name: "home", Home: true, Runtime: &revier.Realization{
			Name: "session:duo", Launch: []string{"x"}, Match: revier.Match{Title: "^session:duo$"}}},
	}}})
	rt.Add("session:duo", "kitty", panels...)
	c := &core.Core{Runtime: rt, View: rt, Probes: probes}
	return resize(refreshed(t, c, projects, emptyState(t)), 120, 20)
}

func fileWorld(t *testing.T, names ...string) (*hosttest.FakeRuntime, tui.Model, string) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt}
	projects, dir := onDisk(t, names, nil, nil)
	return rt, resize(refreshed(t, c, projects, emptyState(t)), 120, 20), dir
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
// every choice it opened with cleared.
func filterScreen(m tui.Model) tui.Model {
	m, _ = press(m, "alt+f")
	return clearField(m)
}

// filterText is the surface with the filter screen opened by its key, its
// expression typed as text (alt+e) and deleted.
func filterText(m tui.Model) tui.Model {
	m, _ = press(m, "alt+f")
	m, _ = press(m, "alt+e")
	return clearField(m)
}

// listedName reports whether the project list shows a row of the project.
func listedName(m tui.Model, name string) bool {
	return strings.Contains(listColumn(m), name)
}

// versionAnswer is what a machine answers when it is asked for its revier's
// version.
type versionAnswer struct {
	version string
	err     error
}

// machinesWorld is a surface whose config.toml is text, over an ssh
// configuration of sshHosts, where each machine gives its answer, or 0.21.0.
func machinesWorld(t *testing.T, text, sshHosts string, answers map[string]versionAnswer) (tui.Model, string) {
	t.Helper()
	root := configRoot(t, text)
	sshConfig := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(sshConfig, []byte(sshHosts), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REVIER_SSH_CONFIG", sshConfig)
	version := func(_ context.Context, host string) (string, error) {
		if a, ok := answers[host]; ok {
			return a.version, a.err
		}
		return "0.21.0", nil
	}
	m := refreshed(t, &core.Core{Runtime: hosttest.NewRuntime("rt")}, nil, emptyState(t)).WithMachines("", false, nil, version)
	return resize(m, 80, 20), root
}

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
		&hosttest.FakeProbe{Harness: "claude", Marker: "asking", State: revier.AgentState{Harness: "claude", Status: revier.StatusBlocked, Activity: "needs a decision"}},
		&hosttest.FakeProbe{Harness: "claude", Marker: "resting", State: revier.AgentState{Harness: "claude", Status: revier.StatusIdle, Activity: "done for now"}},
	}}
	m, _ := clocked(tui.NewWithoutWaits(c, projects, emptyState(t), configHome(), cfg, time.Second, theme.Default(), start).StaticCursors())
	return resize(survey(m), 140, 40), root
}

// choices are the rows of the shutdown confirm left of the pane, each
// trimmed, without the line that names the busy agents.
func choices(m tui.Model) []string {
	var out []string
	for _, r := range rows(m) {
		list, _, ok := strings.Cut(r, "│")
		list = strings.Trim(list, " ▌")
		if !ok || list == "" || strings.Contains(list, "alt+p pause first") {
			continue
		}
		out = append(out, list)
	}
	return out
}

// toFirstChoice moves the confirm's cursor to its first row.
func toFirstChoice(m tui.Model) tui.Model {
	for range choices(m) {
		m, _ = press(m, "up")
	}
	return m
}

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

// pauseSurface is the surface over one project whose workspace holds an
// agent, busy in the conversation s1, read by a probe a pause can ask, and
// one more panel per title given, each an agent of its own.
func pauseSurface(t *testing.T, more ...string) (*hosttest.FakeRuntime, *hosttest.FakeLedger, func() []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	panels := []revier.Panel{{ID: "1", Kind: revier.PanelTool, Title: "agent busy", Command: []string{"agent"}, PID: 11, Vars: map[string]string{"session": "s1"}}}
	for i, title := range more {
		id := revier.PanelID(rune('2' + i))
		panels = append(panels, revier.Panel{ID: id, Kind: revier.PanelTool, Title: title, Command: []string{"agent"}, PID: 12 + i})
	}
	rt.Add("session:demo", "", panels...)
	projects := func() []core.Project {
		return []core.Project{core.PrepareProject(revier.Project{Name: "demo", Path: t.TempDir(), Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{Launch: []string{"kitty"}, Match: revier.Match{Title: "^session:demo$"}}},
		}})}
	}
	return rt, &hosttest.FakeLedger{}, projects
}

// pauseCoreOn is the core over the pause surface's runtime and ledger.
func pauseCoreOn(rt *hosttest.FakeRuntime, l *hosttest.FakeLedger) *core.Core {
	return &core.Core{Runtime: rt, View: rt, Probes: []revier.AgentProbe{hosttest.SessionProbe{TitleProbe: hosttest.TitleProbe{Harness: "agent"}, Steer: true}}, Ledger: l, Poll: time.Millisecond}
}

// pauseWorld is the pause surface, surveyed, wide enough for the pane.
func pauseWorld(t *testing.T, more ...string) (tui.Model, *hosttest.FakeRuntime) {
	t.Helper()
	rt, l, projects := pauseSurface(t, more...)
	return resize(refreshed(t, pauseCoreOn(rt, l), projects(), t.TempDir()), 200, 40), rt
}

// withNotes is p with a notes target of the runtime, which holds no agent,
// on the instance "notes:<project>".
func withNotes(p core.Project) core.Project {
	raw := p.Project
	raw.Targets = append(slices.Clone(raw.Targets), revier.Target{Name: "notes", Key: "ctrl-shift-n", Runtime: &revier.Realization{
		Name: "notes:" + string(raw.Name), Launch: []string{"less"}, Match: revier.Match{Title: "^notes:" + string(raw.Name) + "$"}}})
	return core.PrepareProject(raw)
}

// popupSocket binds the popup's socket in a runtime directory of the test's
// own, where popupswitch.Surface tells it a message, and closes it at the end.
func popupSocket(t *testing.T) net.Listener {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", testenv.SocketDir(t))
	path, err := popupswitch.Path()
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	ln, err := popupswitch.Listen(path)
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

// numbered is n lines of an agent's screen, each the prefix and its number.
func numbered(prefix string, n int) []string {
	var out []string
	for i := range n {
		out = append(out, fmt.Sprintf("%s %02d", prefix, i))
	}
	return out
}

// newScreen is the surface over n projects in files, width columns wide,
// with a scratch configuration root, on the new-project screen.
func newScreen(t *testing.T, n, width int) tui.Model {
	t.Helper()
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	testenv.NoTools(t)
	_, _, c, projects := world(t, n)
	inFiles(projects)
	m := resize(refreshed(t, c, projects, emptyState(t)), width, 20)
	m, _ = press(m, "alt+n")
	return m
}

// named is a world of projects with the names given, in that file order, none
// of them open.
func named(t *testing.T, names ...string) (*hosttest.FakeRuntime, *core.Core, []core.Project) {
	t.Helper()
	rt := hosttest.NewRuntime("rt")
	c := &core.Core{Runtime: rt, View: rt, Window: hosttest.New("wm")}
	var raw []revier.Project
	for _, name := range names {
		raw = append(raw, revier.Project{Name: revier.ProjectName(name), Path: "/p/" + name, Targets: []revier.Target{
			{Name: "home", Home: true, Runtime: &revier.Realization{
				Name: "session:" + name, Launch: []string{"x"}, Match: revier.Match{Title: "^session:" + name + "$"}}},
		}})
	}
	return rt, c, hosttest.Prepare(raw)
}

// namedOrder is the projects on the list, top row first.
func namedOrder(m tui.Model, names ...string) []string {
	var out []string
	for _, row := range rows(m) {
		// A row's second line is its path, which ends in the name too.
		if strings.Contains(row, "/p/") {
			continue
		}
		for _, name := range names {
			if strings.Contains(row, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

// listedOrderOf is the names of the project list, from the top.
func listedOrderOf(m tui.Model) []string {
	var out []string
	for _, row := range listedRows(m) {
		out = append(out, regexp.MustCompile(`project-\d+`).FindString(row))
	}
	return out
}

// saysMore reports a body whose last line says that more is below.
func saysMore(m tui.Model) bool {
	all := lines(m)
	return strings.HasSuffix(all[len(all)-2], "↓ more")
}

// targetSection is the lines of a settings screen's Targets section.
func targetSection(m tui.Model) []string {
	_, section, _ := strings.Cut(screen(m), " Targets ─")
	section, _, _ = strings.Cut(section, " Tags ─")
	return strings.Split(section, "\n")[1:]
}

// leftAction is what the left button does: go down, move held, or come up.
type leftAction int

const (
	leftPress leftAction = iota
	leftMotion
	leftRelease
)

// mouseAt is one report of the left button at a cell.
func mouseAt(m tui.Model, x, y int, action leftAction) (tui.Model, tea.Cmd) {
	at := tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}
	msg := map[leftAction]tea.Msg{
		leftPress: tea.MouseClickMsg(at), leftMotion: tea.MouseMotionMsg(at), leftRelease: tea.MouseReleaseMsg(at),
	}[action]
	return update(m, msg)
}

// dragged is the left button pressed on one cell and moved to another, not
// yet released.
func dragged(m tui.Model, fromX, fromY, toX, toY int) tui.Model {
	m, _ = mouseAt(m, fromX, fromY, leftPress)
	m, _ = mouseAt(m, toX, toY, leftMotion)
	return m
}
