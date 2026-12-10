# AeroTest Phase 1 - M1（Monorepo 基建与 Android 极速远控闭环）架构设计规格说明书

- **文档版本**：v1.0
- **日期**：2026-12-10
- **开源协议**：Apache-2.0（Open Core 架构，100% 自主实现，无任何 AGPL 依赖或源码复用）
- **适用范围**：Phase 1 第一里程碑（M1）

---

## 1. 背景、目标与里程碑边界

### 1.1 项目定位与 Phase 1 拆分
AeroTest 定位为轻量极速、AI 驱动的跨端云真机与移动自动化测试平台。为确保每个迭代均可独立编译、测试与真机验收，Phase 1（极简 MVP）拆分为三个递进里程碑：

1. **M1（本规格文档范围）**：Monorepo 工程基建 + 同构双模（单二进制合体 / 独立分布式 Agent）+ Go Server（纯 Go SQLite + 智能双模鉴权 + CAS 会话租约锁 + 零拷贝流中继）+ Go Agent（纯 Go ADB 事件发现 + Scrcpy H.264 投屏与控制）+ React 19 Web（设备实时大厅 + WebCodecs/JMuxer 沉浸式远控工作台）。
2. **M2（下一阶段）**：Android 应用管理（APK 安装/卸载/启停）、基础控件树查看（UIAutomator2）、实时 Logcat 与 Shell 终端。
3. **M3（桌面打包发布）**：Electron Desktop 桌面壳进程托管、系统托盘、本地日志面板与跨平台 `v0.1.0` 安装包发布。

### 1.2 M1 核心成功指标（Success Criteria）
- **体积与启动性能**：独立 `aerotest-agent` 单二进制体积 `<= 20MB`（目标 `~15MB`），进程冷启动 `< 200ms`，零 JVM/JDK 与零 CGO 编译依赖。
- **开箱体验**：本机模式下单命令启动后，插入 USB Android 真机 `100ms` 内发现上线，点击进入远控首帧出画 `< 500ms`，本机/局域网端到端操作视觉延迟 `< 50ms`。
- **高可靠与零泄漏**：彻底根除抢锁误释放、半开连接永久锁死设备、单台手机 `adbd` 假死拖垮全局协程池、前端视频帧内存泄漏与路由卸载劫持等问题。
- **实机兼容验收**：在本机连接的 `Qin 2 Pro`（Android 9 / API 28，展锐 SC9863A，`576×1440` 超窄屏）上 100% 跑通自动发现、多画质档位投屏、触控/滑动/长按/滚轮、物理按键、文本与剪贴板同步、高清截图及断连秒级资源回收。

### 1.3 M1 明确不包含的范围（Non-Goals）与后续架构预留
- **专注 PC/Mac 大屏专业工作台**：Web 与桌面端交互 100% 面向研发/测试电脑大屏高密度工作流设计，**不做手机 H5 小屏远控适配**。
- **不包含 iOS 设备接入**（归属 Phase 2）。
- **不包含 APK 拖拽安装、UIA2 控件树采集与 Logcat 终端面板**（归属 Phase 1 - M2）。
- **语义级「1 控 N 多真机同步测试」归属后续阶段（M1 仅做协议扩展预留）**：多机同步兼容性手测的核心不是简单按屏幕尺寸比例映射坐标，而是**跨机型/跨分辨率/跨 ROM 的具体控件元素语义一致性识别**（依赖 M2 落地 UIA2 控件树及 Phase 3 AI 视觉自愈后，通过 `SemanticAction` 控件指纹匹配同步执行；M1 仅在会话与协议层预留多会话事件钩子，不在此阶段实现）。
- **不包含 Electron 桌面壳打包**（归属 Phase 1 - M3）与 WebRTC P2P 引擎实现（仅在 M1 定义 `StreamTransport` 扩展接口）。

---

## 2. Monorepo 目录结构与模块边界

仓库采用 `go.work`（管理 Go 多模块）与 `pnpm-workspace.yaml`（管理前端与 TypeScript 协议包）构建统一 Monorepo。根 `package.json` 固定 `"packageManager": "pnpm@9.15.9"` 以同时兼容 Node.js 20 LTS 与 Node.js 22+。

