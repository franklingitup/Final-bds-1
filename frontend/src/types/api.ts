// API Response types

// API-CRIT-05: Backend returns nested error envelope
export interface ApiErrorDetail {
  code: string;
  message: string;
  details?: string[];
  requestId?: string;
}

export interface ApiError {
  error: ApiErrorDetail;
}

// API-CRIT-06: Backend returns nextCursor, not cursor
export interface PaginatedResponse<T> {
  items: T[];
  nextCursor?: string;
  hasMore?: boolean;
}

// Auth types
export interface User {
  id: string;
  email: string;
  name: string;
  avatarUrl?: string;
  emailVerified?: boolean;
  mfaEnabled?: boolean;
  createdAt: string;
}

export interface AuthTokens {
  accessToken: string;
  refreshToken: string;
  expiresIn: number;
}

export interface LoginRequest {
  email: string;
  password: string;
  mfaCode?: string;
}

export interface SignupRequest {
  email: string;
  password: string;
  name: string;
}

// Organization types
export interface Organization {
  id: string;
  name: string;
  slug: string;
  description?: string;
  logoUrl?: string;
  createdAt: string;
  updatedAt: string;
}

export interface OrganizationMember {
  id: string;
  userId: string;
  organizationId: string;
  role: "owner" | "admin" | "member" | "viewer";
  user?: User;
  createdAt: string;
}

export interface CreateOrganizationRequest {
  name: string;
  slug: string;
  description?: string;
}

export interface UpdateOrganizationRequest {
  name?: string;
  description?: string;
}

export interface InviteMemberRequest {
  email: string;
  role: "admin" | "member" | "viewer";
}

export interface Invitation {
  id: string;
  email: string;
  role: string;
  status: "pending" | "accepted" | "expired";
  expiresAt: string;
  createdAt: string;
}

// Project types
export interface Project {
  id: string;
  organizationId: string;
  name: string;
  slug: string;
  description?: string;
  status?: string;
  // ownerId is the user who owns this project/workspace.
  ownerId?: string;
  // visibility is "private" (default for new projects -- only the owner,
  // explicit members, and org owner/admin override can see it) or "org"
  // (visible to every org member, the pre-existing default).
  visibility?: "private" | "org";
  createdAt: string;
  updatedAt: string;
}

// "deployer" is accepted by the API as an alias of "developer"; the UI
// always displays/sends "deployer" since that's the org-admin-facing term.
export type ProjectRole = "admin" | "deployer" | "viewer";

export interface ProjectMember {
  id: string;
  userId: string;
  projectId: string;
  role: ProjectRole | "developer";
  user: User;
  createdAt: string;
}

export interface CreateProjectRequest {
  name: string;
  slug: string;
  description?: string;
  visibility?: "private" | "org";
}

export interface UpdateProjectRequest {
  name?: string;
  description?: string;
  // reason is required only when acting as an org owner/admin override on a
  // project you are not a member of; omit it for ordinary project actions.
  reason?: string;
}

// Cluster types
export interface Cluster {
  id: string;
  organizationId: string;
  name: string;
  slug: string;
  description?: string;
  status: "pending" | "connected" | "disconnected" | "deleted";
  cloudProvider?: string;
  region?: string;
  kubernetesVersion?: string;
  nodeCount?: number;
  agentId?: string;
  registeredAt?: string;
  lastHeartbeatAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface CreateClusterRequest {
  name: string;
  slug: string;
  description?: string;
  cloudProvider?: string;
  region?: string;
}

export interface RegistrationToken {
  id: string;
  clusterId: string;
  token: string;
  manifestUrl: string;
  installCommand: string;
  status: "active" | "used" | "expired" | "revoked";
  expiresAt: string;
  createdAt: string;
}

export interface Heartbeat {
  id: string;
  agentId: string;
  kubernetesVersion: string;
  nodeCount: number;
  apiServerHealthy: boolean;
  receivedAt: string;
}

export interface PodContainer {
  name: string;
  requestsCpu?: string;
  requestsMemory?: string;
  limitsCpu?: string;
  limitsMemory?: string;
  restartCount: number;
  lastTerminationReason?: string;
  lastExitCode?: number;
  usageCpuMillicores?: number;
  usageMemoryBytes?: number;
}

export interface ClusterPod {
  id: string;
  organizationId: string;
  clusterId: string;
  namespace: string;
  name: string;
  phase: string;
  readyContainers: number;
  totalContainers: number;
  restartCount: number;
  node: string;
  createdAt: string;
  ownerKind?: string;
  ownerName?: string;
  deploymentId?: string;
  observedAt: string;
  /** Per-container requests/limits, last termination, and (when
   * metrics-server is available) live usage. Omitted/empty when the agent
   * collected the pod before this field existed. */
  containers?: PodContainer[];
}

// Cluster Metrics tab: nodes, pods, CPU, memory, volume, network series.
export interface ClusterSeriesPoint {
  timestamp: string;
  value: number;
  labels?: Record<string, string>;
}

export interface ClusterMetricsSeriesResponse {
  clusterId: string;
  start: string;
  end: string;
  step: string;
  series: Record<string, ClusterSeriesPoint[]>;
  updatedAt: string;
}

// Secret types
export interface Secret {
  id: string;
  organizationId: string;
  projectId: string;
  name: string;
  description?: string;
  version: number;
  createdAt: string;
  updatedAt: string;
}

export interface CreateSecretRequest {
  name: string;
  value: string;
  description?: string;
}

export interface UpdateSecretRequest {
  value?: string;
  description?: string;
}

// Application types
export interface Application {
  id: string;
  organizationId: string;
  projectId: string;
  name: string;
  slug: string;
  description?: string;
  runtimeType: "container" | "function" | "job";
  createdAt: string;
  updatedAt: string;
}

export interface CreateApplicationRequest {
  name: string;
  slug: string;
  description?: string;
  runtimeType?: string;
}

export interface UpdateApplicationRequest {
  name?: string;
  description?: string;
}

// Deployment types
export interface EnvVar {
  name: string;
  value: string;
}

export interface HealthProbe {
  path: string;
  port?: number;
  initialDelaySeconds?: number;
  periodSeconds?: number;
  failureThreshold?: number;
}

export interface SecretMount {
  secretId: string;
  mountPath: string;
}

export interface Deployment {
  id: string;
  organizationId: string;
  applicationId: string;
  clusterId: string;
  /** Null/absent for legacy unbound deployments (pre-Environments feature). */
  environmentId?: string;
  image: string;
  replicas: number;
  cpuRequest?: string;
  cpuLimit?: string;
  memoryRequest?: string;
  memoryLimit?: string;
  port?: number;
  envVars?: EnvVar[];
  status: "pending" | "running" | "succeeded" | "failed" | "rolled_back" | "awaiting_build" | "build_failed";
  readyReplicas: number;
  desiredReplicas: number;
  currentRevision?: number;
  /** Set when the deployment was created from source rather than a pre-built image. */
  sourceRepositoryId?: string;
  /** ID of the most recent build associated with this source deployment. */
  sourceBuildId?: string;
  createdAt: string;
  updatedAt: string;

