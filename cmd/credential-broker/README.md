# credential-broker

`credential-broker` is the Envoy `ext_authz` credential broker for the agent-sandbox runtime. It authorizes proxied GitHub, Grafana, and GCP requests from sandbox Pods, injects short-lived credentials, and returns dynamic metadata for `agentgateway` tool-level policies.

It runs two listeners with different trust boundaries:

| Listener | Default | Access |
| --- | --- | --- |
| gRPC extAuthz + health | `:9001` | Only `agentgateway` in the `proxy` namespace |
| Admin HTTP API | `:9002` | Only `sandbox-control` in `agent-sandbox-system` |

## Request flow

1. `agentgateway` calls `envoy.service.auth.v3.Authorization/Check` with the downstream request.
2. `credential-broker` maps `attributes.source.address` (the sandbox Pod IP) to `(sandbox_id, owner)` using a read-only Pod informer.
3. It loads the sandbox's grant for the detected provider from SQLite.
4. The provider returns an `Authorization` value and/or dynamic metadata. Unknown callers, missing grants, expired grants, unsupported providers, and provider failures are denied with HTTP 403 (fail closed).
5. `agentgateway` overwrites the upstream `Authorization` header and strips the inbound one. Dynamic metadata contains `sandbox_id`, `owner`, `provider`, `profile`, `allowed_tools`, and `<provider>_allowed_tools` for `mcpAuthorization` CEL rules.

Detected targets:

| Path prefix | Provider | Credential |
| --- | --- | --- |
| `/github/`, `/github-api/`, `/mcp/github` | `github` | User OAuth token or downscoped GitHub App installation token |
| `/mcp/grafana`, `/grafana/` | `grafana` | No per-sandbox token; metadata for `grafana-mcp-agent` |
| `/mcp/gcp`, `/gcp/` | `gcp` | GCP WIF access token for the grant's service account |
| `/mcp/slack`, `/slack/` | `slack` | Rotating Slack OAuth v2 user token (`Bearer`) |

## Providers

### GitHub

Priority:

1. **User OAuth token** stored encrypted in SQLite. An expired access token is refreshed with the stored refresh token and the new token state is re-encrypted.
2. **GitHub App installation token** created with an RS256 App JWT:
   - `POST /app/installations/{installation_id}/access_tokens`
   - Body narrows `repositories` and `permissions` from the grant.
   - Installation tokens are cached in memory only, with singleflight refresh.

Header shape:

- `github.com` Git Smart HTTP: `Authorization: Basic base64("x-access-token:<token>")`
- `api.github.com`, `api.githubcopilot.com`, `/github-api/`, `/mcp/github`: `Authorization: Bearer <token>`

Read-only grants block `git-receive-pack`, non-GET GitHub API methods, and non-`git-upload-pack` writes. A grant is read-only when its profile contains `readonly`/`read-only`, when `permissions["contents"]` is not `write`/`admin`, or when no write-ish permission is present.

### Grafana

Grafana grants do not receive a per-sandbox token. The dedicated `monitoring/grafana-mcp-agent` Service holds the read-only Grafana Viewer token. `credential-broker` only proves the grant exists and returns the `grafana_allowed_tools` metadata used by `agentgateway`.

### Slack

Slack token rotation uses the stored OAuth refresh token:

1. Return the encrypted access token while it is valid.
2. When it expires, call `https://slack.com/api/oauth.v2.access` with `grant_type=refresh_token`, `client_id`, `client_secret`, and the stored refresh token.
3. Persist the newly rotated access and refresh tokens, then inject `Authorization: Bearer <access_token>`.

Concurrent requests for the same sandbox are serialized with singleflight so a rotating refresh token is not invalidated by a refresh race. Slack returns a new refresh token on every rotation; always store both returned values.

### GCP

1. Read a Pocket ID OIDC JWT from `GCP_OIDC_TOKEN_FILE`.
2. Exchange it at `https://sts.googleapis.com/v1/token` using RFC 8693 token exchange with the configured Workload Identity Federation audience.
3. Call `iamcredentials.googleapis.com` `generateAccessToken` for the grant's `gcp_service_account` with the grant's narrowed scopes.
4. Inject `Authorization: Bearer <access token>`.

