package visitor

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// The instruments of the package report to the provider set first, so the tests set it once for all.
var metrics = sdkmetric.NewManualReader()

func TestMain(m *testing.M) {
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(metrics)))
	os.Exit(m.Run())
}

// measured is the value of an instrument for the attributes (name, value, …); false: it has none.
func measured(t *testing.T, name string, attributes ...string) (float64, bool) {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := metrics.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	var kv []attribute.KeyValue
	for i := 0; i+1 < len(attributes); i += 2 {
		kv = append(kv, attribute.String(attributes[i], attributes[i+1]))
	}
	want := attribute.NewSet(kv...)
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name != name {
				continue
			}
			switch data := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, point := range data.DataPoints {
					if point.Attributes.Equals(&want) {
						return float64(point.Value), true
					}
				}
			case metricdata.Gauge[int64]:
				for _, point := range data.DataPoints {
					if point.Attributes.Equals(&want) {
						return float64(point.Value), true
					}
				}
			case metricdata.Gauge[float64]:
				for _, point := range data.DataPoints {
					if point.Attributes.Equals(&want) {
						return point.Value, true
					}
				}
			}
		}
	}
	return 0, false
}

// counter is the value of a counter for the attributes, 0 before it counted any.
func counter(t *testing.T, name string, attributes ...string) float64 {
	t.Helper()
	value, _ := measured(t, name, attributes...)
	return value
}

// The forms count with what came of them, what the protection against programs turned away included, and so do the
// sign-ins.
func TestTheFormsAndTheSignInsCount(t *testing.T) {
	fx := newFixture(t)
	fx.sites["blog.example"].Registration, fx.sites["blog.example"].Languages = "open", []string{"en"}
	form := func(result string) float64 {
		return counter(t, "camus.visitor.forms",
			"camus.site", "blog", "camus.visitor.form", formRegister, "camus.visitor.result", result)
	}
	before := map[string]float64{}
	for _, result := range []string{formAccepted, formBot, formNoScript, formExpired, formInvalid} {
		before[result] = form(result)
	}
	fx.register("blog.example", fx.form("blog.example", "ada@example.org", ""))
	trapped := fx.form("blog.example", "bot1@example.org", "")
	trapped.Set("website", "https://spam.example")
	fx.register("blog.example", trapped)
	noScript := fx.form("blog.example", "bot2@example.org", "")
	noScript.Del("pow")
	fx.register("blog.example", noScript)
	noScript.Del("form")
	fx.register("blog.example", noScript)
	fx.register("blog.example", fx.form("blog.example", "no address", ""))
	for _, result := range []string{formAccepted, formBot, formNoScript, formExpired, formInvalid} {
		if got := form(result) - before[result]; got != 1 {
			t.Errorf("%s: %v forms, want 1", result, got)
		}
	}

	login := func(result string) float64 {
		return counter(t, "camus.visitor.logins", "camus.site", "demo", "camus.visitor.result", result)
	}
	failed, succeeded := login(loginFailed), login(loginSuccess)
	fx.signedIn("bob@example.org", "Bob")
	r := httptest.NewRequest("POST", "https://demo.example/-/account/", nil)
	if _, err := fx.service.Login(r, fx.sites["demo.example"], "bob@example.org", "wrong"); err == nil {
		t.Fatal("a wrong password signs in")
	}
	if _, err := fx.service.Login(r, fx.sites["demo.example"], "bob@example.org", "a good password"); err != nil {
		t.Fatal(err)
	}
	if login(loginFailed)-failed != 1 || login(loginSuccess)-succeeded != 1 {
		t.Errorf("sign-ins: %v failed, %v succeeded", login(loginFailed)-failed, login(loginSuccess)-succeeded)
	}
}

// The announcer tells the subscriptions by site and rhythm, and how many e-mails wait in the outbox and how long; the
// editorial UI learns that sending fails, and why.
func TestTheOutboxIsMeasured(t *testing.T) {
	fx := newFixture(t)
	ctx := t.Context()
	sender := &flaky{fail: map[string]int{"ada@example.org": 1}}
	fx.service.cfg.Mail = sender
	feed := &fakeFeed{}
	feed.set(true, "a")
	announcer := fx.announcer(feed)
	registration, err := meter.RegisterCallback(announcer.observe, subscriptionCount, queuedCount, queuedAge)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = registration.Unregister() }()
	fx.addSubscriber("ada@example.org", "", false)
	fx.addSubscriber("bob@example.org", "", true)
	fx.addSubscriber("cy@example.org", "", true)
	announcer.Check(ctx)
	for rhythm, want := range map[string]float64{rhythmSoon: 1, rhythmWeekly: 2} {
		got, ok := measured(t, "camus.subscriptions", "camus.site", "demo", "camus.subscription.rhythm", rhythm)
		if !ok || got != want {
			t.Errorf("%s: %v subscriptions (%v), want %v", rhythm, got, ok, want)
		}
	}
	if _, ok := measured(t, "camus.announcements.queued"); ok {
		t.Error("the outbox is measured before it was sent")
	}

	item := &Announcement{
		Site: "demo", List: "/programm", SiteTitle: "Site demo", Title: "Programm", Created: fx.service.cfg.Now(),
		Entries: []Entry{{ID: "b", Title: "Titel b", Link: "https://demo.example/programm/b"}},
		To:      []Subscriber{{Email: "ada@example.org"}},
	}
	if err := fx.store.Queue(ctx, item); err != nil {
		t.Fatal(err)
	}
	announcer.Deliver(ctx)
	fx.pass(2 * time.Minute)
	if got, _ := measured(t, "camus.announcements.queued"); got != 1 {
		t.Errorf("queued: %v, want 1", got)
	}
	if got, _ := measured(t, "camus.announcements.age"); got != 120 {
		t.Errorf("age: %v, want 120", got)
	}
	outbox, err := fx.service.Outbox(ctx, fx.sites["demo.example"])
	if err != nil {
		t.Fatal(err)
	}
	if outbox.Waiting != 1 || !outbox.Since.Equal(item.Created) || outbox.Failures != 1 ||
		!strings.HasSuffix(outbox.Error, "connection refused") || outbox.Retry.IsZero() {
		t.Errorf("the outbox of demo: %+v", outbox)
	}
	if other, err := fx.service.Outbox(ctx, fx.sites["blog.example"]); err != nil || *other != (Outbox{}) {
		t.Errorf("the outbox of blog: %+v %v", other, err)
	}

	fx.pass(time.Minute)
	announcer.Deliver(ctx)
	if sent := sender.Sent(); len(sent) != 1 || sent[0].Kind != mailAnnouncement {
		t.Errorf("sent: %+v", sent)
	}
	if got, _ := measured(t, "camus.announcements.queued"); got != 0 {
		t.Errorf("queued after sending: %v", got)
	}
	if got, _ := measured(t, "camus.announcements.age"); got != 0 {
		t.Errorf("age after sending: %v", got)
	}
	if outbox, err := fx.service.Outbox(ctx, fx.sites["demo.example"]); err != nil || *outbox != (Outbox{}) {
		t.Errorf("the outbox of demo after sending: %+v %v", outbox, err)
	}
}
