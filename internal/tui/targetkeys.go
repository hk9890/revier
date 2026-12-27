package tui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// pressed is a keypress as a canonical chord, the form every configured key
// is compared in. bubbletea names a press its own way - a shifted letter as
// the capital it types, the space bar as `space` - so its name is parsed
// rather than compared as text. A paste, or a key that types several runes at
// once, is typed text and no chord.
func pressed(msg keyPress) (core.Chord, bool) {
	if msg.pasted || msg.Code == tea.KeyExtended {
		return "", false
	}
	c, err := core.ParseChord(msg.String())
	return c, err == nil
}

// targetKeys is the key vocabulary: what each press the terminal can deliver
// means, over every project. A target key means the same thing in every
// project - `ctrl-shift-o` is "editor" everywhere - so it is resolved against
// every project and not only the highlighted one. That is what lets a press on
// a project with no editor say so instead of doing nothing.
//
// A target key is a desktop key first, and a terminal without key
// disambiguation does not deliver every chord the desktop does
// (core.Chord.Terminal). There ctrl+shift+o reaches the surface as ctrl+o, so
// it is bound under ctrl+o - pressing the desktop key inside the surface then
// does what it does outside - unless ctrl+o already means something here: one
// of the surface's own keys, a query editing key, or a target that
// declares ctrl+o itself. Then it binds nothing here and stays a desktop key
// only. Where the terminal disambiguates, unfolds is true and every chord is
// bound as pressed.
//
// The second return is every chord a target declares as the chord itself,
// which is what tells a folded binding to yield. It comes back with the
// vocabulary so that no caller can derive one and forget the other; the footer
// reads it for each row it draws and must not rescan every project to do so.
func targetKeys(projects []core.Project, keys keyMap, unfolds bool) (map[core.Chord]revier.TargetName, map[core.Chord]bool) {
	type folded struct {
		sent core.Chord
		name revier.TargetName
	}
	out := map[core.Chord]revier.TargetName{}
	declared := map[core.Chord]bool{}
	var late []folded
	for _, p := range projects {
		for i, t := range p.Targets {
			// A refused target binds nothing (decisions/0085): the key it
			// carries may be the one another target holds, which is what it
			// was refused for.
			if p.TargetErr(i) != nil {
				continue
			}
			c, ok := chordName(t.Key)
			if !ok {
				continue
			}
			declared[c] = true
			sent, ok := c.Terminal(unfolds)
			switch {
			case !ok || keys.claims(sent):
			case sent == c:
				out[c] = t.Name
			default:
				late = append(late, folded{sent, t.Name})
			}
		}
	}
	for _, f := range late {
		if _, taken := out[f.sent]; !taken && !slices.Contains(queryKeys, string(f.sent)) {
			out[f.sent] = f.name
		}
	}
	return out, declared
}

// keyLabel is a target's key as the footer spells it, so the row, the pane
// and the legend agree. A key that does not parse is shown as written.
func keyLabel(key string) string {
	if c, err := core.ParseChord(key); err == nil {
		return string(c)
	}
	return key
}

// setupKeysNote is the footer after a write that changed a key: the install puts
// the one a target has now on the desktop, and takes away one that no target has.
const setupKeysNote = "run revier setup install to update the desktop's keys"

// rekeyed is the note where a write turned the target was into is, and the
// desktop's key for it is another one then: the key, however it is spelled, or
// the name that the key goes to. A target not there before or after the write is
// the zero value. On another machine's desktop the note is empty: the install there
// writes the keys of a desktop the person does not sit at.
func rekeyed(sf surface, was, is revier.Target) string {
	if sf.here != thisMachine || was.Key == "" && is.Key == "" || was.Name == is.Name && keyLabel(was.Key) == keyLabel(is.Key) {
		return ""
	}
	return setupKeysNote
}

// rekeyedBy is rekeyed for a delete that turned the projects was into is: a key
// that a target of another project has too stays on the desktop. A target the
// configuration refuses counts too: an install before it broke can have put its
// key there, and the next one leaves it while the target is in a file.
func rekeyedBy(sf surface, was, is []core.Project) string {
	type bound struct {
		target revier.TargetName
		key    core.Chord
	}
	keys := func(projects []core.Project) map[bound]bool {
		out := map[bound]bool{}
		for _, p := range projects {
			for _, t := range p.Targets {
				if c, err := core.ParseChord(t.Key); err == nil {
					out[bound{t.Name, c}] = true
				}
			}
		}
		return out
	}
	if sf.here != thisMachine || maps.Equal(keys(was), keys(is)) {
		return ""
	}
	return setupKeysNote
}

// joined is notes for the footer on its one line, without the empty ones.
func joined(notes ...string) string {
	return strings.Join(slices.DeleteFunc(notes, func(n string) bool { return n == "" }), "; ")
}

// typedDesktopKey is why a key typed for the desktop is refused, nil for none. A
// file that holds one with no modifier loads as before: the rule is the screens'.
func typedDesktopKey(typed string) error {
	c, err := core.ParseChord(typed)
	if err == nil && c.TakesPlainKey() {
		err = fmt.Errorf("%s needs ctrl, alt or super, else every program loses it", typed)
	}
	return err
}

// chordName is the key a target declares, in canonical form. A key that does
// not parse binds nothing here; the target that declares it is refused at
// load (decisions/0085), and `revier doctor` is where that is read. Neither
// does a key typed as text: filtering is the primary way through ninety
// projects, and a target bound to `o` must not swallow the `o` of `opencode`.
func chordName(key string) (core.Chord, bool) {
	c, err := core.ParseChord(key)
	if err != nil {
		return "", false
	}
	return c, !c.Typed()
}

