package metricscollector

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"

	"github.com/bdsplatform/platform/agents/platform-agent/internal/controlplane"
)

// ResourceCluster identifies cluster-scoped metric samples. It must match the
// "cluster" resource type constant used by the observability service
// (backend/services/observability/internal/domain.go: ResourceCluster).
const ResourceCluster = "cluster"

// Cluster-wide metric names shipped by collectClusterMetrics. The observability
// service's query API and the frontend Metrics tab both reference these exact
// strings, so changing them requires updating both sides.
const (
	MetricClusterNodesReady           = "cluster_nodes_ready"
	MetricClusterNodesNotReady        = "cluster_nodes_not_ready"
	MetricClusterPodsPending          = "cluster_pods_pending"
	MetricClusterPodsRunning          = "cluster_pods_running"
	MetricClusterPodsOther            = "cluster_pods_other"
	MetricClusterCPUUsedCores         = "cluster_cpu_used_cores"
	MetricClusterCPURequestedCores    = "cluster_cpu_requested_cores"
	MetricClusterCPUAllocatableCores  = "cluster_cpu_allocatable_cores"
	MetricClusterMemUsedBytes         = "cluster_memory_used_bytes"
	MetricClusterMemRequestedBytes    = "cluster_memory_requested_bytes"
	MetricClusterMemAllocatableBytes  = "cluster_memory_allocatable_bytes"
	MetricClusterVolumeUsedBytes      = "cluster_volume_used_bytes"
	MetricClusterVolumeCapacityBytes  = "cluster_volume_capacity_bytes"
	MetricClusterNetworkRxBytesPerSec = "cluster_network_rx_bytes_per_sec"
	MetricClusterNetworkTxBytesPerSec = "cluster_network_tx_bytes_per_sec"
)

// NodeMetricsList is the response from metrics-server's node metrics API
// (/apis/metrics.k8s.io/v1beta1/nodes).
type NodeMetricsList struct {
	Items []NodeMetricsItem `json:"items"`
}

// NodeMetricsItem contains resource usage for a single node. Usage values are
// Kubernetes quantity strings (e.g. "123m", "456Ki").
type NodeMetricsItem struct {
	Metadata metav1.ObjectMeta `json:"metadata"`
	Usage    map[string]string `json:"usage"`
}

// nodeSummary mirrors the small subset of the kubelet Summary API
// (/api/v1/nodes/<node>/proxy/stats/summary) this collector needs: node-level
// filesystem and network counters. No extra cluster install is required to
// reach this endpoint; it is proxied through the API server.
type nodeSummary struct {
	Node struct {
		NodeName string `json:"nodeName"`
		Network  *struct {
			RxBytes *uint64 `json:"rxBytes"`
			TxBytes *uint64 `json:"txBytes"`
		} `json:"network"`
		Fs *struct {
			AvailableBytes *uint64 `json:"availableBytes"`
			CapacityBytes  *uint64 `json:"capacityBytes"`
			UsedBytes      *uint64 `json:"usedBytes"`
		} `json:"fs"`
	} `json:"node"`
}

// netCounter caches the last observed cumulative network byte counters for a
// node so collectClusterMetrics can report a rate (bytes/sec) instead of an
// ever-growing counter.
type netCounter struct {
	rx uint64
	tx uint64
	at time.Time
}

// nodeCapacityTypeLabels are checked, in order, to classify a node as
// "on-demand", "spot" or "unknown". Different cloud providers (and Karpenter)
// use different label keys; kind-bds has none of these, so every node is
// reported as "unknown", which is the expected/documented behavior for local
// clusters.
var nodeCapacityTypeLabels = []string{
	"eks.amazonaws.com/capacityType",
	"karpenter.sh/capacity-type",
	"cloud.google.com/gke-spot",
	"kubernetes.azure.com/scalesetpriority",
}

func nodeCapacityType(n *corev1.Node) string {
	for _, key := range nodeCapacityTypeLabels {
		v, ok := n.Labels[key]
		if !ok || v == "" {
			continue
		}
		lv := strings.ReplaceAll(strings.ToLower(v), "_", "-")
		switch {
		case lv == "true" || strings.Contains(lv, "spot"):
			return "spot"
		case strings.Contains(lv, "on-demand") || strings.Contains(lv, "ondemand") || lv == "false" || lv == "regular":
			return "on-demand"
		default:
			return lv
		}
	}
	return "unknown"
}

