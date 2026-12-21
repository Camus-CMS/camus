// Package export starts OpenTelemetry for the camus server: it installs the providers the instruments of the other
// packages report to (see package telemetry) and the exporters that send what they measure.
//
// OpenTelemetry is configured the way its specification has it, by the environment: OTEL_TRACES_EXPORTER,
// OTEL_METRICS_EXPORTER, OTEL_EXPORTER_OTLP_ENDPOINT, OTEL_TRACES_SAMPLER and so on (see "Observability" in
// docs/OPERATIONS.md). There is one difference: nothing is exported unless an exporter is named. Without one a request
// still gets a trace ID, which ties the lines of the log to each other and to the trace a proxy began, but nothing is
// recorded or sent anywhere.
//
// Only the camus binary imports this package: the AI plugins share packages with it, but link none of the exporters.
package export

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	promclient "github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/exporters/stdout/stdoutmetric"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"

	"google.golang.org/grpc/credentials"

	"github.com/camus-cms/camus/internal/buildinfo"
	"github.com/camus-cms/camus/internal/transport"
)

// The exporters OTEL_TRACES_EXPORTER and OTEL_METRICS_EXPORTER may name (prometheus only the latter).
const (
	exporterNone       = "none"
	exporterOTLP       = "otlp"
	exporterConsole    = "console"
	exporterPrometheus = "prometheus"
)

// Setup starts OpenTelemetry for a server in mode as the environment says (see the package comment) and returns the
// function that sends what is still waiting and stops it.
func Setup(ctx context.Context, mode string, log *slog.Logger) (func(context.Context) error, error) {
	propagator := propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{})
	otel.SetTextMapPropagator(propagator)
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) { log.Warn("opentelemetry", "err", err) }))
	disabled := strings.EqualFold(strings.TrimSpace(os.Getenv("OTEL_SDK_DISABLED")), "true")
	traceExporters, err := exporters("OTEL_TRACES_EXPORTER", disabled, exporterOTLP, exporterConsole)
	if err != nil {
		return nil, err
	}
	metricExporters, err := exporters(
		"OTEL_METRICS_EXPORTER", disabled, exporterOTLP, exporterConsole, exporterPrometheus,
	)
	if err != nil {
		return nil, err
	}
	res, err := newResource(ctx, mode)
	if err != nil {
		return nil, err
	}
	var stops []func(context.Context) error
	shutdown := func(ctx context.Context) error {
		var errs []error
		for _, stop := range slices.Backward(stops) {
			errs = append(errs, stop(ctx))
		}
		return errors.Join(errs...)
	}
	tracerProvider, err := newTracerProvider(ctx, res, traceExporters)
	if err != nil {
		return nil, err
	}
	otel.SetTracerProvider(tracerProvider)
	stops = append(stops, tracerProvider.Shutdown)
	if len(metricExporters) > 0 {
		meterProvider, stopServer, err := newMeterProvider(ctx, res, metricExporters, log)
		if err != nil {
			return nil, errors.Join(err, shutdown(ctx))
		}
		otel.SetMeterProvider(meterProvider)
		stops = append(stops, meterProvider.Shutdown, stopServer)
		if err := runtime.Start(runtime.WithMeterProvider(meterProvider)); err != nil {
			return nil, errors.Join(err, shutdown(ctx))
		}
	}
	if len(traceExporters)+len(metricExporters) > 0 {
		log.Info("opentelemetry", "traces", traceExporters, "metrics", metricExporters)
	}
	return shutdown, nil
}

// exporters reads the list of exporters in the variable name (comma-separated): empty or "none" for none, as with
// disabled (OTEL_SDK_DISABLED).
func exporters(name string, disabled bool, allowed ...string) ([]string, error) {
	var out []string
	for _, entry := range strings.Split(os.Getenv(name), ",") {
		entry = strings.ToLower(strings.TrimSpace(entry))
		switch {
		case entry == "" || entry == exporterNone:
		case !slices.Contains(allowed, entry):
			return nil, fmt.Errorf("%s: unknown exporter %q (%s or %s)", name, entry, strings.Join(allowed, ", "),
				exporterNone)
		case !slices.Contains(out, entry):
			out = append(out, entry)
		}
	}
	if disabled {
		return nil, nil
	}
	return out, nil
}

