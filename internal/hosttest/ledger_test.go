package hosttest_test

import (
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/internal/state"
	"github.com/hk9890/revier/pkg/revier"
)

var _ core.Ledger = (*hosttest.FakeLedger)(nil)

// The core.Ledger contract: State is a copy of the caller's own, so a change
// to it, such as one Settle makes, does not reach the store.
func TestAFakeLedgerStateSharesNothingWithTheStore(t *testing.T) {
	ref := revier.TargetRef{Host: "wm", ID: "1"}
	for name, read := range map[string]func(*hosttest.FakeLedger) *state.State{
		"State":  (*hosttest.FakeLedger).State,
		"Update": func(l *hosttest.FakeLedger) *state.State { return l.Update(func(*state.State) bool { return false }) },
	} {
		l := &hosttest.FakeLedger{Stored: state.State{
			Attached: map[revier.ProjectName][]revier.TargetRef{"revier": {ref}},
			Bound:    map[revier.ProjectName]map[revier.TargetName]revier.TargetRef{"revier": {"home": ref}},
		}}
		st := read(l)
		st.Attached["revier"][0] = revier.TargetRef{Host: "wm", ID: "2"}
		st.Attached["other"] = []revier.TargetRef{ref}
		st.Bound["revier"]["home"] = revier.TargetRef{Host: "wm", ID: "2"}
		st.Bound["other"] = map[revier.TargetName]revier.TargetRef{"home": ref}

		if got := l.Stored.Attached; len(got) != 1 || got["revier"][0] != ref {
			t.Errorf("%s: stored attachments = %+v, want them as they were", name, got)
		}
		if got := l.Stored.Bound; len(got) != 1 || got["revier"]["home"] != ref {
			t.Errorf("%s: stored bindings = %+v, want them as they were", name, got)
		}
	}
}
