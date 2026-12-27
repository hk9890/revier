package tui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/theme"
)

// The logs screen runs with no root model: it opens on the line of the
// footer's error, shows a line's fields as text, and Esc steps back from the
// line to the lines and from the lines out.
func TestTheLogsScreenReadsALineWithNoRootModel(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.Local)
	me := strconv.Itoa(os.Getpid())
	line := func(at time.Time, msg, pid, extra string) string {
		return `{"time":"` + at.Format(time.RFC3339Nano) + `","level":"ERROR","msg":"` + msg + `","pid":` + pid + extra + "}\n"
	}
	if err := os.MkdirAll(logging.Dir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	text := line(now.Add(-time.Minute), "go", me, `,"err":"kitty said \u001b[31mred\u001b[0m"`) +
		line(now.Add(time.Minute), "later", me, "")
	if err := os.WriteFile(filepath.Join(logging.Dir(root), "revier-"+now.Format("2006-01-02")+".log"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}

	th := theme.Default()
	sf := surface{theme: th, spun: th, keys: newKeyMap(), stateRoot: root, list: 60, page: 10}
	sc := newLogsScreen(th)
	sc.open(sf, now, time.Time{})
	if it := sc.list.SelectedItem().(logItem); it.line.Msg != "later" {
		t.Errorf("with no error, cursor on %q, want the newest line", it.line.Msg)
	}
	sc.open(sf, now, now)
	if it := sc.list.SelectedItem().(logItem); it.line.Msg != "go" {
		t.Fatalf("cursor on %q, want the newest line of this process at the error's time", it.line.Msg)
	}

	if res, _ := sc.key(sf, pressedKey(tea.KeyPressMsg{Code: tea.KeyEnter})); res.then != nil || !sc.reading {
		t.Fatal("enter did not show the line")
	}
	full := sc.full(sf)
	if !strings.Contains(full, "kitty said red") || strings.Contains(full, "\x1b[31m") {
		t.Errorf("the line in full = %q, want its err as text", full)
	}
	esc := pressedKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if res, _ := sc.key(sf, esc); res.then != nil || sc.reading {
		t.Errorf("esc on the line: asked %v, reading %v; want the lines", res.then, sc.reading)
	}
	if res, _ := sc.key(sf, esc); res.then != (logsClosed{}) {
		t.Error("esc on the lines did not close the screen")
	}
}

// A row too long for the screen is cut with a mark, so a project or an error
// cut at the edge does not read as whole.
func TestALogRowCutAtTheEdgeEndsInAMark(t *testing.T) {
	d := logDelegate{theme: theme.Default(), timeWidth: 2, msgWidth: 2, projWidth: 30}
	l := plainList(d)
	l.SetWidth(30)
	var b strings.Builder
	d.Render(&b, l, 1, newLogItem(logging.Line{Level: "WARN", Msg: "go", Project: "an-extremely-long-name", Err: "it failed"}))
	if row := strings.TrimRight(ansi.Strip(b.String()), " "); !strings.HasSuffix(row, "an-extremely-lo…") {
		t.Errorf("row = %q, want it cut at the edge with a mark", row)
	}
}

// A line read in full puts its error first, under the heading, and once: it
// is why the line is opened, and it is written last. Every other field keeps
// its place, an empty error too.
func TestALineInFullPutsItsErrorFirst(t *testing.T) {
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.Local)
	th := theme.Default()
	for errText, want := range map[string]string{
		"hc: exited as soon as it started": "ERROR go err time level msg pid project err_kind",
		"":                                 "ERROR go time level msg pid project err_kind err",
	} {
		root := t.TempDir()
		if err := os.MkdirAll(logging.Dir(root), 0o755); err != nil {
			t.Fatal(err)
		}
		line := `{"time":"` + now.Format(time.RFC3339Nano) + `","level":"ERROR","msg":"go","pid":1,"project":"quits","err_kind":"start","err":"` + errText + `"}`
		if err := os.WriteFile(filepath.Join(logging.Dir(root), "revier-"+now.Format("2006-01-02")+".log"), []byte(line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		sc := newLogsScreen(th)
		sf := surface{theme: th, spun: th, keys: newKeyMap(), stateRoot: root, list: 78, page: 10}
		sc.open(sf, now, time.Time{})

		full := ansi.Strip(sc.full(sf))
		heading, fields, _ := strings.Cut(full, "\n\n")
		got := strings.Fields(heading)
		for _, row := range strings.Split(fields, "\n") {
			got = append(got, strings.Fields(row)[0])
		}
		if strings.Join(got, " ") != want {
			t.Errorf("order = %q, want %q:\n%s", strings.Join(got, " "), want, full)
		}
	}
}
