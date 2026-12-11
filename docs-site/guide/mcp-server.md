# 原生 MCP Server 接入指南（让 Claude Code / Cursor / Trae / Antigravity 直接操控物理真机）

AI Coding Agents 可以在 1 分钟内编写出完整的移动端页面代码，但过去它们一直缺少物理世界的**「手」和「眼」**——写完代码后无法自己在真实的 Android、iPhone 或 **HarmonyOS NEXT** 手机上安装验证、抓取崩溃日志或排查多机型 UI 适配问题。

**AeroTest v0.3.0** 在同一个 `CGO_ENABLED=0` 单二进制中原生内置了**双向灵活的 Model Context Protocol (MCP) JSON-RPC 2.0** 运行时（兼容 `2024-11-05` 与 `2025-03-26` Streamable HTTP）：既可作为 **Outbound MCP Server**（支持分级 Tool Profiles 与动态插件工具暴露）供 **Claude Code、Cursor、Trae、Antigravity** 操控企业真机池，也可作为 **Inbound MCP Client** 反向挂载外部企业 MCP Server 供内置 AI Agent Harness 统一编排调用。

---

## 一、两种零依赖接入方式（复制即用）

前置条件：确保本地或内网服务器已启动 `aerotest-server`（例如本地默认监听 `http://127.0.0.1:8080`）。

### 方式 A：CLI `stdio` 模式（本地桌面 IDE 首选推荐）
`aerotest-server mcp` 子命令从 `stdin` 读取换行分隔 JSON-RPC 消息并代理转发至本地或远端 AeroTest Server（诊断日志严格输出至 `stderr`，绝不污染 `stdout`；连接远端 Server 时还会自动将本地 `install_app` / `push_file` 的 `filePath` 安全编码上传，无需共享磁盘目录）。

在 **Cursor** (`~/.cursor/mcp.json`)、**Claude Desktop / Claude Code**、**Trae** 或 **Antigravity** 的 `mcpServers` 配置中加入：

```json
{
  "mcpServers": {
    "aerotest": {
      "command": "/path/to/aerotest-server",
      "args": [
        "mcp",
        "--server",
        "http://127.0.0.1:8080",
        "--workspace",
        "default"
      ]
    }
  }
}
```

> [!TIP]
> **连接开启了密码鉴权的企业远端真机池**
> 若连接局域网或机房集中部署的 `aerotest-server`（非环回模式），只需通过 `--token` 或环境变量 `AEROTEST_API_TOKEN` 传入 JWT 访问令牌即可：
> ```json
> {
>   "mcpServers": {
>     "aerotest-lab": {
>       "command": "/usr/local/bin/aerotest-server",
>       "args": ["mcp", "--server", "http://192.168.10.20:8080", "--workspace", "ws_mobile_qa"],
>       "env": {
>         "AEROTEST_API_TOKEN": "eyJhbGciOiJIUzI1NiIs..."
>       }
>     }
>   }
> }
> ```

### 方式 B：原生 Streamable HTTP 模式（无需本地二进制，云端 Agent 直连）
如果你的 AI 客户端原生支持 **Streamable HTTP MCP**，可直接指向 AeroTest Server 的 `/api/v1/mcp` 端点，连本地 CLI 都不需要安装：

```json
{
  "mcpServers": {
    "aerotest-http": {
      "url": "http://127.0.0.1:8080/api/v1/mcp",
      "headers": {
        "X-AeroTest-Workspace": "default"
      }
    }
  }
}
```
*(若连接非本机环回 Server，请在 `headers` 中附加 `"Authorization": "Bearer <your-jwt-token>"`。)*

---

## 二、完整 15 个标准 MCP Tools 一览表

AeroTest MCP Server 严格对齐企业 5 级 RBAC 权限校验与设备借用审批策略，向 AI Agent 暴露四大类共 **15 个原子工具**：

