package reconciler

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"log/slog"

	"github.com/bdsplatform/platform/agents/platform-agent/internal/controlplane"
	"github.com/bdsplatform/platform/agents/platform-agent/internal/k8s"
)

// ----------------------------------------------------------------------------
// Fake Deployment Client
// ----------------------------------------------------------------------------

type fakeDeploymentClient struct {
	mu               sync.RWMutex
	deployments      []controlplane.DesiredDeployment
	reportedStatuses map[string]controlplane.DeploymentStatusRequest
	reportedProgress map[string][]controlplane.DeploymentProgressRequest
	getError         error
	reportError      error
	progressError    error
}

func newFakeDeploymentClient() *fakeDeploymentClient {
	return &fakeDeploymentClient{
		reportedStatuses: make(map[string]controlplane.DeploymentStatusRequest),
		reportedProgress: make(map[string][]controlplane.DeploymentProgressRequest),
	}
}

func (c *fakeDeploymentClient) GetDesiredState(ctx context.Context, creds controlplane.AgentCredentials) ([]controlplane.DesiredDeployment, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.getError != nil {
		return nil, c.getError
	}
	for i := range c.deployments {
		if c.deployments[i].ProjectSlug == "" && c.deployments[i].ProjectID == "" {
			c.deployments[i].ProjectSlug = "project-1"
		}
	}
	return append([]controlplane.DesiredDeployment(nil), c.deployments...), nil
}

func (c *fakeDeploymentClient) ReportDeploymentStatusWithCreds(ctx context.Context, creds controlplane.AgentCredentials, deploymentID, releaseID string, req controlplane.DeploymentStatusRequest) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reportError != nil {
		return c.reportError
	}
	c.reportedStatuses[releaseID] = req
	return nil
}

func (c *fakeDeploymentClient) ReportDeploymentProgressWithCreds(ctx context.Context, creds controlplane.AgentCredentials, deploymentID, releaseID string, req controlplane.DeploymentProgressRequest) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.progressError != nil {
		return c.progressError
	}
	c.reportedProgress[releaseID] = append(c.reportedProgress[releaseID], req)
	return nil
}

func (c *fakeDeploymentClient) lastProgress(releaseID string) (controlplane.DeploymentProgressRequest, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	reqs := c.reportedProgress[releaseID]
	if len(reqs) == 0 {
		return controlplane.DeploymentProgressRequest{}, false
	}
	return reqs[len(reqs)-1], true
}

func (c *fakeDeploymentClient) status(releaseID string) (controlplane.DeploymentStatusRequest, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	req, ok := c.reportedStatuses[releaseID]
	return req, ok
}

// ----------------------------------------------------------------------------
// Fake Resource Manager
// ----------------------------------------------------------------------------

type fakeResourceManager struct {
	mu                sync.RWMutex
	deployments       map[string]*k8s.DeploymentStatus
	appliedSpecs      map[string]k8s.DeploymentSpec // keyed by deployment ID for uniqueness
	namespaces        map[string]bool
	legacyDeployments map[string]bool
	applyError        error
	deleteError       error

	// Per-deployment-ID apply errors/call counts, for tests that need one
	// deployment to keep failing while others succeed, and for asserting
	// that backoff actually skips (rather than retries) an apply call.
	applyDeploymentErrors    map[string]error
	applyDeploymentCallCount map[string]int
	applyServiceErrors       map[string]error
	applyServiceCallCount    map[string]int

	// ConfigMap state.
	configMaps        map[string]k8s.ConfigMapSpec // applied configmaps by name
	managedConfigMaps map[string]bool              // names considered "managed" in the cluster
	deletedConfigMaps []string
	configMapApplyErr error

	// PVC state.
	pvcs        map[string]k8s.PVCSpec // applied pvcs by name
	managedPVCs map[string]bool        // names considered "managed" in the cluster
	deletedPVCs []string
	pvcApplyErr error
	// pvcImmutable, when it contains a name, forces ApplyPVC to report an
	// immutable-change skip for that PVC.
	pvcImmutable map[string]bool

	// Ingress state.
	ingresses        map[string]k8s.IngressSpec // applied ingresses by name
	managedIngresses map[string]bool            // names considered "managed" in the cluster
	deletedIngresses []string
	ingressApplyErr  error

	// Pod health keyed by application slug (as passed to GetPodHealth).
	podHealth      map[string]*k8s.PodHealth
	podHealthError error
}

