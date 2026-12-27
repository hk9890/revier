package tui_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/hk9890/revier/internal/checkout"
	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/testenv"
	"github.com/hk9890/revier/internal/tui"
	"github.com/hk9890/revier/pkg/revier"
)

// alt+t is offered where it does something. A project with no target row has
// no Targets section to reach, and a key in the footer that answers nothing
// is a key the user tries twice.
func TestTheFooterOffersTheTargetsKeyOnlyWhereThereAreTargets(t *testing.T) {
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 24)
	if !strings.Contains(footer(m), "alt+t") {
		t.Errorf("footer = %q, want alt+t for a project with targets", footer(m))
	}

	m = typeInto(m, "zzz")
	if strings.Contains(footer(m), "alt+t") {
		t.Errorf("footer = %q with no project selected, want no alt+t", footer(m))
	}
}

// A filter that matches no project leaves no row under the cursor, and the
// footer offers no key that acts on one: each would answer nothing. A filter
// that matches the project offers them again.
func TestTheFooterOffersTheRowKeysOnlyWhereThereIsARow(t *testing.T) {
	_, _, c, projects := world(t, 1)
	inFiles(projects)
	m := resize(refreshed(t, c, projects, emptyState(t)), 400, 24)

	none := typeInto(m, "zzz")
	got := footer(none)
	if !strings.Contains(got, "esc") {
		t.Errorf("footer = %q with no project selected, want esc", got)
	}
	for _, k := range []string{"open", "tab", "close", "alt+e", "alt+del"} {
		if strings.Contains(got, k) {
			t.Errorf("footer = %q with no project selected, want no %q", got, k)
		}
	}

	got = footer(typeInto(m, "00"))
	for _, k := range []string{"enter open", "del close", "alt+e edit", "alt+del delete"} {
		if !strings.Contains(got, k) {
			t.Errorf("footer = %q on a project, want %q", got, k)
		}
	}
}

// The footer's Esc says what Esc does now: with nothing typed it quits the
// surface, and with a query it clears it.
func TestTheFootersEscSaysQuitUntilAQueryIsTyped(t *testing.T) {
	_, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 400, 24)
	if got := footer(m); !strings.Contains(got, "esc quit") {
		t.Errorf("footer = %q with no query, want esc quit", got)
	}
	m = typeInto(m, "01")
	if got := footer(m); !strings.Contains(got, "esc clear") || strings.Contains(got, "esc quit") {
		t.Errorf("footer = %q with a query, want esc clear", got)
	}
}

// The surface of a visit from another machine gives the terminal back to the
// surface there, so its footers and its help say back, and to which machine,
// where another one's say quit, on both lists and on the screens over them. In the popup Esc hides, and
// `revier --on` from a shell quits.
func TestTheFooterOfAVisitSaysThatItGoesBack(t *testing.T) {
	_, _, c, projects := world(t, 2)
	there := func(m tui.Model) tui.Model { return resize(m.WithDesktop("box", func() {}), 400, 60) }
	for _, tc := range []struct {
		name      string
		m         tui.Model
		esc, quit string
		help      string
	}{
		{"visit", there(survey(refreshed(t, c, projects, emptyState(t)).WithReturn("laptop"))), "esc back", "ctrl+c back to laptop", "ctrl+c back to laptop"},
		{"visit in the popup", there(survey(popupOf(c, projects, emptyState(t)).WithReturn("laptop"))), "esc hide", "ctrl+c back to laptop", "ctrl+c back to laptop"},
		{"from a shell", there(refreshed(t, c, projects, emptyState(t))), "esc quit", "ctrl+c quit", "ctrl+c quit"},
	} {
		m := tc.m
		for _, list := range []string{"projects", "agents"} {
			if list == "agents" {
				m = switched(m)
			}
			if f := footer(m); !strings.Contains(f, tc.esc) || !strings.HasSuffix(f, tc.quit) {
				t.Errorf("%s: footer of the %s = %q, want %q and %q", tc.name, list, f, tc.esc, tc.quit)
			}
			if _, cmd := send(m, ctrlC); !quits(cmd) {
				t.Errorf("%s: ctrl+c on the %s did not end the surface", tc.name, list)
			}
		}
		if f := footer(step(tc.m, "alt+s")); !strings.HasSuffix(f, tc.quit) {
			t.Errorf("%s: footer of the sessions = %q, want %q", tc.name, f, tc.quit)
		}
		s := oneLine(step(resize(tc.m, 400, 300), "alt+h"))
		if !strings.Contains(s, tc.help) || !strings.Contains(s, "alt+c") {
			t.Errorf("%s: help =\n%s\nwant all of it, with %q", tc.name, s, tc.help)
		}
		if tc.name != "from a shell" && strings.Contains(s, "quit") {
			t.Errorf("%s: help =\n%s\nwant no key that quits", tc.name, s)
		}
	}
}

