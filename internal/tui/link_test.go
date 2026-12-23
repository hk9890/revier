package tui_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/theme"
	"github.com/hk9890/revier/pkg/revier"
)

// alt+r lists the machines config.toml declares, and not every host the ssh
// configuration names; "link" on one asks it and shows its projects, with the
// link here that already points at each.
func TestAltRListsTheMachinesAndLinkListsTheHostsProjects(t *testing.T) {
	m, remote, _ := linkWorld(t, remoteOnDisk(t, "alpha"), "alpha", "beta")

	m = step(m, "alt+r")
	if r := machineRows(m); len(r) < 2 || !strings.Contains(r[0], "buildbox") || !strings.Contains(r[1], "farbox") || strings.Contains(screen(m), "github.com") {
		t.Fatalf("rows = %q, want the two machines and not github.com", r)
	}
	if h := barLine(m); !strings.Contains(h, "Machines") || !strings.Contains(h, "new alt+n") {
		t.Errorf("header = %q, want the screen named, and its bar", h)
	}

	m = step(m, "alt+k")
	if last := remote.Asked[len(remote.Asked)-1]; len(last) != 0 {
		t.Errorf("asked %v, want the dialog's ask to be for every project", remote.Asked)
	}
	// Two lines a project, as on the surface: the name, with the link mark
	// in the folder column in front of it, and the path.
	linked := theme.Default().Glyphs.Linked
	r := rows(m)
	if len(r) < 4 || !strings.Contains(r[0], linked+" alpha") || strings.Contains(r[1], "linked as") {
		t.Errorf("rows = %q, want alpha marked as linked with the link glyph alone", r)
	}
	if !strings.Contains(r[2], "beta") || strings.Contains(r[2]+r[3], linked) {
		t.Errorf("rows = %q, want beta unlinked", r)
	}
	// The pane names the link, its label apart from the name.
	if p := pane(resize(m, 120, 20)); !regexp.MustCompile(`Link +alpha`).MatchString(p) {
		t.Errorf("pane = %q, want the link named after its label and a space", p)
	}
	if h := barLine(m); !strings.Contains(h, "buildbox") {
		t.Errorf("header = %q, want the host named", h)
	}
}

// Enter on an unlinked project asks for the link's name, with
// rs-<host>-<project> offered; Enter on that writes the link and returns to
// the list, with the new row selected and shown as name@host.
func TestEnterOnAHostsProjectWritesTheLinkUnderTheOfferedName(t *testing.T) {
	m, _, root := linkWorld(t, nil, "beta")

	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m = step(m, "enter")
	if q := query(m); !strings.Contains(q, "rs-buildbox-beta") {
		t.Fatalf("field = %q, want the offered name", q)
	}
	m = step(m, "enter")

	body, err := os.ReadFile(config.ProjectFile(root, "rs-buildbox-beta"))
	if err != nil || !strings.Contains(string(body), `host = "buildbox"`) || !strings.Contains(string(body), `project = "beta"`) {
		t.Fatalf("file = %q, %v; want the link to beta written", body, err)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "rs-buildbox-beta@buildbox") {
		t.Errorf("selected %q, want the new link", row)
	}
	if f := footer(m); strings.Contains(f, "already") {
		t.Errorf("footer = %q, want no refusal", f)
	}
}

// The row a link gets before the first survey answers counts no agent. The
// host lists every agent in its project, nothing here holds the link yet, and
// a row that counts one is a row drawn as closed with an agent Enter cannot
// reach.
func TestANewLinksRowCountsNoAgentUntilAPanelHereShowsOne(t *testing.T) {
	m, remote, _ := linkWorld(t, nil, "beta")
	remote.Views[0].Agents = []revier.AgentView{
		{Panel: "box.4242", State: revier.AgentState{Harness: "claude", Status: revier.StatusBlocked}}}

	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m = step(m, "enter")
	m = step(m, "enter")

	row := selectedRow(t, m)
	if !strings.Contains(row, "rs-buildbox-beta@buildbox") {
		t.Fatalf("selected %q, want the new link", row)
	}
	if strings.Contains(row, theme.Default().Glyphs.NeedsYou) {
		t.Errorf("row = %q, want no agent: no panel here shows the host's", row)
	}
}

