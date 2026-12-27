package tui

import (
	"os"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

// ownTabs is what the terminal did with a tab before ExpandTabs.
var ownTabs atomic.Uint32

// ExpandTabs marks the terminal as one that expands tabs, until undo. The
// renderer then moves the cursor with no tab character: kitty puts a tab in the
// cell it starts on, and draws an icon two cells wide only where a space follows
// it, so a tab after an icon halved the icon. In raw mode the terminal expands
// nothing, and a command that holds it has its own tabs back (holding.Run).
func ExpandTabs() (undo func()) {
	ownTabs.Store(swapTabs(unix.TAB3))
	return func() { swapTabs(ownTabs.Load()) }
}

// swapTabs sets what the terminal does with a tab, and returns what it did.
func swapTabs(tabs uint32) (was uint32) {
	fd := int(os.Stdout.Fd())
	modes, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return tabs // no terminal
	}
	was = modes.Oflag & unix.TABDLY
	modes.Oflag = modes.Oflag&^unix.TABDLY | tabs
	_ = unix.IoctlSetTermios(fd, unix.TCSETS, modes)
	return was
}