// A narrow footer of a visit keeps Esc: the name of the machine is cut for it, and
// goes where no part of it has room.
func TestTheNarrowFooterOfAVisitKeepsEsc(t *testing.T) {
	for _, tc := range []struct {
		name             string
		width            int
		projects, agents string // the end of the footer of each list
	}{
		{"laptop", 80, "ctrl+c back to laptop", "ctrl+c back to laptop"},
		{"laptop", 60, "ctrl+c back to lap…", "ctrl+c back to laptop"},
		{"laptop-of-the-platform-team-001", 60, "ctrl+c back to lap…", "ctrl+c back to laptop-of-…"},
		{"laptop", 55, "ctrl+c back", "ctrl+c back to laptop"},
	} {
		_, _, c, projects := world(t, 2)
		m := resize(refreshed(t, c, projects, emptyState(t)).WithDesktop("box", func() {}).WithReturn(tc.name), tc.width, 20)
		for _, want := range []string{tc.projects, tc.agents} {
			if f := footer(m); !strings.HasSuffix(f, want) || !strings.Contains(f, "esc back") {
				t.Errorf("%s at %d columns: footer = %q, want esc back and %q", tc.name, tc.width, f, want)
			}
			fits(t, m, tc.width)
			m = switched(m)
		}
	}
	_, _, c, projects := world(t, 1)
	m := refreshed(t, c, projects, emptyState(t)).WithDesktop("box", func() {}).WithReturn("laptop-of-the-platform-team-001")
	if s := oneLine(step(resize(m, 120, 60), "alt+h")); !strings.Contains(s, "ctrl+c back to laptop-of-the-platform-team-001") {
		t.Errorf("help =\n%s\nwant the machine named whole", s)
	}
}

// A project with no agents has no Agents section, so Tab has nowhere to step
// and the footer does not offer it.
func TestTheFooterOffersNoTabOnAProjectWithNoAgents(t *testing.T) {
	_, _, c, projects := world(t, 2)
	checkedOut(t, projects)
	m := resize(refreshed(t, c, projects, emptyState(t)), 400, 24)
	if got := footer(m); !strings.Contains(got, "tab section") {
		t.Errorf("footer = %q on a project with an agent, want tab", got)
	}
	m = typeInto(m, "00")
	if got := footer(m); strings.Contains(got, "tab") || !strings.Contains(got, "enter open") {
		t.Errorf("footer = %q on a project with no agents, want enter and no tab", got)
	}
}

// Tab in the Targets section goes back to the projects, and the footer says
// so: the targets are not a stop on the walk Tab makes.
func TestTheTargetsFooterSaysTabGoesBackToTheProjects(t *testing.T) {
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 24)
	m, _ = press(m, "alt+t")
	if got := footer(m); !strings.Contains(got, "back to projects") {
		t.Errorf("footer = %q in the targets, want tab said to go back to the projects", got)
	}
}

