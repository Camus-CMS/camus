package auth

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/telemetry"
)

// The results of a sign-in (camus.auth.logins).
const (
	loginSucceeded = "success"
	loginFailed    = "failed"    // a wrong password, an unknown name, an error of the provider
	loginThrottled = "throttled" // too many failures in a row (see Throttle)
	loginRefused   = "refused"   // a person the provider knows, without an account here or with a disabled one
)

var logins = telemetry.Must(otel.Meter("github.com/camus-cms/camus/internal/auth").Int64Counter("camus.auth.logins",
	metric.WithUnit("{login}"),
	metric.WithDescription("Sign-ins, by result (success, failed, throttled, refused) and way (password, a provider)."),
))

// countLogin counts a sign-in through via with its result.
func countLogin(ctx context.Context, via, result string) {
	logins.Add(ctx, 1, metric.WithAttributes(
		attribute.String("camus.auth.via", via), attribute.String("camus.auth.result", result),
	))
}
