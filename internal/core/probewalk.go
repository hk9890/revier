package core

import (
	"context"
	"errors"

	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/pkg/revier"
)

// probeWalk is one walk over panels, each read through its probe: a survey's,
// the one that resolves an agent's address, or one of Details. runs is what it
// read through each probe, by name.
type probeWalk struct {
	msg    string // the msg of its log lines
	cutErr error  // the err of the line for a probe its ctx cut
	runs   map[string]*probeRun
}

// newStateWalk is a walk that reads what each agent does (state).
func newStateWalk() *probeWalk {
	return &probeWalk{msg: "probe", cutErr: errProbeCut, runs: map[string]*probeRun{}}
}

// newDetailWalk is a walk that reads what each agent said last.
func newDetailWalk() *probeWalk {
	return &probeWalk{msg: "detail", cutErr: errDetailCut, runs: map[string]*probeRun{}}
}

// errProbeCut and errDetailCut are the err of the line for a probe a walk's
// ctx cut, by its deadline or a cancel: one text whatever the read that was
// cut said, so an outage writes one line.
var (
	errProbeCut  = errors.New("the walk ended before the probe answered: its agents not yet read are unknown")
	errDetailCut = errors.New("the walk's deadline passed: its agents not yet read keep what they said before")
)

// probeRun is what one walk read through one probe: how many agents were
// read, whose read failed, and were left unread; the error of the cut read;
// and each read that failed for a cause of its own, logged when the walk ends.
type probeRun struct {
	read, failed, unread int
	cut                  string
	failures             []failedRead
}

// failedRead is a read of one panel that failed for a cause other than a cut.
type failedRead struct {
	ref   revier.TargetRef
	panel revier.PanelID
	err   error
}

// state runs the probe over the panel and is what it reports: unknown for a
// read that failed or that a cut left out.
func (w *probeWalk) state(ctx context.Context, probe revier.AgentProbe, ref revier.TargetRef, panel revier.Panel) revier.AgentState {
	var state revier.AgentState
	if !w.read(ctx, probe.Name(), ref, panel.ID, 1, func() (err error) {
		state, err = probe.Inspect(ctx, panel)
		return err
	}) {
		return revier.AgentState{Harness: probe.Name(), Status: revier.StatusUnknown}
	}
	return state
}

// read asks the probe named about one panel, which stands for this many
// agents of the walk, and reports whether it answered.
//
// A read whose error is the ctx's end cuts its probe for the rest of the
// walk: the probe is not asked again, and its agents not yet read are unread.
// A read that fails for another cause, after the ctx's end too, is kept for
// log. A read that succeeds is logged at once, as logPanel says, so a panel
// whose read failed before writes its "recovered" line. A read that answers
// revier.ErrDetailPending leaves its agents unread, and one that answers
// revier.ErrNoDetail counts as read; neither is a failure or is logged.
func (w *probeWalk) read(ctx context.Context, probe string, ref revier.TargetRef, panel revier.PanelID, agents int, ask func() error) bool {
	run := w.runs[probe]
	if run == nil {
		run = &probeRun{}
		w.runs[probe] = run
	}
	if run.cut != "" {
		run.unread += agents
		return false
	}
	err := ask()
	switch {
	case errors.Is(err, revier.ErrDetailPending):
		run.unread += agents
		return false
	case errors.Is(err, revier.ErrNoDetail):
		run.read += agents
		return false
	case ctx.Err() != nil && errors.Is(err, ctx.Err()):
		run.cut = err.Error()
		run.unread += agents
		return false
	case err != nil:
		run.failed += agents
		run.failures = append(run.failures, failedRead{ref: ref, panel: panel, err: err})
		return false
	}
	run.read += agents
	logPanel(w.msg, probe, ref, panel, nil)
	return true
}

// complete reports whether the walk left no agent unread.
func (w *probeWalk) complete() bool {
	for _, run := range w.runs {
		if run.unread > 0 {
			return false
		}
	}
	return true
}

// log writes, when the walk ends, what each probe's reads came to. A probe
// can read every panel through one shared source, as the claude probe reads
// its listing: a cut or a failure of that source fails every read at once,
// and a line per panel would say one thing as many times.
//
// The probe's line is a Warn "probe", or "detail" in a walk of Details, once
// per different err, written for either of two walks:
//   - one whose ctx cut a read of the probe, with err errProbeCut or
//     errDetailCut;
//   - one in which every read of the probe failed, more than one, all with
//     the same err, with that err.
//
// Its fields are probe; read, failed and unread, how many of the probe's
// agents were read, whose read failed, and were not read; and cut, the error
// of the read the ctx's end cut. Its "probe: recovered" or "detail: recovered",
// with the same fields, comes at the next walk of its kind that reads an agent
// through the probe with neither. A walk in which no read succeeded writes no
// "recovered" line.
//
// Every other failed read is the line of its own panel, as logPanel says: a
// probe that runs a command per panel can fail on two panels with one text
// for two causes, and only the panel says which agent failed.
func (w *probeWalk) log() {
	for name, run := range w.runs {
		var errs []error
		if run.cut != "" {
			errs = append(errs, w.cutErr)
		}
		if shared := run.shared(); shared != nil {
			errs = append(errs, shared)
		} else {
			for _, f := range run.failures {
				logPanel(w.msg, name, f.ref, f.panel, f.err)
			}
		}
		if len(errs) == 0 && run.read > 0 {
			errs = append(errs, nil)
		}
		for _, err := range errs {
			logging.Repeat(w.msg+"\x00walk\x00"+name, w.msg, err, "probe", name, "read", run.read, "failed", run.failed, "unread", run.unread, "cut", run.cut)
		}
	}
}

// shared is the err every read of the walk failed with, where no read
// succeeded and more than one failed, all with the same err; else nil.
func (r *probeRun) shared() error {
	if r.read > 0 || len(r.failures) < 2 {
		return nil
	}
	for _, f := range r.failures[1:] {
		if f.err.Error() != r.failures[0].err.Error() {
			return nil
		}
	}
	return r.failures[0].err
}

// logPanel logs what one read of a panel through the probe named came to. A
// failure is one Warn msg, "probe" or "detail", per probe, panel and
// different err, with probe, ref, panel and err; the first success after it
// writes "probe: recovered" or "detail: recovered". A panel id is unique only
// within its instance - a kitty window id within one kitty process - so the
// instance names the panel too. In a walk over several panels, a read its ctx
// cut, and a failure every read of the walk shares, write no such line:
// probeWalk.log writes one for the probe.
func logPanel(msg, probe string, ref revier.TargetRef, panel revier.PanelID, err error) {
	logging.Repeat(msg+"\x00"+probe+"\x00"+key(ref)+"\x00"+string(panel), msg, err, "probe", probe, "ref", ref, "panel", panel)
}
