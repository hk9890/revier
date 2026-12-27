package config

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/plain"
)

// Terminal is the [terminal] table: the keys the terminal holds for revier,
// and what they do in a terminal window that is no project's workspace. A
// key left out has its default; one written empty is no key.
type Terminal struct {
	ShellKey *string      `toml:"shell_key"`
	AgentKey *string      `toml:"agent_key"`
	CloseKey *string      `toml:"close_key"`
	Outside  core.Outside `toml:"outside"`
}

// The defaults of [terminal]. The shell and agent keys are the chords the
// guide's hand-written terminal maps used; the close key is kitty's own
// close of a tab, whose meaning it keeps.
const (
	DefaultShellKey = "ctrl+shift+t"
	DefaultAgentKey = "ctrl+shift+z"
	DefaultCloseKey = "ctrl+shift+q"
)

// TermKeys is the terminal keys config.toml declares, each one a rule refused
// with its reason: the shell's, the default agent's, the close key, then each
// named agent's, in file order.
func (c *Config) TermKeys() []core.TermKey { return c.termKeys }

// Outside is what a terminal key does outside a workspace: core.OutsideTab,
// core.OutsideNone or core.OutsideAgent.
func (c *Config) Outside() core.Outside {
	if c.Terminal.Outside == "" {
		return core.OutsideTab
	}
	return c.Terminal.Outside
}

// OutsideKey is what a key that asks for agent does outside a workspace, empty
// agent the default one: with core.OutsideAgent it runs one of config.toml's
// named agents, whose commands no project renders there. Every other value
// runs none, so the agents are read for that one alone.
func (c *Config) OutsideKey(agent string) core.OutsideKey {
	k := core.OutsideKey{Outside: c.Outside(), Agent: agent}
	if k.Outside != core.OutsideAgent {
		return k
	}
	for _, t := range UsableAgents(c.Agents) {
		var a agentTable
		if recode(t, &a) == nil {
			k.Agents = append(k.Agents, core.NamedAgent{Name: a.Name, Command: a.Command})
		}
	}
	return k
}

// validateTerminal takes the terminal keys into termKeys and is why each
// refused one was refused: a chord that does not parse, or one an earlier key
// holds already. A value of outside that is none of the choices is the
// default, and a problem. refused is validateAgents' answer for c.Agents: a
// refused table's key is no key, and its refusal says so already.
func (c *Config) validateTerminal(refused []error) []error {
	var errs []error
	switch c.Terminal.Outside {
	case "", core.OutsideTab, core.OutsideNone, core.OutsideAgent:
	default:
		errs = append(errs, fmt.Errorf("terminal.outside: %q is none of %q, %q and %q", c.Terminal.Outside, core.OutsideTab, core.OutsideNone, core.OutsideAgent))
		c.Terminal.Outside = ""
	}
	held := map[core.Chord]string{}
	take := func(what, raw string, k core.TermKey) {
		if raw == "" {
			return
		}
		chord, err := core.ParseTermChord(raw)
		if prev, ok := held[chord]; err == nil && ok {
			err = fmt.Errorf("key %q is held by %s already", chord, prev)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", what, err))
			chord, k.Refused = core.Chord(plain.Line(raw)), withoutKey(err.Error())
		} else {
			held[chord] = what
		}
		k.Chord, k.Label = chord, what
		c.termKeys = append(c.termKeys, k)
	}
	orDefault := func(v *string, def string) string {
		if v == nil {
			return def
		}
		return *v
	}
	take("terminal.shell_key", orDefault(c.Terminal.ShellKey, DefaultShellKey), core.TermKey{Shell: true})
	take("terminal.agent_key", orDefault(c.Terminal.AgentKey, DefaultAgentKey), core.TermKey{})
	take("terminal.close_key", orDefault(c.Terminal.CloseKey, DefaultCloseKey), core.TermKey{Close: true})
	for i, t := range c.Agents {
		if refused[i] != nil {
			continue
		}
		name, _ := t["name"].(string)
		key, _ := t["key"].(string)
		take(fmt.Sprintf("agent %q key", name), key, core.TermKey{Agent: name})
	}
	return errs
}

// withoutKey is the refusal of a key without its opening, which names the key:
// a row prints the key beside it.
func withoutKey(refusal string) string {
	rest, ok := strings.CutPrefix(refusal, "key ")
	key, err := strconv.QuotedPrefix(rest)
	if !ok || err != nil {
		return refusal
	}
	if why, ok := strings.CutPrefix(rest[len(key):], ": "); ok {
		return why
	}
	return "it" + rest[len(key):]
}
