package server

import (
	"fmt"
	"log/slog"
	"slices"
	"sync"

	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/transport"
)

// TransportPolicy is the policy of a program for the connections of its servers (see RegisterTransportPolicy): which
// may go without TLS, and the parameters of TLS of them all.
type TransportPolicy interface {
	transport.Policy
	// Check refuses the connections of a configuration (config.Connections) the policy does not allow, such as one
	// without TLS; the server does not start then.
	Check(connections []config.Connection) error
}

// TransportPolicyFactory opens the policy of a program for the connections for a configuration. It returns nil where
// the configuration sets none, and an error for a configuration of the policy that cannot be.
type TransportPolicyFactory func(cfg *config.Config, log *slog.Logger) (TransportPolicy, error)

var (
	transportPolicyMu sync.Mutex
	transportPolicy   TransportPolicyFactory
)

// RegisterTransportPolicy makes the policy of a program for the connections known, usually in the init function of
// its package: it is opened when the process starts (UseTransportPolicy), before the server makes any connection. A
// program has one; a second is a programming error.
func RegisterTransportPolicy(open TransportPolicyFactory) {
	transportPolicyMu.Lock()
	defer transportPolicyMu.Unlock()
	if transportPolicy != nil || open == nil {
		panic("server: RegisterTransportPolicy called twice or without a factory")
	}
	transportPolicy = open
}

// UseTransportPolicy opens the policy of the program for the connections, checks those of cfg against it and makes
// it the policy of the process (transport.Use), whose parameters every configuration of TLS made from then on has.
// Without a policy, or where cfg sets none, the process has none. An error refuses the configuration: the process
// must not start.
func UseTransportPolicy(cfg *config.Config, log *slog.Logger) error {
	return useTransportPolicy(cfg, log, false)
}

// UseTransportPolicyForCommand is UseTransportPolicy for a command of the terminal (camus gc, and those of a program),
// which listens on no port: only the connections it makes are checked.
func UseTransportPolicyForCommand(cfg *config.Config, log *slog.Logger) error {
	return useTransportPolicy(cfg, log, true)
}

func useTransportPolicy(cfg *config.Config, log *slog.Logger, command bool) error {
	transportPolicyMu.Lock()
	open := transportPolicy
	transportPolicyMu.Unlock()
	transport.Use(nil)
	if open == nil {
		return nil
	}
	policy, err := open(cfg, log)
	if err != nil {
		return fmt.Errorf("the policy of the connections: %w", err)
	}
	if policy == nil {
		return nil
	}
	connections := cfg.Connections()
	if command {
		connections = slices.DeleteFunc(connections, func(c config.Connection) bool { return c.Listen })
	}
	if err := policy.Check(connections); err != nil {
		return fmt.Errorf("the policy of the connections: %w", err)
	}
	transport.Use(policy)
	return nil
}
