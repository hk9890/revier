package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/internal/hosttest"
	"github.com/hk9890/revier/pkg/revier"
)

// rulesApp is termApp with a fake rules file that holds rules, so `revier
// setup` runs all of its parts but the desktop keys.
func rulesApp(t *testing.T, rules ...revier.WindowRule) (*app, *hosttest.FakeWindowRuleWriter) {
	t.Helper()
	a, _ := termApp(t, "", "")
	w := hosttest.NewWindowRuleWriter(rules...)
	stores := a.stores
	a.stores = func(ctx context.Context, write bool) setupStores {
		s := stores(ctx, write)
		if write {
			s.rules = w
		} else {
			s.rules = w.FakeWindowRules
		}
		return s
	}
	return a, w
}

var userPopupRule = revier.WindowRule{
	Class: core.PopupClass, Place: []string{"center", "top", "50%", "100%"},
	Raw: `{"match":{"class":"revier-popup"},"place":["center","top","50%","100%"]}`,
}

// A dry run says so once, and writes no rule.
func TestSetupDryRunWritesNoRule(t *testing.T) {
	a, w := rulesApp(t)
	out, err := runSetup(t, a, "install", "-n")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"dry run: nothing is changed", "desktop keys:", "popup rules:", hosttest.FakeOwnRules + " would be written with revier's 3 rules"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run does not say %q:\n%s", want, out)
		}
	}
	if len(w.Calls) != 0 {
		t.Errorf("a dry run wrote: %v", w.Calls)
	}
}

// A rule of the user's for the popup's window wins over revier's: install
// writes revier's file, leaves the user's rule, says it comes first, and is
// complete.
func TestSetupInstallLeavesARuleOfTheUsersAndSaysItWins(t *testing.T) {
	a, w := rulesApp(t, userPopupRule)
	out, err := runSetup(t, a, "install")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if !strings.Contains(out, "! rule 0 of "+hosttest.FakeUserRules+" comes first and wins over revier's") {
		t.Errorf("install does not name the rule that wins:\n%s", out)
	}
	if !reflect.DeepEqual(w.User, []revier.WindowRule{userPopupRule}) || !reflect.DeepEqual(w.Own, core.PopupRules()) {
		t.Errorf("user = %+v, own = %+v", w.User, w.Own)
	}
	out, err = runSetup(t, a, "status")
	if err != nil || !strings.Contains(out, "+ ok: "+hosttest.FakeOwnRules) || !strings.Contains(out, "comes first and wins over revier's") {
		t.Errorf("status: err %v:\n%s", err, out)
	}
}

// An install takes the overlay rule the guide had users copy out of their
// file, where it would hide revier's, and prints it as the file held it. A
// rule of the user's in revier's shape with a size of their own stays, and
// status and install say it wins.
func TestSetupInstallTakesTheGuidesRuleOutAndLeavesTheUsers(t *testing.T) {
	guide := revier.WindowRule{Class: core.PopupClass, Overlay: true, Raw: `{"match":{"class":"revier-popup"},"overlay":true}`}
	hand := revier.WindowRule{
		Class: core.PopupClass, Place: []string{"center", "top", "1800", "100%"}, Overlay: true,
		Raw: `{"match":{"class":"revier-popup"},"place":["center","top",1800,"100%"],"overlay":true}`,
	}
	a, w := rulesApp(t, hand, guide)
	out, err := runSetup(t, a, "status")
	if err != nil || !strings.Contains(out, "stale: an older revier's rules are in your rules file") || !strings.Contains(out, "! rule 0 of "+hosttest.FakeUserRules+" comes first and wins over revier's") {
		t.Errorf("status before: err %v:\n%s", err, out)
	}
	out, err = runSetup(t, a, "install")
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if !strings.Contains(out, "1 rule of an older revier removed from your rules file") || !strings.Contains(out, "wins over revier's:\n    "+guide.Raw+"\n") {
		t.Errorf("install does not print the rule it removed:\n%s", out)
	}
	if !reflect.DeepEqual(w.User, []revier.WindowRule{hand}) || !reflect.DeepEqual(w.Own, core.PopupRules()) {
		t.Errorf("user = %+v, own = %+v", w.User, w.Own)
	}
}

