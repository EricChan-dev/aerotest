# PostgreSQL + Redis Enterprise HA & Security

When scaling from a single lab server to an organization-wide private device cloud, AeroTest v0.2.0 transitions from single-node SQLite to a **stateless multi-replica High-Availability (HA) control plane** using the exact same zero-CGO binary—simply supply PostgreSQL and Redis connection URLs, alongside enterprise 5-tier RBAC, OIDC/LDAP SSO, device borrowing approvals, and dynamic anti-leak blind screen watermarks.

---

## 1. Pure-Go PostgreSQL + Redis Multi-Replica HA Architecture

In HA mode, multiple `aerotest-server` replicas run statelessly (`--embed-agent=false`), delegating persistence to PostgreSQL and cluster-wide lease coordination to Redis:

```mermaid
flowchart TB
  LB["Nginx / Kubernetes Ingress<br/>(HTTP REST + WebSocket Upgrade + IP Hash / Cookie Affinity)"]
  S1["aerotest-server Replica #1<br/>(Zero-CGO, Stateless)"]
  S2["aerotest-server Replica #2<br/>(Zero-CGO, Stateless)"]
  PG[("PostgreSQL 15/16+<br/>Pure-Go jackc/pgx/v5 Idempotent Migrations")]
  RD[("Redis 7+<br/>Pure-Go go-redis/v9 Lua Atomic Lease Locks & Pub/Sub")]
  A1["Site A · aerotest-agent<br/>(Android + HarmonyOS NEXT)"]
  A2["Site B · aerotest-agent<br/>(macOS iOS + HarmonyOS)"]

  LB --> S1
  LB --> S2
  S1 <--> PG
  S2 <--> PG
  S1 <--> RD
  S2 <--> RD
  A1 --> LB
  A2 --> LB
```

### 1. Automatic Storage Selection & Idempotent DDL (`PostgresStore`)
- Powered by pure-Go `github.com/jackc/pgx/v5`, preserving `CGO_ENABLED=0` static builds.
- Setting `--database-url` (or `AEROTEST_DATABASE_URL`) to a `postgres://` or `postgresql://` DSN automatically activates `PostgresStore` and runs idempotent schema migrations and workspace seeding on boot.
- Built-in `RedactEndpointURL` sanitizes credentials, tokens, and secret query parameters to `***REDACTED***` across all startup logs and diagnostic bundles.

### 2. Redis Lua Atomic Distributed Lease Coordinator (`RedisCoordinator`)
- Configuring `--redis-url` (or `AEROTEST_REDIS_URL`) upgrades the in-memory coordinator to `RedisCoordinator` (`github.com/redis/go-redis/v9`):
  - **Cluster-Wide Exclusive Device Leases**: Uses atomic Redis keys paired with **Lua scripts verifying `leaseId` ownership** for `AcquireLeaseLock`, `RenewLeaseLock`, `ReleaseLeaseLock`, and admin takeover (`force=true`), guaranteeing two users hitting different Server replicas can never double-book the same physical handset;
  - **Real-Time Cluster Event Broadcast**: Publishes device hot-plug, lease state, and alias updates across all replicas over the `aerotest:events` Pub/Sub channel.

### 3. `/api/v1/health` HA Readiness Telemetry

Verify active storage and coordinator drivers on any replica via `/api/v1/health`:

```bash
curl -fsSL http://127.0.0.1:8080/api/v1/health
```
```json
{
  "ok": true,
  "version": "0.2.0",
  "mode": "server",
  "storageDriver": "postgres",
  "coordinatorDriver": "redis"
}
```

---

## 2. Turnkey HA Deployment with `docker-compose.ha.yml`

The repository root includes a production-ready `docker-compose.ha.yml` stack provisioning **PostgreSQL 16 + Redis 7 (AOF enabled) + 2 stateless `aerotest-server` replicas + Nginx WebSocket load balancer**:

```bash
# 1. Export strong production credentials and signing secrets
export AEROTEST_PG_PASSWORD="StrongPgPassword_2026!"
export AEROTEST_JWT_SECRET="$(openssl rand -hex 32)"
export AEROTEST_AGENT_TOKEN="agt_$(openssl rand -hex 24)"

# 2. Launch the HA control-plane stack
docker compose -f docker-compose.ha.yml up -d

# 3. Verify container health checks
docker compose -f docker-compose.ha.yml ps
```

Point remote `aerotest-agent` hosts at the Nginx load balancer address:

```bash
./bin/aerotest-agent \
  --server "http://<ha-loadbalancer-ip>:8080" \
  --token "${AEROTEST_AGENT_TOKEN}" \
  --name "Lab-Rack-01"
```

---

## 3. Kubernetes Helm Chart Deployment (`deploy/helm/aerotest`)

