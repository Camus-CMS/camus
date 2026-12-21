package oidc

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/camus-cms/camus/internal/auth"
)

// The instruments of Camus report to the provider set first, so the tests set it once for all.
var metrics = sdkmetric.NewManualReader()

func TestMain(m *testing.M) {
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(metrics)))
	os.Exit(m.Run())
}

// logins is how many sign-ins through via camus.auth.logins counted with result so far.
func logins(t *testing.T, via, result string) int64 {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := metrics.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	want := attribute.NewSet(attribute.String("camus.auth.via", via), attribute.String("camus.auth.result", result))
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok && m.Name == "camus.auth.logins" {
				for _, point := range sum.DataPoints {
					if point.Attributes.Equals(&want) {
						return point.Value
					}
				}
			}
		}
	}
	return 0
}

// A service out of reach fails the sign-ins through it, and nothing else: each ends on the login page, counted as
// failed (camus.auth.logins, which CamusLoginsFailing watches); whoever signed in before stays signed in. A server
// that read the endpoints of the service before sends the browser there; one that has not sends it back at once.
func TestAServiceOutOfReachFailsOnlyTheSignInsThroughIt(t *testing.T) {
	env := newRig(t, sso)
	if _, _, err := env.svc.CreateUser(context.Background(), "anna", auth.NewUser{
		Email: "anna@example.org", Roles: []string{"editor"}, Provider: "sso",
	}); err != nil {
		t.Fatal(err)
	}
	flow, params := env.begin("sso", "")
	env.idp.set(map[string]any{"sub": "kc-17", "email": "anna@example.org", "email_verified": true})
	session := cookie(env.finish("sso", flow, url.Values{"code": {"the-code"}, "state": {params.Get("state")}}),
		"camus_session")
	if session == nil {
		t.Fatal("not signed in")
	}
	failed := logins(t, "sso", "failed")

	flow, params = env.begin("sso", "") // the browser reached the service, and comes back once it is gone
	env.idp.srv.Close()
	if reason := refused(t, env.finish("sso", flow, url.Values{
		"code": {"the-code"}, "state": {params.Get("state")},
	})); reason != auth.ReasonFailed {
		t.Errorf("the code exchanged with a service out of reach: %s", reason)
	}
	fresh := newRig(t, sso) // a server that has not read the endpoints
	fresh.idp.srv.Close()
	if reason := refused(t, fresh.get("/_camus/auth/sso/start")); reason != auth.ReasonFailed {
		t.Errorf("the start with a service out of reach: %s", reason)
	}
	if got := logins(t, "sso", "failed") - failed; got != 2 {
		t.Errorf("%d failed sign-ins counted, want 2", got)
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(session)
	if who := env.svc.Authenticate(r); who == nil || who.User != "anna" {
		t.Errorf("the session ended with the service: %+v", who)
	}
}
