package config

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/hk9890/revier/internal/sshconfig"
)

// Machine knows the ssh destinations that are the machine revier runs on, by
// their own name or by the HostName the ssh configuration gives them. It reads
// the hostname and the ssh configuration once, for every host a caller then
// asks about.
type Machine struct {
	name string
	ssh  sshconfig.File
}

// ThisMachine is the Machine revier runs on. A hostname it cannot read is no
// machine, so no host is this one; an ssh configuration it cannot read gives
// no host a HostName, so a host is this machine by its own name only. An
// Include it cannot read costs only the HostNames that Include gives.
func ThisMachine() Machine {
	var m Machine
	m.name, _ = os.Hostname()
	if path, err := sshconfig.Path(); err == nil {
		m.ssh, _ = sshconfig.Read(path)
	}
	return m
}

// Is reports a host that is this machine. A user in the destination is
// ssh's login, not the machine, so it is left out of the name.
func (m Machine) Is(host string) bool {
	host = host[strings.LastIndex(host, "@")+1:]
	names := []string{host}
	if name := m.ssh.HostName(host); name != "" {
		names = append(names, name)
	}
	return calls(m.name, names...)
}

// calls reports whether a name is one of the machine with that hostname. A name
// is the machine by its first label, so dt and dt.local are one machine. A
// loopback name is not: ssh reaches a VM or a tunnel through one, by its port.
func calls(machine string, names ...string) bool {
	short := func(name string) string {
		label, _, _ := strings.Cut(strings.ToLower(strings.TrimSuffix(name, ".")), ".")
		return label
	}
	return machine != "" && slices.ContainsFunc(names, func(name string) bool { return short(name) == short(machine) })
}

// RemoteMachine is one [[machine]] table of config.toml: a machine the
// machines screen lists. Host is the ssh destination. The list is declared and
// not read from the ssh config, which also names forges and routers that run no
// revier.
type RemoteMachine struct {
	Host string `toml:"host"`
}

// validateMachines refuses a [[machine]] table with no host, with a host ssh
// would read as something else, or with a host an earlier table has. One
// error per table, nil for each one that stands.
func validateMachines(machines []RemoteMachine) []error {
	out := make([]error, len(machines))
	seen := map[string]bool{}
	for i, m := range machines {
		switch {
		case m.Host == "":
			out[i] = fmt.Errorf("machine %d: needs a host", i+1)
		case seen[m.Host]:
			out[i] = fmt.Errorf("machine %q: listed twice", m.Host)
		default:
			if err := ValidHost(m.Host); err != nil {
				out[i] = fmt.Errorf("machine %q: host %w", m.Host, err)
			}
		}
		seen[m.Host] = true
	}
	return out
}

// MachineHosts is the hosts the machines screen lists: every machine
// config.toml declares and no rule refused, in file order, without this
// machine. The file can be shared between machines, so each one is on the list
// and leaves itself off it.
func (c *Config) MachineHosts() []string {
	return slices.DeleteFunc(slices.Clone(c.machines), ThisMachine().Is)
}

// OwnName is what the list of machines calls this one: the host of its own
// entry, else its hostname.
func (c *Config) OwnName() string {
	if i := slices.IndexFunc(c.machines, ThisMachine().Is); i >= 0 {
		return c.machines[i]
	}
	return ThisMachine().name
}

// Declares reports a host that a [[machine]] table names, this machine's
// own entry included.
func (c *Config) Declares(host string) bool {
	return slices.Contains(c.machines, host)
}

// AddMachine writes a new [[machine]] table for host at the end of
// config.toml. A host on the list already is refused, so a host added by
// hand since revier read the file is not added twice.
func AddMachine(root, host string) error {
	return editMachines(root, func(lines []string, _ []table, have []RemoteMachine) ([]string, []RemoteMachine, error) {
		if slices.Contains(have, RemoteMachine{Host: host}) {
			return nil, nil, fmt.Errorf("%s is on the list already", host)
		}
		literal, err := literalOf(host)
		if err != nil {
			return nil, nil, fmt.Errorf("machine.host: %w", err)
		}
		out := strings.TrimRight(strings.Join(lines, "\n"), "\n")
		if out != "" {
			out += "\n\n"
		}
		out += "[[machine]]\nhost = " + literal + "\n"
		return strings.Split(out, "\n"), append(slices.Clone(have), RemoteMachine{Host: host}), nil
	})
}

// RemoveMachine deletes every [[machine]] table for host: a host listed
// twice is on the list by its second table once its first is gone. Each
// table's header and values go; its comments stay.
func RemoveMachine(root, host string) error {
	return editMachines(root, func(lines []string, entries []table, have []RemoteMachine) ([]string, []RemoteMachine, error) {
		want := slices.DeleteFunc(slices.Clone(have), func(m RemoteMachine) bool { return m.Host == host })
		if len(want) == len(have) {
			return nil, nil, fmt.Errorf("%s is not on the list", host)
		}
		// From the last, so each drop leaves the lines of the ones before
		// it where entries found them. A drop at the end of the file can take
		// the blank lines that end the one before it.
		for i := len(have) - 1; i >= 0; i-- {
			if have[i].Host == host {
				lines = dropLines(lines, entries[i].header, min(entries[i].end, len(lines)))
			}
		}
		return endingInNewline(lines), want, nil
	})
}

// editMachines runs one change to the [[machine]] tables of config.toml, and
// writes the result only if it parses as Load parses it and decodes to the
// machines the change meant. Machines written in another form, such as an
// inline array, are refused: the line editor would not find them.
func editMachines(root string, change func(lines []string, entries []table, have []RemoteMachine) ([]string, []RemoteMachine, error)) error {
	path := File(root)
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("%s: %w", path, err)
	}
	cfg, err := parse(old)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	lines := strings.Split(string(old), "\n")
	entries := slices.DeleteFunc(tables(lines), func(t table) bool { return !t.array || t.name != "machine" })
	if len(entries) != len(cfg.Machines) {
		return fmt.Errorf("%s: the machines are not written as [[machine]] tables; change them by hand", path)
	}
	lines, want, err := change(lines, entries, cfg.Machines)
	if err != nil {
		return err
	}
	text := strings.Join(lines, "\n")
	got, err := parse([]byte(text))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := problemsAdded(cfg, got); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if !slices.Equal(got.Machines, want) {
		return fmt.Errorf("%s: the machines did not come out as written; change them by hand", path)
	}
	return replaceFile(path, []byte(text))
}
