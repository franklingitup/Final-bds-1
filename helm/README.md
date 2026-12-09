# Helm

- `charts/service/` — reusable chart for a stateless control-plane service.
- `control-plane/` — umbrella chart deploying all 12 services (aliases of `service`).
- `agent/` — chart installed into customer clusters (the generated install command runs this).
- `values/` — per-environment overrides.

```bash
# Render the control plane for dev
helm dependency build helm/control-plane
helm template control-plane helm/control-plane -f helm/values/dev.yaml

# Install the agent into a customer cluster
helm upgrade --install bds-agent helm/agent \
  --set controlPlane.endpoint=https://api.platform.example.com \
  --set controlPlane.installToken=<one-time-token>
```

## Image registry

All images (every service + the agent) are published by `.github/workflows/release.yml`
to `ghcr.io/franklingitup/bds-platform/<service>` on every `v*` git tag push. Values files
only ever set `image.tag` per environment, never `image.repository` -- the registry path
is fixed once in `helm/control-plane/values.yaml` (service images) and `helm/agent/values.yaml`
(agent image).

### One-time GitHub setup (do this once, before the first `v*` tag push)

1. **Workflow permissions.** Repo Settings → Actions → General → "Workflow permissions":
   select "Read and write permissions" (or ensure it is not locked to read-only -- the
   workflow's own `permissions:` block requests exactly what it needs, but an org/repo
   policy set to read-only can still override it).
2. **Package visibility.** The first time each package is pushed, GHCR creates it as
   **private by default**, regardless of whether this repository is public. After the
   first release, for each of the 14 packages (13 services + `agent`):
   - Go to the package page (`https://github.com/users/franklingitup/packages/container/package/bds-platform%2F<name>`
     for a personal account, or the org's Packages tab for an org account).
   - Package settings → "Change visibility" → set to **Public** if you want anyone (or
     any customer) to `docker pull`/`helm install` without authenticating; otherwise
     leave it Private and see the pull-secret step below.
   - Recommended split: keep the 13 **service** images private (only your own
     control-plane cluster ever pulls them) and make **`agent` public** -- it runs on
     customer-owned infrastructure you don't control, so requiring customers to manage a
     pull secret for it is unnecessary friction for no real security benefit.
3. **Link packages to this repository** (usually automatic on first push from Actions in
   this repo, but verify): package page → "Package settings" → confirm it's connected to
   `franklingitup/bds-platform` so repo collaborators inherit read access automatically.
4. **Image pull secret for customers** (only needed if you keep `agent` private):
   - Generate a GitHub PAT (classic) with only the `read:packages` scope, owned by a
     dedicated machine/service account if possible -- not a personal admin account.
   - Have the customer run, once, in their cluster:
     ```bash
     kubectl create namespace platform-agent --dry-run=client -o yaml | kubectl apply -f -
     kubectl create secret docker-registry ghcr-pull-secret \
       --docker-server=ghcr.io \
       --docker-username=<pat-owner-username> \
       --docker-password=<the-PAT> \
       -n platform-agent
     ```
   - Then install with `--set imagePullSecrets[0].name=ghcr-pull-secret` (supported by
     both `helm/agent` and `helm/charts/service`).
