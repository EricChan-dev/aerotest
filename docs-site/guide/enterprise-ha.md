# 企业高可用集群与安全合规运维 (Enterprise HA)

当您的团队从单机实验室迈向全公司级私有真机云平台时，AeroTest v0.2.0 无需重新编译任何代码，仅需传入 PostgreSQL 与 Redis 连接参数，即可从单机 SQLite 模式无缝升级为 **多副本无状态高可用控制平面集群**，并开启完整的金融级多租户 RBAC、SSO 单点登录、设备借用审批与动态屏幕盲水印。

---

## 一、纯 Go PostgreSQL + Redis 多副本高可用架构

在高可用模式下，多个 `aerotest-server` 实例完全对等无状态（`--embed-agent=false`），持久化数据与跨节点实时协调分别下沉至 PostgreSQL 与 Redis：

```mermaid
flowchart TB
  LB["Nginx / Kubernetes Ingress<br/>(HTTP REST + WebSocket Upgrade + IP Hash / Cookie Affinity)"]
  S1["aerotest-server 副本 #1<br/>(Zero-CGO, Stateless)"]
  S2["aerotest-server 副本 #2<br/>(Zero-CGO, Stateless)"]
  PG[("PostgreSQL 15/16+<br/>纯 Go jackc/pgx/v5 自动幂等迁移")]
  RD[("Redis 7+<br/>纯 Go go-redis/v9 Lua 原子租约锁 & Pub/Sub")]
  A1["机房 A · aerotest-agent<br/>(Android + HarmonyOS NEXT)"]
  A2["机房 B · aerotest-agent<br/>(macOS iOS + HarmonyOS)"]

  LB --> S1
  LB --> S2
  S1 <--> PG
  S2 <--> PG
  S1 <--> RD
  S2 <--> RD
  A1 --> LB
  A2 --> LB
```

### 1. 存储层自动切换与零停机幂等迁移 (`PostgresStore`)
- 底层采用纯 Go `github.com/jackc/pgx/v5` 实现，保持 `CGO_ENABLED=0` 静态二进制特性。
- 当 `--database-url`（或环境变量 `AEROTEST_DATABASE_URL`）以 `postgres://` 或 `postgresql://` 开头时，自动启用 `PostgresStore`，启动时自动执行幂等 DDL 表结构迁移与默认工作区种子初始化。
- 日志与诊断包内置 `RedactEndpointURL` 深度脱敏引擎，自动将 DSN 中的密码、密钥与敏感查询参数掩码为 `***REDACTED***`。

### 2. Redis Lua 原子分布式租约锁与状态广播 (`RedisCoordinator`)
- 当配置 `--redis-url`（或环境变量 `AEROTEST_REDIS_URL`）时，自动由单机 `MemoryCoordinator` 切换为 `RedisCoordinator`：
  - **跨副本独占设备租约互斥**：通过 Redis 原子锁 + **Lua 脚本校验 `leaseId` 所有权** 实现 `AcquireLeaseLock`、心跳续期 `RenewLeaseLock`、释放 `ReleaseLeaseLock` 与管理员强制接管（`force=true`），彻底杜绝两个用户在不同 Server 副本上同时抢占同一台物理真机；
  - **全集群毫秒级状态同步**：通过 `aerotest:events` Pub/Sub 频道实时广播设备上下线、租约占用变更与别名修改事件。

### 3. `/api/v1/health` 集群探针遥测

高可用集群就绪探针可直接校验当前副本激活的存储驱动与协调器类型：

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

## 二、使用 `docker-compose.ha.yml` 一键部署双副本 HA 集群

仓库根目录开箱内置了包含 **PostgreSQL 16 + Redis 7 (AOF 持久化) + 双 `aerotest-server` 副本 + Nginx WebSocket 负载均衡器** 的完整生产编排清单：

```bash
# 1. 设置生产环境高强度密钥与数据库口令
export AEROTEST_PG_PASSWORD="StrongPgPassword_2026!"
export AEROTEST_JWT_SECRET="$(openssl rand -hex 32)"
export AEROTEST_AGENT_TOKEN="agt_$(openssl rand -hex 24)"

# 2. 一键拉起全套高可用控制平面
docker compose -f docker-compose.ha.yml up -d

# 3. 查看各服务健康状态
docker compose -f docker-compose.ha.yml ps
```

在各实验室宿主机上，将 `aerotest-agent` 指向 Nginx 统一入口即可自动接入高可用集群：

```bash
./bin/aerotest-agent \
  --server "http://<ha-loadbalancer-ip>:8080" \
  --token "${AEROTEST_AGENT_TOKEN}" \
  --name "Lab-Rack-01"
```

---

## 三、Kubernetes Helm Chart 生产部署 (`deploy/helm/aerotest`)

