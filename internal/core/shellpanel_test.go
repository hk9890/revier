package core_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

// The plan of each state of the extension: what install and uninstall do,
// and what the install writes of it.
func TestShellPanelPlans(t *testing.T) {
	cases := []struct {
		name           string
		panel          hosttest.FakeShellPanel
		status         core.ShellPanelStatus
		install        core.ShellPanelAction
		files, enables bool
		uninstall      core.ShellPanelAction
	}{
		{"nothing", hosttest.FakeShellPanel{}, core.ShellPanelMissing, core.ShellPanelWrite, true, true, core.ShellPanelAbsent},
		{"current", hosttest.FakeShellPanel{Files: hosttest.PanelFilesCurrent, Enabled: true}, core.ShellPanelCurrent, core.ShellPanelOK, false, false, core.ShellPanelRemove},
		{"not enabled", hosttest.FakeShellPanel{Files: hosttest.PanelFilesCurrent}, core.ShellPanelStale, core.ShellPanelWrite, false, true, core.ShellPanelRemove},
		{"old files", hosttest.FakeShellPanel{Files: hosttest.PanelFilesOld, Enabled: true}, core.ShellPanelStale, core.ShellPanelWrite, true, false, core.ShellPanelRemove},
		{"enabled with no files", hosttest.FakeShellPanel{Enabled: true}, core.ShellPanelStale, core.ShellPanelWrite, true, false, core.ShellPanelRemove},
		{"switched off", hosttest.FakeShellPanel{Files: hosttest.PanelFilesCurrent, Enabled: true, Disabled: true}, core.ShellPanelOff, core.ShellPanelOK, false, false, core.ShellPanelRemove},
		{"switched off with no files", hosttest.FakeShellPanel{Disabled: true}, core.ShellPanelStale, core.ShellPanelWrite, true, false, core.ShellPanelRemove},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			panel := tc.panel
			c := &core.Core{ShellPanel: &panel}
			plan, err := c.PlanInstallShellPanel(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if plan.Report.Status != tc.status || plan.Action != tc.install || plan.WritesFiles != tc.files || plan.Enables != tc.enables {
				t.Errorf("install = %s on %s, files %v, enables %v; want %s on %s, %v, %v",
					plan.Action, plan.Report.Status, plan.WritesFiles, plan.Enables, tc.install, tc.status, tc.files, tc.enables)
			}
			plan, err = c.PlanUninstallShellPanel(t.Context())
			if err != nil || plan.Action != tc.uninstall {
				t.Errorf("uninstall = %s, %v; want %s", plan.Action, err, tc.uninstall)
			}
		})
	}
}

// A refresh writes the files of an extension that is there and not current,
// and nothing else: it installs none, and it enables none.
func TestRefreshWritesOldFilesAlone(t *testing.T) {
	for name, tc := range map[string]struct {
		panel     hosttest.FakeShellPanel
		action    core.ShellPanelAction
		calls     []string
		nextLogin bool
	}{
		"nothing installed":     {hosttest.FakeShellPanel{}, core.ShellPanelAbsent, nil, false},
		"enabled with no files": {hosttest.FakeShellPanel{Enabled: true}, core.ShellPanelAbsent, nil, false},
		"current":               {hosttest.FakeShellPanel{Files: hosttest.PanelFilesCurrent, Enabled: true}, core.ShellPanelOK, nil, false},
		"current, not enabled":  {hosttest.FakeShellPanel{Files: hosttest.PanelFilesCurrent}, core.ShellPanelOK, nil, false},
		"old":                   {hosttest.FakeShellPanel{Files: hosttest.PanelFilesOld, Enabled: true}, core.ShellPanelRefresh, []string{"write"}, true},
		"old, not enabled":      {hosttest.FakeShellPanel{Files: hosttest.PanelFilesOld}, core.ShellPanelRefresh, []string{"write"}, false},
		"old, switched off":     {hosttest.FakeShellPanel{Files: hosttest.PanelFilesOld, Disabled: true}, core.ShellPanelRefresh, []string{"write"}, false},
		"old, extensions off":   {hosttest.FakeShellPanel{Files: hosttest.PanelFilesOld, Enabled: true, UserExtensionsOff: true}, core.ShellPanelRefresh, []string{"write"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := &hosttest.FakeShellPanelWriter{FakeShellPanel: &tc.panel}
			c := &core.Core{ShellPanel: w}
			plan, err := c.PlanRefreshShellPanel(t.Context())
			if err != nil || plan.Action != tc.action {
				t.Fatalf("plan = %s, %v; want %s", plan.Action, err, tc.action)
			}
			plan = c.ApplyShellPanel(t.Context(), plan)
			if plan.Err != "" || plan.Done != (tc.calls != nil) || plan.NextLogin != tc.nextLogin {
				t.Errorf("applied = done %v, err %q, next login %v", plan.Done, plan.Err, plan.NextLogin)
			}
			if !slices.Equal(w.Calls, tc.calls) {
				t.Errorf("calls = %v, want %v", w.Calls, tc.calls)
			}
		})
	}
}

