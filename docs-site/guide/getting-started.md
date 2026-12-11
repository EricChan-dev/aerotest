# 快速上手：4 种运行模式

AeroTest 采用 **「渐进式扩展 (Progressive Scaling)」** 架构设计：无论您是个人移动开发者在笔记本上调试一台手机，还是百人 QA 团队跨机房管理数百台 Android、iOS 与 HarmonyOS NEXT 真机，都使用同一套完全兼容的二进制与协议栈。

---

## 前置准备：连接您的第一台真机

在启动 AeroTest 前，请按目标设备平台完成基础 USB/网络调试授权（详细厂商调优请参阅 [三端真机接入指南](/guide/devices)）：

- **Android 真机（Android 4.4 – 15+）**：开启系统「开发者选项 → USB 调试」（小米/HyperOS 建议同时开启「USB 调试（安全设置）」，即使未开启 AeroTest 也会自动触发 Shell 触控自愈），确认终端 `adb devices` 显示 `device`。
- **HarmonyOS NEXT 纯血鸿蒙真机（HarmonyOS 5.0+）**：开启「开发者选项 → USB 调试」，安装华为 DevEco Studio 或独立命令行工具 `hdc`，确认 `hdc list targets` 可看到设备 UDID（桌面端与 Agent 会自动扫描 DevEco Studio 默认 SDK 路径，无需手动配环境变量）。
- **HarmonyOS 2.0 – 4.2 双框架真机**：开启「USB 调试」走标准 ADB 通道接入，AeroTest 会自动识别鸿蒙系统版本号并点亮鸿蒙专属徽标，同时享受 60fps Scrcpy 硬件编码投屏。
- **iOS 真机（iOS 12 – 18+）**：通过 USB 连接 macOS 或运行了 `usbmuxd` 的 Linux 主机，在手机上点击「信任此电脑」，并确保设备已启动 WebDriverAgent (`WDA`，默认端口 `8100`)。

---

## 模式一：单二进制本机直连（零配置免登录）

适合个人研发、测试工程师本机极速投屏、抓控件树、看实时 Logcat/Hilog 与录制回放用例。

### 1. 下载或编译可执行文件

