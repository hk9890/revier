package config_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/hk9890/revier/internal/config"
	"github.com/hk9890/revier/internal/core"
)

func termConfig(t *testing.T, text string) *config.Config {
	t.Helper()
	cfg, err := config.Read(writeConfig(t, text))
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return cfg
}

func problemTexts(cfg *config.Config) []string {
	var out []string
	for _, err := range cfg.Problems {
		out = append(out, err.Error())
	}
	return out
}

// With no [terminal] table the shell, the default agent and the close of a
// tab have their keys, and a key outside a workspace opens a tab.
func TestTheTerminalKeysHaveDefaults(t *testing.T) {
	cfg := termConfig(t, "")
	want := []core.TermKey{
		{Chord: "ctrl+shift+t", Shell: true, Label: "terminal.shell_key"},
		{Chord: "ctrl+shift+z", Label: "terminal.agent_key"},
		{Chord: "ctrl+shift+q", Close: true, Label: "terminal.close_key"},
	}
	if got := cfg.TermKeys(); !slices.Equal(got, want) {
		t.Errorf("TermKeys = %+v, want %+v", got, want)
	}
	if got := cfg.Outside(); got != core.OutsideTab {
		t.Errorf("Outside = %q, want %q", got, core.OutsideTab)
	}
}

// A key written empty is no key, any spelling of a chord is read as the
// canonical one, and a named agent's key comes after the terminal's own.
func TestTheTerminalKeysAreRead(t *testing.T) {
	cfg := termConfig(t, `
[terminal]
shell_key = ""
agent_key = "Ctrl-Alt-A"
close_key = "ctrl-shift-w"
outside = "none"

[[agent]]
name = "dtop"
command = ["dtop"]
key = "ctrl-shift-d"

[[agent]]
name = "plain"
command = ["plain"]
`)
	if len(cfg.Problems) > 0 {
		t.Fatalf("Problems = %v", cfg.Problems)
	}
	want := []core.TermKey{
		{Chord: "ctrl+alt+a", Label: "terminal.agent_key"},
		{Chord: "ctrl+shift+w", Close: true, Label: "terminal.close_key"},
		{Chord: "ctrl+shift+d", Agent: "dtop", Label: `agent "dtop" key`},
	}
	if got := cfg.TermKeys(); !slices.Equal(got, want) {
		t.Errorf("TermKeys = %+v, want %+v", got, want)
	}
	if got := cfg.Outside(); got != core.OutsideNone {
		t.Errorf("Outside = %q, want %q", got, core.OutsideNone)
	}
}

// A key that does not parse, or that an earlier key holds, is refused alone;
// a refused agent has no key; an unknown outside is the default.
func TestABadTerminalKeyIsRefusedAlone(t *testing.T) {
	cfg := termConfig(t, `
[terminal]
agent_key = "ctrl+shift+t"
close_key = ""
outside = "window"

[[agent]]
name = "dtop"
command = ["dtop"]
key = "hyperish+d"

[[agent]]
name = "idle"
key = "ctrl+shift+i"

[[agent]]
name = "ok"
command = ["ok"]
key = "ctrl+shift+o"
`)
	want := []string{
		`agent "idle": has no command`,
		`terminal.outside: "window" is none of "tab", "none" and "agent"`,
		`terminal.agent_key: key "ctrl+shift+t" is held by terminal.shell_key already`,
		`agent "dtop" key: key "hyperish+d": unknown modifier "hyperish"`,
	}
	if got := problemTexts(cfg); !slices.Equal(got, want) {
		t.Errorf("Problems =\n%q\nwant\n%q", got, want)
	}
	wantKeys := []core.TermKey{
		{Chord: "ctrl+shift+t", Shell: true, Label: "terminal.shell_key"},
		{Chord: "ctrl+shift+t", Label: "terminal.agent_key", Refused: "it is held by terminal.shell_key already"},
		{Chord: "hyperish+d", Agent: "dtop", Label: `agent "dtop" key`, Refused: `unknown modifier "hyperish"`},
		{Chord: "ctrl+shift+o", Agent: "ok", Label: `agent "ok" key`},
	}
	if got := cfg.TermKeys(); !slices.Equal(got, wantKeys) {
		t.Errorf("TermKeys = %+v, want %+v", got, wantKeys)
	}
	if got := cfg.Outside(); got != core.OutsideTab {
		t.Errorf("Outside = %q, want %q", got, core.OutsideTab)
	}
}

