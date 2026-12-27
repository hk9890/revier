package logging

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/procgroup"
)

// capture is a repeats that logs into the buffer, and leaves the default
// logger alone.
func capture(now func() time.Time) (*repeats, *bytes.Buffer) {
	var buf bytes.Buffer
	l := slog.New(slog.NewJSONHandler(&buf, nil))
	r := &repeats{log: func() *slog.Logger { return l }, now: now, failing: map[string]failure{}, slow: map[string]time.Time{}}
	return r, &buf
}

func lines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for l := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if l == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(l), &rec); err != nil {
			t.Fatal(err)
		}
		out = append(out, rec)
	}
	return out
}

func TestARepeatedFailureIsLoggedOnceAndItsRecoveryOnce(t *testing.T) {
	r, buf := capture(time.Now)
	down, other := errors.New("host down"), errors.New("auth refused")
	for _, err := range []error{down, down, down, other, nil, nil} {
		r.repeat("instances a", "instances", err, nil)
	}
	r.repeat("instances b", "instances", down, nil)

	got := lines(t, buf)
	want := []struct{ level, msg, err string }{
		{"WARN", "instances", "host down"},
		{"WARN", "instances", "auth refused"},
		{"INFO", "instances: recovered", ""},
		{"WARN", "instances", "host down"},
	}
	if len(got) != len(want) {
		t.Fatalf("%d lines, want %d:\n%s", len(got), len(want), buf)
	}
	for i, w := range want {
		if got[i]["level"] != w.level || got[i]["msg"] != w.msg || (w.err != "" && got[i]["err"] != w.err) {
			t.Errorf("line %d = %v, want %+v", i, got[i], w)
		}
	}
}

// A host that fails three ways in turn, as one whose sshd drops connections
// after a refused key does, is in one failure: each cause is one line, and the
// recovery names the one it failed with last, which is not the last one
// written.
func TestAFailureThatAlternatesLogsEachCauseOnce(t *testing.T) {
	r, buf := capture(time.Now)
	reset, closed, refused := errors.New("connection reset"), errors.New("connection closed"), errors.New("key refused")
	for _, err := range []error{reset, closed, reset, refused, closed, refused, reset, nil, reset} {
		r.repeat("instances a", "instances", err, nil)
	}

	got := lines(t, buf)
	want := []struct{ level, msg, key, text string }{
		{"WARN", "instances", "err", "connection reset"},
		{"WARN", "instances", "err", "connection closed"},
		{"WARN", "instances", "err", "key refused"},
		{"INFO", "instances: recovered", "was", "connection reset"},
		{"WARN", "instances", "err", "connection reset"},
	}
	if len(got) != len(want) {
		t.Fatalf("%d lines, want %d:\n%s", len(got), len(want), buf)
	}
	for i, w := range want {
		if got[i]["level"] != w.level || got[i]["msg"] != w.msg || got[i][w.key] != w.text {
			t.Errorf("line %d = %v, want %+v", i, got[i], w)
		}
	}
}

// A recovery says how many polls of its run failed and when the last one did,
// so a run that went back to an error it had logged, and was silent since,
// reads as failing until then and not until the recovery.
func TestARecoverySaysHowManyPollsFailedAndWhenTheLastDid(t *testing.T) {
	now := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	r, buf := capture(func() time.Time { return now })
	down, late := errors.New("host down"), errors.New("no answer")
	for _, err := range []error{down, late, down} {
		r.repeat("instances a", "instances", err, nil)
		now = now.Add(time.Minute)
	}
	lastFailed := now.Add(-time.Minute)
	now = now.Add(24 * time.Hour)
	r.repeat("instances a", "instances", nil, nil)

	got := lines(t, buf)
	rec := got[len(got)-1]
	if rec["msg"] != "instances: recovered" || rec["was"] != "host down" || rec["failures"] != float64(3) || rec["last_failed"] != lastFailed.Format(time.RFC3339) {
		t.Errorf("recovery = %v, want was host down, 3 failures, the last at %s", rec, lastFailed.Format(time.RFC3339))
	}
}

func TestASlowPollIsLoggedAtMostOncePerInterval(t *testing.T) {
	now := time.Date(2026, 9, 14, 9, 0, 0, 0, time.Local)
	r, buf := capture(func() time.Time { return now })
	for range 30 {
		r.poll("survey", "survey", 2*SlowPoll, nil, nil)
		r.poll("survey", "survey", SlowPoll/2, nil, nil)
		now = now.Add(time.Second)
	}
	now = now.Add(SlowEvery)
	r.poll("survey", "survey", 2*SlowPoll, nil, nil)

	if n := len(lines(t, buf)); n != 2 {
		t.Errorf("%d lines, want 2:\n%s", n, buf)
	}
}

// A poll that the end of revier cut off did not fail: a quit during a survey
// writes no line of a host that is well.
func TestAPollThatTheEndOfRevierCutOffIsNoFailure(t *testing.T) {
	r, buf := capture(time.Now)
	for _, err := range []error{procgroup.ErrKilled, procgroup.ErrEnded} {
		r.repeat("instances a", "instances", fmt.Errorf("kitten @ ls: %w", err), nil)
	}
	if got := lines(t, buf); len(got) != 0 {
		t.Errorf("lines = %v, want none", got)
	}
}
