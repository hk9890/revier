package tui

import (
	"maps"
	"slices"
	"time"
)

// schedule decides when the surface surveys this machine and which linked host
// it asks. It takes what happened as events - a tick, a survey's answer, a
// host's, a hide, a blur, a focus, the files read again, a press - and each
// says what the surface does now. The surface runs the surveys, the rounds and
// the timers; the schedule draws nothing and starts nothing.
//
// The events alone write its fields. The surface reads hidden and blurred for
// what else rests while nobody looks, chain for the tick it sets, and look for
// the survey and the hide it starts.
//
// One chain runs: a survey's answer sets one tick, and the tick starts the next
// survey, so two surveys never run at once. The linked hosts are asked in
// rounds of their own, each host by itself, so one that is slow holds up
// neither the chain nor another host.
type schedule struct {
	refresh   time.Duration // the wait between two surveys while somebody looks
	hidden    bool          // the popup is off the screen; nothing surveys until it is raised, unless a launch is coming up
	blurred   bool          // the terminal said its window lost the focus; the surface refreshes slowly until it is back
	look      int           // the blurs, focuses and restores ended so far; a survey listed before the last says nothing of a hide by the desktop, and a hide started before a focus nothing of the window
	surveying bool          // a survey is out, so a focus regained starts no second one
	idle      bool          // a survey waits for the files read again: the chain ended while hidden, or a raise or a focus regained dropped its tick
	chain     int           // the number of the refresh tick that is out; an older one is dropped

	// The rounds of the linked hosts, each a new slice or map on a write: the
	// model is copied on every message, and a copy keeps what it held.
	polling []string             // the linked hosts that are being asked
	rounds  map[string]time.Time // when each linked host was last asked; one not in it is asked at the next survey
	failed  map[string]int       // the rounds in a row each linked host gave no answer to
}

// blurredRefresh is how often a surface whose window has no focus refreshes:
// nobody reads it closely, and each refresh costs every linked host a survey
// of its own. It slows and does not stop: a full stop
// leaves rows of any age on a second screen.
const blurredRefresh = 10 * time.Second

// remoteGap is the least time between the starts of two rounds to one linked
// host. Each round is a whole survey on that machine, and a surface with the
// focus refreshes every second; the rows of this machine keep that refresh. The
// timing is the surface's and not the core's: the surface is the one caller
// that asks the hosts again and again, and core.PollRemotes asks each host once
// per call, also one that gave no answer a moment ago.
const remoteGap = 5 * time.Second

// remoteGapMost bounds the gap of a host that gave no answer: each round in a
// row it fails to answer doubles the gap, up to this.
const remoteGapMost = time.Minute

// newSchedule is the schedule of a surface that starts: its first survey is
// out, because Init surveys.
func newSchedule(refresh time.Duration) schedule {
	return schedule{refresh: refresh, surveying: true}
}

// interval is how long the surface waits for its next refresh: the refresh
// with the focus, longer without it. A launch still coming up (claiming) keeps
// the refresh, because the survey is what claims its window.
func (s *schedule) interval(claiming bool) time.Duration {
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
	s.surveying = true
	return true
}

// surveyAnswered is a survey's answer at now, on a surface with these linked
// hosts. It names the hosts to ask now, each in a round of its own, and says
// how long after it the next tick comes, under the number in chain; again is
// false where the chain ends. Hidden, it asks no host, also while a launch
// keeps the chain: nobody reads the answer.
func (s *schedule) surveyAnswered(claiming bool, hosts []string, now time.Time) (ask []string, after time.Duration, again bool) {
	s.surveying = false
	if s.rests(claiming) {
		s.idle = true
		return nil, 0, false
	}
	if !s.hidden {
		for _, host := range hosts {
			if !slices.Contains(s.polling, host) && s.due(host, now) {
				ask = append(ask, host)
				s.startRound(host, now)
			}
		}
		s.polling = slices.Concat(s.polling, ask)
	}
	s.chain++
	return ask, s.interval(claiming), true
}

