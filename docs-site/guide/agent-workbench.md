# AI Agent Workbench 与精密极简工作台（Precision Studio）

**AeroTest v0.3.0** 将传统的「远程真机池控制后台」升级为面向 AI 移动工程时代的 **AI-Native 精密极简工作台（Precision Studio）**。从打开浏览器的第一秒起，您既可以直接在统一的分屏画布中向物理真机下达自然语言测试任务，也可以一键切换至经典真机集群与套件管理模式，实现**「AI 自动探索 -> 60fps 人工热接管 -> 一键固化零 Token 回归用例」**的无缝工程闭环。

---

## 一、精密极简无框视觉体系（Precision Studio）

告别厚重卡片嵌套与高饱和炫光面板，AeroTest v0.3.0 采用 **Paper Light（精密浅纸白）** 作为默认主题，并支持顶栏一键切换 **Matte Graphite Dark（哑光石墨暗色）**：

| 视觉要素 | 设计规范与工程价值 |
| :--- | :--- |
| **Paper Light 默认浅色** | 画布 `#FAFAFA` / 面板 `#FFFFFF` / 精密 `1px` 发丝线 `#E4E4E7` / 克制主色 `#18181B`（Zinc-900）与唯一品牌强调色 `#2563EB`（Blue-600），在实验室高亮环境与长时间代码对照下零视觉疲劳 |
| **Matte Graphite 暗色** | 哑光石墨深色基底与低眩光分割线，一键无缝切换并自动持久化至本地偏好 |
| **无框单屏骨架** | 左侧 `44px` 图标活动栏（Activity Rail）+ 无冗余顶栏 + 底部 `24px` 精密状态栏（实时展示节点延迟、活动设备与当前模式），将超过 **92% 的可视面积**留给真机 60fps 画布与 Agent 思维流 |
| **`⌘K / Ctrl+K` 全局命令面板** | 毫秒级模糊检索并直达任意物理设备、AI 预设技能、测试用例、插件管理、主题切换或模式切换，全键盘驱动不离手 |

---

## 二、双模式架构与三级默认入口优先级

AeroTest 同时服务两类核心场景：**AI Agent 驱动的探索验证**与**企业级真机矩阵运维**。v0.3.0 原生内置「双模式」工作流，您可以随时在左侧 `44px` Activity Rail 顶部的模式切换器或 `⌘K` 中零刷新热切换：

1. **AI Agent Workbench（AI 智能工作台）**：左侧为指令输入、预设技能（Presets）与实时 SSE 执行时间线；右侧为真机 60fps 实时画面（支持单机精调与 `2×2` 多机协同墙）。
2. **Classic Device Cloud（经典设备云与测试工程）**：完整保留设备大厅实时缩略图墙、三端硬件调试坞、12px 语义录制器、`TestSuite` 套件编排、企业 RBAC 与安全审计视图。

### 三级默认入口解析优先级

团队管理员可以为不同工作区配置默认进入模式，同时尊重每位工程师的个人习惯。AeroTest 严格按以下 **3 级优先级** 决定登录后的首屏视图：

```text
1. 个人本地偏好 (localStorage: aerotest_entry_mode_override)  [最高优先级]
        ↓ 未设置时回退
2. 工作区级配置 (Workspace.defaultEntryMode: "workbench" | "classic")
        ↓ 未设置时回退
3. 全局内置默认值 ("workbench")                                [兜底默认]
```

> [!TIP]
> 在 **Settings -> Workspace** 中，工作区管理员可将 `defaultEntryMode` 设为 `workbench` 或 `classic`；个人用户也可随时在偏好设置中锁定自己的默认入口或选择「跟随工作区设置」。

---

## 三、AI Agent Workbench 核心实战工作流

