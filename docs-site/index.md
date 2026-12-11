---
layout: home

hero:
  name: "AeroTest"
  text: "单文件零依赖三端真机云测与 AI MCP 物理运行时"
  tagline: "单个 ~17–28MB 纯 Go 静态二进制（Agent 仅 7.5MB，CGO_ENABLED=0） · 1 秒开启 Android / iOS / HarmonyOS NEXT 真机共享 · 原生内置 MCP Server 让 Claude Code / Cursor / Trae / Antigravity 直控真机并支持 60fps 人机热接管 · Open-Core 企业级安全合规与多副本高可用。"
  actions:
    - theme: brand
      text: 30 秒快速上手 →
      link: /guide/getting-started
    - theme: alt
      text: AI Agent 工作台 (v0.3.0)
      link: /guide/agent-workbench
    - theme: alt
      text: 双向灵活 MCP 接入
      link: /guide/mcp-server
    - theme: alt
      text: 为什么选择 AeroTest？
      link: /guide/why-aerotest

features:
  - icon: ⚡
    title: ~17–28MB 单文件零依赖（Agent 仅 7.5MB）
    details: 100% CGO_ENABLED=0 纯 Go 静态编译，内嵌 React 19 工作台、纯 Go SQLite 与同进程零拷贝采集桥，无需安装 Java、Node.js、MySQL 或 RethinkDB，1 秒开启局域网真机共享。
  - icon: 🤖
    title: AI Agent Workbench、Harness 与双向灵活 MCP (v0.3.0)
    details: Precision Studio 极简双模式工作台（Paper Light / Matte Graphite、44px 活动栏与 ⌘K），内置 Observe→Plan→Act→Verify Harness、零编译插件体系与双向 MCP（Outbound Profiles + Inbound 连接器），支持实时 Steer、60fps 人机热接管与零 Token 用例固化。
  - icon: 📱
    title: Android · iOS · 纯血鸿蒙三端统一
    details: 原生驱动 Android ADB + Scrcpy 2.7 (48kHz 实时音频)、纯 Go iOS usbmuxd + WDA 低延迟调优，以及 HarmonyOS NEXT hdc (.hap 安装 / uitest 控件树 / Hilog) 与鸿蒙 2.0–4.2 双栈识别。
  - icon: 🛡️
    title: 4+1 级老旧机型自愈与电池防鼓包看门狗
    details: 内置 Android 4.4+ screencap 保底、小米/vivo/OPPO 触控 SecurityException 热切、FLAG_SECURE 防截屏自动嗅探引导，以及 >=42°C 高温 / >72h 满电防鼓包告警与智能插座断电 Webhook。
  - icon: 🧪
    title: 探索 -> 固化 -> 自愈三位一体测试工程
    details: 12px 无遮挡语义录制，支持 Setup -> Cases -> Teardown 套件编排、${var} 正则提取、弹窗自动守护、1 控 N 跨平台语义群控、YAML GitOps 与 CI Webhook 离线 HTML 矩阵报告。
  - icon: 🏢
    title: 金融级内网合规与纯 Go PG + Redis 高可用
    details: 一行参数无缝升级多副本无状态集群，内置动态防泄密屏幕盲水印、借用审批门禁、不可篡改审计日志、5 级 RBAC、OIDC/LDAP SSO 与 30 分钟全离线内网极速交付。
---

## 一行命令秒级启动（含 AI MCP 真机接入）

无需繁琐数据库建表与微服务编排，插上 USB 真机即可在本机、容器或 AI Coding IDE 中立即开启物理真机工作台：

```bash
# 方式 1：单文件二进制本机零配置启动（默认监听 http://127.0.0.1:8080 免密直连）
./bin/aerotest-server

# 方式 2：让 Claude Code / Cursor / Trae / Antigravity 通过原生 MCP 子命令直连操控真机
./bin/aerotest-server mcp --server http://127.0.0.1:8080 --workspace default

# 方式 3：企业级 PostgreSQL + Redis 双副本高可用集群一键拉起
docker compose -f docker-compose.ha.yml up -d
```

---

## Open-Core 社区版与企业商业版架构矩阵

AeroTest 坚持 **100% Apache-2.0 开源核心不阉割单机与三端开发体验**，同时为金融机构、出海研发中心与大规模智能硬件实验室提供企业级安全治理与集群扩展能力：