func newFakeResourceManager() *fakeResourceManager {
	return &fakeResourceManager{
		deployments:              make(map[string]*k8s.DeploymentStatus),
		appliedSpecs:             make(map[string]k8s.DeploymentSpec),
		namespaces:               make(map[string]bool),
		legacyDeployments:        make(map[string]bool),
		applyDeploymentErrors:    make(map[string]error),
		applyDeploymentCallCount: make(map[string]int),
		applyServiceErrors:       make(map[string]error),
		applyServiceCallCount:    make(map[string]int),
		configMaps:        make(map[string]k8s.ConfigMapSpec),
		managedConfigMaps: make(map[string]bool),
		pvcs:              make(map[string]k8s.PVCSpec),
		managedPVCs:       make(map[string]bool),
		pvcImmutable:      make(map[string]bool),
		ingresses:         make(map[string]k8s.IngressSpec),
		managedIngresses:  make(map[string]bool),
	}
}

func (m *fakeResourceManager) HasLegacyDeployment(_ context.Context, name string) (bool, error) {
	return m.legacyDeployments[name], nil
}

func (m *fakeResourceManager) EnsureNamespace(_ context.Context, namespace string) error {
	if namespace == "" || namespace == "platform-agent" {
		return assert.AnError
	}
	m.namespaces[namespace] = true
	return nil
}

func (m *fakeResourceManager) ApplyIngress(ctx context.Context, spec k8s.IngressSpec) (*k8s.ApplyResult, error) {
	if m.ingressApplyErr != nil {
		return nil, m.ingressApplyErr
	}
	existing, found := m.ingresses[spec.Name]
	m.ingresses[spec.Name] = spec
	m.managedIngresses[spec.Name] = true
	if !found {
		return &k8s.ApplyResult{Created: true}, nil
	}
	if !reflect.DeepEqual(existing, spec) {
		return &k8s.ApplyResult{Updated: true}, nil
	}
	return &k8s.ApplyResult{NoOp: true}, nil
}

func (m *fakeResourceManager) DeleteIngress(ctx context.Context, name string) error {
	if m.deleteError != nil {
		return m.deleteError
	}
	_, resourceName, found := strings.Cut(name, "/")
	if found {
		name = resourceName
	}
	delete(m.ingresses, name)
	delete(m.managedIngresses, name)
	m.deletedIngresses = append(m.deletedIngresses, name)
	return nil
}

func (m *fakeResourceManager) ListManagedIngresses(ctx context.Context) ([]string, error) {
	names := make([]string, 0, len(m.managedIngresses))
	for name := range m.managedIngresses {
		spec := m.ingresses[name]
		names = append(names, k8s.ResourceKey(spec.Namespace, name))
	}
	return names, nil
}

func (m *fakeResourceManager) ApplyPVC(ctx context.Context, spec k8s.PVCSpec) (*k8s.ApplyResult, error) {
	if m.pvcApplyErr != nil {
		return nil, m.pvcApplyErr
	}
	if m.pvcImmutable[spec.Name] {
		return &k8s.ApplyResult{ImmutableSkipped: true}, nil
	}
	existing, found := m.pvcs[spec.Name]
	if !found {
		m.pvcs[spec.Name] = spec
		m.managedPVCs[spec.Name] = true
		return &k8s.ApplyResult{Created: true}, nil
	}
	// Legal drift: labels, annotations, storage expansion.
	drift := !reflect.DeepEqual(existing.Labels, spec.Labels) ||
		!reflect.DeepEqual(existing.Annotations, spec.Annotations) ||
		spec.StorageRequest.Cmp(existing.StorageRequest) > 0
	m.pvcs[spec.Name] = spec
	m.managedPVCs[spec.Name] = true
	if drift {
		return &k8s.ApplyResult{Updated: true}, nil
	}
	return &k8s.ApplyResult{NoOp: true}, nil
}

