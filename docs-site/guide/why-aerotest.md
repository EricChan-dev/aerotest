# 为什么选择 AeroTest？（对比 OpenSTF / Sonic / Appium 底层架构代差）

在 AI Coding 全面普及的今天，移动研发团队真正的瓶颈早已不再是「编写页面业务代码」，而是**「物理真机环境的真实交互、人机协同接管与确定性回归验证」**。

模拟器永远无法替代厂商定制 ROM 权限差异、纯血鸿蒙 **HarmonyOS NEXT (`hdc`)**、海外当地实体 SIM 卡网络（收当地银行 OTP / USSD 支付）、金融安全键盘控件与车载/POS 非标硬件台架。然而，许多团队在建设内部真机实验室时，依然受困于十年前的开源架构遗产。

本文从系统工程底层剖析 **AeroTest** 相比 **OpenSTF**、**Sonic Cloud** 与 **单机 Appium / `uiautomator2`** 的四大架构代差。

---

## 一、零虚拟机静态编译 vs 四大运行时「叠罗汉」

### 1. 传统架构的依赖泥潭（500MB ~ 2GB+）
无论是经典的 OpenSTF 还是第二代 Java 体系平台（如 Sonic），在部署控制面与采集节点时往往需要拼装 **四大异构运行时栈**：
- **Java JVM / Spring Boot**（常驻堆内存 300~500MB+，外加消息队列或注册中心）；
- **Node.js + Appium `node_modules`**（动辄 400~800MB，锁死特定 Node 版本）；
- **外部关系型或文档数据库**（MySQL / RethinkDB + ZeroMQ + Protobuf）；
- **C/C++/Python 系统动态库**（`libimobiledevice`、`GraphicsMagick`、NDK 预编译二进制）。

一旦宿主机 macOS / Linux 升级导致 `glibc` 或动态链接库失配，采集节点便会大面积崩溃掉线，企业往往被迫雇佣 1~2 名专职测开工程师常年维护这套基础设施。

### 2. AeroTest 的单文件零依赖哲学（`~17–28MB` Server / `7.5MB` Agent）
AeroTest 从第一行代码起死守 **`CGO_ENABLED=0` 纯 Go 静态编译 + `-ldflags="-s -w"`** 架构红线：
- **零外部运行时污染**：全栈控制平面 `aerotest-server` 仅单个静态二进制（约 `17~28MB`，取决于内嵌资源），独立分布式采集节点 `aerotest-agent` 仅 **`7.5MB`**，直接复用工程师现有 Chrome / Edge / Safari 浏览器的硬件 GPU 解码器；
- **纯 Go 原生协议栈**：手写纯 Go `usbmuxd`（iOS）、ADB Smart Socket（Android）与 `hdc`（HarmonyOS NEXT）通信协议，内置纯 Go SQLite 与 `go:embed` React 19 工作台，**无需安装 Java、Node.js、MySQL 或 `libimobiledevice`，拷入内网机器 1 秒启动**；
- **平滑扩容不破轻量化基因**：需要企业级多副本高可用时，仅需传入 `--database-url postgres://...` 与 `--redis-url redis://...`（纯 Go `pgx/v5` + `go-redis/v9`），依然保持同一个零 CGO 静态二进制。

---

## 二、`context.Context` 级联生命周期 vs 6 跳跨语言僵尸进程链

### 1. 为什么传统平台拔插几次 USB 就会「端口死锁 / 孤儿进程堆积」？
在传统多层桥接架构中，工程师在网页上点击一次手机屏幕，指令往往要跨越 **5~6 跳跨语言进程链**：

```text
Web 浏览器 -> Java 网关 -> Java Agent -> Node.js Appium -> ADB Server -> 手机端 Java Server / minicap(.so)
```

