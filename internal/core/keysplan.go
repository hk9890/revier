package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hk9890/revier/pkg/revier"
)

// ErrKeyConflict means the projects disagree about a key, so no install plan
// can be made.
var ErrKeyConflict = errors.New("the projects disagree about a key")

// ErrNoKeyWriter means the desktop can be read but not written.
var ErrNoKeyWriter = errors.New("this desktop's shortcuts cannot be changed by revier")

// KeyAction is what installing or removing does to one chord.
type KeyAction string

const (
	// KeyOK: the shortcut is already what revier would write.
	KeyOK KeyAction = "ok"
	// KeyCreate: nobody holds the chord, so revier writes its own.
	KeyCreate KeyAction = "create"
	// KeyUpdate: revier's own shortcut is there and runs the wrong command.
	KeyUpdate KeyAction = "update"
	// KeyEnable: revier's own shortcut is there and switched off.
	KeyEnable KeyAction = "enable"
	// KeyRename: revier's own shortcut is right, under a name an older revier
	// gave it.
	KeyRename KeyAction = "rename"
	// KeyTakeOver: somebody else's shortcut holds the chord. Needs force.
	KeyTakeOver KeyAction = "take over"
	// KeyClear: a desktop default holds the chord. Needs force, and changes a
	// setting of the desktop rather than another program's shortcut.
	KeyClear KeyAction = "clear"
	// KeyRemove: revier's own shortcut is there, and an uninstall gives its
	// chord back or an install finds that no target wants it any more.
	KeyRemove KeyAction = "remove"
	// KeyKeep: installing, and no target that was read wants revier's own
	// shortcut, but not every target was read, and one of the others can.
	KeyKeep KeyAction = "keep"
	// KeyAbsent: uninstalling, and there is nothing of revier's to remove.
	KeyAbsent KeyAction = "absent"
)

// Blocked reports whether the action needs --force.
func (a KeyAction) Blocked() bool { return a == KeyTakeOver || a == KeyClear }

// Writes reports whether the action changes anything.
func (a KeyAction) Writes() bool { return a != KeyOK && a != KeyAbsent && a != KeyKeep }

// KeyStep is one chord and what is to be done with it.
type KeyStep struct {
	// Chord and Target say which key this is, in revier's own vocabulary.
	Chord  Chord     `json:"chord"`
	Target string    `json:"target"`
	Action KeyAction `json:"action"`
	// Own is what happens to revier's own shortcut on the chord: created,
	// rewritten, switched on, or already right. Action says it too, except
	// on a take over or a clear, where Action is about what is displaced and
	// revier's own shortcut may exist already.
	Own KeyAction `json:"own,omitempty"`

	// Write is the shortcut revier would install. Zero when the step removes
	// rather than installs.
	Write revier.Binding `json:"-"`
	// Evict is what has to stop firing first: somebody else's shortcut on the
	// chord, or a desktop default on it. Empty when the chord is free.
	Evict []revier.Binding `json:"-"`
	// Drop is revier's own shortcut, to be deleted: revier removes what it
	// wrote and never what it did not.
	Drop []revier.Binding `json:"-"`
	// Old is each chord that runs the target now, and not once the step is done.
	Old []Chord `json:"old,omitempty"`
	// Kept is what was not read, on a KeyKeep step alone.
	Kept string `json:"kept,omitempty"`

	// HeldBy names what is in the way, for the line the command prints.
	HeldBy string `json:"held_by,omitempty"`
	// Undo is the command that puts a cleared desktop setting back. Empty
	// unless the action is KeyClear.
	Undo string `json:"undo,omitempty"`

	// Done and Err are filled by ApplyKeys. A step that was blocked by force,
	// or that had nothing to do, is neither.
	Done bool   `json:"done,omitempty"`
	Err  string `json:"error,omitempty"`
}

// KeyPlan is what a run of install or uninstall will do, before it does it.
// The same value is what the command prints afterwards, with Done and Err
// filled, so what was promised and what happened have one shape.
type KeyPlan struct {
	Desktop string    `json:"desktop"`
	Steps   []KeyStep `json:"steps"`
}

// Blocked counts the steps that need --force.
func (p KeyPlan) Blocked() int {
	n := 0
	for _, s := range p.Steps {
		if s.Action.Blocked() {
			n++
		}
	}
	return n
}

