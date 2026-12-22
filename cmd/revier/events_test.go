package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/events"
	"github.com/hk9890/revier/internal/hosttest"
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

// `--local` reads the file and nothing else: no project file, no host.
func TestEventsLocalPrintsTheLastDaysOneLineEach(t *testing.T) {
	root := t.TempDir()
	recordingTo(t, root)
	t.Setenv("REVIER_CONFIG_HOME", t.TempDir())
	now := time.Now()
	events.NewWriter(root).Record(revier.Event{Time: now.AddDate(0, 0, -5), Kind: revier.EventGo, Project: "old"})
	events.NewWriter(root).Record(revier.Event{Time: now.Add(-time.Hour), Kind: revier.EventAgentNew, Project: "demo", Target: "home"})

	var out bytes.Buffer
	if err := run(&out, []string{"events", "--local", "--days", "3"}); err != nil {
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
	if err := run(&out, []string{"events", "--local", "--by-project"}); err != nil {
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
	err := run(&bytes.Buffer{}, []string{"events", "--local", "--days", "106752"})
	if err == nil || !strings.Contains(err.Error(), "--days 106752") {
		t.Errorf("err = %v, want the day count refused", err)
	}
	if err := run(&bytes.Buffer{}, []string{"events", "--local", "--days", "106751"}); err != nil {
		t.Errorf("the most days a Duration holds: %v", err)
	}
}

// The file is in the order it was written. A clock set back writes an earlier
// time after a later one, and the lines are printed by time all the same.
func TestEventsLocalPrintsByTimeWhateverTheOrderOfTheFile(t *testing.T) {
	root := t.TempDir()
	recordingTo(t, root)
	now := time.Now()
	events.NewWriter(root).Record(revier.Event{Time: now.Add(-time.Hour), Kind: revier.EventGo, Project: "later"})
	events.NewWriter(root).Record(revier.Event{Time: now.Add(-2 * time.Hour), Kind: revier.EventGo, Project: "earlier"})

	var out bytes.Buffer
	if err := run(&out, []string{"events", "--local"}); err != nil {
		t.Fatalf("events: %v", err)
	}

	got := lines(t, out.String())
	if len(got) != 2 || got[0].Project != "earlier" || got[1].Project != "later" {
		t.Errorf("printed %q, want earlier before later", out.String())
	}
}

// What a linked host recorded is printed among what this machine did, in the
// order it happened, under the host's name.
func TestEventsMergesWhatALinkedHostRecordedByTime(t *testing.T) {
	root := t.TempDir()
	recordingTo(t, root)
	now := time.Now()
	events.NewWriter(root).Record(revier.Event{Time: now.Add(-3 * time.Hour), Kind: revier.EventGo, Project: "demo"})
	events.NewWriter(root).Record(revier.Event{Time: now.Add(-time.Hour), Kind: revier.EventGo, Project: "far"})
	remote := hosttest.NewRemote("buildbox")
	remote.Recorded = []revier.Event{{Time: now.Add(-2 * time.Hour), Kind: revier.EventAgentSession, Project: "far", Agent: "claude", Session: "abc", Dir: "/src/far"}}
	c := &core.Core{Remotes: map[string]revier.Remote{"buildbox": remote}}

	var out bytes.Buffer
	if err := writeEvents(context.Background(), &out, root, 1, c, []core.Project{demoProject(t), remoteProject(t)}, false); err != nil {
		t.Fatalf("writeEvents: %v", err)
	}

	got := lines(t, out.String())
	if len(got) != 3 || got[0].Project != "demo" || got[1].Host != "buildbox" || got[1].Session != "abc" || got[2].Project != "far" || got[2].Host != "" {
		t.Errorf("printed %q, want demo, then buildbox's session, then far", out.String())
	}
}

// A host line carries the name the project has there, so it is printed with
// the project here that links to it: the first by name where two do, and no
// link where none does. A line this machine recorded has none.
func TestEventsNamesTheLinkOfWhatAHostRecorded(t *testing.T) {
	root := t.TempDir()
	recordingTo(t, root)
	events.NewWriter(root).Record(revier.Event{Kind: revier.EventGo, Project: "far"})
	remote := hosttest.NewRemote("buildbox")
	remote.Recorded = []revier.Event{
		{Kind: revier.EventGo, Project: "app"},
		{Kind: revier.EventGo, Project: "unlinked"},
	}
	c := &core.Core{Remotes: map[string]revier.Remote{"buildbox": remote}}
	linkToApp := func(name revier.ProjectName) core.Project {
		return core.PrepareProject(revier.Project{Name: name, Remote: &revier.Link{Host: "buildbox", Project: "app"}})
	}

	var out bytes.Buffer
	if err := writeEvents(context.Background(), &out, root, 1, c, []core.Project{linkToApp("far2"), linkToApp("far")}, false); err != nil {
		t.Fatalf("writeEvents: %v", err)
	}

	for _, want := range []string{
		`"host":"buildbox","project":"app","link":"far"`,
		`"host":"buildbox","project":"unlinked"}`,
		`"project":"far"}`,
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("printed %q, want a line with %s", out.String(), want)
		}
	}
	if n := strings.Count(out.String(), `"link"`); n != 1 {
		t.Errorf("printed %q, want one line with a link", out.String())
	}
}

// A host that is down costs its own events: the command prints the rest and
// succeeds.
func TestEventsPrintsTheLocalOnesWhenAHostDoesNotAnswer(t *testing.T) {
	root := t.TempDir()
	recordingTo(t, root)
	events.NewWriter(root).Record(revier.Event{Kind: revier.EventGo, Project: "demo"})
	remote := hosttest.NewRemote("buildbox")
	remote.Err = errors.New("connection refused")
	c := &core.Core{Remotes: map[string]revier.Remote{"buildbox": remote}}

	var out bytes.Buffer
	if err := writeEvents(context.Background(), &out, root, 1, c, []core.Project{remoteProject(t)}, false); err != nil {
		t.Fatalf("writeEvents: %v", err)
	}
	if got := lines(t, out.String()); len(got) != 1 || got[0].Project != "demo" {
		t.Errorf("printed %q, want demo's event", out.String())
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
	if err := writeEvents(context.Background(), &out, root, 1, nil, nil, false); err != nil {
		t.Fatalf("writeEvents: %v", err)
	}
	if !strings.Contains(out.String(), `"event":"agent new"`) || !strings.Contains(out.String(), `"agent":"dtop"`) {
		t.Errorf("printed %q, want an agent new naming dtop", out.String())
	}
}
