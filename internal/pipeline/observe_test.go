package pipeline

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// spans records the spans of the phases (the tracer of the package reports to the provider set first).
var spans = tracetest.NewSpanRecorder()

func TestMain(m *testing.M) {
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	os.Exit(m.Run())
}

// Each phase has a span inside the one of the phase before it; only the phase an error comes from is marked, and a
// refusal (404) is no error.
func TestEachPhaseHasASpan(t *testing.T) {
	failWith := func(err error) error {
		spans.Reset()
		passOn := phase{"outer", func(next Handler) Handler { return next }}
		failing := phase{"inner", func(Handler) Handler { return func(*Context) error { return err } }}
		reqCtx := &Context{R: httptest.NewRequest(http.MethodGet, "/", nil)}
		return chainOf(passOn, failing)(reqCtx)
	}
	_ = failWith(errors.New("broken"))
	ended := spans.Ended()
	if len(ended) != 2 || ended[0].Name() != "phase inner" || ended[1].Name() != "phase outer" ||
		ended[0].Parent().SpanID() != ended[1].SpanContext().SpanID() {
		t.Fatalf("spans: %v", ended)
	}
	if ended[0].Status().Code != codes.Error || ended[1].Status().Code == codes.Error {
		t.Errorf("only the phase the error came from is marked: %v, %v", ended[0].Status(), ended[1].Status())
	}
	_ = failWith(Errorf(http.StatusNotFound, "not found"))
	for _, span := range spans.Ended() {
		if span.Status().Code == codes.Error {
			t.Errorf("a 404 is no error of %s", span.Name())
		}
	}
}