```text
aerotest/
├── go.work                           # Go Workspace: ./packages/protocol/go, ./apps/agent, ./apps/server
├── package.json                      # 前端根工程脚本与 pnpm@9.15.9 版本锁定
├── pnpm-workspace.yaml               # Workspace: packages/protocol/ts, apps/web
├── Makefile                          # 统一构建、测试、开发联调、单文件内嵌构建与跨平台交叉编译入口
├── Dockerfile                        # 多阶段零 CGO 构建 All-in-One 镜像（Server + 内嵌 Web + 内置 adb）
├── docker-compose.yml                # 一键启动控制面 / Linux USB 直通全容器化编排模板
├── LICENSE                           # Apache-2.0 官方文本
├── THIRD_PARTY_LICENSES.md           # scrcpy-server、adb、前端依赖开源协议与版权声明
├── packages/
│   └── protocol/                     # 【跨端契约层】无业务逻辑与外部重依赖
│       ├── go/                       # module: github.com/EricChan-dev/aerotest/packages/protocol
│       │   ├── device.go             # DeviceSnapshot、AgentInfo、LeaseState 模型
│       │   ├── control.go            # Server <-> Agent JSON 控制信令 Envelope
│       │   ├── frame.go              # 12-Byte 二进制媒体/触控帧编解码器
│       │   └── transport.go          # AgentBridge 与 StreamTransport 标准接口
│       └── ts/                       # package: @aerotest/protocol
│           └── src/
│               ├── types.ts          # 设备、会话、鉴权模式、事件流 TS 类型定义
│               └── frameCodec.ts     # DataView/Uint8Array 12-Byte 二进制帧编解码器
├── apps/
│   ├── agent/                        # 【真机代理层】module: github.com/EricChan-dev/aerotest/apps/agent
│   │   ├── cmd/agent/main.go         # 独立分布式 Agent CLI 入口
│   │   ├── pkg/agentcore/            # 可嵌入 Runtime（供独立 CLI 与 Server 合体模式同构调用）
│   │   └── internal/
│   │       ├── deps/                 # scrcpy-server (外部热更优先 + go:embed 保底) & adb 定位/按需下载
│   │       ├── adb/                  # 纯 Go ADB Smart Socket 客户端 (127.0.0.1:5037)
│   │       ├── scrcpy/               # Scrcpy 进程生命周期、H.264 裸流解析、Control Socket 注入
│   │       └── wsbridge/             # 分布式模式下的出站 Control WS + Per-Session Stream WS 客户端
│   ├── server/                       # 【控制与中继层】module: github.com/EricChan-dev/aerotest/apps/server
│   │   ├── cmd/server/main.go        # Server 主入口（支持内嵌 Web 静态资源与默认开启本地 agentcore）
│   │   └── internal/
│   │       ├── config/               # CLI 参数与环境变量解析
│   │       ├── store/                # Store 接口与纯 Go modernc.org/sqlite 实现
│   │       ├── auth/                 # AuthProvider 接口与智能双模（Loopback免登 / JWT + AgentToken）默认实现
│   │       ├── hub/                  # Agent 注册表、设备在线状态机、CAS 会话租约锁、全局前端事件广播
│   │       ├── relay/                # 远控会话零拷贝二进制中继器（含 SPS/PPS 与 IDR 缓存） + LocalMemoryBridge
│   │       └── httpapi/              # REST API、WebSocket 路由与静态资源服务
│   └── web/                          # 【前端工作台】React 19 + Vite 6 + TS + Tailwind + shadcn/ui + Zustand
│       └── src/
│           ├── pages/                # LoginPage、DeviceHubPage、RemoteStudioPage
│           ├── features/remote/      # RemoteSessionController、WebCodecsDecoder、JMuxerDecoder、TouchMapper
│           ├── stores/               # authStore、deviceStore
│           └── components/           # DeviceCard、HudCapsule、DeviceDock、ClipboardDrawer、ThemeToggle
└── docs/
    └── superpowers/
        ├── specs/                    # 架构设计规格文档
        └── plans/                    # 实施计划文档
```

---

## 3. 核心架构与 Open Core 接口设计

### 3.1 同构双模运行拓扑（`AgentBridge`）
`apps/agent/pkg/agentcore` 只依赖 `protocol.AgentBridge` 接口与控制面通信，不感知自身运行在独立进程还是 Server 进程内部：

```mermaid
flowchart LR
    Browser["React 19 Web"] <== "REST + Events WS + Session Binary WS" ==> ServerHub["Server Hub & Relay"]
    subgraph ServerBinary["aerotest-server 单二进制"]
        ServerHub --- Auth["AuthProvider"]
        ServerHub --- SQLite["SQLite (modernc.org/sqlite)"]
        ServerHub <== "LocalMemoryBridge (零网络开销)" ==> LocalAgent["内置 agentcore (--embed-agent=true)"]
    end
    StandaloneAgent["独立 aerotest-agent"] <== "WSAgentBridge (Control WS + Stream WS)" ==> ServerHub
    LocalAgent -- "ADB TCP 5037" --> USBPhoneA["本机 Android 真机"]
    StandaloneAgent -- "ADB TCP 5037" --> USBPhoneB["远端主机 Android 真机"]
```

- **单二进制合体模式（默认 `--embed-agent=true`）**：`aerotest-server` 启动时在进程内创建 `LocalMemoryBridge` 并拉起 `agentcore`。控制指令走 Go 函数/Channel 直调，Scrcpy H.264 帧直接通过内存 Slice 送入 `RelaySession` 广播给前端 WebSocket，零本地 TCP 序列化损耗。
- **独立分布式模式**：远端机器执行 `aerotest-agent --server ws(s)://<host>/api/v1/agent/control --token <agent_token>`；Server 可通过 `--embed-agent=false` 作为纯中心控制面运行，也可同时保留本机内置 Agent。

### 3.2 智能双模鉴权与反向代理安全边界（`AuthProvider` Open Core 扩展点）
`apps/server/internal/auth` 定义统一的 `AuthProvider` 接口（校验 HTTP 请求身份、签发/验证用户凭证、校验 Agent 接入凭证），所有请求注入 `Principal{UserID, Username, Role, WorkspaceID}`（社区版固定 `WorkspaceID = "default"`，为企业版多租户隔离预留零重构通道）。

通过显式运行模式 `--mode=local | server` 兼顾本机零配置与集中反代安全：

1. **本机单人模式（`--mode=local`，CLI/桌面端默认绑定 `127.0.0.1:8080` 时生效）**：
   - `GET /api/v1/auth/mode` 返回 `{"mode": "loopback", "authenticated": true, "user": {"id": "local", "name": "Local Developer", "role": "admin", "workspaceId": "default"}}`。
   - **防同机反代鉴权绕过铁律**：仅当同时满足 ① 运行于 `--mode=local`、② 底层 TCP `RemoteAddr` 为本机回环 IP、③ `Host`/`Origin` 为 `localhost` 或 `127.0.0.1`、④ **不包含任何 `X-Forwarded-*` 反向代理头** 时，才自动授予本机管理员上下文；若用户在桌面端一键开启“局域网共享”或前面挂载了同机 Nginx 反向代理，立即自动切换至密码鉴权校验，彻底杜绝外部流量借同机反代绕过登录。
