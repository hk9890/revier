package tui_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/build"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

const twoMachines = "[[machine]]\nhost = \"buildbox\"\n\n[[machine]]\nhost = \"farbox\"\n"

// alt+r lists the machines config.toml declares, and not every host the ssh
// configuration names.
func TestAltRListsTheMachines(t *testing.T) {
	m, _ := machinesWorld(t, twoMachines, "Host buildbox\nHost farbox\nHost github.com\n", nil)

	m = step(m, "alt+r")
	if r := machineRows(m); len(r) < 2 || !strings.Contains(r[0], "buildbox") || !strings.Contains(r[1], "farbox") || strings.Contains(screen(m), "github.com") {
		t.Fatalf("rows = %q, want the two machines and not github.com", r)
	}
	if h := barLine(m); !strings.Contains(h, "Machines") || !strings.Contains(h, "new alt+n") {
		t.Errorf("header = %q, want the screen named, and its bar", h)
	}
}

// A config.toml shared with the other machines declares this one too, and the
// screen lists it once, as itself.
func TestAltRListsThisMachineOnce(t *testing.T) {
	machine, err := os.Hostname()
	if err != nil {
		t.Skip("no hostname:", err)
	}
	m, _ := machinesWorld(t, twoMachines+"\n[[machine]]\nhost = \""+machine+"\"\n", "", nil)
	m = step(m, "alt+r")
	if body := strings.Join(rows(m), "\n"); strings.Count(body, machine) != 1 || !strings.Contains(body, "this machine") || !strings.Contains(body, "buildbox") {
		t.Errorf("rows = %q, want this machine once, as itself", body)
	}
}

// With no machines declared the screen opens, with no error, and says how to
// add one. The footer offers no key that acts on a machine: there is none.
func TestAltRWithNoMachinesSaysHowToAddOne(t *testing.T) {
	m, _ := machinesWorld(t, "", "", nil)
	m = step(m, "alt+r")
	if body := oneLine(m); !strings.Contains(body, "No machines on the list.") || !strings.Contains(body, "A machine is another computer you reach over ssh that runs revier.") || !strings.Contains(body, "revier can show it in place of this one, with its windows on this desktop.") || !strings.Contains(body, "alt+n adds one") {
		t.Errorf("screen =\n%s\nwant what a machine is and how to add one", screen(m))
	}
	f := footer(m)
	if strings.Contains(f, "no ") {
		t.Errorf("footer = %q, want no error", f)
	}
	if strings.Contains(f, "enter") || strings.Contains(f, "alt+d") || !strings.Contains(f, "alt+n") {
		t.Errorf("footer = %q on no machines, want alt+n and no enter or alt+d", f)
	}
	if h := barLine(m); strings.Contains(h, "remove") || !strings.Contains(h, "new alt+n") {
		t.Errorf("header = %q on no machines, want new and no remove", h)
	}
}

// Esc walks back a level at a time: the ssh hosts, the machines, the list.
func TestEscWalksBackFromTheSshHosts(t *testing.T) {
	m, _ := machinesWorld(t, twoMachines, "Host router\n", nil)
	m = step(m, "alt+r")
	m = step(m, "alt+n")
	m = step(m, "esc")
	if r := machineRows(m); len(r) < 1 || !strings.Contains(r[0], "buildbox") {
		t.Errorf("rows = %q, want the machines again", r)
	}
	m = step(m, "esc")
	if h := barLine(m); strings.Contains(h, "Machines") {
		t.Errorf("header = %q, want the project list", h)
	}
}

// alt+r on the machines closes them, as Esc does, and does nothing on the ssh
// hosts, where a choice is under way.
func TestAltRClosesTheMachines(t *testing.T) {
	m, _ := machinesWorld(t, twoMachines, "Host router\n", nil)
	before := drawn(m)
	m = step(step(m, "alt+r"), "alt+n")
	hosts := screen(m)
	if m = step(m, "alt+r"); screen(m) != hosts {
		t.Errorf("screen =\n%s\nwant alt+r to leave the ssh hosts up", screen(m))
	}
	m = step(step(m, "esc"), "alt+r")
	if got := drawn(m); got != before {
		t.Errorf("surface after alt+r twice =\n%s\nwant\n%s", got, before)
	}
}

// The screen stands over the surface and owns the keys: a letter does not
// filter the list behind it, and Tab does not move a cursor that is not on
// the surface.
func TestTheMachinesScreenOwnsTheKeys(t *testing.T) {
	m, _ := machinesWorld(t, twoMachines, "", nil)
	m = step(m, "alt+r")

	m, _ = press(m, "a")
	m, _ = press(m, "tab")
	if r := machineRows(m); len(r) < 2 || !strings.Contains(r[0], "buildbox") || !strings.Contains(r[1], "farbox") {
		t.Errorf("rows = %q, want the machines untouched", r)
	}
	if f := footer(m); !strings.Contains(f, "show it") {
		t.Errorf("footer = %q, want the screen's own legend", f)
	}
}

