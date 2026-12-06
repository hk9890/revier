//go:build live

// Layer L4: the embedded extension.js parses as an ES module, with node on
// PATH. gjs cannot load it outside the shell, whose resource:// imports it
// does not have, so a syntax error would otherwise ship as a button that
// never shows. A machine without node skips.
package gnome_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/hk9890/revier/internal/adapter/gnome"
)

func TestTheExtensionScriptParses(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node on PATH:", err)
	}
	src, err := gnome.ExtensionFile("extension.js")
	if err != nil {
		t.Fatal(err)
	}
	// .mjs, so node reads it as a module whatever its version.
	file := filepath.Join(t.TempDir(), "extension.mjs")
	if err := os.WriteFile(file, src, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), node, "--check", file).CombinedOutput(); err != nil {
		t.Errorf("node --check: %v\n%s", err, out)
	}
}