2. **集中 Web / Docker / 团队内网模式（`--mode=server`，Docker 镜像默认或监听 `0.0.0.0` 时自动启用）**：
   - **无条件强制鉴权**：即便监听在 `127.0.0.1` 供本机 Nginx/Ingress `proxy_pass` 反代，也 100% 要求完整账号登录。
   - **首次启动初始化**：若数据库尚无管理员账号，`GET /api/v1/auth/mode` 返回 `{"mode": "password", "setupRequired": true}`，前端引导创建初始管理员账号与密码（`bcrypt` 哈希存储）；在 Docker / 自动化私有部署中也支持通过环境变量 `AEROTEST_ADMIN_USER` / `AEROTEST_ADMIN_PASSWORD` 静默初始化。
   - **内网 HTTP 与 HTTPS 反代自适应会话**：登录成功后签发 `HMAC-SHA256` JWT（HTTP API 支持 `Authorization: Bearer <token>` 与同源 HttpOnly Cookie 双读取；Cookie 的 `Secure` 属性仅在原生 TLS 或受信任代理 `TRUSTED_PROXIES` 传入 `X-Forwarded-Proto: https` 时置为 `true`，确保纯内网 `http://192.168.x.x:8080` 无证书访问时登录态 100% 正常生效；WebSocket 握手使用 30 秒一次性 `ws-ticket`）。
   - **Agent 接入鉴权**：独立 Agent（或连接到集中 Server 的个人桌面端内置 Agent）连接 `/api/v1/agent/control` 时必须在 `Authorization: Bearer <agent_token>` 携带 `AEROTEST_AGENT_TOKEN`。
3. **Open Core 商业扩展边界**：后续 `ee/` 模块仅需实现 `AuthProvider` 接口即可无缝注入企业多租户 `WorkspaceID`、OIDC/LDAP/SAML/企微飞书 SSO、细粒度设备分组 RBAC 与审计日志。

### 3.3 数据存储模型（`Store` 接口与 SQLite 表结构）
默认采用纯 Go 驱动 `modernc.org/sqlite`（数据库文件默认位于 `~/.aerotest/data/aerotest.db`，Docker 容器内默认挂载 `/data/aerotest.db`，开启 `PRAGMA journal_mode=WAL;` 与 `PRAGMA busy_timeout=5000;`）。所有核心表从 M1 起内置 `workspace_id` 字段，后续企业私有化切换 PostgreSQL 仅需新增 `store/postgres` 实现：

- `system_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at INTEGER NOT NULL)`：持久化 JWT 签名密钥、默认 Agent Token 等系统配置。
- `users (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL DEFAULT 'default', username TEXT UNIQUE NOT NULL, password_hash TEXT NOT NULL, role TEXT NOT NULL, created_at INTEGER NOT NULL)`：本地管理员与用户表。
- `agents (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL DEFAULT 'default', name TEXT NOT NULL, host TEXT NOT NULL, os TEXT NOT NULL, arch TEXT NOT NULL, version TEXT NOT NULL, embedded INTEGER NOT NULL, last_seen_at INTEGER NOT NULL)`：已接入 Agent 节点记录。
- `devices (serial TEXT PRIMARY KEY, workspace_id TEXT NOT NULL DEFAULT 'default', agent_id TEXT NOT NULL, alias TEXT NOT NULL DEFAULT '', brand TEXT NOT NULL, model TEXT NOT NULL, android_version TEXT NOT NULL, sdk_int INTEGER NOT NULL, abi TEXT NOT NULL, width INTEGER NOT NULL, height INTEGER NOT NULL, last_battery INTEGER NOT NULL, last_online_at INTEGER NOT NULL)`：持久化已知设备信息与用户自定义备注名，实时在线与锁状态由内存 `Hub` 权威维护（启动时所有设备初始在线态一律重置为 `OFFLINE`，杜绝脏状态残留）。

### 3.4 五大全场景部署与跨网互访架构保障

同一套单二进制内核原生支撑从个人桌面到企业离线内网的 5 种部署拓扑，无需修改任何业务代码：

| 部署场景 | 运行拓扑与访问方式 | 核心工程保障机制 |
| :--- | :--- | :--- |
| **1. 个人桌面端自用（零配置）** | 桌面端/单二进制在本地以 `--mode=local --embed-agent=true` 启动并内置前端页面 | 免装 JDK/数据库，Loopback 安全免登，插上手机 10 秒即控；后续亦支持在桌面端一键切换“局域网密码共享” |
| **2. 集中 Web 式 + 桌面端/多机贡献设备** | 服务器跑中心 `aerotest-server --embed-agent=false`；员工电脑打开桌面端（或跑 `aerotest-agent`）填入中心 Server 地址接入 | **纯出站反向 WS 中继**：员工电脑与机房机器**零入站端口暴露**，穿透跨 VLAN、办公 Wi-Fi AP 隔离与 VPN，所有人浏览器统一访问中心 Web URL 即可互控设备 |
| **3. Docker / Compose 一键部署** | `aerotest-server` 编译时 `go:embed` 内嵌 `apps/web/dist`，提供单容器开箱即用镜像与 `docker-compose.yml` | ① **Linux 机房全容器化**：镜像内置 `adb`，挂载 `/dev/bus/usb` 一键纳管真机；<br>② **Mac/Win Docker 控制面**：由于 Mac/Win Docker VM 不支持 USB 直通，支持宿主机跑轻量 Agent 连容器，或容器设 `AEROTEST_ADB_SERVER_ADDR=host.docker.internal:5037` 直连宿主机 ADB |
| **4. 办公内网 IP 互相访问（无 HTTPS 证书）** | 团队成员在浏览器通过 `http://192.168.x.x:8080` 直接互访 | ① 视频流检测到非 HTTPS 自动从 `WebCodecs` 无感切换 `JMuxer MSE`；<br>② 剪贴板面板内置非安全上下文文本框 + `execCommand` 兜底（不依赖受限的 `navigator.clipboard`）；<br>③ 动态适配非 `Secure` Cookie 与 `ws-ticket` |
| **5. 企业纯内网离线私有化（Air-Gapped）** | 内网 K8s / Docker / 物理机集群 + Nginx/Ingress 反向代理，完全隔离公网 | ① **100% 零外部 CDN**：前端字体、图标、脚本全量本地打包；<br>② **离线二进制闭环**：`scrcpy-server` 内置 `go:embed`，Docker 镜像与离线包内置 `adb`（并支持 `AEROTEST_MIRROR_BASE_URL` 内网私有源）；<br>③ 全 WebSocket 连接内置 **`20s` 协议层保活心跳**，防止企业 Nginx/负载均衡默认 `60s` 空闲掐断长连接；<br>④ 预留 `RelayBroker` 与 `Store` 接口，平滑扩展至 PostgreSQL + Redis 多副本高可用集群 |