- **孤儿进程失控**：任何一次 USB 线材晃动、Wi-Fi 闪断或手机重启，只要中间某一跳跨语言子进程未能收到退出信号，宿主机上就会残留僵尸 `adb forward` 端口与孤儿守护进程，导致设备明明插着却永远显示“连接超时”。
- **`minicap.so` 私有符号断代**：OpenSTF 时代依赖的 `minicap` 直接钩取 Android C++ `SurfaceComposerClient` 私有非公开符号；Android 每升级一个大版本（Android 12 -> 13 -> 14 -> 15），私有符号签名一变即触发 `SIGSEGV` 段错误黑屏。

### 2. AeroTest 单进程直通管道与毫秒级回收
AeroTest 彻底砍掉了 Node.js 中间层与 `minicap.so`：

```mermaid
flowchart LR
  Web["浏览器 WebCodecs / WebRTC"] <-->|"12-Byte 二进制帧"| Server["aerotest-server<br/>(Relay + Lease Hub)"]
  Server <-->|"零拷贝内存桥 / 反向 WS 隧道"| Agent["agentcore (7.5MB)<br/>Go context.Context 树"]
  Agent <-->|"原生 Socket / scrcpy / WDA / hdc"| Phone["Android · iOS · HarmonyOS 真机"]
```

每一路远控会话、每一个端口映射、每一条 Logcat/Hilog 流都挂载在同一个 Go `context.Context` 取消树下。当租约释放、浏览器关闭或 USB 拔出的瞬间，`ctx.Done()` 在毫秒级级联关闭所有底层 Socket、管道与协程，**零僵尸进程、零端口泄漏**。

---

## 三、H.264 硬解 + 常数内存背压丢帧 vs MJPEG 图片洪水 OOM

在 20~50 台真机并发投屏时，流媒体管线设计直接决定了服务端能否稳定运行数月不重启：

| 对比维度 | 传统 MJPEG 连续图片流方案 | **AeroTest 12 字节二进制流 + 慢消费者背压架构** |
| :--- | :--- | :--- |
| **单机网络带宽** | **15 ~ 30 Mbps / 台**（千兆局域网跑 30 台即彻底拥塞） | **1 ~ 3 Mbps / 台**（手机硬编 H.264 + 浏览器 `WebCodecs` GPU 硬解） |
| **弱网 / 切后台内存表现** | 缺乏流控背压，浏览器切后台或跨国弱网时服务端队列积压数千张 JPEG，**直接触发服务端 OOM 崩溃** | `Relay` 缓存最新 `0x01 SPS/PPS` 与 `0x08 AudioConfig`，队列满时触发 `drainStaleVideoFramesLocked` **主动淘汰过期旧帧，服务端内存恒定为 `O(1)` 常数级** |
| **切回前台追帧延迟** | 需把积压的数秒历史旧画面像快进一样播完，音画严重脱节 | 丢弃陈旧非关键帧直达最新 IDR 关键帧，**50ms 瞬间对齐实时画面与 48kHz 音频** |
| **极速 P2P 扩展** | 无（或需额外部署庞大的 C++ Janus / Mediasoup 服务器） | 单二进制内置纯 Go `pion/webrtc`，支持一键热切换 **WebRTC H.264 RTP + DataChannel** |

---

## 四、「上限拉满，下限兜底」：4 级自动降级与透明物理边界

企业实验室里既有最新的骁龙旗舰与纯血鸿蒙 Mate 70，也有 **Android 4.4~7.0 的老旧收银 POS 机、无硬件编码芯片的车机工控板、深度限制模拟点击的国产/海外定制 ROM**。

AeroTest 将高版本技术栈（Go 1.24、React 19、WebCodecs）全部收敛在宿主机与浏览器侧，**对手机端保持零新特性负担**，并内置 **4 级编码与触控自动自愈阶梯**：

