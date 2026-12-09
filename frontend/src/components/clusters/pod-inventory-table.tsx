"use client";

import { AlertTriangle, Pencil, ShieldOff, RefreshCw } from "lucide-react";
import type { ClusterPod, PodContainer } from "@/types/api";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
import { EmptyState } from "@/components/shared/empty-state";
import { ErrorState } from "@/components/shared/error-state";
import { LoadingState } from "@/components/shared/loading-state";
import { formatRelativeTime } from "@/lib/utils";
import {
  formatBytes,
  formatMillicores,
  parseCpuMillicores,
  parseMemoryBytes,
  usagePercentOf,
} from "@/lib/k8s-resources";

interface Props {
  pods: ClusterPod[];
  loading?: boolean;
  error?: boolean;
  onRetry?: () => void;
  namespace?: string;
  phase?: string;
  onNamespaceChange?: (value: string) => void;
  onPhaseChange?: (value: string) => void;
  deploymentLogsHref?: (pod: ClusterPod) => string;
  /**
   * Returns the href for an "Edit resources" link into the owning
   * deployment's Configuration tab, or undefined/empty to suppress the link
   * (e.g. for pods not labelled bdsplatform.io/deployment-id). This table
   * never writes anything itself — it only ever navigates elsewhere.
   */
  editResourcesHref?: (pod: ClusterPod) => string | undefined;
}

// RESTART_WARNING_THRESHOLD flags a container as a concern once it has
// restarted this many times, independent of usage/termination signals.
const RESTART_WARNING_THRESHOLD = 5;
// USAGE_WARNING_PERCENT flags a container whose live usage is approaching
// its configured limit, ahead of an actual OOM/throttling event.
const USAGE_WARNING_PERCENT = 85;

interface ContainerWarning {
  reason: string;
}

function containerWarning(c: PodContainer): ContainerWarning | undefined {
  if (c.lastTerminationReason === "OOMKilled") return { reason: "OOMKilled" };
  const cpuPct = usagePercentOf(c.usageCpuMillicores, parseCpuMillicores(c.limitsCpu));
  const memPct = usagePercentOf(c.usageMemoryBytes, parseMemoryBytes(c.limitsMemory));
  if ((cpuPct ?? 0) >= USAGE_WARNING_PERCENT || (memPct ?? 0) >= USAGE_WARNING_PERCENT) {
    return { reason: "High usage" };
  }
  if (c.restartCount >= RESTART_WARNING_THRESHOLD) return { reason: "Frequent restarts" };
  return undefined;
}

function ContainerResourceRow({ container }: { container: PodContainer }) {
  const warning = containerWarning(container);
  const cpuPct = usagePercentOf(container.usageCpuMillicores, parseCpuMillicores(container.limitsCpu));
  const memPct = usagePercentOf(container.usageMemoryBytes, parseMemoryBytes(container.limitsMemory));
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs py-0.5">
      <span className="font-mono font-medium">{container.name}</span>
      <span className="text-muted-foreground">
        cpu {formatMillicores(container.usageCpuMillicores)} used · {container.requestsCpu || "—"}→{container.limitsCpu || "—"}
        {cpuPct !== undefined && ` (${cpuPct.toFixed(0)}%)`}
      </span>
      <span className="text-muted-foreground">
        mem {formatBytes(container.usageMemoryBytes)} used · {container.requestsMemory || "—"}→{container.limitsMemory || "—"}
        {memPct !== undefined && ` (${memPct.toFixed(0)}%)`}
      </span>
      {container.restartCount > 0 && (
        <span className="text-muted-foreground">restarts {container.restartCount}</span>
      )}
      {warning && (
        <TooltipProvider>
          <Tooltip>
            <TooltipTrigger asChild>
              <Badge variant="destructive" className="gap-1">
                <AlertTriangle className="h-3 w-3" />
                {warning.reason}
              </Badge>
            </TooltipTrigger>
            <TooltipContent>
              {warning.reason === "OOMKilled"
                ? `Last terminated: OOMKilled${container.lastExitCode !== undefined ? ` (exit ${container.lastExitCode})` : ""}`
                : warning.reason === "High usage"
                ? "Live usage is at or above 85% of the configured limit"
                : `Restarted ${container.restartCount} times`}
            </TooltipContent>
          </Tooltip>
        </TooltipProvider>
      )}
    </div>
  );
}