---

## 4. 协议层精确规范（`packages/protocol`）

### 4.1 HTTP REST 与 WebSocket 端点清单

| 方法与路径 | 用途 | 鉴权要求 |
| :--- | :--- | :--- |
| `GET /api/v1/health` | 服务存活与版本健康检查 | 公开 |
| `GET /api/v1/auth/mode` | 查询当前鉴权模式、是否需初始化管理员及当前登录态 | 公开 |
| `POST /api/v1/auth/setup` | 首次启动创建本地管理员账号 | 仅 `setupRequired=true` 时可用 |
| `POST /api/v1/auth/login` | 账号密码登录，返回 JWT（并设置 HttpOnly Session Cookie） | 公开 |
| `POST /api/v1/auth/logout` | 退出登录并清除 Cookie | 已认证用户 |
| `POST /api/v1/auth/ws-ticket` | 签发 30 秒有效期的单次 WebSocket 握手 Ticket | 已认证用户 |
| `GET /api/v1/devices` | 获取全部设备快照列表（含在线状态、电量、当前租约占用信息） | 已认证用户 |
| `PATCH /api/v1/devices/{serial}` | 修改设备自定义别名（`alias`） | 已认证用户 |
| `POST /api/v1/sessions` | 申请设备独占远控租约（参数：`serial`, `qualityPreset`），返回 `sessionId`, `leaseId` | 已认证用户 |
| `DELETE /api/v1/sessions/{sessionId}` | 主动释放指定远控会话租约 | 租约持有者或管理员 |
| `GET /api/v1/events` (WS) | 前端全局实时事件流（设备上下线、电量变更、租约状态变更） | Loopback / Cookie / `ticket` |
| `GET /api/v1/sessions/{sessionId}/stream` (WS) | 前端远控二进制媒体与触控双向流 | Loopback / Cookie / `ticket` + 校验会话归属 |
| `GET /api/v1/agent/control` (WS) | 独立 Agent 常驻控制信令通道 | `Authorization: Bearer <agent_token>` |
| `GET /api/v1/agent/stream/{sessionId}` (WS) | 独立 Agent 按需建立的单路远控二进制媒体通道 | `Authorization: Bearer <agent_token>` |

### 4.2 Server ↔ Agent 控制信令消息（JSON Envelope）
常驻控制通道采用带 `reqId` 的轻量 JSON 信令包，所有请求-响应类指令强制 `5s` 超时：

```json
{
  "type": "session.start",
  "reqId": "req_01J...",
  "ts": 1765363200000,
  "payload": {
    "sessionId": "ses_01J...",
    "serial": "Qin2Pro1911000823",
    "maxSize": 1080,
    "bitRate": 4000000,
    "maxFps": 60
  }
}
```
核心信令类型：
- **Agent → Server**：`agent.register`（携带主机信息与当前全量设备快照）、`agent.heartbeat`、`device.upsert`（插拔上线或电量/分辨率更新）、`device.offline`、`session.stopped`（Scrcpy 异常退出主动上报原因）。
- **Server → Agent**：`session.start`（启动指定手机 Scrcpy 并建立对应 `sessionId` 媒体流）、`session.stop`（销毁指定 `sessionId` 的 Scrcpy 进程）、`session.keyframe`（请求立即输出 IDR 关键帧）、`session.quality`（动态切换画质档位重新协商编码流）。

### 4.3 12 字节二进制媒体与控制帧协议（Binary WS）
媒体与触控通道全程使用 **WebSocket Binary Message**，无任何 JSON/Base64 序列化开销。所有多字节整数统一采用 **Big-Endian（网络字节序）**，固定 **12 字节帧头**：

