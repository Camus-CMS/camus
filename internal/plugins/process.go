package plugins

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/camus-cms/camus/internal/sandbox"
	"github.com/camus-cms/camus/plugin"
)

// process is a plugin the editorial server runs itself (exec): it starts the program, gives it its socket and token,
// and starts it again when it ends, waiting longer each time it ends soon after starting (at most a minute).
type process struct {
	name     string
	path     string
	checksum []byte // nil: not checked
	env      []string
	dir      string        // its own directory, where its socket is, and in a sandbox its HOME, TMPDIR and work
	sandbox  *sandbox.Spec // nil: it runs without
	socket   string
	token    string
	// api is the socket of the API of Camus for the program (see api.go), "" where the server gives it none.
	api string
	// proxy is the proxy through which the program reaches the network in its sandbox (see proxy.go); nil without.
	proxy *proxy
	log   *slog.Logger
	pid   atomic.Int64 // the process while it runs (0: none)
}

// passedEnv are the variables of the server's environment a plugin sees: what a program needs to reach a service (a
// proxy, the certificates), and nothing else, so that the secrets of the server stay its own.
var passedEnv = []string{
	"PATH", "HOME", "TMPDIR", "TZ", "SSL_CERT_FILE", "SSL_CERT_DIR",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
}

// environment is what the program sees: the variables passed on from the server's environment (passedEnv and the
// patterns of pass_env), then those of env, then the ones of the protocol.
func environment(passEnv []string, env map[string]string) []string {
	passes := func(key string) bool {
		if slices.Contains(passedEnv, key) {
			return true
		}
		for _, pattern := range passEnv {
			prefix, wild := strings.CutSuffix(pattern, "*")
			if wild && strings.HasPrefix(key, prefix) || pattern == key {
				return true
			}
		}
		return false
	}
	var out []string
	for _, entry := range os.Environ() {
		if key, _, _ := strings.Cut(entry, "="); passes(key) && env[key] == "" {
			out = append(out, entry)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(env)) {
		out = append(out, key+"="+env[key])
	}
	return out
}

// parseChecksum reads a SHA-256 checksum in hex ("": none).
func parseChecksum(s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	sum, err := hex.DecodeString(s)
	if err != nil || len(sum) != sha256.Size {
		return nil, errors.New("sha256: not a SHA-256 checksum in hex")
	}
	return sum, nil
}

// verify checks that the program has its checksum.
func (p *process) verify() error {
	if p.checksum == nil {
		return nil
	}
	program, err := os.Open(p.path)
	if err != nil {
		return err
	}
	defer func() { _ = program.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, program); err != nil {
		return err
	}
	if !bytes.Equal(hash.Sum(nil), p.checksum) {
		return fmt.Errorf("the program %s does not have the checksum of the configuration (sha256)", p.path)
	}
	return nil
}

// killAfter is how long a program has between SIGTERM and SIGKILL to end by itself (plugin.ShutdownGrace keeps within
// it).
const killAfter = 5 * time.Second

// run keeps the program running until ctx ends, then ends it: SIGTERM, and after killAfter SIGKILL.
func (p *process) run(ctx context.Context) {
	wait := time.Second
	for ctx.Err() == nil {
		began := time.Now()
		if err := p.once(ctx); err != nil && ctx.Err() == nil {
			p.log.Error("the plugin ended", "plugin", p.name, "err", err)
		}
		if ctx.Err() != nil {
			return
		}
		if time.Since(began) > time.Minute {
			wait = time.Second
		} else {
			wait = min(2*wait, time.Minute)
		}
		p.log.Info("the plugin is started again", "plugin", p.name, "in", wait)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// once runs the program until it ends or ctx ends.
func (p *process) once(ctx context.Context) error {
	if err := p.verify(); err != nil {
		return err
	}
	_ = os.Remove(p.socket) // what a plugin that was killed left
	env := append(slices.Clone(p.env),
		plugin.EnvListen+"=unix:"+p.socket,
		plugin.EnvToken+"="+p.token,
		// the server stays its parent in a sandbox too: the sandbox gives way to the program in the same process
		"CAMUS_PLUGIN_PARENT="+strconv.Itoa(os.Getpid()),
	)
	if p.api != "" {
		env = append(env, plugin.EnvAPI+"=unix:"+p.api)
	}
	cmd := exec.Command(p.path) //nolint:gosec // G204: the program the configuration names, checked by its sha256
	cmd.Env = env
	var boxed *sandbox.Cmd
	if p.sandbox != nil {
		spec := *p.sandbox
		stop, err := p.proxyFor(&spec)
		if err != nil {
			return err
		}
		defer stop()
		if boxed, err = sandbox.Command(spec, withProxy(env, p.proxy.url(spec.Proxy))); err != nil {
			return err
		}
		cmd = boxed.Cmd
		cmd.Dir = p.dir
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if boxed != nil {
		err = boxed.Start()
	} else {
		err = cmd.Start()
	}
	if err != nil {
		return fmt.Errorf("start %s: %w", p.path, err)
	}
	if boxed != nil && p.sandbox.Network {
		// the sandbox hands the proxy of its network over before it gives way to the program; where it does not, it
		// ends, and why goes to the log with what it writes
		if listener, err := boxed.Listener(handOverTimeout); err != nil {
			p.log.Error("the network of the plugin", "plugin", p.name, "err", err)
		} else {
			defer p.proxy.serve(listener)()
		}
	}
	p.log.Info("plugin started", "plugin", p.name, "path", p.path, "pid", cmd.Process.Pid, "sandbox", p.sandbox != nil)
	p.pid.Store(int64(cmd.Process.Pid))
	defer p.pid.Store(0)
	logged := make(chan struct{}, 2)
	go p.logLines(stdout, logged) //nolint:gosec // G118: it ends with the pipe of the program
	go p.logLines(stderr, logged) //nolint:gosec // G118: it ends with the pipe of the program
	done := make(chan error, 1)
	go func() {
		<-logged // Wait closes the pipes: they are read to the end first
		<-logged
		done <- cmd.Wait()
	}()
	select {
	case err := <-done:
		if err == nil {
			return errors.New("it ended by itself")
		}
		return err
	case <-ctx.Done():
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	var ended error
	select {
	case ended = <-done:
	case <-time.After(killAfter):
		_ = cmd.Process.Kill()
		ended = <-done
	}
	p.log.Info("plugin stopped", "plugin", p.name, "exit", fmt.Sprint(ended))
	return nil
}

// handOverTimeout is how long the server waits for the sandbox to hand over the proxy of the network of the program.
const handOverTimeout = 10 * time.Second

// proxyFor sets the port of the proxy of the program in spec, and serves the proxy where the program has no network
// of its own, at a port of the loopback of the server; in a network of its own the proxy listens at
// sandbox.ProxyPort, at the listener the sandbox hands over once the program started. stop ends what it serves.
func (p *process) proxyFor(spec *sandbox.Spec) (stop func(), err error) {
	if spec.Network {
		spec.Proxy = sandbox.ProxyPort
		return func() {}, nil
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("the proxy of the plugin: %w", err)
	}
	spec.Proxy = listener.Addr().(*net.TCPAddr).Port
	return p.proxy.serve(listener), nil
}

// logLines takes what the program writes into the log of the server: a line of JSON as slog writes it with its level,
// message and attributes, any other line as it is.
func (p *process) logLines(r io.Reader, done chan<- struct{}) {
	defer func() { done <- struct{}{} }()
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		var record map[string]any
		if json.Unmarshal(line, &record) != nil || record["msg"] == nil {
			p.log.Info(string(line), "plugin", p.name)
			continue
		}
		level := slog.LevelInfo
		if name, ok := record["level"].(string); ok {
			_ = level.UnmarshalText([]byte(name))
		}
		msg, _ := record["msg"].(string)
		args := []any{"plugin", p.name}
		for _, key := range slices.Sorted(maps.Keys(record)) {
			switch key {
			case "msg", "level", "time", "plugin":
				continue
			}
			args = append(args, key, record[key])
		}
		p.log.Log(context.Background(), level, msg, args...)
	}
}