// The first character typed replaces the offered name, and a name a project
// here already has is said as it is typed. Enter on it writes nothing, so no
// project here is overwritten.
func TestATakenLinkNameIsSaidWhileTypedAndNotWritten(t *testing.T) {
	m, _, root := linkWorld(t, remoteOnDisk(t, "alpha"), "beta")
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m = step(m, "enter")

	m, _ = press(m, "alph")
	if q := query(m); !strings.Contains(q, "alph") || strings.Contains(q, "rs-") {
		t.Fatalf("field = %q, want the offered name replaced", q)
	}
	if body := strings.Join(rows(m), "\n"); strings.Contains(body, "already exists") {
		t.Errorf("rows = %q, want a free name not warned about", rows(m))
	}
	m, _ = press(m, "a")
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, `"alpha" already exists`) {
		t.Errorf("rows = %q, want the taken name said", rows(m))
	}

	m = step(m, "enter")
	if h := barLine(m); !strings.Contains(h, "Name the link") {
		t.Errorf("header = %q, want the name step still up", h)
	}
	files, _ := filepath.Glob(filepath.Join(root, "projects", "*.toml"))
	if len(files) != 0 {
		t.Errorf("a refused name wrote %v", files)
	}

	m, _ = press(m, "esc")
	if f := footer(m); strings.Contains(f, "already exists") {
		t.Errorf("footer = %q, want the refusal left with the name step", f)
	}
}

// A name with a colon is said as it is typed, as a taken one is, and Enter on
// it writes nothing: an agent address is split at the colon, so the link
// under that name could not be addressed.
func TestALinkNameWithAColonIsSaidWhileTypedAndNotWritten(t *testing.T) {
	m, _, root := linkWorld(t, nil, "beta")
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m = step(m, "enter")

	m, _ = press(m, "a:b")
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, `contains ":"`) {
		t.Errorf("rows = %q, want the colon said", rows(m))
	}

	m = step(m, "enter")
	if h := barLine(m); !strings.Contains(h, "Name the link") {
		t.Errorf("header = %q, want the name step still up", h)
	}
	files, _ := filepath.Glob(filepath.Join(root, "projects", "*.toml"))
	if len(files) != 0 {
		t.Errorf("a refused name wrote %v", files)
	}
}

// Why a name is refused is on screen to its last word, beside the pane too:
// the reason is a sentence, and what the name breaks comes at its end.
func TestALinkNameRefusalIsShownWhole(t *testing.T) {
	m, _, _ := linkWorld(t, nil, "beta")
	m = resize(m, 120, 20)
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m = step(m, "enter")

	m, _ = press(m, "a:b")
	body := strings.Join(rows(m), "\n")
	if !strings.Contains(body, "address") {
		t.Errorf("rows = %q, want the reason to its end", rows(m))
	}
	if strings.Contains(body, "is free") {
		t.Errorf("rows = %q, want no word of a taken name: this one is free", rows(m))
	}
}

// Esc on the name goes back to the host's projects, with the cursor on the
// project it left.
func TestEscOnTheLinkNameGoesBackToTheHostsProjects(t *testing.T) {
	m, _, _ := linkWorld(t, nil, "beta", "gamma")
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m, _ = press(m, "down")
	m = step(m, "enter")
	m, _ = press(m, "esc")
	if h := barLine(m); !strings.Contains(h, "buildbox") || strings.Contains(h, "Name the link") {
		t.Errorf("header = %q, want the host's projects", h)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "gamma") {
		t.Errorf("selected %q, want gamma still under the cursor", row)
	}
}

// What is typed on a host's projects filters them, and Enter links the one
// the filter left under the cursor. Esc clears the query, with the cursor
// back where it was, before it goes back to the hosts.
func TestTypingFiltersTheHostsProjects(t *testing.T) {
	m, _, _ := linkWorld(t, nil, "alpha", "beta", "gamma")
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m, _ = press(m, "down")

	m = typeInto(m, "gam")
	if q := query(m); !strings.Contains(q, "gam") {
		t.Errorf("field = %q, want the query", q)
	}
	if r := ruleLine(m); !strings.Contains(r, "1/3 projects") {
		t.Errorf("rule = %q, want the filtered count", r)
	}
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, "gamma") || strings.Contains(body, "alpha") || strings.Contains(body, "beta") {
		t.Errorf("rows = %q, want gamma alone", rows(m))
	}

	m = step(m, "enter")
	if q := query(m); !strings.Contains(q, "rs-buildbox-gamma") {
		t.Fatalf("field = %q, want gamma offered", q)
	}
	m, _ = press(m, "esc")
	if r := ruleLine(m); !strings.Contains(r, "1/3 projects") {
		t.Errorf("rule = %q, want the query kept under the name step", r)
	}

	m, _ = press(m, "esc")
	if h := barLine(m); !strings.Contains(h, "buildbox") || strings.Contains(h, "Link") {
		t.Errorf("header = %q, want the host's projects still up", h)
	}
	if r := ruleLine(m); !strings.Contains(r, "3 projects") || strings.Contains(r, "/") {
		t.Errorf("rule = %q, want every project again", r)
	}
	if row := selectedRow(t, m); !strings.Contains(row, "beta") {
		t.Errorf("selected %q, want the cursor back on beta", row)
	}

	m, _ = press(m, "esc")
	if r := machineRows(m); len(r) < 1 || !strings.Contains(r[0], "buildbox") {
		t.Errorf("rows = %q, want the hosts again", r)
	}
}

