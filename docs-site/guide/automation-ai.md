# AI 自愈与企业测试套件 (Automation & AI)

AeroTest 将传统碎片化的「单脚本录制」全面升级为 **面向 CI/CD 持续交付的企业级移动测试工程体系**，深度融合无遮挡语义录制、结构化测试套件 (`TestSuite`)、运行时动态变量提取、异常弹窗守护、跨平台 1 控 N 语义群控与多模态三级 AI 自愈引擎。

---

## 一、12px 极窄无遮挡「动作优先」语义录制

传统自动化录制工具往往强制切换到慢速「静态截图点击模式」或弹出巨大遮挡面板，操作卡顿且无法录制流畅滑动。

AeroTest 采用 **「动作优先、异步语义合成 (Action-First Semantic Synthesis)」** 架构：
1. 开启录制后，真机画面顶部仅浮现一条 **12px 高的极窄状态胶囊**，零遮挡直接以 60fps 实时操控真机；
2. 每当发生点击、长按、滑动或文本输入时，后台协程利用动作发生瞬间的 UI 控件树快照，自动提取目标节点的多维语义指纹（`SemanticTarget`）并按最优可读优先级生成定位器：
   `id` (`resource-id` / ArkUI `id`) → `accessibilityId` (`content-desc` / iOS `name`) → `text` → `xpath` → `coordinates`（归一化 `[0..1]` 百分比坐标兜底）。
3. 录制产生的关键控件可一键沉淀至项目的 **公共元素库 (`SavedElement`)**，实现「一处更新定位器，百条关联用例同步生效」。

---

## 二、企业级测试工程管理与高级步骤编排

在 `v0.2.0` 中，测试用例支持按 **模块目录 (`folder`，如 `"交易核心/收银台"`)**、**优先级 (`P0` – `P3`)** 与 **多标签 (`tags`)** 进行规模化组织，并支持一键克隆与跨用例编排。

### 1. 参数化环境变量 `${var}` 与正则提取 (`extractText`)

支持在任意测试步骤的 `selector`、`text` 或 `packageName` 中编写 `${变量名}` 动态占位符。Runner 执行时按以下优先级实时插值：

1. **运行时动态提取变量 (`extractText` 步骤)**：从真机屏幕上实时读取控件文本（可选配 `extractPattern` 正则表达式捕获子串）并写入 `saveAs` 变量名；
2. **项目级全局变量 (`Project.Variables`)**：在「工程设置」中集中维护环境配置（如 `${APP_PKG}`、`${TEST_USER}`、`${ENV_HOST}`）；
3. **系统内置上下文变量**：`${TIMESTAMP}`（当前毫秒时间戳，适合生成唯一注册手机号/昵称）与 `${DEVICE_SERIAL}`（当前执行真机序列号）。

**实战示例：提取下单页订单号并在订单详情页断言校验**
```yaml
- order: 1
  name: 提取生成的新订单编号
  type: extractText
  strategy: id
  selector: "${APP_PKG}:id/tv_order_no"
  extractPattern: "NO\\.([0-9]{10,})"
  saveAs: orderId
- order: 2
  name: 在搜索框输入提取到的订单号
  type: inputText
  strategy: id
  selector: "${APP_PKG}:id/et_search"
  text: "${orderId}"
- order: 3
  name: 断言结果列表包含该订单
  type: assertTextContains
  strategy: id
  selector: "${APP_PKG}:id/tv_result_item"
  text: "${orderId}"
```

### 2. 公共子用例嵌套复用 (`includeCase`) 与条件点击 (`ifExistsTap`)

- **`includeCase`（公共子用例嵌套）**：将「账号密码登录」「切换测试环境网关」封装为独立基础用例，其他业务用例只需插入一步 `type: includeCase`（指向 `refCaseId`）即可直接复用。Runner 内置 **有向图环检测与最大 3 层嵌套深度保护**，彻底杜绝循环引用死锁。
- **`ifExistsTap`（非确定性条件点击）**：在指定 `timeoutMs` 内若目标控件出现则点击（适合青少年模式提示、首屏开屏活动叉号），未出现则直接标记通过并继续下一步，绝不中断主流程。

