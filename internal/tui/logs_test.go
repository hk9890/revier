package tui_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/internal/tui"
)

// logLine is one line of the log as slog writes it.
func logLine(t *testing.T, at time.Time, level, msg string, pid int, attrs map[string]any) string {
	t.Helper()
	rec := map[string]any{"time": at, "level": level, "msg": msg, "pid": pid, "cmd": "tui"}
	for k, v := range attrs {
		rec[k] = v
	}
	b, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

// writeLog writes the day file of the log that holds day.
func writeLog(t *testing.T, root string, day time.Time, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(logging.Dir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logging.Dir(root), "revier-"+day.Format("2006-01-02")+".log"), []byte(strings.Join(lines, "")), 0o644); err != nil {
		t.Fatal(err)
	}
}

// logged is a surface of two projects over a log of four lines this process
// wrote around the hand of the clock, and one another process wrote:
// the line of an error the footer shows at the hand is "the failure".
func logged(t *testing.T) (tui.Model, []core.Project) {
	t.Helper()
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	m, hand := clocked(resize(refreshed(t, c, projects, root), 120, 30))
	me := os.Getpid()
	writeLog(t, root, *hand,
		logLine(t, hand.Add(-3*time.Second), "ERROR", "an older one", me, nil),
		logLine(t, hand.Add(-2*time.Second), "ERROR", "the failure", me, map[string]any{"project": "project-00", "err": "fatal: not found\nsecond line"}),
		logLine(t, hand.Add(-time.Second), "INFO", "went fine", me, nil),
		logLine(t, hand.Add(-500*time.Millisecond), "WARN", "another process", me+1, nil),
		logLine(t, hand.Add(time.Second), "WARN", "a later one", me, nil),
	)
	return m, projects
}

// textCell is the terminal cell where text starts on the line that carries
// it.
func textCell(t *testing.T, m tui.Model, text string) (x, y int) {
	t.Helper()
	for y, line := range strings.Split(drawn(m), "\n") {
		if x := column(line, text); x >= 0 {
			return x, y
		}
	}
	t.Fatalf("no line carries %q:\n%s", text, drawn(m))
	return 0, 0
}

// A line read in full offers the scroll keys only while it is longer than
// the screen: a whole one has nothing to scroll. The help screen does the
// same.
func TestTheScrollKeysAreOfferedOnlyWhereTheTextGoesOn(t *testing.T) {
	for _, tc := range []struct {
		height int
		scroll bool
	}{{40, false}, {8, true}} {
		m, _ := logged(t)
		m = resize(m, 120, tc.height)
		m, _ = press(m, "alt+l")
		m, _ = press(m, "enter")
		if got := strings.Contains(footer(m), "scroll"); got != tc.scroll {
			t.Errorf("at %d rows, footer = %q; want scroll offered %v", tc.height, footer(m), tc.scroll)
		}
	}
	for _, tc := range []struct {
		height int
		scroll bool
	}{{200, false}, {24, true}} {
		m, _ := logged(t)
		m = resize(m, 120, tc.height)
		m, _ = press(m, "alt+h")
		if got := strings.Contains(footer(m), "scroll"); got != tc.scroll {
			t.Errorf("help at %d rows, footer = %q; want scroll offered %v", tc.height, footer(m), tc.scroll)
		}
	}
}

// alt+l lists the warnings and errors of the log, newest first, and Esc goes
// back to the surface it stood over.
func TestAltLListsTheLogNewestFirstAndEscGoesBack(t *testing.T) {
	m, _ := logged(t)
	m, _ = press(m, "alt+l")
	if top := barLine(m); !strings.Contains(top, "Logs") {
		t.Fatalf("top line = %q, want the logs screen", top)
	}
	if rule := ruleLine(m); !strings.Contains(rule, "4 lines") {
		t.Errorf("rule = %q, want the four warnings and errors counted", rule)
	}
	body := strings.Join(rows(m), "\n")
	order := []string{"a later one", "another process", "the failure", "an older one"}
	at := -1
	for _, msg := range order {
		i := strings.Index(body, msg)
		if i <= at {
			t.Fatalf("rows are not %v, newest first:\n%s", order, body)
		}
		at = i
	}
	if strings.Contains(body, "went fine") || strings.Contains(body, "second line") {
		t.Errorf("rows show an INFO line or more than an error's first line:\n%s", body)
	}
	m, _ = press(m, "esc")
	if rule := ruleLine(m); !strings.Contains(rule, " 2 ") {
		t.Errorf("rule = %q after esc, want the project list", rule)
	}
}