| 维度 | 开源社区版 (`Community` · Apache-2.0) | 企业商业版 / 私有化授权 (`Enterprise`) |
| :--- | :--- | :--- |
| **核心使命** | **零门槛开箱即用、一线研发与小团队极速真机联调与 AI 探索** | **金融/政企安全内审合规、大规模跨机房真机池纳管与无人值守门禁** |
| **部署与存储** | 单文件 `aerotest-server` + 内嵌纯 Go SQLite + 桌面端 `local` / `lan_share` | **PostgreSQL + Redis 多副本无状态高可用集群**、`docker-compose.ha.yml`、Kubernetes Helm Chart |
| **设备规模与护机** | Android + iOS + HarmonyOS NEXT (`hdc`) 三端全功能远控、实时音频同传、全套硬件调试坞 | 无限跨机房 `7.5MB` `aerotest-agent` 横向扩展、**1 控 N 跨分辨率语义群控**、**电池高温/72h 满电防鼓包看门狗与智能断电 Webhook** |
| **AI MCP 与自动化** | **原生 `MCP Server` (`stdio` + HTTP)**、12px 语义录制、标准自动化回放、BYOK 自带 API Key AI 助手 | 多机矩阵大规模 `TestSuite` 并发回归、CI/CD Webhook 门禁与离线 HTML 矩阵报告、**企业内网私有大模型 (`vLLM` / `Ollama`) 集中自愈网关** |
| **安全合规与组织** | 本机环回免密直连、局域网管理员密码保护 | **动态防泄密屏幕盲水印**、**不可篡改安全操作审计日志**、**保密样机借用审批流**、企业 SSO (`OIDC` / `LDAP`)、多租户工作区隔离与 5 级细粒度 RBAC |

---

## 竞品全方位对比矩阵 (AeroTest v0.3.0 vs 主流方案)

| 核心评估维度 | **AeroTest v0.3.0** | **OpenSTF / DeviceFarmer** | **Sonic Cloud** | **传统消费级云手机** |
| :--- | :--- | :--- | :--- | :--- |
| **部署形态与外部依赖** | **单个 ~17–28MB 纯静态二进制** (`CGO_ENABLED=0`，Agent `7.5MB`)；内置 SQLite，零外部运行时依赖 | 极重（Node.js 特定版本 + RethinkDB + ZeroMQ + Protobuf + GraphicsMagick + `minicap.so`） | 较重（Java Spring Boot + MySQL + 消息中间件 + 多组件 Agent 配置） | 闭源 SaaS 或绑定专有 ARM 板卡盒子，无法轻量自主私有化 |
| **三端物理真机支持**<br>*(Android + iOS + 鸿蒙)* | **原生三端大一统**：Android + 纯 Go iOS (`usbmuxd` + `WDA`) + **HarmonyOS NEXT (`hdc` / `.hap` / `uitest` / `hilog`)** & 鸿蒙 2.0–4.2 | 仅限 Android（无原生 iOS 与 HarmonyOS NEXT 统一架构） | 支持 Android 与 iOS（缺乏纯血鸿蒙 `hdc` + `uitest` 原生统一控件树栈） | 仅虚拟化云端 ARM Android 容器，**不支持 iOS、鸿蒙物理机与海外实体 SIM 卡** |
| **原生 AI Coding MCP & 人机热接管** | **单二进制内置 MCP Server (15 Tools)** + **60fps 浏览器实时观摩与人工热接管** + **一键导出零 Token `TestCase`** | 无原生 MCP 与 AI 协同能力 | 无原生 MCP Server 与人机协同热接管闭环 | 无研发级 MCP 接口、无控件语义树与自动化沉淀 |
| **老旧机型 (Android 4.4+) 与国产 ROM 兼容** | **4+1 级编码回退阶梯 + `screencap` 保底**；MIUI/HyperOS/vivo/OPPO `SecurityException` 毫秒级热切 `adb shell input` | 依赖 `minicap`/`minitouch` 私有符号 `.so`，Android 大版本升级与定制 ROM 频繁段错误 | 车机/机顶盒/无硬编老芯片易黑屏退出 | 固定云端 AOSP 镜像，无法复现真实厂商 ROM 权限与硬件兼容性故障 |
| **流媒体背压与实时音频** | **Scrcpy 2.7 48kHz 实时音频** + **WebCodecs GPU / Pion WebRTC P2P** + **常数级内存慢消费者丢帧保护** | 仅 MJPEG 图片流（15~30Mbps/台），无音频，弱网积压易撑爆服务端内存 | H.264 视频流，无单二进制内置纯 Go Pion WebRTC P2P 热切 | 公网 WebRTC 转发，画质与带宽受云套餐限制 |
| **金融安全合规与防鼓包护机** | **`FLAG_SECURE` 自动嗅探 + 动态防泄密盲水印 + 借用审批 + 审计日志** + **电池高温/72h 满电看门狗** | 无动态盲水印、无借机审批流、无电池热管理看门狗 | 基础权限管理，缺乏金融级 `FLAG_SECURE` 合规引导与盲水印溯源闭环 | 测试包与账号需上传外部公有云，触碰金融与政企内网监管红线 |

