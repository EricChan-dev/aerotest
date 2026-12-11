# REST API 与 12 字节二进制协议参考手册

本手册完整收录 AeroTest v0.2.0 的 HTTP REST / WebSocket 接口规范与底层 12 字节大端序 (`Big-Endian`) 二进制音视频控制帧协议定义，方便您将 AeroTest 深度集成至内部效能平台、CI/CD 流水线或自定义客户端。

---

## 一、认证机制与请求约定

1. **基础路径**：所有 API 均挂载在 `/api/v1` 前缀下，请求与响应体默认采用 `application/json; charset=utf-8`。
2. **三种鉴权通道**：
   - **`local` 环回免密模式**：当 `aerotest-server` 仅监听 `127.0.0.1` / `localhost` / `::1` 且 `--mode` 为 `auto` 或 `local` 时，所有 API 自动赋予本地管理员上下文，免传 Token。
   - **`server` JWT Bearer 模式**：非环回模式下，通过 `POST /api/v1/auth/login`（或 SSO 登录）获取 JWT，后续 HTTP 请求携带请求头 `Authorization: Bearer <jwt>`（支持通过请求头 `X-AeroTest-Workspace: <wsId>` 或查询参数 `?workspaceId=<wsId>` 切换当前多租户工作区上下文）。
   - **浏览器 WebSocket 一次性票据 (`ws-ticket`)**：由于浏览器原生 `new WebSocket(url)` 无法自定义 `Authorization` 头，前端可先调用 `POST /api/v1/auth/ws-ticket` 换取短效一次性 `ticket`，再通过 `?ticket=<ticket>` 建立安全 WebSocket 连接。
   - **CI Webhook 专属密钥**：`POST /api/v1/webhooks/suites/{id}/trigger` 免 JWT，使用套件专属 `X-AeroTest-Webhook-Token` 请求头或 `?token=` 查询参数完成恒定时间鉴权。

---

## 二、完整 HTTP REST 与 WebSocket 接口目录

### 1. 系统探针、认证与热更新运维

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `GET` | `/api/v1/health` | 存活与就绪探针，返回 `ok`、`version`、`mode`、`storageDriver` (`sqlite`/`postgres`)、`coordinatorDriver` (`memory`/`redis`) |
| `GET` | `/api/v1/auth/mode` | 查询当前实例鉴权状态响应（`mode`: `"loopback"` / `"password"`，`setupRequired`，`authenticated`） |
| `POST` | `/api/v1/auth/setup` | `server` 模式首次启动时初始化首个 `super_admin` 账号密码 |
| `POST` | `/api/v1/auth/login` | 账号密码登录并签发 JWT |
| `POST` | `/api/v1/auth/logout` | 退出当前登录会话 |
| `POST` | `/api/v1/auth/ws-ticket` | 签发浏览器 WebSocket 一次性短效鉴权票据 |
| `GET` | `/api/v1/events` | **[WebSocket]** 订阅工作区实时设备热插拔、租约占用变更与集群状态事件流 |
| `GET` | `/api/v1/system/update/status` | 查看当前组件版本与在线热更新状态 |
| `POST` | `/api/v1/system/update/check` | 检查远程受信清单可用更新（强制 SHA-256 摘要校验） |
| `POST` | `/api/v1/system/update/apply` | 下载校验并应用组件热更新 |
| `GET` | `/api/v1/diagnostics/bundle.zip` | 一键导出自动脱敏（抹除密码/JWT/Token/DSN 凭据）的系统诊断压缩包 |