1. **`Level 1`（现代主力真机）**：H.264 Baseline 60fps 硬编 + Android 11+ (`SDK >= 30`) 48kHz 双声道实时音频同传；
2. **`Level 2`（Android 5.0~10 或音频受限 ROM）**：静默剥离音频轨，回退默认硬件 H.264 视频编码器，确保视频与控制 100% 不受影响；
3. **`Level 3`（无硬编芯片的车机台架 / 机顶盒 / 工控屏）**：自动缩至 `720p` 并切入 `OMX.google.h264.encoder` / `c2.android.avc.encoder` 系统软编器；
4. **`Level 4`（Android 4.4 `SDK < 21` 或编码器全崩设备）**：永不报错退出，自动无缝降级至内置 `screencap` JPEG 流（`0x07`）+ `adb shell input` 保底出画面；当小米 MIUI/HyperOS、vivo、OPPO 抛出 `INJECT_EVENTS SecurityException` 时，**不断视频流毫秒级热切换至异步 `adb shell input` 触控通道**。

> [!NOTE]
> **对老旧设备客观物理边界的透明说明**
> AeroTest 坚持向架构师与交付团队提供诚实、可预期的物理边界，而非夸大宣传：
> - 落入 **`Level 4`（Android 4.4 远古设备）** 时，受限于系统 `screencap` 进程开销，画面帧率约为 **3 ~ 8 fps**，且 Android 4.4 原生 `input text` 不支持直接注入中文字符；
> - **iOS 12 / 13 等老款 iPhone** 因新版 Xcode 已移除旧版驱动支持，需提前安装预签名旧版 WDA `.ipa` 后交由 AeroTest 接管（AeroTest 纯 Go `usbmuxd` 通信层 100% 兼容，且内置 MJPEG 2.5s 超时自动回退 `/screenshot` 轮询自愈）；
> - **1GB RAM 远古低端机** 执行系统 `uiautomator dump` 抓取控件树耗时约 **1.5 ~ 3s**，属于设备 SoC 算力客观上限。

---

## 五、超越单机 Appium：「探索 -> 固化 -> 自愈」三位一体黄金闭环

Appium 与 `uiautomator2` 本质上是**单机脚本驱动库**，缺乏跨主机真机池租约互斥、缺乏实时流媒体视觉反馈，更无法在 AI Coding Agent 遇到短信验证码或活体刷脸卡死时让人类介入。

AeroTest 将 **60fps 实时远控 + 结构化测试套件 (`TestSuite`) + 原生 `MCP Server` / 三级 AI 自愈** 融为一体，构建了移动研发与测试的黄金业务闭环：

```mermaid
flowchart LR
  Explore["1. 探索生成态<br/>人工 12px 无阻塞语义录制<br/>或 Claude/Cursor 经 MCP 探索真机"] -->|"export_session_to_testcase<br/>一键沉淀"| Standardize["2. 标准化回归态<br/>CI Webhook 触发多机 TestSuite<br/>毫秒级 · 零 Token 成本 · 100% 确定性"]
  Standardize -->|"UI 改版导致定位破损"| Heal["3. 破损自愈态<br/>DOM 语义相似度 -> LLM 控件树<br/>-> Vision 视觉三级定位自愈"]
  Heal -->|"自动回写修复选择器"| Standardize
```

- **告别纯 AI 盲跑的高昂 Token 与慢速不确定性**：日常新功能由工程师手点录制或交由 AI Agent 通过 [原生 MCP Server](/guide/mcp-server) 探索跑通，随后**一键固化为标准 `TestCase` YAML/JSON 脚本**；
- **日常发版零 Token 极速回归**：每晚 CI 门禁并发在数十台 Android / iOS / HarmonyOS 真机上执行确定性回归并输出独立单文件 HTML 矩阵报告；
- **人机热接管兜底物理世界卡点**：AI Agent 遇到图形验证码、实体 SIM 卡短信、指纹/人脸识别时，调用 `request_human_takeover` 实时点亮控制台告警横幅，工程师在浏览器 60fps 画面中花 5 秒点完放回，AI 无缝继续后续长链路验证。

---

## 延伸阅读

- [原生 MCP Server 接入指南（Claude Code / Cursor / Trae / Antigravity 真机操控）](/guide/mcp-server)
- [企业真机实验室硬件选型与防鼓包搭建指南（千元级标准 BOM 清单）](/guide/hardware-lab-bom)
- [金融与高安全 App 测试最佳实践（`FLAG_SECURE` 盲水印替代与内网合规）](/guide/financial-security)
