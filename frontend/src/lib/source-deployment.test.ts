import assert from "node:assert/strict";
import test from "node:test";

import { createSourceDeploymentWithRollback } from "./source-deployment.ts";

test("deletes only the newly-created deployment when CreateBuild fails", async () => {
  const deletedIds: string[] = [];
  const buildError = new Error("targetRegistry is required");

  await assert.rejects(
    createSourceDeploymentWithRollback({
      createDeployment: async () => ({ id: "new-deployment" }),
      createBuild: async () => {
        throw buildError;
      },
      deleteDeployment: async (deploymentId) => {
        deletedIds.push(deploymentId);
      },
    }),
    buildError
  );

  assert.deepEqual(deletedIds, ["new-deployment"]);
});

test("returns the deployment when CreateBuild succeeds", async () => {
  const deployment = await createSourceDeploymentWithRollback({
    createDeployment: async () => ({ id: "new-deployment" }),
    createBuild: async () => ({ id: "new-build" }),
    deleteDeployment: async () => {
      assert.fail("successful build creation must not roll back");
    },
  });

  assert.deepEqual(deployment, { id: "new-deployment" });
});
