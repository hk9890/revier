package gnome

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/pkg/revier"
)

// extension is the GNOME Shell extension revier installs: a button in the
// top bar that shows the agents' counts and the panel's status from `revier
// summary --json`, and runs `revier popup` on a click. It runs both through
// a login shell, as the desktop keys do, so the files are the same bytes on
// every machine.
//
// Its metadata.json carries a version-name that is a hash of the other
// files, which `gnome-extensions info` prints as the Version of the copy the
// shell runs: a copy the shell read before the files were last written
// prints another one. TestTheExtensionVersionNamesItsFiles fails when a file
// changed and the version-name did not.
//
//go:embed extension
var extension embed.FS

// The extension's identity, which is also the name of its directory, and the
// shell's settings that enable it.
const (
	panelUUID       = "revier@hk9890.github.io"
	shellSchema     = "org.gnome.shell"
	gnomeExtensions = "gnome-extensions"
)

// Panel reads revier's GNOME Shell extension: its files under the shell's
// extensions directory, the shell's settings, and what `gnome-extensions
// info` says of it.
//
// gsettings and gnome-extensions both write, so every command this type
// runs goes through exec, which allows readPanelCommands alone, as Keys
// does. The writes are PanelWriter's.
type Panel struct {
	// run runs a command and returns its standard output. Tests replace it;
	// production leaves it nil and runs the command on PATH, in the
	// environment panelEnv gives it.
	run func(ctx context.Context, bin string, args ...string) ([]byte, error)
}

func (p *Panel) Name() string { return "gnome" }

// Probe reports the extension installable: ProbeSettings passes,
// gnome-extensions is on PATH, and a GNOME Shell answers on the session bus.
// One reached over ssh or on a text console has the settings and no shell
// that would run the extension. A shell that does not answer in the probe's
// time, or answers with no state, is told apart from no shell at all.
func (p *Panel) Probe(ctx context.Context) error {
	if p.run == nil {
		if _, err := exec.LookPath(gnomeExtensions); err != nil {
			return fmt.Errorf("%s not on PATH: %w", gnomeExtensions, err)
		}
	}
	if err := p.ProbeSettings(ctx); err != nil {
		return err
	}
	_, err := p.info(ctx)
	switch {
	case err == nil, errors.Is(err, errNoState):
		return err
	case ctx.Err() != nil:
		return fmt.Errorf("GNOME Shell did not answer in time: %w", err)
	}
	return fmt.Errorf("GNOME Shell is not running in this session: %w", err)
}

// ProbeSettings reports the extension readable and removable: the session
// is GNOME's or names no desktop, gsettings is on PATH, and it reads the
// shell's settings. A read and a removal need no running shell: over ssh or
// on a text console a status still reads the files and the settings, and an
// uninstall still takes the button out of the next GNOME login. A session
// that names another desktop is refused, as Keys refuses it, so a run with
// XDG_CURRENT_DESKTOP=none reads and changes none of the shell's settings.
func (p *Panel) ProbeSettings(ctx context.Context) error {
	if err := gnomeSession(); err != nil {
		return err
	}
	if p.run == nil {
		if _, err := exec.LookPath(gsettings); err != nil {
			return fmt.Errorf("%s not on PATH: %w", gsettings, err)
		}
	}
	_, err := p.strv(ctx, "enabled-extensions")
	return err
}

// panelDir is the directory GNOME Shell loads the extension from:
// $XDG_DATA_HOME/gnome-shell/extensions/<uuid>, under ~/.local/share where
// XDG_DATA_HOME is not set.
func panelDir() (string, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		data = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(data, "gnome-shell", "extensions", panelUUID), nil
}

// panelFile is one file of the extension and the bytes revier writes.
type panelFile struct {
	name string
	data []byte
}

func panelFiles() ([]panelFile, error) {
	entries, err := extension.ReadDir("extension")
	if err != nil {
		return nil, err
	}
	out := make([]panelFile, len(entries))
	for i, e := range entries {
		data, err := extension.ReadFile(path.Join("extension", e.Name()))
		if err != nil {
			return nil, err
		}
		out[i] = panelFile{name: e.Name(), data: data}
	}
	return out, nil
}

