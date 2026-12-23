package tui_test

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/build"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// Each machine says what its revier answered before it is picked: its
// version, that the machine answers and runs none, or that it does not
// answer, and the pane says why.
func TestEachMachineShowsWhatItAnswered(t *testing.T) {
	up := hosttest.NewRemote("buildbox")
	up.Revier = "0.21.0"
	bare := hosttest.NewRemote("farbox")
	bare.Err = fmt.Errorf("farbox: no revier on the PATH ssh gives: %w", revier.ErrNoRevier)
	down := hosttest.NewRemote("deadbox")
	down.Err = errors.New("deadbox: no answer on port 22")
	text := "[[machine]]\nhost = \"buildbox\"\n\n[[machine]]\nhost = \"farbox\"\n\n[[machine]]\nhost = \"deadbox\"\n"
	m, _ := machinesWorld(t, text, "", map[string]*hosttest.FakeRemote{"buildbox": up, "farbox": bare, "deadbox": down})

	m = step(m, "alt+r")
	r := machineRows(m)
	for i, want := range []string{"revier 0.21.0", "no revier", "does not answer"} {
		if len(r) <= i || !strings.Contains(r[i], want) {
			t.Errorf("rows = %q, want row %d to say %q", r, i, want)
		}
	}
	m = resize(m, 120, 20)
	m = step(m, "down")
	m = step(m, "down")
	if p := pane(m); !strings.Contains(p, "deadbox") || !strings.Contains(p, "no answer on port 22") {
		t.Errorf("pane = %q, want why deadbox gave no version", p)
	}
}

// A machine whose revier is another version than this machine's says it in
// the warning colour, on its row and in the pane, and the pane names this
// machine's version; a machine on the same version stays in the colour of
// one that answered.
func TestAMachineOnAnotherVersionIsAWarning(t *testing.T) {
	inColour(t)
	th := theme.Default()
	same := hosttest.NewRemote("farbox")
	same.Revier = build.Version
	other := hosttest.NewRemote("buildbox")
	other.Revier = "0.21.0"
	text := "[[machine]]\nhost = \"farbox\"\n\n[[machine]]\nhost = \"buildbox\"\n"
	m, _ := machinesWorld(t, text, "", map[string]*hosttest.FakeRemote{"farbox": same, "buildbox": other})
	m = resize(m, 120, 20)
	m = step(m, "alt+r")

	list := listColumn(m)
	if !strings.Contains(list, th.Warning.Render("revier 0.21.0")) {
		t.Errorf("list =\n%q\nwant buildbox's version in the warning colour", list)
	}
	if !strings.Contains(list, th.OnSelection(th.Running).Render("revier "+build.Version)) {
		t.Errorf("list =\n%q\nwant farbox's version in the colour of one that answered", list)
	}
	m = step(m, "down")
	if p := drawn(m); !strings.Contains(p, th.Warning.Render("differs from this machine ("+build.Version+")")) {
		t.Errorf("surface =\n%q\nwant the pane to name this machine's version as a warning", p)
	}
}

// "new" offers the hosts of the ssh configuration that are not on the list,
// without this machine. Enter writes the host to config.toml at once, with
// the file's comments kept, and the machine is on the list, asked as the
// others were.
func TestNewAddsAHostFromTheSshConfiguration(t *testing.T) {
	machine, err := os.Hostname()
	if err != nil {
		t.Skip("no hostname:", err)
	}
	text := "# my machines\n[[machine]]\nhost = \"buildbox\"\n"
	m, root := machinesWorld(t, text, "Host buildbox\nHost router\nHost "+machine+"\n", nil)

	m = step(m, "alt+r")
	m = step(m, "alt+n")
	if h := barLine(m); !strings.Contains(h, "Add a machine") {
		t.Errorf("header = %q, want the add step named", h)
	}
	r := rows(m)
	if len(r) < 1 || !strings.Contains(r[0], "router") || strings.Contains(screen(m), "buildbox") || strings.Contains(screen(m), machine) {
		t.Fatalf("rows = %q, want router alone", r)
	}

	m = step(m, "enter")
	got := fileText(t, config.File(root))
	if !strings.Contains(got, "# my machines") || !strings.Contains(got, "host = \"router\"") {
		t.Errorf("config.toml =\n%s\nwant router added and the comment kept", got)
	}
	r = machineRows(m)
	if len(r) < 2 || !strings.Contains(r[1], "router") || !strings.Contains(r[1], "revier 0.21.0") {
		t.Errorf("rows = %q, want router on the list, asked", r)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "router") {
		t.Errorf("selected %q, want the cursor on the machine added", row)
	}
}

// With every host of the ssh configuration on the list, "new" says so and
// opens no empty list.
func TestNewWithEveryHostOnTheListSaysSo(t *testing.T) {
	m, _ := machinesWorld(t, "[[machine]]\nhost = \"buildbox\"\n", "Host buildbox\n", nil)
	m = step(m, "alt+r")
	m = step(m, "alt+n")
	if f := footer(m); !strings.Contains(f, "every host in") {
		t.Errorf("footer = %q, want every host said to be on the list", f)
	}
	if h := barLine(m); !strings.Contains(h, "Machines") {
		t.Errorf("header = %q, want the machines still up", h)
	}
}