func (m *fakeResourceManager) DeletePVC(ctx context.Context, name string) error {
	if m.deleteError != nil {
		return m.deleteError
	}
	_, resourceName, found := strings.Cut(name, "/")
	if found {
		name = resourceName
	}
	delete(m.pvcs, name)
	delete(m.managedPVCs, name)
	m.deletedPVCs = append(m.deletedPVCs, name)
	return nil
}

func (m *fakeResourceManager) ListManagedPVCs(ctx context.Context) ([]string, error) {
	names := make([]string, 0, len(m.managedPVCs))
	for name := range m.managedPVCs {
		spec := m.pvcs[name]
		names = append(names, k8s.ResourceKey(spec.Namespace, name))
	}
	return names, nil
}

func (m *fakeResourceManager) ApplyConfigMap(ctx context.Context, spec k8s.ConfigMapSpec) (*k8s.ApplyResult, error) {
	if m.configMapApplyErr != nil {
		return nil, m.configMapApplyErr
	}
	existing, found := m.configMaps[spec.Name]
	m.configMaps[spec.Name] = spec
	m.managedConfigMaps[spec.Name] = true
	if !found {
		return &k8s.ApplyResult{Created: true}, nil
	}
	// Detect drift on the reconcilable surface.
	if !reflect.DeepEqual(existing.Data, spec.Data) ||
		!reflect.DeepEqual(existing.BinaryData, spec.BinaryData) ||
		!reflect.DeepEqual(existing.Labels, spec.Labels) ||
		!reflect.DeepEqual(existing.Annotations, spec.Annotations) {
		return &k8s.ApplyResult{Updated: true}, nil
	}
	return &k8s.ApplyResult{NoOp: true}, nil
}

func (m *fakeResourceManager) DeleteConfigMap(ctx context.Context, name string) error {
	if m.deleteError != nil {
		return m.deleteError
	}
	_, resourceName, found := strings.Cut(name, "/")
	if found {
		name = resourceName
	}
	delete(m.configMaps, name)
	delete(m.managedConfigMaps, name)
	m.deletedConfigMaps = append(m.deletedConfigMaps, name)
	return nil
}

func (m *fakeResourceManager) ListManagedConfigMaps(ctx context.Context) ([]string, error) {
	names := make([]string, 0, len(m.managedConfigMaps))
	for name := range m.managedConfigMaps {
		spec := m.configMaps[name]
		names = append(names, k8s.ResourceKey(spec.Namespace, name))
	}
	return names, nil
}

func (m *fakeResourceManager) ApplyDeployment(ctx context.Context, spec k8s.DeploymentSpec) (*k8s.ApplyResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.applyDeploymentCallCount[spec.DeploymentID]++
	if m.applyError != nil {
		return nil, m.applyError
	}
	if err := m.applyDeploymentErrors[spec.DeploymentID]; err != nil {
		return nil, err
	}
	// Track unique applied specs by deployment ID (idempotent like real K8s)
	m.appliedSpecs[spec.DeploymentID] = spec

	name := spec.ResourceName()
	existing, found := m.deployments[name]
	if !found {
		m.deployments[name] = &k8s.DeploymentStatus{
			Name:      name,
			Revision:  strconv.Itoa(spec.Revision),
			ReleaseID: spec.ReleaseID,
		}
		return &k8s.ApplyResult{Created: true}, nil
	}

	if existing.Revision != strconv.Itoa(spec.Revision) {
		existing.Revision = strconv.Itoa(spec.Revision)
		existing.ReleaseID = spec.ReleaseID
		return &k8s.ApplyResult{Updated: true}, nil
	}

	return &k8s.ApplyResult{NoOp: true}, nil
}