// bindingID is the name revier gives a shortcut it owns. It is stable across
// runs and unlike anything a desktop allocates for itself - GNOME numbers its
// own entries - so the two never claim the same storage.
func bindingID(target string) string {
	if target == PopupTarget {
		return bindingIDPrefix + triggerEntry
	}
	return bindingIDPrefix + target
}

const bindingIDPrefix = "revier-"

// triggerEntry is the id the trigger key's entry was written under when its
// row was named picker. It stays, so a changed trigger key moves that entry
// instead of leaving it on the old chord.
const triggerEntry = "picker"

// bindingLabel is what the desktop's settings window shows.
func bindingLabel(target string) string { return "revier: " + target }

// PlanInstallKeys works out what claiming the desktop keys would do, and
// changes nothing.
//
// It refuses when the projects disagree about a key, because installing either
// spelling of a disagreement is a guess. `revier setup status` reports the same
// disagreement and carries on; that is the difference between a report and a
// change.
//
// unread says what was not read that no project here shows, such as config.toml
// with a shared target it refused, and is empty where all was.
func (c *Core) PlanInstallKeys(ctx context.Context, projects []Project, trigger Chord, unread string) (KeyPlan, error) {
	report, bindings, err := c.keyState(ctx, projects, trigger)
	if err != nil {
		return KeyPlan{}, err
	}
	if err := conflicts(report); err != nil {
		return KeyPlan{}, err
	}
	held := index(bindings)

	plan := KeyPlan{Desktop: report.Desktop}
	for _, row := range report.Rows {
		plan.Steps = append(plan.Steps, installStep(row, held[row.Chord]))
	}
	entryPerStep(plan.Steps, bindings)
	plan.Steps = dropUnwanted(plan.Steps, bindings, cmp.Or(unread, notLoaded(projects)))
	return plan, nil
}

// dropUnwanted adds to an install the removal of each shortcut an earlier one
// wrote on a chord that no step is for. The old key of a target goes with the
// step that writes its new one, so a step that is held or fails leaves the target
// the key it had. Where unread says what was not read, any other shortcut can be
// the one of a key in there, and stays.
//
// It is stricter than owned: an entry a user made, or one of revier's that they
// gave another command, is theirs, though it can hold a chord revier may rewrite.
func dropUnwanted(steps []KeyStep, bindings []revier.Binding, unread string) []KeyStep {
	wanted := map[Chord]bool{}
	for _, s := range steps {
		wanted[s.Chord] = true
	}
	var out []KeyStep
	for _, b := range bindings {
		ch, target := storedChord(b), writtenFor(b)
		if target == "" || ch == "" || wanted[ch] {
			continue
		}
		i := slices.IndexFunc(steps, func(s KeyStep) bool { return s.Target == target && s.Action.Writes() })
		moves := i >= 0 && steps[i].Write.ID == b.ID
		switch {
		case unread != "" && !moves:
			out = append(out, KeyStep{Chord: ch, HeldBy: b.Label, Action: KeyKeep, Kept: unread})
			continue
		case i < 0:
			out = append(out, KeyStep{Chord: ch, HeldBy: b.Label, Action: KeyRemove, Drop: []revier.Binding{b}})
			continue
		case !moves:
			steps[i].Drop = append(steps[i].Drop, b)
		}
		if b.Enabled {
			steps[i].Old = append(steps[i].Old, ch)
		}
	}
	return append(steps, out...)
}

// writtenCommand is each command revier writes for a desktop key, and wrote up to
// v0.5.0: the target's name is in one of the two groups, and in none for the
// popup's.
var writtenCommand = regexp.MustCompile(`^sh -lc "revier(?: go ([A-Za-z0-9][A-Za-z0-9._-]*) --picker|-go ([A-Za-z0-9][A-Za-z0-9._-]*)| popup|-popup)"$`)

// writtenFor is the target whose key an install wrote b for, PopupTarget for the
// popup's, and empty for a shortcut that a user made or changed.
func writtenFor(b revier.Binding) string {
	name := writtenCommand.FindStringSubmatch(b.Command)
	if b.Source != revier.BindingCustom || !strings.HasPrefix(b.ID, bindingIDPrefix) || name == nil {
		return ""
	}
	switch target := cmp.Or(name[1], name[2]); target {
	case "":
		return PopupTarget
	case PopupTarget:
		return "target popup" // an older revier gave it a key; no step has this name
	default:
		return target
	}
}

