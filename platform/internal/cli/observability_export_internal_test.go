package cli

import (
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	collectortrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

// otlpCollector is a test OTLP/HTTP collector: it keeps every span an
// export carries, and counts the exports.
type otlpCollector struct {
	server *httptest.Server
	mu     sync.Mutex
	spans  []*tracepb.Span
	calls  int
}

func startOTLPCollector(t *testing.T) *otlpCollector {
	t.Helper()
	c := &otlpCollector{}
	c.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		var request collectortrace.ExportTraceServiceRequest
		if err != nil || r.URL.Path != "/v1/traces" || proto.Unmarshal(body, &request) != nil {
			http.Error(w, "not an OTLP trace export", http.StatusBadRequest)
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		c.calls++
		for _, resourceSpans := range request.ResourceSpans {
			for _, scope := range resourceSpans.ScopeSpans {
				c.spans = append(c.spans, scope.Spans...)
			}
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	t.Cleanup(c.server.Close)
	return c
}

func (c *otlpCollector) seen() ([]*tracepb.Span, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.spans, c.calls
}

// clearOTLPEnvironment unsets every variable that could name or turn off
// an endpoint, for the test.
func clearOTLPEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_PROTOCOL",
		"OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "OTEL_TRACES_EXPORTER", "OTEL_SDK_DISABLED",
	} {
		t.Setenv(name, "")
	}
}

// restoreGlobals puts back, once the test ends, the default logger and
// the tracer provider newObservability replaces.
func restoreGlobals(t *testing.T) {
	t.Helper()
	logger, provider := slog.Default(), otel.GetTracerProvider()
	t.Cleanup(func() {
		slog.SetDefault(logger)
		otel.SetTracerProvider(provider)
	})
}

// serveTraced answers one request at a server instrumented as a serve
// command's is, under the traceparent given, and stops the tracer.
func serveTraced(t *testing.T, obs *observability, traceparent string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle("POST /messages", obs.logRequests(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})))
	server := httptest.NewServer(otelhttp.NewHandler(mux, "garam-test"))
	t.Cleanup(server.Close)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/messages", nil)
	require.NoError(t, err)
	request.Header.Set("traceparent", traceparent)
	resp, err := server.Client().Do(request)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	obs.close(t.Context())
}

func TestNewObservability_ExportsAServedRequestInTheTraceItCameInToTheEndpointTheEnvironmentNames(t *testing.T) {
	restoreGlobals(t)
	clearOTLPEnvironment(t)
	collector := startOTLPCollector(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.server.URL)
	obs, err := newObservability(t.Context(), "garam-test")
	require.NoError(t, err)

	const traceID, parentID = "4bf92f3577b34da6a3ce929d0e0e4736", "00f067aa0ba902b7"
	serveTraced(t, obs, "00-"+traceID+"-"+parentID+"-01")

	spans, _ := collector.seen()
	require.Len(t, spans, 1)
	assert.Equal(t, traceID, hex.EncodeToString(spans[0].TraceId), "the request's span left the trace it came in")
	assert.Equal(t, parentID, hex.EncodeToString(spans[0].ParentSpanId))
}

func TestNewObservability_ExportsNothingWhereTheEnvironmentTurnsTracesOff(t *testing.T) {
	restoreGlobals(t)
	clearOTLPEnvironment(t)
	collector := startOTLPCollector(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.server.URL)
	t.Setenv("OTEL_TRACES_EXPORTER", "none")
	obs, err := newObservability(t.Context(), "garam-test")
	require.NoError(t, err)

	serveTraced(t, obs, "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")

	_, calls := collector.seen()
	assert.Zero(t, calls, "an export reached the collector")
}
