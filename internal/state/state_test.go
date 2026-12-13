package state_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

func TestRoundTrip(t *testing.T) {
	root := t.TempDir()
	s := &state.State{Current: "revier"}
	s.Attach("revier", revier.TargetRef{Host: "gnome", ID: "7", Title: "Pull requests"})
	if err := s.Save(root); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := state.Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Current != "revier" {
		t.Errorf("Current = %q", got.Current)
	}
	if len(got.Attached["revier"]) != 1 || got.Attached["revier"][0].ID != "7" {
		t.Errorf("Attached = %+v", got.Attached)
	}
}

func TestLoadMissingIsEmpty(t *testing.T) {
	s, err := state.Load(filepath.Join(t.TempDir(), "absent"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if s.Current != "" || s.Attached == nil {
		t.Errorf("state = %+v, want empty with a usable map", s)
	}
}

// Corrupt state is discarded rather than preventing revier from starting: Load
// hands back an empty state, and says why with ErrCorrupt, so the loss of
// what it held can be logged.
func TestLoadCorruptIsEmptyAndSaysSo(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "state.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := state.Load(root)
	if !errors.Is(err, state.ErrCorrupt) {
		t.Errorf("err = %v, want ErrCorrupt", err)
	}
	if s == nil || s.Current != "" || s.Attached == nil {
		t.Errorf("state = %+v, want empty with a usable map", s)
	}
}

// An update of a corrupt state starts from the empty one and replaces the
// file, so a hand edit gone wrong does not refuse every write after it. It
// says so with ErrCorrupt, so the loss can be logged.
func TestUpdateReplacesACorruptState(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "state.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if st, err := state.Update(root, func(s *state.State) bool {
		s.Current = "demo"
		return true
	}); !errors.Is(err, state.ErrCorrupt) || st == nil || st.Current != "demo" {
		t.Fatalf("Update = %+v, %v; want the state after the change and ErrCorrupt", st, err)
	}
	if got, err := state.Load(root); err != nil || got.Current != "demo" {
		t.Errorf("Load = %+v, %v; want the update saved", got, err)
	}
}

func TestAttachIsIdempotent(t *testing.T) {
	s := &state.State{}
	ref := revier.TargetRef{Host: "gnome", ID: "7"}
	s.Attach("p", ref)
	s.Attach("p", ref)
	if len(s.Attached["p"]) != 1 {
		t.Errorf("got %d attachments, want 1", len(s.Attached["p"]))
	}
}

// A launch says which launch of another target, still pending, it replaced:
// a target's is set aside as late, and an action's is lost. A launch past its
// window, or of the same target again, replaced nothing.
func TestALaunchSaysWhichPendingLaunchItReplaced(t *testing.T) {
	now := time.Now()
	s := &state.State{}
	if got := s.Launched("p", "editor", "", now); got != nil {
		t.Errorf("first launch replaced %+v, want nothing", got)
	}
	if got := s.Launched("p", "editor", "", now.Add(time.Second)); got != nil {
		t.Errorf("same target again replaced %+v, want nothing", got)
	}
	if got := s.Launched("q", "editor", "", now.Add(2*time.Second)); got == nil || got.Project != "p" || got.Target != "editor" {
		t.Errorf("another target replaced %+v, want p's editor", got)
	}
	if got := s.Launched("r", "home", "", now.Add(2*time.Second+state.BindWindow+time.Second)); got != nil {
		t.Errorf("a launch past its window replaced %+v, want nothing", got)
	}
}

// A target's launch past its window that no survey set aside, as with no TUI
// open, is set aside by the launch that replaces it: a restore step after
// a slow one launches past the window of the step before.
func TestALaunchSetsAsideOnePastItsWindowThatIsStillKept(t *testing.T) {
	now := time.Now()
	s := &state.State{}
	s.Launched("a", "editor", "^idea", now)
	if got := s.Launched("b", "editor", "^idea", now.Add(65*time.Second)); got != nil {
		t.Errorf("replaced %+v, want nothing pending returned", got)
	}
	if len(s.Late) != 1 || s.Late[0].Project != "a" {
		t.Errorf("late = %+v, want a's editor", s.Late)
	}

	s.Launched("c", "editor", "^idea", now.Add(65*time.Second+state.LateWindow))
	if len(s.Late) != 1 || s.Late[0].Project != "a" {
		t.Errorf("late = %+v, want a's editor alone: b's was past LateWindow", s.Late)
	}
}

