package server_test

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/audit"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/server"
	"github.com/camus-cms/camus/internal/transport"
)

// The policy of the connections in these tests, as a program of its own would bring it (see
// server.RegisterTransportPolicy): with the section test_transport_policy, every connection goes over TLS but those
// it allows, and every configuration of TLS has TLS 1.3.
type plainPolicy struct {
	Allow []string `yaml:"allow"`
}

func init() {
	config.RegisterSection("test_transport_policy")
	server.RegisterTransportPolicy(func(cfg *config.Config, _ *slog.Logger) (server.TransportPolicy, error) {
		var policy plainPolicy
		if err := cfg.Section("test_transport_policy", &policy); err != nil || policy.Allow == nil {
			return nil, err
		}
		return &policy, nil
	})
}

func (p *plainPolicy) Check(connections []config.Connection) error {
	for _, c := range connections {
		if !c.TLS && !c.Redirect && !strings.Contains(strings.Join(p.Allow, " "), c.Key) {
			return errors.New(c.Key + " goes without TLS")
		}
	}
	return nil
}
func (p *plainPolicy) Server(config *tls.Config) { config.MinVersion = tls.VersionTLS13 }
func (p *plainPolicy) Client(config *tls.Config) { config.MinVersion = tls.VersionTLS13 }
func (p *plainPolicy) Details() map[string]any   { return map[string]any{"allow": p.Allow} }

// The policy of the program checks the connections before the server starts, sets the parameters of TLS of the
// process, and the start in the audit log names it.
func TestThePolicyOfTheConnections(t *testing.T) {
	defer transport.Use(nil)
	env := newEnv(t)
	cfg, err := config.Load(env.cfgPath, "editorial")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.UseTransportPolicy(cfg, slog.New(slog.DiscardHandler)); err != nil ||
		transport.Details() != nil {
		t.Fatalf("without the section, no policy: %v", err)
	}

	env.configure("test_transport_policy: {allow: [mail.smtp]}\n")
	if cfg, err = config.Load(env.cfgPath, "editorial"); err != nil {
		t.Fatal(err)
	}
	if err := server.UseTransportPolicy(cfg, slog.New(slog.DiscardHandler)); err == nil ||
		!strings.Contains(err.Error(), "the policy of the connections: listen goes without TLS") {
		t.Fatalf("a port of plain HTTP: %v", err)
	}

	env = newEnv(t)
	env.configure("test_transport_policy: {allow: [listen]}\n")
	if cfg, err = config.Load(env.cfgPath, "editorial"); err != nil {
		t.Fatal(err)
	}
	if err := server.UseTransportPolicy(cfg, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if transport.Client(nil).MinVersion != tls.VersionTLS13 {
		t.Error("the parameters of the policy")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := &lockedBuffer{}
	editorial, err := server.New(ctx, cfg, slog.New(slog.NewJSONHandler(log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	stop(cancel, editorial)
	editorial.Stop()
	start := log.events(t)[0]
	if allow, _ := start.Details["transport"].(map[string]any)["allow"].([]any); start.Action != audit.ActionServerStart ||
		len(allow) != 1 || allow[0] != "listen" {
		t.Errorf("the start: %+v", start)
	}
}
