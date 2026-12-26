// Package hosttest provides the fakes of the ports that layers L2 and L4 run
// against: the host, view, probes, key binder, terminal keys, window rules,
// shell panel and the core's ledger and popup surface; and Prepare, for the
// projects a test gives the core.
//
// It is the reason most of revier can be tested without a terminal, a
// compositor, or a screen: the core's behaviour - resolution, matching,
// run-or-raise, toggle-back - depends only on what a host reports, and a fake
// reports whatever a test needs. See docs/TESTING.md for the layer model.
package hosttest

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"sync"

	"github.com/hk9890/revier/pkg/revier"
)

// Fake is an in-memory Host. The zero value is unusable; construct it with New.
type Fake struct {
	mu sync.Mutex

	name      string
	instances []revier.Instance
	focused   revier.TargetRef
	nextID    int

	// ProbeErr makes Probe fail, so a test can exercise selection falling
	// through to the next adapter.
	ProbeErr error
	// InstancesErr makes Instances fail, for the survey error path.
	InstancesErr error
	// OpenErr makes Open fail, for the run half of run-or-raise.
	OpenErr error
	// FocusErr makes Focus fail and FocusedErr makes Focused fail, for the
	// raise half. PlaceErr makes Place fail.
	FocusErr   error
	FocusedErr error
	PlaceErr   error
	// Detached makes Open launch without a ref, as a window host does: the
	// window does not exist yet when the process starts, so there is nothing
	// to name.
	Detached bool
	// OnClose runs after a close is recorded and before it takes effect, so
	// a test can make a host go away in the middle of a shutdown.
	OnClose func(revier.TargetRef)
	// OnOpen runs after an open is recorded and before it takes effect, so
	// a test can hold a restore in the middle of its walk.
	OnOpen func(revier.Realization)
	// OnInstances runs before each listing, so a test can act while a
	// survey runs, such as the recheck before a shutdown's first close.
	OnInstances func()

	// Opened records every realization passed to Open, in order. A test
	// asserts on it to prove the core rendered templates before the host saw
	// them, and that run-or-raise ran rather than raised.
	Opened []revier.Realization
	// Focuses records every ref passed to Focus, in order.
	Focuses []revier.TargetRef
	// InstancesCalls counts Instances calls, so a test can assert that a
	// refresh costs one call whatever the project count.
	InstancesCalls int
	// FocusedCalls counts Focused calls, so a test can assert that a press
	// asks for the focused window once.
	FocusedCalls int
	// Placements records every geometry passed to Place, by ref. A window
	// host that cannot place windows leaves this nil, which is the
	// degradation a test also has to cover.
	Placements map[string][]string
	// Workarea and WorkareaHeight are the size WorkareaSize reports, and
	// WorkareaErr makes it fail.
	Workarea       int
	WorkareaHeight int
	WorkareaErr    error
	// Workareas are the sizes MonitorWorkarea reports, by monitor. One with
	// none has the primary's.
	Workareas map[int]revier.Size

	// Sent records every text a FakeRuntime was asked to type, in order.
	Sent []Sent
	// Screens is what a FakeRuntime's ReadPanel answers, by panel, and
	// ScreenErr makes it fail. ScreenReads records the panel of every call, in order.
	Screens     map[revier.PanelID]string
	ScreenErr   error
	ScreenReads []revier.PanelID
	// Tabs records every tab a FakeRuntime was asked to open, Splits every
	// split, and PanelFocuses every panel it was asked to focus, in order.
	Tabs         []Tab
	Splits       []Split
	PanelFocuses []revier.PanelID
	// OpenTabErr makes OpenTab and SplitPanel fail, for a tab or a split that
	// does not open in an instance that did.
	OpenTabErr error
	// Attach is what a FakeRuntime's AttachCommand answers.
	Attach  []string
	current map[string]revier.PanelID
	// OnSend runs after each SendText, so a test can make the agent react to
	// its prompt the way a real one does.
	OnSend func(panel revier.PanelID, text string)
	// SendErr makes SendText fail once Sent holds SendsBeforeErr calls, so a
	// test can lose the Enter after the text arrived. The count is of every
	// call in Sent, the ones from before SendErr was set included. A call
	// that fails types nothing: it is not in Sent and OnSend does not run.
	SendErr        error
	SendsBeforeErr int
	// FocusPanelErr makes FocusPanel fail, for a view that goes away between
	// opening a tab and showing it. A FocusPanel that fails is still in
	// PanelFocuses.
	FocusPanelErr error

	// Closed records every ref passed to Close and ClosedPanels every panel
	// passed to ClosePanel, in order. CloseErr makes both fail. Refuses holds
	// the instance ids a Close leaves listed.
	Closed       []revier.TargetRef
	ClosedPanels []revier.PanelID
	CloseErr     error
	Refuses      map[string]bool
	// EndsEmpty makes a FakeRuntime end an instance when ClosePanel closes
	// its last panel, as hc ends a session with its last terminal.
	EndsEmpty bool
	// Hidden records every ref passed to Hide, in order. HideErr makes it
	// fail.
	Hidden  []revier.TargetRef
	HideErr error

	// MonitorList is what Monitors reports, and MonitorsErr makes it fail.
	MonitorList []revier.Monitor
	MonitorsErr error
	// Covers records every Cover call and Aboves every Above call, in order.
	// CoverErr and AboveErr make them fail; a call that fails is recorded.
	Covers   []Cover
	Aboves   []Above
	CoverErr error
	AboveErr error
	// WindowOps records the Hide, Focus, Cover and Above calls together, in
	// order, as "hide <id>", "focus <id>", "cover <id> <monitor>" and
	// "above <id> on|off", so a test can assert on the order across them.
	WindowOps []string

	caps revier.Capabilities
}