// A full shutdown keeps every late launch: a late launch is a window's, and
// a shutdown leaves windows to their applications (decisions/0214).
func TestAShutdownKeepsTheLateLaunches(t *testing.T) {
	s := &state.State{}
	s.SetAside(state.Launch{Project: "a", Target: "editor", At: time.Now()})
	s.MarkShutDown(time.Now(), "s1")
	if len(s.Late) != 1 || s.Late[0].Project != "a" {
		t.Errorf("late = %+v, want a's editor", s.Late)
	}
}

// A target's launch that another replaces is set aside as late, with its
// class, for its window to be bound when it comes; an action's is lost, since
// no rule says which window is its.
func TestAReplacedTargetLaunchIsKeptAsLate(t *testing.T) {
	now := time.Now()
	s := &state.State{}
	s.Launched("p", "editor", "^code$", now)
	replaced := s.Launched("q", "editor", "^code$", now.Add(time.Second))
	want := []state.Launch{{Project: "p", Target: "editor", Class: "^code$", At: now}}
	if replaced == nil || !slices.Equal(s.Late, want) {
		t.Fatalf("replaced %+v, late %+v; want p's editor returned and kept as %+v", replaced, s.Late, want)
	}

	s.Launched("q", "", "", now.Add(2*time.Second))
	if s.Launched("r", "editor", "^code$", now.Add(3*time.Second)) == nil || len(s.Late) != 2 || s.Late[1].Project != "q" || s.Late[1].Target != "editor" {
		t.Errorf("late = %+v, want q's editor kept and q's action lost", s.Late)
	}
}

// A late launch is over once its target launches again or lands, and a
// window claimed for it binds its target.
func TestALateLaunchEndsAtARelaunchALandingOrItsClaim(t *testing.T) {
	now := time.Now()
	ref := revier.TargetRef{Host: "wm", ID: "7"}
	late := func() *state.State {
		s := &state.State{}
		s.SetAside(state.Launch{Project: "p", Target: "editor", At: now})
		s.SetAside(state.Launch{Project: "q", Target: "editor", At: now})
		return s
	}
	keptOnly := func(s *state.State, name string) {
		t.Helper()
		if len(s.Late) != 1 || s.Late[0].Project != "q" {
			t.Errorf("%s: late = %+v, want q's alone", name, s.Late)
		}
	}

	s := late()
	s.Launched("p", "editor", "", now.Add(time.Minute))
	keptOnly(s, "relaunch")

	s = late()
	s.Landed("p", "editor", ref)
	keptOnly(s, "landing")

	s = late()
	s.ClaimLate(0, ref)
	keptOnly(s, "claim")
	if s.Bound["p"]["editor"] != ref {
		t.Errorf("bound = %v, want p's editor on %v", s.Bound, ref)
	}
}

// A late launch is kept for LateWindow from its launch, and not after.
func TestALateLaunchIsKeptForLateWindow(t *testing.T) {
	now := time.Now()
	l := state.Launch{Project: "p", Target: "editor", At: now}
	if !l.Kept(now.Add(state.LateWindow-time.Second)) || l.Kept(now.Add(state.LateWindow)) {
		t.Errorf("kept just inside / at LateWindow = %v / %v, want true / false",
			l.Kept(now.Add(state.LateWindow-time.Second)), l.Kept(now.Add(state.LateWindow)))
	}
}

// A clone holds all the state holds and shares none of it: the ledger keeps
// one while its caller changes the other. Every field has a value here, so a
// field Clone leaves behind is a difference.
func TestCloneHoldsEveryFieldAndSharesNone(t *testing.T) {
	ref := revier.TargetRef{Host: "gnome", ID: "7"}
	s := &state.State{}
	s.Attach("p", ref)
	s.Bind("p", "editor", ref)
	s.Launched("p", "home", "", time.Now())
	s.MarkShutDown(time.Now(), "s1")
	s.Unclean = &state.Unclean{At: time.Now(), Session: "s0"}
	s.SetAside(state.Launch{Project: "p", Target: "editor", At: time.Now()})
	s.RanCommand("p", "web", ref)
	s.Paused = []state.Paused{{Project: "p", Harness: "claude", Session: "c1", Ref: ref, Panel: "3"}}
	fields := reflect.ValueOf(*s)
	for i := range fields.NumField() {
		if fields.Field(i).IsZero() {
			t.Fatalf("the test gives %s no value: give it one, and copy it in Clone", fields.Type().Field(i).Name)
		}
	}

	c := s.Clone()
	if !reflect.DeepEqual(c, s) {
		t.Fatalf("clone = %+v, want %+v", c, s)
	}
	other := revier.TargetRef{Host: "gnome", ID: "9"}
	c.Attached["p"][0], c.Bound["p"]["editor"], c.Launch.Project, c.Late[0].Project, c.ShutDown.Session, c.Unclean.Session, c.LastRun.Focused, c.Paused[0].Project = other, other, "q", "q", "s2", "s9", other, "q"
	if s.Attached["p"][0] != ref || s.Bound["p"]["editor"] != ref || s.Launch.Project != "p" || s.Late[0].Project != "p" || s.ShutDown.Session != "s1" || s.Unclean.Session != "s0" || s.LastRun.Focused != ref || s.Paused[0].Project != "p" {
		t.Errorf("state = %+v, launch = %+v after its clone changed, want it as it was", s, s.Launch)
	}
}

