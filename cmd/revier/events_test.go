package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/events"
	"github.com/hk9890/revier/pkg/revier"
)

// lines decodes what `revier events` printed, one event per line.
func lines(t *testing.T, out string) []revier.Event {
	t.Helper()
	var got []revier.Event
	for line := range strings.Lines(out) {
		var e revier.Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("line %q: %v", line, err)
		}
		got = append(got, e)
	}
	return got
}

// The command reads the event file and nothing else.
func TestEventsPrintsTheLastDaysOneLineEach(t *testing.T) {
	root := t.TempDir()
	recordingTo(t, root)
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	now := time.Now()
	events.NewWriter(root).Record(revier.Event{Time: now.AddDate(0, 0, -5), Kind: revier.EventGo, Project: "old"})
	events.NewWriter(root).Record(revier.Event{Time: now.Add(-time.Hour), Kind: revier.EventAgentNew, Project: "demo", Target: "home"})

	var out bytes.Buffer
	if err := run(&out, []string{"events", "--days", "3"}); err != nil {
		t.Fatalf("events: %v", err)
	}

	got := lines(t, out.String())
	if len(got) != 1 || got[0].Kind != revier.EventAgentNew || got[0].Project != "demo" {
		t.Errorf("printed %q, want the agent new of demo alone", out.String())
	}
	if !strings.Contains(out.String(), `"event":"agent new","project":"demo","target":"home"`) {
		t.Errorf("printed %q, want the documented field names", out.String())
	}
}

// --by-project prints one line per project in place of the events.
func TestEventsByProjectIsOneLinePerProject(t *testing.T) {
	root := t.TempDir()
	recordingTo(t, root)
	w := events.NewWriter(root)
	for _, p := range []revier.ProjectName{"demo", "tm", "demo"} {
		w.Record(revier.Event{Kind: revier.EventGo, Project: p})
	}

	var out bytes.Buffer
	if err := run(&out, []string{"events", "--by-project"}); err != nil {
		t.Fatalf("events: %v", err)
	}
	got := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(got) != 2 || !strings.HasPrefix(got[0], `{"project":"demo",`) || !strings.Contains(got[0], `"events":{"go":2},"sessions":[]`) {
		t.Errorf("printed %q, want demo with two go events, then tm", out.String())
	}
}

// A day count below one is refused by its number, as one too high is, and
// an argument with the usage.
func TestEventsRefusesADayCountBelowOneAndAnArgument(t *testing.T) {
	recordingTo(t, t.TempDir())
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"events", "--days", "0"}, "--days 0: at least 1"},
		{[]string{"events", "--days", "-1"}, "--days -1: at least 1"},
		{[]string{"events", "demo"}, "usage: revier events"},
	} {
		if err := run(&bytes.Buffer{}, c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: err = %v, want %q", c.args, err, c.want)
		}
	}
}

// A day count past what a Duration holds wraps, and the read then starts in
// the future and prints nothing. It is refused by its number.
func TestEventsRefusesADayCountADurationCannotHold(t *testing.T) {
	recordingTo(t, t.TempDir())
	err := run(&bytes.Buffer{}, []string{"events", "--days", "106752"})
	if err == nil || !strings.Contains(err.Error(), "--days 106752") {
		t.Errorf("err = %v, want the day count refused", err)
	}
	if err := run(&bytes.Buffer{}, []string{"events", "--days", "106751"}); err != nil {
		t.Errorf("the most days a Duration holds: %v", err)
	}
}

// The file is in the order it was written. A clock set back writes an earlier
// time after a later one, and the lines are printed by time all the same.
func TestEventsPrintsByTimeWhateverTheOrderOfTheFile(t *testing.T) {
	root := t.TempDir()
	recordingTo(t, root)
	now := time.Now()
	events.NewWriter(root).Record(revier.Event{Time: now.Add(-time.Hour), Kind: revier.EventGo, Project: "later"})
	events.NewWriter(root).Record(revier.Event{Time: now.Add(-2 * time.Hour), Kind: revier.EventGo, Project: "earlier"})

	var out bytes.Buffer
	if err := run(&out, []string{"events"}); err != nil {
		t.Fatalf("events: %v", err)
	}

	got := lines(t, out.String())
	if len(got) != 2 || got[0].Project != "earlier" || got[1].Project != "later" {
		t.Errorf("printed %q, want earlier before later", out.String())
	}
}

// A conversation that cannot be resumed opens no tab, so there is no event: no
// probe here resumes anything.
func TestAnAgentThatCannotBeResumedIsNoEvent(t *testing.T) {
	root := t.TempDir()
	recordingTo(t, root)
	a := agentTabApp(t, root)

	if err := a.agentTab(context.Background(), "demo", "", "", core.Resume{Session: "abc-123"}, false); err == nil || !strings.Contains(err.Error(), "abc-123") {
		t.Fatalf("agent new: err = %v, want the conversation refused", err)
	}

	got, err := events.Read(root, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("events = %+v, want none", got)
	}
}

// A named agent's tab is an event that names the agent, and revier events
// prints the name.
func TestANamedAgentTabIsAnEventThatNamesTheAgent(t *testing.T) {
	root := t.TempDir()
	recordingTo(t, root)
	a := agentTabApp(t, root)
	a.projects[0].Agents = []core.NamedAgent{{Name: "dtop", Command: []string{"dtop"}}}

	if err := a.agentTab(context.Background(), "demo", "", "", core.Resume{Agent: "dtop"}, false); err != nil {
		t.Fatalf("agent new dtop: %v", err)
	}

	var out bytes.Buffer
	if err := writeEvents(&out, root, 1, false); err != nil {
		t.Fatalf("writeEvents: %v", err)
	}
	if !strings.Contains(out.String(), `"event":"agent new"`) || !strings.Contains(out.String(), `"agent":"dtop"`) {
		t.Errorf("printed %q, want an agent new naming dtop", out.String())
	}
}
