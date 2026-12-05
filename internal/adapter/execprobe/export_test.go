package execprobe

import "time"

// WithWait returns the probe with a different bound.
func (p *Probe) WithWait(d time.Duration) *Probe {
	out := *p
	out.wait = d
	return &out
}
