package main

import (
	"context"
	"fmt"
	"os"

	"github.com/hk9890/revier/internal/adapter/hc"
	"github.com/hk9890/revier/pkg/revier"
)

// cmdHcAttach is what a kitty window of a workspace runs: hc's attach of one
// terminal, titled first, run again after a restart of the core, and held once
// the terminal's program ends. The window sets the core's socket as HC_SOCKET
// and names hc by its path. It has no deadline: it lasts as long as the window.
func cmdHcAttach(args []string) error {
	if len(args) != 2 && len(args) != 3 {
		return fmt.Errorf("usage: revier %s <hc> <terminal> [<instance>]", hc.AttachCmd)
	}
	// A surface that an older revier started names no instance.
	instance := ""
	if len(args) == 3 {
		instance = args[2]
	}
	return (&hc.Host{}).Attach(context.Background(), args[0], revier.PanelID(args[1]), instance, os.Stdin, os.Stdout)
}
