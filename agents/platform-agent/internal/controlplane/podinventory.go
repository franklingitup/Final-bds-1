package controlplane

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type PodInventoryPod struct {
	Namespace       string         `json:"namespace"`
	Name            string         `json:"name"`
	Phase           string         `json:"phase"`
	ReadyContainers int            `json:"readyContainers"`
	TotalContainers int            `json:"totalContainers"`
	RestartCount    int            `json:"restartCount"`
	NodeName        string         `json:"node"`
	CreatedAt       time.Time      `json:"createdAt"`
	OwnerKind       string         `json:"ownerKind,omitempty"`
	OwnerName       string         `json:"ownerName,omitempty"`
	DeploymentID    string         `json:"deploymentId,omitempty"`
	Containers      []PodContainer `json:"containers,omitempty"`
}

// PodContainer carries per-container resource shape, last-termination
// diagnostics, and (when metrics-server is available) live usage. Fields are
// omitted when unknown to keep the payload small.
type PodContainer struct {
	Name                  string `json:"name"`
	RequestsCPU           string `json:"requestsCpu,omitempty"`
	RequestsMemory        string `json:"requestsMemory,omitempty"`
	LimitsCPU             string `json:"limitsCpu,omitempty"`
	LimitsMemory          string `json:"limitsMemory,omitempty"`
	RestartCount          int32  `json:"restartCount"`
	LastTerminationReason string `json:"lastTerminationReason,omitempty"`
	LastExitCode          *int32 `json:"lastExitCode,omitempty"`
	UsageCPUMillicores    *int64 `json:"usageCpuMillicores,omitempty"`
	UsageMemoryBytes      *int64 `json:"usageMemoryBytes,omitempty"`
}

type PodInventoryRequest struct {
	SnapshotID string            `json:"snapshotId"`
	ObservedAt time.Time         `json:"observedAt"`
	ChunkIndex int               `json:"chunkIndex"`
	ChunkCount int               `json:"chunkCount"`
	Pods       []PodInventoryPod `json:"pods"`
}

func (c *Client) IngestPodInventory(ctx context.Context, creds AgentCredentials, req PodInventoryRequest) error {
	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("marshal pod inventory: %w", err)
	}
	url := fmt.Sprintf("%s/v1/agent/clusters/%s/pods", c.baseURL, creds.ClusterID)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create pod inventory request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Cluster-ID", creds.ClusterID)
	httpReq.Header.Set("X-Agent-ID", creds.AgentID)
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("send pod inventory: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return &APIError{StatusCode: resp.StatusCode, Message: string(respBody)}
	}
	return nil
}
