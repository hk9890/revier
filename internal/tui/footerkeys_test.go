package tui_test

import (
	"errors"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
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

// A host that does not answer is said in words, with the key that shows the
// error, on the two lists alone: a screen keeps its keys, and a key press on a
// list brings the keys back until the next survey fails.
func TestASilentHostIsSaidOnTheListsAndHidesNoKeysForLong(t *testing.T) {
	rt, wm, c, projects := world(t, 2)
	m := resize(refreshed(t, c, projects, emptyState(t)), 120, 30)
	said := "rt does not answer; what is open is not known (alt+l for details)"
	m = silence(m, rt)
	if got := strings.TrimSpace(footer(m)); got != said {
		t.Errorf("footer of the projects = %q, want %q", got, said)
	}
	m = silence(switched(m), rt)
	if got := strings.TrimSpace(footer(m)); got != said {
		t.Errorf("footer of the agents = %q, want %q", got, said)
	}
	m = silence(switched(m), rt)

	for _, key := range []string{"alt+s", "alt+q"} {
		on, _ := press(m, key)
		on = silence(on, rt)
		if got := footer(on); !strings.Contains(got, "esc back") || strings.Contains(got, "answer") {
			t.Errorf("footer after %s = %q, want the screen's keys", key, got)
		}
		on, _ = press(on, "esc")
		if got := footer(silence(on, rt)); !strings.Contains(got, said) {
			t.Errorf("footer = %q back on the list, want the next failed survey said", got)
		}
	}

	m, _ = press(m, "down")
	if got := footer(m); !strings.Contains(got, "enter ") {
		t.Errorf("footer = %q after a key press, want the keys", got)
	}
	m = survey(silence(m, rt))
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
	m := resize(refreshed(t, c, projects, emptyState(t)), 160, 30).WithErr(refusal)
	if got := footer(m); strings.Contains(got, "alt+l") || !strings.Contains(got, "find it again") {
		t.Errorf("footer = %q with room for the refusal, want it whole and no key", got)
	}
}
