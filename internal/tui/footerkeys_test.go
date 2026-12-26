package tui_test

import (
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/tui"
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
		if s := oneLine(step(tc.m, "alt+h")); !strings.Contains(s, tc.help) {
			t.Errorf("%s: help =\n%s\nwant %q", tc.name, s, tc.help)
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