// A row's error leaves out the file it names first, and the parser after it, where
// the line's file field is that file, and the line read in full writes a path under the home
// from ~.
func TestALogLineNamesItsFileFromTheHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	file := home + "/cfg/broken.toml"
	_, _, c, projects := world(t, 1)
	root := emptyState(t)
	m, hand := clocked(resize(refreshed(t, c, projects, root), 120, 30))
	writeLog(t, root, *hand, logLine(t, hand.Add(-time.Second), "WARN", "config problem", os.Getpid(),
		map[string]any{"file": file, "err": file + ": toml: line 4: bad"}))

	m, _ = press(m, "alt+l")
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, " line 4: bad") || strings.Contains(body, "toml") {
		t.Errorf("rows =\n%s\nwant the error without its file", body)
	}
	m, _ = press(m, "enter")
	if body := screen(m); !strings.Contains(body, "~/cfg/broken.toml: toml: line 4: bad") || strings.Contains(body, home) {
		t.Errorf("the line in full =\n%s\nwant its paths from ~", body)
	}
}

// A row's error writes a path under the home from ~, as the line read in
// full does, also where no file field names it.
func TestALogRowWritesItsErrorFromTheHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	file := home + "/cfg/broken.toml"
	_, _, c, projects := world(t, 1)
	root := emptyState(t)
	m, hand := clocked(resize(refreshed(t, c, projects, root), 160, 30))
	writeLog(t, root, *hand, logLine(t, hand.Add(-time.Second), "ERROR", "tui", os.Getpid(),
		map[string]any{"err": file + ": toml: line 4: bad"}))

	m, _ = press(m, "alt+l")
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "~/cfg/broken.toml") || strings.Contains(body, home) {
		t.Errorf("rows =\n%s\nwant the error's path from ~", body)
	}
}

// The screen goes back to the screen it was opened from, on Esc and on the
// key that opened it.
func TestTheLogsScreenGoesBackToTheScreenItCameFrom(t *testing.T) {
	m, _ := logged(t)
	m, _ = press(m, "alt+s")
	for _, leave := range []string{"esc", "alt+l"} {
		m, _ = press(m, "alt+l")
		if top := barLine(m); !strings.Contains(top, "Logs") {
			t.Fatalf("top line = %q, want the logs screen over the sessions", top)
		}
		m, _ = press(m, leave)
		if top := barLine(m); !strings.Contains(top, "Sessions") {
			t.Errorf("top line = %q after %s, want the sessions screen", top, leave)
		}
	}
}

// A failed operation names itself in the footer, and a click on it or alt+l
// opens the screen on the line it was logged as: the newest this process
// wrote by the time the footer took it.
func TestAFailedCloneOpensTheLogOnItsLine(t *testing.T) {
	m, projects := logged(t)
	failed, _ := m.Cloned(projects[0], errors.New("fatal: not found\nsecond line"))
	if got, want := strings.TrimSpace(footer(failed)), "clone failed: project-00: fatal: not found (alt+l for details)"; got != want {
		t.Fatalf("footer = %q, want %q", got, want)
	}
	x, y := textCell(t, failed, "clone failed")
	// The copies of a model share the screen, so each way is checked before
	// the next one opens it again.
	var keyed tui.Model
	for _, way := range []struct {
		how  string
		open func() tui.Model
	}{
		{"a click", func() tui.Model { return clickAt(failed, x, y) }},
		{"alt+l", func() tui.Model { keyed, _ = press(failed, "alt+l"); return keyed }},
	} {
		m := way.open()
		if top := barLine(m); !strings.Contains(top, "Logs") {
			t.Fatalf("%s: top line = %q, want the logs screen", way.how, top)
		}
		if row := selectedRow(t, m); !strings.Contains(row, "the failure") {
			t.Errorf("%s: cursor on %q, want the clone's line", way.how, row)
		}
	}

	m, _ = press(keyed, "enter")
	for _, want := range []string{"ERROR the failure", "project", "project-00", "fatal: not found", "second line", "pid"} {
		if !strings.Contains(screen(m), want) {
			t.Errorf("the line in full lacks %q:\n%s", want, screen(m))
		}
	}
	m, _ = press(m, "esc")
	if row := selectedRow(t, m); !strings.Contains(row, "the failure") {
		t.Errorf("esc from the line: cursor on %q, want the same line", row)
	}
}

