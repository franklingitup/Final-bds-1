package middleware

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"

	apperrors "github.com/bdsplatform/platform/backend/libs/errors"
	"github.com/bdsplatform/platform/backend/libs/telemetry"
)

// TestRequestLoggerConcurrentRequestsProduceStableMetricsLabels reproduces the
// reported bug: many concurrent requests across different HTTP methods and
// parameterized routes, each recorded by RequestLogger, must never corrupt
// the Prometheus label values that back http_requests_total /
// http_request_duration_seconds. Before the fix, c.Method() (and the
// c.Path() fallback used for route) are fasthttp-backed strings whose
// backing buffer is reused/overwritten by later requests on the same pooled
// fasthttp RequestCtx; storing them directly as Prometheus label values
// corrupts previously-recorded series in place (e.g. "POST" -> "POS") and
// /metrics then fails to scrape with "collected metric ... was collected
// before with the same name and label values".
//
// Run with -race to also confirm there's no data race in the label
// construction path itself.
func TestRequestLoggerConcurrentRequestsProduceStableMetricsLabels(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	app := fiber.New()
	app.Use(RequestLogger(log))

	// Registered (parameterized) routes, matched via c.Route().Path.
	app.Get("/v1/agent/clusters/:clusterId/desired-state", func(c *fiber.Ctx) error {
		return c.SendStatus(fiber.StatusOK)
	})
	app.Post("/v1/agent/clusters/:clusterId/desired-state", func(c *fiber.Ctx) error {
		return c.SendStatus(fiber.StatusCreated)
	})
	app.Put("/v1/organizations/:orgId/notifications", func(c *fiber.Ctx) error {
		return c.SendStatus(fiber.StatusOK)
	})
	app.Patch("/v1/organizations/:orgId/credentials", func(c *fiber.Ctx) error {
		return c.SendStatus(fiber.StatusOK)
	})
	app.Delete("/v1/organizations/:orgId/channels", func(c *fiber.Ctx) error {
		return c.SendStatus(fiber.StatusOK)
	})
	// No matching route registered for /v1/unknown/:id -> exercises the
	// c.Path() fallback branch for `route`.

	methods := []string{fiber.MethodGet, fiber.MethodPost, fiber.MethodPut, fiber.MethodPatch, fiber.MethodDelete, fiber.MethodOptions}
	paths := []string{
		"/v1/agent/clusters/abc123/desired-state",
		"/v1/agent/clusters/def456/desired-state",
		"/v1/organizations/org-1/notifications",
		"/v1/organizations/org-2/credentials",
		"/v1/organizations/org-3/channels",
		"/v1/unknown/xyz",
	}

	const workers = 64
	const requestsPerWorker = 50

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < requestsPerWorker; i++ {
				method := methods[(worker+i)%len(methods)]
				path := paths[(worker*7+i)%len(paths)]

				req := httptest.NewRequest(method, path, nil)
				// app.Test's default timeout (1s) is tuned for a single
				// request; under this test's own concurrency (plus whatever
				// else is running in parallel in the same `go test` process),
				// it can be exceeded for reasons that have nothing to do with
				// the behavior under test. -1 disables the timeout.
				resp, err := app.Test(req, -1)
				if err != nil {
					t.Errorf("request %s %s failed: %v", method, path, err)
					return
				}
				_ = resp.Body.Close()
			}
		}(w)
	}
	wg.Wait()

	// Now scrape /metrics exactly as the real gateway does, and assert it
	// succeeds with no "duplicate metric ... same name and label values"
	// errors.
	metricsApp := fiber.New()
	// Wires /metrics exactly like backend/services/gateway/cmd/server/main.go's
	// registerOps(): app.Get("/metrics", adaptor.HTTPHandler(telemetry.MetricsHandler())).
	metricsApp.Get("/metrics", adaptor.HTTPHandler(telemetry.MetricsHandler()))

	metricsReq := httptest.NewRequest(fiber.MethodGet, "/metrics", nil)
	metricsResp, err := metricsApp.Test(metricsReq)
	if err != nil {
		t.Fatalf("GET /metrics failed: %v", err)
	}
	defer metricsResp.Body.Close()

	body, err := io.ReadAll(metricsResp.Body)
	if err != nil {
		t.Fatalf("read /metrics body: %v", err)
	}

	if metricsResp.StatusCode != fiber.StatusOK {
		t.Fatalf("GET /metrics returned status %d, want 200; body:\n%s", metricsResp.StatusCode, body)
	}

	if strings.Contains(string(body), "was collected before with the same name and label values") {
		t.Fatalf("metrics scrape reported duplicate/corrupted label values; body:\n%s", body)
	}

	// Sanity: confirm no label value is a mangled method name (e.g. "POS"),
	// which is the exact corruption signature from the original bug report.
	for _, bad := range []string{`method="POS"`, `method="GE"`, `method="PU"`, `method="DELET"`} {
		if strings.Contains(string(body), bad) {
			t.Fatalf("metrics body contains corrupted method label %q:\n%s", bad, body)
		}
	}

	fmt.Fprintln(io.Discard, body) // keep body referenced for future debugging without -v noise
}