### 2. 三端真机管理、文件直传与研发调试坞

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `GET` | `/api/v1/devices` | 列出当前工作区在线/离线真机快照（含 `platform`、`osVersion`、`touchFallback`、`lease` 等） |
| `PATCH` | `/api/v1/devices/{serial}` | 修改设备自定义别名 (`{"alias": "鸿蒙 Mate60 测试机"}`) |
| `POST` | `/api/v1/devices/{serial}/files` | **`multipart/form-data` 文件直传**（表单字段 `file`，可选 `targetDir` 参数，最大 `512 MiB`；支持 Android `/sdcard/Download` 与鸿蒙 NEXT `/data/local/tmp/Download`） |
| `GET` | `/api/v1/devices/{serial}/apps` | 枚举已安装应用列表（Android `pm` / iOS / 鸿蒙 NEXT `bm dump -a`） |
| `POST` | `/api/v1/devices/{serial}/apps/install` | 上传并安装应用包（原生支持 Android **`.apk`** 与 HarmonyOS NEXT **`.hap`**） |
| `POST` | `/api/v1/devices/{serial}/apps/{pkg}/launch` | 一键启动指定包名应用（鸿蒙自动拉起 `EntryAbility`） |
| `POST` | `/api/v1/devices/{serial}/apps/{pkg}/stop` | 强行停止指定应用进程 |
| `DELETE` | `/api/v1/devices/{serial}/apps/{pkg}` | 卸载指定应用包 |
| `GET` | `/api/v1/devices/{serial}/ui-hierarchy` | 实时抓取统一标准化 `UINode` 控件树（Android Accessibility / iOS WDA / 鸿蒙 `uitest dumpLayout`） |
| `GET` | `/api/v1/devices/{serial}/logcat` | **[WebSocket]** 实时流式日志（Android `logcat` / 鸿蒙 NEXT **`hilog`**） |
| `POST` | `/api/v1/devices/{serial}/logcat/clear` | 清空设备端日志缓冲区 |
| `GET` | `/api/v1/devices/{serial}/shell` | **[WebSocket]** 交互式终端会话（Android `adb shell` / 鸿蒙 NEXT **`hdc shell`**） |
| `GET` | `/api/v1/devices/{serial}/webviews` | 探测设备内活跃的 Android WebView DevTools 套接字或 iOS WebKit 调试靶点 |
| `POST` | `/api/v1/devices/{serial}/webviews/eval` | 在目标混合应用 H5 页面上下文中远程求值 JavaScript 表达式 |
| `GET` | `/api/v1/devices/{serial}/webview/cdp` | **[WebSocket]** 标准 Chrome DevTools Protocol (`CDP`) 双向调试代理隧道 |
| `POST` | `/api/v1/devices/{serial}/ios/wda` | 配置或切换 iOS 设备对应的 WebDriverAgent 服务地址 |
| `GET` / `POST` | `/api/v1/devices/{serial}/ios/ddi` | 查询或挂载校验 iOS Developer Disk Image (`DDI`) |

### 3. 独占远控会话、二进制音视频流与 WebRTC P2P

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `POST` | `/api/v1/sessions` | 申请设备独占远控租约（参数：`serial`, `qualityPreset`: `"fluent"\|"hd"\|"original"`, `takeover`: `bool`） |
| `DELETE` | `/api/v1/sessions/{sessionId}` | 主动释放远控会话租约（同 `POST /api/v1/sessions/{sessionId}/release`） |
| `GET` | `/api/v1/sessions/{sessionId}/stream` | **[Binary WebSocket]** 收发 12 字节二进制音视频与触控控制帧（见第三节字节规范） |
| `POST` | `/api/v1/sessions/{sessionId}/webrtc/offer` | 提交浏览器 SDP Offer 协商纯 Go `pion/webrtc` H.264 RTP 媒体轨 + `RTCDataChannel` P2P 直连 |
| `GET` | `/api/v1/agent/control` | **[Agent 内部 WS]** 分布式 `aerotest-agent` 反向注册与控制信令复用通道 |
| `GET` | `/api/v1/agent/stream/{sessionId}` | **[Agent 内部 WS]** 分布式 `aerotest-agent` 按需建立的二进制音视频上行通道 |

### 4. 测试工程、Test Suite 套件、CI Webhook 与 1 控 N 群控

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `GET` / `POST` | `/api/v1/automation/projects` | 查询或创建自动化测试项目（支持配置 `variables` 字典与 `popupWatchers` 规则） |
| `GET` / `PUT` / `DELETE` | `/api/v1/automation/projects/{id}` | 读取、更新（含环境变量、弹窗守护、归档状态）或删除测试项目 |
| `GET` | `/api/v1/automation/projects/{id}/export` | 导出完整项目 `ProjectBundle`（支持 `?format=yaml` 或 `?format=json`） |
| `POST` | `/api/v1/automation/projects/import` | 导入 YAML 或 JSON `ProjectBundle`（自动重新生成内部 ID 并重映射所有引用） |
| `GET` / `POST` / `DELETE` | `/api/v1/elements` (`/api/v1/elements/{id}`) | 公共 UI 元素库增删改查 |
| `GET` / `POST` | `/api/v1/test-cases` | 查询或创建自动化测试用例（支持 `folder`、`priority`、`tags` 及 `extractText`/`ifExistsTap`/`includeCase` 步骤） |
| `GET` / `PUT` / `DELETE` | `/api/v1/test-cases/{id}` | 查询、更新或删除单条测试用例 |
| `POST` | `/api/v1/test-cases/{id}/clone` | 一键深度克隆测试用例 |
| `POST` | `/api/v1/test-cases/{id}/run` | 在指定一台或多台真机上并发执行单条用例 |
| `GET` | `/api/v1/test-runs` (`/api/v1/test-runs/{id}`) | 查询单用例执行历史、逐步耗时、提取变量、消除弹窗记录与截图 |
| `GET` / `POST` | `/api/v1/automation/suites` | 查询或创建测试套件 (`setupCaseId`, `caseIds`, `teardownCaseId`) |
| `GET` / `PUT` / `DELETE` | `/api/v1/automation/suites/{id}` | 查看（含专属 `webhookToken`）、更新或删除测试套件 |
| `POST` | `/api/v1/automation/suites/{id}/run` | 在多台跨平台真机上并发执行完整测试套件 (`{"deviceSerials": [...]}`) |
| `GET` | `/api/v1/automation/suite-runs` (`/{id}`) | 查询测试套件批量运行聚合状态与通过率统计 |
| `GET` | `/api/v1/automation/suite-runs/{id}/report.html` | **导出独立单文件可视化离线 HTML 多机矩阵测试报告** |
| `POST` | `/api/v1/webhooks/suites/{id}/trigger` | **CI/CD 免 JWT 触发接口**：校验 `X-AeroTest-Webhook-Token` 头或 `?token=`，支持传 `deviceSerials` 或按 `platform` + `maxDevices` 自动调度空闲真机 |
| `GET` / `POST` / `DELETE` | `/api/v1/sync-groups` (`/{id}`) | 创建或销毁「1 控 N」跨平台控件语义同步群控组 |
| `POST` | `/api/v1/sync-groups/{id}/dispatch` | 将主机语义动作实时分发至群控组内所有异构从机 |