// New returns a fake host with the given name.
func New(name string) *Fake {
	return &Fake{name: name, current: map[string]revier.PanelID{}}
}

// NewRuntime returns a fake that satisfies revier.Runtime and revier.View: a
// test gives it to the core as both, where it says nothing of the two apart, or
// as one of them.
func NewRuntime(name string) *FakeRuntime { return &FakeRuntime{Fake: New(name)} }

// FakeRuntime is a Fake that also reports a view's capabilities.
type FakeRuntime struct{ *Fake }

func (f *FakeRuntime) Capabilities() revier.Capabilities { return f.caps }

// SetCapabilities changes what the view reports, for tests of a view whose
// instances are OS windows.
func (f *FakeRuntime) SetCapabilities(c revier.Capabilities) { f.caps = c }

// AttachCommand answers Attach.
func (f *FakeRuntime) AttachCommand(revier.TargetRef) ([]string, error) { return f.Attach, nil }

// Sent is one SendText call.
type Sent struct {
	Ref   revier.TargetRef
	Panel revier.PanelID
	Text  string
}

// SendText records the text, then runs OnSend, or fails with SendErr.
func (f *FakeRuntime) SendText(_ context.Context, ref revier.TargetRef, panel revier.PanelID, text string) error {
	f.mu.Lock()
	if f.SendErr != nil && len(f.Sent) >= f.SendsBeforeErr {
		f.mu.Unlock()
		return f.SendErr
	}
	f.Sent = append(f.Sent, Sent{Ref: ref, Panel: panel, Text: text})
	on := f.OnSend
	f.mu.Unlock()
	if on != nil {
		on(panel, text)
	}
	return nil
}

// ReadPanel reports Screens for the panel, or ScreenErr.
func (f *FakeRuntime) ReadPanel(_ context.Context, _ revier.TargetRef, panel revier.PanelID) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ScreenReads = append(f.ScreenReads, panel)
	return f.Screens[panel], f.ScreenErr
}

// Draw makes ReadPanel answer screen for the panel from now on, as a program
// that draws what was typed does.
func (f *FakeRuntime) Draw(panel revier.PanelID, screen string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Screens == nil {
		f.Screens = map[revier.PanelID]string{}
	}
	f.Screens[panel] = screen
}

// Show opens nothing: as a view, a FakeRuntime shows every instance already. A
// test of a window that opens gives the core a FakeView.
func (f *FakeRuntime) Show(context.Context, revier.Instance, bool) (bool, error) { return false, nil }

// LastFocused recalls no panel.
func (f *FakeRuntime) LastFocused(context.Context, revier.TargetRef) []revier.PanelID { return nil }

// LastFocusedInstance cannot tell.
func (f *FakeRuntime) LastFocusedInstance(context.Context) (revier.TargetRef, error) {
	return revier.TargetRef{}, nil
}

