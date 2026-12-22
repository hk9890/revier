package hosttest

import (
	"context"
	"errors"
	"fmt"

	"github.com/hk9890/revier/pkg/revier"
)

// FakeKeys is an in-memory KeyBinder: the desktop's shortcut store, so layer L2
// drives `revier setup` with no desktop.
type FakeKeys struct {
	name     string
	Bindings []revier.Binding
	// ListErr makes List fail, for the error path.
	ListErr error
	// ListCalls counts List calls, so a test can assert one report costs one
	// read.
	ListCalls int
}

// NewKeys returns a fake keybinder for the named desktop.
func NewKeys(name string, bindings ...revier.Binding) *FakeKeys {
	return &FakeKeys{name: name, Bindings: bindings}
}

func (f *FakeKeys) Name() string { return f.name }

func (f *FakeKeys) List(context.Context) ([]revier.Binding, error) {
	f.ListCalls++
	if f.ListErr != nil {
		return nil, f.ListErr
	}
	return f.Bindings, nil
}

// FakeKeyWriter is a FakeKeys that also changes what it holds. It keeps the
// bindings it was given, so a test asserts on the desktop as it ends up rather
// than on the calls that got it there - which is what a user sees.
type FakeKeyWriter struct {
	*FakeKeys
	// FailAt makes the call with this number fail, from 1, before it changes
	// anything: a run that stopped half way. 0 fails none.
	FailAt int
	// Calls records every change, in order, as "verb id".
	Calls []string
}

// NewKeyWriter returns a fake desktop that can be written to.
func NewKeyWriter(name string, bindings ...revier.Binding) *FakeKeyWriter {
	return &FakeKeyWriter{FakeKeys: NewKeys(name, bindings...)}
}

func (f *FakeKeyWriter) Bind(_ context.Context, b revier.Binding) error {
	if err := f.call("bind " + b.ID); err != nil {
		return err
	}
	b.Enabled = true
	if b.Where == "" {
		b.Where = "/custom-keybindings/" + b.ID + "/"
	}
	for i, existing := range f.Bindings {
		if existing.ID == b.ID {
			f.Bindings[i] = b
			return nil
		}
	}
	f.Bindings = append(f.Bindings, b)
	return nil
}

func (f *FakeKeyWriter) Disable(_ context.Context, b revier.Binding) error {
	if err := f.call("disable " + label(b)); err != nil {
		return err
	}
	for i, existing := range f.Bindings {
		if same(existing, b) {
			f.Bindings[i].Enabled = false
			return nil
		}
	}
	return nil
}

func (f *FakeKeyWriter) Remove(_ context.Context, b revier.Binding) error {
	if err := f.call("remove " + label(b)); err != nil {
		return err
	}
	if b.Source == revier.BindingBuiltin {
		return errors.New("a desktop setting is not an entry to remove")
	}
	out := f.Bindings[:0]
	for _, existing := range f.Bindings {
		if !same(existing, b) {
			out = append(out, existing)
		}
	}
	f.Bindings = out
	return nil
}

func (f *FakeKeyWriter) call(name string) error {
	f.Calls = append(f.Calls, name)
	if len(f.Calls) == f.FailAt {
		return fmt.Errorf("%s: refused", name)
	}
	return nil
}

// Held reports the enabled shortcuts on a chord, as the desktop spells it.
func (f *FakeKeyWriter) Held(chord string) []revier.Binding {
	var out []revier.Binding
	for _, b := range f.Bindings {
		if b.Chord == chord && b.Enabled {
			out = append(out, b)
		}
	}
	return out
}

// same reports whether two bindings are one shortcut. A built-in is one key
// of a setting that may hold several, as the desktop's own writer treats it.
func same(a, b revier.Binding) bool {
	if a.Source != b.Source {
		return false
	}
	if a.Source == revier.BindingBuiltin {
		return a.Where == b.Where && a.Label == b.Label && a.Chord == b.Chord
	}
	return a.ID == b.ID
}

func label(b revier.Binding) string {
	if b.ID != "" {
		return b.ID
	}
	return b.Label
}

// Custom builds an enabled custom shortcut, the common case in a test.
func Custom(chord, command, name string) revier.Binding {
	return revier.Binding{
		ID: name, Chord: chord, Command: command, Label: name,
		Where:   "/org/gnome/settings-daemon/plugins/media-keys/custom-keybindings/" + name + "/",
		Enabled: true, Source: revier.BindingCustom,
	}
}

// Builtin builds a desktop shortcut: one revier can report but not claim.
func Builtin(chord, schema, key string) revier.Binding {
	return revier.Binding{
		Chord: chord, Label: key, Where: schema,
		Enabled: true, Source: revier.BindingBuiltin,
	}
}