### 5. AI 智能引擎与企业安全治理 (EE)

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `GET` / `PUT` | `/api/v1/ai/config` | 查询或配置 AI 模型网关（OpenAI 兼容 / Ollama / 离线启发式引擎，API Key 自动脱敏） |
| `POST` | `/api/v1/ai/generate-case` | 输入自然语言测试意图 + 在线真机序列号，结合实时控件树自动生成测试步骤 |
| `POST` | `/api/v1/test-runs/{id}/ai-analyze` | 对失败或触发自愈的测试运行记录进行 AI 根因剖析 |
| `POST` | `/api/v1/ai/diagnose-logs` | 对 Logcat / Hilog / 系统异常堆栈进行 AI 智能故障诊断 |
| `GET` / `POST` | `/api/v1/ee/workspaces` | 列出或创建企业多租户隔离工作区 |
| `GET` / `POST` / `DELETE` | `/api/v1/ee/workspaces/{id}/members` (`/{userId}`) | 管理工作区成员与 5 级 RBAC 角色授权 |
| `GET` / `PUT` / `POST` | `/api/v1/ee/sso/config` (`/api/v1/ee/sso/login`) | 配置 OIDC / LDAP 单点登录策略与执行 SSO 登录 |
| `GET` / `POST` | `/api/v1/ee/approvals` (`/{id}/review`, `/policy`) | 设备借用申请提交、管理员审批放行与强制审批门禁开关配置 |
| `GET` / `PUT` | `/api/v1/ee/watermark` | 查询或配置远控画面防泄密动态盲水印策略 |
| `GET` | `/api/v1/ee/audit-logs` | 检索不可篡改安全审计日志 |
| `GET` / `PUT` | `/api/v1/ee/billing/usage` (`/api/v1/ee/billing/plan`) | 查看工作区并发路数、设备分钟数、AI Credits 消耗看板与调整套餐等级 |

---

## 三、12 字节二进制帧协议规范 (Wire Protocol v1)

在 `/api/v1/sessions/{sessionId}/stream` WebSocket 二进制消息（以及 WebRTC `RTCDataChannel`）中，每一帧均以固定 **12 字节大端序 (`Big-Endian`) 帧头** 起始，紧随变长或定长 `Payload`：

### 1. 通用 12 字节帧头布局

| 字节偏移 | 字段名称 | 数据类型 | 说明 |
| :--- | :--- | :--- | :--- |
| `0` | `Version` | `uint8` | 协议版本号，当前固定为 `0x01` |
| `1` | `FrameType` | `uint8` | 帧类型枚举：上行 `0x01..0x09`，下行 `0x10..0x17` |
| `2..3` | `Flags` | `uint16` (BE) | 按帧类型复用的紧凑标志位（如屏幕旋转角、触控动作 `Action`、按键动作、目标帧率或设备命令枚举） |
| `4..11` | `TimestampUs` | `uint64` (BE) | 微秒级时间戳（采集 PTS 或客户端事件单调时钟 μs） |
| `12..N` | `Payload` | `[]byte` | 帧负载字节流（长度由 WebSocket Binary Frame 边界自然界定） |

---

### 2. 上行帧定义 (`Agent -> Server -> Browser`, `0x01` – `0x09`)

