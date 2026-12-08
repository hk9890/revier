package revier_test

import (
	"testing"

	"github.com/hk9890/revier/pkg/revier"
)

func TestMatchConstrainsEveryNonEmptyField(t *testing.T) {
	inst := revier.Instance{Title: "session:revier", Class: "kitty", PID: 42}

	cases := []struct {
		name string
		m    revier.Match
		want bool
	}{
		{"title only", revier.Match{Title: "^session:revier$"}, true},
		{"title mismatch", revier.Match{Title: "^session:other$"}, false},
		{"class and title", revier.Match{Class: "^kitty$", Title: "revier"}, true},
		{"class mismatch fails the whole match", revier.Match{Class: "^code$", Title: "revier"}, false},
		{"pid", revier.Match{PID: 42}, true},
		{"pid mismatch", revier.Match{PID: 43}, false},
		{"empty field does not constrain", revier.Match{Class: "", Title: "revier"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := tc.m.Compile()
			if err != nil {
				t.Fatalf("compile: %v", err)
			}
			if got := c.Matches(inst); got != tc.want {
				t.Errorf("Matches = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestZeroMatchIsReported(t *testing.T) {
	if !(revier.Match{}).IsZero() {
		t.Error("empty match should report IsZero")
	}
	if (revier.Match{Title: "x"}).IsZero() {
		t.Error("a constrained match should not report IsZero")
	}
}

func TestCompileRejectsBadPattern(t *testing.T) {
	if _, err := (revier.Match{Title: "("}).Compile(); err == nil {
		t.Fatal("want an error for an unparsable pattern")
	}
}

func TestStatusJSONRoundTrip(t *testing.T) {
	for _, s := range []revier.Status{
		revier.StatusUnknown, revier.StatusIdle, revier.StatusWorking,
		revier.StatusDone, revier.StatusError, revier.StatusBlocked,
	} {
		b, err := s.MarshalJSON()
		if err != nil {
			t.Fatalf("marshal %v: %v", s, err)
		}
		var got revier.Status
		if err := got.UnmarshalJSON(b); err != nil {
			t.Fatalf("unmarshal %s: %v", b, err)
		}
		if got != s {
			t.Errorf("round trip: got %v want %v", got, s)
		}
	}
}

// ParseStatus reads the six words of the Program Status Protocol and
// unknown, and the two words revier wrote before: a revier on a linked host
// older than this one, or a probe written for it, still sends attention and
// running.
func TestParseStatusReadsTheNewWordsAndTheFormerOnes(t *testing.T) {
	for name, want := range map[string]revier.Status{
		"blocked":   revier.StatusBlocked,
		"error":     revier.StatusError,
		"done":      revier.StatusDone,
		"working":   revier.StatusWorking,
		"idle":      revier.StatusIdle,
		"unknown":   revier.StatusUnknown,
		"attention": revier.StatusBlocked,
		"running":   revier.StatusWorking,
	} {
		if got, err := revier.ParseStatus(name); err != nil || got != want {
			t.Errorf("ParseStatus(%q) = %v, %v; want %v", name, got, err, want)
		}
	}
	if got, err := revier.ParseStatus("clear"); err == nil {
		t.Errorf("ParseStatus(clear) = %v, want an error", got)
	}
	if revier.StatusBlocked.String() != "blocked" || revier.StatusWorking.String() != "working" {
		t.Error("a status writes its new word, never the former one")
	}
}

// The states rise with urgency: blocked, error, done, working, idle, unknown.
// The three highest wait for the human.
func TestStatusOrderIsUrgency(t *testing.T) {
	order := []revier.Status{
		revier.StatusUnknown, revier.StatusIdle, revier.StatusWorking,
		revier.StatusDone, revier.StatusError, revier.StatusBlocked,
	}
	for i := 1; i < len(order); i++ {
		if order[i-1] >= order[i] {
			t.Errorf("%v is not below %v", order[i-1], order[i])
		}
	}
	for _, s := range order {
		want := s == revier.StatusDone || s == revier.StatusError || s == revier.StatusBlocked
		if s.WaitsForYou() != want {
			t.Errorf("%v.WaitsForYou() = %v, want %v", s, s.WaitsForYou(), want)
		}
	}
}

// A status outside the six still has a name, and the name is the one the
// wire form reads back as unknown, so a bad value cannot break a round trip.
func TestAnUnknownStatusValueIsNamedUnknown(t *testing.T) {
	bad := revier.Status(99)
	if bad.String() != "unknown" {
		t.Errorf("Status(99).String() = %q, want unknown", bad.String())
	}
	b, err := bad.MarshalJSON()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got revier.Status
	if err := got.UnmarshalJSON(b); err != nil || got != revier.StatusUnknown {
		t.Errorf("round trip of %s = %v, %v; want StatusUnknown", b, got, err)
	}
}

// A label is the name, and for a project on another machine the name and its
// host, so two of one name stay apart in a listing.
func TestLabelNamesTheHostOfARemoteProject(t *testing.T) {
	local := revier.Project{Name: "revier"}
	if local.Label() != "revier" {
		t.Errorf("local Label() = %q, want revier", local.Label())
	}
	remote := revier.Project{Name: "revier", Remote: &revier.Link{Host: "buildbox"}}
	if remote.Label() != "revier@buildbox" {
		t.Errorf("remote Label() = %q, want revier@buildbox", remote.Label())
	}
}

func TestProjectHomeAndTargetLookup(t *testing.T) {
	p := revier.Project{
		Name: "revier",
		Targets: []revier.Target{
			{Name: "editor"},
			{Name: "home", Home: true},
		},
	}
	h, ok := p.Home()
	if !ok || h.Name != "home" {
		t.Fatalf("Home() = %v, %v", h.Name, ok)
	}
	if _, ok := p.Target("editor"); !ok {
		t.Error("Target(editor) not found")
	}
	if _, ok := p.Target("absent"); ok {
		t.Error("Target(absent) should not be found")
	}
	if _, ok := (revier.Project{}).Home(); ok {
		t.Error("a project with no targets has no home")
	}
}
