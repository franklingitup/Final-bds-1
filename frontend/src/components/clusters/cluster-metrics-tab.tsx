"use client";

import * as React from "react";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useClusterMetricsSeries } from "@/hooks/use-clusters";
import { MetricsChartCard, type ChartLine } from "@/components/clusters/metrics-chart-card";
import { formatRelativeTime } from "@/lib/utils";

const RANGE_OPTIONS = [
  { value: "1h", label: "Last 1 hour" },
  { value: "6h", label: "Last 6 hours" },
  { value: "24h", label: "Last 24 hours" },
  { value: "7d", label: "Last 7 days" },
];

// The full set of non-GPU series the cluster Metrics tab requests. GPU
// series (cluster_gpu_*) are intentionally out of scope for this tab.
const ALL_SERIES = [
  "cluster_nodes_ready",
  "cluster_nodes_not_ready",
  "cluster_pods_pending",
  "cluster_pods_running",
  "cluster_pods_other",
  "cluster_cpu_used_cores",
  "cluster_cpu_requested_cores",
  "cluster_cpu_allocatable_cores",
  "cluster_memory_used_bytes",
  "cluster_memory_requested_bytes",
  "cluster_memory_allocatable_bytes",
  "cluster_volume_used_bytes",
  "cluster_volume_capacity_bytes",
  "cluster_network_rx_bytes_per_sec",
  "cluster_network_tx_bytes_per_sec",
];

function formatCores(v: number) {
  return `${v.toFixed(2)} cores`;
}

function formatBytesAsGi(v: number) {
  return `${(v / (1024 * 1024 * 1024)).toFixed(2)} GiB`;
}

function formatMBps(v: number) {
  return `${(v / (1024 * 1024)).toFixed(2)} MB/s`;
}

function formatCount(v: number) {
  return v.toLocaleString();
}

interface ClusterMetricsTabProps {
  orgId: string;
  clusterId: string;
}

export function ClusterMetricsTab({ orgId, clusterId }: ClusterMetricsTabProps) {
  const [range, setRange] = React.useState("1h");

  const { data, isLoading, isError, isFetching } = useClusterMetricsSeries(
    orgId,
    clusterId,
    range,
    ALL_SERIES
  );

  const series = data?.series;

  // The node-ready series is split per capacity_type by the backend, e.g.
  // "cluster_nodes_ready{capacity_type=on-demand}"; discover whichever keys
  // are actually present instead of hardcoding capacity types.
  const nodeLines = React.useMemo<ChartLine[]>(() => {
    if (!series) return [];
    const colors = ["#2563eb", "#f59e0b", "#6b7280"];
    const hasData = (k: string) => (series[k]?.length ?? 0) > 0;
    const readyKeys = Object.keys(series).filter((k) => k.startsWith("cluster_nodes_ready") && hasData(k));
    const notReadyKeys = Object.keys(series).filter(
      (k) => k.startsWith("cluster_nodes_not_ready") && hasData(k)
    );
    const lines: ChartLine[] = [];
    [...readyKeys, ...notReadyKeys].forEach((key, i) => {
      const capacityType = key.match(/capacity_type=([^}]+)/)?.[1];
      const status = key.startsWith("cluster_nodes_ready") ? "Ready" : "Not ready";
      lines.push({
        seriesKey: key,
        label: capacityType ? `${status} (${capacityType})` : status,
        color: colors[i % colors.length],
      });
    });
    return lines;
  }, [series]);

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <p className="text-sm text-muted-foreground">
          {data?.updatedAt
            ? `Last updated ${formatRelativeTime(data.updatedAt)}`
            : isFetching
            ? "Loading metrics…"
            : null}
        </p>
        <Select value={range} onValueChange={setRange}>
          <SelectTrigger className="w-[160px]">
            <SelectValue placeholder="Time range" />
          </SelectTrigger>
          <SelectContent>
            {RANGE_OPTIONS.map((opt) => (
              <SelectItem key={opt.value} value={opt.value}>
                {opt.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <MetricsChartCard
          title="Cluster Nodes"
          description="Ready/not-ready nodes by capacity type"
          variant="area"
          lines={nodeLines}
          seriesByKey={series}
          isLoading={isLoading}
          isError={isError}
          updatedAt={data?.updatedAt}
          valueFormatter={formatCount}
        />

        <MetricsChartCard
          title="Cluster Pods"
          description="Pods by phase"
          variant="area"
          lines={[
            { seriesKey: "cluster_pods_pending", label: "Pending", color: "#f59e0b" },
            { seriesKey: "cluster_pods_running", label: "Running", color: "#22c55e" },
            { seriesKey: "cluster_pods_other", label: "Other", color: "#6b7280" },
          ]}
          seriesByKey={series}
          isLoading={isLoading}
          isError={isError}
          updatedAt={data?.updatedAt}
          valueFormatter={formatCount}
        />

        <MetricsChartCard
          title="Cluster CPU Usage"
          unit="cores"
          description="Used / requested / allocatable"
          variant="line"
          lines={[
            { seriesKey: "cluster_cpu_used_cores", label: "Used", color: "#2563eb" },
            { seriesKey: "cluster_cpu_requested_cores", label: "Requested", color: "#f59e0b" },
            { seriesKey: "cluster_cpu_allocatable_cores", label: "Allocatable", color: "#6b7280" },
          ]}
          seriesByKey={series}
          isLoading={isLoading}
          isError={isError}
          updatedAt={data?.updatedAt}
          valueFormatter={formatCores}
        />

        <MetricsChartCard
          title="Cluster Memory Usage"
          unit="GiB"
          description="Used / requested / allocatable"
          variant="line"
          lines={[
            { seriesKey: "cluster_memory_used_bytes", label: "Used", color: "#2563eb" },
            { seriesKey: "cluster_memory_requested_bytes", label: "Requested", color: "#f59e0b" },
            { seriesKey: "cluster_memory_allocatable_bytes", label: "Allocatable", color: "#6b7280" },
          ]}
          seriesByKey={series}
          isLoading={isLoading}
          isError={isError}
          updatedAt={data?.updatedAt}
          valueFormatter={formatBytesAsGi}
        />

        <MetricsChartCard
          title="Cluster Volume Usage"
          unit="GiB"
          description="Node filesystem used / capacity"
          variant="line"
          lines={[
            { seriesKey: "cluster_volume_used_bytes", label: "Used", color: "#2563eb" },
            { seriesKey: "cluster_volume_capacity_bytes", label: "Capacity", color: "#6b7280" },
          ]}
          seriesByKey={series}
          isLoading={isLoading}
          isError={isError}
          updatedAt={data?.updatedAt}
          valueFormatter={formatBytesAsGi}
        />

        <MetricsChartCard
          title="Cluster Network Usage"
          unit="MB/s"
          description="Receive / transmit throughput"
          variant="line"
          lines={[
            { seriesKey: "cluster_network_rx_bytes_per_sec", label: "Receive", color: "#2563eb" },
            { seriesKey: "cluster_network_tx_bytes_per_sec", label: "Transmit", color: "#f59e0b" },
          ]}
          seriesByKey={series}
          isLoading={isLoading}
          isError={isError}
          updatedAt={data?.updatedAt}
          valueFormatter={formatMBps}
        />
      </div>
    </div>
  );
}
