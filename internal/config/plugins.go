package config

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/camus-cms/camus/plugin"
)

// Plugin is a plugin of the editorial server (see package plugins): a program the server starts itself (Exec), or one
// that runs elsewhere, in a sidecar or a service of its own (URL). Both speak the same protocol (see package
// github.com/camus-cms/camus/plugin). Which sites use it, and with what settings, their definitions say (plugins).
// With Live the live servers run it as well, for its functions and its routes.
type Plugin struct {
	// Exec is the program, which the server starts as a child process in its own container and reaches over a Unix
	// socket; it is started again when it ends.
	Exec string `yaml:"exec"`
	// SHA256: the checksum the program must have (hex); empty: it is not checked.
	SHA256 string `yaml:"sha256"`
	// Env are variables of the environment the program gets, such as what a plugin documents as its settings. The
	// program sees nothing else of the environment of the server, besides PATH, HOME, the proxy, the certificates and
	// PassEnv. A secret comes through PassEnv, never as a value here: Load refuses a variable whose name says it is one
	// (API_KEY, ACCESS_TOKEN, DB_PASSWORD; see checkNoSecret).
	Env map[string]string `yaml:"env"`
	// PassEnv are further variables of the environment of the server the program sees, such as the token of an API
	// from a secret: names, or the start of names before a "*".
	PassEnv []string `yaml:"pass_env"`
	// Sandbox holds the program to what it needs (see "The sandbox" in docs/PLUGINS.md).
	Sandbox PluginSandbox `yaml:"sandbox"`

	// URL is where a plugin that runs elsewhere answers: http://localhost:9301 (a sidecar), unix:/run/plugins/x.sock (a
	// sidecar with a shared volume), https://jobs.plugins.svc (a service).
	URL string `yaml:"url"`
	// TokenFile names the file that holds the token the plugin asks for, or TokenEnv the variable of the environment of
	// the server (URL only; the server makes one up for a program it starts itself; see Secret).
	TokenFile string `yaml:"token_file"`
	TokenEnv  string `yaml:"token_env"`

	// Timeout: how long a request to the plugin may take (default 30s), a request of a visitor to one of its routes
	// and a check of pages before they go live included.
	Timeout string `yaml:"timeout"`

	// Live: the live servers run the plugin as well (each starts its program, or reaches it at URL), for the
	// functions the templates call and the routes at which it answers visitors. What it gives there is made for each
	// request, no part of a release: nobody approved it, and the audit server does not show it.
	Live bool `yaml:"live"`
	// FunctionTimeout: how long a page waits for a function of the plugin (default 2s): after that it is rendered
	// with the last answer the server has, or without.
	FunctionTimeout string `yaml:"function_timeout"`
	// RequestsPerMinute: how many requests to its routes a live server takes from one address of a visitor in a
	// minute (default 60); further ones are answered 429.
	RequestsPerMinute int `yaml:"requests_per_minute"`

	// Rights are the rights the server grants the plugin ahead, each with all it can cover (plugin.RightNames: release,
	// pages, checks, forms, comments, channel, actions, views, functions, routes, schedules, store, network): what it
	// asks for beyond them, an administrator grants in the editorial UI (see "Rights" in docs/PLUGINS.md), where those
	// granted here cannot be withdrawn.
	Rights []string `yaml:"rights"`
}

// The modes of the sandbox of a program (PluginSandbox.Mode).
const (
	// SandboxRequired: the server does not start where it cannot hold the program to its files and away from the
	// other processes.
	SandboxRequired = "required"
	// SandboxOff: the program runs without a sandbox, as the user of the server.
	SandboxOff = "off"
)

// PluginSandbox is the sandbox of a program the server starts (exec): on Linux with Landlock it reads the system and
// what Read names, writes only in a directory of its own (its HOME and TMPDIR) and what Write names, reaches no other
// process, opens no TCP port to listen at, and reaches the network through the proxy of the server alone: the hosts
// granted it (the right network) on the internet, and those Network names (see package sandbox and "The network" in
// docs/PLUGINS.md).
type PluginSandbox struct {
	// Mode: "" holds the program where the system can and starts it without where it cannot (other than Linux, a
	// kernel without Landlock), saying so in the log and under Plugins; SandboxRequired, SandboxOff.
	Mode string `yaml:"mode"`
	// Read are further files and directories the program reads, absolute paths: the token of a service account it
	// signs in with, say.
	Read []string `yaml:"read"`
	// Write are further directories the program writes in, absolute paths.
	Write []string `yaml:"write"`
	// Network are hosts the program reaches besides those granted it, as a manifest names them (plugin.ParseHost:
	// "ollama:11434", "169.254.169.254:80"), at any address, a private one included: a service on the computer of the
	// server or in its cluster, the metadata of the cloud with the credentials of a role.
	Network []string `yaml:"network"`
}

func (s PluginSandbox) validate() error {
	if s.Mode != "" && s.Mode != SandboxRequired && s.Mode != SandboxOff {
		return fmt.Errorf("sandbox.mode: %q is neither %s nor %s", s.Mode, SandboxRequired, SandboxOff)
	}
	if s.Mode == SandboxOff && len(s.Read)+len(s.Write)+len(s.Network) > 0 {
		return errors.New("sandbox: read, write and network hold only in a sandbox, not with mode off")
	}
	for _, host := range s.Network {
		if _, err := plugin.ParseHost(host); err != nil {
			return fmt.Errorf("sandbox.network: %w", err)
		}
	}
	for key, paths := range map[string][]string{"read": s.Read, "write": s.Write} {
		for _, path := range paths {
			if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
				return fmt.Errorf("sandbox.%s: %q is no absolute path in its shortest form (nor /)", key, path)
			}
		}
	}
	return nil
}

