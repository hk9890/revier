package main

import (
	"fmt"
	"io"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// printPanelReport is the panel button's part of `revier setup status`:
// what the extension's directory holds, whether the shell's settings enable
// it, and what the running shell says of it.
func printPanelReport(w io.Writer, r core.ShellPanelReport) {
	dir := r.State.Dir
	switch {
	case r.Status == core.ShellPanelCurrent:
		_, _ = fmt.Fprintf(w, "  + ok: %s holds revier's extension, and the shell's settings enable it\n", dir)
	case r.Status == core.ShellPanelMissing:
		_, _ = fmt.Fprintf(w, "  - not installed: no %s\n", dir)
	case r.Status == core.ShellPanelOff:
		_, _ = fmt.Fprintf(w, "  - off: %s holds revier's extension, and you switched it off; `revier setup install` leaves it off\n", dir)
	case !r.FilesCurrent():
		_, _ = fmt.Fprintf(w, "  - stale: %s does not hold the extension this revier writes%s\n", dir, installAdvice(r, "rewrites it"))
	default:
		_, _ = fmt.Fprintf(w, "  - stale: the shell's settings do not enable the extension%s\n", installAdvice(r, "enables it"))
	}
	if r.Status != core.ShellPanelMissing {
		printPanelLoad(w, r)
	}
	if r.State.UserExtensionsOff {
		_, _ = fmt.Fprintln(w, "  ! the shell's settings switch off every extension of yours, so the button does not show")
	}
}

// installAdvice is what `revier setup install` does to a stale extension, or
// nothing where the shell loads no extension of the user's: the install
// refuses that shell.
func installAdvice(r core.ShellPanelReport, does string) string {
	if r.State.UserExtensionsOff {
		return ""
	}
	return "; `revier setup install` " + does
}

// printPanelLoad says what the running shell does with the extension that
// the settings enable.
func printPanelLoad(w io.Writer, r core.ShellPanelReport) {
	switch load := r.State.Loaded; {
	case r.NextLogin() && r.State.LoadedOld:
		_, _ = fmt.Fprintln(w, "    The shell read an older copy of it: log out and in to run this one.")
	case r.NextLogin():
		_, _ = fmt.Fprintln(w, "    The shell has not read it: the button shows from the next login.")
	case load == revier.ShellPanelActive:
		_, _ = fmt.Fprintln(w, "    The shell runs it.")
	case load != revier.ShellPanelUnknown && r.State.Enabled:
		_, _ = fmt.Fprintf(w, "  ! the shell says the extension is %s\n", load)
	}
}

// printPanelPlan is the panel button's part of install, refresh and uninstall,
// marked as the keys are: + already right, > changed by this run, - left alone, !
// failed.
func printPanelPlan(w io.Writer, plan core.ShellPanelPlan, dryRun bool) {
	dir := plan.Report.State.Dir
	switch {
	case plan.Err != "":
		_, _ = fmt.Fprintf(w, "  ! failed: %s\n", plan.Err)
	case plan.Action == core.ShellPanelOK && plan.Report.Status == core.ShellPanelOff:
		_, _ = fmt.Fprintf(w, "  - left off: %s holds revier's extension, and you switched it off\n", dir)
	case plan.Action == core.ShellPanelOK && !plan.Report.State.Enabled:
		_, _ = fmt.Fprintf(w, "  + ok: %s holds revier's extension; the shell's settings do not enable it\n", dir)
	case plan.Action == core.ShellPanelOK:
		_, _ = fmt.Fprintf(w, "  + ok: %s holds revier's extension, and the shell's settings enable it\n", dir)
		printPanelLoad(w, plan.Report)
	case plan.Action == core.ShellPanelAbsent:
		_, _ = fmt.Fprintf(w, "  - not installed: no %s\n", dir)
	case plan.Action == core.ShellPanelRemove:
		_, _ = fmt.Fprintf(w, "  > the extension %s, and %s %s\n", wouldBe("disabled", dryRun), dir, wouldBe("removed", dryRun))
	default:
		if plan.WritesFiles {
			_, _ = fmt.Fprintf(w, "  > %s %s with revier's extension\n", dir, wouldBe("written", dryRun))
		}
		if plan.Enables {
			_, _ = fmt.Fprintf(w, "  > the extension %s in the shell's settings\n", wouldBe("enabled", dryRun))
		}
		if plan.Report.State.Disabled {
			_, _ = fmt.Fprintln(w, "  - the extension left off, as you switched it")
		}
	}
	if plan.NextLogin {
		_, _ = fmt.Fprintln(w, "\n  The shell runs the button as written from the next login.")
	}
}
