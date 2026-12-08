#!/usr/bin/env bash
# ci-bootstrap.sh prepares a fresh gateway + kind cluster for tools/smoke to
# run against in CI: it signs up a throwaway user, creates an org (the
# signup user automatically becomes its owner -- see
# backend/services/tenant/internal/service.go CreateOrganization), creates a
# cluster record, generates a real registration token, fetches the real
# generated agent manifest from the cluster service, applies it to the real
# kind cluster, and waits for the agent to report back as "connected" with a
# recent heartbeat -- exactly mirroring what a human operator does by hand.
#
# On success it prints four lines of the form "NAME=value" (GITHUB_ENV's
# native format: `tools/smoke/ci-bootstrap.sh >> "$GITHUB_ENV"`) so the
# remaining workflow steps pick up SMOKE_EMAIL, SMOKE_PASSWORD,
# SMOKE_ORG_SLUG, SMOKE_KUBE_CONTEXT for tools/smoke.
#
# Required environment: GATEWAY_URL, KIND_CLUSTER_NAME, KIND_NETWORK_GATEWAY_IP.
set -euo pipefail

GATEWAY_URL="${GATEWAY_URL:?GATEWAY_URL is required}"
KIND_CLUSTER_NAME="${KIND_CLUSTER_NAME:?KIND_CLUSTER_NAME is required}"
# Pods running inside the kind cluster's docker network cannot reach the CI
# runner host via "localhost" -- they need the docker bridge's gateway IP,
# which routes back to the host where the gateway service is listening on
# 0.0.0.0:8080. See the workflow for how this is discovered
# (docker network inspect kind -f '{{(index .IPAM.Config 0).Gateway}}').
KIND_NETWORK_GATEWAY_IP="${KIND_NETWORK_GATEWAY_IP:?KIND_NETWORK_GATEWAY_IP is required}"

SUFFIX="$(date +%s)"
EMAIL="ci-smoke-${SUFFIX}@bdsplatform.local"
PASSWORD="CiSmokeTest123!"
ORG_SLUG="ci-smoke-${SUFFIX}"
CONTROL_PLANE_ENDPOINT="http://${KIND_NETWORK_GATEWAY_IP}:8080"

log() { echo "[ci-bootstrap] $*" >&2; }

log "signing up ${EMAIL}..."
signup_resp="$(curl -sS -X POST "${GATEWAY_URL}/v1/auth/signup" \
  -H "Content-Type: application/json" \
  -d "$(jq -n --arg email "$EMAIL" --arg password "$PASSWORD" --arg name "CI Smoke Test" \
        '{email:$email,password:$password,name:$name}')")"
ACCESS_TOKEN="$(echo "$signup_resp" | jq -r '.accessToken')"
if [ -z "$ACCESS_TOKEN" ] || [ "$ACCESS_TOKEN" = "null" ]; then
  log "signup failed: $signup_resp"
  exit 1
fi

log "creating org ${ORG_SLUG}..."
org_resp="$(curl -sS -X POST "${GATEWAY_URL}/v1/organizations" \
  -H "Authorization: Bearer ${ACCESS_TOKEN}" -H "Content-Type: application/json" \
  -d "$(jq -n --arg name "CI Smoke ${SUFFIX}" --arg slug "$ORG_SLUG" '{name:$name,slug:$slug}')")"
ORG_ID="$(echo "$org_resp" | jq -r '.id')"
if [ -z "$ORG_ID" ] || [ "$ORG_ID" = "null" ]; then
  log "create org failed: $org_resp"
  exit 1
fi

log "creating cluster record..."
cluster_resp="$(curl -sS -X POST "${GATEWAY_URL}/v1/organizations/${ORG_ID}/clusters" \
  -H "Authorization: Bearer ${ACCESS_TOKEN}" -H "Content-Type: application/json" \
  -d "$(jq -n --arg name "ci-smoke-cluster" --arg slug "ci-smoke-cluster-${SUFFIX}" '{name:$name,slug:$slug}')")"
CLUSTER_ID="$(echo "$cluster_resp" | jq -r '.id')"
if [ -z "$CLUSTER_ID" ] || [ "$CLUSTER_ID" = "null" ]; then
  log "create cluster failed: $cluster_resp"
  exit 1
fi

log "generating registration token (controlPlaneEndpoint=${CONTROL_PLANE_ENDPOINT})..."
token_resp="$(curl -sS -X POST "${GATEWAY_URL}/v1/organizations/${ORG_ID}/clusters/${CLUSTER_ID}/tokens" \
  -H "Authorization: Bearer ${ACCESS_TOKEN}" -H "Content-Type: application/json" \
  -d "$(jq -n --arg ep "$CONTROL_PLANE_ENDPOINT" '{controlPlaneEndpoint:$ep}')")"
MANIFEST_URL="$(echo "$token_resp" | jq -r '.manifestUrl')"
if [ -z "$MANIFEST_URL" ] || [ "$MANIFEST_URL" = "null" ]; then
  log "generate token failed: $token_resp"
  exit 1
fi
# manifestUrl is built from controlPlaneEndpoint (the docker bridge gateway
# IP), which is reachable both from inside kind's pods *and* from the CI
# runner host itself (it's the host-side interface of that same bridge), so
# we can fetch it directly with no extra translation.
log "fetching and applying agent manifest from ${MANIFEST_URL}..."
curl -sS "$MANIFEST_URL" | kubectl --context "kind-${KIND_CLUSTER_NAME}" apply -f -

log "waiting up to 2 minutes for the agent to connect..."
deadline=$((SECONDS + 120))
while [ "$SECONDS" -lt "$deadline" ]; do
  cluster_status="$(curl -sS "${GATEWAY_URL}/v1/organizations/${ORG_ID}/clusters/${CLUSTER_ID}" \
    -H "Authorization: Bearer ${ACCESS_TOKEN}" | jq -r '.status')"
  if [ "$cluster_status" = "connected" ]; then
    log "cluster connected."
    break
  fi
  sleep 5
done
if [ "$cluster_status" != "connected" ]; then
  log "cluster never reached status=connected (last status: ${cluster_status:-unknown})"
  kubectl --context "kind-${KIND_CLUSTER_NAME}" -n platform-agent get pods -o wide || true
  kubectl --context "kind-${KIND_CLUSTER_NAME}" -n platform-agent logs -l app=platform-agent --tail=200 || true
  exit 1
fi

echo "SMOKE_EMAIL=${EMAIL}"
echo "SMOKE_PASSWORD=${PASSWORD}"
echo "SMOKE_ORG_SLUG=${ORG_SLUG}"
echo "SMOKE_KUBE_CONTEXT=kind-${KIND_CLUSTER_NAME}"
