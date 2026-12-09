#!/bin/bash
# Local dry run of .github/workflows/release.yml's real steps, with no
# `act` dependency (not installed in this environment) and -- per the
# explicit instruction this script exists to satisfy -- it pushes NO image
# and creates NO git tag or GitHub Release. Every command below is the
# exact command the workflow runs, just with `--push`/`gh release create`
# swapped for local-only equivalents.
#
# Usage: scripts/release-dry-run.sh [fake-tag]   (default: v9.9.9-dryrun)
set -euo pipefail

TAG="${1:-v9.9.9-dryrun}"
SEMVER="${TAG#v}"
REGISTRY="ghcr.io"
IMAGE_NAMESPACE="franklingitup/bds-platform"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo dryrun0)"
SERVICES="gateway auth tenant project cluster provisioning deployment build secrets domain observability notification audit"

OUT_DIR="$(mktemp -d)"
echo "== Release dry run: TAG=${TAG} SEMVER=${SEMVER} COMMIT=${COMMIT} =="
echo "== Scratch output: ${OUT_DIR} (no push, no tag, no GitHub Release) =="
echo

# ---------------------------------------------------------------------------
# Job: check-tag  (real step: validates semver + checks GHCR for an
# existing tag; unauthenticated here since this is a public read check, same
# as the real job after docker/login-action)
# ---------------------------------------------------------------------------
echo "---- job: check-tag ----"
if ! [[ "$SEMVER" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]]; then
  echo "FAIL: '${TAG}' is not a valid vX.Y.Z tag"
  exit 1
fi
echo "OK: ${TAG} -> chart semver ${SEMVER}"

for name in $SERVICES agent; do
  ref="${REGISTRY}/${IMAGE_NAMESPACE}/${name}:${TAG}"
  if docker buildx imagetools inspect "$ref" >/dev/null 2>&1; then
    echo "FAIL: ${ref} already exists -- would refuse to reuse this tag"
    exit 1
  fi
  echo "ok (does not exist yet): ${ref}"
done
echo

# Demonstrate the OTHER branch of the same check against a real, definitely
# existing public image, so both outcomes of the check are proven for real
# rather than only the "absent" case above.
echo "---- check-tag: proving the 'already exists' branch really fires ----"
if docker buildx imagetools inspect ghcr.io/actions/actions-runner:latest >/dev/null 2>&1; then
  echo "confirmed: an existing tag is correctly detected (would exit 1 in the real job)"
else
  echo "WARN: could not reach ghcr.io to demonstrate the positive case (network-dependent, not a logic failure)"
fi
echo

# ---------------------------------------------------------------------------
# Job: images + agent-image  (real step: docker build with the exact same
# build-args as release.yml, --push swapped for a local tag only)
# ---------------------------------------------------------------------------
echo "---- job: images (build only, no push) ----"
mkdir -p "${OUT_DIR}/digests"
for svc in $SERVICES; do
  local_tag="bds-dryrun/${svc}:${TAG}"
  echo "building ${local_tag} ..."
  docker build -q -f backend/Dockerfile \
    --build-arg SERVICE="${svc}" \
    --build-arg VERSION="${TAG}" \
    --build-arg COMMIT="${COMMIT}" \
    -t "${local_tag}" backend > "${OUT_DIR}/build-${svc}.log"
  image_id="$(docker image inspect "${local_tag}" --format '{{.Id}}')"
  echo "${svc}=${image_id} (local image ID; real digest only exists after a registry push, which this dry run skips)" \
    > "${OUT_DIR}/digests/${svc}.env"
  echo "  built: ${local_tag}  id=${image_id}"
done
echo

echo "---- job: agent-image (build only, no push) ----"
local_tag="bds-dryrun/agent:${TAG}"
docker build -q -f agents/platform-agent/Dockerfile \
  --build-arg VERSION="${TAG}" \
  --build-arg COMMIT="${COMMIT}" \
  -t "${local_tag}" agents/platform-agent > "${OUT_DIR}/build-agent.log"
image_id="$(docker image inspect "${local_tag}" --format '{{.Id}}')"
echo "agent=${image_id} (local image ID; see note above)" > "${OUT_DIR}/digests/agent.env"
echo "  built: ${local_tag}  id=${image_id}"
echo

# ---------------------------------------------------------------------------
# Job: chart  (real step: identical helm commands to release.yml)
# ---------------------------------------------------------------------------
echo "---- job: chart ----"
helm dependency build helm/control-plane
mkdir -p "${OUT_DIR}/dist"
helm package helm/control-plane --version "${SEMVER}" --app-version "${SEMVER}" -d "${OUT_DIR}/dist"
helm package helm/agent --version "${SEMVER}" --app-version "${SEMVER}" -d "${OUT_DIR}/dist"
ls -la "${OUT_DIR}/dist"
echo

# ---------------------------------------------------------------------------
# Job: release-notes  (real step: identical assembly logic; `gh release
# create`/softprops/action-gh-release is NOT invoked -- this dry run only
# writes the notes file locally and prints it)
# ---------------------------------------------------------------------------
echo "---- job: release-notes (assembled, NOT published) ----"
{
  echo "## BDS Platform ${TAG}"
  echo
  echo "### Image digests"
  echo
  echo '```'
  for f in "${OUT_DIR}"/digests/*.env; do
    name="$(cut -d= -f1 "$f")"
    rest="$(cut -d= -f2- "$f")"
    echo "${REGISTRY}/${IMAGE_NAMESPACE}/${name}:${TAG}@${rest}"
  done
  echo '```'
  echo
  echo "### Helm charts"
  echo
  for f in "${OUT_DIR}"/dist/*.tgz; do
    echo "- \`$(basename "$f")\`"
  done
} | tee "${OUT_DIR}/release-notes.md"
echo

echo "== DRY RUN COMPLETE =="
echo "No image was pushed. No git tag was created. No GitHub Release was created."
echo "Cleaning up local-only images and scratch dir ${OUT_DIR} ..."
for svc in $SERVICES agent; do
  docker rmi -f "bds-dryrun/${svc}:${TAG}" >/dev/null 2>&1 || true
done
rm -rf "${OUT_DIR}"
