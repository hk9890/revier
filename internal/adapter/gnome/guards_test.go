// The whole set of commands each reader and each writer may run, pinned case
// by case: what passes, and the near misses that must not. A pure function,
// so the default layer runs it.
package gnome_test

import (
	"testing"

	"github.com/hk9890/revier/internal/adapter/gnome"
)

type guardCase struct {
	bin            string
	args           []string
	reader, writer bool
}

func checkGuards(t *testing.T, readOnly, writerAllows func(string, []string) error, cases []guardCase) {
	t.Helper()
	for _, tc := range cases {
		if got := readOnly(tc.bin, tc.args) == nil; got != tc.reader {
			t.Errorf("reader allows %q %q = %v, want %v", tc.bin, tc.args, got, tc.reader)
		}
		if got := writerAllows(tc.bin, tc.args) == nil; got != tc.writer {
			t.Errorf("writer allows %q %q = %v, want %v", tc.bin, tc.args, got, tc.writer)
		}
	}
}

func TestTheKeysGuardsAllowTheirSetAlone(t *testing.T) {
	checkGuards(t, gnome.KeysReadOnly, gnome.KeysWriterAllows, []guardCase{
		{"gsettings", []string{"get", "a", "b"}, true, true},
		{"gsettings", []string{"get"}, true, true},
		{"/usr/bin/gsettings", []string{"list-recursively", "a"}, true, true},
		{"dconf", []string{"dump", "/org/gnome/x/"}, true, true},
		{"gsettings", []string{"set", "a", "b", "c"}, false, true},
		{"dconf", []string{"write", "/a", "'b'"}, false, true},
		{"/usr/bin/dconf", []string{"reset", "-f", "/a/"}, false, true},
		{"dconf", []string{"load", "/org/gnome/"}, false, false},
		{"gsettings", []string{"reset", "a", "b"}, false, false},
		{"gsettings", []string{"reset-recursively", "a"}, false, false},
		{"dconf", []string{"list", "/a/"}, false, false},
		{"gsettings", nil, false, false},
		{"dconf", nil, false, false},
		{"/usr/bin/rm", []string{"-rf", "/"}, false, false},
		{"wctl", []string{"rules", "list"}, false, false},
	})
}

func TestTheRulesGuardsAllowTheirSetAlone(t *testing.T) {
	wctl := func(guard func([]string) error) func(string, []string) error {
		return func(_ string, args []string) error { return guard(args) }
	}
	checkGuards(t, wctl(gnome.RulesReadOnly), wctl(gnome.RulesWriterAllows), []guardCase{
		{"wctl", []string{"rules", "list"}, true, true},
		{"wctl", []string{"rules", "list", "--json", "--file", "/x"}, true, true},
		{"wctl", []string{"rules", "check", "--json"}, true, true},
		{"wctl", []string{"rules", "check", "--file", "/x"}, true, true},
		{"wctl", []string{"rules", "path", "--dir"}, true, true},
		{"wctl", []string{"rules", "remove", "0"}, false, true},
		{"wctl", []string{"rules", "remove"}, false, true},
		{"wctl", []string{"rules", "add", "-c", "x", "--overlay"}, false, false},
		{"wctl", []string{"rules", "apply"}, false, false},
		{"wctl", []string{"rules"}, false, false},
		{"wctl", []string{"list"}, false, false},
		{"wctl", []string{"place", "1", "0", "0", "10", "10"}, false, false},
		{"wctl", nil, false, false},
	})
}

func TestThePanelGuardsAllowTheirSetAlone(t *testing.T) {
	const shell = "org.gnome.shell"
	checkGuards(t, gnome.PanelReadOnly, gnome.PanelWriterAllows, []guardCase{
		{"gsettings", []string{"get", shell, "enabled-extensions"}, true, true},
		{"gsettings", []string{"get", shell, "disabled-extensions"}, true, true},
		{"gsettings", []string{"get", shell, "disable-user-extensions"}, true, true},
		{"gnome-extensions", []string{"info", gnome.PanelUUID}, true, true},
		{"/usr/bin/gnome-extensions", []string{"info", gnome.PanelUUID}, true, true},
		{"gsettings", []string{"set", shell, "enabled-extensions", "[]"}, false, true},
		{"/usr/bin/gsettings", []string{"set", shell, "disabled-extensions", "[]"}, false, true},
		{"gsettings", []string{"get", shell, "enabled-extensions", "x"}, false, false},
		{"gsettings", []string{"get", shell}, false, false},
		{"gsettings", []string{"get", shell, "favorite-apps"}, false, false},
		{"gsettings", []string{"get", "org.gnome.desktop.interface", "enabled-extensions"}, false, false},
		{"gsettings", []string{"set", shell, "enabled-extensions"}, false, false},
		{"gsettings", []string{"set", shell, "enabled-extensions", "[]", "x"}, false, false},
		{"gsettings", []string{"set", shell, "disable-user-extensions", "false"}, false, false},
		{"gsettings", []string{"set", shell, "favorite-apps", "[]"}, false, false},
		{"gnome-extensions", []string{"info", gnome.PanelUUID, "x"}, false, false},
		{"gnome-extensions", []string{"info", "other@example.org"}, false, false},
		{"gnome-extensions", []string{"enable", gnome.PanelUUID}, false, false},
		{"gnome-extensions", []string{"disable", gnome.PanelUUID}, false, false},
		{"gnome-extensions", []string{"uninstall", gnome.PanelUUID}, false, false},
		{"gsettings", nil, false, false},
		{"/usr/bin/rm", []string{"-rf", "/"}, false, false},
	})
}
