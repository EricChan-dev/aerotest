# 插件 SDK 与系统无缝嵌入

AeroTest v1.3.0 遵循 **Core-Closed, Ecosystem-Open** 理念，依托开放生态重点提供三项核心扩展能力：

1. **UI 扩展插件（第 3 栏沙箱槽）**：开放轻量 MIT TypeScript 插件 SDK，团队 10 分钟即可开发并在工作台第 3 栏挂载专属面板（多语种文案走查、测试造数、环境切流、埋点校验等）；
2. **持续演进的机型与场景共建**：通过 MIT 开源生态汇集社区插件、行业巡检技能模板以及持续演进的机型/ROM 兼容规则包，让平台能力与设备适配随社区持续生长；
3. **系统无缝嵌入（整站与单页无框模式）**：将真机实时画面、工作台或测试报告安全嵌入企业研发门户、CI 看板与缺陷工单系统。

![第 3 栏沙箱插件扩展槽](/screenshots/05-plugin-sandbox.png)

---

## 1. TypeScript 插件 SDK（`plugin-runtime.d.ts` 与 `plugin-client.ts`）

公开仓 [`sdk/`](https://github.com/yingshuaichen/aerotest/tree/main/sdk) 提供零外部依赖的 MIT 开源 TypeScript SDK，专用于构建第 3 栏隔离沙箱插件：

- [`sdk/plugin-runtime.d.ts`](https://github.com/yingshuaichen/aerotest/blob/main/sdk/plugin-runtime.d.ts) — 完整的 `aerotest-plugin-v1` 宿主通信协议类型定义，涵盖实时控件快照（按钮编号与页面状态快照）、设备上下文与安全 RPC 方法。
- [`sdk/plugin-client.ts`](https://github.com/yingshuaichen/aerotest/blob/main/sdk/plugin-client.ts) — 零依赖的 `createAeroTestPluginClient(pluginId, options)` 封装，基于 `window.parent.postMessage` 通信。

```ts
import { createAeroTestPluginClient } from "./sdk/plugin-client";

const client = createAeroTestPluginClient("i18n-inspector");

// 1. 与 AeroTest 宿主完成握手并获取初始化上下文
const init = await client.ready();
console.log("当前设备:", init.device?.serial, "主题模式:", init.theme);

// 2. 订阅真机切换与控件拾取事件
client.onDeviceChange((device) => {
  console.log("活跃设备切换:", device?.serial);
});

client.onNodeSelect(({ snapshotId, node }) => {
  if (node) {
    console.log("选中控件:", node.handle, node.text, "快照:", snapshotId);
  }
});

// 3. 通过宿主 RPC 获取实时控件快照
const snapshot = await client.getUISnapshot();
console.log("当前控件总数:", snapshot.nodes.length);
```

### 官方开源插件矩阵（10 款 · MIT）

公开仓 [`plugins/`](https://github.com/yingshuaichen/aerotest/tree/main/plugins) 提供 **10 款**零构建、双主题、开箱即用的官方实战兼容与质量插件，涵盖兼容性修复与走查、质量与网络诊断及生态规则共建：

#### 兼容性修复与走查（6 款）

| 插件目录 | 名称 | 核心能力与适用场景 |
| :--- | :--- | :--- |
| **[`rom-compat-doctor`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/rom-compat-doctor)** | 国产 ROM 兼容自检与一键修复台 | 按真机 `brand`/`platform`/`osVersion` 自动匹配小米 HyperOS/MIUI、华为 EMUI、荣耀 MagicOS、OPPO ColorOS、vivo OriginOS、HarmonyOS NEXT 与 iOS 17–26 兼容档案，扫描并一键放行阻塞弹窗 |
| **[`popup-guard`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/popup-guard)** | 首屏与系统弹窗清理助手 | 抓取真机 UI 树并自动识别系统权限、应用安装、隐私协议与开屏广告弹窗按钮，支持单项/一键清理及复制规则草稿 JSON |
| **[`foldable-dpi-guard`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/foldable-dpi-guard)** | 折叠屏 / 异形屏 / 大字号布局走查器 | 基于屏幕分辨率与实时 UI 树坐标，检出越界裁切、刘海/灵动岛安全区侵入、底部手势导航条遮挡及大字号/窄容器文本挤压，支持画布高亮定位与一键复制 Markdown |
| **[`ios-harmony-bridge-helper`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/ios-harmony-bridge-helper)** | iOS / 鸿蒙三端兼容与定位适配助手 | 自动识别 Android / iOS / HarmonyOS NEXT，审计可交互元素定位稳定性（推荐 `accessibilityId`/`resourceId`、标出脆弱 XPath），内置 iOS 17–26 与 HarmonyOS `hdc` 一键排障命令 |
| **[`deeplink-scheme-runner`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/deeplink-scheme-runner)** | 三端 DeepLink / 路由兼容验证器 | 通过 `storage:plugin` 持久化团队常用 DeepLink / Universal Link 路由清单，按三端生成标准唤起命令，对比跳转前后前台包名与页面快照并一键导出验证表 |
| **[`perf-thermal-guard`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/perf-thermal-guard)** | 真机状态与长跑兼容性预警台 | 展示真机平台、系统版本、分辨率形态与健康状态，提供供电温控、防休眠、DPI 档位与安全输入法关闭等长跑/并发自检清单并一键导出基线 Markdown |

#### 质量与网络诊断（3 款）

| 插件目录 | 名称 | 核心能力与适用场景 |
| :--- | :--- | :--- |
| **[`i18n-inspector`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/i18n-inspector)** | 多语种文案与截断走查 | 审计当前真机 UI 树文本节点，识别未翻译裸露 Key、多语种膨胀溢出与窄容器截断风险，支持一键复制走查报告 |
| **[`a11y-touch-auditor`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/a11y-touch-auditor)** | 无障碍与触控热区走查 | 审计可点击控件热区过小（`< 44px` 逻辑像素）、缺失无障碍标签、热区重叠与视图层级过深问题，支持按级别筛选并导出 Markdown/JSON 报告 |
| **[`api-error-radar`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/api-error-radar)** | 接口异常与慢请求雷达 | 实时读取真机抓包记录，高亮筛选 `4xx/5xx` 错误与超阈值慢请求（默认 `1500ms` 可调），一键复制单条 cURL 或 Markdown 异常汇总缺陷单 |

#### 生态与规则共建（1 款）

| 插件目录 | 名称 | 核心能力与适用场景 |
| :--- | :--- | :--- |
| **[`device-quirk-collector`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/device-quirk-collector)** | 机型兼容信息与规则草稿采集器 | 一键采集真机 `platform`/`brand`/`model`/`osVersion`/分辨率、前台包名与控件特征，拼装标准 `device-quirks` JSON 规则模板便于提交社区 PR |

- **典型团队自定义插件场景**：测试账号一键造数、研发/预发/生产环境切流、客户端埋点事件实时校验、内部缺陷一键提单。
- **免编译热加载与 MCP 暴露**：纯 JSON/YAML 清单插件同样支持热加载，可向 AI 总控台注入场景预设与内部 HTTP 工具；设置 `"exposeToMcp": true` 即可自动以 `plugin_<pluginId>__<toolName>` 暴露给外部 AI IDE。

---

## 2. 12 套官方双栖实战 `SKILL.md` 与 5 份 `device-quirks` 规则包

### 12 套官方双栖实战 `SKILL.md`（[`skills/`](https://github.com/yingshuaichen/aerotest/tree/main/skills)）

公开仓 [`skills/`](https://github.com/yingshuaichen/aerotest/tree/main/skills) 提供 **12 套**开箱即用的双栖实战 `SKILL.md`，既可通过 `aerotest skill install <slug>` 安装到 Cursor、Claude Code、Codex、Trae、Antigravity，也可在 AeroTest 工作台内一键 `fork` 定制与导入导出：

| 分类 | Skill 清单（Slug） | 核心解决场景 |
| :--- | :--- | :--- |
| **外部总控（1 套）** | `aerotest-cli-mcp` | 教导外部 AI 编程助手使用 `#E1/@e1` + `snapshotId` 防误触守卫、CLI/MCP 与三态门禁操控全平台真机 |
| **真机兼容性与系统适配（5 套）** | `rom-install-permission-compat`、`harmonyos-next-compat-audit`、`ios-17-26-compat-checklist`、`foldable-and-font-scale-compat`、`secure-screen-payment-fallback` | 覆盖国产 ROM 安装二次确认与多层权限弹窗、纯血鸿蒙迁移验收、iOS 17–26 安全区/权限/键盘走查、折叠屏展开/折叠态与大字号缩放巡检、`FLAG_SECURE` 支付黑屏安全控件树验收 |
| **发版巡检、容错与通用流程（4 套）** | `pre-release-multi-persona-patrol`、`first-screen-popup-cleaner`、`weak-net-502-fault-walkthrough`、`universal-login-env-switch` | 覆盖多真机多人设发版巡检、首屏广告与权限弹窗清理、弱网与 502/超时容错体验走查、参数化测试环境切换与 `secret: true` 脱敏登录模板 |
| **崩溃取证与 1 控 N 回归定界（2 套）** | `crash-network-root-cause-triage`、`ci-smoke-regression-triage` | 覆盖崩溃堆栈与异常网络报文毫秒级联合定责、1 控 N CI 回归失败三合一自动定界（区分 App 缺陷 / 后端异常 / ROM 兼容） |

### 5 份开源机型兼容规则包（[`device-quirks/`](https://github.com/yingshuaichen/aerotest/tree/main/device-quirks)）

移动端碎片化的核心痛点在于各厂商定制 ROM（系统权限弹窗、安装确认框、特殊分辨率与系统行为差异）。公开仓 [`device-quirks/`](https://github.com/yingshuaichen/aerotest/tree/main/device-quirks) 提供 **5 份**主流平台与品牌声明式兼容规则包（覆盖小米 HyperOS/MIUI、华为 EMUI/荣耀 MagicOS、OPPO ColorOS/vivo OriginOS、HarmonyOS NEXT、iOS 17–26），全面 MIT 开源：

- **本地热加载（`~/.aerotest/quirks/`）**：将自定义或社区最新规则放入本机 `~/.aerotest/quirks/` 目录即可**热加载生效**，无需重新编译主程序或等待发版。
- **采集 → 验证 → PR 共建闭环**：遇到新机型或新系统弹窗时，可在工作台第 3 栏启用 **`device-quirk-collector`** 插件一键导出脱敏规则草稿，本地放入 `~/.aerotest/quirks/` 验证通过后，直接向 `yingshuaichen/aerotest` 提交 Pull Request 与社区共享。

---

## 3. 系统无缝嵌入（整站与单页无框模式）

支持将 AeroTest 安全嵌入企业研发效能平台、CI 流水线详情页或缺陷工单系统，按需选择整站门户模式或极简无框单视图模式。完整交互示例见 [`examples/iframe-dual-mode-embed.html`](https://github.com/yingshuaichen/aerotest/blob/main/examples/iframe-dual-mode-embed.html)。

### 两种嵌入布局模式

| 布局模式 | 布局选项 | 典型场景 |
| :--- | :--- | :--- |
| **整站门户模式（Full）** | `layout=full` | 将完整 AeroTest 工作台（设备矩阵、AI 总控台、诊断实验室、测试工程）作为一级菜单嵌入企业研发门户。 |
| **无框组件模式（Chromeless）** | `layout=chromeless` | 去除顶部与侧边导航栏，仅嵌入单台真机实时画面（`scope=device`）或单份执行报告（`scope=run`），适合放进 Bug 工单或 CI 抽屉。 |

### 核心参数与安全控制一览

| 参数 | 可选值 | 说明 |
| :--- | :--- | :--- |
| **`embed`** | `1` | 开启 `iframe` 嵌入模式并激活作用域安全校验。 |
| **`layout`** | `full` \| `chromeless` | 选择整站导航布局或极简无框单视图布局。 |
| **`scope`** | `workspace` \| `device` \| `run` | 锁定嵌入视图的访问范围：全工作区、单台真机或单份测试报告。 |
| **`targetId`** | `<serial>` \| `<runId>` | 当 `scope=device` 或 `scope=run` 时必填，用于绑定目标设备序列号或报告 ID。 |
| **`readonly`** | `1` \| `0` | `1` 为只读观摩（禁止触控操作）；`0` 允许交互控机（需令牌权限匹配）。 |
| **`embedToken`** | `at_emb_...` | 由后端签发的短期作用域令牌，避免在 `iframe` URL 中暴露管理员 Cookie 或主密钥。 |
| **`hideBranding`** | `1` *（Enterprise）* | 企业白标去角标参数，隐藏 AeroTest 品牌标识用于 OEM 或内网门户集成。 |

```html
<!-- 示例：以无框只读模式嵌入指定序列号真机的实时画面 -->
<iframe
  src="https://aerotest.internal/?embed=1&layout=chromeless&scope=device&targetId=R5CT123456&readonly=1&embedToken=at_emb_xxx"
  title="AeroTest 嵌入式真机视图"
  allow="clipboard-read; clipboard-write"
  loading="lazy"
  style="width: 100%; height: 680px; border: 0;"
></iframe>
```

### 版本支持与安全加固

- **`Personal`**：仅限本机（`127.0.0.1`）个人使用；内网嵌入能力需 `Team` 及以上（可在工作台一键开启 14 天 Team 免费试用）。
- **`Team`**：支持内网整站与单页无框双模嵌入、短效作用域 `at_emb_...` 令牌以及 `Content-Security-Policy: frame-ancestors` 域名白名单。
- **`Enterprise`**：支持 `hideBranding=1` 企业白标无痕嵌入、SSO 身份透传、防泄密盲水印与 5 级 RBAC 审计留痕。
