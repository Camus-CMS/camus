package sandbox

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The fields of struct seccomp_data a filter reads: the number of the call, the architecture, and the lower halves of
// its first three arguments (the processors the filter is for are little-endian).
const (
	offsetNr   = 0
	offsetArch = 4
	offsetArg0 = 16
	offsetArg1 = 24
	offsetArg2 = 32
)

// sockTypeMask is the part of the type of a socket that names the type, without SOCK_NONBLOCK and SOCK_CLOEXEC.
const sockTypeMask = 0xf

// fioSetOwn is the ioctl FIOSETOWN, which x/sys/unix does not name: like fcntl F_SETOWN, it names the process that the
// signals of a file (SIGIO, SIGURG) go to.
const fioSetOwn = 0x8901

// guard sets a filter of system calls on the process pid. With signals it lets the program signal only itself and
// its process group, of which it is the leader in a session of its own (see Command), and lets it name no process
// that the signals of a file go to: Landlock holds the signals only from its version 6 on.
// With sockets it lets the program make sockets of TCP, of Unix and of the routes (which Go reads the interfaces
// from) alone: Landlock holds TCP to the ports, not UDP, Multipath TCP (Go listens and dials with it where it can, and
// falls back to TCP) or any other protocol. io_uring, which makes sockets without the call the filter sees, it refuses
// then. Calls of another architecture than that of the program (i386 on x86-64) it refuses altogether, since they
// would pass round it.
func guard(pid int, signals, sockets bool) error {
	filter, err := assemble(callFilter(pid, signals, sockets))
	if err != nil {
		return err
	}
	program := unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]} //nolint:gosec // G115: a few steps
	if err := unix.Prctl(unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER,
		uintptr(unsafe.Pointer(&program)), 0, 0); err != nil {
		return fmt.Errorf("the filter of system calls: %w", err)
	}
	return nil
}

// step is an instruction of a filter, with the label it has and the labels its jump goes to ("": the next step).
type step struct {
	label   string
	code    uint16
	k       uint32
	yes, no string
}

// callFilter are the steps of the filter of guard for the process pid. The signals: kill to itself, to its group
// (-pid) and to 0 (its group); tgkill, rt_sigqueueinfo and rt_tgsigqueueinfo to itself; tkill and pidfd_send_signal
// never, since neither tells whom they signal in a way the filter can read; fcntl F_SETOWN and F_SETOWN_EX and ioctl
// FIOSETOWN and SIOCSPGRP never, by which the kernel would send the signals of a file to another process (with
// F_SETSIG a signal of the program's choice). The sockets: socket of AF_UNIX, of AF_NETLINK with NETLINK_ROUTE, and of
// AF_INET and AF_INET6 with SOCK_STREAM and the protocol 0 or IPPROTO_TCP; io_uring_setup never.
func callFilter(pid int, signals, sockets bool) []step {
	self := uint32(pid)          //nolint:gosec // G115: a process ID
	group := uint32(-int32(pid)) //nolint:gosec // G115: the low half of -pid, as the kernel reads a pid_t
	allow := uint32(unix.SECCOMP_RET_ALLOW)
	deny := uint32(unix.SECCOMP_RET_ERRNO) | uint32(unix.EPERM)&unix.SECCOMP_RET_DATA
	load := func(label string, offset uint32) step {
		return step{label: label, code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, k: offset}
	}
	is := func(k uint32, yes string) step {
		return step{code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, k: k, yes: yes}
	}
	answer := func(label string, k uint32) step { return step{label: label, code: unix.BPF_RET | unix.BPF_K, k: k} }
	steps := []step{
		load("", offsetArch),
		{code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, k: auditArch, no: "deny"},
		load("", offsetNr),
	}
	if firstForeignCall != 0 {
		steps = append(steps, step{code: unix.BPF_JMP | unix.BPF_JGE | unix.BPF_K, k: firstForeignCall, yes: "deny"})
	}
	if sockets {
		steps = append(steps, is(unix.SYS_SOCKET, "socket"), is(unix.SYS_IO_URING_SETUP, "deny"))
	}
	if signals {
		steps = append(steps,
			is(unix.SYS_KILL, "kill"),
			is(unix.SYS_TGKILL, "self"),
			is(unix.SYS_RT_SIGQUEUEINFO, "self"),
			is(unix.SYS_RT_TGSIGQUEUEINFO, "self"),
			is(unix.SYS_TKILL, "deny"),
			is(unix.SYS_PIDFD_SEND_SIGNAL, "deny"),
			is(unix.SYS_FCNTL, "fcntl"),
			is(unix.SYS_IOCTL, "ioctl"),
		)
	}
	steps = append(steps, answer("", allow))
	if sockets {
		steps = append(steps,
			load("socket", offsetArg0),
			is(unix.AF_UNIX, "allow"),
			is(unix.AF_INET, "inet"),
			is(unix.AF_INET6, "inet"),
			step{code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, k: unix.AF_NETLINK, no: "deny"},
			load("", offsetArg2),
			is(unix.NETLINK_ROUTE, "allow"),
			answer("", deny),
			load("inet", offsetArg1),
			step{code: unix.BPF_ALU | unix.BPF_AND | unix.BPF_K, k: sockTypeMask},
			step{code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, k: unix.SOCK_STREAM, no: "deny"},
			load("", offsetArg2),
			is(0, "allow"),
			is(unix.IPPROTO_TCP, "allow"),
			answer("", deny),
		)
	}
	if signals {
		steps = append(steps,
			load("kill", offsetArg0),
			is(self, "allow"),
			is(0, "allow"),
			is(group, "allow"),
			answer("", deny),
			load("self", offsetArg0),
			is(self, "allow"),
			answer("", deny),
			load("fcntl", offsetArg1),
			is(unix.F_SETOWN, "deny"),
			is(unix.F_SETOWN_EX, "deny"),
			answer("", allow),
			load("ioctl", offsetArg1),
			is(fioSetOwn, "deny"),
			is(unix.SIOCSPGRP, "deny"),
			answer("", allow),
		)
	}
	return append(steps, answer("deny", deny), answer("allow", allow))
}

// assemble turns the steps into a filter, their labels into the distances of the jumps, which only go forward.
func assemble(steps []step) ([]unix.SockFilter, error) {
	at := map[string]int{}
	for i, instruction := range steps {
		if instruction.label != "" {
			at[instruction.label] = i
		}
	}
	filter := make([]unix.SockFilter, len(steps))
	for i, instruction := range steps {
		jump := func(label string) (uint8, error) {
			if label == "" {
				return 0, nil
			}
			target, ok := at[label]
			if !ok || target <= i || target-i-1 > 255 {
				return 0, fmt.Errorf("the filter of system calls: no jump from step %d to %q", i, label)
			}
			return uint8(target - i - 1), nil //nolint:gosec // G115: at most 255, as checked above
		}
		yes, err := jump(instruction.yes)
		if err != nil {
			return nil, err
		}
		no, err := jump(instruction.no)
		if err != nil {
			return nil, err
		}
		filter[i] = unix.SockFilter{Code: instruction.code, Jt: yes, Jf: no, K: instruction.k}
	}
	return filter, nil
}
