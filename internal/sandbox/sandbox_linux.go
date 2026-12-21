package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// envProbe makes this program, started again in a network of its own, try to set that network up and end (see
// networkProbe).
const envProbe = "CAMUS_SANDBOX_PROBE"

// init sets the sandbox up when the server started this program again for a program in a sandbox (see Command), and
// gives way to that program; it returns only to a program started otherwise.
func init() {
	if _, ok := os.LookupEnv(envProbe); ok {
		runtime.LockOSThread()
		if err := setUpNetwork(ProxyPort, -1); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	encoded, ok := os.LookupEnv(EnvSpec)
	if !ok {
		return
	}
	err := enter(encoded)
	_, _ = fmt.Fprintln(os.Stderr, "the sandbox of the program:", err)
	os.Exit(126)
}

// probe asks the kernel once which version of Landlock it has.
var probe = sync.OnceValue(func() Support {
	support := Support{Seccomp: auditArch != 0}
	abi, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	switch {
	case errno == 0 && abi > 0:
		support.Landlock = int(abi)
	case errno == unix.ENOSYS: // or a filter of the container that does not know the calls
		support.Reason = ReasonKernel
	case errno == unix.EOPNOTSUPP:
		support.Reason = ReasonDisabled
	default:
		support.Reason = ReasonRefused
	}
	return support
})

// networkProbe tries once whether a program may have a network of its own: this program started again in one, which
// sets it up as the sandbox would (see init). A filter of system calls of the container (the profiles of Docker and
// of Kubernetes) may refuse the namespace of the users, a kernel may not let a user have one, or have one without the
// capabilities in it (AppArmor on Ubuntu).
var networkProbe = sync.OnceValue(func() bool {
	cmd := exec.Command("/proc/self/exe")
	cmd.Env = []string{envProbe + "=1"}
	cmd.SysProcAttr = &syscall.SysProcAttr{}
	ownNetwork(cmd.SysProcAttr)
	return cmd.Run() == nil
})

// Probe says what the system lets a sandbox hold. Whether a program may have a network of its own it tries once,
// where Landlock holds a program at all.
func Probe() Support {
	support := probe()
	if support.Landlock >= 1 {
		support.Network = networkProbe()
	}
	return support
}

// Command returns the command that starts spec.Program in its sandbox, with env as its environment: this very program
// again, which sets the sandbox up before it gives way (see init), in a session and a process group of its own, which
// is all it may signal besides itself where Landlock cannot hold the signals: a group of another session, such as the
// server's, it cannot join. With spec.Network it starts in a network of its own, whose proxy Cmd.Listener hands to
// the server.
func Command(spec Spec, env []string) (*Cmd, error) {
	if probe().Landlock < 1 {
		return nil, ErrUnsupported
	}
	encoded, err := json.Marshal(spec)
	if err != nil {
		return nil, err
	}
	cmd := &Cmd{Cmd: exec.Command("/proc/self/exe")}
	cmd.Env = append(slices.Clone(env), EnvSpec+"="+string(encoded))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if spec.Network {
		pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
		if err != nil {
			return nil, fmt.Errorf("the channel of the network: %w", err)
		}
		cmd.channel = os.NewFile(uintptr(pair[0]), "the channel of the network")
		cmd.child = os.NewFile(uintptr(pair[1]), "the channel of the network of the program")
		cmd.ExtraFiles = []*os.File{cmd.child} // its descriptor channelFD
		ownNetwork(cmd.SysProcAttr)
	}
	return cmd, nil
}

// ownNetwork makes a command start its program in a network of its own, in a namespace of the users of its own in
// which it is who it was, with the capability to set that network up, which setUpNetwork gives up before the program
// runs.
func ownNetwork(attr *syscall.SysProcAttr) {
	attr.Cloneflags = syscall.CLONE_NEWUSER | syscall.CLONE_NEWNET
	attr.UidMappings = []syscall.SysProcIDMap{{ContainerID: os.Getuid(), HostID: os.Getuid(), Size: 1}}
	attr.GidMappings = []syscall.SysProcIDMap{{ContainerID: os.Getgid(), HostID: os.Getgid(), Size: 1}}
	attr.AmbientCaps = []uintptr{unix.CAP_NET_ADMIN}
}

// Listener is the listener of the proxy in the network of the program (Spec.Network), which the sandbox hands over
// once the program started, before it gives way to the program; it waits at most timeout. The server serves the proxy
// at it, and closes it when the program ended, which ends the network.
func (c *Cmd) Listener(timeout time.Duration) (net.Listener, error) {
	if c.channel == nil {
		return nil, errors.New("the program has no network of its own, or was not started")
	}
	channel := c.channel
	c.channel = nil
	defer func() { _ = channel.Close() }()
	conn, err := net.FileConn(channel)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return nil, errors.New("the channel of the network is no Unix socket")
	}
	_ = unixConn.SetReadDeadline(time.Now().Add(timeout))
	oob := make([]byte, unix.CmsgSpace(4))
	_, oobn, _, _, err := unixConn.ReadMsgUnix(make([]byte, 1), oob)
	if err != nil {
		return nil, fmt.Errorf("the sandbox handed over no network: %w", err)
	}
	if oobn == 0 {
		return nil, errors.New("the sandbox handed over no network: its message held no file")
	}
	messages, err := unix.ParseSocketControlMessage(oob[:oobn])
	if err != nil {
		return nil, fmt.Errorf("the sandbox handed over no network: %w", err)
	}
	if len(messages) != 1 {
		return nil, fmt.Errorf("the sandbox handed over no network: %d control messages, not one", len(messages))
	}
	fds, err := unix.ParseUnixRights(&messages[0])
	if err == nil && len(fds) != 1 {
		err = fmt.Errorf("%d files, not one", len(fds))
	}
	if err != nil {
		for _, fd := range fds {
			_ = unix.Close(fd)
		}
		return nil, fmt.Errorf("the sandbox handed over no network: %w", err)
	}
	file := os.NewFile(uintptr(fds[0]), "the proxy")
	defer func() { _ = file.Close() }()
	return net.FileListener(file)
}