// Enter on a project whose directory is missing clones it, and the footer says
// so, on a terminal with no pane too: the clone goes to the network and writes
// a directory.
func TestTheFooterSaysThatEnterClones(t *testing.T) {
	testenv.NoTools(t)
	rt := hosttest.NewRuntime("rt")
	projects, _ := onDisk(t, []string{"alsogone", "cloneable", "present", "stuck"}, map[string]string{"alsogone": "/nowhere/c", "cloneable": "/nowhere/a", "stuck": "/nowhere/b"},
		map[string]string{"alsogone": "/srv/git/c.git", "cloneable": "/srv/git/a.git", "present": "/srv/git/b.git"})
	for _, width := range []int{100, 140} {
		m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t)), width, 30)
		for name, want := range map[string]string{"cloneable": "enter clone and open ", "present": "enter open ", "stuck": "esc clear "} {
			if got := strings.TrimSpace(footer(typeInto(m, name))); !strings.HasPrefix(got, want) {
				t.Errorf("at %d columns footer = %q on %s, want it to start with %q", width, got, name, want)
			}
		}
		running, _ := press(typeInto(m, "cloneable"), "enter")
		running = typeInto(running, "alsogone")
		if got := footer(running); strings.Contains(got, "enter") {
			t.Errorf("at %d columns footer = %q on a second project to clone, want no Enter while a clone runs", width, got)
		}
		if body := pane(running); width == 140 && !strings.Contains(body, "Enter clones it once the clone of cloneable is") {
			t.Errorf("pane = %q, want the running clone said to come first", body)
		}
		m, _ = m.Cloned(projects[1], &checkout.CloneError{Project: "cloneable", URL: "/srv/git/a.git", Reason: "no route to host"})
		m = typeInto(m, "cloneable")
		if got := strings.TrimSpace(footer(m)); !strings.HasPrefix(got, "enter clone again ") {
			t.Errorf("at %d columns footer = %q after a clone that failed, want the clone offered again", width, got)
		}
	}
}

// A clone can take minutes, and the keys work meanwhile: its note stands in
// front of them, on every row and on the agent list.
func TestARunningCloneLeavesTheKeysInTheFooter(t *testing.T) {
	testenv.NoTools(t)
	rt := hosttest.NewRuntime("rt")
	projects, _ := onDisk(t, []string{"cloneable", "present"}, map[string]string{"cloneable": "/nowhere/a"},
		map[string]string{"cloneable": "/srv/git/a.git"})
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t)), 160, 30)
	m, _ = press(m, "enter")
	if got := footer(m); !strings.Contains(got, "cloning cloneable… · del cancel clone · ") || strings.Contains(got, "enter") || strings.Contains(got, "alt+del") {
		t.Errorf("footer = %q on the row of the clone, want del first and no key that the clone refuses", got)
	}
	m, _ = press(m, "down")
	if got := footer(m); !strings.Contains(got, "cloning cloneable… · enter open · ") {
		t.Errorf("footer = %q on another project, want the clone and that row's keys", got)
	}
	for _, width := range []int{80, 60, 40} {
		narrow := resize(m, width, 24)
		if got := footer(narrow); !strings.Contains(got, "cloning cloneable… · ") || strings.Contains(got, "· … ·") || !strings.HasSuffix(got, "ctrl+c quit") || lipgloss.Width(got) > width {
			t.Errorf("at %d columns footer = %q, want the clone and quit on one line", width, got)
		}
	}
	if got := footer(switched(m)); !strings.Contains(got, "cloning cloneable… · esc ") {
		t.Errorf("footer = %q on the agent list, want the clone and that list's keys", got)
	}
}