// Each machine says what its revier answered before it is picked: its
// version, that the machine answers and runs none, or that it does not
// answer, and the pane says why.
func TestEachMachineShowsWhatItAnswered(t *testing.T) {
	text := "[[machine]]\nhost = \"buildbox\"\n\n[[machine]]\nhost = \"farbox\"\n\n[[machine]]\nhost = \"deadbox\"\n"
	m, _ := machinesWorld(t, text, "", map[string]versionAnswer{
		"buildbox": {version: "0.21.0"},
		"farbox":   {err: fmt.Errorf("farbox: no revier on the PATH of the login shell there: %w", revier.ErrNoRevier)},
		"deadbox":  {err: errors.New("deadbox: no answer on port 22")},
	})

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

// With no pane beside the rows, what the pane says of the machine under the
// cursor stands under them, and that row stays in view on a short terminal.
func TestANarrowTerminalSaysWhyAMachineDoesNotAnswer(t *testing.T) {
	text := twoMachines + "\n[[machine]]\nhost = \"deadbox\"\n\n[[machine]]\nhost = \"lostbox\"\n"
	m, _ := machinesWorld(t, text, "", map[string]versionAnswer{
		"buildbox": {err: errors.New("buildbox: hostname does not resolve")},
		"farbox":   {version: "0.44.2"},
		"lostbox":  {err: errors.New("lostbox: its host key is not the one this machine knows - run `ssh lostbox` and read what it says")},
	})
	m = step(m, "alt+r")
	for _, size := range [][2]int{{80, 24}, {60, 20}, {60, 16}, {60, 12}, {60, 10}, {100, 14}} {
		m = step(resize(m, size[0], size[1]), "home")
		for _, want := range []string{"this machine", "does not resolve", "differs from this machine (" + build.Version + ")", "0.21.0", "read what it says"} {
			if body := oneLine(m); !strings.Contains(body, want) {
				t.Errorf("%dx%d: screen =\n%s\nwant %q", size[0], size[1], screen(m), want)
			}
			if !strings.Contains(screen(m), theme.Default().Glyphs.Cursor) {
				t.Errorf("%dx%d: screen =\n%s\nwant the row under the cursor in view", size[0], size[1], screen(m))
			}
			fits(t, m, size[0])
			m = step(m, "down")
		}
	}
	if s := screen(step(m, "home")); strings.Contains(s, "Status") {
		t.Errorf("screen =\n%s\nwant no word of what the row says already", s)
	}
	if s := screen(resize(step(m, "home"), 120, 30)); strings.Count(s, "Status") != 1 {
		t.Errorf("screen =\n%s\nwant the facts in the pane alone", s)
	}
}

// A click under the rows, on what is said of one, chooses none.
func TestAClickUnderTheMachinesChoosesNone(t *testing.T) {
	m, _ := machinesWorld(t, twoMachines, "", nil)
	m = step(m, "alt+r")
	was := selectedRow(t, m)
	for y := chromeLines + 3; y < 19; y++ {
		if m, _ = update(m, tea.MouseClickMsg{X: 6, Y: y, Button: tea.MouseLeft}); selectedRow(t, m) != was {
			t.Fatalf("a click on line %d moved the cursor to %q", y, selectedRow(t, m))
		}
	}
}

// The rows stand still as the cursor moves and as a machine answers late, so the
// second click of a double click lands on the machine of the first, on a
// terminal with little room too.
func TestTheMachinesStandStillOverTheReason(t *testing.T) {
	text := twoMachines
	for _, host := range []string{"box1", "box2", "box3", "box4"} {
		text += "\n[[machine]]\nhost = \"" + host + "\"\n"
	}
	fine := map[string]versionAnswer{}
	for _, host := range []string{"buildbox", "farbox", "box1", "box2", "box3", "box4"} {
		fine[host] = versionAnswer{version: build.Version}
	}
	long := errors.New("box: its host key is not the one this machine knows - run `ssh box` and read what it says")
	for name, answers := range map[string]map[string]versionAnswer{
		"some fail": {"farbox": {err: long}, "box4": {err: long}}, "all are fine": fine,
	} {
		t.Run(name, func(t *testing.T) { machinesStandStill(t, text, answers) })
	}
}

func machinesStandStill(t *testing.T, text string, answers map[string]versionAnswer) {
	t.Helper()
	m, _ := machinesWorld(t, text, "", answers)
	m, asks := press(resize(m, 60, 12), "alt+r")
	m = step(m, "home")
	shown := func() string {
		var names []string
		for _, l := range rows(m) {
			if name := strings.Fields(strings.TrimLeft(l, " "+theme.Default().Glyphs.Cursor+theme.Default().Glyphs.Remote)); len(name) > 0 && slices.Contains([]string{"buildbox", "farbox", "box1", "box2", "box3", "box4"}, name[0]) {
				names = append(names, name[0])
			}
		}
		return strings.Join(names, " ")
	}
	before := shown()
	if before == "" {
		t.Fatalf("screen =\n%s\nwant rows", screen(m))
	}
	m = run(m, asks)
	if got := shown(); got != before {
		t.Errorf("rows are %q once the machines answered, want %q", got, before)
	}
	for range strings.Fields(before) {
		m = step(m, "down")
		if got := shown(); got != before {
			t.Errorf("rows are %q with the cursor on %q, want %q", got, selectedRow(t, m), before)
		}
	}
}

// A machine whose revier is another version than this machine's says it in
// the warning colour, on its row and in the pane, and the pane names this
// machine's version; a machine on the same version stays in the colour of
// one that answered.
func TestAMachineOnAnotherVersionIsAWarning(t *testing.T) {
	inColour(t)
	th := theme.Default()
	text := "[[machine]]\nhost = \"farbox\"\n\n[[machine]]\nhost = \"buildbox\"\n"
	m, _ := machinesWorld(t, text, "", map[string]versionAnswer{"farbox": {version: build.Version}, "buildbox": {version: "0.21.0"}})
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

// "remove" is on the top line only where it acts: this machine cannot be
// removed, and it leaves the line with the cursor.
func TestTheBarOffersRemoveOnAnotherMachineAlone(t *testing.T) {
	m, _ := machinesWorld(t, twoMachines, "", nil)
	m = step(m, "alt+r")
	if h := barLine(m); !strings.Contains(h, "new alt+n") || !strings.Contains(h, "remove alt+d") {
		t.Errorf("header = %q on another machine, want new and remove", h)
	}
	m = step(m, "up")
	if h := barLine(m); !strings.Contains(h, "new alt+n") || strings.Contains(h, "remove") {
		t.Errorf("header = %q on this machine, want new and no remove", h)
	}
	m = step(m, "down")
	if h := barLine(m); !strings.Contains(h, "remove alt+d") {
		t.Errorf("header = %q back on another machine, want remove again", h)
	}
}

// The band of the selected row runs under the machine's icon too, on the
// machines and on the ssh hosts, as the light under the pointer does. The icon of
// another row has none.
func TestTheSelectionRunsUnderTheMachinesIcon(t *testing.T) {
	inColour(t)
	th := theme.Default()
	m, _ := machinesWorld(t, twoMachines, "Host router\nHost switch\n", nil)
	m = step(resize(m, 120, 20), "alt+r")
	icon := th.Glyphs.Remote + " "
	for _, name := range []string{"machines", "ssh hosts"} {
		if name == "ssh hosts" {
			m = step(m, "alt+n")
		}
		list := listColumn(m)
		if !strings.Contains(list, th.OnSelection(th.Remote).Render(icon)) {
			t.Errorf("%s =\n%q\nwant the icon of the selected row on its band", name, list)
		}
		if !strings.Contains(list, th.Remote.Render(icon)) {
			t.Errorf("%s =\n%q\nwant the icon of another row with no band", name, list)
		}
		x, y := cellOf(t, m, map[string]string{"machines": "farbox", "ssh hosts": "switch"}[name])
		if lit := listColumn(motion(m, x, y)); !strings.Contains(lit, th.OnHover(th.Remote).Render(icon)) {
			t.Errorf("%s =\n%q\nwant the icon of the row under the pointer lit with it", name, lit)
		}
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

// "remove" takes a machine off the list at once, and its table out of
// config.toml; the file's comments stay.
func TestRemoveTakesAMachineOffAtOnce(t *testing.T) {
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

// The footer writes a path under the home from ~, so the remedy at the end of
// an error has its room.
func TestAnErrorInTheFooterFoldsTheHome(t *testing.T) {
	m, root := machinesWorld(t, "machine = [{host = \"one\"}, {host = \"two\"}]\n", "Host three\n", nil)
	home := filepath.Dir(root)
	t.Setenv("HOME", home)
	m = step(resize(m, 140, 20), "alt+r")
	m = step(m, "down")
	m = step(m, "alt+d")
	if f := footer(m); !strings.Contains(f, "~/") || strings.Contains(f, home) || !strings.Contains(f, "change them by hand") {
		t.Errorf("footer = %q, want the path from ~ and the remedy", f)
	}
}

// What Enter does stands apart from the facts over it, for this machine and for
// another one.
func TestTheMachinesPaneSetsEnterApart(t *testing.T) {
	m, _ := machinesWorld(t, twoMachines, "", map[string]versionAnswer{"buildbox": {err: errors.New("buildbox: hostname does not resolve")}})
	m = step(resize(m, 110, 24), "alt+r")
	m = step(m, "home")
	for _, want := range []string{"Enter: back to its projects", "Enter: show it here"} {
		p := strings.Split(pane(m), "\n")
		at := slices.Index(p, want)
		if at < 1 || p[at-1] != "" {
			t.Errorf("pane = %q, want a blank line over %q", p, want)
		}
		m = step(m, "down")
	}
}
