// Package telemetry makes the server observable: its log (lines of JSON or text, each tied to the trace of its
// request), the access log, and what the metrics and traces of OpenTelemetry need in the other packages.
//
// The packages that measure something create their instruments from the global providers (otel.Meter, otel.Tracer)
// when they are loaded. Until package export installs the real providers they measure nothing; then the instruments
// report to them. This package and the packages that measure use the API of OpenTelemetry only, not its SDK.
package telemetry

// Must returns the instrument v, or panics with err: the instruments have fixed names, so an error is a mistake in
// the code, which every test finds.
func Must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