// With no error in the footer the screen opens on the newest line.
func TestTheLogsScreenOpensOnTheNewestLine(t *testing.T) {
	m, _ := logged(t)
	m, _ = press(m, "alt+l")
	if row := selectedRow(t, m); !strings.Contains(row, "a later one") {
		t.Errorf("cursor on %q, want the newest line", row)
	}
}

// One click on a line of the screen shows it in full.
func TestOneClickOnALineShowsItInFull(t *testing.T) {
	m, _ := logged(t)
	m, _ = press(m, "alt+l")
	x, y := textCell(t, m, "an older one")
	m = clickAt(m, x, y)
	if s := screen(m); !strings.Contains(s, "ERROR an older one") || !strings.Contains(s, "pid") {
		t.Errorf("one click on a line did not show it in full:\n%s", s)
	}
}

// "logs" on the top bar opens the screen, as alt+l does.
func TestLogsOnTheBarOpensTheScreen(t *testing.T) {
	m, _ := logged(t)
	m = resize(m, 140, 30)
	mr, _ := margins(m)
	m = clickAt(m, column(barLine(m), "logs l"), mr)
	if top := barLine(m); !strings.Contains(top, "Logs") {
		t.Fatalf("top line = %q after a click on the bar's logs, want the logs screen", top)
	}
}

// A plan that arrives while the logs screen stands over the shutdown confirm
// is the confirm's: Esc goes back to the plan, not to a survey nobody asks
// for again.
func TestAShutdownPlanThatArrivesUnderTheLogsScreenIsKept(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, plan := press(m, "alt+q")
	if !strings.Contains(drawn(m), "surveying") {
		t.Fatalf("the confirm does not wait for its plan:\n%s", drawn(m))
	}
	m, _ = press(m, "alt+l")
	m = run(m, plan)
	m, _ = press(m, "esc")
	if s := drawn(m); strings.Contains(s, "surveying") {
		t.Errorf("the confirm still waits for the plan that arrived under the logs screen:\n%s", s)
	}
}

// A start dialog whose shutdown left the record while the logs screen stood
// over it is gone when Esc goes back: it would offer a stale restore.
func TestAStartDialogUnderTheLogsScreenGoesWithItsShutdown(t *testing.T) {
	m, _, root, _ := shutDownWorld(t)
	m, _ = press(m, "alt+l")
	if err := (&state.State{}).Save(root); err != nil {
		t.Fatal(err)
	}
	m = survey(m)
	if top := barLine(m); !strings.Contains(top, "Logs") {
		t.Fatalf("top line = %q, want the logs screen kept over the survey", top)
	}
	m, _ = press(m, "esc")
	if top := barLine(m); strings.Contains(top, "Welcome back") {
		t.Errorf("top line = %q after esc, want the surface: no shutdown is on record", top)
	}
}

// An error that comes while the logs screen is up names no key: on this
// screen the key closes it, and the screen read the log before the error.
func TestAnErrorOnTheLogsScreenNamesNoKey(t *testing.T) {
	m, projects := logged(t)
	m, _ = press(m, "alt+l")
	m, _ = m.Cloned(projects[0], errors.New("boom"))
	if got, want := strings.TrimSpace(footer(m)), "clone failed: project-00: boom"; got != want {
		t.Errorf("footer = %q, want %q", got, want)
	}
}