// status --json carries each part, a part the machine does not have as null
// with the reason under skipped; uninstall then removes revier's file.
func TestSetupStatusThenUninstall(t *testing.T) {
	a, w := rulesApp(t)
	w.Own = core.PopupRules()
	stores := a.stores
	a.stores = func(ctx context.Context, write bool) setupStores {
		s := stores(ctx, write)
		s.keys = nil
		return s
	}
	out, err := runSetup(t, a, "status", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Keys    *core.KeyReport
		Rules   *core.PopupRuleReport
		Skipped map[string]string
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if report.Keys != nil || report.Skipped["keys"] == "" {
		t.Errorf("keys = %+v, skipped %q; want null and a reason", report.Keys, report.Skipped["keys"])
	}
	if report.Rules == nil || report.Rules.State != core.PopupRulesCurrent {
		t.Errorf("rules = %+v, want current", report.Rules)
	}

	if _, err := runSetup(t, a, "uninstall"); err != nil {
		t.Fatal(err)
	}
	if w.Own != nil {
		t.Errorf("revier's file after uninstall = %+v", w.Own)
	}
}

// A machine whose window host revier cannot write rules for says why, and
// the rest of the setup still runs.
func TestSetupSaysWhyTheRulesAreSkipped(t *testing.T) {
	a, _ := termApp(t, "", "")
	stores := a.stores
	a.stores = func(ctx context.Context, write bool) setupStores {
		s := stores(ctx, write)
		s.rules = nil
		s.rulesWhy = errors.New("extension 21 does not read \"rules-min-width\" in a rule: upgrade it")
		return s
	}
	out, err := runSetup(t, a, "status")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "- skipped: extension 21 does not read") || !strings.Contains(out, "terminal: kitty") {
		t.Errorf("status:\n%s", out)
	}
}

// A part that cannot be read fails alone: status still reports the others,
// and the run's error names the part, so it is no exit for want of --force.
func TestSetupStatusReportsThePartsBesideOneThatFails(t *testing.T) {
	a, w := rulesApp(t)
	w.ReadErr = errors.New("rules.json is not valid JSON")
	out, err := runSetup(t, a, "status")
	if err == nil || errors.Is(err, errSetupIncomplete) || !strings.Contains(err.Error(), "rules: rules.json is not valid JSON") {
		t.Errorf("err = %v, want the rules part named", err)
	}
	if !strings.Contains(out, "terminal: kitty") || !strings.Contains(out, "! failed: rules.json is not valid JSON") {
		t.Errorf("status:\n%s", out)
	}
}

// An extension that would not apply revier's file keeps an install from
// writing it, and the install exits as incomplete, so a script hears that
// it set up less than the machine; status says why the file is not
// applied, and an uninstall still removes it.
func TestSetupUninstallNeedsNoExtensionThatReadsTheRules(t *testing.T) {
	a, w := rulesApp(t)
	stores := a.stores
	why := errors.New(`extension 23 does not read "rules-dropin", so it would not apply revier's rules: upgrade it`)
	a.stores = func(ctx context.Context, write bool) setupStores {
		s := stores(ctx, write)
		s.addWhy = why
		return s
	}
	out, err := runSetup(t, a, "install")
	if !errors.Is(err, errSetupIncomplete) || !strings.Contains(out, "- skipped: "+why.Error()) || len(w.Calls) != 0 {
		t.Errorf("install: err %v, calls %v:\n%s", err, w.Calls, out)
	}
	w.Own = core.PopupRules()
	if out, err := runSetup(t, a, "status"); err != nil || !strings.Contains(out, "! not applied: "+why.Error()) {
		t.Errorf("status: err %v:\n%s", err, out)
	}
	if _, err := runSetup(t, a, "uninstall"); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if w.Own != nil {
		t.Errorf("uninstall left %v", w.Own)
	}
}

// panelApp is termApp with a fake shell, so `revier setup` runs the panel
// button's part against it.
func panelApp(t *testing.T) (*app, *hosttest.FakeShellPanelWriter) {
	t.Helper()
	a, _ := termApp(t, "", "")
	w := hosttest.NewShellPanelWriter()
	stores := a.stores
	a.stores = func(ctx context.Context, write bool) setupStores {
		s := stores(ctx, write)
		if write {
			s.panel = w
		} else {
			s.panel = w.FakeShellPanel
		}
		return s
	}
	return a, w
}

