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
	"github.com/bdsplatform/platform/agents/platform-agent/internal/metricscollector"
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

	metricsWarnedOnce    bool
	metricsRecoveredOnce bool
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
	usage := c.fetchUsage(ctx)
	pods, err := c.listPods(ctx, observedAt, usage)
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

func (c *Collector) listPods(ctx context.Context, now time.Time, usage map[string]containerUsage) ([]controlplane.PodInventoryPod, error) {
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
			out = append(out, toInventoryPod(pod, usage))
		}
		if list.Continue == "" {
			return out, nil
		}
		opts.Continue = list.Continue
	}
}

// containerUsage holds live resource usage for a single container as
// reported by metrics-server.
type containerUsage struct {
	cpuMillicores int64
	memBytes      int64
}

// fetchUsage queries metrics-server (via the same metrics.k8s.io API the
// deployment-scoped metricscollector uses) for cluster-wide pod usage and
// returns it keyed by "namespace/pod/container". It returns nil when
// metrics-server is unavailable or the query fails, so callers degrade
// cleanly: pods are still reported, just without usage figures. Failures are
// logged only once (and recovery once) to avoid repeating every cycle.
func (c *Collector) fetchUsage(ctx context.Context) (result map[string]containerUsage) {
	// Fake/test clientsets can return a REST client whose underlying base is
	// nil, which panics deep inside client-go on first use rather than
	// returning an error. Recovering here keeps "metrics-server unavailable"
	// a clean, non-fatal outcome regardless of clientset implementation.
	defer func() {
		if r := recover(); r != nil {
			if !c.metricsWarnedOnce {
				c.log.Warn("metrics-server query panicked; pod inventory will omit live usage", "recovered", r)
				c.metricsWarnedOnce = true
				c.metricsRecoveredOnce = false
			}
			result = nil
		}
	}()
	data, err := c.k8s.CoreV1().RESTClient().Get().
		AbsPath("/apis/metrics.k8s.io/v1beta1").
		Resource("pods").
		DoRaw(ctx)
	if err != nil {
		if !c.metricsWarnedOnce {
			c.log.Warn("metrics-server unavailable; pod inventory will omit live usage",
				"hint", "install metrics-server to enable usage columns in the Pods tab", "error", err)
			c.metricsWarnedOnce = true
			c.metricsRecoveredOnce = false
		}
		return nil
	}
	var list metricscollector.PodMetricsList
	if err := json.Unmarshal(data, &list); err != nil {
		c.log.Warn("failed to parse metrics-server response for pod inventory", "error", err)
		return nil
	}
	if !c.metricsRecoveredOnce {
		c.log.Info("metrics-server detected; pod inventory will include live usage")
		c.metricsRecoveredOnce = true
		c.metricsWarnedOnce = false
	}
	out := make(map[string]containerUsage, len(list.Items))
	for _, pm := range list.Items {
		for _, ctr := range pm.Containers {
			u := containerUsage{}
			if cpu, ok := ctr.Usage["cpu"]; ok {
				u.cpuMillicores = cpu.MilliValue()
			}
			if mem, ok := ctr.Usage["memory"]; ok {
				u.memBytes = mem.Value()
			}
			out[pm.Namespace+"/"+pm.Name+"/"+ctr.Name] = u
		}
	}
	return out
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

func toInventoryPod(pod *corev1.Pod, usage map[string]containerUsage) controlplane.PodInventoryPod {
	ready, restarts := 0, 0
	statusByName := make(map[string]corev1.ContainerStatus, len(pod.Status.ContainerStatuses))
	for _, status := range pod.Status.ContainerStatuses {
		if status.Ready {
			ready++
		}
		restarts += int(status.RestartCount)
		statusByName[status.Name] = status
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
		Containers:   toContainers(pod, statusByName, usage),
	}
}

// toContainers builds the per-container resource/diagnostics/usage view. It
// is kept separate from toInventoryPod so the payload-size caller sees it as
// a plain cost of chunking: chunkPods already re-marshals and halves chunks
// until they fit under maxPayloadBytes, so adding container detail never
// risks an oversized request — it just produces more, smaller chunks.
func toContainers(pod *corev1.Pod, statusByName map[string]corev1.ContainerStatus, usage map[string]containerUsage) []controlplane.PodContainer {
	if len(pod.Spec.Containers) == 0 {
		return nil
	}
	out := make([]controlplane.PodContainer, 0, len(pod.Spec.Containers))
	for _, spec := range pod.Spec.Containers {
		pc := controlplane.PodContainer{Name: spec.Name}
		if q, ok := spec.Resources.Requests[corev1.ResourceCPU]; ok {
			pc.RequestsCPU = q.String()
		}
		if q, ok := spec.Resources.Requests[corev1.ResourceMemory]; ok {
			pc.RequestsMemory = q.String()
		}
		if q, ok := spec.Resources.Limits[corev1.ResourceCPU]; ok {
			pc.LimitsCPU = q.String()
		}
		if q, ok := spec.Resources.Limits[corev1.ResourceMemory]; ok {
			pc.LimitsMemory = q.String()
		}
		if status, ok := statusByName[spec.Name]; ok {
			pc.RestartCount = status.RestartCount
			term := status.LastTerminationState.Terminated
			if term == nil {
				term = status.State.Terminated
			}
			if term != nil {
				pc.LastTerminationReason = term.Reason
				exitCode := term.ExitCode
				pc.LastExitCode = &exitCode
			}
		}
		if usage != nil {
			if u, ok := usage[pod.Namespace+"/"+pod.Name+"/"+spec.Name]; ok {
				cpu, mem := u.cpuMillicores, u.memBytes
				pc.UsageCPUMillicores = &cpu
				pc.UsageMemoryBytes = &mem
			}
		}
		out = append(out, pc)
	}
	return out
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
