# 架构概览

如果你关心 AeroTest 为什么能做到单文件轻量运行、长时间挂机不崩且兼容老旧机型，本页简明介绍底层设计原则。

---

## 1. 单文件零依赖架构

- **纯 Go 静态编译（`CGO_ENABLED=0`）**：产出统一单文件 `aerotest` 二进制（以及用于 `Team` 副节点与 `Enterprise` 多机房机柜的轻量 `aerotest-agent`），不依赖 Java、Node.js、Python、MySQL 或 `libimobiledevice`。
- **内嵌前端与纯 Go SQLite**：Web 工作台静态资源与嵌入式数据库直接打入服务端二进制，下载即用。
- **同进程零拷贝 vs 分布式节点**：`Personal` 本机模式通过内存通道零拷贝直连本机设备（最多 5 台）；`Team` 在本机直连基础上支持扩展 1 台远端 `aerotest-agent` 副节点（最多 2 个节点、总计最多 15 台在线真机）；`Enterprise` 多机房集群支持无限分布式 `aerotest-agent` 节点通过加密 WebSocket 主动回连。

---

## 2. 低延迟流媒体与多端通道

| 平台 / 层级 | 实现机制 |
| :--- | :--- |
| **Android 音视频** | 内置硬件 H.264 视频流 + 浏览器 **WebCodecs GPU** 硬解，支持 **MSE/JMuxer** 兜底与纯 Go **WebRTC P2P** 直连 |
| **iOS 画面与控制** | 纯 Go `usbmuxd` USB 硬件复用通道 + macOS 托管 `WebDriverAgent`（MJPEG 画面与 WDA 触控/控件树） |
| **纯血鸿蒙 NEXT** | 原生对接 `hdc` 设备发现、画面流、`.hap` 安装、`uitest` 控件树与 `hilog` 实时日志 |
| **内存与延迟背压** | 有界帧队列在弱网拥塞时丢弃过期非关键帧，保证长时间远控内存平稳且不累积延迟 |

---

## 3. 4+1 级老旧机型与国产 ROM 兼容阶梯

面对老旧芯片或定制 ROM 权限限制时逐级平滑降级，尽量避免黑屏或无响应：

1. **一级**：60fps 硬件 H.264 + WebCodecs / WebRTC 硬解
2. **二级**：动态画质与码率降档（`1080p → 720p → 540p`）
3. **三级**：非 HTTPS 局域网环境自动切换 MSE/JMuxer 播放
4. **四级**：Android 4.4–6.0 老机型自动降级 `screencap` JPEG 流
5. **+1 触控自愈**：小米 / vivo / OPPO 未开安全调试权限时热切换为 ADB Shell 触控兜底
