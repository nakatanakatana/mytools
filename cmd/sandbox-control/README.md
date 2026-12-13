# sandbox-control

A single-binary Kubernetes control plane, Tailscale-authenticated dev-server preview proxy, and embedded SSH gateway for [`kubernetes-sigs/agent-sandbox`](https://github.com/kubernetes-sigs/agent-sandbox).

## Features

1. **Web UI (`:8080`)**
   - Displays `SandboxWarmPool` readiness and the authenticated user's active/suspended `Sandbox`, `SandboxClaim`, and `VolumeSnapshot` checkpoint resources.
   - Creates ephemeral sandboxes via `SandboxClaim` (`opencode-ephemeral-pool`), persistent sandboxes from `SandboxTemplate/opencode-persistent`, or forks a new persistent sandbox from a `VolumeSnapshot` checkpoint.
   - Links to OpenCode Web UI (`/preview/<sandbox>/4096/`) and arbitrary dev-server preview ports (`/preview/<sandbox>/<port>/`), copies `opencode attach` commands, creates/deletes checkpoints, suspends/resumes sandboxes, deletes resources, and views Pod logs.
   - Health probes at `/healthz` and `/readyz`.
2. **Tailscale Preview Reverse Proxy (`:8080`)**
   - Handles `/preview/<sandbox>/<port>/...` (HTTP and WebSocket).
   - Validates `Tailscale-User-Login` and propagates it as `X-Sandbox-User-Email`.
   - Automatically resumes `Suspended` sandboxes and waits until `Ready=True`.
   - Proxies to `sandbox-router` with `X-Sandbox-ID`, `X-Sandbox-UID`, `X-Sandbox-Namespace`, and `X-Sandbox-Port` headers.
   - Enforces `sandbox.nakatanakatana.app/owner` against the authenticated identity before proxying.
   - When a signing key is configured, mints a short-lived `sandbox-router` v2 Ed25519 scoped token (binding namespace, name, Sandbox UID, port, method, path, and expiry) per request and sends it as a Bearer token.
3. **Embedded SSH Gateway (`:2222`, mapped from `Service/sandbox-control-ssh` port `22 -> targetPort: ssh`)**
   - Authorizes SSH public keys fetched from GitHub (`https://github.com/<user>.keys`), GitLab (`<base>/<user>.keys`), and/or static `authorized_keys`.
   - All SSH sessions assert the configured `--ssh-owner` identity, which is checked against sandbox ownership.
   - Management commands: `ssh sandbox-ctl ls | new | checkpoint | suspend | resume | rm | grant list|put|rm | github status | github login | github logout`.
   - Direct shell: `ssh <sandbox-name>@sandbox-ctl` auto-resumes suspended sandboxes and attaches via Kubernetes `pods/exec` with TTY resize support. `pods/exec` is a Phase 1 compatibility path; it can be disabled with `--disable-pod-exec` and will be replaced by the sandbox-router PTY supervisor in Phase 3.
4. **Ownership**
   - Every `Sandbox`, `SandboxClaim`, and checkpoint `VolumeSnapshot` created by `sandbox-control` is stamped with `sandbox.nakatanakatana.app/owner`.
   - Access, exec/proxy, checkpoint, and delete operations deny owner mismatches. Warm-pool Sandboxes inherit ownership from their bound `SandboxClaim`.
5. **Credential Grants**
   - Calls the `credential-broker` Admin API (`--credential-broker-admin-url`, default `http://credential-broker.proxy.svc.cluster.local:9002`).
   - Owner-checked JSON API: `GET /_control/api/sandboxes/{name}/grants`, `PUT|DELETE /_control/api/sandboxes/{name}/grants/{provider}` (`github`, `grafana`, `gcp`, `slack`).
   - SSH: `grant list <sandbox>`, `grant put <sandbox> <provider> [--profile=] [--ttl=] [--repositories=] [--permissions=] [--gcp-sa=] [--gcp-scopes=] [--allowed-tools=]`, `grant rm <sandbox> <provider>`.
   - Sandbox suspend/delete revoke all grants best-effort; a broker outage does not block lifecycle operations.
   - User OAuth tokens are supplied through the web API JSON `oauth` object; the SSH CLI intentionally does not accept token arguments.
6. **GitHub App Device Flow Authentication**
   - Displays `egress-proxy-admin` GitHub auth mode (`user_oauth`, `app_installation`, `unconfigured`) and user token expiry in the Web UI and via `ssh sandbox-ctl github status`.
   - When `--github-app-client-id` (`GITHUB_APP_CLIENT_ID`) is set, enables Device Flow login/logout from both the Web UI and SSH gateway, registering tokens via `egress-proxy-admin` without writing secrets to disk or logs.

## sandbox-router integration

`sandbox-control` sends `X-Sandbox-ID`, `X-Sandbox-UID`, `X-Sandbox-Namespace`, and `X-Sandbox-Port` to `sandbox-router`. When a signing key is configured it also sends a `v2` Ed25519 scoped token as `Authorization: Bearer <token>`; the token binds the namespace, Sandbox name and UID, port, HTTP method, path, and expiry.

Configure `sandbox-router` with `--authz-mode=scoped-token`, `--cache-enabled=true` (v2 needs the Sandbox UID cache), and `--authz-scoped-token-verification-keys-file` pointing at a JSON document containing the matching public key:

```json
{"keys":[{"kid":"sandbox-control","publicKey":"<unpadded-base64url-ed25519-public-key>"}]}
```

Generate an Ed25519 key with `openssl genpkey -algorithm ED25519 -out router-ed25519.pem` and mount it into `sandbox-control`. Keep the private key out of the router; the router only needs the public verification key. Rotate reader-first: add the new public key to the router key set, restart the router, then switch `sandbox-control` to the new private key.

## Configuration

| Flag | Environment Variable | Default | Description |
| --- | --- | --- | --- |
| `--http-addr` | `HTTP_ADDR` | `:8080` | HTTP listen address |
| `--ssh-addr` | `SSH_ADDR` | `:2222` | SSH gateway listen address |
| `--namespace` | `SANDBOX_NAMESPACE` | `sandbox` | Target Kubernetes namespace |
| `--router-url` | `SANDBOX_ROUTER_URL` | `http://sandbox-router-svc.agent-sandbox-system.svc.cluster.local:8080` | `sandbox-router` base URL |
| `--snapshot-class` | `SNAPSHOT_CLASS_NAME` | `rook-ceph-rbd-snapshot` | `VolumeSnapshotClass` name |
| `--ssh-github-users` | `SSH_GITHUB_USERS` | `""` | Comma-separated GitHub usernames for SSH public key auth |
| `--ssh-gitlab-users` | `SSH_GITLAB_USERS` | `""` | Comma-separated GitLab usernames for SSH public key auth |
| `--ssh-gitlab-base-url` | `SSH_GITLAB_BASE_URL` | `https://gitlab.com` | GitLab base URL for `.keys` lookup |
| `--ssh-authorized-keys-path` | `SSH_AUTHORIZED_KEYS_PATH` | `""` | Optional path to `authorized_keys` file |
| `--ssh-authorized-keys` | `SSH_AUTHORIZED_KEYS` | `""` | Optional inline `authorized_keys` content |
| `--ssh-keys-refresh-interval` | `SSH_KEYS_REFRESH_INTERVAL` | `15m` | Periodic refresh interval for remote SSH keys |
| `--ssh-host-key-path` | `SSH_HOST_KEY_PATH` | `""` | Optional PEM host key path (in-memory Ed25519 if omitted) |
| `--ssh-owner` | `SSH_OWNER` | single configured SSH user | Owner identity asserted by SSH sessions (required when multiple SSH users are configured) |
| `--router-scoped-token-private-key-path` | `SANDBOX_ROUTER_SCOPED_TOKEN_PRIVATE_KEY_PATH` | `""` | Ed25519 private key (PKCS#8 PEM, raw seed, or base64) used to mint `sandbox-router` v2 scoped tokens; minting is disabled when empty |
| `--router-scoped-token-key-id` | `SANDBOX_ROUTER_SCOPED_TOKEN_KEY_ID` | `sandbox-control` | Key ID embedded in scoped tokens and matched by `sandbox-router` verification keys |
| `--router-scoped-token-ttl` | `SANDBOX_ROUTER_SCOPED_TOKEN_TTL` | `5m` | Scoped-token lifetime (minimum `1s`) |
| `--disable-pod-exec` | `DISABLE_POD_EXEC` | `false` | Disable direct `pods/exec` access (set when removing the `pods/exec` RBAC rule) |
| `--github-app-client-id` | `GITHUB_APP_CLIENT_ID` | `""` | GitHub App Client ID for Device Flow auth (disabled when empty) |
| `--egress-proxy-admin-url` | `EGRESS_PROXY_ADMIN_URL` | `http://egress-proxy-admin.proxy.svc.cluster.local:3129` | Base URL of the `egress-proxy` internal admin API |
| `--credential-broker-admin-url` | `CREDENTIAL_BROKER_ADMIN_URL` | `http://credential-broker.proxy.svc.cluster.local:9002` | Base URL of the `credential-broker` Admin API |

## Container Hardening

The `sandbox-control` Docker target runs as non-root (`USER 1000:1000`) on `gcr.io/distroless/static` and requires no writable filesystem (`readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`, `capabilities.drop: ["ALL"]`).
