package server

import (
	"fmt"
	"sync"

	"github.com/camus-cms/camus/internal/admin"
	"github.com/camus-cms/camus/internal/config"
)

// ApprovalRulesFactory opens the rules of a program for the approvals (see RegisterApprovalRules) for a configuration:
// which approvals a request needs where it needs more than one. It returns nil where the configuration sets none.
type ApprovalRulesFactory func(cfg *config.Config) (admin.ApprovalRules, error)

var (
	approvalRulesMu sync.Mutex
	approvalRules   ApprovalRulesFactory
)

// RegisterApprovalRules makes the rules of a program for the approvals known, usually in the init function of its
// package: the editorial server asks them which approvals a request needs (see admin.ApprovalRules). A program has
// one; a second is a programming error.
func RegisterApprovalRules(open ApprovalRulesFactory) {
	approvalRulesMu.Lock()
	defer approvalRulesMu.Unlock()
	if approvalRules != nil || open == nil {
		panic("server: RegisterApprovalRules called twice or without a factory")
	}
	approvalRules = open
}

// openApprovalRules opens the rules of the program for the approvals; nil where it has none, or the configuration sets
// none.
func openApprovalRules(cfg *config.Config) (admin.ApprovalRules, error) {
	approvalRulesMu.Lock()
	open := approvalRules
	approvalRulesMu.Unlock()
	if open == nil {
		return nil, nil
	}
	rules, err := open(cfg)
	if err != nil {
		return nil, fmt.Errorf("the rules of the approvals: %w", err)
	}
	return rules, nil
}