// protocol is the protocol of the OTLP exporter of a signal ("TRACES", "METRICS"): grpc or http/protobuf (the default).
func protocol(signal string) (string, error) {
	name := "OTEL_EXPORTER_OTLP_" + signal + "_PROTOCOL"
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		name = "OTEL_EXPORTER_OTLP_PROTOCOL"
		value = strings.TrimSpace(os.Getenv(name))
	}
	switch value {
	case "", "http/protobuf":
		return "http/protobuf", nil
	case "grpc":
		return value, nil
	}
	return "", fmt.Errorf("%s: unknown protocol %q (grpc or http/protobuf)", name, value)
}

// newResource describes the server in what it sends: its service (camus-live, camus-editorial or camus-audit), its
// version and its host, which tells the replicas apart. OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES override that.
func newResource(ctx context.Context, mode string) (*resource.Resource, error) {
	attrs := []attribute.KeyValue{semconv.ServiceName("camus-" + mode), attribute.String("camus.mode", mode)}
	if host, err := os.Hostname(); err == nil {
		attrs = append(attrs, semconv.ServiceInstanceID(host))
	}
	if version := buildinfo.Version(); version != "" {
		attrs = append(attrs, semconv.ServiceVersion(version))
	}
	res, err := resource.New(ctx,
		resource.WithAttributes(attrs...),
		resource.WithHost(),
		resource.WithTelemetrySDK(),
		resource.WithFromEnv(),
	)
	if errors.Is(err, resource.ErrPartialResource) {
		return res, nil // a detector failed: what the others found is enough
	}
	return res, err
}

// newTracerProvider sends the traces to the exporters. Without any it samples nothing: the spans still have IDs (the
// log names them), but nothing is recorded.
func newTracerProvider(
	ctx context.Context, res *resource.Resource, names []string,
) (*sdktrace.TracerProvider, error) {
	if len(names) == 0 {
		return sdktrace.NewTracerProvider(sdktrace.WithResource(res), sdktrace.WithSampler(sdktrace.NeverSample())), nil
	}
	// The sampler comes from OTEL_TRACES_SAMPLER (default: every trace a proxy did not decide against).
	options := []sdktrace.TracerProviderOption{sdktrace.WithResource(res)}
	for _, name := range names {
		var exporter sdktrace.SpanExporter
		var err error
		if name == exporterConsole {
			exporter, err = stdouttrace.New()
		} else {
			exporter, err = otlpTraceExporter(ctx)
		}
		if err != nil {
			return nil, fmt.Errorf("trace exporter %s: %w", name, err)
		}
		options = append(options, sdktrace.WithBatcher(exporter))
	}
	return sdktrace.NewTracerProvider(options...), nil
}

// otlpTraceExporter sends the traces over OTLP, by the protocol the environment chooses (see protocol and plaintext),
// over TLS with the parameters of package transport when the endpoint is of https (an endpoint of http takes none: the
// exporters of Go refuse them there).
func otlpTraceExporter(ctx context.Context) (sdktrace.SpanExporter, error) {
	proto, err := protocol("TRACES")
	switch {
	case err != nil:
		return nil, err
	case proto == "grpc" && plaintext("TRACES"):
		return otlptracegrpc.New(ctx, otlptracegrpc.WithInsecure())
	case proto == "grpc" && secure("TRACES"):
		return otlptracegrpc.New(ctx, otlptracegrpc.WithTLSCredentials(credentials.NewTLS(transport.Client(nil))))
	case proto == "grpc":
		return otlptracegrpc.New(ctx)
	case plaintext("TRACES"):
		return otlptracehttp.New(ctx, otlptracehttp.WithInsecure())
	case secure("TRACES"):
		return otlptracehttp.New(ctx, otlptracehttp.WithTLSClientConfig(transport.Client(nil)))
	}
	return otlptracehttp.New(ctx)
}

