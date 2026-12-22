package hosttest

import (
	"context"

	"github.com/hk9890/revier/internal/core"
)

// FakePopupSurface is an in-memory core.PopupSurface. The zero value is a
// surface that takes every message.
type FakePopupSurface struct {
	// Told records every message, in order, one that failed included.
	Told []core.PopupMessage
	// Err makes Tell fail, as a popup no surface listens in does.
	Err error
	// OnTell runs after each message is recorded, so a test can see what the
	// window host had done by then.
	OnTell func()
}

// Tell records msg.
func (f *FakePopupSurface) Tell(_ context.Context, msg core.PopupMessage) error {
	f.Told = append(f.Told, msg)
	if f.OnTell != nil {
		f.OnTell()
	}
	return f.Err
}
