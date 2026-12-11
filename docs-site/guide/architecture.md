# 零 CGO 架构与全栈兼容性工程

AeroTest 从第一行代码起就确立了严苛的工程纪律：**全程保持 `CGO_ENABLED=0` 纯 Go 静态交叉编译、100% Apache-2.0 许可证洁净依赖、对超低版本与深度魔改真机永不黑屏退出**。本章深入剖析 AeroTest v0.2.0 的底层系统架构。

---

## 一、100% Zero-CGO 纯静态单二进制设计

传统真机云测平台之所以难以安装和跨平台移植，往往是因为引入了大量 C/C++ 动态库依赖（如 `mattn/go-sqlite3`、`libimobiledevice`、`pion` C 编解码绑定、`minicap.so`）。一旦宿主机 `glibc` 版本不匹配或缺少系统头文件，部署即告失败。

AeroTest 全栈采用**纯 Go 原生实现**替代传统 CGO 组件：

| 核心子系统 | AeroTest 纯 Go 技术选型 | 架构收益 |
| :--- | :--- | :--- |
| **前端静态资源分发** | Go `embed.FS` 内嵌构建后的 React 19 SPA | 无需额外部署 Nginx 静态目录，单二进制自带完整 Web 工作台 |
| **嵌入式关系型数据库** | 纯 Go SQLite 驱动（默认开箱即用） | 无需安装外部数据库服务即可持久化设备别名、用例、套件与审计记录 |
| **企业级高可用存储与协调** | `jackc/pgx/v5` + `redis/go-redis/v9` | 零 CGO 纯网络协议栈，一行 `--database-url` 与 `--redis-url` 即可横向扩容 |
| **WebRTC 实时流媒体桥接** | 纯 Go `pion/webrtc` H.264 Annex-B RTP 引擎 | 无需 `libwebrtc` / FFmpeg 动态库，在 17MB 二进制内直接提供 P2P 媒体轨与 `RTCDataChannel` |
| **iOS 设备发现与通信** | 纯 Go Unix/TCP Socket `usbmuxd` 协议栈 + WDA HTTP/MJPEG | 彻底摆脱 `libimobiledevice` 编译地狱，Linux 与 macOS 均可原生驱动 iOS 真机 |
| **鸿蒙 NEXT 与 Android 协议** | 纯 Go ADB Smart Socket 客户端 + `hdc` 进程抽象层 | 无侵入对接 Android 4.4–15+ 与 HarmonyOS NEXT 5.0+ |

凭借这一设计，CI 流水线只需在单台 Linux Runner 上执行 `CGO_ENABLED=0 GOOS=... GOARCH=... go build`，即可在数秒内交叉编译出 Linux (`amd64`/`arm64`)、macOS (`arm64`/`amd64`) 与 Windows (`amd64`) 全平台二进制。

---

## 二、双模通信拓扑：同进程零拷贝内存桥 vs 反向 WS 复用隧道

`aerotest-server` 与采集内核 `agentcore` 之间通过统一的抽象传输接口解耦，自动适应单机与分布式两种形态：

```mermaid
flowchart TB
  subgraph ControlPlane["aerotest-server 控制平面"]
    Hub["Device & Lease Hub<br/>(Memory / Redis Coordinator)"]
    Relay["Stream Relay & Slow-Consumer Dropper<br/>(缓存 SPS/PPS + ScreenMeta + AudioConfig)"]
    WebRTC["Pion WebRTC Bridge<br/>(H.264 RTP + DataChannel)"]
  end

  subgraph LocalMode["单机模式 (--embed-agent=true)"]
    MemBridge["In-Process Zero-Copy Memory Bridge<br/>(Go Channel 直通，零 Socket 序列化开销)"]
    LocalCore["Embedded agentcore"]
    MemBridge <--> LocalCore
  end

  subgraph ClusterMode["分布式集群模式 (aerotest-agent)"]
    WSTunnel["Reverse Binary WS Tunnel<br/>(/api/v1/agent/control + /api/v1/agent/stream/{sid})"]
    RemoteCore["Remote aerotest-agent (7.3MB)"]
    WSTunnel <--> RemoteCore
  end

  Hub <--> MemBridge
  Relay <--> MemBridge
  Hub <--> WSTunnel
  Relay <--> WSTunnel
  Relay --> WebRTC
```