// targetKey runs the target a chord means against the highlighted project.
// The second return says whether the key was one; a key no project binds is
// not handled here.
func (m Model) targetKey(msg keyPress) (Model, tea.Cmd, bool) {
	c, ok := pressed(msg)
	if !ok {
		return m, nil, false
	}
	if _, ok := m.tkeys[c]; !ok {
		return m, nil, false
	}
	next, cmd := m.goChord(c)
	return next, cmd, true
}

// unfolded is the chord pressed, where the press is not the key legacyKey
// folded it to, a target key binds it and the terminal reports key
// disambiguation: such a press is that target's. Otherwise it is none, and the
// folded press is all the surface reads.
func (m Model) unfolded(press, folded tea.KeyPressMsg) core.Chord {
	press.Mod &^= tea.ModCapsLock | tea.ModNumLock | tea.ModScrollLock
	c, ok := pressed(pressedKey(press))
	if !ok {
		return ""
	}
	if f, ok := pressed(pressedKey(folded)); ok && f == c {
		return ""
	}
	if _, bound := m.tkeys[c]; bound && m.unfolds {
		return c
	}
	return ""
}

// goChord runs the target the vocabulary binds c to against the highlighted
// project, unless its clone runs (stillCloning).
func (m Model) goChord(c core.Chord) (Model, tea.Cmd) {
	if next, refused := m.cloneRefused(); refused {
		return next, nil
	}
	v, ok := m.selected()
	if !ok {
		return m, nil
	}
	p, ok := m.project(v.Project.Name)
	if !ok {
		return m, nil
	}
	return m.goNamed(p, m.ownTarget(p, c, m.tkeys[c]))
}

// goNamed runs p's target name, or says p has none.
func (m Model) goNamed(p core.Project, name revier.TargetName) (Model, tea.Cmd) {
	for _, t := range p.Targets {
		if t.Name == name {
			cmd := m.goTarget(p, name)
			return opened(m, cmd)
		}
	}
	m.err = fmt.Errorf("%s has no %s target", p.Name, name)
	return m, nil
}

// goPressed runs the target name for the row under the cursor: the project
// of the row on the project list, or of the agent on the agent list. It is
// a target key the desktop took while the popup had the focus
// (core.Core.GoInPopup). A screen or a question over the list takes no
// target key, and takes none here.
func (m Model) goPressed(name revier.TargetName) (Model, tea.Cmd) {
	if m.confirm != "" || m.screen != nil {
		return m, nil
	}
	m.err = nil
	var project revier.ProjectName
	if m.agents.shown {
		it, ok := m.agents.selected()
		if !ok {
			return m, nil
		}
		project = it.project.Name
	} else {
		if next, refused := m.cloneRefused(); refused {
			return next, nil
		}
		v, ok := m.selected()
		if !ok {
			return m, nil
		}
		project = v.Project.Name
	}
	p, ok := m.project(project)
	if !ok {
		return m, nil
	}
	return m.goNamed(p, name)
}

// ownTarget is the target of p that the chord means where p binds the chord
// itself, else fallback, the name the vocabulary kept. Two projects may give
// one chord to two targets, and the highlighted project's own wins. A chord
// that folds to c binds under c only where no target declares c outright, as
// targetKeys binds it.
func (m Model) ownTarget(p core.Project, c core.Chord, fallback revier.TargetName) revier.TargetName {
	outright, folded := chordTarget(p, c, m.unfolds)
	switch {
	case outright != "":
		return outright
	case folded != "" && !m.tdeclared[c]:
		return folded
	}
	return fallback
}

// chordTarget is the first target of p that declares c outright, and the first
// whose chord folds to c.
func chordTarget(p core.Project, c core.Chord, unfolds bool) (outright, folded revier.TargetName) {
	for i, t := range p.Targets {
		if p.TargetErr(i) != nil {
			continue
		}
		tc, ok := chordName(t.Key)
		if !ok {
			continue
		}
		if tc == c {
			return t.Name, folded
		}
		if sent, ok := tc.Terminal(unfolds); ok && sent == c && folded == "" {
			folded = t.Name
		}
	}
	return "", folded
}

// setKeys derives the key vocabulary from the projects now loaded. Every path
// that changes the project list calls it: a chord means what the whole list
// declares, so a project added or dropped can change what a press does in
// another one.
func (m *Model) setKeys() {
	m.tkeys, m.tdeclared = targetKeys(m.projects, m.keys, m.unfolds)
}

// targetKeysOf is the highlighted project's own chords, for the footer. They
// are the keys that will do something on this row, so a desktop-only key is
// left out: the footer would name a key that does nothing here.
func (m Model) targetKeysOf(v revier.ProjectView) []targetKeyHelp {
	var out []targetKeyHelp
	p, _ := m.project(v.Project.Name)
	for _, t := range v.Targets {
		c, ok := chordName(t.Key)
		if !ok {
			continue
		}
		sent, ok := c.Terminal(m.unfolds)
		if !ok {
			continue
		}
		if name, bound := m.tkeys[sent]; bound && m.ownTarget(p, sent, name) == t.Name {
			out = append(out, targetKeyHelp{key: string(c), name: string(t.Name)})
		}
	}
	slices.SortFunc(out, func(a, b targetKeyHelp) int { return cmp.Compare(a.name, b.name) })
	return out
}

type targetKeyHelp struct {
	key  string
	name string
}
