package tui

import (
	"slices"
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
	if _, after, again := s.surveyAnswered(claiming, nil, time.Time{}); !again || after != want {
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
			if _, _, again := s.surveyAnswered(false, nil, time.Time{}); again {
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
		"at the answer": func(s *schedule) { s.ticked(s.chain, false); s.hide(); s.surveyAnswered(false, nil, time.Time{}) },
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

// scheduleStart is the clock's time at the first survey of a rounds test.
var scheduleStart = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

// asks checks which of hosts the answer of a survey at scheduleStart+at asks.
func asks(t *testing.T, s *schedule, at time.Duration, hosts []string, want ...string) {
	t.Helper()
	if got, _, _ := s.surveyAnswered(false, hosts, scheduleStart.Add(at)); !slices.Equal(got, want) {
		t.Fatalf("the survey at %v asked %v, want %v", at, got, want)
	}
}

// A linked host is asked at the first survey, and again once its gap has
// passed since the start of its last round.
func TestAHostIsDueOnceItsGapHasPassed(t *testing.T) {
	s, near := newSchedule(time.Second), []string{"near"}
	asks(t, &s, 0, near, "near")
	s.roundEnded(near, false, scheduleStart.Add(3*time.Second))
	asks(t, &s, remoteGap-time.Second, near)
	asks(t, &s, remoteGap, near, "near")
}

// Each host has a round of its own: the one that is still asked is not asked
// again, however long it takes, and holds no other up. The hosts come in the
// order they were given.
func TestAHostStillAskedHoldsNoOtherUp(t *testing.T) {
	s, hosts := newSchedule(time.Second), []string{"slow", "near", "far"}
	asks(t, &s, 0, hosts, "slow", "near", "far")
	s.roundEnded([]string{"near"}, false, scheduleStart.Add(time.Second))
	s.roundEnded([]string{"far"}, false, scheduleStart.Add(time.Second))
	asks(t, &s, time.Hour, hosts, "near", "far")
	s.roundEnded([]string{"slow"}, false, scheduleStart.Add(time.Hour))
	asks(t, &s, time.Hour+time.Second, hosts, "slow")
}

// Each round in a row a host gives no answer to doubles its gap, up to a
// minute, and one answer brings the gap back.
func TestAHostThatGivesNoAnswerWaitsLonger(t *testing.T) {
	s, near := newSchedule(time.Second), []string{"near"}
	var at time.Duration
	asks(t, &s, at, near, "near")
	for _, gap := range []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second, time.Minute, time.Minute, time.Minute} {
		s.roundEnded(near, true, scheduleStart.Add(at))
		asks(t, &s, at+gap-time.Second, near)
		at += gap
		asks(t, &s, at, near, "near")
	}
	s.roundEnded(near, false, scheduleStart.Add(at))
	asks(t, &s, at+remoteGap, near, "near")
}

// The gap of a round that failed counts from its start, as that of one that
// answered does, not from the failure.
func TestTheGapOfAFailedRoundCountsFromItsStart(t *testing.T) {
	s, near := newSchedule(time.Second), []string{"near"}
	asks(t, &s, 0, near, "near")
	s.roundEnded(near, true, scheduleStart.Add(8*time.Second))
	asks(t, &s, 9*time.Second, near)
	asks(t, &s, 10*time.Second, near, "near")
}

// A host that is gone for hours keeps the longest gap.
func TestAHostGoneForLongKeepsTheLongestGap(t *testing.T) {
	s, near := newSchedule(time.Second), []string{"near"}
	for i := range 100 {
		at := time.Duration(i) * remoteGapMost
		asks(t, &s, at, near, "near")
		s.roundEnded(near, true, scheduleStart.Add(at))
		if i >= 3 {
			asks(t, &s, at+remoteGapMost-time.Second, near)
		}
	}
}

// A press, a raise and a focus regained ask the hosts that answered at the
// next survey. A host that gave no answer keeps its gap.
func TestAPressAsksTheHostsThatAnsweredAgain(t *testing.T) {
	hosts := []string{"near", "gone"}
	for name, event := range map[string]func(*schedule){
		"press":          (*schedule).askAgain,
		"raise":          func(s *schedule) { s.hide(); s.focus() },
		"focus regained": func(s *schedule) { s.blur(); s.focus() },
	} {
		t.Run(name, func(t *testing.T) {
			s := newSchedule(time.Second)
			asks(t, &s, 0, hosts, hosts...)
			s.roundEnded([]string{"near"}, false, scheduleStart)
			s.roundEnded([]string{"gone"}, true, scheduleStart)
			event(&s)
			asks(t, &s, time.Second, hosts, "near")
		})
	}
	t.Run("a focus report with the focus", func(t *testing.T) {
		s := newSchedule(time.Second)
		asks(t, &s, 0, hosts, hosts...)
		s.roundEnded(hosts, false, scheduleStart)
		s.focus()
		asks(t, &s, time.Second, hosts)
	})
}

// A press while a round runs starts no second one. A round that then answers
// leaves the host to the next survey; one that fails counts the gap from the
// failure.
func TestAPressWhileARoundRuns(t *testing.T) {
	near := []string{"near"}
	pressed := func(t *testing.T) schedule {
		s := newSchedule(time.Second)
		asks(t, &s, 0, near, "near")
		s.askAgain()
		asks(t, &s, time.Second, near)
		return s
	}
	t.Run("that answers", func(t *testing.T) {
		s := pressed(t)
		s.roundEnded(near, false, scheduleStart.Add(2*time.Second))
		asks(t, &s, 3*time.Second, near, "near")
	})
	t.Run("that fails", func(t *testing.T) {
		s := pressed(t)
		s.roundEnded(near, true, scheduleStart.Add(8*time.Second))
		asks(t, &s, 17*time.Second, near)
		asks(t, &s, 18*time.Second, near, "near")
	})
}

// Hidden, no host is asked, also while a launch keeps the chain; the survey of
// the raise asks them.
func TestAHiddenScheduleAsksNoHost(t *testing.T) {
	s, near := newSchedule(time.Second), []string{"near"}
	s.hide()
	for _, claiming := range []bool{true, false} {
		ask, _, again := s.surveyAnswered(claiming, near, scheduleStart)
		if len(ask) != 0 || again != claiming {
			t.Errorf("claiming %v: asked %v, again %v; want no host asked", claiming, ask, again)
		}
	}
	s.focus()
	s.filesRead()
	asks(t, &s, time.Second, near, "near")
}

// The model is copied on every message, so an event on one copy leaves what
// another holds.
func TestAnEventLeavesACopyOfTheSchedule(t *testing.T) {
	s, hosts := newSchedule(time.Second), []string{"near", "gone"}
	asks(t, &s, 0, hosts, hosts...)
	s.roundEnded([]string{"gone"}, true, scheduleStart)
	was := s
	s.roundEnded([]string{"gone", "near"}, true, scheduleStart)
	s.roundEnded([]string{"near"}, false, scheduleStart)
	s.askAgain()
	asks(t, &s, time.Hour, hosts, hosts...)
	if !slices.Equal(was.polling, []string{"near"}) {
		t.Errorf("the copy's rounds that run = %v, want near alone", was.polling)
	}
	if was.failed["gone"] != 1 || len(was.failed) != 1 {
		t.Errorf("the copy's failures = %v, want one of gone", was.failed)
	}
	if got := was.rounds["near"]; !got.Equal(scheduleStart) {
		t.Errorf("the copy's round of near started at %v, want %v", got, scheduleStart)
	}
}

// A round that starts on one copy of the schedule is not in another, neither
// its time nor that it runs, also when two copies start one each.
func TestARoundStartsOnOneCopyOfTheSchedule(t *testing.T) {
	s := newSchedule(time.Second)
	asks(t, &s, 0, []string{"a", "b", "c"}, "a", "b", "c")
	s.roundEnded([]string{"c"}, false, scheduleStart)
	was, one, other := s, s, s
	asks(t, &one, time.Minute, []string{"c"}, "c")
	asks(t, &other, time.Minute, []string{"d"}, "d")
	if got := was.rounds["c"]; !got.Equal(scheduleStart) {
		t.Errorf("the copy's round of c started at %v, want %v", got, scheduleStart)
	}
	if !slices.Equal(one.polling, []string{"a", "b", "c"}) || !slices.Equal(other.polling, []string{"a", "b", "d"}) {
		t.Errorf("rounds that run = %v and %v, want c on the one and d on the other", one.polling, other.polling)
	}
}

// A pick waits for a round of every host that started since it and has ended,
// with an answer or none.
func TestOnlyARoundStartedSinceCountsAsAnAnswer(t *testing.T) {
	s, near := newSchedule(time.Second), []string{"near"}
	pick := scheduleStart.Add(time.Minute)
	holds := func(want bool, when string) {
		t.Helper()
		if got := s.answeredSince(near, pick); got != want {
			t.Errorf("%s: answeredSince = %v, want %v", when, got, want)
		}
	}
	holds(false, "never asked")
	asks(t, &s, 0, near, "near")
	s.roundEnded(near, false, pick)
	holds(false, "a round from before")
	asks(t, &s, time.Minute, near, "near")
	holds(false, "a round that runs")
	s.roundEnded(near, true, pick)
	holds(true, "a round since that failed")
	if !s.answeredSince(nil, pick) {
		t.Error("with no host it waited for one")
	}
}
