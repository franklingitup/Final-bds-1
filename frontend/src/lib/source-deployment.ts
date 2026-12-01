interface DeploymentIdentity {
  id: string;
}

interface SourceDeploymentOperations<TDeployment extends DeploymentIdentity> {
  createDeployment: () => Promise<TDeployment>;
  createBuild: () => Promise<unknown>;
  deleteDeployment: (deploymentId: string) => Promise<void>;
}

/**
 * Creates a source deployment and rolls back only that deployment when its
 * initial build cannot be created.
 */
export async function createSourceDeploymentWithRollback<
  TDeployment extends DeploymentIdentity,
>({
  createDeployment,
  createBuild,
  deleteDeployment,
}: SourceDeploymentOperations<TDeployment>): Promise<TDeployment> {
  const deployment = await createDeployment();

  try {
    await createBuild();
  } catch (buildError) {
    try {
      await deleteDeployment(deployment.id);
    } catch (rollbackError) {
      const buildMessage =
        buildError instanceof Error ? buildError.message : String(buildError);
      const rollbackMessage =
        rollbackError instanceof Error
          ? rollbackError.message
          : String(rollbackError);
      throw new Error(
        `Build failed (${buildMessage}) and deployment rollback failed (${rollbackMessage})`
      );
    }
    throw buildError;
  }

  return deployment;
}
