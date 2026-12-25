package ssh_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hk9890/revier/internal/adapter/ssh"
)

// Both ways to a machine ask no question, share no connection and forward
// neither the user's agent nor X11. The relay carries its one socket or fails,
// and a window carries none, whatever the user's ssh configuration forwards.
func TestTheWaysToAMachine(t *testing.T) {
	r := ssh.New("buildbox")
	relay := r.Relay(t.Context(), "/tmp/there.sock", "/run/here.sock", false, "revier", "_there", "1", "it's")
	window := r.Window([]string{"/opt/100%/revier", "_connected"}, "revier", "_terminal", "1", "t7", "abc")
	for name, argv := range map[string][]string{"relay": relay.Args, "window": window.Args} {
		line := strings.Join(argv, " ")
		for _, want := range []string{"BatchMode=yes", "ConnectTimeout=5", "ServerAliveInterval=3", "ControlPath=none", "ControlMaster=no", "RemoteCommand=none", " -e none ", " -a ", " -x "} {
			if !strings.Contains(line, want) {
				t.Errorf("%s = %q, want %q in it", name, argv, want)
			}
		}
		if i := slices.Index(argv, "--"); i < 0 || argv[i+1] != "buildbox" || len(argv) != i+3 {
			t.Errorf("%s = %q, want the host and one command after --", name, argv)
		}
	}
	if i := slices.Index(relay.Args, "-R"); i < 0 || relay.Args[i+1] != "/tmp/there.sock:/run/here.sock" || slices.Contains(relay.Args, "ExitOnForwardFailure=yes") || !slices.Contains(relay.Args, "-T") {
		t.Errorf("relay = %q, want its socket carried, no end on a forwarding of the user's, and no terminal", relay.Args)
	}
	if got, want := relay.Args[len(relay.Args)-1], ssh.Quiet(`revier _there 1 'it'\''s'`); got != want {
		t.Errorf("relay runs %q, want %q", got, want)
	}
	if tty := r.Relay(t.Context(), "/a", "/b", true, "revier").Args; !slices.Contains(tty, "-tt") {
		t.Errorf("relay on a terminal = %q, want one there", tty)
	}
	if !slices.Contains(window.Args, "ClearAllForwardings=yes") || !slices.Contains(window.Args, "-tt") || slices.Contains(window.Args, "-R") {
		t.Errorf("window = %q, want a terminal and no forwarding", window.Args)
	}
	if !slices.Contains(window.Args, "PermitLocalCommand=yes") || !slices.Contains(window.Args, "LocalCommand='/opt/100%%/revier' _connected") {
		t.Errorf("window = %q, want the command run as it connects", window.Args)
	}
}

// Only what the person must change first stops the tries.
func TestAReasonSaysWhetherATryAgainCanHelp(t *testing.T) {
	r := ssh.New("buildbox")
	for _, tc := range []struct {
		stderr, want string
		refused      bool
	}{
		{"", "buildbox: the connection ended", false},
		{"ssh: connect to host buildbox port 22: Connection timed out", "no answer on port 22", false},
		{"ssh: Could not resolve hostname buildbox: Name or service not known", "does not resolve", false},
		{"me@buildbox: Permission denied (publickey).", "refused the key", true},
		{"No ED25519 host key is known for buildbox.\nHost key verification failed.", "host key not known", true},
		{"@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @\nHost key verification failed.", "not the one this machine knows", true},
	} {
		why, refused := r.Reason(tc.stderr, exitStatus(255))
		if !strings.Contains(why.Error(), tc.want) || refused != tc.refused {
			t.Errorf("Reason(%q) = %q, %v; want %q, %v", tc.stderr, why, refused, tc.want, tc.refused)
		}
	}
}

// ssh passes the command's own status on, and keeps one for itself.
func TestOnlySshsOwnStatusIsNoEndOfTheCommand(t *testing.T) {
	for _, tc := range []struct {
		err   error
		code  int
		ended bool
	}{{nil, 0, true}, {exitStatus(90), 90, true}, {exitStatus(255), 255, false}, {exitStatus(-1), -1, false}} {
		if code, ended := ssh.Ended(tc.err); code != tc.code || ended != tc.ended {
			t.Errorf("Ended(%v) = %d, %v; want %d, %v", tc.err, code, ended, tc.code, tc.ended)
		}
	}
}

// The reason a revier there gives is told as it stands, a revier too old to
// know the command by what to do, and words that are none of revier's not at
// all.
func TestARefusalIsTheMachinesOwnReason(t *testing.T) {
	r := ssh.New("buildbox")
	for stderr, want := range map[string]string{
		"welcome\nrevier: warning: 1 file with problems\nrevier: its programs end when you log out there": "buildbox: its programs end when you log out there",
		"revier: unknown command \"_there\"; revier help lists the commands":                              "update revier on buildbox",
		"zsh:1: command not found: revier":                                                                "no revier on the PATH",
	} {
		if got := r.Refusal(stderr, exitStatus(1)); got == nil || !strings.Contains(got.Error(), want) {
			t.Errorf("Refusal(%q) = %v, want %q", stderr, got, want)
		}
	}
	if got := r.Refusal("welcome to buildbox", exitStatus(1)); got != nil {
		t.Errorf("Refusal of a greeting = %v, want none", got)
	}
}
