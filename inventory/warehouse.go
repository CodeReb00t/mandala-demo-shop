package main

import (
	"context"
	"math/rand/v2"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// warehouse stands in for the external warehouse-management system that physically
// sets stock aside for an order. Calls to it take tens of milliseconds.
type warehouse struct {
	tracer     trace.Tracer
	minLatency time.Duration
	maxLatency time.Duration
}

func (w warehouse) hold(ctx context.Context, sku string, qty int64) error {
	if w.tracer != nil {
		var span trace.Span
		ctx, span = w.tracer.Start(ctx, "warehouse.hold",
			trace.WithSpanKind(trace.SpanKindClient),
			trace.WithAttributes(attribute.String("sku", sku), attribute.Int64("qty", qty)))
		defer span.End()
	}

	latency := w.minLatency
	if w.maxLatency > w.minLatency {
		latency += rand.N(w.maxLatency - w.minLatency)
	}
	select {
	case <-time.After(latency):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