// pluginName is the name of a plugin in the configuration and in the definitions of the sites.
var pluginName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// IsPluginName says whether name can name a plugin.
func IsPluginName(name string) bool { return pluginName.MatchString(name) }

// validatePlugins checks the plugins (a live server has those with live: true, an audit server none, see defaults).
func (c *Config) validatePlugins() error {
	for name, p := range c.Plugins {
		if !IsPluginName(name) {
			return fmt.Errorf("plugins: %q is no name for a plugin (small letters, digits and -, "+
				"beginning with a letter)", name)
		}
		if err := p.validate(); err != nil {
			return fmt.Errorf("plugins.%s: %w", name, err)
		}
	}
	return nil
}

func (p Plugin) validate() error {
	switch {
	case p.Exec == "" && p.URL == "":
		return errors.New("exec (a program) or url (where it runs) is missing")
	case p.Exec != "" && p.URL != "":
		return errors.New("exec and url: a plugin runs in one place")
	}
	for key, value := range map[string]string{"timeout": p.Timeout, "function_timeout": p.FunctionTimeout} {
		if value == "" {
			continue
		}
		if d, err := time.ParseDuration(value); err != nil || d <= 0 {
			return fmt.Errorf("%s: invalid duration %q", key, value)
		}
	}
	if p.RequestsPerMinute < 0 {
		return fmt.Errorf("requests_per_minute: %d is less than 0", p.RequestsPerMinute)
	}
	for i, right := range p.Rights {
		if !slices.Contains(plugin.RightNames, right) || slices.Contains(p.Rights[:i], right) {
			return fmt.Errorf("rights: %q is no right of a plugin, or named twice (%s)", right,
				strings.Join(plugin.RightNames, ", "))
		}
	}
	if p.URL != "" {
		return p.validateURL()
	}
	return p.validateExec()
}

// validateURL checks a plugin that runs elsewhere.
func (p Plugin) validateURL() error {
	sandbox := p.Sandbox.Mode != "" || len(p.Sandbox.Read)+len(p.Sandbox.Write) > 0
	if p.SHA256 != "" || len(p.Env) > 0 || len(p.PassEnv) > 0 || sandbox {
		return errors.New("sha256, env, pass_env and sandbox are for a program the server starts (exec); " +
			"a plugin at an url has an environment and a container of its own")
	}
	if _, err := PluginAddress(p.URL); err != nil {
		return err
	}
	// whether the token can be read, the server checks when it starts the plugin
	return CheckSecret("token", p.TokenEnv, p.TokenFile, false)
}

// validateExec checks a program the server starts itself.
func (p Plugin) validateExec() error {
	if p.TokenEnv != "" || p.TokenFile != "" {
		return errors.New("token_file and token_env are for a plugin at an url; the server makes up the token of a " +
			"program it starts")
	}
	for key := range p.Env {
		if !envPattern.MatchString(key) || strings.HasSuffix(key, "*") {
			return fmt.Errorf("env: %q is no name of an environment variable", key)
		}
		if strings.HasPrefix(key, "CAMUS_PLUGIN_") {
			return fmt.Errorf("env: %s is set by the server", key)
		}
		if err := checkNoSecret("env", key, "pass_env names the variable of the server that holds it"); err != nil {
			return err
		}
	}
	for _, pattern := range p.PassEnv {
		if !envPattern.MatchString(pattern) {
			return fmt.Errorf("pass_env: %q is neither the name of an environment variable nor one ending in *",
				pattern)
		}
	}
	return p.Sandbox.validate()
}

// PluginAddress checks the url of a plugin (http, https or unix:/path) and returns it parsed.
func PluginAddress(address string) (*url.URL, error) {
	parsed, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("url: %w", err)
	}
	switch parsed.Scheme {
	case "http", "https":
		if parsed.Host == "" {
			return nil, fmt.Errorf("url: %q names no host", address)
		}
	case "unix":
		if !strings.HasPrefix(parsed.Opaque+parsed.Path, "/") {
			return nil, fmt.Errorf("url: %q names no absolute path of a socket (unix:/path/to.sock)", address)
		}
	default:
		return nil, fmt.Errorf("url: %q is neither http(s):// nor unix:/path", address)
	}
	return parsed, nil
}

// PluginTimeout is how long a request to the plugin may take.
func (p Plugin) PluginTimeout() time.Duration {
	if d, err := time.ParseDuration(p.Timeout); err == nil && d > 0 {
		return d
	}
	return 30 * time.Second
}

// PluginFunctionTimeout is how long a page waits for a function of the plugin.
func (p Plugin) PluginFunctionTimeout() time.Duration {
	if d, err := time.ParseDuration(p.FunctionTimeout); err == nil && d > 0 {
		return d
	}
	return 2 * time.Second
}

// PluginRequestsPerMinute is how many requests to the routes of the plugin a live server takes from one address in a
// minute.
func (p Plugin) PluginRequestsPerMinute() int {
	if p.RequestsPerMinute > 0 {
		return p.RequestsPerMinute
	}
	return 60
}

// PluginDelay is how long the events of a release that went live wait before they go to the plugins: the live servers
// look for a new release when requests come, at most every live.poll_interval, and a request after a rest of two
// intervals waits for the look (see server.ActiveSource); a plugin that purges the cache of a CDN must not do it before
// every live server serves the new one, or the CDN would fetch the old pages again. Three times the interval; the
// editorial server takes the interval of its own configuration, which should be that of the live servers. With
// live.notify they go out sooner, once every live server answered that it serves the release (see LiveNotify).
func (c *Config) PluginDelay() time.Duration {
	poll, err := time.ParseDuration(c.Live.PollInterval)
	if err != nil {
		poll = 2 * time.Second
	}
	return 3 * poll
}