// A go a target refuses keeps the refusal's own words in the footer: they
// say why, and nothing failed.
func TestARefusedGoSaysWhyInTheFooter(t *testing.T) {
	_, _, c, projects := world(t, 1)
	c.Window = nil
	m := resize(refreshed(t, c, projects, emptyState(t)), 150, 30)
	m, _ = press(m, "alt+t")
	m, _ = press(m, "down")
	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter on the editor ran nothing")
	}
	if f := footer(run(m, cmd)); !strings.Contains(f, "editor of project-00: no window host can open it") || strings.Contains(f, "failed") {
		t.Errorf("footer = %q, want the refusal's own words", f)
	}
}

// A press on a project whose file does not parse names the press, the project
// and the reason, in the words of the project's row, and offers the logs: the
// error starts with the file's whole path, which took the room of the reason.
func TestAPressOnAnUnparsableProjectNamesTheFailure(t *testing.T) {
	m, _, _ := projectSurface(t, "path = \"/tmp/demo\"\n[[target\nname = \"x\"\n", hosttest.NewRuntime("rt"))
	got, cmd := press(m, "enter")
	if cmd != nil {
		got = run(got, cmd)
	}
	if row := rows(m)[1]; !strings.Contains(row, "does not load: line 3: ") {
		t.Errorf("the project's second line = %q, want the reason", row)
	}
	if f := footer(got); !strings.Contains(f, "open failed: demo: line 3: ") || !strings.Contains(f, "alt+l for details") {
		t.Errorf("footer after enter = %q, want the failure named with the logs key", f)
	}
	got, _ = press(m, "alt+e")
	if f := footer(got); !strings.Contains(f, "edit failed: demo: line 3: ") || !strings.Contains(f, "alt+l for details") {
		t.Errorf("footer after alt+e = %q, want the failure named with the logs key", f)
	}
}

// The screen the logs screen opened over keeps its focus: Esc comes back to
// the pane's cursor where it was. The pane's cursor is not the pane's place
// on the screen: the log stands over the whole width, not the pane.
func TestTheLogsScreenKeepsThePaneCursor(t *testing.T) {
	m, _ := logged(t)
	m, _ = press(m, "alt+t")
	m, _ = press(m, "down")
	was := paneCursor(m)
	if was == "" {
		t.Fatal("alt+t put no cursor in the pane")
	}
	m, _ = press(m, "alt+l")
	if s := drawn(m); !strings.Contains(s, "an older one") || strings.Contains(s, "Project  project") {
		t.Errorf("the logs screen over the pane's cursor shows the pane, not the log:\n%s", s)
	}
	m, _ = press(m, "esc")
	if got := paneCursor(m); got != was {
		t.Errorf("pane cursor = %q after the logs screen, want %q", got, was)
	}
}

// Esc comes back to the screen as it was scrolled: the help screen read
// half way stands half way again.
func TestTheLogsScreenKeepsTheScrollOfTheScreenUnderIt(t *testing.T) {
	m, _ := logged(t)
	m, _ = press(m, "alt+h")
	for range 5 {
		m, _ = press(m, "down")
	}
	was := drawn(m)
	m, _ = press(m, "alt+l")
	m, _ = press(m, "esc")
	if got := drawn(m); got != was {
		t.Errorf("the help screen after the logs screen =\n%s\nwant it as it was scrolled:\n%s", got, was)
	}
}

// The lines that could not be read are counted on the rule, which a
// terminal of 80 columns still shows whole.
func TestTheUnreadableLinesAreCountedOnANarrowTerminal(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	m, hand := clocked(resize(refreshed(t, c, projects, root), 80, 24))
	writeLog(t, root, *hand, logLine(t, hand.Add(-time.Second), "ERROR", "one", os.Getpid(), nil), "not json\n")
	m, _ = press(m, "alt+l")
	if rule := ruleLine(m); !strings.Contains(rule, "1 line, 1 unreadable") {
		t.Errorf("rule = %q, want the unreadable line counted", rule)
	}
}