```text
 0                   1                   2                   3
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|  Version (1)  |   FrameType   |          Flags / Meta         |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                     Timestamp / PTS (64-bit)                  |
|                        (Microseconds)                         |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                        Payload (N bytes) ...                  |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

#### 上行帧类型（Agent → Server → Web）
| `FrameType` | 名称 | `Flags` (uint16) | `Timestamp` (uint64) | `Payload` 格式 |
| :--- | :--- | :--- | :--- | :--- |
| `0x01` | `VIDEO_CONFIG` | 视频当前旋转角 (`0/90/180/270`) | 采集微秒时间戳 | H.264 Annex-B `SPS + PPS` 配置字节流 |
| `0x02` | `VIDEO_KEYFRAME` | `0x0001` | Scrcpy PTS (μs) | H.264 Annex-B `IDR` 关键帧数据 |
| `0x03` | `VIDEO_PFRAME` | `0x0000` | Scrcpy PTS (μs) | H.264 Annex-B 非关键帧（P 帧）数据 |
| `0x04` | `SCREEN_META` | 旋转角 (`0/90/180/270`) | 采集微秒时间戳 | `8 Bytes`: `[codedWidth: uint16][codedHeight: uint16][physicalWidth: uint16][physicalHeight: uint16]` |
| `0x05` | `CLIPBOARD_EVENT` | `0` | 采集微秒时间戳 | UTF-8 编码的手机剪贴板最新文本 |
| `0x06` | `PONG` | `0` | 原样回显客户端 `PING` 的时间戳 | 空（0 字节），用于前端精确计算端到端 RTT 延迟 |

#### 下行帧类型（Web → Server → Agent）
| `FrameType` | 名称 | `Flags` (uint16) | `Timestamp` (uint64) | `Payload` 格式 |
| :--- | :--- | :--- | :--- | :--- |
| `0x10` | `TOUCH_EVENT` | `action` (`0=DOWN, 1=UP, 2=MOVE, 3=CANCEL`) | 前端事件毫秒/微秒时间戳 | `14 Bytes`: `[pointerId: uint32][x: uint16][y: uint16][screenWidth: uint16][screenHeight: uint16][pressure: uint16 (0..65535)]` |
| `0x11` | `SCROLL_EVENT` | `0` | 前端时间戳 | `16 Bytes`: `[x: uint16][y: uint16][screenWidth: uint16][screenHeight: uint16][hScroll: int32][vScroll: int32]` |
| `0x12` | `KEY_EVENT` | `action` (`0=DOWN, 1=UP, 2=CLICK`) | 前端时间戳 | `8 Bytes`: `[androidKeyCode: uint32][metaState: uint32]`（覆盖 Home=3, Back=4, AppSwitch=187, Power=26, Vol+=24, Vol-=25 及标准键盘码） |
| `0x13` | `TEXT_INJECT` | `0` | 前端时间戳 | UTF-8 文本字节流（直接输入英文字符或快捷发送文本） |
| `0x14` | `SET_CLIPBOARD` | `pasteFlag` (`1=写入并自动触发粘贴, 0=仅写入剪贴板`) | 前端时间戳 | UTF-8 剪贴板文本字节流 |
| `0x15` | `SET_QUALITY` | `maxFps` (uint16) | 前端时间戳 | `6 Bytes`: `[maxSize: uint16][bitRate: uint32]`（预设三档：流畅 `540p/1.5Mbps/30fps`、高清 `720p/3Mbps/60fps`、原画 `1080p/6Mbps/60fps`） |
| `0x16` | `PING` | `0` | 前端 `performance.now() * 1000` (μs) | 空（0 字节），由 Agent 收到后回发 `0x06 PONG`（测算含 Server + Agent 全链路真实 RTT） |
| `0x17` | `DEVICE_COMMAND` | `cmdType` (`1=ROTATE_DEVICE, 2=SCREEN_POWER_OFF, 3=SCREEN_POWER_ON, 4=EXPAND_NOTIFICATIONS`) | 前端时间戳 | 空（0 字节），映射为 Scrcpy Control Socket 原生设备控制消息 |

---

## 5. Android Agent 核心设计（`apps/agent`）

### 5.1 底层依赖零配置与合规加载（`internal/deps`）
1. **`scrcpy-server`（Apache-2.0，固定官方稳定版 v2.7）**：
   - 加载优先级：`AEROTEST_SCRCPY_SERVER_PATH` 环境变量 → `~/.aerotest/plugins/scrcpy-server.jar`（预留后续热更覆盖能力） → Go 二进制内置 `//go:embed assets/scrcpy-server-v2.7.jar`（解压写入 `~/.aerotest/cache/scrcpy-server-v2.7.jar` 并校验固定 SHA-256 值）。
2. **`adb`（Android Platform Tools，Apache-2.0）**：
   - 加载优先级：`AEROTEST_ADB_PATH` → `~/.aerotest/bin/adb(.exe)` → 系统 `PATH` 中的 `adb` → 若均不存在，自动按当前 `runtime.GOOS`（`darwin`/`linux`/`windows`）从官方镜像拉取对应 `platform-tools` 压缩包，校验 SHA-256 后仅提取 `adb`（及 Windows 所需的 `AdbWinApi.dll` / `AdbWinUsbApi.dll`）到 `~/.aerotest/bin/` 并赋予可执行权限。
   - **安全铁律**：Agent 退出时**严禁调用 `adb kill-server`**，避免中断开发者宿主机正在运行的 Android Studio 或其他调试连接。

### 5.2 纯 Go ADB Smart Socket 客户端（`internal/adb`）
- **连接与自启动**：直接通过 TCP 连接 `127.0.0.1:5037`（支持 `AEROTEST_ADB_SERVER_ADDR` 配置）。若连接被拒绝，调用定位到的 `adb start-server`（`5s` 超时）后重连。
- **事件驱动热插拔**：开启独立协程维持 `host:track-devices` 长流，按 4 字节十六进制长度前缀实时解析设备状态变化；当状态变为 `device` 时立即触发并发元数据采集协程，当状态变为 `offline` 或消失时立即上报 `device.offline` 并强制回收该设备关联的 Scrcpy 会话。
- **严格超时保护**：所有单次查询（`getprop`、`wm size`、`dumpsys battery`、`adb push`、`forward`）均通过短连接执行并强制包裹 `context.WithTimeout(ctx, 3*time.Second)`。任何超时立刻关闭对应 TCP Socket，绝不阻塞其他设备协程。

