# AeroTest · 下一代零依赖三端真机云测与 AI 自动化工作台

[![CI](https://github.com/EricChan-dev/aerotest/actions/workflows/ci.yml/badge.svg)](https://github.com/EricChan-dev/aerotest/actions/workflows/ci.yml)
[![Docs](https://img.shields.io/badge/Docs-Official%20Site%20(ZH%2FEN)-10b981.svg)](https://ericchan-dev.github.io/aerotest/)
[![Release](https://img.shields.io/github/v/release/EricChan-dev/aerotest?color=2563eb&label=Release)](https://github.com/EricChan-dev/aerotest/releases)
[![GHCR](https://img.shields.io/badge/GHCR-ghcr.io%2Fericchan--dev%2Faerotest-0ea5e9.svg)](https://github.com/EricChan-dev/aerotest/pkgs/container/aerotest)
[![License: Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](./LICENSE)
[![Go 1.24+](https://img.shields.io/badge/Go-1.24%2B%20Zero--CGO-00ADD8.svg)](./go.work)
[![React 19](https://img.shields.io/badge/Web-React%2019%20%2B%20TypeScript-61DAFB.svg)](./apps/web)

> **官方文档站 (简体中文 & English)**：**[https://ericchan-dev.github.io/aerotest/](https://ericchan-dev.github.io/aerotest/)** · **[English Documentation](https://ericchan-dev.github.io/aerotest/en/)**

**AeroTest**（Open Core 架构，100% Apache-2.0 许可）是一套面向个人开发者、移动 QA 团队与大型政企/金融机构打造的**单文件零依赖三端真机远控、跨平台语义群控、测试套件编排与 AI 智能自愈云测平台**。默认无需安装 Java、Node.js、MySQL、Redis 或 RethinkDB，单个 `CGO_ENABLED=0` 静态二进制即可同时承载控制平面、内嵌 React 19 Web 工作台、纯 Go SQLite 存储与 **Android · iOS · HarmonyOS NEXT (`hdc`)** 三端物理真机采集节点；面对企业大规模并发需求时，更可通过一行参数无缝升级为 **纯 Go PostgreSQL + Redis 多副本高可用集群**。

---

## 一、核心架构与产物指标 (Architecture & Key Metrics)

| 核心交付产物 | 体积 / 形态 | 关键技术特性 |
| :--- | :--- | :--- |
| **`bin/aerotest-server`** | **~17 MB** 单文件静态二进制 | `CGO_ENABLED=0` 纯 Go 编译；`go:embed` 内嵌 React 19 前端、纯 Go SQLite / `pgx/v5` PostgreSQL 双引擎、内存 / `go-redis/v9` 分布式租约协调器与同进程 `agentcore` 零拷贝内存桥 |
| **`bin/aerotest-agent`** | **~7.3 MB** 独立采集节点 | 支持多机房 / 多宿主机分布式横向扩展；通过反向二进制复用 WebSocket 隧道主动注册至中心 Server（天然穿透企业 NAT） |
| **原生桌面客户端** | **macOS / Windows / Linux** | Electron 跨平台宿主（`.dmg` / NSIS `.exe` / `.AppImage` / `.deb`）；内置 `adb`/`hdc` 自动寻址、高 DPI 自适应、内网代理绕过及「本地自用 / 局域网共享 / 汇入集群」三角色热切换 |
| **Docker / HA / Helm** | **单容器 · Compose HA · K8s** | 提供 `ghcr.io/ericchan-dev/aerotest` 多架构镜像、双副本 `docker-compose.ha.yml` 以及官方 Kubernetes Helm Chart (`deploy/helm/aerotest`) |

```text
+---------------------------------------------------------------------------------------------------+
|                       React 19 Web Studio / Native Desktop Client (mac/win/linux)                 |
|  WebCodecs GPU / JMuxer MSE / WebRTC P2P + WebAudio  |  Inspector & CDP  |  Suites, AI & EE Admin |
+-------------------------------------------------+-------------------------------------------------+
                                                  | HTTP REST + 12-Byte Binary WS (0x01..0x17) / RTP
+-------------------------------------------------v-------------------------------------------------+
|                         aerotest-server (~17MB, 100% Zero-CGO, Stateless-Ready)                   |
|  Auth (Loopback/JWT/OIDC/LDAP) | Multi-Tenant 5-Tier RBAC & Approvals | 3-Tier AI Healing Engine  |
|  Storage: SQLite / PostgreSQL  | Lease Hub: Memory / Redis Lua Locks  | Suite & Webhook Runner    |
+----------------------+-----------------------------------------------------+----------------------+
                       | In-Process Zero-Copy Bridge                         | Reverse WS Mux Tunnel
            +----------v--------------+                           +----------v--------------+
            |   Embedded agentcore    |                           |     aerotest-agent      |
            |     (Default Local)     |                           |   (~7.3MB Distributed)  |
            +--+---------+---------+--+                           +--+---------+---------+--+
               |         |         |                                 |         |         |
          Android ADB   iOS    HarmonyOS                        Android ADB   iOS    HarmonyOS
          Scrcpy 2.7  usbmuxd  NEXT hdc                         Scrcpy 2.7  usbmuxd  NEXT hdc
          + Audio/FB   + WDA   + uitest                         + Audio/FB   + WDA   + uitest
```

---

## 二、v0.2.0 核心升级亮点 (What's New in v0.2.0)

1. **Android · iOS · HarmonyOS NEXT 三端真机大一统**：
   - 新增纯血鸿蒙 **HarmonyOS NEXT (`hdc`)** 原生驱动栈：自动寻址 DevEco Studio `hdc` 工具链，支持流式远控、`uitest uiInput` 触控按键注入、`.hap` 上传安装与启停、`uitest dumpLayout` 统一 `UINode` 控件树抓取、实时 **Hilog** 日志流与交互式 **HDC Shell**；
   - 智能识别 **HarmonyOS 2.0 – 4.2** 双框架机型系统指纹，点亮鸿蒙专属徽标的同时完整保留 60fps Scrcpy 硬解与音频同传能力。
2. **全栈兼容性终极加固（老旧设备 + 国产 ROM + 桌面/内网环境）**：
   - **4+1 级老安卓保底投屏**：当 `SDKInt < 21`（Android 4.4）或车机/机顶盒无硬件 H.264 编码器时，自动降级至 **Level 4 `screencap` JPEG 流兜底**，100% 保底出画面；
   - **国产 ROM 触控 `SecurityException` 秒级自愈**：实时检测小米 MIUI/HyperOS、vivo、OPPO 未开「安全设置」导致的 `INJECT_EVENTS` 拒绝异常，毫秒级自动无感切换至异步 `adb shell input` 触控通道；老款 iOS WDA MJPEG 断流自动回退自适应截图轮询；
   - **桌面与内网细节加固**：Windows 1080p@150% 高 DPI 窗口防截断、企业代理环回自动绕过、非 HTTPS 内网 IP 剪贴板回退、Firefox/Safari 滚轮手势归一化及 Wi-Fi 闪断 10 秒自动重连追帧。
3. **Scrcpy 2.7 实时音频同传与增强远控工作台**：
   - 扩展 12 字节二进制帧协议支持 `0x08 FrameAudioConfig` 与 `0x09 FrameAudioPacket`（Android 11+ 48kHz 双声道实时内录音频 WebAudio 播放，低版本或禁用内录机型无损静默回退纯视频）；
   - 支持 **最大 512 MiB 任意文件 / `.apk` / `.hap` 拖拽直传真机目录**，新增一键横竖屏旋转、音量加/减/静音控制（`0x17`）与高清截屏下载。
4. **企业级测试工程管理、Test Suite 套件与 CI/CD GitOps**：
   - **Test Suite 测试套件**：支持编排 `Setup（全局前置）-> Cases（有序业务用例集）-> Teardown（全局后置）` 并在多台 Android / iOS / 鸿蒙真机上并发矩阵执行；
   - **动态参数化与防脆弱机制**：支持项目环境变量 `${var}`、`extractText` 正则提取运行时变量、`includeCase` 公共子用例嵌套复用、`ifExistsTap` 可选点击与 **Popup Watcher 异常权限/广告弹窗自动消除**；
   - **YAML/JSON 工程导入导出 & CI Webhook & 独立 HTML 矩阵报告**：一键导出脱敏 `aerotest.project.v1` 单文件 YAML 纳入 Git 管理；提供免 JWT 的 `POST /api/v1/webhooks/suites/{id}/trigger` 供 CI 流水线一行 `curl` 触发，并直出零外部依赖的离线可视化 HTML 矩阵报告。
5. **纯 Go PostgreSQL + Redis 多副本高可用与 K8s Helm**：
   - 基于纯 Go `jackc/pgx/v5` 与 `redis/go-redis/v9` 实现无状态多副本横向扩展，通过 Redis Lua 脚本保证跨副本设备独占租约原子互斥与 `aerotest:events` 实时广播，随附 `docker-compose.ha.yml` 与 `deploy/helm/aerotest` 标准 Helm Chart。

---

## 三、快速启动指南 (Quick Start)

> **前置准备**：
> - **Android / 鸿蒙 2.0–4.2**：开启「开发者选项 -> USB 调试」，确保 `adb devices` 可识别设备。
> - **HarmonyOS NEXT (5.0+)**：开启「开发者选项 -> USB 调试」，安装 DevEco Studio 或 `hdc` 工具链，确保 `hdc list targets` 在线。
> - **iOS 真机**（macOS / Linux）：连接 USB 并信任电脑，确保系统 `usbmuxd` 运行且设备已启动 WebDriverAgent (`WDA`)。

### 1. 本机单文件一键体验（免登录零配置）

```bash
./bin/aerotest-server
```

默认监听 `127.0.0.1:8080` 并启用同进程零拷贝采集节点与环回免密直连，浏览器打开 `http://127.0.0.1:8080` 即可秒级操控真机。

### 2. 原生桌面客户端体验（三角色热切换）

从 [GitHub Releases](https://github.com/EricChan-dev/aerotest/releases) 下载对应平台安装包（macOS `AeroTest.app`、Windows `.exe`、Linux `.AppImage`/`.deb`），点击顶部状态栏 **「桌面引擎 · 已就绪」** 即可在 **本地极速自用 (`local`)**、**局域网密码共享 (`lan_share`)** 与 **接入企业集中 Server (`cluster_agent`)** 三种角色间一键热切换。

### 3. Docker 单机与企业级 PostgreSQL + Redis 高可用集群

```bash
# 单机极简容器部署（macOS/Windows 宿主机请先运行 `adb -a nodaemon server start`）：
docker compose up -d

# 企业级 PostgreSQL 16 + Redis 7 + 双 Server 副本 + Nginx WebSocket 负载均衡集群：
docker compose -f docker-compose.ha.yml up -d

# Kubernetes Helm Chart 生产集群部署：
helm upgrade --install aerotest ./deploy/helm/aerotest --namespace aerotest --create-namespace
```

### 4. 分布式多节点集群接入（中心 Server + 多机房异地 Agent）

```bash
# 1. 中心控制平面（非环回监听自动强制开启 JWT 鉴权与 AgentToken 校验）
./bin/aerotest-server --listen 0.0.0.0:8080 --mode=server --embed-agent=false --agent-token <your-agent-token>

# 2. 任意挂载了 Android / iOS / HarmonyOS 真机的 Mac / Linux / Windows 采集机汇入设备池
./bin/aerotest-agent --server http://<server-ip>:8080 --token <your-agent-token> --name "QA-Lab-Node-01"
```

---

## 四、全栈能力矩阵 (Feature Overview)

- **极速真机远控与研发调试基座**：12 字节二进制复用帧（`0x01..0x17`），`WebCodecs GPU 硬解 -> JMuxer MSE -> MJPEG Canvas` 自动适配 + 纯 Go `pion/webrtc` P2P 一键热切；内置 `.apk`/`.hap` 应用管理、任意文件拖拽直传、跨三端统一 UI 控件树检查器、WebView/WKWebView CDP 远程调试、实时彩色 Logcat/Hilog 与交互式 ADB/HDC Shell。
- **测试工程化、1 控 N 语义群控与三级 AI 自愈**：12px 极窄无遮挡动作优先录制；支持 Test Suite 前后置套件、`${var}` 与 `extractText` 正则提取、`includeCase` 子用例复用、Popup Watcher 自动消弹窗、YAML/JSON GitOps、CI Webhook 与离线单文件 HTML 报告；支持跨 Android/iOS/鸿蒙异构分辨率的 **控件语义级 1 控 N 群控**；支持 BYOK / 内网 **Ollama** / 离线启发式引擎驱动的自然语言生成用例、**`DOM 语义相似度 -> LLM 控件树推理 -> Vision 多模态视觉坐标` 三级回放自愈** 与失败日志 AI 根因诊断。
- **企业多租户安全合规与运维**：多工作区硬隔离与 5 级细粒度 RBAC（`super_admin` / `workspace_admin` / `qa_engineer` / `developer` / `viewer`）、`OIDC` / `LDAP` 企业单点登录、保密样机借用审批门禁、叠加真实源 IP 的动态防泄密屏幕盲水印、不可篡改安全审计日志、Cloud 并发/分钟数/AI Credits 计量看板、SHA-256 签名热更新与一键自动脱敏诊断包导出。

完整架构解析、竞品对比矩阵与字节级 API 手册请查阅 **[AeroTest 官方双语文档站](https://ericchan-dev.github.io/aerotest/)**。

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

# 4. 本地预览或构建独立双语官网文档站（与主工程 workspace 完全物理隔离）
pnpm --dir docs-site --ignore-workspace install
pnpm --dir docs-site --ignore-workspace run build
```

---

## 六、开源许可 (License)

本项目基于 [Apache License 2.0](./LICENSE) 开源许可发布；第三方依赖许可证详见 [THIRD_PARTY_LICENSES.md](./THIRD_PARTY_LICENSES.md)。
