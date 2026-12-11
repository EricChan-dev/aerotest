---
layout: home

hero:
  name: "AeroTest"
  text: "零依赖三端真机云测与 AI 自动化工作台"
  tagline: "单个 ~17MB 纯静态二进制，原生统一 Android · iOS · HarmonyOS NEXT 真机远控、实时音频同传、跨平台语义群控、企业级 Test Suite 编排与 PostgreSQL + Redis 高可用集群。"
  actions:
    - theme: brand
      text: 30 秒快速上手 →
      link: /guide/getting-started
    - theme: alt
      text: 架构与兼容性设计
      link: /guide/architecture
    - theme: alt
      text: API 与二进制协议
      link: /reference/api-protocol
    - theme: alt
      text: GitHub 仓库
      link: https://github.com/EricChan-dev/aerotest

features:
  - icon: ⚡
    title: ~17MB 单文件零依赖开箱即用
    details: 100% CGO_ENABLED=0 纯 Go 静态编译，内嵌 React 19 工作台、纯 Go SQLite 与同进程零拷贝采集桥，无需安装 Java、Node.js、MySQL 或 RethinkDB。
  - icon: 📱
    title: Android · iOS · 纯血鸿蒙三端统一
    details: 原生驱动 Android ADB + Scrcpy 2.7、纯 Go iOS usbmuxd + WDA，以及 HarmonyOS NEXT hdc (.hap 安装 / uitest 控件树 / Hilog) 与鸿蒙 2.0–4.2 双栈识别。
  - icon: 🔊
    title: 音画同传与 WebCodecs / WebRTC 极速远控
    details: 统一 12 字节二进制帧协议 (0x01..0x17)，支持 WebCodecs GPU 硬解、Scrcpy 2.7 48kHz 实时音频同传、纯 Go Pion WebRTC P2P 热切换与 512MiB 文件拖拽直传。
  - icon: 🛡️
    title: 4+1 级老旧机型与国产 ROM 自愈兼容
    details: 内置 Android 4.4+ screencap JPEG 终极兜底、小米/vivo/OPPO 模拟点击 SecurityException 自动回退、老款 iOS WDA 截图自愈及非 HTTPS 内网与高 DPI 小屏适配。
  - icon: 🤖
    title: 企业级 Test Suite 与三级 AI 定位自愈
    details: 12px 零遮挡语义录制，支持 Setup -> Cases -> Teardown 套件编排、${var} 变量提取、弹窗自动守护、1 控 N 跨平台语义群控、YAML GitOps 与 CI Webhook 独立 HTML 矩阵报告。
  - icon: 🏢
    title: 纯 Go PostgreSQL + Redis 多副本高可用
    details: 按需一行参数无缝升级多副本无状态集群，内置 Redis Lua 原子设备租约锁、K8s Helm Chart、5 级 RBAC、OIDC/LDAP SSO、借用审批与屏幕盲水印审计。
---

## 一行命令秒级启动

无需繁琐数据库建表与微服务编排，插上 USB 真机即可在本机、容器或桌面客户端立即开启云测工作台：

```bash
# 方式 1：单文件二进制本机零配置启动（默认监听 http://127.0.0.1:8080 免密直连）
./bin/aerotest-server

# 方式 2：Docker 容器一键启动（数据自动持久化至 /data/aerotest.db）
docker run -d --name aerotest -p 8080:8080 -v aerotest_data:/data ghcr.io/ericchan-dev/aerotest:v0.2.0

# 方式 3：企业级 PostgreSQL + Redis 双副本高可用集群一键拉起
docker compose -f docker-compose.ha.yml up -d
```

---

## 竞品全方位对比矩阵 (AeroTest v0.2.0 vs 主流方案)

移动研发与 QA 团队在建设私有真机实验室时，往往面临「老牌开源方案依赖重、断代停更」或「商业云手机封闭昂贵、无测试工程能力」的两难选择。以下是 **AeroTest v0.2.0** 与主流开源平台及传统消费级云手机的真实技术对比：

