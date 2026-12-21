package server

import (
	"fmt"
	"sync"

	"github.com/camus-cms/camus/internal/auth"
	"github.com/camus-cms/camus/internal/config"
)

// SignInPolicyFactory opens the policy of a program for the sessions (see RegisterSignInPolicy) for a configuration,
// such as that every one needs a second factor. It returns nil where the configuration sets none, and an error for a
// configuration the policy does not allow, which the server does not start with.
type SignInPolicyFactory func(cfg *config.Config) (auth.SignInPolicy, error)

var (
	signInPolicyMu sync.Mutex
	signInPolicy   SignInPolicyFactory
)

// RegisterSignInPolicy makes the policy of a program for the sessions known, usually in the init function of its
// package: the server opens it at every start, in every mode, and the user management asks it which accounts need a
// second factor (see auth.SignInPolicy). A program has one; a second is a programming error.
func RegisterSignInPolicy(open SignInPolicyFactory) {
	signInPolicyMu.Lock()
	defer signInPolicyMu.Unlock()
	if signInPolicy != nil || open == nil {
		panic("server: RegisterSignInPolicy called twice or without a factory")
	}
	signInPolicy = open
}

// openSignInPolicy opens the policy of the program for the sessions; nil where it has none, or the configuration sets
// none.
func openSignInPolicy(cfg *config.Config) (auth.SignInPolicy, error) {
	signInPolicyMu.Lock()
	open := signInPolicy
	signInPolicyMu.Unlock()
	if open == nil {
		return nil, nil
	}
	policy, err := open(cfg)
	if err != nil {
		return nil, fmt.Errorf("the policy of the sign-in: %w", err)
	}
	return policy, nil
}