Federated and final access tokens are cached in memory only; they are never written to SQLite.

## Persistence

SQLite database: `/var/lib/credential-broker/broker.db` on a dedicated PVC.

Persisted:

- Grants: `sandbox_id`, `owner`, `provider`, `profile`, `repositories`, `permissions`, `gcp_sa`, `gcp_scopes`, `allowed_tools`, `expires_at`.
- User OAuth `refresh_token` / `access_token`, encrypted with AES-256-GCM using a 32-byte KEK. Ciphertext is bound to `sandbox_id`/`provider`/field with additional authenticated data.

Not persisted:

- GitHub App installation tokens.
- GCP WIF federated tokens and generated access tokens.

Cleanup:

- Expired grants (and cascaded OAuth tokens) are removed by a periodic cleanup loop and on startup.
- Deleting the last sandbox Pod triggers `DeleteSandbox` through the Pod informer.
- `DELETE /v1/sandboxes/{sandbox_id}` revokes everything immediately.

## Admin API

All request/response bodies are JSON. The API never returns raw token values.

### Upsert a grant

`PUT /v1/sandboxes/{sandbox_id}/grants/{provider}`

```bash
curl -X PUT http://credential-broker.proxy.svc.cluster.local:9002/v1/sandboxes/sb-1/grants/github \
  -H 'Content-Type: application/json' \
  -d '{
    "owner": "alice@example.com",
    "profile": "dev-coder",
    "repositories": ["nakatanakatana/mytools"],
    "permissions": {"contents": "write", "pull_requests": "write"},
    "allowed_tools": ["get_file_contents", "create_pull_request"],
    "ttl_seconds": 3600,
    "oauth": {
      "refresh_token": "ghr_...",
      "access_token": "gho_...",
      "access_token_expires_at": "2026-12-13T12:00:00Z"
    }
  }'
```

GCP example:

```bash
curl -X PUT http://credential-broker.proxy.svc.cluster.local:9002/v1/sandboxes/sb-1/grants/gcp \
  -H 'Content-Type: application/json' \
  -d '{
    "owner": "alice@example.com",
    "profile": "readonly-investigator",
    "gcp_service_account": "agent-viewer@example.iam.gserviceaccount.com",
    "gcp_scopes": ["https://www.googleapis.com/auth/cloud-platform.read-only"],
    "allowed_tools": ["get_*", "list_*"],
    "ttl_seconds": 3600
  }'
```

### Other endpoints

| Method | Path | Behavior |
| --- | --- | --- |
| `DELETE` | `/v1/sandboxes/{sandbox_id}/grants/{provider}` | Revoke one grant and its OAuth token (204) |
| `DELETE` | `/v1/sandboxes/{sandbox_id}` | Revoke all grants/tokens for a sandbox (204) |
| `GET` | `/v1/sandboxes/{sandbox_id}/grants` | List active grants without secrets |
| `GET` | `/healthz` | Liveness |
| `GET` | `/readyz` | SQLite and Pod informer readiness |

Provider values: `github`, `grafana`, `gcp`, `slack`.

## Configuration

All settings are environment variables.

