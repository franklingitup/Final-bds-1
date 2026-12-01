export interface SplitImageReference {
  targetRegistry: string;
  targetImage: string;
}

export const DEFAULT_DOCKER_REGISTRY = "docker.io";

/**
 * Splits a user-facing image reference into the registry and image fields
 * expected by CreateBuild. Docker treats the first path segment as a registry
 * only when it looks like a host (contains "." or ":", or is "localhost").
 */
export function splitImageReference(
  reference: string,
  defaultRegistry = DEFAULT_DOCKER_REGISTRY
): SplitImageReference {
  const normalized = reference.trim().replace(/^\/+|\/+$/g, "");
  const [firstSegment, ...remainingSegments] = normalized.split("/");
  const hasRegistryHost =
    remainingSegments.length > 0 &&
    (firstSegment.includes(".") ||
      firstSegment.includes(":") ||
      firstSegment === "localhost");

  if (hasRegistryHost) {
    return {
      targetRegistry: firstSegment,
      targetImage: remainingSegments.join("/"),
    };
  }

  return {
    targetRegistry: defaultRegistry,
    targetImage: normalized,
  };
}

export function composeImageReference({
  targetRegistry,
  targetImage,
}: SplitImageReference): string {
  return `${targetRegistry.replace(/\/+$/g, "")}/${targetImage.replace(/^\/+/g, "")}`;
}
