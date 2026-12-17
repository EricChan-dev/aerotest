# 插件 SDK 与双模嵌入指南

AeroTest v1.0.0 遵循 **Core-Closed, Ecosystem-Open** 理念：你既可以使用 MIT 开源的 TypeScript 插件 SDK 在 10 分钟内为 AI 总控台开发**第 3 栏沙箱伴随插件**，也可以通过 **双模 `?embed=1` `iframe`** 将 AeroTest 无缝嵌入企业内部研发门户、CI 看板或缺陷系统。

---

## 1. TypeScript 插件 SDK（`plugin-runtime.d.ts` 与 `plugin-client.ts`）

公开仓 [`sdk/`](https://github.com/yingshuaichen/aerotest/tree/main/sdk) 提供零外部依赖的 MIT 开源 TypeScript SDK，专用于构建第 3 栏隔离沙箱插件：

- [`sdk/plugin-runtime.d.ts`](https://github.com/yingshuaichen/aerotest/blob/main/sdk/plugin-runtime.d.ts) — 完整的 `aerotest-plugin-v1` 宿主通信协议类型定义，涵盖 `#E1` + `snapshotId` 控件快照、设备上下文与安全 RPC 方法。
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

### 官方示例插件与免编译热加载

- 参考官方示例插件 [`plugins/i18n-inspector/`](https://github.com/yingshuaichen/aerotest/tree/main/plugins/i18n-inspector)（实时多语种文案截断与溢出走查）。
- 纯 JSON/YAML 清单插件同样支持热加载，可向 AI 总控台注入场景预设与内部 HTTP 工具；设置 `"exposeToMcp": true` 即可自动以 `plugin_<pluginId>__<toolName>` 暴露给外部 AI IDE。

---

## 2. 双模 `?embed=1` `iframe` 嵌入完整指南

通过带作用域的 `?embed=1` URL，可将 AeroTest 安全嵌入企业研发效能平台、CI 流水线详情页或缺陷工单。完整交互示例见 [`examples/iframe-dual-mode-embed.html`](https://github.com/yingshuaichen/aerotest/blob/main/examples/iframe-dual-mode-embed.html)。

### 两种嵌入布局模式

| 布局模式 | 查询参数 | 典型场景 |
| :--- | :--- | :--- |
| **整站门户模式（Full）** | `?embed=1&layout=full` | 将完整 AeroTest 工作台（设备矩阵、AI 总控台、诊断实验室、测试工程）作为一级菜单嵌入企业研发门户。 |
| **无框组件模式（Chromeless）** | `?embed=1&layout=chromeless` | 去除顶部与侧边导航栏，仅嵌入单台真机实时画面（`scope=device`）或单份执行报告（`scope=run`），适合放进 Bug 工单或 CI 抽屉。 |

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

- **`Personal`**：支持本机回环（`127.0.0.1`）`?embed=1` 嵌入调试与预览。
- **`Team`**：支持内网 `full` / `chromeless` 双模嵌入、短效作用域 `at_emb_...` 令牌以及 `Content-Security-Policy: frame-ancestors` 域名白名单。
- **`Enterprise`**：支持 `hideBranding=1` 企业白标去角标、SSO 身份透传、防泄密盲水印与 5 级 RBAC 审计留痕。
