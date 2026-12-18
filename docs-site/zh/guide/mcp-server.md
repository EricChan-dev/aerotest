# CLI、MCP 与双栖 Skill 接入指南

AeroTest v1.3.0 通过三套统一接口，将外部 AI 编程工具（**Cursor、Claude Code、OpenAI Codex、Trae、Antigravity**）与 CI 流水线无缝接入 Android、iOS 及 HarmonyOS NEXT 真机池：

1. **三档安全门禁 Mobile MCP Server**：内置 **34 个** 真机与 WebView CDP 工具，支持 Streamable HTTP 直连与 `aerotest mcp` stdio 模式，并支持反向挂载外部 MCP 服务。
2. **统一 `aerotest --json` CLI**：面向自动化脚本与具备 Shell 能力的 Agent。
3. **内外部双栖 `SKILL.md` 技能库**：同一份 Markdown 技能规范在外部 AI 编程工具与内部 AI 总控台无损互通。

---

## 60 秒快速上手（Cursor / Claude Code / Antigravity）

保持本机 `aerotest up` 运行并插上真机，**60 秒**完成 Mobile MCP 接入：

### 第 1 步：写入 MCP 配置（一行命令或直接复制 JSON）

**一键自动配置（推荐，自动备份原配置）**：

```bash
aerotest mcp install --client cursor
aerotest mcp install --client claude-code
aerotest mcp install --client antigravity
```

**或直接复制 JSON 配置到你的 AI 客户端**：

- **Streamable HTTP 模式（推荐，零代理，适用于 Cursor / Antigravity / 通用 HTTP MCP 客户端）**：

```json
{
  "mcpServers": {
    "aerotest": {
      "url": "http://127.0.0.1:8080/api/v1/mcp"
    }
  }
}
```

- **本地 `stdio` 模式（适用于 Claude Code / 通用 stdio MCP 客户端）**：

```json
{
  "mcpServers": {
    "aerotest": {
      "command": "aerotest",
      "args": ["mcp"]
    }
  }
}
```

### 第 2 步：安装双栖技能（可选，但强烈推荐）

```bash
aerotest skill install --target cursor        # 或 claude-code / antigravity / codex / trae
```

### 第 3 步：直接用自然语言跑通 3 步真机闭环

在 AI 编程助手中直接下达指令，例如 *「把刚编好的 APK 装到真机上，跑一遍登录和下单页并检查有没有报错」*，Agent 会自动按最佳实践执行：

1. **装包启动**：调用 `install_app` + `launch_app` 安装并打开 `.apk` / `.ipa` / `.hap`；
2. **读真实控件树 / 截图**：优先调用 `dump_ui_hierarchy` 获取极简按钮编号（`#E1`、`#E2`）与 `snapshotId` 防弹窗误触护栏（仅在视觉校验时按需调用 `capture_screenshot`）；
3. **点测修 Bug 与取证**：通过 `tap` / `input_text` / `batch_actions` 复现业务路径，遇到异常调用 `read_device_logs` 与 `capture_bug_triage_pack` 拉回日志与抓包取证包，修复代码后立即重测。

![内外部双栖技能库](/screenshots/06-skills-library.png)

---

## 1. 统一 `aerotest --json` 命令行

单文件 `aerotest` 二进制将所有真机查询、控件操作与回归能力统一暴露为结构化 `--json` 输出：

```bash
# 查询在线的 Android / iOS / HarmonyOS NEXT 真机列表
aerotest devices --json

# 一键体检本机 USB 驱动、工具链与服务健康状态
aerotest doctor --json

# 获取带极简按钮编号与画面变更校验的实时控件树
aerotest ui-tree <serial> --json

# 在 CI 流水线中执行声明式 YAML 用例并输出 JUnit 报告
aerotest run ./tests/checkout-smoke.yaml --wait --junit ./reports/junit.xml

# 查看内置与工作区自定义的双栖 Skill 列表
aerotest skill list --json
```

---

## 2. 外部 `SKILL.md` 一键安装指南

无需手写冗长的系统提示词，一条命令即可将官方 `aerotest-cli-mcp` 主技能（或任意巡检技能）安装到你的 AI 编程工具：

```bash
# 一键安装到 Cursor / Claude Code / Codex / Trae / Antigravity
aerotest skill install --target cursor
aerotest skill install --target claude-code
aerotest skill install --target codex
aerotest skill install --target trae
aerotest skill install --target antigravity

# 安装指定的双栖 QA 巡检模板
aerotest skill install pre-release-multi-persona-patrol
aerotest skill install first-screen-popup-cleaner
```