// A long name gives way to the keys that must stay: del on the row of the
// clone, and quit.
func TestTheNoteOfACloneLeavesRoomForDelAndQuit(t *testing.T) {
	testenv.NoTools(t)
	rt := hosttest.NewRuntime("rt")
	projects, _ := onDisk(t, []string{longName}, map[string]string{longName: "/nowhere/a"}, map[string]string{longName: "/srv/git/a.git"})
	m := resize(refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t)), 60, 20)
	m, _ = press(m, "enter")
	if got := footer(m); !strings.Contains(got, "cloning a-proj") || !strings.Contains(got, "… · del cancel clone") || !strings.HasSuffix(got, "ctrl+c quit") || lipgloss.Width(got) > 60 {
		t.Errorf("footer = %q, want the name cut for del and quit", got)
	}
	if got := strings.TrimSpace(footer(resize(m, 40, 12))); got != "del cancel clone … · ctrl+c quit" {
		t.Errorf("footer = %q at 40 columns, want del and quit with no note", got)
	}
	if got := strings.TrimSpace(footer(resize(m, 30, 12))); got != "cloning a-proj… · ctrl+c quit" {
		t.Errorf("footer = %q at 30 columns, want the note and quit", got)
	}
	for width := 1; width <= 60; width++ {
		if got := footer(resize(m, width, 12)); lipgloss.Width(got) > width || width >= 16 && !strings.HasSuffix(got, "ctrl+c quit") {
			t.Errorf("at %d columns footer = %q, want quit whole within the terminal", width, got)
		}
	}
}

// The Targets of a project with nothing open offer no key that would only say
// so, as the project list does not.
func TestTheTargetsOfAStoppedProjectOfferNoClose(t *testing.T) {
	_, _, c, projects := world(t, 2)
	inFiles(projects)
	m := resize(refreshed(t, c, projects, emptyState(t)), 200, 30)
	stopped, _ := press(typeInto(m, "project-00"), "alt+t")
	got := footer(stopped)
	for _, k := range []string{"del close", "pause project", "shut down project"} {
		if strings.Contains(got, k) {
			t.Errorf("footer = %q in the targets of a stopped project, want no %q", got, k)
		}
	}
	if !strings.Contains(got, "alt+e edit") {
		t.Errorf("footer = %q in the targets of a stopped project, want alt+e", got)
	}
	open, _ := press(typeInto(m, "project-01"), "alt+t")
	if got := footer(open); !strings.Contains(got, "del close") {
		t.Errorf("footer = %q in the targets of an open project, want del", got)
	}
}

// del on a target acts on that target alone, so in the Targets of an open
// project the footer offers it only on a target that del closes. The pause and
// the shutdown act on the project, and stay.
func TestTheTargetsOfAnOpenProjectOfferCloseOnlyWhereItCloses(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	raw := projects[0].Project
	for _, name := range []revier.TargetName{"stopped", "invalid"} {
		raw.Targets = append(raw.Targets, revier.Target{Name: name, Window: &revier.Realization{
			Launch: []string{"x"}, Match: revier.Match{Class: "^" + string(name) + "$"}}})
	}
	projects[0] = core.PrepareProject(raw)
	projects[0].Refuse(3, errors.New("a rule of the file is broken"))
	home, editor := rt.Add("session:project-00", "kitty"), wm.Add("editor", "code-project-00")
	m := resize(refreshed(t, c, projects, emptyState(t)), 200, 30)
	m, _ = press(typeInto(m, "project-00"), "alt+t")

	for i, tc := range []struct {
		target string
		closes bool
	}{{"home", true}, {"editor", true}, {"stopped", false}, {"invalid", false}} {
		on := downs(m, i)
		if row := paneCursor(on); !strings.Contains(row, tc.target) {
			t.Fatalf("pane cursor on %q, want %s", row, tc.target)
		}
		got := footer(on)
		if strings.Contains(got, "del close") != tc.closes {
			t.Errorf("footer = %q on %s, want del offered = %v", got, tc.target, tc.closes)
		}
		if !strings.Contains(got, "pause project") || !strings.Contains(got, "shut down project") {
			t.Errorf("footer = %q on %s, want the keys of the project", got, tc.target)
		}
		on, cmd := press(on, "delete")
		on, cmd = deliver(on, cmd)
		if !tc.closes {
			if got := footer(on); !strings.Contains(got, tc.target+": nothing of it is open here") {
				t.Errorf("footer = %q after del on %s, want nothing closed", got, tc.target)
			}
			continue
		}
		_, _ = deliver(on, cmd)
	}
	if !slices.Equal(rt.Closed, []revier.TargetRef{home}) || !slices.Equal(wm.Closed, []revier.TargetRef{editor}) {
		t.Errorf("closed %v and windows %v, want the home and the editor", rt.Closed, wm.Closed)
	}
}

