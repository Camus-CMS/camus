package audit

import (
	"context"
	"log/slog"
	"maps"
	"slices"
)

// Log is the Recorder of Camus where a program registers none: it writes every event into the log, at the level info
// with the message "audit". It never refuses an action.
type Log struct{ Logger *slog.Logger }

// Record writes the event into the log.
func (l Log) Record(ctx context.Context, event Event) error {
	if l.Logger == nil {
		return nil
	}
	attrs := []slog.Attr{slog.String("action", event.Action), slog.Any("actor", event.Actor)}
	if len(event.Target) > 0 {
		attrs = append(attrs, slog.Any("target", event.Target))
	}
	for _, field := range []struct{ key, value string }{
		{"before", event.Before}, {"after", event.After}, {"result", event.Result}, {"request", event.Request},
	} {
		if field.value != "" {
			attrs = append(attrs, slog.String(field.key, field.value))
		}
	}
	if len(event.Details) > 0 {
		details := make([]any, 0, len(event.Details))
		for _, key := range slices.Sorted(maps.Keys(event.Details)) {
			details = append(details, slog.Any(key, event.Details[key]))
		}
		attrs = append(attrs, slog.Group("details", details...))
	}
	l.Logger.LogAttrs(ctx, slog.LevelInfo, "audit", attrs...)
	return nil
}
