package httpserver

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/bdsplatform/platform/backend/libs/config"
	"github.com/bdsplatform/platform/backend/libs/logger"
)

// TestHealthzReportsVersionAndCommit proves /healthz reports the build-time
// Version/Commit (set via -ldflags -X in backend/Dockerfile) as JSON, for
// every service built on top of httpserver.New/Run.
func TestHealthzReportsVersionAndCommit(t *testing.T) {
	origVersion, origCommit := Version, Commit
	Version, Commit = "v1.2.3", "abc1234"
	defer func() { Version, Commit = origVersion, origCommit }()

	cfg := config.Config{ServiceName: "testsvc"}
	app := New(cfg, logger.New(cfg))

	req := httptest.NewRequest("GET", "/healthz", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("/healthz = %d, want 200", resp.StatusCode)
	}

	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode /healthz body: %v", err)
	}
	if body["status"] != "ok" {
		t.Errorf("status = %q, want %q", body["status"], "ok")
	}
	if body["service"] != "testsvc" {
		t.Errorf("service = %q, want %q", body["service"], "testsvc")
	}
	if body["version"] != "v1.2.3" {
		t.Errorf("version = %q, want %q", body["version"], "v1.2.3")
	}
	if body["commit"] != "abc1234" {
		t.Errorf("commit = %q, want %q", body["commit"], "abc1234")
	}
}