// rests reports that the chain ends: hidden, nobody reads the answer, and with
// it end the rounds of the linked hosts that a survey starts: a round trip to each
// of them a second is for nothing. A launch still coming up keeps the chain
// until its window is claimed or the launch expires, since the survey is what
// claims it. The raise starts the chain again.
//
// A failure that recovers while the popup is hidden writes its
// "<msg>: recovered" line (logging.Repeat) at the next call that succeeds. A
// round or a survey already out at the hide can write it while hidden; once
// the chain ended, the next comes at the raise.
func (s *schedule) rests(claiming bool) bool {
	return s.hidden && !claiming
}

// surveyNow asks for a survey at once, since the rows are out of date. It
// reports whether to start one: a survey that is out answers soon enough, and
// its answer starts the next tick. A tick that is out is dropped.
func (s *schedule) surveyNow() bool {
	if s.surveying {
		return false
	}
	s.chain++
	s.surveying = true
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
// one. The next survey also asks the linked hosts that answered their last
// round (askAgain). A focus report on a surface that has the focus asks for nothing.
func (s *schedule) focus() (raised, aged bool) {
	raised, aged = s.hidden, s.hidden || s.blurred
	s.hidden, s.blurred = false, false
	s.look++
	if !aged {
		return false, false
	}
	s.askAgain()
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

// focusedSince reports that the focus came back to the surface after look: a
// hide that started then says nothing of the window now.
func (s *schedule) focusedSince(look int) bool {
	return !s.blurred && look != s.look
}

// tellsOfHide reports whether a survey that started at look can say that the
// desktop hid the popup: it was listed since the last blur, focus or end of a
// restore, and the popup has no focus.
func (s *schedule) tellsOfHide(look int) bool {
	return s.blurred && look == s.look
}

// due reports a linked host whose next round may start now.
func (s *schedule) due(host string, now time.Time) bool {
	at, ok := s.rounds[host]
	if !ok {
		return true
	}
	gap := remoteGap << min(s.failed[host], 4)
	return now.Sub(at) >= min(gap, remoteGapMost)
}

// startRound records at as the start of host's round, the time its gap counts
// from.
func (s *schedule) startRound(host string, at time.Time) {
	s.rounds = maps.Clone(s.rounds)
	if s.rounds == nil {
		s.rounds = map[string]time.Time{}
	}
	s.rounds[host] = at
}

// roundEnded is the end at now of the round that asked hosts, which failed
// when they gave no answer.
func (s *schedule) roundEnded(hosts []string, failed bool, now time.Time) {
	s.polling = slices.DeleteFunc(slices.Clone(s.polling), func(host string) bool { return slices.Contains(hosts, host) })
	s.failed = maps.Clone(s.failed)
	for _, host := range hosts {
		if !failed {
			delete(s.failed, host)
			continue
		}
		if s.failed == nil {
			s.failed = map[string]int{}
		}
		s.failed[host]++
		// A press or a refocus while the round ran forgot when it
		// started. A host that gave no answer still waits its gap,
		// counted here from the failure.
		if _, ok := s.rounds[host]; !ok {
			s.startRound(host, now)
		}
	}
}

// askAgain is a press that may have changed something on a linked host, or a
// pick. The next survey asks each linked host that answered its last
// round, whatever its gap. A host that gave no answer keeps its gap, so a
// press or a refocus does not wait on it again.
func (s *schedule) askAgain() {
	s.rounds = maps.Clone(s.rounds)
	maps.DeleteFunc(s.rounds, func(host string, _ time.Time) bool { return s.failed[host] == 0 })
}

// answeredSince reports that each of hosts was asked a round at or after t and
// has answered, or failed: an answer from before t cannot hold an agent that
// started since.
func (s *schedule) answeredSince(hosts []string, t time.Time) bool {
	for _, host := range hosts {
		at, asked := s.rounds[host]
		if !asked || at.Before(t) || slices.Contains(s.polling, host) {
			return false
		}
	}
	return true
}
