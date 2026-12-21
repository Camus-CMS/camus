package export

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"

	"github.com/camus-cms/camus/internal/telemetry"
)

// lines is a log the tests read back, line by line.
type lines struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lines) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(b)
}

// all returns the lines of JSON logged so far.
func (l *lines) all(t *testing.T) []map[string]any {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(l.buf.String()), "\n") {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("not JSON: %s", line)
		}
		out = append(out, entry)
	}
	return out
}

func TestExportersFromTheEnvironment(t *testing.T) {
	t.Setenv("OTEL_TRACES_EXPORTER", " OTLP , console,otlp")
	got, err := exporters("OTEL_TRACES_EXPORTER", false, exporterOTLP, exporterConsole)
	if err != nil || strings.Join(got, ",") != "otlp,console" {
		t.Errorf("got %v, %v", got, err)
	}
	if got, _ := exporters("OTEL_TRACES_EXPORTER", true, exporterOTLP, exporterConsole); got != nil {
		t.Errorf("OTEL_SDK_DISABLED leaves none: %v", got)
	}
	t.Setenv("OTEL_TRACES_EXPORTER", "none")
	if got, err := exporters("OTEL_TRACES_EXPORTER", false, exporterOTLP); got != nil || err != nil {
		t.Errorf("none: %v, %v", got, err)
	}
	t.Setenv("OTEL_TRACES_EXPORTER", "prometheus")
	if _, err := exporters("OTEL_TRACES_EXPORTER", false, exporterOTLP); err == nil {
		t.Error("an exporter the signal does not have is an error")
	}
}

func TestProtocolFromTheEnvironment(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "grpc")
	t.Setenv("OTEL_EXPORTER_OTLP_METRICS_PROTOCOL", "")
	if got, _ := protocol("METRICS"); got != "grpc" {
		t.Errorf("the general setting: %q", got)
	}
	t.Setenv("OTEL_EXPORTER_OTLP_METRICS_PROTOCOL", "http/protobuf")
	if got, _ := protocol("METRICS"); got != "http/protobuf" {
		t.Errorf("the one of the signal comes first: %q", got)
	}
	t.Setenv("OTEL_EXPORTER_OTLP_METRICS_PROTOCOL", "http/json")
	if _, err := protocol("METRICS"); err == nil {
		t.Error("http/json is not supported")
	}
}

// Setup with Prometheus serves the metrics on an address of their own; without exporters it sends nothing, but the
// spans have IDs.
func TestSetup(t *testing.T) {
	t.Setenv("OTEL_TRACES_EXPORTER", "")
	t.Setenv("OTEL_METRICS_EXPORTER", "prometheus")
	t.Setenv("OTEL_EXPORTER_PROMETHEUS_HOST", "127.0.0.1")
	t.Setenv("OTEL_EXPORTER_PROMETHEUS_PORT", "0")
	t.Setenv("OTEL_SERVICE_NAME", "")
	out := &lines{}
	log, err := telemetry.NewLogger(out, "info", telemetry.FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	shutdown, err := Setup(context.Background(), "live", log)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	address := ""
	for _, line := range out.all(t) {
		if line["msg"] == "prometheus metrics" {
			address, _ = line["address"].(string)
		}
	}
	if !strings.HasPrefix(address, "http://127.0.0.1:") {
		t.Fatalf("the address of the metrics is logged: %v", out.all(t))
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), `service_name="camus-live"`) || !strings.Contains(string(body), "go_goroutine") {
		t.Errorf("the metrics name the service and the runtime:\n%s", body)
	}

	_, span := otel.GetTracerProvider().Tracer("test").Start(context.Background(), "x")
	if !span.SpanContext().IsValid() || span.IsRecording() {
		t.Errorf("without an exporter a span has IDs but records nothing: %v", span.SpanContext())
	}
	span.End()
}

func TestResourceTakesTheEnvironmentLast(t *testing.T) {
	t.Setenv("OTEL_SERVICE_NAME", "kulturkreis-live")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "deployment.environment.name=staging")
	res, err := newResource(context.Background(), "live")
	if err != nil {
		t.Fatal(err)
	}
	set := res.Set()
	name, _ := set.Value("service.name")
	environment, _ := set.Value("deployment.environment.name")
	mode, _ := set.Value(attribute.Key("camus.mode"))
	if name.AsString() != "kulturkreis-live" || environment.AsString() != "staging" || mode.AsString() != "live" {
		t.Errorf("resource: %v", set.ToSlice())
	}
}

// The exporters of OTLP start against an endpoint of http (a collector in the cluster, without TLS) as against one of
// https: the exporters of Go refuse parameters of TLS for an endpoint of http.
func TestOTLPExportersStartForEveryEndpoint(t *testing.T) {
	for _, endpoint := range []string{"", "http://127.0.0.1:4318", "https://127.0.0.1:4318"} {
		for _, proto := range []string{"http/protobuf", "grpc"} {
			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", endpoint)
			t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", proto)
			traces, err := otlpTraceExporter(context.Background())
			if err != nil {
				t.Errorf("traces to %q over %s: %v", endpoint, proto, err)
			} else {
				_ = traces.Shutdown(context.Background())
			}
			metrics, err := otlpMetricExporter(context.Background())
			if err != nil {
				t.Errorf("metrics to %q over %s: %v", endpoint, proto, err)
			} else {
				_ = metrics.Shutdown(context.Background())
			}
		}
	}
}
