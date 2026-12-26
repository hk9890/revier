//go:build live

// Layer L4 for `revier agent`: wait and prompt against real hc terminals,
// with no window host. The agent is a stand-in that reports its state the way
// Claude Code does, by rewriting its file in the sessions directory the fake
// claude lists, and runs under the name claude so the Claude probe claims it.
package main

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/core"
)

func TestAgentWaitEndsOnTheStatusOrTimesOut(t *testing.T) {
	agents(t)
	if out := capture(t, "agent", "wait", "agents:home", "--until", "stopped"); strings.TrimSpace(out) != "idle" {
		t.Errorf("wait printed %q, want the status it ended on", out)
	}
	start := time.Now()
	err := run(io.Discard, []string{"agent", "wait", "agents:home", "--until", "working", "--timeout", "0.3"})
	if !errors.Is(err, errWaitTimeout) {
		t.Fatalf("err = %v, want the timeout, which exits %d", err, exitTimeout)
	}
	if time.Since(start) > 5*time.Second {
		t.Error("the wait outlived its timeout")
	}
}

// Two agents of one core, each found and read from the same listing: the one
// that already asks something ends the wait.
func TestAgentWaitOnSeveralEndsOnTheOneThatMatches(t *testing.T) {
	agents(t)
	if out := capture(t, "agent", "wait", "agents:home", "agents:asker", "--until", "blocked", "--timeout", "30"); out != "agents:asker blocked\n" {
		t.Errorf("wait printed %q, want agents:asker blocked", out)
	}
}

// The prompt reaches the agent's pane, not the shell beside it, and the
// command returns once the agent is working on it, so the wait after it sees
// that turn end.
func TestAgentPromptReachesTheAgentAndReturnsOnceItWorks(t *testing.T) {
	got := agents(t)
	// The turn lasts until the test has read it, however slow the machine.
	long := strings.TrimSuffix(got, ".got") + ".long"
	if err := os.WriteFile(long, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	text := `-x "quoted" \back`
	capture(t, "agent", "prompt", "agents:home", "--", text)

	read, err := os.ReadFile(got)
	if err != nil {
		t.Fatalf("the agent read nothing: %v", err)
	}
	if string(read) != text {
		t.Errorf("agent read %q, want %q", read, text)
	}
	if out := capture(t, "list", "--agents"); !strings.Contains(out, "working") {
		t.Errorf("after prompt the agents are\n%s\nwant the one of home working: prompt returns once it has left idle", out)
	}
	if err := os.Remove(long); err != nil {
		t.Fatal(err)
	}
	capture(t, "agent", "wait", "agents:home", "--until", "idle", "--timeout", "10")
}

// An agent that takes the text and starts no turn fails the prompt with its
// own status, so the wait of a `prompt && wait` chain does not run.
func TestAgentPromptOnHcToAnAgentThatStaysIdleExitsSeven(t *testing.T) {
	got := agents(t)
	if err := os.WriteFile(strings.TrimSuffix(got, ".got")+".hold", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	err := run(io.Discard, []string{"agent", "prompt", "agents:home", "hello"})
	if status, say := outcome(err); !errors.Is(err, core.ErrStillIdle) || status != 7 || say {
		t.Fatalf("err = %v, outcome = %d, %v; want core.ErrStillIdle, 7 and no second message", err, status, say)
	}
	if read, err := os.ReadFile(got); err != nil || string(read) != "hello" {
		t.Errorf("the agent read %q, %v; want the text delivered", read, err)
	}
}

func TestAgentPromptRefusals(t *testing.T) {
	agents(t)
	for addr, want := range map[string]string{
		"agents:asker": "waiting for an answer",
		"agents:notes": "no agent panel",
		"agents":       "names more than one agent",
	} {
		err := run(io.Discard, []string{"agent", "prompt", addr, "hello"})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("prompt %s: err = %v, want %q", addr, err, want)
		}
	}
}
