// Package sandbox holds a program the server starts (the program of a plugin, see package plugins) to what it needs.
// On Linux with Landlock it reads the system and the files named for it, writes only in its own directories and runs
// nothing there, reaches no other process (neither its memory nor its signals), opens no TCP port to listen at, and
// reaches the network only through the proxy of the server (Spec.Proxy): in a network of its own, where the system
// lets it have one, which has nothing but the proxy; else it connects to no TCP port but that of the proxy and makes
// no socket of UDP or of another protocol.
//
// The server starts this very program again (/proc/self/exe) with the Spec in the environment (EnvSpec): its init
// sets the sandbox up on itself and then gives way to the program (execve), which keeps the sandbox. So there is no
// helper of its own to install, and the program keeps the process the server started, its parent included. What the
// kernel cannot hold, Probe says.
package sandbox

import (
	"errors"
	"os"
	"os/exec"
)

// EnvSpec carries the Spec, as JSON, to the program the server starts again; the sandbox takes it out of the
// environment before it gives way to the program.
const EnvSpec = "CAMUS_SANDBOX"

// Spec is what a program in the sandbox may reach besides the system (the libraries, the certificates, the settings
// of the network and the time zones, its own entries in /proc).
type Spec struct {
	// Program is the program, which it reads and runs; it gets no arguments.
	Program string `json:"program"`
	// Read are files and directories it reads and runs (a directory with all beneath it).
	Read []string `json:"read,omitempty"`
	// Write are directories it reads, writes, makes and removes files in; it runs nothing there.
	Write []string `json:"write,omitempty"`
	// Landlock is the version of Landlock to hold it with: at most the one the kernel has (0: that one). The server
	// names the one it found, so that the program is held as the server says.
	Landlock int `json:"landlock,omitempty"`
	// Proxy is the port of the proxy of the server on the loopback, the only TCP port the program connects to (from
	// version 4 of Landlock on; 0: none).
	Proxy int `json:"proxy,omitempty"`
	// Network: the program gets a network of its own, which has nothing but its loopback, where the server listens at
	// Proxy (see Cmd.Listener). Probe says whether the system lets it have one.
	Network bool `json:"network,omitempty"`
}

// ProxyPort is the port of the proxy in a network of its own (Spec.Network), which nothing else listens at.
const ProxyPort = 3128

// Cmd is the command that starts a program in its sandbox (see Command).
type Cmd struct {
	*exec.Cmd
	// channel is the end of the server of the channel through which the sandbox hands over the listener of the proxy
	// in a network of its own (Spec.Network), child the end of the program until it started; nil without.
	channel, child *os.File
}

// Start starts the program, whose end of the channel is its own from then on.
func (c *Cmd) Start() error {
	err := c.Cmd.Start()
	if c.child != nil {
		_ = c.child.Close()
		c.child = nil
	}
	if err != nil && c.channel != nil {
		_ = c.channel.Close()
		c.channel = nil
	}
	return err
}

// What a sandbox holds.
const (
	// HoldFiles: the program reads only the system and the files named for it, and writes only in its directories.
	HoldFiles = "files"
	// HoldProcesses: the program reaches no other process, neither its memory (ptrace, /proc) nor its signals.
	HoldProcesses = "processes"
	// HoldPorts: the program opens no TCP port to listen at, connects to none but that of the proxy (Spec.Proxy), and
	// makes no socket of UDP or of another protocol (Multipath TCP, say), only of TCP, of Unix and of the routes.
	HoldPorts = "ports"
	// HoldNetwork: the program has a network of its own, with nothing in it but the proxy (Spec.Network): it reaches
	// no host, not even one whose address it knows, but through the proxy.
	HoldNetwork = "network"
)

// Holds are the names of what a sandbox can hold, in order.
var Holds = []string{HoldFiles, HoldProcesses, HoldPorts, HoldNetwork}

// Why a system holds nothing (Support.Reason).
const (
	// ReasonPlatform: only Linux has Landlock.
	ReasonPlatform = "platform"
	// ReasonKernel: the kernel has no Landlock (Linux 5.13 or newer has it).
	ReasonKernel = "kernel"
	// ReasonDisabled: the kernel has Landlock, but it is not turned on (lsm=…,landlock).
	ReasonDisabled = "disabled"
	// ReasonRefused: the container refuses the calls of Landlock (its filter of system calls).
	ReasonRefused = "refused"
)

// ErrUnsupported: the system cannot hold a program (see Support.Reason).
var ErrUnsupported = errors.New("this system cannot hold a program in a sandbox")

// Support is what the system lets a sandbox hold.
type Support struct {
	// Landlock is the version (ABI) of Landlock the kernel has, 0: none.
	Landlock int
	// Seccomp: a filter of system calls holds the signals where Landlock cannot (before version 6), and keeps the
	// program from Multipath TCP, which Landlock does not hold to the ports.
	Seccomp bool
	// Network: the system lets the program have a network of its own (a namespace of the users and one of the
	// network, which a filter of system calls of the container may refuse; see Spec.Network).
	Network bool
	// Reason says why nothing holds (ReasonKernel, …; "": something does).
	Reason string
}

// Holds says what a sandbox holds on this system, and what not, in the order of Holds: the files and the processes
// need Landlock, the signals among the processes its version 6 or the filter of system calls, the ports its version 4
// and the filter, the network Landlock and a network of its own.
func (s Support) Holds() (holds, lacks []string) {
	have := map[string]bool{
		HoldFiles:     s.Landlock >= 1,
		HoldProcesses: s.Landlock >= 6 || s.Landlock >= 1 && s.Seccomp,
		HoldPorts:     s.Landlock >= 4 && s.Seccomp,
		HoldNetwork:   s.Landlock >= 1 && s.Network,
	}
	for _, name := range Holds {
		if have[name] {
			holds = append(holds, name)
		} else {
			lacks = append(lacks, name)
		}
	}
	return holds, lacks
}
