# AeroTest M1-B（Go Agent 与 Server 远控核心层）实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 完成 `apps/agent`（底层依赖零配置加载、纯 Go ADB 5037 事件驱动客户端、Scrcpy v2.7 三级编码自愈推流与控制注入、独立 WS Bridge 与可嵌入 `agentcore`）与 `apps/server`（纯 Go SQLite 存储、智能双模防反代绕过鉴权、CAS 会话租约锁 `Hub`、首帧秒开 GOP 缓存中继与 REST/WS API），并在本机 `Qin 2 Pro` Android 真机上实测跑通双模 H.264 推流与控制闭环。

**Architecture:** `apps/agent/pkg/agentcore` 通过 `protocol.AgentBridge` 与传输解耦，既可由 `apps/agent/cmd/agent` 通过 `WSAgentBridge` 反向连接远端 Server，也可由 `apps/server/cmd/server` 通过 `LocalMemoryBridge` 在单二进制内零拷贝内嵌启动。Scrcpy 严格遵循上游 v2.7 `tunnel_forward=true` 双 Socket 握手协议（先读 Video Socket 1 字节 Dummy Byte 再立即连 Control Socket，彻底规避 `LocalServerSocket.accept()` 死锁）。

**Tech Stack:** Go 1.23+, `github.com/coder/websocket` (ISC), `modernc.org/sqlite` (BSD-3, 纯 Go 免 CGO), `golang.org/x/crypto/bcrypt` (BSD-3), 官方 `scrcpy-server` v2.7 (Apache-2.0).

---

## 文件结构映射（File Structure）

| 文件路径 | 职责说明 |
| :--- | :--- |
| `apps/agent/go.mod` | Agent 依赖声明（引用本地 `packages/protocol` 与 `coder/websocket`） |
| `apps/agent/internal/deps/assets/scrcpy-server-v2.7.jar` | 官方 Apache-2.0 `scrcpy-server` v2.7 内置保底二进制资源 |
| `apps/agent/internal/deps/manager.go` | `scrcpy-server`（外部热更目录优先 + `go:embed` 保底 + SHA-256 校验）与 `adb` 定位/按需下载器 |
| `apps/agent/internal/deps/manager_test.go` | 依赖优先级覆盖、嵌入式解压与 SHA-256 校验单测 |
| `apps/agent/internal/adb/client.go` | 纯 Go ADB Smart Socket (`127.0.0.1:5037`) 客户端：自启动、`host:track-devices`、3s 超时隔离命令、端口转发与文件推送 |
| `apps/agent/internal/adb/client_test.go` | 基于本地 Mock 5037 TCP Server 的协议解析、热插拔流、超时隔离单测 |
| `apps/agent/internal/scrcpy/control_wire.go` | Scrcpy v2.7 Control Socket 二进制消息精确编码与 Device Clipboard 消息解码 |
| `apps/agent/internal/scrcpy/session.go` | Scrcpy 会话生命周期、双 Socket 无死锁握手、三级编码器自愈回退、H.264 Frame Meta 解析 |
| `apps/agent/internal/scrcpy/session_test.go` | Scrcpy v2.7 控制指令字节编码、视频流握手及 Frame Meta -> AeroTest 12-Byte 帧转换单测 |
| `apps/agent/pkg/agentcore/runtime.go` | `agentcore.Runtime`：整合 ADB 热插拔监听、15s 低频电量探活、Scrcpy 会话池与 `ControlHandler` |
| `apps/agent/internal/wsbridge/bridge.go` | 独立分布式模式下的出站 Control WS + Per-Session Stream WS 客户端实现（`20s` Ping 保活） |
| `apps/agent/cmd/agent/main.go` | `aerotest-agent` 独立二进制 CLI 入口（编译体积 ~10-15MB） |
| `apps/server/go.mod` | Server 依赖声明（引用 `packages/protocol`、`apps/agent`、`modernc.org/sqlite`、`coder/websocket`、`bcrypt`） |
| `apps/server/internal/store/sqlite.go` | `Store` 接口与纯 Go SQLite WAL 模式实现（含 `workspace_id` 多租户预留） |
| `apps/server/internal/store/sqlite_test.go` | SQLite 建表迁移、用户/节点/设备 CRUD 与重启离线重置单测 |
| `apps/server/internal/auth/provider.go` | `AuthProvider` 接口与双模实现（`local` 防反代绕过免登 vs `server` 管理员初始化/JWT/Cookie/WS-Ticket/AgentToken） |
| `apps/server/internal/auth/provider_test.go` | Loopback 安全边界（拒绝 `X-Forwarded-*` 伪造）、JWT 登录与单次 WS Ticket 消费单测 |
| `apps/server/internal/hub/hub.go` | Agent 注册表、`connGen` 防闪断误离线、CAS 会话租约状态机、`12s` 看门狗与全局前端事件广播 |
| `apps/server/internal/hub/hub_test.go` | `-race` 并发抢锁、抢锁失败释放不误伤他人、`connGen` 乱序断连与看门狗回收单测 |
| `apps/server/internal/relay/relay.go` | `RelayManager`、`RelaySession`（`SCREEN_META` + `SPS/PPS` + `GOP` 关键帧秒开缓存）与 `LocalMemoryBridge` |
| `apps/server/internal/relay/relay_test.go` | 首帧秒开 GOP 重放顺序、慢消费者跳关键帧与 `LocalMemoryBridge` 双向管道单测 |
| `apps/server/internal/httpapi/server.go` | HTTP REST 路由、WebSocket 端点（含 `20s` 心跳保活）与静态前端资源托管入口 |
| `apps/server/cmd/server/main.go` | `aerotest-server` 主程序入口（支持 `--mode=local|server`、`--embed-agent=true|false`） |
| `apps/server/internal/httpapi/e2e_test.go` | Server + Agentcore 全链路自动化集成测试及真机条件实测 |

