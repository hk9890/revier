package tui

import (
	"testing"
	"time"
)

// surveyed is a schedule whose first survey answered, so its tick is out.
func surveyed(t *testing.T) schedule {
	t.Helper()
	s := newSchedule(time.Second)
	waits(t, &s, false, time.Second)
	return s
}

// waits checks that the answer of the survey that is out sets a tick after
// want.
func waits(t *testing.T, s *schedule, claiming bool, want time.Duration) {
	t.Helper()
	if after, again := s.surveyAnswered(claiming); !again || after != want {
		t.Fatalf("the answer set a tick after %v, %v; want one after %v", after, again, want)
	}
}

// A tick starts a survey, and its answer sets the next tick at the refresh.
func TestAScheduleSurveysAtEachTick(t *testing.T) {
	s := surveyed(t)
	for range 3 {
		if !s.ticked(s.chain, false) {
			t.Fatal("the tick that was out started no survey")
		}
		waits(t, &s, false, time.Second)
	}
}

// The first survey is out from the start, so nothing starts one beside it.
func TestAScheduleStartsWithItsSurveyOut(t *testing.T) {
	s := newSchedule(time.Second)
	if s.surveyNow() {
		t.Error("a second survey started beside the first")
	}
}

// Without the focus the refresh is slow; a launch coming up keeps it fast,
// since the survey claims the launch's window.
func TestAScheduleRefreshesSlowlyWithoutTheFocus(t *testing.T) {
	for name, c := range map[string]struct {
		blurred, claiming bool
		want              time.Duration
	}{
		"focus":                    {want: time.Second},
		"focus, launch coming up":  {claiming: true, want: time.Second},
		"blurred":                  {blurred: true, want: blurredRefresh},
		"blurred, launch comes up": {blurred: true, claiming: true, want: time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			s := surveyed(t)
			if c.blurred {
				s.blur()
			}
			s.ticked(s.chain, c.claiming)
			waits(t, &s, c.claiming, c.want)
		})
	}
}

// A blur changes the wait after the next answer, not the tick that is out.
func TestABlurKeepsTheTickThatIsOut(t *testing.T) {
	s := surveyed(t)
	out := s.chain
	s.blur()
	if !s.ticked(out, false) {
		t.Error("the tick set before the blur started no survey")
	}
}

// Hidden, the chain ends at its next tick or at the answer that is out, and
// the raise starts it once the files are read, one time.
func TestAHiddenScheduleRestsUntilTheRaise(t *testing.T) {
	for name, end := range map[string]func(t *testing.T, s *schedule){
		"at the tick": func(t *testing.T, s *schedule) {
			s.hide()
			if s.ticked(s.chain, false) {
				t.Fatal("a tick surveyed while hidden")
			}
		},
		"at the answer": func(t *testing.T, s *schedule) {
			s.ticked(s.chain, false)
			s.hide()
			if _, again := s.surveyAnswered(false); again {
				t.Fatal("an answer set a tick while hidden")
			}
		},
		"with the tick still out": func(_ *testing.T, s *schedule) { s.hide() },
	} {
		t.Run(name, func(t *testing.T) {
			s := surveyed(t)
			end(t, &s)
			out := s.chain
			if raised, aged := s.focus(); !raised || !aged {
				t.Fatalf("focus = %v, %v; want a raise that reads the files", raised, aged)
			}
			if s.ticked(out, false) {
				t.Error("a tick from before the raise surveyed")
			}
			if !s.filesRead() {
				t.Fatal("the files read on the raise started no survey")
			}
			if s.filesRead() {
				t.Error("the files read once more started a second survey")
			}
			waits(t, &s, false, time.Second)
		})
	}
}

// A chain that ended while hidden, at a tick or at an answer, takes the files
// read then as its survey's start: the assistant can end while the popup is
// hidden. That survey is one: nothing starts beside it, and files read after
// its answer start none.
func TestFilesReadWhileHiddenSurveyAChainThatEnded(t *testing.T) {
	for name, end := range map[string]func(*schedule){
		"at the tick":   func(s *schedule) { s.hide(); s.ticked(s.chain, false) },
		"at the answer": func(s *schedule) { s.ticked(s.chain, false); s.hide(); s.surveyAnswered(false) },
	} {
		t.Run(name, func(t *testing.T) {
			s := surveyed(t)
			end(&s)
			if !s.filesRead() {
				t.Fatal("the files read started no survey")
			}
			if s.surveyNow() {
				t.Error("a second survey started beside the one of the files read")
			}
			waits(t, &s, true, time.Second)
			if s.filesRead() {
				t.Error("files read with the chain running started a survey")
			}
		})
	}
}

