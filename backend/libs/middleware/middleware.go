// Package middleware provides Fiber middleware for correlation IDs, distributed
// tracing, structured request logging, tenant extraction, panic recovery, and
// consistent error responses.
//
// Middleware propagate values through the request's UserContext so downstream
// handlers and the logger automatically see the correlation ID, trace context,
// and tenant organization.
package middleware

import (
	"log/slog"
	"runtime/debug"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/bdsplatform/platform/backend/libs/authz"
	"github.com/bdsplatform/platform/backend/libs/errors"
	"github.com/bdsplatform/platform/backend/libs/logger"
	"github.com/bdsplatform/platform/backend/libs/telemetry"
)

// Header and local key names.
const (
	HeaderCorrelationID = "X-Correlation-ID"
	HeaderRequestID     = "X-Request-ID"
	HeaderOrgID         = "X-Org-ID"

	localCorrelationID = "correlation_id"
)

// CorrelationID ensures every request has a correlation ID, echoes it on the
// response, and stores it in the request context and locals.
func CorrelationID() fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := firstNonEmpty(c.Get(HeaderCorrelationID), c.Get(HeaderRequestID))
		if id == "" {
			id = uuid.NewString()
		}
		c.Set(HeaderCorrelationID, id)
		c.Locals(localCorrelationID, id)
		c.SetUserContext(logger.WithCorrelationID(c.UserContext(), id))

		return c.Next()
	}
}

// Tracing starts a server span per request, extracting any inbound trace context
// and recording the response status.
func Tracing(serviceName string) fiber.Handler {
	tracer := telemetry.Tracer(serviceName)
	propagator := otel.GetTextMapPropagator()

	return func(c *fiber.Ctx) error {
		carrier := &fiberCarrier{c: c}
		ctx := propagator.Extract(c.UserContext(), carrier)

		ctx, span := tracer.Start(ctx, c.Method()+" "+c.Path())
		defer span.End()
		c.SetUserContext(ctx)

		err := c.Next()

		status := c.Response().StatusCode()
		span.SetAttributes(
			attribute.String("http.method", c.Method()),
			attribute.String("http.route", c.Path()),
			attribute.Int("http.status_code", status),
		)
		if err != nil || status >= 500 {
			span.SetStatus(codes.Error, "request failed")
			if err != nil {
				span.RecordError(err)
			}
		}

		return err
	}
}

// Tenant extracts the organization ID (injected by the gateway) into the context
// so it can scope database access and authorization.
func Tenant() fiber.Handler {
	return func(c *fiber.Ctx) error {
		if orgID := c.Get(HeaderOrgID); orgID != "" {
			c.SetUserContext(authz.WithOrg(c.UserContext(), orgID))
		}
		return c.Next()
	}
}

// RequestLogger logs one structured line per request and records HTTP metrics.
func RequestLogger(log *slog.Logger) fiber.Handler {
	return func(c *fiber.Ctx) error {
		start := time.Now()
		err := c.Next()
		latency := time.Since(start)

		status := c.Response().StatusCode()
		// When a handler returns a non-nil error, Fiber's app-level dispatcher
		// (which runs our custom ErrorHandler) only converts that error into
		// the real HTTP status AFTER the full middleware chain — including
		// this function — returns and unwinds back to Fiber's core Handler().
		// So at this exact point, c.Response().StatusCode() can still be
		// fasthttp's uninitialized default (200) even though the request is
		// about to be answered with a 4xx/5xx. Left uncorrected, this made
		// every error response logged by this function (and by every service
		// that uses it, via httpserver.New()) claim status=200 regardless of
		// what was actually sent — which is exactly how a real upstream bug
		// (a SQL error from a bad column name, surfaced as a 500) looked like
		// "the service's own log says 200 but the client got 500" with zero
		// error text anywhere in the log. Mirror ErrorHandler's own coerce()
		// so the status (and the metrics/log below) always reflect reality.
		if err != nil {
			status = coerce(err).HTTPStatus()
		}

		// c.Route().Path is the statically registered route pattern (e.g.
		// "/v1/agent/clusters/:clusterId/desired-state") — a Go string literal
		// compiled into the binary, not a view into the fasthttp request
		// buffer, so it's safe to use as-is. The c.Path() fallback (taken when
		// no route matched, e.g. 404s) IS fasthttp-backed and must be copied:
		// fasthttp pools and reuses its RequestCtx/buffers across requests, so
		// an unsafe string returned from *Ctx can have its backing bytes
		// overwritten by a later request handled on the same pooled ctx.
		route := c.Route().Path
		if route == "" {
			route = strings.Clone(c.Path())
		}

		// c.Method() is ALWAYS fasthttp-backed (utils.UnsafeString over the
		// request line), so it must never be stored as a long-lived map/label
		// key directly — Prometheus's CounterVec keeps the label value string
		// itself as part of its internal map, so a reused/overwritten buffer
		// corrupts a *previously recorded* metric in place. That's exactly
		// what caused "label method value 'POS'" (a corrupted, truncated
		// "POST") and the resulting duplicate-collision panic on /metrics.
		// safeMethod maps to one of a fixed set of Go string literals, which
		// live in the binary's read-only data section and can never be
		// mutated by a later request.
		method := safeMethod(c.Method())

		telemetry.HTTPRequests.WithLabelValues(method, route, statusClass(status)).Inc()
		telemetry.HTTPDuration.WithLabelValues(method, route).Observe(latency.Seconds())

		attrs := []any{
			slog.String("method", c.Method()),
			slog.String("path", c.Path()),
			slog.String("route", route),
			slog.Int("status", status),
			slog.Duration("latency", latency),
			slog.String("ip", c.IP()),
		}
		// Always attach the real error text when one exists — a 5xx with no
		// error attribute anywhere in the log is exactly the "opaque 500"
		// failure mode this guards against. coerce(err).Message is the
		// client-facing message (e.g. "internal error"); err.Error() is the
		// full underlying cause (e.g. a driver/SQL error), which is what's
		// actually needed to debug it, so log both.
		if err != nil {
			attrs = append(attrs,
				slog.String("error", err.Error()),
				slog.String("error_message", coerce(err).Message),
			)
		}

		if status >= 500 {
			log.ErrorContext(c.UserContext(), "http_request", attrs...)
		} else {
			log.InfoContext(c.UserContext(), "http_request", attrs...)
		}

		return err
	}
}