// panelVersion is the version-name of the embedded metadata.json.
func panelVersion() (string, error) {
	raw, err := extension.ReadFile("extension/metadata.json")
	if err != nil {
		return "", err
	}
	var meta struct {
		Version string `json:"version-name"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return "", err
	}
	return meta.Version, nil
}

// strays is every entry of dir that revier does not write: a file an older
// or a newer revier wrote, or one the user added. revier owns the directory
// whole, and the shell may load such a file.
func strays(dir string, files []panelFile) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !slices.ContainsFunc(files, func(f panelFile) bool { return f.name == e.Name() }) {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// Read compares each file on disk with the one revier writes, counts every
// other entry of the directory as a file that is not current, and reads the
// three settings and the shell's state of the extension: four commands. With
// no shell that answers, Loaded is ShellPanelUnknown: no running shell has
// read the files, and the next one reads them when the session starts.
func (p *Panel) Read(ctx context.Context) (revier.ShellPanelState, error) {
	var state revier.ShellPanelState
	dir, err := panelDir()
	if err != nil {
		return state, err
	}
	state.Dir = dir
	files, err := panelFiles()
	if err != nil {
		return state, err
	}
	for _, f := range files {
		got := revier.ShellPanelFile{Name: f.name}
		data, err := os.ReadFile(filepath.Join(dir, f.name))
		switch {
		case err == nil:
			got.Exists, got.Current = true, bytes.Equal(data, f.data)
		case !errors.Is(err, fs.ErrNotExist):
			return state, err
		}
		state.Files = append(state.Files, got)
	}
	extra, err := strays(dir, files)
	if err != nil {
		return state, err
	}
	for _, name := range extra {
		state.Files = append(state.Files, revier.ShellPanelFile{Name: name, Exists: true})
	}
	enabled, err := p.strv(ctx, "enabled-extensions")
	if err != nil {
		return state, err
	}
	disabled, err := p.strv(ctx, "disabled-extensions")
	if err != nil {
		return state, err
	}
	// The shell's disabled-extensions wins over its enabled-extensions.
	state.Disabled = slices.Contains(disabled, panelUUID)
	state.Enabled = slices.Contains(enabled, panelUUID) && !state.Disabled
	off, err := p.exec(ctx, gsettings, "get", shellSchema, "disable-user-extensions")
	if err != nil {
		return state, err
	}
	state.UserExtensionsOff = strings.TrimSpace(string(off)) == "true"
	info, err := p.info(ctx)
	if err != nil {
		info = shellInfo{load: revier.ShellPanelUnknown}
	}
	state.Loaded = info.load
	// The shell replaces a copy it read only at the next login, whatever
	// its state: ERROR included. A Version line the shell did not print
	// says nothing of the copy.
	if info.load != revier.ShellPanelUnknown && info.version != "" {
		want, err := panelVersion()
		if err != nil {
			return state, err
		}
		state.LoadedOld = info.version != want
	}
	return state, nil
}

func (p *Panel) strv(ctx context.Context, key string) ([]string, error) {
	raw, err := p.exec(ctx, gsettings, "get", shellSchema, key)
	if err != nil {
		return nil, err
	}
	return gvariantList(string(raw)), nil
}

// shellInfo is what `gnome-extensions info` says of the copy of the
// extension the running shell read: its state, and the version-name of its
// metadata.
type shellInfo struct {
	load    revier.ShellPanelLoad
	version string
}

// info reads the State and Version lines of `gnome-extensions info`. GNOME
// Shell 45 says ENABLED where 46 and later say ACTIVE. A shell that has not
// read the extension says it does not exist, and exits non-zero; with no
// shell on the session bus the command prints nothing and exits non-zero,
// which is an error.
func (p *Panel) info(ctx context.Context) (shellInfo, error) {
	raw, err := p.exec(ctx, gnomeExtensions, "info", panelUUID)
	if err != nil {
		if strings.Contains(err.Error(), "doesn't exist") {
			return shellInfo{load: revier.ShellPanelUnknown}, nil
		}
		return shellInfo{}, err
	}
	var got shellInfo
	for line := range strings.Lines(string(raw)) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch key {
		case "Version":
			got.version = value
		case "State":
			switch word := strings.ToLower(value); word {
			case "active", "enabled":
				got.load = revier.ShellPanelActive
			default:
				got.load = revier.ShellPanelLoad(word)
			}
		}
	}
	if got.load == "" {
		return shellInfo{}, errNoState
	}
	return got, nil
}

// errNoState is a `gnome-extensions info` that exited 0 and printed no State
// line: a shell answered, with nothing Read parses.
var errNoState = fmt.Errorf("%s info %s printed no state", gnomeExtensions, panelUUID)

// PanelWriter is Panel with the writes: the files written or removed, and
// the extension enabled or disabled in the shell's settings.
type PanelWriter struct{ Panel }

// Write writes each file whole, over a temporary file beside it, then
// removes every other entry of the directory.
func (w *PanelWriter) Write(context.Context) error {
	dir, err := panelDir()
	if err != nil {
		return err
	}
	files, err := panelFiles()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range files {
		if err := fsutil.WriteFile(filepath.Join(dir, f.name), f.data, 0o644); err != nil {
			return err
		}
	}
	extra, err := strays(dir, files)
	if err != nil {
		return err
	}
	for _, name := range extra {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// Remove deletes the extension's directory, which is revier's whole.
func (w *PanelWriter) Remove(context.Context) error {
	dir, err := panelDir()
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// Enable puts the uuid in enabled-extensions and takes it out of
// disabled-extensions. A running shell acts on a change of either key, and
// enables an extension it has read at once; one it has not read it loads at
// the next login. `gnome-extensions enable` would refuse that extension on
// Wayland, where the shell reads no new extension until the next login.
func (w *PanelWriter) Enable(ctx context.Context) error {
	if err := w.setListed(ctx, "enabled-extensions", true); err != nil {
		return err
	}
	return w.setListed(ctx, "disabled-extensions", false)
}

// Disable takes the uuid out of both lists, and the running shell stops the
// extension on the change. `gnome-extensions disable` would put the uuid in
// disabled-extensions, where an uninstall would leave it for good.
func (w *PanelWriter) Disable(ctx context.Context) error {
	if err := w.setListed(ctx, "enabled-extensions", false); err != nil {
		return err
	}
	return w.setListed(ctx, "disabled-extensions", false)
}

// setListed rewrites the list key with the uuid in it or out of it. A list
// already as it should be is not written, and no other entry changes.
func (w *PanelWriter) setListed(ctx context.Context, key string, want bool) error {
	list, err := w.strv(ctx, key)
	if err != nil {
		return err
	}
	if slices.Contains(list, panelUUID) == want {
		return nil
	}
	if want {
		list = append(list, panelUUID)
	} else {
		list = slices.DeleteFunc(list, func(s string) bool { return s == panelUUID })
	}
	_, err = w.write(ctx, gsettings, "set", shellSchema, key, gvariantArray(list))
	return err
}

// readPanelCommands is every command Panel may run, and writePanelCommands
// every one PanelWriter adds to them. A gsettings set also takes the value.
var (
	readPanelCommands = [][]string{
		{gsettings, "get", shellSchema, "enabled-extensions"},
		{gsettings, "get", shellSchema, "disabled-extensions"},
		{gsettings, "get", shellSchema, "disable-user-extensions"},
		{gnomeExtensions, "info", panelUUID},
	}
	writePanelCommands = [][]string{
		{gsettings, "set", shellSchema, "enabled-extensions"},
		{gsettings, "set", shellSchema, "disabled-extensions"},
	}
)

func (p *Panel) exec(ctx context.Context, bin string, args ...string) ([]byte, error) {
	if err := panelCommand(readPanelCommands, bin, args); err != nil {
		return nil, err
	}
	return p.runCommand(ctx, bin, args...)
}

func (w *PanelWriter) write(ctx context.Context, bin string, args ...string) ([]byte, error) {
	if err := panelCommand(writePanelCommands, bin, args); err != nil {
		return nil, err
	}
	return w.runCommand(ctx, bin, args...)
}

// panelCommand refuses a command that is not one of allowed. The binary is
// matched on its base name, so one named by its path is held to the same
// rule.
func panelCommand(allowed [][]string, bin string, args []string) error {
	cmd := append([]string{filepath.Base(bin)}, args...)
	for _, a := range allowed {
		value := 0
		if a[1] == "set" {
			value = 1
		}
		if len(cmd) == len(a)+value && slices.Equal(cmd[:len(a)], a) {
			return nil
		}
	}
	return fmt.Errorf("gnome panel: %s %s is not allowed here", bin, strings.Join(args, " "))
}

func (p *Panel) runCommand(ctx context.Context, bin string, args ...string) ([]byte, error) {
	if p.run != nil {
		return p.run(ctx, bin, args...)
	}
	return execRunWith(ctx, panelEnv(bin), bin, args...)
}

// panelEnv is what a command of the panel adds to revier's environment.
// gnome-extensions runs in the C locale, whose words info parses. gsettings
// keeps the user's locale: in the C locale it prints each letter outside
// ASCII as '?', and setListed would write the list back with another
// extension's uuid changed.
func panelEnv(bin string) []string {
	if filepath.Base(bin) == gnomeExtensions {
		return []string{"LC_ALL=C"}
	}
	return nil
}