| 分类 | Tool 名称 | 核心参数 (`arguments`) | 功能说明与设计亮点 |
| :--- | :--- | :--- | :--- |
| **设备与租约** | `list_devices` | `platform?` (`android`/`ios`/`harmonyos`), `state?` (`IDLE`/`BUSY`/`OFFLINE`) | 列出当前工作区真机列表，含电量、电池温度 `batteryTempC`、高温告警 `healthAlert`、`flagSecure` 与 `humanTakeoverReason` |
| **设备与租约** | `acquire_device_lease` | `serial` (必填), `takeover?` (bool) | 申请目标真机的独占控制租约，并自动初始化该设备的 **MCP Action Trace 操作轨迹记录器** |
| **设备与租约** | `release_device_lease` | `sessionId?`, `serial?` | 释放真机独占租约，并自动清除任何挂起的人工热接管横幅 |
| **感知与诊断** | `capture_screenshot` | `serial` (必填) | 实时抓取真机屏幕并智能缩放为大模型视觉友好的高清 JPEG（长边最大 `1080px`），返回标准 MCP `image` 内容块 + 物理分辨率元数据，同时自动刷新设备大厅缩略预览图 |
| **感知与诊断** | `dump_ui_hierarchy` | `serial` (必填), `compact?` (默认 `true`), `maxNodes?` (默认 `180`) | 跨三端统一抓取 Android (`uiautomator`)、iOS (`WDA`) 或纯血鸿蒙 (`uitest`) 控件树，自动剪枝空白布局容器，节省 75%+ LLM 上下文 Token |
| **感知与诊断** | `read_device_logs` | `serial` (必填), `lines?` (默认 `80`), `filter?`, `errorsOnly?` | 读取最新 Android `logcat` 或鸿蒙 `hilog` 日志，开启 `errorsOnly: true` 可一键精准提取 `Fatal / Exception / ANR / Crash` 堆栈 |
| **操控与交付** | `install_app` | `serial` (必填), `filePath?` 或 `fileName` + `dataBase64` | 一键安装刚编译出的 `.apk`（Android）、`.hap`/`.hsp`（HarmonyOS NEXT）或 `.ipa`（iOS）包至物理真机 |
| **操控与交付** | `launch_app` | `serial` (必填), `packageName` (必填) | 按包名 / `bundleName` / `bundleId` 冷启动或拉起目标应用，并记入操作轨迹 |
| **操控与交付** | `tap` | `serial` (必填), 支持语义选择器 (`text?` / `resourceId?` / `accessibilityId?`) 或坐标 (`x?`, `y?`) | **语义优先点击**：支持直接传控件文本/ID 精准定位点击，也支持传物理像素或 `[0..1]` 归一化坐标，自动记入操作轨迹 |
| **操控与交付** | `swipe` | `serial`, `startX`, `startY`, `endX`, `endY`, `durationMs?` | 执行上下滚动翻页或左右滑动手势（支持物理像素或 `[0..1]` 归一化坐标），自动记入操作轨迹 |
| **操控与交付** | `input_text` | `serial`, `text`, `resourceId?`, `targetText?` | 可选先按 `resourceId`/`targetText` 聚焦输入框，随后注入英文、中文或 Unicode 文本，自动记入操作轨迹 |
| **操控与交付** | `press_key` | `serial`, `key` (`HOME`/`BACK`/`ENTER`/`POWER`/`VOLUME_UP`/`VOLUME_DOWN` 等) | 发送物理按键或系统导航键事件，自动记入操作轨迹 |
| **操控与交付** | `push_file` | `serial`, `filePath?` 或 `fileName` + `dataBase64`, `targetDir?` | 将测试二维码图片、音视频素材或配置文件直传至真机下载目录 |
| **人机协同** | `request_human_takeover` | `serial` (必填), `reason` (必填), `clear?` (bool) | **呼叫人类 60fps 热接管**：在设备中心卡片与远控工作台顶栏实时闪烁高亮告警横幅，请求工程师协助完成验证码/刷脸/短信验证 |
| **标准沉淀** | `export_session_to_testcase` | `serial` (必填), `name` (必填), `projectId?`, `description?`, `steps?` | **零 Token CI 固化**：将当前 MCP 会话中 AI 跑通的操作轨迹一键保存为结构化 `TestCase` 回归用例 |

---

## 三、两大杀手级实战工作流

### 工作流 1：Human-in-the-Loop 60fps 人机热接管（解决 AI 黑盒盲跑卡死痛点）
纯命令行自动化最致命的短板是：一旦遇到**银行短信 OTP 验证码、图形滑块、指纹/3D 活体刷脸或系统级 USB 安装确认弹窗**，AI Agent 就会陷入无限重试直至失败。

在 AeroTest 中，人机协同无缝衔接：
1. AI Agent 通过 `dump_ui_hierarchy` 或 `capture_screenshot` 识别到当前停留在“请输入手机短信验证码 / 人脸核身”界面；
2. AI 自动调用 `request_human_takeover({"serial": "HM_NEXT_MATE70_001", "reason": "请协助输入尼日利亚实体卡短信 OTP 验证码以继续支付验证"})`；
3. AeroTest **设备中心卡片**与**远控工作台顶栏**立刻实时点亮醒目的紫青色脉冲提示横幅：
   `🤖 AI 请求人工热接管：请协助输入尼日利亚实体卡短信 OTP 验证码以继续支付验证`；
4. 人类工程师点击卡片一键打开浏览器 60fps 远控画面，花 5 秒输完验证码，告知 AI“已完成”；
5. AI 调用 `request_human_takeover(..., "clear": true)` 清除横幅，继续自动跑完后续订单校验与日志断言！

### 工作流 2：`export_session_to_testcase`（AI 探索一次 -> 零 Token CI 跑一万次）
每次发版都让大模型看图点手机既昂贵（消耗大量 Vision Token）又缓慢（每步推理数秒）。AeroTest 推荐以下高效范式：

```text
Prompt 示例：
"请在在线的 HarmonyOS NEXT 真机上安装 ./build/entry-default.hap，启动 com.aerotest.shop，
探索跑通『商品搜索 -> 加入购物车 -> 提交订单』全流程并确认无 Hilog 报错；
验证通过后，调用 export_session_to_testcase 将刚才的操作固化为名为『鸿蒙下单核心冒烟』的测试用例。"
```

