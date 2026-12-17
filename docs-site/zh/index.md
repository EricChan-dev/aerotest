---
layout: home

hero:
  name: "AeroTest"
  text: "新一代 AI 原生三端真机测试平台"
  tagline: "单文件二进制零依赖覆盖 Android、iOS (15–26) 与 HarmonyOS NEXT —— 集成 1:1:1 AI 全域总控台、四阶测试工程中心、内置诊断实验室、双模 ?embed=1 嵌入与内外部双栖 Skill。"
  actions:
    - theme: brand
      text: 30 秒极速上手 →
      link: /zh/guide/getting-started
    - theme: alt
      text: 下载正式版 v1.0.0
      link: https://github.com/yingshuaichen/aerotest/releases

features:
  - title: 1:1:1 AI 全域总控台
    details: 渐进式三联屏设计，内置 4 态控机互斥锁、验证码 60fps 一键人工接管、#E1 + snapshotId 弹窗瞬变防误触护栏，以及第 3 栏沙箱插件槽。
  - title: 三端零依赖原生引擎
    details: 单二进制直连 Android、iOS (15–26) 与纯血鸿蒙真机，提供亚 40ms H.264 远控、断连自愈看门狗、双擎控件树与 FLAG_SECURE 1:1 模拟盖板。
  - title: 四阶测试工程中心
    details: 左侧编排 YAML 用例、右侧联动真机实时预览；支持多机套件三态门禁（通过 / 失败 / 未测）、Cron 定时巡检与飞书/钉钉/企业微信/Slack 告警。
  - title: 内置诊断实验室与一键取证
    details: 实时监控 CPU、内存、FPS 与电池温度曲线，联动 HTTP/HTTPS 抓包瀑布流、自然语言接口 Mock、海外弱网预设与脱敏 Bug 取证包导出。
  - title: 双模 ?embed=1 与插件 SDK
    details: 支持 full 整站与 chromeless 无框两种安全 iframe 嵌入模式，配合 MIT 开源的 TypeScript 插件 SDK，10 分钟即可构建业务辅助面板。
  - title: 统一 CLI、MCP 与双栖 Skill
    details: 通过 aerotest --json CLI、34 个分级 MCP 工具与无损 SKILL.md 规范，无缝串联 Cursor、Claude Code、Codex、Trae、Antigravity 与内部 QA 工作台。
---

## 30 秒跑通核心闭环

```bash
# 1. 一条命令安装并启动 AeroTest v1.0.0 工作台（默认打开 http://127.0.0.1:8080）
curl -fsSL https://raw.githubusercontent.com/yingshuaichen/aerotest/main/scripts/install.sh | sh
aerotest up

# 2. 一键环境体检（检测 USB 驱动、ADB / iOS / HDC 与端口健康度）
aerotest doctor

# 3. 为 Cursor / Claude Code / Codex / Trae / Antigravity 安装双栖 Skill
aerotest skill install --target cursor

# 4. 以结构化 JSON 查询在线真机与状态
aerotest devices --json
```

👉 需要 Windows PowerShell（`irm`）、免安装 `npx`（支持国内镜像）或 Docker 部署？请查看 [30 秒快速上手指南](/zh/guide/getting-started)。

---

## AeroTest v1.0.0 界面一览

### AI 全域总控台（`1:1:1` 渐进式三联屏）

居中下发自然语言任务，右侧按需平滑展开真机控制与控件树/插件面板，支持 **AI 工作台模式** 与 **常规经典模式** 一键切换。

![AI 全域总控台](/screenshots/01-ai-workbench.png)

### 三端真机矩阵与 60fps 远控工作台

在一个视图内统一调度 Android、iOS 与 HarmonyOS NEXT 物理真机，支持批量装包、1 控 N 群控同步、控件拾取与可折叠调试底座。

![三端物理真机设备矩阵](/screenshots/03-device-hub.png)

![60fps 极速远控精调台](/screenshots/04-remote-studio.png)

### 深度诊断实验室（性能曲线 · 抓包 · 自然语言 Mock · 弱网）

实时 CPU、内存、FPS 与电池温度曲线与 HTTP/HTTPS 抓包时间轴联动，一键注入弱网或自然语言 Mock 规则。

![深度研发诊断实验室](/screenshots/02-diagnostics-lab.png)

---

## 版本体系（Core-Closed, Ecosystem-Open）

AeroTest v1.0.0 采用 **Core-Closed, Ecosystem-Open（核心引擎闭源统一分发，外围生态 MIT 开源）** 架构：所有版本共享同一个单文件二进制，通过离线 Ed25519 许可证（`AERO1`）原地解锁，升级无需重装或迁移数据。同时，[TypeScript 插件 SDK、官方插件、双栖 `SKILL.md` 技能库与 CI/嵌入示例](https://github.com/yingshuaichen/aerotest) 全部 MIT 开源。

| 能力域 | `Personal` 个人免费版 | `Team` 敏捷团队版 | `Enterprise` 企业旗舰版 |
| :--- | :--- | :--- | :--- |
| **激活方式** | 永久免费 + **一键 14 天 Team 免费试用** | 离线 Ed25519 `AERO1` 密钥 | 离线 Ed25519 `AERO1` 集群密钥 |
| **访问与设备配额** | `127.0.0.1` 本机单人 · 最多 **2 台** USB 真机 | `0.0.0.0` 局域网协同 · 单机最多 **15 台** 真机 | 跨机房无限集群 · PG/Redis HA · K8s |
| **AI、CLI 与 MCP** | 完整 AI 工作台（免费兜底 + BYOK）· 本机 CLI/MCP | 团队共享模型 · 团队 Skill 库 · 局域网 CLI/MCP | 内网私有大模型网关 · 5 级 RBAC · 审计日志 |
| **测试工程中心** | 单条 YAML 用例创作与本地试跑 | 完整四阶工程中心 · 套件三态门禁 · Cron 巡检 · 群告警 | 多工作区隔离 · 跨机矩阵分片 · `/wd/hub` Appium 网关 |
| **嵌入与安全护机** | 本机 `?embed=1` 预览 · `doctor` · `FLAG_SECURE` 模拟盖板 | 内网 `full`/`chromeless` 嵌入 · 电池超温暂停巡检 | `hideBranding` 白标去角标 · 智能 PDU 断电护机 · SSO 盲水印 |

::: tip 想体验局域网多人协同或评估企业版？
可在 AeroTest 内一键开启 **14 天 Team 免费试用**，阅读 [版本体系与企业高可用](/zh/guide/enterprise-ha)，或发送邮件至 [chenyingshuaieric@gmail.com](mailto:chenyingshuaieric@gmail.com)。
:::