针对云原生 K8s 环境，AeroTest 提供了官方标准 Helm Chart（位于仓库 `deploy/helm/aerotest/`），预置多副本 `Deployment`、开启会话亲和的 `Service`、支持大文件 `.apk`/`.hap` 上传与长时 WebSocket 投屏的 `Ingress` 以及 `Secret` 管理。

### 1. 创建生产环境 Kubernetes Secret（推荐）

```bash
kubectl create namespace aerotest

kubectl -n aerotest create secret generic aerotest-prod-secrets \
  --from-literal=AEROTEST_JWT_SECRET="$(openssl rand -hex 32)" \
  --from-literal=AEROTEST_AGENT_TOKEN="agt_$(openssl rand -hex 24)" \
  --from-literal=AEROTEST_DATABASE_URL="postgres://aerotest:StrongPass@pg-rw.db.svc:5432/aerotest?sslmode=require" \
  --from-literal=AEROTEST_REDIS_URL="redis://:RedisPass@redis-master.db.svc:6379/0"
```

### 2. 使用 Helm 安装或滚动升级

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
> **Ingress 关键注解说明**：`deploy/helm/aerotest/values.yaml` 默认已为您配妥 `proxy-body-size: "550m"`（满足最大 512 MiB 应用包/文件直传）、`proxy-read-timeout: "3600"`（防止长时静默投屏 WebSocket 被网关切断）以及 Cookie 会话亲和路由，确保流媒体通道稳定高效。

---

## 四、多租户安全治理、SSO 与防泄密盲水印

### 1. 多工作区隔离与 5 级细粒度 RBAC

企业内不同业务线（如「手机银行事业部」「车联网研发部」）可通过独立 **Workspace（工作区）** 彻底隔离设备池、测试工程、元素库、套件报告与计费配额。每个工作区内置 5 级权限角色：

| 角色标识 (`Role`) | 权限边界定义 |
| :--- | :--- |
| **`super_admin`** | 全局最高管理员：管理所有工作区、配置企业 SSO、调整套餐配额、全局强制接管任意设备与查阅全量安全审计日志 |
| **`workspace_admin`** | 工作区管理员：管理本工作区成员、审批设备借用申请单、配置屏幕水印策略、管理 CI Webhook 与套件 |
| **`qa_engineer`** | 测试工程师：远控授权真机、安装 `.apk`/`.hap`、录制编辑自动化用例与测试套件、触发多机并发回归 |
| **`developer`** | 研发工程师：远控调试真机、查看 UI 控件树 / WebView CDP / 实时 Logcat & Hilog、申请借用受控样机 |
| **`viewer`** | 只读观察员：浏览在线设备状态与查看自动化测试报告，禁止发起远控触控、Shell 或修改测试资产 |

### 2. 企业单点登录 (`OIDC` / `LDAP` SSO)
支持在「企业管理台 → SSO 单点登录」或通过 `PUT /api/v1/ee/sso/config` 对接 Okta、Keycloak、飞书/企微 OIDC、Azure AD 或内网 OpenLDAP / Active Directory：
- 支持配置 **允许登录的邮箱域名白名单 (`allowedDomains`)**；
- 员工首次 SSO 登录时按预设默认角色（如 `developer` 或 `qa_engineer`）自动完成账号创建与工作区授权（JIT Provisioning）。

### 3. 设备借用审批门禁 (Borrowing Approvals)
针对未发布保密样机或稀缺海外测试机，工作区管理员可开启 **强制借用审批策略**：
- 普通成员点击「远控」或发起自动化任务时，接口返回 `403 APPROVAL_REQUIRED` 并自动弹出借用申请单（填写借用用途与申请时长）；
- 管理员在后台一键批准后，系统在批准时间窗口内自动放行，到期自动回收租约权限。

### 4. 动态防泄密屏幕盲水印与不可篡改安全审计
- **动态屏幕盲水印**：开启后，所有远控真机画面上方实时叠加防移除斜向网格水印，内容动态绑定 **`当前登录用户名 + 客户端真实源 IP + 精确时间戳 + 企业自定义保密警示语`**（配合 `--trusted-proxies` 安全提取反向代理后的真实 IP，即使手机拍照外泄也能秒级溯源责任人）。
- **全量安全审计日志 (`/api/v1/ee/audit-logs`)**：对登录鉴权、会话抢占接管、应用安装卸载、Shell 命令开启、文件直传、套件运行、CI Webhook 触发及权限变更等敏感动作进行不可篡改结构化留存。

### 5. Cloud 套餐配额与 AI 额度看板
内置 `Community`、`Cloud Pro` 与 `Enterprise` 三档资源治理模型，支持按工作区实时计量与限制 **最大并发自动化运行路数 (`maxConcurrentRuns`)**、**月度真机远控设备分钟数 (`deviceMinutes`)** 与 **月度 AI 自愈/生成调用积分 (`aiCredits`)**，便于大型集团内部按部门进行研发测试资源成本核算。
