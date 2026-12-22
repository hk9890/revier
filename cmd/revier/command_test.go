package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// A directory that is gone is the run's failure.
func TestACommandInAMissingDirectoryDoesNotStart(t *testing.T) {
	err := runTargetCommand(context.Background(), sh("true"), filepath.Join(t.TempDir(), "gone"))
	if err == nil || !strings.Contains(err.Error(), "command did not start") {
		t.Errorf("run = %v, want it not started", err)
	}
}
