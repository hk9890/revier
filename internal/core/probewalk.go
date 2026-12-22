package core

import (
	"context"
	"errors"

	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/pkg/revier"
)

// probeReads is what one walk over panels read through each probe, by name:
// a survey's, or the walk that resolves an agent's address.
type probeReads map[string]*probeRun

// probeRun is what one walk read through one probe: how many agents were
// read and left unread after a cut, the error of the cut read, and each read
// that failed for a cause of its own, logged when the walk ends.
type probeRun struct {
	read, unread int
	cut          string
	failures     []failedRead
}

// failedRead is a read of one panel that failed for a cause other than a cut.
type failedRead struct {
	ref   revier.TargetRef
	panel revier.PanelID
	err   error
}

// read runs the probe over the panel and is what it reports: unknown for a
// read that failed or that a cut left out.
//
// A read whose error is the ctx's end cuts its probe for the rest of the
// walk: the probe is not asked again, and its agents not yet read are
// unknown. A read that fails for another cause is kept for log. A read that
// succeeds is logged at once, as logRead says, so a panel whose read failed
// before writes its "probe: recovered".
func (rs probeReads) read(ctx context.Context, probe revier.AgentProbe, ref revier.TargetRef, panel revier.Panel) revier.AgentState {
	unknown := revier.AgentState{Harness: probe.Name(), Status: revier.StatusUnknown}
	w := rs[probe.Name()]
	if w == nil {
		w = &probeRun{}
		rs[probe.Name()] = w
	}
	if w.cut != "" {
		w.unread++
		return unknown
	}
	state, err := probe.Inspect(ctx, panel)
	switch {
	case ctx.Err() != nil && errors.Is(err, ctx.Err()):
		w.cut = err.Error()
		w.unread++
		return unknown
	case err != nil:
		w.failures = append(w.failures, failedRead{ref: ref, panel: panel.ID, err: err})
		return unknown
	}
	w.read++
	return logRead(probe.Name(), ref, panel, state, nil)
}

// log writes, when the walk ends, what each probe's reads came to. A probe
// can read every panel through one shared source, as the claude probe reads
// its listing: a cut or a failure of that source fails every read at once,
// and a line per panel would say one thing as many times.
//
// The probe's line is a Warn "probe", once per different err, written for
// either of two walks:
//   - one whose ctx cut a read of the probe, with err errProbeCut;
//   - one in which every read of the probe failed, more than one, all with
//     the same err, with that err.
//
// Its fields are probe; read, failed and unread, how many of the probe's
// agents were read, whose read failed, and were not read; and cut, the error
// of the read the ctx's end cut. Its "probe: recovered", with the same fields,
// comes at the next walk that reads an agent through the probe with neither.
// A walk in which no read succeeded writes no "probe: recovered".
//
// Every other failed read is the line of its own panel, as logRead says: a
// probe that runs a command per panel can fail on two panels with one text
// for two causes, and only the panel says which agent failed.
func (rs probeReads) log() {
	for name, w := range rs {
		var errs []error
		if w.cut != "" {
			errs = append(errs, errProbeCut)
		}
		if shared := w.shared(); shared != nil {
			errs = append(errs, shared)
		} else {
			for _, f := range w.failures {
				logRead(name, f.ref, revier.Panel{ID: f.panel}, revier.AgentState{}, f.err)
			}
		}
		if len(errs) == 0 && w.read > 0 {
			errs = append(errs, nil)
		}
		for _, err := range errs {
			logging.Repeat("probe\x00walk\x00"+name, "probe", err, "probe", name, "read", w.read, "failed", len(w.failures), "unread", w.unread, "cut", w.cut)
		}
	}
}

// shared is the err every read of the walk failed with, where no read
// succeeded and more than one failed, all with the same err; else nil.
func (w *probeRun) shared() error {
	if w.read > 0 || len(w.failures) < 2 {
		return nil
	}
	for _, f := range w.failures[1:] {
		if f.err.Error() != w.failures[0].err.Error() {
			return nil
		}
	}
	return w.failures[0].err
}

// errProbeCut is the err of the line for a probe a walk's ctx cut, by its
// deadline or a cancel: one text whatever the read that was cut said, so an
// outage writes one line.
var errProbeCut = errors.New("the walk ended before the probe answered: its agents not yet read are unknown")

// errCut is the err of the line for a probe a walk's ctx cut: one text
// whatever the read that was cut said, so an outage writes one line.
var errCut = errors.New("the walk's deadline passed: its agents not yet read keep what they said before")

// probeWalk is what one walk of Details read through one probe: the agents
// read, whose reads failed, and left unread after a cut, and the error of the
// cut read.
type probeWalk struct {
	read, failed, unread int
	cut                  string
}
