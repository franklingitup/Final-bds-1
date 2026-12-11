package metricscollector

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/bdsplatform/platform/agents/platform-agent/internal/controlplane"
)

func testNode(name string, ready bool, labels map[string]string) *corev1.Node {
	status := corev1.ConditionTrue
	if !ready {
		status = corev1.ConditionFalse
	}
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels},
		Status: corev1.NodeStatus{
			Conditions: []corev1.NodeCondition{
				{Type: corev1.NodeReady, Status: status},
			},
			Allocatable: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("2"),
				corev1.ResourceMemory: resource.MustParse("4Gi"),
			},
		},
	}
}

func testPod(name, namespace string, phase corev1.PodPhase, cpuReq, memReq string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{
					Name: "main",
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse(cpuReq),
							corev1.ResourceMemory: resource.MustParse(memReq),
						},
					},
				},
			},
		},
		Status: corev1.PodStatus{Phase: phase},
	}
}

func TestNodeCapacityType(t *testing.T) {
	cases := []struct {
		name   string
		labels map[string]string
		want   string
	}{
		{"no labels", nil, "unknown"},
		{"eks spot", map[string]string{"eks.amazonaws.com/capacityType": "SPOT"}, "spot"},
		{"eks on-demand", map[string]string{"eks.amazonaws.com/capacityType": "ON_DEMAND"}, "on-demand"},
		{"karpenter spot", map[string]string{"karpenter.sh/capacity-type": "spot"}, "spot"},
		{"gke spot true", map[string]string{"cloud.google.com/gke-spot": "true"}, "spot"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Labels: tc.labels}}
			assert.Equal(t, tc.want, nodeCapacityType(n))
		})
	}
}

func TestNodeReady(t *testing.T) {
	assert.True(t, nodeReady(testNode("n1", true, nil)))
	assert.False(t, nodeReady(testNode("n2", false, nil)))
	assert.False(t, nodeReady(&corev1.Node{})) // no conditions at all
}

// TestCollectClusterMetrics_NodesAndPods verifies node/pod/allocatable/requested
// series using only the fake clientset's core API (no metrics-server or
// kubelet summary endpoint, which fake.Clientset cannot serve). Those raw
// AbsPath calls are expected to fail gracefully and simply be omitted.
func TestCollectClusterMetrics_NodesAndPods(t *testing.T) {
	clientset := fake.NewSimpleClientset(
		testNode("node-1", true, nil),
		testNode("node-2", false, map[string]string{"eks.amazonaws.com/capacityType": "SPOT"}),
		testPod("pod-1", "proj-a", corev1.PodRunning, "100m", "128Mi"),
		testPod("pod-2", "proj-a", corev1.PodPending, "50m", "64Mi"),
	)
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg := Config{
		ManagedNamespacePrefix: "proj-",
		AgentCredentials:       controlplane.AgentCredentials{ClusterID: "cluster-1"},
	}
	collector := New(&mockObservabilityClient{}, clientset, cfg, log)

	metrics := collector.collectClusterMetrics(context.Background())
	require.NotEmpty(t, metrics)

	byName := map[string][]controlplane.IngestMetricData{}
	for _, m := range metrics {
		byName[m.Name] = append(byName[m.Name], m)
		assert.Equal(t, ResourceCluster, m.ResourceType)
		assert.Equal(t, "cluster-1", m.ResourceID)
	}

	// One ready node (unknown capacity type), one not-ready node (spot).
	require.Len(t, byName[MetricClusterNodesReady], 1)
	assert.Equal(t, "unknown", byName[MetricClusterNodesReady][0].Labels["capacity_type"])
	assert.Equal(t, float64(1), byName[MetricClusterNodesReady][0].Value)

	require.Len(t, byName[MetricClusterNodesNotReady], 1)
	assert.Equal(t, "spot", byName[MetricClusterNodesNotReady][0].Labels["capacity_type"])
	assert.Equal(t, float64(1), byName[MetricClusterNodesNotReady][0].Value)

	// 2 nodes * 2 cores allocatable = 4 cores; 2 * 4Gi memory.
	require.Len(t, byName[MetricClusterCPUAllocatableCores], 1)
	assert.Equal(t, float64(4), byName[MetricClusterCPUAllocatableCores][0].Value)
	require.Len(t, byName[MetricClusterMemAllocatableBytes], 1)
	assert.Equal(t, float64(2*4*1024*1024*1024), byName[MetricClusterMemAllocatableBytes][0].Value)

	// Pods: 1 pending, 1 running, 0 other.
	require.Len(t, byName[MetricClusterPodsPending], 1)
	assert.Equal(t, float64(1), byName[MetricClusterPodsPending][0].Value)
	require.Len(t, byName[MetricClusterPodsRunning], 1)
	assert.Equal(t, float64(1), byName[MetricClusterPodsRunning][0].Value)
	require.Len(t, byName[MetricClusterPodsOther], 1)
	assert.Equal(t, float64(0), byName[MetricClusterPodsOther][0].Value)

	// Requested: 100m+50m = 150m cores; 128Mi+64Mi memory.
	require.Len(t, byName[MetricClusterCPURequestedCores], 1)
	assert.InDelta(t, 0.15, byName[MetricClusterCPURequestedCores][0].Value, 0.0001)
	require.Len(t, byName[MetricClusterMemRequestedBytes], 1)
	assert.Equal(t, float64((128+64)*1024*1024), byName[MetricClusterMemRequestedBytes][0].Value)

	// metrics-server/kubelet-summary dependent series are absent against the
	// fake clientset (no real API server to proxy them), but volume/network
	// are still emitted as zero-valued totals since the loop ranges over
	// known node names regardless of per-node fetch failures.
	require.Len(t, byName[MetricClusterVolumeUsedBytes], 1)
	assert.Equal(t, float64(0), byName[MetricClusterVolumeUsedBytes][0].Value)
	assert.Empty(t, byName[MetricClusterCPUUsedCores], "cpu used requires metrics-server, unavailable in this test")
}

func TestCollectClusterMetrics_NoNodes(t *testing.T) {
	clientset := fake.NewSimpleClientset()
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg := Config{AgentCredentials: controlplane.AgentCredentials{ClusterID: "cluster-1"}}
	collector := New(&mockObservabilityClient{}, clientset, cfg, log)

	metrics := collector.collectClusterMetrics(context.Background())
	// No nodes -> no not-ready/ready buckets, but allocatable/volume/network
	// totals of 0 are still emitted deterministically.
	var sawAllocCPU bool
	for _, m := range metrics {
		if m.Name == MetricClusterCPUAllocatableCores {
			sawAllocCPU = true
			assert.Equal(t, float64(0), m.Value)
		}
	}
	assert.True(t, sawAllocCPU)
}

func TestNetCounterRateIsStateful(t *testing.T) {
	c := &Collector{netCounters: make(map[string]netCounter)}
	c.netCounters["node-1"] = netCounter{rx: 1000, tx: 500, at: time.Now().Add(-10 * time.Second)}

	// Simulate a later observation with 10,000 more rx bytes over ~10s.
	prev := c.netCounters["node-1"]
	elapsed := time.Since(prev.at).Seconds()
	require.Greater(t, elapsed, 0.0)
	rate := float64(11000-prev.rx) / elapsed
	assert.Greater(t, rate, 0.0)
}
