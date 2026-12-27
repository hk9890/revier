package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/popupswitch"
)

// The popup's surface listens where the press of the core revier builds
// sends the switch, and the socket's file goes with the surface.
func TestThePopupListensWhereThePressSendsTheSwitch(t *testing.T) {
	run := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", run)
	ln := listenForSwitch()
	if ln == nil {
		t.Fatal("listenForSwitch: no socket in a runtime directory")
	}
	defer func() { _ = ln.Close() }()
	c := newCore(nil, nil, nil)
	if err := c.PopupSurface.Tell(t.Context(), core.PopupSwitch{}); err != nil {
		t.Fatalf("Tell: %v", err)
	}
	if _, err := popupswitch.Await(ln); err != nil {
		t.Fatalf("Await: %v", err)
	}
	_ = ln.Close()
	if err := c.PopupSurface.Tell(t.Context(), core.PopupSwitch{}); err == nil {
		t.Error("Tell with the surface gone returned no error")
	}
	if entries, _ := os.ReadDir(run); len(entries) != 0 {
		t.Errorf("runtime directory after the close holds %v, want nothing", entries)
	}
}

// With no runtime directory the popup has no socket, and runs as before.
func TestThePopupHasNoSocketWithoutARuntimeDirectory(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	if ln := listenForSwitch(); ln != nil {
		_ = ln.Close()
		t.Error("listenForSwitch bound a socket with no runtime directory")
	}
}

// The popup's kitty runs the surface through env(1), with the marker on the
// surface's command alone, and the marker names the project resolved at the
// keypress: once the popup is up, the focused window is the popup itself.
// With none resolved the marker is still set, empty, since being set is what
// makes the surface the popup. A line in the colour it is given marks its edge,
// with the focus and without.
func TestPopupArgvMarksTheSurfaceWithItsProject(t *testing.T) {
	argv := popupArgv("/usr/bin/revier", "demo", "", "", "#45475a")
	want := []string{"kitty", "--class", core.PopupClass, "--title", "revier",
		"-o", "remember_window_size=no",
		"-o", "hide_window_decorations=yes",
		"-o", "clear_all_shortcuts=yes",
		"-o", "map=kitty_mod+c copy_to_clipboard",
		"-o", "map=kitty_mod+v paste_from_clipboard",
		"-o", "map=ctrl+c copy_and_clear_or_interrupt",
		"-o", "map=ctrl+v paste_from_clipboard",
		"-o", "draw_window_borders_for_single_window=yes",
		"-o", "window_border_width=1px",
		"-o", "window_margin_width=0",
		"-o", "single_window_margin_width=-1",
		"-o", "active_border_color=#45475a",
		"-o", "inactive_border_color=#45475a",
		"-e", "env", core.PopupEnv + "=demo", "/usr/bin/revier"}
	if !slices.Equal(argv, want) {
		t.Errorf("argv = %q, want %q", argv, want)
	}
	if argv := popupArgv("/usr/bin/revier", "", "", "", "#45475a"); !slices.Contains(argv, core.PopupEnv+"=") {
		t.Errorf("argv with no project = %q, want the marker set and empty", argv)
	}
}

// The popup's edge has the border colour of the theme config.toml names, as
// kitty reads a colour.
func TestThePopupsEdgeHasTheThemesBorderColour(t *testing.T) {
	root := t.TempDir()
	t.Setenv("REVIER_CONFIG_HOME", root)
	for text, want := range map[string]string{"": "#45475a", "[ui]\ntheme = \"catppuccin-latte\"\n": "#bcc0cc"} {
		if err := os.WriteFile(filepath.Join(root, "config.toml"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := popupBorder(); got != want {
			t.Errorf("popupBorder with config %q = %q, want %q", text, got, want)
		}
	}
}

// The popup's kitty has a control socket file only the user can reach,
// whatever kitty.conf names, and remote control is on for it alone. With no
// socket file, kitty.conf decides both:
// remote control on a socket it names could be open to every user. The
// options are before -e: what follows -e is the surface's command.
func TestPopupArgvPutsThePopupOnASocketFile(t *testing.T) {
	argv := popupArgv("/usr/bin/revier", "demo", "", "unix:/run/user/1000/kitty-{kitty_pid}", "#45475a")
	i := slices.Index(argv, "--listen-on")
	if i < 0 || argv[i+1] != "unix:/run/user/1000/kitty-{kitty_pid}" || i > slices.Index(argv, "-e") {
		t.Errorf("argv = %q, want --listen-on with the socket file, before -e", argv)
	}
	if j := slices.Index(argv, "allow_remote_control=socket-only"); j < 0 || j > slices.Index(argv, "-e") {
		t.Errorf("argv = %q, want remote control on for the socket file, before -e", argv)
	}
	if argv := popupArgv("/usr/bin/revier", "demo", "", "", "#45475a"); slices.Contains(argv, "allow_remote_control=socket-only") {
		t.Errorf("argv with no socket file = %q, want remote control left to kitty.conf", argv)
	}
}

// A pick of an agent goes to the surface in a variable of its own, beside
// the project's, on the surface's command alone.
func TestPopupArgvCarriesTheAgentPicked(t *testing.T) {
	argv := popupArgv("/usr/bin/revier", "demo", "demo:home:245", "", "#45475a")
	tail := argv[slices.Index(argv, "-e")+1:]
	want := []string{"env", core.PopupEnv + "=demo", core.PopupAgentEnv + "=demo:home:245", "/usr/bin/revier"}
	if !slices.Equal(tail, want) {
		t.Errorf("surface command = %q, want %q", tail, want)
	}
}

// The press that picks reaches the popup's surface where it listens, whole.
func TestThePopupListensWhereThePressSendsAPick(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	ln := listenForSwitch()
	if ln == nil {
		t.Fatal("listenForSwitch: no socket in a runtime directory")
	}
	defer func() { _ = ln.Close() }()
	c := newCore(nil, nil, nil)
	if err := c.PopupSurface.Tell(t.Context(), core.PopupPick{Project: "demo"}); err != nil {
		t.Fatalf("Tell: %v", err)
	}
	if msg, err := popupswitch.Await(ln); err != nil || msg != (core.PopupPick{Project: "demo"}) {
		t.Fatalf("Await = %+v, %v; want the project", msg, err)
	}
}