---

### Task 1: 实现 Agent 底层依赖管理器与纯 Go ADB Smart Socket 客户端 (`apps/agent/internal/deps` & `adb`)

**Files:**
- Modify: `apps/agent/go.mod`
- Create: `apps/agent/internal/deps/assets/scrcpy-server-v2.7.jar`
- Create: `apps/agent/internal/deps/manager.go`
- Create: `apps/agent/internal/deps/manager_test.go`
- Create: `apps/agent/internal/adb/client.go`
- Create: `apps/agent/internal/adb/client_test.go`

- [ ] **Step 1: 下载官方 Apache-2.0 `scrcpy-server` v2.7 资源并更新 `apps/agent/go.mod`**
  - 从 `https://github.com/Genymobile/scrcpy/releases/download/v2.7/scrcpy-server-v2.7` 下载官方构建包保存为 `apps/agent/internal/deps/assets/scrcpy-server-v2.7.jar`，计算并记录其固定 SHA-256 哈希常量。
  - 在 `apps/agent/go.mod` 添加 `github.com/EricChan-dev/aerotest/packages/protocol`（含 `replace => ../../packages/protocol/go` 兼容 `GOWORK=off` Docker 构建）。

- [ ] **Step 2: TDD 实现 `internal/deps/manager.go`**
  - 先写 `manager_test.go` 测试：
    1. 环境变量 `AEROTEST_SCRCPY_SERVER_PATH` 优先；
    2. `<homeDir>/plugins/scrcpy-server.jar` 热更覆盖次之；
    3. 默认自动释放内置 `//go:embed assets/scrcpy-server-v2.7.jar` 到 `<homeDir>/cache/scrcpy-server-v2.7.jar` 并校验 SHA-256；
    4. `ResolveADB(ctx)` 按 `AEROTEST_ADB_PATH` → `<homeDir>/bin/adb` → `exec.LookPath("adb")` → 可配置镜像源 `AEROTEST_MIRROR_BASE_URL` ZIP 下载解压（带 SHA-256 可选校验与 HTTP 超时保护）。
  - 实现并通过 `go test -race -v ./apps/agent/internal/deps/...`。