// Recover converts panics into INTERNAL errors and logs them.
func Recover(log *slog.Logger) fiber.Handler {
	return func(c *fiber.Ctx) (err error) {
		defer func() {
			if r := recover(); r != nil {
				stack := debug.Stack()
				log.ErrorContext(c.UserContext(), "panic recovered",
					slog.Any("panic", r),
					slog.String("stack", string(stack)),
				)
				err = errors.Internal("internal server error")
			}
		}()
		return c.Next()
	}
}

// ErrorHandler renders any error as the standard API error envelope.
func ErrorHandler() fiber.ErrorHandler {
	return func(c *fiber.Ctx, err error) error {
		appErr := coerce(err)
		requestID, _ := c.Locals(localCorrelationID).(string)
		return c.Status(appErr.HTTPStatus()).JSON(appErr.Envelope(requestID))
	}
}

func coerce(err error) *errors.Error {
	if fe, ok := err.(*fiber.Error); ok {
		code := errors.CodeInternal
		switch fe.Code {
		case fiber.StatusNotFound:
			code = errors.CodeNotFound
		case fiber.StatusUnauthorized:
			code = errors.CodeUnauthenticated
		case fiber.StatusForbidden:
			code = errors.CodeForbidden
		case fiber.StatusTooManyRequests:
			code = errors.CodeRateLimited
		}
		return errors.New(code, fe.Message)
	}
	return errors.From(err)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// safeMethod maps an HTTP method to one of a fixed set of Go string
// literals. Every branch returns a compile-time constant, so the result is
// never a view into the fasthttp request buffer that c.Method() returns —
// see the comment in RequestLogger for why that distinction matters for
// Prometheus label values specifically.
func safeMethod(m string) string {
	switch m {
	case fiber.MethodGet:
		return fiber.MethodGet
	case fiber.MethodHead:
		return fiber.MethodHead
	case fiber.MethodPost:
		return fiber.MethodPost
	case fiber.MethodPut:
		return fiber.MethodPut
	case fiber.MethodPatch:
		return fiber.MethodPatch
	case fiber.MethodDelete:
		return fiber.MethodDelete
	case fiber.MethodConnect:
		return fiber.MethodConnect
	case fiber.MethodOptions:
		return fiber.MethodOptions
	case fiber.MethodTrace:
		return fiber.MethodTrace
	default:
		return "OTHER"
	}
}

func statusClass(status int) string {
	switch {
	case status >= 500:
		return "5xx"
	case status >= 400:
		return "4xx"
	case status >= 300:
		return "3xx"
	case status >= 200:
		return "2xx"
	default:
		return "1xx"
	}
}

// fiberCarrier adapts a Fiber context to the OpenTelemetry TextMapCarrier so
// trace context can be extracted from request headers and injected into the
// response.
type fiberCarrier struct{ c *fiber.Ctx }

func (f *fiberCarrier) Get(key string) string { return f.c.Get(key) }
func (f *fiberCarrier) Set(key, val string)   { f.c.Set(key, val) }
func (f *fiberCarrier) Keys() []string        { return nil }