### 3. 异常弹窗自动守护 (`Popup Watchers`)

真机回归测试最头疼的痛点之一是系统随时弹出的 **权限授权框、App 更新提示、红包广告弹窗**。

开启项目的 `popupWatchers` 规则后（默认内置 `允许`、`始终允许`、`仅在使用中允许`、`跳过`、`我知道了`、`以后再说`、`Allow` 等高频词条，支持自定义扩展）：
- 当某一步常规控件定位首次未命中时，Runner 自动扫描当前 UI 控件树是否命中启用中的弹窗按钮；
- 一旦命中，**自动点击消除弹窗、记录 `dismissedPopups` 审计轨迹，并立即重新抓取最新控件树继续原定测试步骤**！

---

## 三、Test Suite 测试套件、YAML GitOps 与 CI/CD Webhook

### 1. 结构化测试套件 (`Setup -> Cases -> Teardown`)

单个 **Test Suite（测试套件）** 可编排完整的端到端回归生命周期，并一次性分发至 **多台 Android、iOS 与 HarmonyOS NEXT 真机并发矩阵执行**：

```mermaid
flowchart LR
  Setup["全局前置 (SetupCase)<br/>例如：冷启动清理缓存并完成统一登录"] --> C1["业务用例 1<br/>首页搜索加购"]
  C1 --> C2["业务用例 2<br/>优惠券核销结算"]
  C2 --> C3["业务用例 N<br/>个人中心订单校验"]
  C3 --> Teardown["全局后置 (TeardownCase)<br/>例如：退出登录并停止被测包"]
```

### 2. 整套工程 YAML / JSON 导入导出 (GitOps)

点击工作台「工程设置 → 导出工程」或调用导出 API，即可将整个项目的元数据、环境变量、弹窗守护规则、公共元素库、全部用例与测试套件打包为标准的 `aerotest.project.v1` 单文件 YAML（自动脱敏抹除线上 `webhookToken`），直接纳入 Git 仓库进行版本评审与跨环境迁移：

```bash
# 导出整个自动化项目为 YAML 文件并提交 Git
curl -fsSL -H "Authorization: Bearer <JWT>" \
  "http://127.0.0.1:8080/api/v1/automation/projects/proj_default/export?format=yaml" \
  -o smoke-suite.aerotest.yaml

# 在新环境一键导入（自动重映射所有内部 ElementID / includeCase / Suite 引用并签发新 WebhookToken）
curl -fsSL -X POST -H "Authorization: Bearer <JWT>" \
  -H "Content-Type: application/yaml" \
  --data-binary @smoke-suite.aerotest.yaml \
  "http://127.0.0.1:8080/api/v1/automation/projects/import"
```

### 3. CI/CD 流水线一行 `curl` 触发与离线单文件 HTML 矩阵报告

每个测试套件均自动生成专属恒定时间防侧信道校验的 `webhookToken`。在 GitHub Actions、GitLab CI 或 Jenkins 构建完 `.apk` / `.hap` / `.ipa` 后，无需申请登录态 JWT，一行命令即可触发空闲真机集群执行冒烟回归：

```bash
# 方式 A：自动在工作区内挑选最多 4 台空闲的鸿蒙真机并发跑套件（也可通过 URL ?token= 传参）
curl -X POST "https://aerotest.internal.example.com/api/v1/webhooks/suites/suite_9a8b7c/trigger" \
  -H "X-AeroTest-Webhook-Token: whk_3f92c81a7b6e5d4c..." \
  -H "Content-Type: application/json" \
  -d '{
    "platform": "harmonyos",
    "maxDevices": 4
  }'

# 方式 B：指定固定真机序列号列表并发回归（若目标真机正在被人工远控占用，返回 409 DEVICE_BUSY 保护现场）
curl -X POST "https://aerotest.internal.example.com/api/v1/webhooks/suites/suite_9a8b7c/trigger?token=whk_3f92c81a7b6e5d4c..." \
  -H "Content-Type: application/json" \
  -d '{"deviceSerials": ["emulator-5554", "FMR0224819001234", "00008110-001A2B3C"]}'
```

