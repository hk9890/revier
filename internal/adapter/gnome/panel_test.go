// The panel extension's reader and writer against a recorder in place of
// gsettings and gnome-extensions, with the extension's directory under a
// scratch XDG_DATA_HOME. No GNOME Shell and no process, so the default layer
// runs it.
package gnome_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hk9890/revier/internal/adapter/gnome"
	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/statusrun"
	"github.com/hk9890/revier/pkg/revier"
)

// shell stands in for gsettings and gnome-extensions: settings holds the
// value of each org.gnome.shell key as gsettings prints it, state the State
// line of `gnome-extensions info`, empty for a shell that has not read the
// extension, and version its Version line, the embedded one when empty.
// gone is a session bus with no shell on it. calls records every command,
// joined.
type shell struct {
	settings map[string]string
	state    string
	version  string
	gone     bool
	// hang is a shell that answers info only when the context ends, and
	// noState one whose info prints no State line.
	hang, noState bool
	calls         []string
}

// extensionFiles are the files of the extension, in name order.
var extensionFiles = []string{"extension.js", "metadata.json",
	"revier-blocked-symbolic.svg", "revier-done-symbolic.svg", "revier-error-symbolic.svg",
	"revier-idle-symbolic.svg", "revier-unknown-symbolic.svg", "revier-working-symbolic.svg",
	"stylesheet.css"}

func newShell() *shell {
	return &shell{settings: map[string]string{
		"enabled-extensions":      "['other@example.org']",
		"disabled-extensions":     "@as []",
		"disable-user-extensions": "false",
	}}
}

func (s *shell) run(ctx context.Context, bin string, args ...string) ([]byte, error) {
	joined := strings.Join(append([]string{bin}, args...), " ")
	s.calls = append(s.calls, joined)
	switch {
	case bin == "gsettings" && args[0] == "get":
		return []byte(s.settings[args[2]] + "\n"), nil
	case bin == "gsettings" && args[0] == "set":
		s.settings[args[2]] = args[3]
		return nil, nil
	case s.gone:
		return nil, errors.New(joined + ": exit status 2: ")
	case s.hang:
		<-ctx.Done()
		return nil, errors.New(joined + ": signal: killed")
	case s.noState:
		return []byte(gnome.PanelUUID + "\n  Name: revier\n"), nil
	case s.state == "":
		return nil, errors.New(joined + ": exit status 2: Extension “" + gnome.PanelUUID + "” doesn't exist")
	case args[0] == "info":
		version := s.version
		if version == "" {
			version, _ = gnome.PanelVersion()
		}
		return []byte(gnome.PanelUUID + "\n  Name: revier\n  Version: " + version + "\n  Enabled: Yes\n  State: " + s.state + "\n"), nil
	}
	return nil, nil
}

func (s *shell) reader() *gnome.ShellPanel {
	p := &gnome.ShellPanel{}
	p.SetRunner(s.run)
	return p
}

func (s *shell) writer() *gnome.ShellPanelWriter {
	w := &gnome.ShellPanelWriter{}
	w.SetRunner(s.run)
	return w
}

// dataHome points XDG_DATA_HOME at a scratch directory and returns the
// extension's directory under it.
func dataHome(t *testing.T) string {
	t.Helper()
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	return filepath.Join(data, "gnome-shell", "extensions", gnome.PanelUUID)
}

// A machine with nothing of the extension's reads as no file, not enabled,
// and unknown to the shell.
func TestPanelReadsNothingInstalled(t *testing.T) {
	dir := dataHome(t)
	state, err := newShell().reader().Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if state.Dir != dir || state.Enabled || state.Loaded != revier.ShellPanelUnknown || state.UserExtensionsOff {
		t.Errorf("state = %+v", state)
	}
	names := make([]string, len(state.Files))
	for i, f := range state.Files {
		names[i] = f.Name
		if f.Exists || f.Current {
			t.Errorf("file %+v on an empty disk", f)
		}
	}
	if want := extensionFiles; !slices.Equal(names, want) {
		t.Errorf("files = %v, want %v", names, want)
	}
}

// A shell that runs and does not answer costs a read a part of its time, not
// all of it: the files and the settings are read, with the shell's state
// unknown.
func TestPanelReadsWithoutAShellThatHangs(t *testing.T) {
	dataHome(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		s := newShell()
		s.hang = true
		start := time.Now()
		state, err := s.reader().Read(ctx)
		if err != nil || state.Loaded != revier.ShellPanelUnknown {
			t.Errorf("Read = %q, %v; want unknown and no error", state.Loaded, err)
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("Read took %s of the 20s", took)
		}
	})
}