// A project in no file has none to edit or to delete.
func TestTheBuiltInProjectOffersNoFileKeys(t *testing.T) {
	_, _, c, projects := world(t, 1)
	builtin := config.Builtin(t.TempDir(), []string{"/bin/revier", "assist", "--exec"}, "")
	m := resize(refreshed(t, c, projects, emptyState(t)).WithAssistant(builtin), 200, 30)
	m = typeInto(m, "revier-config")
	if got := footer(m); strings.Contains(got, " edit") || strings.Contains(got, " delete") {
		t.Errorf("footer = %q on the built-in, want no edit and no delete", got)
	}
	m, _ = press(m, "alt+e")
	if got := footer(m); !strings.Contains(got, "revier-config-assistant is built in and in no file") {
		t.Errorf("footer = %q after alt+e on the built-in, want why nothing opened", got)
	}
	m, _ = press(m, "down")
	if got := footer(m); strings.Contains(got, "built in") {
		t.Errorf("footer = %q after the next key, want the keys back", got)
	}
}

// The project screen cannot open a file that does not parse, and opens one that
// only breaks a rule.
func TestTheFooterOffersEditOnlyWhereTheFileReads(t *testing.T) {
	for body, edit := range map[string]bool{
		"path = \"/tmp/demo\"\n[[target\nname = \"x\"\n": false,
		"path = \"not/absolute\"\n":                      true,
		"git_url = \"https://example.com/demo.git\"\n":   true,
	} {
		m, _, _ := projectSurface(t, body, hosttest.NewRuntime("rt"))
		m = resize(m, 200, 30)
		got := footer(m)
		if name, _, _ := strings.Cut(pane(m), "\n"); strings.Contains(name, "edit alt+e") != edit {
			t.Errorf("pane's name line = %q for the file\n%s\nwant edit offered = %v", name, body, edit)
		}
		if strings.Contains(got, "alt+e edit") != edit || !strings.Contains(got, "alt+del delete") {
			t.Errorf("footer = %q for the file\n%s\nwant delete, and edit offered = %v", got, body, edit)
		}
	}
}

// A narrow footer keeps the way out of a screen: esc, and then quit.
func TestANarrowFooterKeepsEscOnAScreen(t *testing.T) {
	filter, _ := taggedWorld(t, "")
	filter, _ = press(resize(filter, 80, 24), "alt+f")
	if got := footer(filter); !strings.Contains(got, "esc cancel") || !strings.HasSuffix(got, "ctrl+c quit") || !strings.Contains(got, " … ") {
		t.Errorf("footer of the filter at 80 columns = %q, want esc cancel and quit after the cut", got)
	}

	surface, _, _ := projectSurface(t, demoProject, hosttest.NewRuntime("rt"))
	for screen, key := range map[string]string{
		"project": "alt+e", "config": "alt+c", "logs": "alt+l", "new": "alt+n", "sessions": "alt+s", "help": "alt+h", "machines": "alt+r", "shutdown": "alt+q", "pause": "alt+p",
	} {
		for _, size := range [][2]int{{60, 20}, {40, 12}, {24, 12}, {12, 12}} {
			m, _ := press(resize(surface, size[0], size[1]), key)
			got := footer(m)
			if !strings.Contains(got, "esc") || lipgloss.Width(got) > size[0] {
				t.Errorf("footer of the %s screen at %d columns = %q, want esc within the terminal", screen, size[0], got)
			}
			if size[0] >= 40 && !strings.HasSuffix(got, "ctrl+c quit") {
				t.Errorf("footer of the %s screen at %d columns = %q, want quit last", screen, size[0], got)
			}
		}
	}
}

