package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/record"
	"github.com/hk9890/revier/internal/session"
	"github.com/hk9890/revier/internal/state"
)

// ErrNothingOpen is a save with no project open in the runtime, which is a
// normal outcome and not a failure. An empty session is refused because it would become
// the newest, the one a plain restore opens: the save made before a reboot
// would lose to one made after it.
var ErrNothingOpen = errors.New("nothing is open to save; no session saved")

// SaveSession records what r found open under stateRoot, named name and
// stamped at, and returns the session as stored, the file it wrote, and what
// the save could not record. It refuses with ErrNothingOpen when no project
// is open, and fails when the runtime did not answer r: what is open is then not
// known. The command and the surface both save through here, so the
// refusal and what is logged are decided once.
func SaveSession(ctx context.Context, c *core.Core, stateRoot string, r core.Report, name string, at time.Time) (session.Session, string, core.SessionGaps, error) {
	if err := c.RuntimeErr(r); err != nil {
		return session.Session{}, "", core.SessionGaps{}, fmt.Errorf("no session saved: %w", err)
	}
	s, gaps := c.Session(ctx, r)
	if len(s.Projects) == 0 {
		return session.Session{}, "", gaps, ErrNothingOpen
	}
	s.At, s.Name, s.Reason = at, name, session.ReasonSaved
	stored, path, err := store(c, stateRoot, r, s, gaps)
	if err == nil {
		// The save is newer word on what is open than an end with no
		// shutdown set aside, so that end is no longer offered.
		c.Ledger.Update(func(st *state.State) bool {
			had := st.Unclean != nil
			st.Unclean = nil
			return had
		})
	}
	return stored, path, gaps, err
}

// SaveChanged saves the session a close ends, for the given reason, unless
// the save a plain restore opens already holds the same,
// with the same unfiled marks, or nothing is open. saved is false when it wrote nothing.
//
// A caller that cancels saves nothing, and the cancel is the error: the
// agents read on a cancelled context lack their conversations, and that
// session could be the one a plain restore opens. A budget that
// runs out is no such decision, and the save names what it could not ask.
func SaveChanged(ctx context.Context, c *core.Core, stateRoot string, r core.Report, reason session.Reason, at time.Time) (stored session.Session, saved bool, gaps core.SessionGaps, err error) {
	s, gaps := c.Session(ctx, r)
	if errors.Is(ctx.Err(), context.Canceled) {
		return session.Session{}, false, gaps, ctx.Err()
	}
	if len(s.Projects) == 0 {
		return session.Session{}, false, gaps, nil
	}
	newest, err := session.Load(stateRoot, "")
	switch {
	case err == nil && newest.SameMarkedAs(s):
		return newest, false, gaps, nil
	case err != nil && !errors.Is(err, session.ErrNoSession):
		return session.Session{}, false, gaps, err
	}
	s.At, s.Reason = at, reason
	stored, _, err = store(c, stateRoot, r, s, gaps)
	if err != nil {
		return session.Session{}, false, gaps, err
	}
	return stored, true, gaps, nil
}

// store writes s and logs what it holds and what it lacks, and by its reason
// which save wrote the file. The state record has the save, failed or not,
// and what the survey r it was made from saw, so a replay at the save can say
// what it left out and why.
func store(c *core.Core, stateRoot string, r core.Report, s session.Session, gaps core.SessionGaps) (session.Session, string, error) {
	stored, path, err := session.Save(stateRoot, s)
	if err != nil {
		err = fmt.Errorf("save the session: %w", err)
		c.Ledger.Note(record.Line{Kind: record.KindSessionSaved, Reason: s.Reason}.Failed(err))
		return session.Session{}, "", err
	}
	logSaved(stored, path, gaps)
	noteSaved(c, stored, gaps)
	seen := c.SeenHere(r)
	c.Ledger.Note(record.Line{Kind: record.KindSnapshot, By: record.BySaw, Saved: stored.ID, Seen: &seen})
	return stored, path, nil
}

// noteSaved is the state record's line of a session saved: what it holds,
// and what it could not record.
func noteSaved(c *core.Core, stored session.Session, gaps core.SessionGaps) {
	c.Ledger.Note(record.Line{
		Kind: record.KindSessionSaved, Saved: stored.ID, Reason: stored.Reason, Projects: stored.Projects,
		Counts: map[string]int{
			"projects": len(stored.Projects), "targets": stored.Targets(), "conversations": stored.Conversations(),
			"unnamed": gaps.Unnamed, "in_tab": len(gaps.InTab),
		},
	})
}

// logSaved writes the "session saved" line of a save: id, name, path, the
// counts projects, targets and conversations, and the gaps unnamed_agents and
// agents_in_tab. by is the save's Reason: saved
// (by hand), shutdown, project-closed, or last-seen for what a surface last
// saw, saved after an end with no shutdown.
//
// One WARN "session save: probe could not be asked" with err follows per
// probe here that failed or answered for a number of panels other than it
// was asked, such as claude not on the PATH: its agents are saved with no
// conversation. A last-seen save has no gaps and writes none.
func logSaved(stored session.Session, path string, gaps core.SessionGaps) {
	slog.Info("session saved", "id", stored.ID, "name", stored.Name, "path", path, "by", string(stored.Reason),
		"projects", len(stored.Projects), "targets", stored.Targets(), "conversations", stored.Conversations(),
		"unnamed_agents", gaps.Unnamed, "agents_in_tab", gaps.InTab)
	for _, err := range gaps.Failed {
		slog.Warn("session save: probe could not be asked", "err", err)
	}
}

