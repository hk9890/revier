package revier

import "context"

// ShellPanelLoad is what the running shell says of revier's panel extension.
// A value other than the two below is the shell's own word for the state the
// extension is in, such as "error" or "inactive".
type ShellPanelLoad string

const (
	// ShellPanelActive: the shell runs the extension now.
	ShellPanelActive ShellPanelLoad = "active"
	// ShellPanelUnknown: the shell has not read the extension's files. A
	// shell reads them when the session starts, so it loads the extension
	// at the next login.
	ShellPanelUnknown ShellPanelLoad = "unknown"
)

// ShellPanelFile is one file of the extension revier writes.
type ShellPanelFile struct {
	Name   string `json:"name"`
	Exists bool   `json:"exists"`
	// Current says the file holds the bytes this revier writes.
	Current bool `json:"current"`
}

// ShellPanelState is what the desktop's shell holds of revier's panel
// extension: the files in its directory, and what the shell's settings and
// the running shell say of it.
type ShellPanelState struct {
	// Dir is the directory the shell loads the extension from, which revier
	// owns whole. Files is each file revier writes there, then every other
	// entry of Dir, which is never current.
	Dir   string           `json:"dir"`
	Files []ShellPanelFile `json:"files"`
	// Enabled says the shell's settings enable the extension.
	Enabled bool `json:"enabled"`
	// Disabled says the shell's settings list the extension as switched
	// off, as the shell's Extensions app does at the user's word. It wins
	// over the list that enables it, so Enabled is then false.
	Disabled bool `json:"disabled,omitempty"`
	// Loaded is what the running shell says of the extension, unknown where
	// no shell answers.
	Loaded ShellPanelLoad `json:"loaded"`
	// LoadedOld says the shell holds a copy of the extension other than the
	// one this revier writes, in any state, an error included: it read the
	// files before they were last written, and reads them again at the next
	// login.
	LoadedOld bool `json:"loaded_old,omitempty"`
	// UserExtensionsOff says the shell's settings switch off every
	// extension of the user's, revier's with them.
	UserExtensionsOff bool `json:"user_extensions_off"`
}

// ShellPanel reads revier's extension of the desktop shell's top bar: a
// button that shows the agents' counts and opens the popup. The extension
// also keeps the shell's "is ready" notices off while a curtain is open.
//
// It is read-only, as KeyBinder, TermKeys and WindowRules are: `revier setup
// status` is given it, and a status command has to be one that cannot change
// the user's configuration. Writing is ShellPanelWriter.
type ShellPanel interface {
	// Name is the shell this reads, for messages.
	Name() string
	Read(ctx context.Context) (ShellPanelState, error)
}

// ShellPanelWriter installs and removes revier's panel extension.
type ShellPanelWriter interface {
	ShellPanel
	// Write puts every file revier writes into Dir, each one whole, and
	// removes every other entry: the shell never reads half of one.
	Write(ctx context.Context) error
	// Remove deletes Dir. A directory already gone is no error.
	Remove(ctx context.Context) error
	// Enable makes the shell's settings enable the extension, and changes
	// no other extension's entry. A running shell that has read the files
	// loads it on the change.
	Enable(ctx context.Context) error
	// Disable takes the extension out of the shell's settings, and leaves
	// no trace of it there. A running shell stops it on the change.
	Disable(ctx context.Context) error
}
