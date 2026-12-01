"use client";

import { RefreshCw } from "lucide-react";
import type { ClusterPod } from "@/types/api";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { EmptyState } from "@/components/shared/empty-state";
import { ErrorState } from "@/components/shared/error-state";
import { LoadingState } from "@/components/shared/loading-state";
import { formatRelativeTime } from "@/lib/utils";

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
}

export function PodInventoryTable({
  pods, loading, error, onRetry, namespace = "all", phase = "all",
  onNamespaceChange, onPhaseChange, deploymentLogsHref,
}: Props) {
  if (loading) return <LoadingState message="Loading pods..." />;
  if (error) return <ErrorState onRetry={onRetry} />;

  const namespaces = [...new Set(pods.map((pod) => pod.namespace))].sort();
  const visiblePods = pods.filter((pod) =>
    (namespace === "all" || pod.namespace === namespace) &&
    (phase === "all" || pod.phase === phase)
  );
  return (
    <div className="space-y-4">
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
          </TableRow></TableHeader>
          <TableBody>
            {visiblePods.map((pod) => (
              <TableRow key={`${pod.namespace}/${pod.name}`}>
                <TableCell className="font-medium">
                  {deploymentLogsHref ? <a className="text-primary hover:underline" href={deploymentLogsHref(pod)}>{pod.name}</a> : pod.name}
                </TableCell>
                <TableCell>{pod.namespace}</TableCell>
                <TableCell><Badge variant={pod.phase === "Running" ? "default" : pod.phase === "Failed" ? "destructive" : "secondary"}>{pod.phase}</Badge></TableCell>
                <TableCell>{pod.readyContainers}/{pod.totalContainers}</TableCell>
                <TableCell>{pod.restartCount}</TableCell>
                <TableCell>{pod.node || "—"}</TableCell>
                <TableCell>{formatRelativeTime(pod.createdAt)}</TableCell>
                <TableCell>{pod.ownerKind && pod.ownerName ? `${pod.ownerKind}/${pod.ownerName}` : "—"}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </div>
  );
}