func (m *fakeResourceManager) ApplyService(ctx context.Context, spec k8s.DeploymentSpec) (*k8s.ApplyResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.applyServiceCallCount[spec.DeploymentID]++
	if err := m.applyServiceErrors[spec.DeploymentID]; err != nil {
		return nil, err
	}
	return &k8s.ApplyResult{NoOp: true}, nil
}

func (m *fakeResourceManager) deploymentApplyCalls(deploymentID string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.applyDeploymentCallCount[deploymentID]
}

func (m *fakeResourceManager) serviceApplyCalls(deploymentID string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.applyServiceCallCount[deploymentID]
}

func (m *fakeResourceManager) GetPodHealth(ctx context.Context, _ string, appSlug string) (*k8s.PodHealth, error) {
	if m.podHealthError != nil {
		return nil, m.podHealthError
	}
	if m.podHealth != nil {
		if ph, ok := m.podHealth[appSlug]; ok {
			return ph, nil
		}
	}
	return &k8s.PodHealth{}, nil
}

func (m *fakeResourceManager) GetDeploymentStatus(ctx context.Context, _ string, name string) (*k8s.DeploymentStatus, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	status, ok := m.deployments[name]
	if !ok {
		return nil, nil
	}
	cp := *status
	return &cp, nil
}

func (m *fakeResourceManager) DeleteDeployment(ctx context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.deleteError != nil {
		return m.deleteError
	}
	_, resourceName, found := strings.Cut(name, "/")
	if found {
		name = resourceName
	}
	delete(m.deployments, name)
	return nil
}

func (m *fakeResourceManager) ListManagedDeployments(ctx context.Context) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var names []string
	for name := range m.deployments {
		namespace := ""
		for _, spec := range m.appliedSpecs {
			if spec.ResourceName() == name {
				namespace = spec.Namespace
				break
			}
		}
		if namespace == "" {
			names = append(names, name)
		} else {
			names = append(names, k8s.ResourceKey(namespace, name))
		}
	}
	return names, nil
}

// MarkReady marks a deployment as ready.
func (m *fakeResourceManager) MarkReady(name string, replicas int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if status, ok := m.deployments[name]; ok {
		status.Ready = true
		status.ReadyReplicas = replicas
		status.UpdatedReplicas = replicas
		status.AvailableReplicas = replicas
	}
}

// MarkFailed marks a deployment as failed.
func (m *fakeResourceManager) MarkFailed(name string, reason, message string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if status, ok := m.deployments[name]; ok {
		status.Failed = true
		status.FailureReason = reason
		status.FailureMessage = message
	}
}

// ----------------------------------------------------------------------------
// Tests
// ----------------------------------------------------------------------------

func testConfig(t *testing.T) Config {
	return Config{
		Interval:               100 * time.Millisecond,
		StateFile:              filepath.Join(t.TempDir(), "state.json"),
		Namespace:              "platform-agent",
		ManagedNamespacePrefix: "proj-",
		AgentCredentials: controlplane.AgentCredentials{
			ClusterID: "cluster-1",
			AgentID:   "agent-1",
		},
	}
}

func TestReconciler_AppliesNewDeployment(t *testing.T) {
	client := newFakeDeploymentClient()
	manager := newFakeResourceManager()

	client.deployments = []controlplane.DesiredDeployment{
		{
			DeploymentID:    "dep-1",
			ReleaseID:       "rel-1",
			ApplicationName: "My App",
			ApplicationSlug: "my-app",
			Image:           "nginx:1.25",
			Replicas:        3,
			Revision:        1,
			Status:          "pending",
		},
	}

	cfg := testConfig(t)
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rec := New(client, manager, cfg, log)

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	// Run reconciler (will timeout after 500ms).
	_ = rec.Run(ctx)

	// Verify deployment was applied.
	assert.Len(t, manager.appliedSpecs, 1)
	spec := manager.appliedSpecs["dep-1"]
	assert.Equal(t, "my-app", spec.ResourceName())
	assert.Equal(t, "nginx:1.25", spec.Image)
	assert.Equal(t, int32(3), spec.Replicas)
}