| Variable | Default | Description |
| --- | --- | --- |
| `CREDENTIAL_BROKER_DB_PATH` | `/var/lib/credential-broker/broker.db` | SQLite path on the PVC |
| `CREDENTIAL_BROKER_KEK` | — | 32-byte KEK (raw, hex, or base64); mutually usable with file |
| `CREDENTIAL_BROKER_KEK_FILE` | — | File containing the 32-byte KEK |
| `CREDENTIAL_BROKER_NAMESPACE` | `sandbox` | Namespace watched by the Pod informer |
| `CREDENTIAL_BROKER_GRPC_ADDR` | `:9001` | extAuthz/health gRPC address |
| `CREDENTIAL_BROKER_ADMIN_ADDR` | `:9002` | Admin HTTP address |
| `CREDENTIAL_BROKER_RESYNC_PERIOD` | `30s` | Pod informer resync period |
| `CREDENTIAL_BROKER_CLEANUP_INTERVAL` | `5m` | Expired-grant cleanup interval |
| `GITHUB_APP_ID` | — | GitHub App ID |
| `GITHUB_APP_INSTALLATION_ID` | — | GitHub App installation ID |
| `GITHUB_APP_PRIVATE_KEY_PATH` | — | Mounted RSA PEM private key |
| `GITHUB_OAUTH_CLIENT_ID` | — | OAuth client ID for refresh |
| `GITHUB_OAUTH_CLIENT_SECRET` | — | OAuth client secret for refresh |
| `GITHUB_API_URL` | `https://api.github.com` | GitHub API base URL |
| `GITHUB_OAUTH_TOKEN_URL` | `https://github.com/login/oauth/access_token` | OAuth token endpoint |
| `GCP_WIF_AUDIENCE` | — | Workload Identity Federation audience |
| `GCP_OIDC_TOKEN_FILE` | — | Mounted Pocket ID OIDC JWT file |
| `GCP_STS_URL` | `https://sts.googleapis.com/v1/token` | STS endpoint |
| `GCP_IAM_CREDENTIALS_URL` | `https://iamcredentials.googleapis.com/v1` | IAM Credentials API base URL |
| `SLACK_CLIENT_ID` | — | Slack OAuth app client ID |
| `SLACK_CLIENT_SECRET` | — | Slack OAuth app client secret |
| `SLACK_TOKEN_URL` | `https://slack.com/api/oauth.v2.access` | Slack OAuth v2 access endpoint |

`GITHUB_APP_ID`, `GITHUB_APP_INSTALLATION_ID`, and `GITHUB_APP_PRIVATE_KEY_PATH` must be set together. The GitHub and Slack OAuth client ID/secret pairs must be set together. `GCP_WIF_AUDIENCE` and `GCP_OIDC_TOKEN_FILE` must be set together.

## Security notes

- Every failure path is a 403. There is no fail-open mode.
- Inbound `Authorization` is removed and the provider value is written with `OVERWRITE_IF_EXISTS_OR_ADD`.
- Audit logs are structured JSON and include source IP, sandbox, owner, provider, profile, path, method, decision, and reason. Token values are never logged.
- The KEK is read from a mounted Secret. The SQLite PVC contains ciphertext for OAuth tokens and plaintext grant metadata only.
- The Admin API is intended to be reachable only from `sandbox-control`; enforce that with a NetworkPolicy and ClusterIP Service.

## Build and run

```bash
go build -o ./dist/credential-broker ./cmd/credential-broker
CREDENTIAL_BROKER_KEK="$(openssl rand -hex 32)" \
CREDENTIAL_BROKER_DB_PATH=/tmp/broker.db \
KUBECONFIG="$HOME/.kube/config" \
./dist/credential-broker
```

The Pod informer needs `pods: get/list/watch` in the sandbox namespace. The optional owner fallback reads `sandboxes.agents.x-k8s.io` and needs `sandboxes: get`.

## Kubernetes deployment expectations

The x repository should provide:

- `Deployment` with a dedicated `ServiceAccount`.
- `PersistentVolumeClaim` mounted at `/var/lib/credential-broker`.
- `Service` for `:9001` (gRPC) and `:9002` (Admin HTTP).
- `NetworkPolicy` allowing `agentgateway` to `:9001` and `sandbox-control` to `:9002`; allow egress to the Kubernetes API, GitHub, STS, and IAM Credentials.
- `ExternalSecret` items for the KEK, GitHub App private key, GitHub OAuth client secret, Slack OAuth client secret, and Pocket ID OIDC token/JWT producer.
- RBAC for Pods (`get/list/watch`) and Sandboxes (`get`).

## Known Phase 2 follow-ups

- The Pocket ID OIDC JWT is currently sourced from a mounted file. A future Pocket ID client-credentials/token-renewal sidecar or in-process OIDC client should replace manual file rotation.
- Caller identification still trusts Pod IPs from the informer. Phase 4 replaces this with per-sandbox cryptographic identity.
