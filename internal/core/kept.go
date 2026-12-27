package core

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/hk9890/revier/internal/logging"
	"github.com/hk9890/revier/pkg/revier"
)

// unseen is the snapshot with the runtime's instances as withoutSeen gives
// them. The snapshot given stays as it was: the core keeps the last listing for
// Details, which can read it at the same time.
func (c *Core) unseen(ctx context.Context, snap snapshot) snapshot {
	instances, listed := snap[nameOf(c.Runtime)]
	if !listed {
		return snap
	}
	out := maps.Clone(snap)
	out[c.Runtime.Name()] = c.withoutSeen(ctx, instances)
	return out
}

// withoutSeen is the runtime's instances with the records the person has seen
// moved to Panel.Seen: a done or an error record that a window of the view
// shows the panel of, and no longer keeps (revier.View.KeptRecords). A runtime
// that draws nothing, as hc, keeps the record until the program sends the next
// one, so without this an agent that finished would wait for the person after they looked at
// it. Only a window that is open can say so: once it closes, the record of an
// agent that was seen counts again, until the agent's next turn.
//
// The view is asked only when some panel holds such a record, and after the
// runtime listed, so a record that arrives between the two is not read as
// seen. A view that fails, or does not answer within keptWait, costs nothing
// but this: the records stay as the runtime lists them. The instances are the
// runtime's, so a panel whose record moves is a copy.
func (c *Core) withoutSeen(ctx context.Context, instances []revier.Instance) []revier.Instance {
	if c.View == nil || !slices.ContainsFunc(instances, func(in revier.Instance) bool {
		return slices.ContainsFunc(in.Panels, func(p revier.Panel) bool { return slices.ContainsFunc(p.ProgramStatus, dropsOnceSeen) })
	}) {
		return instances
	}
	asking, stop := context.WithTimeout(ctx, keptWait)
	defer stop()
	kept, err := c.View.KeptRecords(asking)
	// Logs "kept records" at Warn with view and err when the view could not
	// say which records it keeps, once per cause, and "kept records:
	// recovered" at the first read that succeeds after it. A read the end of
	// revier stopped logs nothing.
	logging.Repeat("kept records", "kept records", err, "view", c.View.Name())
	seen := map[string]bool{}
	for _, k := range kept {
		for _, in := range instances {
			if key(in.Ref) != key(k.Ref) {
				continue
			}
			panel, _ := panelIn(in, k.Panel)
			for _, r := range panel.ProgramStatus {
				if dropsOnceSeen(r) && !slices.ContainsFunc(k.Records, func(have revier.ProgramStatus) bool { return have.ID == r.ID }) {
					seen[panelKey(k.Ref, k.Panel)+"\x00"+r.ID] = true
				}
			}
		}
	}
	if len(seen) == 0 {
		return instances
	}
	out := slices.Clone(instances)
	for i := range out {
		out[i].Panels = slices.Clone(out[i].Panels)
		for j := range out[i].Panels {
			p := &out[i].Panels[j]
			var unseen []revier.ProgramStatus
			for _, r := range p.ProgramStatus {
				if dropsOnceSeen(r) && seen[panelKey(out[i].Ref, p.ID)+"\x00"+r.ID] {
					p.Seen = append(p.Seen, r)
				} else {
					unseen = append(unseen, r)
				}
			}
			p.ProgramStatus = unseen
		}
	}
	return out
}

// keptWait bounds the question to the view. It comes before the agents are
// read, so a kitty that hangs must not use up the time of the survey.
const keptWait = time.Second

// dropsOnceSeen reports a record that waits only to be seen: the work it
// tells of is over. A blocked one waits for an answer, and stays until it has
// one.
func dropsOnceSeen(r revier.ProgramStatus) bool {
	status, ok := r.Status()
	return ok && (status == revier.StatusDone || status == revier.StatusError)
}
