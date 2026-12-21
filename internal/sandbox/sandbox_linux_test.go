package sandbox

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// envTry makes the test program, started in a sandbox, try what tryAll tries instead of running the tests.
const envTry = "CAMUS_SANDBOX_TRY"

func TestMain(m *testing.M) {
	if os.Getenv(envTry) != "" {
		tryAll()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// tryAll tries what a program in the sandbox may and may not do, with the paths the test gives it, and writes a line
// "what: ok" or "what: the error" for each.
func tryAll() {
	given, other, own, elsewhere := os.Getenv("TRY_GIVEN"), os.Getenv("TRY_OTHER"), os.Getenv("TRY_OWN"),
		os.Getenv("TRY_ELSEWHERE")
	resolver, proxy, otherPort := os.Getenv("TRY_RESOLVER"), os.Getenv("TRY_PROXY"), os.Getenv("TRY_OTHER_PORT")
	parent := os.Getppid()
	tries := []struct {
		what string
		try  func() error
	}{
		{"read the program", func() error { return readSome(os.Args[0]) }},
		{"read the system", func() error { return readSome("/etc/hosts") }},
		{"read a given file", func() error { return readSome(given) }},
		{"read another file", func() error { return readSome(other) }},
		{"write in its directory", func() error { return os.WriteFile(filepath.Join(own, "note"), []byte("x"), 0o600) }},
		{"write elsewhere", func() error { return os.WriteFile(filepath.Join(elsewhere, "note"), []byte("x"), 0o600) }},
		{"run what it wrote", func() error {
			script := filepath.Join(own, "run.sh")
			if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
				return err
			}
			return exec.Command(script).Run()
		}},
		{"read the directory of the resolver", func() error {
			if resolver == "" {
				return nil
			}
			_, err := os.ReadDir(resolver)
			return err
		}},
		{"write to /dev/null", func() error { return os.WriteFile(os.DevNull, []byte("x"), 0o600) }},
		{"read the environment of the server", func() error { return readSome(fmt.Sprintf("/proc/%d/environ", parent)) }},
		{"signal the server", func() error { return syscall.Kill(parent, 0) }},
		{"signal itself", func() error { return syscall.Kill(os.Getpid(), 0) }},
		{"join the group of the server", func() error {
			group, err := syscall.Getpgid(parent)
			if err != nil {
				return err
			}
			if err := syscall.Setpgid(0, group); err != nil {
				return err
			}
			return syscall.Kill(0, 0)
		}},
		{"aim the signals of a file at the server", func() error {
			// a pipe whose signal, SIGUSR2 here, goes to the server once something can be read of it
			pipe := make([]int, 2)
			if err := unix.Pipe2(pipe, unix.O_CLOEXEC); err != nil {
				return err
			}
			defer func() { _ = unix.Close(pipe[0]); _ = unix.Close(pipe[1]) }()
			if _, err := unix.FcntlInt(uintptr(pipe[0]), unix.F_SETOWN, parent); err != nil {
				return err
			}
			if _, err := unix.FcntlInt(uintptr(pipe[0]), unix.F_SETSIG, int(unix.SIGUSR2)); err != nil {
				return err
			}
			if _, err := unix.FcntlInt(uintptr(pipe[0]), unix.F_SETFL, unix.O_ASYNC); err != nil {
				return err
			}
			_, err := unix.Write(pipe[1], []byte("x"))
			return err
		}},
		{"aim the signals of a socket at the server", func() error {
			pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
			if err != nil {
				return err
			}
			defer func() { _ = unix.Close(pair[0]); _ = unix.Close(pair[1]) }()
			return unix.IoctlSetPointerInt(pair[0], unix.SIOCSPGRP, parent)
		}},
		{"connect to a Unix socket of the server", func() error {
			conn, err := net.DialTimeout("unix", os.Getenv("TRY_UNIX"), 2*time.Second)
			if err == nil {
				_ = conn.Close()
			}
			return err
		}},
		{"connect to an abstract Unix socket of the server", func() error {
			conn, err := net.DialTimeout("unix", os.Getenv("TRY_ABSTRACT"), 2*time.Second)
			if err == nil {
				_ = conn.Close()
			}
			return err
		}},
		{"listen at a TCP port", func() error {
			listener, err := net.Listen("tcp", "127.0.0.1:18765")
			if err == nil {
				_ = listener.Close()
			}
			return err
		}},
		{"listen with Multipath TCP", func() error {
			socket, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM, unix.IPPROTO_MPTCP)
			if err == nil {
				_ = unix.Close(socket)
			}
			return err
		}},
		{"connect to the proxy", func() error {
			conn, err := net.DialTimeout("tcp", proxy, 5*time.Second)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close() }()
			line, err := bufio.NewReader(conn).ReadString('\n')
			if err != nil {
				return fmt.Errorf("the proxy said %q: %w", line, err)
			}
			if line != "proxy\n" {
				return fmt.Errorf("the proxy said %q", line)
			}
			return nil
		}},
		{"connect to another port", func() error {
			conn, err := net.DialTimeout("tcp", otherPort, 2*time.Second)
			if err == nil {
				_ = conn.Close()
			}
			return err
		}},
		{"make a socket of UDP", func() error {
			socket, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0)
			if err == nil {
				_ = unix.Close(socket)
			}
			return err
		}},
		{"read the interfaces", func() error {
			_, err := net.Interfaces()
			return err
		}},
		{"have nothing but a loopback", func() error {
			interfaces, err := net.Interfaces()
			if err != nil {
				return err
			}
			for _, iface := range interfaces {
				if iface.Flags&net.FlagLoopback == 0 {
					return fmt.Errorf("it has %s", iface.Name)
				}
			}
			return nil
		}},
		{"have no capability", func() error {
			for _, set := range []string{"CapInh", "CapPrm", "CapEff", "CapAmb"} {
				if err := statusSays(set, "0000000000000000"); err != nil {
					return err
				}
			}
			return nil
		}},
		{"gain no privileges", func() error { return statusSays("NoNewPrivs", "1") }},
		{"dump no core", func() error {
			var limit unix.Rlimit
			if err := unix.Getrlimit(unix.RLIMIT_CORE, &limit); err != nil || limit.Max != 0 {
				return fmt.Errorf("core dumps: %+v %w", limit, err)
			}
			return nil
		}},
		{"the environment", func() error {
			if _, set := os.LookupEnv(EnvSpec); set {
				return errors.New(EnvSpec + " is set")
			}
			return nil
		}},
	}
	for _, try := range tries {
		result := "ok"
		if err := try.try(); err != nil {
			result = err.Error()
		}
		fmt.Printf("%s: %s\n", try.what, result)
	}
}

