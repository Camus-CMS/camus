package mail

import (
	"context"
	"io"
	"log/slog"
	"os"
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

// counted is how many messages of kind camus.mail.messages counted with result so far.
func counted(t *testing.T, kind, result string) int64 {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := metrics.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	want := attribute.NewSet(attribute.String("camus.mail.kind", kind), attribute.String("camus.mail.result", result))
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok && m.Name == "camus.mail.messages" {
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

// Every message counts by its kind, with what became of it.
func TestMessagesCountByKindAndResult(t *testing.T) {
	send := func(answer, kind string) {
		port, _ := fakeServer(t, answer)
		sender, err := NewSMTP(Config{From: "noreply@example.org", Host: "127.0.0.1", Port: port, TLS: "none"})
		if err != nil {
			t.Fatal(err)
		}
		_ = sender.Send(context.Background(), Message{To: "ada@example.org", Subject: "Hello", Text: "Hello", Kind: kind})
	}
	before := map[string]int64{}
	for _, result := range []string{resultSent, resultRefused, resultFailed, resultLogged} {
		before[result] = counted(t, "invitation", result)
	}
	send("", "invitation")
	send("550 5.1.1 no such mailbox", "invitation")
	send("450 4.2.0 mailbox busy, try later", "invitation")
	logged := Log{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	_ = logged.Send(context.Background(), Message{To: "ada@example.org", Subject: "Hello", Text: "Hello", Kind: "invitation"})
	for _, result := range []string{resultSent, resultRefused, resultFailed, resultLogged} {
		if got := counted(t, "invitation", result) - before[result]; got != 1 {
			t.Errorf("%s: %d messages, want 1", result, got)
		}
	}
	other := counted(t, "other", resultLogged)
	_ = logged.Send(context.Background(), Message{To: "ada@example.org", Subject: "Hello", Text: "Hello"})
	if got := counted(t, "other", resultLogged) - other; got != 1 {
		t.Errorf("a message without a kind: %d, want 1 of kind other", got)
	}
}

// gauge is the last value of a gauge of the package.
func gauge(t *testing.T, name string) (float64, bool) {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := metrics.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name != name {
				continue
			}
			switch g := m.Data.(type) {
			case metricdata.Gauge[int64]:
				return float64(g.DataPoints[0].Value), true
			case metricdata.Gauge[float64]:
				return g.DataPoints[0].Value, true
			}
		}
	}
	return 0, false
}

// While the queue runs it tells how many e-mails wait and how long the oldest has; while the mail server fails they
// stay.
func TestTheQueueTellsWhatWaits(t *testing.T) {
	down := &flaky{fail: 1000}
	queue := &Queue{Sender: down, PerMinute: 60000, retry: time.Hour, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { queue.Run(ctx); close(done) }()
	defer func() { stop(); <-done }()
	queue.Add(ctx, Message{To: "ada@example.org", Subject: "One"}, Message{To: "bob@example.org", Subject: "Two"})
	deadline := time.Now().Add(5 * time.Second)
	for _, tries := down.got(); tries == 0 && time.Now().Before(deadline); _, tries = down.got() {
		time.Sleep(time.Millisecond)
	}
	if n, ok := gauge(t, "camus.mail.queued"); !ok || n != 2 {
		t.Errorf("queued: %v (%v), want 2", n, ok)
	}
	if age, ok := gauge(t, "camus.mail.age"); !ok || age <= 0 || age > 5 {
		t.Errorf("age: %v (%v)", age, ok)
	}
}
