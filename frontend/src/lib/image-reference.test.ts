import assert from "node:assert/strict";
import test from "node:test";

import { splitImageReference } from "./image-reference.ts";

test("splits localhost with a port as the registry host", () => {
  assert.deepEqual(splitImageReference("localhost:5001/x"), {
    targetRegistry: "localhost:5001",
    targetImage: "x",
  });
});

test("splits a dotted registry host from a nested image", () => {
  assert.deepEqual(splitImageReference("registry.io/org/app"), {
    targetRegistry: "registry.io",
    targetImage: "org/app",
  });
});

test("uses Docker Hub for an organization/image reference", () => {
  assert.deepEqual(splitImageReference("myorg/app"), {
    targetRegistry: "docker.io",
    targetImage: "myorg/app",
  });
});

test("uses Docker Hub for a bare image name", () => {
  assert.deepEqual(splitImageReference("app"), {
    targetRegistry: "docker.io",
    targetImage: "app",
  });
});
