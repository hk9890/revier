// Package state persists what revier learned at runtime rather than what the
// user declared: which project was focused last, and which instance each target
// landed on.
//
// It is separate from config because it is written by revier and owned by the
// machine, not edited by the user and owned by the repository.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/hk9890/revier/internal/fsutil"
	"github.com/hk9890/revier/pkg/revier"
)

// State is the whole persisted document.
type State struct {
	// Current is the project revier focused last. It is how a keybinding knows
	// which project `revier go editor` means: the focused window cannot answer
	// it, because when you press the key to come back, the editor is focused
	// and not the workspace.
	Current revier.ProjectName `json:"current,omitempty"`

	// Bound maps a project's targets to the instance each last landed on.
	// A key is stable across an application's title changes because of it:
	// the rule finds a window once, the binding finds it after. Instance ids
	// do not survive an application restart, so a binding is dropped once its
	// instance is no longer listed.
	Bound map[revier.ProjectName]map[revier.TargetName]revier.TargetRef `json:"bound,omitempty"`

	// Launch is the last time revier launched a window without getting a ref
	// to it, so the window that appears shortly after can be bound to the
	// target. The process that launches may exit before the window appears;
	// the TUI reads this and finishes the job.
	Launch *Launch `json:"launch,omitempty"`

	// Late is every target's launch that left Launch with no window: another
	// launch replaced it, or it passed its window. A cold application opens
	// its windows minutes late and in any order, so each is kept for
	// LateWindow and bound to the one window its full rule alone matches.
	// Closing a project keeps its late launches: each is also the class hold
	// that stops another project taking the window, and the guard against a
	// second launch. So a late window can still bind to the closed project.
	Late []Launch `json:"late,omitempty"`

	// ShutDown is the full shutdown on record, until the person opens anything
	// again: the next surface offers to restore what it closed. A workspace an
	// agent started keeps it (decisions/0234).
	ShutDown *ShutDown `json:"shutdown,omitempty"`

	// Unclean is an end with no shutdown that the start dialog offered and
	// that its Not now, or a choice that opened another screen, set aside, so
	// that the next surface offers it again: the offer itself took what was last
	// seen off the disk. What ends the
	// shutdown on record ends it too, and so does a newer end that is offered.
	Unclean *Unclean `json:"unclean,omitempty"`

	// Unreached are the workspaces an agent started that the person has not
	// reached yet (decisions/0234).
	Unreached []Unreached `json:"unreached,omitempty"`

	// LastRun is the last run of a command target that moved focus: the
	// window the run left focus on, so that a second press of the target
	// goes home while focus is still there. One slot: every other press
	// clears it. It is kept across processes, because each desktop key
	// press is one, and not pruned: a window that is gone cannot have focus.
	LastRun *LastRun `json:"last_run,omitempty"`

	// Popup is the popup's window and the workarea it was last placed for, so
	// that a raise after a monitor change places it again.
	Popup *Popup `json:"popup,omitempty"`
}

// Popup is one window of the popup, by its id on the window host, and the
// size of the workarea it was placed for.
type Popup struct {
	Window   string      `json:"window"`
	Workarea revier.Size `json:"workarea"`
}

// LastRun is one run of a command target, and the window it moved focus to.
type LastRun struct {
	Project revier.ProjectName `json:"project"`
	Target  revier.TargetName  `json:"target"`
	Focused revier.TargetRef   `json:"focused"`
}

// ShutDown is a full shutdown: when it saved, and the session it saved,
// empty when it saved none.
type ShutDown struct {
	At      time.Time `json:"at"`
	Session string    `json:"session,omitempty"`
}

// Unclean is an end with no shutdown set aside on the start dialog: when
// what was last seen last changed, and the session the dialog offered.
type Unclean struct {
	At      time.Time `json:"at"`
	Session string    `json:"session"`
}

// Unreached is a workspace an agent started with no window, and when.
type Unreached struct {
	Ref revier.TargetRef `json:"ref"`
	At  time.Time        `json:"at"`
}