// A link written from a query leaves no query behind: the next time the
// dialog opens, the first Esc on the hosts closes it.
func TestEscClosesTheHostsAfterALinkWrittenFromAQuery(t *testing.T) {
	m, _, _ := linkWorld(t, nil, "alpha", "beta")
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m = typeInto(m, "bet")
	m = step(m, "enter")
	m = step(m, "enter")

	m = step(m, "alt+r")
	if h := barLine(m); !strings.Contains(h, "Machines") {
		t.Fatalf("header = %q, want the machines up", h)
	}
	m, _ = press(m, "esc")
	if h := barLine(m); strings.Contains(h, "Machines") {
		t.Errorf("header = %q, want the dialog closed by the first esc", h)
	}
}

// A query matching none of the host's projects says so.
func TestAQueryMatchingNoneOfTheHostsProjectsSaysSo(t *testing.T) {
	m, _, _ := linkWorld(t, nil, "alpha")
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m = typeInto(m, "zz")
	if body := strings.Join(rows(m), "\n"); !strings.Contains(body, `No project on buildbox matches "zz"`) {
		t.Errorf("rows = %q, want the empty match said", rows(m))
	}
}

// A project whose checkout is missing on the host shows the missing-folder
// glyph, and its row says nothing else about it: the table's right column is
// agent state only.
func TestAHostsMissingCheckoutShowsTheMissingFolder(t *testing.T) {
	m, remote, _ := linkWorld(t, nil)
	remote.Views = []revier.ProjectView{{Project: revier.Project{Name: "delta", Path: "/home/someone/dev/delta"}}}
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	r := rows(m)
	if len(r) < 2 || !strings.Contains(r[0], theme.Default().Glyphs.NoFolder) || strings.Contains(r[1], "not on") {
		t.Errorf("rows = %q, want the missing-folder glyph and no note", r)
	}
}

// A path on the host is written against the host's home, as a path here is
// against this one's.
func TestAHostsPathIsWrittenAgainstItsHome(t *testing.T) {
	m, remote, _ := linkWorld(t, nil)
	remote.Views = []revier.ProjectView{{Project: revier.Project{Name: "delta", Path: "/home/someone/dev/delta"}, PathExists: true}}
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	if r := rows(m); len(r) < 2 || !strings.Contains(r[1], "~/dev/delta") {
		t.Errorf("rows = %q, want the path under ~", r)
	}
}

// A project already linked is refused, not written twice.
func TestEnterOnALinkedProjectIsRefused(t *testing.T) {
	m, _, root := linkWorld(t, remoteOnDisk(t, "alpha"), "alpha")
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m = step(m, "enter")
	if f := footer(m); !strings.Contains(f, "already linked as alpha") {
		t.Errorf("footer = %q, want the existing link named", f)
	}
	if _, err := os.Stat(config.ProjectFile(root, "alpha")); err == nil {
		t.Error("a refused link wrote a file")
	}
}

// Esc walks back a level at a time: the host's projects, the hosts, the
// list.
func TestEscWalksBackThroughTheDialog(t *testing.T) {
	m, _, _ := linkWorld(t, nil, "beta")
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m, _ = press(m, "esc")
	if r := machineRows(m); len(r) < 1 || !strings.Contains(r[0], "buildbox") {
		t.Errorf("rows = %q, want the hosts again", r)
	}
	m, _ = press(m, "esc")
	if h := barLine(m); strings.Contains(h, "Link") {
		t.Errorf("header = %q, want the project list", h)
	}
}

// A host that does not answer is said in the footer, and the hosts stay
// on screen for another choice.
func TestAHostThatDoesNotAnswerIsSaidInTheFooter(t *testing.T) {
	m, remote, _ := linkWorld(t, nil)
	remote.Err = errors.New("buildbox: connection refused")
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	if f := footer(m); !strings.Contains(f, "connection refused") {
		t.Errorf("footer = %q, want the failure", f)
	}
	if r := machineRows(m); len(r) < 1 || !strings.Contains(r[0], "buildbox") {
		t.Errorf("rows = %q, want the hosts still", r)
	}
}

// This machine is no host to link to: a link to it is left out of every
// load, so the screen does not list it, though a config.toml shared with the
// other machines declares it.
func TestAltRLeavesThisMachineOut(t *testing.T) {
	machine, err := os.Hostname()
	if err != nil {
		t.Skip("no hostname:", err)
	}
	m, _, root := linkWorld(t, nil)
	if err := config.AddMachine(root, machine); err != nil {
		t.Fatal(err)
	}
	m = step(m, "alt+r")
	if body := strings.Join(rows(m), "\n"); strings.Count(body, machine) != 1 || !strings.Contains(body, "this machine") || !strings.Contains(body, "buildbox") {
		t.Errorf("rows = %q, want this machine once, as itself", body)
	}
}