// A launch and a landing are opens, and each ends the full shutdown on
// record, and an end with no shutdown that the start dialog set aside.
func TestAnOpenEndsTheShutdownOnRecord(t *testing.T) {
	opens := map[string]func(*state.State){
		"launch":  func(s *state.State) { s.Launched("p", "home", "", time.Now()) },
		"landing": func(s *state.State) { s.Landed("p", "home", revier.TargetRef{Host: "rt", ID: "1"}) },
	}
	for name, open := range opens {
		s := &state.State{}
		s.MarkShutDown(time.Now(), "s1")
		open(s)
		if s.ShutDown != nil {
			t.Errorf("%s: shutdown on record = %+v, want none", name, s.ShutDown)
		}
		s = &state.State{Unclean: &state.Unclean{At: time.Now(), Session: "s0"}}
		open(s)
		if s.Unclean != nil {
			t.Errorf("%s: end set aside = %+v, want none", name, s.Unclean)
		}
	}
}

// A full shutdown takes the place of an end with no shutdown set aside: the
// next surface offers what the shutdown closed.
func TestAFullShutdownEndsAnEndSetAside(t *testing.T) {
	s := &state.State{Unclean: &state.Unclean{At: time.Now(), Session: "s0"}}
	s.MarkShutDown(time.Now(), "s1")
	if s.Unclean != nil {
		t.Errorf("end set aside = %+v after a full shutdown, want none", s.Unclean)
	}
}

func TestRenameMovesEverythingRecordedUnderTheProject(t *testing.T) {
	s := &state.State{}
	ref := revier.TargetRef{Host: "gnome", ID: "7"}
	s.Attach("old", ref)
	s.Attach("other", ref)
	s.Landed("old", "editor", ref)
	s.Launched("old", "notes", "", time.Now())
	s.Launched("old", "home", "", time.Now())

	s.Rename("old", "new")

	if s.Current != "new" || s.Launch.Project != "new" || s.Late[0].Project != "new" {
		t.Errorf("current %q, launch %q, late %+v, want new", s.Current, s.Launch.Project, s.Late)
	}
	if _, ok := s.Attached["old"]; ok || len(s.Attached["new"]) != 1 || len(s.Attached["other"]) != 1 {
		t.Errorf("attached = %v, want old's moved to new and other's kept", s.Attached)
	}
	if _, ok := s.Bound["old"]; ok || s.Bound["new"]["editor"] != ref {
		t.Errorf("bound = %v, want old's moved to new", s.Bound)
	}
}

// A delete forgets everything recorded under the project, and nothing of
// another project.
func TestForgetDropsEverythingRecordedUnderTheProject(t *testing.T) {
	s := &state.State{}
	ref := revier.TargetRef{Host: "gnome", ID: "7"}
	s.Attach("old", ref)
	s.Attach("other", ref)
	s.Landed("other", "editor", ref)
	s.Landed("old", "editor", ref)
	s.Launched("old", "notes", "", time.Now())
	s.Launched("old", "home", "", time.Now())

	s.Forget("old")

	if s.Current != "" || s.Launch != nil || len(s.Late) != 0 {
		t.Errorf("current %q, launch %+v, late %+v, want none", s.Current, s.Launch, s.Late)
	}
	if _, ok := s.Attached["old"]; ok || len(s.Attached["other"]) != 1 {
		t.Errorf("attached = %v, want old's gone and other's kept", s.Attached)
	}
	if _, ok := s.Bound["old"]; ok || s.Bound["other"]["editor"] != ref {
		t.Errorf("bound = %v, want old's gone and other's kept", s.Bound)
	}
}

