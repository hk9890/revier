package hosttest

import (
	"context"
	"fmt"
	"slices"

	"github.com/hk9890/revier/pkg/revier"
)

// FakeTermKeys is an in-memory TermKeys: a terminal configuration a test
// sets up and reads back, so layer L2 drives `revier setup` with no files.
type FakeTermKeys struct {
	State revier.TermKeyState
}

// NewTermKeys returns a fake terminal holding state.
func NewTermKeys(state revier.TermKeyState) *FakeTermKeys {
	return &FakeTermKeys{State: state}
}

func (f *FakeTermKeys) Name() string { return "fake-terminal" }

func (f *FakeTermKeys) Read(context.Context) (revier.TermKeyState, error) {
	return f.State, nil
}

// FakeTermKeyWriter is a FakeTermKeys that changes what it holds as a terminal
// adapter does: Write puts the include on the first line when there is none,
// and the main configuration's own lines move down below it.
type FakeTermKeyWriter struct {
	*FakeTermKeys
	// FailAt makes the call with this number fail, from 1, before it changes
	// anything. 0 fails none.
	FailAt int
	// IncludeErr makes Write fail after it wrote the key file, before the
	// include: a run that failed half way.
	IncludeErr error
	// Calls records every change, in order: "write" or "remove".
	Calls []string
}

// NewTermKeyWriter returns a fake terminal holding state that can be written.
func NewTermKeyWriter(state revier.TermKeyState) *FakeTermKeyWriter {
	return &FakeTermKeyWriter{FakeTermKeys: NewTermKeys(state)}
}

func (f *FakeTermKeyWriter) Write(_ context.Context, bindings []revier.TermBinding) error {
	if err := f.call("write"); err != nil {
		return err
	}
	f.State.FileExists = true
	f.State.Bindings = slices.Clone(bindings)
	if f.IncludeErr != nil {
		return f.IncludeErr
	}
	if f.State.Include == 0 {
		f.State.ConfigExists = true
		f.State.Include, f.State.IncludeOwned = 2, true
		f.shift(2)
	}
	return nil
}

func (f *FakeTermKeyWriter) Remove(context.Context) error {
	if err := f.call("remove"); err != nil {
		return err
	}
	f.State.FileExists = false
	f.State.Bindings = nil
	if f.State.IncludeOwned {
		f.State.Include, f.State.IncludeOwned = 0, false
		f.shift(-2)
	}
	return nil
}

func (f *FakeTermKeyWriter) call(name string) error {
	f.Calls = append(f.Calls, name)
	if len(f.Calls) == f.FailAt {
		return fmt.Errorf("%s: refused", name)
	}
	return nil
}

func (f *FakeTermKeyWriter) shift(by int) {
	for i := range f.State.Maps {
		f.State.Maps[i].Line += by
	}
}