// channelFD is the descriptor of the channel through which a program in a network of its own hands the listener of
// the proxy to the server (Cmd.ExtraFiles).
const channelFD = 3

// setUpNetwork sets the network of its own up that this process was started in (see ownNetwork): its loopback, and on
// it the listener of the proxy at port, which it hands to the server through channel (-1: none, only to try).
func setUpNetwork(port, channel int) error {
	if err := loopbackUp(); err != nil {
		return fmt.Errorf("the loopback: %w", err)
	}
	listener, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(listener) }()
	if err := unix.Bind(listener, &unix.SockaddrInet4{Port: port, Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		return fmt.Errorf("the proxy at port %d: %w", port, err)
	}
	if err := unix.Listen(listener, unix.SOMAXCONN); err != nil {
		return fmt.Errorf("the proxy at port %d: %w", port, err)
	}
	if channel >= 0 {
		if err := unix.Sendmsg(channel, []byte{1}, unix.UnixRights(listener), nil, 0); err != nil {
			return fmt.Errorf("handing the proxy over: %w", err)
		}
		_ = unix.Close(channel)
	}
	return nil
}

// loopbackUp turns the loopback of the network on, which a new network has turned off.
func loopbackUp() error {
	socket, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(socket) }()
	request, err := unix.NewIfreq("lo")
	if err != nil {
		return err
	}
	if err := unix.IoctlIfreq(socket, unix.SIOCGIFFLAGS, request); err != nil {
		return err
	}
	request.SetUint16(request.Uint16() | unix.IFF_UP)
	return unix.IoctlIfreq(socket, unix.SIOCSIFFLAGS, request)
}

// dropCapabilities gives up the capabilities this thread has: the ambient ones, which the program would keep (those
// of a network of its own), the bounding set where it is root, which would give a program of root all of them again
// (as far as it may: CAP_SETPCAP), and the rest.
func dropCapabilities() error {
	if err := unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0); err != nil {
		return fmt.Errorf("the ambient capabilities: %w", err)
	}
	if os.Getuid() == 0 {
		for capability := range unix.CAP_LAST_CAP + 1 {
			err := unix.Prctl(unix.PR_CAPBSET_DROP, uintptr(capability), 0, 0, 0)
			if err != nil && !errors.Is(err, unix.EINVAL) && !errors.Is(err, unix.EPERM) {
				return fmt.Errorf("the bounding set: %w", err)
			}
		}
	}
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var data [2]unix.CapUserData
	if err := unix.Capset(&header, &data[0]); err != nil {
		return fmt.Errorf("the capabilities: %w", err)
	}
	return nil
}

