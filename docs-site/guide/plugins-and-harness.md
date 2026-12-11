# Agentic Harness 引擎与零编译插件体系

为了让移动端 AI Agent 真正具备**生产级可靠性、可控成本与企业内网安全性**，**AeroTest v0.3.0** 在同一个 `CGO_ENABLED=0` 单二进制中原生内置了 **AeroTest Agentic Harness** 执行闭环引擎与 **零编译声明式插件体系（Zero-Compile Plugins）**。

---

## 一、AeroTest Agentic Harness 架构

AeroTest Harness 是一个面向物理真机优化的状态机驱动执行引擎，每一轮迭代严格遵循 **`Observe -> Plan -> Act -> Verify`** 四阶段闭环：

```text
+------------------------------------------------------------------------+
|                     AeroTest Agentic Harness Loop                      |
|                                                                        |
|  1. Observe : 抓取压缩语义控件树 (Compact UI Tree) + 可选视觉帧 + 状态  |
|       ↓                                                                |
|  2. Plan    : LLM Planner (OpenAI/Anthropic/vLLM/Ollama)               |
|               或零配置离线启发式 Planner (Heuristic Fallback)           |
|       ↓                                                                |
|  3. Guard   : 支付/系统破坏高危护栏 + 验证码/刷脸检测 + 死循环熔断      |
|       ↓                                                                |
|  4. Act     : 执行内置真机工具 / plugin_* 插件工具 / ext_* 外部 MCP 工具 |
|       ↓                                                                |
|  5. Verify  : 校验动作回执、屏幕变化与异常日志，通过 SSE 实时推送时间线 |
+------------------------------------------------------------------------+
```

### 1. UI 控件树语义压缩（Semantic Compression）
原始 Android `uiautomator`、iOS `WDA` 与 HarmonyOS NEXT `uitest` 布局树常包含数百个嵌套空容器，直接喂给大模型会迅速撑爆上下文并推高延迟。Harness 内置的 **UI Tree Compressor** 会自动执行：
- 剪枝不可见、无文本、无 `contentDesc` 且不可交互的纯布局包装节点；
- 为每个可交互控件分配紧凑数字索引（`[1]`, `[2]`, ...）与归一化中心坐标，**平均节省 75%+ LLM Input Token**；
- 结合系统安全区与可见性过滤，显著提升小参数本地模型（如内网 `vLLM` / `Ollama`）的点选准确率。

### 2. 三重生产级安全护栏（Guardrails）
所有 Agent 动作在真正落到物理手机之前，都会经过确定性护栏校验：

| 护栏类型 | 触发条件 | 默认行为 |
| :--- | :--- | :--- |
| **人机验证 / 生物识别护栏** | 控件树出现 `拖动滑块`、`滑动验证`、`图形验证码`、`人脸识别`、`刷脸验证`、`captcha`、`Face ID` 等关键词 | 自动挂起进入 `WAITING_HUMAN`，点亮 60fps 人工热接管横幅 |
| **高危支付与系统破坏护栏** | 目标控件命中 `确认支付`、`立即付款`、`确认转账`、`恢复出厂设置`、`Pay Now`、`Factory Reset`，或试图卸载 `com.android.*` / `com.apple.*` / `com.ohos.*` 系统包 | **强制拦截**并转入 `WAITING_HUMAN`，要求人类工程师确认或手动执行 |
| **死循环熔断（Loop Breaker）** | 连续 `3` 步执行完全相同的无效动作且页面状态无实质推进 | 主动跳出盲目重试，提示人工纠偏（`Steer`）或终止，防止无限烧 Token |

### 3. LLM 与零配置离线启发式双规划器（Offline Heuristic Fallback）
- **在线 / 内网 LLM Planner**：支持 OpenAI 兼容协议（OpenAI、DeepSeek、Qwen、企业内网 `vLLM` / `Ollama`），按工作区配置独立 API Base URL 与模型名称；
- **零配置离线启发式 Fallback**：当未配置任何大模型 API Key 或处于纯离线验证环境时，Harness 不会报错瘫痪，而是自动降级为确定性启发式规划器（自动识别权限授权弹窗、文本匹配点击、启动应用与滚动探索），确保开箱即用与 CI 集成测试零外部依赖。

---