func TestReconciler_IsolatesProjectsAndNeverUsesAgentNamespace(t *testing.T) {
	client := newFakeDeploymentClient()
	manager := newFakeResourceManager()
	client.deployments = []controlplane.DesiredDeployment{
		{
			DeploymentID:    "dep-1",
			ReleaseID:       "rel-1",
			ProjectID:       "project-id-1",
			ProjectSlug:     "payments",
			ApplicationName: "API",
			ApplicationSlug: "api",
			Image:           "nginx:1.25",
			Replicas:        1,
			Revision:        1,
			Status:          "pending",
		},
		{
			DeploymentID:    "dep-2",
			ReleaseID:       "rel-2",
			ProjectID:       "project-id-2",
			ProjectSlug:     "analytics",
			ApplicationName: "Worker",
			ApplicationSlug: "worker",
			Image:           "nginx:1.25",
			Replicas:        1,
			Revision:        1,
			Status:          "pending",
		},
	}

	rec := New(client, manager, testConfig(t), slog.Default())
	rec.reconcile(context.Background())

	assert.Equal(t, "proj-payments", manager.appliedSpecs["dep-1"].Namespace)
	assert.Equal(t, "proj-analytics", manager.appliedSpecs["dep-2"].Namespace)
	assert.True(t, manager.namespaces["proj-payments"])
	assert.True(t, manager.namespaces["proj-analytics"])
	assert.False(t, manager.namespaces["platform-agent"])
}

func TestReconciler_LeavesLegacyAgentNamespaceWorkloadUntouched(t *testing.T) {
	client := newFakeDeploymentClient()
	manager := newFakeResourceManager()
	manager.legacyDeployments["sample"] = true
	client.deployments = []controlplane.DesiredDeployment{{
		DeploymentID:    "dep-sample",
		ReleaseID:       "rel-sample",
		ProjectSlug:     "demo",
		ApplicationName: "Sample",
		ApplicationSlug: "sample",
		Image:           "nginx:latest",
		Replicas:        1,
		Revision:        1,
		Status:          "pending",
	}}

	rec := New(client, manager, testConfig(t), slog.Default())
	rec.reconcile(context.Background())

	assert.Empty(t, manager.appliedSpecs)
	assert.Empty(t, manager.namespaces)
	assert.True(t, manager.legacyDeployments["sample"])
}

func TestReconciler_UpdatesExistingDeployment(t *testing.T) {
	client := newFakeDeploymentClient()
	manager := newFakeResourceManager()

	// Pre-populate existing deployment.
	manager.deployments["my-app"] = &k8s.DeploymentStatus{
		Name:     "my-app",
		Revision: "1",
	}

	client.deployments = []controlplane.DesiredDeployment{
		{
			DeploymentID:    "dep-1",
			ReleaseID:       "rel-2",
			ApplicationName: "My App",
			ApplicationSlug: "my-app",
			Image:           "nginx:1.26", // Updated image
			Replicas:        5,            // Updated replicas
			Revision:        2,            // New revision
			Status:          "pending",
		},
	}

	cfg := testConfig(t)
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rec := New(client, manager, cfg, log)

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	_ = rec.Run(ctx)

	// Verify deployment was updated.
	assert.Len(t, manager.appliedSpecs, 1)
	spec := manager.appliedSpecs["dep-1"]
	assert.Equal(t, "nginx:1.26", spec.Image)
	assert.Equal(t, int32(5), spec.Replicas)
	assert.Equal(t, 2, spec.Revision)
}

func TestReconciler_ReportsSuccessStatus(t *testing.T) {
	client := newFakeDeploymentClient()
	manager := newFakeResourceManager()

	client.deployments = []controlplane.DesiredDeployment{
		{
			DeploymentID:    "dep-1",
			ReleaseID:       "rel-1",
			ApplicationName: "My App",
			ApplicationSlug: "my-app",
			Image:           "nginx:1.25",
			Replicas:        3,
			Revision:        1,
			Status:          "pending",
		},
	}

	cfg := testConfig(t)
	cfg.Interval = 50 * time.Millisecond
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rec := New(client, manager, cfg, log)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Run initial reconciliation.
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = rec.Run(ctx)
	}()

	// Wait for initial apply.
	time.Sleep(100 * time.Millisecond)

	// Mark deployment as ready.
	manager.MarkReady("my-app", 3)

	// Wait for next reconciliation cycle.
	time.Sleep(100 * time.Millisecond)

	cancel()
	<-done

	// Verify success was reported.
	status, ok := client.status("rel-1")
	require.True(t, ok)
	assert.Equal(t, "succeeded", status.Status)
}

