# BDS Platform

Multi-tenant cloud application deployment platform. The control plane provides a full-featured web console and API for managing Kubernetes clusters, deploying applications, and running automated builds. A lightweight Go agent runs inside each customer cluster and reconciles the desired state.

See `docs/` for the full product, architecture, and engineering specifications.

## Features

- **Multi-tenant** - full row-level security, per-org tenant isolation, two-role Postgres model
- **Applications & Deployments** - create, configure, roll back, and monitor containerized workloads
- **Environments & Promotions** - pipeline-style promotion flow with approval gates
- **Deploy from Source** - connect a Git repository, trigger Kaniko builds, deploy automatically
- **Autoscaling & Health Probes** - HPA config and liveness/readiness/startup probes per deployment
- **Secrets vault** - encrypted at rest with a per-org master key; mountable as K8s volumes
- **Domains & TLS** - ACME (Let's Encrypt) certificate lifecycle, custom domain verification
- **Notifications** - Slack, email, webhook channels; per-event-type preferences
- **Clusters** - multi-cloud Kubernetes cluster registration; Terraform-based provisioning
- **Builds** - per-org queue cap (default: 10), retry with exponential backoff, build log streaming
- **Observability** - Prometheus metrics, Loki logs, Grafana dashboards, Prometheus alert rules

## Tech stack

| Layer | Technology |
|---|---|
| Frontend | Next.js 15 + TypeScript + Tailwind CSS + shadcn/ui |
| Backend | Go 1.26 + Fiber v2 (13 microservices) |
| Database | PostgreSQL 16 + pgx v5 |
| Queue | NATS JetStream |
| Object Storage | MinIO (S3-compatible) |
| Infra | Kubernetes, Helm, OpenTofu |
| Observability | Prometheus + Grafana + Loki |

## Repository layout

```
.
+-- frontend/      Next.js web console (TypeScript)
+-- backend/       Go control-plane services + shared libs
|   +-- services/  13 microservices (auth, tenant, project, cluster, deployment, ...)
|   +-- libs/      Shared libraries (authz, database, errors, telemetry, ...)
|   +-- migrations/Per-service Postgres migrations
+-- helm/          Helm charts: control-plane + customer agent
|   +-- values/    dev.yaml, staging.yaml, prod.yaml
+-- infra/         Local dev configs, Prometheus alert rules, Grafana dashboards
+-- scripts/       Dev bootstrap, db backup/restore, codegen, release
+-- docs/          Architecture & engineering documentation
+-- docker-compose.yml  Postgres, Redis, NATS, MinIO, Prometheus, Grafana, Loki, local OCI registry
```

## Quick start

```powershell
# 1. Copy env template and fill required secrets
cp .env.example .env

# 2. Start backing services
docker compose up -d

# 3. Apply database migrations
make backend-migrate

# 4. Start all platform services + frontend (Windows)
./start-platform.ps1

# 5. Open the console
start http://localhost:3000
```

Service port map: Gateway=8080, Auth=8081, Tenant=8082, Project=8083, Audit=8084,
Cluster=8085, Deployment=8086, Secrets=8087, Domain=8088, Notification=8089,
Provisioning=8090, Build=8091, Observability=8092, Frontend=3000, Registry=5000.

## Running tests

```bash
cd backend && go test ./...                             # unit tests
cd backend && go test -tags integration ./...           # integration (needs Postgres)
cd frontend && npx tsc --noEmit                        # TypeScript check
cd backend && go run tools/check-gateway-coverage/main.go
cd backend && go run tools/noblanketscopeauth/cmd/noblanketscopeauth/main.go ./...
```

## bds CLI

The Go CLI talks only to the API gateway and authenticates with a service-account
API token. Its config is stored in `~/.bds/config.json` with the gateway URL,
token, and default organization.

```bash
# Build or install.
go build -o bds ./tools/bds

# Save credentials created from Organization Settings > API Keys.
./bds login --api-url http://localhost:8080 --token "$BDS_API_TOKEN" --org "$BDS_ORG_ID"
./bds whoami

# Read platform resources.
./bds clusters list
./bds deployments list
./bds pods --cluster "$CLUSTER_ID" --phase Running
./bds logs --pod nginx-abc --follow

# Create and roll back deployments.
./bds deployments create --application "$APP_ID" --cluster "$CLUSTER_ID" --image nginx:latest --port 80
./bds deployments rollback "$DEPLOYMENT_ID"

# Every read command supports machine-readable output.
./bds clusters list --json
```

`--api-url`, `--token`, and `--org` override saved values. The CLI reports
distinct guidance for invalid credentials (401), insufficient access (403), and
rate limiting (429). Run its httptest-backed suite with
`go test ./tools/bds/...`.

## Helm deployment

```bash
helm template control-plane helm/control-plane -f helm/values/staging.yaml  # dry run
helm upgrade --install control-plane helm/control-plane -f helm/values/prod.yaml
```

Required Kubernetes Secret keys: REDIS_URL, CERTIFICATE_ENCRYPTION_KEY, INTERNAL_API_TOKEN,
CONTROL_PLANE_PUBLIC_URL, CREDENTIAL_ENCRYPTION_KEY, SECRETS_MASTER_KEY, DATABASE_URL.

## Security

- Row-level security enforced at SQL layer via NULLIF org_id filter + Postgres RLS policies.
- Two-role DB model: platform superuser for migrations, platform_app (NOSUPERUSER NOBYPASSRLS) for the app.
- See docs/secret-rotation.md for rotating encryption keys.
- See docs/18-security-audit.md for the full security posture.