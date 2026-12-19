package core

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/hk9890/revier/pkg/revier"
)

// The panel button is revier's fourth store of the user's configuration,
// beside the desktop's keys, the terminal's and the popup's rules: an
// extension of the desktop shell's top bar, whose directory revier owns
// whole. A shell reads the extensions on disk when the session starts, so an
// extension it has not read, or whose files changed after it read them, runs
// as written from the next login.

// The places the panel button can sit in the top bar, as [ui]
// panel_position names them. The button reads the place from `revier
// summary` and moves there on its next refresh, so a change needs no new
// files and no login (decisions/0213).
const (
	PanelRight             = "right"
	PanelCenterBeforeClock = "center-before-clock"
	PanelCenterAfterClock  = "center-after-clock"
	PanelLeft              = "left"
)

// PanelPositions are the places, the default first.
var PanelPositions = []string{PanelRight, PanelCenterBeforeClock, PanelCenterAfterClock, PanelLeft}

// ErrNoShellPanel means this machine has no desktop shell that revier adds a
// panel button to.
var ErrNoShellPanel = errors.New("no desktop shell that revier adds a panel button to on this machine")

// ErrNoShellPanelWriter means the panel extension can be read but not
// written.
var ErrNoShellPanelWriter = errors.New("this shell's panel extension cannot be changed by revier")

// ErrUserExtensionsOff means the shell loads no extension of the user's, so
// an install would write a button that never shows. It is an ErrNoShellPanel,
// so the install skips the part and says why.
var ErrUserExtensionsOff = fmt.Errorf("%w: the shell's settings switch off every extension of yours", ErrNoShellPanel)

// ShellPanelStatus is what the shell holds of revier's extension.
type ShellPanelStatus string

const (
	// ShellPanelCurrent: every file holds what this revier writes, and the
	// shell's settings enable the extension.
	ShellPanelCurrent ShellPanelStatus = "current"
	// ShellPanelOff: every file is current, and the user switched the
	// extension off in the shell's settings. Install leaves it off: an entry
	// in that list is the user's, since uninstall takes revier's out.
	ShellPanelOff ShellPanelStatus = "off"
	// ShellPanelStale: a file is there or the settings name the extension,
	// enabled or switched off, and not all of it is current. `revier setup
	// install` writes the files, and enables the extension unless the user
	// switched it off.
	ShellPanelStale ShellPanelStatus = "stale"
	// ShellPanelMissing: no file, and the settings do not name it.
	ShellPanelMissing ShellPanelStatus = "missing"
)

// ShellPanelReport is what `revier setup status` prints of the panel
// button.
type ShellPanelReport struct {
	Host   string                 `json:"host"`
	Status ShellPanelStatus       `json:"status"`
	State  revier.ShellPanelState `json:"state"`
}

// FilesCurrent reports whether every file holds what this revier writes.
func (r ShellPanelReport) FilesCurrent() bool {
	return !slices.ContainsFunc(r.State.Files, func(f revier.ShellPanelFile) bool { return !f.Current })
}

// installed reports whether a file of the extension is there.
func (r ShellPanelReport) installed() bool {
	return slices.ContainsFunc(r.State.Files, func(f revier.ShellPanelFile) bool { return f.Exists })
}

// NextLogin reports whether the extension the settings enable is one the
// running shell has not read, or read an older copy of: it shows as written
// from the next login. Settings that switch off every extension of the
// user's keep it from showing at any login.
func (r ShellPanelReport) NextLogin() bool {
	return r.State.Enabled && !r.State.UserExtensionsOff &&
		(r.State.Loaded == revier.ShellPanelUnknown || r.State.LoadedOld)
}

// ShellPanelAction is what install, refresh or uninstall does to the extension.
type ShellPanelAction string

const (
	ShellPanelOK ShellPanelAction = "ok"
	// ShellPanelWrite writes the files where they are not current, and
	// enables the extension where the settings do not.
	ShellPanelWrite ShellPanelAction = "write"
	// ShellPanelRefresh writes the files alone, and leaves the settings as
	// they are.
	ShellPanelRefresh ShellPanelAction = "refresh"
	// ShellPanelRemove disables the extension and deletes its directory.
	ShellPanelRemove ShellPanelAction = "remove"
	// ShellPanelAbsent: uninstall finds nothing of revier's, or refresh no
	// file of it.
	ShellPanelAbsent ShellPanelAction = "absent"
)

// Writes reports whether the action changes the extension.
func (a ShellPanelAction) Writes() bool {
	return a == ShellPanelWrite || a == ShellPanelRefresh || a == ShellPanelRemove
}

// ShellPanelPlan is what install, refresh or uninstall does to the panel
// button, and, once applied, what became of it.
type ShellPanelPlan struct {
	Action ShellPanelAction `json:"action"`
	Report ShellPanelReport `json:"report"`
	// WritesFiles and Enables are what a write does: the files, where they
	// are not current, and the settings, where they do not enable the
	// extension.
	WritesFiles bool `json:"writes_files,omitempty"`
	Enables     bool `json:"enables,omitempty"`
	// Done and Err are filled by ApplyShellPanel. Report is then the
	// extension as it is read after the run.
	Done bool   `json:"done"`
	Err  string `json:"error,omitempty"`
	// NextLogin says the run wrote files the running shell had read
	// already, or enabled an extension it has not read: the button shows as
	// written from the next login.
	NextLogin bool `json:"next_login,omitempty"`
}