// KeptRecords says of no record whether it was seen.
func (f *FakeRuntime) KeptRecords(context.Context) ([]revier.KeptRecords, error) { return nil, nil }

// HidePanels hides nothing.
func (f *FakeRuntime) HidePanels(context.Context, revier.TargetRef, []revier.PanelID) error {
	return nil
}

// Tab is one OpenTab call.
type Tab struct {
	Ref   revier.TargetRef
	Real  revier.Realization
	Vars  map[string]string
	Panel revier.PanelID
}

// Open is Fake.Open with the panels a runtime gives what it opens: one per
// panel spec, and the realization's vars on each as the spec's PanelVars
// gives them, which is how a real runtime reports back the mark the core set
// on them. Only a runtime's instances carry panels, so only a runtime's Open
// makes them.
func (f *FakeRuntime) Open(ctx context.Context, r revier.Realization) (revier.TargetRef, error) {
	ref, err := f.Fake.Open(ctx, r)
	if err != nil || ref.IsZero() {
		return ref, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.instances {
		if f.instances[i].Ref.ID != ref.ID {
			continue
		}
		var panels []revier.Panel
		for _, spec := range r.PanelSpecs() {
			f.nextID++
			panels = append(panels, revier.Panel{
				ID: revier.PanelID("p" + strconv.Itoa(f.nextID)), Kind: liveKind(spec),
				Title: spec.Title, Command: spec.Command, PID: 2000 + f.nextID,
				Vars: spec.PanelVars(r.Vars),
			})
		}
		f.instances[i].Panels = panels
		f.current[ref.ID] = panels[0].ID
	}
	return ref, nil
}

// liveKind is the kind a host reports for the panel it started from spec: a
// shell for a declared shell, and a tool for anything else. No host says
// agent of a live panel: whether a program is an agent is the probes' to say.
func liveKind(spec revier.PanelSpec) revier.PanelKind {
	if spec.Kind == revier.PanelShell {
		return revier.PanelShell
	}
	return revier.PanelTool
}

// OpenTab adds the tab's panels to the instance, in a tab of their own with
// vars on each as the spec's PanelVars gives them, and records the call.
func (f *FakeRuntime) OpenTab(_ context.Context, ref revier.TargetRef, r revier.Realization, vars map[string]string) (revier.PanelID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.OpenTabErr != nil {
		return "", f.OpenTabErr
	}
	for i := range f.instances {
		if f.instances[i].Ref.ID != ref.ID {
			continue
		}
		specs := r.Panels
		if len(specs) == 0 {
			specs = []revier.PanelSpec{{Kind: revier.PanelTool, Command: r.Launch}}
		}
		live := append([]revier.Panel(nil), f.instances[i].Panels...)
		var first revier.PanelID
		f.nextID++
		tab := "tab" + strconv.Itoa(f.nextID)
		for n, spec := range specs {
			f.nextID++
			panel := revier.Panel{ID: revier.PanelID("tab" + strconv.Itoa(f.nextID)), Kind: liveKind(spec), Title: spec.Title, Command: spec.Command, Tab: tab, Vars: spec.PanelVars(vars)}
			if n == 0 {
				first = panel.ID
			}
			live = append(live, panel)
		}
		f.instances[i].Panels = live
		f.Tabs = append(f.Tabs, Tab{Ref: ref, Real: r, Vars: vars, Panel: first})
		return first, nil
	}
	return "", fmt.Errorf("%s: no instance %s", f.name, ref.ID)
}

// Split is one SplitPanel call.
type Split struct {
	Ref    revier.TargetRef
	Beside revier.PanelID
	Spec   revier.PanelSpec
	Vars   map[string]string
	Panel  revier.PanelID
}

// SplitPanel adds a panel to the tab that holds beside, after the instance's
// others, and records the call. It fails with OpenTabErr, and with
// ErrPanelGone for a panel the instance does not hold.
func (f *FakeRuntime) SplitPanel(_ context.Context, ref revier.TargetRef, beside revier.PanelID, spec revier.PanelSpec, vars map[string]string) (revier.PanelID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.OpenTabErr != nil {
		return "", f.OpenTabErr
	}
	for i := range f.instances {
		at := slices.IndexFunc(f.instances[i].Panels, func(p revier.Panel) bool { return p.ID == beside })
		if f.instances[i].Ref.ID != ref.ID || at < 0 {
			continue
		}
		f.nextID++
		panel := revier.Panel{
			ID: revier.PanelID("split" + strconv.Itoa(f.nextID)), Kind: liveKind(spec), Title: spec.Title, Command: spec.Command,
			Tab: f.instances[i].Panels[at].Tab, Vars: spec.PanelVars(vars),
		}
		f.instances[i].Panels = append(slices.Clone(f.instances[i].Panels), panel)
		f.Splits = append(f.Splits, Split{Ref: ref, Beside: beside, Spec: spec, Vars: vars, Panel: panel.ID})
		return panel.ID, nil
	}
	return "", fmt.Errorf("%s: panel %s of %s: %w", f.name, beside, ref.ID, revier.ErrPanelGone)
}

// FocusPanel records the panel and makes it current in its instance, or fails
// with FocusPanelErr.
func (f *FakeRuntime) FocusPanel(_ context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.PanelFocuses = append(f.PanelFocuses, panel)
	if f.FocusPanelErr != nil {
		return f.FocusPanelErr
	}
	f.current[ref.ID] = panel
	return nil
}

// FocusTab makes current the panel focused last in the tab that holds panel,
// or panel itself when no panel of that tab was focused, as kitty's tab
// focus does. The panel it lands on is in PanelFocuses.
func (f *FakeRuntime) FocusTab(ctx context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	f.mu.Lock()
	landed := panel
	if tab := f.tabOf(ref, panel); tab != "" {
		for _, p := range slices.Backward(f.PanelFocuses) {
			if f.tabOf(ref, p) == tab {
				landed = p
				break
			}
		}
	}
	f.mu.Unlock()
	return f.FocusPanel(ctx, ref, landed)
}

// tabOf is the tab of the instance's panel, "" for one it does not list or
// lists in no tab. Its caller holds mu.
func (f *Fake) tabOf(ref revier.TargetRef, panel revier.PanelID) string {
	for _, in := range f.instances {
		if in.Ref.ID != ref.ID {
			continue
		}
		for _, p := range in.Panels {
			if p.ID == panel {
				return p.Tab
			}
		}
	}
	return ""
}

// FocusedPanel reports the panel last focused in the instance, or fails with
// FocusedPanelErr.
func (f *FakeRuntime) FocusedPanel(_ context.Context, ref revier.TargetRef) (revier.PanelID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current[ref.ID], nil
}

// Close removes the instance and records the call. CloseErr makes it fail, and Refuses keeps the instance listed
// as an application that asks about unsaved work does.
func (f *Fake) Close(_ context.Context, ref revier.TargetRef) error {
	f.mu.Lock()
	f.Closed = append(f.Closed, ref)
	err, refuses, then := f.CloseErr, f.Refuses[ref.ID], f.OnClose
	f.mu.Unlock()
	if then != nil {
		then(ref)
	}
	if err != nil {
		return err
	}
	if !refuses {
		f.Remove(ref)
	}
	return nil
}

// Hide records the call and leaves the instance listed, minimized. Fake
// implements revier.Hider; HideErr makes it fail.
func (f *Fake) Hide(_ context.Context, ref revier.TargetRef) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Hidden = append(f.Hidden, ref)
	f.WindowOps = append(f.WindowOps, "hide "+ref.ID)
	if f.HideErr != nil {
		return f.HideErr
	}
	f.setMinimized(ref, true)
	return nil
}

