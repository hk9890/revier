package core

import (
	"cmp"
	"slices"
	"time"

	"github.com/hk9890/revier/pkg/revier"
)

// ProjectUse is how one project was used in a run of events: what `revier
// events --by-project` prints.
type ProjectUse struct {
	Project revier.ProjectName `json:"project"`
	// Days are the days, on this machine's clock, on which revier did
	// something there. An open agent alone makes no day: an idle one is
	// recorded on each day too.
	Days []string  `json:"days"`
	Last time.Time `json:"last"`
	// Events counts the events by kind, without the agent sessions, which
	// Sessions holds.
	Events   map[string]int `json:"events"`
	Sessions []UsedSession  `json:"sessions"`
}

// UsedSession is one conversation an agent held in a project.
type UsedSession struct {
	Session revier.SessionID `json:"session"`
	Agent   string           `json:"agent,omitempty"`
	Dir     string           `json:"dir,omitempty"`
}

// UseByProject is one ProjectUse for each project the events name, the most
// used first: by days, then by go presses, then by the newest event. Presses
// do not come first, since a project toggled often is not one worked in all
// day. The events are given oldest first.
func UseByProject(events []revier.Event) []ProjectUse {
	var uses []*ProjectUse
	byProject := map[revier.ProjectName]*ProjectUse{}
	for _, e := range events {
		use := byProject[e.Project]
		if use == nil {
			use = &ProjectUse{Project: e.Project, Days: []string{}, Events: map[string]int{}, Sessions: []UsedSession{}}
			byProject[e.Project] = use
			uses = append(uses, use)
		}
		use.add(e)
	}

	slices.SortStableFunc(uses, func(a, b *ProjectUse) int {
		return cmp.Or(
			cmp.Compare(len(b.Days), len(a.Days)),
			cmp.Compare(b.Events[revier.EventGo], a.Events[revier.EventGo]),
			b.Last.Compare(a.Last),
		)
	})
	out := make([]ProjectUse, len(uses))
	for i, use := range uses {
		out[i] = *use
	}
	return out
}

func (u *ProjectUse) add(e revier.Event) {
	u.Last = e.Time
	if e.Kind != revier.EventAgentSession {
		u.Events[e.Kind]++
		if day := e.Time.Local().Format(time.DateOnly); !slices.Contains(u.Days, day) {
			u.Days = append(u.Days, day)
		}
	}
	if e.Session == "" {
		return
	}
	i := slices.IndexFunc(u.Sessions, func(s UsedSession) bool { return s.Session == e.Session })
	if i < 0 {
		i = len(u.Sessions)
		u.Sessions = append(u.Sessions, UsedSession{Session: e.Session})
	}
	s := &u.Sessions[i]
	s.Agent, s.Dir = cmp.Or(e.Agent, s.Agent), cmp.Or(e.Dir, s.Dir)
}
