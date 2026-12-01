package podinventory

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/bdsplatform/platform/agents/platform-agent/internal/controlplane"
)

const (
	minInterval     = 30 * time.Second
	maxPodsPerChunk = 500
	maxPayloadBytes = 900 * 1024
)

type Reporter interface {
	IngestPodInventory(context.Context, controlplane.AgentCredentials, controlplane.PodInventoryRequest) error
}

type Config struct {
	Interval         time.Duration
	AgentCredentials controlplane.AgentCredentials
	IsLeader         func() bool
}

type Collector struct {
	client Reporter
	k8s    kubernetes.Interface
	cfg    Config
	log    *slog.Logger
	now    func() time.Time
}

func New(client Reporter, k8sClient kubernetes.Interface, cfg Config, log *slog.Logger) *Collector {
	if cfg.Interval < minInterval {
		cfg.Interval = minInterval
	}
	if log == nil {
		log = slog.Default()
	}
	return &Collector{client: client, k8s: k8sClient, cfg: cfg, log: log, now: time.Now}
}

func (c *Collector) Run(ctx context.Context) error {
	c.collectAndReport(ctx)
	ticker := time.NewTicker(c.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			c.collectAndReport(ctx)
		}
	}
}

func (c *Collector) collectAndReport(ctx context.Context) {
	if c.cfg.IsLeader != nil && !c.cfg.IsLeader() {
		return
	}
	observedAt := c.now().UTC()
	pods, err := c.listPods(ctx, observedAt)
	if err != nil {
		c.log.Warn("pod inventory collection failed", "error", err)
		return
	}
	chunks := chunkPods(pods, observedAt)
	snapshotID := uuid.NewString()
	for i, chunk := range chunks {
		req := controlplane.PodInventoryRequest{
			SnapshotID: snapshotID, ObservedAt: observedAt,
			ChunkIndex: i, ChunkCount: len(chunks), Pods: chunk,
		}
		if err := c.client.IngestPodInventory(ctx, c.cfg.AgentCredentials, req); err != nil {
			if !errors.Is(err, context.Canceled) {
				c.log.Warn("pod inventory report failed", "chunk", i, "chunks", len(chunks), "error", err)
			}
			return
		}
	}
}

func (c *Collector) listPods(ctx context.Context, now time.Time) ([]controlplane.PodInventoryPod, error) {
	var out []controlplane.PodInventoryPod
	opts := metav1.ListOptions{Limit: 500}
	for {
		list, err := c.k8s.CoreV1().Pods("").List(ctx, opts)
		if err != nil {
			return nil, err
		}
		for i := range list.Items {
			pod := &list.Items[i]
			if terminatedOlderThan(pod, now.Add(-time.Hour)) {
				continue
			}
			out = append(out, toInventoryPod(pod))
		}
		if list.Continue == "" {
			return out, nil
		}
		opts.Continue = list.Continue
	}
}

func terminatedOlderThan(pod *corev1.Pod, cutoff time.Time) bool {
	if pod.Status.Phase != corev1.PodSucceeded && pod.Status.Phase != corev1.PodFailed {
		return false
	}
	finished := pod.CreationTimestamp.Time
	for _, status := range pod.Status.ContainerStatuses {
		if status.State.Terminated != nil && status.State.Terminated.FinishedAt.Time.After(finished) {
			finished = status.State.Terminated.FinishedAt.Time
		}
	}
	return finished.Before(cutoff)
}

func toInventoryPod(pod *corev1.Pod) controlplane.PodInventoryPod {
	ready, restarts := 0, 0
	for _, status := range pod.Status.ContainerStatuses {
		if status.Ready {
			ready++
		}
		restarts += int(status.RestartCount)
	}
	ownerKind, ownerName := "", ""
	for _, owner := range pod.OwnerReferences {
		if ownerKind == "" || (owner.Controller != nil && *owner.Controller) {
			ownerKind, ownerName = owner.Kind, owner.Name
		}
		if owner.Controller != nil && *owner.Controller {
			break
		}
	}
	return controlplane.PodInventoryPod{
		Namespace: pod.Namespace, Name: pod.Name, Phase: string(pod.Status.Phase),
		ReadyContainers: ready, TotalContainers: len(pod.Spec.Containers),
		RestartCount: restarts, NodeName: pod.Spec.NodeName,
		CreatedAt: pod.CreationTimestamp.Time.UTC(), OwnerKind: ownerKind, OwnerName: ownerName,
		DeploymentID: pod.Labels["bdsplatform.io/deployment-id"],
	}
}

func chunkPods(pods []controlplane.PodInventoryPod, observedAt time.Time) [][]controlplane.PodInventoryPod {
	if len(pods) == 0 {
		return [][]controlplane.PodInventoryPod{{}}
	}
	var chunks [][]controlplane.PodInventoryPod
	for len(pods) > 0 {
		n := len(pods)
		if n > maxPodsPerChunk {
			n = maxPodsPerChunk
		}
		for n > 1 {
			probe, _ := json.Marshal(controlplane.PodInventoryRequest{ObservedAt: observedAt, Pods: pods[:n]})
			if len(probe) <= maxPayloadBytes {
				break
			}
			n /= 2
		}
		chunk := append([]controlplane.PodInventoryPod(nil), pods[:n]...)
		chunks = append(chunks, chunk)
		pods = pods[n:]
	}
	return chunks
}