// Cover is one Cover call.
type Cover struct {
	Ref     revier.TargetRef
	Monitor int
}

// Above is one Above call.
type Above struct {
	Ref revier.TargetRef
	On  bool
}

// Monitors reports MonitorList, or fails with MonitorsErr. Fake implements
// revier.Coverer.
func (f *Fake) Monitors(context.Context) ([]revier.Monitor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.MonitorsErr != nil {
		return nil, f.MonitorsErr
	}
	return append([]revier.Monitor(nil), f.MonitorList...), nil
}

// Cover records the call, or fails with CoverErr.
func (f *Fake) Cover(_ context.Context, ref revier.TargetRef, monitor int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Covers = append(f.Covers, Cover{Ref: ref, Monitor: monitor})
	f.WindowOps = append(f.WindowOps, "cover "+ref.ID+" "+strconv.Itoa(monitor))
	return f.CoverErr
}

// Above records the call, or fails with AboveErr.
func (f *Fake) Above(_ context.Context, ref revier.TargetRef, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Aboves = append(f.Aboves, Above{Ref: ref, On: on})
	state := "off"
	if on {
		state = "on"
	}
	f.WindowOps = append(f.WindowOps, "above "+ref.ID+" "+state)
	return f.AboveErr
}

// setMinimized marks the instance of ref minimized or not. The caller holds
// the lock.
func (f *Fake) setMinimized(ref revier.TargetRef, minimized bool) {
	for i := range f.instances {
		if f.instances[i].Ref.ID == ref.ID {
			f.instances[i].Minimized = minimized
		}
	}
}