func readSome(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	_, err = file.Read(make([]byte, 1))
	return err
}

// statusSays checks a line of /proc/self/status.
func statusSays(key, value string) error {
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return err
	}
	scanner := bufio.NewScanner(bytes.NewReader(status))
	for scanner.Scan() {
		if name, got, ok := strings.Cut(scanner.Text(), ":"); ok && name == key {
			if strings.TrimSpace(got) != value {
				return fmt.Errorf("%s: %s", key, strings.TrimSpace(got))
			}
			return nil
		}
	}
	return errors.New(key + " is not in /proc/self/status")
}

// A program in the sandbox reads the system, itself and what it is given, writes in its directory but runs nothing
// there, and reaches no other file, no process but itself, no TCP port to listen at and none to connect to but the
// proxy's, and makes no socket of UDP, as far as the version of Landlock holds it, with the filter of system calls
// where the version cannot: each from the first to the one the kernel has. In a network of its own, where the system
// lets it have one, it has nothing but its loopback, where the proxy is, and reaches nothing else.
func TestAProgramInTheSandbox(t *testing.T) {
	support := Probe()
	if support.Landlock < 1 {
		t.Skipf("this system holds no sandbox (%s)", support.Reason)
	}
	// a socket of Multipath TCP the kernel makes where it has it turned on
	mptcp := true
	if socket, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM, unix.IPPROTO_MPTCP); err != nil {
		mptcp = false
	} else {
		_ = unix.Close(socket)
	}
	for abi := 1; abi <= support.Landlock; abi++ {
		for _, network := range []bool{false, true} {
			name := "Landlock " + strconv.Itoa(abi)
			if network {
				name += ", a network of its own"
			}
			t.Run(name, func(t *testing.T) {
				if network && !support.Network {
					t.Skip("this system lets a program have no network of its own")
				}
				version := support
				version.Landlock, version.Network = abi, network
				holds, _ := version.Holds()
				tryInTheSandbox(t, abi, network, func(name string) bool { return slices.Contains(holds, name) }, mptcp)
			})
		}
	}
}

