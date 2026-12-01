# Secret Rotation Runbook

This document covers rotating each of the four critical encryption/authentication keys used by the BDS Platform. Read the full entry for a key before rotating it — some rotations are zero-downtime, others require a brief maintenance window.

---

## Verification query

Before and after any rotation, run this against the application database:

```sql
SELECT rolname, rolsuper, rolbypassrls
FROM pg_roles
WHERE rolname = current_user;
```

Expected output for the `platform_app` application role:

| rolname       | rolsuper | rolbypassrls |
|---------------|----------|--------------|
| platform_app  | f        | f            |

---

## 1. `CERTIFICATE_ENCRYPTION_KEY`

**Used by:** `auth` service (SAML SP private keys), `domain` service (TLS certificate storage).

**Encryption:** AES-256-GCM. Key must be a standard, padded base64 encoding of exactly 32 bytes.

**Downtime:** Yes — brief. Services that hold in-memory caches of decrypted keys must be restarted after re-encryption.

### Steps

1. **Generate new key:**
   ```bash
   openssl rand -base64 32
   ```

2. **Stop the auth and domain services** to prevent concurrent reads during re-encryption.

3. **Do not rotate this key yet.** There is currently no supported
   transactional re-encryption utility for both SAML and TLS certificate
   schemas. Keep the old key active until that utility is implemented and
   exercised against a backup restore. Do not use an ad-hoc column update.

4. **Restart auth and domain with the unchanged old key.** Do not update the
   Kubernetes Secret while this rotation remains blocked.

---

## 2. `CREDENTIAL_ENCRYPTION_KEY`

**Used by:** `provisioning` service (cloud provider credentials: AWS access keys, Azure service principal secrets, GCP service account JSON).

**Encryption:** AES-256-GCM.

**Downtime:** Yes — brief.

### Steps

1. **Generate new key** (same as above).

2. **Stop the provisioning service.**

3. **Re-encrypt existing records:**
   ```bash
   cd backend
   go run ./services/provisioning/cmd/rotate-credential-key \
     --database-url="$DATABASE_URL" \
     --old-key="$OLD_CREDENTIAL_ENCRYPTION_KEY" \
     --new-key="$NEW_CREDENTIAL_ENCRYPTION_KEY"
   ```
   The command locks all rows in `cloud_credentials`, decrypts the
   `credentials` column with the old key, re-encrypts and verifies it with the
   new key, and commits all rows in one serializable transaction. Any failure
   rolls the entire transaction back.

4. **Update the Kubernetes Secret** with the new key.

5. **Restart provisioning service.**

6. **Verify** that existing cloud credentials can still be decrypted by triggering a Terraform plan against a non-critical environment.

---

## 3. `SECRETS_MASTER_KEY`

**Used by:** `secrets` service (all user-created secrets stored in the secrets vault).

**Encryption:** AES-256-GCM. This key encrypts ALL user application secrets.

**Downtime:** Yes — this is the most disruptive rotation. Plan a maintenance window.

### Steps

1. **Generate new key.**

2. **Stop ALL services that might call the secrets service** (deployment, build, cluster agents).

3. **Do not rotate this key yet.** There is currently no supported
   transactional re-encryption utility for the secrets vault schema. Keep the
   old key active until that utility is implemented and exercised against a
   backup restore. Do not use an ad-hoc column update.

4. **Restart the stopped services with the unchanged old key.** Do not update
   the Kubernetes Secret while this rotation remains blocked.

---

## 4. `INTERNAL_API_TOKEN`

**Used by:** `auth` ↔ `cluster` service-to-service calls (agent registration and token issuance). No data is encrypted with this key — it is a shared bearer token for service-to-service HTTP calls.

**Downtime:** Near-zero (rolling update safe if services support both old and new tokens during transition).

### Steps

1. **Generate new token:**
   ```bash
   openssl rand -hex 32
   ```

2. **Deploy auth service with BOTH old and new tokens** (or accept a brief window where in-flight requests using the old token fail):
   - If the service supports a `INTERNAL_API_TOKEN_PREV` fallback, set it now.
   - Otherwise, accept up to 1 minute of `401` errors from cluster→auth calls.

3. **Update the Kubernetes Secret** with the new token.

4. **Perform a rolling restart** of `auth` and `cluster` services.

5. **Remove** the old token from the Secret (if using a fallback mechanism).

6. **Verify** by triggering an agent registration and checking the response is `201 Created`.

---

## Recovery: If a rotation fails mid-way

If `rotate-credential-key` fails (for example, because one row cannot be
decrypted or the connection drops):

1. **Do not restart provisioning with the new key.**
2. The command uses one transaction for the complete rotation, so PostgreSQL
   rolls back every update and all rows remain encrypted with the old key.
3. Correct the reported problem and rerun the command with the same old and
   new keys.
4. Update the Kubernetes Secret only after the command prints
   `rotation complete`.
