// The wctl parsers, against output written inline. No GNOME session, no wctl
// binary and no recorded output, so the default layer runs it.
package gnome_test

import (
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/gnome"
)

// A hidden window is a window revier can raise unless mutter has not shown it
// yet: activate restores a minimized window and switches to one on another
// workspace. The active workspace is asked only when the answer depends on it.
func TestDecodeKeepsEveryHiddenWindowActivateCanRaise(t *testing.T) {
	cases := []struct {
		name   string
		window string
		keep   bool
		asks   bool
	}{
		{"shown", `"is_hidden": false, "workspace_index": 0`, true, false},
		{"minimized", `"is_hidden": true, "is_minimized": true, "workspace_index": 0`, true, false},
		{"on another workspace", `"is_hidden": true, "workspace_index": 1`, true, true},
		{"unshown on the active workspace", `"is_hidden": true, "workspace_index": 0`, false, true},
		{"unshown on no workspace", `"is_hidden": true, "workspace_index": -1`, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asked := false
			active := func() (int, bool) { asked = true; return 0, true }
			// Alone in the listing, so no shown window tells the workspace.
			raw := `[{"id": 1, "title": "session:revier", "wm_class": "kitty", ` + tc.window + `}]`
			got, err := (&gnome.Host{}).Decode([]byte(raw), active)
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			if kept := len(got) == 1; kept != tc.keep {
				t.Errorf("kept = %v, want %v", kept, tc.keep)
			}
			if asked != tc.asks {
				t.Errorf("asked for the active workspace = %v, want %v", asked, tc.asks)
			}
		})
	}
}

// A title of the user's survives the decode as it went: the colon of a title
// template, a newline and a non-ASCII letter.
func TestDecodeKeepsAFreeTextTitle(t *testing.T) {
	const title = "session:shop: ü\nnext"
	raw := `[{"id": 1, "title": "session:shop: ü\nnext", "wm_class": "kitty", "is_hidden": false, "workspace_index": 0}]`
	got, err := (&gnome.Host{}).Decode([]byte(raw), onWorkspace(0))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if len(got) != 1 || got[0].Title != title || got[0].Ref.Title != title {
		t.Errorf("got %+v, want one window titled %q", got, title)
	}
}

// A minimized window says so: a press that raises the popup learns from it
// that the desktop hid it.
func TestDecodeReportsAMinimizedWindow(t *testing.T) {
	raw := `[
		{"id": 1, "title": "revier", "wm_class": "revier-popup", "is_hidden": true, "is_minimized": true, "workspace_index": 0},
		{"id": 2, "title": "session:revier", "wm_class": "kitty", "is_hidden": false, "is_minimized": false, "workspace_index": 0}
	]`
	got, err := (&gnome.Host{}).Decode([]byte(raw), onWorkspace(0))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if len(got) != 2 || !got[0].Minimized || got[1].Minimized {
		t.Errorf("got %+v, want the first window alone minimized", got)
	}
}

// A shown window tells the active workspace, so a desktop in use costs no
// second wctl call however many of its windows are on other workspaces.
func TestDecodeReadsTheActiveWorkspaceFromAShownWindow(t *testing.T) {
	raw := `[
		{"id": 1, "title": "editor", "is_hidden": false, "workspace_index": -1},
		{"id": 2, "title": "session:revier", "is_hidden": false, "workspace_index": 1},
		{"id": 3, "title": "session:setup", "is_hidden": true, "workspace_index": 0},
		{"id": 4, "title": "unshown", "is_hidden": true, "workspace_index": 1}
	]`
	asked := false
	got, err := (&gnome.Host{}).Decode([]byte(raw), func() (int, bool) { asked = true; return 0, true })
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if asked {
		t.Error("asked wctl for the active workspace; the shown window on workspace 1 says it")
	}
	var titles []string
	for _, inst := range got {
		titles = append(titles, inst.Title)
	}
	if want := "editor session:revier session:setup"; strings.Join(titles, " ") != want {
		t.Errorf("kept %v, want %s: the window on workspace 0 is on another workspace, the one on 1 is unshown", titles, want)
	}
}

// When the active workspace cannot be learned, a hidden window with a
// workspace is kept: dropped, a window on another workspace is not found.
func TestDecodeKeepsAHiddenWindowWhenTheWorkspaceIsUnknown(t *testing.T) {
	raw := `[{"id": 1, "title": "session:revier", "is_hidden": true, "workspace_index": 2}]`
	got, err := (&gnome.Host{}).Decode([]byte(raw), func() (int, bool) { return 0, false })
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("got %d instances, want the window kept", len(got))
	}
}

// Only an application's main window is listed: a splash or a dialog of the
// same class would otherwise be bound to a launch that waits for that window.
func TestDecodeKeepsOnlyNormalWindows(t *testing.T) {
	raw := `[
		{"id": 1, "title": "", "wm_class": "jetbrains-idea", "window_type_name": "splashscreen"},
		{"id": 2, "title": "Trust Project", "wm_class": "jetbrains-idea", "window_type_name": "dialog"},
		{"id": 3, "title": "revier", "wm_class": "jetbrains-idea", "window_type_name": "normal"}
	]`
	got, err := (&gnome.Host{}).Decode([]byte(raw), onWorkspace(0))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if len(got) != 1 || got[0].Ref.ID != "3" {
		t.Errorf("got %+v, want the normal window alone", got)
	}
}

// Nothing focused is a normal desktop state, so it must not error: the survey
// still has to render.
func TestDecodeFocusedNoFocus(t *testing.T) {
	ref, err := (&gnome.Host{}).DecodeFocused([]byte("null\n"))
	if err != nil {
		t.Errorf("DecodeFocused(null) errored: %v", err)
	}
	if !ref.IsZero() {
		t.Errorf("DecodeFocused(null) = %+v, want zero", ref)
	}
}

// Only null, which wctl prints for no focus, is a normal state: any other
// output that is not one window is a wctl that misbehaved.
func TestDecodeFocusedRejectsOtherOutput(t *testing.T) {
	for _, raw := range []string{"Error: extension not enabled\n", "", "[]", `[{"id":7,"title":"x"}]`, `{"title":"x"}`} {
		if _, err := (&gnome.Host{}).DecodeFocused([]byte(raw)); err == nil {
			t.Errorf("DecodeFocused(%q) took it for a window or for no focus", raw)
		}
	}
}
