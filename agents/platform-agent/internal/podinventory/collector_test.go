package podinventory

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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

func TestCollectorSkipsWhenNotLeader(t *testing.T) {
	reporter := &captureReporter{}
	collector := New(reporter, fake.NewSimpleClientset(), Config{IsLeader: func() bool { return false }}, nil)
	collector.collectAndReport(context.Background())
	if len(reporter.requests) != 0 {
		t.Fatalf("reported %d requests as follower", len(reporter.requests))
	}
}
