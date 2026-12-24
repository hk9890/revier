package tui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// The rendered cells of the new-project and machines screens: what stays
// readable when the text is wider than its room, and what the footer offers.

// newScreen is the surface over n projects in files, width columns wide,
// with a scratch configuration root, on the new-project screen.
func newScreen(t *testing.T, n, width int) tui.Model {
	t.Helper()
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	testenv.NoTools(t)
	_, _, c, projects := world(t, n)
	inFiles(projects)
	m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), width, 20)
	m, _ = press(m, "alt+n")
	return m
}

// A path wider than the field scrolls to the cursor: the end typed last is
// in view, and the line is no wider than the screen.
func TestATypedPathWiderThanTheFieldShowsItsEnd(t *testing.T) {
	m := newScreen(t, 1, 60)
	typed := "/tmp/" + strings.Repeat("folder-", 10) + "end"
	m = typeInto(m, typed)
	q := query(m)
	if !strings.Contains(q, "folder-end") || strings.Contains(q, "/tmp/") {
		t.Errorf("field = %q, want its end in view and its start scrolled off", q)
	}
	if w := lipgloss.Width(q); w > 60 {
		t.Errorf("field is %d columns, want no more than the screen's 60", w)
	}
}

// Folders under the field keep their last parts whole and mark the cut in
// the middle, so two that start alike stay apart.
func TestPathRowsKeepTheirEndWhole(t *testing.T) {
	m := newScreen(t, 1, 60)
	base := filepath.Join(t.TempDir(), "a-rather-long-folder-name", "and-another-long-one")
	for _, d := range []string{"alpha", "alphabet"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m = typeInto(m, base+"/al")
	var ends []string
	for _, r := range rows(m) {
		r = strings.TrimSpace(r)
		if strings.Contains(r, "…") && (strings.HasSuffix(r, "/alpha") || strings.HasSuffix(r, "/alphabet")) {
			ends = append(ends, r)
		}
	}
	if len(ends) != 2 {
		t.Errorf("rows = %q, want both folders elided in the middle and whole at the end", rows(m))
	}
}

// A name, a clone URL or a path the screen refuses says why in its own
// words, and the footer offers no Enter that would do nothing.
func TestARefusedFieldSaysWhyAndOffersNoEnter(t *testing.T) {
	for typed, want := range map[string]string{
		"project-00":         `project "project-00" already exists`,
		"file://":            "the clone URL names no repository",
		"sub/dir":            "a path starts with / or ~",
		"/p/project-00/":     `already project "project-00"`,
		"https://example/x/": "",
	} {
		m := newScreen(t, 1, 120)
		m = typeInto(m, typed)
		if want == "" {
			if f := footer(m); !strings.Contains(f, "enter") {
				t.Errorf("%q: footer = %q, want enter offered where it acts", typed, f)
			}
			continue
		}
		if !strings.Contains(oneLine(m), want) {
			t.Errorf("%q: screen =\n%s\nwant %q", typed, screen(m), want)
		}
		if f := footer(m); strings.Contains(f, "enter") {
			t.Errorf("%q: footer = %q, want no enter while it is refused", typed, f)
		}
	}
}

// A project the screen writes takes the place the next start gives it,
// among the files by name, not the end of the list.
func TestANewProjectTakesItsPlaceAmongTheFiles(t *testing.T) {
	m := newScreen(t, 3, 120)
	dir := filepath.Join(t.TempDir(), "project-005")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	m = typeInto(m, dir)
	m, _ = press(m, "enter")
	var order []string
	// The footer names the project under the cursor: it is no row.
	listed := rows(m)
	for _, r := range listed[:len(listed)-1] {
		left, _, _ := strings.Cut(r, "│")
		for _, field := range strings.Fields(left) {
			if strings.HasPrefix(field, "project-") {
				order = append(order, field)
			}
		}
	}
	// project-02 waits for the user, so it leads; the rest are in file order.
	want := []string{"project-02", "project-00", "project-005", "project-01"}
	if strings.Join(order, " ") != strings.Join(want, " ") {
		t.Errorf("rows in order %q, want %q:\n%s", order, want, screen(m))
	}
}

const longHost = "a-very-long-host-name-for-the-build-farm.internal.example.com"

// A host name longer than its column is cut with an ellipsis, so every
// machine's state still shows whole; the pane's header marks its cut too.
func TestALongHostNameLeavesEveryStateWhole(t *testing.T) {
	text := "[[machine]]\nhost = \"buildbox\"\n\n[[machine]]\nhost = \"" + longHost + "\"\n"
	m, _ := machinesWorld(t, text, "", nil)
	m = step(m, "alt+r")
	for _, width := range []int{40, 80, 120} {
		m = resize(m, width, 20)
		r := machineRows(m)
		if len(r) < 2 || !strings.Contains(r[0], "revier 0.21.0") || !strings.Contains(r[1], "revier 0.21.0") || !strings.Contains(r[1], "…") {
			t.Errorf("at %d columns rows = %q, want each state whole and the long name cut with …", width, r)
		}
	}
	m = step(m, "down")
	if head := strings.SplitN(pane(m), "\n", 2)[0]; !strings.HasSuffix(strings.TrimSpace(head), "…") {
		t.Errorf("pane header = %q, want the cut marked", head)
	}
}

// A state as wide as the row leaves the name half the room: a row with no
// name says nothing, and the state's cut is marked.
func TestAWideStateLeavesTheNameHalfTheRow(t *testing.T) {
	dev := hosttest.NewRemote(longHost)
	dev.Revier = "v0.34.0-11-g6ddf300e-dirty"
	m, _ := machinesWorld(t, "[[machine]]\nhost = \""+longHost+"\"\n", "", map[string]*hosttest.FakeRemote{longHost: dev})
	m = resize(m, 40, 10)
	m = step(m, "alt+r")
	if r := machineRows(m); len(r) < 1 || !strings.Contains(r[0], "a-very-long") || !strings.Contains(r[0], "revier v0.3") || !strings.HasSuffix(strings.TrimSpace(r[0]), "…") {
		t.Errorf("rows = %q, want the name kept and the state cut with …", r)
	}
	m = resize(m, 120, 20)
	if r := machineRows(m); len(r) < 1 || !strings.Contains(r[0], "│") || !strings.HasSuffix(strings.Split(r[0], "│")[0], " ") {
		t.Errorf("rows = %q, want a blank cell before the pane's border", r)
	}
}

// A long ssh host on the add step is cut with an ellipsis, and leaves a blank
// cell before the pane's border.
func TestALongSshHostIsCutBeforeTheBorder(t *testing.T) {
	m, _ := machinesWorld(t, "", "Host "+longHost+"\n", nil)
	m = resize(m, 120, 20)
	m = step(m, "alt+r")
	m = step(m, "alt+n")
	for _, r := range rows(m) {
		left, _, ok := strings.Cut(r, "│")
		if !ok || !strings.Contains(left, "a-very-long") {
			continue
		}
		if !strings.Contains(left, "…") || !strings.HasSuffix(left, " ") {
			t.Errorf("row = %q, want the name cut with … and a blank before the border", left)
		}
		return
	}
	t.Errorf("rows = %q, want the long host listed", rows(m))
}

// The remove question stands in the footer and leaves the line over the
// rule empty, and a narrow footer keeps the y that takes the machine off.
func TestTheRemoveQuestionAsksInTheFooter(t *testing.T) {
	m, _, _ := linkWorld(t, remoteOnDisk(t, "alpha"), "alpha")
	m = resize(m, 120, 20)
	m = step(m, "alt+r")
	m = step(m, "alt+d")
	if s := strings.Join(lines(m)[:chromeLines], "\n"); strings.Contains(s, "off the list") {
		t.Errorf("chrome =\n%s\nwant the question in the footer alone", s)
	}
	m = resize(m, 40, 10)
	if f := footer(m); !strings.Contains(f, "y take it off") {
		t.Errorf("footer = %q, want the y kept on a narrow line", f)
	}
}

// With no host in the ssh configuration "new" says so in the list's place,
// whole, and the footer keeps its keys.
func TestNewWithNoSshHostSaysWhyInTheList(t *testing.T) {
	m, _ := machinesWorld(t, "", "", nil)
	m = step(m, "alt+r")
	m = step(m, "alt+n")
	if s := oneLine(m); !strings.Contains(s, "add a Host entry there first") || strings.Contains(s, "adds one from") {
		t.Errorf("screen =\n%s\nwant why new offers nothing, whole", screen(m))
	}
	if f := footer(m); !strings.Contains(f, "alt+n new") || strings.Contains(f, "no hosts") {
		t.Errorf("footer = %q, want the keys kept", f)
	}
}

// The machines screen's footer offers Enter only where it acts: not on a
// project already linked, not on a query that left none, not on a name that
// is taken.
func TestTheRemoteFooterOffersNoRefusedEnter(t *testing.T) {
	m, _, _ := linkWorld(t, remoteOnDisk(t, "alpha"), "alpha", "beta")
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	if f := footer(m); strings.Contains(f, "name the link") {
		t.Errorf("footer = %q on a linked project, want no enter", f)
	}
	m = step(m, "down")
	if f := footer(m); !strings.Contains(f, "name the link") {
		t.Errorf("footer = %q on a free project, want enter", f)
	}
	m = typeInto(m, "zzz")
	if f := footer(m); strings.Contains(f, "name the link") {
		t.Errorf("footer = %q with no project left, want no enter", f)
	}
	m = step(m, "esc")
	m = step(m, "down")
	m = step(m, "enter")
	m = typeInto(m, "alpha")
	if f := footer(m); strings.Contains(f, "enter") {
		t.Errorf("footer = %q on a taken name, want no enter", f)
	}
}

// A host's project in the pane is written against the host's home, as its
// row is.
func TestTheHostsProjectPaneWritesItsHomeAsTilde(t *testing.T) {
	m, remote, _ := linkWorld(t, nil)
	remote.Views = []revier.ProjectView{{Project: revier.Project{Name: "delta", Path: "/home/someone/dev/delta"}, PathExists: true}}
	m = resize(m, 120, 20)
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	if p := pane(m); !strings.Contains(p, "~/dev/delta") || strings.Contains(p, "/home/someone") {
		t.Errorf("pane = %q, want the path under ~", p)
	}
}

// brokenAtAHyphen is the first line of the list's column that ends in a
// hyphen: a path broken there reads as two names.
func brokenAtAHyphen(m tui.Model) string {
	for _, r := range rows(m) {
		left, _, _ := strings.Cut(r, "│")
		if strings.HasSuffix(strings.TrimSpace(left), "-") {
			return left
		}
	}
	return ""
}

// A path the new-project screen says, in a refusal or as the file Enter
// writes, breaks after a slash at every width, never at a hyphen in a
// directory's name.
func TestTheNewScreensPathsBreakAfterASlash(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	testenv.NoTools(t)
	_, _, c, projects := world(t, 1)
	projects[0].File = "/cfg/a-folder-with-hyphens/another-hyphenated-folder/project-00.toml"
	for width := 40; width <= 120; width++ {
		for _, typed := range []string{"project-00", "a-project-with-a-name"} {
			m := resize(refreshed(t, c, projects, stateWith(t, nil), nil), width, 20)
			m, _ = press(m, "alt+n")
			m = typeInto(m, typed)
			if line := brokenAtAHyphen(m); line != "" {
				t.Fatalf("at %d columns, %q: line %q breaks at a hyphen:\n%s", width, typed, line, screen(m))
			}
		}
	}
}

// The file a link's name writes breaks after a slash on a narrow screen,
// and the title that names the link marks its cut.
func TestTheLinkNameStepKeepsItsPathAndMarksItsTitle(t *testing.T) {
	m, _, _ := linkWorld(t, nil, "a-project-with-a-rather-long-name")
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m = step(m, "enter")
	// A file name wider than the line is cut where the line ends, wherever
	// that is: the name typed fits it.
	m = typeInto(clearField(m), "my-link-name")
	for width := 40; width <= 80; width++ {
		m = resize(m, width, 20)
		if line := brokenAtAHyphen(m); line != "" {
			t.Fatalf("at %d columns line %q breaks at a hyphen:\n%s", width, line, screen(m))
		}
	}
	m = resize(m, 40, 20)
	if bar := strings.TrimSpace(barLine(m)); !strings.HasPrefix(bar, "Name the link") || !strings.HasSuffix(bar, "…") {
		t.Errorf("title = %q, want it cut with …", bar)
	}
}

// A field typed wider than a narrower screen scrolls under its cursor at the
// resize, as the forms' fields do, and not at the next key.
func TestAResizeKeepsTheCursorOfAFieldInView(t *testing.T) {
	long := strings.Repeat("folder-", 10) + "end"
	m := newScreen(t, 1, 120)
	m = typeInto(m, "/tmp/"+long)
	m = resize(m, 40, 20)
	if q := query(m); !strings.Contains(q, "-end") || lipgloss.Width(q) > 40 {
		t.Errorf("path field = %q after the resize, want its end in view", q)
	}

	m, _, _ = linkWorld(t, nil, "alpha")
	m = resize(m, 120, 20)
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m = step(m, "enter")
	m = typeInto(m, long)
	m = resize(m, 40, 20)
	if q := query(m); !strings.Contains(q, "-end") || lipgloss.Width(q) > 40 {
		t.Errorf("link name field = %q after the resize, want its end in view", q)
	}
}

// The query of the list under the new-project screen fits the list's column
// again once the screen closes, by Esc or by a project added: a resize while
// the screen is up gives the fields the whole width.
func TestTheQueryFitsItsColumnAfterTheNewProjectScreen(t *testing.T) {
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	testenv.NoTools(t)
	long := strings.Repeat("folder-", 8) + "end"
	typed := func() tui.Model {
		_, _, c, projects := world(t, 1)
		return typeInto(resize(refreshed(t, c, projects, stateWith(t, nil), nil), 200, 30), long)
	}
	want := query(resize(typed(), 120, 30))
	if !strings.Contains(want, "-end") || !strings.Contains(want, "filter") {
		t.Fatalf("query = %q with no screen over it, want its end and the filter button", want)
	}
	for name, closes := range map[string]func(tui.Model) tui.Model{
		"esc":             func(m tui.Model) tui.Model { return step(m, "esc") },
		"a project added": func(m tui.Model) tui.Model { return step(typeInto(m, t.TempDir()), "enter") },
	} {
		m := closes(resize(step(typed(), "alt+n"), 120, 30))
		if q := query(m); q != want {
			t.Errorf("query = %q after %s, want %q", q, name, want)
		}
	}
}

// The question whether to create a folder runs past a short terminal's body:
// ↓ and the wheel scroll it to the project file Enter writes, ↑ back to its
// top, and the footer keeps esc.
func TestTheCreateQuestionScrollsToItsLastLine(t *testing.T) {
	const name = "brand-new-folder-with-a-long-name"
	file := name + ".toml"
	for _, width := range []int{40, 60, 80, 120} {
		m := newScreen(t, 1, width)
		m = typeInto(m, filepath.Join(t.TempDir(), "a-folder-to-make-the-path-long", name))
		m = step(resize(m, width, 10), "enter")
		if s := screen(m); !strings.Contains(s, "This folder is not there") {
			t.Fatalf("at %d, no question about the folder:\n%s", width, s)
		}
		if f := footer(m); !strings.Contains(f, "esc back") {
			t.Errorf("at %d, footer = %q, want esc kept", width, f)
		}
		for range 10 {
			m = step(m, "down")
		}
		if s := screen(m); !strings.Contains(s, file) {
			t.Errorf("at %d, ↓ did not bring the project file into view:\n%s", width, s)
		}
		for range 10 {
			m = step(m, "up")
		}
		if s := screen(m); !strings.Contains(s, "This folder is not there") {
			t.Errorf("at %d, ↑ did not bring the question back:\n%s", width, s)
		}
		for range 10 {
			m = wheel(m, 2, tea.MouseWheelDown)
		}
		if s := screen(m); !strings.Contains(s, file) {
			t.Errorf("at %d, the wheel did not bring the project file into view:\n%s", width, s)
		}
		fits(t, m, width)
	}
}

// With no machine on the list, what a machine is and how to add one run past
// a short terminal's body: its last line says more is below while there is,
// ↓ and the wheel bring the end into view, and ↑ the top.
func TestTheEmptyMachineListScrollsAndMarksWhatIsBelow(t *testing.T) {
	const first, last = "No machines on the list.", "alt+n adds one from the ssh configuration."
	for _, width := range []int{40, 60, 80} {
		m, _ := machinesWorld(t, "", "", nil)
		m = step(resize(m, width, 10), "alt+r")
		marked := func(when string) {
			t.Helper()
			if s := oneLine(m); !strings.Contains(s, last) && !strings.Contains(s, " more") {
				t.Errorf("at %d %s, the text is cut with no mark:\n%s", width, when, screen(m))
			}
			fits(t, m, width)
		}
		marked("on opening")
		for range 10 {
			m = step(m, "down")
			marked("after ↓")
		}
		if s := oneLine(m); !strings.Contains(s, last) || strings.Contains(s, " more") {
			t.Errorf("at %d, ↓ did not bring the end into view with the mark gone:\n%s", width, screen(m))
		}
		for range 10 {
			m = step(m, "up")
		}
		if s := oneLine(m); !strings.Contains(s, first) {
			t.Errorf("at %d, ↑ did not bring the top back:\n%s", width, screen(m))
		}
		for range 10 {
			m = wheel(m, 2, tea.MouseWheelDown)
		}
		if s := oneLine(m); !strings.Contains(s, last) {
			t.Errorf("at %d, the wheel did not bring the end into view:\n%s", width, screen(m))
		}
	}
}
