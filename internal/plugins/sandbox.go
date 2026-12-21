package plugins

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/sandbox"
)

// SandboxState is how the sandbox holds the program of a plugin the server starts (exec; see package sandbox), for the
// administrators under Plugins.
type SandboxState struct {
	// Mode is the mode of the configuration: "" (where the system can), config.SandboxRequired, config.SandboxOff.
	Mode string `json:"mode,omitempty"`
	// Holds and Lacks are what the sandbox holds on this system and what not (sandbox.HoldFiles, …), in order.
	Holds []string `json:"holds"`
	Lacks []string `json:"lacks"`
	// Landlock is the version of Landlock the kernel has (0: none); Reason says why nothing holds
	// (sandbox.ReasonKernel, …).
	Landlock int    `json:"landlock"`
	Reason   string `json:"reason,omitempty"`
	// Network are the hosts the configuration lets the program reach besides those granted it, at any address
	// (sandbox.network).
	Network []string `json:"network,omitempty"`
}

// Sandbox is how the sandbox holds the program of the plugin; nil for one that runs elsewhere, which its own
// container holds.
func (p *Plugin) Sandbox() *SandboxState { return p.sandbox }

// sandboxFor decides how the program at path is held on a system with support: the spec it is started with (nil:
// none) and what holds. Besides the system it reads the certificates its environment names (env) and what the
// configuration names, and it writes in dir, its own, and what the configuration names. A required sandbox the
// system cannot hold to the files and away from the other processes is an error, as is a path to read or to write
// that is not there.
func sandboxFor(
	path, dir string, env []string, cfg config.PluginSandbox, support sandbox.Support,
) (*sandbox.Spec, *SandboxState, error) {
	state := &SandboxState{
		Mode: cfg.Mode, Holds: []string{}, Lacks: slices.Clone(sandbox.Holds), Landlock: support.Landlock,
	}
	if cfg.Mode == config.SandboxOff {
		return nil, state, nil
	}
	holds, lacks := support.Holds()
	if cfg.Mode == config.SandboxRequired &&
		(!slices.Contains(holds, sandbox.HoldFiles) || !slices.Contains(holds, sandbox.HoldProcesses)) {
		return nil, nil, fmt.Errorf("sandbox.mode: required, but this system cannot hold the program to its files "+
			"and away from the other processes (Landlock %d, %s; see \"The sandbox\" in docs/PLUGINS.md)",
			support.Landlock, whyNot(support))
	}
	if !slices.Contains(holds, sandbox.HoldFiles) {
		state.Reason = support.Reason
		return nil, state, nil
	}
	for key, paths := range map[string][]string{"read": cfg.Read, "write": cfg.Write} {
		for _, given := range paths {
			if _, err := os.Stat(given); err != nil {
				return nil, nil, fmt.Errorf("sandbox.%s: %w", key, err)
			}
		}
	}
	state.Holds, state.Lacks, state.Network = holds, lacks, cfg.Network
	if state.Lacks == nil {
		state.Lacks = []string{}
	}
	spec := &sandbox.Spec{
		Program: path, Read: append(certificates(env), cfg.Read...), Write: append([]string{dir}, cfg.Write...),
		Landlock: support.Landlock, Network: support.Network,
	}
	return spec, state, nil
}

// whyNot says what a system lacks for a sandbox, for the log.
func whyNot(support sandbox.Support) string {
	if support.Reason != "" {
		return map[string]string{
			sandbox.ReasonPlatform: "only Linux has Landlock",
			sandbox.ReasonKernel:   "the kernel has no Landlock (Linux 5.13 or newer), or the container refuses it",
			sandbox.ReasonDisabled: "Landlock is not turned on in the kernel (lsm=…,landlock)",
			sandbox.ReasonRefused:  "the container refuses the calls of Landlock",
		}[support.Reason]
	}
	_, lacks := support.Holds()
	return "it does not hold: " + strings.Join(lacks, ", ")
}

// certificates are the files and directories of certificates the environment names (SSL_CERT_FILE, SSL_CERT_DIR, a
// list) that are there, which a program in a sandbox reads besides those of the system.
func certificates(env []string) []string {
	var paths []string
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		if key != "SSL_CERT_FILE" && key != "SSL_CERT_DIR" {
			continue
		}
		for path := range strings.SplitSeq(value, string(os.PathListSeparator)) {
			if _, err := os.Stat(path); err == nil && filepath.IsAbs(path) {
				paths = append(paths, filepath.Clean(path))
			}
		}
	}
	return paths
}

// withHome is env with HOME and TMPDIR at dir, the directory of a program in a sandbox, where it writes, rather than
// those of the server, which it may not reach; those the configuration sets (given, its env) stay, for the sandbox to
// let the program reach (sandbox.read and sandbox.write).
func withHome(env []string, dir string, given map[string]string) []string {
	out := slices.Clone(env)
	for _, key := range []string{"HOME", "TMPDIR"} {
		if given[key] != "" {
			continue
		}
		out = slices.DeleteFunc(out, func(entry string) bool { return strings.HasPrefix(entry, key+"=") })
		out = append(out, key+"="+dir)
	}
	return out
}