- [ ] **Step 3: TDD 实现纯 Go ADB Smart Socket 客户端 (`internal/adb/client.go`)**
  - 先写 `client_test.go`（启动本地临时 TCP Server 模拟 `127.0.0.1:5037` ADB Daemon）：
    1. 测试 `%04x` 长度前缀编码、`OKAY`/`FAIL` 响应解析；
    2. 测试 `TrackDevices(ctx)` 实时流解析设备上线（`device`）与拔线离线（`offline`/移除）；
    3. 测试 `InspectDevice(ctx, serial)` 解析 `Qin 2 Pro` 真实属性样本（`ro.product.brand`, `ro.product.model`, `ro.build.version.release`, `ro.build.version.sdk`=`28`, `ro.product.cpu.abi`=`arm64-v8a`, `wm size`=`Physical size: 576x1440`, `dumpsys battery`=`level: 85`）；
    4. 测试单命令 `3s` 超时强制中断（模拟某台假死手机不返回数据，`InspectDevice` 在超时后立即返回 `context.DeadlineExceeded`，绝不挂死协程）。
  - 实现 `internal/adb/client.go`：
    - 支持 `AEROTEST_ADB_SERVER_ADDR`（默认 `127.0.0.1:5037`，兼容 Docker `host.docker.internal:5037`）；
    - 当连接 `127.0.0.1:5037` 被拒绝时，自动调用 `deps.ResolveADB` 执行 `adb start-server`（5s 超时）后重连；**严禁在任何关闭流程调用 `adb kill-server`**；
    - 实现 `TrackDevices`、`ShellCommand`（3s 默认超时）、`InspectDevice`、`ForwardLocalAbstract`、`RemoveForward`、`PushFile`（纯 Go ADB `SYNC:` `SEND` 协议直推文件到设备 `/data/local/tmp/...`，零外部进程依赖！）及 `OpenShellStream`（用于常驻运行 `scrcpy-server` `app_process` 并读取其 stdout/stderr）。
  - 运行 `go test -race -v ./apps/agent/internal/...` 全部通过后提交 Commit。

---

### Task 2: 实现 Scrcpy v2.7 推流控制引擎、`agentcore` Runtime、分布式 WS Bridge 与独立 `aerotest-agent` (`apps/agent`)

**Files:**
- Create: `apps/agent/internal/scrcpy/control_wire.go`
- Create: `apps/agent/internal/scrcpy/session.go`
- Create: `apps/agent/internal/scrcpy/session_test.go`
- Create: `apps/agent/pkg/agentcore/runtime.go`
- Create: `apps/agent/pkg/agentcore/runtime_test.go`
- Create: `apps/agent/internal/wsbridge/bridge.go`
- Create: `apps/agent/cmd/agent/main.go`

- [ ] **Step 1: TDD 实现 Scrcpy v2.7 控制协议与视频流解析 (`internal/scrcpy`)**
  - 先写 `session_test.go`：
    1. 严格对照上游 Scrcpy v2.7 `ControlMessageReader.java` 校验：
       - `TOUCH_EVENT` → 32 字节 `[type=2][action 1B][pointerId 8B][x 4B][y 4B][w 2B][h 2B][pressure 2B][actionBtn 4B][buttons 4B]`；
       - `SCROLL_EVENT` → 21 字节 `[type=3][x 4B][y 4B][w 2B][h 2B][hScroll 2B fixed][vScroll 2B fixed][buttons 4B]`；
       - `KEY_EVENT` → 14 字节 `[type=0][action 1B][keycode 4B][repeat 4B][metaState 4B]`（`KeyActionClick` 自动展开为 `DOWN` + `UP` 两条消息）；
       - `TEXT_INJECT` → `[type=1][len 4B][utf8]`（超过 300 字节按 UTF-8 字符边界自动分片）；
       - `SET_CLIPBOARD` → `[type=9][seq 8B][paste 1B][len 4B][utf8]`；
       - `DEVICE_COMMAND` → `Rotate`=`[11]`、`ScreenPowerOff`=`[10, 0]`、`ScreenPowerOn`=`[10, 2]`、`ExpandNotifications`=`[5]`；
       - 上行 `DeviceMessage.TYPE_CLIPBOARD (0)` → `[0][len 4B][utf8]` 解码并转换为 AeroTest `0x05 CLIPBOARD_EVENT` 帧。
    2. 模拟 Scrcpy v2.7 `tunnel_forward=true` 双 Socket 服务端，测试无死锁握手顺序（先在 Video Socket 收 `0x00` Dummy Byte → 立即建立 Control Socket → 收 64B Device Name + 12B Video Header `['h','2','6','4', width, height]` → 输出 `0x04 SCREEN_META` → 解析 12B Frame Meta 输出 `0x01 VIDEO_CONFIG` / `0x02 VIDEO_KEYFRAME` / `0x03 VIDEO_PFRAME`）。
  - 实现 `control_wire.go` 与 `session.go`（内置三级编码器自愈回退：Level 1 带 `i-frame-interval=2,profile=1` 硬编 → Level 2 默认硬编无附加 codec options → Level 3 `video_encoder=OMX.google.h264.encoder` `max_size=720` 保底；支持动态 `UpdateQuality` 平滑重启编码流而不断开上层 `StreamPipe`；`Stop()` 确保关闭双 Socket、终止 shell 流并移除 `adb forward`）。