// An install writes the extension and enables it, and says that a shell
// which has not read it shows the button from the next login; status then
// reports it installed, and an uninstall disables it and removes it.
func TestSetupInstallsThePanelButtonAndUninstallsIt(t *testing.T) {
	a, w := panelApp(t)
	out, err := runSetup(t, a, "status")
	if err != nil || !strings.Contains(out, "panel button:\n  - not installed: no "+hosttest.FakePanelDir) {
		t.Errorf("status before: err %v:\n%s", err, out)
	}
	out, err = runSetup(t, a, "install")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	for _, want := range []string{
		"> " + hosttest.FakePanelDir + " written with revier's extension",
		"> the extension enabled in the shell's settings",
		"The shell runs the button as written from the next login.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("install does not say %q:\n%s", want, out)
		}
	}
	if !reflect.DeepEqual(w.Calls, []string{"write", "enable"}) {
		t.Errorf("install calls = %v", w.Calls)
	}
	out, err = runSetup(t, a, "status")
	if err != nil || !strings.Contains(out, "+ ok: "+hosttest.FakePanelDir) || !strings.Contains(out, "the button shows from the next login") {
		t.Errorf("status after: err %v:\n%s", err, out)
	}
	// After the next login the shell runs it, and a second install changes
	// nothing and says so.
	w.Loaded, w.Calls = revier.ShellPanelActive, nil
	out, err = runSetup(t, a, "install")
	if err != nil || len(w.Calls) != 0 || !strings.Contains(out, "+ ok: "+hosttest.FakePanelDir) ||
		!strings.Contains(out, "The shell runs it.") || strings.Contains(out, "next login") {
		t.Errorf("second install: err %v, calls %v:\n%s", err, w.Calls, out)
	}
	if out, err := runSetup(t, a, "uninstall"); err != nil || !strings.Contains(out, "> the extension disabled, and "+hosttest.FakePanelDir+" removed") {
		t.Fatalf("uninstall: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(w.Calls, []string{"disable", "remove"}) || w.Files != hosttest.PanelFilesNone || w.Enabled {
		t.Errorf("uninstall calls = %v, left %+v", w.Calls, *w.FakeShellPanel)
	}
	w.Calls = nil
	if out, err := runSetup(t, a, "uninstall"); err != nil || len(w.Calls) != 0 || !strings.Contains(out, "panel button:\n  - not installed: no "+hosttest.FakePanelDir) {
		t.Errorf("second uninstall: err %v, calls %v:\n%s", err, w.Calls, out)
	}
}

// A shell that runs a copy older than the files says so, and that the files
// run from the next login.
func TestSetupStatusSaysTheShellRunsAnOlderCopy(t *testing.T) {
	a, w := panelApp(t)
	w.Files, w.Enabled, w.Loaded, w.LoadedOld = hosttest.PanelFilesCurrent, true, revier.ShellPanelActive, true
	out, err := runSetup(t, a, "status")
	if err != nil || !strings.Contains(out, "+ ok: "+hosttest.FakePanelDir) || !strings.Contains(out, "The shell read an older copy of it: log out and in to run this one.") {
		t.Errorf("status: err %v:\n%s", err, out)
	}
}

// A dry run says what it would write and writes nothing.
func TestSetupDryRunWritesNoPanelButton(t *testing.T) {
	a, w := panelApp(t)
	out, err := runSetup(t, a, "install", "-n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, hosttest.FakePanelDir+" would be written with revier's extension") || !strings.Contains(out, "the extension would be enabled") {
		t.Errorf("dry run:\n%s", out)
	}
	if len(w.Calls) != 0 {
		t.Errorf("a dry run wrote: %v", w.Calls)
	}
}

// Files of another revier under a shell that runs them are rewritten and
// left enabled, and the run says the new ones run from the next login: the
// shell does not read an extension's files again.
func TestSetupRewritesAPanelButtonTheShellRuns(t *testing.T) {
	a, w := panelApp(t)
	w.Files, w.Enabled, w.Loaded = hosttest.PanelFilesOld, true, revier.ShellPanelActive
	out, err := runSetup(t, a, "status")
	if err != nil || !strings.Contains(out, "- stale: "+hosttest.FakePanelDir+" does not hold the extension this revier writes") || !strings.Contains(out, "The shell runs it.") {
		t.Errorf("status: err %v:\n%s", err, out)
	}
	out, err = runSetup(t, a, "install", "--json")
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	var plan struct{ Panel *core.ShellPanelPlan }
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if p := plan.Panel; p == nil || p.Action != core.ShellPanelWrite || !p.Done || !p.NextLogin || p.Report.Status != core.ShellPanelCurrent {
		t.Errorf("panel plan = %+v", plan.Panel)
	}
	if !reflect.DeepEqual(w.Calls, []string{"write"}) {
		t.Errorf("calls = %v, want the files alone written", w.Calls)
	}
}

