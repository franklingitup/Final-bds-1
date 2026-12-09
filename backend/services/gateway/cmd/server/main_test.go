package main

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/bdsplatform/platform/backend/libs/config"
	"github.com/bdsplatform/platform/backend/libs/httpserver"
)

func TestRedisRequired(t *testing.T) {
	for _, environment := range []config.Environment{config.EnvProduction, config.EnvStaging} {
		if !redisRequired(config.Config{Environment: environment}) {
			t.Errorf("REDIS_URL should be required in %s", environment)
		}
	}
	if redisRequired(config.Config{Environment: config.EnvDevelopment}) {
		t.Error("REDIS_URL should remain optional in development")
	}
}

// TestRegisterOpsHealthzReportsVersionAndCommit proves gateway's own
// /healthz (it builds its own fiber.App rather than using httpserver.New)
// reports the same build-time httpserver.Version/Commit as every other
// service, via the same -ldflags -X target in backend/Dockerfile. r is nil
// because /healthz's handler never dereferences it (only /readyz does).
func TestRegisterOpsHealthzReportsVersionAndCommit(t *testing.T) {
	origVersion, origCommit := httpserver.Version, httpserver.Commit
	httpserver.Version, httpserver.Commit = "v1.2.3", "abc1234"
	defer func() { httpserver.Version, httpserver.Commit = origVersion, origCommit }()

	app := fiber.New()
	registerOps(app, "gateway", nil)

	req := httptest.NewRequest("GET", "/healthz", nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer resp.Body.Close()

	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode /healthz body: %v", err)
	}
	if body["service"] != "gateway" {
		t.Errorf("service = %q, want %q", body["service"], "gateway")
	}
	if body["version"] != "v1.2.3" {
		t.Errorf("version = %q, want %q", body["version"], "v1.2.3")
	}
	if body["commit"] != "abc1234" {
		t.Errorf("commit = %q, want %q", body["commit"], "abc1234")
	}
}