// MarkShutDown records a full shutdown. Only a shutdown of every project,
// all of each, is one: a project's close leaves the others open. A late
// launch stays: it is a window's, which a shutdown leaves to its
// application (decisions/0214), and its claim binds the window without
// ending the shutdown on record.
func (s *State) MarkShutDown(at time.Time, session string) {
	s.ShutDown = &ShutDown{At: at, Session: session}
	s.Unclean = nil
}

// ClearShutDown ends the shutdown on record, and an end with no shutdown
// set aside, and reports whether there was either. Anything the person opened
// since ends them, so a launch and a landing clear them too; a workspace an
// agent started does not (decisions/0234).
func (s *State) ClearShutDown() bool {
	had := s.ShutDown != nil || s.Unclean != nil
	s.ShutDown, s.Unclean = nil, nil
	return had
}

// Clone is a copy that shares nothing with s.
func (s *State) Clone() *State {
	c := &State{Current: s.Current}
	if s.Bound != nil {
		c.Bound = make(map[revier.ProjectName]map[revier.TargetName]revier.TargetRef, len(s.Bound))
		for p, targets := range s.Bound {
			c.Bound[p] = maps.Clone(targets)
		}
	}
	if s.Launch != nil {
		l := *s.Launch
		c.Launch = &l
	}
	c.Late = slices.Clone(s.Late)
	if s.ShutDown != nil {
		d := *s.ShutDown
		c.ShutDown = &d
	}
	if s.Unclean != nil {
		u := *s.Unclean
		c.Unclean = &u
	}
	c.Unreached = slices.Clone(s.Unreached)
	if s.LastRun != nil {
		r := *s.LastRun
		c.LastRun = &r
	}
	if s.Popup != nil {
		p := *s.Popup
		c.Popup = &p
	}
	return c
}

// Launch is one detached launch: which project, which target, when, and the
// class pattern of the target's window rule, so that a window of the
// class can be known for awaited without the project's rules.
type Launch struct {
	Project revier.ProjectName `json:"project"`
	Target  revier.TargetName  `json:"target"`
	Class   string             `json:"class,omitempty"`
	At      time.Time          `json:"at"`
}

// Root reports the state directory, honouring REVIER_STATE_HOME and then
// XDG_STATE_HOME. The override is what lets a test and scripts/drive keep off
// the user's real state.
func Root() (string, error) {
	if r := os.Getenv("REVIER_STATE_HOME"); r != "" {
		return r, nil
	}
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "revier"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".local", "state", "revier"), nil
}

func path(stateRoot string) string { return filepath.Join(stateRoot, "state.json") }

// ErrCorrupt is returned, together with an empty state, for a state file that
// does not parse.
var ErrCorrupt = errors.New("state file does not parse; starting from an empty state")

// Load reads the state. A missing file is an empty state, not an error: the
// first run of revier has none. A file that does not parse is discarded
// rather than fatal: Load returns an empty state and ErrCorrupt. Refusing to
// start over it would be worse than losing what it held, the bindings and a
// shutdown on record included, but the loss is the caller's to log. A launch
// with no target, which release 0.44 and older recorded, is dropped: no window
// binds to it, and it would hold back a rename or delete of its project. So is
// a binding on kitty, which those releases could run workspaces in: no host
// lists it, so no settle would ever drop it, and on a machine with no window
// host it would stand in front of the instance a press opened.
func Load(stateRoot string) (*State, error) {
	b, err := os.ReadFile(path(stateRoot))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &State{}, nil
		}
		return nil, fmt.Errorf("read state: %w", err)
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return &State{}, fmt.Errorf("%w: %s: %w", ErrCorrupt, path(stateRoot), err)
	}
	if s.Launch != nil && s.Launch.Target == "" {
		s.Launch = nil
	}
	for _, targets := range s.Bound {
		maps.DeleteFunc(targets, func(_ revier.TargetName, ref revier.TargetRef) bool { return ref.Host == "kitty" })
	}
	return &s, nil
}

