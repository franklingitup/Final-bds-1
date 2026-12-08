"use client";

import * as React from "react";
import { useParams } from "next/navigation";
import { RefreshCw, RotateCcw, Activity, History, Settings, FileText, BarChart3, Loader2, Globe, Plus, Copy, Check, ShieldCheck, Trash2, AlertCircle, Pencil, Boxes } from "lucide-react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Badge } from "@/components/ui/badge";
import { PageHeader } from "@/components/shared/page-header";
import { LoadingState } from "@/components/shared/loading-state";
import { ErrorState } from "@/components/shared/error-state";
import { DeploymentStatusBadge, ReleaseStatusBadge } from "@/components/shared/status-badge";
import { ConfirmDialog } from "@/components/shared/confirm-dialog";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useDeployment, useReleases, useRollback, useRetryBuild, useUpdateDeployment } from "@/hooks/use-deployments";
import { useOrganization } from "@/providers/organization-provider";
import { formatDate, formatRelativeTime } from "@/lib/utils";
import { observabilityApi, type LogsResponse, type ResourceMetrics } from "@/lib/api/observability";
import { domainsApi, type DomainView, VerificationStatus, CertificateStatus } from "@/lib/api/domains";
import { toast } from "@/hooks/use-toast";
import { useClusterPods } from "@/hooks/use-clusters";
import { PodInventoryTable } from "@/components/clusters/pod-inventory-table";

// Hook to fetch deployment logs
function useDeploymentLogs(orgId: string, deploymentId: string, pod: string, enabled: boolean) {
  const escapedPod = pod.replaceAll("\\", "\\\\").replaceAll("\"", "\\\"");
  return useQuery({
    queryKey: ["deploymentLogs", orgId, deploymentId, pod],
    queryFn: () =>
      observabilityApi.queryLogs(orgId, {
        // The agent ships this Kubernetes deployment ID under the
        // `deployment_id` Loki stream label.
        query: `{deployment_id="${deploymentId}"${escapedPod ? `,pod="${escapedPod}"` : ""}}`,
        start: "-1h",
        limit: 100,
        direction: "backward",
      }),
    enabled: enabled && !!orgId && !!deploymentId,
    refetchInterval: 30000, // Refresh every 30 seconds
  });
}

// Hook to fetch deployment metrics
function useDeploymentMetrics(orgId: string, deploymentId: string, enabled: boolean) {
  return useQuery({
    queryKey: ["deploymentMetrics", orgId, deploymentId],
    queryFn: () => observabilityApi.getResourceMetrics(orgId, "deployment", deploymentId),
    enabled: enabled && !!orgId && !!deploymentId,
    refetchInterval: 60000, // Refresh every minute
  });
}

// Hook to fetch deployment domains
function useDeploymentDomains(orgId: string, deploymentId: string, enabled: boolean) {
  return useQuery({
    queryKey: ["deploymentDomains", orgId, deploymentId],
    queryFn: () => domainsApi.listByDeployment(orgId, deploymentId),
    enabled: enabled && !!orgId && !!deploymentId,
  });
}

// Domain verification status badge
function DomainVerificationBadge({ status }: { status: string }) {
  const variants: Record<string, { variant: "default" | "secondary" | "destructive" | "outline"; label: string }> = {
    [VerificationStatus.VERIFIED]: { variant: "default", label: "Verified" },
    [VerificationStatus.PENDING]: { variant: "secondary", label: "Pending" },
    [VerificationStatus.VERIFYING]: { variant: "outline", label: "Verifying" },
    [VerificationStatus.FAILED]: { variant: "destructive", label: "Failed" },
  };
  const config = variants[status] || { variant: "secondary" as const, label: status };
  return <Badge variant={config.variant}>{config.label}</Badge>;
}

// Certificate status badge
function CertificateBadge({ status }: { status: string }) {
  const variants: Record<string, { variant: "default" | "secondary" | "destructive" | "outline"; label: string }> = {
    [CertificateStatus.ACTIVE]: { variant: "default", label: "Active" },
    [CertificateStatus.PENDING]: { variant: "secondary", label: "Pending" },
    [CertificateStatus.ISSUING]: { variant: "outline", label: "Issuing" },
    [CertificateStatus.EXPIRED]: { variant: "destructive", label: "Expired" },
    [CertificateStatus.FAILED]: { variant: "destructive", label: "Failed" },
  };
  const config = variants[status] || { variant: "secondary" as const, label: status };
  return <Badge variant={config.variant}>{config.label}</Badge>;
}

