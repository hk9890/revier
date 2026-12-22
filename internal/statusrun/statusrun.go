// Package statusrun runs a [[status]] command and reads what it printed, for
// the TUI and for `revier summary`.
package statusrun

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/hk9890/revier/internal/plain"
	"github.com/hk9890/revier/internal/procgroup"
)

const (
	// Every is the wait of a status that names none.
	Every = time.Minute
	// Timeout ends a run that has not answered: a command that hangs must
	// not keep its place from ever being run again.
	Timeout = 5 * time.Second
)

// The levels a surface colours. Any other level, an empty one included, is a
// normal one.
const (
	LevelWarning  = "warning"
	LevelCritical = "critical"
)

// Segment is one piece of a status, coloured by its own level: the 5-hour
// window red beside a 7-day window that is not. It carries a level and no
// colour, so the surface that draws it stays in charge of colour. An empty
// level is a normal one.
//
// Value is how full a meter is, from 0 to 1: the top bar draws a bar beside
// the text of a segment that has one. A surface that draws no bar shows the
// text alone, so the text says it in words too.
type Segment struct {
	Text  string   `json:"text"`
	Level string   `json:"level,omitempty"`
	Value *float64 `json:"value,omitempty"`
}

// UnmarshalJSON reads a segment and drops a value that is not a number from
// 0 to 1, so a bad value costs that segment its meter and not the command
// its segments.
func (s *Segment) UnmarshalJSON(data []byte) error {
	var raw struct {
		Text  string          `json:"text"`
		Level string          `json:"level"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*s = Segment{Text: raw.Text, Level: raw.Level}
	// A pointer, so that null, which leaves a float64 at 0, is no value.
	var v *float64
	if json.Unmarshal(raw.Value, &v) == nil && v != nil && *v >= 0 && *v <= 1 {
		s.Value = v
	}
	return nil
}

// Run runs the command run in dir, with env added to this process's
// environment, and returns what it printed. An empty dir is this process's
// directory. Like an agent probe, the command runs in its own process group,
// and the timeout ends the whole group: a child the command started would
// otherwise hold the output open past it. A parent that ended first returns
// its own error, not a timeout: the command was not the one that was slow.
func Run(parent context.Context, run []string, dir string, env []string) ([]Segment, error) {
	ctx, cancel := context.WithTimeout(parent, Timeout)
	defer cancel()
	var out, errb bytes.Buffer
	c := procgroup.CommandContext(ctx, run[0], run[1:]...)
	c.Dir = dir
	c.Env = append(os.Environ(), env...)
	c.Stdout, c.Stderr = &out, &errb
	err := procgroup.Run(c)
	switch {
	case err == nil:
		return Parse(out.Bytes()), nil
	case parent.Err() != nil:
		return nil, parent.Err()
	case ctx.Err() != nil:
		return nil, fmt.Errorf("timed out after %s", Timeout)
	default:
		return nil, procgroup.Failed(err, errb.Bytes())
	}
}

// Parse reads what a command printed: a JSON list of segments, one JSON
// segment, or plain text, whose every line is a segment with no level.
func Parse(out []byte) []Segment {
	var segs []Segment
	if err := json.Unmarshal(out, &segs); err != nil {
		var one Segment
		if json.Unmarshal(out, &one) == nil {
			segs = []Segment{one}
		} else {
			segs = nil
			for line := range strings.Lines(string(out)) {
				if strings.TrimSpace(line) != "" {
					segs = append(segs, Segment{Text: line})
				}
			}
		}
	}
	kept := segs[:0]
	for _, s := range segs {
		s.Text = plain.Line(s.Text)
		if s.Text != "" {
			kept = append(kept, s)
		}
	}
	return kept
}