// Update applies a change to the state on disk under a lock and saves it when
// apply reports a change. Every process that writes state - the TUI, and each
// keypress's CLI process - reads, changes and saves it, so without the lock a
// launch one records between another's read and save is overwritten, and the
// next press opens a duplicate window. apply runs while the lock is held, so it
// does no I/O. A file that does not parse is applied to as the empty state Load
// returns, and replaced when apply changes it; the error is then Load's
// ErrCorrupt, returned with the state after the change.
func Update(stateRoot string, apply func(s *State) bool) (*State, error) {
	if err := os.MkdirAll(stateRoot, 0o755); err != nil {
		return nil, fmt.Errorf("create state dir: %w", err)
	}
	lock, err := os.OpenFile(filepath.Join(stateRoot, "state.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open state lock: %w", err)
	}
	defer func() { _ = lock.Close() }()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return nil, fmt.Errorf("lock state: %w", err)
	}
	s, loaded := Load(stateRoot)
	if loaded != nil && !errors.Is(loaded, ErrCorrupt) {
		return nil, loaded
	}
	if apply(s) {
		if err := s.Save(stateRoot); err != nil {
			return s, err
		}
	}
	return s, loaded
}

// Save writes the state atomically, so a crash mid-write cannot leave a
// truncated file that the next run has to discard.
func (s *State) Save(stateRoot string) error {
	if err := os.MkdirAll(stateRoot, 0o755); err != nil {
		return fmt.Errorf("create state dir: %w", err)
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	if err := fsutil.WriteFile(path(stateRoot), b, 0o644); err != nil {
		return fmt.Errorf("write state: %w", err)
	}
	return nil
}

// BindWindow is how long after a target's launch a window of its class is
// still bound to it: an editor's cold start takes this long, and the class
// filter makes a wrong binding unlikely.
const BindWindow = 60 * time.Second

// LateWindow is how long after a target's launch a late launch is kept for
// its window. It covers the cold start of an editor that opens several
// projects' windows at once, measured at six minutes.
const LateWindow = 10 * time.Minute

// Kept reports whether a late launch is still inside LateWindow at now.
func (l Launch) Kept(now time.Time) bool { return now.Before(l.At.Add(LateWindow)) }

// Pending reports whether l, the launch on record if any, is still inside its
// window at now: a window that appears can still be claimed for it, and until
// then it is not over. A launch stamped after now is pending: another process
// wrote it since now was read, or the clock stepped back, and a press that
// took it for over would launch a second copy.
func (l *Launch) Pending(now time.Time) bool {
	if l == nil || l.At.IsZero() {
		return false
	}
	return now.Sub(l.At) <= BindWindow
}

// Pending reports whether a launch of the project's target is still pending
// at now: a press that finds one must not launch the target again. A launch
// of another target can move it to Late inside its window, and it still
// holds the press back there. A late launch past its window does not: the
// user may press again, and the new launch replaces it.
func (s *State) Pending(p revier.ProjectName, t revier.TargetName, now time.Time) bool {
	of := func(l *Launch) bool { return l.Pending(now) && l.Project == p && l.Target == t }
	return of(s.Launch) || slices.ContainsFunc(s.Late, func(l Launch) bool { return of(&l) })
}

// Launched records a launch whose window has not appeared, and makes its
// project the current one. It is an open, so it ends the shutdown on record. A
// late launch of the same target is over: this one takes its place.
//
// There is one launch on record, so the launch of another target it replaces
// is set aside as late while it is kept, also past its window when no survey
// set it aside before. It returns the launch it replaced that was still
// pending at at, whose window a claim can now take only by its full rule, or
// nil.
func (s *State) Launched(p revier.ProjectName, t revier.TargetName, class string, at time.Time) (replaced *Launch) {
	if l := s.Launch; l != nil && (l.Project != p || l.Target != t) {
		if l.Kept(at) {
			s.SetAside(*l)
		}
		if l.Pending(at) {
			replaced = l
		}
	}
	s.dropLate(p, t)
	s.ClearShutDown()
	s.Current = p
	s.LastRun = nil
	s.Launch = &Launch{Project: p, Target: t, Class: class, At: at}
	return replaced
}

// SetAside keeps a target's launch that left Launch with no window as late.
func (s *State) SetAside(l Launch) { s.Late = append(s.Late, l) }

// ClaimLate binds the window that appeared for the i-th late launch to its
// target, and ends that launch.
func (s *State) ClaimLate(i int, ref revier.TargetRef) {
	l := s.Late[i]
	s.Bind(l.Project, l.Target, ref)
	s.Late = slices.Delete(s.Late, i, i+1)
}

func (s *State) dropLate(p revier.ProjectName, t revier.TargetName) {
	s.Late = slices.DeleteFunc(s.Late, func(l Launch) bool { return l.Project == p && l.Target == t })
}

// Landed records the instance a target opened on and makes its project the
// current one. It is an open, so it ends the shutdown on record.
func (s *State) Landed(p revier.ProjectName, t revier.TargetName, ref revier.TargetRef) {
	s.ClearShutDown()
	s.Reached(p, t, ref)
}

// Entered makes p the current project, for a person who reached its instance
// ref, already open. The first reach of a workspace an agent started is the
// person's open of it, so it ends the shutdown on record (decisions/0234). A
// reach of any other opens nothing and keeps it.
func (s *State) Entered(p revier.ProjectName, ref revier.TargetRef) {
	s.Current = p
	if _, unreached := s.UnreachedSince(ref); unreached {
		s.Shown(ref)
		s.ClearShutDown()
	}
}

// Shown removes the mark of the workspace ref: the person has it before them.
func (s *State) Shown(ref revier.TargetRef) {
	s.Unreached = slices.DeleteFunc(s.Unreached, func(u Unreached) bool { return key(u.Ref) == key(ref) })
}

// StartedUnshown marks the workspace ref, which an agent started at at, as one
// the person has not reached.
func (s *State) StartedUnshown(ref revier.TargetRef, at time.Time) {
	s.Unreached = append(s.Unreached, Unreached{Ref: ref, At: at})
}

// UnreachedSince is when an agent started the workspace ref, and whether the
// person has not reached it since.
func (s *State) UnreachedSince(ref revier.TargetRef) (time.Time, bool) {
	i := slices.IndexFunc(s.Unreached, func(u Unreached) bool { return key(u.Ref) == key(ref) })
	if i < 0 {
		return time.Time{}, false
	}
	return s.Unreached[i].At, true
}

// Reached records the instance a press raised, already open, and makes its
// project the current one, as Entered does. A shutdown leaves windows open
// (decisions/0214), so a raise of one keeps the shutdown on record. Every
// binding of a target consumes its launch.
func (s *State) Reached(p revier.ProjectName, t revier.TargetName, ref revier.TargetRef) {
	s.Entered(p, ref)
	s.LastRun = nil
	s.Bind(p, t, ref)
	if s.Launch != nil && s.Launch.Project == p && s.Launch.Target == t {
		s.Launch = nil
	}
	s.dropLate(p, t)
}

// Claim binds the window that appeared for the launch on record to its
// target, and ends that launch.
func (s *State) Claim(ref revier.TargetRef) {
	s.Bind(s.Launch.Project, s.Launch.Target, ref)
	s.Launch = nil
	s.LastRun = nil
}

// RanCommand records a run of a command target that ended well, and makes
// its project the current one. focused is the window the run moved focus to,
// and the run is kept for the next press only when there is one. A run is no
// open: it launches, binds and saves nothing, so it leaves the launch and the
// shutdown on record as they are.
func (s *State) RanCommand(p revier.ProjectName, t revier.TargetName, focused revier.TargetRef) {
	s.Current = p
	s.LastRun = nil
	if !focused.IsZero() {
		s.LastRun = &LastRun{Project: p, Target: t, Focused: focused}
	}
}

// Forget removes everything recorded under a project, for a delete: a
// window the delete left open (decisions/0214) is then no binding of a
// project made later under the same name.
func (s *State) Forget(p revier.ProjectName) {
	if s.Current == p {
		s.Current = ""
	}
	delete(s.Bound, p)
	if s.Launch != nil && s.Launch.Project == p {
		s.Launch = nil
	}
	s.Late = slices.DeleteFunc(s.Late, func(l Launch) bool { return l.Project == p })
	if s.LastRun != nil && s.LastRun.Project == p {
		s.LastRun = nil
	}
}

// Rename moves everything recorded under a project to its new name.
func (s *State) Rename(from, to revier.ProjectName) {
	if s.Current == from {
		s.Current = to
	}
	if targets, ok := s.Bound[from]; ok {
		delete(s.Bound, from)
		s.Bound[to] = targets
	}
	if s.Launch != nil && s.Launch.Project == from {
		s.Launch.Project = to
	}
	for i := range s.Late {
		if s.Late[i].Project == from {
			s.Late[i].Project = to
		}
	}
	if s.LastRun != nil && s.LastRun.Project == from {
		s.LastRun.Project = to
	}
}

// Bind records where a target last landed.
func (s *State) Bind(p revier.ProjectName, t revier.TargetName, ref revier.TargetRef) {
	if s.Bound == nil {
		s.Bound = map[revier.ProjectName]map[revier.TargetName]revier.TargetRef{}
	}
	if s.Bound[p] == nil {
		s.Bound[p] = map[revier.TargetName]revier.TargetRef{}
	}
	s.Bound[p][t] = ref
}

// Dropped is one ref Prune dropped: its project, the target it was bound to,
// and the ref.
type Dropped struct {
	Project revier.ProjectName
	Target  revier.TargetName
	Ref     revier.TargetRef
}

// Prune drops bindings whose instances are gone, and the unreached mark of such
// an instance. It returns each binding it dropped, so that a later open of a
// target whose binding went has a line that says why. hosts are the hosts a survey listed and instances what it found.
// A ref on any other host is kept: a survey that did not ask its host - a TUI
// started over SSH, a window host that did not probe - cannot tell a closed
// window from one it never looked for.
//
// before is the state the survey started from. A ref it does not hold was
// written while the survey was listing, for a window that may have opened
// after the listing was taken, so it is kept for the next survey to judge.
func (s *State) Prune(hosts []string, instances []revier.Instance, before *State) []Dropped {
	asked := map[string]bool{}
	for _, h := range hosts {
		asked[h] = true
	}
	live := map[string]bool{}
	for _, inst := range instances {
		live[key(inst.Ref)] = true
	}
	known := before.refs()
	gone := func(ref revier.TargetRef) bool { return asked[ref.Host] && known[key(ref)] && !live[key(ref)] }

	var dropped []Dropped
	for project, targets := range s.Bound {
		for t, ref := range targets {
			if gone(ref) {
				delete(targets, t)
				dropped = append(dropped, Dropped{project, t, ref})
			}
		}
		if len(targets) == 0 {
			delete(s.Bound, project)
		}
	}
	s.Unreached = slices.DeleteFunc(s.Unreached, func(u Unreached) bool { return gone(u.Ref) })
	return dropped
}

// HeldByAnother reports whether a binding of a project other than p holds ref.
func (s *State) HeldByAnother(p revier.ProjectName, ref revier.TargetRef) bool {
	for project, targets := range s.Bound {
		for _, bound := range targets {
			if project != p && key(bound) == key(ref) {
				return true
			}
		}
	}
	return false
}

// Held reports whether the state holds ref: a binding of any project, or an
// unreached mark, which no window has.
func (s *State) Held(ref revier.TargetRef) bool { return s.refs()[key(ref)] }

// refs is every ref bound or marked unreached, by key. A nil state holds none.
func (s *State) refs() map[string]bool {
	out := map[string]bool{}
	if s == nil {
		return out
	}
	for _, targets := range s.Bound {
		for _, ref := range targets {
			out[key(ref)] = true
		}
	}
	for _, u := range s.Unreached {
		out[key(u.Ref)] = true
	}
	return out
}

// key is the identity used to compare refs across a save and load.
func key(ref revier.TargetRef) string { return ref.Host + "\x00" + ref.ID }