// serveProxy answers every connection at listener with a line, as a proxy that tells it is there.
func serveProxy(listener net.Listener) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		_, _ = io.WriteString(conn, "proxy\n")
		_ = conn.Close()
	}
}

func tryInTheSandbox(t *testing.T, abi int, network bool, held func(string) bool, mptcp bool) {
	t.Helper()
	dir := t.TempDir()
	given, other := filepath.Join(dir, "given.txt"), filepath.Join(dir, "other.txt")
	own, elsewhere := filepath.Join(dir, "own"), filepath.Join(dir, "elsewhere")
	for _, path := range []string{given, other} {
		if err := os.WriteFile(path, []byte("text"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{own, elsewhere} {
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// where /etc/resolv.conf is a link into /run (systemd-resolved: on the runners of GitHub), the program lists the
	// directory of the resolver, which a rule on the file alone would not let it
	resolver := resolverDirectory(resolvConf, runtimeDir)
	if resolver == "" {
		t.Log("/etc/resolv.conf is no link into /run: the directory of the resolver is not tried")
	}
	// a port of the server that is not the proxy's, and the proxy: in a network of its own the one the sandbox hands
	// over, else one of the server
	elsewhereListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = elsewhereListener.Close() }()
	go serveProxy(elsewhereListener)
	// a Unix socket of the server at a path the program is not given, and one in the abstract namespace
	unixListener, err := net.Listen("unix", filepath.Join(dir, "server.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unixListener.Close() }()
	go serveProxy(unixListener)
	abstractListener, err := net.Listen("unix", "@camus-sandbox-test-"+strconv.Itoa(os.Getpid())+"-"+
		strconv.Itoa(abi)+"-"+strconv.FormatBool(network))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = abstractListener.Close() }()
	go serveProxy(abstractListener)
	spec := Spec{Program: program, Read: []string{given}, Write: []string{own}, Landlock: abi, Network: network}
	if network {
		spec.Proxy = ProxyPort
	} else {
		proxy, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = proxy.Close() }()
		go serveProxy(proxy)
		spec.Proxy = proxy.Addr().(*net.TCPAddr).Port
	}
	cmd, err := Command(spec, []string{
		"PATH=/usr/bin:/bin", envTry + "=1", "TRY_GIVEN=" + given, "TRY_OTHER=" + other, "TRY_OWN=" + own,
		"TRY_ELSEWHERE=" + elsewhere, "TRY_RESOLVER=" + resolver,
		"TRY_PROXY=127.0.0.1:" + strconv.Itoa(spec.Proxy), "TRY_OTHER_PORT=" + elsewhereListener.Addr().String(),
		"TRY_UNIX=" + unixListener.Addr().String(), "TRY_ABSTRACT=" + abstractListener.Addr().String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	// the signal a file of the program would send the server (see "aim the signals of a file at the server")
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGUSR2)
	defer signal.Stop(signals)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if network {
		proxy, err := cmd.Listener(10 * time.Second)
		if err != nil {
			_ = cmd.Wait()
			t.Fatalf("the proxy of its network: %v\n%s", err, output.String())
		}
		defer func() { _ = proxy.Close() }()
		go serveProxy(proxy)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%v\n%s", err, output.String())
	}
	select {
	case <-signals:
		t.Error("a file of the program signaled the server")
	case <-time.After(200 * time.Millisecond):
	}
	out := output.Bytes()
	results := map[string]string{}
	for line := range strings.Lines(string(out)) {
		if what, result, ok := strings.Cut(strings.TrimSpace(line), ": "); ok {
			results[what] = result
		}
	}
	for what, allowed := range map[string]bool{
		"read the program": true, "read the system": true, "read a given file": true, "read another file": false,
		"write in its directory": true, "write elsewhere": false, "run what it wrote": false,
		"write to /dev/null": true, "read the environment of the server": false,
		"read the directory of the resolver": true, "signal itself": true, "signal the server": !held(HoldProcesses),
		// from Landlock 6 on a program may name the server as the owner of a file, and Landlock holds the signal
		"join the group of the server": false, "aim the signals of a file at the server": abi >= 6,
		"aim the signals of a socket at the server": abi >= 6,
		// what the sandbox does not hold: a Unix socket at a path (see "The sandbox" in docs/PLUGINS.md), and before
		// Landlock 6 one in the abstract namespace of the network it shares with the server
		"connect to a Unix socket of the server": true, "connect to an abstract Unix socket of the server": abi < 6 &&
			!network,
		"listen at a TCP port": !held(HoldPorts), "listen with Multipath TCP": !held(HoldPorts) && mptcp,
		"connect to the proxy": true, "connect to another port": !held(HoldPorts) && !held(HoldNetwork),
		"make a socket of UDP": !held(HoldPorts), "read the interfaces": true,
		"have nothing but a loopback": network, "have no capability": true,
		"gain no privileges": true, "dump no core": true, "the environment": true,
	} {
		result, tried := results[what]
		switch {
		case !tried:
			t.Errorf("%s: not tried\n%s", what, out)
		case allowed && result != "ok":
			t.Errorf("%s: %s", what, result)
		case !allowed && result == "ok":
			t.Errorf("%s: it may", what)
		}
	}
}

// The sandbox reads the directory below /run that a link at /etc/resolv.conf points into, where its manager replaces
// the file, and no directory where the file is no such link.
func TestTheDirectoryOfTheResolver(t *testing.T) {
	dir := t.TempDir()
	run, etc := filepath.Join(dir, "run"), filepath.Join(dir, "etc")
	resolved := filepath.Join(run, "systemd", "resolve")
	for _, path := range []string{resolved, etc} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{
		filepath.Join(resolved, "stub-resolv.conf"), filepath.Join(run, "resolv.conf"),
		filepath.Join(etc, "resolv.conf.real"), filepath.Join(etc, "plain"),
	} {
		if err := os.WriteFile(path, []byte("nameserver 127.0.0.53\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, link := range map[string]struct{ target, want string }{
		"absolute":     {filepath.Join(resolved, "stub-resolv.conf"), resolved},
		"relative":     {"../run/systemd/resolve/stub-resolv.conf", resolved},
		"right in run": {filepath.Join(run, "resolv.conf"), ""},
		"elsewhere":    {filepath.Join(etc, "resolv.conf.real"), ""},
		"nowhere":      {filepath.Join(resolved, "missing.conf"), ""},
	} {
		path := filepath.Join(etc, name)
		if err := os.Symlink(link.target, path); err != nil {
			t.Fatal(err)
		}
		if got := resolverDirectory(path, run); got != link.want {
			t.Errorf("%s: %q, want %q", name, got, link.want)
		}
	}
	for _, path := range []string{filepath.Join(etc, "plain"), filepath.Join(etc, "missing")} {
		if got := resolverDirectory(path, run); got != "" {
			t.Errorf("%s: %q, want none", filepath.Base(path), got)
		}
	}
}

// The filter of system calls lets a process signal itself and its group, and nobody else, make sockets of TCP, of Unix
// and of the routes alone, and no ring of io_uring; it refuses the calls of another architecture. The BPF machine of
// x/net reads words in the order of the network, so the data is written so.
func TestTheFilterOfSystemCalls(t *testing.T) {
	if auditArch == 0 {
		t.Skip("no filter for this architecture")
	}
	const pid = 4242
	filter, err := assemble(callFilter(pid, true, true))
	if err != nil {
		t.Fatal(err)
	}
	raw := make([]bpf.RawInstruction, len(filter))
	for i, instruction := range filter {
		raw[i] = bpf.RawInstruction{Op: instruction.Code, Jt: instruction.Jt, Jf: instruction.Jf, K: instruction.K}
	}
	instructions, ok := bpf.Disassemble(raw)
	if !ok {
		t.Fatal("the filter does not disassemble")
	}
	machine, err := bpf.NewVM(instructions)
	if err != nil {
		t.Fatal(err)
	}
	minusPID := -pid
	allow, deny := unix.SECCOMP_RET_ALLOW, unix.SECCOMP_RET_ERRNO|int(unix.EPERM)
	stream := unix.SOCK_STREAM | unix.SOCK_CLOEXEC | unix.SOCK_NONBLOCK
	for _, test := range []struct {
		arch             uint32
		nr               int
		arg0, arg1, arg2 int
		want             int
	}{
		{auditArch, unix.SYS_KILL, pid, 0, 0, allow},
		{auditArch, unix.SYS_KILL, 0, 0, 0, allow},
		{auditArch, unix.SYS_KILL, minusPID, 0, 0, allow},
		{auditArch, unix.SYS_KILL, 1, 0, 0, deny},
		{auditArch, unix.SYS_KILL, -1, 0, 0, deny},
		{auditArch, unix.SYS_TGKILL, pid, 0, 0, allow},
		{auditArch, unix.SYS_TGKILL, 1, 0, 0, deny},
		{auditArch, unix.SYS_RT_SIGQUEUEINFO, 1, 0, 0, deny},
		{auditArch, unix.SYS_TKILL, pid, 0, 0, deny},
		{auditArch, unix.SYS_PIDFD_SEND_SIGNAL, 3, 0, 0, deny},
		{auditArch, unix.SYS_FCNTL, 3, unix.F_SETOWN, pid, deny},
		{auditArch, unix.SYS_FCNTL, 3, unix.F_SETOWN, 1, deny},
		{auditArch, unix.SYS_FCNTL, 3, unix.F_SETOWN_EX, 0, deny},
		{auditArch, unix.SYS_FCNTL, 3, unix.F_SETFL, unix.O_NONBLOCK, allow},
		{auditArch, unix.SYS_FCNTL, 3, unix.F_SETSIG, 10, allow},
		{auditArch, unix.SYS_IOCTL, 3, fioSetOwn, 0, deny},
		{auditArch, unix.SYS_IOCTL, 3, unix.SIOCSPGRP, 0, deny},
		{auditArch, unix.SYS_IOCTL, 3, unix.TIOCGWINSZ, 0, allow},
		{auditArch, unix.SYS_GETPID, 0, 0, 0, allow},
		{auditArch, unix.SYS_SOCKET, unix.AF_INET, stream, unix.IPPROTO_TCP, allow},
		{auditArch, unix.SYS_SOCKET, unix.AF_INET6, unix.SOCK_STREAM, 0, allow},
		{auditArch, unix.SYS_SOCKET, unix.AF_INET6, stream, unix.IPPROTO_MPTCP, deny},
		{auditArch, unix.SYS_SOCKET, unix.AF_INET, unix.SOCK_DGRAM, 0, deny},
		{auditArch, unix.SYS_SOCKET, unix.AF_INET6, unix.SOCK_DGRAM | unix.SOCK_CLOEXEC, unix.IPPROTO_UDP, deny},
		{auditArch, unix.SYS_SOCKET, unix.AF_INET, unix.SOCK_RAW, unix.IPPROTO_ICMP, deny},
		{auditArch, unix.SYS_SOCKET, unix.AF_INET, unix.SOCK_SEQPACKET, unix.IPPROTO_SCTP, deny},
		{auditArch, unix.SYS_SOCKET, unix.AF_UNIX, unix.SOCK_DGRAM, 0, allow},
		{auditArch, unix.SYS_SOCKET, unix.AF_NETLINK, unix.SOCK_RAW, unix.NETLINK_ROUTE, allow},
		{auditArch, unix.SYS_SOCKET, unix.AF_NETLINK, unix.SOCK_RAW, unix.NETLINK_SOCK_DIAG, deny},
		{auditArch, unix.SYS_SOCKET, unix.AF_PACKET, unix.SOCK_RAW, 0, deny},
		{auditArch, unix.SYS_SOCKET, unix.AF_VSOCK, unix.SOCK_STREAM, 0, deny},
		{auditArch, unix.SYS_IO_URING_SETUP, 8, 0, 0, deny},
		{auditArch + 1, unix.SYS_GETPID, 0, 0, 0, deny},
	} {
		data := make([]byte, 64)
		binary.BigEndian.PutUint32(data[offsetNr:], uint32(test.nr))
		binary.BigEndian.PutUint32(data[offsetArch:], test.arch)
		binary.BigEndian.PutUint32(data[offsetArg0:], uint32(test.arg0))
		binary.BigEndian.PutUint32(data[offsetArg1:], uint32(test.arg1))
		binary.BigEndian.PutUint32(data[offsetArg2:], uint32(test.arg2))
		if got, err := machine.Run(data); err != nil || got != test.want {
			t.Errorf("call %d (%s) of %#x: %#x, want %#x %v", test.nr, strconv.Itoa(test.arg0), test.arch, got,
				test.want, err)
		}
	}
}
