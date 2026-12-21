package config

import (
	"errors"
	"fmt"
	"net"
	"time"
)

// Workers lets the replicas of the editorial server that stand by (editorial.leader) work for the one that leads: they
// make the image variants of the releases it prepares (see package workers). Each reads the files of a release from the
// release store they share and keeps what it made there, as the leader would; the leader writes the release. A replica
// standing by takes work on a port of its own (Listen), which no ingress leads to; the leader hands it to every one of
// Servers that answers, beside making variants itself, both with the token from a file or the environment.
type Workers struct {
	// Listen (a replica standing by): the address of the port, ":8082"; empty: it takes no work. Only while it
	// stands by: the leader closes it.
	Listen string `yaml:"listen"`
	// Servers (the leader): where it finds the replicas that work for it, http://camus-editorial-workers:8082, or
	// https://… with TLS. A name that stands for several addresses, such as a headless Service of Kubernetes, stands
	// for every one of them; over TLS, the certificate of each must be for that name. The leader's own address may be
	// among them: its port is closed.
	Servers []string `yaml:"servers"`
	// TokenFile names the file that holds the token, the same for both, or TokenEnv the variable of the environment
	// (see Secret).
	TokenFile string `yaml:"token_file"`
	TokenEnv  string `yaml:"token_env"`
	// Timeout (the leader): how long one variant may take at a replica before the leader makes it itself (default 2m).
	Timeout string `yaml:"timeout"`
	// TLS: the work over TLS, mutual with a CA on both sides, as for live.notify (see NotifyTLS): the replica that
	// listens shows Cert and Key and asks the leader for a certificate of CA; the leader checks the replicas against CA
	// and shows Cert and Key.
	TLS NotifyTLS `yaml:"tls"`
}

// defaultWorkTimeout is how long one variant may take at a replica, unless the configuration says otherwise.
const defaultWorkTimeout = 2 * time.Minute

// On says whether the replicas work for each other (a port to take work, or replicas to hand it to).
func (w Workers) On() bool { return w.Listen != "" || len(w.Servers) > 0 }

// Token is the token of the work, from its file or the environment; an error when neither has it.
func (w Workers) Token() (string, error) {
	token, err := Secret("editorial.workers.token", w.TokenEnv, w.TokenFile)
	if err == nil && token == "" {
		err = errors.New("editorial.workers.token: neither token_file nor token_env is set")
	}
	return token, err
}

// WorkTimeout is how long one variant may take at a replica.
func (w Workers) WorkTimeout() time.Duration {
	if d, err := time.ParseDuration(w.Timeout); err == nil && d > 0 {
		return d
	}
	return defaultWorkTimeout
}

// validate checks the section of the editorial server that cfg configures, its ports beside those of cfg. Whether the
// token can be read, the server checks when it starts (see Token).
func (w Workers) validate(cfg *Config) error {
	if !w.On() {
		return nil
	}
	if w.Timeout != "" {
		if d, err := time.ParseDuration(w.Timeout); err != nil || d <= 0 {
			return fmt.Errorf("editorial.workers.timeout: %q is no duration", w.Timeout)
		}
	}
	if w.Listen != "" {
		if cfg.Editorial.Leader.Lease == "" {
			return errors.New("editorial.workers.listen: only a replica that stands by takes work, which needs " +
				"editorial.leader")
		}
		_, port, err := net.SplitHostPort(w.Listen)
		if err != nil {
			return fmt.Errorf("editorial.workers.listen: %w", err)
		}
		for key, address := range map[string]string{
			"listen": cfg.Listen, "live.notify.listen": cfg.Live.Notify.Listen,
			"tls.redirect_listen": cfg.TLS.RedirectListen,
		} {
			if _, own, err := net.SplitHostPort(address); err == nil && own == port && port != "0" {
				return fmt.Errorf("editorial.workers.listen: the port %s is that of %s; the work needs one of its "+
					"own, which no ingress leads to", port, key)
			}
		}
	}
	if (w.TLS.Cert == "") != (w.TLS.Key == "") {
		return errors.New("editorial.workers.tls: cert and key, both or neither")
	}
	if w.Listen != "" && w.TLS.CA != "" && w.TLS.Cert == "" {
		return errors.New("editorial.workers.tls.ca: a replica checks the certificate of the leader only over TLS, " +
			"with cert and key of its own")
	}
	for _, server := range w.Servers {
		address, err := NotifyAddress(server)
		if err != nil {
			return fmt.Errorf("editorial.workers.servers: %w", err)
		}
		if w.TLS.On() && address.Scheme != "https" {
			return fmt.Errorf("editorial.workers.servers: %q goes without TLS, though editorial.workers.tls is set: "+
				"https://…", server)
		}
	}
	return CheckSecret("editorial.workers.token", w.TokenEnv, w.TokenFile, true)
}
