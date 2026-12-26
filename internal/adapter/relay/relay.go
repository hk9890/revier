// Package relay shows the hc terminals of one machine on the desktop of
// another. The revier of the machine where the programs run draws nothing: its
// View sends each call over one connection to the revier of the desktop, which
// answers it with its own view (Serve). ssh carries the connection.
//
// The calls hold data alone: ids, titles, tabs, and for a target the desktop
// runs its name and the facts of the project. The desktop's side trusts none of
// it: it checks every id, cleans every title, and builds every command itself.
// It shows, focuses and closes only the windows it opened for that machine.
package relay

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/hk9890/revier/pkg/revier"
)

// Mismatch is why a revier of version there on the machine does not work with the
// desktop's, nil where it does. It is read at the desktop.
func Mismatch(there, desktop int) error {
	switch {
	case there > desktop:
		return errors.New("the revier there is newer than the desktop's; update revier on the desktop")
	case there < desktop:
		return errors.New("the revier there is older than the desktop's; update revier there")
	}
	return nil
}

// Version is the version of what the two sides say to each other. Each side
// refuses another one.
const Version = 1

// The names of the calls, each the View method it stands for, but ping, which
// asks whether the line still carries an answer, and failed, which says why the
// command is about to end, and run, which runs a target of the desktop's.
const (
	callPing         = "ping"
	callShow         = "show"
	callFocus        = "focus"
	callFocused      = "focused"
	callFocusPanel   = "focus-panel"
	callFocusTab     = "focus-tab"
	callFocusedPanel = "focused-panel"
	callLastFocused  = "last-focused"
	callLastInstance = "last-instance"
	callKept         = "kept-records"
	callHide         = "hide-panels"
	callRaise        = "raise"
	callHidePopup    = "hide-popup"
	callRaisePopup   = "raise-popup"
	callFailed       = "failed"
	callRun          = "run"
)

// callWait bounds one call, showWait a show, which can start the kitty that
// draws the windows, and runWait a run, which its target bounds sooner.
const (
	callWait = 5 * time.Second
	showWait = 20 * time.Second
	runWait  = 35 * time.Second
)

func waitOf(call string) time.Duration {
	switch call {
	case callShow:
		return showWait
	case callRun:
		return runWait
	}
	return callWait
}

// The largest line a side reads, and the most panels one instance has.
const (
	maxLine   = 1 << 20
	maxPanels = 64
)

// hello is the first line, from the machine to the desktop, and welcome the
// answer.
type hello struct {
	Version int    `json:"version"`
	Revier  string `json:"revier"`
}

type welcome struct {
	Version int    `json:"version"`
	Err     string `json:"err,omitempty"`
	// Machine is what the desktop calls the machine, Popup says that the
	// command's terminal is the popup's, and Visit names the desktop where a
	// surface there waits for the command's end. A machine that does not know
	// Visit reads past it.
	Machine string `json:"machine,omitempty"`
	Popup   bool   `json:"popup,omitempty"`
	Visit   string `json:"visit,omitempty"`
}

type request struct {
	ID     int            `json:"id"`
	Call   string         `json:"call"`
	Ref    string         `json:"ref,omitempty"`
	Title  string         `json:"title,omitempty"`
	Panel  revier.PanelID `json:"panel,omitempty"`
	Panels []panel        `json:"panels,omitempty"`
	Open   bool           `json:"open,omitempty"`
	// The facts of a run: what a target's templates read.
	Target  revier.TargetName  `json:"target,omitempty"`
	Project revier.ProjectName `json:"project,omitempty"`
	Path    string             `json:"path,omitempty"`
	GitURL  string             `json:"git_url,omitempty"`
}

// panel is what a window needs to know of the terminal it shows.
type panel struct {
	ID   revier.PanelID `json:"id"`
	Tab  string         `json:"tab,omitempty"`
	Kind string         `json:"kind,omitempty"`
}

// Facts are what a desktop needs of a project of the machine to run a target of
// its own configuration for it.
type Facts struct {
	Target revier.TargetName
	Name   revier.ProjectName
	Path   string
	GitURL string
}

// answer is what the desktop says: to the request of its ID, or, with none, a
// press of a desktop key over the popup, as internal/popupswitch writes one.
type answer struct {
	InFront bool             `json:"in_front,omitempty"`
	Press   string           `json:"press,omitempty"`
	ID      int              `json:"id"`
	Err     string           `json:"err,omitempty"`
	Opened  bool             `json:"opened,omitempty"`
	Ref     string           `json:"ref,omitempty"`
	Panel   revier.PanelID   `json:"panel,omitempty"`
	Panels  []revier.PanelID `json:"panels,omitempty"`
	Kept    []kept           `json:"kept,omitempty"`
}

type kept struct {
	Ref     string                 `json:"ref"`
	Panel   revier.PanelID         `json:"panel"`
	Records []revier.ProgramStatus `json:"records,omitempty"`
}

var errTooLong = errors.New("relay: a line longer than 1 MB")

// readLine decodes the next line of r into v.
func readLine(r *bufio.Reader, v any) error {
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(line)+len(part) > maxLine {
			return errTooLong
		}
		line = append(line, part...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			return err
		}
		break
	}
	if err := json.Unmarshal(line, v); err != nil {
		return fmt.Errorf("relay: %w", err)
	}
	return nil
}

func writeLine(w io.Writer, v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(line, '\n'))
	return err
}
