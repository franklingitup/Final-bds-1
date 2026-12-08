// Parsing helpers for Kubernetes resource quantity strings (e.g. CPU "100m",
// "0.5"; memory "128Mi", "1Gi"). Used to compute usage-vs-limit percentages
// for the Pods tab without pulling in a full k8s quantity library.

const MEMORY_UNITS: Record<string, number> = {
  Ki: 1024,
  Mi: 1024 ** 2,
  Gi: 1024 ** 3,
  Ti: 1024 ** 4,
  K: 1000,
  M: 1000 ** 2,
  G: 1000 ** 3,
  T: 1000 ** 4,
};

/** Parses a CPU quantity string (e.g. "500m", "1", "0.25") into millicores. */
export function parseCpuMillicores(value?: string): number | undefined {
  if (!value) return undefined;
  const trimmed = value.trim();
  if (trimmed.endsWith("m")) {
    const n = Number(trimmed.slice(0, -1));
    return Number.isFinite(n) ? n : undefined;
  }
  const n = Number(trimmed);
  return Number.isFinite(n) ? n * 1000 : undefined;
}

/** Parses a memory quantity string (e.g. "128Mi", "1Gi", "512000000") into bytes. */
export function parseMemoryBytes(value?: string): number | undefined {
  if (!value) return undefined;
  const trimmed = value.trim();
  const unitMatch = Object.keys(MEMORY_UNITS).find((unit) => trimmed.endsWith(unit));
  if (unitMatch) {
    const n = Number(trimmed.slice(0, -unitMatch.length));
    return Number.isFinite(n) ? n * MEMORY_UNITS[unitMatch] : undefined;
  }
  const n = Number(trimmed);
  return Number.isFinite(n) ? n : undefined;
}

export function formatMillicores(millicores?: number): string {
  if (millicores === undefined) return "—";
  return millicores >= 1000 ? `${(millicores / 1000).toFixed(2)}` : `${Math.round(millicores)}m`;
}

export function formatBytes(bytes?: number): string {
  if (bytes === undefined) return "—";
  const mi = bytes / 1024 ** 2;
  if (mi < 1024) return `${mi.toFixed(0)}Mi`;
  return `${(mi / 1024).toFixed(2)}Gi`;
}

/** Returns usage as a 0-100 percentage of limit, or undefined if either is unknown/zero. */
export function usagePercentOf(usage?: number, limit?: number): number | undefined {
  if (usage === undefined || limit === undefined || limit <= 0) return undefined;
  return (usage / limit) * 100;
}