// unreadLog is the logs screen at width over a log that cannot be read: a
// file stands where its directory belongs, under the home.
func unreadLog(t *testing.T, width int) tui.Model {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	_, _, c, projects := world(t, 2)
	root := filepath.Join(home, "state")
	if err := (&state.State{}).Save(root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logging.Dir(root), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ := press(resize(refreshed(t, c, projects, root), width, 24), "alt+l")
	return m
}

// A log that could not be read is no clean log: the screen says why in place
// of the lines, once, and for as long as it is open.
func TestALogThatCannotBeReadIsNoCleanLog(t *testing.T) {
	m := unreadLog(t, 120)
	for _, key := range []string{"", "down"} {
		if key != "" {
			m, _ = press(m, key)
		}
		screen := drawn(m)
		if strings.Contains(screen, "Nothing went wrong") {
			t.Errorf("after %q the screen says that nothing went wrong:\n%s", key, screen)
		}
		if got := strings.Count(screen, "The log could not be read: open ~/state/logs: not a directory"); got != 1 {
			t.Errorf("after %q the screen says %d times why the log was not read, want once:\n%s", key, got, screen)
		}
	}
}

// Lines that did not decode are not read as good news either.
func TestALogOfDamagedLinesIsNoCleanLog(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	m, hand := clocked(resize(refreshed(t, c, projects, root), 120, 24))
	writeLog(t, root, *hand, "not json\n")
	m, _ = press(m, "alt+l")
	m, _ = press(m, "down")
	screen := drawn(m)
	if strings.Contains(screen, "Nothing went wrong") || !strings.Contains(screen, "1 line of the log could not be read") {
		t.Errorf("the screen does not say that the log is damaged:\n%s", screen)
	}
}

// A read that fails at one day keeps the lines of the days after it, and the
// rule says for as long as the screen is open that they are not all.
func TestALogReadInPartSaysSoOnTheRule(t *testing.T) {
	_, _, c, projects := world(t, 2)
	root := emptyState(t)
	t.Setenv("HOME", root)
	m, hand := clocked(resize(refreshed(t, c, projects, root), 80, 24))
	writeLog(t, root, *hand, logLine(t, hand.Add(-time.Second), "ERROR", "one", os.Getpid(), nil))
	if err := os.Mkdir(filepath.Join(logging.Dir(root), "revier-"+hand.AddDate(0, 0, -1).Format("2006-01-02")+".log"), 0o755); err != nil {
		t.Fatal(err)
	}
	m, _ = press(m, "alt+l")
	if got := footer(m); !strings.Contains(got, "is a directory") {
		t.Errorf("footer = %q, want why the rest was not read", got)
	}
	m, _ = press(m, "down")
	if rule := ruleLine(m); !strings.Contains(rule, "1 line, not all read") {
		t.Errorf("rule = %q, want it to say that lines are missing", rule)
	}
}

// With nothing logged yet, the screen says that nothing went wrong.
func TestAnAbsentLogIsACleanOne(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m, _ := press(resize(refreshed(t, c, projects, emptyState(t)), 120, 24), "alt+l")
	if screen := drawn(m); !strings.Contains(screen, "Nothing went wrong on this machine in the last 14 days.") {
		t.Errorf("the screen over no log:\n%s", screen)
	}
}

// The pointer lights "logs" on the top bar and the error in the footer: both
// are clicked.
func TestThePointerLightsLogsAndTheFootersError(t *testing.T) {
	inColour(t)
	m, projects := logged(t)
	m = resize(m, 140, 30)
	m, _ = m.Cloned(projects[0], errors.New("boom"))
	for _, text := range []string{"logs", "clone failed"} {
		x, y := textCell(t, m, text)
		if before := drawn(m); drawn(motion(m, x, y)) == before {
			t.Errorf("the surface is unchanged with the pointer on %q", text)
		}
	}
}

// The key and the click on a failed survey open the logs on the line of the
// first survey that failed so, though other lines came since.
func TestAFailedSurveyOpensTheLogsOnItsLine(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	m, now := clocked(resize(refreshed(t, c, projects, emptyState(t)), 120, 30))
	m = silence(m, rt)
	at := m.FooterErrAt()
	if at.IsZero() {
		t.Fatal("the failed survey has no time, want the time it was first said")
	}
	*now = now.Add(time.Hour)
	m = silence(m, rt)
	if got := m.FooterErrAt(); !got.Equal(at) {
		t.Errorf("time = %v after another failed survey, want the first one's, %v", got, at)
	}
	wm.SetInstancesErr(errors.New("wctl: timed out"))
	m = silence(m, rt)
	if got := m.FooterErrAt(); !got.Equal(*now) {
		t.Errorf("time = %v as the window host fails too, want now, %v", got, *now)
	}
	wm.SetInstancesErr(nil)
	*now = now.Add(time.Hour)
	if got := silence(m, rt).FooterErrAt(); !got.Equal(at) {
		t.Errorf("time = %v once the window host answers, want the runtime's again, %v", got, at)
	}
}

// The pointer lights the row it is over on every screen of rows that take a
// click, so the row says so before it is clicked. The selected row keeps its
// own band, no column moves, and the light goes out as the pointer leaves the
// rows and as a key is pressed.
func TestThePointerLightsARowOfEveryScreen(t *testing.T) {
	inColour(t)
	machines := func() tui.Model {
		m, _ := machinesWorld(t, "[[machine]]\nhost = \"buildbox\"\n", "Host buildbox\nHost router\nHost farbox\n", nil)
		return step(resize(m, 110, 24), "alt+r")
	}
	for name, open := range map[string]func() tui.Model{
		"machines":      machines,
		"add a machine": func() tui.Model { return step(machines(), "alt+n") },
		"sessions": func() tui.Model {
			_, _, c, projects := world(t, 2)
			root := emptyState(t)
			saved(t, root, "one", 10, homeOf("project-00"))
			saved(t, root, "two", 20, homeOf("project-00"))
			m, _ := press(resize(refreshed(t, c, projects, root), 110, 24), "alt+s")
			return m
		},
		"logs": func() tui.Model {
			m, _ := logged(t)
			m, _ = press(resize(m, 110, 24), "alt+l")
			return m
		},
	} {
		m, _ := press(open(), "home")
		_, mc := margins(m)
		first := rowTop(m)
		plain := drawn(m)
		if got := drawn(motion(m, mc+6, first)); got != plain {
			t.Errorf("%s: the selected row changed under the pointer", name)
		}
		m = motion(m, mc+6, first+1)
		lit := drawn(m)
		if lit == plain {
			t.Errorf("%s: the second row is not lit under the pointer", name)
			continue
		}
		th := theme.Default()
		if edge := th.OnHover(th.Path).Render("  "); !strings.Contains(lit, edge) {
			t.Errorf("%s: the light under the pointer does not start at the row's first cell", name)
		}
		if ansi.Strip(lit) != ansi.Strip(plain) {
			t.Errorf("%s: the text moved under the pointer:\n%s\nwas\n%s", name, ansi.Strip(lit), ansi.Strip(plain))
		}
		if got := drawn(motion(m, mc+6, first+10)); got != plain {
			t.Errorf("%s: the row stays lit after the pointer left it", name)
		}
		if m, _ = press(m, "up"); drawn(m) != plain {
			t.Errorf("%s: the row stays lit after a key", name)
		}
	}
}

// An ERROR line and a WARN line have marks of their own, so a terminal that
// shows no colour tells them apart, in every glyph set and in one column.
func TestAnErrorLineAndAWarningLineHaveTheirOwnMarks(t *testing.T) {
	for _, glyphs := range theme.GlyphSets() {
		th, err := theme.Lookup("", glyphs)
		if err != nil {
			t.Fatal(err)
		}
		_, _, c, projects := world(t, 1)
		root := emptyState(t)
		m, hand := clocked(resize(tui.NewWithoutWaits(c, projects, root, configHome(), &config.Config{}, time.Second, th, ""), 110, 24))
		writeLog(t, root, *hand,
			logLine(t, hand.Add(-2*time.Second), "ERROR", "same message", os.Getpid(), nil),
			logLine(t, hand.Add(-time.Second), "WARN", "same message", os.Getpid(), nil))
		m, _ = press(m, "alt+l")
		warn, failed := rows(m)[0], rows(m)[1]
		at := column(warn, "same message")
		if at < 0 || column(failed, "same message") != at {
			t.Fatalf("%s: the messages are not in one column: %q and %q", glyphs, warn, failed)
		}
		mark := func(row string) string { return ansi.Cut(row, at-2, at-1) }
		if mark(warn) == mark(failed) || strings.TrimSpace(mark(warn)) == "" {
			t.Errorf("%s: an ERROR line has the mark %q and a WARN line %q", glyphs, mark(failed), mark(warn))
		}
	}
}

// The log line of a failed press says what the footer said: the operation
// and the project. The footer sends the user to it.
func TestAFailedPressIsLoggedByItsNameAndProject(t *testing.T) {
	for pressed, want := range map[string]string{"enter": "open failed", "alt+e": "edit failed"} {
		m, _, _ := projectSurface(t, "path = \"/tmp/demo\"\n[[target\nname = \"x\"\n", hosttest.NewRuntime("rt"))
		log := testenv.CaptureLog(t)
		m, cmd := press(m, pressed)
		if cmd != nil {
			m = run(m, cmd)
		}
		if !strings.Contains(footer(m), want+": demo") {
			t.Fatalf("footer after %s = %q, want %q", pressed, footer(m), want)
		}
		var line struct{ Level, Msg, Project, Err string }
		if err := json.Unmarshal(log.Bytes(), &line); err != nil {
			t.Fatalf("log after %s = %q: %v", pressed, log.String(), err)
		}
		if line.Level != "ERROR" || line.Msg != want || line.Project != "demo" || line.Err == "" {
			t.Errorf("log after %s = %+v, want an ERROR %q of project demo with its reason", pressed, line, want)
		}
	}
}

// The row of a press on a file that does not load gives the reason in the footer's
// words, without the path that the project column stands for. The line opened has
// the whole error.
func TestTheLogsRowOfAFileThatDoesNotLoadHasNoPath(t *testing.T) {
	_, _, c, projects := world(t, 1)
	root := emptyState(t)
	const file, reason = "/cfg/projects/shop.toml", "line 2 (last key \"tags\"): expected value"
	projects[0].File, projects[0].Invalid, projects[0].Unparsed = file, errors.New(file+": toml: "+reason), true
	m, hand := clocked(resize(refreshed(t, c, projects, root), 140, 20))
	log := testenv.CaptureLog(t)
	m, _ = press(m, "enter")
	var logged map[string]any
	if err := json.Unmarshal(log.Bytes(), &logged); err != nil {
		t.Fatalf("log = %q: %v", log.String(), err)
	}
	logged["time"], logged["pid"] = hand.Format(time.RFC3339Nano), os.Getpid()
	line, err := json.Marshal(logged)
	if err != nil {
		t.Fatal(err)
	}
	writeLog(t, root, *hand, string(line))
	m, _ = press(m, "alt+l")
	if row := rows(m)[0]; !strings.HasSuffix(strings.TrimSpace(row), "open failed  project-00  "+reason) {
		t.Errorf("row = %q, want %q after the project", row, reason)
	}
	m, _ = press(m, "enter")
	if s := oneLine(m); !strings.Contains(s, file+": toml: "+reason) {
		t.Errorf("the line in full:\n%s\nwant the whole error", screen(m))
	}
}

// An opened log line that goes on under the screen says so.
func TestAnOpenedLogLineThatGoesOnSaysSo(t *testing.T) {
	_, _, c, projects := world(t, 1)
	root := emptyState(t)
	m, hand := clocked(resize(refreshed(t, c, projects, root), 40, 12))
	writeLog(t, root, *hand, logLine(t, hand.Add(-time.Second), "WARN", "config problem", os.Getpid(),
		map[string]any{"project": "broken-file", "file": "/a/long/path/to/broken-file.toml", "err": "line 2: expected a value"}))
	m, _ = press(m, "alt+l")
	m, _ = press(m, "enter")
	if !saysMore(m) || strings.Contains(oneLine(m), " time ") {
		t.Fatalf("the line does not say that it goes on:\n%s", screen(m))
	}
	m, _ = press(m, "end")
	if saysMore(m) || !strings.Contains(oneLine(m), " time ") {
		t.Errorf("the line's end:\n%s\nwant its last field, and no more", screen(m))
	}
	if m = resize(m, 100, 40); saysMore(m) {
		t.Errorf("a line shown whole says more:\n%s", screen(m))
	}
}

// The row of an error that goes on after its first line ends in a mark; one that
// ends there, blank lines aside, has none.
func TestARowMarksAnErrorOfMoreLines(t *testing.T) {
	_, _, c, projects := world(t, 1)
	root := emptyState(t)
	m, hand := clocked(resize(refreshed(t, c, projects, root), 140, 40))
	for text, want := range map[string]string{"one\ntwo": "one …", "one\n\ntwo": "one …", "one": "one", "one\n\n": "one"} {
		writeLog(t, root, *hand, logLine(t, hand.Add(-time.Second), "ERROR", "the failure", os.Getpid(), map[string]any{"err": text}))
		opened, _ := press(m, "alt+l")
		if row := strings.TrimSpace(selectedRow(t, opened)); !strings.HasSuffix(row, "the failure  "+want) {
			t.Errorf("the row of %q = %q, want it to end in %q", text, row, want)
		}
	}
}

// The columns of the log are as wide as the widest value of any day, so one
// long message of yesterday took the room of the error on every row. The error
// is what the screen is opened for: it keeps a share, in one column.
func TestALongMessageLeavesEveryErrorItsShare(t *testing.T) {
	const long = "raise: the window host never listed the new window"
	reasons := []string{`toml: line 2 (last key "path"): expected a value`, `target "diff" runs no command at all here`}
	for _, tc := range []struct{ width, height, share int }{{60, 20, 12}, {79, 24, 23}, {80, 24, 24}, {140, 40, 40}} {
		_, _, c, projects := world(t, 1)
		root := emptyState(t)
		m, hand := clocked(resize(refreshed(t, c, projects, root), tc.width, tc.height))
		yesterday := hand.AddDate(0, 0, -1)
		writeLog(t, root, yesterday, logLine(t, yesterday, "WARN", long, os.Getpid(), nil))
		writeLog(t, root, *hand,
			logLine(t, *hand, "WARN", "config problem", os.Getpid(), map[string]any{"project": "broken-file", "err": reasons[0]}),
			logLine(t, *hand, "WARN", "command", os.Getpid(), map[string]any{"project": "a-project-of-20-cells", "err": reasons[1]}),
		)
		m, _ = press(m, "alt+l")

		// Newest first, and of one moment the last written.
		at := column(rows(m)[1], reasons[0][:tc.share-1])
		if at < 0 || column(rows(m)[0], reasons[1][:tc.share-1]) != at {
			t.Errorf("at %d columns:\n%s\nwant %d cells of each error, in one column", tc.width, screen(m), tc.share)
		}
		// The message with neither project nor error has the row to itself.
		if row := rows(m)[2]; !strings.Contains(row, long[:min(len(long), tc.width-25)]) {
			t.Errorf("row = %q, want the message to take the empty columns", row)
		}
	}
}

// The error keeps no more than the widest one needs, and nothing in a log of
// none: a message is not cut beside blanks.
func TestAShortErrorOrNoneLeavesTheMessageItsRoom(t *testing.T) {
	_, _, c, projects := world(t, 1)
	root := emptyState(t)
	m, hand := clocked(resize(refreshed(t, c, projects, root), 60, 20))
	for _, errText := range []string{"", "EOF"} {
		writeLog(t, root, *hand, logLine(t, *hand, "WARN", "status command took too long", os.Getpid(), map[string]any{"project": "shop", "err": errText}))
		opened, _ := press(m, "alt+l")
		if row := rows(opened)[0]; !strings.HasSuffix(strings.TrimSpace(row), strings.TrimSpace("status command took too long  shop  "+errText)) {
			t.Errorf("row = %q, want the message and the error %q whole", row, errText)
		}
	}
}
