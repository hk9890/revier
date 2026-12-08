package gnome

import (
	"context"

	"github.com/hk9890/revier/pkg/revier"
)

// SetRunner replaces command execution, so the L3 tests drive List against
// recorded gsettings and dconf output with no GNOME session. The read-only
// check still applies to whatever the runner is asked to run, which is what
// lets a test prove this type cannot write.
func (k *Keys) SetRunner(fn func(ctx context.Context, bin string, args ...string) ([]byte, error)) {
	k.run = fn
}

// SetRunner replaces wctl, so the tests drive the host against a recorder
// with no GNOME session and no process.
func (h *Host) SetRunner(fn func(ctx context.Context, args ...string) ([]byte, error)) {
	h.run = fn
}

// KeysReadOnly, RulesReadOnly and PanelReadOnly expose the guard each reader
// runs every command under, and KeysWriterAllows, RulesWriterAllows and
// PanelWriterAllows the wider one of its writer.
func KeysReadOnly(bin string, args []string) error { return readKeys.check(bin, args) }

func KeysWriterAllows(bin string, args []string) error { return writeKeys.check(bin, args) }

func RulesReadOnly(args []string) error { return readRules.check("wctl", args) }

func RulesWriterAllows(args []string) error { return writeRules.check("wctl", args) }

func PanelReadOnly(bin string, args []string) error { return readPanel.check(bin, args) }

func PanelWriterAllows(bin string, args []string) error { return writePanel.check(bin, args) }

// DecodeCustom and DecodeBuiltin expose the parsers to the tests outside the
// package.
func DecodeCustom(dump, list []byte) []revier.Binding { return decodeCustom(dump, list) }

func DecodeBuiltin(raw []byte) []revier.Binding { return decodeBuiltin(raw) }

// Decode and DecodeFocused expose the parsers to the tests outside the
// package, which run them against recorded or inline wctl output rather than
// a live GNOME session.
func (h *Host) Decode(raw []byte, active func() (int, bool)) ([]revier.Instance, error) {
	return h.decode(raw, active)
}

func (h *Host) DecodeFocused(raw []byte) (revier.TargetRef, error) { return h.decodeFocused(raw) }

// SetRunner replaces wctl for the rules reader and writer.
func (r *WindowRules) SetRunner(fn func(ctx context.Context, args ...string) ([]byte, error)) {
	r.run = fn
}

// DecodeMonitors exposes the parser of `wctl monitors --json`.
func DecodeMonitors(raw []byte) ([]revier.Monitor, error) { return decodeMonitors(raw) }

// DecodeRules exposes the parser of `wctl rules list --json`.
func DecodeRules(raw []byte) ([]revier.WindowRule, error) { return decodeRules(raw) }

// EncodeRules exposes the bytes WriteOwn writes for rules.
func EncodeRules(rules []revier.WindowRule) ([]byte, error) { return encodeRules(rules) }

// SetRunner replaces the commands of the panel extension's reader and
// writer.
func (p *ShellPanel) SetRunner(fn func(ctx context.Context, bin string, args ...string) ([]byte, error)) {
	p.run = fn
}

// PanelEnv exposes what each panel command adds to the environment.
func PanelEnv(bin string) []string { return panelEnv(bin) }

// PanelUUID is the extension's uuid, and ExtensionFile one file of it as
// revier writes it.
const PanelUUID = panelUUID

func ExtensionFile(name string) ([]byte, error) { return extension.ReadFile("extension/" + name) }

// PanelVersion is the version-name of the embedded metadata.json.
func PanelVersion() (string, error) { return panelVersion() }

// ExtensionFiles is the name of each file of the extension, in the order
// revier writes them.
func ExtensionFiles() ([]string, error) {
	files, err := panelFiles()
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = f.name
	}
	return names, err
}