// notLoaded says which project has a key that is not known, empty for none.
func notLoaded(projects []Project) string {
	for _, p := range projects {
		refused := slices.ContainsFunc(p.compiled, func(t compiledTarget) bool { return t.err != nil })
		if p.Unparsed || refused {
			return "project " + string(p.Name) + " did not load whole"
		}
	}
	return ""
}

// entryPerStep gives every step that creates a shortcut an entry no other step
// writes and nothing else is in.
//
// A new shortcut is named after its target, and that name can be in use. When
// a key moves between targets - home leaves ctrl+shift+u, web takes it - web
// rewrites the entry revier-home in place, and home's new key would be written
// to the same entry: one of the two keys is lost, and both steps report done.
// An entry that holds anything but the target's own shortcut is never
// overwritten either. The target's own on another chord is: moving it is what
// changing the key means.
func entryPerStep(steps []KeyStep, bindings []revier.Binding) {
	taken, holds := map[string]bool{}, map[string]string{}
	for _, b := range bindings {
		if b.Source == revier.BindingCustom {
			holds[b.ID] = writtenFor(b)
		}
	}
	for _, s := range steps {
		if s.Own != KeyCreate {
			taken[s.Write.ID] = true
		}
	}
	for i := range steps {
		s := &steps[i]
		if s.Own != KeyCreate {
			continue
		}
		free := func(id string) bool {
			target, there := holds[id]
			return !taken[id] && (!there || target == s.Target)
		}
		id := s.Write.ID
		for n := 2; !free(id); n++ {
			id = fmt.Sprintf("%s-%d", s.Write.ID, n)
		}
		s.Write.ID = id
		taken[id] = true
	}
}

// PlanUninstallKeys works out what releasing the desktop keys would do.
//
// It covers the chords revier wants and the ones it holds and no longer wants,
// so a renamed target does not leave a shortcut firing that nothing removes.
//
// One step per chord, not one per row: a step removes everything of revier's
// on its chord, so two rows sharing one - two orphans on the same key, or a
// configuration disagreement - would otherwise remove each entry twice and
// print the same line twice.
func (c *Core) PlanUninstallKeys(ctx context.Context, projects []Project, trigger Chord) (KeyPlan, error) {
	report, bindings, err := c.keyState(ctx, projects, trigger)
	if err != nil {
		return KeyPlan{}, err
	}
	held := index(bindings)

	plan := KeyPlan{Desktop: report.Desktop}
	seen := map[Chord]bool{}
	add := func(chord Chord, target string) {
		if seen[chord] {
			return
		}
		seen[chord] = true
		plan.Steps = append(plan.Steps, removeStep(chord, target, held[chord]))
	}
	for _, row := range report.Rows {
		add(row.Chord, row.Target)
	}
	for _, row := range report.Orphaned {
		add(row.Chord, "")
	}
	return plan, nil
}

// keyState is the one read both plans start from: the report `setup status`
// prints, plus the bindings behind it, because a plan acts on the shortcuts
// themselves and not on their labels.
//
// It does not refuse a configuration disagreement. Only installing has to
// choose between two spellings of one; removing what revier wrote is the same
// answer either way, and refusing there would leave a user unable to give the
// keys back until the file that disagrees is fixed.
func (c *Core) keyState(ctx context.Context, projects []Project, trigger Chord) (KeyReport, []revier.Binding, error) {
	if c.KeyBinder == nil {
		return KeyReport{}, nil, ErrNoKeyBinder
	}
	bindings, err := c.KeyBinder.List(ctx)
	if err != nil {
		return KeyReport{}, nil, err
	}
	return c.report(bindings, projects, trigger), bindings, nil
}

// conflicts turns the report's own marks into a refusal, naming every chord in
// one so the file can be fixed in a single pass.
func conflicts(report KeyReport) error {
	var named []string
	for _, r := range report.Rows {
		if r.Conflict {
			named = append(named, fmt.Sprintf("%s wants %s", r.Target, r.Chord))
		}
	}
	if len(named) == 0 {
		return nil
	}
	slices.Sort(named)
	return fmt.Errorf("%w: %s. `revier setup status` shows which projects ask for what",
		ErrKeyConflict, joinAnd(named))
}

