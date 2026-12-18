package postgres

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"go.opentelemetry.io/otel/trace"
)

// TestTraceparentOf_WritesTheSpansTraceparentAndNullWhereThereIsNone
// holds what the queue stores beside a message (garam ADR-0339): the
// W3C traceparent of the span the storing request runs in, and NULL
// where it runs in none, so no hand-out names a trace that never was.
func TestTraceparentOf_WritesTheSpansTraceparentAndNullWhereThereIsNone(t *testing.T) {
	traceID, _ := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	spanID, _ := trace.SpanIDFromHex("00f067aa0ba902b7")
	ctx := trace.ContextWithSpanContext(t.Context(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: traceID, SpanID: spanID, TraceFlags: trace.FlagsSampled,
	}))

	stored := traceparentOf(ctx)
	assert.True(t, stored.Valid)
	assert.Equal(t, "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", stored.String)

	assert.False(t, traceparentOf(t.Context()).Valid, "a request in no trace stores one")
}
