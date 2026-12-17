<div align="center">

# AeroTest

**新一代 AI 原生三端真机测试与诊断平台**

*单文件二进制开箱即用，统一覆盖 **Android、iOS (15–26) 与 HarmonyOS NEXT** —— 60fps 低延迟远控、确定性控件树自动化、内置抓包与性能诊断，以及原生 AI Agent / MCP 接入。*

[![Release](https://img.shields.io/github/v/release/yingshuaichen/aerotest?color=18181b&label=Release)](https://github.com/yingshuaichen/aerotest/releases/latest)
[![Docs](https://img.shields.io/badge/Docs-%E5%AE%98%E6%96%B9%E6%96%87%E6%A1%A3-2563eb.svg)](https://yingshuaichen.github.io/aerotest/zh/)
[![Platforms](https://img.shields.io/badge/Platforms-Android%20%7C%20iOS%20%7C%20HarmonyOS-0ea5e9.svg)](#aerotest-是什么)
[![MCP & CLI](https://img.shields.io/badge/AI-Native%20MCP%20%26%20CLI-16a34a.svg)](#开放生态共建)
[![License](https://img.shields.io/badge/Ecosystem-MIT%20Open-6366f1.svg)](./LICENSE)

[**`English`**](./README.md) | **`简体中文`**

[**官方文档**](https://yingshuaichen.github.io/aerotest/zh/) · [**30 秒快速开始**](#30-秒快速开始) · [**产品预览**](#产品预览) · [**版本与下载**](#版本与下载) · [**开放生态**](#开放生态共建)

</div>

---

## AeroTest 是什么？

移动研发与测试团队每天都会遇到三个老大难问题：

- **真机平台笨重且难维护** —— 传统方案需要折腾 Java/JVM、Python `tidevice`、外部数据库，跨 Android、iOS、鸿蒙维护成本极高。
- **排障工具割裂耗时** —— 普通投屏工具缺少实时抓包、弱网模拟、CPU/FPS 性能监控与一键 Bug 取证，复现一次问题来回切五六个工具。
- **AI 编程助手止步于手机屏幕前** —— Claude Code、Codex、Cursor 写移动端代码很快，但缺少安全、确定性的真机操作与验证闭环。

**AeroTest 用一个零外部依赖的单文件二进制，把三件事合而为一：**

- **三端原生硬件引擎**：插入 **Android、iOS、HarmonyOS NEXT** 真机即可获得亚 40ms H.264 远控、单设备 6 态断连自愈、`yadb` + `uiautomator` 双擎控件树采集，以及 `FLAG_SECURE` 密码黑屏页 1:1 模拟点击盖板。
- **`1:1:1` AI 全域总控台与 `#E1` 防误触护栏**：自然语言直接控机与编排测试，支持 **AI 工作台模式** 与 **常规经典模式** 自由切换；通过 `#E1` 控件门牌号 + `snapshotId` 指纹校验，彻底拦截弹窗瞬变误点。
- **四阶测试工程中心与内置诊断实验室**：创作 YAML 用例时右侧实时联动真机预览，套件支持三态门禁（`通过 / 失败 / 未测`）与定时巡检；内置 CPU/内存/FPS/温度曲线、HTTP/HTTPS 抓包、自然语言 Mock 与弱网预设。
- **即插即用的生态集成**：支持整站/无框双模 `?embed=1` `iframe` 嵌入企业研发门户，提供统一 `aerotest --json` CLI、MCP 工具与 `SKILL.md` 技能库。

---

## 产品预览

### AI 全域总控台（`1:1:1` 渐进式三联屏）
居中对话框下发自然语言指令，右侧按需平滑展开真机画面与控件树/插件栏；登录或验证码场景自动暂停并支持一键人工接管。

![AI 全域总控台](./docs-site/public/screenshots/01-ai-workbench.png)

### 三端真机矩阵与 60fps 远控工作台
在一个视图中统一管理 Android、iOS 与 HarmonyOS NEXT 真机，支持批量装包、群控同步、控件拾取与可折叠 Logcat / Shell / 性能 / 网络调试底座。

![三端真机矩阵](./docs-site/public/screenshots/03-device-hub.png)

![60fps 远控工作台](./docs-site/public/screenshots/04-remote-studio.png)

### 内置深度诊断实验室
实时 CPU、内存、FPS 与电池温度曲线与 HTTP/HTTPS 抓包瀑布流时间轴联动，支持自然语言接口 Mock 与海外弱网环境一键切换。

![深度诊断实验室](./docs-site/public/screenshots/02-diagnostics-lab.png)

---

## 30 秒快速开始

### 第一步：一条命令安装并启动

**macOS & Linux (`arm64` / `amd64`)**

```bash
curl -fsSL https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.sh | sh
aerotest up
```

**Windows (PowerShell)**

```powershell
irm https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.ps1 | iex
aerotest up
```

**`npx` 免安装直启（支持国内镜像）**

```bash
# 国内高速镜像推荐
npx --registry=https://registry.npmmirror.com aerotest up

# 官方 npm 源
npx aerotest up
```

### 第二步：插上手机，浏览器直连

浏览器访问 **`http://127.0.0.1:8080`**（本机回环默认免密直进），插入 Android、iOS 或 HarmonyOS NEXT 真机即可立即远控。遇到驱动或环境异常可随时运行 `aerotest doctor` 一键体检。

### 第三步：接入你的 AI 编程工具

```bash
# 一键为 Cursor / Claude Code / Codex / Trae / Antigravity 安装 AeroTest 技能
aerotest skill install --target cursor

# 在任意脚本或 Agent 中以 JSON 格式查询真机与操作控件树
aerotest devices --json
```

> 如需查看 Docker 容器部署、局域网共享、HTTPS 反向代理配置或双模 `?embed=1` `iframe` 嵌入详细参数，请查阅 [官方中文文档](https://yingshuaichen.github.io/aerotest/zh/guide/getting-started)。

---

## 版本与下载

AeroTest 采用 **Core-Closed, Ecosystem-Open（核心引擎闭源统一分发，插件/技能/生态 MIT 开源）** 架构：所有版本共享同一个单文件二进制，通过离线 Ed25519 许可证原地解锁能力，升级无需重装或迁移数据。

| 能力域 | `Personal` 个人免费版 | `Team` 敏捷团队版 | `Enterprise` 企业旗舰版 |
| :--- | :--- | :--- | :--- |
| **激活方式** | 永久免费、零催费弹窗 + **一键 14 天 Team 免费试用** | 离线 Ed25519 `AERO1` 密钥 | 离线 Ed25519 `AERO1` 集群密钥 |
| **访问与设备配额** | `127.0.0.1` 本机单人 · 最多 **2 台** USB 真机 | `0.0.0.0` 局域网多人协同 · 单机最多 **15 台** 真机 | 跨机房无限集群 · PG/Redis HA · K8s |
| **AI、CLI 与 MCP** | 完整 AI 工作台（免费兜底 + BYOK）· 本机 CLI/MCP | 团队共享模型 · 团队 Skill 库 · 局域网 CLI/MCP | 内网私有大模型网关 · 5 级 RBAC · 审计日志 |
| **测试工程中心** | 单条 YAML 用例创作与本地试跑 | 完整四阶工程中心 · 套件三态门禁 · Cron 巡检 · 群告警 | 多租户隔离 · 跨机矩阵分片 · `/wd/hub` Appium 网关 |
| **嵌入与安全护机** | 本机 `?embed=1` 预览 · `doctor` · `FLAG_SECURE` 模拟盖板 | 内网整站/无框 `iframe` 嵌入 · 电池超温自动暂停巡检 | `hideBranding` 白标去角标 · 智能 PDU 断电护机 · SSO 盲水印 |

### 正式版二进制直链下载（`v1.0.0`）

| 平台架构 | 下载包 | 校验文件 |
| :--- | :--- | :--- |
| **macOS Apple Silicon (`arm64`)** | [aerotest_darwin_arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/aerotest_darwin_arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/SHA256SUMS.txt) |
| **macOS Intel (`amd64`)** | [aerotest_darwin_amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/aerotest_darwin_amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/SHA256SUMS.txt) |
| **Linux (`amd64`)** | [aerotest_linux_amd64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/aerotest_linux_amd64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/SHA256SUMS.txt) |
| **Linux (`arm64`)** | [aerotest_linux_arm64.tar.gz](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/aerotest_linux_arm64.tar.gz) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/SHA256SUMS.txt) |
| **Windows (`amd64`)** | [aerotest_windows_amd64.zip](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/aerotest_windows_amd64.zip) | [SHA256SUMS.txt](https://github.com/yingshuaichen/aerotest/releases/download/v1.0.0/SHA256SUMS.txt) |

---

## 开放生态共建

本公开仓（`yingshuaichen/aerotest`）托管 AeroTest 周边所有 MIT 开源生态资源：

- **TypeScript 插件 SDK**（[`sdk/`](./sdk/)）：包含 `plugin-runtime.d.ts` 与零依赖 `plugin-client.ts`，10 分钟即可构建第三栏沙箱 `iframe` 业务辅助面板。
- **官方插件示例**（[`plugins/`](./plugins/)）：内置 `i18n-inspector` 多语种文案截断走查等参考插件与热加载说明。
- **内外部双栖 Skill 库**（[`skills/`](./skills/)）：涵盖外部 AI 编程工具 `SKILL.md` 及首屏弹窗清理、弱网 502 走查、崩溃与网络根因定位、发版前多人设巡检等内部模板。
- **CI 与嵌入示例**（[`examples/`](./examples/)）：GitHub Actions 真机回归流水线、双模 `?embed=1` 对比演示页及声明式 YAML 用例模板。

---

## 问题反馈与社区

- **官方文档站**：[https://yingshuaichen.github.io/aerotest/zh/](https://yingshuaichen.github.io/aerotest/zh/)（[English Docs](https://yingshuaichen.github.io/aerotest/)）
- **缺陷与机型兼容反馈**：点击界面报错卡片上的 **`[复制异常信息]`** 或运行 `aerotest doctor --json`，前往 [GitHub Issues](https://github.com/yingshuaichen/aerotest/issues) 提交。
- **参与共建**：欢迎通过 Pull Request 提交通用插件（`plugins/`）、高质量 `SKILL.md`（`skills/`）或 CI 流水线示例（`examples/`）。