func joinAnd(in []string) string {
	if len(in) == 1 {
		return in[0]
	}
	out := in[0]
	for _, s := range in[1 : len(in)-1] {
		out += ", " + s
	}
	return out + " and " + in[len(in)-1]
}

// installStep decides one chord, from what the report already worked out about
// it. The statuses and the actions are the same six cases seen from the two
// sides: what is true now, and what to do about it.
func installStep(row KeyRow, holders []revier.Binding) KeyStep {
	step := KeyStep{
		Chord:  row.Chord,
		Target: row.Target,
		HeldBy: row.HeldBy,
		Write: revier.Binding{
			ID:      bindingID(row.Target),
			Chord:   row.Chord.GNOME(),
			Command: row.Command,
			Label:   bindingLabel(row.Target),
			Enabled: true,
			Source:  revier.BindingCustom,
		},
	}

	switch row.Status {
	case KeyActive:
		// Not returned yet. revier's shortcut being right does not make the
		// key revier's while a desktop default sits on the same chord, and
		// the check below is what notices.
		step.Action = KeyOK
	case KeyStale:
		step.Action = KeyUpdate
	case KeyInert:
		step.Action = KeyEnable
	case KeyFree:
		step.Action = KeyCreate
	case KeyTaken:
		step.Action = KeyTakeOver
	case KeyBuiltin:
		step.Action = KeyClear
	}

	// What has to stop firing is read off the chord and not off the status.
	// A status names the holder a user has to act on first, and a desktop
	// default sitting beside revier's own stale entry is not that holder -
	// but it still fires, so rewriting the command without clearing it would
	// leave the key doing what it did before.
	step.Evict = otherHolders(holders)
	if len(step.Evict) > 0 {
		// Displacing something that is not revier's needs --force, whatever
		// the status was named after.
		if !step.Action.Blocked() {
			step.Action = KeyTakeOver
			if allBuiltin(step.Evict) {
				step.Action = KeyClear
			}
		}
		// What is in the way is what is displaced. The status names every
		// live shortcut on the chord, revier's own among them, and revier's
		// own is never switched off.
		step.HeldBy = holderNames(step.Evict)
	}
	step.Undo = undoFor(step.Evict)
	step.Own = KeyCreate

	// An update or an enable acts on revier's own entry where the desktop
	// already keeps it, so the write does not move it to a new place.
	if own, ok := ownHolder(holders); ok {
		step.Write.ID = own.ID
		step.Write.Where = own.Where
		step.Own = ownAction(own, step.Write)
	}
	if step.Action == KeyOK && step.Own == KeyRename {
		step.Action = KeyRename
	}
	return step
}

// ownAction is what an install does to revier's own shortcut: rewrite a
// command that is out of date, switch on one that is off, rename one an older
// revier wrote under another name, or leave it. Only an entry revier named is
// renamed: a shortcut a user bound by hand to revier's command keeps the name
// the user gave it.
func ownAction(own, want revier.Binding) KeyAction {
	switch {
	case own.Command != want.Command:
		return KeyUpdate
	case !own.Enabled:
		return KeyEnable
	case own.Label != want.Label && strings.HasPrefix(own.ID, bindingIDPrefix):
		return KeyRename
	default:
		return KeyOK
	}
}

// removeStep decides one chord for an uninstall. Only revier's own shortcuts
// are removed: everything else on the chord is somebody's configuration.
func removeStep(chord Chord, target string, holders []revier.Binding) KeyStep {
	step := KeyStep{Chord: chord, Target: target, Action: KeyAbsent}
	for _, b := range holders {
		if owned(b) {
			step.Drop = append(step.Drop, b)
		}
	}
	if len(step.Drop) > 0 {
		step.Action = KeyRemove
		step.HeldBy = step.Drop[0].Label
	}
	return step
}

// otherHolders is everything on the chord that is not revier's own: the
// shortcuts that have to stop firing before revier's can be the one that runs.
func otherHolders(holders []revier.Binding) []revier.Binding {
	var out []revier.Binding
	for _, b := range holders {
		if owned(b) {
			continue
		}
		if b.Source == revier.BindingCustom && !b.Enabled {
			// Switched off already: it fires on no press, so taking the chord
			// does not need it touched.
			continue
		}
		out = append(out, b)
	}
	return out
}