func installPanel(t *testing.T, c *core.Core) core.ShellPanelPlan {
	t.Helper()
	plan, err := c.PlanInstallShellPanel(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return c.ApplyShellPanel(t.Context(), plan)
}

// switchedOffPanel is a shell in which another program takes the extension out
// of the enabled ones while its files are written.
type switchedOffPanel struct{ *hosttest.FakeShellPanelWriter }

func (p switchedOffPanel) Write(ctx context.Context) error {
	p.Enabled = false
	return p.FakeShellPanelWriter.Write(ctx)
}

// An install whose button ends up not enabled is no success, also when its
// plan had nothing to enable.
func TestInstallSeesThatThePanelWasDisabledDuringTheRun(t *testing.T) {
	w := hosttest.NewShellPanelWriter()
	w.Files, w.Enabled = hosttest.PanelFilesOld, true
	if plan := installPanel(t, &core.Core{ShellPanel: switchedOffPanel{w}}); plan.Done || plan.Err == "" {
		t.Errorf("applied = done %v, err %q; want the change reported", plan.Done, plan.Err)
	}
}

// An install writes the files before it enables the extension, so the shell
// never enables one with half its files. A shell that has not read it shows
// it from the next login.
func TestInstallWritesThePanelThenEnablesIt(t *testing.T) {
	w := hosttest.NewShellPanelWriter()
	plan := installPanel(t, &core.Core{ShellPanel: w})
	if !plan.Done || plan.Err != "" || plan.Report.Status != core.ShellPanelCurrent {
		t.Fatalf("applied = done %v, err %q, %s", plan.Done, plan.Err, plan.Report.Status)
	}
	if want := []string{"write", "enable"}; !slices.Equal(w.Calls, want) {
		t.Errorf("calls = %v, want %v", w.Calls, want)
	}
	if !plan.NextLogin {
		t.Error("a shell that has not read the extension runs it now, the plan says")
	}
}

// A button the user switched off stays off: an install rewrites its old
// files and enables nothing, and the run counts as done.
func TestInstallLeavesAPanelTheUserSwitchedOff(t *testing.T) {
	w := hosttest.NewShellPanelWriter()
	w.Files, w.Disabled = hosttest.PanelFilesOld, true
	plan := installPanel(t, &core.Core{ShellPanel: w})
	if !plan.Done || plan.Err != "" || plan.Report.Status != core.ShellPanelOff {
		t.Fatalf("applied = done %v, err %q, %s", plan.Done, plan.Err, plan.Report.Status)
	}
	if want := []string{"write"}; !slices.Equal(w.Calls, want) {
		t.Errorf("calls = %v, want %v", w.Calls, want)
	}
	if !w.Disabled || w.Enabled {
		t.Errorf("settings = enabled %v, disabled %v; want the user's switch-off kept", w.Enabled, w.Disabled)
	}
}

// A shell that runs the extension already does not read its files again:
// an install that rewrote them says they run from the next login, and one
// that only enabled it says nothing of a login.
func TestInstallSaysWhenTheShellRunsTheNewPanel(t *testing.T) {
	for _, tc := range []struct {
		name      string
		panel     hosttest.FakeShellPanel
		calls     []string
		nextLogin bool
	}{
		{"rewritten while running", hosttest.FakeShellPanel{Files: hosttest.PanelFilesOld, Enabled: true, Loaded: revier.ShellPanelActive}, []string{"write"}, true},
		{"enabled again", hosttest.FakeShellPanel{Files: hosttest.PanelFilesCurrent, Loaded: "inactive"}, []string{"enable"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			panel := tc.panel
			w := &hosttest.FakeShellPanelWriter{FakeShellPanel: &panel}
			plan := installPanel(t, &core.Core{ShellPanel: w})
			if !plan.Done || plan.NextLogin != tc.nextLogin || !slices.Equal(w.Calls, tc.calls) {
				t.Errorf("done %v, next login %v, calls %v; want next login %v, calls %v", plan.Done, plan.NextLogin, w.Calls, tc.nextLogin, tc.calls)
			}
		})
	}
}

// A shell that loads no extension of the user's refuses the install, as a
// part this machine cannot do, and changes nothing.
func TestInstallRefusesAShellWithUserExtensionsOff(t *testing.T) {
	w := hosttest.NewShellPanelWriter()
	w.UserExtensionsOff = true
	c := &core.Core{ShellPanel: w}
	if _, err := c.PlanInstallShellPanel(t.Context()); !errors.Is(err, core.ErrNoShellPanel) {
		t.Errorf("err = %v, want an ErrNoShellPanel", err)
	}
}

// An uninstall disables the extension before it deletes the files.
func TestUninstallDisablesThePanelThenRemovesIt(t *testing.T) {
	w := hosttest.NewShellPanelWriter()
	w.Files, w.Enabled, w.Loaded = hosttest.PanelFilesCurrent, true, revier.ShellPanelActive
	c := &core.Core{ShellPanel: w}
	plan, err := c.PlanUninstallShellPanel(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	plan = c.ApplyShellPanel(t.Context(), plan)
	if !plan.Done || plan.Report.Status != core.ShellPanelMissing {
		t.Fatalf("applied = done %v, err %q, %s", plan.Done, plan.Err, plan.Report.Status)
	}
	if want := []string{"disable", "remove"}; !slices.Equal(w.Calls, want) {
		t.Errorf("calls = %v, want %v", w.Calls, want)
	}
}

// An extension switched off whose files are gone leaves its entry in the
// shell's settings, and an uninstall takes that entry out.
func TestUninstallTakesOutTheEntryOfAPanelWithNoFiles(t *testing.T) {
	w := hosttest.NewShellPanelWriter()
	w.Disabled = true
	c := &core.Core{ShellPanel: w}
	plan, err := c.PlanUninstallShellPanel(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	plan = c.ApplyShellPanel(t.Context(), plan)
	if !plan.Done || plan.Report.Status != core.ShellPanelMissing || w.Disabled {
		t.Fatalf("applied = done %v, err %q, %s, disabled %v", plan.Done, plan.Err, plan.Report.Status, w.Disabled)
	}
	if want := []string{"disable", "remove"}; !slices.Equal(w.Calls, want) {
		t.Errorf("calls = %v, want %v", w.Calls, want)
	}
}

// Settings that switch off every extension of the user's keep the button
// from showing at the next login too, so the report does not promise it.
func TestNoNextLoginWhereUserExtensionsAreOff(t *testing.T) {
	panel := &hosttest.FakeShellPanel{Files: hosttest.PanelFilesCurrent, Enabled: true, UserExtensionsOff: true}
	r, err := (&core.Core{ShellPanel: panel}).ShellPanelReport(t.Context())
	if err != nil || r.NextLogin() {
		t.Errorf("NextLogin = %v, %v; want false", r.NextLogin(), err)
	}
}

// A step that fails stops the run, and the plan carries its error and the
// extension as it was read after it.
func TestAPanelStepThatFailsStopsTheRun(t *testing.T) {
	w := hosttest.NewShellPanelWriter()
	w.FailAt = 1
	plan := installPanel(t, &core.Core{ShellPanel: w})
	if plan.Done || plan.Err != "write: refused" || plan.Report.Status != core.ShellPanelMissing {
		t.Errorf("applied = done %v, err %q, %s", plan.Done, plan.Err, plan.Report.Status)
	}
	if want := []string{"write"}; !slices.Equal(w.Calls, want) {
		t.Errorf("calls = %v, want %v", w.Calls, want)
	}
}

// A shell that cannot be written fails the plan with ErrNoShellPanelWriter,
// and one the machine does not have is ErrNoShellPanel.
func TestThePanelNeedsAWriterAndAShell(t *testing.T) {
	plan := installPanel(t, &core.Core{ShellPanel: &hosttest.FakeShellPanel{}})
	if plan.Err != core.ErrNoShellPanelWriter.Error() {
		t.Errorf("err = %q, want %q", plan.Err, core.ErrNoShellPanelWriter)
	}
	if _, err := (&core.Core{}).ShellPanelReport(t.Context()); !errors.Is(err, core.ErrNoShellPanel) {
		t.Errorf("err = %v, want ErrNoShellPanel", err)
	}
}