## 二、零编译插件体系（Zero-Compile Pluggable Plugins）

无需重新编译 Go 二进制、无需重启服务！AeroTest 支持两种方式挂载插件：
1. **目录热加载**：将插件清单放至 `plugins/<plugin-id>/plugin.json` 或 `plugin.yaml`（可通过环境变量 `AEROTEST_PLUGINS_DIR` 指定目录，默认自动扫描当前工作目录下的 `plugins/`）；
2. **Web 工作台热管理**：通过 **Plugins** 页面或 REST API（`/api/v1/plugins`）在线热安装、启用/停用、卸载与一键热重载（`POST /api/v1/plugins/reload`）。

### 支持的三种插件类型（`kind`）

#### 1. `preset-skill`（预设技能与组合步骤包 · 零风险默认启用）
最适合 QA 团队沉淀标准化测试套路与业务提示词。一个 JSON/YAML 清单即可同时提供：
- **`systemPromptSnippet`**：自动注入 Agent Harness 系统提示词的领域规范；
- **`presets`**：直接出现在 AI Agent Workbench 中的一键预设任务卡片；
- **`tools`（`compositeSteps`）**：将多步确定性动作（如 `stopApp` -> `launchApp` -> `waitMs`）封装为一个可复用工具 `plugin_<pluginId>__<toolName>`，可选通过 `exposeToMcp: true` 同步暴露给外部 MCP 客户端。

官方内置示例见 `plugins/official-qa-presets/plugin.json`（包含「发版首屏深度体检」、「首次启动权限弹窗清扫」与 `relaunch_and_wait` 组合工具）。

```json
{
  "id": "qa-smoke-pack",
  "name": "发版首屏冒烟与异常巡检包",
  "version": "0.3.0",
  "kind": "preset-skill",
  "enabled": true,
  "exposeToMcp": true,
  "systemPromptSnippet": "优先清扫系统权限弹窗并检查首屏核心导航可见性。",
  "presets": [
    {
      "id": "release-first-screen-check",
      "title": "发版首屏深度体检",
      "prompt": "启动目标应用，清扫首次权限弹窗并校验首屏渲染完整且无崩溃。",
      "category": "smoke",
      "suggestedMaxSteps": 12
    }
  ]
}
```

#### 2. `webhook-tool`（企业 HTTP Webhook 工具 · HMAC-SHA256 + SSRF 防护）
将企业内部系统（如发单造数平台、测试账号池、风控白名单开关、飞书/钉钉/企业微信通知、Jira 提单）封装为 Agent 可调用的 `plugin_*` 工具：
- **签名防篡改**：配置 `hmacSecret` 后，AeroTest 自动计算并附加 `X-AeroTest-Signature`（`HMAC-SHA256`）请求头，便于内部接收端严格验签；
- **内置 SSRF 纵深防护**：
  - 始终**无条件拦截**云元数据与链路本地地址（`169.254.0.0/16`、`fe80::/10`、阿里云 `100.100.100.200`、`0.0.0.0`、组播地址）；
  - 默认拦截环回、RFC1918 内网与 CGNAT 网段；若需访问企业内网造数接口，请显式配置白名单环境变量：
    ```bash
    export AEROTEST_WEBHOOK_ALLOW_PRIVATE_CIDRS="10.0.0.0/8,192.168.10.0/24"
    ```

#### 3. `script-runner`（受控本地脚本工具 · 默认关闭的安全门控）
面向高级研发与硬件实验室场景（例如调用本地 RF 衰减器脚本、特定加密签名 CLI 或离线数据校验脚本）：
- **默认禁用（Fail-Closed）**：未显式开启时，系统拒绝执行任何 `script-runner` 插件；
- 仅在受信任的专用主机上通过环境变量显式开启：
  ```bash
  export AEROTEST_ALLOW_SCRIPT_PLUGINS=true
  ```
- 所有脚本输出均受最大字节上限（`1 MiB`）与执行超时约束，防止失控子进程拖垮宿主机。

---

## 延伸阅读

- [AI Agent Workbench 与精密极简工作台指南](/guide/agent-workbench)
- [双向灵活 MCP 指南（Outbound Profiles & Inbound Connectors）](/guide/mcp-server)
- [金融与高安全 App 测试最佳实践](/guide/financial-security)
