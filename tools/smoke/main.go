// Command smoke is an end-to-end smoke test for the BDS platform. It drives
// the real gateway API (http://localhost:8080 by default) exactly as a user
// or agent would, printing PASS/FAIL, HTTP status, and timing for each step.
// It exits non-zero if any step fails.
//
// Run from the repo root with:
//
//	go run ./tools/smoke
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Configuration (overridable via env vars for CI / different environments).
// ---------------------------------------------------------------------------

var (
	gatewayURL   = envOr("SMOKE_GATEWAY_URL", "http://localhost:8080")
	testEmail    = envOr("SMOKE_EMAIL", "smoke-test@bdsplatform.local")
	testPassword = envOr("SMOKE_PASSWORD", "SmokeTest123!")
	orgSlug      = envOr("SMOKE_ORG_SLUG", "franklin-bds")
	kubeContext  = envOr("SMOKE_KUBE_CONTEXT", "kind-bds")
	smokeImage   = envOr("SMOKE_IMAGE", "nginx:latest")
	// heartbeatMaxAge is how old a cluster heartbeat may be and still be
	// considered "recent" for the purposes of this smoke test.
	heartbeatMaxAge = 2 * time.Minute
)

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// ---------------------------------------------------------------------------
// Step runner: every step prints PASS/FAIL, status code (0 if n/a), and
// elapsed time, and failures are accumulated so we can exit non-zero at the
// end without short-circuiting the whole run (steps that depend on earlier
// state still get a chance to report FAIL with a reason instead of panicking).
// ---------------------------------------------------------------------------

type result struct {
	name    string
	ok      bool
	status  int
	elapsed time.Duration
	detail  string
	err     error
}

var results []result

func step(name string, fn func() (status int, detail string, err error)) result {
	start := time.Now()
	status, detail, err := safeCall(fn)
	elapsed := time.Since(start)
	r := result{name: name, status: status, elapsed: elapsed, detail: detail, err: err, ok: err == nil}
	results = append(results, r)
	outcome := "PASS"
	if !r.ok {
		outcome = "FAIL"
	}
	fmt.Printf("[%s] %-55s status=%-4d time=%-8s %s\n", outcome, name, status, elapsed.Round(time.Millisecond), detailOrErr(r))
	return r
}

func detailOrErr(r result) string {
	if r.err != nil {
		if r.detail != "" {
			return fmt.Sprintf("%s: %v", r.detail, r.err)
		}
		return r.err.Error()
	}
	return r.detail
}

func safeCall(fn func() (int, string, error)) (status int, detail string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return fn()
}

// ---------------------------------------------------------------------------
// HTTP helpers
// ---------------------------------------------------------------------------

var httpClient = &http.Client{Timeout: 15 * time.Second}

var accessToken string

func apiRequest(method, path string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, gatewayURL+path, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, respBody, nil
}

