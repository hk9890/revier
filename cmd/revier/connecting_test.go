package main

import (
	"bytes"
	"strings"
	"testing"
)

// A visit draws on the alternate screen from its first byte to its last, also
// one that ends before ssh starts: what the shell showed is there after it.
func TestAVisitLeavesTheShellsScreenAlone(t *testing.T) {
	var out bytes.Buffer
	if err := cmdVisit(&out, []string{"no/host", "terminal"}, strings.NewReader("")); err == nil {
		t.Fatal("cmdVisit took a host with a slash")
	}
	got := out.String()
	enter, clear := strings.Index(got, "\x1b[?1049h"), strings.Index(got, "\x1b[2J")
	if enter != 0 || clear < enter || !strings.HasSuffix(got, "\x1b[?1049l") {
		t.Errorf("the visit wrote %q, want the alternate screen around all of it", got)
	}
}

// Esc alone and ctrl+c leave the page. Every other key, one that starts with
// the byte of Esc too, does nothing.
func TestOnlyEscAndCtrlCLeaveTheConnectingPage(t *testing.T) {
	for keys, want := range map[string]bool{
		"\x1b": true, "\x1b\x1b": true, "\x03": true, "hello\x03": true,
		"hello": false, "\x1b[A": false, "\x1bx": false, "\r": false, "": false,
	} {
		if got := leavesConnecting([]byte(keys)); got != want {
			t.Errorf("%q leaves = %v, want %v", keys, got, want)
		}
	}
}