- [ ] **Step 2: TDD 实现 `pkg/agentcore/runtime.go`、`internal/wsbridge/bridge.go` 与 `cmd/agent/main.go`**
  - `agentcore.Runtime`：启动时向 `AgentBridge` 发送 `agent.register`，通过 `adb.TrackDevices` 实时同步设备上下线（`device.upsert` / `device.offline`），每 `15s` 低频刷新在线设备电量；实现 `HandleControl` 处理 `session.start` / `session.stop` / `session.quality` / `session.keyframe`；设备拔线时自动销毁其活跃 Scrcpy 会话并上报 `session.stopped`。
  - `wsbridge`：使用 `github.com/coder/websocket` 连接 `/api/v1/agent/control`（携带 `Authorization: Bearer <token>`、指数退避自动重连、`20s` 心跳）及按需打开 `/api/v1/agent/stream/{sessionId}`。
  - `cmd/agent/main.go`：支持 `--server`、`--token`、`--name`、`--adb-addr` 参数与优雅退出信号（`SIGINT`/`SIGTERM`）。
  - 验证 `go test -race -v ./apps/agent/...` 通过，并编译 `go build -ldflags="-s -w" -o bin/aerotest-agent ./apps/agent/cmd/agent` 验证单二进制体积 `<= 20MB`。提交 Commit。

---

### Task 3: 实现 Go Server 存储层、智能双模鉴权、CAS 租约 `Hub` 与零拷贝 GOP 缓存 `Relay` (`apps/server/internal/...`)

**Files:**
- Modify: `apps/server/go.mod`
- Create: `apps/server/internal/store/sqlite.go`
- Create: `apps/server/internal/store/sqlite_test.go`
- Create: `apps/server/internal/auth/provider.go`
- Create: `apps/server/internal/auth/provider_test.go`
- Create: `apps/server/internal/hub/hub.go`
- Create: `apps/server/internal/hub/hub_test.go`
- Create: `apps/server/internal/relay/relay.go`
- Create: `apps/server/internal/relay/relay_test.go`

- [ ] **Step 1: TDD 实现纯 Go SQLite `Store` (`internal/store`)**
  - 使用 `modernc.org/sqlite`（WAL + `busy_timeout=5000`），建表 `system_settings`、`users`、`agents`、`devices`（全表带 `workspace_id` 默认 `'default'`），支持设备自定义 `alias` 持久化与历史离线设备列表合并查询。

- [ ] **Step 2: TDD 实现智能双模 `AuthProvider` (`internal/auth`)**
  - `--mode=local`：严格同时校验回环 `RemoteAddr`、`Host`/`Origin` 为 `localhost`/`127.0.0.1` 且**无任何 `X-Forwarded-*` 头**才授予本地免登管理员身份；测试伪造 `X-Forwarded-For` 时必须拒绝免登！
  - `--mode=server`：支持首次 `SetupAdmin`（`bcrypt`）与环境变量 `AEROTEST_ADMIN_USER`/`AEROTEST_ADMIN_PASSWORD` 自动初始化、`HMAC-SHA256` JWT + 自适应 `Secure` Cookie、30 秒一次性 `ws-ticket`（原子消费后立即失效）与 `AgentToken` 校验。