// enter sets the sandbox of the Spec encoded up on this process and runs its program; it returns only on an error.
func enter(encoded string) error {
	// Landlock, the filter of system calls and no_new_privs hold the thread that sets them, which becomes the program
	runtime.LockOSThread()
	var spec Spec
	if err := json.Unmarshal([]byte(encoded), &spec); err != nil {
		return err
	}
	if spec.Network {
		// first, while it may set its network up
		if err := setUpNetwork(spec.Proxy, channelFD); err != nil {
			return fmt.Errorf("its network: %w", err)
		}
	}
	// the program needs no capability; it has some where the server runs as root, or in a network of its own
	if err := dropCapabilities(); err != nil {
		return err
	}
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool { return strings.HasPrefix(entry, EnvSpec+"=") })
	support := probe()
	if spec.Landlock > 0 && spec.Landlock < support.Landlock {
		support.Landlock = spec.Landlock
	}
	if support.Landlock < 1 {
		return ErrUnsupported
	}
	// no program it runs gains rights (setuid), as Landlock and the filter require
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("no new privileges: %w", err)
	}
	// no core dump that keeps what the program held in memory
	if err := unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{}); err != nil {
		return fmt.Errorf("no core dumps: %w", err)
	}
	if err := restrict(spec, support.Landlock); err != nil {
		return err
	}
	if signals, sockets := support.Landlock < 6, support.Landlock >= 4; support.Seccomp && (signals || sockets) {
		if err := guard(os.Getpid(), signals, sockets); err != nil {
			return err
		}
	}
	return syscall.Exec(spec.Program, []string{spec.Program}, env) //nolint:gosec // G204: the program of the server
}

// The rights of Landlock on files: those of its first version, and what a program may do where it reads, beneath a
// file rather than a directory, and where it writes (everything but running a program and making devices).
const (
	fsFirst = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_READ_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_DIR | unix.LANDLOCK_ACCESS_FS_REMOVE_DIR | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_CHAR | unix.LANDLOCK_ACCESS_FS_MAKE_DIR | unix.LANDLOCK_ACCESS_FS_MAKE_REG |
		unix.LANDLOCK_ACCESS_FS_MAKE_SOCK | unix.LANDLOCK_ACCESS_FS_MAKE_FIFO | unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_SYM
	fsRead   = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR
	fsOnFile = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
	fsDevice = unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_TRUNCATE
	fsNotWhereWritten = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_MAKE_CHAR |
		unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
)

// handledFS are the rights on files that version abi of Landlock holds: refer from 2, truncate from 3, the ioctl of
// devices from 5.
func handledFS(abi int) uint64 {
	access := uint64(fsFirst)
	if abi >= 2 {
		access |= unix.LANDLOCK_ACCESS_FS_REFER
	}
	if abi >= 3 {
		access |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	if abi >= 5 {
		access |= unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
	}
	return access
}

// The system a program reads and runs: the programs and libraries, the certificates, the settings of the network, of
// the users and of the time, the configuration of Python, what the runtimes read of the processor and the cgroup,
// and its own entries in /proc (/proc/self is the process that becomes the program). /etc/python3* is a pattern. Where
// /etc/resolv.conf is a link, the program also reads the directory it points into (see resolverDirectory).
var (
	systemRead = []string{
		"/usr", "/lib", "/lib64", "/lib32", "/libx32", "/bin", "/sbin",
		"/etc/ssl", "/etc/pki", "/etc/ca-certificates", "/etc/ca-certificates.conf",
		"/etc/resolv.conf", "/etc/hosts", "/etc/nsswitch.conf", "/etc/host.conf", "/etc/gai.conf",
		"/etc/services", "/etc/protocols", "/etc/passwd", "/etc/group", "/etc/localtime", "/etc/timezone",
		"/etc/mime.types", "/etc/os-release", "/etc/ld.so.cache", "/etc/ld.so.conf", "/etc/ld.so.conf.d",
		"/etc/alternatives", "/etc/python3*",
		"/sys/fs/cgroup", "/sys/devices/system/cpu", "/sys/kernel/mm/transparent_hugepage",
		"/proc/self", "/proc/cpuinfo", "/proc/meminfo",
		"/dev/random", "/dev/urandom", "/dev/zero",
	}
	systemDevices = []string{"/dev/null", "/dev/full"}
)

// resolvConf is the file the resolvers of names read their servers from; runtimeDir is where the managers of the
// network (systemd-resolved, resolvconf, NetworkManager) keep it when they make it a link.
const resolvConf, runtimeDir = "/etc/resolv.conf", "/run"

// resolverDirectory is the directory below run that link points into (with systemd-resolved /run/systemd/resolve),
// or "" where link is no link, points elsewhere or right into run. A program in the sandbox reads that directory
// whole: its manager replaces the file with a new one (a rename) when the servers of names change, a rule on a file
// holds that file and not its name, and Go's resolver, which reads the file again once it changed, would then ask a
// server on localhost and resolve no name until the program was started again.
func resolverDirectory(link, run string) string {
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return ""
	}
	target, err := filepath.EvalSymlinks(link)
	if err != nil {
		return ""
	}
	if run, err = filepath.EvalSymlinks(run); err != nil {
		return ""
	}
	dir := filepath.Dir(target)
	if rel, err := filepath.Rel(run, dir); err != nil || rel == "." || !filepath.IsLocal(rel) {
		return ""
	}
	return dir
}

