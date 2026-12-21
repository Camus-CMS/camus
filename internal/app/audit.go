package app

import (
	"context"
	"fmt"
	"os"
	"os/user"

	"github.com/camus-cms/camus/internal/audit"
)

// audited runs a command of the terminal that writes as an action of its own for the audit (see package audit): it
// records its start (audit.ActionCommandStart, with details and target), runs it with a context that names the user of
// the operating system as the actor and the command as the request, and records its end with how it went
// (ActionCommandEnd). A command whose start cannot be recorded does not run.
func audited(
	ctx context.Context, rec audit.Recorder, details map[string]any, target map[string]string,
	run func(ctx context.Context) int,
) int {
	ctx = audit.WithRequest(audit.WithActor(ctx, audit.Actor{User: systemUser(), Via: audit.ViaCommand}), audit.NewID())
	if len(target) == 0 {
		target = nil
	}
	start := audit.Event{Action: audit.ActionCommandStart, Target: target, Details: details}
	if err := audit.Record(ctx, rec, start); err != nil {
		fmt.Fprintln(os.Stderr, "Error: the command cannot be recorded (audit), so it does not run:", err)
		return 1
	}
	code := run(ctx)
	result := audit.ResultOK
	if code != 0 {
		result = audit.ResultFailed
	}
	end := audit.Event{Action: audit.ActionCommandEnd, Result: result, Details: map[string]any{"exit_code": code}}
	if err := audit.Record(ctx, rec, end); err != nil {
		fmt.Fprintln(os.Stderr, "Error: the end of the command cannot be recorded (audit):", err)
		if code == 0 {
			code = 1
		}
	}
	return code
}

// systemUser names the user of the operating system who runs the command.
func systemUser() string {
	if current, err := user.Current(); err == nil && current.Username != "" {
		return current.Username
	}
	if name := os.Getenv("USER"); name != "" {
		return name
	}
	return "unknown"
}