func TestReconciler_ReportsFailureStatus(t *testing.T) {
	client := newFakeDeploymentClient()
	manager := newFakeResourceManager()

	client.deployments = []controlplane.DesiredDeployment{
		{
			DeploymentID:    "dep-1",
			ReleaseID:       "rel-1",
			ApplicationName: "My App",
			ApplicationSlug: "my-app",
			Image:           "nginx:1.25",
			Replicas:        3,
			Revision:        1,
			Status:          "pending",
		},
	}

	cfg := testConfig(t)
	cfg.Interval = 50 * time.Millisecond
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rec := New(client, manager, cfg, log)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = rec.Run(ctx)
	}()

	time.Sleep(100 * time.Millisecond)

	// Mark deployment as failed.
	manager.MarkFailed("my-app", "ImagePullBackOff", "Failed to pull image")

	time.Sleep(100 * time.Millisecond)

	cancel()
	<-done

	// Verify failure was reported.
	status, ok := client.status("rel-1")
	require.True(t, ok)
	assert.Equal(t, "failed", status.Status)
}

// TestReconciler_FailingDeploymentDoesNotBlockOthers is a regression test:
// one deployment whose apply permanently fails (e.g. the real
// "kaniko-source-proof" invalid-label bug) must not prevent any other
// desired deployment from being reconciled in the same cycle.
func TestReconciler_FailingDeploymentDoesNotBlockOthers(t *testing.T) {
	client := newFakeDeploymentClient()
	manager := newFakeResourceManager()
	manager.applyDeploymentErrors["dep-broken"] = assert.AnError

	client.deployments = []controlplane.DesiredDeployment{
		{
			DeploymentID:    "dep-broken",
			ReleaseID:       "rel-broken",
			ApplicationName: "Kaniko Source Proof",
			ApplicationSlug: "kaniko-source-proof",
			Image:           "kaniko:latest",
			Replicas:        1,
			Revision:        1,
		},
		{
			DeploymentID:    "dep-healthy",
			ReleaseID:       "rel-healthy",
			ApplicationName: "Healthy App",
			ApplicationSlug: "healthy-app",
			Image:           "nginx:1.25",
			Replicas:        1,
			Revision:        1,
		},
	}

	cfg := testConfig(t)
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rec := New(client, manager, cfg, log)

	rec.reconcile(context.Background())

	// The broken deployment's own failure was attempted and reported...
	assert.Equal(t, 1, manager.deploymentApplyCalls("dep-broken"))
	status, ok := client.status("rel-broken")
	require.True(t, ok, "broken deployment's failure must be reported as status")
	assert.Equal(t, controlplane.StatusFailed, status.Status)

	// ...but the healthy deployment, reconciled in the very same cycle, was
	// still applied — it was not blocked, delayed, or skipped.
	assert.Equal(t, 1, manager.deploymentApplyCalls("dep-healthy"))
	_, applied := manager.appliedSpecs["dep-healthy"]
	assert.True(t, applied, "healthy deployment must be applied even though dep-broken failed in the same cycle")
}