func expect2xx(status int, body []byte, action string) error {
	if status < 200 || status >= 300 {
		return fmt.Errorf("%s returned %d: %s", action, status, truncate(string(body), 300))
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "...(truncated)"
}

// ---------------------------------------------------------------------------
// kubectl helpers (used for cross-checking against ground truth and for
// reading real pod logs directly, since there is no gateway log-tail route
// for arbitrary app stdout in this platform).
// ---------------------------------------------------------------------------

func kubectl(args ...string) (string, error) {
	fullArgs := append([]string{"--context", kubeContext}, args...)
	cmd := exec.Command("kubectl", fullArgs...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("kubectl %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}

// ---------------------------------------------------------------------------
// Domain types (minimal subset of the gateway's JSON responses we need).
// ---------------------------------------------------------------------------

type loginResp struct {
	AccessToken string `json:"accessToken"`
}

type orgListResp struct {
	Items []struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	} `json:"items"`
}

type clusterListResp struct {
	Items []struct {
		ID              string `json:"id"`
		Name            string `json:"name"`
		Status          string `json:"status"`
		LastHeartbeatAt string `json:"lastHeartbeatAt"`
	} `json:"items"`
}

type podListResp struct {
	Items []struct {
		Namespace       string `json:"namespace"`
		Name            string `json:"name"`
		Phase           string `json:"phase"`
		ReadyContainers int    `json:"readyContainers"`
		TotalContainers int    `json:"totalContainers"`
	} `json:"items"`
}

type clusterSeriesPoint struct {
	Timestamp string  `json:"timestamp"`
	Value     float64 `json:"value"`
}

type clusterSeriesResp struct {
	ClusterID string                          `json:"clusterId"`
	Start     string                          `json:"start"`
	End       string                          `json:"end"`
	Step      string                          `json:"step"`
	Series    map[string][]clusterSeriesPoint `json:"series"`
	UpdatedAt string                          `json:"updatedAt"`
}

type projectResp struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
}

type applicationResp struct {
	ID string `json:"id"`
}

type deploymentResp struct {
	ID              string `json:"id"`
	Status          string `json:"status"`
	ReadyReplicas   int    `json:"readyReplicas"`
	DesiredReplicas int    `json:"desiredReplicas"`
	CurrentRevision *int   `json:"currentRevision"`
}

// createDeploymentResp wraps the response from POST .../deployments, which
// returns the newly created deployment and its first release together.
type createDeploymentResp struct {
	Deployment deploymentResp `json:"deployment"`
}

type releaseListResp struct {
	Items []struct {
		Revision int    `json:"revision"`
		Status   string `json:"status"`
	} `json:"items"`
}

type credentialResp struct {
	ID string `json:"id"`
}

type provisioningRequestResp struct {
	ID           string  `json:"id"`
	Status       string  `json:"status"`
	ErrorMessage *string `json:"errorMessage"`
}

// ---------------------------------------------------------------------------
// Main
// ---------------------------------------------------------------------------

func main() {
	fmt.Printf("=== BDS smoke test ===\ngateway=%s org=%s image=%s kubeContext=%s\n\n", gatewayURL, orgSlug, smokeImage, kubeContext)

	var orgID, clusterID, projectID, appID, deploymentID, namespace string

	// --- 1. services healthy -------------------------------------------------
	step("services healthy (gateway /healthz)", func() (int, string, error) {
		status, body, err := apiRequest("GET", "/healthz", nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "gateway /healthz"); err != nil {
			return status, "", err
		}
		return status, "gateway healthy", nil
	})

	// --- 2. login --------------------------------------------------------------
	step("login", func() (int, string, error) {
		status, body, err := apiRequest("POST", "/v1/auth/login", map[string]string{
			"email":    testEmail,
			"password": testPassword,
		})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "login"); err != nil {
			return status, "", err
		}
		var lr loginResp
		if err := json.Unmarshal(body, &lr); err != nil {
			return status, "", fmt.Errorf("parse login response: %w", err)
		}
		if lr.AccessToken == "" {
			return status, "", fmt.Errorf("login response had no accessToken")
		}
		accessToken = lr.AccessToken
		return status, fmt.Sprintf("logged in as %s", testEmail), nil
	})

	// --- 3. list orgs ------------------------------------------------------
	step("list orgs", func() (int, string, error) {
		status, body, err := apiRequest("GET", "/v1/organizations", nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "list orgs"); err != nil {
			return status, "", err
		}
		var lr orgListResp
		if err := json.Unmarshal(body, &lr); err != nil {
			return status, "", fmt.Errorf("parse orgs response: %w", err)
		}
		for _, o := range lr.Items {
			if o.Slug == orgSlug {
				orgID = o.ID
			}
		}
		if orgID == "" {
			return status, "", fmt.Errorf("org with slug %q not found among %d orgs", orgSlug, len(lr.Items))
		}
		return status, fmt.Sprintf("found org %s (%d total orgs visible)", orgID, len(lr.Items)), nil
	})

	// --- 4. list clusters + heartbeat --------------------------------------
	step("list clusters + connected cluster has recent heartbeat", func() (int, string, error) {
		if orgID == "" {
			return 0, "", fmt.Errorf("skipped: no org from previous step")
		}
		status, body, err := apiRequest("GET", "/v1/organizations/"+orgID+"/clusters", nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "list clusters"); err != nil {
			return status, "", err
		}
		var lr clusterListResp
		if err := json.Unmarshal(body, &lr); err != nil {
			return status, "", fmt.Errorf("parse clusters response: %w", err)
		}
		var connected []string
		for _, c := range lr.Items {
			if c.Status != "connected" {
				continue
			}
			connected = append(connected, c.ID)
			hb, perr := time.Parse(time.RFC3339, c.LastHeartbeatAt)
			if perr != nil {
				continue
			}
			age := time.Since(hb)
			if age <= heartbeatMaxAge {
				clusterID = c.ID
				namespace = ""
				return status, fmt.Sprintf("cluster %s (%s) heartbeat age=%s", c.ID, c.Name, age.Round(time.Second)), nil
			}
		}
		if len(connected) == 0 {
			return status, "", fmt.Errorf("no cluster with status=connected among %d clusters", len(lr.Items))
		}
		return status, "", fmt.Errorf("connected cluster(s) %v found but none have a heartbeat within %s", connected, heartbeatMaxAge)
	})

	// --- 5. cluster pod count vs kubectl ------------------------------------
	//
	// The pod-inventory API is backed by a DB snapshot that the agent refreshes
	// on a >=30s interval (podinventory.minInterval), while kubectl always
	// reads live. A pod created/deleted in the window between the agent's last
	// collection and this check is a real, structural, single-snapshot source
	// of a transient +/-1..N mismatch here -- not a stuck/empty inventory bug.
	// We therefore retry across one full collection interval before failing,
	// and only treat a mismatch that *persists* past that window as a FAIL.
	step("cluster pods count equals kubectl get pods -A", func() (int, string, error) {
		if orgID == "" || clusterID == "" {
			return 0, "", fmt.Errorf("skipped: no org/cluster from previous step")
		}
		deadline := time.Now().Add(35 * time.Second)
		var lastAPICount, lastKubectlCount, attempts int
		for {
			attempts++
			status, body, err := apiRequest("GET", "/v1/organizations/"+orgID+"/clusters/"+clusterID+"/pods", nil)
			if err != nil {
				return 0, "", err
			}
			if err := expect2xx(status, body, "cluster pods"); err != nil {
				return status, "", err
			}
			var lr podListResp
			if err := json.Unmarshal(body, &lr); err != nil {
				return status, "", fmt.Errorf("parse pods response: %w", err)
			}
			out, kerr := kubectl("get", "pods", "-A", "--no-headers")
			if kerr != nil {
				return status, "", fmt.Errorf("kubectl unavailable, cannot cross-check: %w", kerr)
			}
			lastKubectlCount = countNonEmptyLines(out)
			lastAPICount = len(lr.Items)
			if lastAPICount == lastKubectlCount {
				detail := fmt.Sprintf("api=%d kubectl=%d", lastAPICount, lastKubectlCount)
				if attempts > 1 {
					detail += fmt.Sprintf(" (settled after %d attempts, consistent with the agent's >=30s pod-inventory collection interval)", attempts)
				}
				return status, detail, nil
			}
			if time.Now().After(deadline) {
				return status, "", fmt.Errorf("api reports %d pods, kubectl reports %d pods, still mismatched after %d attempts over 35s (longer than one collection interval)", lastAPICount, lastKubectlCount, attempts)
			}
			time.Sleep(5 * time.Second)
		}
	})

	// --- 5b. cluster metrics series API -------------------------------------
	//
	// The Metrics tab's backend: verifies the series endpoint returns data for
	// a representative set of non-GPU series, that bucket points are ordered
	// and within the requested range, and that an unknown series name is
	// rejected as a validation error rather than silently ignored.
	step("cluster metrics series returns recent data points", func() (int, string, error) {
		if orgID == "" || clusterID == "" {
			return 0, "", fmt.Errorf("skipped: no org/cluster from previous step")
		}
		seriesNames := []string{
			"cluster_nodes_ready",
			"cluster_pods_running",
			"cluster_cpu_used_cores",
			"cluster_cpu_allocatable_cores",
			"cluster_memory_used_bytes",
			"cluster_memory_allocatable_bytes",
			"cluster_volume_used_bytes",
			"cluster_network_rx_bytes_per_sec",
		}
		path := "/v1/organizations/" + orgID + "/clusters/" + clusterID +
			"/metrics/series?series=" + strings.Join(seriesNames, ",") + "&range=1h"
		status, body, err := apiRequest("GET", path, nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "cluster metrics series"); err != nil {
			return status, "", err
		}
		var sr clusterSeriesResp
		if err := json.Unmarshal(body, &sr); err != nil {
			return status, "", fmt.Errorf("parse series response: %w", err)
		}
		start, serr := time.Parse(time.RFC3339, sr.Start)
		end, eerr := time.Parse(time.RFC3339, sr.End)
		if serr != nil || eerr != nil {
			return status, "", fmt.Errorf("could not parse start/end window (%q, %q): %v / %v", sr.Start, sr.End, serr, eerr)
		}
		var withData, totalPoints int
		for key, points := range sr.Series {
			if len(points) == 0 {
				continue
			}
			withData++
			var prevTS time.Time
			for i, p := range points {
				ts, perr := time.Parse(time.RFC3339, p.Timestamp)
				if perr != nil {
					return status, "", fmt.Errorf("series %q point %d: bad timestamp %q: %w", key, i, p.Timestamp, perr)
				}
				if ts.Before(start) || ts.After(end) {
					return status, "", fmt.Errorf("series %q point %d timestamp %s outside requested window [%s, %s]", key, i, ts, start, end)
				}
				if i > 0 && ts.Before(prevTS) {
					return status, "", fmt.Errorf("series %q points are not in chronological order at index %d", key, i)
				}
				prevTS = ts
				totalPoints++
			}
		}
		if withData == 0 {
			return status, "", fmt.Errorf("none of the %d requested series returned any data points -- is the agent running and collecting?", len(seriesNames))
		}
		return status, fmt.Sprintf("%d/%d series had data (%d total points), step=%s", withData, len(seriesNames), totalPoints, sr.Step), nil
	})

	// --- 5c. cluster metrics series rejects unknown series names ------------
	step("cluster metrics series rejects an unknown series name", func() (int, string, error) {
		if orgID == "" || clusterID == "" {
			return 0, "", fmt.Errorf("skipped: no org/cluster from previous step")
		}
		path := "/v1/organizations/" + orgID + "/clusters/" + clusterID + "/metrics/series?series=not_a_real_series&range=1h"
		status, body, err := apiRequest("GET", path, nil)
		if err != nil {
			return 0, "", err
		}
		if status < 400 || status >= 500 {
			return status, "", fmt.Errorf("expected a 4xx validation error for an unknown series name, got status=%d body=%s", status, truncate(string(body), 200))
		}
		return status, fmt.Sprintf("correctly rejected with status=%d", status), nil
	})

	// --- 6. create a deployment from an image -------------------------------
	step("create a deployment from an image", func() (int, string, error) {
		if orgID == "" || clusterID == "" {
			return 0, "", fmt.Errorf("skipped: no org/cluster from previous step")
		}
		suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
		projSlug := "smoke-" + suffix

		// Project (setup, required before an application can exist).
		status, body, err := apiRequest("POST", "/v1/organizations/"+orgID+"/projects", map[string]string{
			"name": "Smoke Test " + suffix,
			"slug": projSlug,
		})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "create project"); err != nil {
			return status, "", err
		}
		var proj projectResp
		if err := json.Unmarshal(body, &proj); err != nil {
			return status, "", fmt.Errorf("parse project response: %w", err)
		}
		projectID = proj.ID
		namespace = "proj-" + projSlug

		// Application.
		status, body, err = apiRequest("POST", "/v1/organizations/"+orgID+"/projects/"+projectID+"/applications", map[string]string{
			"name":        "smoke-app",
			"slug":        "smoke-app-" + suffix,
			"runtimeType": "container",
		})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "create application"); err != nil {
			return status, "", err
		}
		var app applicationResp
		if err := json.Unmarshal(body, &app); err != nil {
			return status, "", fmt.Errorf("parse application response: %w", err)
		}
		appID = app.ID

		// Deployment.
		port := 80
		status, body, err = apiRequest("POST", "/v1/organizations/"+orgID+"/deployments", map[string]any{
			"applicationId": appID,
			"clusterId":     clusterID,
			"image":         smokeImage,
			"replicas":      1,
			"memoryLimit":   "128Mi",
			"cpuLimit":      "250m",
			"port":          port,
		})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "create deployment"); err != nil {
			return status, "", err
		}
		var depResp createDeploymentResp
		if err := json.Unmarshal(body, &depResp); err != nil {
			return status, "", fmt.Errorf("parse deployment response: %w", err)
		}
		deploymentID = depResp.Deployment.ID
		if deploymentID == "" {
			return status, "", fmt.Errorf("deployment response had no deployment.id: %s", truncate(string(body), 300))
		}
		return status, fmt.Sprintf("deploymentId=%s namespace=%s image=%s", deploymentID, namespace, smokeImage), nil
	})

	// --- 7 & 8. wait for Running pod + pod status ---------------------------
	var runningPodName string
	step("wait up to 2 minutes for a Running pod", func() (int, string, error) {
		if orgID == "" || clusterID == "" || deploymentID == "" {
			return 0, "", fmt.Errorf("skipped: no deployment from previous step")
		}
		deadline := time.Now().Add(2 * time.Minute)
		var lastStatus string
		var lastCode int
		for time.Now().Before(deadline) {
			status, body, err := apiRequest("GET", "/v1/organizations/"+orgID+"/clusters/"+clusterID+"/pods", nil)
			lastCode = status
			if err == nil && status == 200 {
				var lr podListResp
				if json.Unmarshal(body, &lr) == nil {
					for _, p := range lr.Items {
						if p.Namespace == namespace && p.Phase == "Running" && p.ReadyContainers == p.TotalContainers {
							runningPodName = p.Name
							return status, fmt.Sprintf("pod %s Running in %s", p.Name, namespace), nil
						}
						if p.Namespace == namespace {
							lastStatus = p.Phase
						}
					}
				}
			}
			time.Sleep(3 * time.Second)
		}
		return lastCode, "", fmt.Errorf("no Running pod in namespace %s within 2 minutes (last observed phase=%q)", namespace, lastStatus)
	})

	step("deployment pod status", func() (int, string, error) {
		if runningPodName == "" {
			return 0, "", fmt.Errorf("skipped: no Running pod from previous step")
		}
		status, body, err := apiRequest("GET", "/v1/organizations/"+orgID+"/clusters/"+clusterID+"/pods", nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "pod status"); err != nil {
			return status, "", err
		}
		var lr podListResp
		if err := json.Unmarshal(body, &lr); err != nil {
			return status, "", err
		}
		for _, p := range lr.Items {
			if p.Name == runningPodName && p.Namespace == namespace {
				return status, fmt.Sprintf("%s phase=%s ready=%d/%d", p.Name, p.Phase, p.ReadyContainers, p.TotalContainers), nil
			}
		}
		return status, "", fmt.Errorf("pod %s no longer present in namespace %s", runningPodName, namespace)
	})

	// --- 9. pod logs contain real app output --------------------------------
	step("deployment pod logs contain real app output", func() (int, string, error) {
		if runningPodName == "" {
			return 0, "", fmt.Errorf("skipped: no Running pod from previous step")
		}
		out, err := kubectl("logs", "-n", namespace, runningPodName)
		if err != nil {
			return 0, "", err
		}
		trimmed := strings.TrimSpace(out)
		if trimmed == "" {
			return 0, "", fmt.Errorf("pod logs were empty")
		}
		return 0, fmt.Sprintf("%d bytes of real log output, e.g. %q", len(trimmed), truncate(firstLine(trimmed), 80)), nil
	})

	// --- 10. change memory limit -> new rollout -----------------------------
	step("change memory limit and confirm a new rollout", func() (int, string, error) {
		if orgID == "" || deploymentID == "" {
			return 0, "", fmt.Errorf("skipped: no deployment from previous step")
		}
		// Capture current revision count first.
		status, body, err := apiRequest("GET", "/v1/organizations/"+orgID+"/deployments/"+deploymentID+"/releases", nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "list releases (before)"); err != nil {
			return status, "", err
		}
		var before releaseListResp
		_ = json.Unmarshal(body, &before)
		maxBefore := maxRevision(before.Items)

		status, body, err = apiRequest("PATCH", "/v1/organizations/"+orgID+"/deployments/"+deploymentID, map[string]string{
			"memoryLimit": "256Mi",
		})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "patch deployment memoryLimit"); err != nil {
			return status, "", err
		}

		status, body, err = apiRequest("GET", "/v1/organizations/"+orgID+"/deployments/"+deploymentID+"/releases", nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "list releases (after)"); err != nil {
			return status, "", err
		}
		var after releaseListResp
		if err := json.Unmarshal(body, &after); err != nil {
			return status, "", err
		}
		maxAfter := maxRevision(after.Items)
		if maxAfter <= maxBefore {
			return status, "", fmt.Errorf("expected a new release revision > %d after memory-limit change, got max revision %d", maxBefore, maxAfter)
		}
		return status, fmt.Sprintf("new release revision %d (was %d)", maxAfter, maxBefore), nil
	})

	// --- 11. credentials, channels, notifications, members return 200 -------
	for _, ep := range []struct{ name, path string }{
		{"credentials", "/v1/organizations/" + orgID + "/credentials"},
		{"channels", "/v1/organizations/" + orgID + "/channels"},
		{"notifications", "/v1/organizations/" + orgID + "/notifications"},
		{"members", "/v1/organizations/" + orgID + "/members"},
	} {
		ep := ep
		step(ep.name+" returns 200", func() (int, string, error) {
			if orgID == "" {
				return 0, "", fmt.Errorf("skipped: no org from previous step")
			}
			status, body, err := apiRequest("GET", ep.path, nil)
			if err != nil {
				return 0, "", err
			}
			if err := expect2xx(status, body, ep.name); err != nil {
				return status, "", err
			}
			return status, "200 OK", nil
		})
	}

	// --- 12. gateway /metrics, no duplicate series ---------------------------
	step("gateway /metrics returns 200 with no duplicate series", func() (int, string, error) {
		status, body, err := apiRequest("GET", "/metrics", nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "/metrics"); err != nil {
			return status, "", err
		}
		dupes := findDuplicateSeries(string(body))
		if len(dupes) > 0 {
			sort.Strings(dupes)
			return status, "", fmt.Errorf("%d duplicate series found, e.g. %q", len(dupes), dupes[0])
		}
		return status, "no duplicate series", nil
	})

	// --- 13. provisioning: invalid credential is rejected with a clear 422 --
	//
	// This exercises the real cloud-credential + provisioning-request flow
	// end-to-end against the live gateway, using intentionally-fake AWS keys
	// so the real AWS STS GetCallerIdentity call in the provisioning
	// service's credential validation genuinely fails (InvalidClientTokenId)
	// instead of being mocked -- the same "real output" guarantee as every
	// other step in this smoke test.
	var provCredentialID, provRequestID string
	step("provisioning: create cloud credential with fake AWS keys", func() (int, string, error) {
		if orgID == "" {
			return 0, "", fmt.Errorf("skipped: no org from previous step")
		}
		suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
		status, body, err := apiRequest("POST", "/v1/organizations/"+orgID+"/credentials", map[string]any{
			"name":     "smoke-fake-aws-" + suffix,
			"provider": "aws",
			"credentials": map[string]string{
				"accessKeyId":     "AKIAFAKEFAKEFAKEFAKE",
				"secretAccessKey": "fakeSecretKeyNotReal1234567890abcdefgh",
			},
		})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "create credential"); err != nil {
			return status, "", err
		}
		var cr credentialResp
		if err := json.Unmarshal(body, &cr); err != nil {
			return status, "", fmt.Errorf("parse credential response: %w", err)
		}
		provCredentialID = cr.ID
		if provCredentialID == "" {
			return status, "", fmt.Errorf("credential response had no id: %s", truncate(string(body), 300))
		}
		return status, fmt.Sprintf("credentialId=%s", provCredentialID), nil
	})

	step("provisioning: create provisioning request using that credential", func() (int, string, error) {
		if orgID == "" || provCredentialID == "" {
			return 0, "", fmt.Errorf("skipped: no org/credential from previous step")
		}
		suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
		status, body, err := apiRequest("POST", "/v1/organizations/"+orgID+"/provisioning", map[string]any{
			"name":         "smoke-prov-fake-" + suffix,
			"provider":     "aws",
			"region":       "us-east-1",
			"credentialId": provCredentialID,
			"k8sVersion":   "1.29",
			"nodePools": []map[string]any{{
				"name":         "default",
				"machineType":  "t3.medium",
				"minNodes":     1,
				"maxNodes":     1,
				"desiredNodes": 1,
				"diskSizeGb":   20,
			}},
		})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "create provisioning request"); err != nil {
			return status, "", err
		}
		var pr provisioningRequestResp
		if err := json.Unmarshal(body, &pr); err != nil {
			return status, "", fmt.Errorf("parse provisioning request response: %w", err)
		}
		provRequestID = pr.ID
		if provRequestID == "" {
			return status, "", fmt.Errorf("provisioning request response had no id: %s", truncate(string(body), 300))
		}
		return status, fmt.Sprintf("requestId=%s status=%s", provRequestID, pr.Status), nil
	})

	step("provisioning: generating terraform with fake keys returns a clear 422", func() (int, string, error) {
		if orgID == "" || provRequestID == "" {
			return 0, "", fmt.Errorf("skipped: no provisioning request from previous step")
		}
		status, body, err := apiRequest("POST", "/v1/organizations/"+orgID+"/provisioning/"+provRequestID+"/terraform", nil)
		if err != nil {
			return 0, "", err
		}
		if status != 422 {
			return status, "", fmt.Errorf("expected 422 for an invalid credential, got %d: %s", status, truncate(string(body), 300))
		}
		var envelope struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &envelope); err != nil {
			return status, "", fmt.Errorf("parse error envelope: %w", err)
		}
		if envelope.Error.Message == "" {
			return status, "", fmt.Errorf("422 response had no clear error message: %s", truncate(string(body), 300))
		}
		return status, fmt.Sprintf("422 %s: %s", envelope.Error.Code, truncate(envelope.Error.Message, 120)), nil
	})

	step("provisioning: request status becomes failed", func() (int, string, error) {
		if orgID == "" || provRequestID == "" {
			return 0, "", fmt.Errorf("skipped: no provisioning request from previous step")
		}
		status, body, err := apiRequest("GET", "/v1/organizations/"+orgID+"/provisioning/"+provRequestID, nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "get provisioning request"); err != nil {
			return status, "", err
		}
		var pr provisioningRequestResp
		if err := json.Unmarshal(body, &pr); err != nil {
			return status, "", fmt.Errorf("parse provisioning request response: %w", err)
		}
		if pr.Status != "failed" {
			return status, "", fmt.Errorf("expected status=failed after rejected credential, got %q", pr.Status)
		}
		detail := "status=failed"
		if pr.ErrorMessage != nil {
			detail += fmt.Sprintf(" errorMessage=%q", truncate(*pr.ErrorMessage, 100))
		}
		return status, detail, nil
	})

	step("provisioning: retry on a failed request also returns a clear 422", func() (int, string, error) {
		if orgID == "" || provRequestID == "" {
			return 0, "", fmt.Errorf("skipped: no provisioning request from previous step")
		}
		status, body, err := apiRequest("POST", "/v1/organizations/"+orgID+"/provisioning/"+provRequestID+"/terraform", nil)
		if err != nil {
			return 0, "", err
		}
		if status != 422 {
			return status, "", fmt.Errorf("expected 422 on retry with the same invalid credential, got %d: %s", status, truncate(string(body), 300))
		}
		// Re-confirm the request is still (or again) failed after the retry.
		status2, body2, err := apiRequest("GET", "/v1/organizations/"+orgID+"/provisioning/"+provRequestID, nil)
		if err != nil {
			return status, "", err
		}
		if err := expect2xx(status2, body2, "get provisioning request after retry"); err != nil {
			return status, "", err
		}
		var pr provisioningRequestResp
		if err := json.Unmarshal(body2, &pr); err != nil {
			return status, "", fmt.Errorf("parse provisioning request response: %w", err)
		}
		if pr.Status != "failed" {
			return status, "", fmt.Errorf("expected status=failed after retry, got %q", pr.Status)
		}
		return status, "422 on retry, status remains failed", nil
	})

	step("provisioning: delete the fake credential and confirm cleanup", func() (int, string, error) {
		if orgID == "" || provCredentialID == "" {
			return 0, "", fmt.Errorf("skipped: no credential from previous step")
		}
		status, body, err := apiRequest("DELETE", "/v1/organizations/"+orgID+"/credentials/"+provCredentialID, nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "delete credential"); err != nil {
			return status, "", err
		}
		// Deleting it again must now return 404, not a crash/500 -- this is
		// the specific regression this smoke step guards (see
		// backend/libs/database/errors.go ErrNotFound).
		status2, body2, err := apiRequest("DELETE", "/v1/organizations/"+orgID+"/credentials/"+provCredentialID, nil)
		if err != nil {
			return status, "", err
		}
		if status2 != 404 {
			return status, "", fmt.Errorf("expected 404 deleting an already-deleted credential, got %d: %s", status2, truncate(string(body2), 300))
		}
		return status, "credential deleted, second delete correctly returns 404", nil
	})

	// --- 14. delete the test deployment and confirm cleanup ------------------
	step("delete the test deployment and confirm cleanup", func() (int, string, error) {
		if orgID == "" || deploymentID == "" {
			return 0, "", fmt.Errorf("skipped: no deployment from previous step")
		}
		status, body, err := apiRequest("DELETE", "/v1/organizations/"+orgID+"/deployments/"+deploymentID, nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "delete deployment"); err != nil {
			return status, "", err
		}

		// The agent reconciles on a 30s loop; give cleanup up to 60s to land.
		deadline := time.Now().Add(60 * time.Second)
		for time.Now().Before(deadline) {
			out, kerr := kubectl("get", "pods", "-n", namespace, "--no-headers", "--ignore-not-found")
			if kerr == nil && countNonEmptyLines(out) == 0 {
				// Also clean up the namespace itself and the project we created,
				// so repeated smoke runs don't accumulate junk.
				_, _ = kubectl("delete", "namespace", namespace, "--ignore-not-found", "--wait=false")
				return status, "pods removed from namespace " + namespace, nil
			}
			time.Sleep(3 * time.Second)
		}
		out, _ := kubectl("get", "pods", "-n", namespace, "--no-headers", "--ignore-not-found")
		return status, "", fmt.Errorf("pods still present in %s 60s after delete:\n%s", namespace, out)
	})

	// --- 15..n. plain-member isolation --------------------------------------
	//
	// A second, disposable "plain member" account joins orgID as a developer
	// (no admin/owner org role), creates and owns its own private project end
	// to end (project -> application -> environment -> deployment -> running
	// pod -> real logs), and is confirmed unable to see, edit, or delete the
	// *primary* account's private project (projectID, created in step 6
	// above). Every resource this block creates -- the deployment/pods/
	// namespace, environment, application, project, and the second account's
	// org membership -- is deleted at the end, including on failure, and the
	// primary account's smoke project is also cleaned up here since nothing
	// else in this run does so.
	runPlainMemberIsolation(orgID, clusterID, projectID)

	// --- summary ---------------------------------------------------------------
	fmt.Println()
	failCount := 0
	for _, r := range results {
		if !r.ok {
			failCount++
		}
	}
	fmt.Printf("=== %d/%d steps passed ===\n", len(results)-failCount, len(results))
	if failCount > 0 {
		fmt.Println("FAILED STEPS:")
		for _, r := range results {
			if !r.ok {
				fmt.Printf("  - %s: %s\n", r.name, detailOrErr(r))
			}
		}
		os.Exit(1)
	}
	os.Exit(0)
}