// A host that does not answer is said in words, with the key that shows the
// error, on the two lists alone: a screen keeps its keys. A key press on a list
// brings the keys back, until a host fails that answered, or another one does.
func TestASilentHostIsSaidOnTheListsAndHidesNoKeysForLong(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	checkedOut(t, projects)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 30)
	said := "rt does not answer; what is open is not known (alt+l for details)"
	m = silence(m, rt)
	if got := strings.TrimSpace(footer(m)); got != said {
		t.Errorf("footer of the projects = %q, want %q", got, said)
	}
	m = silence(survey(switched(m)), rt)
	if got := strings.TrimSpace(footer(m)); got != said {
		t.Errorf("footer of the agents = %q, want %q", got, said)
	}
	m = survey(switched(m))

	for _, key := range []string{"alt+s", "alt+q"} {
		on, _ := press(m, key)
		on = silence(on, rt)
		if got := footer(on); !strings.Contains(got, "esc back") || strings.Contains(got, "answer") {
			t.Errorf("footer after %s = %q, want the screen's keys", key, got)
		}
		on, _ = press(on, "esc")
		if got := footer(on); !strings.Contains(got, said) {
			t.Errorf("footer = %q back on the list, want the failure nobody has read yet", got)
		}
		m = survey(on)
	}

	m, _ = press(silence(m, rt), "down")
	m = silence(silence(m, rt), rt)
	if got := footer(m); !strings.Contains(got, "enter ") {
		t.Errorf("footer = %q after a key press and two more failed surveys, want the keys", got)
	}
	m = silence(survey(m), rt)
	if got := footer(m); !strings.Contains(got, said) {
		t.Errorf("footer = %q as the host fails again after an answer, want it said", got)
	}
	m = survey(m)
	if got := footer(m); strings.Contains(got, "answer") {
		t.Errorf("footer = %q once the host answers, want the keys", got)
	}

	wm.SetInstancesErr(errors.New("wctl: timed out"))
	if got := footer(survey(m)); !strings.Contains(got, "wm does not answer; which windows are open is not known (alt+l for details)") {
		t.Errorf("footer = %q, want the window host named", got)
	}
	rt.SetInstancesErr(errors.New("socket timed out"))
	if got := footer(survey(m)); !strings.Contains(got, "rt and wm do not answer; what is open is not known (alt+l for details)") {
		t.Errorf("footer = %q, want both hosts named", got)
	}
}

// A refusal the footer cuts names the key that shows it whole. One that fits
// names none.
func TestACutRefusalNamesTheLogsKey(t *testing.T) {
	_, _, c, projects := world(t, 1)
	refusal := errors.New("target \"diff\" runtime realization has an empty match; it has no launch argv and no tabs, and nothing can find it again")
	for _, width := range []int{60, 80, 100} {
		m := resize(refreshed(t, c, projects, emptyState(t)), width, 30).WithErr(refusal)
		if got := footer(m); !strings.HasSuffix(got, "… (alt+l for details)") || lipgloss.Width(got) > width {
			t.Errorf("at %d columns footer = %q, want the cut marked and the logs key", width, got)
		}
	}
	m := resize(refreshed(t, c, projects, emptyState(t)), 24, 30).WithErr(refusal)
	if got := footer(m); strings.Contains(got, "alt+l") || !strings.HasPrefix(strings.TrimSpace(got), `target "diff"`) || !strings.HasSuffix(got, "…") {
		t.Errorf("footer = %q at 24 columns, want the words of the refusal and no key", got)
	}
	m = resize(refreshed(t, c, projects, emptyState(t)), 160, 30).WithErr(refusal)
	if got := footer(m); strings.Contains(got, "alt+l") || !strings.Contains(got, "find it again") {
		t.Errorf("footer = %q with room for the refusal, want it whole and no key", got)
	}
}

