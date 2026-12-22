package gnome

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hk9890/revier/pkg/revier"
)

// KeyWriter changes GNOME's keyboard shortcuts.
//
// It is a type of its own, and not three more methods on Keys, so that the
// read-only guard Keys carries stays true. `revier setup status` is handed a
// Keys and cannot reach a write from it whatever a later change does here.
//
// KeyWriter embeds Keys for Probe and List; every command of its own goes through
// writeKeys.
type KeyWriter struct{ Keys }

// writeKeys is every command KeyWriter may run: Keys' reads, and the writes it
// adds. dconf write and reset and gsettings set are those, and nothing else
// is: `dconf load` would rewrite a whole tree from one file, which is more
// than any operation on this type asks for.
var writeKeys = readKeys.with(
	[]string{gsettings, "set", anyArgs},
	[]string{dconf, "write", anyArgs},
	[]string{dconf, "reset", anyArgs},
)

func (w *KeyWriter) write(ctx context.Context, bin string, args ...string) ([]byte, error) {
	if err := writeKeys.check(bin, args); err != nil {
		return nil, err
	}
	run := w.run
	if run == nil {
		run = execRun
	}
	return run(ctx, bin, args...)
}

// Bind writes the three keys an entry is made of, then puts its path in the
// list GNOME acts on. The order matters: a path in the list whose entry is not
// yet written is a shortcut with no command, which GNOME reports as broken.
func (w *KeyWriter) Bind(ctx context.Context, b revier.Binding) error {
	if b.ID == "" {
		return errors.New("gnome keys: a shortcut needs an id")
	}
	if b.Chord == "" || b.Command == "" {
		return fmt.Errorf("gnome keys: %s needs a key and a command", b.ID)
	}
	path := customPath + b.ID + "/"
	for key, value := range map[string]string{
		"name": b.Label, "binding": b.Chord, "command": b.Command,
	} {
		if _, err := w.write(ctx, dconf, "write", path+key, quote(value)); err != nil {
			return err
		}
	}
	return w.setEnabled(ctx, path, true)
}

// Disable stops a shortcut firing and destroys nothing.
//
// A custom entry loses its place in the list GNOME acts on; every word of it
// stays in the store, so whatever wrote it puts it back. A built-in is a
// setting rather than an entry, and it can hold several keys: the one asked
// for is taken out of it and the others stay - `close ['<Alt>F4', '<Super>q']`
// keeps Alt+F4 when revier needs Super+Q. The command that returns it is what
// the caller prints, because nothing else will.
func (w *KeyWriter) Disable(ctx context.Context, b revier.Binding) error {
	if b.Source == revier.BindingBuiltin {
		return w.dropAccelerator(ctx, b)
	}
	if b.Where == "" {
		return errors.New("gnome keys: a shortcut needs a path to be switched off")
	}
	return w.setEnabled(ctx, b.Where, false)
}

// dropAccelerator rewrites a built-in setting without the one accelerator the
// binding stands for. A setting that no longer holds it is left alone.
func (w *KeyWriter) dropAccelerator(ctx context.Context, b revier.Binding) error {
	raw, err := w.write(ctx, gsettings, "get", b.Where, b.Label)
	if err != nil {
		return err
	}
	current := gvariantList(string(raw))
	kept := make([]string, 0, len(current))
	for _, chord := range current {
		if chord != b.Chord {
			kept = append(kept, chord)
		}
	}
	if len(kept) == len(current) {
		return nil
	}
	_, err = w.write(ctx, gsettings, "set", b.Where, b.Label, gvariantArray(kept))
	return err
}

// Remove deletes an entry: out of the list GNOME acts on, then the whole
// subtree. It is refused for a built-in, which has no entry to delete and
// whose key Disable takes out of its setting instead.
func (w *KeyWriter) Remove(ctx context.Context, b revier.Binding) error {
	if b.Source == revier.BindingBuiltin {
		return fmt.Errorf("gnome keys: %s is a desktop setting, not an entry to remove", b.Label)
	}
	if b.Where == "" {
		return errors.New("gnome keys: a shortcut needs a path to be removed")
	}
	if err := w.setEnabled(ctx, b.Where, false); err != nil {
		return err
	}
	_, err := w.write(ctx, dconf, "reset", "-f", b.Where)
	return err
}

// setEnabled rewrites the custom-keybindings list with the path in it or out
// of it. The list is read first and written whole, because that is the shape
// GNOME stores it in; a path that is already where it should be is left alone,
// so a second run writes nothing.
func (w *KeyWriter) setEnabled(ctx context.Context, path string, want bool) error {
	raw, err := w.write(ctx, gsettings, "get", customSchema, "custom-keybindings")
	if err != nil {
		return err
	}
	current := gvariantList(string(raw))

	out := make([]string, 0, len(current)+1)
	found := false
	for _, p := range current {
		// The trailing slash is compared away, as decodeCustom compares it
		// away when it reads the same list. GNOME writes the path with one
		// and accepts it without; a shortcut listed without one would
		// otherwise be readable as switched on and impossible to switch off.
		if samePath(p, path) {
			found = true
			if !want {
				continue
			}
		}
		out = append(out, p)
	}
	if want == found {
		return nil
	}
	if want {
		out = append(out, path)
	}

	_, err = w.write(ctx, gsettings, "set", customSchema, "custom-keybindings", gvariantArray(out))
	return err
}

// samePath compares two dconf directory paths, one of which may have been
// written without its trailing slash.
func samePath(a, b string) bool {
	return strings.TrimSuffix(a, "/") == strings.TrimSuffix(b, "/")
}

// quote renders a GVariant string literal. GNOME shortcut commands carry
// double quotes and shell syntax, and a single quote or a backslash in one
// would be read as syntax rather than as text without this.
func quote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	return "'" + r.Replace(s) + "'"
}

func gvariantArray(in []string) string {
	if len(in) == 0 {
		return "@as []"
	}
	quoted := make([]string, len(in))
	for i, s := range in {
		quoted[i] = quote(s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}