// ClosePanel removes the panel from its instance and records the call.
// Under EndsEmpty the instance ends with its last panel.
func (f *FakeRuntime) ClosePanel(_ context.Context, ref revier.TargetRef, panel revier.PanelID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ClosedPanels = append(f.ClosedPanels, panel)
	if f.CloseErr != nil {
		return f.CloseErr
	}
	for i := range f.instances {
		if f.instances[i].Ref.ID != ref.ID {
			continue
		}
		var live []revier.Panel
		for _, p := range f.instances[i].Panels {
			if p.ID != panel {
				live = append(live, p)
			}
		}
		if live == nil && f.EndsEmpty {
			f.instances = slices.Delete(f.instances, i, i+1)
			return nil
		}
		f.instances[i].Panels = live
	}
	return nil
}

// Retitle changes a panel's title wherever it is listed, as the program in it
// does when its state changes.
func (f *Fake) Retitle(panel revier.PanelID, title string) {
	f.editPanel(panel, func(p *revier.Panel) { p.Title = title })
}

// Replace puts panel in place of the panel of its id wherever it is listed,
// as a shell does when it starts a program in its foreground.
func (f *Fake) Replace(panel revier.Panel) {
	f.editPanel(panel.ID, func(p *revier.Panel) { *p = panel })
}

// editPanel applies edit to the panel of the id wherever it is listed.
func (f *Fake) editPanel(id revier.PanelID, edit func(*revier.Panel)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.instances {
		// A fresh slice: a listing already handed out shares the old one.
		panels := append([]revier.Panel(nil), f.instances[i].Panels...)
		for j := range panels {
			if panels[j].ID == id {
				edit(&panels[j])
			}
		}
		f.instances[i].Panels = panels
	}
}

// Add registers a live instance and returns its ref.
func (f *Fake) Add(title, class string, panels ...revier.Panel) revier.TargetRef {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	ref := revier.TargetRef{Host: f.name, ID: strconv.Itoa(f.nextID), Title: title}
	f.instances = append(f.instances, revier.Instance{
		Ref: ref, Title: title, Class: class, PID: 1000 + f.nextID, Panels: panels,
	})
	return ref
}

// AddPanel adds a panel to a live instance, as a tab opened by hand does. A
// test that changes the desktop between a plan and the close it runs uses it,
// which is why it takes the lock: the close may be listing already.
func (f *Fake) AddPanel(ref revier.TargetRef, panel revier.Panel) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.instances {
		if f.instances[i].Ref.ID != ref.ID {
			continue
		}
		// A fresh slice: a listing already handed out shares the old one.
		f.instances[i].Panels = append(append([]revier.Panel(nil), f.instances[i].Panels...), panel)
	}
}

// SetInstancesErr makes Instances fail from here on, under the lock a
// listing reads it with: a test that stops a host mid-shutdown writes it from
// the close, which another goroutine may be listing against.
func (f *Fake) SetInstancesErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.InstancesErr = err
}

// FirstPanel is the first panel of an instance, which for one this host
// opened is the panel it made current, and none when it holds no panels.
func (f *Fake) FirstPanel(ref revier.TargetRef) revier.PanelID {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, inst := range f.instances {
		if inst.Ref.ID == ref.ID && len(inst.Panels) > 0 {
			return inst.Panels[0].ID
		}
	}
	return ""
}

// AddInstance registers an instance as given, assigning only its id. Tests of
// the OS-window bridge use it to make a window host report the title and pid
// a runtime instance carries.
func (f *Fake) AddInstance(inst revier.Instance) revier.TargetRef {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	inst.Ref = revier.TargetRef{Host: f.name, ID: strconv.Itoa(f.nextID), Title: inst.Title}
	f.instances = append(f.instances, inst)
	return inst.Ref
}