1. **In-Process Zero-Copy Memory Bridge（同进程零拷贝内存桥）**：
   当本地开发或单机部署启用 `--embed-agent=true` 时，`agentcore` 从 USB 读取到的 H.264 NALU、JPEG 帧与 PCM 音频采样切片直接通过进程内内存管道投递至 `Relay` 扇出器，**零回环 TCP 拷贝、零额外序列化延迟**。
2. **Reverse WS Mux Tunnel（反向 WebSocket 复用隧道）**：
   分布式 `aerotest-agent` 通过一条常驻 `/api/v1/agent/control` JSON 信令通道上报设备热插拔心跳与执行自动化指令；仅当有用户在网页上打开某台设备的远控会话时，Agent 才按需按会话建立 `/api/v1/agent/stream/{sessionId}` 二进制高速媒体流连接，会话释放即刻回收带宽。
3. **慢消费者防雪崩机制 (`Relay`)**：
   `Relay` 在内存中始终缓存当前会话最新的 `0x01 FrameVideoConfig (SPS/PPS)`、`0x04 FrameScreenMeta` 与 `0x08 FrameAudioConfig`，确保新加入或断线重连的浏览器秒级出画面与声音；当某个弱网浏览器接收队列积压时，`Relay` 自动排空过期的历史非关键视频帧与旧音频包 (`0x09`)，等待下一个 IDR 关键帧对齐，**绝不阻塞触控指令下发，也绝不拖慢同会话其他观察者**。

---

## 三、12 字节统一二进制音视频与控制协议

为了彻底消除 Base64 编码导致的 33% 带宽膨胀与 JSON 解析 GC 抖动，AeroTest 在 Agent、Server 与浏览器之间采用极简的 **12 字节固定头大端序 (`Big-Endian`) 二进制帧协议**：

```text
 0                   1                   2                   3
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|  Version (1)  |  FrameType    |          Flags (uint16)       |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                                                               |
+                     TimestampUs (uint64, μs)                  +
|                                                               |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                        Payload (N bytes...)                   |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

- **上行媒体与状态帧 (`0x01` – `0x09`)**：统一承载 H.264 `SPS/PPS` 配置帧 (`0x01`)、IDR 关键帧 (`0x02`)、P 帧 (`0x03`)、屏幕物理/编码尺寸元数据 (`0x04`)、设备剪贴板变更 (`0x05`)、RTT 心跳应答 (`0x06`)、MJPEG 帧 (`0x07`，供 iOS WDA、鸿蒙 `hdc` 与老安卓 Level 4 兜底共用)，以及 v0.2.0 新增的 **实时音频配置帧 (`0x08`)** 与 **音频采样帧 (`0x09`)**。
- **下行精准控制帧 (`0x10` – `0x17`)**：统一承载多点触控 (`0x10`)、归一化滚轮 (`0x11`)、物理按键 (`0x12`)、UTF-8 文本注入 (`0x13`)、剪贴板写入并粘贴 (`0x14`)、画质动态切换 (`0x15`)、RTT 探测 (`0x16`) 与设备快捷控制 (`0x17`，含旋转屏幕、息屏/亮屏、下拉通知栏、**音量加/减/静音**)。

完整的字节偏移定义请参阅 [REST API 与 12 字节二进制协议手册](/reference/api-protocol)。

---

## 四、4+1 级老旧机型与国产 ROM 自愈兼容阶梯

真实企业测试机房中充斥着 Android 4.4–6.0 工控机/车机、无硬件 H.264 编码器的低端机顶盒，以及开启了严格安全拦截的小米 MIUI/HyperOS、vivo OriginOS、OPPO ColorOS 真机。AeroTest 构建了业内最完备的 **全自动降级与自愈矩阵**：

### 1. 视频采集 4+1 级回退阶梯（100% 保底出画面）

```mermaid
flowchart TD
  Start["启动 Android 投屏会话"] --> CheckSDK{"SDKInt >= 21<br/>(Android 5.0+)?"}
  CheckSDK -- "是" --> L1["Level 1: Scrcpy 2.7 默认硬编 H.264 + Audio (Android 11+)"]
  L1 -- "编码器/分辨率不支持" --> L2["Level 2: 降分辨率与码率重试硬件 H.264 编码器"]
  L2 -- "硬编仍失败" --> L3["Level 3: 显式指定 OMX.google.h264.encoder 软件编码器"]
  L3 -- "软编崩溃或异常" --> L4["Level 4: 最小化兼容参数关闭音频纯视频重试"]
  CheckSDK -- "否 (Android 4.4 KitKat)" --> L5["Level 4+1 终极兜底: legacyScreencapLoop"]
  L4 -- "全部 H.264 级别均失败" --> L5
  L5 --> OutJPEG["循环 exec-out screencap 转高品质 JPEG (0x07 FrameVideoJPEG)"]