---

## 核心专题与实战专页导航

| 专题章节 | 适合读者 | 核心内容摘要 |
| :--- | :--- | :--- |
| **[为什么选择 AeroTest？（底层架构代差）](/guide/why-aerotest)** | 技术总监 / 架构师 / QA 负责人 | 零虚拟机静态编译 vs 四大运行时叠罗汉、`context.Context` 级联清理 vs 6 跳僵尸进程、H.264 常数内存背压 vs MJPEG OOM、「探索->固化->自愈」闭环。 |
| **[AI Agent Workbench 与精密工作台 (v0.3.0)](/guide/agent-workbench)** | AI 研发 / 测试工程师 | Precision Studio 无框浅/暗双色、双模式三级入口优先级、SSE 思维时间线、中途 Steer、`WAITING_HUMAN` 60fps 接管与 2×2 多机墙。 |
| **[Agentic Harness 与零编译插件体系 (v0.3.0)](/guide/plugins-and-harness)** | 平台架构师 / QA 负责人 | `Observe→Plan→Act→Verify` 引擎、75%+ 控件树压缩、支付/验证码/死循环护栏、离线启发式规划器与 `preset-skill` / `webhook-tool` / `script-runner` 插件。 |
| **[双向灵活 MCP 接入指南](/guide/mcp-server)** | AI 研发效能 (DevEx) / 移动开发 | 复制即用的 Claude Code / Cursor / Trae / Antigravity 配置、4 档 Outbound Tool Profiles、动态 `plugin_*` 暴露与 Inbound 外部 MCP 连接器。 |
| **[企业真机实验室硬件选型 BOM 与防鼓包指南](/guide/hardware-lab-bom)** | 实验室管理员 / 研发经理 | 1~15 台桌面方案、15~50 台千元级工业 12V USB Hub 机架清单（立省 30 万定制柜）、多主机 `7.5MB` Agent 规避 xHCI 端点上限、假电池与智能断电防鼓包。 |
| **[金融与高安全 App 测试最佳实践](/guide/financial-security)** | 银行/券商/Fintech QA 与 CISO 安全团队 | SIT/UAT 关闭 `FLAG_SECURE` + 动态盲水印与审计日志合规替代、活体人脸/扫码三级测试策略、30 分钟全离线内网私有化交付与私有 vLLM/Ollama 闭环。 |
| **[快速上手 (4 种运行模式)](/guide/getting-started)** | 全体开发者 / QA | 单二进制本机直连、跨平台桌面客户端 (`AeroTest.app`/`.exe`/`.AppImage`)、Docker Compose 与异地多机房 Agent 接入。 |
| **[零 CGO 架构与全栈兼容性](/guide/architecture)** | 核心研发 / 贡献者 | 同进程零拷贝内存桥 vs 反向 WS 复用隧道、12 字节音视频帧协议、4+1 级老设备自愈阶梯、WebCodecs/MSE/WebRTC 渲染管线。 |
| **[三端真机接入指南](/guide/devices)** | 测试工程师 | Android (含小米/vivo/OPPO 权限设置)、iOS (`usbmuxd` + `WDA` 低延迟调优) 与 **HarmonyOS NEXT (`hdc` + `.hap` + `uitest`)** 实战手册。 |
| **[AI 自愈与企业测试套件](/guide/automation-ai)** | 自动化测试 / DevOps | 12px 录制、`TestSuite` 前后置编排、`${var}` 参数化与 `extractText`、弹窗守护、YAML GitOps、CI Webhook 与三级 AI 自愈。 |
| **[企业高可用与安全运维](/guide/enterprise-ha)** | SRE / 运维团队 | PostgreSQL + Redis 分布式租约锁、`docker-compose.ha.yml`、Kubernetes Helm 部署、5 级 RBAC、SSO、借用审批与盲水印审计。 |
| **[REST API 与二进制协议规范](/reference/api-protocol)** | 平台集成开发者 | 完整 `/api/v1/*` 接口目录、屏幕预览缓存 API、Webhook 触发参数及 `0x01..0x17` 二进制帧字节级报文规范。 |