export function PodInventoryTable({
  pods, loading, error, onRetry, namespace = "all", phase = "all",
  onNamespaceChange, onPhaseChange, deploymentLogsHref, editResourcesHref,
}: Props) {
  if (loading) return <LoadingState message="Loading pods..." />;
  if (error) return <ErrorState onRetry={onRetry} />;

  const namespaces = [...new Set(pods.map((pod) => pod.namespace))].sort();
  const visiblePods = pods.filter((pod) =>
    (namespace === "all" || pod.namespace === namespace) &&
    (phase === "all" || pod.phase === phase)
  );
  // The agent refreshes pod-inventory snapshots on its own interval
  // (>=30s), independent of this component's own data fetch, so the most
  // recent per-pod observedAt is a better "how fresh is this view" signal
  // than "when did the browser last fetch" would be.
  const lastUpdatedAt = pods.reduce<string | undefined>((latest, pod) => {
    if (!pod.observedAt) return latest;
    if (!latest || new Date(pod.observedAt) > new Date(latest)) return pod.observedAt;
    return latest;
  }, undefined);
  return (
    <div className="space-y-4">
      {pods.length > 0 && (
        <p className="text-xs text-muted-foreground">
          Last updated{" "}
          {lastUpdatedAt ? (
            <TooltipProvider>
              <Tooltip>
                <TooltipTrigger asChild>
                  <span className="font-medium cursor-default">{formatRelativeTime(lastUpdatedAt)}</span>
                </TooltipTrigger>
                <TooltipContent>{new Date(lastUpdatedAt).toLocaleString()}</TooltipContent>
              </Tooltip>
            </TooltipProvider>
          ) : (
            "—"
          )}
        </p>
      )}
      {(onNamespaceChange || onPhaseChange) && (
        <div className="flex flex-wrap items-center gap-3">
          {onNamespaceChange && (
            <Select value={namespace} onValueChange={onNamespaceChange}>
              <SelectTrigger className="w-52"><SelectValue placeholder="Namespace" /></SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All namespaces</SelectItem>
                {namespaces.map((item) => <SelectItem key={item} value={item}>{item}</SelectItem>)}
              </SelectContent>
            </Select>
          )}
          {onPhaseChange && (
            <Select value={phase} onValueChange={onPhaseChange}>
              <SelectTrigger className="w-44"><SelectValue placeholder="Phase" /></SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All phases</SelectItem>
                {["Pending", "Running", "Succeeded", "Failed", "Unknown"].map((item) => (
                  <SelectItem key={item} value={item}>{item}</SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
          {onRetry && <Button variant="outline" size="sm" onClick={onRetry}><RefreshCw className="mr-2 h-4 w-4" />Refresh</Button>}
        </div>
      )}
      {visiblePods.length === 0 ? (
        <EmptyState title="No pods found" description="No pods match the selected inventory filters." />
      ) : (
        <Table>
          <TableHeader><TableRow>
            <TableHead>Pod</TableHead><TableHead>Namespace</TableHead><TableHead>Phase</TableHead>
            <TableHead>Ready</TableHead><TableHead>Restarts</TableHead><TableHead>Node</TableHead>
            <TableHead>Age</TableHead><TableHead>Owner</TableHead>
            <TableHead>Resources (requests→limits, live usage)</TableHead>
            <TableHead>Actions</TableHead>
          </TableRow></TableHeader>
          <TableBody>
            {visiblePods.map((pod) => {
              const editHref = editResourcesHref?.(pod);
              return (
                <TableRow key={`${pod.namespace}/${pod.name}`}>
                  <TableCell className="font-medium align-top">
                    {deploymentLogsHref ? <a className="text-primary hover:underline" href={deploymentLogsHref(pod)}>{pod.name}</a> : pod.name}
                  </TableCell>
                  <TableCell className="align-top">{pod.namespace}</TableCell>
                  <TableCell className="align-top"><Badge variant={pod.phase === "Running" ? "default" : pod.phase === "Failed" ? "destructive" : "secondary"}>{pod.phase}</Badge></TableCell>
                  <TableCell className="align-top">{pod.readyContainers}/{pod.totalContainers}</TableCell>
                  <TableCell className="align-top">{pod.restartCount}</TableCell>
                  <TableCell className="align-top">{pod.node || "—"}</TableCell>
                  <TableCell className="align-top">{formatRelativeTime(pod.createdAt)}</TableCell>
                  <TableCell className="align-top">{pod.ownerKind && pod.ownerName ? `${pod.ownerKind}/${pod.ownerName}` : "—"}</TableCell>
                  <TableCell className="align-top min-w-[320px]">
                    {pod.containers && pod.containers.length > 0 ? (
                      <div className="space-y-1">
                        {pod.containers.map((c) => <ContainerResourceRow key={c.name} container={c} />)}
                      </div>
                    ) : (
                      <span className="text-xs text-muted-foreground">No container detail reported</span>
                    )}
                  </TableCell>
                  <TableCell className="align-top">
                    {editHref ? (
                      <Button asChild variant="outline" size="sm">
                        <a href={editHref}>
                          <Pencil className="mr-2 h-3.5 w-3.5" />
                          Edit resources
                        </a>
                      </Button>
                    ) : (
                      <TooltipProvider>
                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Badge variant="secondary" className="gap-1 cursor-default">
                              <ShieldOff className="h-3 w-3" />
                              Managed outside BDS
                            </Badge>
                          </TooltipTrigger>
                          <TooltipContent>
                            This pod has no bdsplatform.io/deployment-id label, so it isn&apos;t owned by a
                            BDS deployment. Resource edits must be made against its cluster workload directly.
                          </TooltipContent>
                        </Tooltip>
                      </TooltipProvider>
                    )}
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      )}
    </div>
  );
}
