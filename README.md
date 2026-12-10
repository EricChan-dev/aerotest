# AeroTest · 下一代极轻量跨平台真机云测与 AI 自动化工作台

[![CI](https://github.com/EricChan-dev/aerotest/actions/workflows/ci.yml/badge.svg)](https://github.com/EricChan-dev/aerotest/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/EricChan-dev/aerotest?color=2563eb&label=Release)](https://github.com/EricChan-dev/aerotest/releases)
[![GHCR](https://img.shields.io/badge/GHCR-ghcr.io%2Fericchan--dev%2Faerotest-0ea5e9.svg)](https://github.com/EricChan-dev/aerotest/pkgs/container/aerotest)
[![License: Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](./LICENSE)
[![Go 1.24+](https://img.shields.io/badge/Go-1.24%2B%20Zero--CGO-00ADD8.svg)](./go.work)
[![React 19](https://img.shields.io/badge/Web-React%2019%20%2B%20TypeScript-61DAFB.svg)](./apps/web)

**AeroTest**（Open Core 架构，Apache-2.0 许可）是一套面向个人开发者、移动 QA 团队与大型金融机构打造的**单文件零依赖真机远控、跨平台 UI 自动化与 AI 智能自愈云测平台**。无需安装 Java、Node.js、MySQL、Redis 或 RethinkDB，单个二进制即可同时承载控制平面、内嵌 React 19 Web 工作台、SQLite 持久化存储以及本地 Android / iOS 设备采集节点。

---

## 一、核心架构与产物指标 (Architecture & Key Metrics)

| 核心交付产物 | 体积 / 形态 | 关键技术特性 |
| :--- | :--- | :--- |
| **`bin/aerotest-server`** | **~17 MB** 单文件可执行程序 | `CGO_ENABLED=0` 纯 Go 静态编译；`go:embed` 内嵌完整 Web 前端、纯 Go SQLite 引擎与可选同进程 `agentcore` 零拷贝内存桥 |
| **`bin/aerotest-agent`** | **~7.3 MB** 独立采集节点 | 支持多机房 / 多宿主机分布式横向扩展；通过反向二进制复用 WebSocket 隧道主动注册至中心 Server |
| **`AeroTest.app`** | **macOS 原生桌面应用** (`arm64`) | Electron 33 双角色桌面宿主；支持「本地极速自用」「局域网密码共享」「接入企业集中 Server」三种运行模式一键热切换 |
| **Docker / Compose** | **一键容器化部署** | 多阶段极简镜像，支持宿主机 ADB 桥接、Linux USB 直通与纯控制平面集群模式 |

```text
+-----------------------------------------------------------------------------------+
|                        React 19 Web Studio / AeroTest.app                         |
|  WebCodecs GPU / JMuxer MSE / WebRTC P2P  |  Inspector & CDP  |  AI & EE Console  |
+-------------------------------------+---------------------------------------------+
                                      | HTTP REST + 12-Byte Binary WS / WebRTC RTP
+-------------------------------------v---------------------------------------------+
|                         aerotest-server (17MB, Zero-CGO)                          |
|  Auth (Loopback/JWT/SSO) | Multi-Tenant RBAC & Approvals | AI Engine | SQLite DB  |
|  Session Lease Hub       | Pion WebRTC H.264 SFU/Relay   | Concurrent Test Runner |
+------------------+---------------------------------------------+------------------+
                   | In-Process Zero-Copy Bridge                 | Reverse WS Tunnel
        +----------v----------+                       +----------v----------+
        | Embedded agentcore  |                       |   aerotest-agent    |
        |  (Default Local)    |                       |  (7.3MB Distributed)|
        +----+-----------+----+                       +----+-----------+----+
             |           |                                 |           |
      Android ADB    iOS usbmuxd                    Android ADB    iOS usbmuxd
      + Scrcpy H264  + WDA/XCUITest                 + Scrcpy H264  + WDA/XCUITest
```

---

## 二、4 种运行模式快速启动 (Quick Start)

> **前置准备**：
> - **Android 真机**：开启「开发者选项 -> USB 调试」，确保宿主机 `adb devices` 可识别设备。
> - **iOS 真机**（macOS / Linux）：连接 USB 并信任电脑，确保系统 `usbmuxd` 运行且设备已安装/启动 WebDriverAgent (`WDA`)。

### 1. 本机单文件一键体验（免登录零配置）

默认监听 `127.0.0.1:8080` 并自动启用同进程采集节点与环回免密直连模式：

```bash
./bin/aerotest-server
```

浏览器直接打开：**http://127.0.0.1:8080** 即可秒级看到已挂载的 USB 真机并进入低延迟投屏远控。

### 2. macOS 桌面客户端体验（三态双角色热切换）

直接启动打包完成的 macOS 原生桌面客户端：

```bash
open apps/desktop/release/mac-arm64/AeroTest.app
```

点击顶部状态栏 **「桌面引擎 · 已就绪」** 胶囊按钮，可在以下三种角色间热切换并实时查看 Sidecar 运行日志（内置一键 AI 智能排障）：
- **本地极速自用 (`local`)**：监听 `127.0.0.1` 免密直连，零配置托管本机 USB 真机。
- **局域网共享 (`lan_share`)**：监听 `0.0.0.0`，自动启用管理员密码鉴权并生成同网段同事可访问的局域网 URL。
- **接入企业集中 Server (`cluster_agent`)**：以 `aerotest-agent` 节点角色将本机真机贡献至团队统一控制平面。

### 3. Docker / Compose 一键部署

```bash
# 若在 macOS / Windows 宿主机运行，先在宿主机开启 ADB TCP 监听供容器桥接：
# adb -a nodaemon server start

docker compose up -d
```

启动后访问 **http://127.0.0.1:8080**，首次进入非环回 Server 模式时将引导初始化管理员账号与密码（数据持久化于 `aerotest_data` 卷的 `/data/aerotest.db`）。

### 4. 分布式多节点集群接入（Server + 多台异地 Agent）

在中心服务器启动控制平面（非环回监听将自动强制开启 JWT 密码鉴权与 `AgentToken` 校验）：

```bash
# 中心控制平面（可通过 --agent-token 指定共享密钥，未指定时启动日志会自动生成并打印 agentToken）
./bin/aerotest-server --listen 0.0.0.0:8080 --mode=server --agent-token <your-agent-token>
```

在任意挂载了 Android / iOS 真机的 Mac / Linux / Windows 节点机上启动 `aerotest-agent` 汇入设备池：

```bash
./bin/aerotest-agent --server http://<server-ip>:8080 --token <your-agent-token> --name "QA-Lab-Node-01"
```

---

## 三、全阶段功能指南 (Feature Guide)

### Phase 1 · 极速真机远控与研发调试基座
- **双引擎低延迟 H.264 投屏**：基于统一 12 字节二进制复用帧协议（`0x01 VideoConfig` / `0x02 VideoKeyframe` / `0x03 VideoPFrame`），优先调用浏览器 **WebCodecs GPU 硬解**，受限环境自动无缝降级 **JMuxer MSE**，内置后台切页追帧（误差 `<50ms`）与高 DPI 精准多点触控映射。
- **单人独占租约与安全接管**：支持设备卡片实时状态广播、空闲自动释放看门狗、冲突占用提示及管理员强制接管（Takeover）。
- **一站式真机调试套件**：
  - **应用管理**：支持拖拽 `.apk` 带进度上传安装、一键启动、强行停止、卸载与包名检索。
  - **UI 控件树检查器 (UI Hierarchy Inspector)**：实时抓取 Android Accessibility XML / iOS WDA 控件树，支持屏幕框选高亮、属性面板检索及一键复制 `Resource-ID` / `XPath` / `AccessibilityId`。
  - **底部调试坞 (Bottom Debug Dock)**：按需懒加载 **实时彩色分级 Logcat**（支持关键字过滤、暂停滚动、清空手机缓存、导出 `.log`）与 **交互式 ADB Shell 终端**（内置常用快捷指令芯片与命令历史）。

### Phase 2 · iOS 跨平台支持、无阻塞语义自动化与企业级运维
- **纯 Go iOS 真机协议栈 (`usbmuxd` + `WDA`)**：不依赖 `libimobiledevice` CGO 动态库，直接通过 Unix Socket 对接 `usbmuxd` 完成 iOS 真机热插拔发现、端口转发、WDA MJPEG 投屏、XCUITest 触控注入及带 SHA-256 校验的 Developer Disk Image (`DDI`) 状态管理。
- **WebView / H5 混合应用调试**：自动探测 Android `/proc/net/unix` DevTools 套接字与 iOS WebKit Inspector 靶点，支持远程 JavaScript 表达式求值与标准 Chrome DevTools Protocol (`CDP`) WebSocket 隧道直连。
- **12px 极窄无阻塞「动作优先」语义录制与并发回放**：
  - 录制悬浮胶囊仅占顶部 12px 极简空间，**零遮挡直接操作真机画面**，后台异步匹配控件语义（`id` -> `accessibilityId` -> `text` -> `xpath` -> 归一化坐标兜底）合成高可读性测试步骤。
  - **可视化编排与多机矩阵并发 Runner**：支持项目与元素库管理、多设备并发执行、逐步骤耗时统计及失败/自愈高清现场截图留存。
- **基于控件语义的「一控多」真机群控 (1-to-N Semantic Sync)**：主机点击控件后，从机优先按控件语义定位同一业务按钮（跨分辨率/跨品牌异构屏幕精准对齐），找不到时可选降级归一化坐标点击。
- **SHA-256 签名热更新与一键脱敏诊断包**：内置组件在线热更新校验（强制 HTTPS / 受信源与 SHA-256 摘要比对），一键导出自动抹除 Token / Cookie / 密码 / API Key 的 `.zip` 诊断包。

### Phase 3 · AI 智能测试套件、WebRTC P2P 与企业多租户云架构
- **AI 智能测试套件（BYOK / 私有化大模型网关 + 离线启发式双擎兜底）**：
  - 支持配置 OpenAI 兼容网关、企业内网 **Ollama / vLLM** 私有模型或零密钥离线启发式专家引擎（API Key 全程掩码存储，支持一键清除）。
  - **自然语言生成自动化用例**：输入测试意图（如「在账号框输入测试邮箱并点击登录」），自动结合当前在线真机实时 UI 控件树生成可直接回放的测试步骤。
  - **三级回放定位自愈 (3-Tier Locator Self-Healing)**：当 App 改版导致原选择器失效时，自动按 `DOM 多维语义相似度 -> LLM 控件树推理 -> Vision 多模态截图视觉定位` 尝试自愈并在测试报告中高亮标记 `HEALED` 置信度与原因。
  - **测试报告 AI 根因剖析 & 实时日志 AI 排障**：针对失败/自愈报告与实时 Logcat / Sidecar 异常堆栈一键输出严重级别（`CRITICAL` / `WARNING` / `INFO`）、根因定位与分步修复建议。
- **WebRTC P2P 极低延迟传输通道**：内置纯 Go `pion/webrtc` H.264 Annex-B RTP 媒体轨与 `RTCDataChannel` 控制通道，远控工作台支持 `Binary WS <-> WebRTC P2P` 一键热切换；断网或对端关闭时自动平滑回退至 Binary WS，并保持后台 `SPS/PPS` 实时同步与关键帧门禁防花屏保护。
- **企业多租户安全与 Cloud 计费体系**：
  - **多租户工作区隔离与 5 级细粒度 RBAC**：`super_admin`、`workspace_admin`、`qa_engineer`、`developer`、`viewer` 严格隔离设备、项目、用例与报告数据。
  - **企业 SSO 单点登录 (`OIDC` / `LDAP`)**：支持邮箱域名白名单与首次登录默认角色自动授权。
  - **设备借用审批门禁 (Borrowing Approvals)**：开启强制审批后，成员远控真机前自动弹出借用申请单，管理员批准后在有效期内放行并自动校验租约到期时间。
  - **动态防泄密屏幕盲水印 & 不可篡改安全审计日志**：远控画面叠加含「用户名 + 客户端真实 IP + 时间戳 + 保密文案」的斜向网格水印，全量敏感操作写入可检索安全审计表。
  - **Cloud 套餐与 AI 额度计费**：内置 `Community` / `Cloud Pro` / `Enterprise` 套餐并发路数门禁、真机设备分钟数统计与月度 AI Credits 扣减进度看板。

---

## 四、源码构建与质量验证 (Build & Test)

环境要求：**Go 1.24+**、**Node.js 20+**、**pnpm 9+**。

```bash
# 1. 运行全栈测试套件（Go -race 并发竞态测试 + Vitest 前端测试 + TypeScript 严格类型检查）
make test

# 2. 编译前后端及单文件二进制产物（输出至 bin/aerotest-server 与 bin/aerotest-agent）
make build

# 3. 打包 macOS 原生桌面客户端（输出至 apps/desktop/release/mac-arm64/AeroTest.app）
make pack-desktop
```

---

## 五、开源许可 (License)

本项目基于 [Apache License 2.0](./LICENSE) 开源许可发布；第三方依赖许可证详见 [THIRD_PARTY_LICENSES.md](./THIRD_PARTY_LICENSES.md)。