- [ ] **Step 3: TDD 实现 CAS 防死锁 `Hub` 与秒开缓存 `Relay` + `LocalMemoryBridge` (`internal/hub` & `internal/relay`)**
  - `Hub`：并发 `-race` 单测验证：① 多人并发 `AcquireLease` 仅一人成功，其余返回 `409 Conflict`；② 非持有者调用 `ReleaseLease(serial, wrongLeaseID)` 绝不释放锁；③ Agent 重连递增 `connGen`，旧连接滞后 `UnregisterAgent(agentID, oldGen)` 绝不误离线；④ 看门狗自动清理过期会话；⑤ `/api/v1/events` 订阅通道实时推送 `devices.snapshot` / `device.updated` / `device.offline`。
  - `Relay`：缓存最新 `SCREEN_META`、`VIDEO_CONFIG (SPS/PPS)` 与最近一个 `GOP`（关键帧起始至多 60 帧 / 2MB），新前端 Viewer 连入瞬间按序重放实现零黑屏秒开；慢客户端写队列满且遇到新关键帧时自动丢弃陈旧 P 帧防延迟堆积；实现进程内零拷贝 `LocalMemoryBridge` 对接内置 `agentcore`。
  - 运行 `go test -race -v ./apps/server/internal/...` 全部通过后提交 Commit。

---

### Task 4: 实现 Server HTTP/WS API、双模主入口并在本机 `Qin 2 Pro` 真机上完成端到端推流实测 (`apps/server`)

**Files:**
- Create: `apps/server/internal/config/config.go`
- Create: `apps/server/internal/httpapi/server.go`
- Create: `apps/server/internal/httpapi/e2e_test.go`
- Create: `apps/server/cmd/server/main.go`
- Modify: `Makefile`

- [ ] **Step 1: 实现 `httpapi` 全部 REST 与 WebSocket 端点及 `cmd/server/main.go`**
  - 实现规格说明书 §4.1 全部 14 个 HTTP REST 与 WebSocket 路由（所有 WS 内置 `20s` 协议层 Ping 保活；支持挂载静态前端 `fs.FS` 供 M1-C `go:embed` 单文件打包直接复用）。
  - 实现 `cmd/server/main.go`（默认 `--listen 127.0.0.1:8080 --mode=local --embed-agent=true`，当监听 `0.0.0.0` 时自动切换 `--mode=server`）。
  - 更新根 `Makefile` 使 `make test-go` 覆盖 `./packages/protocol/go/... ./apps/agent/... ./apps/server/...`。

- [ ] **Step 2: 编写自动化端到端集成测试并在本机 `Qin 2 Pro` 真机上实测 H.264 推流与按键控制**
  - 在 `e2e_test.go` 中编写：
    1. 通用 Mock 端到端闭环测试（无真机 CI 也可 100% 运行通过）；
    2. 本机真机实测校验：启动真实 `aerotest-server --embed-agent=true`，验证自动发现 `Qin2Pro1911000823`（`576×1440`，`SDK 28`），调用 `POST /api/v1/sessions` 获取租约，连接 `/api/v1/sessions/{id}/stream` WebSocket，验证在 `< 2s` 内真实收到 `0x04 SCREEN_META (576x1440)`、`0x01 VIDEO_CONFIG (SPS/PPS)` 与 `0x02 VIDEO_KEYFRAME (H.264 IDR)` 视频帧，发送 `0x16 PING` 收到 `0x06 PONG`（RTT < 20ms）及 `0x12 KEY_EVENT (WAKEUP/HOME)` 成功写入 Scrcpy Control Socket，关闭会话后验证租约回置 `IDLE` 且手机端 `adb -s Qin2Pro1911000823 shell ps` 无残留 `scrcpy` 进程！
  - 运行 `make test` 全绿后提交 Commit。