// otlpMetricExporter sends the metrics over OTLP, like otlpTraceExporter the traces.
func otlpMetricExporter(ctx context.Context) (sdkmetric.Exporter, error) {
	proto, err := protocol("METRICS")
	switch {
	case err != nil:
		return nil, err
	case proto == "grpc" && plaintext("METRICS"):
		return otlpmetricgrpc.New(ctx, otlpmetricgrpc.WithInsecure())
	case proto == "grpc" && secure("METRICS"):
		return otlpmetricgrpc.New(ctx, otlpmetricgrpc.WithTLSCredentials(credentials.NewTLS(transport.Client(nil))))
	case proto == "grpc":
		return otlpmetricgrpc.New(ctx)
	case plaintext("METRICS"):
		return otlpmetrichttp.New(ctx, otlpmetrichttp.WithInsecure())
	case secure("METRICS"):
		return otlpmetrichttp.New(ctx, otlpmetrichttp.WithTLSClientConfig(transport.Client(nil)))
	}
	return otlpmetrichttp.New(ctx)
}

// plaintext says whether the OTLP exporter of a signal goes to the collector on the same machine, without TLS: when the
// environment names no endpoint (OTEL_EXPORTER_OTLP_ENDPOINT, OTEL_EXPORTER_OTLP_<SIGNAL>_ENDPOINT), as the
// specification has it (http://localhost:4318, or 4317 for grpc). The exporters of Go would try https there. An
// endpoint that is named says itself whether it takes TLS (http:// or https://).
func plaintext(signal string) bool {
	return strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")) == "" &&
		strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_"+signal+"_ENDPOINT")) == ""
}

// newMeterProvider gives the metrics to the exporters: OTLP and the console every OTEL_METRIC_EXPORT_INTERVAL (default
// a minute), Prometheus whenever it scrapes the address of OTEL_EXPORTER_PROMETHEUS_HOST and _PORT (see
// servePrometheus). The function returned stops that server.
func newMeterProvider(
	ctx context.Context, res *resource.Resource, names []string, log *slog.Logger,
) (*sdkmetric.MeterProvider, func(context.Context) error, error) {
	options := []sdkmetric.Option{sdkmetric.WithResource(res)}
	stopServer := func(context.Context) error { return nil }
	for _, name := range names {
		var reader sdkmetric.Reader
		var exporter sdkmetric.Exporter
		var err error
		switch name {
		case exporterConsole:
			exporter, err = stdoutmetric.New()
		case exporterOTLP:
			exporter, err = otlpMetricExporter(ctx)
		case exporterPrometheus:
			// The scope (the package that measured) would be a label of every series; the names say enough.
			registry := promclient.NewRegistry()
			reader, err = prometheus.New(prometheus.WithRegisterer(registry), prometheus.WithoutScopeInfo())
			if err == nil {
				stopServer, err = servePrometheus(registry, log)
			}
		}
		if err != nil {
			return nil, nil, fmt.Errorf("metric exporter %s: %w", name, err)
		}
		if exporter != nil {
			reader = sdkmetric.NewPeriodicReader(exporter)
		}
		options = append(options, sdkmetric.WithReader(reader))
	}
	return sdkmetric.NewMeterProvider(options...), stopServer, nil
}

// prometheusAddress is the address of Prometheus: OTEL_EXPORTER_PROMETHEUS_HOST (default localhost) and
// OTEL_EXPORTER_PROMETHEUS_PORT (default 9464).
func prometheusAddress() (host, port string) {
	host = strings.TrimSpace(os.Getenv("OTEL_EXPORTER_PROMETHEUS_HOST"))
	if host == "" {
		host = "localhost"
	}
	port = strings.TrimSpace(os.Getenv("OTEL_EXPORTER_PROMETHEUS_PORT"))
	if port == "" {
		port = "9464"
	}
	return host, port
}

// servePrometheus answers Prometheus at /metrics on an address of its own (OTEL_EXPORTER_PROMETHEUS_HOST, default
// localhost, and OTEL_EXPORTER_PROMETHEUS_PORT, default 9464), never on the port of the sites, so that the metrics do
// not reach the internet through the proxy. It returns the function that stops it.
func servePrometheus(registry *promclient.Registry, log *slog.Logger) (func(context.Context) error, error) {
	address := net.JoinHostPort(prometheusAddress())
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 30 * time.Second}
	go func() {
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			log.Error("prometheus metrics", "err", err)
		}
	}()
	log.Info("prometheus metrics", "address", "http://"+listener.Addr().String()+"/metrics")
	return server.Shutdown, nil
}