export default function DeploymentDetailPage() {
  const params = useParams();
  const deploymentId = params.deploymentId as string;
  const { organization } = useOrganization();
  const orgId = organization?.id || "";
  const queryClient = useQueryClient();

  const { data: deployment, isLoading, error, refetch } = useDeployment(orgId, deploymentId);
  const { data: releases } = useReleases(orgId, deploymentId);
  const rollback = useRollback(orgId, deploymentId);
  const retryBuild = useRetryBuild(orgId, deploymentId);
  const updateDeployment = useUpdateDeployment(orgId, deploymentId);
  const podsQuery = useClusterPods(orgId, deployment?.clusterId || "");

  // Edit resources state
  const [editingResources, setEditingResources] = React.useState(false);
  const [editForm, setEditForm] = React.useState({
    cpuRequest: "",
    cpuLimit: "",
    memoryRequest: "",
    memoryLimit: "",
    port: "",
    replicas: "",
    autoscalingEnabled: false,
    minReplicas: "",
    maxReplicas: "",
    cpuTargetPercent: "",
    // Health probes
    livenessPath: "",
    livenessPort: "",
    readinessPath: "",
    readinessPort: "",
    startupPath: "",
    startupPort: "",
    startupFailureThreshold: "",
    // Service account
    serviceAccountName: "",
  });
  
  // State for active tab to enable lazy loading of observability data
  const [activeTab, setActiveTab] = React.useState("releases");
  const [selectedLogPod, setSelectedLogPod] = React.useState("");
  const validTabs = ["releases", "domains", "logs", "pods", "metrics", "config"];
  React.useEffect(() => {
    const query = new URLSearchParams(window.location.search);
    const tab = query.get("tab");
    if (tab && validTabs.includes(tab)) setActiveTab(tab);
    setSelectedLogPod(query.get("pod") || "");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  
  const { data: logs, isLoading: logsLoading, error: logsError } = useDeploymentLogs(
    orgId,
    deploymentId,
    selectedLogPod,
    activeTab === "logs"
  );
  const { data: metrics, isLoading: metricsLoading, error: metricsError } = useDeploymentMetrics(
    orgId,
    deploymentId,
    activeTab === "metrics"
  );
  
  // Domains state and queries
  const { data: domains, isLoading: domainsLoading } = useDeploymentDomains(
    orgId,
    deploymentId,
    activeTab === "domains"
  );
  
  const [newDomain, setNewDomain] = React.useState("");
  const [copiedDns, setCopiedDns] = React.useState<string | null>(null);
  
  // Domain mutations
  const createDomain = useMutation({
    mutationFn: (domain: string) => domainsApi.create(orgId, { deploymentId, domain }),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["deploymentDomains", orgId, deploymentId] });
      setNewDomain("");
      toast({ title: "Domain added", description: "Configure the DNS records below to verify ownership." });
    },
    onError: (error: Error) => {
      toast({ title: "Failed to add domain", description: error.message, variant: "destructive" });
    },
  });
  
  const deleteDomain = useMutation({
    mutationFn: (domainId: string) => domainsApi.delete(orgId, domainId),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["deploymentDomains", orgId, deploymentId] });
      toast({ title: "Domain removed" });
    },
    onError: (error: Error) => {
      toast({ title: "Failed to remove domain", description: error.message, variant: "destructive" });
    },
  });
  
  const verifyDomain = useMutation({
    mutationFn: (domainId: string) => domainsApi.verify(orgId, domainId),
    onSuccess: (data) => {
      queryClient.invalidateQueries({ queryKey: ["deploymentDomains", orgId, deploymentId] });
      if (data.verificationStatus === VerificationStatus.VERIFIED) {
        toast({ title: "Domain verified!", description: "You can now issue a TLS certificate." });
      } else {
        toast({ title: "Verification in progress", description: "DNS records not found yet. Please wait for propagation." });
      }
    },
    onError: (error: Error) => {
      toast({ title: "Verification failed", description: error.message, variant: "destructive" });
    },
  });
  
  const issueCertificate = useMutation({
    mutationFn: (domainId: string) => domainsApi.issueCertificate(orgId, domainId),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["deploymentDomains", orgId, deploymentId] });
      toast({ title: "Certificate issued", description: "Your domain is now secured with TLS." });
    },
    onError: (error: Error) => {
      toast({ title: "Failed to issue certificate", description: error.message, variant: "destructive" });
    },
  });
  
  const copyDnsValue = (value: string, id: string) => {
    navigator.clipboard.writeText(value);
    setCopiedDns(id);
    setTimeout(() => setCopiedDns(null), 2000);
  };

  if (isLoading) {
    return <LoadingState message="Loading deployment..." />;
  }

  if (error || !deployment) {
    return <ErrorState onRetry={() => refetch()} />;
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title={deployment.image.split(":")[0].split("/").pop() || "Deployment"}
        description={deployment.image}
        action={
          <div className="flex items-center gap-2">
            <DeploymentStatusBadge status={deployment.status} />
            {/* build_failed: offer retry; failed/rolled_back: offer rollback; awaiting_build: no action */}
            {deployment.status === "build_failed" && (
              <ConfirmDialog
                trigger={
                  <Button variant="outline">
                    <RefreshCw className="mr-2 h-4 w-4" />
                    Retry Build
                  </Button>
                }
                title="Retry Build"
                description="This will trigger a new build from the source repository. Are you sure?"
                confirmLabel="Retry"
                onConfirm={async () => {
                  await retryBuild.mutateAsync(undefined);
                }}
              />
            )}
            {(deployment.status === "failed" || deployment.status === "rolled_back") && (
              <ConfirmDialog
                trigger={
                  <Button variant="outline">
                    <RotateCcw className="mr-2 h-4 w-4" />
                    Rollback
                  </Button>
                }
                title="Rollback Deployment"
                description="This will rollback to the previous release. Are you sure?"
                confirmLabel="Rollback"
                onConfirm={async () => {
                  await rollback.mutateAsync(undefined);
                }}
              />
            )}
          </div>
        }
      />

      <div className="grid gap-6 md:grid-cols-4">
        <Card>
          <CardHeader className="pb-2">
            <CardDescription>Status</CardDescription>
            <CardTitle className="text-2xl capitalize">{deployment.status}</CardTitle>
          </CardHeader>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <CardDescription>Replicas</CardDescription>
            <CardTitle className="text-2xl">
              {deployment.readyReplicas}/{deployment.desiredReplicas}
            </CardTitle>
          </CardHeader>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <CardDescription>Current Revision</CardDescription>
            <CardTitle className="text-2xl">
              #{deployment.currentRevision || "—"}
            </CardTitle>
          </CardHeader>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <CardDescription>Created</CardDescription>
            <CardTitle className="text-2xl">
              {formatRelativeTime(deployment.createdAt)}
            </CardTitle>
          </CardHeader>
        </Card>
      </div>

      <Tabs defaultValue="releases" value={activeTab} onValueChange={setActiveTab} className="space-y-6">
        <TabsList>
          <TabsTrigger value="releases" className="gap-2">
            <History className="h-4 w-4" />
            Releases
          </TabsTrigger>
          <TabsTrigger value="domains" className="gap-2">
            <Globe className="h-4 w-4" />
            Domains
          </TabsTrigger>
          <TabsTrigger value="logs" className="gap-2">
            <FileText className="h-4 w-4" />
            Logs
          </TabsTrigger>
          <TabsTrigger value="pods" className="gap-2">
            <Boxes className="h-4 w-4" />
            Pods
          </TabsTrigger>
          <TabsTrigger value="metrics" className="gap-2">
            <BarChart3 className="h-4 w-4" />
            Metrics
          </TabsTrigger>
          <TabsTrigger value="config" className="gap-2">
            <Settings className="h-4 w-4" />
            Configuration
          </TabsTrigger>
        </TabsList>

        <TabsContent value="releases" className="space-y-4">
          <Card>
            <CardHeader>
              <CardTitle>Release History</CardTitle>
              <CardDescription>
                All revisions of this deployment
              </CardDescription>
            </CardHeader>
            <CardContent>
              {releases?.items && releases.items.length > 0 ? (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Revision</TableHead>
                      <TableHead>Image</TableHead>
                      <TableHead>Status</TableHead>
                      <TableHead>Started</TableHead>
                      <TableHead>Finished</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {releases.items.map((release) => (
                      <TableRow key={release.id}>
                        <TableCell className="font-medium">
                          #{release.revision}
                          {release.revision === deployment.currentRevision && (
                            <span className="ml-2 text-xs text-muted-foreground">
                              (current)
                            </span>
                          )}
                        </TableCell>
                        <TableCell className="font-mono text-sm">
                          {release.image}
                        </TableCell>
                        <TableCell>
                          <ReleaseStatusBadge status={release.status} />
                        </TableCell>
                        <TableCell className="text-muted-foreground">
                          {release.startedAt
                            ? formatRelativeTime(release.startedAt)
                            : "—"}
                        </TableCell>
                        <TableCell className="text-muted-foreground">
                          {release.finishedAt
                            ? formatRelativeTime(release.finishedAt)
                            : "—"}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              ) : (
                <p className="text-sm text-muted-foreground text-center py-8">
                  No releases yet
                </p>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="domains" className="space-y-4">
          {/* Add Domain Form */}
          <Card>
            <CardHeader>
              <CardTitle>Add Custom Domain</CardTitle>
              <CardDescription>
                Connect a custom domain to this deployment
              </CardDescription>
            </CardHeader>
            <CardContent>
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  if (newDomain.trim()) {
                    createDomain.mutate(newDomain.trim());
                  }
                }}
                className="flex gap-2"
              >
                <div className="flex-1">
                  <Input
                    placeholder="example.com or subdomain.example.com"
                    value={newDomain}
                    onChange={(e) => setNewDomain(e.target.value)}
                    disabled={createDomain.isPending}
                  />
                </div>
                <Button type="submit" disabled={!newDomain.trim() || createDomain.isPending}>
                  <Plus className="mr-2 h-4 w-4" />
                  Add Domain
                </Button>
              </form>
            </CardContent>
          </Card>

          {/* Domains List */}
          <Card>
            <CardHeader>
              <CardTitle>Custom Domains</CardTitle>
              <CardDescription>
                Domains attached to this deployment
              </CardDescription>
            </CardHeader>
            <CardContent>
              {domainsLoading ? (
                <div className="flex items-center justify-center py-8">
                  <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
                </div>
              ) : domains?.items && domains.items.length > 0 ? (
                <div className="space-y-4">
                  {domains.items.map((domain) => (
                    <Card key={domain.id} className="border-l-4 border-l-primary/20">
                      <CardHeader className="pb-2">
                        <div className="flex items-center justify-between">
                          <div className="flex items-center gap-2">
                            <Globe className="h-4 w-4 text-muted-foreground" />
                            <span className="font-mono font-medium">{domain.fullDomain}</span>
                            {domain.isPrimary && (
                              <Badge variant="outline" className="text-xs">Primary</Badge>
                            )}
                          </div>
                          <div className="flex items-center gap-2">
                            <DomainVerificationBadge status={domain.verificationStatus} />
                            {domain.certificate && (
                              <CertificateBadge status={domain.certificate.status} />
                            )}
                          </div>
                        </div>
                      </CardHeader>
                      <CardContent className="space-y-4">
                        {/* DNS Records for verification */}
                        {domain.verificationStatus !== VerificationStatus.VERIFIED && (
                          <div className="rounded-md border bg-muted/30 p-4 space-y-3">
                            <div className="flex items-center gap-2 text-sm font-medium">
                              <AlertCircle className="h-4 w-4 text-yellow-600" />
                              DNS Configuration Required
                            </div>
                            <p className="text-sm text-muted-foreground">
                              Add the following DNS TXT record to verify domain ownership:
                            </p>
                            <div className="grid gap-2">
                              <div className="flex items-center gap-2">
                                <Label className="w-20 text-xs text-muted-foreground">Name:</Label>
                                <code className="flex-1 px-2 py-1 bg-background rounded text-sm font-mono">
                                  {domain.dnsRecords.txtName}
                                </code>
                                <Button
                                  variant="ghost"
                                  size="sm"
                                  onClick={() => copyDnsValue(domain.dnsRecords.txtName, `${domain.id}-name`)}
                                >
                                  {copiedDns === `${domain.id}-name` ? (
                                    <Check className="h-4 w-4" />
                                  ) : (
                                    <Copy className="h-4 w-4" />
                                  )}
                                </Button>
                              </div>
                              <div className="flex items-center gap-2">
                                <Label className="w-20 text-xs text-muted-foreground">Value:</Label>
                                <code className="flex-1 px-2 py-1 bg-background rounded text-sm font-mono truncate">
                                  {domain.dnsRecords.txtValue}
                                </code>
                                <Button
                                  variant="ghost"
                                  size="sm"
                                  onClick={() => copyDnsValue(domain.dnsRecords.txtValue, `${domain.id}-value`)}
                                >
                                  {copiedDns === `${domain.id}-value` ? (
                                    <Check className="h-4 w-4" />
                                  ) : (
                                    <Copy className="h-4 w-4" />
                                  )}
                                </Button>
                              </div>
                            </div>
                          </div>
                        )}

                        {/* Certificate info */}
                        {domain.certificate && domain.certificate.status === CertificateStatus.ACTIVE && (
                          <div className="flex items-center gap-2 text-sm text-green-600">
                            <ShieldCheck className="h-4 w-4" />
                            <span>
                              TLS certificate active
                              {domain.certificate.daysToExpiry !== undefined && (
                                <span className="text-muted-foreground ml-1">
                                  (expires in {domain.certificate.daysToExpiry} days)
                                </span>
                              )}
                            </span>
                          </div>
                        )}

                        {/* Actions */}
                        <div className="flex items-center gap-2 pt-2">
                          {domain.verificationStatus !== VerificationStatus.VERIFIED && (
                            <Button
                              variant="outline"
                              size="sm"
                              onClick={() => verifyDomain.mutate(domain.id)}
                              disabled={verifyDomain.isPending}
                            >
                              {verifyDomain.isPending ? (
                                <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                              ) : (
                                <RefreshCw className="mr-2 h-4 w-4" />
                              )}
                              Verify DNS
                            </Button>
                          )}
                          {domain.verificationStatus === VerificationStatus.VERIFIED && !domain.certificate && (
                            <Button
                              variant="outline"
                              size="sm"
                              onClick={() => issueCertificate.mutate(domain.id)}
                              disabled={issueCertificate.isPending}
                            >
                              {issueCertificate.isPending ? (
                                <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                              ) : (
                                <ShieldCheck className="mr-2 h-4 w-4" />
                              )}
                              Issue Certificate
                            </Button>
                          )}
                          {domain.verificationStatus === VerificationStatus.VERIFIED && 
                           domain.certificate?.status === CertificateStatus.EXPIRED && (
                            <Button
                              variant="outline"
                              size="sm"
                              onClick={() => issueCertificate.mutate(domain.id)}
                              disabled={issueCertificate.isPending}
                            >
                              {issueCertificate.isPending ? (
                                <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                              ) : (
                                <RefreshCw className="mr-2 h-4 w-4" />
                              )}
                              Renew Certificate
                            </Button>
                          )}
                          <ConfirmDialog
                            trigger={
                              <Button variant="ghost" size="sm" className="text-destructive">
                                <Trash2 className="mr-2 h-4 w-4" />
                                Remove
                              </Button>
                            }
                            title="Remove Domain"
                            description={`Remove ${domain.fullDomain} from this deployment? This will also delete any associated certificates.`}
                            confirmLabel="Remove"
                            variant="destructive"
                            onConfirm={() => deleteDomain.mutate(domain.id)}
                          />
                        </div>
                      </CardContent>
                    </Card>
                  ))}
                </div>
              ) : (
                <p className="text-sm text-muted-foreground text-center py-8">
                  No custom domains configured. Add a domain above to get started.
                </p>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="pods" className="space-y-4">
          <Card>
            <CardHeader>
              <CardTitle>Deployment Pods</CardTitle>
              <CardDescription>Select a pod to open its logs</CardDescription>
            </CardHeader>
            <CardContent>
              <PodInventoryTable
                pods={(podsQuery.data?.items ?? []).filter((pod) => pod.deploymentId === deploymentId)}
                loading={podsQuery.isLoading}
                error={!!podsQuery.error}
                onRetry={() => podsQuery.refetch()}
                deploymentLogsHref={(pod) => `?tab=logs&pod=${encodeURIComponent(pod.name)}`}
                editResourcesHref={() => "?tab=config"}
              />
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="logs" className="space-y-4">
          <Card>
            <CardHeader>
              <CardTitle>Recent Logs</CardTitle>
              <CardDescription>
                Log output from this deployment (last hour)
                {selectedLogPod && ` · pod ${selectedLogPod}`}
              </CardDescription>
            </CardHeader>
            <CardContent>
              {logsLoading ? (
                <div className="flex items-center justify-center py-8">
                  <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
                </div>
              ) : logsError ? (
                <p className="text-sm text-muted-foreground text-center py-8">
                  Unable to load logs. Observability backend may not be configured.
                </p>
              ) : logs?.data?.result && logs.data.result.length > 0 ? (
                <div className="max-h-[500px] overflow-auto rounded-md border bg-muted/30 p-4">
                  <pre className="font-mono text-xs leading-relaxed whitespace-pre-wrap">
                    {logs.data.result
                      .flatMap((stream) =>
                        stream.values.map(([timestamp, line]) => {
                          const date = new Date(parseInt(timestamp) / 1000000);
                          return `[${date.toLocaleTimeString()}] ${line}`;
                        })
                      )
                      .join("\n")}
                  </pre>
                </div>
              ) : (
                <p className="text-sm text-muted-foreground text-center py-8">
                  No logs found for this deployment in the last hour
                </p>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="metrics" className="space-y-4">
          <Card>
            <CardHeader>
              <CardTitle>Resource Metrics</CardTitle>
              <CardDescription>
                Current resource utilization for this deployment
              </CardDescription>
            </CardHeader>
            <CardContent>
              {metricsLoading ? (
                <div className="flex items-center justify-center py-8">
                  <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
                </div>
              ) : metricsError ? (
                <p className="text-sm text-muted-foreground text-center py-8">
                  Unable to load metrics. Observability backend may not be configured.
                </p>
              ) : metrics && Object.keys(metrics.metrics).length > 0 ? (
                <div className="grid gap-6 md:grid-cols-2 lg:grid-cols-3">
                  {Object.entries(metrics.metrics).map(([name, metric]) => (
                    <Card key={name}>
                      <CardHeader className="pb-2">
                        <CardDescription className="capitalize">
                          {name.replace(/_/g, " ")}
                        </CardDescription>
                        <CardTitle className="text-2xl">
                          {metric.value.toFixed(2)}
                          {metric.unit && (
                            <span className="text-sm font-normal text-muted-foreground ml-1">
                              {metric.unit}
                            </span>
                          )}
                        </CardTitle>
                      </CardHeader>
                      {metric.threshold && (
                        <CardContent className="pt-0">
                          <span
                            className={`text-xs font-medium ${
                              metric.threshold === "critical"
                                ? "text-destructive"
                                : metric.threshold === "warning"
                                ? "text-yellow-600"
                                : "text-green-600"
                            }`}
                          >
                            {metric.threshold.toUpperCase()}
                          </span>
                        </CardContent>
                      )}
                    </Card>
                  ))}
                </div>
              ) : (
                <p className="text-sm text-muted-foreground text-center py-8">
                  No metrics available for this deployment
                </p>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="config" className="space-y-4">
          <Card>
            <CardHeader className="flex flex-row items-center justify-between space-y-0">
              <CardTitle>Resource Configuration</CardTitle>
              {!editingResources && (
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    setEditForm({
                      cpuRequest: deployment.cpuRequest || "",
                      cpuLimit: deployment.cpuLimit || "",
                      memoryRequest: deployment.memoryRequest || "",
                      memoryLimit: deployment.memoryLimit || "",
                      port: deployment.port ? String(deployment.port) : "",
                      replicas: String(deployment.replicas),
                      autoscalingEnabled: deployment.autoscalingEnabled ?? false,
                      minReplicas: deployment.minReplicas ? String(deployment.minReplicas) : "",
                      maxReplicas: deployment.maxReplicas ? String(deployment.maxReplicas) : "",
                      cpuTargetPercent: deployment.cpuTargetPercent ? String(deployment.cpuTargetPercent) : "",
                      livenessPath: deployment.livenessProbe?.path ?? "",
                      livenessPort: deployment.livenessProbe?.port ? String(deployment.livenessProbe.port) : "",
                      readinessPath: deployment.readinessProbe?.path ?? "",
                      readinessPort: deployment.readinessProbe?.port ? String(deployment.readinessProbe.port) : "",
                      startupPath: deployment.startupProbe?.path ?? "",
                      startupPort: deployment.startupProbe?.port ? String(deployment.startupProbe.port) : "",
                      startupFailureThreshold: deployment.startupProbe?.failureThreshold ? String(deployment.startupProbe.failureThreshold) : "",
                      serviceAccountName: deployment.serviceAccountName ?? "",
                    });
                    setEditingResources(true);
                  }}
                >
                  <Pencil className="mr-2 h-4 w-4" />
                  Edit
                </Button>
              )}
            </CardHeader>
            <CardContent>
              {editingResources ? (
                <form
                  className="space-y-4"
                  onSubmit={async (e) => {
                    e.preventDefault();
                    // Build liveness probe if path is set
                    const livenessProbe = editForm.livenessPath
                      ? { path: editForm.livenessPath, port: editForm.livenessPort ? Number(editForm.livenessPort) : undefined }
                      : undefined;
                    const readinessProbe = editForm.readinessPath
                      ? { path: editForm.readinessPath, port: editForm.readinessPort ? Number(editForm.readinessPort) : undefined }
                      : undefined;
                    const startupProbe = editForm.startupPath
                      ? { path: editForm.startupPath, port: editForm.startupPort ? Number(editForm.startupPort) : undefined, failureThreshold: editForm.startupFailureThreshold ? Number(editForm.startupFailureThreshold) : undefined }
                      : undefined;
                    await updateDeployment.mutateAsync({
                      cpuRequest: editForm.cpuRequest || undefined,
                      cpuLimit: editForm.cpuLimit || undefined,
                      memoryRequest: editForm.memoryRequest || undefined,
                      memoryLimit: editForm.memoryLimit || undefined,
                      port: editForm.port ? Number(editForm.port) : undefined,
                      replicas: !editForm.autoscalingEnabled && editForm.replicas ? Number(editForm.replicas) : undefined,
                      autoscalingEnabled: editForm.autoscalingEnabled,
                      minReplicas: editForm.autoscalingEnabled && editForm.minReplicas ? Number(editForm.minReplicas) : undefined,
                      maxReplicas: editForm.autoscalingEnabled && editForm.maxReplicas ? Number(editForm.maxReplicas) : undefined,
                      cpuTargetPercent: editForm.autoscalingEnabled && editForm.cpuTargetPercent ? Number(editForm.cpuTargetPercent) : undefined,
                      livenessProbe,
                      readinessProbe,
                      startupProbe,
                      serviceAccountName: editForm.serviceAccountName || undefined,
                    });
                    setEditingResources(false);
                  }}
                >
                  <div className="grid grid-cols-2 gap-4">
                    <div className="space-y-1">
                      <Label htmlFor="edit-cpu-request" className="text-sm text-muted-foreground">CPU Request</Label>
                      <Input
                        id="edit-cpu-request"
                        value={editForm.cpuRequest}
                        onChange={(e) => setEditForm((f) => ({ ...f, cpuRequest: e.target.value }))}
                        placeholder="100m"
                        className="font-mono"
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="edit-cpu-limit" className="text-sm text-muted-foreground">CPU Limit</Label>
                      <Input
                        id="edit-cpu-limit"
                        value={editForm.cpuLimit}
                        onChange={(e) => setEditForm((f) => ({ ...f, cpuLimit: e.target.value }))}
                        placeholder="500m"
                        className="font-mono"
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="edit-mem-request" className="text-sm text-muted-foreground">Memory Request</Label>
                      <Input
                        id="edit-mem-request"
                        value={editForm.memoryRequest}
                        onChange={(e) => setEditForm((f) => ({ ...f, memoryRequest: e.target.value }))}
                        placeholder="128Mi"
                        className="font-mono"
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="edit-mem-limit" className="text-sm text-muted-foreground">Memory Limit</Label>
                      <Input
                        id="edit-mem-limit"
                        value={editForm.memoryLimit}
                        onChange={(e) => setEditForm((f) => ({ ...f, memoryLimit: e.target.value }))}
                        placeholder="512Mi"
                        className="font-mono"
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="edit-port" className="text-sm text-muted-foreground">Port</Label>
                      <Input
                        id="edit-port"
                        type="number"
                        value={editForm.port}
                        onChange={(e) => setEditForm((f) => ({ ...f, port: e.target.value }))}
                        placeholder="80"
                        className="font-mono"
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="edit-replicas" className="text-sm text-muted-foreground">
                        Replicas {editForm.autoscalingEnabled && <span className="text-xs text-muted-foreground">(ignored when autoscaling)</span>}
                      </Label>
                      <Input
                        id="edit-replicas"
                        type="number"
                        value={editForm.replicas}
                        onChange={(e) => setEditForm((f) => ({ ...f, replicas: e.target.value }))}
                        placeholder="1"
                        className="font-mono"
                        disabled={editForm.autoscalingEnabled}
                      />
                    </div>
                  </div>

                  {/* Autoscaling (Phase 4.3) */}
                  <div className="border rounded-md p-4 space-y-3">
                    <div className="flex items-center justify-between">
                      <div>
                        <p className="text-sm font-medium">Autoscaling (HPA)</p>
                        <p className="text-xs text-muted-foreground">Automatically scale replicas based on CPU usage</p>
                      </div>
                      <button
                        type="button"
                        role="switch"
                        aria-checked={editForm.autoscalingEnabled}
                        onClick={() => setEditForm((f) => ({ ...f, autoscalingEnabled: !f.autoscalingEnabled }))}
                        className={`relative inline-flex h-5 w-9 items-center rounded-full transition-colors focus:outline-none ${editForm.autoscalingEnabled ? "bg-primary" : "bg-muted"}`}
                      >
                        <span className={`inline-block h-4 w-4 rounded-full bg-white shadow transition-transform ${editForm.autoscalingEnabled ? "translate-x-5" : "translate-x-0.5"}`} />
                      </button>
                    </div>
                    {editForm.autoscalingEnabled && (
                      <div className="grid grid-cols-3 gap-3">
                        <div className="space-y-1">
                          <Label className="text-sm text-muted-foreground">Min Replicas</Label>
                          <Input
                            type="number"
                            value={editForm.minReplicas}
                            onChange={(e) => setEditForm((f) => ({ ...f, minReplicas: e.target.value }))}
                            placeholder="1"
                            className="font-mono"
                          />
                        </div>
                        <div className="space-y-1">
                          <Label className="text-sm text-muted-foreground">Max Replicas</Label>
                          <Input
                            type="number"
                            value={editForm.maxReplicas}
                            onChange={(e) => setEditForm((f) => ({ ...f, maxReplicas: e.target.value }))}
                            placeholder="10"
                            className="font-mono"
                          />
                        </div>
                        <div className="space-y-1">
                          <Label className="text-sm text-muted-foreground">CPU Target (%)</Label>
                          <Input
                            type="number"
                            value={editForm.cpuTargetPercent}
                            onChange={(e) => setEditForm((f) => ({ ...f, cpuTargetPercent: e.target.value }))}
                            placeholder="80"
                            min="1"
                            max="100"
                            className="font-mono"
                          />
                        </div>
                      </div>
                    )}
                  </div>

                  {/* Health Probes (Phase 4.4) */}
                  <div className="border rounded-md p-4 space-y-3">
                    <p className="text-sm font-medium">Health Probes</p>
                    <div className="grid grid-cols-2 gap-3">
                      <div className="space-y-1">
                        <Label className="text-sm text-muted-foreground">Liveness Path</Label>
                        <Input
                          value={editForm.livenessPath}
                          onChange={(e) => setEditForm((f) => ({ ...f, livenessPath: e.target.value }))}
                          placeholder="/healthz"
                          className="font-mono"
                        />
                      </div>
                      <div className="space-y-1">
                        <Label className="text-sm text-muted-foreground">Readiness Path</Label>
                        <Input
                          value={editForm.readinessPath}
                          onChange={(e) => setEditForm((f) => ({ ...f, readinessPath: e.target.value }))}
                          placeholder="/ready"
                          className="font-mono"
                        />
                      </div>
                      <div className="space-y-1">
                        <Label className="text-sm text-muted-foreground">Startup Path</Label>
                        <Input
                          value={editForm.startupPath}
                          onChange={(e) => setEditForm((f) => ({ ...f, startupPath: e.target.value }))}
                          placeholder="/startup"
                          className="font-mono"
                        />
                      </div>
                      <div className="space-y-1">
                        <Label className="text-sm text-muted-foreground">Startup Failure Threshold</Label>
                        <Input
                          type="number"
                          value={editForm.startupFailureThreshold}
                          onChange={(e) => setEditForm((f) => ({ ...f, startupFailureThreshold: e.target.value }))}
                          placeholder="30"
                          className="font-mono"
                        />
                      </div>
                    </div>
                  </div>

                  {/* Service Account (Phase 4.5) */}
                  <div className="space-y-1">
                    <Label className="text-sm text-muted-foreground">Kubernetes Service Account</Label>
                    <Input
                      value={editForm.serviceAccountName}
                      onChange={(e) => setEditForm((f) => ({ ...f, serviceAccountName: e.target.value }))}
                      placeholder="default"
                      className="font-mono"
                    />
                    <p className="text-xs text-muted-foreground">Leave blank to use the default service account</p>
                  </div>

                  <div className="flex gap-2 pt-2">
                    <Button type="submit" size="sm" loading={updateDeployment.isPending}>
                      Save Changes
                    </Button>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => setEditingResources(false)}
                      disabled={updateDeployment.isPending}
                    >
                      Cancel
                    </Button>
                  </div>
                </form>
              ) : (
                <div className="space-y-4">
                  <dl className="grid grid-cols-2 gap-4">
                    <div>
                      <dt className="text-sm text-muted-foreground">CPU Request</dt>
                      <dd className="font-mono">{deployment.cpuRequest || "—"}</dd>
                    </div>
                    <div>
                      <dt className="text-sm text-muted-foreground">CPU Limit</dt>
                      <dd className="font-mono">{deployment.cpuLimit || "—"}</dd>
                    </div>
                    <div>
                      <dt className="text-sm text-muted-foreground">Memory Request</dt>
                      <dd className="font-mono">{deployment.memoryRequest || "—"}</dd>
                    </div>
                    <div>
                      <dt className="text-sm text-muted-foreground">Memory Limit</dt>
                      <dd className="font-mono">{deployment.memoryLimit || "—"}</dd>
                    </div>
                    <div>
                      <dt className="text-sm text-muted-foreground">Port</dt>
                      <dd className="font-mono">{deployment.port || "—"}</dd>
                    </div>
                    <div>
                      <dt className="text-sm text-muted-foreground">Replicas</dt>
                      <dd className="font-mono">
                        {deployment.autoscalingEnabled
                          ? `HPA: ${deployment.minReplicas ?? "?"}–${deployment.maxReplicas ?? "?"} (CPU ${deployment.cpuTargetPercent ?? "?"}%)`
                          : deployment.replicas}
                      </dd>
                    </div>
                  </dl>

                  {/* Probes summary */}
                  {(deployment.livenessProbe || deployment.readinessProbe || deployment.startupProbe) && (
                    <div className="border rounded-md p-3 space-y-1">
                      <p className="text-xs font-medium text-muted-foreground uppercase tracking-wide">Health Probes</p>
                      {deployment.livenessProbe && (
                        <p className="text-sm font-mono">Liveness: {deployment.livenessProbe.path}</p>
                      )}
                      {deployment.readinessProbe && (
                        <p className="text-sm font-mono">Readiness: {deployment.readinessProbe.path}</p>
                      )}
                      {deployment.startupProbe && (
                        <p className="text-sm font-mono">Startup: {deployment.startupProbe.path}</p>
                      )}
                    </div>
                  )}

                  {deployment.serviceAccountName && (
                    <div>
                      <dt className="text-sm text-muted-foreground">Service Account</dt>
                      <dd className="font-mono">{deployment.serviceAccountName}</dd>
                    </div>
                  )}
                </div>
              )}
            </CardContent>
          </Card>

          {deployment.envVars && deployment.envVars.length > 0 && (
            <Card>
              <CardHeader>
                <CardTitle>Environment Variables</CardTitle>
              </CardHeader>
              <CardContent>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Name</TableHead>
                      <TableHead>Value</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {deployment.envVars.map((env, i) => (
                      <TableRow key={i}>
                        <TableCell className="font-mono">{env.name}</TableCell>
                        <TableCell className="font-mono text-muted-foreground">
                          ••••••••
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </CardContent>
            </Card>
          )}
        </TabsContent>
      </Tabs>
    </div>
  );
}
