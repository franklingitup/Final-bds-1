package deployment

import "encoding/json"

// DesiredDeployment represents the desired state for a deployment as expected by the agent.
// This is a read model that joins data from applications, deployments, and releases.
type DesiredDeployment struct {
	DeploymentID string `json:"deploymentId"`
	ReleaseID    string `json:"releaseId"`

	ApplicationID   string `json:"applicationId"`
	ApplicationName string `json:"applicationName"`
	ApplicationSlug string `json:"applicationSlug"`
	ProjectID       string `json:"projectId"`
	ProjectSlug     string `json:"projectSlug"`

	Namespace string `json:"namespace,omitempty"`

	Image    string `json:"image"`
	Revision int    `json:"revision"`
	Replicas int    `json:"replicas"`

	Port    *int     `json:"port,omitempty"`
	EnvVars []EnvVar `json:"envVars,omitempty"`

	ResourceRequests *ResourceSpec `json:"resourceRequests,omitempty"`
	ResourceLimits   *ResourceSpec `json:"resourceLimits,omitempty"`

	// Autoscaling (Phase 4.3)
	AutoscalingEnabled bool   `json:"autoscalingEnabled"`
	MinReplicas        *int   `json:"minReplicas,omitempty"`
	MaxReplicas        *int   `json:"maxReplicas,omitempty"`
	CPUTargetPercent   *int   `json:"cpuTargetPercent,omitempty"`

	// Health probes (Phase 4.4)
	LivenessProbe  *HealthProbe `json:"livenessProbe,omitempty"`
	ReadinessProbe *HealthProbe `json:"readinessProbe,omitempty"`
	StartupProbe   *HealthProbe `json:"startupProbe,omitempty"`

	// Secret mounts, custom labels, service account (Phase 4.5)
	SecretMounts       []SecretMount     `json:"secretMounts,omitempty"`
	CustomLabels       map[string]string `json:"customLabels,omitempty"`
	ServiceAccountName *string           `json:"serviceAccountName,omitempty"`

	Status string `json:"status"`
}

// ResourceSpec represents CPU and memory resources in a nested format.
type ResourceSpec struct {
	CPU    string `json:"cpu,omitempty"`
	Memory string `json:"memory,omitempty"`
}

// DesiredStateResponse is the response for the agent desired state endpoint.
type DesiredStateResponse struct {
	Items      []DesiredDeployment `json:"items"`
	ClusterID  string              `json:"clusterId"`
	NextCursor string              `json:"nextCursor,omitempty"`
}

// desiredDeploymentRow is the raw database row from the join query.
type desiredDeploymentRow struct {
	DeploymentID    string  `db:"deployment_id"`
	ReleaseID       string  `db:"release_id"`
	ApplicationID   string  `db:"application_id"`
	ApplicationName string  `db:"application_name"`
	ApplicationSlug string  `db:"application_slug"`
	ProjectID       string  `db:"project_id"`
	ProjectSlug     string  `db:"project_slug"`
	Image           string  `db:"image"`
	Revision        int     `db:"revision"`
	Replicas        int     `db:"replicas"`
	Port            *int    `db:"port"`
	EnvVars         []byte  `db:"env_vars"`
	CPURequest      *string `db:"cpu_request"`
	CPULimit        *string `db:"cpu_limit"`
	MemoryRequest   *string `db:"memory_request"`
	MemoryLimit     *string `db:"memory_limit"`
	Status          string  `db:"status"`
	// Namespace is populated from environments.namespace for environment-bound
	// deployments, or "" for unbound (legacy) deployments.
	// COALESCE(e.namespace, '') in the SQL guarantees this is never NULL.
	Namespace string `db:"namespace"`

	// Autoscaling (Phase 4.3)
	AutoscalingEnabled bool    `db:"autoscaling_enabled"`
	MinReplicas        *int    `db:"min_replicas"`
	MaxReplicas        *int    `db:"max_replicas"`
	CPUTargetPercent   *int    `db:"cpu_target_percent"`

	// Health probes (Phase 4.4)
	LivenessProbeRaw  []byte `db:"liveness_probe"`
	ReadinessProbeRaw []byte `db:"readiness_probe"`
	StartupProbeRaw   []byte `db:"startup_probe"`

	// Secret mounts / labels / service account (Phase 4.5)
	SecretMountsRaw    []byte  `db:"secret_mounts"`
	CustomLabelsRaw    []byte  `db:"custom_labels"`
	ServiceAccountName *string `db:"service_account_name"`
}

