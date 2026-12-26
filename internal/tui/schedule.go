package tui

import "time"

// schedule decides when the surface surveys. It takes what happened as events -
// a tick, a survey's answer, a hide, a blur, a focus, the files read again, a
// press - and each says what the surface does now. The surface runs the surveys
// and the timers; the schedule draws nothing and starts nothing.
//
// The events alone write its fields. The surface reads hidden and blurred for
// what else rests while nobody looks, chain for the tick it sets, look for the
// survey it starts, and focuses for the hide it starts.
//
// One chain runs: a survey's answer sets one tick, and the tick starts the next
// survey, so two surveys never run at once.
type schedule struct {
	refresh   time.Duration // the wait between two surveys while somebody looks
	hidden    bool          // the popup is off the screen; nothing surveys until it is raised, unless a launch is coming up
	blurred   bool          // the terminal said its window lost the focus; the surface refreshes slowly until it is back
	look      int           // the blurs, focuses and restores ended so far; a survey listed before the last says nothing of a hide by the desktop
	focuses   int           // the focus reports so far; a hide started before the last says nothing of the window now
	surveying bool          // a survey is out, so a focus regained starts no second one
	idle      bool          // a survey waits for the files read again: the chain ended while hidden, or a raise or a focus regained dropped its tick
	chain     int           // the number of the refresh tick that is out; an older one is dropped
	owed      bool          // a survey that starts from now on is waited for: the chain goes on for it at once, also while hidden
}

// blurredRefresh is how often a surface whose window has no focus refreshes:
// nobody reads it closely. It slows and does not stop: a full stop
// leaves rows of any age on a second screen.
const blurredRefresh = 10 * time.Second

// newSchedule is the schedule of a surface that starts: its first survey is
// out, because Init surveys.
func newSchedule(refresh time.Duration) schedule {
	return schedule{refresh: refresh, surveying: true}
}

// interval is how long the surface waits for its next refresh: the refresh
// with the focus, longer without it, and none for a survey owed. A launch
// still coming up (claiming) keeps the refresh, because the survey is what claims
// its window.
func (s *schedule) interval(claiming bool) time.Duration {
	if s.owed {
		return 0
	}
	if s.blurred && !claiming {
		return blurredRefresh
	}
	return s.refresh
}

// ticked is a tick of number chain. It reports whether to survey now: a tick
// that a survey at once replaced is dropped, and the chain ends while hidden.
func (s *schedule) ticked(chain int, claiming bool) bool {
	if chain != s.chain {
		return false
	}
	if s.rests(claiming) {
		s.idle = true
		return false
	}
	s.surveying, s.owed = true, false
	return true
}

// surveyAnswered is a survey's answer. It says how long after it the next tick
// comes, under the number in chain; again is false where the chain ends.
func (s *schedule) surveyAnswered(claiming bool) (after time.Duration, again bool) {
	s.surveying = false
	if s.rests(claiming) {
		s.idle = true
		return 0, false
	}
	s.chain++
	return s.interval(claiming), true
}

// rests reports that the chain ends: hidden, nobody reads the answer. A launch
// still coming up keeps the chain until its window is claimed or the launch
// expires, since the survey is what claims it. The raise starts the chain
// again.
//
// A failure that recovers while the popup is hidden writes its
// "<msg>: recovered" line (logging.Repeat) at the next call that succeeds. A
// survey already out at the hide can write it while hidden; once
// the chain ended, the next comes at the raise.
func (s *schedule) rests(claiming bool) bool {
	return s.hidden && !claiming && !s.owed
}

// surveyNow asks for a survey at once, since the rows are out of date. It
// reports whether to start one: a survey that is out answers soon enough, and
// its answer starts the next tick. A tick that is out is dropped.
func (s *schedule) surveyNow() bool {
	if s.surveying {
		return false
	}
	s.chain++
	s.surveying, s.owed = true, false
	return true
}

// hide is the popup's window off the screen, by Esc, a go or the desktop: the
// raise that follows is one, whichever hid it. The chain ends at its next tick
// or answer.
func (s *schedule) hide() {
	s.hidden = true
}

// blur is the focus lost: the surface refreshes slowly until it is back. The
// tick that is out comes as it was set.
func (s *schedule) blur() {
	s.blurred = true
	s.look++
}

// focus is the focus on the surface. raised is a hidden popup's raise. aged is
// a raise, or a focus regained: the rows aged while nobody looked, so the
// surface reads the files again and then surveys (filesRead). A tick still out
// was set while nobody looked, up to the slow refresh away: it is dropped, and
// the files read again survey instead. A survey that is out stands for that
// one. A focus report on a surface that has the focus asks for nothing.
func (s *schedule) focus() (raised, aged bool) {
	raised, aged = s.hidden, s.hidden || s.blurred
	s.hidden, s.blurred = false, false
	s.look++
	s.focuses++
	if !aged {
		return false, false
	}
	if !s.surveying {
		s.chain++
		s.idle = true
	}
	return raised, true
}

// filesRead is the project files read again. It reports whether to survey now:
// a survey that waited for the files runs on what they say.
func (s *schedule) filesRead() bool {
	if !s.idle {
		return false
	}
	s.idle = false
	return s.surveyNow()
}

// restoreEnded is the end of a restore, whose windows came up over the popup:
// a survey that listed it minimized then is no hide by the desktop.
func (s *schedule) restoreEnded() {
	s.look++
}

// owe asks for a survey that starts from now on, also while hidden. It reports
// whether to start it now: one that is out started too early, and its answer is
// followed by the one owed.
func (s *schedule) owe() bool {
	s.owed = true
	return s.surveyNow()
}

// tellsOfHide reports whether a survey that started at look can say that the
// desktop hid the popup: it was listed since the last blur, focus or end of a
// restore, and the popup has no focus.
func (s *schedule) tellsOfHide(look int) bool {
	return s.blurred && look == s.look
}
