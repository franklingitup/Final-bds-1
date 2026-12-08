import assert from "node:assert/strict";
import test from "node:test";

import {
  formatBytes,
  formatMillicores,
  parseCpuMillicores,
  parseMemoryBytes,
  usagePercentOf,
} from "./k8s-resources.ts";

test("parses millicore CPU quantities", () => {
  assert.equal(parseCpuMillicores("500m"), 500);
  assert.equal(parseCpuMillicores("1"), 1000);
  assert.equal(parseCpuMillicores("0.25"), 250);
  assert.equal(parseCpuMillicores(undefined), undefined);
});

test("parses memory quantities with binary and decimal units", () => {
  assert.equal(parseMemoryBytes("128Mi"), 128 * 1024 ** 2);
  assert.equal(parseMemoryBytes("1Gi"), 1024 ** 3);
  assert.equal(parseMemoryBytes("500000"), 500000);
  assert.equal(parseMemoryBytes(undefined), undefined);
});

test("formats millicores and bytes for display", () => {
  assert.equal(formatMillicores(250), "250m");
  assert.equal(formatMillicores(1500), "1.50");
  assert.equal(formatMillicores(undefined), "—");
  assert.equal(formatBytes(256 * 1024 ** 2), "256Mi");
  assert.equal(formatBytes(2 * 1024 ** 3), "2.00Gi");
});

test("computes usage percent of limit, guarding missing/zero limits", () => {
  assert.equal(usagePercentOf(425, 500), 85);
  assert.equal(usagePercentOf(undefined, 500), undefined);
  assert.equal(usagePercentOf(10, 0), undefined);
  assert.equal(usagePercentOf(10, undefined), undefined);
});