// A raise of an instance that was open opens nothing, so it keeps the full
// shutdown on record; an open ends it.
func TestARaiseKeepsTheShutDownAndAnOpenEndsIt(t *testing.T) {
	s := &state.State{}
	ref := revier.TargetRef{Host: "gnome", ID: "7"}
	s.MarkShutDown(time.Now(), "s1")

	s.Reached("demo", "editor", ref)
	if s.ShutDown == nil || s.Bound["demo"]["editor"] != ref || s.Current != "demo" {
		t.Errorf("after a raise: shutdown %+v, bound %v, current %q; want the shutdown kept and the editor bound", s.ShutDown, s.Bound, s.Current)
	}
	s.Landed("demo", "editor", ref)
	if s.ShutDown != nil {
		t.Errorf("after an open: shutdown = %+v, want none", s.ShutDown)
	}
}

// Window ids do not survive an application restart, so a stale attachment must
// be dropped rather than pointing at whatever now holds that id.
func TestPruneDropsDeadRefs(t *testing.T) {
	s := &state.State{}
	live := revier.TargetRef{Host: "gnome", ID: "7"}
	dead := revier.TargetRef{Host: "gnome", ID: "9"}
	s.Attach("p", live)
	s.Attach("p", dead)
	s.Attach("q", dead)

	s.Prune([]string{"gnome"}, []revier.Instance{{Ref: live}}, s)

	if len(s.Attached["p"]) != 1 || s.Attached["p"][0].ID != "7" {
		t.Errorf("p = %+v, want only the live ref", s.Attached["p"])
	}
	if _, ok := s.Attached["q"]; ok {
		t.Error("q had only dead refs and should have been removed")
	}
}

// A survey that did not list a host says nothing about its windows. A TUI
// started where the window host does not probe must not throw away every
// attachment and binding made on it.
func TestPruneKeepsRefsOnHostsItDidNotAsk(t *testing.T) {
	s := &state.State{}
	window := revier.TargetRef{Host: "gnome", ID: "7"}
	s.Attach("p", window)
	s.Bind("p", "editor", window)

	if len(s.Prune([]string{"hc"}, nil, s)) > 0 {
		t.Error("Prune reported a change for refs on a host it did not ask")
	}
	if len(s.Attached["p"]) != 1 || s.Bound["p"]["editor"] != window {
		t.Errorf("state = %+v, want the gnome refs kept", s)
	}
}

// A survey lists what was there when it started. A binding written while it
// was listing may be to a window that opened after the listing, and dropping
// it would cost the target the window it just landed on.
func TestPruneKeepsRefsWrittenAfterTheSurveyStarted(t *testing.T) {
	before := &state.State{}
	old := revier.TargetRef{Host: "gnome", ID: "7"}
	before.Bind("p", "home", old)

	now := &state.State{}
	fresh := revier.TargetRef{Host: "gnome", ID: "9"}
	now.Bind("p", "home", old)
	now.Bind("p", "editor", fresh)
	now.Attach("p", fresh)

	dropped := now.Prune([]string{"gnome"}, nil, before)

	if _, ok := now.Bound["p"]["home"]; ok {
		t.Error("home's window was there to be listed and was not; want its binding dropped")
	}
	if !slices.Equal(dropped, []state.Dropped{{Project: "p", Target: "home", Ref: old}}) {
		t.Errorf("dropped %v, want only home's binding", dropped)
	}
	if now.Bound["p"]["editor"] != fresh || len(now.Attached["p"]) != 1 {
		t.Errorf("state = %+v, want the refs written after the survey started kept", now)
	}
}

func TestRootHonoursOverride(t *testing.T) {
	t.Setenv("REVIER_STATE_HOME", "/tmp/scratch-state")
	got, err := state.Root()
	if err != nil {
		t.Fatal(err)
	}
	if got != "/tmp/scratch-state" {
		t.Errorf("Root = %q", got)
	}
}

// The launch record crosses processes: written by revier go, read by the TUI.
func TestLaunchRoundTrip(t *testing.T) {
	root := t.TempDir()
	at := time.Now().Truncate(time.Second)
	s := &state.State{Launch: &state.Launch{Project: "revier", At: at}}
	if err := s.Save(root); err != nil {
		t.Fatal(err)
	}
	got, err := state.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got.Launch == nil || got.Launch.Project != "revier" || !got.Launch.At.Equal(at) {
		t.Errorf("launch = %+v", got.Launch)
	}
}
