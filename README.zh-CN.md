<div align="center">

<img src="./docs-site/public/logo.svg" width="56" height="56" alt="AeroTest Logo" />

# AeroTest

**AI 时代的移动真机测试与验证基础设施**

*AI 时代极大加速了编码，但移动端的测试与验证仍需大量人工参与。AeroTest 用一个零依赖单文件二进制覆盖 **Android、iOS 与 HarmonyOS NEXT**，帮助你完善面向真实设备的自动化验证机制。*

[![Release](https://img.shields.io/github/v/release/yingshuaichen/aerotest?color=18181b&label=Release)](https://github.com/yingshuaichen/aerotest/releases/latest)
[![Docs](https://img.shields.io/badge/Docs-%E5%AE%98%E6%96%B9%E6%96%87%E6%A1%A3-2563eb.svg)](https://yingshuaichen.github.io/aerotest/zh/)
[![Platforms](https://img.shields.io/badge/Platforms-Android%20%7C%20iOS%20%7C%20HarmonyOS-0ea5e9.svg)](#aerotest-是什么与核心设计哲学)
[![MCP & CLI](https://img.shields.io/badge/AI-Native%20MCP%20%26%20CLI-16a34a.svg)](#开放生态共建)
[![License](https://img.shields.io/badge/Ecosystem-MIT%20Open-6366f1.svg)](./LICENSE)

[**`English`**](./README.md) | **`简体中文`**

[**官方文档**](https://yingshuaichen.github.io/aerotest/zh/) · [**什么是 AeroTest**](https://yingshuaichen.github.io/aerotest/zh/guide/why-aerotest) · [**产品预览**](#产品预览) · [**30 秒快速开始**](#30-秒快速开始) · [**版本与下载**](#版本与下载) · [**开放生态**](#开放生态共建)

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

> 以上三种安装方式**任选其一即可**。个人版与单机团队版内置单文件 SQLite 数据库，零配置，所有用例、套件、运行记录、截图录屏与配置均保存在本机 `~/.aerotest/` 目录下，无需额外部署数据库。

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
| **访问与设备配额** | 仅限本机使用 · 最多连接 **2 台** USB 真机 | 支持局域网团队协作 · 单机最多 **15 台**真机 | 跨机房无限集群 · PG/Redis HA · K8s |
| **AI、CLI 与 MCP** | 完整 AI 工作台（免费兜底 + BYOK）· 本机 CLI/MCP | 团队共享模型 · 团队 Skill 库 · 局域网 CLI/MCP | 内网私有大模型网关 · 5 级 RBAC · 审计日志 |
| **测试工程中心** | 单条 YAML 用例创作与本地试跑 | 完整四阶工程中心 · 套件三态门禁 · Cron 巡检 · 群告警 | 多租户隔离 · 跨机矩阵分片 · 纯 Go W3C WebDriver 兼容网关 |
| **嵌入与安全护机** | 本机无框嵌入预览 · `doctor` · 密码页安全模拟点击 | 整站与单页无框嵌入 · 电池超温自动暂停巡检 | 白标去角标嵌入 · 智能 PDU 断电护机 · SSO 与盲水印 |

### 桌面客户端安装包（`v1.2.1`）

| 平台架构 | 推荐安装包 | 便携包 / Linux 安装包 | 校验文件 |
| :--- | :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [AeroTest-Desktop-1.2.1-mac-arm64.dmg](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/AeroTest-Desktop-1.2.1-mac-arm64.dmg) | [AeroTest-Desktop-1.2.1-mac-arm64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/AeroTest-Desktop-1.2.1-mac-arm64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/SHA256SUMS.txt) |
| **macOS Intel (`x64`)** | [AeroTest-Desktop-1.2.1-mac-x64.dmg](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/AeroTest-Desktop-1.2.1-mac-x64.dmg) | [AeroTest-Desktop-1.2.1-mac-x64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/AeroTest-Desktop-1.2.1-mac-x64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/SHA256SUMS.txt) |
| **Windows (`x64`)** | [AeroTest-Desktop-1.2.1-win-x64.exe](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/AeroTest-Desktop-1.2.1-win-x64.exe) | [AeroTest-Desktop-1.2.1-win-x64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/AeroTest-Desktop-1.2.1-win-x64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/SHA256SUMS.txt) |
| **Linux (`x86_64` / `amd64`)** | [AeroTest-Desktop-1.2.1-linux-x86_64.AppImage](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/AeroTest-Desktop-1.2.1-linux-x86_64.AppImage) | [AeroTest-Desktop-1.2.1-linux-amd64.deb](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/AeroTest-Desktop-1.2.1-linux-amd64.deb) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/SHA256SUMS.txt) |

> 说明：`.zip` 为免安装便携压缩包，解压即用；`AppImage` 为 Linux 通用单文件免安装格式（赋予执行权限后双击即可运行）；`.deb` 为 Debian/Ubuntu 系统安装包。

### 6 平台单文件二进制（`v1.2.1`）

| 平台架构 | 下载包 | 校验文件 |
| :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [aerotest-v1.2.1-darwin-arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/aerotest-v1.2.1-darwin-arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/SHA256SUMS.txt) |
| **macOS Intel (`amd64`)** | [aerotest-v1.2.1-darwin-amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/aerotest-v1.2.1-darwin-amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/SHA256SUMS.txt) |
| **Linux (`amd64`)** | [aerotest-v1.2.1-linux-amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/aerotest-v1.2.1-linux-amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/SHA256SUMS.txt) |
| **Linux (`arm64`)** | [aerotest-v1.2.1-linux-arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/aerotest-v1.2.1-linux-arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/SHA256SUMS.txt) |
| **Windows x64 (`amd64`)** | [aerotest-v1.2.1-windows-amd64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/aerotest-v1.2.1-windows-amd64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/SHA256SUMS.txt) |
| **Windows ARM64 (`arm64`)** | [aerotest-v1.2.1-windows-arm64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/aerotest-v1.2.1-windows-arm64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.2.1/SHA256SUMS.txt) |

---

## 开放生态共建

本公开仓（`yingshuaichen/aerotest`）托管 AeroTest 周边所有 MIT 开源生态资源：

- **UI 扩展插件 SDK**（[`sdk/`](./sdk/) & [`plugins/`](./plugins/)）：轻量 TypeScript 插件 SDK（`plugin-runtime.d.ts` 与零依赖 `plugin-client.ts`），团队 10 分钟即可开发并在工作台第 3 栏挂载专属沙箱面板（多语种文案走查 `i18n-inspector`、测试造数、环境切流、埋点校验等）。
- **双栖 Skill 技能库**（[`skills/`](./skills/)）：对内沉淀团队业务测试流程与发版巡检模板，对外无缝赋能 Cursor、Claude Code、Codex、Trae、Antigravity 等 AI 编程工具直接操控真机验证代码。
- **持续演进的机型与场景共建**：通过 MIT 开源生态汇集社区插件、行业巡检技能模板与后续演进的机型/ROM 兼容规则包，让平台能力与真机适配随社区持续生长。
- **CI 与系统无缝嵌入示例**（[`examples/`](./examples/)）：GitHub Actions 真机回归流水线、整站与单页无框嵌入对比演示页及声明式 YAML 用例模板。

---

## 问题反馈与社区

- **官方文档站**：[https://yingshuaichen.github.io/aerotest/zh/](https://yingshuaichen.github.io/aerotest/zh/)（[English Docs](https://yingshuaichen.github.io/aerotest/)）
- **缺陷与机型兼容反馈**：点击界面报错卡片上的 **`[复制异常信息]`** 或运行 `aerotest doctor --json`，前往 [GitHub Issues](https://github.com/yingshuaichen/aerotest/issues) 提交。
- **参与共建**：欢迎通过 Pull Request 提交通用插件（`plugins/`）、高质量 `SKILL.md`（`skills/`）或 CI 流水线示例（`examples/`）。