// outside = "agent" is read, and a key outside a workspace gets config.toml's
// usable named agents in file order, their commands as written, templates
// unrendered: the first is the default agent's.
func TestOutsideAgentGetsConfigsNamedAgents(t *testing.T) {
	cfg := termConfig(t, `
[terminal]
outside = "agent"

[[agent]]
name = "claude"
command = ["claude"]

[[agent]]
name = "idle"

[[agent]]
name = "dtop"
command = ["dtop", "{{.Path}}"]
key = "ctrl+shift+d"
`)
	want := core.OutsideKey{Outside: core.OutsideAgent, Agent: "dtop", Agents: []core.NamedAgent{
		{Name: "claude", Command: []string{"claude"}},
		{Name: "dtop", Command: []string{"dtop", "{{.Path}}"}},
	}}
	if got := cfg.OutsideKey("dtop"); !reflect.DeepEqual(got, want) {
		t.Errorf("OutsideKey = %+v, want %+v", got, want)
	}
}

// The close key is refused on a chord an earlier key holds, and a named
// agent's key on its chord is refused in turn; written empty, it is no key.
func TestTheCloseKeyIsRefusedOnAClashAndOffWhenEmpty(t *testing.T) {
	cfg := termConfig(t, `
[terminal]
close_key = "ctrl+shift+z"

[[agent]]
name = "dtop"
command = ["dtop"]
key = "ctrl+shift+q"
`)
	want := []string{`terminal.close_key: key "ctrl+shift+z" is held by terminal.agent_key already`}
	if got := problemTexts(cfg); !slices.Equal(got, want) {
		t.Errorf("Problems =\n%q\nwant\n%q", got, want)
	}
	if got := cfg.TermKeys(); len(got) != 4 || got[2].Refused == "" || !got[2].Close || got[3].Agent != "dtop" || got[3].Refused != "" {
		t.Errorf("TermKeys = %+v, want the shell's, the agent's, the close key refused, and dtop's", got)
	}

	held := termConfig(t, "[[agent]]\nname = \"dtop\"\ncommand = [\"dtop\"]\nkey = \"ctrl+shift+q\"\n")
	if got := problemTexts(held); !slices.Equal(got, []string{`agent "dtop" key: key "ctrl+shift+q" is held by terminal.close_key already`}) {
		t.Errorf("Problems = %q, want dtop's key refused: the close key holds its chord", got)
	}

	off := termConfig(t, "[terminal]\nclose_key = \"\"\n")
	if slices.ContainsFunc(off.TermKeys(), func(k core.TermKey) bool { return k.Close }) {
		t.Errorf("TermKeys = %+v, want no close key", off.TermKeys())
	}
}

// A key on the double quote is refused alone, with a reason that names it: no
// spelling of it works in every map of kitty.
func TestATerminalKeyOnTheDoubleQuoteIsRefused(t *testing.T) {
	cfg := termConfig(t, "[terminal]\nclose_key = 'ctrl+\"'\n")
	// A row prints the key as it is written, so it holds no line break or tab.
	if got := termConfig(t, "[terminal]\nclose_key = \"ctrl+\\n\\tx\"\n").TermKeys(); got[2].Chord != "ctrl+ x" {
		t.Errorf("Chord = %q, want the key on one line", got[2].Chord)
	}
	if got, want := problemTexts(cfg), []string{`terminal.close_key: key "ctrl+\"": a terminal key cannot be on the double quote`}; !slices.Equal(got, want) {
		t.Errorf("problems = %q, want %q", got, want)
	}
	want := core.TermKey{Chord: `ctrl+"`, Close: true, Label: "terminal.close_key", Refused: "a terminal key cannot be on the double quote"}
	if got := cfg.TermKeys(); len(got) != 3 || got[2] != want {
		t.Errorf("TermKeys = %+v, want the close key last, as %+v", got, want)
	}
}