// rulesetAttr is struct landlock_ruleset_attr as far as the sandbox uses it; a kernel of an older version takes it as
// long as what it does not know is zero.
type rulesetAttr struct {
	handledFS  uint64
	handledNet uint64
	scoped     uint64
}

// pathBeneathAttr is struct landlock_path_beneath_attr, which the kernel reads packed (12 bytes).
type pathBeneathAttr struct {
	allowed  uint64
	parentFD int32
}

// ruleNetPort is LANDLOCK_RULE_NET_PORT, a rule on a port, which x/sys/unix does not name.
const ruleNetPort = 2

// netPortAttr is struct landlock_net_port_attr.
type netPortAttr struct {
	allowed uint64
	port    uint64
}

// restrict holds this thread to spec with version abi of Landlock: files as the system and spec allow, no TCP port to
// listen at and none to connect to but the proxy's (from 4), and neither signals nor abstract Unix sockets out of the
// sandbox (from 6). ptrace and the memory of other processes it holds from its first version on.
func restrict(spec Spec, abi int) error {
	handled := handledFS(abi)
	attr := rulesetAttr{handledFS: handled}
	if abi >= 4 {
		attr.handledNet = unix.LANDLOCK_ACCESS_NET_BIND_TCP | unix.LANDLOCK_ACCESS_NET_CONNECT_TCP
	}
	if abi >= 6 {
		attr.scoped = unix.LANDLOCK_SCOPE_SIGNAL | unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET
	}
	ruleset, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET,
		uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr), 0)
	if errno != 0 {
		return fmt.Errorf("landlock_create_ruleset: %w", errno)
	}
	defer func() { _ = unix.Close(int(ruleset)) }()
	var resolver []string
	if dir := resolverDirectory(resolvConf, runtimeDir); dir != "" {
		resolver = []string{dir}
	}
	rules := []struct {
		paths  []string
		access uint64
		given  bool // named by the server: one that is not there is an error, not a path the system lacks
	}{
		{systemRead, fsRead, false},
		{resolver, fsRead, false},
		{systemDevices, fsDevice, false},
		{[]string{spec.Program}, fsRead, true},
		{spec.Read, fsRead, true},
		{spec.Write, handled &^ fsNotWhereWritten, true},
	}
	for _, rule := range rules {
		for _, pattern := range rule.paths {
			paths := []string{pattern}
			if strings.ContainsRune(pattern, '*') {
				paths, _ = filepath.Glob(pattern)
			}
			for _, path := range paths {
				if err := allowPath(int(ruleset), path, rule.access&handled); err != nil {
					if !rule.given && errors.Is(err, unix.ENOENT) {
						continue
					}
					return fmt.Errorf("%s: %w", path, err)
				}
			}
		}
	}
	if abi >= 4 && spec.Proxy > 0 {
		rule := netPortAttr{allowed: unix.LANDLOCK_ACCESS_NET_CONNECT_TCP, port: uint64(spec.Proxy)}
		_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, ruleset, ruleNetPort,
			uintptr(unsafe.Pointer(&rule)), 0, 0, 0)
		if errno != 0 {
			return fmt.Errorf("landlock_add_rule, the port of the proxy: %w", errno)
		}
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, ruleset, 0, 0); errno != 0 {
		return fmt.Errorf("landlock_restrict_self: %w", errno)
	}
	return nil
}

// allowPath grants access beneath path: on a file only the rights that apply to a file.
func allowPath(ruleset int, path string, access uint64) error {
	fd, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(fd) }()
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		access &= fsOnFile
	}
	if access == 0 {
		return nil
	}
	rule := pathBeneathAttr{allowed: access, parentFD: int32(fd)} //nolint:gosec // G115: a file descriptor
	_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(ruleset), unix.LANDLOCK_RULE_PATH_BENEATH,
		uintptr(unsafe.Pointer(&rule)), 0, 0, 0)
	if errno != 0 {
		return fmt.Errorf("landlock_add_rule: %w", errno)
	}
	return nil
}