// SetUncleanAside records the end with no shutdown that the start dialog offered,
// stamped at when what was last seen last changed, with the id of the
// session it offered, so that the next surface offers it again: Recover took what was
// last seen off the disk.
func SetUncleanAside(c *core.Core, at time.Time, id string) {
	c.Ledger.Update(func(st *state.State) bool {
		st.Unclean = &state.Unclean{At: at, Session: id}
		return true
	})
}

// Unclean reports whether revier ended without a shutdown and lost
// something, and returns what a surface last saw when it did. It writes
// nothing, so a dry run asks it. r is a survey in which every host here
// listed. The end was clean when a full shutdown is on record, when the
// start dialog set a newer end aside, which it offers instead, when no surface
// kept what it saw, when any session was saved after the surface last wrote it,
// since that save is newer word on what was open, or when it lost nothing
// (core.LostSteps).
func Unclean(c *core.Core, stateRoot string, r core.Report) (session.Session, bool, error) {
	st := c.Ledger.State()
	if st.ShutDown != nil {
		return session.Session{}, false, nil
	}
	seen, err := session.LoadSeen(stateRoot)
	if errors.Is(err, session.ErrNoSession) {
		return session.Session{}, false, nil
	}
	if err != nil {
		return session.Session{}, false, err
	}
	if st.Unclean != nil && !seen.At.After(st.Unclean.At) {
		return session.Session{}, false, nil
	}
	all, err := session.List(stateRoot)
	if err != nil {
		return session.Session{}, false, err
	}
	if slices.ContainsFunc(all, func(s session.Session) bool { return s.At.After(seen.At) }) {
		return session.Session{}, false, nil
	}
	return seen, c.Lost(seen, r), nil
}

// Opens is the session a plain restore opens, with nothing written, as
// Recover and then the load of the newest save find it: what a surface last
// saw, when the end lost something and the save a plain restore opens does
// not hold the same, else that save. pending reports that it is what was last
// seen, which only the restore saves. r is a survey in which every host here
// listed, as Unclean takes it.
func Opens(c *core.Core, stateRoot string, r core.Report) (s session.Session, pending bool, err error) {
	seen, unclean, err := Unclean(c, stateRoot, r)
	if err != nil {
		return session.Session{}, false, err
	}
	newest, err := session.Load(stateRoot, "")
	switch {
	case err != nil && !errors.Is(err, session.ErrNoSession):
		return session.Session{}, false, err
	case unclean && (err != nil || !newest.SameAs(seen)):
		return seen, true, nil
	}
	return newest, false, err
}

// Recover is Unclean that acts: on an end that lost something it returns
// the session to offer and seenAt, when what was last seen last changed, and
// what was last seen is taken, so it is offered once, unless the start
// dialog sets it aside (SetUncleanAside). It takes the record of an older end set
// aside. When the save a plain
// restore opens holds the same, that save is offered and the snapshot
// dropped: its own time is that of the save, not of the snapshot. Otherwise the snapshot becomes a saved
// session of the reason last-seen, of the moment it was written. Of two
// surfaces that start at once, one offers it and the other finds nothing.
func Recover(c *core.Core, stateRoot string, r core.Report) (offer session.Session, seenAt time.Time, ok bool, err error) {
	seen, unclean, err := Unclean(c, stateRoot, r)
	if err != nil || !unclean {
		return session.Session{}, time.Time{}, false, err
	}
	newest, err := session.Load(stateRoot, "")
	switch {
	case err == nil && newest.SameAs(seen):
		offer, err = newest, session.DropSeen(stateRoot)
	case err != nil && !errors.Is(err, session.ErrNoSession):
		return session.Session{}, time.Time{}, false, err
	default:
		var path string
		if offer, path, err = session.PromoteSeen(stateRoot); err == nil {
			logSaved(offer, path, core.SessionGaps{})
			noteSaved(c, offer, core.SessionGaps{})
		}
	}
	if errors.Is(err, session.ErrNoSession) {
		return session.Session{}, time.Time{}, false, nil
	}
	if err != nil {
		return session.Session{}, time.Time{}, false, err
	}
	// Recover logs "unclean end" when it offers a session: seen_at, when the
	// snapshot last changed; missing, the project:target of each target of the
	// snapshot that the end lost (core.LostSteps); and session, the id of the save it offers. A
	// surface asks it at its first survey in which every host here listed, and
	// a plain revier session restore asks it. A dry run asks Unclean, which
	// writes none.
	var missing []string
	for _, step := range c.LostSteps(seen, r) {
		missing = append(missing, fmt.Sprintf("%s:%s", step.Project, step.Target))
	}
	c.Ledger.Update(func(st *state.State) bool {
		if st.Unclean == nil {
			return false
		}
		st.Unclean = &state.Unclean{At: seen.At, Session: offer.ID}
		return true
	})
	slog.Info("unclean end", "seen_at", seen.At, "missing", missing, "session", offer.ID)
	return offer, seen.At, true, nil
}
