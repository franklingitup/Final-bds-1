// Package telemetry wires OpenTelemetry distributed tracing and Prometheus
// metrics for every service.
//
// Init configures a global TracerProvider with an OTLP/gRPC exporter (when an
// endpoint is configured), a parent-based ratio sampler, a service resource, and
// the W3C trace-context + baggage propagators. It returns a shutdown function
// that flushes and stops the exporter for graceful termination.
package telemetry

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"github.com/bdsplatform/platform/backend/libs/config"
)

// ShutdownFunc flushes and stops telemetry exporters.
type ShutdownFunc func(context.Context) error

// Init configures global tracing. The returned ShutdownFunc must be called on
// service shutdown. It is always non-nil, even on error or when export is
// disabled, so callers can defer it unconditionally.
func Init(ctx context.Context, cfg config.Config) (ShutdownFunc, error) {
	// Propagators are always installed so trace context flows across services
	// regardless of whether spans are exported locally.
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	res, err := resource.Merge(resource.Default(), resource.NewSchemaless(
		attribute.String("service.name", cfg.ServiceName),
		attribute.String("deployment.environment", string(cfg.Environment)),
	))
	if err != nil {
		return noopShutdown, fmt.Errorf("telemetry: build resource: %w", err)
	}

	sampler := sdktrace.ParentBased(sdktrace.TraceIDRatioBased(cfg.OTEL.SampleRatio))

	opts := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sampler),
	}

	// Only attach an exporter when an endpoint is configured.
	if cfg.OTEL.Endpoint != "" {
		exp, err := newExporter(ctx, cfg.OTEL)
		if err != nil {
			return noopShutdown, err
		}
		opts = append(opts, sdktrace.WithBatcher(exp))
		// Install a rate-limited error handler so that "connection refused"
		// errors from the exporter are logged at most once per minute rather
		// than once per export batch, keeping logs clean when no collector runs.
		otel.SetErrorHandler(newThrottledErrorHandler(time.Minute))
	}

	tp := sdktrace.NewTracerProvider(opts...)
	otel.SetTracerProvider(tp)

	return tp.Shutdown, nil
}

func newExporter(ctx context.Context, cfg config.OTELConfig) (sdktrace.SpanExporter, error) {
	endpoint := cfg.Endpoint
	if u, err := url.Parse(cfg.Endpoint); err == nil && u.Host != "" {
		endpoint = u.Host
	}

	grpcOpts := []otlptracegrpc.Option{otlptracegrpc.WithEndpoint(endpoint)}
	if cfg.Insecure {
		grpcOpts = append(grpcOpts, otlptracegrpc.WithInsecure())
	}

	exp, err := otlptracegrpc.New(ctx, grpcOpts...)
	if err != nil {
		return nil, fmt.Errorf("telemetry: create OTLP exporter: %w", err)
	}
	return exp, nil
}

// Tracer returns a named tracer from the global provider.
func Tracer(name string) trace.Tracer { return otel.Tracer(name) }

func noopShutdown(context.Context) error { return nil }

// throttledErrorHandler implements otel.ErrorHandler. It prints the error once
// per interval so a misconfigured (or absent) collector doesn't spam logs.
type throttledErrorHandler struct {
	interval  time.Duration
	lastPrint atomic.Int64 // unix nanos of last print
	mu        sync.Mutex
}

func newThrottledErrorHandler(interval time.Duration) *throttledErrorHandler {
	return &throttledErrorHandler{interval: interval}
}

func (h *throttledErrorHandler) Handle(err error) {
	now := time.Now().UnixNano()
	last := h.lastPrint.Load()
	if now-last < h.interval.Nanoseconds() {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	// Double-check after acquiring the lock.
	if now-h.lastPrint.Load() < h.interval.Nanoseconds() {
		return
	}
	h.lastPrint.Store(now)
	// Connection errors are throttled to avoid log spam when no collector runs.
	// All other errors are printed immediately.
	if isConnErr(err) {
		fmt.Printf("telemetry: OTLP exporter unreachable (suppressing repeats for %s): %v\n", h.interval, err)
	} else {
		fmt.Printf("telemetry: %v\n", err)
	}
}

func isConnErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "unavailable") ||
		strings.Contains(msg, "dial")
}