### 5.3 Scrcpy 会话生命周期与编码器三级自愈（`internal/scrcpy`）
1. **推送与端口隧道**：
   - 将 `scrcpy-server.jar` 推送至手机 `/data/local/tmp/aerotest-scrcpy-server.jar`。
   - 动态分配本机空闲端口建立 `adb forward tcp:<localPort> localabstract:scrcpy_<scid>`（每次会话随机 31-bit `scid`，支持同机多台手机并行远控互不冲突；会话退出时必定执行 `forward --remove`）。
2. **启动参数与低版本/特殊芯片兼容（针对 Android 9 + 展锐等芯片专项优化）**：
   - 基础参数：`CLASSPATH=/data/local/tmp/aerotest-scrcpy-server.jar app_process / com.genymobile.scrcpy.Server 2.7 tunnel_forward=true audio=false control=true cleanup=true send_device_meta=true send_frame_meta=true send_dummy_byte=true send_codec_meta=true video_codec=h264 max_size=<alignedMaxSize> video_bit_rate=<bitRate> max_fps=<maxFps> video_codec_options=i-frame-interval=2,profile=1,level=2048`（显式 `audio=false` 兼容 API < 30；`max_size` 向下对齐到 16 的整数倍防止 `576×1440` 等特殊比例触发硬编宏块对齐报错；优先请求 Baseline Profile 消除 B 帧延迟）。
   - **三级自愈回退**：
     - **Level 1**：默认硬件编码器 + Baseline Profile 选项启动；
     - **Level 2**：若 `1.5s` 内流断开或 stderr 捕获 `MediaCodec` / `CodecException`（部分老旧展锐/联发科芯片拒绝自定义 `video_codec_options`），自动去掉 `video_codec_options` 仅保留 16 像素对齐的 `max_size` 重试硬编；
     - **Level 3**：若默认硬编仍失败，查询或指定系统保底软编 `video_encoder=OMX.google.h264.encoder`（或 Android 10+ `c2.android.avc.encoder`）并将 `max_size` 降至 `720` 保底点亮画面。
3. **双 Socket 无阻塞读写**：
   - `tunnel_forward=true` 模式下，依次建立 **Video Socket** 与 **Control Socket**。
   - **Video Reader 协程**：解析 Scrcpy `12-byte Frame Meta`（`[PTS+Flags 8B][PacketSize 4B]`，最高位 bit63 表示 `CONFIG` 帧 SPS/PPS，bit62 表示 `KEYFRAME` IDR），封装为 AeroTest `12-byte` 协议帧直接送出；同时解析 `SPS` 尺寸变化实时发射 `0x04 SCREEN_META` 帧（应对手机横竖屏旋转）。
   - **Control Writer/Reader 协程**：将收到的下行二进制帧（`TOUCH_EVENT`、`SCROLL_EVENT`、`KEY_EVENT`、`TEXT_INJECT`、`SET_CLIPBOARD`、`DEVICE_COMMAND`）编码为 Scrcpy v2.7 Control Binary 消息写入 Control Socket（带 `2s` `SetWriteDeadline` 防卡死）；同时监听 Control Socket 上行剪贴板同步消息转成 `0x05 CLIPBOARD_EVENT` 帧推给前端。
   - **进程必杀清理**：通过统一的 `sessionCtx` 控制，`Stop()` 时关闭两个 Socket、终止 `app_process` Shell 连接并移除 `adb forward`，确保手机端 `scrcpy-server` 随 Socket EOF 自动退出无残留。

---

## 6. Server 会话租约状态机与零拷贝中继（`apps/server`）

### 6.1 CAS 防死锁会话租约状态机（`internal/hub`）
每台设备在 `Hub` 中拥有独立互斥保护的状态记录：
- `OFFLINE`：设备未连接或所属 Agent 断线。
- `IDLE`：设备在线且无活跃远控租约。
- `BUSY`：携带 `{SessionID, LeaseID, OwnerUserID, OwnerName, AcquiredAt, LastActiveAt}`。

**状态流转铁律**：
1. **申请租约（`AcquireLease`）**：仅当设备处于 `IDLE` 时原子切换为 `BUSY` 并生成唯一 `LeaseID`；若已处于 `BUSY`，当请求者为**同一用户**且携带 `takeover=true`（或管理员强制接管）时，先按旧 `SessionID` 关闭旧前端连接、复用或重启流后再签发新 `LeaseID`；否则返回 `409 Conflict`（附带当前占用人姓名），**绝不修改已有锁状态**。
2. **CAS 精确释放（`ReleaseLease(serial, leaseId)`）**：仅当设备当前 `BUSY.LeaseID == leaseId` 时才允许将设备回置为 `IDLE` 并通知 Agent `session.stop`。任何抢锁失败的连接关闭或过期旧连接的延迟 `onClose` 回调因 `leaseId` 不匹配直接空操作返回，**100% 杜绝误释放他人锁**。
3. **Agent 重连世代号（Generation ID）保护**：每次 Agent 建立 `/api/v1/agent/control` 连接分配递增 `connGen`。旧连接异步断开触发清理时，严格比对 `agent.currentConnGen == closedConnGen`，防止闪断重连瞬间旧 `onClose` 把刚重连成功的 Agent 误刷成离线。
4. **看门狗兜底回收**：Server 每 `3s` 扫描活跃会话，若前端 Stream WS 已断开或超过 `12s` 无任何帧/心跳交互，自动触发 `ReleaseLease(serial, leaseId)` 并通知 Agent 停止推流。