```

- **音频采集无损降级**：在 Android 11+ (`SDKInt >= 30`) 真机上默认开启 Scrcpy 2.7 音频采集 (`48000Hz, 2ch, PCM_S16LE`)；若设备 ROM 禁用了内录返回 `0x00000000` 或 Android `< 11`，仅静默关闭音频协程或无损回退纯视频，**视频与触控 100% 零中断**。
- **老款 iOS WDA 断流自愈**：当 iPhone 6s / iOS 12–15 等老设备上的 WDA MJPEG 流端口断连或不可达时，Agent 自动无缝切换至自适应节流（8–12 FPS）的 WDA `GET /screenshot` 轮询模式，持续输出 `0x07 FrameVideoJPEG`。

### 2. 国产 ROM 触控 `SecurityException` 实时自愈

在小米（MIUI / HyperOS）、vivo、OPPO 等国产机型上，若测试人员忘记手动登录厂商账号并开启「USB 调试（安全设置）」，Scrcpy 注入触控事件会抛出 `java.lang.SecurityException: Injecting input events requires the caller to have the INJECT_EVENTS permission`，导致传统平台出现「能看见画面但完全点不动」的死局。

AeroTest 在后台实时扫描设备侧 `shellLog` 输出：
- 一旦捕获 `SecurityException` 或 `INJECT_EVENTS` 拒绝关键字，**毫秒级自动置位 `touchFallback = true`** 并通过设备状态实时通知前端展示「触控兼容模式已激活」提示；
- 后续所有 `Touch`、`Scroll`、`Key` 与 `Text` 控制帧自动无缝改走异步 `adb shell input tap / swipe / keyevent` 通道执行，结合剪贴板/安全文本兜底解决中文输入乱码；
- 同时，当 `uiautomator dump` 因动态动画报 `could not get idle state` 时，自动切换 `uiautomator dump --compressed` 重试，确保动态页面也能稳定抓取控件树。

---

## 五、浏览器多引擎渲染管线与前端跨环境加固

在 Web 工作台与桌面端渲染层，AeroTest 根据当前浏览器硬件能力与网络环境动态选择最优解码与传输管线：

```mermaid
flowchart LR
  Stream["上行媒体流<br/>(Binary WS 或 WebRTC P2P)"] --> Router{"帧类型与环境探测"}
  Router -->|"H.264 + WebRTC 已开启"| RTC["原生 WebRTC Video Element<br/>(P2P 超低延迟直连)"]
  Router -->|"0x01/0x02/0x03 + 支持 WebCodecs"| WC["WebCodecs VideoDecoder<br/>(GPU 硬件解码直绘 Canvas)"]
  Router -->|"0x01/0x02/0x03 + 受限 HTTP/旧内核"| MSE["JMuxer MSE 引擎<br/>(fMP4 MediaSource 硬解兜底)"]
  Router -->|"0x07 FrameVideoJPEG"| IMG["Canvas 2D 位图渲染<br/>(iOS / HarmonyOS / 老安卓兜底)"]
  Router -->|"0x08/0x09 PCM 音频流"| Audio["WebAudio API AudioContext<br/>(实时低延迟音频播放)"]
```

此外，v0.2.0 针对企业真实办公环境完成了全方位细节加固：
- **非 HTTPS 内网 IP 剪贴板兼容**：企业常通过 `http://192.168.x.x:8080` 访问内网服务，此时浏览器禁用 `navigator.clipboard`；AeroTest `safeCopyText()` 自动回退隐藏 DOM 选区复制方案，保障控件属性、命令与 Webhook 链接一键复制 100% 可用。
- **跨浏览器触控与滚轮归一化**：修复 Firefox `WheelEvent.deltaMode` 行模式滚动步幅跳变与 Safari `touch-action: none` 橡皮筋回弹干扰。
- **Wi-Fi 闪断 10 秒无感自愈**：WebSocket 媒体流偶发网络闪断时，前端控制器在 10 秒窗口内按指数退避自动重连并立即请求最新 `SPS/PPS` 与关键帧，搭配后台切页 `<50ms` 自动追帧，长时挂机稳如磐石。
