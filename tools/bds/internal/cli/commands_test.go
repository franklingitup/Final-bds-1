package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func executeTestCommand(t *testing.T, serverURL string, handler http.HandlerFunc, args ...string) (string, error) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	if serverURL == "" {
		serverURL = server.URL
	}
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := saveConfig(configPath, Config{
		APIURL: serverURL, Token: "test-api-key", DefaultOrg: "org-1",
	}); err != nil {
		t.Fatal(err)
	}
	cmd := NewRootCommand()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetErr(&output)
	cmd.SetArgs(append([]string{"--config", configPath}, args...))
	err := cmd.Execute()
	return output.String(), err
}

func TestClustersListUsesGatewayBearerToken(t *testing.T) {
	output, err := executeTestCommand(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/organizations/org-1/clusters" || r.URL.Query().Get("limit") != "100" {
			t.Errorf("unexpected request URL: %s", r.URL.String())
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-api-key" {
			t.Errorf("Authorization = %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{
			"id": "cluster-1", "name": "test-cluster-4", "status": "connected",
			"kubernetesVersion": "v1.31.0", "nodeCount": 1,
		}}})
	}, "clusters", "list")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, "test-cluster-4") || !strings.Contains(output, "connected") {
		t.Fatalf("unexpected output:\n%s", output)
	}
}

func TestDeploymentCreateRequest(t *testing.T) {
	_, err := executeTestCommand(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/organizations/org-1/deployments" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["applicationId"] != "app-1" || body["clusterId"] != "cluster-1" || body["image"] != "nginx:latest" {
			t.Errorf("unexpected body: %#v", body)
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"deployment": map[string]any{
			"id": "deployment-1", "status": "pending",
		}})
	}, "deployments", "create", "--application", "app-1", "--cluster", "cluster-1", "--image", "nginx:latest")
	if err != nil {
		t.Fatal(err)
	}
}

func TestLogsQueriesGatewayAndPrintsLines(t *testing.T) {
	output, err := executeTestCommand(t, "", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/organizations/org-1/logs/query" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["query"] != `{pod="nginx-abc"}` {
			t.Errorf("query = %#v", body["query"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "success",
			"data": map[string]any{"result": []map[string]any{{
				"stream": map[string]string{"pod": "nginx-abc"},
				"values": [][]string{{"1700000000000000000", "nginx ready"}},
			}}},
		})
	}, "logs", "--pod", "nginx-abc")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, "nginx-abc") || !strings.Contains(output, "nginx ready") {
		t.Fatalf("unexpected output:\n%s", output)
	}
}

func TestClearAuthenticationAndRateLimitErrors(t *testing.T) {
	tests := []struct {
		status     int
		retryAfter string
		want       string
	}{
		{http.StatusUnauthorized, "", "authentication failed (401)"},
		{http.StatusForbidden, "", "access denied (403)"},
		{http.StatusTooManyRequests, "7", "rate limited (429): retry after 7 seconds"},
	}
	for _, tt := range tests {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			_, err := executeTestCommand(t, "", func(w http.ResponseWriter, _ *http.Request) {
				if tt.retryAfter != "" {
					w.Header().Set("Retry-After", tt.retryAfter)
				}
				http.Error(w, "no", tt.status)
			}, "clusters", "list")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want containing %q", err, tt.want)
			}
		})
	}
}