// Write puts every file in place, each one current; a file changed after it
// reads as there and not current, and Remove takes the directory.
func TestPanelWritesTheFilesAndRemovesThem(t *testing.T) {
	dir := dataHome(t)
	w := newShell().writer()
	if err := w.Write(t.Context()); err != nil {
		t.Fatal(err)
	}
	state, err := w.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range state.Files {
		if !f.Exists || !f.Current {
			t.Errorf("after Write: %+v", f)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "extension.js"), []byte("// old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if state, err = w.Read(t.Context()); err != nil {
		t.Fatal(err)
	}
	if f := state.Files[0]; f.Name != "extension.js" || !f.Exists || f.Current {
		t.Errorf("a changed file reads %+v", f)
	}
	if err := w.Remove(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Remove left %s: %v", dir, err)
	}
	if err := w.Remove(t.Context()); err != nil {
		t.Errorf("Remove of nothing = %v", err)
	}
}

// Enable lists the uuid in enabled-extensions and takes it out of
// disabled-extensions, and leaves every other entry as it was. It runs no
// gnome-extensions: the running shell acts on the change of the settings.
func TestPanelEnablesThroughTheSettings(t *testing.T) {
	dataHome(t)
	s := newShell()
	s.state = "INACTIVE"
	s.settings["disabled-extensions"] = "['" + gnome.PanelUUID + "', 'x@example.org']"
	if err := s.writer().Enable(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.settings["enabled-extensions"]; got != "['other@example.org', '"+gnome.PanelUUID+"']" {
		t.Errorf("enabled-extensions = %s", got)
	}
	if got := s.settings["disabled-extensions"]; got != "['x@example.org']" {
		t.Errorf("disabled-extensions = %s", got)
	}
	if slices.ContainsFunc(s.calls, func(c string) bool { return strings.HasPrefix(c, "gnome-extensions") }) {
		t.Errorf("Enable ran gnome-extensions: %q", s.calls)
	}
}

// Disable takes the uuid out of both lists, so an uninstall leaves no trace
// of it in the shell's settings: the shell's own disable would put it in
// disabled-extensions.
func TestPanelDisables(t *testing.T) {
	dataHome(t)
	s := newShell()
	s.state = "ACTIVE"
	s.settings["enabled-extensions"] = "['" + gnome.PanelUUID + "', 'other@example.org']"
	s.settings["disabled-extensions"] = "['" + gnome.PanelUUID + "']"
	if err := s.writer().Disable(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.settings["enabled-extensions"]; got != "['other@example.org']" {
		t.Errorf("enabled-extensions = %s", got)
	}
	if got := s.settings["disabled-extensions"]; got != "@as []" {
		t.Errorf("disabled-extensions = %s", got)
	}
	if slices.ContainsFunc(s.calls, func(c string) bool { return strings.HasPrefix(c, "gnome-extensions") }) {
		t.Errorf("Disable ran gnome-extensions: %q", s.calls)
	}
}

// The probe refuses a session of another desktop, as the key binder's does,
// and one with no GNOME Shell on the session bus, as over ssh: there the
// settings read and the extension would never run. The settings' probe, which
// a status and an uninstall take, needs no shell and refuses another desktop
// alike, so XDG_CURRENT_DESKTOP=none keeps a run off the user's settings.
func TestPanelProbeNeedsARunningGNOMEShell(t *testing.T) {
	for _, tc := range []struct {
		name     string
		desktop  string
		gone     bool
		usable   bool
		settings bool
	}{
		{"GNOME", "ubuntu:GNOME", false, true, true},
		{"no desktop named", "", false, true, true},
		{"KDE", "KDE", false, false, false},
		{"none", "none", false, false, false},
		{"no shell on the bus", "GNOME", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CURRENT_DESKTOP", tc.desktop)
			s := newShell()
			s.gone = tc.gone
			if err := s.reader().Probe(t.Context()); (err == nil) != tc.usable {
				t.Errorf("Probe = %v, want usable %v", err, tc.usable)
			}
			s.calls = nil
			if err := s.reader().ProbeSettings(t.Context()); (err == nil) != tc.settings {
				t.Errorf("ProbeSettings = %v, want usable %v", err, tc.settings)
			}
			if !tc.settings && len(s.calls) != 0 {
				t.Errorf("ProbeSettings refused and ran %q", s.calls)
			}
		})
	}
}

// A shell that does not answer in the probe's time, or answers with no
// state, is not reported as no shell at all.
func TestPanelProbeTellsASlowShellFromNone(t *testing.T) {
	t.Setenv("XDG_CURRENT_DESKTOP", "GNOME")
	s := newShell()
	s.hang = true
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := s.reader().Probe(ctx); err == nil || !strings.Contains(err.Error(), "did not answer in time") {
		t.Errorf("Probe of a slow shell = %v, want it named slow", err)
	}
	s = newShell()
	s.noState = true
	if err := s.reader().Probe(t.Context()); err == nil || !strings.Contains(err.Error(), "printed no state") || strings.Contains(err.Error(), "not running") {
		t.Errorf("Probe of a shell with no state = %v, want the missing state", err)
	}
	s = newShell()
	s.gone = true
	if err := s.reader().Probe(t.Context()); err == nil || !strings.Contains(err.Error(), "not running in this session") {
		t.Errorf("Probe with no shell = %v, want no shell running", err)
	}
}

// gnome-extensions runs in the C locale, whose words info parses, and
// gsettings in the user's, so a uuid outside ASCII reads and writes back as
// it is.
func TestPanelRunsGsettingsInTheUsersLocale(t *testing.T) {
	if got := gnome.PanelEnv("/usr/bin/gnome-extensions"); !slices.Equal(got, []string{"LC_ALL=C"}) {
		t.Errorf("gnome-extensions env = %q, want the C locale", got)
	}
	if got := gnome.PanelEnv("gsettings"); got != nil {
		t.Errorf("gsettings env = %q, want the user's own", got)
	}
}

// A removal needs only the shell's settings: over ssh, with no desktop
// named and no shell on the bus, the writer can still remove the extension,
// and Read says no shell has read it.
func TestPanelRemovesWithNoShellRunning(t *testing.T) {
	dir := dataHome(t)
	t.Setenv("XDG_CURRENT_DESKTOP", "")
	s := newShell()
	w := s.writer()
	if err := w.Write(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.gone = true
	s.settings["enabled-extensions"] = "['" + gnome.PanelUUID + "', 'other@example.org']"
	if err := w.ProbeSettings(t.Context()); err != nil {
		t.Fatalf("ProbeSettings = %v, want removable", err)
	}
	state, err := w.Read(t.Context())
	if err != nil || state.Loaded != revier.ShellPanelUnknown || !state.Enabled {
		t.Fatalf("Read = %+v, %v; want enabled and unknown to the shell", state, err)
	}
	if err := w.Disable(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := w.Remove(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.settings["enabled-extensions"]; got != "['other@example.org']" {
		t.Errorf("enabled-extensions = %s", got)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Remove left %s: %v", dir, err)
	}
}

// A file revier does not write, left by another revier or the user, makes
// the directory stale, and Write removes it.
func TestPanelReadsAStrayFileAsStaleAndWriteRemovesIt(t *testing.T) {
	dir := dataHome(t)
	w := newShell().writer()
	if err := w.Write(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "schemas"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "prefs.js"), []byte("// old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	state, err := w.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var stray []revier.ShellPanelFile
	for _, f := range state.Files {
		if f.Name == "prefs.js" || f.Name == "schemas" {
			stray = append(stray, f)
		}
	}
	if len(stray) != 2 || slices.ContainsFunc(stray, func(f revier.ShellPanelFile) bool { return !f.Exists || f.Current }) {
		t.Errorf("stray entries read %+v, want both there and not current", stray)
	}
	if err := w.Write(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"prefs.js", "schemas"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Write left %s: %v", name, err)
		}
	}
}

// A shell that read a copy with another version-name than the embedded one
// holds an older copy, whatever state that copy is in: a broken one in
// ERROR is replaced at the next login too. The embedded one is no older
// copy.
func TestPanelReadsAShellThatHoldsAnOlderCopy(t *testing.T) {
	dataHome(t)
	for _, state := range []string{"ACTIVE", "ERROR", "OUT OF DATE"} {
		for _, tc := range []struct {
			version string
			old     bool
		}{{"", false}, {"0123456789ab", true}, {"1", true}} {
			s := newShell()
			s.state, s.version = state, tc.version
			got, err := s.reader().Read(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if got.LoadedOld != tc.old {
				t.Errorf("%s, version %q: loaded old %v, want %v", state, tc.version, got.LoadedOld, tc.old)
			}
		}
	}
}

// The shell's word for the extension's state reads as revier's: GNOME 45's
// ENABLED and the later ACTIVE are both active. disabled-extensions wins
// over enabled-extensions, as in the shell.
func TestPanelReadsTheShellsState(t *testing.T) {
	dataHome(t)
	for _, tc := range []struct {
		state string
		want  revier.ShellPanelLoad
	}{
		{"ACTIVE", revier.ShellPanelActive},
		{"ENABLED", revier.ShellPanelActive},
		{"ERROR", "error"},
		{"OUT OF DATE", "out of date"},
	} {
		s := newShell()
		s.state = tc.state
		s.settings["enabled-extensions"] = "['" + gnome.PanelUUID + "']"
		s.settings["disabled-extensions"] = "['" + gnome.PanelUUID + "']"
		s.settings["disable-user-extensions"] = "true"
		state, err := s.reader().Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if state.Loaded != tc.want || state.Enabled || !state.Disabled || !state.UserExtensionsOff {
			t.Errorf("%s: state = %+v, want loaded %q, switched off, not enabled, user extensions off", tc.state, state, tc.want)
		}
	}
}

// The metadata names the directory's uuid, which the shell requires, and
// the shell versions the extension runs on.
func TestTheExtensionMetadataNamesItsDirectory(t *testing.T) {
	raw, err := gnome.ExtensionFile("metadata.json")
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		UUID     string   `json:"uuid"`
		Versions []string `json:"shell-version"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.UUID != gnome.PanelUUID || !slices.Equal(meta.Versions, []string{"45", "46", "47", "48", "49", "50"}) {
		t.Errorf("metadata = %+v", meta)
	}
	names, err := gnome.ExtensionFiles()
	if err != nil {
		t.Fatal(err)
	}
	if want := extensionFiles; !slices.Equal(names, want) {
		t.Errorf("files = %v, want %v", names, want)
	}
}

// The extension knows a curtain by the class the core launches it with, so
// the two must name the same one: a curtain the extension does not know
// leaves every "is ready" notice of a restore on.
func TestTheExtensionKnowsTheCurtainClass(t *testing.T) {
	data, err := gnome.ExtensionFile("extension.js")
	if err != nil {
		t.Fatal(err)
	}
	if want := "const CURTAIN_CLASS = '" + core.CurtainClass + "';"; !strings.Contains(string(data), want) {
		t.Errorf("extension.js has no %q", want)
	}
}

// The extension places the button by the names [ui] panel_position takes,
// and starts at the config's default: a name the extension does not know
// leaves the button where it was.
func TestTheExtensionKnowsThePanelPositions(t *testing.T) {
	data, err := gnome.ExtensionFile("extension.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range core.PanelPositions {
		if want := "'" + p + "': ["; !strings.Contains(string(data), want) {
			t.Errorf("extension.js has no %q", want)
		}
	}
	if want := "const DEFAULT_POSITION = '" + core.PanelPositions[0] + "';"; !strings.Contains(string(data), want) {
		t.Errorf("extension.js has no %q", want)
	}
}

// The extension draws every agent state, in the order of their urgency as
// the TUI counts them, each by the summary's field of its name, with the
// word the TUI says it in, and with an icon file of its own: a state it does
// not know is a count the bar leaves out, and a word of its own says the
// state otherwise than the TUI does.
func TestTheExtensionDrawsEveryAgentState(t *testing.T) {
	data, err := gnome.ExtensionFile("extension.js")
	if err != nil {
		t.Fatal(err)
	}
	last := -1
	for s := revier.StatusBlocked; ; s-- {
		want := "{field: '" + s.String() + "', word: '" + core.StatusWord(s) + "'}"
		at := strings.Index(string(data), want)
		if at <= last {
			t.Errorf("extension.js has no %s after the state before it", want)
		}
		last = at
		if icon := "revier-" + s.String() + "-symbolic.svg"; !slices.Contains(extensionFiles, icon) {
			t.Errorf("the extension has no icon %s", icon)
		}
		if s == revier.StatusUnknown {
			break
		}
	}
}

// The extension draws a meter for a segment by the JSON key revier writes
// its value under: a key renamed on one side turns every meter into text.
func TestTheExtensionReadsTheMetersValue(t *testing.T) {
	data, err := gnome.ExtensionFile("extension.js")
	if err != nil {
		t.Fatal(err)
	}
	field, _ := reflect.TypeFor[statusrun.Segment]().FieldByName("Value")
	key, _, _ := strings.Cut(field.Tag.Get("json"), ",")
	if want := "typeof seg." + key + " !== 'number'"; key == "" || !strings.Contains(string(data), want) {
		t.Errorf("extension.js has no %q", want)
	}
}

// The extension colours the levels the TUI does: a level renamed on one side
// loses its colour in the bar.
func TestTheExtensionKnowsTheSegmentLevels(t *testing.T) {
	data, err := gnome.ExtensionFile("extension.js")
	if err != nil {
		t.Fatal(err)
	}
	want := "const LEVEL_CLASS = {" + statusrun.LevelWarning + ": 'revier-warning', " + statusrun.LevelCritical + ": 'revier-critical'};"
	if !strings.Contains(string(data), want) {
		t.Errorf("extension.js has no %q", want)
	}
}

// Each JSON key the extension reads of the summary is one `revier summary`
// writes: a key renamed on one side leaves the bar at '?', at its default
// place, or without the count or the status it held. The summary's structs
// are in package main, which no test can import, so the tags are read from
// the source.
func TestTheExtensionReadsKeysTheSummaryHas(t *testing.T) {
	data, err := gnome.ExtensionFile("extension.js")
	if err != nil {
		t.Fatal(err)
	}
	summary := filepath.Join("..", "..", "..", "cmd", "revier", "summary.go")
	segment := filepath.Join("..", "..", "statusrun", "statusrun.go")
	for _, tc := range []struct {
		file, typ string
		read      string // how the extension reads a key of the struct
	}{
		{summary, "summary", `\bsummary\??\.(\w+)`},
		{summary, "agentCounts", `\{field: '(\w+)'`},
		{summary, "panelSummary", `[^.]\bpanel\??\.(\w+)`},
		{segment, "Segment", `\bseg\.(\w+)`},
	} {
		keys := jsonKeys(t, tc.file, tc.typ)
		reads := regexp.MustCompile(tc.read).FindAllSubmatch(data, -1)
		if len(reads) == 0 {
			t.Errorf("extension.js has no match of %s", tc.read)
		}
		for _, read := range reads {
			if key := string(read[1]); !slices.Contains(keys, key) {
				t.Errorf("extension.js reads %q, which is no JSON key of %s: %q", key, tc.typ, keys)
			}
		}
	}
}

// jsonKeys is the JSON key of each field of the struct typ that the Go file
// at path declares.
func jsonKeys(t *testing.T, path, typ string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	ast.Inspect(f, func(n ast.Node) bool {
		spec, ok := n.(*ast.TypeSpec)
		if !ok || spec.Name.Name != typ {
			return true
		}
		for _, field := range spec.Type.(*ast.StructType).Fields.List {
			key, _, _ := strings.Cut(reflect.StructTag(strings.Trim(field.Tag.Value, "`")).Get("json"), ",")
			keys = append(keys, key)
		}
		return false
	})
	return keys
}

// The version-name is the first 12 hex digits of the sha256 of every other
// file, in name order: the shell reports the version-name of the copy it
// runs, and a copy older than the files on disk is told by it. After a
// change to any file but metadata.json, set it to what this test wants.
func TestTheExtensionVersionNamesItsFiles(t *testing.T) {
	names, err := gnome.ExtensionFiles()
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	for _, name := range names {
		if name == "metadata.json" {
			continue
		}
		data, err := gnome.ExtensionFile(name)
		if err != nil {
			t.Fatal(err)
		}
		h.Write(data)
	}
	want := hex.EncodeToString(h.Sum(nil))[:12]
	if got, err := gnome.PanelVersion(); err != nil || got != want {
		t.Errorf("metadata.json version-name = %q (%v), want %q", got, err, want)
	}
}

// The icons and the meter of the button grow with the desktop's text size, as
// its text does: their sizes are in em. The fill is a part of the track's width,
// so the script and the stylesheet name one width.
func TestTheIconsAndTheMeterScaleWithTheText(t *testing.T) {
	css, err := gnome.ExtensionFile("stylesheet.css")
	if err != nil {
		t.Fatal(err)
	}
	js, err := gnome.ExtensionFile("extension.js")
	if err != nil {
		t.Fatal(err)
	}
	track := regexp.MustCompile(`\.revier-meter-track \{\s*width: ([\d.]+)em;\s*height: [\d.]+em;`).FindSubmatch(css)
	if track == nil {
		t.Fatal("the meter's track has no size in em")
	}
	if want := "const METER_EM = " + string(track[1]) + ";"; !strings.Contains(string(js), want) {
		t.Errorf("extension.js has no %q", want)
	}
	if !strings.Contains(string(js), "${(METER_EM * seg.value).toFixed(2)}em") {
		t.Error("the meter's fill has no width in em")
	}
	for _, want := range []string{`\.revier-state-icon \{ icon-size: [\d.]+em;`, `\.revier-meter-fill \{ height: [\d.]+em;`} {
		if !regexp.MustCompile(want).Match(css) {
			t.Errorf("stylesheet.css has no %s", want)
		}
	}
}
