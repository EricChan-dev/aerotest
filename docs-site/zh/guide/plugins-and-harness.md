# 插件 SDK 与系统无缝嵌入

AeroTest v1.1.0 遵循 **Core-Closed, Ecosystem-Open** 理念，依托开放生态重点提供三项核心扩展能力：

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

### 官方示例插件、典型扩展场景与社区共建

- **官方示例插件**：参考 [`plugins/i18n-inspector/`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/i18n-inspector)（实时多语种文案截断与溢出走查）。
- **典型团队自定义插件场景**：测试账号一键造数、研发/预发/生产环境切流、客户端埋点事件实时校验、内部缺陷一键提单。
- **免编译热加载与 MCP 暴露**：纯 JSON/YAML 清单插件同样支持热加载，可向 AI 总控台注入场景预设与内部 HTTP 工具；设置 `"exposeToMcp": true` 即可自动以 `plugin_<pluginId>__<toolName>` 暴露给外部 AI IDE。
- **机型与场景社区共建**：欢迎在公开仓通过 PR 贡献通用插件、巡检技能模板与后续演进的机型/ROM 兼容规则包，共同完善复杂真机矩阵的适配覆盖。

---

## 2. 系统无缝嵌入（整站与单页无框模式）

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

- **`Personal`**：支持本机回环（`127.0.0.1`）嵌入调试与预览。
- **`Team`**：支持内网整站与单页无框嵌入、短效作用域 `at_emb_...` 令牌以及 `Content-Security-Policy: frame-ancestors` 域名白名单。
- **`Enterprise`**：支持 `hideBranding=1` 企业白标去角标、SSO 身份透传、防泄密盲水印与 5 级 RBAC 审计留痕。