### 6.2 首帧秒开缓存与零拷贝扇出（`internal/relay`）
`RelaySession` 在内存中维护两个极小快照：
- `lastScreenMeta []byte`（最近一次 `0x04 SCREEN_META` 完整帧）
- `lastVideoConfig []byte`（最近一次 `0x01 VIDEO_CONFIG` SPS/PPS 完整帧）
- `gopCache [][]byte`（从最近一个 `0x02 VIDEO_KEYFRAME` 起至当前最新的 P 帧环形切片，上限 `60` 帧或 `2MB`，遇到新 `VIDEO_KEYFRAME` 立即清空重置）

当浏览器连入 `/api/v1/sessions/{sessionId}/stream` 完成握手瞬间，`RelaySession` 立即按序下发 `lastScreenMeta` → `lastVideoConfig` → 当前 `gopCache`（或同时向 Agent 发送 `session.keyframe`），浏览器无需等待下一个 I 帧周期即可在几十毫秒内解码出清晰首帧。前端慢消费保护：每个客户端配备带缓冲发送队列，若网络严重拥塞写满缓冲，遇到新 `VIDEO_KEYFRAME` 时主动丢弃未发出的陈旧 P 帧直接跳到最新关键帧，防止延迟无限堆积。

---

## 7. React 19 前端远控工作台设计（`apps/web`）

### 7.1 视觉系统与页面布局
- **明暗双主题语义变量**：
  - 浅色模式：背景画布 `#F3F6FB`、卡片表面 `#FFFFFF`、顶栏毛玻璃 `rgba(255,255,255,0.88)`、主色 `#2563EB`、在线状态绿 `#10B981`。
  - 暗色模式：背景画布 `#0B1120`、侧栏/顶栏 `#111928`、卡片表面 `#141E30`、边框 `#26354D`、主色 `#3B82F6`。
- **设备实时大厅（`DeviceHubPage`）**：
  - 顶部统计栏（在线设备、空闲可借用、远控中、接入节点数）+ 关键词搜索（型号/序列号/别名）+ 状态过滤 Tab + 主题切换。
  - 响应式设备卡片网格：显示设备品牌型号、自定义别名快捷编辑、序列号、`Android 版本 (API)`、物理分辨率、电量图标与百分比、状态徽标（空闲 / 某用户使用中）、主操作按钮「立即远控」。
  - 全局连接 `/api/v1/events` WebSocket（带指数退避自动重连，上限 `5s`），手机插拔与锁状态实时局部更新。
- **沉浸式远控工作台（`RemoteStudioPage`）**：
  - **顶部紧凑导航栏**：返回大厅按钮、当前设备型号与序列号徽标、**HUD 实时状态胶囊**（FPS、实时码率、端到端 RTT ms、解码器徽标 `WebCodecs GPU` / `JMuxer MSE`）、画质档位下拉切换（540p / 720p / 1080p）、主动「结束远控」按钮。
  - **中央自适应真机舞台（`ScreenStage`）**：基于 `ResizeObserver` 与 `SCREEN_META` 动态计算等比最大内接矩形，完美适配 `576×1440` 超窄竖屏与横屏旋转动画；画布四周圆角机身边框包裹。
  - **紧贴机身右侧快捷栏（`DeviceDock`）**：电源键、音量+、音量-、静音/唤醒、高清截图（直接调用 `canvas.toBlob('image/png')` 触发浏览器下载 `AeroTest_<model>_<timestamp>.png`）、返回（Back）、主页（Home）、多任务（AppSwitch）。
  - **右侧效率面板（可折叠）**：
    - 键盘直输模式开关（聚焦画布时自动捕获退格、回车、方向键与英文字符输入）；
    - 多语言文本快捷输入框（解决中文输入法合成文本一键注入手机）；
    - 双向剪贴板同步区（展示手机端复制过来的最新剪贴板内容，支持一键写入手机剪贴板并自动粘贴）；
    - 设备实时硬件属性卡片。

### 7.2 双引擎零泄漏视频解码管线（`VideoDecoderPipeline`）
1. **引擎自动探测**：
   - 当 `window.isSecureContext && typeof window.VideoDecoder === 'function'` 为真（覆盖 `localhost`、`127.0.0.1`、HTTPS 域名与后续 Electron 桌面端）时，启用 **`WebCodecsDecoder`**。
   - 否则（如通过非 HTTPS 局域网 IP `http://192.168.x.x` 访问）自动降级启用 **`JMuxerDecoder`**。
2. **`WebCodecsDecoder` 零内存泄漏实现**：
   - 收到 `0x01 VIDEO_CONFIG` 帧时，从 `SPS` NALU 提取 `profile_idc`、`constraint_set_flags`、`level_idc` 拼接标准 `avc1.PPCCLL` 字符串，调用 `decoder.configure({ codec, optimizeForLatency: true, hardwareAcceleration: 'prefer-hardware' })`。
   - 收到 `0x02 VIDEO_KEYFRAME` / `0x03 VIDEO_PFRAME` 时构造 `EncodedVideoChunk` 送入 `decoder.decode()`。
   - 在 `output(frame: VideoFrame)` 回调中：同步校正 `<canvas>` 像素宽高，执行 `ctx.drawImage(frame, 0, 0)`，并**在 `try ... finally` 中无条件执行 `frame.close()`**，确保 GPU 纹理与显存零驻留、零泄漏。
3. **`JMuxerDecoder` 低延迟降级实现**：
   - 配置 `mode: 'video', flushingTime: 0, fps: 60`；监听 `document.visibilitychange`，标签页从后台切回前台时若 `video.buffered.end(0) - video.currentTime > 0.3`，立即将 `video.currentTime` 追平至最新帧边缘，消除后台累积延迟。

