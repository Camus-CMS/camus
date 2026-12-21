package plugins

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/telemetry"
)

// What the plugins tell (see package telemetry): the events handed to each and what became of them, the actions
// started, the checks of pages before they go live, and, while the server runs, how many events wait, how many failed
// and whether each plugin answers.
var (
	meter = otel.Meter("github.com/camus-cms/camus/internal/plugins")

	events = telemetry.Must(meter.Int64Counter("camus.plugin.events",
		metric.WithUnit("{event}"),
		metric.WithDescription("Events sent to a plugin, by plugin, type and result (delivered: it took it; retried: "+
			"it did not, and it is sent again; failed: it refused it for good, or did not take it within a day).")))
	actions = telemetry.Must(meter.Int64Counter("camus.plugin.actions",
		metric.WithUnit("{action}"),
		metric.WithDescription("Actions of a plugin started in the editorial UI, by plugin, action and result "+
			"(ok, failed).")))
	waitingGauge = telemetry.Must(meter.Int64ObservableGauge("camus.plugin.events.waiting",
		metric.WithUnit("{event}"), metric.WithDescription("Events that wait for a plugin to take them.")))
	failedGauge = telemetry.Must(meter.Int64ObservableGauge("camus.plugin.events.failed",
		metric.WithUnit("{event}"),
		metric.WithDescription("Events a plugin did not take, kept for an administrator to send again or discard.")))
	functions = telemetry.Must(meter.Int64Counter("camus.plugin.functions",
		metric.WithUnit("{call}"),
		metric.WithDescription("Calls of the functions of a plugin from the templates, by plugin, function and result "+
			"(answered: the plugin answered; kept: its answer from before still held; stale: it gave none, and the "+
			"one before stood in; none: it gave none, and the page showed nothing in its place).")))
	requests = telemetry.Must(meter.Int64Counter("camus.plugin.requests",
		metric.WithUnit("{request}"),
		metric.WithDescription("Requests of visitors to the routes of a plugin, by plugin and result (answered: the "+
			"plugin answered, whatever its status; limited: too many from one address, 429; busy: too many at once, "+
			"503; failed: the plugin did not answer, or not in time, 502 or 504).")))
	checks = telemetry.Must(meter.Int64Counter("camus.plugin.checks",
		metric.WithUnit("{request}"),
		metric.WithDescription("Pages handed to the checks of a plugin before they go live, a request per hundred "+
			"pages, by plugin and result (answered; failed: it did not answer, or not in time, which holds the "+
			"release).")))
	upGauge = telemetry.Must(meter.Int64ObservableGauge("camus.plugin.up",
		metric.WithUnit("{plugin}"), metric.WithDescription("1 while a plugin answers, 0 while it does not.")))
)

// What became of an event (camus.plugin.result).
const (
	resultDelivered = "delivered"
	resultRetried   = "retried"
	resultFailed    = "failed"
)

func countEvent(ctx context.Context, name, eventType, result string) {
	events.Add(ctx, 1, metric.WithAttributes(attribute.String("camus.plugin", name),
		attribute.String("camus.plugin.event", eventType), attribute.String("camus.plugin.result", result)))
}

func countAction(ctx context.Context, name, action string, err error) {
	result := "ok"
	if err != nil {
		result = "failed"
	}
	actions.Add(ctx, 1, metric.WithAttributes(attribute.String("camus.plugin", name),
		attribute.String("camus.plugin.action", action), attribute.String("camus.plugin.result", result)))
}

func countCheck(ctx context.Context, name string, err error) {
	result := "answered"
	if err != nil {
		result = "failed"
	}
	checks.Add(context.WithoutCancel(ctx), 1, metric.WithAttributes(attribute.String("camus.plugin", name),
		attribute.String("camus.plugin.result", result)))
}

func countFunction(ctx context.Context, name, function, result string) {
	functions.Add(context.WithoutCancel(ctx), 1, metric.WithAttributes(attribute.String("camus.plugin", name),
		attribute.String("camus.plugin.function", function), attribute.String("camus.plugin.result", result)))
}

func countRequest(ctx context.Context, name, result string) {
	requests.Add(context.WithoutCancel(ctx), 1, metric.WithAttributes(attribute.String("camus.plugin", name),
		attribute.String("camus.plugin.result", result)))
}

// Observe reports the gauges of the plugins until the returned function is called.
func (h *Host) Observe() (stop func()) {
	registration, err := meter.RegisterCallback(func(_ context.Context, observer metric.Observer) error {
		for _, plug := range h.Plugins() {
			attrs := metric.WithAttributes(attribute.String("camus.plugin", plug.Name))
			waiting, failed := plug.Counts()
			observer.ObserveInt64(waitingGauge, int64(waiting), attrs)
			observer.ObserveInt64(failedGauge, int64(failed), attrs)
			up := int64(0)
			if plug.Status().Up {
				up = 1
			}
			observer.ObserveInt64(upGauge, up, attrs)
		}
		return nil
	}, waitingGauge, failedGauge, upGauge)
	if err != nil {
		h.log.Warn("opentelemetry", "err", err)
		return func() {}
	}
	return func() { _ = registration.Unregister() }
}
