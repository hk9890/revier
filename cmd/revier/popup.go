package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image/color"
	"os"
	"os/exec"

	"github.com/lucasb-eyer/go-colorful"

	"github.com/hk9890/revier/internal/core"
	"github.com/hk9890/revier/pkg/revier"
)

// popupPick reads what `revier popup` is asked to open on: an agent by
// --agent, a session id or its address, or a project by -p. A pick that can
// name nothing is refused here, before any window opens; whether an agent
// holds it is the surface's to find, on its own survey.
func popupPick(a *app, args []string) (core.PopupPick, error) {
	const usage = "usage: revier popup [--agent <session|address> | -p <project>]"
	fs := flag.NewFlagSet("popup", flag.ContinueOnError)
	project := projectFlag(fs)
	var agent string
	fs.Func("agent", "open on the agent that holds this session or has this address", func(value string) error {
		if value == "" {
			return errors.New("it names no agent")
		}
		agent = value
		return nil
	})
	pos, err := parseArgs(fs, args)
	if err != nil {
		return core.PopupPick{}, err
	}
	if len(pos) != 0 {
		return core.PopupPick{}, errors.New(usage)
	}
	pick := core.PopupPick{Agent: agent, Project: revier.ProjectName(*project)}
	if p, ok := a.project(pick.Project); ok {
		pick.Project = p.Name
	}
	if err := core.CheckPick(a.projects, pick); err != nil {
		return core.PopupPick{}, fmt.Errorf("popup: %w", err)
	}
	return pick, nil
}

// cmdPopup raises the popup, or opens the TUI in a kitty window of its own and
// places it, on what pick names when it names anything. The tools it needs
// are named when missing, because a desktop key that does nothing says
// nothing about why.
func cmdPopup(ctx context.Context, a *app, pick core.PopupPick) error {
	if _, err := exec.LookPath("kitty"); err != nil {
		return errors.New("popup: kitty is not on PATH; the popup is the TUI in a kitty window (https://sw.kovidgoyal.net/kitty/)")
	}
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("popup: %w", err)
	}
	a.core.WindowRules = popupRules(a.core.Window)
	// The project the surface opens on is the pick's, else resolved here, at
	// the keypress, where the focused window is still the user's: once the
	// popup is up it is the focused window itself, and no target matches it.
	// A launch alone pays for the resolve; a raise of the hidden popup finds
	// the focused window's project in the listing the press made already.
	_, err = a.core.Popup(ctx, pick, a.projects, func(ctx context.Context) []string {
		start := pick.PickProject()
		if start == "" {
			if p, err := a.resolveProject(ctx, ""); err == nil {
				start = p.Name
			}
		}
		return popupArgv(self, start, pick.Agent, popupListenOn(), popupBorder())
	})
	if !errors.Is(err, core.ErrNoPopupHost) {
		return err
	}
	if _, lookErr := exec.LookPath("wctl"); lookErr != nil {
		return errors.New("popup: wctl is not on PATH; the popup needs GNOME with the Window Control extension and its wctl (https://github.com/carlo9890/gnome-window-control)")
	}
	return fmt.Errorf("popup: %w; it needs GNOME with the Window Control extension enabled, and [hosts] window must allow gnome (https://github.com/carlo9890/gnome-window-control)", err)
}

// popupBorder is the theme's border colour, as kitty reads one.
func popupBorder() string { return hexOf(configuredTheme().Border.GetForeground()) }

// hexOf is a colour as #rrggbb.
func hexOf(c color.Color) string {
	rgb, _ := colorful.MakeColor(c)
	return rgb.Hex()
}

// popupArgv is the kitty that runs the surface as the popup, opening on
// start when there is one, and on the agent agent names when it is not empty. This kitty holds the popup alone: no target opens
// in it, so its options reach nothing else.
//
// Without remember_window_size=no, the popup opens at the size of the last
// kitty window closed; one as large as the workarea is maximized, and a
// maximized window refuses the placement. The option also keeps the popup's
// own size out of what the user's next kitty window opens at. The popup has
// no title bar, and no kitty key but copy and paste: any other, kitty's or
// the user's or revier's own, could open a window or a tab in it. Copy and
// paste are on kitty's keys and on ctrl+c and ctrl+v. ctrl+c copies kitty's
// selection and clears it, so the next ctrl+c reaches the surface, where it
// quits, or cancels a shutdown, close or restore that runs. env(1) marks the
// surface as the popup's (core.PopupEnv) and names its project, empty when
// none resolved, and the agent a pick names (core.PopupAgentEnv), and
// nothing else: kitty's own env option would reach every window this kitty
// opens. The variable is set either way, which is what
// makes the surface the popup.
//
// A line of one pixel in the colour border marks where the popup ends over a
// dark window. A kitty before 0.44 does not know the option that draws it for a
// single window, logs that, and opens the popup without the line; one before
// 0.51.1 can leave the line out. The margins are off, as kitty draws the line
// inside them. Colours in kitty's automatic theme files win over these.
//
// listenOn is the control socket of this kitty, a file only the user can
// reach, in place of the one `listen_on` in kitty.conf names, and remote
// control is on for that socket alone. With none, kitty.conf decides both: a
// socket it names may be one every user can reach. revier does not reach
// the popup through it: the switch of its list comes over the surface's own
// socket, and the raise after a restore by its class. scripts/lease-machines
// reads the popup's text there.
func popupArgv(self string, start revier.ProjectName, agent, listenOn, border string) []string {
	surface := []string{"env", core.PopupEnv + "=" + string(start)}
	if agent != "" {
		surface = append(surface, core.PopupAgentEnv+"="+agent)
	}
	argv := []string{"kitty", "--class", core.PopupClass, "--title", "revier"}
	if listenOn != "" {
		argv = append(argv, "--listen-on", listenOn, "-o", "allow_remote_control=socket-only")
	}
	argv = append(argv,
		"-o", "remember_window_size=no",
		"-o", "hide_window_decorations=yes",
		"-o", "clear_all_shortcuts=yes",
		"-o", "map=kitty_mod+c copy_to_clipboard",
		"-o", "map=kitty_mod+v paste_from_clipboard",
		"-o", "map=ctrl+c copy_and_clear_or_interrupt",
		"-o", "map=ctrl+v paste_from_clipboard",
		"-o", "draw_window_borders_for_single_window=yes",
		"-o", "window_border_width=1px",
		"-o", "window_margin_width=0",
		"-o", "single_window_margin_width=-1",
		"-o", "active_border_color="+border,
		"-o", "inactive_border_color="+border,
		"-e")
	return append(append(argv, surface...), self)
}