// With no machines declared the screen opens, with no error, and says how to
// add one. The footer offers no key that acts on a machine: there is none.
func TestAltRWithNoMachinesSaysHowToAddOne(t *testing.T) {
	m, _, root := linkWorld(t, nil)
	if err := os.WriteFile(config.File(root), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m = step(m, "alt+r")
	if body := oneLine(m); !strings.Contains(body, "No machines on the list.") || !strings.Contains(body, "A machine is another computer you reach over ssh that runs revier.") || !strings.Contains(body, "alt+n adds one") {
		t.Errorf("screen =\n%s\nwant what a machine is and how to add one", screen(m))
	}
	f := footer(m)
	if strings.Contains(f, "no ") {
		t.Errorf("footer = %q, want no error", f)
	}
	if strings.Contains(f, "alt+k") || strings.Contains(f, "alt+d") || !strings.Contains(f, "alt+n") {
		t.Errorf("footer = %q on no machines, want alt+n and no enter or alt+d", f)
	}
	if h := barLine(m); strings.Contains(h, "remove") || !strings.Contains(h, "new alt+n") {
		t.Errorf("header = %q on no machines, want new and no remove", h)
	}
}

// One project on a machine is counted as one, not as projects.
func TestTheRemoteRuleCountsOneProject(t *testing.T) {
	m, _, _ := linkWorld(t, nil, "alpha")
	m = step(m, "alt+r")
	m = step(m, "alt+k")
	if rule := ruleLine(m); !strings.Contains(rule, "1 project ") {
		t.Errorf("rule = %q, want 1 project", rule)
	}
}

// Esc while a host is being asked abandons the ask: the answer that lands
// afterwards must not pull the surface back into the dialog, nor leave the
// project list under an "asking" footer.
func TestEscDuringAnAskAbandonsIt(t *testing.T) {
	m, _, _ := linkWorld(t, nil, "beta")
	m = step(m, "alt+r")
	m, cmd := press(m, "alt+k")
	if cmd == nil {
		t.Fatal("Enter on a host started no ask")
	}
	m, _ = press(m, "esc")
	if f := footer(m); strings.Contains(f, "asking") {
		t.Errorf("footer = %q, want the project list's own legend", f)
	}
	m = run(m, cmd)
	if h := barLine(m); strings.Contains(h, "buildbox") {
		t.Errorf("header = %q, want the project list, not the answered host", h)
	}
}

// A survey started before a link was written answers from the list it began
// with. The new row stays, and the cursor with it, rather than going off the
// screen until the next refresh.
func TestALinkSurvivesASurveyThatPredatesIt(t *testing.T) {
	m, _, _ := linkWorld(t, nil, "beta")
	stale := m.Survey()

	m = step(m, "alt+r")
	m = step(m, "alt+k")
	m = step(m, "enter")
	m = step(m, "enter")

	m = run(m, stale)
	if row := selectedRow(t, m); !strings.Contains(row, "beta") {
		t.Errorf("selected %q, want the new link still on the cursor", row)
	}
}

// The dialog stands over the surface and owns the keys: a letter does not
// filter the list behind it, and Tab does not move a cursor that is not on
// the surface.
func TestTheDialogOwnsTheKeys(t *testing.T) {
	m, _, _ := linkWorld(t, remoteOnDisk(t, "alpha"), "alpha")
	m = step(m, "alt+r")

	m, _ = press(m, "a")
	m, _ = press(m, "tab")
	if r := machineRows(m); len(r) < 2 || !strings.Contains(r[0], "buildbox") || !strings.Contains(r[1], "farbox") {
		t.Errorf("rows = %q, want the hosts untouched", r)
	}
	if f := footer(m); !strings.Contains(f, "show it") {
		t.Errorf("footer = %q, want the dialog's own legend", f)
	}
}

// The ask of a host runs on under the logs screen, and the footer says so
// there too.
func TestTheFooterSaysAnAskIsOutUnderTheLogsScreen(t *testing.T) {
	m, _, _ := linkWorld(t, nil, "beta")
	m = step(m, "alt+r")
	m, _ = press(m, "alt+k")
	m, _ = press(m, "alt+l")
	if top := barLine(m); !strings.Contains(top, "Logs") {
		t.Fatalf("top line = %q, want the logs screen", top)
	}
	if f := footer(m); !strings.Contains(f, "asking buildbox for its projects") {
		t.Errorf("footer = %q, want the ask still said", f)
	}
}
