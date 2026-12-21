package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// LiveNotify is how the editorial server tells the live servers that another release went live, so that they serve
// it at once rather than at their next look at the release store (live.poll_interval): the live servers hear on a
// port of their own (Listen), which no ingress leads to, and the editorial server tells every one of Servers, both
// with the token from a file or the environment (TokenFile, TokenEnv), which a server reads when it starts: a command
// that loads the configuration, camus user say, does without it. A live server then reads which release is live from
// the store itself, as it does when it looks; a notice it missed it finds at its next look. Once every live server
// answered that it serves the release, the events of the plugins go out (see config.PluginDelay).
type LiveNotify struct {
	// Listen (live servers): the address of the port, ":8081"; empty: they hear of nothing and only look.
	Listen string `yaml:"listen"`
	// Servers (editorial server): the live servers to tell, http://camus-live-notify:8081, or https://… with TLS. A
	// name that stands for several addresses, such as a headless Service of Kubernetes, stands for every one of them;
	// over TLS, the certificate of each must be for that name.
	Servers []string `yaml:"servers"`
	// TokenFile names the file that holds the token, the same for both, or TokenEnv the variable of the environment
	// (see Secret).
	TokenFile string `yaml:"token_file"`
	TokenEnv  string `yaml:"token_env"`
	// Timeout (editorial server): how long it tries to reach a live server (default 15s).
	Timeout string `yaml:"timeout"`
	// TLS: the notices over TLS, mutual with a CA on both sides (see NotifyTLS).
	TLS NotifyTLS `yaml:"tls"`
}

// defaultNotifyTimeout is how long the editorial server tries to reach a live server, unless the configuration says
// otherwise.
const defaultNotifyTimeout = 15 * time.Second

// Token is the token of the notices, from its file or the environment; an error when neither has it.
func (n LiveNotify) Token() (string, error) {
	token, err := Secret("live.notify.token", n.TokenEnv, n.TokenFile)
	if err == nil && token == "" {
		err = errors.New("live.notify.token: neither token_file nor token_env is set")
	}
	return token, err
}

// NotifyTimeout is how long the editorial server tries to reach a live server.
func (n LiveNotify) NotifyTimeout() time.Duration {
	if d, err := time.ParseDuration(n.Timeout); err == nil && d > 0 {
		return d
	}
	return defaultNotifyTimeout
}

// validate checks the notices; listen is the address of the server. Whether the token can be read, the server checks
// when it starts (see Token).
func (n LiveNotify) validate(listen string) error {
	if n.Listen == "" && len(n.Servers) == 0 {
		return nil
	}
	if n.Timeout != "" {
		if d, err := time.ParseDuration(n.Timeout); err != nil || d <= 0 {
			return fmt.Errorf("live.notify.timeout: %q is no duration", n.Timeout)
		}
	}
	if err := n.validateListen(listen); err != nil {
		return err
	}
	if err := n.TLS.validate(n.Listen != ""); err != nil {
		return err
	}
	for _, server := range n.Servers {
		address, err := NotifyAddress(server)
		if err != nil {
			return fmt.Errorf("live.notify.servers: %w", err)
		}
		if n.TLS.On() && address.Scheme != "https" {
			return fmt.Errorf("live.notify.servers: %q goes without TLS, though live.notify.tls is set: https://…",
				server)
		}
	}
	return CheckSecret("live.notify.token", n.TokenEnv, n.TokenFile, true)
}

func (n LiveNotify) validateListen(listen string) error {
	if n.Listen == "" {
		return nil
	}
	_, port, err := net.SplitHostPort(n.Listen)
	if err != nil {
		return fmt.Errorf("live.notify.listen: %w", err)
	}
	if _, own, err := net.SplitHostPort(listen); err == nil && own == port && port != "0" {
		return fmt.Errorf("live.notify.listen: the port %s is that of the pages (listen); the notices need one of "+
			"their own, which no ingress leads to", port)
	}
	return nil
}

// NotifyAddress is an address of live.notify.servers or editorial.workers.servers: http or https, a host, and nothing
// after it.
func NotifyAddress(server string) (*url.URL, error) {
	parsed, err := url.Parse(server)
	if err != nil {
		return nil, err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" || parsed.Host == "" || parsed.Hostname() == "" {
		return nil, fmt.Errorf("%q is no address of http or https with a host", server)
	}
	if strings.Trim(parsed.Path, "/") != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return nil, fmt.Errorf("%q: the address ends with its port", server)
	}
	return parsed, nil
}
