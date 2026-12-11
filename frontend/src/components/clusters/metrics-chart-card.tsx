"use client";

import * as React from "react";
import {
  ResponsiveContainer,
  AreaChart,
  Area,
  LineChart,
  Line,
  XAxis,
  YAxis,
  Tooltip,
  Legend,
  CartesianGrid,
} from "recharts";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { EmptyState } from "@/components/shared/empty-state";
import { Skeleton } from "@/components/ui/skeleton";
import { Activity } from "lucide-react";
import { formatRelativeTime } from "@/lib/utils";
import type { ClusterSeriesPoint } from "@/types/api";

export interface ChartLine {
  /** Key into the series map returned by the metrics series API. */
  seriesKey: string;
  label: string;
  color: string;
}

interface MetricsChartCardProps {
  title: string;
  description?: string;
  unit?: string;
  /** "area" stacks lines (e.g. node/pod counts); "line" overlays them (e.g. used/requested/allocatable). */
  variant?: "area" | "line";
  lines: ChartLine[];
  seriesByKey: Record<string, ClusterSeriesPoint[]> | undefined;
  isLoading: boolean;
  isError: boolean;
  updatedAt?: string;
  valueFormatter?: (value: number) => string;
}

// mergeByTimestamp joins several named series (produced from the same
// request, so they share bucket boundaries) into one row per timestamp so
// recharts can plot them on a single shared X axis.
function mergeByTimestamp(
  lines: ChartLine[],
  seriesByKey: Record<string, ClusterSeriesPoint[]> | undefined
): Array<Record<string, number | string>> {
  if (!seriesByKey) return [];

  const rows = new Map<string, Record<string, number | string>>();
  for (const line of lines) {
    const points = seriesByKey[line.seriesKey] ?? [];
    for (const point of points) {
      const row = rows.get(point.timestamp) ?? { timestamp: point.timestamp };
      row[line.seriesKey] = point.value;
      rows.set(point.timestamp, row);
    }
  }

  return Array.from(rows.values()).sort((a, b) =>
    String(a.timestamp).localeCompare(String(b.timestamp))
  );
}

function hasAnyData(lines: ChartLine[], seriesByKey: Record<string, ClusterSeriesPoint[]> | undefined) {
  if (!seriesByKey) return false;
  return lines.some((line) => (seriesByKey[line.seriesKey]?.length ?? 0) > 0);
}

function formatTick(ts: string) {
  try {
    return new Date(ts).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  } catch {
    return ts;
  }
}

export function MetricsChartCard({
  title,
  description,
  unit,
  variant = "line",
  lines,
  seriesByKey,
  isLoading,
  isError,
  updatedAt,
  valueFormatter,
}: MetricsChartCardProps) {
  const data = React.useMemo(() => mergeByTimestamp(lines, seriesByKey), [lines, seriesByKey]);
  const empty = !isLoading && !isError && !hasAnyData(lines, seriesByKey);
  const formatValue = valueFormatter ?? ((v: number) => v.toLocaleString());

  const tooltipFormatter = (value: unknown, name: unknown): [string, string] => [
    formatValue(typeof value === "number" ? value : Number(value ?? 0)),
    lines.find((l) => l.seriesKey === name)?.label ?? String(name),
  ];

  return (
    <Card>
      <CardHeader className="pb-2">
        <div className="flex items-center justify-between">
          <div>
            <CardTitle className="text-base">
              {title}
              {unit ? <span className="ml-1 text-sm font-normal text-muted-foreground">({unit})</span> : null}
            </CardTitle>
            {description && <CardDescription>{description}</CardDescription>}
          </div>
          {updatedAt && !isLoading && (
            <span className="text-xs text-muted-foreground" title={new Date(updatedAt).toLocaleString()}>
              Updated {formatRelativeTime(updatedAt)}
            </span>
          )}
        </div>
      </CardHeader>
      <CardContent>
        {isLoading ? (
          <Skeleton className="h-[220px] w-full" />
        ) : isError ? (
          <EmptyState
            icon={<Activity className="h-6 w-6 text-muted-foreground" />}
            title="Couldn't load metrics"
            description="Try refreshing the page. If this keeps happening, check that the cluster agent is connected."
            className="py-8"
          />
        ) : empty ? (
          <EmptyState
            icon={<Activity className="h-6 w-6 text-muted-foreground" />}
            title="No data yet"
            description="The connected agent hasn't reported this metric for the selected time range yet."
            className="py-8"
          />
        ) : (
          <div className="h-[220px]">
            <ResponsiveContainer width="100%" height="100%">
              {variant === "area" ? (
                <AreaChart data={data}>
                  <CartesianGrid strokeDasharray="3 3" vertical={false} />
                  <XAxis dataKey="timestamp" tickFormatter={formatTick} fontSize={11} minTickGap={40} />
                  <YAxis fontSize={11} width={48} allowDecimals={false} />
                  <Tooltip
                    labelFormatter={(label) => new Date(String(label)).toLocaleString()}
                    formatter={tooltipFormatter}
                  />
                  <Legend formatter={(value) => lines.find((l) => l.seriesKey === value)?.label ?? value} />
                  {lines.map((line) => (
                    <Area
                      key={line.seriesKey}
                      type="monotone"
                      dataKey={line.seriesKey}
                      stackId="1"
                      stroke={line.color}
                      fill={line.color}
                      fillOpacity={0.35}
                      isAnimationActive={false}
                    />
                  ))}
                </AreaChart>
              ) : (
                <LineChart data={data}>
                  <CartesianGrid strokeDasharray="3 3" vertical={false} />
                  <XAxis dataKey="timestamp" tickFormatter={formatTick} fontSize={11} minTickGap={40} />
                  <YAxis fontSize={11} width={48} tickFormatter={formatValue} />
                  <Tooltip
                    labelFormatter={(label) => new Date(String(label)).toLocaleString()}
                    formatter={tooltipFormatter}
                  />
                  <Legend formatter={(value) => lines.find((l) => l.seriesKey === value)?.label ?? value} />
                  {lines.map((line) => (
                    <Line
                      key={line.seriesKey}
                      type="monotone"
                      dataKey={line.seriesKey}
                      stroke={line.color}
                      dot={false}
                      strokeWidth={2}
                      isAnimationActive={false}
                    />
                  ))}
                </LineChart>
              )}
            </ResponsiveContainer>
          </div>
        )}
      </CardContent>
    </Card>
  );
}
