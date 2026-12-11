# AeroTest · 单文件零依赖三端真机云测、原生 AI MCP 运行时与企业级自动化平台

[![CI](https://github.com/EricChan-dev/aerotest/actions/workflows/ci.yml/badge.svg)](https://github.com/EricChan-dev/aerotest/actions/workflows/ci.yml)
[![Docs](https://img.shields.io/badge/Docs-Official%20Site%20(ZH%2FEN)-10b981.svg)](https://ericchan-dev.github.io/aerotest/)
[![Release](https://img.shields.io/github/v/release/EricChan-dev/aerotest?color=2563eb&label=Release)](https://github.com/EricChan-dev/aerotest/releases)
[![GHCR](https://img.shields.io/badge/GHCR-ghcr.io%2Fericchan--dev%2Faerotest-0ea5e9.svg)](https://github.com/EricChan-dev/aerotest/pkgs/container/aerotest)
[![License: Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](./LICENSE)
[![Go 1.24+](https://img.shields.io/badge/Go-1.24%2B%20Zero--CGO-00ADD8.svg)](./go.work)
[![MCP Ready](https://img.shields.io/badge/MCP-Stdio%20%26%20Streamable%20HTTP-8b5cf6.svg)](https://ericchan-dev.github.io/aerotest/guide/mcp-server)

> **官方双语文档站 (简体中文 & English)**：**[https://ericchan-dev.github.io/aerotest/](https://ericchan-dev.github.io/aerotest/)** · **[English Documentation](https://ericchan-dev.github.io/aerotest/en/)**
>
> **核心专题精读**：[为什么选择 AeroTest？（对比 OpenSTF / Sonic / Appium 底层架构代差）](https://ericchan-dev.github.io/aerotest/guide/why-aerotest) · [原生 MCP Server 接入指南（Claude Code / Cursor / Trae / Antigravity）](https://ericchan-dev.github.io/aerotest/guide/mcp-server) · [千元级企业真机实验室硬件 BOM 与防鼓包指南](https://ericchan-dev.github.io/aerotest/guide/hardware-lab-bom) · [金融与高安全 App 测试最佳实践（`FLAG_SECURE` 盲水印替代与内网合规）](https://ericchan-dev.github.io/aerotest/guide/financial-security)

**AeroTest**（Open-Core 架构，核心 100% Apache-2.0 许可）是一套兼具**「单文件零依赖 1 秒启动」**与**「金融级私有化安全高可用扩展」**的物理真机基础设施：

- **OpenSTF / Sonic 的单文件零依赖现代替代品**：`~17–28 MB` 纯 Go 静态二进制（`CGO_ENABLED=0`，独立采集节点 `aerotest-agent` 仅 `~7.5 MB`），**无需安装 Java、Node.js、MySQL、RethinkDB 或 `libimobiledevice`**，1 秒开启 **Android + iOS + HarmonyOS NEXT (`hdc`)** 局域网真机共享与 60fps 音画同传远控调试；
- **AI Coding Agents 的物理真机运行时（Native MCP Server）**：单二进制原生内置 `aerotest-server mcp`（`stdio`）与 `/api/v1/mcp`（Streamable HTTP）共 15 个标准工具，让 **Claude Code、Cursor、Trae、Antigravity** 直接观测并操控物理三端手机，支持 **60fps Human-in-the-Loop 浏览器实时观摩与一键人工热接管**，并将 AI 跑通的探索轨迹一键固化为零 Token CI 回归用例；
- **企业级私有化真机矩阵与安全合规门禁**：支持一行参数无缝升级 **纯 Go PostgreSQL + Redis 多副本无状态高可用集群**，内置动态防泄密屏幕盲水印、`FLAG_SECURE` 自动嗅探合规引导、电池高温（`>= 42°C`）与 72h 满电防鼓包看门狗、保密样机借用审批流、5 级 RBAC 与不可篡改安全审计日志。

---

## 一、核心架构与产物指标 (Architecture & Key Metrics)

| 核心交付产物 | 体积 / 形态 | 关键技术特性 |
| :--- | :--- | :--- |
| **`bin/aerotest-server`** | **~17–28 MB** 单文件静态二进制 | `CGO_ENABLED=0` 纯 Go 编译（`-ldflags="-s -w"`）；`go:embed` 内嵌 React 19 前端、纯 Go SQLite / `pgx/v5` PostgreSQL 双引擎、内存 / `go-redis/v9` 分布式租约协调器、**原生 MCP Server** 与同进程 `agentcore` 零拷贝内存桥 |
| **`bin/aerotest-agent`** | **~7.5 MB** 独立采集节点 | 支持多宿主机（每台迷你主机挂 12~15 台手机规避 xHCI 端点上限）与跨国异地办公室横向扩展；通过反向二进制复用 WebSocket 隧道主动注册至中心 Server（天然穿透企业 NAT） |
| **原生桌面客户端** | **macOS / Windows / Linux** | Electron 跨平台宿主（`.dmg` / NSIS `.exe` / `.AppImage` / `.deb`）；内置 `adb`/`hdc` 自动寻址、高 DPI 自适应、企业代理环回绕过及「本地自用 / 局域网共享 / 汇入集群」三角色热切换 |
| **Docker / HA / Helm** | **单容器 · Compose HA · K8s** | 提供 `ghcr.io/ericchan-dev/aerotest` 多架构镜像、双副本 `docker-compose.ha.yml` 以及官方 Kubernetes Helm Chart (`deploy/helm/aerotest`) |

```text
+---------------------------------------------------------------------------------------------------+
|      React 19 Web Studio / Desktop Client          |     AI Coding Agents (Claude/Cursor/Trae)    |
|  WebCodecs GPU / MSE / WebRTC P2P + 48kHz Audio    |  Native MCP Server (stdio & /api/v1/mcp)     |
|  60fps Human-in-the-Loop Hot Takeover & Previews   |  15 Tools + Zero-Token TestCase Export       |
+-------------------------------------------------+--+----------------------------------------------+
                                                  | HTTP REST + JSON-RPC 2.0 + 12-Byte WS / RTP
+-------------------------------------------------v-------------------------------------------------+
|                      aerotest-server (~17-28MB, 100% Zero-CGO, Stateless-Ready)                   |
|  Auth (Loopback/JWT/OIDC/LDAP) | Multi-Tenant 5-Tier RBAC & Approvals | 3-Tier AI Healing Engine  |
|  Storage: SQLite / PostgreSQL  | Lease Hub: Memory / Redis Lua Locks  | Battery Thermal Watchdog  |
+----------------------+-----------------------------------------------------+----------------------+
                       | In-Process Zero-Copy Bridge                         | Reverse WS Mux Tunnel
            +----------v--------------+                           +----------v--------------+
            |   Embedded agentcore    |                           |     aerotest-agent      |
            |     (Default Local)     |                           |   (~7.5MB Distributed)  |
            +--+---------+---------+--+                           +--+---------+---------+--+
               |         |         |                                 |         |         |
          Android ADB   iOS    HarmonyOS                        Android ADB   iOS    HarmonyOS
          Scrcpy 2.7  usbmuxd  NEXT hdc                         Scrcpy 2.7  usbmuxd  NEXT hdc
          + 4-Lvl FB   + WDA   + uitest                         + 4-Lvl FB   + WDA   + uitest
```

---

## 二、v0.2.0 核心能力亮点 (What's New in v0.2.0)

1. **原生 `AeroTest MCP Server` 与 60fps 人机热接管闭环**：
   - 零外部依赖内置 `aerotest-server mcp`（`stdio`）与 `POST /api/v1/mcp`（Streamable HTTP），完整提供 `list_devices`、`acquire_device_lease`、`capture_screenshot`、`dump_ui_hierarchy`（LLM Token 剪枝优化）、`read_device_logs`、`install_app`、`tap`（支持语义定位器与坐标）、`request_human_takeover` 与 `export_session_to_testcase` 等 **15 个标准 MCP 工具**；
   - 独创 **「AI 探索一次 -> `export_session_to_testcase` 沉淀标准脚本 -> CI 零 Token 确定性回归 -> UI 改版三级 AI 自愈」** 黄金闭环。
2. **Android · iOS · HarmonyOS NEXT 三端真机大一统与极速体验**：
   - 新增纯血鸿蒙 **HarmonyOS NEXT (`hdc`)** 原生驱动栈（`.hap` 安装、`uitest dumpLayout` 统一控件树、实时 **Hilog** 与 **HDC Shell**），并自动识别 **HarmonyOS 2.0–4.2** 双栈机型；
   - **iOS WDA 延迟直降 40%~50%**：自动注入 `waitForIdleTimeout: 0` 消除动态动画页面点击阻塞，并针对 Retina 高分屏优化实时流缩放比，帧率稳定跑满 30~40fps；
   - **工作台交互精雕**：设备大厅真机屏幕实时缩略预览视窗、远控右侧面板无级拖拽调宽、拟真手指触控光标与点击/滑动轨迹涟漪反馈、硬件按键坞 `<50ms` 零延迟毛玻璃悬浮提示气泡。
3. **金融安全合规嗅探、电池防鼓包看门狗与 4+1 级老设备自愈**：
   - **金融 `FLAG_SECURE` 自动嗅探**：实时检测焦点窗口防截屏标志并弹出内网盲水印替代合规引导横幅，彻底消除“误以为断流黑屏”困扰；
   - **电池高温（`>= 42°C`）与 72h 满电防鼓包健康看门狗**：实时采集 `batteryTempC` 并在卡片高亮预警，支持配置 `AEROTEST_THERMAL_WEBHOOK_URL` 联动智能 PDU 插座自动断电降温放电；
   - **4+1 级老安卓与国产 ROM 保底**：Android 4.4+ `screencap` JPEG 保底出画面；小米/vivo/OPPO `INJECT_EVENTS SecurityException` 毫秒级不断流热切换 `adb shell input`。
4. **企业级 Test Suite 套件、GitOps 与纯 Go PostgreSQL + Redis 高可用**：
   - 支持 `Setup -> Cases -> Teardown` 测试套件多机矩阵并发执行、`${var}` 与 `extractText` 正则提取、Popup Watcher 自动消弹窗、单文件 YAML 导入导出、CI Webhook 触发与离线独立 HTML 矩阵报告；
   - 纯 Go `pgx/v5` + `go-redis/v9` Lua 原子分布式租约锁，随附 `docker-compose.ha.yml` 与 `deploy/helm/aerotest` 标准 Helm Chart。

---

## 三、Open-Core 开源社区版与企业版功能矩阵

| 维度 | 开源社区版 (`Community` · Apache-2.0) | 企业商业版 / 私有化授权 (`Enterprise`) |
| :--- | :--- | :--- |
| **核心定位** | **零门槛传播、一线工程师桌面与小团队真机联调及 AI Agent 探索** | **金融/政企安全内审合规、大规模异构真机集群纳管与自动化门禁** |
| **部署与存储** | 单文件 `aerotest-server` + 内嵌纯 Go SQLite + 桌面端 `local` / `lan_share` | **PostgreSQL + Redis 多副本高可用集群**、Docker Compose HA、Kubernetes Helm |
| **设备规模与护机** | Android + iOS + HarmonyOS (`hdc`) 三端全功能远控、音频同传、全套调试坞 | 无限跨机房 `7.5MB` `aerotest-agent` 横向扩展、**1 控 N 跨分辨率语义群控**、**电池防鼓包健康看门狗与智能断电 Webhook** |
| **AI MCP 与自动化** | **原生 `MCP Server` 接入**、12px 语义录制、标准自动化回放、BYOK AI 助手 | 多机矩阵大规模 `TestSuite` 并发回归、CI/CD Webhook 门禁、**企业内网私有大模型 (`vLLM` / `Ollama`) 集中自愈网关** |
| **安全合规与组织** | 本机环回免密直连、局域网基础管理员密码保护 | **动态防泄密屏幕盲水印**、**不可篡改安全操作审计日志**、**设备借用审批流**、企业 SSO (`OIDC` / `LDAP`)、多租户工作区隔离与 5 级细粒度 RBAC |

---

## 四、30 秒快速启动与 MCP 配置指南 (Quick Start)

### 1. 本机单文件一键启动（免登录零配置）

```bash
./bin/aerotest-server
```

默认监听 `127.0.0.1:8080` 并启用同进程零拷贝采集节点与环回免密直连，浏览器打开 `http://127.0.0.1:8080` 即可秒级操控 Android / iOS / HarmonyOS 真机。

### 2. 接入 Claude Code / Cursor / Trae / Antigravity (`mcpServers`)

```json
{
  "mcpServers": {
    "aerotest": {
      "command": "/path/to/aerotest-server",
      "args": ["mcp", "--server", "http://127.0.0.1:8080", "--workspace", "default"]
    }
  }
}
```
*(亦支持直接配置 Streamable HTTP 端点：`http://127.0.0.1:8080/api/v1/mcp`，详见 [原生 MCP Server 接入指南](https://ericchan-dev.github.io/aerotest/guide/mcp-server)。)*

### 3. 分布式多节点集群与 PostgreSQL + Redis 高可用部署

```bash
# 分布式采集机汇入中心 Server（每台迷你主机推荐挂载 12~15 台真机 + 12V 工业供电 USB Hub）：
./bin/aerotest-agent --server http://<server-ip>:8080 --token <your-agent-token> --name "QA-Lab-Node-01"

# 企业级 PostgreSQL 16 + Redis 7 + 双 Server 副本 + Nginx 负载均衡高可用集群：
docker compose -f docker-compose.ha.yml up -d

# Kubernetes Helm Chart 生产集群部署：
helm upgrade --install aerotest ./deploy/helm/aerotest --namespace aerotest --create-namespace
```

---

## 五、源码构建与质量验证 (Build & Test)

环境要求：**Go 1.24+**、**Node.js 20+**、**pnpm 9+**。

```bash
# 1. 运行全栈测试套件（Go -race 并发竞态测试 + Vitest 前端/桌面端测试 + TypeScript 严格类型检查）
make test

# 2. 编译前后端及零 CGO 单文件二进制产物（输出至 bin/aerotest-server 与 bin/aerotest-agent）
make build

# 3. 打包原生桌面客户端
make pack-desktop

# 4. 构建独立双语官网文档站（与主工程 workspace 完全物理隔离）
COREPACK_ENABLE_DOWNLOAD_PROMPT=0 pnpm --dir docs-site --ignore-workspace run build
```

---

## 六、开源许可 (License)

本项目基于 [Apache License 2.0](./LICENSE) 开源许可发布；第三方依赖许可证详见 [THIRD_PARTY_LICENSES.md](./THIRD_PARTY_LICENSES.md)。