// A refresh rewrites the button's old files and says when the shell reads
// them. It claims no key and writes no file of kitty's, not even free ones,
// and a second one changes nothing.
func TestSetupRefreshRewritesThePanelButtonAlone(t *testing.T) {
	a, w := panelApp(t)
	w.Files, w.Enabled, w.Loaded = hosttest.PanelFilesOld, true, revier.ShellPanelActive
	dir := os.Getenv("KITTY_CONFIG_DIRECTORY")
	before, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	out, err := runSetup(t, a, "refresh", "-n")
	if err != nil || !strings.Contains(out, hosttest.FakePanelDir+" would be written") || len(w.Calls) != 0 {
		t.Errorf("dry run: err %v, calls %v:\n%s", err, w.Calls, out)
	}
	out, err = runSetup(t, a, "refresh")
	if err != nil || !strings.Contains(out, "The shell runs the button as written from the next login.") {
		t.Errorf("refresh: err %v:\n%s", err, out)
	}
	if !slices.Equal(w.Calls, []string{"write"}) {
		t.Errorf("calls = %v, want the files alone written", w.Calls)
	}
	out, err = runSetup(t, a, "refresh", "--json")
	var got struct{ Panel *core.ShellPanelPlan }
	if uerr := json.Unmarshal([]byte(out), &got); err != nil || uerr != nil || got.Panel == nil || got.Panel.Action != core.ShellPanelOK || len(w.Calls) != 1 {
		t.Errorf("second refresh: err %v, %v, calls %v:\n%s", err, uerr, w.Calls, out)
	}

	if a.core.KeyBinder != nil || a.core.TermKeys != nil || a.core.WindowRules != nil {
		t.Error("a refresh holds a store beside the panel's")
	}
	after, err := os.ReadDir(dir)
	if err != nil || len(after) != len(before) {
		t.Errorf("kitty's directory: %v, %v; want it as it was, %v", after, err, before)
	}
}

// A hook runs the refresh on any machine: one with no GNOME Shell is skipped
// with the reason and no error, and one whose shell does not run now, as over
// ssh, still gets the files for its next login.
func TestSetupRefreshOnAMachineWithNoShell(t *testing.T) {
	a, w := panelApp(t)
	w.Files, w.Enabled = hosttest.PanelFilesOld, true
	stores := a.stores
	a.stores = func(ctx context.Context, write bool) setupStores {
		s := stores(ctx, write)
		s.panelAddWhy = errors.New("GNOME Shell is not running in this session")
		return s
	}
	if out, err := runSetup(t, a, "refresh"); err != nil || !slices.Equal(w.Calls, []string{"write"}) {
		t.Errorf("no shell running: err %v, calls %v:\n%s", err, w.Calls, out)
	}
	a.stores = func(ctx context.Context, write bool) setupStores {
		s := stores(ctx, write)
		s.panel, s.panelWhy = nil, errors.New("gsettings not on PATH")
		return s
	}
	if out, err := runSetup(t, a, "refresh"); err != nil || !strings.Contains(out, "- skipped: gsettings not on PATH") {
		t.Errorf("no GNOME: err %v:\n%s", err, out)
	}
	if out, err := runSetup(t, a, "refresh", "--json"); err != nil || !strings.Contains(out, `"panel": "gsettings not on PATH"`) {
		t.Errorf("no GNOME, as JSON: err %v:\n%s", err, out)
	}
}

// A write that fails is printed against the part, and the exit says it.
func TestSetupRefreshThatFailsExitsIncomplete(t *testing.T) {
	a, w := panelApp(t)
	w.Files, w.FailAt = hosttest.PanelFilesOld, 1
	if out, err := runSetup(t, a, "refresh"); !errors.Is(err, errSetupIncomplete) || !strings.Contains(out, "! failed: write: refused") {
		t.Errorf("err %v:\n%s", err, out)
	}
}