### 7.3 精准触控映射与单点生命周期清理
- **触控与手势处理（`TouchMapper`）**：
  - 监听画布 `pointerdown` / `pointermove` / `pointerup` / `pointercancel` 与 `wheel` 事件。
  - `pointerdown` 时调用 `element.setPointerCapture(e.pointerId)`，确保拖拽滑出画布外松手依然准确发送 `TOUCH_EVENT(UP)`，永不悬空卡死按下态。
  - `pointermove` 使用 `requestAnimationFrame` 合帧节流（每渲染帧至多发送一次最新位移坐标），将前端鼠标位置映射至 `SCREEN_META` 当前编码分辨率 `[0..codedWidth, 0..codedHeight]` 整数坐标。
- **单点销毁控制器（`RemoteSessionController`）**：
  - 将会话租约释放、媒体 WebSocket、RTT `PING` 定时器、`ResizeObserver`、`VideoDecoder.close()` / `JMuxer.destroy()` 全部收拢于单个类的 `dispose()` 方法。
  - React `useEffect` 卸载时仅调用 `controller.dispose()`（并通过 `navigator.sendBeacon` 或 `fetch(..., { keepalive: true })` 触发租约释放兜底），**绝不注册未清理的全局 `document` 监听器，绝不在卸载生命周期强制 `navigate` 劫持用户路由跳转**。

---

## 8. 错误处理与安全边界

| 故障场景 | 预期保护与自愈行为 |
| :--- | :--- |
| 宿主机未安装 `adb` 且 `5037` 未启动 | `deps` 模块自动下载匹配 OS 的官方 Platform Tools 提取 `adb`（校验 SHA-256），自动执行 `adb start-server` 拉起服务 |
| 远控中途用户直接拔掉手机 USB 线 | `host:track-devices` 在 `100ms` 内捕获离线 → Agent 终止对应 Scrcpy 并上报 `device.offline` → Server 立即回收租约并通过 Stream WS 下发离线关闭码 → 前端弹出优雅提示「设备已断开连接」 |
| 单台手机 `adbd` 进程半死挂起不响应 | 单命令 `3s context.WithTimeout` 触发取消关闭该 Socket，仅将该设备标为响应超时，不影响同机其他手机与 Agent 主心跳 |
| 两个用户同时点击同一台空闲手机 | Server `Hub` 互斥锁保证仅第一个请求获得 `leaseId`，第二个请求收到 `409 Conflict` 并提示「当前正由 XX 使用中」；失败方关闭页面绝不误解锁 |
| 浏览器标签页崩溃或电脑直接合盖断网 | Stream WS 断开或 `12s` 看门狗超时 → Server 自动回收 `leaseId` 并下发 `session.stop` → Agent 立即杀死手机端 `scrcpy-server` 释放编码器 |
| 手机硬件 H.264 编码器不支持特定 Profile | Agent `scrcpy` 模块触发三级自愈回退（降级编码参数 → 切换系统软编 `OMX.google.h264.encoder`），确保画面正常输出 |

---

## 9. 测试与真机验收策略

### 9.1 自动化单元测试
1. **`packages/protocol`（Go `go test` + TS `vitest`）**：
   - 验证 Go 与 TypeScript 两端对所有 `0x01..0x06` 及 `0x10..0x17` 12 字节二进制帧的双向跨语言编解码字节级完全一致，覆盖空负载、截断残包与超大帧边界。
2. **`apps/server`（Go `go test -race`）**：
   - 开启 `-race` 竞态检测，并发压测 `Hub` 租约状态机（多线程同时抢锁、非持有者尝试释放、Agent 闪断重连 `connGen` 乱序 `onClose`、看门狗过期回收）。
   - 测试 `AuthProvider` 在 `127.0.0.1` Loopback 免登与 `0.0.0.0` 管理员初始化/JWT 拦截/Ticket 单次消费下的安全边界。
   - 测试 `RelaySession` 的 `SPS/PPS` + `GOP` 关键帧缓存对新接入客户端的瞬时重放顺序。
3. **`apps/agent`（Go `go test -race`）**：
   - 使用本地 Mock TCP `5037` Server 验证 `host:track-devices` 流解析、粘包拆包与 `3s` 命令超时隔离。
   - 使用真实 H.264 Annex-B 样本流测试 Scrcpy `12-byte Frame Meta` 解析与 `SPS` 分辨率提取。
4. **`apps/web`（`vitest`）**：
   - 测试 `TouchMapper` 在各种容器缩放比、留黑边（Letterbox）与横竖屏旋转下的坐标映射精度。
   - 测试 `RemoteSessionController.dispose()` 调用后定时器、WebSocket 与解码器资源 100% 释放。

### 9.2 本机 `Qin 2 Pro` 真机端到端验收清单
在开发完成后，直接连接本机 `Qin 2 Pro`（`Qin2Pro1911000823`，Android 9，`576×1440`）逐项实测验证：
1. **双模启动验证**：分别验证 `aerotest-server --embed-agent=true`（单进程合体模式）与 `aerotest-server --embed-agent=false` + 独立 `aerotest-agent`（双进程分布式模式）下设备均能秒级上线，型号、系统版本、分辨率（`576×1440`）与电量准确显示。
2. **极速投屏与画质切换**：浏览器进入远控台，验证 `WebCodecs GPU` 引擎激活，首帧出画 `< 500ms`，切换 `540p / 720p / 1080p` 三档画质画面平滑重建无卡死。
3. **全套交互闭环**：验证点击、上下滑动列表、长按图标、鼠标滚轮、底部三大金刚键（Home/Back/AppSwitch）、音量键、文本注入、剪贴板双向同步及高清 PNG 截图导出全部在真机真实生效。
4. **生命周期与稳定性验证**：退出远控或直接关闭标签页后，通过 `adb -s Qin2Pro1911000823 shell ps` 验证手机端无残留 `scrcpy` 进程，设备大厅状态立即恢复为「空闲」。