| 核心评估维度 | **AeroTest v0.2.0** | **OpenSTF / DeviceFarmer** | **Sonic Cloud** | **传统消费级云手机 (如云帅云手机等)** |
| :--- | :--- | :--- | :--- | :--- |
| **部署形态与外部依赖** | **单个 ~17MB 纯静态二进制** (`CGO_ENABLED=0`)；默认内置 SQLite + 内存协调器，零外部运行时依赖 | 极重（需 Node.js 特定版本 + RethinkDB + ZeroMQ + Protobuf + GraphicsMagick + ADB） | 较重（需 Java Spring Boot + MySQL + RabbitMQ/Eureka 或多组件 Agent 配置） | 闭源商业 SaaS 或绑定专有 ARM 板卡盒子，不支持轻量自主单机部署 |
| **三端物理真机支持**<br>*(Android + iOS + 鸿蒙)* | **原生三端大一统**：Android + 纯 Go iOS (`usbmuxd` + `WDA`) + **HarmonyOS NEXT (`hdc` / `.hap` / `uitest` / `hilog`)** & 鸿蒙 2.0–4.2 | 仅限 Android（无原生 iOS 与 HarmonyOS NEXT 统一架构） | 支持 Android 与 iOS（依赖外部驱动桥接，无原生纯血鸿蒙 `hdc` 统一控件树栈） | 仅限虚拟化 Android（云端 ARM 容器），**不支持 iOS 与 HarmonyOS 物理真机** |
| **老旧机型 (Android 4.4+) 与国产 ROM 触控兼容** | **4+1 级编码回退阶梯 + `screencap` 保底**；实时检测 MIUI/HyperOS/vivo/OPPO `SecurityException` 自动无感切流 `adb shell input` | 高度依赖 `minicap`/`minitouch` NDK `.so` 预编译二进制，新系统与深度定制国产 ROM 极易失效 | 依赖 Scrcpy / Android APK Agent 权限授予，车机/机顶盒/无硬编老设备易黑屏报错 | 固定云端定制 AOSP 镜像，无法复现真实物理机厂商 ROM 兼容性与权限弹窗问题 |
| **实时音频同传 & 投屏延迟** | **Scrcpy 2.7 48kHz 双声道实时音频 (`0x08`/`0x09`)** + **WebCodecs GPU 硬解 / JMuxer MSE / Pion WebRTC P2P**（局域网 `<35ms`） | 仅 MJPEG 连续截图流，无音频同传，CPU 与带宽开销高 | H.264 / Scrcpy 视频流（音频需额外组件或受限，无内置单二进制 Pion WebRTC P2P 热切） | WebRTC 云端推流（主攻挂机/游戏场景，公网转发延迟与画质受套餐带宽限制） |
| **1 控 N 跨平台群控能力** | **控件语义级「1 控 N」同步**：优先按 `id / text / accessibilityId` 跨分辨率、跨 Android/iOS/鸿蒙对齐同一业务控件，可选归一化坐标兜底 | 无原生跨分辨率语义群控（仅第三方改造版支持同分辨率纯坐标映射） | 仅支持基础同平台远控，缺乏跨 Android / iOS / 鸿蒙异构控件语义实时同步 | **纯绝对/百分比坐标同步**（面向游戏工作室挂机设计，异构分辨率或弹窗偏移即点歪） |
| **AI 自愈 & 测试工程编排** | **12px 无遮挡语义录制** + **Test Suite (`Setup/Cases/Teardown`)** + `${var}` 正则提取 + 弹窗自动守护 + **三级 AI 定位自愈** + **YAML GitOps & CI Webhook HTML 矩阵报告** | 无内置 UI 自动化编排与 AI 自愈（需自行外接 Appium / Airtest 脚本） | 内置可视化步骤编排与测试套件，但缺乏 BYOK/Ollama 多模态三级定位自愈与离线单文件 YAML GitOps 闭环 | 无研发级 UI 控件树检查器、无测试套件编排、无 CI/CD Webhook 与断言测试报告 |
| **企业级高可用与安全合规** | **纯 Go `pgx/v5` PostgreSQL + `go-redis/v9` Lua 原子分布式租约锁**、`docker-compose.ha.yml`、**K8s Helm Chart**、5 级 RBAC、OIDC/LDAP、借用审批与屏幕盲水印 | 单点 RethinkDB 架构，缺乏现代多租户工作区、审批流与防泄密动态盲水印 | 支持分布式集群与基础权限管理，但缺少单二进制零侵入平滑演进能力 | 闭源黑盒托管，企业测试包与用户数据需上传第三方公有云，难以满足金融/政企内网合规 |
| **开源许可证** | **100% Apache-2.0**（商业友好，零传染性 AGPL 依赖） | Apache-2.0（主仓库长期处于维护停滞状态） | LGPL / 社区维护演进放缓 | 专有闭源商业授权（按设备路数/时长持续付费） |

---

## 全栈技术版图与文档导航

| 专题章节 | 适合读者 | 核心内容摘要 |
| :--- | :--- | :--- |
| **[快速上手 (4 种运行模式)](/guide/getting-started)** | 全体开发者 / QA | 单二进制本机直连、跨平台桌面客户端 (`AeroTest.app`/`.exe`/`.AppImage`)、Docker Compose 与异地多机房 Agent 接入。 |
| **[零 CGO 架构与全栈兼容性](/guide/architecture)** | 架构师 / 核心研发 | 同进程零拷贝内存桥 vs 反向 WS 复用隧道、12 字节音视频帧协议、4+1 级老设备自愈阶梯、WebCodecs/MSE/WebRTC 渲染管线。 |
| **[三端真机接入指南](/guide/devices)** | 测试工程师 / 实验室管理员 | Android (含小米/vivo/OPPO 权限设置)、iOS (`usbmuxd` + `WDA` + `DDI`) 与 **HarmonyOS NEXT (`hdc` + `.hap` + `uitest`)** 实战手册。 |
| **[AI 自愈与企业测试套件](/guide/automation-ai)** | 自动化测试 / DevOps | 12px 录制、`TestSuite` 前后置编排、`${var}` 参数化与 `extractText`、弹窗守护、YAML GitOps、CI Webhook 与三级 AI 自愈。 |
| **[企业高可用与安全运维](/guide/enterprise-ha)** | SRE / 企业安全团队 | PostgreSQL + Redis 分布式租约锁、`docker-compose.ha.yml`、Kubernetes Helm 部署、5 级 RBAC、SSO、借用审批与盲水印审计。 |
| **[REST API 与二进制协议规范](/reference/api-protocol)** | 平台集成 / 插件开发者 | 完整 `/api/v1/*` 接口目录、Webhook 免密触发参数，以及 `0x01..0x09` / `0x10..0x17` 字节级大端序报文规范。 |