// "remove" takes a machine no link names off the list at once, and its
// table out of config.toml; the file's comments stay.
func TestRemoveTakesAMachineWithNoLinkOffAtOnce(t *testing.T) {
	text := "# my machines\n[[machine]]\nhost = \"buildbox\"\n\n[[machine]]\nhost = \"farbox\" # the far one\n"
	m, root := machinesWorld(t, text, "", nil)
	m = step(m, "alt+r")
	m = step(m, "down")
	m = step(m, "alt+d")
	if body := screen(m); strings.Contains(body, "farbox") || !strings.Contains(body, "buildbox") {
		t.Errorf("screen =\n%s\nwant farbox off the list", body)
	}
	got := fileText(t, config.File(root))
	if strings.Contains(got, `"farbox"`) || !strings.Contains(got, "# my machines") || !strings.Contains(got, "# the far one") {
		t.Errorf("config.toml =\n%s\nwant farbox gone and the comments kept", got)
	}
}

// A remove on the last row leaves the cursor on the new last row, and a
// machine added by hand since the screen opened is listed and asked.
func TestRemoveOnTheLastRowKeepsTheCursorThereAndAsksAMachineAddedByHand(t *testing.T) {
	text := "[[machine]]\nhost = \"buildbox\"\n\n[[machine]]\nhost = \"farbox\"\n\n[[machine]]\nhost = \"deadbox\"\n"
	m, root := machinesWorld(t, text, "", nil)
	m = step(m, "alt+r")
	if err := config.AddMachine(root, "router"); err != nil {
		t.Fatal(err)
	}
	m = step(m, "down")
	m = step(m, "down")
	m = step(m, "alt+d")
	if row := selectedRow(t, m); !strings.Contains(row, "router") {
		t.Errorf("selected %q, want the cursor on the new last row", row)
	}
	if r := machineRows(m); len(r) < 3 || !strings.Contains(r[2], "router") || !strings.Contains(r[2], "revier 0.21.0") {
		t.Errorf("rows = %q, want router listed and asked", r)
	}
}

// A remove's question holds the rows still: a second click on a row is no
// Enter that answers it.
func TestARemoveQuestionHoldsTheRowsStill(t *testing.T) {
	m, _, root := linkWorld(t, remoteOnDisk(t, "alpha"), "alpha")
	m = step(m, "alt+r")
	m = step(m, "alt+d")
	_, x := margins(m)
	y := -1
	for i, line := range strings.Split(drawn(m), "\n") {
		if left, _, _ := strings.Cut(line, "│"); strings.Contains(left, "buildbox") {
			y = i
			break
		}
	}
	m = clickAt(m, x+5, y)
	m = clickAt(m, x+5, y)
	cfg, err := config.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Declares("buildbox") {
		t.Error("a double click under the question took buildbox off the list")
	}
	if f := footer(m); !strings.Contains(f, `take "buildbox" off the list? 1 link to it stays`) {
		t.Errorf("footer = %q, want the question still up", f)
	}
}

// "remove" on a machine a link names asks first in the footer, as a delete
// asks, and says the link stays; Esc and Enter keep the machine, and y takes
// it off with the link left here.
func TestRemoveAsksFirstForAMachineALinkNames(t *testing.T) {
	m, _, root := linkWorld(t, remoteOnDisk(t, "alpha"), "alpha")
	m = step(m, "alt+r")
	m = step(m, "alt+d")
	if f := footer(m); !strings.Contains(f, `take "buildbox" off the list? 1 link to it stays`) || !strings.Contains(f, "y take it off") {
		t.Fatalf("footer = %q, want the question, and the link said to stay", f)
	}
	for _, keep := range []string{"esc", "alt+k"} {
		m = step(m, keep)
		cfg, err := config.Read(root)
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.Declares("buildbox") {
			t.Fatalf("%s took buildbox off the list, want it kept", keep)
		}
		m = step(m, "esc")
		m = step(m, "alt+r")
		m = step(m, "alt+d")
	}

	m = step(m, "y")
	cfg, err := config.Read(root)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Declares("buildbox") {
		t.Error("buildbox is still declared, want it off the list")
	}
	m = step(m, "esc")
	if body := screen(m); !strings.Contains(body, "alpha") {
		t.Errorf("screen =\n%s\nwant the link still a row", body)
	}
}

// The wheel under a remove's question moves no cursor: the question names the
// machine the cursor is on.
func TestTheWheelUnderARemoveQuestionLeavesTheCursor(t *testing.T) {
	m, _, _ := linkWorld(t, remoteOnDisk(t, "alpha"), "alpha")
	m = step(m, "alt+r")
	if row := cursorOn(wheel(m, 2, tea.MouseWheelDown)); !strings.Contains(row, "farbox") {
		t.Fatalf("cursor on %q after the wheel, want farbox", row)
	}
	m = step(m, "alt+d")
	if row := cursorOn(wheel(m, 2, tea.MouseWheelDown)); !strings.Contains(row, "buildbox") {
		t.Errorf("cursor on %q after the wheel under the question, want buildbox", row)
	}
}

// With no machine on the list the wheel scrolls the text in the rows' place,
// and only over it: over the pane beside it the text stays.
func TestTheWheelOverThePaneLeavesTheTextOfNoMachines(t *testing.T) {
	m, _ := machinesWorld(t, "", "", nil)
	m = step(resize(m, 120, 8), "alt+r")
	before := screen(m)
	if over := screen(wheel(m, 2, tea.MouseWheelDown)); over == before {
		t.Fatalf("screen =\n%s\nafter the wheel over the text, want it scrolled", over)
	}
	if beside := screen(wheel(m, 100, tea.MouseWheelDown)); beside != before {
		t.Errorf("screen =\n%s\nafter the wheel over the pane, want\n%s", beside, before)
	}
}