// A failed survey the footer did not show is not hidden by the next key: a
// question held the line. A host that fails beside a runtime that cannot be used
// is said too, though a key press hid the runtime's own words.
func TestAFailedSurveyIsHiddenOnlyOnceItWasShown(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	inFiles(projects)
	m := resize(refreshed(t, c, projects, emptyState(t)), 160, 30)
	m, _ = press(typeInto(m, "project-00"), "alt+delete")
	m = silence(m, rt)
	if got := footer(m); !strings.Contains(got, "delete project-00?") {
		t.Fatalf("footer = %q, want the question over the failed survey", got)
	}
	m, _ = press(m, "n")
	if got := footer(silence(m, rt)); !strings.Contains(got, "rt does not answer") {
		t.Errorf("footer = %q once the question is answered, want the failed survey said", got)
	}

	rt.SetInstancesErr(fmt.Errorf("rt: %w", fmt.Errorf("rt is not installed: %w", revier.ErrNoRuntime)))
	m, _ = press(survey(m), "down")
	if got := footer(survey(m)); strings.Contains(got, "installed") {
		t.Fatalf("footer = %q after a key press, want the keys", got)
	}
	wm.SetInstancesErr(errors.New("wctl: timed out"))
	m = survey(m)
	if got := strings.TrimSpace(footer(m)); got != "wm does not answer; which windows are open is not known (alt+l for details)" {
		t.Errorf("footer = %q, want the window host said, and not the runtime again", got)
	}
	wm.SetInstancesErr(nil)
	if got := footer(survey(m)); strings.Contains(got, "installed") {
		t.Errorf("footer = %q once the window host answers, want the runtime left hidden", got)
	}
}

// A failed survey under a drag is not hidden by the key that ends the drag: the
// frame stood still. One that a key hid leaves the logs key nothing to open on.
func TestAKeyThatEndsADragHidesNoFailure(t *testing.T) {
	rt, _, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 30)
	next, _ := m.Update(tea.MouseClickMsg{X: 5, Y: 6, Button: tea.MouseLeft})
	next, _ = next.Update(tea.MouseMotionMsg{X: 20, Y: 8, Button: tea.MouseLeft})
	m = silence(next.(tui.Model), rt)
	m, _ = press(m, "esc")
	if got := footer(silence(m, rt)); !strings.Contains(got, "rt does not answer") {
		t.Errorf("footer = %q after the drag, want the failure nobody has read", got)
	}
	m, _ = press(silence(m, rt), "down")
	if at := m.FooterErrAt(); !at.IsZero() {
		t.Errorf("time = %v with no error in the footer, want none", at)
	}
}

// What a restore came to is no error in the log, so the footer names no key for
// one it cuts.
func TestACutOutcomeNamesNoLogsKey(t *testing.T) {
	_, _, c, projects := world(t, 1)
	m := resize(refreshed(t, c, projects, emptyState(t)), 80, 30)
	next, _ := m.Update(tui.RestoreCancelled(strings.Repeat("a long session name ", 4), 3))
	if got := footer(next.(tui.Model)); !strings.HasSuffix(got, "…") || !strings.Contains(got, "the restore of a long") {
		t.Errorf("footer = %q, want the outcome cut with no key", got)
	}
}

// On the screens over the lists of a visit, esc goes to the list and ctrl+c to
// the machine the person came from: both stand on a narrow footer.
func TestTheNarrowFooterOfAVisitsScreensKeepsEsc(t *testing.T) {
	for _, open := range []string{"alt+s", "alt+c", "alt+h", "alt+n", "alt+f", "alt+l"} {
		_, _, c, projects := world(t, 2)
		m := step(refreshed(t, c, projects, emptyState(t)).WithDesktop("box", func() {}).WithReturn("laptop-of-the-platform-team-001"), open)
		for w := 50; w <= 140; w++ {
			f := footer(resize(m, w, 8)) // the height changes nothing of the footer
			if !strings.Contains(f, "esc ") || !strings.Contains(f, "ctrl+c back to lap") {
				t.Errorf("%s at %d columns: footer = %q, want esc and the machine", open, w, f)
			}
			if lipgloss.Width(f) > w {
				t.Errorf("%s at %d columns: footer is %d wide: %q", open, w, lipgloss.Width(f), f)
			}
		}
	}
}

