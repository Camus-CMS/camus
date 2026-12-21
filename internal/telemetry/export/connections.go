package export

import (
	"net"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/camus-cms/camus/internal/config"
)

func init() { config.RegisterConnections(connections) }

// connections are those of the telemetry, as the environment configures it (see Setup): the endpoints of OTLP the
// exporters send to, and the port of Prometheus.
func connections(*config.Config) []config.Connection {
	disabled := strings.EqualFold(strings.TrimSpace(os.Getenv("OTEL_SDK_DISABLED")), "true")
	var out []config.Connection
	for _, signal := range []string{"TRACES", "METRICS"} {
		names, _ := exporters("OTEL_"+signal+"_EXPORTER", disabled, exporterOTLP, exporterConsole, exporterPrometheus)
		if slices.Contains(names, exporterOTLP) {
			key, address := endpoint(signal)
			if !slices.ContainsFunc(out, func(c config.Connection) bool { return c.Key == key }) {
				out = append(out, config.Connection{Key: key, Address: address, TLS: secure(signal)})
			}
		}
		if signal == "METRICS" && slices.Contains(names, exporterPrometheus) {
			host, port := prometheusAddress()
			out = append(out, config.Connection{
				Key:     "$OTEL_EXPORTER_PROMETHEUS_PORT",
				Address: net.JoinHostPort(host, port), Listen: true,
			})
		}
	}
	return out
}

// endpoint is where the OTLP exporter of a signal sends to: the variable that names it, and its value; without one
// the collector on the same machine, as the specification has it.
func endpoint(signal string) (key, address string) {
	for _, name := range []string{"OTEL_EXPORTER_OTLP_" + signal + "_ENDPOINT", "OTEL_EXPORTER_OTLP_ENDPOINT"} {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return "$" + name, value
		}
	}
	if proto, _ := protocol(signal); proto == "grpc" {
		return "$OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:4317"
	}
	return "$OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:4318"
}

// secure says whether the OTLP exporter of a signal speaks TLS: to an endpoint of https, unless the environment says
// insecure (OTEL_EXPORTER_OTLP_INSECURE, OTEL_EXPORTER_OTLP_<SIGNAL>_INSECURE).
func secure(signal string) bool {
	if plaintext(signal) {
		return false
	}
	for _, name := range []string{"OTEL_EXPORTER_OTLP_INSECURE", "OTEL_EXPORTER_OTLP_" + signal + "_INSECURE"} {
		if strings.EqualFold(strings.TrimSpace(os.Getenv(name)), "true") {
			return false
		}
	}
	_, address := endpoint(signal)
	parsed, err := url.Parse(address)
	return err == nil && strings.EqualFold(parsed.Scheme, "https")
}