// ---------------------------------------------------------------------------
// Small utilities
// ---------------------------------------------------------------------------

func countNonEmptyLines(s string) int {
	n := 0
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func maxRevision(items []struct {
	Revision int    `json:"revision"`
	Status   string `json:"status"`
}) int {
	max := 0
	for _, it := range items {
		if it.Revision > max {
			max = it.Revision
		}
	}
	return max
}

// ---------------------------------------------------------------------------
// Plain-member isolation (steps 15..n)
// ---------------------------------------------------------------------------

// signupResp is the subset of the auth service's signup/login response this
// test needs: a usable access token and the new user's id.
type signupResp struct {
	AccessToken string `json:"accessToken"`
	User        struct {
		ID string `json:"id"`
	} `json:"user"`
}

// inviteResp is the tenant service's invitation-creation response. Token is
// only ever present on this create response (see tenant Invitation.Token).
type inviteResp struct {
	InvitationID string `json:"invitationId"`
	Token        string `json:"token"`
}

// plainProjectResp is a wider projection of a project than projectResp,
// enough to assert default visibility and ownership for a newly created
// project.
type plainProjectResp struct {
	ID         string `json:"id"`
	Slug       string `json:"slug"`
	OwnerID    string `json:"ownerId"`
	Visibility string `json:"visibility"`
}

// waitForRunningPod polls the cluster pods endpoint under the *currently set*
// accessToken until a Running, fully-ready pod appears in namespace, or
// 2 minutes elapse.
func waitForRunningPod(orgID, clusterID, namespace string) (string, error) {
	deadline := time.Now().Add(2 * time.Minute)
	var lastPhase string
	for time.Now().Before(deadline) {
		status, body, err := apiRequest("GET", "/v1/organizations/"+orgID+"/clusters/"+clusterID+"/pods", nil)
		if err == nil && status == 200 {
			var lr podListResp
			if json.Unmarshal(body, &lr) == nil {
				for _, p := range lr.Items {
					if p.Namespace == namespace && p.Phase == "Running" && p.ReadyContainers == p.TotalContainers {
						return p.Name, nil
					}
					if p.Namespace == namespace {
						lastPhase = p.Phase
					}
				}
			}
		}
		time.Sleep(3 * time.Second)
	}
	return "", fmt.Errorf("no Running pod in namespace %s within 2 minutes (last observed phase=%q)", namespace, lastPhase)
}

// runPlainMemberIsolation drives the full "plain org member" story described
// in the comment at its call site. primaryToken/primaryProjectID are the
// access token and private project created earlier in main() by the primary
// smoke account. It restores accessToken to primaryToken before returning.
func runPlainMemberIsolation(orgID, clusterID, primaryProjectID string) {
	primaryToken := accessToken
	defer func() { accessToken = primaryToken }()

	var (
		secondToken, secondUserID, secondEmail, secondInviteToken string
		secondProjectID, secondProjectSlug, secondNamespace       string
		secondAppID, secondEnvID, secondDeploymentID              string
		secondRunningPod                                          string
	)
	runSuffix := strconv.FormatInt(time.Now().UnixNano(), 36)
	secondEmail = "smoke-plain-" + runSuffix + "@bdsplatform.local"

	step("plain member: sign up a second, disposable smoke account", func() (int, string, error) {
		status, body, err := apiRequest("POST", "/v1/auth/signup", map[string]string{
			"email": secondEmail, "password": "SmokePlainMember123!", "name": "Smoke Plain Member",
		})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "signup"); err != nil {
			return status, "", err
		}
		var sr signupResp
		if err := json.Unmarshal(body, &sr); err != nil {
			return status, "", fmt.Errorf("parse signup response: %w", err)
		}
		if sr.AccessToken == "" || sr.User.ID == "" {
			return status, "", fmt.Errorf("signup response missing accessToken/user.id: %s", truncate(string(body), 300))
		}
		secondToken, secondUserID = sr.AccessToken, sr.User.ID
		return status, fmt.Sprintf("userId=%s email=%s", secondUserID, secondEmail), nil
	})

	step("plain member: primary org owner invites the second account as developer", func() (int, string, error) {
		if orgID == "" || secondUserID == "" {
			return 0, "", fmt.Errorf("skipped: no org/second account from previous step")
		}
		accessToken = primaryToken
		status, body, err := apiRequest("POST", "/v1/organizations/"+orgID+"/invitations", map[string]string{
			"email": secondEmail, "role": "developer",
		})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "invite member"); err != nil {
			return status, "", err
		}
		var inv inviteResp
		if err := json.Unmarshal(body, &inv); err != nil {
			return status, "", fmt.Errorf("parse invite response: %w", err)
		}
		if inv.Token == "" {
			return status, "", fmt.Errorf("invite response had no token: %s", truncate(string(body), 300))
		}
		secondInviteToken = inv.Token
		return status, fmt.Sprintf("invitationId=%s role=developer", inv.InvitationID), nil
	})

	step("plain member: second account accepts the invite and joins the org", func() (int, string, error) {
		if secondToken == "" || secondInviteToken == "" {
			return 0, "", fmt.Errorf("skipped: no invite/second account from previous step")
		}
		accessToken = secondToken
		status, body, err := apiRequest("POST", "/v1/invitations/accept", map[string]string{"token": secondInviteToken})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "accept invite"); err != nil {
			return status, "", err
		}
		return status, "joined org as a plain (developer) member", nil
	})

	step("plain member: create a private project owned by the second account", func() (int, string, error) {
		if orgID == "" || secondToken == "" {
			return 0, "", fmt.Errorf("skipped: no org/second account from previous step")
		}
		accessToken = secondToken
		secondProjectSlug = "smoke-plain-" + runSuffix
		status, body, err := apiRequest("POST", "/v1/organizations/"+orgID+"/projects", map[string]string{
			"name": "Smoke Plain " + runSuffix, "slug": secondProjectSlug,
		})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "create project"); err != nil {
			return status, "", err
		}
		var proj plainProjectResp
		if err := json.Unmarshal(body, &proj); err != nil {
			return status, "", fmt.Errorf("parse project response: %w", err)
		}
		if proj.Visibility != "private" {
			return status, "", fmt.Errorf("expected a new project to default to visibility=private, got %q", proj.Visibility)
		}
		if proj.OwnerID != secondUserID {
			return status, "", fmt.Errorf("expected ownerId=%s, got %q", secondUserID, proj.OwnerID)
		}
		secondProjectID = proj.ID
		return status, fmt.Sprintf("projectId=%s visibility=private ownerId=%s", secondProjectID, proj.OwnerID), nil
	})

	step("plain member: create an application in the second account's project", func() (int, string, error) {
		if orgID == "" || secondProjectID == "" {
			return 0, "", fmt.Errorf("skipped: no project from previous step")
		}
		accessToken = secondToken
		status, body, err := apiRequest("POST", "/v1/organizations/"+orgID+"/projects/"+secondProjectID+"/applications", map[string]string{
			"name": "plain-app", "slug": "plain-app-" + runSuffix, "runtimeType": "container",
		})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "create application"); err != nil {
			return status, "", err
		}
		var app applicationResp
		if err := json.Unmarshal(body, &app); err != nil {
			return status, "", fmt.Errorf("parse application response: %w", err)
		}
		secondAppID = app.ID
		return status, fmt.Sprintf("applicationId=%s", secondAppID), nil
	})

	step("plain member: create an environment on the connected cluster", func() (int, string, error) {
		if orgID == "" || clusterID == "" || secondAppID == "" {
			return 0, "", fmt.Errorf("skipped: no cluster/application from previous step")
		}
		accessToken = secondToken
		// The agent's real reconciled namespace for a project is always
		// "proj-<project-slug>" (see the primary account's flow above), not
		// whatever string an environment's own namespace field is created
		// with. Use that same convention here so the pod-wait/cleanup steps
		// below look in the namespace pods actually land in.
		secondNamespace = "proj-" + secondProjectSlug
		status, body, err := apiRequest("POST", "/v1/organizations/"+orgID+"/applications/"+secondAppID+"/environments", map[string]any{
			"name": "production", "namespace": secondNamespace, "clusterId": clusterID,
		})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "create environment"); err != nil {
			return status, "", err
		}
		var env struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			return status, "", fmt.Errorf("parse environment response: %w", err)
		}
		secondEnvID = env.ID
		return status, fmt.Sprintf("environmentId=%s namespace=%s", secondEnvID, secondNamespace), nil
	})

	step("plain member: deploy a small image into that environment", func() (int, string, error) {
		if orgID == "" || clusterID == "" || secondAppID == "" || secondEnvID == "" {
			return 0, "", fmt.Errorf("skipped: no environment from previous step")
		}
		accessToken = secondToken
		port := 80
		status, body, err := apiRequest("POST", "/v1/organizations/"+orgID+"/deployments", map[string]any{
			"applicationId": secondAppID,
			"clusterId":     clusterID,
			"environmentId": secondEnvID,
			"image":         smokeImage,
			"replicas":      1,
			"memoryLimit":   "128Mi",
			"cpuLimit":      "250m",
			"port":          port,
		})
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "create deployment"); err != nil {
			return status, "", err
		}
		var depResp createDeploymentResp
		if err := json.Unmarshal(body, &depResp); err != nil {
			return status, "", fmt.Errorf("parse deployment response: %w", err)
		}
		secondDeploymentID = depResp.Deployment.ID
		if secondDeploymentID == "" {
			return status, "", fmt.Errorf("deployment response had no deployment.id: %s", truncate(string(body), 300))
		}
		return status, fmt.Sprintf("deploymentId=%s namespace=%s", secondDeploymentID, secondNamespace), nil
	})

	step("plain member: wait up to 2 minutes for a Running pod", func() (int, string, error) {
		if orgID == "" || clusterID == "" || secondDeploymentID == "" {
			return 0, "", fmt.Errorf("skipped: no deployment from previous step")
		}
		accessToken = secondToken
		pod, err := waitForRunningPod(orgID, clusterID, secondNamespace)
		if err != nil {
			return 0, "", err
		}
		secondRunningPod = pod
		return 200, fmt.Sprintf("pod %s Running in %s", pod, secondNamespace), nil
	})

	step("plain member: can see its own pods and real pod logs", func() (int, string, error) {
		if secondRunningPod == "" {
			return 0, "", fmt.Errorf("skipped: no Running pod from previous step")
		}
		accessToken = secondToken
		status, body, err := apiRequest("GET", "/v1/organizations/"+orgID+"/clusters/"+clusterID+"/pods", nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "pod status"); err != nil {
			return status, "", err
		}
		var lr podListResp
		if err := json.Unmarshal(body, &lr); err != nil {
			return status, "", err
		}
		found := false
		for _, p := range lr.Items {
			if p.Name == secondRunningPod && p.Namespace == secondNamespace {
				found = true
			}
		}
		if !found {
			return status, "", fmt.Errorf("pod %s no longer present in namespace %s", secondRunningPod, secondNamespace)
		}
		out, err := kubectl("logs", "-n", secondNamespace, secondRunningPod)
		if err != nil {
			return status, "", err
		}
		trimmed := strings.TrimSpace(out)
		if trimmed == "" {
			return status, "", fmt.Errorf("pod logs were empty")
		}
		return status, fmt.Sprintf("%d bytes of real log output, e.g. %q", len(trimmed), truncate(firstLine(trimmed), 80)), nil
	})

	step("plain member: cannot see the primary account's private project", func() (int, string, error) {
		if orgID == "" || primaryProjectID == "" {
			return 0, "", fmt.Errorf("skipped: no primary project to check against")
		}
		accessToken = secondToken
		status, body, err := apiRequest("GET", "/v1/organizations/"+orgID+"/projects/"+primaryProjectID, nil)
		if err != nil {
			return 0, "", err
		}
		if status != 404 && status != 403 {
			return status, "", fmt.Errorf("expected 404/403 reading another member's private project, got %d: %s", status, truncate(string(body), 300))
		}
		return status, fmt.Sprintf("GET private project correctly returned %d", status), nil
	})

	step("plain member: primary account's private project is absent from its project list", func() (int, string, error) {
		if orgID == "" || primaryProjectID == "" {
			return 0, "", fmt.Errorf("skipped: no primary project to check against")
		}
		accessToken = secondToken
		status, body, err := apiRequest("GET", "/v1/organizations/"+orgID+"/projects", nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "list projects"); err != nil {
			return status, "", err
		}
		var lr struct {
			Items []plainProjectResp `json:"items"`
		}
		if err := json.Unmarshal(body, &lr); err != nil {
			return status, "", fmt.Errorf("parse projects list: %w", err)
		}
		for _, p := range lr.Items {
			if p.ID == primaryProjectID {
				return status, "", fmt.Errorf("primary account's private project %s unexpectedly visible in second account's project list (%d items)", primaryProjectID, len(lr.Items))
			}
		}
		return status, fmt.Sprintf("%d projects visible, primary's private project correctly absent", len(lr.Items)), nil
	})

	step("plain member: cannot edit the primary account's private project", func() (int, string, error) {
		if orgID == "" || primaryProjectID == "" {
			return 0, "", fmt.Errorf("skipped: no primary project to check against")
		}
		accessToken = secondToken
		status, body, err := apiRequest("PATCH", "/v1/organizations/"+orgID+"/projects/"+primaryProjectID, map[string]string{
			"name": "hijacked-by-second-account",
		})
		if err != nil {
			return 0, "", err
		}
		if status != 404 && status != 403 {
			return status, "", fmt.Errorf("expected 404/403 editing another member's private project, got %d: %s", status, truncate(string(body), 300))
		}
		return status, fmt.Sprintf("PATCH private project correctly returned %d", status), nil
	})

	step("plain member: cannot delete the primary account's private project", func() (int, string, error) {
		if orgID == "" || primaryProjectID == "" {
			return 0, "", fmt.Errorf("skipped: no primary project to check against")
		}
		accessToken = secondToken
		status, body, err := apiRequest("DELETE", "/v1/organizations/"+orgID+"/projects/"+primaryProjectID, nil)
		if err != nil {
			return 0, "", err
		}
		if status != 404 && status != 403 {
			return status, "", fmt.Errorf("expected 404/403 deleting another member's private project, got %d: %s", status, truncate(string(body), 300))
		}
		return status, fmt.Sprintf("DELETE private project correctly returned %d, project still exists", status), nil
	})

	// --- cleanup: everything this block created, in dependency order, best
	// effort regardless of which steps above passed or failed.

	step("plain member cleanup: delete the deployment and confirm pods removed", func() (int, string, error) {
		if secondDeploymentID == "" {
			return 0, "", fmt.Errorf("skipped: no deployment was created")
		}
		accessToken = secondToken
		status, body, err := apiRequest("DELETE", "/v1/organizations/"+orgID+"/deployments/"+secondDeploymentID, nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "delete deployment"); err != nil {
			return status, "", err
		}
		deadline := time.Now().Add(60 * time.Second)
		for time.Now().Before(deadline) {
			out, kerr := kubectl("get", "pods", "-n", secondNamespace, "--no-headers", "--ignore-not-found")
			if kerr == nil && countNonEmptyLines(out) == 0 {
				_, _ = kubectl("delete", "namespace", secondNamespace, "--ignore-not-found", "--wait=false")
				return status, "pods and namespace " + secondNamespace + " removed", nil
			}
			time.Sleep(3 * time.Second)
		}
		out, _ := kubectl("get", "pods", "-n", secondNamespace, "--no-headers", "--ignore-not-found")
		return status, "", fmt.Errorf("pods still present in %s 60s after delete:\n%s", secondNamespace, out)
	})

	step("plain member cleanup: delete the environment", func() (int, string, error) {
		if secondEnvID == "" {
			return 0, "", fmt.Errorf("skipped: no environment was created")
		}
		accessToken = secondToken
		status, body, err := apiRequest("DELETE", "/v1/organizations/"+orgID+"/environments/"+secondEnvID, nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "delete environment"); err != nil {
			return status, "", err
		}
		return status, "environment deleted", nil
	})

	step("plain member cleanup: delete the application", func() (int, string, error) {
		if secondAppID == "" {
			return 0, "", fmt.Errorf("skipped: no application was created")
		}
		accessToken = secondToken
		status, body, err := apiRequest("DELETE", "/v1/organizations/"+orgID+"/applications/"+secondAppID, nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "delete application"); err != nil {
			return status, "", err
		}
		return status, "application deleted", nil
	})

	step("plain member cleanup: delete the second account's private project", func() (int, string, error) {
		if secondProjectID == "" {
			return 0, "", fmt.Errorf("skipped: no project was created")
		}
		accessToken = secondToken
		status, body, err := apiRequest("DELETE", "/v1/organizations/"+orgID+"/projects/"+secondProjectID, nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "delete project"); err != nil {
			return status, "", err
		}
		return status, "project deleted", nil
	})

	step("plain member cleanup: primary removes the second account from the org", func() (int, string, error) {
		if secondUserID == "" {
			return 0, "", fmt.Errorf("skipped: no second account was created")
		}
		accessToken = primaryToken
		status, body, err := apiRequest("DELETE", "/v1/organizations/"+orgID+"/members/"+secondUserID, nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "remove member"); err != nil {
			return status, "", err
		}
		return status, "second account removed from org " + orgID, nil
	})

	step("plain member cleanup: primary account's smoke project is deleted", func() (int, string, error) {
		if primaryProjectID == "" {
			return 0, "", fmt.Errorf("skipped: no primary project to clean up")
		}
		accessToken = primaryToken
		status, body, err := apiRequest("DELETE", "/v1/organizations/"+orgID+"/projects/"+primaryProjectID, nil)
		if err != nil {
			return 0, "", err
		}
		if err := expect2xx(status, body, "delete primary project"); err != nil {
			return status, "", err
		}
		return status, "primary project " + primaryProjectID + " deleted", nil
	})
}

// findDuplicateSeries scans Prometheus text-format /metrics output and
// returns every metric+label-set line (sans value/timestamp) that appears
// more than once, which indicates duplicate series being exposed.
func findDuplicateSeries(body string) []string {
	seen := map[string]int{}
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// A metric line is "name{labels} value" or "name value". Strip the
		// trailing value/timestamp, keep "name{labels}" as the series key.
		lastSpace := strings.LastIndexByte(line, ' ')
		key := line
		if lastSpace > 0 {
			key = line[:lastSpace]
		}
		seen[key]++
	}
	var dupes []string
	for key, count := range seen {
		if count > 1 {
			dupes = append(dupes, fmt.Sprintf("%s (x%d)", key, count))
		}
	}
	return dupes
}