公开仓 [`skills/`](https://github.com/yingshuaichen/aerotest/tree/main/skills) 中的每一份双栖 `SKILL.md` 均支持双向复用：
- **对外赋能 AI 编程工具**：自动教会 Cursor、Claude Code、Codex、Trae、Antigravity 等 Agent 使用极简按钮编号精准控机、防弹窗误触护栏、`--json` CLI、MCP 权限档位与三态门禁（`passed / failed / not_tested`），实现写完代码直接操作真机验证。
- **对内沉淀团队测试流程**：在 AeroTest 工作台内一键 `fork` 派生团队专属业务测试流程与发版巡检模板，支持工作区隔离、`secret: true` 密码参数自动脱敏（`***REDACTED***`），以及无损导入导出（`POST /api/v1/skills/import-md`、`GET /api/v1/skills/{id}/export-md`）。

---

## 3. 一条命令接入 AI IDE（MCP）

保持 `aerotest up` 运行，执行以下命令自动写入 MCP 配置：

```bash
# 自动定位配置文件、安全备份并注册 AeroTest MCP
aerotest mcp install --client cursor
aerotest mcp install --client claude-code
aerotest mcp install --client claude-desktop
aerotest mcp install --client trae
aerotest mcp install --client antigravity

# 仅预览变更不落盘，或一键卸载
aerotest mcp install --client cursor --dry-run
aerotest mcp install --client cursor --uninstall
```

::: tip Streamable HTTP 直连（无需本地代理）
支持 Streamable HTTP 的客户端可直接连接端点：
`http://127.0.0.1:8080/api/v1/mcp?profile=standard`
:::

---

## 4. MCP 三档安全门禁与 5 级角色权限

### MCP 三档权限门禁（`?profile=`）

在 **扩展 → 双向 MCP 网关（`⌘6`）** 或请求参数 `?profile=` 中按需控制工具开放范围：

| 权限档位 | 开放内置工具数 | 适用场景 |
| :--- | :--- | :--- |
| **`readonly`** | **12 个只读工具** *（查设备、截图、控件树、日志、性能、抓包列表、取证包、WebView 列表/DOM/脱敏存储、视觉基线比对、巡检列表）* | 排障分析助手、只读巡检 |
| **`standard`** *（默认）* | **32 个标准工具** *（完整原生与 WebView 交互、装包、抓包、弱网、Mock、视觉比对、触发巡检、批量动作、人工接管与导出用例）* | 日常 AI 编程自测与回归验证 |
| **`full`** | **34 个完整工具** *（`standard` + `run_device_shell` + `webview_cdp_command`）* | 需要执行 ADB / HDC Shell 与原生 CDP 指令的深度诊断 |
| **`custom`** | 自定义白名单 | 严格最小权限合规环境 |

### 5 级角色权限治理（`Enterprise`）

在企业多用户部署中，MCP Token 与 CLI 会话叠加 **5 级 RBAC 角色权限** 约束：

| 角色等级 | 权限范围 |
| :--- | :--- |
| **`viewer`** | 只读查看测试报告、设备状态与 `readonly` 档位 MCP 工具 |
| **`tester`** | 真机远控、诊断实验室、用例编排与 `standard` 档位 MCP 执行 |
| **`developer`** | 深度调试、WebView CDP、接口 Mock 与 CI/CLI 联调 |
| **`operator`** | 机柜设备运维、温控/PDU 护机策略、Cron 巡检与 `full` 档位 MCP |
| **`admin`** | 工作区与 SSO 治理、5 级 RBAC 授权、许可证管理与全量审计日志 |

---

## 5. 内置 MCP 工具分组一览

| 分组 | 工具名称 | 作用 |
| :--- | :--- | :--- |
| **设备与租约** | `list_devices`、`acquire_device_lease`、`release_device_lease` | 列出真机状态、申请/释放 4 态独占控机锁 |
| **感知与取证** | `capture_screenshot`、`dump_ui_hierarchy`、`read_device_logs`、**`capture_bug_triage_pack`** | 截屏、获取带极简编号的实时控件树、查日志与脱敏取证包 |
| **诊断实验室** | `get_device_performance`、`list_network_requests`、`control_network_capture`、`set_network_throttle`、`upsert_network_mock` | 读性能曲线、启停抓包、切出海弱网与注入接口 Mock |
| **交互与批量** | `install_app`、`launch_app`、`tap`、`swipe`、`input_text`、`press_key`、**`batch_actions`**、`push_file` | 装包（`.apk`/`.ipa`/`.hap`）、按按钮编号精准点击或单次批量执行 1–20 步动作 |
| **WebView / H5 CDP** | `list_webviews`、`webview_get_dom`、`webview_inspect_storage`、`webview_click`、`webview_fill`、`webview_navigate`、`webview_eval` | 跨 Android / iOS / 纯血鸿蒙检视与操控混合 H5 页面 |
| **视觉与定时巡检** | `compare_visual_baseline`、`list_scheduled_patrols`、`trigger_scheduled_patrol` | 比对视觉回归基线并生成热力图；查询或立即触发定时 Cron 巡检 |
| **接管与沉淀** | `request_human_takeover`、`export_session_to_testcase` | 遇验证码呼叫人工 60fps 接管；将操作记录一键固化为 YAML 用例 |
| **高权限（`full`）** | `run_device_shell`、`webview_cdp_command` | 限时限流 ADB / HDC Shell 命令与原生 Chrome DevTools Protocol 透传 |

### 反向挂载外部 MCP 服务（`ext_<slug>__<tool>`）
在 **扩展 → 双向 MCP 网关（`⌘6`）** 添加企业内部 HTTP 或本地 MCP 连接器后，内置 AI 总控台可在操作真机的同时自动查询测试账号或创建缺陷单。