// TestRequestLoggerNeverReportsStatus200ForAnErrorResponse is a regression
// test for a real production bug: provisioning and notification's own
// orgMemberStoreAdapter.GetOrgMember queried a nonexistent
// "organization_members.organization_id" column, so every org-scoped route
// failed with a genuine Postgres error that Fiber correctly turned into an
// HTTP 500 for the client — but RequestLogger read
// c.Response().StatusCode() immediately after c.Next() returned, which is
// BEFORE Fiber's ErrorHandler (which runs only once the whole middleware
// chain unwinds) ever converts that error into the real status code. The
// logged line therefore claimed "status":200 with no error text at all,
// even though the client's actual HTTP response was 500 — exactly the
// "opaque 500, log says success" failure mode reported.
//
// This test fails if RequestLogger ever logs a status other than the one
// the client actually receives, and fails if a 5xx is logged without the
// real error text attached.
func TestRequestLoggerNeverReportsStatus200ForAnErrorResponse(t *testing.T) {
	var logBuf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logBuf, nil))

	app := fiber.New(fiber.Config{ErrorHandler: ErrorHandler()})
	app.Use(RequestLogger(log))
	app.Get("/v1/organizations/:orgId/credentials", func(c *fiber.Ctx) error {
		// Simulates the real bug: a handler/repository call fails with a
		// genuine backend error (here, the same class of error
		// database.MapError would have produced for SQLSTATE 42703) and
		// returns it WITHOUT ever calling c.Status()/c.JSON() itself —
		// exactly what every real handler in this codebase does, relying on
		// the framework's ErrorHandler to set the status.
		return apperrors.Internal("column \"organization_id\" does not exist (SQLSTATE 42703)")
	})

	req := httptest.NewRequest(fiber.MethodGet, "/v1/organizations/org-1/credentials", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()

	// 1. The client-visible response must be the real 500.
	if resp.StatusCode != fiber.StatusInternalServerError {
		t.Fatalf("client received status %d, want 500", resp.StatusCode)
	}

	// 2. RequestLogger's own log line must report that SAME 500 — not 200 —
	// and must carry the real error text, not just a bare request line.
	var logLine struct {
		Status int    `json:"status"`
		Error  string `json:"error"`
		Msg    string `json:"msg"`
	}
	if err := json.Unmarshal(logBuf.Bytes(), &logLine); err != nil {
		t.Fatalf("http_request log line is not valid JSON: %v\nraw: %s", err, logBuf.String())
	}
	if logLine.Status != fiber.StatusInternalServerError {
		t.Fatalf("log line reported status=%d, want 500 (opaque/misleading 500: client got 500 but log claimed %d)",
			logLine.Status, logLine.Status)
	}
	if !strings.Contains(logLine.Error, "organization_id") {
		t.Fatalf("log line is missing the real error text; got error=%q", logLine.Error)
	}
}
