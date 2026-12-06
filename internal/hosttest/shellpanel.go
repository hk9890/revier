package hosttest

import (
	"cmp"
	"context"
	"fmt"

	"github.com/hk9890/revier/pkg/revier"
)

// FakePanelDir is the directory the fake names the extension's by, and
// FakePanelFiles the files it says revier writes there.
const FakePanelDir = "extensions/revier"

var FakePanelFiles = []string{"extension.js", "metadata.json"}

// What the fake extension's directory holds.
const (
	PanelFilesNone    = ""
	PanelFilesCurrent = "current"
	// PanelFilesOld is the files of another revier: there, and not current.
	PanelFilesOld = "old"
)

// FakeShellPanel is an in-memory ShellPanel: the extension's files, the
// shell's settings and what the running shell says of it, which a test sets
// up and reads back, so layer L2 drives `revier setup` with no GNOME Shell.
type FakeShellPanel struct {
	// Files is PanelFilesNone, PanelFilesCurrent or PanelFilesOld.
	Files   string
	Enabled bool
	// Disabled is the extension switched off in the shell's settings,
	// which reads as not enabled whatever Enabled is.
	Disabled bool
	// Loaded is what the shell says of the extension; empty is
	// revier.ShellPanelUnknown.
	Loaded revier.ShellPanelLoad
	// LoadedOld is a shell that runs a copy of the extension it read
	// before the files were last written.
	LoadedOld         bool
	UserExtensionsOff bool
	// ReadErr makes Read fail, for the error path.
	ReadErr error
}

func (f *FakeShellPanel) Name() string { return "fake-shell" }

func (f *FakeShellPanel) Read(context.Context) (revier.ShellPanelState, error) {
	state := revier.ShellPanelState{
		Dir: FakePanelDir, Enabled: f.Enabled && !f.Disabled, Disabled: f.Disabled, UserExtensionsOff: f.UserExtensionsOff,
		Loaded: cmp.Or(f.Loaded, revier.ShellPanelUnknown), LoadedOld: f.LoadedOld,
	}
	for _, name := range FakePanelFiles {
		state.Files = append(state.Files, revier.ShellPanelFile{
			Name: name, Exists: f.Files != PanelFilesNone, Current: f.Files == PanelFilesCurrent,
		})
	}
	return state, f.ReadErr
}

// FakeShellPanelWriter is a FakeShellPanel that its four writes change, as
// the shell would: one that has read the extension runs it once enabled,
// and keeps running the copy it read when the files are rewritten; one that
// has not read it reads it at the next login.
type FakeShellPanelWriter struct {
	*FakeShellPanel
	// FailAt makes the call with this number fail, from 1, before it changes
	// anything: a run that stopped half way. 0 fails none.
	FailAt int
	// Calls records every change, in order: "write", "remove", "enable",
	// "disable".
	Calls []string
}

// NewShellPanelWriter returns a fake shell that has no file of the
// extension's and has not read it.
func NewShellPanelWriter() *FakeShellPanelWriter {
	return &FakeShellPanelWriter{FakeShellPanel: &FakeShellPanel{}}
}

func (f *FakeShellPanelWriter) Write(context.Context) error {
	if err := f.call("write"); err != nil {
		return err
	}
	f.Files = PanelFilesCurrent
	// A shell that read the old files runs them until the next login.
	f.LoadedOld = f.known()
	return nil
}

func (f *FakeShellPanelWriter) Remove(context.Context) error {
	if err := f.call("remove"); err != nil {
		return err
	}
	f.Files = PanelFilesNone
	return nil
}

func (f *FakeShellPanelWriter) Enable(context.Context) error {
	if err := f.call("enable"); err != nil {
		return err
	}
	f.Enabled, f.Disabled = true, false
	if f.known() {
		f.Loaded = revier.ShellPanelActive
	}
	return nil
}

func (f *FakeShellPanelWriter) Disable(context.Context) error {
	if err := f.call("disable"); err != nil {
		return err
	}
	f.Enabled, f.Disabled = false, false
	if f.known() {
		f.Loaded = "inactive"
	}
	return nil
}

func (f *FakeShellPanelWriter) known() bool {
	return f.Loaded != "" && f.Loaded != revier.ShellPanelUnknown
}

func (f *FakeShellPanelWriter) call(name string) error {
	f.Calls = append(f.Calls, name)
	if len(f.Calls) == f.FailAt {
		return fmt.Errorf("%s: refused", name)
	}
	return nil
}