| `FrameType` | 常量标识 | `Flags` 含义 | `Payload` 字节结构与含义 |
| :--- | :--- | :--- | :--- |
| **`0x01`** | `FrameVideoConfig` | `0` | H.264 Annex-B `SPS/PPS` 解码器配置字节流（`Relay` 常驻缓存最新一帧供新观众秒开） |
| **`0x02`** | `FrameVideoKeyframe` | `0` | H.264 Annex-B **IDR 关键帧** NALU 数据 |
| **`0x03`** | `FrameVideoPFrame` | `0` | H.264 Annex-B 非关键预测帧 (`P-Frame`) NALU 数据 |
| **`0x04`** | `FrameScreenMeta` | `Rotation` (`0`/`90`/`180`/`270`) | **定长 8 字节**：`CodedWidth(u16)` + `CodedHeight(u16)` + `PhysicalWidth(u16)` + `PhysicalHeight(u16)` |
| **`0x05`** | `FrameClipboardEvent` | `0` | 设备端剪贴板变更后的 UTF-8 文本字节流 |
| **`0x06`** | `FramePong` | `0` | **0 字节负载**；`TimestampUs` 原样回显客户端 `0x16 FramePing` 发送的时间戳用于计算精确 RTT |
| **`0x07`** | `FrameVideoJPEG` | `0` | 完整单帧 JPEG 图像字节流（用于 iOS WDA、**HarmonyOS NEXT `hdc`** 与老安卓 Level 4 `screencap` 兜底） |
| **`0x08`** | `FrameAudioConfig` | `0` | **定长 8 字节**（v0.2.0 新增）：`SampleRate(u32, 默认 48000)` + `Channels(u16, 默认 2)` + `Codec(u16: 1=PCM_S16LE, 2=OPUS)` |
| **`0x09`** | `FrameAudioPacket` | `0` | **实时音频采样帧**（v0.2.0 新增）：原始 `PCM_S16LE` 交错双声道采样或 Opus 帧字节流 |

---

### 3. 下行控制帧定义 (`Browser -> Server -> Agent`, `0x10` – `0x17`)

| `FrameType` | 常量标识 | `Flags` 含义 | `Payload` 字节结构与含义 |
| :--- | :--- | :--- | :--- |
| **`0x10`** | `FrameTouchEvent` | `TouchAction` (`0`=Down, `1`=Up, `2`=Move, `3`=Cancel) | **定长 14 字节**：`PointerID(u32)` + `X(u16)` + `Y(u16)` + `ScreenWidth(u16)` + `ScreenHeight(u16)` + `Pressure(u16, 0..65535)` |
| **`0x11`** | `FrameScrollEvent` | `0` | **定长 16 字节**：`X(u16)` + `Y(u16)` + `ScreenWidth(u16)` + `ScreenHeight(u16)` + `HScroll(i32)` + `VScroll(i32)` |
| **`0x12`** | `FrameKeyEvent` | `KeyAction` (`0`=Down, `1`=Up, `2`=Click) | **定长 8 字节**：`KeyCode(u32)`（Android 标准键码，iOS/鸿蒙端自动映射对应系统键） + `MetaState(u32)` |
| **`0x13`** | `FrameTextInject` | `0` | 待直接注入焦点输入框的 UTF-8 文本字节流 |
| **`0x14`** | `FrameSetClipboard` | `1`=写入并立即触发粘贴, `0`=仅写入剪贴板 | 待写入真机系统剪贴板的 UTF-8 文本字节流 |
| **`0x15`** | `FrameSetQuality` | `MaxFPS` (`uint16`, 如 `30` / `60`) | **定长 6 字节**：`MaxSize(u16, 长边最大像素)` + `BitRate(u32, bps 码率)` |
| **`0x16`** | `FramePing` | `0` | **0 字节负载**；客户端定时发送用于测量端到端链路延迟 |
| **`0x17`** | `FrameDeviceCommand` | `DeviceCommandType` (`1..7`，见下表) | **0 字节负载**；通过 `Flags` 下发设备级快捷控制指令 |

#### `0x17 FrameDeviceCommand` 指令枚举 (`Flags` 值)

| `Flags` 数值 | 常量名称 | 动作说明 |
| :--- | :--- | :--- |
| `1` | `DeviceCmdRotate` | 一键切换真机横竖屏方向 |
| `2` | `DeviceCmdScreenPowerOff` | 关闭真机物理屏幕背光（保持投屏省电运行） |
| `3` | `DeviceCmdScreenPowerOn` | 点亮唤醒真机物理屏幕 |
| `4` | `DeviceCmdExpandNotifications` | 下拉展开系统通知栏 |
| `5` | `DeviceCmdVolumeUp` | *(v0.2.0 新增)* 调高设备媒体/系统音量 (`VOLUME_UP`) |
| `6` | `DeviceCmdVolumeDown` | *(v0.2.0 新增)* 调低设备媒体/系统音量 (`VOLUME_DOWN`) |
| `7` | `DeviceCmdVolumeMute` | *(v0.2.0 新增)* 设备静音切换 (`VOLUME_MUTE`) |