// TestReconciler_ServiceApplyFailureReportsStatusAndBacksOff is a regression
// test for the real bug report: a Service that permanently fails to apply
// (invalid label value) must (1) be reported to the control plane as a real
// Failed deployment status, not just logged, and (2) back off exponentially
// instead of being retried — and warned about — on every single reconcile
// tick forever.
func TestReconciler_ServiceApplyFailureReportsStatusAndBacksOff(t *testing.T) {
	client := newFakeDeploymentClient()
	manager := newFakeResourceManager()
	manager.applyServiceErrors["dep-1"] = fmt.Errorf(
		`create service "kaniko-source-proof" is invalid: metadata.labels: Invalid value "Kaniko Source Proof"`)

	client.deployments = []controlplane.DesiredDeployment{
		{
			DeploymentID:    "dep-1",
			ReleaseID:       "rel-1",
			ApplicationName: "Kaniko Source Proof",
			ApplicationSlug: "kaniko-source-proof",
			Image:           "kaniko:latest",
			Port:            intPtr(8080),
			Replicas:        1,
			Revision:        1,
		},
	}

	cfg := testConfig(t)
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rec := New(client, manager, cfg, log)

	// Tick 1: the Service apply is attempted, fails, and the failure is
	// reported as the deployment's status.
	rec.reconcile(context.Background())
	assert.Equal(t, 1, manager.serviceApplyCalls("dep-1"), "first tick must attempt the Service apply")
	status, ok := client.status("rel-1")
	require.True(t, ok, "Service apply failure must be reported as deployment status")
	assert.Equal(t, controlplane.StatusFailed, status.Status)
	require.NotNil(t, status.ErrorMessage)
	assert.Contains(t, *status.ErrorMessage, "Kaniko Source Proof")
	t.Logf("reported status after Service failure: status=%q error=%q", status.Status, *status.ErrorMessage)

	// Ticks 2 and 3, immediately after: backoff must skip the retry
	// entirely — no new ApplyService call — so the failure is not
	// re-attempted (and not re-logged) on every single tick.
	rec.reconcile(context.Background())
	rec.reconcile(context.Background())
	assert.Equal(t, 1, manager.serviceApplyCalls("dep-1"),
		"ApplyService must not be called again while backing off")

	// Force the backoff window to have elapsed, as if real time had passed,
	// and verify the retry actually happens (the mechanism is a genuine
	// retry-with-backoff, not a permanent circuit breaker).
	key := applyKey("service", "dep-1")
	rec.stateMu.Lock()
	rec.state.ApplyBackoffs[key].NextAttempt = time.Now().Add(-time.Second)
	rec.stateMu.Unlock()

	rec.reconcile(context.Background())
	assert.Equal(t, 2, manager.serviceApplyCalls("dep-1"), "once backoff elapses, the apply must be retried")

	failures := func() int {
		rec.stateMu.RLock()
		defer rec.stateMu.RUnlock()
		return rec.state.ApplyBackoffs[key].Failures
	}()
	t.Logf("consecutive Service apply failures recorded: %d, next backoff: %s", failures, nextApplyBackoff(failures))
	assert.Equal(t, 2, failures)
}

func TestReconciler_DeletesOrphanedDeployments(t *testing.T) {
	client := newFakeDeploymentClient()
	manager := newFakeResourceManager()

	// Pre-populate an orphaned deployment.
	manager.deployments["orphaned-app"] = &k8s.DeploymentStatus{
		Name: "orphaned-app",
	}

	// No desired deployments.
	client.deployments = []controlplane.DesiredDeployment{}

	cfg := testConfig(t)
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rec := New(client, manager, cfg, log)

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	_ = rec.Run(ctx)

	// Verify orphaned deployment was deleted.
	assert.Empty(t, manager.deployments)
}

func TestReconciler_SkipsDeletedDeployments(t *testing.T) {
	client := newFakeDeploymentClient()
	manager := newFakeResourceManager()

	client.deployments = []controlplane.DesiredDeployment{
		{
			DeploymentID:    "dep-1",
			ReleaseID:       "rel-1",
			ApplicationName: "My App",
			ApplicationSlug: "my-app",
			Image:           "nginx:1.25",
			Replicas:        3,
			Revision:        1,
			Status:          "deleted", // Marked as deleted
		},
	}

	cfg := testConfig(t)
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rec := New(client, manager, cfg, log)

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	_ = rec.Run(ctx)

	// Verify no deployments were created.
	assert.Empty(t, manager.appliedSpecs)
}

