package mail

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/camus-cms/camus/internal/telemetry"
)

// What the mail tells (see package telemetry): every message, by what it is (Message.Kind) and what became of it; and
// the queue of the e-mails to the people of the editorial server (see Queue), how many wait and since when.
var (
	meter = otel.Meter("github.com/camus-cms/camus/internal/mail")

	messages = telemetry.Must(meter.Int64Counter("camus.mail.messages",
		metric.WithUnit("{message}"),
		metric.WithDescription("E-mails, by kind (invitation, announcement, …) and result (sent: the mail server "+
			"took it on; refused: it refused the recipient for good; failed: it could not be handed on; logged: "+
			"written to the log, without a mail server).")))
	queuedCount = telemetry.Must(meter.Int64ObservableGauge("camus.mail.queued",
		metric.WithUnit("{message}"),
		metric.WithDescription("E-mails to the people of the editorial server waiting in the queue: their turn "+
			"(mail.per_minute), or a mail server that fails.")))
	queuedAge = telemetry.Must(meter.Float64ObservableGauge("camus.mail.age",
		metric.WithUnit("s"),
		metric.WithDescription("How long the oldest e-mail of the queue has waited; 0 when it is empty. One that "+
			"waited a day is dropped.")))
)

// What became of a message (camus.mail.result).
const (
	resultSent    = "sent"
	resultRefused = "refused"
	resultFailed  = "failed"
	resultLogged  = "logged"
)

// count counts a message of kind with the error of sending it.
func count(ctx context.Context, kind string, err error) {
	result := resultSent
	switch {
	case errors.Is(err, ErrRefused):
		result = resultRefused
	case err != nil:
		result = resultFailed
	}
	countAs(ctx, kind, result)
}

func countAs(ctx context.Context, kind, result string) {
	if kind == "" {
		kind = "other"
	}
	messages.Add(ctx, 1, metric.WithAttributes(
		attribute.String("camus.mail.kind", kind), attribute.String("camus.mail.result", result),
	))
}