// The name in the footer of a visit is the machine's, without the login that
// config.toml can give in front of it, and a footer of one key cuts it too.
func TestTheFooterOfAVisitNamesTheMachineInItsRoom(t *testing.T) {
	_, _, c, projects := world(t, 1)
	m := refreshed(t, c, projects, emptyState(t)).WithDesktop("box", func() {}).WithReturn("jane.miller@laptop")
	if f := footer(resize(m, 140, 20)); !strings.HasSuffix(f, "ctrl+c back to laptop") {
		t.Errorf("footer = %q, want the machine with no login", f)
	}
}

// The machine's name gives way for the note of a clone that runs, too.
func TestTheNoteOfACloneStandsInTheFooterOfAVisit(t *testing.T) {
	testenv.NoTools(t)
	rt := hosttest.NewRuntime("rt")
	projects, _ := onDisk(t, []string{"cloneable"}, map[string]string{"cloneable": "/nowhere/a"}, map[string]string{"cloneable": "/srv/git/a.git"})
	m := refreshed(t, &core.Core{Runtime: rt, View: rt}, projects, emptyState(t)).WithDesktop("box", func() {}).WithReturn("workstation")
	m, _ = press(resize(m, 80, 24), "enter")
	for w := 50; w <= 140; w++ {
		if f := footer(resize(m, w, 24)); !strings.Contains(f, "cloning ") || !strings.Contains(f, "del cancel clone") || !strings.Contains(f, "ctrl+c back") || lipgloss.Width(f) > w {
			t.Errorf("at %d columns the footer = %q, want the clone, its cancel and the way back", w, f)
		}
	}
}

// A runtime whose core is away says itself what brings it back, at 80 columns too:
// it can stay away. One that hangs is said not to answer. A runtime that goes from
// one to the other is said again, though a key press hid the first.
func TestACoreThatIsAwayNamesTheCommandThatStartsIt(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	fix := "rt's core is away; if it stays away, run rt server start"
	away := awayError(fix)
	for _, width := range []int{80, 120} {
		m := resize(refreshed(t, c, projects, emptyState(t)), width, 30)
		rt.SetInstancesErr(away)
		m = survey(m)
		if got := strings.TrimSpace(footer(m)); got != fix {
			t.Errorf("at %d columns footer = %q, want %q", width, got, fix)
		}
		m, _ = press(m, "down")
		if got := footer(survey(m)); strings.Contains(got, "away") {
			t.Errorf("footer = %q after a key press, want the keys", got)
		}
		if got := footer(silence(m, rt)); !strings.Contains(got, "rt does not answer; what is open is not known (alt+l for details)") {
			t.Errorf("footer = %q once the core hangs, want that it does not answer", got)
		}
	}
	rt.SetInstancesErr(away)
	wm.SetInstancesErr(errors.New("wctl: timed out"))
	m := refreshed(t, c, projects, emptyState(t))
	if got := footer(resize(m, 80, 30)); !strings.Contains(got, fix) {
		t.Errorf("footer = %q with both hosts silent at 80 columns, want the command", got)
	}
	m = resize(m, 120, 30)
	if got := footer(m); !strings.Contains(got, fix+"; wm does not answer (alt+l for details)") {
		t.Errorf("footer = %q, want both hosts said", got)
	}
	m, cmd := press(m, "delete")
	if got := footer(run(m, cmd)); !strings.Contains(got, ": rt is away; nothing was closed") {
		t.Errorf("footer = %q after del, want the runtime away", got)
	}
}

// awayError is a runtime's word on a core that is away.
type awayError string

func (e awayError) Error() string { return string(e) }
func (awayError) Unwrap() error   { return revier.ErrRuntimeAway }