- 在 AI 调用 `launch_app`、`tap`、`input_text`、`swipe`、`press_key` 的过程中，AeroTest 服务端在内存中自动为其构建带语义定位器（`byId` / `byText` / `byAccessibilityId` + 归一化坐标兜底）的 **MCP Action Trace**；
- 一声 `export_session_to_testcase` 即可将其持久化入库，直接加入 `TestSuite` 测试套件并挂载到 GitLab CI / GitHub Actions Webhook——**后续成千上万次每日构建回归全部走毫秒级确定性引擎执行，零 Token 消耗！**

---

## 四、v0.3.0 双向灵活 MCP（Outbound Profiles & Inbound Connectors）

### 1. Outbound MCP Tool Profiles（按需分级暴露工具集）
不同 AI 场景对设备操作权限的要求截然不同（例如排查线上日志只需只读权限，而深度实验室调试则需要 Shell 能力与自定义业务插件）。AeroTest v0.3.0 为每个工作区提供 **4 档 Outbound Tool Profile**，并支持按请求动态收窄权限：

| Profile 模式 | 包含的内置工具 | 动态 `plugin_*` 工具暴露 | 典型使用场景 |
| :--- | :--- | :--- | :--- |
| **`readonly`** | 仅 `4` 个只读感知工具（`list_devices`、`capture_screenshot`、`dump_ui_hierarchy`、`read_device_logs`） | 永不暴露 | 生产/准生产巡检 Agent、只读故障排查助手 |
| **`standard`** *(默认)* | 全部 `15` 个标准 AeroTest MCP 工具（不含 `run_device_shell`），100% 向后兼容 v0.2.0 客户端 | 当 `exposePluginTools: true` 时暴露已启用的 MCP 插件工具 | 日常 AI Coding 联调、自动化探索与用例沉淀 |
| **`full`** | 全部 `15` 个标准工具 + `run_device_shell`（共 `16` 个内置工具） | 当 `exposePluginTools: true` 时暴露 | 深度系统调试、ADB/HDC Shell 诊断 |
| **`custom`** | 严格按白名单 `allowedTools` 精确放行 | 按 `exposePluginTools` 或白名单中显式列出的 `plugin_*` 放行 | 最小权限原则（Least Privilege）安全合规场景 |

#### 按请求指定或收窄 Profile（`?profile=` 与 `X-AeroTest-MCP-Profile`）
外部客户端可在 Streamable HTTP 请求中通过查询参数或请求头按连接选择 Profile（注意：客户端只能**收窄**工作区配置的上限，无法越权提权）：

```json
{
  "mcpServers": {
    "aerotest-readonly": {
      "url": "http://127.0.0.1:8080/api/v1/mcp?profile=readonly",
      "headers": {
        "X-AeroTest-Workspace": "default",
        "X-AeroTest-MCP-Profile": "readonly"
      }
    }
  }
}
```

> [!TIP]
> 当插件清单配置了 `"exposeToMcp": true` 且工作区 Profile 启用了 `exposePluginTools` 时，插件内定义的工具会自动以 `plugin_<pluginId>__<toolName>` 命名空间动态出现在 MCP `tools/list` 中，并可被 `tools/call` 直接执行。

---

### 2. Inbound External MCP Client Connectors（挂载外部 MCP Server）
除了向外提供真机能力，AeroTest v0.3.0 自身也内置了 **MCP Client Connector Manager**，可将企业现有的外部 MCP Server（例如 Jira、GitHub、内部造数平台、数据库查询、知识库检索）挂载到工作区，供 **AI Agent Workbench / Harness** 在真机测试过程中直接联动调用：

- **支持的传输方式**：
  - **`http`（Streamable HTTP / SSE，默认推荐）**：连接企业内网或云端 HTTP MCP 服务端，内置与 Webhook 一致的 SSRF 防护与 `AEROTEST_WEBHOOK_ALLOW_PRIVATE_CIDRS` 内网白名单机制；
  - **`stdio`（受控本地子进程，安全门控）**：默认禁用（Fail-Closed），仅在受信任主机设置 `AEROTEST_ALLOW_STDIO_MCP_CONNECTORS=true` 后允许拉起本地 `stdio` MCP 服务。
- **统一命名空间防冲突**：所有外部发现的工具会自动映射为 **`ext_<connectorSlug>__<toolName>`**（例如 `ext_jira__create_issue`），与 AeroTest 内置工具及 `plugin_*` 插件工具清晰隔离。
- **在线管理与发现**：通过工作台 **MCP & Connectors** 视图或 `/api/v1/mcp/connectors` 接口即可新增连接器、一键测试连通性与刷新 `tools/list` 缓存。

---

## 延伸阅读

- [AI Agent Workbench 与精密极简工作台指南](/guide/agent-workbench)
- [Agentic Harness 引擎与零编译插件体系](/guide/plugins-and-harness)
- [为什么选择 AeroTest？（对比 OpenSTF / Sonic / Appium 底层架构代差）](/guide/why-aerotest)
- [AI 自愈与企业测试套件编排指南](/guide/automation-ai)
- [REST API 与 12 字节二进制协议参考手册](/reference/api-protocol)