// allBuiltin reports whether everything to be evicted is a desktop default,
// which is the difference between taking a key from a program and changing a
// setting of the desktop.
func allBuiltin(evict []revier.Binding) bool {
	for _, b := range evict {
		if b.Source != revier.BindingBuiltin {
			return false
		}
	}
	return len(evict) > 0
}

// undoFor is the command that puts back every desktop default the step clears.
// A default is a setting rather than an entry, so nothing revier keeps and
// nothing the displaced program does will return it: this line is the only way
// back, and it is printed beside the key. A displaced custom shortcut has no
// such line: revier keeps no backup, and the tool that wrote it restores it.
func undoFor(evict []revier.Binding) string {
	var out []string
	for _, b := range evict {
		if b.Source == revier.BindingBuiltin {
			out = append(out, fmt.Sprintf("gsettings reset %s %s", b.Where, b.Label))
		}
	}
	return strings.Join(out, "; ")
}

// holderNames names what is being evicted, spelled the way the report spells
// it: a shortcut by its label, a desktop default by its setting.
func holderNames(evict []revier.Binding) string {
	names := make([]string, 0, len(evict))
	for _, b := range evict {
		if b.Source == revier.BindingBuiltin {
			names = append(names, b.Where+" "+b.Label)
			continue
		}
		names = append(names, b.Label)
	}
	return strings.Join(names, ", ")
}

// ownHolder is revier's own shortcut on the chord, if the desktop holds one.
func ownHolder(holders []revier.Binding) (revier.Binding, bool) {
	for _, b := range holders {
		if owned(b) {
			return b, true
		}
	}
	return revier.Binding{}, false
}

// ApplyKeys carries out a plan and returns it with each step marked.
//
// Without force, a step that would take a chord from something else is left
// undone rather than failing the run: a machine where three keys are free and
// one is a desktop default should get three keys. The caller reports what was
// skipped, and `revier setup status` shows the half state afterwards.
//
// A step that fails does not stop the ones after it. Each chord is independent,
// and stopping would leave the reason for the stop hidden behind the first
// failure.
func (c *Core) ApplyKeys(ctx context.Context, plan KeyPlan, force bool) KeyPlan {
	w, ok := c.KeyBinder.(revier.KeyWriter)
	if !ok {
		for i := range plan.Steps {
			plan.Steps[i].Err = ErrNoKeyWriter.Error()
		}
		return plan
	}

	for i := range plan.Steps {
		s := &plan.Steps[i]
		if !s.Action.Writes() || (s.Action.Blocked() && !force) {
			continue
		}
		if err := applyStep(ctx, w, *s); err != nil {
			s.Err = err.Error()
			continue
		}
		s.Done = true
	}
	return plan
}

// applyStep does one chord: what is in the way stops firing, then revier's own
// shortcut is written, then the key its target had goes. The order matters - a
// desktop that already refuses two shortcuts on one chord would refuse the write
// otherwise, and a write that fails leaves the target the key it had.
func applyStep(ctx context.Context, w revier.KeyWriter, s KeyStep) error {
	var off []revier.Binding
	for _, b := range s.Evict {
		if err := w.Disable(ctx, b); err != nil {
			return stranded(fmt.Errorf("switch off %s: %w", b.Label, err), off)
		}
		off = append(off, b)
	}
	if s.Action != KeyRemove {
		if err := w.Bind(ctx, s.Write); err != nil {
			return stranded(err, off)
		}
	}
	for _, b := range s.Drop {
		if err := w.Remove(ctx, b); err != nil {
			return fmt.Errorf("remove %s: %w", b.Label, err)
		}
	}
	return nil
}

// stranded is a failed step's error, naming what the step had already switched
// off. Those stay off - revier has no verb that switches somebody else's
// shortcut back on, and a desktop that just refused one write is not one to
// trust with another - so the key may now run nothing, and the line printed
// against it has to say why.
func stranded(err error, off []revier.Binding) error {
	if len(off) == 0 {
		return err
	}
	return fmt.Errorf("%w; %s switched off already and stays off, so the key may run nothing",
		err, holderNames(off))
}