您可以直接从 [GitHub Releases](https://github.com/EricChan-dev/aerotest/releases) 下载对应系统的预编译包（支持 `darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64`、`windows/amd64`），或通过源码一键静态编译：

```bash
git clone https://github.com/EricChan-dev/aerotest.git
cd aerotest
make build
```

编译完成后将产出两个零 CGO 纯静态可执行文件：
- `bin/aerotest-server`（~17 MB，含内嵌 React 19 Web 工作台、SQLite 引擎与同进程 `agentcore`）
- `bin/aerotest-agent`（~7.3 MB，纯采集节点）

### 2. 一键启动

```bash
./bin/aerotest-server
```

默认行为：
- 监听环回地址 `127.0.0.1:8080`，自动识别为 **`local` 免密直连模式**（仅本机进程可访问，既安全又免去登录步骤）。
- 自动启用同进程内嵌 `agentcore`（`--embed-agent=true`），通过内存零拷贝管道直接发现并托管本机挂载的 Android、iOS 与 HarmonyOS 真机。
- 数据自动持久化至 `~/.aerotest/data/aerotest.db`。

打开浏览器访问 `http://127.0.0.1:8080` 即可开始使用。

---

## 模式二：原生桌面客户端（三态双角色热切换）

针对不习惯命令行的测试同学，AeroTest 提供了基于 Electron 构建的原生桌面客户端：
- **macOS**：`AeroTest.app` (`.dmg` / `.zip`，支持 Apple Silicon `arm64` 与 Intel `x64`)
- **Windows**：NSIS 安装包 (`.exe` / `.zip`，内置 Windows 1080p@150% 高 DPI 窗口自适应防截断)
- **Linux**：`.AppImage` / `.deb`

### 桌面端专属加固特性

1. **全自动 `adb` / `hdc` 路径寻址**：即使系统未配置 `PATH` 环境变量，桌面端也会自动扫描 `%LOCALAPPDATA%\Android\Sdk\platform-tools`、`%LOCALAPPDATA%\Huawei\Sdk\*\toolchains`、`/Applications/DevEco-Studio.app/Contents/sdk/*/openharmony/toolchains` 等标准目录并注入 Sidecar。
2. **企业代理自动绕过**：启动时自动为本地环回流量注入 `proxyBypassRules: "<local>,127.0.0.1,localhost"`，杜绝企业内网 HTTP 代理劫持本地 WebSocket 投屏通道。
3. **Sidecar 崩溃自愈**：后台守护进程支持指数退避自动重拉起（最多 3 次连续自愈）与实时运行日志一键 AI 排障。

### 三种运行角色一键热切换

点击桌面端顶部状态栏的 **「桌面引擎 · 已就绪」** 胶囊按钮，无需重启应用即可在三种工作模式间随时切换：

| 桌面角色 | 底层监听行为 | 适用场景 |
| :--- | :--- | :--- |
| **本地极速自用 (`local`)** | 启动内嵌 `aerotest-server` 监听 `127.0.0.1` | 个人独享本机 USB 真机，免密秒开。 |
| **局域网密码共享 (`lan_share`)** | 监听 `0.0.0.0:8080` 并强制启用 JWT 密码鉴权 | 将工位上的测试样机一键生成局域网链接共享给同网段开发同事远程复现 Bug。 |
| **汇入企业集群 (`cluster_agent`)** | 切换为 `aerotest-agent` 反向连接团队中心 Server | 将个人工位或实验室 PC 上的闲置真机安全接入公司统一云测资源池。 |

---

## 模式三：Docker / Docker Compose 容器化部署

适合在团队测试服务器或 NAS 上常驻运行。

### 方式 A：macOS / Windows / Linux 桥接宿主机 ADB

由于 macOS 与 Windows 的 Docker Desktop 运行在轻量虚拟机内，无法直接透传 USB 总线，只需先在宿主机开启 ADB TCP 监听，再启动容器即可：

```bash
# 1. 在宿主机开启 ADB 跨网卡监听（端口 5037）
adb -a nodaemon server start

# 2. 一键启动 AeroTest 容器（默认连接 host.docker.internal:5037）
docker compose up -d
```

### 方式 B：Linux 裸金属服务器 USB 总线直通

在 Linux 物理机上，可将 `/dev/bus/usb` 直接挂载进容器，由容器内置工具链直接接管物理 USB 手机：

```bash
docker run -d \
  --name aerotest-server \
  --restart unless-stopped \
  --privileged \
  -p 8080:8080 \
  -v /dev/bus/usb:/dev/bus/usb \
  -v aerotest_data:/data \
  -e AEROTEST_LISTEN="0.0.0.0:8080" \
  -e AEROTEST_ADB_SERVER_ADDR="" \
  ghcr.io/ericchan-dev/aerotest:v0.2.0
```

> [!IMPORTANT]
> **非环回地址自动安全门禁**：只要 `--listen` / `AEROTEST_LISTEN` 绑定了非环回地址（如 `0.0.0.0:8080` 或局域网 IP），AeroTest 会**强制切换至 `server` 鉴权模式**。首次通过浏览器访问 `http://<server-ip>:8080` 时，系统会引导您初始化首个 `super_admin` 管理员账号与密码。

---

## 模式四：分布式多节点集群（1 台中心 Server + N 台采集 Agent）

当真机分散在不同城市办公室、屏蔽箱机柜或多台 Mac mini（挂载 iOS / 鸿蒙真机）上时，推荐采用 **控制平面与采集节点分离** 拓扑：

```mermaid
flowchart LR
  Browser["研发/QA 浏览器<br/>React 19 Web 工作台"]
  Server["中心控制平面<br/>aerotest-server (--embed-agent=false)"]
  NodeMac["Mac mini 采集节点<br/>aerotest-agent (iOS + HarmonyOS)"]
  NodeLinux["Linux 机柜采集节点<br/>aerotest-agent (32x Android USB Hub)"]
  NodeWin["Windows 专项测试机<br/>aerotest-agent (车机/鸿蒙/Android)"]

  Browser <-->|"HTTP REST + 12B Binary WS / WebRTC"| Server
  NodeMac -->|"反向 WS 控制与流隧道 (AgentToken)"| Server
  NodeLinux -->|"反向 WS 控制与流隧道 (AgentToken)"| Server
  NodeWin -->|"反向 WS 控制与流隧道 (AgentToken)"| Server
```

### 第 1 步：在中心服务器启动纯控制平面

```bash
./bin/aerotest-server \
  --listen 0.0.0.0:8080 \
  --mode server \
  --embed-agent=false \
  --agent-token "agt_prod_9f8e7d6c5b4a3210"
```

### 第 2 步：在任意挂载真机的宿主机上启动 `aerotest-agent`

`aerotest-agent` 仅需能够主动单向访问中心 Server 的 HTTP/WS 端口（**采集节点无需拥有公网 IP，也无需配置端口映射，天然穿透企业 NAT 防火墙**）：

```bash
./bin/aerotest-agent \
  --server "http://10.20.30.40:8080" \
  --token "agt_prod_9f8e7d6c5b4a3210" \
  --name "SH-Lab-MacMini-01"
```

节点连接成功后，其挂载的所有 Android、iOS 与 HarmonyOS NEXT 真机将在 1 秒内实时出现在中心工作台设备池中。

---

## 核心命令行参数与环境变量速查

### `aerotest-server` 参数表

| CLI 标志 | 对应环境变量 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `--listen` | `AEROTEST_LISTEN` | `127.0.0.1:8080` | HTTP / WebSocket 监听地址；非环回地址强制开启 `server` 鉴权模式 |
| `--mode` | `AEROTEST_MODE` | `auto` | 鉴权模式：`auto` \| `local`（仅限环回地址）\| `server`（JWT + RBAC） |
| `--embed-agent` | `AEROTEST_EMBED_AGENT` | `true` | 是否在当前 Server 进程内运行零拷贝本机设备采集节点 |
| `--data-dir` | `AEROTEST_DATA_DIR` | `~/.aerotest/data`（容器内 `/data`） | SQLite 数据库与本地持久化目录 |
| `--database-url` | `AEROTEST_DATABASE_URL` | *(空，使用 SQLite)* | 配置 `postgres://...` 时自动切换至纯 Go PostgreSQL 存储引擎 |
| `--redis-url` | `AEROTEST_REDIS_URL` | *(空，使用内存协调器)* | 配置 `redis://...` 时启用跨副本分布式租约锁与集群事件广播 |
| `--jwt-secret` | `AEROTEST_JWT_SECRET` | *(自动生成持久化)* | 多副本 HA 部署时必填的共享 JWT 签名密钥（建议 ≥32 字节） |
| `--agent-token` | `AEROTEST_AGENT_TOKEN` | *(自动生成并打印)* | 远程 `aerotest-agent` 节点接入鉴权共享 Bearer 密钥 |
| `--trusted-proxies` | `AEROTEST_TRUSTED_PROXIES` | *(空)* | 受信反向代理 CIDR 列表（如 `10.0.0.0/8,172.16.0.0/12`），用于安全解析真实客户端 IP 叠加屏幕盲水印 |
| `--adb-addr` | `AEROTEST_ADB_SERVER_ADDR` | `127.0.0.1:5037` | 内嵌 Agent 连接的 ADB Smart Socket 地址 |

### `aerotest-agent` 参数表

| CLI 标志 | 对应环境变量 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `--server` | `AEROTEST_SERVER_URL` | `ws://127.0.0.1:8080/api/v1/agent/control` | 中心 Server 地址（支持传 `http://host:port` 或完整 `ws://` URL） |
| `--token` | `AEROTEST_AGENT_TOKEN` | *(空)* | 与中心 Server `--agent-token` 一致的鉴权令牌 |
| `--id` | `AEROTEST_AGENT_ID` | `agent-<hostname>` | 采集节点唯一标识 |
| `--name` | `AEROTEST_AGENT_NAME` | `<hostname>` | 工作台展示的可读节点名称（如 `BJ-QA-Rack-02`） |
| `--adb-addr` | `AEROTEST_ADB_SERVER_ADDR` | `127.0.0.1:5037` | 节点本机或桥接的 ADB Server 地址 |
| *(环境变量)* | `AEROTEST_HDC_PATH` | *(自动寻址)* | 可选显式指定鸿蒙 `hdc` 可执行文件路径 |

---

## 下一步

- 了解 AeroTest 如何做到零 CGO 单二进制与 100% 老机型兜底：[零 CGO 架构与全栈兼容性](/guide/architecture)
- 配置 Android 国产 ROM、iOS WDA 与纯血鸿蒙真机：[三端真机接入指南](/guide/devices)
- 构建多副本 PostgreSQL + Redis + K8s 高可用集群：[企业高可用与安全运维](/guide/enterprise-ha)
