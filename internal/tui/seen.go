package tui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/app"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/pkg/revier"
)

// What the surface last saw: while it runs, it keeps what its surveys find
// open as one session file outside the saved ones, so an end with no
// shutdown - a killed terminal, a power loss - still leaves a restore point.
// Neither a save on SIGHUP, which a SIGKILL never sends, nor a replay of the
// state record takes the place of this file.

// recoveredMsg is the check for an end with no shutdown, answered: the
// session to offer when ok, and when what was last seen last changed.
type recoveredMsg struct {
	offer session.Session
	at    time.Time
	ok    bool
	err   error
}

// observe is what the surface does with each survey it shows: the survey of
// this machine, or answered, the answers of the linked hosts a round asked.
// It records what the survey saw in the state record (decisions/0151),
// and keeps it as what the surface last saw (keepSeen). Both are written by
// the command it returns, never in Update.
func (m *Model) observe(answered *core.RemoteAnswers) tea.Cmd {
	return tea.Batch(m.recordSaw(answered), m.keepSeen(answered == nil))
}

// recordSaw is the state record's lines of a survey: what changed since the
// surface's last survey of each scope it saw, which the record works out.
// The surface is the one caller of the ledger's Saw. A hidden popup writes the
// lines of a survey or a round already out at the hide, then none until its
// next raise; a launch coming up keeps this machine's survey going, and no
// round to a linked host. A change made meanwhile carries the time of the
// next survey of its scope after the raise.
func (m Model) recordSaw(answered *core.RemoteAnswers) tea.Cmd {
	var saw []record.Seen
	if answered == nil {
		saw = []record.Seen{m.core.SeenHere(m.local, m.attached)}
	} else {
		saw = m.core.SeenThere(m.core.Lay(m.local, *answered))
	}
	l := m.core.Ledger
	return func() tea.Msg {
		l.Saw(saw...)
		return nil
	}
}

// keepSeen keeps what the survey saw as what the surface last saw. The first
// survey in which every host here listed checks whether revier ended without
// a shutdown, before anything is written over what was last seen. After that
// it keeps what the survey saw, unless a walk runs, a full shutdown is on
// record, or the core's KeepSeen keeps nothing. surveyed is false for the
// answers of a linked host.
func (m *Model) keepSeen(surveyed bool) tea.Cmd {
	if !m.recovered {
		if m.checking || len(m.local.Failed) > 0 {
			return nil
		}
		m.checking = true
		return m.recover()
	}
	if m.walking() || m.onRecord {
		return nil
	}
	s, ok, held := m.core.KeepSeen(m.local, m.answers, m.seen, m.shrink, surveyed)
	m.shrink = held
	if !ok {
		return nil
	}
	s.At = m.now()
	m.seen = s
	root := m.stateRoot
	return func() tea.Msg {
		err := session.SaveSeen(root, s)
		// A write that fails writes one WARN "session seen" with err and path,
		// $STATE/seen.toml. A run of failures writes one line per distinct err, and
		// the next write that succeeds writes "session seen: recovered".
		logging.Repeat("session seen", "session seen", err, "path", session.SeenPath(root))
		return nil
	}
}

// recover asks whether revier ended without a shutdown, on the survey the
// surface has.
func (m Model) recover() tea.Cmd {
	c, root, r := m.core, m.stateRoot, m.local
	return func() tea.Msg {
		offer, at, ok, err := app.Recover(c, root, r)
		return recoveredMsg{offer: offer, at: at, ok: ok, err: err}
	}
}

// takeRecovered takes the check's answer: what was last seen is written from
// now on, and an end that lost something is offered on the start dialog
// once the surface is plain. What was last seen is written again whole, since
// the check may have taken the file. A check that failed is asked again at
// the next survey, and nothing is written until one answers: a write would
// replace what the end before left with what is open now.
func (m *Model) takeRecovered(msg recoveredMsg) {
	m.checking = false
	// A check that fails writes one WARN "unclean end" with err alone per
	// distinct err of a run of failures, and the next check that answers writes
	// "unclean end: recovered". The line of an end found is app.Recover's.
	logging.Repeat("unclean end", "unclean end", msg.err)
	if msg.err != nil {
		return
	}
	m.recovered, m.seen = true, session.Session{}
	// Another machine's desktop shows this surface at each switch, which is no
	// start of a day: with something open here the offer is left out.
	if msg.ok && (m.leaves == nil || !slices.ContainsFunc(m.views, revier.ProjectView.Held)) {
		m.uncleanOffer = &resumeScreen{at: msg.at, session: msg.offer, unclean: true}
		m.offerUnclean()
	}
}

// offerUnclean puts the dialog after an end with no shutdown up once the
// surface is plain. A screen, a query, a question or a walk the user is in
// holds it back, not away: the next state read offers it again.
func (m *Model) offerUnclean() {
	if m.uncleanOffer != nil && m.plain() {
		*m.resume, m.screen = *m.uncleanOffer, m.resume
		m.uncleanOffer = nil
	}
}
