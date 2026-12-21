package telemetry

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

// The formats of the log.
const (
	FormatJSON = "json"
	FormatText = "text"
)

// NewLogger makes the log of the server: lines in format (FormatJSON or FormatText) on out, from level on ("debug",
// "info", "warn" or "error"). A line logged with the context of a request (InfoContext and the like) names its trace
// (trace_id), so the lines of one request can be found together, and next to its trace.
func NewLogger(out io.Writer, level, format string) (*slog.Logger, error) {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(level)); err != nil {
		return nil, fmt.Errorf("log level %q: %w", level, err)
	}
	options := &slog.HandlerOptions{Level: lvl}
	var handler slog.Handler
	switch format {
	case FormatJSON:
		handler = slog.NewJSONHandler(out, options)
	case FormatText:
		handler = slog.NewTextHandler(out, options)
	default:
		return nil, fmt.Errorf("log format %q: neither %s nor %s", format, FormatJSON, FormatText)
	}
	return slog.New(traceHandler{handler}), nil
}

// traceHandler adds the trace of the context to each line.
type traceHandler struct{ slog.Handler }

func (h traceHandler) Handle(ctx context.Context, record slog.Record) error {
	if span := trace.SpanContextFromContext(ctx); span.IsValid() {
		record.AddAttrs(slog.String("trace_id", span.TraceID().String()))
	}
	return h.Handler.Handle(ctx, record)
}

func (h traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return traceHandler{h.Handler.WithAttrs(attrs)}
}

func (h traceHandler) WithGroup(name string) slog.Handler {
	return traceHandler{h.Handler.WithGroup(name)}
}