执行完成后，直接访问或下载 **独立单文件可视化 HTML 聚合测试报告**：
```bash
curl -fsSL -H "Authorization: Bearer <JWT>" \
  "https://aerotest.internal.example.com/api/v1/automation/suite-runs/srun_1a2b3c/report.html" \
  -o suite-matrix-report.html
```
生成的 `.html` 报告**零外部静态资源依赖**，内嵌多机型×多用例通过率热力矩阵、单步耗时对比、弹窗自动消除统计、AI 自愈前后定位器对照以及高清 Base64 现场截图，可直接作为 CI 构建产物归档或邮件发送。

---

## 四、基于控件语义的三端「1 控 N」真机群控

传统云手机群控采用死板的「百分比坐标广播」，一旦从机屏幕长宽比不同（如折叠屏 vs 直板机）或系统字体大小不同，点击立即错位。

AeroTest 的 **1-to-N Semantic Sync（跨平台控件语义群控）** 支持将一台主机（如 Android 旗舰机）的操作，实时同步至多台异构从机（可同时包含不同分辨率的 Android、iOS 与 **HarmonyOS NEXT** 真机）：

1. 主机点击「立即购买」按钮时，引擎实时提取主机被点击节点的语义特征（文本 `立即购买`、ID 尾缀 `btn_buy`、无障碍描述等）；
2. 并行在所有从机当前 UI 控件树（Android Accessibility / iOS WDA / 鸿蒙 `uitest dumpLayout`）中检索语义匹配度最高的业务按钮并精准点击其真实中心坐标；
3. 当遇到纯 Canvas 游戏或自绘视图找不到匹配节点时，可根据用户开关（`coordinateFallback: true`）平滑回退至归一化比例坐标点击。

---

## 五、三级 AI 定位自愈与智能排障引擎

AeroTest 遵循 **「企业隐私优先 + 零密钥开箱可用」** 原则，同时支持对接公有云 OpenAI 兼容网关、企业内网私有化部署的 **Ollama / vLLM** 大模型，以及内置零外部调用的 **离线启发式专家引擎**。

### 1. 三级回放定位自愈 (3-Tier Locator Self-Healing)

当 App 前端重构修改了控件 ID 或层级导致原定位器失效时，Runner 不会立刻报错中断，而是自动依次启动三级自愈流水线：

| 自愈层级 | 核心工作机制 | 延迟与依赖 |
| :--- | :--- | :--- |
| **Tier 1 · DOM 多维语义相似度引擎** | 基于 ID 尾缀 (`ExtractResourceIDTail`)、文本编辑距离、无障碍标签、类名与归一化空间邻近度综合打分匹配 | `< 15ms` · **100% 本地零网络开销** |
| **Tier 2 · LLM 控件树结构推理** | 将脱敏压缩后的实时候选控件树与测试步骤业务意图送入配置的 LLM（如 Qwen2.5 / DeepSeek / GPT-4o）推理最佳迁移节点 | `~400ms` · 支持内网 Ollama / BYOK |
| **Tier 3 · Vision 多模态视觉坐标定位** | 当遇到 Flutter / 游戏引擎 / 无障碍树缺失场景时，自动截取当前真机高清画面送入多模态视觉大模型直接回归目标按钮视觉中心坐标 | `~900ms` · 多模态 VLM 终极兜底 |

任何通过自愈成功执行的步骤，在测试报告中均不会掩盖变更，而是以醒目的琥珀色标记为 **`HEALED`**，并详细列出「原失效选择器 → 自愈命中方式与置信度说明」，提醒研发与 QA 择机更新元素库。

### 2. 自然语言生成用例与一键 AI 根因诊断
- **自然语言生成用例 (`POST /api/v1/ai/generate-case`)**：结合当前在线真机的真实 UI 控件树上下文，输入一句「在搜索框输入蓝牙耳机，点击第一个商品并断言详情页出现加入购物车」，秒级生成完整可执行的 `TestStep` 序列。
- **失败报告与实时日志 AI 诊断**：对任意失败的 `TestRun` 或 Logcat / Hilog / Sidecar 崩溃堆栈一键输出严重等级（`CRITICAL` / `WARNING` / `INFO`）、根因归类与可执行修复建议。