For cloud-native Kubernetes clusters, deploy the official Helm Chart in `deploy/helm/aerotest/`, pre-configured with multi-replica `Deployment` probes, session-affine `Service` routing, `Secret` injection, and `Ingress` tuning for large `.apk`/`.hap` uploads and long-lived WebSocket streams.

### 1. Create a Kubernetes Secret (Recommended)

```bash
kubectl create namespace aerotest

kubectl -n aerotest create secret generic aerotest-prod-secrets \
  --from-literal=AEROTEST_JWT_SECRET="$(openssl rand -hex 32)" \
  --from-literal=AEROTEST_AGENT_TOKEN="agt_$(openssl rand -hex 24)" \
  --from-literal=AEROTEST_DATABASE_URL="postgres://aerotest:StrongPass@pg-rw.db.svc:5432/aerotest?sslmode=require" \
  --from-literal=AEROTEST_REDIS_URL="redis://:RedisPass@redis-master.db.svc:6379/0"
```

### 2. Install or Upgrade via Helm

```bash
helm upgrade --install aerotest ./deploy/helm/aerotest \
  --namespace aerotest \
  --set replicaCount=3 \
  --set auth.existingSecret=aerotest-prod-secrets \
  --set ingress.enabled=true \
  --set "ingress.hosts[0].host=aerotest.corp.example.com" \
  --set "ingress.hosts[0].paths[0].path=/" \
  --set "ingress.hosts[0].paths[0].pathType=Prefix"
```

> [!TIP]
> **Pre-Tuned Ingress Annotations**: `deploy/helm/aerotest/values.yaml` pre-configures `proxy-body-size: "550m"` (supporting 512 MiB `.apk`/`.hap`/file pushes), `proxy-read-timeout: "3600"` (preventing idle WebSocket disconnects), and cookie session affinity out of the box.

---

## 4. Multi-Tenant Governance, SSO & Anti-Leak Security

### 1. Workspace Isolation & 5-Tier Fine-Grained RBAC

Isolate business units (e.g., *Core Banking Mobile*, *Automotive Cockpit QA*) into separate **Workspaces** with dedicated device pools, projects, element libraries, reports, and quotas governed by 5 RBAC roles:

| Role | Scope & Permissions |
| :--- | :--- |
| **`super_admin`** | Global administrator: create workspaces, configure SSO & billing plans, force-takeover any session, query global audit trails |
| **`workspace_admin`** | Workspace owner: manage workspace members, approve device borrowing requests, configure watermark policy, manage CI Webhooks |
| **`qa_engineer`** | QA engineer: remote-control authorized devices, install `.apk`/`.hap`, author & run Test Cases and Test Suites |
| **`developer`** | Application developer: debug authorized devices, inspect UI trees / WebView CDP / live Logcat & Hilog, request device borrowing |
| **`viewer`** | Read-only observer: view device inventory and test reports without remote touch, shell, or edit privileges |

### 2. Enterprise Single Sign-On (`OIDC` / `LDAP` SSO)
Configure Okta, Keycloak, Azure AD, Lark/Feishu OIDC, or corporate OpenLDAP / Active Directory via the Enterprise Console or `PUT /api/v1/ee/sso/config`:
- Enforce **Allowed Email Domain Whitelists (`allowedDomains`)**;
- Automatically provision first-time SSO users into a default role (`developer` or `qa_engineer`).

### 3. Device Borrowing Approval Gate
Protect pre-release prototype hardware or scarce carrier handsets by enabling mandatory borrowing approvals:
- Session requests without an active approval return `403 APPROVAL_REQUIRED` and prompt the requester to submit a reason and duration;
- Once approved by a `workspace_admin`, access is automatically granted for the approved window and revoked upon expiration.

### 4. Dynamic Anti-Leak Blind Screen Watermark & Audit Trail
- **Dynamic Screen Watermark**: Overlays an angled, tamper-resistant watermark grid directly over live device streams displaying **`Username + Real Client IP + Timestamp + Custom Confidentiality Label`** (paired with `--trusted-proxies` for accurate source IP extraction behind reverse proxies—deterring off-screen camera leaks).
- **Immutable Security Audit Logs (`/api/v1/ee/audit-logs`)**: Records structured audit events for logins, session takeovers, package installs/uninstalls, shell sessions, direct file pushes, suite runs, CI Webhook triggers, and RBAC changes.

### 5. Cloud Quotas & AI Credit Metering
Built-in `Community`, `Cloud Pro`, and `Enterprise` plan governance tracks and enforces workspace **Max Concurrent Automation Runs (`maxConcurrentRuns`)**, **Monthly Remote Device Minutes (`deviceMinutes`)**, and **Monthly AI Credits (`aiCredits`)** for internal chargeback or SaaS operations.
