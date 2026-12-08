package podinventory

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/bdsplatform/platform/agents/platform-agent/internal/controlplane"
)

type captureReporter struct {
	requests []controlplane.PodInventoryRequest
}

func (r *captureReporter) IngestPodInventory(_ context.Context, _ controlplane.AgentCredentials, req controlplane.PodInventoryRequest) error {
	r.requests = append(r.requests, req)
	return nil
}

func TestCollectorReportsPodStatusAndDropsOldTerminatedPods(t *testing.T) {
	now := time.Now().UTC()
	controller := true
	client := fake.NewSimpleClientset(
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Namespace: "apps", Name: "api-1", CreationTimestamp: metav1.NewTime(now.Add(-5 * time.Minute)),
				OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "api-abc", Controller: &controller}},
			},
			Spec: corev1.PodSpec{NodeName: "node-a", Containers: []corev1.Container{{Name: "api"}, {Name: "sidecar"}}},
			Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{
				{Name: "api", Ready: true, RestartCount: 2}, {Name: "sidecar", Ready: false, RestartCount: 1},
			}},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Namespace: "jobs", Name: "old", CreationTimestamp: metav1.NewTime(now.Add(-2 * time.Hour))},
			Status:     corev1.PodStatus{Phase: corev1.PodSucceeded},
		},
	)
	reporter := &captureReporter{}
	collector := New(reporter, client, Config{Interval: time.Second}, nil)
	collector.now = func() time.Time { return now }
	collector.collectAndReport(context.Background())

	if collector.cfg.Interval != 30*time.Second {
		t.Fatalf("interval = %s, want 30s minimum", collector.cfg.Interval)
	}
	if len(reporter.requests) != 1 || len(reporter.requests[0].Pods) != 1 {
		t.Fatalf("requests/pods = %d/%d, want 1/1", len(reporter.requests), len(reporter.requests[0].Pods))
	}
	got := reporter.requests[0].Pods[0]
	if got.Namespace != "apps" || got.ReadyContainers != 1 || got.TotalContainers != 2 ||
		got.RestartCount != 3 || got.NodeName != "node-a" || got.OwnerName != "api-abc" {
		t.Fatalf("unexpected pod inventory: %+v", got)
	}
}

func TestToContainersIncludesResourcesTerminationAndUsage(t *testing.T) {
	exitCode := int32(137)
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "apps", Name: "api-1"},
		Spec: corev1.PodSpec{Containers: []corev1.Container{
			{
				Name: "api",
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("100m"),
						corev1.ResourceMemory: resource.MustParse("128Mi"),
					},
					Limits: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("500m"),
						corev1.ResourceMemory: resource.MustParse("512Mi"),
					},
				},
			},
		}},
		Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{
			{
				Name:         "api",
				RestartCount: 4,
				LastTerminationState: corev1.ContainerState{
					Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: exitCode},
				},
			},
		}},
	}
	usage := map[string]containerUsage{"apps/api-1/api": {cpuMillicores: 250, memBytes: 400 * 1024 * 1024}}

	containers := toContainers(pod, map[string]corev1.ContainerStatus{"api": pod.Status.ContainerStatuses[0]}, usage)
	if len(containers) != 1 {
		t.Fatalf("containers = %d, want 1", len(containers))
	}
	c := containers[0]
	if c.RequestsCPU != "100m" || c.LimitsCPU != "500m" || c.RequestsMemory != "128Mi" || c.LimitsMemory != "512Mi" {
		t.Fatalf("unexpected resources: %+v", c)
	}
	if c.RestartCount != 4 || c.LastTerminationReason != "OOMKilled" || c.LastExitCode == nil || *c.LastExitCode != exitCode {
		t.Fatalf("unexpected termination info: %+v", c)
	}
	if c.UsageCPUMillicores == nil || *c.UsageCPUMillicores != 250 || c.UsageMemoryBytes == nil || *c.UsageMemoryBytes != 400*1024*1024 {
		t.Fatalf("unexpected usage: %+v", c)
	}
}

func TestFetchUsageHandlesMissingMetricsServerGracefully(t *testing.T) {
	collector := New(&captureReporter{}, fake.NewSimpleClientset(), Config{}, nil)
	if got := collector.fetchUsage(context.Background()); got != nil {
		t.Fatalf("fetchUsage = %+v, want nil when metrics-server is unavailable", got)
	}
}

func TestCollectorSkipsWhenNotLeader(t *testing.T) {
	reporter := &captureReporter{}
	collector := New(reporter, fake.NewSimpleClientset(), Config{IsLeader: func() bool { return false }}, nil)
	collector.collectAndReport(context.Background())
	if len(reporter.requests) != 0 {
		t.Fatalf("reported %d requests as follower", len(reporter.requests))
	}
}
