package config

import "testing"

// A machine's host is this machine by its own name or the HostName ssh connects
// to, compared by the first label, so dt and dt.local are one machine. A
// loopback name is a VM or a tunnel reached by its port, not this machine.
func TestAMachineIsCalledByItsFirstLabel(t *testing.T) {
	for _, tc := range []struct {
		names []string
		want  bool
	}{
		{[]string{"dt"}, true},
		{[]string{"DT.local"}, true},
		{[]string{"dt.example.com."}, true},
		{[]string{"alias", "dt.local"}, true},
		{[]string{"localhost"}, false},
		{[]string{"vagrant", "127.0.0.1"}, false},
		{[]string{"buildbox"}, false},
		{[]string{"dt2"}, false},
		{[]string{"buildbox", "10.0.0.7"}, false},
		{nil, false},
	} {
		if got := calls("dt", tc.names...); got != tc.want {
			t.Errorf("calls(dt, %q) = %v, want %v", tc.names, got, tc.want)
		}
	}
	if calls("", "") {
		t.Error("an unknown hostname matched an empty name")
	}
}