### 1. 预设技能（Presets）与自然语言任务启动
在 Workbench 左侧输入框中，您可以直接输入自然语言目标（例如：*「冷启动商城 App，关闭首次权限弹窗，搜索无线耳机并验证商品详情页渲染正常且无崩溃日志」*），或一键选用来自插件体系的 **Preset Skill**（如官方内置的「发版首屏深度体检」、「首次启动权限弹窗清扫」）：

- 选中一台或多台在线 Android / iOS / HarmonyOS NEXT 真机；
- 可选指定 `maxSteps`（默认 `15`，最大 `100`）与目标应用包名；
- 点击 **Run** 后，后端 `POST /api/v1/agent/runs` 自动申请设备租约并启动 **AeroTest Agentic Harness**，通过 **Server-Sent Events (`GET /api/v1/agent/runs/{id}/events`)** 毫秒级推送每一步的 `Observe -> Plan -> Act -> Verify` 思维、工具调用参数、耗时与断言结果。

### 2. 实时中途纠偏（Mid-Run `Steer`）
无需中止任务重头再来！当您在右侧 60fps 画面中发现 Agent 走偏或想临时补充约束条件时，可直接在底部输入框发送 **Steer 指令**（`POST /api/v1/agent/runs/{id}/steer`）：

- 示例：*「不要点广告横幅，直接点右上角跳过按钮，然后改用测试账号 13800138000 登录」*；
- Steer 指令会在下一个 Planner 决策循环顶部高优先级注入上下文，立即修正 Agent 的后续动作轨迹。

### 3. `WAITING_HUMAN` 60fps 人机热接管（Human-in-the-Loop）
当 Agent 遇到 **图形滑块验证码、银行短信 OTP、人脸识别 / FaceID**，或触发 **支付/系统卸载高危安全护栏** 时，Run 会自动暂停进入 `WAITING_HUMAN` 状态：

1. 左侧时间线与右侧画布顶栏同步点亮 **「等待人工接管」** 提示并给出具体原因；
2. 工程师直接在右侧 **60fps 真机画面** 上用鼠标/键盘完成滑块、输入验证码或确认系统弹窗（全程保持同一设备租约，无需重新拉流）；
3. 操作完成后点击 **Resume（交回 Agent 继续）**（`POST /api/v1/agent/runs/{id}/resume`），Agent 会立即重新抓取最新屏幕与控件树并继续执行剩余目标。

### 4. 单机 `60fps` 聚焦 vs `2×2` 多机协同监控墙
Workbench 右侧真机舞台支持两种视图一键切换：
- **单机 `60fps` 精调视图**：全尺寸呈现当前主控真机的 H.264 / WebRTC 实时流，附带硬件按键快捷条、控件高亮与即时人工接管交互；
- **`2×2` 多机并发墙**：同时观测最多 4 台不同系统/分辨率真机（例如 Android + iOS + HarmonyOS NEXT 混合队列）的实时执行进度与运行状态徽章，点击任意网格即可放大聚焦接管。

### 5. 一键固化为零 Token 回归用例（Export to `TestCase`）
AI 探索跑通业务闭环后，点击时间线顶部的 **Export to TestCase**（`POST /api/v1/agent/runs/{id}/export-testcase`）：

- 系统自动将本次 Run 中所有验证成功的 `launchApp`、`tap`、`swipe`、`inputText`、`pressKey` 步骤提取为带语义定位器（`byId` / `byText` / `byAccessibilityId` + 归一化坐标兜底）的结构化 `TestCase`；
- 固化后的用例直接纳入您的项目目录与 `TestSuite` 测试套件——**此后每日千次 CI/CD 回归全部由确定性引擎毫秒级执行，彻底告别高昂的 Vision Token 账单！**

---

## 延伸阅读

- [Agentic Harness 引擎与零编译插件体系](/guide/plugins-and-harness)
- [双向灵活 MCP 接入指南（Tool Profiles 与外部 MCP 连接器）](/guide/mcp-server)
- [AI 自愈与企业级测试套件编排](/guide/automation-ai)