// A shell that loads no extension of the user's keeps an install from
// writing the button, which would never show, and the install exits as
// incomplete; status says why, and an uninstall still removes it.
func TestSetupSkipsThePanelButtonWhereUserExtensionsAreOff(t *testing.T) {
	a, w := panelApp(t)
	w.UserExtensionsOff = true
	out, err := runSetup(t, a, "install")
	if !errors.Is(err, errSetupIncomplete) || !strings.Contains(out, "- skipped: "+core.ErrUserExtensionsOff.Error()) || len(w.Calls) != 0 {
		t.Errorf("install: err %v, calls %v:\n%s", err, w.Calls, out)
	}
	w.Files, w.Enabled = hosttest.PanelFilesCurrent, true
	if out, err := runSetup(t, a, "status"); err != nil || !strings.Contains(out, "! the shell's settings switch off every extension of yours") ||
		strings.Contains(out, "next login") {
		t.Errorf("status: err %v, want no next login:\n%s", err, out)
	}
	w.Files = hosttest.PanelFilesOld
	if out, err := runSetup(t, a, "status"); err != nil || !strings.Contains(out, "- stale: ") || strings.Contains(out, "`revier setup install`") {
		t.Errorf("status of old files: err %v, want no install advice:\n%s", err, out)
	}
	if _, err := runSetup(t, a, "uninstall"); err != nil || w.Files != hosttest.PanelFilesNone {
		t.Errorf("uninstall: err %v, files %q", err, w.Files)
	}
}

// A button the user switched off in the Extensions app stays off: install
// rewrites old files, says it left the button off, and enables nothing;
// status calls it off and gives no install advice.
func TestSetupLeavesAPanelButtonTheUserSwitchedOff(t *testing.T) {
	a, w := panelApp(t)
	w.Files, w.Disabled = hosttest.PanelFilesOld, true
	out, err := runSetup(t, a, "install")
	if err != nil || !strings.Contains(out, "- the extension left off, as you switched it") || slices.Contains(w.Calls, "enable") {
		t.Errorf("install: err %v, calls %v:\n%s", err, w.Calls, out)
	}
	if out, err := runSetup(t, a, "status"); err != nil || !strings.Contains(out, "- off: ") || strings.Contains(out, "stale") {
		t.Errorf("status: err %v, want off:\n%s", err, out)
	}
	if out, err := runSetup(t, a, "install"); err != nil || !strings.Contains(out, "- left off: ") {
		t.Errorf("second install: err %v, want left off:\n%s", err, out)
	}
}

// With no GNOME Shell running in the session, as over ssh or on a text
// console, an install skips the button, which no shell would load, and exits
// as incomplete; an uninstall still disables it and removes it, so the next
// GNOME login does not load it.
func TestSetupUninstallsThePanelButtonWithNoShellRunning(t *testing.T) {
	a, w := panelApp(t)
	stores := a.stores
	why := errors.New("GNOME Shell is not running in this session: exit status 2")
	a.stores = func(ctx context.Context, write bool) setupStores {
		s := stores(ctx, write)
		s.panelAddWhy = why
		return s
	}
	out, err := runSetup(t, a, "install")
	if !errors.Is(err, errSetupIncomplete) || !strings.Contains(out, "panel button:\n  - skipped: "+why.Error()) || len(w.Calls) != 0 {
		t.Errorf("install: err %v, calls %v:\n%s", err, w.Calls, out)
	}
	w.Files, w.Enabled = hosttest.PanelFilesCurrent, true
	out, err = runSetup(t, a, "uninstall")
	if err != nil || !strings.Contains(out, "> the extension disabled, and "+hosttest.FakePanelDir+" removed") {
		t.Fatalf("uninstall: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(w.Calls, []string{"disable", "remove"}) || w.Files != hosttest.PanelFilesNone || w.Enabled {
		t.Errorf("uninstall calls = %v, left %+v", w.Calls, *w.FakeShellPanel)
	}
}

// A machine with no GNOME Shell skips the panel button and says why, and
// status --json has it null with the reason under skipped.
func TestSetupSaysWhyThePanelButtonIsSkipped(t *testing.T) {
	a, _ := termApp(t, "", "")
	stores := a.stores
	a.stores = func(ctx context.Context, write bool) setupStores {
		s := stores(ctx, write)
		s.panel, s.panelWhy = nil, errors.New("gnome-extensions not on PATH")
		return s
	}
	out, err := runSetup(t, a, "status")
	if err != nil || !strings.Contains(out, "panel button:\n  - skipped: gnome-extensions not on PATH") {
		t.Errorf("status: err %v:\n%s", err, out)
	}
	out, err = runSetup(t, a, "status", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Panel   *core.ShellPanelReport
		Skipped map[string]string
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if report.Panel != nil || report.Skipped["panel"] != "gnome-extensions not on PATH" {
		t.Errorf("panel = %+v, skipped %q", report.Panel, report.Skipped["panel"])
	}
}