// toDesiredDeployment converts a database row to the agent DTO.
func (r *desiredDeploymentRow) toDesiredDeployment(namespace string) DesiredDeployment {
	dd := DesiredDeployment{
		DeploymentID:    r.DeploymentID,
		ReleaseID:       r.ReleaseID,
		ApplicationID:   r.ApplicationID,
		ApplicationName: r.ApplicationName,
		ApplicationSlug: r.ApplicationSlug,
		ProjectID:       r.ProjectID,
		ProjectSlug:     r.ProjectSlug,
		Namespace:       namespace,
		Image:           r.Image,
		Revision:        r.Revision,
		Replicas:        r.Replicas,
		Port:            r.Port,
		Status:          r.Status,
	}

	// Parse env vars.
	if len(r.EnvVars) > 0 {
		var envVars []EnvVar
		if err := json.Unmarshal(r.EnvVars, &envVars); err == nil {
			dd.EnvVars = envVars
		}
	}

	// Build resource requests if any are set.
	if r.CPURequest != nil || r.MemoryRequest != nil {
		dd.ResourceRequests = &ResourceSpec{}
		if r.CPURequest != nil {
			dd.ResourceRequests.CPU = *r.CPURequest
		}
		if r.MemoryRequest != nil {
			dd.ResourceRequests.Memory = *r.MemoryRequest
		}
	}

	// Build resource limits if any are set.
	if r.CPULimit != nil || r.MemoryLimit != nil {
		dd.ResourceLimits = &ResourceSpec{}
		if r.CPULimit != nil {
			dd.ResourceLimits.CPU = *r.CPULimit
		}
		if r.MemoryLimit != nil {
			dd.ResourceLimits.Memory = *r.MemoryLimit
		}
	}

	// Autoscaling.
	dd.AutoscalingEnabled = r.AutoscalingEnabled
	dd.MinReplicas = r.MinReplicas
	dd.MaxReplicas = r.MaxReplicas
	dd.CPUTargetPercent = r.CPUTargetPercent
	dd.ServiceAccountName = r.ServiceAccountName

	// Health probes.
	if len(r.LivenessProbeRaw) > 0 {
		var p HealthProbe
		if _ = json.Unmarshal(r.LivenessProbeRaw, &p); p.Path != "" {
			dd.LivenessProbe = &p
		}
	}
	if len(r.ReadinessProbeRaw) > 0 {
		var p HealthProbe
		if _ = json.Unmarshal(r.ReadinessProbeRaw, &p); p.Path != "" {
			dd.ReadinessProbe = &p
		}
	}
	if len(r.StartupProbeRaw) > 0 {
		var p HealthProbe
		if _ = json.Unmarshal(r.StartupProbeRaw, &p); p.Path != "" {
			dd.StartupProbe = &p
		}
	}

	// Secret mounts.
	if len(r.SecretMountsRaw) > 0 {
		var mounts []SecretMount
		if _ = json.Unmarshal(r.SecretMountsRaw, &mounts); len(mounts) > 0 {
			dd.SecretMounts = mounts
		}
	}

	// Custom labels.
	if len(r.CustomLabelsRaw) > 0 {
		var labels map[string]string
		if _ = json.Unmarshal(r.CustomLabelsRaw, &labels); len(labels) > 0 {
			dd.CustomLabels = labels
		}
	}

	return dd
}
