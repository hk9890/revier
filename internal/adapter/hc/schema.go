package hc

import "encoding/json"

// The shapes below hold only the fields this host reads. hc's API only grows
// within a protocol generation, so a field it adds is left alone by the
// decode.

type helloResult struct {
	Generation int    `json:"generation"`
	Version    string `json:"version"`
	Core       struct {
		// ID is the core's permanent random id, reset only when its state
		// is wiped: a core restart keeps it.
		ID string `json:"id"`
	} `json:"core"`
	Methods  []string `json:"methods"`
	Features []string `json:"features"`
}

type listResult struct {
	Terminals []terminal `json:"terminals"`
}

// terminal is hc's Terminal record.
type terminal struct {
	// Address is the terminal on this core for good, such as t7; one on
	// another machine is machine/t7.
	Address    string            `json:"address"`
	Name       string            `json:"name"`
	State      string            `json:"state"`
	PID        int               `json:"pid"`
	Argv       []string          `json:"argv"`
	Cwd        string            `json:"cwd"`
	Title      string            `json:"title"`
	Labels     map[string]string `json:"labels"`
	Foreground *foreground       `json:"foreground"`
	// Reason is why a finished terminal's program ended: exited for one
	// that ended on its own, killed for one a kill ended.
	Reason   string `json:"reason"`
	ExitCode *int   `json:"exit_code"`
	Signal   *int   `json:"signal"`
	// FinishedMS is when its program ended, in ms since the epoch; 0 while
	// it runs.
	FinishedMS int64 `json:"finished_ms"`
	// Status is the root record its program reported with OSC 7501, and
	// Records the records below it by their id. hc leaves out an empty field
	// and sends null for none, so a missing and a null field are the same.
	// Both are decoded one record at a time in programStatusOf: a record in
	// a shape this host does not read must not fail the listing of every
	// terminal.
	Status  json.RawMessage `json:"status"`
	Records json.RawMessage `json:"records"`
}

// programStatus is one OSC 7501 record, its text decoded and its words the
// program's own: hc translates nothing.
type programStatus struct {
	State    string `json:"state"`
	Kind     string `json:"kind"`
	Progress *int   `json:"progress"`
	App      string `json:"app"`
	Title    string `json:"title"`
	Msg      string `json:"msg"`
}

// foreground is what runs in a terminal now: its foreground process group's
// leader, which hc reads about twice a second.
type foreground struct {
	PID  int      `json:"pid"`
	Argv []string `json:"argv"`
	Cwd  string   `json:"cwd"`
}