func TestReconciler_Idempotent(t *testing.T) {
	client := newFakeDeploymentClient()
	manager := newFakeResourceManager()

	client.deployments = []controlplane.DesiredDeployment{
		{
			DeploymentID:    "dep-1",
			ReleaseID:       "rel-1",
			ApplicationName: "My App",
			ApplicationSlug: "my-app",
			Image:           "nginx:1.25",
			Replicas:        3,
			Revision:        1,
			Status:          "pending",
		},
	}

	cfg := testConfig(t)
	cfg.Interval = 50 * time.Millisecond
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rec := New(client, manager, cfg, log)

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	_ = rec.Run(ctx)

	// Multiple reconciliation cycles should not duplicate resources.
	// The first apply creates, subsequent ones should be no-ops.
	assert.Len(t, manager.deployments, 1)
}

func TestReconciler_PersistsState(t *testing.T) {
	client := newFakeDeploymentClient()
	manager := newFakeResourceManager()

	client.deployments = []controlplane.DesiredDeployment{
		{
			DeploymentID:    "dep-1",
			ReleaseID:       "rel-1",
			ApplicationName: "My App",
			ApplicationSlug: "my-app",
			Image:           "nginx:1.25",
			Replicas:        3,
			Revision:        1,
			Status:          "pending",
		},
	}

	stateFile := filepath.Join(t.TempDir(), "state.json")
	cfg := testConfig(t)
	cfg.StateFile = stateFile

	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rec := New(client, manager, cfg, log)

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	// Mark ready so state gets updated.
	manager.MarkReady("my-app", 3)

	_ = rec.Run(ctx)

	// Verify state file was created.
	_, err := os.Stat(stateFile)
	assert.NoError(t, err)

	// Verify state was saved.
	state := rec.State()
	assert.Equal(t, 1, state.AppliedRevisions["dep-1"])
}

func TestReconciler_HandlesAPIError(t *testing.T) {
	client := newFakeDeploymentClient()
	manager := newFakeResourceManager()

	client.getError = &controlplane.APIError{StatusCode: 500, Message: "internal error"}

	cfg := testConfig(t)
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rec := New(client, manager, cfg, log)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	// Should not panic on API error.
	_ = rec.Run(ctx)

	// No deployments should be applied.
	assert.Empty(t, manager.appliedSpecs)
}

func TestReconciler_ResourceSpecConversion(t *testing.T) {
	desired := controlplane.DesiredDeployment{
		DeploymentID:    "dep-1",
		ReleaseID:       "rel-1",
		ApplicationName: "My App",
		ApplicationSlug: "my-app",
		Image:           "nginx:1.25",
		Replicas:        3,
		Port:            intPtr(8080),
		EnvVars: []controlplane.EnvVar{
			{Name: "FOO", Value: "bar"},
			{Name: "BAZ", Value: "qux"},
		},
		ResourceRequests: &controlplane.ResourceSpec{
			CPU:    "100m",
			Memory: "128Mi",
		},
		ResourceLimits: &controlplane.ResourceSpec{
			CPU:    "500m",
			Memory: "512Mi",
		},
		Revision: 1,
		Status:   "pending",
	}

	spec := k8s.FromDesiredDeployment(desired)

	assert.Equal(t, "dep-1", spec.DeploymentID)
	assert.Equal(t, "rel-1", spec.ReleaseID)
	assert.Equal(t, "My App", spec.ApplicationName)
	assert.Equal(t, "my-app", spec.ApplicationSlug)
	assert.Equal(t, "nginx:1.25", spec.Image)
	assert.Equal(t, int32(3), spec.Replicas)
	assert.Equal(t, int32(8080), *spec.Port)
	assert.Len(t, spec.EnvVars, 2)
	assert.Equal(t, "FOO", spec.EnvVars[0].Name)
	assert.Equal(t, "bar", spec.EnvVars[0].Value)
	assert.NotNil(t, spec.Resources.Requests)
	assert.NotNil(t, spec.Resources.Limits)
}

func intPtr(i int) *int {
	return &i
}