// Remove drops an instance, for tests that assert on a target disappearing.
func (f *Fake) Remove(ref revier.TargetRef) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, in := range f.instances {
		if in.Ref.ID == ref.ID {
			f.instances = append(f.instances[:i], f.instances[i+1:]...)
			return
		}
	}
}

// Ops is WindowOps as it is now, for a test that reads it while other
// goroutines still call the host.
func (f *Fake) Ops() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.WindowOps)
}

// SetFocus makes ref the focused instance.
func (f *Fake) SetFocus(ref revier.TargetRef) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.focused = ref
}

func (f *Fake) Name() string { return f.name }

func (f *Fake) Probe(context.Context) error { return f.ProbeErr }

func (f *Fake) Instances(context.Context) ([]revier.Instance, error) {
	f.mu.Lock()
	then := f.OnInstances
	f.mu.Unlock()
	if then != nil {
		then()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.InstancesCalls++
	if f.InstancesErr != nil {
		return nil, f.InstancesErr
	}
	out := make([]revier.Instance, len(f.instances))
	copy(out, f.instances)
	return out, nil
}

// Open records the realization and materialises an instance whose title is the
// realization's own title pattern, so a follow-up match finds what was opened.
func (f *Fake) Open(_ context.Context, r revier.Realization) (revier.TargetRef, error) {
	f.mu.Lock()
	f.Opened = append(f.Opened, r)
	then := f.OnOpen
	f.mu.Unlock()
	if then != nil {
		then(r)
	}
	if f.OpenErr != nil {
		return revier.TargetRef{}, f.OpenErr
	}
	if len(r.Launch) == 0 && len(r.Panels) == 0 {
		return revier.TargetRef{}, fmt.Errorf("%s: realization has no launch argv and no panels", f.name)
	}
	// Honour the invariant every real host must honour: what Open creates,
	// this realization's Match finds. Name wins when set, as it does for hc;
	// otherwise the match patterns describe the instance.
	title := literal(r.Match.Title)
	if r.Name != "" {
		title = r.Name
	}
	ref := f.Add(title, literal(r.Match.Class))
	if f.Detached {
		return revier.TargetRef{}, nil
	}
	return ref, nil
}

func (f *Fake) Focus(_ context.Context, ref revier.TargetRef) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Focuses = append(f.Focuses, ref)
	f.WindowOps = append(f.WindowOps, "focus "+ref.ID)
	if f.FocusErr != nil {
		return f.FocusErr
	}
	f.focused = ref
	f.setMinimized(ref, false)
	return nil
}

// Place records the geometry. Fake implements revier.WindowPlacer, so a test
// that wants a host without the capability uses a different double.
func (f *Fake) Place(_ context.Context, ref revier.TargetRef, geometry []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.PlaceErr != nil {
		return f.PlaceErr
	}
	if f.Placements == nil {
		f.Placements = map[string][]string{}
	}
	f.Placements[ref.ID] = geometry
	return nil
}

// WorkareaSize reports Workarea and WorkareaHeight. Fake implements
// revier.WorkareaReader.
func (f *Fake) WorkareaSize(context.Context) (revier.Size, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return revier.Size{Width: f.Workarea, Height: f.WorkareaHeight}, f.WorkareaErr
}

// MonitorWorkarea reports Workareas's entry for the monitor, else the size
// WorkareaSize reports.
func (f *Fake) MonitorWorkarea(ctx context.Context, monitor int) (revier.Size, error) {
	size, err := f.WorkareaSize(ctx)
	if own, ok := f.Workareas[monitor]; ok && err == nil {
		return own, nil
	}
	return size, err
}

func (f *Fake) Focused(context.Context) (revier.TargetRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.FocusedCalls++
	if f.FocusedErr != nil {
		return revier.TargetRef{}, f.FocusedErr
	}
	return f.focused, nil
}

// literal strips the anchors a match pattern carries so the fake can turn a
// pattern back into a plausible title. Tests use plain anchored literals; a
// pattern with real metacharacters is a test that should assert on Opened
// instead.
func literal(pattern string) string {
	s := pattern
	if len(s) > 0 && s[0] == '^' {
		s = s[1:]
	}
	if len(s) > 0 && s[len(s)-1] == '$' {
		s = s[:len(s)-1]
	}
	return s
}
