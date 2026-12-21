package server_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/authz"
	"github.com/camus-cms/camus/internal/config"
	"github.com/camus-cms/camus/internal/server"
)

// The policy of the sign-in in these tests, as a program of its own would bring it (see server.RegisterSignInPolicy):
// the section test_sign_in_policy names the roles whose accounts need a second factor, and refuse is a configuration
// the policy does not allow.
type rolePolicy struct {
	Roles  []string `yaml:"roles"`
	Refuse bool     `yaml:"refuse"`
}

func init() {
	config.RegisterSection("test_sign_in_policy")
	server.RegisterSignInPolicy(func(cfg *config.Config) (auth.SignInPolicy, error) {
		var policy rolePolicy
		if err := cfg.Section("test_sign_in_policy", &policy); err != nil || policy.Roles == nil && !policy.Refuse {
			return nil, err
		}
		if policy.Refuse {
			return nil, errors.New("not with this configuration")
		}
		return &policy, nil
	})
}

func (p *rolePolicy) Needs(account auth.SignInAccount) authz.Strength {
	if slices.ContainsFunc(account.Roles, func(role string) bool { return slices.Contains(p.Roles, role) }) {
		return authz.TwoFactors
	}
	return authz.OneFactor
}

func (p *rolePolicy) TokenRole(auth.SignInAccount, string) bool { return true }

func TestThePolicyOfTheProgramSaysWhoNeedsASecondFactor(t *testing.T) {
	t.Setenv("CAMUS_ADMIN_USER", "rosa")
	t.Setenv("CAMUS_ADMIN_PASSWORD", "a long password")
	env := localEnv(t, localOpts)
	env.configure("test_sign_in_policy: {roles: [admin]}\n")
	editorial := env.handler("editorial")

	// The administrator has no app yet: the password alone opens no session, the sign-in sets one up first.
	w := do(editorial, "POST", "/_camus/auth/login", `{"username":"rosa","password":"a long password"}`)
	if body := jsonBody(t, w); w.Code != 200 || body["second_factor"] != "setup" || cookieOf(w) != nil {
		t.Errorf("sign-in of an administrator: %d %v", w.Code, body)
	}

	// A configuration the policy does not allow: the server does not start, in no mode.
	env = localEnv(t, localOpts)
	env.configure("test_sign_in_policy: {refuse: true}\n")
	for _, mode := range []string{"editorial", "live"} {
		cfg, err := config.Load(env.cfgPath, mode)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := startServer(t, cfg); err == nil ||
			!strings.Contains(err.Error(), "the policy of the sign-in: not with this configuration") {
			t.Errorf("%s with a configuration the policy refuses: %v", mode, err)
		}
	}
}
