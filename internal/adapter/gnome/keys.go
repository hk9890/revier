package gnome

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/hk9890/revier/internal/procgroup"
	"github.com/hk9890/revier/pkg/revier"
)

// Keys reads GNOME's keyboard shortcuts. It is a separate type from Host, and
// constructed separately, because it needs neither wctl nor the window control
// extension: shortcuts stay readable when the extension is down, which is
// exactly when a user asks what is bound.
//
// Everything here is a read. gsettings and dconf both write as well, so the
// commands this type may run are listed in one place, readKeys, and
// checked before each one runs.
type Keys struct {
	// run executes a command and returns its standard output. Tests replace
	// it; production leaves it nil and gets execRun.
	run func(ctx context.Context, bin string, args ...string) ([]byte, error)
}

func (k *Keys) Name() string { return "gnome" }

// Where GNOME keeps the shortcuts a user added.
const (
	customSchema = "org.gnome.settings-daemon.plugins.media-keys"
	customPath   = "/org/gnome/settings-daemon/plugins/media-keys/custom-keybindings/"
	customChild  = "org.gnome.settings-daemon.plugins.media-keys.custom-keybinding"
)

// builtinSchemas are the desktop's own shortcuts. A chord held here cannot be
// claimed without changing a GNOME default, which is why revier reports them
// rather than working around them. A schema this GNOME does not have is
// skipped, so an old or a new release both read.
var builtinSchemas = []string{
	"org.gnome.desktop.wm.keybindings",
	"org.gnome.shell.keybindings",
	"org.gnome.mutter.keybindings",
	"org.gnome.mutter.wayland.keybindings",
	customSchema,
}

// The two tools that read and write GNOME's settings.
const (
	gsettings = "gsettings"
	dconf     = "dconf"
)

// Probe reports GNOME shortcuts readable when gsettings is on PATH and the
// session is GNOME. dconf is checked too: without it the entries that exist in
// the store but are switched off cannot be seen, and reporting a chord as free
// when a disabled entry sits on it is worse than reporting nothing.
func (k *Keys) Probe(ctx context.Context) error {
	for _, bin := range []string{gsettings, dconf} {
		if _, err := exec.LookPath(bin); err != nil {
			return fmt.Errorf("%s not on PATH: %w", bin, err)
		}
	}
	if err := gnomeSession(); err != nil {
		return err
	}
	_, err := k.exec(ctx, gsettings, "get", customSchema, "custom-keybindings")
	return err
}

// gnomeSession refuses a session whose XDG_CURRENT_DESKTOP names a desktop
// other than GNOME: GNOME's settings may be on a machine that runs KDE or
// Sway, and nothing there reads them. An unset one passes, as over ssh.
func gnomeSession() error {
	if d := os.Getenv("XDG_CURRENT_DESKTOP"); d != "" && !strings.Contains(strings.ToUpper(d), "GNOME") {
		return fmt.Errorf("XDG_CURRENT_DESKTOP is %q, not GNOME", d)
	}
	return nil
}

// List reads every shortcut in a fixed number of commands: one dconf dump for
// the custom entries, one gsettings get for which of them are switched on, and
// one gsettings list-recursively per desktop schema. Nothing here scales with
// the number of projects.
func (k *Keys) List(ctx context.Context) ([]revier.Binding, error) {
	dump, err := k.exec(ctx, dconf, "dump", customPath)
	if err != nil {
		return nil, err
	}
	enabled, err := k.exec(ctx, gsettings, "get", customSchema, "custom-keybindings")
	if err != nil {
		return nil, err
	}
	out := decodeCustom(dump, enabled)

	for _, schema := range builtinSchemas {
		raw, err := k.exec(ctx, gsettings, "list-recursively", schema)
		if err != nil {
			// A schema this GNOME does not ship is not a failure. Every other
			// schema still reports, and a missing one holds no chord.
			continue
		}
		out = append(out, decodeBuiltin(raw)...)
	}
	return out, nil
}

// readKeys is every command this type is allowed to run. gsettings set and
// dconf write exist and are one typo away.
var readKeys = guard{name: "gnome keys", commands: [][]string{
	{gsettings, "get", anyArgs},
	{gsettings, "list-recursively", anyArgs},
	{dconf, "dump", anyArgs},
}}

func (k *Keys) exec(ctx context.Context, bin string, args ...string) ([]byte, error) {
	if err := readKeys.check(bin, args); err != nil {
		return nil, err
	}
	run := k.run
	if run == nil {
		run = execRun
	}
	return run(ctx, bin, args...)
}

// execRun runs a command and returns its standard output, also beside the
// error of one that exits non-zero: wctl prints its version document then too.
func execRun(ctx context.Context, bin string, args ...string) ([]byte, error) {
	return execRunWith(ctx, nil, bin, args...)
}

// execRunWith is execRun with env added to revier's own environment.
func execRunWith(ctx context.Context, env []string, bin string, args ...string) ([]byte, error) {
	var out, errb bytes.Buffer
	c := exec.CommandContext(ctx, bin, args...)
	c.Stdout, c.Stderr = &out, &errb
	if env != nil {
		c.Env = append(os.Environ(), env...)
	}
	// The context ends the command alone, and a child it left holding its
	// output would hold the wait past the context, so that wait is bounded.
	c.WaitDelay = time.Second
	// Wait reports that bounded wait as ErrWaitDelay only for a command that
	// exited 0: its change was applied, so the call succeeded.
	if err := procgroup.Run(c); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return out.Bytes(), fmt.Errorf("%s %s: %w", bin, strings.Join(args, " "), procgroup.Failed(err, errb.Bytes()))
	}
	return out.Bytes(), nil
}
