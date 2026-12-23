package kitty

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hk9890/revier/pkg/revier"
)

// Away is the windows of the workspace kitties that show a project of another
// machine. The View that drew them ran in a process of its own, so this reads
// their vars whatever runtime this machine uses.
type Away struct{ kitty Host }

// noteVar marks the window Tell opens with the panel and the instance it stands
// over, which a key pressed in it means. Its name begins with viewPanelVar's, as
// kitty looks for a var by a part of its name: a key that holds only in a window
// of the view, as the close key's (viewWindow), holds in this one.
const noteVar = viewPanelVar + "_NOTE"

func (a *Away) AwayFocused(ctx context.Context) (now, last revier.TargetRef, err error) {
	for _, socket := range a.kitty.socketList() {
		if !workspaceSocket.MatchString(socket) {
			continue
		}
		windows, err := a.kitty.ls(ctx, socket)
		if err != nil {
			continue
		}
		for _, w := range windows {
			if w.IsFocused {
				now = awayIn(w)
			}
		}
	}
	_, w, err := a.kitty.lastFocused(ctx)
	if err != nil || w == nil {
		return now, revier.TargetRef{}, err
	}
	return now, awayIn(*w), nil
}

// awayIn is the instance of another machine an OS window shows.
func awayIn(w osWindow) revier.TargetRef {
	return awayRef(instanceIn(w), w.WMName)
}

// awayRef is the ref a window's var holds, zero for one of this machine. hc's is
// the one runtime whose instances another machine shows.
func awayRef(id, title string) revier.TargetRef {
	ref := revier.TargetRef{Host: "hc", ID: id, Title: title}
	if machine, _ := ref.Machine(); machine == "" {
		return revier.TargetRef{}
	}
	return ref
}

func (a *Away) AwayPanel(ctx context.Context, panel revier.PanelID) (revier.TargetRef, revier.PanelID, error) {
	socket := a.kitty.here()
	if socket == "" {
		return revier.TargetRef{}, "", nil
	}
	windows, err := a.kitty.ls(ctx, socket)
	if err != nil {
		return revier.TargetRef{}, "", err
	}
	for _, w := range windows {
		for _, t := range w.Tabs {
			for _, win := range t.Windows {
				if strconv.Itoa(win.ID) != panel.String() {
					continue
				}
				id, own := win.UserVars[viewInstanceVar], win.UserVars[viewPanelVar]
				if note, ok := win.UserVars[noteVar]; ok {
					own, id, _ = strings.Cut(note, " ")
				}
				ref := awayRef(id, w.WMName)
				if ref.IsZero() {
					return ref, "", nil
				}
				return ref, revier.PanelID(own), nil
			}
		}
	}
	return revier.TargetRef{}, "", nil
}

// Tell shows text over the window that shows the panel, or with none over the
// active window of the instance, until Enter. It is for a key pressed there that
// did nothing: the key has no terminal to say so in. A panel that has such a
// text over it already is left at that.
func (a *Away) Tell(ctx context.Context, ref revier.TargetRef, panel revier.PanelID, text string) error {
	for _, socket := range a.kitty.socketList() {
		windows, err := a.kitty.ls(ctx, socket)
		if err != nil {
			continue
		}
		for _, w := range windows {
			if instanceIn(w) != ref.ID {
				continue
			}
			over, panel := noteOver(w, panel)
			note := panel + " " + ref.ID
			if noted(w, note) {
				return nil
			}
			id := strconv.Itoa(over)
			_, err := a.kitty.launch(ctx, socket, "--type=overlay", "--match", "window_id:"+id, "--next-to", "id:"+id, "--var", noteVar+"="+note,
				"sh", "-c", `printf '\n %s\n\n Press Enter.' "$1"; read -r _`, "sh", text)
			return err
		}
	}
	return fmt.Errorf("kitty: %s: %w", ref.ID, errNotShown)
}

// noteOver is the kitty window a note about the panel stands over, and that
// window's panel: the active window's with none, or with one that is gone.
func noteOver(w osWindow, panel revier.PanelID) (window int, own string) {
	active, _ := activeWindow(w)
	for _, t := range w.Tabs {
		for _, win := range t.Windows {
			shows := win.UserVars[viewPanelVar]
			if panel != "" && shows == panel.String() {
				return win.ID, shows
			}
			if win.ID != active {
				continue
			}
			window, own = win.ID, shows
			if note, ok := win.UserVars[noteVar]; ok {
				own, _, _ = strings.Cut(note, " ")
			}
		}
	}
	return window, own
}

// noted reports a note in the OS window that says so already.
func noted(w osWindow, note string) bool {
	for _, t := range w.Tabs {
		for _, win := range t.Windows {
			if win.UserVars[noteVar] == note {
				return true
			}
		}
	}
	return false
}