// A launch coming up keeps the chain while hidden, until it is claimed or
// expires.
func TestALaunchKeepsAHiddenSchedule(t *testing.T) {
	s := surveyed(t)
	s.hide()
	if !s.ticked(s.chain, true) {
		t.Fatal("the tick surveyed nothing with a launch coming up")
	}
	waits(t, &s, true, time.Second)
	if s.ticked(s.chain, false) {
		t.Error("the tick after the launch ended surveyed")
	}
}

// The focus regained drops the slow tick and surveys once the files are read.
func TestTheFocusRegainedReplacesTheTick(t *testing.T) {
	s := surveyed(t)
	s.blur()
	s.ticked(s.chain, false)
	waits(t, &s, false, blurredRefresh)
	slow := s.chain
	if raised, aged := s.focus(); raised || !aged {
		t.Fatalf("focus = %v, %v; want a focus regained that is no raise", raised, aged)
	}
	if s.ticked(slow, false) {
		t.Error("the slow tick surveyed after the focus came back")
	}
	if !s.filesRead() {
		t.Fatal("the files read started no survey")
	}
	waits(t, &s, false, time.Second)
}

// With a survey out, the focus regained, a raise and a survey at once start no
// second one: the answer goes on with the chain.
func TestNoSurveyStartsBesideTheOneThatIsOut(t *testing.T) {
	for name, away := range map[string]func(*schedule){
		"focus regained": (*schedule).blur,
		"raise":          (*schedule).hide,
	} {
		t.Run(name, func(t *testing.T) {
			s := surveyed(t)
			s.ticked(s.chain, false)
			away(&s)
			s.focus()
			if s.filesRead() {
				t.Error("the files read started a second survey")
			}
			if s.surveyNow() {
				t.Error("a survey at once started a second one")
			}
			waits(t, &s, false, time.Second)
		})
	}
}

// The survey that is out at a focus regained stands for the one of the files:
// files read only after its answer start none, and its tick stands.
func TestTheSurveyOutAtAFocusStandsForTheFiles(t *testing.T) {
	s := surveyed(t)
	s.ticked(s.chain, false)
	s.blur()
	s.focus()
	waits(t, &s, false, time.Second)
	if s.filesRead() {
		t.Error("the files read started a survey beside the tick")
	}
	if !s.ticked(s.chain, false) {
		t.Error("the tick that was out was dropped")
	}
}

// A focus report on a surface that has the focus asks for nothing, and the
// tick that is out stands.
func TestAFocusReportWithTheFocusAsksForNothing(t *testing.T) {
	s := surveyed(t)
	if raised, aged := s.focus(); raised || aged {
		t.Errorf("focus = %v, %v; want neither", raised, aged)
	}
	if s.filesRead() {
		t.Error("files read with the chain running started a survey")
	}
	if !s.ticked(s.chain, false) {
		t.Error("the tick that was out was dropped")
	}
}

// A survey at once drops the tick that is out, so one chain runs.
func TestASurveyAtOnceReplacesTheTick(t *testing.T) {
	s := surveyed(t)
	out := s.chain
	if !s.surveyNow() {
		t.Fatal("no survey started with none out")
	}
	if s.ticked(out, false) {
		t.Error("the tick that was out surveyed too")
	}
	if s.surveyNow() {
		t.Error("a second survey started beside the first")
	}
}

// Only a survey that started since the last blur, focus or end of a restore,
// with the focus away, can say that the desktop hid the popup.
func TestOnlyASurveySinceTheBlurTellsOfAHide(t *testing.T) {
	s := surveyed(t)
	if s.tellsOfHide(s.look) {
		t.Error("a survey told of a hide with the focus here")
	}
	before := s.look
	s.blur()
	if s.tellsOfHide(before) {
		t.Error("a survey from before the blur told of a hide")
	}
	if !s.tellsOfHide(s.look) {
		t.Error("a survey since the blur told of no hide")
	}
	first := s.look
	s.focus()
	s.blur()
	if s.tellsOfHide(first) {
		t.Error("a survey from an earlier blur told of a hide")
	}
	before = s.look
	s.restoreEnded()
	if s.tellsOfHide(before) {
		t.Error("a survey from before the restore's end told of a hide")
	}
}

// A survey owed to the end of a restore starts at once, or right after the one
// that was out as the restore ended, also while the popup is hidden. The chain
// rests again after it.
func TestASurveyOwedRunsWhileHidden(t *testing.T) {
	s := newSchedule(time.Second)
	s.hide()
	if s.owe() {
		t.Error("a second survey started beside the one that is out")
	}
	after, again := s.surveyAnswered(false)
	if after != 0 || !again || !s.ticked(s.chain, false) {
		t.Errorf("after the survey that was out: wait %v, again %v; want the one owed at once", after, again)
	}
	if _, again = s.surveyAnswered(false); again {
		t.Error("the chain goes on while hidden once nothing is owed")
	}
	if !s.owe() {
		t.Error("with no survey out, the one owed did not start")
	}
}