// ShellPanelReport reads the extension.
func (c *Core) ShellPanelReport(ctx context.Context) (ShellPanelReport, error) {
	if c.ShellPanel == nil {
		return ShellPanelReport{}, ErrNoShellPanel
	}
	state, err := c.ShellPanel.Read(ctx)
	if err != nil {
		return ShellPanelReport{}, err
	}
	return shellPanelReport(c.ShellPanel.Name(), state), nil
}

func shellPanelReport(host string, state revier.ShellPanelState) ShellPanelReport {
	r := ShellPanelReport{Host: host, State: state, Status: ShellPanelMissing}
	switch {
	case r.FilesCurrent() && state.Enabled:
		r.Status = ShellPanelCurrent
	case r.FilesCurrent() && state.Disabled:
		r.Status = ShellPanelOff
	case state.Enabled || state.Disabled || r.installed():
		r.Status = ShellPanelStale
	}
	return r
}

// PlanInstallShellPanel is what install does: nothing when the extension is
// current or switched off by the user with current files, and otherwise a
// write, which enables it unless the user switched it off. A shell that loads no extension of the
// user's refuses the install with ErrUserExtensionsOff: the setting is the
// user's, and revier does not change it.
func (c *Core) PlanInstallShellPanel(ctx context.Context) (ShellPanelPlan, error) {
	report, err := c.ShellPanelReport(ctx)
	if err != nil {
		return ShellPanelPlan{}, err
	}
	if report.State.UserExtensionsOff {
		return ShellPanelPlan{Report: report}, ErrUserExtensionsOff
	}
	if report.Status == ShellPanelCurrent || report.Status == ShellPanelOff {
		return ShellPanelPlan{Report: report, Action: ShellPanelOK}, nil
	}
	return ShellPanelPlan{
		Report: report, Action: ShellPanelWrite,
		WritesFiles: !report.FilesCurrent(), Enables: !report.State.Enabled && !report.State.Disabled,
	}, nil
}

// PlanRefreshShellPanel is what refresh does: it writes the files of an
// extension that is there and not current, and nothing else. An upgrade of
// the binary runs it unattended, so it installs no button where the user has
// none and changes no setting of the shell's. The files are read at the next
// login, so it needs no running shell.
func (c *Core) PlanRefreshShellPanel(ctx context.Context) (ShellPanelPlan, error) {
	report, err := c.ShellPanelReport(ctx)
	if err != nil {
		return ShellPanelPlan{}, err
	}
	plan := ShellPanelPlan{Report: report, Action: ShellPanelOK}
	switch {
	case !report.installed():
		plan.Action = ShellPanelAbsent
	case !report.FilesCurrent():
		plan.Action, plan.WritesFiles = ShellPanelRefresh, true
	}
	return plan, nil
}

// PlanUninstallShellPanel is what uninstall does: it disables the extension
// and deletes its directory wherever anything of it is left, an entry in
// either list of the shell's settings included.
func (c *Core) PlanUninstallShellPanel(ctx context.Context) (ShellPanelPlan, error) {
	report, err := c.ShellPanelReport(ctx)
	if err != nil {
		return ShellPanelPlan{}, err
	}
	plan := ShellPanelPlan{Report: report, Action: ShellPanelAbsent}
	if report.Status != ShellPanelMissing {
		plan.Action = ShellPanelRemove
	}
	return plan, nil
}

// ApplyShellPanel carries out a plan and returns it with its report read
// again. An install writes the files before it enables the extension, and an
// uninstall disables it before it deletes them, so the shell never runs an
// extension with half its files.
func (c *Core) ApplyShellPanel(ctx context.Context, plan ShellPanelPlan) ShellPanelPlan {
	if !plan.Action.Writes() {
		return plan
	}
	w, ok := c.ShellPanel.(revier.ShellPanelWriter)
	if !ok {
		plan.Err = ErrNoShellPanelWriter.Error()
		return plan
	}
	if err := applyShellPanel(ctx, w, plan); err != nil {
		plan.Err = err.Error()
	}
	state, readErr := w.Read(ctx)
	if readErr != nil {
		if plan.Err == "" {
			plan.Err = readErr.Error()
		}
		return plan
	}
	plan.Report = shellPanelReport(w.Name(), state)
	settled := plan.Report.Status == ShellPanelCurrent || plan.Report.Status == ShellPanelOff
	switch plan.Action {
	case ShellPanelRefresh:
		settled = plan.Report.FilesCurrent()
	case ShellPanelRemove:
		settled = plan.Report.Status == ShellPanelMissing
	}
	switch {
	case plan.Err != "":
	case !settled:
		plan.Err = "the extension read back is not what was written: another program changed it during the run"
	default:
		plan.Done = true
		plan.NextLogin = plan.Action != ShellPanelRemove && plan.Report.NextLogin()
	}
	return plan
}

func applyShellPanel(ctx context.Context, w revier.ShellPanelWriter, plan ShellPanelPlan) error {
	if plan.Action == ShellPanelRemove {
		if err := w.Disable(ctx); err != nil {
			return err
		}
		return w.Remove(ctx)
	}
	if plan.WritesFiles {
		if err := w.Write(ctx); err != nil {
			return err
		}
	}
	if !plan.Enables {
		return nil
	}
	return w.Enable(ctx)
}
