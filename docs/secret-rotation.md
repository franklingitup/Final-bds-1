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

**Encryption:** AES-256-GCM. Key must be a URL-safe base64-encoded 32-byte value.

**Downtime:** Yes — brief. Services that hold in-memory caches of decrypted keys must be restarted after re-encryption.

### Steps

1. **Generate new key:**
   ```bash
   openssl rand -base64 32 | tr '+/' '-_' | tr -d '='
   ```

2. **Stop the auth and domain services** to prevent concurrent reads during re-encryption.

3. **Re-encrypt existing records:**
   ```bash
   # Decrypt each encrypted column using the OLD key, re-encrypt with the NEW key.
   # Use the provided re-encryption script:
   go run scripts/reencrypt/main.go \
     --old-key="$OLD_CERTIFICATE_ENCRYPTION_KEY" \
     --new-key="$NEW_CERTIFICATE_ENCRYPTION_KEY" \
     --tables=saml_certificates,tls_certificates \
     --column=private_key_encrypted
   ```

4. **Update the Kubernetes Secret:**
   ```bash
   kubectl patch secret bdsplatform-runtime-secrets \
     --type merge \
     -p '{"data":{"CERTIFICATE_ENCRYPTION_KEY":"'$(echo -n "$NEW_KEY" | base64)'"}}'
   ```

5. **Restart auth and domain services.**

6. **Verify** SAML login and TLS certificate operations work.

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
   go run scripts/reencrypt/main.go \
     --old-key="$OLD_CREDENTIAL_ENCRYPTION_KEY" \
     --new-key="$NEW_CREDENTIAL_ENCRYPTION_KEY" \
     --tables=cloud_credentials \
     --column=credentials_encrypted
   ```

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

3. **Re-encrypt ALL secret values:**
   ```bash
   go run scripts/reencrypt/main.go \
     --old-key="$OLD_SECRETS_MASTER_KEY" \
     --new-key="$NEW_SECRETS_MASTER_KEY" \
     --tables=secrets \
     --column=encrypted_value
   ```

4. **Update the Kubernetes Secret.**

5. **Restart the secrets service, then the services stopped in step 2.**

6. **Verify** by reading a known secret through the API and checking its value decrypts correctly.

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

If the re-encryption script fails partway through (e.g., network error, OOM):

1. **Do not restart services with the new key.** The database is in a partially-re-encrypted state.
2. Run the re-encryption script again from the beginning — it uses `BEGIN`/`COMMIT` per row batch, so completed rows are safely using the new key.
3. Only update the Kubernetes Secret and restart services after the script exits cleanly.
4. If the database has rows in both old and new key format and the script cannot recover, restore from the most recent backup before the rotation began.