  // Autoscaling (Phase 4.3)
  autoscalingEnabled?: boolean;
  minReplicas?: number;
  maxReplicas?: number;
  cpuTargetPercent?: number;

  // Health probes (Phase 4.4)
  livenessProbe?: HealthProbe;
  readinessProbe?: HealthProbe;
  startupProbe?: HealthProbe;

  // Secret mounts, custom labels, service account (Phase 4.5)
  secretMounts?: SecretMount[];
  customLabels?: Record<string, string>;
  serviceAccountName?: string;
}

export interface CreateDeploymentRequest {
  applicationId: string;
  clusterId: string;
  image: string;
  replicas: number;
  cpuRequest?: string;
  cpuLimit?: string;
  memoryRequest?: string;
  memoryLimit?: string;
  port?: number;
  envVars?: EnvVar[];
  /** When set, creates a source-based deployment in awaiting_build status. */
  sourceRepositoryId?: string;
}

export interface UpdateDeploymentRequest {
  image?: string;
  replicas?: number;
  cpuRequest?: string;
  cpuLimit?: string;
  memoryRequest?: string;
  memoryLimit?: string;
  port?: number;
  envVars?: EnvVar[];

  // Autoscaling (Phase 4.3)
  autoscalingEnabled?: boolean;
  minReplicas?: number;
  maxReplicas?: number;
  cpuTargetPercent?: number;

  // Health probes (Phase 4.4)
  livenessProbe?: HealthProbe;
  readinessProbe?: HealthProbe;
  startupProbe?: HealthProbe;

  // Secret mounts, custom labels, service account (Phase 4.5)
  secretMounts?: SecretMount[];
  customLabels?: Record<string, string>;
  serviceAccountName?: string;
}

export interface Release {
  id: string;
  deploymentId: string;
  revision: number;
  image: string;
  replicas: number;
  status: "pending" | "deploying" | "succeeded" | "failed" | "rolled_back";
  startedAt?: string;
  finishedAt?: string;
  errorMessage?: string;
  createdAt: string;
}

export interface RollbackRequest {
  targetRevision?: number;
}

// Environment types (Environments feature — Phase 1 backend, Phase 2 frontend)
export interface Environment {
  id: string;
  organizationId: string;
  applicationId: string;
  name: string;
  namespace: string;
  clusterId: string;
  orderIndex: number;
  createdAt: string;
}

export interface CreateEnvironmentRequest {
  name: string;
  namespace: string;
  clusterId: string;
  orderIndex?: number;
}

export interface UpdateEnvironmentRequest {
  name?: string;
  namespace?: string;
  orderIndex?: number;
}

// Promotion types
export interface PromotionRequest {
  id: string;
  organizationId: string;
  applicationId: string;
  releaseId: string;
  fromEnvironmentId: string;
  toEnvironmentId: string;
  requestedBy: string;
  status: "pending" | "applied" | "rejected";
  approvedBy?: string;
  approvedAt?: string;
  appliedAt?: string;
  rejectionReason?: string;
  createdAt: string;
}

export interface RequestPromotionRequest {
  releaseId: string;
  fromEnvironmentId: string;
  toEnvironmentId: string;
}

export interface RejectPromotionRequest {
  reason?: string;
}

// Audit types
export interface AuditLog {
  id: string;
  organizationId: string;
  actorType: string;
  actorId: string;
  actorName?: string;
  action: string;
  resourceType: string;
  resourceId: string;
  resourceName?: string;
  metadata?: Record<string, unknown>;
  ipAddress?: string;
  userAgent?: string;
  createdAt: string;
}

export interface AuditLogFilter {
  actorId?: string;
  action?: string;
  resourceType?: string;
  resourceId?: string;
  startDate?: string;
  endDate?: string;
}
