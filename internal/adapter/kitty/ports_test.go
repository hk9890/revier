package kitty_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/hk9890/revier/internal/adapter/kitty"
	"github.com/hk9890/revier/pkg/revier"
)

// kitty runs its programs and draws them, so one host is the runtime and the
// view over the same kitty processes, and each optional
// capability is on the half the core asks it of.
func TestKittyIsTheRuntimeAndTheViewWithTheirCapabilities(t *testing.T) {
	var rt revier.Runtime = &kitty.Host{}
	if !is[revier.Closer](rt) {
		t.Error("the kitty runtime is no Closer")
	}
	view, ok := rt.(revier.View)
	if !ok {
		t.Fatal("the kitty runtime is not its own view")
	}
	if !is[revier.PanelFocuser](view) || !is[revier.TabFocuser](view) || !is[revier.PanelFinder](view) {
		t.Error("the kitty view cannot focus a panel or a tab, or map a key's panel id")
	}
	if !view.Capabilities().OSWindows {
		t.Error("the kitty view does not claim OS windows")
	}
}

// Over hc, kitty is a view alone: it draws hc's terminals in windows of its
// own, maps a key's window to a terminal, and opens kitty's own tab outside a
// workspace, and runs no program of the runtime's.
func TestTheKittyViewOverAnotherRuntimeIsAViewAlone(t *testing.T) {
	var view revier.View = &kitty.View{}
	for name, ok := range map[string]bool{
		"Shower":       is[revier.Shower](view),
		"PanelFocuser": is[revier.PanelFocuser](view),
		"TabFocuser":   is[revier.TabFocuser](view),
		"PanelFinder":  is[revier.PanelFinder](view),
		"BesideOpener": is[revier.BesideOpener](view),
		"RecordKeeper": is[revier.RecordKeeper](view),
	} {
		if !ok {
			t.Errorf("the kitty view is no %s", name)
		}
	}
	if is[revier.Runtime](view) || is[interface {
		OpenTab(context.Context, revier.TargetRef, revier.Realization, map[string]string) (revier.PanelID, error)
	}](view) {
		t.Error("the kitty view runs programs")
	}
	if !view.Capabilities().OSWindows {
		t.Error("the kitty view does not claim OS windows")
	}
}

// With no display there is nothing to show a window on, so the view is not
// usable, and hc runs unshown, as over ssh.
func TestTheKittyViewNeedsADisplay(t *testing.T) {
	bin := t.TempDir()
	for _, name := range []string{"kitty", "kitten"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")
	view := &kitty.View{}
	if err := view.Probe(t.Context()); err == nil {
		t.Error("Probe with no display passed")
	}
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if err := view.Probe(t.Context()); err != nil {
		t.Errorf("Probe with a display: %v", err)
	}
}

func is[C any](v any) bool {
	_, ok := v.(C)
	return ok
}

// kitty is usable where kitty and kitten are installed: Open starts the
// workspace kitty itself, so a running kitty whose socket does not answer, as
// one that asks a password, does not make revier fall back to another
// runtime, and Probe asks no socket. Without kitty there is nothing to start.
func TestKittyIsUsableWhereKittyAndKittenAreInstalled(t *testing.T) {
	bin, asked := t.TempDir(), filepath.Join(t.TempDir(), "asked")
	write := func(name, script string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("kitten", "echo \"$@\" >> '"+asked+"'\nexit 1\n")
	t.Setenv("PATH", bin)
	h := &kitty.Host{}
	h.SetSockets(func() []string { return []string{"unix:/run/user/1000/kitty-4001"} })

	if err := h.Probe(context.Background()); err == nil {
		t.Error("Probe = nil without kitty on PATH, want an error: there is no kitty to start")
	}
	write("kitty", "exit 0\n")
	if err := h.Probe(context.Background()); err != nil {
		t.Errorf("Probe = %v, want kitty usable while a socket does not answer", err)
	}
	if b, err := os.ReadFile(asked); err == nil {
		t.Errorf("Probe ran kitten %q, want no socket asked", b)
	}
}