func nodeReady(n *corev1.Node) bool {
	for _, c := range n.Status.Conditions {
		if c.Type == corev1.NodeReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// safeGetRaw performs a raw GET against restClient, recovering from a panic.
// client-go's fake Clientset (used in unit tests) returns a RESTClient()
// wrapping a nil *rest.RESTClient: the interface value itself is non-nil (so
// a plain nil check doesn't catch it), but any call into it panics. Production
// clientsets never hit this path; it exists purely so tests built on the fake
// clientset can exercise collectClusterMetrics without crashing.
func safeGetRaw(ctx context.Context, restClient rest.Interface, path string) (data []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("rest client unavailable: %v", r)
		}
	}()
	return restClient.Get().AbsPath(path).DoRaw(ctx)
}

// collectClusterMetrics gathers cluster-wide series (nodes, pods, CPU, memory,
// volume, network) and returns them as IngestMetricData ready to ship via the
// same ObservabilityClient.IngestMetrics path used for deployment metrics.
//
// Node/pod listing and allocatable/requested sums use only the core API and
// always succeed. CPU/memory "used" (metrics-server) and volume/network
// (kubelet summary) are best-effort: a failure to reach either is logged and
// skipped rather than aborting the whole cycle, so a partially-capable cluster
// still reports what it can.
func (c *Collector) collectClusterMetrics(ctx context.Context) []controlplane.IngestMetricData {
	clusterID := c.cfg.AgentCredentials.ClusterID
	now := time.Now().UnixMilli()
	var result []controlplane.IngestMetricData

	point := func(name string, value float64, labels map[string]string) controlplane.IngestMetricData {
		return controlplane.IngestMetricData{
			Name:         name,
			ResourceType: ResourceCluster,
			ResourceID:   clusterID,
			Labels:       labels,
			Value:        value,
			Timestamp:    now,
		}
	}

	nodes, err := c.clientset.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		c.log.Warn("cluster metrics: failed to list nodes", "error", err)
		return nil
	}

	readyByType := map[string]int{}
	notReadyByType := map[string]int{}
	var allocCPUMillis, allocMemBytes int64
	nodeNames := make([]string, 0, len(nodes.Items))

	for i := range nodes.Items {
		n := &nodes.Items[i]
		ct := nodeCapacityType(n)
		if nodeReady(n) {
			readyByType[ct]++
		} else {
			notReadyByType[ct]++
		}
		if cpu, ok := n.Status.Allocatable[corev1.ResourceCPU]; ok {
			allocCPUMillis += cpu.MilliValue()
		}
		if mem, ok := n.Status.Allocatable[corev1.ResourceMemory]; ok {
			allocMemBytes += mem.Value()
		}
		nodeNames = append(nodeNames, n.Name)
	}

	for ct, cnt := range readyByType {
		result = append(result, point(MetricClusterNodesReady, float64(cnt), map[string]string{"capacity_type": ct}))
	}
	for ct, cnt := range notReadyByType {
		result = append(result, point(MetricClusterNodesNotReady, float64(cnt), map[string]string{"capacity_type": ct}))
	}
	result = append(result,
		point(MetricClusterCPUAllocatableCores, float64(allocCPUMillis)/1000.0, nil),
		point(MetricClusterMemAllocatableBytes, float64(allocMemBytes), nil),
	)

	// Pods by phase and requested CPU/memory, cluster-wide (not just managed namespaces).
	pods, err := c.clientset.CoreV1().Pods("").List(ctx, metav1.ListOptions{})
	if err != nil {
		c.log.Warn("cluster metrics: failed to list pods", "error", err)
	} else {
		var pending, running, other int
		var reqCPUMillis, reqMemBytes int64
		for i := range pods.Items {
			p := &pods.Items[i]
			switch p.Status.Phase {
			case corev1.PodPending:
				pending++
			case corev1.PodRunning:
				running++
			default:
				other++
			}
			for _, container := range p.Spec.Containers {
				if cpu, ok := container.Resources.Requests[corev1.ResourceCPU]; ok {
					reqCPUMillis += cpu.MilliValue()
				}
				if mem, ok := container.Resources.Requests[corev1.ResourceMemory]; ok {
					reqMemBytes += mem.Value()
				}
			}
		}
		result = append(result,
			point(MetricClusterPodsPending, float64(pending), nil),
			point(MetricClusterPodsRunning, float64(running), nil),
			point(MetricClusterPodsOther, float64(other), nil),
			point(MetricClusterCPURequestedCores, float64(reqCPUMillis)/1000.0, nil),
			point(MetricClusterMemRequestedBytes, float64(reqMemBytes), nil),
		)
	}

	restClient := c.clientset.CoreV1().RESTClient()

	// CPU/memory "used" via metrics-server's cluster-wide node metrics API.
	{
		if data, err := safeGetRaw(ctx, restClient, "/apis/metrics.k8s.io/v1beta1/nodes"); err != nil {
			c.log.Debug("cluster metrics: failed to query node metrics", "error", err)
		} else {
			var nm NodeMetricsList
			if err := json.Unmarshal(data, &nm); err != nil {
				c.log.Debug("cluster metrics: failed to parse node metrics", "error", err)
			} else {
				var usedCPUCores, usedMemBytes float64
				for _, item := range nm.Items {
					if cpuStr, ok := item.Usage["cpu"]; ok {
						if q, err := resource.ParseQuantity(cpuStr); err == nil {
							usedCPUCores += float64(q.MilliValue()) / 1000.0
						}
					}
					if memStr, ok := item.Usage["memory"]; ok {
						if q, err := resource.ParseQuantity(memStr); err == nil {
							usedMemBytes += float64(q.Value())
						}
					}
				}
				result = append(result,
					point(MetricClusterCPUUsedCores, usedCPUCores, nil),
					point(MetricClusterMemUsedBytes, usedMemBytes, nil),
				)
			}
		}
	}

	// Volume (node filesystem) and network, via the kubelet Summary API per node.
	// NOTE: this reports node root-filesystem usage as a cluster-wide proxy for
	// "volume usage" since per-PVC stats require resolving each pod's mounted
	// volumes individually; this is a documented simplification suitable for
	// the current Metrics tab scope.
	var volUsedBytes, volCapBytes float64
	var rxBytesPerSec, txBytesPerSec float64
	{
		for _, nodeName := range nodeNames {
			data, err := safeGetRaw(ctx, restClient, "/api/v1/nodes/"+nodeName+"/proxy/stats/summary")
			if err != nil {
				c.log.Debug("cluster metrics: failed to query kubelet summary", "node", nodeName, "error", err)
				continue
			}
			var summary nodeSummary
			if err := json.Unmarshal(data, &summary); err != nil {
				c.log.Debug("cluster metrics: failed to parse kubelet summary", "node", nodeName, "error", err)
				continue
			}
			if summary.Node.Fs != nil {
				if summary.Node.Fs.UsedBytes != nil {
					volUsedBytes += float64(*summary.Node.Fs.UsedBytes)
				}
				if summary.Node.Fs.CapacityBytes != nil {
					volCapBytes += float64(*summary.Node.Fs.CapacityBytes)
				}
			}
			if summary.Node.Network != nil && summary.Node.Network.RxBytes != nil && summary.Node.Network.TxBytes != nil {
				rx, tx := *summary.Node.Network.RxBytes, *summary.Node.Network.TxBytes

				c.mu.Lock()
				prev, hadPrev := c.netCounters[nodeName]
				c.netCounters[nodeName] = netCounter{rx: rx, tx: tx, at: time.Now()}
				c.mu.Unlock()

				if hadPrev {
					elapsed := time.Since(prev.at).Seconds()
					if elapsed > 0 {
						if rx >= prev.rx {
							rxBytesPerSec += float64(rx-prev.rx) / elapsed
						}
						if tx >= prev.tx {
							txBytesPerSec += float64(tx-prev.tx) / elapsed
						}
					}
				}
			}
		}
	}
	result = append(result,
		point(MetricClusterVolumeUsedBytes, volUsedBytes, nil),
		point(MetricClusterVolumeCapacityBytes, volCapBytes, nil),
		point(MetricClusterNetworkRxBytesPerSec, rxBytesPerSec, nil),
		point(MetricClusterNetworkTxBytesPerSec, txBytesPerSec, nil),
	)

	return result
}
