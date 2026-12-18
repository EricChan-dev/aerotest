<div align="center">

<img src="./docs-site/public/logo.svg" width="56" height="56" alt="AeroTest Logo" />

# AeroTest

**AI 时代的移动真机测试与验证基础设施**

*AI 时代极大加速了编码，但移动端的测试与验证仍需大量人工参与。AeroTest 用一个零依赖单文件二进制覆盖 **Android、iOS 与 HarmonyOS NEXT**，帮助你完善面向真实设备的自动化验证机制。*

[![Release](https://img.shields.io/github/v/release/yingshuaichen/aerotest?color=18181b&label=Release)](https://github.com/yingshuaichen/aerotest/releases/latest)
[![Docs](https://img.shields.io/badge/Docs-%E5%AE%98%E6%96%B9%E6%96%87%E6%A1%A3-2563eb.svg)](https://yingshuaichen.github.io/aerotest/zh/)
[![Platforms](https://img.shields.io/badge/Platforms-Android%20%7C%20iOS%20%7C%20HarmonyOS-0ea5e9.svg)](#aerotest-是什么与核心设计哲学)
[![MCP & CLI](https://img.shields.io/badge/AI-Native%20MCP%20%26%20CLI-16a34a.svg)](#60-秒给-ai-编程助手接上真机mobile-mcp)
[![Offline & Zero Telemetry](https://img.shields.io/badge/100%25%20Offline-Zero%20Telemetry-0f172a.svg)](#隐私与安全承诺100-纯离线零遥测可抓包自证)
[![License](https://img.shields.io/badge/Ecosystem-MIT%20Open-6366f1.svg)](./LICENSE)

[**`English`**](./README.md) | **`简体中文`**

[**官方文档**](https://yingshuaichen.github.io/aerotest/zh/) · [**60 秒接入 MCP**](#60-秒给-ai-编程助手接上真机mobile-mcp) · [**纯离线安全承诺**](#隐私与安全承诺100-纯离线零遥测可抓包自证) · [**产品预览**](#产品预览) · [**30 秒快速开始**](#30-秒快速开始) · [**版本与下载**](#版本与下载) · [**开放生态**](#开放生态共建)

</div>

---

## AeroTest 是什么与核心设计哲学

**AeroTest** 是为 AI 时代重新设计的单文件零依赖移动真机测试与诊断基础设施，建立在四项核心工程判断之上：

- **瓶颈在真机执行层，而非脚本生成** —— 大模型几秒就能写完移动端代码，真正的缺口是让 AI 与工程师安全、稳定、可审计地操控 Android、iOS 与 HarmonyOS NEXT 真实手机，并在验证码/登录断点间通过 4 态互斥锁完成 60fps 人工接管。
- **真实控件树优先，拒绝盲目截图烧 Token** —— **自动为屏幕上的每个按钮编上极简数字编号（如 `#E1`、`#E2`）**，AI 只需报编号就能精准点击，无需反复上传高清截图烧 Token；操作前自动核对画面是否发生变化，弹窗突然跳出时立刻拦截误点；密码与支付黑屏保护页自动生成 1:1 可交互模拟盖板，实现密码页安全模拟点击。
- **一次探索，沉淀为确定性工程资产** —— AI 自由探索跑通后一键固化为声明式 YAML 用例与多机套件，纳入四阶测试工程中心与严格三态门禁（`通过 / 失败 / 未测`）。
- **极致轻量单二进制 × 生态开放共建** —— 零外部运行环境与数据库依赖，单文件 30 秒即起；核心引擎稳定演进，外围 TypeScript 插件 SDK 与双栖 `SKILL.md` 全面 MIT 开源。

> 深入阅读完整架构思考：[《什么是 AeroTest》](https://yingshuaichen.github.io/aerotest/zh/guide/why-aerotest)。

---

## 60 秒给 AI 编程助手接上真机（Mobile MCP）

无需切换工具，让 **Cursor、Claude Code、Antigravity、Trae** 等 AI 编程助手直接操控插在你电脑上的 Android、iOS 与 HarmonyOS NEXT 真机。保持 `aerotest up` 运行，任选以下一种方式接入：

### 方式 A：一行命令自动写入配置（推荐）

```bash
# 自动定位配置文件、安全备份并写入 AeroTest MCP（支持 cursor / claude-code / antigravity / trae）
aerotest mcp install --client cursor
aerotest mcp install --client claude-code
aerotest mcp install --client antigravity
```

### 方式 B：直接复制标准 MCP JSON 配置

**Streamable HTTP 模式（推荐，零代理，适用于 Cursor / Antigravity / 通用 HTTP MCP 客户端）**：

```json
{
  "mcpServers": {
    "aerotest": {
      "url": "http://127.0.0.1:8080/api/v1/mcp"
    }
  }
}
```

> 默认开启 `standard` 权限档位（32 个常用控机与诊断工具）；可按需追加 `?profile=readonly`（12 个只读取证工具）或 `?profile=full`（34 个完整工具）。

**本地 `stdio` 模式（适用于 Claude Code / 通用 stdio MCP 客户端）**：

```json
{
  "mcpServers": {
    "aerotest": {
      "command": "aerotest",
      "args": ["mcp"]
    }
  }
}
```

### 3 步典型闭环：写完代码 → 真机点测 → 修完即验

1. **装包并拉起**：AI 调用 `install_app` + `launch_app` 将刚编译出的 `.apk` / `.ipa` / `.hap` 安装并启动到物理真机；
2. **读真实控件树 / 截图**：调用 `dump_ui_hierarchy` 获取带极简按钮编号（`#E1`、`#E2`）与 `snapshotId` 防弹窗误触校验的实时控件树（仅在需要视觉校验时按需调用 `capture_screenshot`）；
3. **点测复现与修 Bug**：通过 `tap` / `input_text` / `batch_actions` 自动走完业务路径，遇到异常调用 `read_device_logs` 与 `capture_bug_triage_pack` 拉回日志和抓包取证包，修复代码后一键重跑验证。

> 查看 34 个内置 MCP 工具全表、三档安全门禁与双栖 `SKILL.md` 指南：[《CLI、MCP 与双栖 Skill 接入指南》](https://yingshuaichen.github.io/aerotest/zh/guide/mcp-server)。

---

## 隐私与安全承诺：100% 纯离线、零遥测、可抓包自证

> **把真机数据、业务代码与测试资产 100% 留在你自己的机器和内网。**

- **100% 纯离线断网可用**：单文件二进制内置 SQLite 数据库，全部设备连接、60fps 投屏远控、录制回放、控件树解析与测试报告均在本机或局域网闭环完成；拔掉外网（Air-Gapped 内网环境）依然完整可用，离线 AI 可直接对接内网 `Ollama` / `vLLM`。
- **零外联遥测、零静默上报**：不采集设备序列号、应用包名、屏幕截图、控件树、抓包明文或使用行为数据，无任何后台统计打点或强制云端账号登录。
- **支持内网抓包自证**：欢迎在 Wireshark、Charles 或企业出口防火墙下直接抓包核验——除非你主动配置外部大模型 API 或手动执行 `aerotest upgrade`，AeroTest 运行期间**零外网出站请求**。

---

## 产品预览

### 1. AI 三联总控台与高自由度工作台
左侧自然语言指挥与运行中随时口头纠偏，中间 60fps 实时真机画布与 4 态互斥一键人工接管，右侧实时控件树与沙箱插件槽。自动为屏幕按钮编上极简数字编号实现精准控机与防弹窗误触，探索跑通后一键固化为可版本管理的 YAML 回归资产。

专为高频调试打磨的高自由度交互体验：渐进式 `1:1:1` 分屏展开、居中抓手无级拖拽调宽、双击抓手一键均分复位、侧栏贴边最小化收纳、真机画面副屏飞出独立窗口，以及 AI 工作台与经典模式随时一键自由切换。

![AI 三联总控台](./docs-site/public/screenshots/01-ai-workbench.png)

### 2. 脚本自动化录制、双模回放与四阶测试工程中心（1 控 N 与批量自动化的核心底座）
**单机录制一次 → 优先复用页面与元素库 → 确定性双模回放 → 驱动 1 控 N 与批量自动化。** AeroTest 将脚本自动化录制与双模回放打造为 1 控 N 多机协同、批量操作与无人值守批量自动化的核心底座：
- **真机自然操作，自动录制 15+ 类事件与断言**：告别手写脆弱脚本，在右侧**实时 60fps 真机画面**上自然点击操作，左侧自动生成语义化 YAML 步骤——内置**桌面点击自动升级 `launchApp`**、**连续 `inputText` 与退格自动聚合**、滑动/长按/系统按键、**步骤拖拽排序**与**一键可见性/文本断言**；同时支持手工编排或从 AI 探索一键固化；
- **元素库优先复用与一键批量入库**：录制期每次点击/输入自动先检索项目的**页面库与元素库**（命中已有资产即标注复用徽标），对新发现控件自动裁切快照缩略图，保存用例时一键批量沉淀至对应页面；
- **确定性双模回放（三级容错，零 CGo/OpenCV 依赖）**：单机快速回放或跨 **1 控 N 多机矩阵 / 批量套件**并发执行，遵循**结构化定位 → 纯 Go 元素快照图像兜底 → AI 自愈**三级容错链路，显著提升跨机型稳定性；
- **一份录制资产，全面赋能批量自动化与发版门禁**：录制生成的单份 YAML 流程可直接驱动 **1 控 N 多机并发批量回归**（支持「从此步开跑」与单步禁用）、**24/7 Cron 定时巡检**、**严格三态发版门禁**（`通过 / 失败 / 未测`）、纯 Go 视觉基线比对及飞书/钉钉/企业微信/Slack 告警。

![四阶测试工程中心](./docs-site/public/screenshots/02-engineering-studio.png)

### 3. 多平台真机矩阵与任意多机实时墙
在一个工作台中统一纳管 Android（4.4–15+）、iOS（兼容主流老机型与最新系统）与 HarmonyOS NEXT 物理真机，提供亚 40ms H.264 流畅远控、**截图与录屏持久化保存及分享**、**内置远控异常引导**、多机并发装包（`.apk`/`.ipa`/`.hap`）、**任意多台真机自适应网格实时墙（支持 2/3/4 列自由切换，不限 2×2 数量）与同源录制回放引擎驱动的 1 控 N 同步协同操作**，以及 6 态断连自愈看门狗。

![多平台真机矩阵](./docs-site/public/screenshots/03-device-hub.png)

### 4. 深度诊断实验室
无需 Root 手机，实时联动 CPU、PSS 内存、渲染 FPS/Jank 与电池温度示波曲线、USB 零配抓包、自然语言接口 Mock、6 档出海弱网预设与一键脱敏 AI 故障取证包。

![深度诊断实验室](./docs-site/public/screenshots/04-diagnostics-lab.png)

---

## 30 秒快速开始

> 以上三种安装方式**任选其一即可**。个人版与团队版主控节点内置单文件 SQLite 数据库，零配置，所有用例、套件、运行记录、截图录屏与配置均保存在本机 `~/.aerotest/` 目录下，无需额外部署数据库。

### 方式一：下载原生桌面客户端（推荐，双击即用）

直接从下方 [桌面客户端安装包下载表](#桌面客户端安装包v121)（或 [GitHub Releases](https://github.com/yingshuaichen/aerotest/releases)）下载对应系统安装包，安装后双击即可启动，无需命令行操作。

### 方式二：一行命令安装并启动（`curl` / `irm`，启动后自动打开浏览器）

执行 `aerotest up` 后服务就绪将**自动打开默认浏览器**（无头服务器或 CI 可附加 `--no-open` 禁用自动弹窗）：

```bash
# macOS & Linux (arm64 / amd64)
curl -fsSL https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.sh | sh
aerotest up
```

```powershell
# Windows (PowerShell · amd64 / arm64)
irm https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.ps1 | iex
aerotest up
```

### 方式三：`npx` 免安装直启

无需安装二进制，直接通过 `npx` 启动（支持国内高速镜像，启动后同样自动打开浏览器，支持 `--no-open`）：

```bash
# 国内镜像推荐
npx --registry=https://registry.npmmirror.com aerotest up

# 官方 npm 源
npx aerotest up
```

**一键自更新（内置 SHA-256 校验与镜像加速）**

```bash
aerotest upgrade
```

### 插上手机，工作台直连

`aerotest up` 启动后会自动打开 **`http://localhost:8080`**（本机默认免密直进，或直接使用桌面客户端打开）。默认界面语言为**简体中文**，可在页面**右上角随时一键切换为英文**。插入 Android、iOS 或 HarmonyOS NEXT 真机即可立即远控，支持**截图与录屏持久化保存及一键分享**；遇到投屏或连接异常时，画布内置的**远控异常引导**会直接给出分步修复提示，也可随时运行 `aerotest doctor` 一键体检。

### 接入你的 AI 编程工具

```bash
# 一键为 Cursor / Claude Code / Codex / Trae / Antigravity 安装双栖 AeroTest 技能
aerotest skill install --target cursor

# 在任意脚本或 Agent 中以结构化 JSON 查询真机与操作控件树
aerotest devices --json
```

> 如需查看 Docker 容器部署、局域网共享、HTTPS 反向代理配置或整站/单页无框嵌入详细参数，请查阅 [官方中文文档](https://yingshuaichen.github.io/aerotest/zh/guide/getting-started)。

---

## 版本与下载

AeroTest 采用 **Core-Closed, Ecosystem-Open（核心引擎闭源统一分发，插件/技能/生态 MIT 开源）** 架构：所有版本共享同一个单文件二进制，通过离线许可证原地升级解锁能力，无需重装或迁移数据。

| 能力域 | `Personal` 个人免费版 | `Team` 敏捷团队版 | `Enterprise` 企业旗舰版 |
| :--- | :--- | :--- | :--- |
| **激活方式** | 永久免费 + **内置一键 14 天团队版免费试用** | 离线许可证原地升级 | 离线集群许可证原地升级 |
| **访问与设备配额** | 仅限本机（`127.0.0.1`）· 最多连接 **5 台**本地 USB 真机 | 局域网多人协作 · 最多 **2 个节点**（如主控机 + 1 台 Mac 副节点接入 iOS 真机）· 总计最多 **15 台**在线真机 | 无限分布式 `aerotest-agent` 节点集群 · PG/Redis HA · K8s |
| **AI、CLI 与 MCP** | 完整 AI 工作台（免费兜底 + BYOK）· 本机 CLI/MCP | 团队共享模型 · 团队 Skill 库 · 局域网 CLI/MCP | 内网私有大模型网关 · 5 级 RBAC/SSO/审计 |
| **测试工程中心** | 完整开放录制、页面与多模元素库、单机/多机并发回放与测试套件执行 | 解锁定时巡检（Cron）、告警/高级推送、三态发版门禁、媒体与报告分享链接 | 多租户隔离 · 跨机矩阵分片 · 纯 Go W3C WebDriver 兼容网关 |
| **嵌入与安全护机** | `aerotest doctor` · 密码页安全模拟点击（内网嵌入与分享链接需 `Team`+） | 内网整站与单页无框双模嵌入 · 媒体与报告分享链接 · 电池超温自动暂停巡检 | 白标无痕嵌入 · 智能 PDU 物理断电护机 · 5 级 RBAC/SSO/审计与盲水印 |

### 桌面客户端安装包（`v1.3.0`）

| 平台架构 | 推荐安装包 | 便携包 / Linux 安装包 | 校验文件 |
| :--- | :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [AeroTest-Desktop-1.3.0-mac-arm64.dmg](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-arm64.dmg) | [AeroTest-Desktop-1.3.0-mac-arm64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-arm64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **macOS Intel (`x64`)** | [AeroTest-Desktop-1.3.0-mac-x64.dmg](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-x64.dmg) | [AeroTest-Desktop-1.3.0-mac-x64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-mac-x64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Windows (`x64`)** | [AeroTest-Desktop-1.3.0-win-x64.exe](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-win-x64.exe) | [AeroTest-Desktop-1.3.0-win-x64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-win-x64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Linux (`x86_64` / `amd64`)** | [AeroTest-Desktop-1.3.0-linux-x86_64.AppImage](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-linux-x86_64.AppImage) | [AeroTest-Desktop-1.3.0-linux-amd64.deb](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/AeroTest-Desktop-1.3.0-linux-amd64.deb) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |

> 说明：`.zip` 为免安装便携压缩包，解压即用；`AppImage` 为 Linux 通用单文件免安装格式（赋予执行权限后双击即可运行）；`.deb` 为 Debian/Ubuntu 系统安装包。

### 6 平台单文件二进制（`v1.3.0`）

| 平台架构 | 下载包 | 校验文件 |
| :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [aerotest-v1.3.0-darwin-arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-darwin-arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **macOS Intel (`amd64`)** | [aerotest-v1.3.0-darwin-amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-darwin-amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Linux (`amd64`)** | [aerotest-v1.3.0-linux-amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-linux-amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Linux (`arm64`)** | [aerotest-v1.3.0-linux-arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-linux-arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Windows x64 (`amd64`)** | [aerotest-v1.3.0-windows-amd64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-windows-amd64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |
| **Windows ARM64 (`arm64`)** | [aerotest-v1.3.0-windows-arm64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/aerotest-v1.3.0-windows-arm64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.3.0/SHA256SUMS.txt) |

---

## 开放生态共建

本公开仓（`yingshuaichen/aerotest`）托管 AeroTest 周边所有 MIT 开源生态资源：

- **UI 扩展插件 SDK**（[`sdk/`](./sdk/) & [`plugins/`](./plugins/)）：轻量零依赖 TypeScript 插件 SDK（`plugin-runtime.d.ts` 与 `plugin-client.ts`），10 分钟即可开发并热加载第 3 栏专属沙箱面板。
- **10 款官方开源实战兼容与质量插件（[`plugins/`](./plugins/)）**：

| 分类 | 插件目录 | 核心能力与典型场景 |
| :--- | :--- | :--- |
| **兼容性修复与走查（6 款）** | **`rom-compat-doctor`** | 按品牌/系统自动匹配国产 ROM、HarmonyOS NEXT 与 iOS 17–26 兼容档案，扫描并一键放行阻塞弹窗 |
| | **`popup-guard`** | 识别并一键清理开屏广告、隐私协议、应用安装与系统权限弹窗，复制规则草稿 JSON |
| | **`foldable-dpi-guard`** | 检出折叠屏/异形屏越界裁切、刘海/灵动岛侵入、底部导航遮挡及大字号文本挤压 |
| | **`ios-harmony-bridge-helper`** | 三端交互控件定位稳定性审计，内置 iOS 17–26 与 HarmonyOS `hdc` 一键排障命令 |
| | **`deeplink-scheme-runner`** | 持久化管理团队 DeepLink / Universal Link 清单，三端唤起对比跳转前后快照并导出报告 |
| | **`perf-thermal-guard`** | 展示真机状态并提供供电温控、防休眠、DPI 与安全输入法等长跑/并发环境自检清单 |
| **质量与网络诊断（3 款）** | **`i18n-inspector`** | 实时检测未翻译裸露 Key、多语种膨胀溢出与窄容器截断风险，一键复制走查报告 |
| | **`a11y-touch-auditor`** | 审计 `< 44px` 逻辑像素过小触控热区、缺失无障碍标签、热区重叠与层级过深 |
| | **`api-error-radar`** | 联动抓包记录高亮筛选 `4xx/5xx` 错误与超阈值慢请求，一键复制 cURL 或缺陷汇总 |
| **生态与规则共建（1 款）** | **`device-quirk-collector`** | 一键采集脱敏机型/ROM 特征与控件特征，生成标准 `device-quirks` 规则草稿便于提交 PR |

- **12 套官方双栖实战 `SKILL.md`（[`skills/`](./skills/)）**：对内沉淀团队业务测试流程与兼容性验收标准，对外无缝赋能 Cursor、Claude Code、Codex、Trae、Antigravity 等 AI 编程工具直接操控真机验证代码：
  - **外部总控（1 套）**：`aerotest-cli-mcp`（AI 编程助手操控全平台真机的 CLI/MCP 总控指南）
  - **真机兼容性与系统适配（5 套）**：`rom-install-permission-compat`（国产 ROM 安装二次确认与多层权限弹窗）、`harmonyos-next-compat-audit`（纯血鸿蒙迁移全链路验收）、`ios-17-26-compat-checklist`（iOS 17–26 权限/安全区/键盘走查）、`foldable-and-font-scale-compat`（折叠屏展开/折叠态与大字号缩放巡检）、`secure-screen-payment-fallback`（`FLAG_SECURE` 支付黑屏页安全控件树验收）
  - **发版巡检、容错与通用流程（4 套）**：`pre-release-multi-persona-patrol`（多真机多人设发版前巡检）、`first-screen-popup-cleaner`（首屏广告与权限弹窗清理）、`weak-net-502-fault-walkthrough`（弱网与 502/超时容错走查）、`universal-login-env-switch`（通用环境切换与脱敏登录模板）
  - **崩溃取证与 1 控 N 回归定界（2 套）**：`crash-network-root-cause-triage`（崩溃堆栈与异常网络报文联合定责）、`ci-smoke-regression-triage`（1 控 N 回归失败三合一自动定界）
- **5 份开源机型兼容规则包（[`device-quirks/`](./device-quirks/)）**：声明式覆盖小米 HyperOS/MIUI、华为 EMUI/荣耀 MagicOS、OPPO ColorOS/vivo OriginOS、HarmonyOS NEXT 与 iOS 17–26 的系统权限弹窗与机型适配规则；支持本机 **`~/.aerotest/quirks/` 热加载**（免重启即时生效），欢迎社区提交 PR 共建机型覆盖。
- **CI 与系统无缝嵌入示例**（[`examples/`](./examples/)）：GitHub Actions 真机回归流水线、整站与单页无框嵌入对比演示页及声明式 YAML 用例模板。

---

## 问题反馈与社区

- **官方文档站**：[https://yingshuaichen.github.io/aerotest/zh/](https://yingshuaichen.github.io/aerotest/zh/)（[English Docs](https://yingshuaichen.github.io/aerotest/)）
- **缺陷与机型兼容反馈**：点击界面报错卡片上的 **`[复制异常信息]`** 或运行 `aerotest doctor --json`，前往 [GitHub Issues](https://github.com/yingshuaichen/aerotest/issues) 提交。
- **参与共建**：欢迎通过 Pull Request 提交通用插件（`plugins/`）、高质量 `SKILL.md`（`skills/`）或 CI 流水线示例（`examples/`）。
